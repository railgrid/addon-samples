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

package crm_test

import (
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/crm/crm"
	"github.com/railgrid/addon-samples/addons/crm/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func intPtr(v int) *int { return &v }

func TestValidateStageTransition(t *testing.T) {
	if err := crm.ValidateStageTransition(crm.StageLead, crm.StageQualified, ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := crm.ValidateStageTransition(crm.StageProposal, crm.StageProposal, ""); err == nil {
		t.Fatal("expected error for same-stage transition")
	}
	if err := crm.ValidateStageTransition(crm.StageNegotiation, crm.StageClosedLost, "  "); err == nil {
		t.Fatal("expected error when lossReason missing for closed-lost")
	}
	if err := crm.ValidateStageTransition(crm.StageNegotiation, crm.StageClosedLost, "Chose incumbent"); err != nil {
		t.Fatalf("unexpected error with lossReason: %v", err)
	}
	if err := crm.ValidateStageTransition(crm.StageLead, "bogus", ""); err == nil {
		t.Fatal("expected error for unknown stage")
	}
}

func TestComputePipelineAndAccountMetrics(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	entered3d := metav1.NewTime(now.Add(-72 * time.Hour))
	deals := []crmv1alpha1.Deal{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "d1", UID: types.UID("uid-d1")},
			Spec:       crmv1alpha1.DealSpec{AccountRef: "acme", DisplayName: "Acme Core", AmountCents: 100_000_00, Stage: crm.StageProposal}, // default 50%
			Status:     crmv1alpha1.DealStatus{StageEnteredAt: &entered3d},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "d2", UID: types.UID("uid-d2")},
			Spec:       crmv1alpha1.DealSpec{AccountRef: "acme", DisplayName: "Acme Expansion", AmountCents: 40_000_00, Stage: crm.StageNegotiation, Probability: intPtr(80)},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "d3", UID: types.UID("uid-d3")},
			Spec:       crmv1alpha1.DealSpec{AccountRef: "acme", DisplayName: "Acme Starter", AmountCents: 20_000_00, Stage: crm.StageClosedWon},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "d4", UID: types.UID("uid-d4")},
			Spec:       crmv1alpha1.DealSpec{AccountRef: "beta", DisplayName: "Beta Pilot", AmountCents: 15_000_00, Stage: crm.StageClosedLost, LossReason: "No budget"},
		},
	}
	contacts := []crmv1alpha1.Contact{
		{ObjectMeta: metav1.ObjectMeta{Name: "c1"}, Spec: crmv1alpha1.ContactSpec{AccountRef: "acme", FullName: "Jane Doe"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "c2"}, Spec: crmv1alpha1.ContactSpec{AccountRef: "beta", FullName: "Bob Lee"}},
	}

	m := crm.ComputeAccountMetrics("acme", deals, contacts)
	if m.DealCount != 3 || m.ContactCount != 1 || m.OpenPipelineCents != 140_000_00 || m.WonRevenueCents != 20_000_00 {
		t.Fatalf("unexpected account metrics: %+v", m)
	}
	if len(m.DealUIDs) != 3 {
		t.Fatalf("expected 3 deal UIDs, got %v", m.DealUIDs)
	}

	p := crm.ComputePipelineSummary(deals, map[string]string{"acme": "Acme Cloud"}, now)
	if p.OpenDealCount != 2 || p.WonDealCount != 1 || p.LostDealCount != 1 {
		t.Fatalf("unexpected counts: %+v", p)
	}
	if p.OpenPipelineCents != 140_000_00 {
		t.Fatalf("open pipeline = %d, want 14000000", p.OpenPipelineCents)
	}
	if p.WeightedPipelineCents != 82_000_00 {
		t.Fatalf("weighted pipeline = %d, want 8200000", p.WeightedPipelineCents)
	}
	if p.WinRate != 50.0 {
		t.Fatalf("win rate = %v, want 50.0", p.WinRate)
	}
	if len(p.Stages) != len(crm.Stages) {
		t.Fatalf("stages = %d, want %d", len(p.Stages), len(crm.Stages))
	}
	if p.Stages[2].Deals[0].DaysInStage != 3 || p.Stages[2].Deals[0].AccountDisplay != "Acme Cloud" {
		t.Fatalf("unexpected proposal card: %+v", p.Stages[2].Deals[0])
	}
}

