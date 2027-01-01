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
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/util/retry"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	webhookv1alpha1 "github.com/railgrid/addon-samples/addons/webhook-router/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/webhook-router/deliveries"
	"github.com/railgrid/addon-samples/addons/webhook-router/verify"
)

const (
	ownerLabelKey   = "railgrid.ai/owner"
	ownerLabelValue = "webhook-router"
	secretNamespace = "default"
)

var secretsGVR = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "secrets"}

type deliverInput struct {
	EventType string            `json:"eventType"`
	Headers   map[string]string `json:"headers,omitempty"`
	Signature string            `json:"signature,omitempty"`
	Payload   json.RawMessage   `json:"payload"`
}

type replayInput struct {
	DeliveryID string `json:"deliveryID"`
}

type simulateInput struct {
	EventType string `json:"eventType,omitempty"`
}

// verbs registers the custom verbs served on cluster-scoped WebhookEndpoints:
//
//	POST .../webhookendpoints/<name>/deliver
//	POST .../webhookendpoints/<name>/replay
//	POST .../webhookendpoints/<name>/simulate
func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: webhookEndpoints.Resource,
			Name:     "deliver",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in deliverInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				in.EventType = strings.TrimSpace(in.EventType)
				if in.EventType == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "eventType is required")
					return
				}
				ep, err := getWebhookEndpoint(r.Context(), call.Workspace, call.Name)
				if err != nil {
					handleEndpointReadError(w, call.Name, err)
					return
				}
				delivery, err := processDelivery(r.Context(), call.Workspace, db.Workspace(call.Cluster), ep, in, nil)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{
					"delivery":     delivery,
					"verified":     delivery.Verified,
					"status":       delivery.Status,
					"errorMessage": delivery.ErrorMessage,
				})
			},
		},
		{
			Resource: webhookEndpoints.Resource,
			Name:     "replay",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in replayInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				in.DeliveryID = strings.TrimSpace(in.DeliveryID)
				if in.DeliveryID == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "deliveryID is required")
					return
				}
				receipt, err := replayDelivery(r.Context(), call.Workspace, db.Workspace(call.Cluster), call.Name, in.DeliveryID)
				if err != nil {
					switch {
					case errors.Is(err, deliveries.ErrNotFound):
						addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("delivery %q not found for endpoint %q", in.DeliveryID, call.Name))
					case apierrors.IsNotFound(err):
						addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("webhookendpoint %q not found", call.Name))
					default:
						databaseFailed(w, r, err)
					}
					return
				}
				addon.Result(w, receipt)
			},
		},
		{
			Resource: webhookEndpoints.Resource,
			Name:     "simulate",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in simulateInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				delivery, err := simulateDelivery(r.Context(), call.Workspace, db.Workspace(call.Cluster), call.Name, in.EventType)
				if err != nil {
					if apierrors.IsNotFound(err) {
						addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("webhookendpoint %q not found", call.Name))
						return
					}
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, map[string]any{
					"delivery":  delivery,
					"simulated": true,
					"verified":  delivery.Verified,
					"status":    delivery.Status,
				})
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s accepts POST only", call.Verb))
	return false
}

func handleEndpointReadError(w http.ResponseWriter, name string, err error) {
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("webhookendpoint %q not found", name))
		return
	}
	addon.Fail(w, http.StatusInternalServerError, "EndpointReadFailed", fmt.Sprintf("could not read webhookendpoint %q", name))
}

func getWebhookEndpoint(ctx context.Context, client dynamic.Interface, name string) (*webhookv1alpha1.WebhookEndpoint, error) {
	obj, err := client.Resource(webhookEndpoints).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var ep webhookv1alpha1.WebhookEndpoint
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &ep); err != nil {
		return nil, err
	}
	return &ep, nil
}

// readSigningSecret loads the signing secret bytes from default/<name>.
// The caller MUST never log or return the returned bytes.
func readSigningSecret(ctx context.Context, client dynamic.Interface, name string) ([]byte, error) {
	obj, err := client.Resource(secretsGVR).Namespace(secretNamespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var secret corev1.Secret
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &secret); err != nil {
		return nil, err
	}
	if secret.Labels[ownerLabelKey] != ownerLabelValue {
		return nil, fmt.Errorf("secret %s/%s must carry label %s=%s", secretNamespace, name, ownerLabelKey, ownerLabelValue)
	}
	for _, key := range []string{"secret", "signingSecret", "key", "token"} {
		if val := secret.Data[key]; len(val) > 0 {
			return val, nil
		}
	}
	if len(secret.Data) == 1 {
		for _, val := range secret.Data {
			if len(val) > 0 {
				return val, nil
			}
		}
	}
	return nil, fmt.Errorf("secret %s/%s contains no signing secret key (expected secret, signingSecret, key, or token)", secretNamespace, name)
}

func normalizePayloadJSON(raw json.RawMessage) []byte {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return []byte("{}")
	}
	if json.Valid([]byte(trimmed)) {
		return []byte(trimmed)
	}
	encoded, _ := json.Marshal(map[string]string{"raw": trimmed})
	return encoded
}

