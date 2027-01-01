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
	"bytes"
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"time"

	invv1alpha1 "github.com/railgrid/addon-samples/addons/invoicing/apis/v1alpha1"
)

// SanitizeCSVCell guards text cells against spreadsheet formula injection by
// prefixing values starting with =, +, -, @, tab, CR, LF, or leading whitespace
// followed by a formula character with a leading single quote.
func SanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	first := s[0]
	if first == '=' || first == '+' || first == '-' || first == '@' || first == '\t' || first == '\r' || first == '\n' {
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" {
		tf := trimmed[0]
		if tf == '=' || tf == '+' || tf == '-' || tf == '@' {
			return "'" + s
		}
	}
	return s
}

// CSVRow captures an invoice summary row for RFC-4180 export.
type CSVRow struct {
	InvoiceName   string
	InvoiceNumber string
	CustomerRef   string
	CustomerName  string
	State         invv1alpha1.InvoiceState
	Currency      string
	IssuedAt      string
	DueAt         string
	DaysPastDue   int
	AgingBucket   AgingBucket
	SubtotalCents int64
	TaxCents      int64
	TotalCents    int64
	PaidCents     int64
	BalanceCents  int64
}

// WriteInvoicesCSV writes invoices as RFC-4180 CSV with CRLF line endings.
func WriteInvoicesCSV(w io.Writer, rows []CSVRow) error {
	cw := csv.NewWriter(w)
	cw.UseCRLF = true
	header := []string{
		"invoice_name",
		"invoice_number",
		"customer_ref",
		"customer_name",
		"state",
		"currency",
		"issued_at",
		"due_at",
		"days_past_due",
		"aging_bucket",
		"subtotal",
		"tax",
		"total",
		"paid",
		"balance_due",
		"subtotal_cents",
		"tax_cents",
		"total_cents",
		"paid_cents",
		"balance_due_cents",
	}
	if err := cw.Write(header); err != nil {
		return err
	}
	for _, r := range rows {
		currency := r.Currency
		if currency == "" {
			currency = "USD"
		}
		record := []string{
			SanitizeCSVCell(r.InvoiceName),
			SanitizeCSVCell(r.InvoiceNumber),
			SanitizeCSVCell(r.CustomerRef),
			SanitizeCSVCell(r.CustomerName),
			SanitizeCSVCell(string(EffectiveState(r.State))),
			SanitizeCSVCell(currency),
			SanitizeCSVCell(r.IssuedAt),
			SanitizeCSVCell(r.DueAt),
			strconv.Itoa(r.DaysPastDue),
			SanitizeCSVCell(string(r.AgingBucket)),
			FormatCents(r.SubtotalCents),
			FormatCents(r.TaxCents),
			FormatCents(r.TotalCents),
			FormatCents(r.PaidCents),
			FormatCents(r.BalanceCents),
			strconv.FormatInt(r.SubtotalCents, 10),
			strconv.FormatInt(r.TaxCents, 10),
			strconv.FormatInt(r.TotalCents, 10),
			strconv.FormatInt(r.PaidCents, 10),
			strconv.FormatInt(r.BalanceCents, 10),
		}
		if err := cw.Write(record); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// BuildCSVRows joins invoices with customer display names, totals, and aging classification.
func BuildCSVRows(invoices []invv1alpha1.Invoice, customerNames map[string]string, now time.Time) []CSVRow {
	rows := make([]CSVRow, 0, len(invoices))
	for _, inv := range invoices {
		state := EffectiveState(inv.Spec.State)
		days := DaysPastDue(inv.Spec.DueAt, inv.Status.BalanceDueCents, state, now)
		bucket := ClassifyAging(inv.Spec.DueAt, inv.Status.BalanceDueCents, state, now)
		cname := customerNames[inv.Spec.CustomerRef]
		if cname == "" {
			cname = inv.Spec.CustomerRef
		}
		rows = append(rows, CSVRow{
			InvoiceName:   inv.Name,
			InvoiceNumber: inv.Spec.InvoiceNumber,
			CustomerRef:   inv.Spec.CustomerRef,
			CustomerName:  cname,
			State:         state,
			Currency:      inv.Spec.Currency,
			IssuedAt:      inv.Spec.IssuedAt,
			DueAt:         inv.Spec.DueAt,
			DaysPastDue:   days,
			AgingBucket:   bucket,
			SubtotalCents: inv.Status.SubtotalCents,
			TaxCents:      inv.Status.TaxCents,
			TotalCents:    inv.Status.TotalCents,
			PaidCents:     inv.Status.PaidCents,
			BalanceCents:  inv.Status.BalanceDueCents,
		})
	}
	return rows
}

// FormatInvoicesCSV encodes CSV rows to a string buffer.
func FormatInvoicesCSV(rows []CSVRow) (string, error) {
	var buf bytes.Buffer
	if err := WriteInvoicesCSV(&buf, rows); err != nil {
		return "", err
	}
	return buf.String(), nil
}