func TestForecastFunnelRottenAndMarkdownBuilders(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	staleEntered := metav1.NewTime(now.Add(-20 * 24 * time.Hour))
	freshEntered := metav1.NewTime(now.Add(-3 * 24 * time.Hour))
	deals := []crmv1alpha1.Deal{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "d-lead", UID: types.UID("u1")},
			Spec: crmv1alpha1.DealSpec{
				AccountRef:        "acme",
				DisplayName:       "Inbound Starter",
				AmountCents:       20_000_00,
				Stage:             crm.StageLead,
				ExpectedCloseDate: "2027-01-20",
			},
			Status: crmv1alpha1.DealStatus{StageEnteredAt: &staleEntered}, // 20d >= 14d => rotten
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "d-prop", UID: types.UID("u2")},
			Spec: crmv1alpha1.DealSpec{
				AccountRef:        "acme",
				DisplayName:       "Mid Expansion",
				AmountCents:       100_000_00,
				Stage:             crm.StageProposal,
				Probability:       intPtr(60),
				ExpectedCloseDate: "2026-12-28",
			},
			Status: crmv1alpha1.DealStatus{StageEnteredAt: &freshEntered},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "d-neg", UID: types.UID("u3")},
			Spec: crmv1alpha1.DealSpec{
				AccountRef:        "acme",
				DisplayName:       "Enterprise Renewal",
				AmountCents:       80_000_00,
				Stage:             crm.StageNegotiation,
				Probability:       intPtr(80),
				ExpectedCloseDate: "2026-12-30",
			},
			Status: crmv1alpha1.DealStatus{StageEnteredAt: &staleEntered}, // 20d >= 14d => rotten
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "d-won", UID: types.UID("u4")},
			Spec: crmv1alpha1.DealSpec{
				AccountRef:        "acme",
				DisplayName:       "Core Platform",
				AmountCents:       50_000_00,
				Stage:             crm.StageClosedWon,
				ExpectedCloseDate: "2026-12-05",
			},
			Status: crmv1alpha1.DealStatus{StageEnteredAt: &staleEntered}, // closed => never rotten
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "d-unsched", UID: types.UID("u5")},
			Spec: crmv1alpha1.DealSpec{
				AccountRef:  "acme",
				DisplayName: "Unscheduled Deal",
				AmountCents: 10_000_00,
				Stage:       crm.StageQualified,
			},
		},
	}

	p := crm.ComputePipelineSummary(deals, map[string]string{"acme": "Acme Cloud"}, now)
	if p.RottenDealCount != 2 {
		t.Fatalf("rottenDealCount = %d, want 2", p.RottenDealCount)
	}
	if len(p.ForecastByMonth) != 3 {
		t.Fatalf("forecastByMonth len = %d, want 3 (%+v)", len(p.ForecastByMonth), p.ForecastByMonth)
	}
	if p.ForecastByMonth[0].Month != "2026-12" || !p.ForecastByMonth[0].IsCurrentMonth {
		t.Fatalf("expected 2026-12 as current month first, got %+v", p.ForecastByMonth[0])
	}
	if p.ForecastByMonth[0].TotalCents != 180_000_00 || p.ForecastByMonth[0].WeightedCents != 124_000_00 || p.ForecastByMonth[0].WonCents != 50_000_00 {
		t.Fatalf("unexpected Dec 2026 forecast: %+v", p.ForecastByMonth[0])
	}
	if p.ForecastByMonth[2].Month != "unscheduled" {
		t.Fatalf("expected unscheduled bucket last, got %+v", p.ForecastByMonth[2])
	}
	if len(p.WinRateFunnel) != 5 {
		t.Fatalf("winRateFunnel len = %d, want 5", len(p.WinRateFunnel))
	}
	// Cumulative counts: lead=5, qualified=4, proposal=3, negotiation=2, closed-won=1
	if p.WinRateFunnel[0].CumulativeCount != 5 || p.WinRateFunnel[1].CumulativeCount != 4 || p.WinRateFunnel[1].ConversionRate != 80.0 {
		t.Fatalf("unexpected funnel: %+v", p.WinRateFunnel)
	}
	if p.WinRateFunnel[4].CumulativeCount != 1 || p.WinRateFunnel[4].ConversionRate != 50.0 {
		t.Fatalf("unexpected closed-won funnel step: %+v", p.WinRateFunnel[4])
	}

	acct := crmv1alpha1.Account{
		ObjectMeta: metav1.ObjectMeta{Name: "acme"},
		Spec:       crmv1alpha1.AccountSpec{DisplayName: "Acme Cloud", Tier: "enterprise", ArrCents: 240_000_00, Domain: "acme.io"},
	}
	contacts := []crmv1alpha1.Contact{
		{ObjectMeta: metav1.ObjectMeta{Name: "maya"}, Spec: crmv1alpha1.ContactSpec{AccountRef: "acme", FullName: "Maya Patel", Role: "champion", Email: "maya@acme.io"}},
	}
	acts := []crm.Activity{
		{EntityKind: crm.EntityKindDeal, EntityName: "d-neg", ActivityType: crm.ActivityCall, Subject: "Legal call", Actor: "alice", OccurredAt: now},
	}

	brief := crm.BuildDealBriefMarkdown(deals[2], &acct, contacts, acts, now)
	if brief == "" || !containsAll(brief, "Enterprise Renewal", "Acme Cloud", "Stale deal", "Maya Patel", "Legal call") {
		t.Fatalf("deal brief missing expected sections:\n%s", brief)
	}
	qbr := crm.BuildAccountQBRMarkdown(acct, deals, contacts, acts, now)
	if qbr == "" || !containsAll(qbr, "Executive QBR: Acme Cloud", "$240,000", "Enterprise Renewal", "Maya Patel", "QBR Discussion Agenda") {
		t.Fatalf("qbr doc missing expected sections:\n%s", qbr)
	}
}

