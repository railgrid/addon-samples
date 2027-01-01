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
	"fmt"
	"strings"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	stripeopsv1alpha1 "github.com/railgrid/addon-samples/addons/stripe-ops/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/stripe-ops/refunds"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

type allowFunc func(ctx context.Context, attrs authorizationv1.ResourceAttributes) (bool, error)

// tools exposes read-only billing lookup and refund drafting to agents.
// approve-and-issue and reject are intentionally NOT exposed as MCP tools so
// every refund requires explicit human approval in the console or via verb.
func tools(_ *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "lookup_customer",
			Description: "Look up Stripe customer billing details, active subscriptions, and recent charges using a StripeConnection in this workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connection": map[string]any{"type": "string", "description": "Name of the StripeConnection object in this workspace."},
					"query":      map[string]any{"type": "string", "description": "Customer email address, customer ID (cus_...), or name fragment. Leave empty in mock mode to list all demo customers."},
				},
				"required":             []any{"connection"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				return lookupCustomerTool(ctx, call.Workspace, call.Allowed, arguments)
			},
		},
		{
			Name:        "draft_refund_request",
			Description: "Create a PendingApproval RefundRequest for human review. Does NOT approve or issue the refund.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"connectionRef": map[string]any{"type": "string", "description": "Name of the StripeConnection object."},
					"chargeID":      map[string]any{"type": "string", "description": "Charge ID to refund (e.g. ch_mock_initech_001)."},
					"customerEmail": map[string]any{"type": "string", "description": "Customer email address for reviewer context."},
					"amountCents":   map[string]any{"type": "integer", "description": "Refund amount in cents (positive integer)."},
					"reason": map[string]any{
						"type":        "string",
						"enum":        []any{"duplicate", "fraudulent", "requested_by_customer"},
						"description": "Stripe refund reason.",
					},
					"notes": map[string]any{"type": "string", "description": "Optional context explaining why the refund is requested."},
					"name":  map[string]any{"type": "string", "description": "Optional RefundRequest object name (auto-generated if omitted)."},
				},
				"required":             []any{"connectionRef", "chargeID", "customerEmail", "amountCents", "reason"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				return draftRefundRequestTool(ctx, call.Workspace, call.Allowed, arguments)
			},
		},
	}
}

func checkAllowed(ctx context.Context, allow allowFunc, gvr schema.GroupVersionResource, verb, subresource, name string) error {
	allowed, err := allow(ctx, authorizationv1.ResourceAttributes{
		Group:       gvr.Group,
		Version:     gvr.Version,
		Resource:    gvr.Resource,
		Subresource: subresource,
		Name:        name,
		Verb:        verb,
	})
	what := gvr.Resource
	if subresource != "" {
		what += "/" + subresource
	}
	if err != nil {
		return fmt.Errorf("checking permission to %s %s failed: %w", verb, what, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, what)
	}
	return nil
}

