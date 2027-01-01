/*
Copyright 2026 The Railgrid Contrib Authors.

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

package main

import (
	"errors"
	"testing"

	"github.com/railgrid/addon-samples/addons/vendors/assessments"
	"github.com/railgrid/addon-samples/addons/vendors/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

func TestTheAddonInstalls(t *testing.T) {
	if _, err := definition(database.New(database.Options{Migrations: migrations.Files()})).Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
	if err := database.CheckMigrations(migrations.Files()); err != nil {
		t.Fatalf("the database would not migrate: %v", err)
	}
}

func TestCompleteReviewCriticalFindingGuard(t *testing.T) {
	withCritical := assessments.ReviewSummary{
		AssessmentCount:         8,
		PassedCount:             6,
		FailedCount:             2,
		OpenFindingsCount:       2,
		OpenCriticalFailedCount: 1,
		ComplianceBps:           7500,
	}

	// Approving without overrideReason must be blocked with errCriticalFindingsOpen.
	if err := EvaluateCompleteReviewDecision("approved", withCritical, ""); !errors.Is(err, errCriticalFindingsOpen) {
		t.Fatalf("expected errCriticalFindingsOpen when approving with open critical finding, got %v", err)
	}
	if err := EvaluateCompleteReviewDecision("approved", withCritical, "   "); !errors.Is(err, errCriticalFindingsOpen) {
		t.Fatalf("expected errCriticalFindingsOpen for whitespace overrideReason, got %v", err)
	}

	// Conditional, rejected, or explicit overrideReason are allowed.
	if err := EvaluateCompleteReviewDecision("conditional", withCritical, ""); err != nil {
		t.Fatalf("conditional approval should be allowed: %v", err)
	}
	if err := EvaluateCompleteReviewDecision("rejected", withCritical, ""); err != nil {
		t.Fatalf("rejection should be allowed: %v", err)
	}
	if err := EvaluateCompleteReviewDecision("approved", withCritical, "Accepted by CISO for 30 days"); err != nil {
		t.Fatalf("approval with overrideReason should be allowed: %v", err)
	}

	// Clean summary approves without overrideReason.
	clean := assessments.ReviewSummary{
		AssessmentCount:         8,
		PassedCount:             8,
		OpenCriticalFailedCount: 0,
		ComplianceBps:           10000,
	}
	if err := EvaluateCompleteReviewDecision("approved", clean, ""); err != nil {
		t.Fatalf("clean approval should succeed: %v", err)
	}

	// Invalid status fails with errBadInput.
	if err := EvaluateCompleteReviewDecision("unknown", clean, ""); !errors.Is(err, errBadInput) {
		t.Fatalf("expected errBadInput for invalid status, got %v", err)
	}
}
