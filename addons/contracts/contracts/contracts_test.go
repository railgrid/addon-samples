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

package contracts_test

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"

	"github.com/railgrid/addon-samples/addons/contracts/contracts"
	"github.com/railgrid/addon-samples/addons/contracts/migrations"
)

func TestComputeDocumentHash(t *testing.T) {
	h1 := contracts.ComputeDocumentHash("Master Services Agreement", "Acme Corp", "# Terms\r\nLine 2")
	h2 := contracts.ComputeDocumentHash(" Master Services Agreement ", "Acme Corp", "# Terms\nLine 2")
	if len(h1) != 64 {
		t.Fatalf("expected 64-char hex sha256, got %d (%q)", len(h1), h1)
	}
	if h1 != h2 {
		t.Fatalf("canonical hash mismatch: %s != %s", h1, h2)
	}
	h3 := contracts.ComputeDocumentHash("Master Services Agreement", "Acme Corp", "# Terms\nLine 3")
	if h1 == h3 {
		t.Fatal("expected different document hash after body edit")
	}
}

func TestVerifySignatureChainUnit(t *testing.T) {
	empty := contracts.VerifySignatureChain(nil)
	if !empty.Valid || empty.Count != 0 || empty.HeadHash != contracts.GenesisHash || empty.BrokenAtIndex != -1 {
		t.Fatalf("unexpected empty chain result: %+v", empty)
	}

	docHash := contracts.ComputeDocumentHash("MSA", "Globex", "Body")
	t0 := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	t1 := t0.Add(time.Minute)

	sig0 := contracts.Signature{
		AgreementUID:   "uid-1",
		SignerEmail:    "alice@globex.example",
		SignerRole:     "Customer",
		DocumentSHA256: docHash,
		SignatureText:  "Alice Example",
		PrevHash:       contracts.GenesisHash,
		SignedAt:       t0,
	}
	sig0.EntryHash = contracts.ComputeSignatureHash(sig0.PrevHash, sig0.AgreementUID, sig0.SignerEmail, sig0.SignerRole, sig0.DocumentSHA256, sig0.SignatureText, t0.Format(time.RFC3339))

	sig1 := contracts.Signature{
		AgreementUID:   "uid-1",
		SignerEmail:    "legal@acme.example",
		SignerRole:     "Legal",
		DocumentSHA256: docHash,
		SignatureText:  "Bob Legal",
		PrevHash:       sig0.EntryHash,
		SignedAt:       t1,
	}
	sig1.EntryHash = contracts.ComputeSignatureHash(sig1.PrevHash, sig1.AgreementUID, sig1.SignerEmail, sig1.SignerRole, sig1.DocumentSHA256, sig1.SignatureText, t1.Format(time.RFC3339))

	ok := contracts.VerifySignatureChain([]contracts.Signature{sig0, sig1})
	if !ok.Valid || ok.Count != 2 || ok.HeadHash != sig1.EntryHash || ok.BrokenAtIndex != -1 {
		t.Fatalf("expected valid chain, got %+v", ok)
	}

	// Tamper genesis prevHash
	badGenesis := sig0
	badGenesis.PrevHash = "NOT_GENESIS"
	res := contracts.VerifySignatureChain([]contracts.Signature{badGenesis, sig1})
	if res.Valid || res.BrokenAtIndex != 0 {
		t.Fatalf("expected broken genesis at 0, got %+v", res)
	}

	// Tamper link prevHash
	badLink := sig1
	badLink.PrevHash = "deadbeef"
	res = contracts.VerifySignatureChain([]contracts.Signature{sig0, badLink})
	if res.Valid || res.BrokenAtIndex != 1 {
		t.Fatalf("expected broken link at 1, got %+v", res)
	}

	// Tamper signatureText
	badSig := sig1
	badSig.SignatureText = "Eve Mallory"
	res = contracts.VerifySignatureChain([]contracts.Signature{sig0, badSig})
	if res.Valid || res.BrokenAtIndex != 1 || !strings.Contains(res.BrokenReason, "tampered") {
		t.Fatalf("expected tampered entryHash at 1, got %+v", res)
	}
}

