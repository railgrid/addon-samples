/*
Copyright 2026 The Railgrid Contributors.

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
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	contractsv1alpha1 "github.com/railgrid/addon-samples/addons/contracts/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/contracts/contracts"
)

func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_agreements",
			Description: "List contract agreements in this workspace, optionally filtered by state, category, or counterparty.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"state":        map[string]any{"type": "string", "description": "draft | sent | partially_signed | signed | expired | voided"},
					"category":     map[string]any{"type": "string", "description": "MSA | NDA | SOW | DPA | Employment | Vendor"},
					"counterparty": map[string]any{"type": "string", "description": "Substring match on counterparty name"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					State        string `json:"state"`
					Category     string `json:"category"`
					Counterparty string `json:"counterparty"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireAgreementVerb(ctx, call, "", "list"); err != nil {
					return nil, err
				}
				ags, err := listAgreements(ctx, call)
				if err != nil {
					return nil, err
				}
				sigs, err := contracts.ListAllSignatures(ctx, db.Workspace(call.Cluster))
				if err != nil {
					return nil, err
				}
				byUID := map[string][]contracts.Signature{}
				for _, s := range sigs {
					byUID[s.AgreementUID] = append(byUID[s.AgreementUID], s)
				}
				now := time.Now().UTC()
				cpFilter := strings.ToLower(strings.TrimSpace(in.Counterparty))
				out := []agreementSummary{}
				for _, ag := range ags {
					sum, _ := buildAgreementSummary(ag, byUID[string(ag.UID)], now)
					if in.State != "" && sum.State != in.State {
						continue
					}
					if in.Category != "" && !strings.EqualFold(sum.Category, in.Category) {
						continue
					}
					if cpFilter != "" && !strings.Contains(strings.ToLower(sum.Counterparty), cpFilter) {
						continue
					}
					out = append(out, sum)
				}
				return map[string]any{"agreements": out, "count": len(out)}, nil
			},
		},
		{
			Name:        "get_agreement",
			Description: "Get one agreement with its spec, live SHA-256 signature chain verification, signatures, and audit events.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Agreement object name"},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireAgreementVerb(ctx, call, in.Name, "get"); err != nil {
					return nil, err
				}
				ag, err := loadAgreement(ctx, call, in.Name)
				if err != nil {
					return nil, err
				}
				ws := db.Workspace(call.Cluster)
				sigs, err := contracts.ListSignatures(ctx, ws, string(ag.UID))
				if err != nil {
					return nil, err
				}
				events, err := contracts.ListEvents(ctx, ws, string(ag.UID), 100)
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"agreement":         ag,
					"signatures":        sigs,
					"events":            events,
					"chainVerification": contracts.VerifySignatureChain(sigs),
				}, nil
			},
		},
		{
			Name:        "create_agreement",
			Description: "Create a new draft contract agreement in this workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":              map[string]any{"type": "string"},
					"title":             map[string]any{"type": "string"},
					"counterparty":      map[string]any{"type": "string"},
					"counterpartyEmail": map[string]any{"type": "string"},
					"owner":             map[string]any{"type": "string"},
					"category":          map[string]any{"type": "string"},
					"templateRef":       map[string]any{"type": "string"},
					"valueCents":        map[string]any{"type": "integer"},
					"currency":          map[string]any{"type": "string"},
					"bodyMarkdown":      map[string]any{"type": "string"},
					"effectiveDate":     map[string]any{"type": "string"},
					"expiresAt":         map[string]any{"type": "string"},
					"autoRenew":         map[string]any{"type": "boolean"},
					"renewalNoticeDays": map[string]any{"type": "integer"},
					"signers": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name":  map[string]any{"type": "string"},
								"email": map[string]any{"type": "string"},
								"role":  map[string]any{"type": "string"},
							},
							"required": []string{"name", "email", "role"},
						},
					},
				},
				"required":             []string{"name", "title", "counterparty"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name              string                         `json:"name"`
					Title             string                         `json:"title"`
					Counterparty      string                         `json:"counterparty"`
					CounterpartyEmail string                         `json:"counterpartyEmail"`
					Owner             string                         `json:"owner"`
					Category          string                         `json:"category"`
					TemplateRef       string                         `json:"templateRef"`
					ValueCents        int64                          `json:"valueCents"`
					Currency          string                         `json:"currency"`
					BodyMarkdown      string                         `json:"bodyMarkdown"`
					EffectiveDate     string                         `json:"effectiveDate"`
					ExpiresAt         string                         `json:"expiresAt"`
					AutoRenew         bool                           `json:"autoRenew"`
					RenewalNoticeDays int32                          `json:"renewalNoticeDays"`
					Signers           []contractsv1alpha1.SignerSpec `json:"signers"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireAgreementVerb(ctx, call, "", "create"); err != nil {
					return nil, err
				}
				if in.Category == "" {
					in.Category = "MSA"
				}
				if in.Currency == "" {
					in.Currency = "USD"
				}
				if in.RenewalNoticeDays == 0 {
					in.RenewalNoticeDays = 60
				}
				ag := &contractsv1alpha1.Agreement{
					TypeMeta:   metav1.TypeMeta{APIVersion: contractsv1alpha1.GroupName + "/" + contractsv1alpha1.Version, Kind: "Agreement"},
					ObjectMeta: metav1.ObjectMeta{Name: in.Name},
					Spec: contractsv1alpha1.AgreementSpec{
						Title:             in.Title,
						TemplateRef:       in.TemplateRef,
						Counterparty:      in.Counterparty,
						CounterpartyEmail: in.CounterpartyEmail,
						Owner:             in.Owner,
						Category:          in.Category,
						ValueCents:        in.ValueCents,
						Currency:          in.Currency,
						State:             contractsv1alpha1.StateDraft,
						BodyMarkdown:      in.BodyMarkdown,
						Signers:           in.Signers,
						EffectiveDate:     in.EffectiveDate,
						ExpiresAt:         in.ExpiresAt,
						AutoRenew:         in.AutoRenew,
						RenewalNoticeDays: in.RenewalNoticeDays,
						DocumentSHA256:    contracts.ComputeDocumentHash(in.Title, in.Counterparty, in.BodyMarkdown),
					},
				}
				obj, err := runtime.DefaultUnstructuredConverter.ToUnstructured(ag)
				if err != nil {
					return nil, err
				}
				created, err := call.Workspace.Resource(agreementsGVR).Create(ctx, &unstructured.Unstructured{Object: obj}, metav1.CreateOptions{})
				if err != nil {
					return nil, err
				}
				_, _ = contracts.AppendEvent(ctx, db.Workspace(call.Cluster), contracts.AppendEventInput{
					AgreementUID:  string(created.GetUID()),
					AgreementName: created.GetName(),
					Actor:         callerName(call),
					EventType:     "created",
					Detail:        fmt.Sprintf("Created draft %s agreement for %s.", in.Category, in.Counterparty),
				})
				return map[string]any{"name": created.GetName(), "uid": created.GetUID(), "state": contractsv1alpha1.StateDraft, "documentSHA256": ag.Spec.DocumentSHA256}, nil
			},
		},
		{
			Name:        "send_agreement",
			Description: "Freeze the agreement's document SHA-256 hash and transition it from draft to sent.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string"},
					"note": map[string]any{"type": "string"},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
					Note string `json:"note"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireAgreementVerb(ctx, call, in.Name, "update"); err != nil {
					return nil, err
				}
				res, _, _, err := sendAgreementAction(ctx, db, call, in.Name, in.Note)
				return res, err
			},
		},
		{
			Name:        "sign_agreement",
			Description: "Append a tamper-evident SHA-256 chained signature for an authorized signer on a sent or partially_signed agreement.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":          map[string]any{"type": "string"},
					"signerName":    map[string]any{"type": "string"},
					"signerEmail":   map[string]any{"type": "string"},
					"signerRole":    map[string]any{"type": "string"},
					"signatureText": map[string]any{"type": "string"},
				},
				"required":             []string{"name", "signerEmail", "signatureText"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name          string `json:"name"`
					SignerName    string `json:"signerName"`
					SignerEmail   string `json:"signerEmail"`
					SignerRole    string `json:"signerRole"`
					SignatureText string `json:"signatureText"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireAgreementVerb(ctx, call, in.Name, "update"); err != nil {
					return nil, err
				}
				res, _, _, err := signAgreementAction(ctx, db, call, in.Name, signInput{
					SignerName:    in.SignerName,
					SignerEmail:   in.SignerEmail,
					SignerRole:    in.SignerRole,
					SignatureText: in.SignatureText,
				})
				return res, err
			},
		},
		{
			Name:        "verify_signature_chain",
			Description: "Cryptographically re-verify an agreement's SHA-256 signature hash chain from PostgreSQL and record a chain_verified audit event.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string"},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireAgreementVerb(ctx, call, in.Name, "get"); err != nil {
					return nil, err
				}
				res, _, _, err := verifyChainAction(ctx, db, call, in.Name)
				return res, err
			},
		},
		{
			Name:        "get_upcoming_renewals",
			Description: "List expired, urgent (<=30d), and upcoming (<=withinDays) contract renewals sorted by days until expiry, with ACV-at-risk totals and a 6-month renewal calendar.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"withinDays": map[string]any{"type": "integer", "description": "Horizon in days (default 90, max 730)"},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					WithinDays int `json:"withinDays"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireAgreementVerb(ctx, call, "", "list"); err != nil {
					return nil, err
				}
				return computeRenewals(ctx, db, call, in.WithinDays)
			},
		},
		{
			Name:        "get_integrations",
			Description: "Discover live optional Railgrid platform add-on integrations in this workspace (worksuite, code, agents) with graceful degradation when unbound.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct{}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireAgreementVerb(ctx, call, "", "list"); err != nil {
					return nil, err
				}
				return gatherIntegrations(ctx, call), nil
			},
		},
		{
			Name:        "publish_redline_doc",
			Description: "Compile an executive redline and SHA-256 contract summary and publish it as a Worksuite Document (or return previewMarkdown when Worksuite is unavailable).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":           map[string]any{"type": "string", "description": "Agreement object name"},
					"library":        map[string]any{"type": "string", "description": "Optional Worksuite library name (defaults to first library or virtual 'default')"},
					"title":          map[string]any{"type": "string", "description": "Optional document title override"},
					"redlineSummary": map[string]any{"type": "string", "description": "Summary of clause redlines and negotiated commercial deviations"},
					"riskNotes":      map[string]any{"type": "string", "description": "Legal and deal-desk risk notes or sign-off checklist"},
					"commercialNote": map[string]any{"type": "string", "description": "Optional CRM account/deal or Invoicing AR context"},
					"includeBody":    map[string]any{"type": "boolean", "description": "Include full contract Markdown body snapshot"},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name           string `json:"name"`
					Library        string `json:"library"`
					Title          string `json:"title"`
					RedlineSummary string `json:"redlineSummary"`
					RiskNotes      string `json:"riskNotes"`
					CommercialNote string `json:"commercialNote"`
					IncludeBody    bool   `json:"includeBody"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := requireAgreementVerb(ctx, call, in.Name, "update"); err != nil {
					return nil, err
				}
				return publishRedlineDocAction(ctx, db, call, in.Name, publishRedlineDocInput{
					Library:        in.Library,
					Title:          in.Title,
					RedlineSummary: in.RedlineSummary,
					RiskNotes:      in.RiskNotes,
					CommercialNote: in.CommercialNote,
					IncludeBody:    in.IncludeBody,
				})
			},
		},
	}
}

func decodeToolArgs(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}