func processDelivery(
	ctx context.Context,
	kube dynamic.Interface,
	ws database.Workspace,
	ep *webhookv1alpha1.WebhookEndpoint,
	in deliverInput,
	overrideSecret []byte,
) (deliveries.Delivery, error) {
	now := time.Now().UTC()
	payloadBytes := normalizePayloadJSON(in.Payload)
	headers := verify.SanitizeHeaders(in.Headers)
	headersRaw, _ := json.Marshal(headers)
	if len(headersRaw) == 0 {
		headersRaw = []byte("{}")
	}

	verified := false
	status := deliveries.StatusRejected
	errMsg := ""

	sigHeader := ep.Spec.EffectiveSignatureHeader()
	sigValue := strings.TrimSpace(in.Signature)
	if sigValue == "" {
		sigValue = verify.LookupHeader(in.Headers, sigHeader)
	}

	switch {
	case !ep.Spec.IsEnabled():
		errMsg = "endpoint is disabled"
	case ep.Spec.EffectiveAlgorithm() == webhookv1alpha1.SignatureAlgorithmNone:
		verified = true
		if verify.MatchesEventFilter(ep.Spec.EventFilter, in.EventType) {
			status = deliveries.StatusDelivered
		} else {
			status = deliveries.StatusFiltered
			errMsg = fmt.Sprintf("event type %q excluded by eventFilter", in.EventType)
		}
	default:
		secret := overrideSecret
		if len(secret) == 0 {
			secretRef := strings.TrimSpace(ep.Spec.SecretRef)
			if secretRef == "" {
				errMsg = "endpoint requires spec.secretRef for hmac-sha256 verification"
				break
			}
			var err error
			secret, err = readSigningSecret(ctx, kube, secretRef)
			if err != nil {
				klog.FromContext(ctx).Info("Could not read webhook signing secret", "endpoint", ep.Name, "secretRef", secretRef, "err", err.Error())
				errMsg = fmt.Sprintf("signing secret %s/%s unavailable or missing label %s=%s", secretNamespace, secretRef, ownerLabelKey, ownerLabelValue)
				break
			}
		}
		if !verify.VerifyHMACSHA256(secret, payloadBytes, sigValue) {
			errMsg = "invalid HMAC-SHA256 signature"
			break
		}
		verified = true
		if verify.MatchesEventFilter(ep.Spec.EventFilter, in.EventType) {
			status = deliveries.StatusDelivered
		} else {
			status = deliveries.StatusFiltered
			errMsg = fmt.Sprintf("event type %q excluded by eventFilter", in.EventType)
		}
	}

	id := newID("dlv")
	row := deliveries.Delivery{
		ID:            id,
		EndpointUID:   string(ep.UID),
		EndpointName:  ep.Name,
		Source:        ep.Spec.Source,
		EventType:     in.EventType,
		Verified:      verified,
		Status:        status,
		HeadersJSON:   string(headersRaw),
		PayloadJSON:   string(payloadBytes),
		ErrorMessage:  errMsg,
		ReceivedAt:    now,
		ReplayedCount: 0,
	}
	if err := deliveries.Insert(ctx, ws, row); err != nil {
		return deliveries.Delivery{}, err
	}
	if err := bumpEndpointCounters(ctx, kube, ep.Name, row); err != nil {
		klog.FromContext(ctx).Error(err, "Failed to update WebhookEndpoint status counters", "endpoint", ep.Name)
	}
	return row, nil
}

func bumpEndpointCounters(ctx context.Context, kube dynamic.Interface, name string, d deliveries.Delivery) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		obj, err := kube.Resource(webhookEndpoints).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return err
		}
		var ep webhookv1alpha1.WebhookEndpoint
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &ep); err != nil {
			return err
		}
		ep.Status.TotalDeliveries++
		if d.Verified {
			ep.Status.VerifiedDeliveries++
		}
		if d.Status == deliveries.StatusRejected {
			ep.Status.RejectedDeliveries++
		}
		ts := metav1.NewTime(d.ReceivedAt.UTC())
		ep.Status.LastDeliveryAt = &ts
		ep.Status.LastError = d.ErrorMessage

		updatedMap, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&ep)
		if err != nil {
			return err
		}
		statusObj := &unstructured.Unstructured{Object: updatedMap}
		_, err = kube.Resource(webhookEndpoints).UpdateStatus(ctx, statusObj, metav1.UpdateOptions{})
		return err
	})
}

