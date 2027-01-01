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

// The stripe-ops add-on: Stripe billing lookups and human-approved refunds.
//
//	apis/v1alpha1/   StripeConnection and RefundRequest (cluster-scoped)
//	crds/            generated CustomResourceDefinitions
//	migrations/      workspace-scoped refund_audit_events table in Postgres
//	audit/           Postgres audit event statements (via sdk/database)
//	stripeclient/    deterministic mock fixtures and live Stripe REST client
//	refunds/         policy cap enforcement and state transition helpers
//	controllers/     watch-driven reconcilers with finalizer audit cleanup
//	main.go          add-on definition and cluster-scoped verbs
//	tools.go         MCP tools (lookup_customer, draft_refund_request)
//	portal/          console micro-frontend (Refund Queue & Connections)
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/klog/v2"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	stripeopsv1alpha1 "github.com/railgrid/addon-samples/addons/stripe-ops/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/stripe-ops/audit"
	"github.com/railgrid/addon-samples/addons/stripe-ops/controllers"
	"github.com/railgrid/addon-samples/addons/stripe-ops/migrations"
	"github.com/railgrid/addon-samples/addons/stripe-ops/refunds"
	"github.com/railgrid/addon-samples/addons/stripe-ops/stripeclient"
	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/install"
)

//go:embed crds/*.yaml
var crdFiles embed.FS

func crds() fs.FS {
	files, err := fs.Sub(crdFiles, "crds")
	if err != nil {
		panic(err)
	}
	return files
}

//go:embed all:portal/dist
var portalDist embed.FS

func portalFiles() fs.FS {
	files, err := fs.Sub(portalDist, "portal/dist")
	if err != nil {
		panic(err)
	}
	return files
}

var (
	stripeConnectionsGVR = stripeopsv1alpha1.SchemeGroupVersion.WithResource("stripeconnections")
	refundRequestsGVR    = stripeopsv1alpha1.SchemeGroupVersion.WithResource("refundrequests")
	secretsGVR           = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "secrets"}
)

func getConnection(ctx context.Context, wsClient dynamic.Interface, name string) (*stripeopsv1alpha1.StripeConnection, error) {
	obj, err := wsClient.Resource(stripeConnectionsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var conn stripeopsv1alpha1.StripeConnection
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &conn); err != nil {
		return nil, err
	}
	return &conn, nil
}

func getRefundRequest(ctx context.Context, wsClient dynamic.Interface, name string) (*stripeopsv1alpha1.RefundRequest, error) {
	obj, err := wsClient.Resource(refundRequestsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var rr stripeopsv1alpha1.RefundRequest
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &rr); err != nil {
		return nil, err
	}
	return &rr, nil
}

func updateRefundStatus(ctx context.Context, wsClient dynamic.Interface, rr *stripeopsv1alpha1.RefundRequest) error {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(rr)
	if err != nil {
		return err
	}
	u := &unstructured.Unstructured{Object: raw}
	u.SetGroupVersionKind(stripeopsv1alpha1.SchemeGroupVersion.WithKind("RefundRequest"))
	_, err = wsClient.Resource(refundRequestsGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	return err
}

func resolveStripeClient(ctx context.Context, wsClient dynamic.Interface, conn *stripeopsv1alpha1.StripeConnection) (stripeclient.Client, error) {
	if conn.EffectiveMode() == stripeopsv1alpha1.ModeMock {
		return stripeclient.NewMock(), nil
	}
	secretName := strings.TrimSpace(conn.Spec.SecretRef)
	if secretName == "" {
		return nil, fmt.Errorf("StripeConnection %q has mode=live but no spec.secretRef", conn.Name)
	}
	secretObj, err := wsClient.Resource(secretsGVR).Namespace(stripeopsv1alpha1.SecretNamespace).Get(ctx, secretName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("reading Secret %s/%s failed", stripeopsv1alpha1.SecretNamespace, secretName)
	}
	apiKeyB64, found, err := unstructured.NestedString(secretObj.Object, "data", "apiKey")
	if err != nil || !found || strings.TrimSpace(apiKeyB64) == "" {
		return nil, fmt.Errorf("Secret %s/%s is missing apiKey", stripeopsv1alpha1.SecretNamespace, secretName)
	}
	// dynamic client returns base64-encoded secret data; decode via corev1 or encoding/base64.
	apiKey, err := decodeSecretValue(apiKeyB64)
	if err != nil {
		return nil, fmt.Errorf("Secret %s/%s has invalid base64 apiKey", stripeopsv1alpha1.SecretNamespace, secretName)
	}
	return stripeclient.NewLive(apiKey)
}

func lookupCustomerVerb() func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		var in struct {
			Query string `json:"query"`
		}
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		conn, err := getConnection(r.Context(), call.Workspace, call.Name)
		if apierrors.IsNotFound(err) {
			addon.Fail(w, http.StatusNotFound, "NotFound", "no StripeConnection "+call.Name)
			return
		}
		if err != nil {
			addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the StripeConnection failed")
			return
		}
		client, err := resolveStripeClient(r.Context(), call.Workspace, conn)
		if err != nil {
			addon.Fail(w, http.StatusPreconditionFailed, "ConnectionNotReady", err.Error())
			return
		}
		res, err := client.LookupCustomer(r.Context(), in.Query)
		if err != nil {
			addon.Fail(w, http.StatusBadGateway, "StripeError", err.Error())
			return
		}
		addon.Result(w, res)
	}
}

