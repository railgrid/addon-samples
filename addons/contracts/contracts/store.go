/*
Copyright 2026 The Railgrid Contributors.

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

package contracts

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// ErrAlreadySigned is returned when a signer attempts to sign the same agreement twice.
var ErrAlreadySigned = errors.New("signer has already signed this agreement")

// Signature is a single tamper-evident row in contract_signatures.
type Signature struct {
	ID             string    `json:"id"`
	AgreementUID   string    `json:"agreementUID"`
	AgreementName  string    `json:"agreementName"`
	SignerName     string    `json:"signerName"`
	SignerEmail    string    `json:"signerEmail"`
	SignerRole     string    `json:"signerRole"`
	IPHint         string    `json:"ipHint"`
	SignatureText  string    `json:"signatureText"`
	DocumentSHA256 string    `json:"documentSHA256"`
	PrevHash       string    `json:"prevHash"`
	EntryHash      string    `json:"entryHash"`
	SignedAt       time.Time `json:"signedAt"`
}

// Event is an immutable audit log entry in contract_events.
type Event struct {
	ID            string    `json:"id"`
	AgreementUID  string    `json:"agreementUID"`
	AgreementName string    `json:"agreementName"`
	Actor         string    `json:"actor"`
	EventType     string    `json:"eventType"`
	Detail        string    `json:"detail"`
	CreatedAt     time.Time `json:"createdAt"`
}

// AppendSignatureInput holds fields required to append a chained signature.
type AppendSignatureInput struct {
	AgreementUID   string
	AgreementName  string
	SignerName     string
	SignerEmail    string
	SignerRole     string
	IPHint         string
	SignatureText  string
	DocumentSHA256 string
	SignedAt       time.Time
}

// AppendEventInput holds fields required to record an audit event.
type AppendEventInput struct {
	AgreementUID  string
	AgreementName string
	Actor         string
	EventType     string
	Detail        string
	CreatedAt     time.Time
}

func newID(prefix string) string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

// AppendSignature atomically appends a SHA-256 chained signature for an agreement.
// An advisory transaction lock keyed by (workspace, agreement_uid) serializes
// concurrent signers so prev_hash -> entry_hash never forks.
func AppendSignature(ctx context.Context, ws database.Workspace, in AppendSignatureInput) (Signature, error) {
	email := NormalizeEmail(in.SignerEmail)
	if in.AgreementUID == "" || email == "" || strings.TrimSpace(in.SignatureText) == "" {
		return Signature{}, errors.New("agreementUID, signerEmail, and signatureText are required")
	}
	signedAt := in.SignedAt
	if signedAt.IsZero() {
		signedAt = time.Now().UTC()
	}
	// Truncate to whole seconds so RFC3339 formatting matches identically after
	// Postgres timestamptz round-tripping across all drivers and timezones.
	signedAt = signedAt.UTC().Truncate(time.Second)

	var out Signature
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1 || ':' || $2))`, in.AgreementUID); err != nil {
			return fmt.Errorf("locking signature chain: %w", err)
		}

		// Ensure signer has not already signed.
		var existing string
		err := tx.QueryRow(ctx, `SELECT id FROM contract_signatures WHERE workspace = $1 AND agreement_uid = $2 AND signer_email = $3`, in.AgreementUID, email).Scan(&existing)
		if err == nil {
			return ErrAlreadySigned
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}

		// Read current head hash and timestamp so chain order stays strictly monotonic.
		prevHash := GenesisHash
		var prevSignedAt sql.NullTime
		err = tx.QueryRow(ctx, `SELECT entry_hash, signed_at FROM contract_signatures WHERE workspace = $1 AND agreement_uid = $2 ORDER BY signed_at DESC, id DESC LIMIT 1`, in.AgreementUID).Scan(&prevHash, &prevSignedAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if prevSignedAt.Valid {
			prevTS := prevSignedAt.Time.UTC().Truncate(time.Second)
			if !signedAt.After(prevTS) {
				signedAt = prevTS.Add(time.Second)
			}
		}

		id := newID("sig")
		trimmedSig := strings.TrimSpace(in.SignatureText)
		entryHash := ComputeSignatureHash(
			prevHash,
			in.AgreementUID,
			email,
			strings.TrimSpace(in.SignerRole),
			in.DocumentSHA256,
			trimmedSig,
			signedAt.Format(time.RFC3339),
		)

		out = Signature{
			ID:             id,
			AgreementUID:   in.AgreementUID,
			AgreementName:  in.AgreementName,
			SignerName:     strings.TrimSpace(in.SignerName),
			SignerEmail:    email,
			SignerRole:     strings.TrimSpace(in.SignerRole),
			IPHint:         strings.TrimSpace(in.IPHint),
			SignatureText:  trimmedSig,
			DocumentSHA256: in.DocumentSHA256,
			PrevHash:       prevHash,
			EntryHash:      entryHash,
			SignedAt:       signedAt,
		}

		_, err = tx.Exec(ctx, `INSERT INTO contract_signatures (
			workspace, id, agreement_uid, agreement_name, signer_name, signer_email, signer_role,
			ip_hint, signature_text, document_sha256, prev_hash, entry_hash, signed_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			out.ID, out.AgreementUID, out.AgreementName, out.SignerName, out.SignerEmail, out.SignerRole,
			out.IPHint, out.SignatureText, out.DocumentSHA256, out.PrevHash, out.EntryHash, out.SignedAt,
		)
		if err != nil {
			var pqErr *pq.Error
			if errors.As(err, &pqErr) && pqErr.Code == "23505" {
				return ErrAlreadySigned
			}
			return err
		}
		return nil
	})
	if err != nil {
		return Signature{}, err
	}
	return out, nil
}

// ListSignatures returns an agreement's signatures in chain order (oldest first).
func ListSignatures(ctx context.Context, ws database.Workspace, agreementUID string) ([]Signature, error) {
	rows, err := ws.Query(ctx, `SELECT id, agreement_uid, agreement_name, signer_name, signer_email, signer_role,
		ip_hint, signature_text, document_sha256, prev_hash, entry_hash, signed_at
		FROM contract_signatures
		WHERE workspace = $1 AND agreement_uid = $2
		ORDER BY signed_at ASC, id ASC`, agreementUID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanSignatures(rows)
}

// ListAllSignatures returns every signature in the workspace ordered by agreement and chain time.
func ListAllSignatures(ctx context.Context, ws database.Workspace) ([]Signature, error) {
	rows, err := ws.Query(ctx, `SELECT id, agreement_uid, agreement_name, signer_name, signer_email, signer_role,
		ip_hint, signature_text, document_sha256, prev_hash, entry_hash, signed_at
		FROM contract_signatures
		WHERE workspace = $1
		ORDER BY agreement_uid ASC, signed_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanSignatures(rows)
}

func scanSignatures(rows *database.Rows) ([]Signature, error) {
	out := []Signature{}
	for rows.Next() {
		var s Signature
		if err := rows.Scan(
			&s.ID, &s.AgreementUID, &s.AgreementName, &s.SignerName, &s.SignerEmail, &s.SignerRole,
			&s.IPHint, &s.SignatureText, &s.DocumentSHA256, &s.PrevHash, &s.EntryHash, &s.SignedAt,
		); err != nil {
			return nil, err
		}
		s.SignedAt = s.SignedAt.UTC()
		out = append(out, s)
	}
	return out, rows.Err()
}

// AppendEvent inserts an immutable audit event row for an agreement.
func AppendEvent(ctx context.Context, ws database.Workspace, in AppendEventInput) (Event, error) {
	createdAt := in.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	createdAt = createdAt.UTC().Truncate(time.Microsecond)
	actor := strings.TrimSpace(in.Actor)
	if actor == "" {
		actor = "system"
	}
	ev := Event{
		ID:            newID("evt"),
		AgreementUID:  in.AgreementUID,
		AgreementName: in.AgreementName,
		Actor:         actor,
		EventType:     in.EventType,
		Detail:        strings.TrimSpace(in.Detail),
		CreatedAt:     createdAt,
	}
	_, err := ws.Exec(ctx, `INSERT INTO contract_events (
		workspace, id, agreement_uid, agreement_name, actor, event_type, detail, created_at
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		ev.ID, ev.AgreementUID, ev.AgreementName, ev.Actor, ev.EventType, ev.Detail, ev.CreatedAt,
	)
	if err != nil {
		return Event{}, err
	}
	return ev, nil
}

// EscapeLikePattern escapes PostgreSQL LIKE/ILIKE wildcard characters
// (\, %, _) so user search terms match literally with ESCAPE '\'.
func EscapeLikePattern(raw string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(raw)
}

// ListEvents returns audit events newest-first. When agreementUID is empty,
// events across the entire workspace are returned.
func ListEvents(ctx context.Context, ws database.Workspace, agreementUID string, limit int) ([]Event, error) {
	return ListEventsFiltered(ctx, ws, agreementUID, "", limit)
}

// ListEventsFiltered returns audit events newest-first with optional escaped
// case-insensitive substring matching on actor, event_type, detail, or agreement_name.
func ListEventsFiltered(ctx context.Context, ws database.Workspace, agreementUID, query string, limit int) ([]Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	trimmedQ := strings.TrimSpace(query)
	var rows *database.Rows
	var err error
	switch {
	case agreementUID == "" && trimmedQ == "":
		rows, err = ws.Query(ctx, `SELECT id, agreement_uid, agreement_name, actor, event_type, detail, created_at
			FROM contract_events
			WHERE workspace = $1
			ORDER BY created_at DESC, id DESC
			LIMIT $2`, limit)
	case agreementUID != "" && trimmedQ == "":
		rows, err = ws.Query(ctx, `SELECT id, agreement_uid, agreement_name, actor, event_type, detail, created_at
			FROM contract_events
			WHERE workspace = $1 AND agreement_uid = $2
			ORDER BY created_at DESC, id DESC
			LIMIT $3`, agreementUID, limit)
	case agreementUID == "" && trimmedQ != "":
		pattern := "%" + EscapeLikePattern(trimmedQ) + "%"
		rows, err = ws.Query(ctx, `SELECT id, agreement_uid, agreement_name, actor, event_type, detail, created_at
			FROM contract_events
			WHERE workspace = $1
			  AND (
			    agreement_name ILIKE $2 ESCAPE '\'
			    OR actor ILIKE $2 ESCAPE '\'
			    OR event_type ILIKE $2 ESCAPE '\'
			    OR detail ILIKE $2 ESCAPE '\'
			  )
			ORDER BY created_at DESC, id DESC
			LIMIT $3`, pattern, limit)
	default:
		pattern := "%" + EscapeLikePattern(trimmedQ) + "%"
		rows, err = ws.Query(ctx, `SELECT id, agreement_uid, agreement_name, actor, event_type, detail, created_at
			FROM contract_events
			WHERE workspace = $1 AND agreement_uid = $2
			  AND (
			    agreement_name ILIKE $3 ESCAPE '\'
			    OR actor ILIKE $3 ESCAPE '\'
			    OR event_type ILIKE $3 ESCAPE '\'
			    OR detail ILIKE $3 ESCAPE '\'
			  )
			ORDER BY created_at DESC, id DESC
			LIMIT $4`, agreementUID, pattern, limit)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Event{}
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.ID, &e.AgreementUID, &e.AgreementName, &e.Actor, &e.EventType, &e.Detail, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.CreatedAt = e.CreatedAt.UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// DeleteAgreementRows deletes all signature and event rows belonging to an
// agreement UID in a single transaction (invoked by the Agreement finalizer).
func DeleteAgreementRows(ctx context.Context, ws database.Workspace, agreementUID string) error {
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM contract_signatures WHERE workspace = $1 AND agreement_uid = $2`, agreementUID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM contract_events WHERE workspace = $1 AND agreement_uid = $2`, agreementUID); err != nil {
			return err
		}
		return nil
	})
}
