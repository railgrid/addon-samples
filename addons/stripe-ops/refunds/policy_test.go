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

package refunds_test

import (
	"errors"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	stripeopsv1alpha1 "github.com/railgrid/addon-samples/addons/stripe-ops/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/stripe-ops/refunds"
	"github.com/railgrid/addon-samples/addons/stripe-ops/stripeclient"
)

func sampleConn(capCents int64) *stripeopsv1alpha1.StripeConnection {
	return &stripeopsv1alpha1.StripeConnection{
		ObjectMeta: metav1.ObjectMeta{Name: "demo-stripe"},
		Spec: stripeopsv1alpha1.StripeConnectionSpec{
			DisplayName:    "Demo",
			Mode:           stripeopsv1alpha1.ModeMock,
			MaxRefundCents: capCents,
		},
	}
}

func sampleReq(amountCents int64, phase string) *stripeopsv1alpha1.RefundRequest {
	return &stripeopsv1alpha1.RefundRequest{
		ObjectMeta: metav1.ObjectMeta{Name: "rf-1", Generation: 2},
		Spec: stripeopsv1alpha1.RefundRequestSpec{
			ConnectionRef: "demo-stripe",
			ChargeID:      "ch_mock_initech_001",
			CustomerEmail: "initech@example.com",
			AmountCents:   amountCents,
			Reason:        stripeopsv1alpha1.ReasonDuplicate,
			Notes:         "Duplicate charge",
		},
		Status: stripeopsv1alpha1.RefundRequestStatus{Phase: phase},
	}
}

func TestPolicyCapEnforcement(t *testing.T) {
	conn := sampleConn(50000)
	over := sampleReq(95000, stripeopsv1alpha1.PhasePendingApproval)
	err := refunds.ValidateApproval(over, conn)
	var policyErr refunds.ErrPolicyViolation
	if !errors.As(err, &policyErr) {
		t.Fatalf("expected ErrPolicyViolation, got %v", err)
	}

	atCap := sampleReq(50000, stripeopsv1alpha1.PhasePendingApproval)
	if err := refunds.ValidateApproval(atCap, conn); err != nil {
		t.Fatalf("expected amount equal to cap to pass, got %v", err)
	}

	zero := sampleReq(0, stripeopsv1alpha1.PhasePendingApproval)
	if err := refunds.ValidateApproval(zero, conn); !errors.As(err, &policyErr) {
		t.Fatalf("expected ErrPolicyViolation for 0 cents, got %v", err)
	}
}

func TestApproveAndIssueTransitions(t *testing.T) {
	conn := sampleConn(50000)
	req := sampleReq(7900, stripeopsv1alpha1.PhasePendingApproval)
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	res, err := refunds.ApproveAndIssue(t.Context(), stripeclient.NewMock(), req, conn, "alice@corp.io", "Verified duplicate", now)
	if err != nil {
		t.Fatal(err)
	}
	if req.Status.Phase != stripeopsv1alpha1.PhaseIssued {
		t.Fatalf("expected Issued, got %s", req.Status.Phase)
	}
	if req.Status.StripeRefundID != res.ID || req.Status.ReviewedBy != "alice@corp.io" || req.Status.ReviewedAt == nil {
		t.Fatalf("unexpected status after issue: %+v", req.Status)
	}

	// Second approval attempt must fail because it is no longer PendingApproval.
	_, err = refunds.ApproveAndIssue(t.Context(), stripeclient.NewMock(), req, conn, "bob@corp.io", "", now)
	var notPending refunds.ErrNotPending
	if !errors.As(err, &notPending) {
		t.Fatalf("expected ErrNotPending on second approve, got %v", err)
	}
}

func TestApproveOverCapLeavesPending(t *testing.T) {
	conn := sampleConn(5000)
	req := sampleReq(7900, stripeopsv1alpha1.PhasePendingApproval)
	_, err := refunds.ApproveAndIssue(t.Context(), stripeclient.NewMock(), req, conn, "alice", "", time.Now())
	var policyErr refunds.ErrPolicyViolation
	if !errors.As(err, &policyErr) {
		t.Fatalf("expected ErrPolicyViolation, got %v", err)
	}
	if req.Status.Phase != stripeopsv1alpha1.PhasePendingApproval {
		t.Fatalf("expected phase to remain PendingApproval on policy block, got %s", req.Status.Phase)
	}
}

func TestRejectTransitions(t *testing.T) {
	req := sampleReq(7900, stripeopsv1alpha1.PhasePendingApproval)
	now := time.Date(2026, 12, 28, 13, 0, 0, 0, time.UTC)

	if err := refunds.Reject(req, "reviewer@corp.io", "Outside 30-day policy", now); err != nil {
		t.Fatal(err)
	}
	if req.Status.Phase != stripeopsv1alpha1.PhaseRejected {
		t.Fatalf("expected Rejected, got %s", req.Status.Phase)
	}
	if req.Status.ReviewedBy != "reviewer@corp.io" || req.Status.LastError != "Outside 30-day policy" {
		t.Fatalf("unexpected rejected status: %+v", req.Status)
	}

	var notPending refunds.ErrNotPending
	if err := refunds.Reject(req, "bob", "again", now); !errors.As(err, &notPending) {
		t.Fatalf("expected ErrNotPending on second reject, got %v", err)
	}
}

func TestApproveFailureTransitionsToFailed(t *testing.T) {
	conn := sampleConn(50000)
	req := sampleReq(7900, stripeopsv1alpha1.PhasePendingApproval)
	req.Spec.ChargeID = "ch_missing_charge"

	_, err := refunds.ApproveAndIssue(t.Context(), stripeclient.NewMock(), req, conn, "alice", "", time.Now())
	if err == nil {
		t.Fatal("expected error for missing charge")
	}
	if req.Status.Phase != stripeopsv1alpha1.PhaseFailed {
		t.Fatalf("expected Failed phase after Stripe error, got %s", req.Status.Phase)
	}
	if req.Status.LastError == "" {
		t.Fatal("expected lastError to be populated")
	}
}