func containsAll(haystack string, needles ...string) bool {
	for _, n := range needles {
		if len(haystack) == 0 || !stringsContains(haystack, n) {
			return false
		}
	}
	return true
}

func stringsContains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestFilterSearchMatches(t *testing.T) {
	accounts := []crmv1alpha1.Account{
		{ObjectMeta: metav1.ObjectMeta{Name: "acme"}, Spec: crmv1alpha1.AccountSpec{DisplayName: "Acme Cloud", Industry: "Infrastructure", Tier: "enterprise"}},
		{ObjectMeta: metav1.ObjectMeta{Name: "cobalt"}, Spec: crmv1alpha1.AccountSpec{DisplayName: "Cobalt Robotics", Industry: "Manufacturing", Tier: "mid-market"}},
	}
	contacts := []crmv1alpha1.Contact{
		{ObjectMeta: metav1.ObjectMeta{Name: "elena"}, Spec: crmv1alpha1.ContactSpec{AccountRef: "acme", FullName: "Elena Rostova", Email: "elena@acme.io", Role: "champion"}},
	}
	deals := []crmv1alpha1.Deal{
		{ObjectMeta: metav1.ObjectMeta{Name: "acme-q1"}, Spec: crmv1alpha1.DealSpec{AccountRef: "acme", DisplayName: "Acme Enterprise Expansion", Stage: crm.StageProposal}},
	}
	res := crm.FilterSearchMatches("acme", accounts, contacts, deals, 10)
	if len(res.Accounts) != 1 || len(res.Contacts) != 1 || len(res.Deals) != 1 {
		t.Fatalf("expected 1 hit per kind, got %+v", res)
	}
	none := crm.FilterSearchMatches("robotics", accounts, contacts, deals, 10)
	if len(none.Accounts) != 1 || len(none.Contacts) != 0 || len(none.Deals) != 0 {
		t.Fatalf("unexpected robotics search: %+v", none)
	}
}

