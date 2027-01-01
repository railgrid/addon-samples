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

package surveys_test

import (
	"database/sql"
	"encoding/csv"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	surveysv1alpha1 "github.com/railgrid/addon-samples/addons/surveys/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/surveys/migrations"
	"github.com/railgrid/addon-samples/addons/surveys/surveys"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func TestExactScoringMath(t *testing.T) {
	// NPS: 3 promoters, 1 passive, 2 detractors => ((3-2)/6)*100 = 16.666... => 17
	if got := surveys.ComputeScore(surveysv1alpha1.SurveyTypeNPS, 3, 1, 2); got != 17 {
		t.Fatalf("NPS score = %d, want 17", got)
	}
	// NPS all detractors => -100
	if got := surveys.ComputeScore(surveysv1alpha1.SurveyTypeNPS, 0, 0, 4); got != -100 {
		t.Fatalf("NPS all detractors = %d, want -100", got)
	}
	// NPS all promoters => 100
	if got := surveys.ComputeScore(surveysv1alpha1.SurveyTypeNPS, 5, 0, 0); got != 100 {
		t.Fatalf("NPS all promoters = %d, want 100", got)
	}
	// NPS empty => 0
	if got := surveys.ComputeScore(surveysv1alpha1.SurveyTypeNPS, 0, 0, 0); got != 0 {
		t.Fatalf("NPS empty = %d, want 0", got)
	}
	// CSAT: 3 positive, 1 neutral, 1 negative => (3/5)*100 = 60
	if got := surveys.ComputeScore(surveysv1alpha1.SurveyTypeCSAT, 3, 1, 1); got != 60 {
		t.Fatalf("CSAT score = %d, want 60", got)
	}
	// CES: 2 positive, 0 neutral, 1 negative => 66.666... => 67
	if got := surveys.ComputeScore(surveysv1alpha1.SurveyTypeCES, 2, 0, 1); got != 67 {
		t.Fatalf("CES score = %d, want 67", got)
	}
}

func TestValidateAndClassifyScore(t *testing.T) {
	tests := []struct {
		typ  surveysv1alpha1.SurveyType
		val  int
		want string
		ok   bool
	}{
		{surveysv1alpha1.SurveyTypeNPS, -1, "", false},
		{surveysv1alpha1.SurveyTypeNPS, 0, surveys.SentimentDetractor, true},
		{surveysv1alpha1.SurveyTypeNPS, 6, surveys.SentimentDetractor, true},
		{surveysv1alpha1.SurveyTypeNPS, 7, surveys.SentimentPassive, true},
		{surveysv1alpha1.SurveyTypeNPS, 8, surveys.SentimentPassive, true},
		{surveysv1alpha1.SurveyTypeNPS, 9, surveys.SentimentPromoter, true},
		{surveysv1alpha1.SurveyTypeNPS, 10, surveys.SentimentPromoter, true},
		{surveysv1alpha1.SurveyTypeNPS, 11, "", false},

		{surveysv1alpha1.SurveyTypeCSAT, 0, "", false},
		{surveysv1alpha1.SurveyTypeCSAT, 1, surveys.SentimentNegative, true},
		{surveysv1alpha1.SurveyTypeCSAT, 2, surveys.SentimentNegative, true},
		{surveysv1alpha1.SurveyTypeCSAT, 3, surveys.SentimentNeutral, true},
		{surveysv1alpha1.SurveyTypeCSAT, 4, surveys.SentimentPositive, true},
		{surveysv1alpha1.SurveyTypeCSAT, 5, surveys.SentimentPositive, true},
		{surveysv1alpha1.SurveyTypeCSAT, 6, "", false},

		{surveysv1alpha1.SurveyTypeCES, 0, "", false},
		{surveysv1alpha1.SurveyTypeCES, 1, surveys.SentimentNegative, true},
		{surveysv1alpha1.SurveyTypeCES, 3, surveys.SentimentNegative, true},
		{surveysv1alpha1.SurveyTypeCES, 4, surveys.SentimentNeutral, true},
		{surveysv1alpha1.SurveyTypeCES, 5, surveys.SentimentPositive, true},
		{surveysv1alpha1.SurveyTypeCES, 7, surveys.SentimentPositive, true},
		{surveysv1alpha1.SurveyTypeCES, 8, "", false},
	}

	for _, tc := range tests {
		got, err := surveys.ClassifyScore(tc.typ, tc.val)
		if tc.ok && err != nil {
			t.Errorf("ClassifyScore(%s, %d) unexpected error: %v", tc.typ, tc.val, err)
		}
		if !tc.ok && err == nil {
			t.Errorf("ClassifyScore(%s, %d) expected error, got %q", tc.typ, tc.val, got)
		}
		if tc.ok && got != tc.want {
			t.Errorf("ClassifyScore(%s, %d) = %q, want %q", tc.typ, tc.val, got, tc.want)
		}
	}
}

func TestSummarySegmentsThemesTrend(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	rows := []surveys.Response{
		{Score: 10, Sentiment: surveys.SentimentPromoter, Segment: "enterprise", Tags: []string{"Speed", "support"}, RespondedAt: now},
		{Score: 9, Sentiment: surveys.SentimentPromoter, Segment: "enterprise", Tags: []string{"speed"}, RespondedAt: now.AddDate(0, 0, -1)},
		{Score: 7, Sentiment: surveys.SentimentPassive, Segment: "smb", Tags: []string{"pricing"}, RespondedAt: now.AddDate(0, 0, -1)},
		{Score: 4, Sentiment: surveys.SentimentDetractor, Segment: "self-serve", Tags: []string{"onboarding", "Speed"}, RespondedAt: now.AddDate(0, 0, -3)},
	}
	summary := surveys.ComputeSummary(surveysv1alpha1.SurveyTypeNPS, rows, now)
	if summary.ResponseCount != 4 {
		t.Fatalf("ResponseCount = %d, want 4", summary.ResponseCount)
	}
	if summary.Score != 25 { // (2-1)/4*100 = 25
		t.Fatalf("Score = %d, want 25", summary.Score)
	}
	if len(summary.Distribution) != 11 {
		t.Fatalf("Distribution len = %d, want 11", len(summary.Distribution))
	}
	if summary.Distribution[10].Count != 1 || summary.Distribution[10].Pct != 25 {
		t.Fatalf("bucket 10 = %+v, want count=1 pct=25", summary.Distribution[10])
	}
	if len(summary.Segments) != 3 || summary.Segments[0].Segment != "enterprise" || summary.Segments[0].Score != 100 {
		t.Fatalf("Segments = %+v", summary.Segments)
	}
	if len(summary.Themes) == 0 || summary.Themes[0].Tag != "speed" || summary.Themes[0].Count != 3 {
		t.Fatalf("Themes = %+v, want speed=3 first", summary.Themes)
	}
	if len(summary.Trend) != 14 {
		t.Fatalf("Trend len = %d, want 14", len(summary.Trend))
	}
	if summary.Trend[13].Date != "2026-12-29" || summary.Trend[13].ResponseCount != 1 || summary.Trend[13].Score != 100 {
		t.Fatalf("latest trend point = %+v", summary.Trend[13])
	}
}

func TestExportCSV(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	data, err := surveys.ExportCSV([]surveys.Response{
		{
			ID:          "resp-1",
			SurveyName:  "q4-nps",
			CampaignRef: "inapp-q4",
			Respondent:  "alice@example.com",
			Segment:     "enterprise",
			Score:       10,
			Sentiment:   surveys.SentimentPromoter,
			Tags:        []string{"speed", "ux"},
			Comment:     `Loved it, "super fast"`,
			Source:      surveys.SourceConsole,
			RespondedAt: now,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(strings.NewReader(string(data))).ReadAll()
	if err != nil {
		t.Fatalf("invalid RFC-4180 CSV: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("expected header + 1 row, got %d rows", len(records))
	}
	if records[1][7] != "speed|ux" || records[1][8] != `Loved it, "super fast"` {
		t.Fatalf("unexpected CSV record: %#v", records[1])
	}
}

func TestStoreCRUDIsolationAndCleanup(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()
	wsA, wsB := db.Workspace("ws-alpha"), db.Workspace("ws-beta")

	r1, err := surveys.InsertResponse(ctx, wsA, surveysv1alpha1.SurveyTypeNPS, surveys.Response{
		SurveyUID:   "uid-nps-1",
		SurveyName:  "q4-nps",
		CampaignRef: "camp-email",
		Respondent:  "alice@acme.test",
		Segment:     "enterprise",
		Score:       10,
		Comment:     "Onboarding was effortless.",
		Tags:        []string{"Onboarding", "speed"},
		Source:      surveys.SourceConsole,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = surveys.InsertResponse(ctx, wsA, surveysv1alpha1.SurveyTypeNPS, surveys.Response{
		SurveyUID:   "uid-nps-1",
		SurveyName:  "q4-nps",
		CampaignRef: "camp-email",
		Respondent:  "bob@smb.test",
		Segment:     "smb",
		Score:       6,
		Comment:     "Pricing tier felt steep.",
		Tags:        []string{"pricing"},
		Source:      surveys.SourceMCP,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = surveys.InsertResponse(ctx, wsB, surveysv1alpha1.SurveyTypeNPS, surveys.Response{
		SurveyUID:  "uid-nps-1",
		SurveyName: "q4-nps",
		Respondent: "eve@other.test",
		Segment:    "enterprise",
		Score:      1,
		Comment:    "Should never leak to ws-alpha.",
		Source:     surveys.SourceAPI,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Cross-workspace isolation.
	listA, err := surveys.ListResponses(ctx, wsA, surveys.Filter{SurveyUID: "uid-nps-1"})
	if err != nil || len(listA) != 2 {
		t.Fatalf("wsA responses = %d, err=%v; want 2", len(listA), err)
	}
	filtered, err := surveys.ListResponses(ctx, wsA, surveys.Filter{Tag: "onboarding", Query: "effortless"})
	if err != nil || len(filtered) != 1 || filtered[0].ID != r1.ID {
		t.Fatalf("filtered wsA = %+v, err=%v", filtered, err)
	}

	// Tag update.
	updated, err := surveys.UpdateResponseTags(ctx, wsA, "uid-nps-1", r1.ID, []string{"Champion", "onboarding", "speed"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(updated.Tags, ",") != "champion,onboarding,speed" {
		t.Fatalf("updated tags = %v", updated.Tags)
	}
	// Cross-workspace tag update must fail with ErrNotFound.
	if _, err := surveys.UpdateResponseTags(ctx, wsB, "uid-nps-1", r1.ID, []string{"hijack"}); err != surveys.ErrNotFound {
		t.Fatalf("cross-workspace UpdateResponseTags err = %v, want ErrNotFound", err)
	}

	// Survey & campaign rollups: (1 promoter, 0 passive, 1 detractor) => 0 NPS.
	rollup, err := surveys.SummarizeSurvey(ctx, wsA, "uid-nps-1", surveysv1alpha1.SurveyTypeNPS)
	if err != nil || rollup.ResponseCount != 2 || rollup.Score != 0 {
		t.Fatalf("rollup = %+v, err=%v", rollup, err)
	}
	campRollup, err := surveys.SummarizeCampaign(ctx, wsA, "uid-nps-1", "camp-email", surveysv1alpha1.SurveyTypeNPS)
	if err != nil || campRollup.ResponseCount != 2 {
		t.Fatalf("campaign rollup = %+v, err=%v", campRollup, err)
	}

	// Finalizer cleanup deletes only wsA's rows.
	if err := surveys.DeleteSurveyRows(ctx, wsA, "uid-nps-1"); err != nil {
		t.Fatal(err)
	}
	afterA, err := surveys.ListResponses(ctx, wsA, surveys.Filter{SurveyUID: "uid-nps-1"})
	if err != nil || len(afterA) != 0 {
		t.Fatalf("wsA after delete = %d, err=%v", len(afterA), err)
	}
	afterB, err := surveys.ListResponses(ctx, wsB, surveys.Filter{SurveyUID: "uid-nps-1"})
	if err != nil || len(afterB) != 1 {
		t.Fatalf("wsB after wsA delete = %d, err=%v", len(afterB), err)
	}
}

func TestForcedRowLevelSecurityNonSuperuser(t *testing.T) {
	dsn := databasetest.URLAs(t, "surveys_rls_user")
	ctx := t.Context()

	db, err := database.Open(ctx, database.Options{URL: dsn, Migrations: migrations.Files()})
	if err != nil {
		t.Fatalf("database.Open as non-superuser failed: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Seed rows through workspace-scoped handles.
	if _, err := surveys.InsertResponse(ctx, db.Workspace("ws-one"), surveysv1alpha1.SurveyTypeCSAT, surveys.Response{
		SurveyUID:  "uid-1",
		SurveyName: "csat-1",
		Segment:    "enterprise",
		Score:      5,
		Comment:    "Great!",
	}); err != nil {
		t.Fatal(err)
	}

	// Inspect raw pg_class flags and policy definitions as the non-superuser.
	raw, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()

	var relRLS, relForceRLS bool
	if err := raw.QueryRowContext(ctx, `SELECT relrowsecurity, relforcerowsecurity FROM pg_class WHERE oid = 'survey_responses'::regclass`).Scan(&relRLS, &relForceRLS); err != nil {
		t.Fatalf("checking pg_class RLS flags: %v", err)
	}
	if !relRLS || !relForceRLS {
		t.Fatalf("expected relrowsecurity=true and relforcerowsecurity=true, got %v, %v", relRLS, relForceRLS)
	}

	var qual, withCheck sql.NullString
	if err := raw.QueryRowContext(ctx, `SELECT qual, with_check FROM pg_policies WHERE tablename = 'survey_responses' AND schemaname = current_schema() LIMIT 1`).Scan(&qual, &withCheck); err != nil {
		t.Fatalf("checking pg_policies: %v", err)
	}
	if !withCheck.Valid || !strings.Contains(withCheck.String, "railgrid.workspace") {
		t.Fatalf("expected WITH CHECK policy referencing railgrid.workspace, got qual=%q with_check=%q", qual.String, withCheck.String)
	}

	// Unscoped SELECT returns 0 rows.
	var count int
	if err := raw.QueryRowContext(ctx, `SELECT COUNT(*) FROM survey_responses`).Scan(&count); err != nil {
		t.Fatalf("unscoped select failed: %v", err)
	}
	if count != 0 {
		t.Fatalf("unscoped SELECT returned %d rows, want 0", count)
	}

	// Cross-workspace INSERT is rejected by RLS WITH CHECK.
	tx, err := raw.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `SELECT set_config('railgrid.workspace', 'ws-two', true)`); err != nil {
		t.Fatal(err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO survey_responses (workspace, id, survey_uid, survey_name, score, sentiment) VALUES ('ws-one', 'bad-id', 'uid-1', 'csat-1', 5, 'positive')`)
	if err == nil {
		t.Fatal("expected cross-workspace INSERT to be rejected by RLS WITH CHECK, but it succeeded")
	}
}