func approveAndIssueVerb(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		var in struct {
			Note string `json:"note"`
		}
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		rr, err := getRefundRequest(r.Context(), call.Workspace, call.Name)
		if apierrors.IsNotFound(err) {
			addon.Fail(w, http.StatusNotFound, "NotFound", "no RefundRequest "+call.Name)
			return
		}
		if err != nil {
			addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the RefundRequest failed")
			return
		}
		if rr.DeletionTimestamp != nil {
			addon.Fail(w, http.StatusConflict, "Deleting", "the RefundRequest is being deleted")
			return
		}
		conn, err := getConnection(r.Context(), call.Workspace, rr.Spec.ConnectionRef)
		if apierrors.IsNotFound(err) {
			addon.Fail(w, http.StatusPreconditionFailed, "ConnectionMissing", "StripeConnection "+rr.Spec.ConnectionRef+" not found")
			return
		}
		if err != nil {
			addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the StripeConnection failed")
			return
		}

		ws := db.Workspace(call.Cluster)
		actor := call.Caller.GetName()
		if err := refunds.ValidateApproval(rr, conn); err != nil {
			var notPending refunds.ErrNotPending
			if errors.As(err, &notPending) {
				addon.Fail(w, http.StatusConflict, "NotPending", err.Error())
				return
			}
			_, _ = audit.Append(r.Context(), ws, string(rr.UID), audit.EventPolicyBlocked, actor, err.Error())
			addon.Fail(w, http.StatusUnprocessableEntity, "PolicyViolation", err.Error())
			return
		}

		client, err := resolveStripeClient(r.Context(), call.Workspace, conn)
		if err != nil {
			addon.Fail(w, http.StatusPreconditionFailed, "ConnectionNotReady", err.Error())
			return
		}

		res, issueErr := refunds.ApproveAndIssue(r.Context(), client, rr, conn, actor, in.Note, time.Now().UTC())
		if issueErr != nil {
			detail := fmt.Sprintf("Failed to issue refund: %s", issueErr.Error())
			if _, err := audit.Append(r.Context(), ws, string(rr.UID), audit.EventFailed, actor, detail); err != nil {
				databaseFailed(w, r, err)
				return
			}
			if err := updateRefundStatus(r.Context(), call.Workspace, rr); err != nil {
				addon.Fail(w, http.StatusBadGateway, "StatusUpdateFailed", "could not record failed status")
				return
			}
			addon.Fail(w, http.StatusBadGateway, "StripeError", issueErr.Error())
			return
		}

		detail := fmt.Sprintf("Approved and issued refund %s for %d cents on charge %s.", res.ID, res.AmountCents, rr.Spec.ChargeID)
		if note := strings.TrimSpace(in.Note); note != "" {
			detail += " Note: " + note
		}
		// Write the audit row before updating status so Issued never lacks its audit record.
		if _, err := audit.Append(r.Context(), ws, string(rr.UID), audit.EventApprovedAndIssued, actor, detail); err != nil {
			databaseFailed(w, r, err)
			return
		}
		if err := updateRefundStatus(r.Context(), call.Workspace, rr); err != nil {
			addon.Fail(w, http.StatusBadGateway, "StatusUpdateFailed", "refund issued ("+res.ID+") but status update failed")
			return
		}
		addon.Result(w, map[string]any{
			"refund":         res,
			"stripeRefundID": res.ID,
			"phase":          rr.Status.Phase,
			"reviewedBy":     rr.Status.ReviewedBy,
			"reviewedAt":     rr.Status.ReviewedAt,
		})
	}
}