func lookupCustomerTool(ctx context.Context, wsClient dynamic.Interface, allow allowFunc, arguments json.RawMessage) (any, error) {
	var in struct {
		Connection string `json:"connection"`
		Query      string `json:"query"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.Connection = strings.TrimSpace(in.Connection)
	if in.Connection == "" {
		return nil, fmt.Errorf("connection is required")
	}
	if err := checkAllowed(ctx, allow, stripeConnectionsGVR, "get", "", in.Connection); err != nil {
		return nil, err
	}
	if err := checkAllowed(ctx, allow, stripeConnectionsGVR, "create", "lookup-customer", in.Connection); err != nil {
		return nil, err
	}
	conn, err := getConnection(ctx, wsClient, in.Connection)
	if apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("StripeConnection %q not found", in.Connection)
	}
	if err != nil {
		return nil, fmt.Errorf("reading StripeConnection %q failed: %w", in.Connection, err)
	}
	client, err := resolveStripeClient(ctx, wsClient, conn)
	if err != nil {
		return nil, err
	}
	return client.LookupCustomer(ctx, in.Query)
}

func draftRefundRequestTool(ctx context.Context, wsClient dynamic.Interface, allow allowFunc, arguments json.RawMessage) (any, error) {
	var in struct {
		Name          string `json:"name"`
		ConnectionRef string `json:"connectionRef"`
		ChargeID      string `json:"chargeID"`
		CustomerEmail string `json:"customerEmail"`
		AmountCents   int64  `json:"amountCents"`
		Reason        string `json:"reason"`
		Notes         string `json:"notes"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("invalid arguments: %w", err)
	}
	in.ConnectionRef = strings.TrimSpace(in.ConnectionRef)
	in.ChargeID = strings.TrimSpace(in.ChargeID)
	in.CustomerEmail = strings.TrimSpace(in.CustomerEmail)
	in.Reason = strings.TrimSpace(in.Reason)
	in.Notes = strings.TrimSpace(in.Notes)
	in.Name = strings.TrimSpace(in.Name)

	if in.ConnectionRef == "" || in.ChargeID == "" || in.CustomerEmail == "" {
		return nil, fmt.Errorf("connectionRef, chargeID, and customerEmail are required")
	}
	if in.AmountCents <= 0 {
		return nil, fmt.Errorf("amountCents must be a positive integer")
	}
	if !refunds.ValidReason(in.Reason) {
		return nil, fmt.Errorf("reason must be one of duplicate, fraudulent, or requested_by_customer")
	}
	if in.Name == "" {
		in.Name = generateRefundRequestName()
	}

	if err := checkAllowed(ctx, allow, stripeConnectionsGVR, "get", "", in.ConnectionRef); err != nil {
		return nil, err
	}
	if err := checkAllowed(ctx, allow, refundRequestsGVR, "create", "", in.Name); err != nil {
		return nil, err
	}

	conn, err := getConnection(ctx, wsClient, in.ConnectionRef)
	if apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("StripeConnection %q not found", in.ConnectionRef)
	}
	if err != nil {
		return nil, fmt.Errorf("reading StripeConnection %q failed: %w", in.ConnectionRef, err)
	}

	rr := &stripeopsv1alpha1.RefundRequest{
		TypeMeta: metav1.TypeMeta{
			APIVersion: stripeopsv1alpha1.SchemeGroupVersion.String(),
			Kind:       "RefundRequest",
		},
		ObjectMeta: metav1.ObjectMeta{Name: in.Name},
		Spec: stripeopsv1alpha1.RefundRequestSpec{
			ConnectionRef: in.ConnectionRef,
			ChargeID:      in.ChargeID,
			CustomerEmail: in.CustomerEmail,
			AmountCents:   in.AmountCents,
			Reason:        in.Reason,
			Notes:         in.Notes,
		},
	}
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(rr)
	if err != nil {
		return nil, err
	}
	u := &unstructured.Unstructured{Object: raw}
	u.SetGroupVersionKind(stripeopsv1alpha1.SchemeGroupVersion.WithKind("RefundRequest"))
	created, err := wsClient.Resource(refundRequestsGVR).Create(ctx, u, metav1.CreateOptions{})
	if err != nil {
		return nil, fmt.Errorf("creating RefundRequest %q failed: %w", in.Name, err)
	}

	withinCap := in.AmountCents <= conn.EffectiveMaxRefundCents()
	return map[string]any{
		"name":           created.GetName(),
		"phase":          stripeopsv1alpha1.PhasePendingApproval,
		"connectionRef":  in.ConnectionRef,
		"chargeID":       in.ChargeID,
		"customerEmail":  in.CustomerEmail,
		"amountCents":    in.AmountCents,
		"reason":         in.Reason,
		"withinPolicy":   withinCap,
		"maxRefundCents": conn.EffectiveMaxRefundCents(),
		"message":        "Drafted PendingApproval RefundRequest for human review.",
	}, nil
}
