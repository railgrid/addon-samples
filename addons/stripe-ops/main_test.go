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
	"context"
	"encoding/json"
	"strings"
	"testing"

	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	stripeopsv1alpha1 "github.com/railgrid/addon-samples/addons/stripe-ops/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/stripe-ops/migrations"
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

func TestApproveAndIssueNotExposedAsMCPTool(t *testing.T) {
	def := definition(database.New(database.Options{Migrations: migrations.Files()}))
	names := map[string]bool{}
	for _, tool := range def.Tools {
		names[tool.Name] = true
		lower := strings.ToLower(tool.Name)
		if strings.Contains(lower, "approve") || strings.Contains(lower, "issue") || strings.Contains(lower, "reject") {
			t.Fatalf("human-only action %q must NOT be exposed as an MCP tool", tool.Name)
		}
	}
	for _, want := range []string{"lookup_customer", "draft_refund_request"} {
		if !names[want] {
			t.Fatalf("expected MCP tool %q to be registered; got %v", want, names)
		}
	}
}

func fakeDynamicClient(t *testing.T, objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := stripeopsv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return dynamicfake.NewSimpleDynamicClient(scheme, objs...)
}

func demoConnectionObj() *unstructured.Unstructured {
	conn := &stripeopsv1alpha1.StripeConnection{
		TypeMeta: metav1.TypeMeta{
			APIVersion: stripeopsv1alpha1.SchemeGroupVersion.String(),
			Kind:       "StripeConnection",
		},
		ObjectMeta: metav1.ObjectMeta{Name: "demo-stripe"},
		Spec: stripeopsv1alpha1.StripeConnectionSpec{
			DisplayName:    "Demo Stripe",
			Mode:           stripeopsv1alpha1.ModeMock,
			MaxRefundCents: 50000,
		},
	}
	raw, _ := runtime.DefaultUnstructuredConverter.ToUnstructured(conn)
	u := &unstructured.Unstructured{Object: raw}
	u.SetGroupVersionKind(stripeopsv1alpha1.SchemeGroupVersion.WithKind("StripeConnection"))
	return u
}

func TestDraftRefundRequestTool(t *testing.T) {
	ctx := t.Context()
	allowAll := func(context.Context, authorizationv1.ResourceAttributes) (bool, error) { return true, nil }
	denyAll := func(context.Context, authorizationv1.ResourceAttributes) (bool, error) { return false, nil }

	args := json.RawMessage(`{
		"name": "refund-initech-dup",
		"connectionRef": "demo-stripe",
		"chargeID": "ch_mock_initech_001",
		"customerEmail": "initech@example.com",
		"amountCents": 7900,
		"reason": "duplicate",
		"notes": "Customer billed twice"
	}`)

	// Unauthorized caller must be refused.
	if _, err := draftRefundRequestTool(ctx, fakeDynamicClient(t, demoConnectionObj()), denyAll, args); err == nil {
		t.Fatal("expected draft_refund_request to refuse unauthorized caller")
	}

	// Authorized caller creates a PendingApproval RefundRequest.
	client := fakeDynamicClient(t, demoConnectionObj())
	res, err := draftRefundRequestTool(ctx, client, allowAll, args)
	if err != nil {
		t.Fatal(err)
	}
	out := res.(map[string]any)
	if out["phase"] != stripeopsv1alpha1.PhasePendingApproval {
		t.Fatalf("expected PendingApproval, got %v", out["phase"])
	}
	if out["withinPolicy"] != true {
		t.Fatalf("expected withinPolicy=true, got %v", out["withinPolicy"])
	}

	created, err := client.Resource(refundRequestsGVR).Get(ctx, "refund-initech-dup", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected RefundRequest to exist in workspace: %v", err)
	}
	if created.GetName() != "refund-initech-dup" {
		t.Fatalf("unexpected object name: %s", created.GetName())
	}

	// Lookup tool also enforces call.Allowed.
	lookupArgs := json.RawMessage(`{"connection":"demo-stripe","query":"initech@example.com"}`)
	if _, err := lookupCustomerTool(ctx, client, denyAll, lookupArgs); err == nil {
		t.Fatal("expected lookup_customer to refuse unauthorized caller")
	}
	if _, err := lookupCustomerTool(ctx, client, allowAll, lookupArgs); err != nil {
		t.Fatalf("expected lookup_customer to succeed for authorized caller: %v", err)
	}
}