// TestActivitiesPostgres verifies migrations, CRUD, filtering, search,
// rollup counts, strict multi-workspace isolation (including the same entity
// UID in two workspaces), and finalizer cleanup against real Postgres.
func TestActivitiesPostgres(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsAlpha := db.Workspace("ws-alpha")
	wsBeta := db.Workspace("ws-beta")

	base := time.Date(2026, 12, 10, 15, 0, 0, 0, time.UTC)
	a1, err := crm.LogActivity(ctx, wsAlpha, crm.Activity{
		EntityKind:   crm.EntityKindAccount,
		EntityUID:    "uid-acct-1",
		EntityName:   "acme-cloud",
		ActivityType: crm.ActivityCall,
		Subject:      "Executive intro call",
		Body:         "Discussed Q1 rollout across three regions.",
		Actor:        "alice@company.io",
		OccurredAt:   base,
	})
	if err != nil {
		t.Fatalf("log a1: %v", err)
	}
	if _, err := crm.LogActivity(ctx, wsAlpha, crm.Activity{
		EntityKind:   crm.EntityKindDeal,
		EntityUID:    "uid-deal-1",
		EntityName:   "acme-platform",
		ActivityType: crm.ActivityStageChange,
		Subject:      "Stage changed: qualified → proposal",
		Body:         "Sent security questionnaire and pricing deck.",
		Actor:        "alice@company.io",
		OccurredAt:   base.Add(2 * time.Hour),
	}); err != nil {
		t.Fatalf("log deal activity: %v", err)
	}
	if _, err := crm.LogActivity(ctx, wsAlpha, crm.Activity{
		EntityKind:   crm.EntityKindDeal,
		EntityUID:    "uid-deal-2",
		EntityName:   "northstar-pilot",
		ActivityType: crm.ActivityEmail,
		Subject:      "Follow-up benchmark results",
		Body:         "Shared latency numbers.",
		Actor:        "bob@company.io",
		OccurredAt:   base.Add(time.Hour),
	}); err != nil {
		t.Fatalf("log deal2 activity: %v", err)
	}
	// Same entity UID in a second workspace must remain strictly isolated.
	if _, err := crm.LogActivity(ctx, wsBeta, crm.Activity{
		EntityKind:   crm.EntityKindAccount,
		EntityUID:    "uid-acct-1",
		EntityName:   "beta-secret-corp",
		ActivityType: crm.ActivityNote,
		Subject:      "Confidential Beta Note",
		Body:         "Do not leak to ws-alpha.",
		Actor:        "mallory@beta.io",
		OccurredAt:   base.Add(3 * time.Hour),
	}); err != nil {
		t.Fatalf("log beta activity: %v", err)
	}

	// List all in ws-alpha (newest first, never includes ws-beta).
	alphaAll, err := crm.ListActivities(ctx, wsAlpha, crm.ActivityFilter{Limit: 10})
	if err != nil {
		t.Fatalf("list alpha: %v", err)
	}
	if len(alphaAll) != 3 {
		t.Fatalf("alpha count = %d, want 3", len(alphaAll))
	}
	if alphaAll[0].EntityName != "acme-platform" || alphaAll[2].ID != a1.ID {
		t.Fatalf("unexpected ordering: %+v", alphaAll)
	}

	// Filter by type.
	calls, err := crm.ListActivities(ctx, wsAlpha, crm.ActivityFilter{ActivityType: crm.ActivityCall})
	if err != nil || len(calls) != 1 || calls[0].Subject != "Executive intro call" {
		t.Fatalf("call filter: %+v, %v", calls, err)
	}

	// Filter by AllowedKinds.
	onlyAccounts, err := crm.ListActivities(ctx, wsAlpha, crm.ActivityFilter{AllowedKinds: []string{crm.EntityKindAccount}})
	if err != nil || len(onlyAccounts) != 1 || onlyAccounts[0].EntityName != "acme-cloud" {
		t.Fatalf("allowedKinds filter: %+v, %v", onlyAccounts, err)
	}

	// Search must not leak ws-beta rows.
	hits, err := crm.SearchActivities(ctx, wsAlpha, "Confidential", nil, 10)
	if err != nil || len(hits) != 0 {
		t.Fatalf("workspace leak detected: %+v, %v", hits, err)
	}
	hits, err = crm.SearchActivities(ctx, wsAlpha, "security", nil, 10)
	if err != nil || len(hits) != 1 || hits[0].EntityName != "acme-platform" {
		t.Fatalf("search security: %+v, %v", hits, err)
	}

	// Account rollup counts both Account activity and its Deal's activity.
	count, last, err := crm.CountAccountActivities(ctx, wsAlpha, "uid-acct-1", []string{"uid-deal-1"})
	if err != nil || count != 2 || last == nil || !last.Equal(base.Add(2*time.Hour)) {
		t.Fatalf("account rollup: count=%d last=%v err=%v", count, last, err)
	}

	// Finalizer cleanup on ws-alpha Account deletes only ws-alpha rows for uid-acct-1.
	if err := crm.DeleteEntityActivities(ctx, wsAlpha, crm.EntityKindAccount, "uid-acct-1"); err != nil {
		t.Fatalf("delete alpha account: %v", err)
	}
	if n, _, err := crm.CountActivities(ctx, wsAlpha, crm.EntityKindAccount, "uid-acct-1"); err != nil || n != 0 {
		t.Fatalf("alpha account after delete: n=%d err=%v", n, err)
	}
	if n, _, err := crm.CountActivities(ctx, wsBeta, crm.EntityKindAccount, "uid-acct-1"); err != nil || n != 1 {
		t.Fatalf("beta account must survive alpha delete: n=%d err=%v", n, err)
	}

	// Finalizer cleanup on Deal deletes only that Deal's activities.
	if err := crm.DeleteEntityActivities(ctx, wsAlpha, crm.EntityKindDeal, "uid-deal-1"); err != nil {
		t.Fatalf("delete alpha deal-1: %v", err)
	}
	remaining, err := crm.ListActivities(ctx, wsAlpha, crm.ActivityFilter{})
	if err != nil || len(remaining) != 1 || remaining[0].EntityName != "northstar-pilot" {
		t.Fatalf("alpha remaining: %+v, %v", remaining, err)
	}
}

