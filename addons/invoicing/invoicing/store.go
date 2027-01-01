/*
Copyright 2026 The Railgrid Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package invoicing

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

// AddLineItem inserts a new line item row scoped to ws and returns the stored row.
func AddLineItem(ctx context.Context, ws database.Workspace, item LineItem) (LineItem, error) {
	desc := strings.TrimSpace(item.Description)
	amount, err := ValidateLineInput(desc, item.Quantity, item.UnitPriceCents)
	if err != nil {
		return LineItem{}, err
	}
	if item.ID == "" {
		item.ID = newID("li")
	}
	item.Description = desc
	item.AmountCents = amount

	err = ws.Tx(ctx, func(tx *database.Tx) error {
		sortOrder := item.SortOrder
		if sortOrder == 0 {
			var next int
			if err := tx.QueryRow(ctx,
				`SELECT COALESCE(MAX(sort_order), 0) + 1 FROM invoice_line_items WHERE workspace = $1 AND invoice_uid = $2`,
				item.InvoiceUID,
			).Scan(&next); err != nil {
				return err
			}
			sortOrder = next
		}
		item.SortOrder = sortOrder
		return tx.QueryRow(ctx, `
			INSERT INTO invoice_line_items (
				workspace, id, invoice_uid, invoice_name, description, quantity, unit_price_cents, amount_cents, sort_order
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			RETURNING created_at`,
			item.ID, item.InvoiceUID, item.InvoiceName, item.Description, item.Quantity, item.UnitPriceCents, item.AmountCents, item.SortOrder,
		).Scan(&item.CreatedAt)
	})
	if err != nil {
		return LineItem{}, err
	}
	return item, nil
}

// ListLineItems returns all line items for a single invoice UID ordered by sort_order ASC.
func ListLineItems(ctx context.Context, ws database.Workspace, invoiceUID string) ([]LineItem, error) {
	rows, err := ws.Query(ctx, `
		SELECT id, invoice_uid, invoice_name, description, quantity, unit_price_cents, amount_cents, sort_order, created_at
		FROM invoice_line_items
		WHERE workspace = $1 AND invoice_uid = $2
		ORDER BY sort_order ASC, created_at ASC`,
		invoiceUID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanLineItems(rows.Rows)
}

// ListAllLineItems returns all line items for the workspace ordered by invoice_uid, sort_order ASC.
func ListAllLineItems(ctx context.Context, ws database.Workspace) ([]LineItem, error) {
	rows, err := ws.Query(ctx, `
		SELECT id, invoice_uid, invoice_name, description, quantity, unit_price_cents, amount_cents, sort_order, created_at
		FROM invoice_line_items
		WHERE workspace = $1
		ORDER BY invoice_uid ASC, sort_order ASC, created_at ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanLineItems(rows.Rows)
}

func scanLineItems(rows *sql.Rows) ([]LineItem, error) {
	out := make([]LineItem, 0)
	for rows.Next() {
		var li LineItem
		if err := rows.Scan(
			&li.ID, &li.InvoiceUID, &li.InvoiceName, &li.Description,
			&li.Quantity, &li.UnitPriceCents, &li.AmountCents, &li.SortOrder, &li.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, li)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteLineItem deletes a single line item owned by invoiceUID in ws.
func DeleteLineItem(ctx context.Context, ws database.Workspace, invoiceUID, id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: empty line item id", ErrNotFound)
	}
	res, err := ws.Exec(ctx,
		`DELETE FROM invoice_line_items WHERE workspace = $1 AND invoice_uid = $2 AND id = $3`,
		invoiceUID, id,
	)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordPayment inserts a payment row scoped to ws and returns the stored row.
func RecordPayment(ctx context.Context, ws database.Workspace, p Payment) (Payment, error) {
	if p.AmountCents <= 0 {
		return Payment{}, ErrInvalidAmount
	}
	if p.ID == "" {
		p.ID = newID("pay")
	}
	if p.PaidAt.IsZero() {
		p.PaidAt = time.Now().UTC()
	} else {
		p.PaidAt = p.PaidAt.UTC()
	}
	p.Reference = strings.TrimSpace(p.Reference)
	p.Note = strings.TrimSpace(p.Note)
	p.RecordedBy = strings.TrimSpace(p.RecordedBy)

	err := ws.QueryRow(ctx, `
		INSERT INTO invoice_payments (
			workspace, id, invoice_uid, invoice_name, amount_cents, method, reference, note, recorded_by, paid_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		RETURNING paid_at`,
		p.ID, p.InvoiceUID, p.InvoiceName, p.AmountCents, p.Method, p.Reference, p.Note, p.RecordedBy, p.PaidAt,
	).Scan(&p.PaidAt)
	if err != nil {
		return Payment{}, err
	}
	return p, nil
}

// ListPayments returns all payments for a single invoice UID ordered by paid_at DESC.
func ListPayments(ctx context.Context, ws database.Workspace, invoiceUID string) ([]Payment, error) {
	rows, err := ws.Query(ctx, `
		SELECT id, invoice_uid, invoice_name, amount_cents, method, reference, note, recorded_by, paid_at
		FROM invoice_payments
		WHERE workspace = $1 AND invoice_uid = $2
		ORDER BY paid_at DESC, id DESC`,
		invoiceUID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanPayments(rows.Rows)
}

// ListAllPayments returns all payments for the workspace ordered by paid_at DESC.
func ListAllPayments(ctx context.Context, ws database.Workspace) ([]Payment, error) {
	rows, err := ws.Query(ctx, `
		SELECT id, invoice_uid, invoice_name, amount_cents, method, reference, note, recorded_by, paid_at
		FROM invoice_payments
		WHERE workspace = $1
		ORDER BY paid_at DESC, id DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanPayments(rows.Rows)
}

func scanPayments(rows *sql.Rows) ([]Payment, error) {
	out := make([]Payment, 0)
	for rows.Next() {
		var p Payment
		if err := rows.Scan(
			&p.ID, &p.InvoiceUID, &p.InvoiceName, &p.AmountCents,
			&p.Method, &p.Reference, &p.Note, &p.RecordedBy, &p.PaidAt,
		); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteInvoiceRows removes all line items and payments belonging to invoiceUID
// in ws inside one transaction. Called by the Invoice finalizer before removal.
func DeleteInvoiceRows(ctx context.Context, ws database.Workspace, invoiceUID string) error {
	if strings.TrimSpace(invoiceUID) == "" {
		return errors.New("invoice uid is required")
	}
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM invoice_line_items WHERE workspace = $1 AND invoice_uid = $2`, invoiceUID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM invoice_payments WHERE workspace = $1 AND invoice_uid = $2`, invoiceUID); err != nil {
			return err
		}
		return nil
	})
}

// LoadInvoiceTotals returns the line items, payments, and computed exact totals
// for one invoice UID in ws.
func LoadInvoiceTotals(ctx context.Context, ws database.Workspace, invoiceUID string, taxRateBps int) ([]LineItem, []Payment, Totals, error) {
	lines, err := ListLineItems(ctx, ws, invoiceUID)
	if err != nil {
		return nil, nil, Totals{}, err
	}
	payments, err := ListPayments(ctx, ws, invoiceUID)
	if err != nil {
		return nil, nil, Totals{}, err
	}
	return lines, payments, ComputeTotals(lines, taxRateBps, payments), nil
}