func replayDelivery(ctx context.Context, kube dynamic.Interface, ws database.Workspace, endpointName, deliveryID string) (map[string]any, error) {
	ep, err := getWebhookEndpoint(ctx, kube, endpointName)
	if err != nil {
		return nil, err
	}
	existing, err := deliveries.Get(ctx, ws, deliveryID)
	if err != nil {
		return nil, err
	}
	if existing.EndpointUID != string(ep.UID) && existing.EndpointName != ep.Name {
		return nil, deliveries.ErrNotFound
	}
	updated, err := deliveries.IncrementReplayed(ctx, ws, deliveryID)
	if err != nil {
		return nil, err
	}
	matched := verify.MatchesEventFilter(ep.Spec.EventFilter, updated.EventType)
	status := updated.Status
	note := "Delivery re-processed successfully."
	switch {
	case !ep.Spec.IsEnabled():
		status = deliveries.StatusRejected
		note = "Endpoint is currently disabled; replay recorded."
	case !updated.Verified:
		status = deliveries.StatusRejected
		note = "Stored delivery originally failed signature verification; replay recorded for inspection."
	case !matched:
		status = deliveries.StatusFiltered
		note = fmt.Sprintf("Event type %q is excluded by the current eventFilter.", updated.EventType)
	default:
		status = deliveries.StatusDelivered
		if ep.Spec.TargetNote != "" {
			note = fmt.Sprintf("Replayed delivery matched filter. Routing note: %s", ep.Spec.TargetNote)
		}
	}
	return map[string]any{
		"replayed":      true,
		"delivery":      updated,
		"status":        status,
		"matchedFilter": matched,
		"replayedCount": updated.ReplayedCount,
		"note":          note,
	}, nil
}

func simulateDelivery(ctx context.Context, kube dynamic.Interface, ws database.Workspace, endpointName, eventType string) (deliveries.Delivery, error) {
	ep, err := getWebhookEndpoint(ctx, kube, endpointName)
	if err != nil {
		return deliveries.Delivery{}, err
	}
	sampleType, payload := sampleWebhookEvent(ep.Spec.Source, strings.TrimSpace(eventType))
	payloadBytes, _ := json.Marshal(payload)

	headers := map[string]string{
		"Content-Type":        "application/json",
		"User-Agent":          "railgrid-webhook-simulator/1.0",
		"X-Webhook-Simulated": "true",
		"X-Webhook-Event":     sampleType,
		"X-Webhook-Delivery":  newID("sim"),
	}
	sigHeader := ep.Spec.EffectiveSignatureHeader()
	var overrideSecret []byte
	signature := ""

	if ep.Spec.EffectiveAlgorithm() == webhookv1alpha1.SignatureAlgorithmHMACSHA256 {
		var secret []byte
		if ref := strings.TrimSpace(ep.Spec.SecretRef); ref != "" {
			if loaded, err := readSigningSecret(ctx, kube, ref); err == nil {
				secret = loaded
			}
		}
		if len(secret) == 0 {
			// Ephemeral random key strictly for simulation when no Secret is configured yet.
			ephemeral := make([]byte, 32)
			_, _ = rand.Read(ephemeral)
			secret = ephemeral
			overrideSecret = ephemeral
			headers["X-Webhook-Signature-Mode"] = "ephemeral-simulation"
		}
		signature = verify.SignHMACSHA256(secret, payloadBytes)
		headers[sigHeader] = signature
	}

	return processDelivery(ctx, kube, ws, ep, deliverInput{
		EventType: sampleType,
		Headers:   headers,
		Signature: signature,
		Payload:   payloadBytes,
	}, overrideSecret)
}

func sampleWebhookEvent(source, eventType string) (string, map[string]any) {
	now := time.Now().UTC().Format(time.RFC3339)
	evtID := newID("evt")
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "stripe":
		if eventType == "" {
			eventType = "invoice.paid"
		}
		return eventType, map[string]any{
			"id":          evtID,
			"type":        eventType,
			"api_version": "2026-06-30",
			"created":     time.Now().UTC().Unix(),
			"data": map[string]any{
				"object": map[string]any{
					"id":            "in_1Qdemo0001",
					"object":        "invoice",
					"customer":      "cus_demo_acme",
					"amount_paid":   4900,
					"currency":      "usd",
					"status":        "paid",
					"simulated_at":  now,
				},
			},
		}
	case "github":
		if eventType == "" {
			eventType = "push"
		}
		return eventType, map[string]any{
			"event_id":   evtID,
			"action":     eventType,
			"ref":        "refs/heads/main",
			"repository": map[string]any{"full_name": "railgrid/demo-service"},
			"pusher":     map[string]any{"name": "demo-bot"},
			"head_commit": map[string]any{
				"id":        "9f8e7d6c5b4a3210",
				"message":   "chore: update webhook handler timeout",
				"timestamp": now,
			},
		}
	case "shopify":
		if eventType == "" {
			eventType = "orders/paid"
		}
		return eventType, map[string]any{
			"id":               evtID,
			"topic":            eventType,
			"order_number":     1042,
			"financial_status": "paid",
			"total_price":      "129.00",
			"currency":         "USD",
			"created_at":       now,
		}
	default:
		if eventType == "" {
			eventType = "webhook.ping"
		}
		return eventType, map[string]any{
			"id":        evtID,
			"source":    source,
			"type":      eventType,
			"message":   "Simulated webhook delivery from addon-webhook-router",
			"timestamp": now,
		}
	}
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}