func rejectVerb(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		var in struct {
			Note string `json:"note"`
		}
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		rr, err := getRefundRequest(r.Context(), call.Workspace, call.Name)
		if apierrors.IsNotFound(err) {
			addon.Fail(w, http.StatusNotFound, "NotFound", "no RefundRequest "+call.Name)
			return
		}
		if err != nil {
			addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the RefundRequest failed")
			return
		}
		actor := call.Caller.GetName()
		if err := refunds.Reject(rr, actor, in.Note, time.Now().UTC()); err != nil {
			addon.Fail(w, http.StatusConflict, "NotPending", err.Error())
			return
		}
		detail := "Rejected refund request."
		if note := strings.TrimSpace(in.Note); note != "" {
			detail = "Rejected: " + note
		}
		if _, err := audit.Append(r.Context(), db.Workspace(call.Cluster), string(rr.UID), audit.EventRejected, actor, detail); err != nil {
			databaseFailed(w, r, err)
			return
		}
		if err := updateRefundStatus(r.Context(), call.Workspace, rr); err != nil {
			addon.Fail(w, http.StatusBadGateway, "StatusUpdateFailed", "could not record rejected status")
			return
		}
		addon.Result(w, map[string]any{
			"phase":      rr.Status.Phase,
			"reviewedBy": rr.Status.ReviewedBy,
			"reviewedAt": rr.Status.ReviewedAt,
			"lastError":  rr.Status.LastError,
		})
	}
}

func auditEventsVerb(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		rr, err := getRefundRequest(r.Context(), call.Workspace, call.Name)
		if apierrors.IsNotFound(err) {
			addon.Fail(w, http.StatusNotFound, "NotFound", "no RefundRequest "+call.Name)
			return
		}
		if err != nil {
			addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the RefundRequest failed")
			return
		}
		events, err := audit.List(r.Context(), db.Workspace(call.Cluster), string(rr.UID))
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		addon.Result(w, map[string]any{"events": events})
	}
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}

func main() {
	addon.Main(definition(database.New(database.Options{Migrations: migrations.Files()})))
}

func definition(db *database.DB) addon.Addon {
	return addon.Addon{
		Name:        "stripe-ops",
		Group:       stripeopsv1alpha1.GroupName,
		Version:     stripeopsv1alpha1.Version,
		AddToScheme: stripeopsv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Stripe billing lookup and human-approved refund queue with policy caps and Postgres audit events.",
		},
		Claims: []install.Claim{
			{
				Group:    "",
				Resource: "secrets",
				Verbs:    []string{"get"},
				MatchLabels: map[string]string{
					stripeopsv1alpha1.SecretOwnerLabelKey: stripeopsv1alpha1.SecretOwnerLabelValue,
				},
			},
		},
		Verbs: []addon.Verb{
			{Resource: "stripeconnections", Name: "lookup-customer", ReadOnly: true, Handle: lookupCustomerVerb()},
			{Resource: "refundrequests", Name: "approve-and-issue", Handle: approveAndIssueVerb(db)},
			{Resource: "refundrequests", Name: "reject", Handle: rejectVerb(db)},
			{Resource: "refundrequests", Name: "audit-events", ReadOnly: true, Handle: auditEventsVerb(db)},
		},
		Tools: tools(db),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupStripeConnections(),
			controllers.SetupRefundRequests(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Refund Queue", Path: "refunds"},
				{DisplayName: "Connections & Lookup", Path: "connections"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "refundrequests", PathTemplate: "refunds/{name}"},
				{Resource: "stripeconnections", PathTemplate: "connections/{name}"},
			},
		},
	}
}
