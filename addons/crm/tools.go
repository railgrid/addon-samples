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
	"regexp"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/crm/crm"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

var slugNonAlnum = regexp.MustCompile(`[^a-z0-9]+`)

// tools are the CRM add-on's MCP tools. Every tool enforces call.Allowed
// before reading or mutating workspace resources or crm_activities.
func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "search_crm",
			Description: "Search across Accounts, Contacts, Deals, and logged CRM activities in this workspace.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Search keyword (company, contact, deal, owner, note text)."},
					"limit": map[string]any{"type": "integer", "description": "Max hits per category (1-100, default 20)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Query string `json:"query"`
					Limit int    `json:"limit"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				return runUnifiedSearch(ctx, call, db.Workspace(call.Cluster), in.Query, in.Limit)
			},
		},
		{
			Name:        "get_pipeline_summary",
			Description: "Return pipeline deals grouped by stage with counts, total value, weighted forecast, close-month forecast, win-rate funnel, rotten-deal counts, won revenue, and win rate.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := allowResource(ctx, call, dealsResource.Resource, "", "list"); err != nil {
					return nil, err
				}
				deals, err := listDeals(ctx, call.Workspace)
				if err != nil {
					return nil, fmt.Errorf("listing deals failed: %w", err)
				}
				accountNames := map[string]string{}
				if canAccts, _ := checkAllowed(ctx, call, accountsResource.Resource, "", "list"); canAccts {
					if accts, err := listAccounts(ctx, call.Workspace); err == nil {
						for _, a := range accts {
							accountNames[a.Name] = a.Spec.DisplayName
						}
					}
				}
				return crm.ComputePipelineSummary(deals, accountNames, time.Now().UTC()), nil
			},
		},
		{
			Name:        "get_account_360",
			Description: "Fetch a complete 360-degree view of one Account: profile, contacts, deals, and recent activities.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name": map[string]any{"type": "string", "description": "Account object metadata.name."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name string `json:"name"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					return nil, errors.New("name is required")
				}
				if err := allowResource(ctx, call, accountsResource.Resource, name, "get"); err != nil {
					return nil, err
				}
				acct, err := getAccount(ctx, call.Workspace, name)
				if err != nil {
					return nil, fmt.Errorf("reading account %q failed: %w", name, err)
				}
				var contacts []crmv1alpha1.Contact
				if ok, _ := checkAllowed(ctx, call, contactsResource.Resource, "", "list"); ok {
					allContacts, err := listContacts(ctx, call.Workspace)
					if err != nil {
						return nil, err
					}
					for _, c := range allContacts {
						if c.Spec.AccountRef == name {
							contacts = append(contacts, c)
						}
					}
				}
				var deals []crmv1alpha1.Deal
				entityUIDs := []string{string(acct.UID)}
				if ok, _ := checkAllowed(ctx, call, dealsResource.Resource, "", "list"); ok {
					allDeals, err := listDeals(ctx, call.Workspace)
					if err != nil {
						return nil, err
					}
					for _, d := range allDeals {
						if d.Spec.AccountRef == name {
							deals = append(deals, d)
							if d.UID != "" {
								entityUIDs = append(entityUIDs, string(d.UID))
							}
						}
					}
				}
				acts, err := crm.ListActivities(ctx, db.Workspace(call.Cluster), crm.ActivityFilter{
					EntityUIDs: entityUIDs,
					Limit:      30,
				})
				if err != nil {
					return nil, fmt.Errorf("reading account activities failed: %w", err)
				}
				return map[string]any{
					"account":    acct,
					"contacts":   contacts,
					"deals":      deals,
					"activities": acts,
				}, nil
			},
		},
		{
			Name:        "log_crm_activity",
			Description: "Log a note, call, email, or meeting on an Account or Deal.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"entityKind":   map[string]any{"type": "string", "enum": []string{"Account", "Deal"}, "description": "Whether to attach to an Account or Deal."},
					"name":         map[string]any{"type": "string", "description": "Object metadata.name of the Account or Deal."},
					"activityType": map[string]any{"type": "string", "enum": []string{"note", "call", "email", "meeting"}, "description": "Activity type."},
					"subject":      map[string]any{"type": "string", "description": "Short summary line."},
					"body":         map[string]any{"type": "string", "description": "Optional detailed notes."},
					"occurredAt":   map[string]any{"type": "string", "description": "Optional RFC 3339 timestamp; defaults to now."},
				},
				"required":             []string{"entityKind", "name", "activityType", "subject"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					EntityKind   string `json:"entityKind"`
					Name         string `json:"name"`
					ActivityType string `json:"activityType"`
					Subject      string `json:"subject"`
					Body         string `json:"body"`
					OccurredAt   string `json:"occurredAt"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				resource := accountsResource.Resource
				if in.EntityKind == crm.EntityKindDeal {
					resource = dealsResource.Resource
				} else if in.EntityKind != crm.EntityKindAccount {
					return nil, errors.New("entityKind must be Account or Deal")
				}
				if err := allowResource(ctx, call, resource, strings.TrimSpace(in.Name), "update"); err != nil {
					return nil, err
				}
				act, err := logEntityActivity(ctx, call.Workspace, db.Workspace(call.Cluster), in.EntityKind, strings.TrimSpace(in.Name), callerName(call), logActivityInput{
					ActivityType: in.ActivityType,
					Subject:      in.Subject,
					Body:         in.Body,
					OccurredAt:   in.OccurredAt,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"activity": act}, nil
			},
		},
		{
			Name:        "advance_deal_stage",
			Description: "Transition a Deal to a new pipeline stage (lossReason is required for closed-lost) and record a stage_change activity.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":        map[string]any{"type": "string", "description": "Deal object metadata.name."},
					"stage":       map[string]any{"type": "string", "enum": crm.Stages, "description": "Target pipeline stage."},
					"note":        map[string]any{"type": "string", "description": "Optional context note for the timeline."},
					"lossReason":  map[string]any{"type": "string", "description": "Required when moving to closed-lost."},
					"probability": map[string]any{"type": "integer", "description": "Optional override win probability (0-100)."},
				},
				"required":             []string{"name", "stage"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name        string `json:"name"`
					Stage       string `json:"stage"`
					Note        string `json:"note"`
					LossReason  string `json:"lossReason"`
					Probability *int   `json:"probability"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if err := allowResource(ctx, call, dealsResource.Resource, name, "update"); err != nil {
					return nil, err
				}
				return advanceDealStage(ctx, call.Workspace, db.Workspace(call.Cluster), name, callerName(call), advanceStageInput{
					Stage:       in.Stage,
					Note:        in.Note,
					LossReason:  in.LossReason,
					Probability: in.Probability,
				})
			},
		},
		{
			Name:        "create_deal",
			Description: "Create a new Deal opportunity linked to an existing Account.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":              map[string]any{"type": "string", "description": "Optional DNS-label metadata.name; generated from displayName if omitted."},
					"displayName":       map[string]any{"type": "string", "description": "Human-readable opportunity title."},
					"accountRef":        map[string]any{"type": "string", "description": "Existing Account metadata.name."},
					"primaryContactRef": map[string]any{"type": "string", "description": "Optional Contact metadata.name."},
					"amountCents":       map[string]any{"type": "integer", "description": "Deal value in cents (e.g. 5000000 = $50,000)."},
					"currency":          map[string]any{"type": "string", "description": "ISO-4217 currency code (default USD)."},
					"stage":             map[string]any{"type": "string", "enum": crm.Stages, "description": "Initial pipeline stage (default lead)."},
					"probability":       map[string]any{"type": "integer", "description": "Optional win probability 0-100."},
					"expectedCloseDate": map[string]any{"type": "string", "description": "Optional close date YYYY-MM-DD."},
					"owner":             map[string]any{"type": "string", "description": "Deal owner name or email."},
					"nextStep":          map[string]any{"type": "string", "description": "Next action to progress the deal."},
				},
				"required":             []string{"displayName", "accountRef", "amountCents"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name              string `json:"name"`
					DisplayName       string `json:"displayName"`
					AccountRef        string `json:"accountRef"`
					PrimaryContactRef string `json:"primaryContactRef"`
					AmountCents       int64  `json:"amountCents"`
					Currency          string `json:"currency"`
					Stage             string `json:"stage"`
					Probability       *int   `json:"probability"`
					ExpectedCloseDate string `json:"expectedCloseDate"`
					Owner             string `json:"owner"`
					NextStep          string `json:"nextStep"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				if err := allowResource(ctx, call, dealsResource.Resource, "", "create"); err != nil {
					return nil, err
				}
				if err := allowResource(ctx, call, accountsResource.Resource, strings.TrimSpace(in.AccountRef), "get"); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.DisplayName) == "" {
					return nil, errors.New("displayName is required")
				}
				if in.AmountCents < 0 {
					return nil, errors.New("amountCents must be non-negative")
				}
				if _, err := getAccount(ctx, call.Workspace, strings.TrimSpace(in.AccountRef)); err != nil {
					return nil, fmt.Errorf("account %q not found: %w", in.AccountRef, err)
				}
				stage := strings.TrimSpace(in.Stage)
				if stage == "" {
					stage = crm.StageLead
				}
				if !crm.IsValidStage(stage) {
					return nil, fmt.Errorf("invalid stage %q", stage)
				}
				prob := crm.DefaultProbabilityForStage(stage)
				if in.Probability != nil {
					if *in.Probability < 0 || *in.Probability > 100 {
						return nil, errors.New("probability must be between 0 and 100")
					}
					prob = *in.Probability
				}
				currency := strings.TrimSpace(in.Currency)
				if currency == "" {
					currency = "USD"
				}
				name := strings.TrimSpace(in.Name)
				if name == "" {
					name = slugifyDealName(in.DisplayName)
				}
				now := time.Now().UTC()
				deal := &crmv1alpha1.Deal{
					TypeMeta: metav1.TypeMeta{
						APIVersion: crmv1alpha1.SchemeGroupVersion.String(),
						Kind:       "Deal",
					},
					ObjectMeta: metav1.ObjectMeta{
						Name: name,
						Annotations: map[string]string{
							crmv1alpha1.AnnotationLastStage: stage,
						},
					},
					Spec: crmv1alpha1.DealSpec{
						AccountRef:        strings.TrimSpace(in.AccountRef),
						PrimaryContactRef: strings.TrimSpace(in.PrimaryContactRef),
						DisplayName:       strings.TrimSpace(in.DisplayName),
						AmountCents:       in.AmountCents,
						Currency:          currency,
						Stage:             stage,
						Probability:       &prob,
						ExpectedCloseDate: strings.TrimSpace(in.ExpectedCloseDate),
						Owner:             strings.TrimSpace(in.Owner),
						NextStep:          strings.TrimSpace(in.NextStep),
					},
				}
				if deal.Spec.Owner == "" {
					deal.Spec.Owner = callerName(call)
				}
				created, err := createDealObject(ctx, call.Workspace, deal)
				if err != nil {
					return nil, fmt.Errorf("creating deal failed: %w", err)
				}
				if _, err := crm.LogActivity(ctx, db.Workspace(call.Cluster), crm.Activity{
					EntityKind:   crm.EntityKindDeal,
					EntityUID:    string(created.UID),
					EntityName:   created.Name,
					ActivityType: crm.ActivityNote,
					Subject:      "Deal created via assistant",
					Body:         fmt.Sprintf("Initial stage: %s", crm.StageLabel(stage)),
					Actor:        callerName(call),
					OccurredAt:   now,
				}); err != nil {
					klog.FromContext(ctx).Error(err, "failed to record initial activity for new deal", "deal", created.Name)
				} else {
					bumpAccountActivityStatus(ctx, call.Workspace, db.Workspace(call.Cluster), created.Spec.AccountRef)
				}
				return map[string]any{"deal": created}, nil
			},
		},
		{
			Name:        "get_integrations_status",
			Description: "Report live availability and resource counts for optional Railgrid platform integrations (Worksuite, Agents, Code).",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				if err := allowCRMReader(ctx, call); err != nil {
					return nil, err
				}
				return probeIntegrations(ctx, call.Workspace), nil
			},
		},
		{
			Name:        "create_deal_brief",
			Description: "Generate a formatted Mutual Action Plan / Deal Brief Markdown document and publish it into Worksuite (returns markdown preview with available=false if Worksuite is unavailable).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":    map[string]any{"type": "string", "description": "Deal object metadata.name."},
					"library": map[string]any{"type": "string", "description": "Optional Worksuite DocumentLibrary name (auto-discovered or 'default')."},
					"title":   map[string]any{"type": "string", "description": "Optional document title override."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name    string `json:"name"`
					Library string `json:"library"`
					Title   string `json:"title"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if err := allowResource(ctx, call, dealsResource.Resource, name, "get"); err != nil {
					return nil, err
				}
				if err := allowResource(ctx, call, dealsResource.Resource, name, "update"); err != nil {
					return nil, err
				}
				return runCreateDealBrief(ctx, call, db.Workspace(call.Cluster), name, createDocInput{
					Library: in.Library,
					Title:   in.Title,
				})
			},
		},
		{
			Name:        "create_account_qbr_doc",
			Description: "Generate an Account 360 Executive QBR Markdown document and publish it into Worksuite (returns markdown preview with available=false if Worksuite is unavailable).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"name":    map[string]any{"type": "string", "description": "Account object metadata.name."},
					"library": map[string]any{"type": "string", "description": "Optional Worksuite DocumentLibrary name (auto-discovered or 'default')."},
					"title":   map[string]any{"type": "string", "description": "Optional document title override."},
				},
				"required":             []string{"name"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					Name    string `json:"name"`
					Library string `json:"library"`
					Title   string `json:"title"`
				}
				if err := decode(arguments, &in); err != nil {
					return nil, err
				}
				name := strings.TrimSpace(in.Name)
				if err := allowResource(ctx, call, accountsResource.Resource, name, "get"); err != nil {
					return nil, err
				}
				if err := allowResource(ctx, call, accountsResource.Resource, name, "update"); err != nil {
					return nil, err
				}
				return runCreateAccountQBRDoc(ctx, call, db.Workspace(call.Cluster), name, createDocInput{
					Library: in.Library,
					Title:   in.Title,
				})
			},
		},
	}
}

func slugifyDealName(displayName string) string {
	s := strings.ToLower(strings.TrimSpace(displayName))
	s = slugNonAlnum.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-")
	}
	if s == "" {
		s = "deal"
	}
	buf := make([]byte, 3)
	_, _ = rand.Read(buf)
	return s + "-" + hex.EncodeToString(buf)
}

func decode(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}