func TestMoneyAndRenewalHelpers(t *testing.T) {
	cases := []struct {
		cents int64
		cur   string
		want  string
	}{
		{0, "USD", "$0.00"},
		{1250050, "USD", "$12,500.50"},
		{4500000, "EUR", "€45,000.00"},
		{999, "GBP", "£9.99"},
		{123456, "CAD", "CAD 1,234.56"},
	}
	for _, tc := range cases {
		if got := contracts.FormatCents(tc.cents, tc.cur); got != tc.want {
			t.Fatalf("FormatCents(%d, %q) = %q, want %q", tc.cents, tc.cur, got, tc.want)
		}
	}

	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if risk, days, ok := contracts.RenewalRisk("signed", "2026-11-30", now); !ok || risk != "expired" || days != -1 {
		t.Fatalf("expected expired/-1, got %s/%d/%v", risk, days, ok)
	}
	if risk, days, ok := contracts.RenewalRisk("signed", "2026-12-20", now); !ok || risk != "urgent" || days != 19 {
		t.Fatalf("expected urgent/19, got %s/%d/%v", risk, days, ok)
	}
	if risk, days, ok := contracts.RenewalRisk("signed", "2027-02-01", now); !ok || risk != "upcoming" || days != 62 {
		t.Fatalf("expected upcoming/62, got %s/%d/%v", risk, days, ok)
	}
	if risk, _, ok := contracts.RenewalRisk("signed", "2027-06-01", now); !ok || risk != "none" {
		t.Fatalf("expected none, got %s/%v", risk, ok)
	}
	if risk, _, _ := contracts.RenewalRisk("voided", "2026-11-01", now); risk != "none" {
		t.Fatalf("expected voided risk none, got %s", risk)
	}

	if got := contracts.ExtendExpiry("2027-03-15", 12, now); got != "2028-03-15" {
		t.Fatalf("ExtendExpiry future = %s, want 2028-03-15", got)
	}
	if got := contracts.ExtendExpiry("2026-01-01", 6, now); got != "2027-06-01" {
		t.Fatalf("ExtendExpiry past = %s, want 2027-06-01", got)
	}

	// EscapeLikePattern protects \, %, and _.
	if got := contracts.EscapeLikePattern(`100%_off\deal`); got != `100\%\_off\\deal` {
		t.Fatalf("EscapeLikePattern = %q", got)
	}

	// ComputeRenewalMetrics aggregates ACV at risk and 7 monthly buckets.
	dExpired, dUrgent, dUpcoming, dHealthy := -5, 19, 62, 200
	metrics := contracts.ComputeRenewalMetrics([]contracts.RenewalCalendarItem{
		{State: "expired", ExpiresAt: "2026-11-26", ValueCents: 2000000, AutoRenew: false, RenewalRisk: "expired", DaysUntilExpiry: &dExpired},
		{State: "signed", ExpiresAt: "2026-12-20", ValueCents: 6400000, AutoRenew: true, RenewalRisk: "urgent", DaysUntilExpiry: &dUrgent},
		{State: "signed", ExpiresAt: "2027-02-01", ValueCents: 9250000, AutoRenew: false, RenewalRisk: "upcoming", DaysUntilExpiry: &dUpcoming},
		{State: "signed", ExpiresAt: "2027-06-19", ValueCents: 18500000, AutoRenew: true, RenewalRisk: "none", DaysUntilExpiry: &dHealthy},
		{State: "draft", ExpiresAt: "2026-12-10", ValueCents: 9999999, AutoRenew: true, RenewalRisk: "none", DaysUntilExpiry: &dUrgent},
	}, now)
	if metrics.ACVAtRiskCents != 17650000 || metrics.ExpiredValueCents != 2000000 || metrics.UrgentValueCents != 6400000 || metrics.UpcomingValueCents != 9250000 || metrics.HealthyValueCents != 18500000 {
		t.Fatalf("unexpected ACV metrics: %+v", metrics)
	}
	if metrics.AutoRenewCount != 2 || metrics.ManualRenewCount != 2 {
		t.Fatalf("unexpected renewal mode counts: %+v", metrics)
	}
	if len(metrics.Calendar) != 7 || metrics.Calendar[0].Key != "expired" || metrics.Calendar[0].Count != 1 || metrics.Calendar[1].Key != "2026-12" || metrics.Calendar[1].Count != 1 {
		t.Fatalf("unexpected calendar buckets: %+v", metrics.Calendar)
	}
}

