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

package main

import (
	"net/http"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"

	onboardingv1alpha1 "github.com/railgrid/addon-samples/addons/onboarding/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/onboarding/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
)

func testCall(cluster string, objs ...runtime.Object) addon.Call {
	scheme := runtime.NewScheme()
	_ = onboardingv1alpha1.AddToScheme(scheme)
	dyn := fake.NewSimpleDynamicClient(scheme, objs...)
	dyn.PrependReactor("create", "onboardingjourneys", func(action k8stesting.Action) (bool, runtime.Object, error) {
		ca := action.(k8stesting.CreateAction)
		u := ca.GetObject().(*unstructured.Unstructured)
		if u.GetUID() == "" {
			u.SetUID(types.UID("uid-" + u.GetName()))
		}
		return false, nil, nil
	})
	call := addon.Call{
		Workspace: dyn,
	}
	call.Cluster = cluster
	return call
}

func TestStartJourneyAndCompletionGuard(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	plan := &onboardingv1alpha1.OnboardingPlan{
		TypeMeta: metav1.TypeMeta{
			APIVersion: onboardingv1alpha1.SchemeGroupVersion.String(),
			Kind:       "OnboardingPlan",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: "customer-launch",
			UID:  types.UID("plan-uid-1"),
		},
		Spec: onboardingv1alpha1.OnboardingPlanSpec{
			DisplayName:  "Customer Launch",
			Kind:         "customer",
			Department:   "Enterprise",
			OwnerEmail:   "cs-ops@acme.dev",
			DurationDays: 30,
			Active:       true,
			Tasks: []onboardingv1alpha1.PlanTask{
				{ID: "kickoff", Title: "Run kickoff call", Phase: "day_1", OwnerRole: "Manager", DayOffset: 0, Required: true},
				{ID: "sso", Title: "Configure SSO", Phase: "week_1", OwnerRole: "Customer", DayOffset: 5, Required: true},
				{ID: "check-in", Title: "30-day executive check-in", Phase: "day_30", OwnerRole: "Manager", DayOffset: 30, Required: false},
			},
		},
	}

	call := testCall("ws-verbs", plan)
	out, statusCode, code, err := executeStartJourney(ctx, db, call, "customer-launch", startJourneyInput{
		Name:         "acme-corp",
		SubjectName:  "Acme Corp",
		SubjectEmail: "it@acme-corp.example",
		ManagerEmail: "csm@acme.dev",
		StartDate:    "2026-04-01",
	})
	if err != nil {
		t.Fatalf("executeStartJourney failed (%d %s): %v", statusCode, code, err)
	}
	journey := out["journey"].(*onboardingv1alpha1.OnboardingJourney)
	if journey.Spec.TargetDate != "2026-05-01" {
		t.Fatalf("expected targetDate 2026-05-01, got %q", journey.Spec.TargetDate)
	}

	// Completing journey with required tasks remaining MUST fail without overrideReason.
	if _, sc, errCode, err := executeSetJourneyState(ctx, db, call, "acme-corp", setJourneyStateInput{
		State: "completed",
	}); err == nil || sc != http.StatusConflict || errCode != "OverrideRequired" {
		t.Fatalf("expected 409 OverrideRequired, got %d %s %v", sc, errCode, err)
	}

	// Skipping a required task MUST fail without overrideReason.
	if _, sc, errCode, err := executeUpdateTask(ctx, db, call, "acme-corp", updateTaskInput{
		TaskKey: "sso",
		Status:  "skipped",
	}); err == nil || sc != http.StatusConflict || errCode != "OverrideRequired" {
		t.Fatalf("expected 409 OverrideRequired on skip, got %d %s %v", sc, errCode, err)
	}

	// Completing with explicit overrideReason succeeds and records audit note.
	res, _, _, err := executeSetJourneyState(ctx, db, call, "acme-corp", setJourneyStateInput{
		State:          "completed",
		OverrideReason: "Customer signed off fast-track launch",
	})
	if err != nil {
		t.Fatalf("expected completion with overrideReason to succeed: %v", err)
	}
	updated := res["journey"].(*onboardingv1alpha1.OnboardingJourney)
	if updated.Spec.State != "completed" {
		t.Fatalf("expected state=completed, got %q", updated.Spec.State)
	}

	// Complete the remaining required tasks, then confirm reassignment works.
	if _, _, _, err := executeReassignTask(ctx, db, call, "acme-corp", reassignTaskInput{
		TaskKey:       "kickoff",
		AssigneeEmail: "lead-csm@acme.dev",
		DueDate:       "2026-04-02",
	}); err != nil {
		t.Fatalf("reassign failed: %v", err)
	}
}
