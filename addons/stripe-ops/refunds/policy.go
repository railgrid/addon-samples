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

// Package refunds implements RefundRequest policy validation and state
// transitions independently of HTTP and kcp transport concerns.
package refunds

import (
	"context"
	"fmt"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	stripeopsv1alpha1 "github.com/railgrid/addon-samples/addons/stripe-ops/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/stripe-ops/stripeclient"
)

const ConditionReady = "Ready"

// ErrNotPending indicates the request is no longer in PendingApproval.
type ErrNotPending struct {
	Phase string
}

func (e ErrNotPending) Error() string {
	return fmt.Sprintf("refund request is in phase %s and can only be reviewed while PendingApproval", e.Phase)
}

// ErrPolicyViolation indicates the refund violates the connection's cap or amount rules.
type ErrPolicyViolation struct {
	Message string
}

func (e ErrPolicyViolation) Error() string { return e.Message }

// ValidReason reports whether reason is one of the allowed Stripe refund reasons.
func ValidReason(reason string) bool {
	switch reason {
	case stripeopsv1alpha1.ReasonDuplicate,
		stripeopsv1alpha1.ReasonFraudulent,
		stripeopsv1alpha1.ReasonRequestedByCustomer:
		return true
	default:
		return false
	}
}

// ValidateApproval checks lifecycle phase and connection policy cap before issuing a refund.
func ValidateApproval(req *stripeopsv1alpha1.RefundRequest, conn *stripeopsv1alpha1.StripeConnection) error {
	phase := req.EffectivePhase()
	if phase != stripeopsv1alpha1.PhasePendingApproval {
		return ErrNotPending{Phase: phase}
	}
	if req.Spec.AmountCents <= 0 {
		return ErrPolicyViolation{Message: "refund amount must be greater than zero cents"}
	}
	maxCap := conn.EffectiveMaxRefundCents()
	if req.Spec.AmountCents > maxCap {
		return ErrPolicyViolation{
			Message: fmt.Sprintf("refund amount %d cents exceeds connection %q policy cap of %d cents",
				req.Spec.AmountCents, conn.Name, maxCap),
		}
	}
	return nil
}

// ApproveAndIssue validates policy, calls Stripe (or mock), and updates req.Status.
func ApproveAndIssue(
	ctx context.Context,
	client stripeclient.Client,
	req *stripeopsv1alpha1.RefundRequest,
	conn *stripeopsv1alpha1.StripeConnection,
	actor, note string,
	now time.Time,
) (stripeclient.RefundResult, error) {
	if err := ValidateApproval(req, conn); err != nil {
		return stripeclient.RefundResult{}, err
	}
	refundNotes := strings.TrimSpace(req.Spec.Notes)
	if n := strings.TrimSpace(note); n != "" {
		if refundNotes != "" {
			refundNotes += " | " + n
		} else {
			refundNotes = n
		}
	}
	res, err := client.CreateRefund(ctx, req.Spec.ChargeID, req.Spec.AmountCents, req.Spec.Reason, refundNotes)
	reviewedAt := metav1.NewTime(now.UTC())
	req.Status.ReviewedBy = actor
	req.Status.ReviewedAt = &reviewedAt
	req.Status.ObservedGeneration = req.Generation

	if err != nil {
		req.Status.Phase = stripeopsv1alpha1.PhaseFailed
		req.Status.LastError = err.Error()
		meta.SetStatusCondition(&req.Status.Conditions, metav1.Condition{
			Type:               ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "Failed",
			Message:            err.Error(),
			ObservedGeneration: req.Generation,
		})
		return stripeclient.RefundResult{}, err
	}

	req.Status.Phase = stripeopsv1alpha1.PhaseIssued
	req.Status.StripeRefundID = res.ID
	req.Status.LastError = ""
	meta.SetStatusCondition(&req.Status.Conditions, metav1.Condition{
		Type:               ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Issued",
		Message:            fmt.Sprintf("Issued refund %s for %d cents.", res.ID, res.AmountCents),
		ObservedGeneration: req.Generation,
	})
	return res, nil
}

// Reject transitions a PendingApproval RefundRequest to Rejected.
func Reject(req *stripeopsv1alpha1.RefundRequest, actor, note string, now time.Time) error {
	phase := req.EffectivePhase()
	if phase != stripeopsv1alpha1.PhasePendingApproval {
		return ErrNotPending{Phase: phase}
	}
	cleanNote := strings.TrimSpace(note)
	if cleanNote == "" {
		cleanNote = "Rejected by reviewer."
	}
	reviewedAt := metav1.NewTime(now.UTC())
	req.Status.Phase = stripeopsv1alpha1.PhaseRejected
	req.Status.ReviewedBy = actor
	req.Status.ReviewedAt = &reviewedAt
	req.Status.LastError = cleanNote
	req.Status.ObservedGeneration = req.Generation
	meta.SetStatusCondition(&req.Status.Conditions, metav1.Condition{
		Type:               ConditionReady,
		Status:             metav1.ConditionFalse,
		Reason:             "Rejected",
		Message:            cleanNote,
		ObservedGeneration: req.Generation,
	})
	return nil
}