func TestEventSearchEscapesLikeWildcards(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	ws := db.Workspace("ws-like")

	if _, err := contracts.AppendEvent(ctx, ws, contracts.AppendEventInput{
		AgreementUID:  "uid-1",
		AgreementName: "acme-msa",
		Actor:         "legal@acme.example",
		EventType:     "redline_published",
		Detail:        "Published 100%_exact\\clause redline to Worksuite",
	}); err != nil {
		t.Fatalf("append event 1: %v", err)
	}
	if _, err := contracts.AppendEvent(ctx, ws, contracts.AppendEventInput{
		AgreementUID:  "uid-1",
		AgreementName: "acme-msa",
		Actor:         "legal@acme.example",
		EventType:     "sent",
		Detail:        "Published 1000Xexact clause to customer",
	}); err != nil {
		t.Fatalf("append event 2: %v", err)
	}

	hits, err := contracts.ListEventsFiltered(ctx, ws, "uid-1", `100%_exact\clause`, 20)
	if err != nil {
		t.Fatalf("ListEventsFiltered: %v", err)
	}
	if len(hits) != 1 || hits[0].EventType != "redline_published" {
		t.Fatalf("expected literal match for escaped LIKE wildcards, got %+v", hits)
	}
}

func TestSignatureChainPostgresIsolationAndTamperDetection(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsA := db.Workspace("ws-alpha")
	wsB := db.Workspace("ws-beta")

	docHash := contracts.ComputeDocumentHash("Enterprise MSA", "Acme Corp", "Clause 1")
	baseTime := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	s1, err := contracts.AppendSignature(ctx, wsA, contracts.AppendSignatureInput{
		AgreementUID:   "agr-uid-1",
		AgreementName:  "acme-msa",
		SignerName:     "Jane Doe",
		SignerEmail:    "Jane@Acme.Example",
		SignerRole:     "Customer",
		IPHint:         "203.0.113.10",
		SignatureText:  "Jane Doe",
		DocumentSHA256: docHash,
		SignedAt:       baseTime,
	})
	if err != nil {
		t.Fatalf("append sig 1: %v", err)
	}
	if s1.PrevHash != contracts.GenesisHash {
		t.Fatalf("expected GENESIS prevHash, got %s", s1.PrevHash)
	}

	// Duplicate signer rejected
	_, err = contracts.AppendSignature(ctx, wsA, contracts.AppendSignatureInput{
		AgreementUID:   "agr-uid-1",
		AgreementName:  "acme-msa",
		SignerName:     "Jane Doe",
		SignerEmail:    "jane@acme.example",
		SignerRole:     "Customer",
		SignatureText:  "Jane Duplicate",
		DocumentSHA256: docHash,
		SignedAt:       baseTime.Add(time.Second),
	})
	if !errors.Is(err, contracts.ErrAlreadySigned) {
		t.Fatalf("expected ErrAlreadySigned, got %v", err)
	}

	// Second signer within SAME second still preserves monotonic order and intact chain!
	s2, err := contracts.AppendSignature(ctx, wsA, contracts.AppendSignatureInput{
		AgreementUID:   "agr-uid-1",
		AgreementName:  "acme-msa",
		SignerName:     "Alex Counsel",
		SignerEmail:    "alex@ourco.example",
		SignerRole:     "Legal",
		IPHint:         "203.0.113.20",
		SignatureText:  "Alex Counsel",
		DocumentSHA256: docHash,
		SignedAt:       baseTime,
	})
	if err != nil {
		t.Fatalf("append sig 2: %v", err)
	}
	if s2.PrevHash != s1.EntryHash {
		t.Fatalf("expected s2.PrevHash %s == s1.EntryHash %s", s2.PrevHash, s1.EntryHash)
	}
	if !s2.SignedAt.After(s1.SignedAt) {
		t.Fatalf("expected strictly increasing signed_at: s1=%s s2=%s", s1.SignedAt, s2.SignedAt)
	}

	// Same UID in wsB must be completely isolated.
	if _, err := contracts.AppendSignature(ctx, wsB, contracts.AppendSignatureInput{
		AgreementUID:   "agr-uid-1",
		AgreementName:  "acme-msa",
		SignerName:     "Mallory",
		SignerEmail:    "mallory@other.example",
		SignerRole:     "Vendor",
		SignatureText:  "Mallory",
		DocumentSHA256: docHash,
		SignedAt:       baseTime,
	}); err != nil {
		t.Fatalf("append wsB sig: %v", err)
	}

	sigsA, err := contracts.ListSignatures(ctx, wsA, "agr-uid-1")
	if err != nil || len(sigsA) != 2 {
		t.Fatalf("expected 2 sigs in wsA, got %d (err=%v)", len(sigsA), err)
	}
	verified := contracts.VerifySignatureChain(sigsA)
	if !verified.Valid || verified.Count != 2 || verified.HeadHash != s2.EntryHash {
		t.Fatalf("expected valid 2-sig chain, got %+v", verified)
	}

	sigsB, err := contracts.ListSignatures(ctx, wsB, "agr-uid-1")
	if err != nil || len(sigsB) != 1 || sigsB[0].SignerEmail != "mallory@other.example" {
		t.Fatalf("wsB isolation failed: %+v (err=%v)", sigsB, err)
	}

	// Events CRUD & isolation
	if _, err := contracts.AppendEvent(ctx, wsA, contracts.AppendEventInput{
		AgreementUID:  "agr-uid-1",
		AgreementName: "acme-msa",
		Actor:         "alex@ourco.example",
		EventType:     "signed",
		Detail:        "Executed by Legal",
	}); err != nil {
		t.Fatalf("append event: %v", err)
	}
	evtsA, err := contracts.ListEvents(ctx, wsA, "agr-uid-1", 10)
	if err != nil || len(evtsA) != 1 {
		t.Fatalf("expected 1 event in wsA, got %d (err=%v)", len(evtsA), err)
	}
	evtsB, err := contracts.ListEvents(ctx, wsB, "agr-uid-1", 10)
	if err != nil || len(evtsB) != 0 {
		t.Fatalf("expected 0 events in wsB, got %d (err=%v)", len(evtsB), err)
	}

	// Mutate row directly in Postgres to verify tamper detection.
	if _, err := wsA.Exec(ctx, `UPDATE contract_signatures SET signature_text = 'Forged Signature' WHERE workspace = $1 AND id = $2`, s2.ID); err != nil {
		t.Fatalf("tamper update: %v", err)
	}
	tamperedSigs, err := contracts.ListSignatures(ctx, wsA, "agr-uid-1")
	if err != nil {
		t.Fatalf("list tampered: %v", err)
	}
	tamperedRes := contracts.VerifySignatureChain(tamperedSigs)
	if tamperedRes.Valid || tamperedRes.BrokenAtIndex != 1 {
		t.Fatalf("expected tamper detected at index 1, got %+v", tamperedRes)
	}

	// Finalizer cleanup removes wsA rows without affecting wsB.
	if err := contracts.DeleteAgreementRows(ctx, wsA, "agr-uid-1"); err != nil {
		t.Fatalf("DeleteAgreementRows: %v", err)
	}
	if left, err := contracts.ListSignatures(ctx, wsA, "agr-uid-1"); err != nil || len(left) != 0 {
		t.Fatalf("expected 0 sigs after cleanup, got %d (err=%v)", len(left), err)
	}
	if left, err := contracts.ListEvents(ctx, wsA, "agr-uid-1", 10); err != nil || len(left) != 0 {
		t.Fatalf("expected 0 events after cleanup, got %d (err=%v)", len(left), err)
	}
	if stillB, err := contracts.ListSignatures(ctx, wsB, "agr-uid-1"); err != nil || len(stillB) != 1 {
		t.Fatalf("wsB rows should remain intact, got %d (err=%v)", len(stillB), err)
	}
}

