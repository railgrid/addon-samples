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

package feedback_test

import (
	"math"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	feedbackv1alpha1 "github.com/railgrid/addon-samples/addons/feedback-board/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/feedback-board/feedback"
)

func TestPriorityScore(t *testing.T) {
	if got := feedback.PriorityScore(0, 0); got != 0 {
		t.Fatalf("expected 0, got %v", got)
	}
	// votes=3 -> 30, impact=400000 ($4k) -> sqrt(4)*5 = 10 -> 40.0
	if got := feedback.PriorityScore(3, 400000); math.Abs(got-40.0) > 1e-9 {
		t.Fatalf("expected 40.0, got %v", got)
	}
	if got := feedback.FormatPriorityScore(3, 400000); got != "40.0" {
		t.Fatalf("expected 40.0 formatted, got %q", got)
	}
	if got := feedback.PriorityScore(-2, -100); got != 0 {
		t.Fatalf("negative inputs should clamp to 0, got %v", got)
	}
}

func TestValidationAndSanitization(t *testing.T) {
	for _, s := range []string{"under-review", "planned", "in-progress", "shipped", "closed"} {
		if err := feedback.ValidateStatus(s); err != nil {
			t.Errorf("valid status %q rejected: %v", s, err)
		}
	}
	if err := feedback.ValidateStatus("archived"); err == nil {
		t.Error("expected invalid status to be rejected")
	}
	if err := feedback.ValidateChangelogCategory("improvement"); err != nil {
		t.Errorf("expected improvement category valid: %v", err)
	}
	if err := feedback.ValidateChangelogCategory("beta"); err == nil {
		t.Error("expected invalid category rejected")
	}
	if got := feedback.SanitizeSlug("  Enterprise SSO & SAML!  "); got != "enterprise-sso-saml" {
		t.Fatalf("unexpected slug: %q", got)
	}
	if err := feedback.ValidateVoteInput(feedback.Vote{RequestUID: "u1", VoterID: "v1", ARRCents: -1}); err == nil {
		t.Error("expected negative arrCents rejected")
	}
	if err := feedback.ValidateCommentInput(feedback.Comment{RequestUID: "u1", Author: "alice", Body: "   "}); err == nil {
		t.Error("expected blank comment body rejected")
	}
}

func TestBuildLeaderboardRoadmapAndBoardStats(t *testing.T) {
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	reqs := []feedbackv1alpha1.FeatureRequest{
		{
			ObjectMeta: metav1.ObjectMeta{Name: "sso", UID: types.UID("uid-sso"), CreationTimestamp: metav1.NewTime(t1)},
			Spec:       feedbackv1alpha1.FeatureRequestSpec{BoardRef: "security", Title: "SAML SSO", Status: "planned", Tags: []string{"auth", "enterprise"}},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "webhooks", UID: types.UID("uid-wh"), CreationTimestamp: metav1.NewTime(t2)},
			Spec:       feedbackv1alpha1.FeatureRequestSpec{BoardRef: "api", Title: "Signed Webhooks", Status: "in-progress", Category: "api"},
		},
		{
			ObjectMeta: metav1.ObjectMeta{Name: "dark-mode", UID: types.UID("uid-dm"), CreationTimestamp: metav1.NewTime(t3)},
			Spec:       feedbackv1alpha1.FeatureRequestSpec{BoardRef: "ux", Title: "Dark Mode", Status: "shipped", Description: "Theme toggle"},
		},
	}
	stats := map[string]feedback.RequestStats{
		"uid-sso": {VoteCount: 5, CommentCount: 2, ImpactARRCents: 10000000}, // $100k -> 50 + 50 = 100
		"uid-wh":  {VoteCount: 8, CommentCount: 1, ImpactARRCents: 1000000},  // $10k -> 80 + 15.8 = 95.8
		"uid-dm":  {VoteCount: 2, CommentCount: 0, ImpactARRCents: 0},        // 20
	}

	items, sum := feedback.BuildLeaderboard(reqs, stats, feedback.LeaderboardFilter{Sort: "priority"})
	if len(items) != 3 || items[0].Name != "sso" || items[1].Name != "webhooks" || items[2].Name != "dark-mode" {
		t.Fatalf("unexpected priority sort: %+v", items)
	}
	if sum.TotalRequests != 3 || sum.TotalVotes != 15 || sum.TotalImpactCents != 11000000 || sum.ShippedCount != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	byVotes, _ := feedback.BuildLeaderboard(reqs, stats, feedback.LeaderboardFilter{Sort: "votes"})
	if byVotes[0].Name != "webhooks" {
		t.Fatalf("expected webhooks first by votes, got %s", byVotes[0].Name)
	}
	byImpact, _ := feedback.BuildLeaderboard(reqs, stats, feedback.LeaderboardFilter{Sort: "impact"})
	if byImpact[0].Name != "sso" {
		t.Fatalf("expected sso first by impact, got %s", byImpact[0].Name)
	}
	byNewest, _ := feedback.BuildLeaderboard(reqs, stats, feedback.LeaderboardFilter{Sort: "newest"})
	if byNewest[0].Name != "dark-mode" {
		t.Fatalf("expected dark-mode first by newest, got %s", byNewest[0].Name)
	}
	filtered, _ := feedback.BuildLeaderboard(reqs, stats, feedback.LeaderboardFilter{Query: "enterprise"})
	if len(filtered) != 1 || filtered[0].Name != "sso" {
		t.Fatalf("expected query filter to match sso, got %+v", filtered)
	}

	bs := feedback.ComputeBoardStats("security", reqs, stats)
	if bs.RequestCount != 1 || bs.TotalVotes != 5 || bs.TotalImpactCents != 10000000 {
		t.Fatalf("unexpected board stats: %+v", bs)
	}

	entries := []feedbackv1alpha1.ChangelogEntry{
		{ObjectMeta: metav1.ObjectMeta{Name: "c1"}, Spec: feedbackv1alpha1.ChangelogEntrySpec{Title: "Old", Category: "fix", PublishedAt: &metav1.Time{Time: t1}}},
		{ObjectMeta: metav1.ObjectMeta{Name: "c2"}, Spec: feedbackv1alpha1.ChangelogEntrySpec{Title: "New", Category: "feature", PublishedAt: &metav1.Time{Time: t3}}},
	}
	rm := feedback.BuildRoadmap(reqs, stats, entries)
	if len(rm.Columns.Planned) != 1 || len(rm.Columns.InProgress) != 1 || len(rm.Columns.Shipped) != 1 {
		t.Fatalf("unexpected roadmap columns: %+v", rm.Columns)
	}
	if len(rm.Changelog) != 2 || rm.Changelog[0].Name != "c2" {
		t.Fatalf("expected newest changelog first, got %+v", rm.Changelog)
	}
}