// TestRowLevelSecurity verifies non-superuser Postgres role enforces RLS isolation.
func TestRowLevelSecurity(t *testing.T) {
	url := databasetest.URLAs(t, "crm_rls_user")
	db, err := database.Open(t.Context(), database.Options{URL: url, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("open non-superuser db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx := t.Context()
	if _, err := crm.LogActivity(ctx, db.Workspace("ws-one"), crm.Activity{
		EntityKind:   crm.EntityKindAccount,
		EntityUID:    "u1",
		EntityName:   "one-corp",
		ActivityType: crm.ActivityNote,
		Subject:      "WS One secret",
	}); err != nil {
		t.Fatalf("log ws-one: %v", err)
	}
	if _, err := crm.LogActivity(ctx, db.Workspace("ws-two"), crm.Activity{
		EntityKind:   crm.EntityKindAccount,
		EntityUID:    "u2",
		EntityName:   "two-corp",
		ActivityType: crm.ActivityNote,
		Subject:      "WS Two note",
	}); err != nil {
		t.Fatalf("log ws-two: %v", err)
	}
	rows, err := crm.ListActivities(ctx, db.Workspace("ws-one"), crm.ActivityFilter{})
	if err != nil || len(rows) != 1 || rows[0].EntityName != "one-corp" {
		t.Fatalf("RLS ws-one: %+v, %v", rows, err)
	}
	rows2, err := crm.ListActivities(ctx, db.Workspace("ws-two"), crm.ActivityFilter{})
	if err != nil || len(rows2) != 1 || rows2[0].EntityName != "two-corp" {
		t.Fatalf("RLS ws-two: %+v, %v", rows2, err)
	}
}