// TestForcedRLSAsNonSuperuser proves PostgreSQL row-level security is enabled,
// forced on the table owner, enforces WITH CHECK on writes, and returns 0 rows
// on unscoped SELECTs when executed under a non-superuser role.
func TestForcedRLSAsNonSuperuser(t *testing.T) {
	baseURL := strings.TrimSpace(os.Getenv(databasetest.EnvURL))
	if baseURL == "" {
		t.Skipf("%s is unset", databasetest.EnvURL)
	}
	ctx := t.Context()

	adminDB, err := sql.Open("postgres", baseURL)
	if err != nil {
		t.Fatalf("open admin db: %v", err)
	}
	t.Cleanup(func() { _ = adminDB.Close() })

	var suffix [6]byte
	_, _ = rand.Read(suffix[:])
	tag := hex.EncodeToString(suffix[:])
	roleName := "ct_rls_" + tag
	rolePass := "pw_" + tag
	schemaName := "ct_rls_schema_" + tag

	if _, err := adminDB.ExecContext(ctx, fmt.Sprintf(`CREATE ROLE %s LOGIN PASSWORD '%s' NOSUPERUSER NOBYPASSRLS`, roleName, rolePass)); err != nil {
		t.Fatalf("create role: %v", err)
	}
	if _, err := adminDB.ExecContext(ctx, fmt.Sprintf(`CREATE SCHEMA %s AUTHORIZATION %s`, schemaName, roleName)); err != nil {
		_, _ = adminDB.ExecContext(ctx, fmt.Sprintf(`DROP ROLE IF EXISTS %s`, roleName))
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = adminDB.ExecContext(context.Background(), fmt.Sprintf(`DROP SCHEMA IF EXISTS %s CASCADE`, schemaName))
		_, _ = adminDB.ExecContext(context.Background(), fmt.Sprintf(`DROP ROLE IF EXISTS %s`, roleName))
	})

	u, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	u.User = url.UserPassword(roleName, rolePass)
	q := u.Query()
	q.Set("search_path", schemaName)
	u.RawQuery = q.Encode()

	// Open through SDK database.Open as the non-superuser table owner.
	sdkDB, err := database.Open(ctx, database.Options{URL: u.String(), Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("sdk database.Open as non-superuser: %v", err)
	}
	t.Cleanup(func() { _ = sdkDB.Close() })

	// Seed a row in ws-one using SDK handle.
	wsOne := sdkDB.Workspace("ws-one")
	if _, err := contracts.AppendEvent(ctx, wsOne, contracts.AppendEventInput{
		AgreementUID:  "uid-rls",
		AgreementName: "rls-test",
		Actor:         "alice",
		EventType:     "created",
		Detail:        "rls seed",
	}); err != nil {
		t.Fatalf("seed event in ws-one: %v", err)
	}

	// Open a raw connection as the SAME non-superuser owner to inspect catalogs and test raw RLS.
	rawDB, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatalf("open raw non-superuser db: %v", err)
	}
	t.Cleanup(func() { _ = rawDB.Close() })

	for _, table := range []string{"contract_signatures", "contract_events"} {
		var rlsEnabled, rlsForced bool
		err := rawDB.QueryRowContext(ctx, `SELECT c.relrowsecurity, c.relforcerowsecurity
			FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND c.relname = $2`, schemaName, table).Scan(&rlsEnabled, &rlsForced)
		if err != nil {
			t.Fatalf("inspect pg_class for %s: %v", table, err)
		}
		if !rlsEnabled || !rlsForced {
			t.Fatalf("table %s RLS flags: relrowsecurity=%v relforcerowsecurity=%v, want true/true", table, rlsEnabled, rlsForced)
		}

		var withCheck sql.NullString
		err = rawDB.QueryRowContext(ctx, `SELECT p.polwithcheck::text
			FROM pg_policy p
			JOIN pg_class c ON c.oid = p.polrelid
			JOIN pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND c.relname = $2 AND p.polname = 'railgrid_workspace'`, schemaName, table).Scan(&withCheck)
		if err != nil {
			t.Fatalf("inspect pg_policy for %s: %v", table, err)
		}
		if !withCheck.Valid || strings.TrimSpace(withCheck.String) == "" {
			t.Fatalf("table %s missing WITH CHECK policy expression", table)
		}
	}

	// Unscoped SELECT (without railgrid.workspace set) must return 0 rows!
	var count int
	if err := rawDB.QueryRowContext(ctx, `SELECT count(*) FROM contract_events`).Scan(&count); err != nil {
		t.Fatalf("unscoped select: %v", err)
	}
	if count != 0 {
		t.Fatalf("expected 0 rows on unscoped SELECT, got %d", count)
	}

	// Cross-workspace INSERT while railgrid.workspace is ws-one must be rejected by WITH CHECK!
	tx, err := rawDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-one', true)`); err != nil {
		t.Fatalf("set_config: %v", err)
	}
	_, insertErr := tx.ExecContext(ctx, `INSERT INTO contract_events (workspace, id, agreement_uid, agreement_name, actor, event_type, detail)
		VALUES ('ws-two', 'evt-bad', 'uid-rls', 'rls-test', 'eve', 'created', 'cross-ws')`)
	if insertErr == nil {
		t.Fatal("expected cross-workspace INSERT to be rejected by forced RLS WITH CHECK policy")
	}
}
