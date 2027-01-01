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
	"net/http"
	"net/http/httptest"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apiserver/pkg/authentication/user"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	k8stesting "k8s.io/client-go/testing"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/crm/crm"
	"github.com/railgrid/addon-samples/addons/crm/migrations"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

func TestDefinitionValidatesOptionalUsesAndSkills(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	def := definition(db)
	if len(def.Spec.Requires) != 3 {
		t.Fatalf("expected 3 optional requires, got %+v", def.Spec.Requires)
	}
	for _, req := range def.Spec.Requires {
		if !req.Optional {
			t.Fatalf("requirement %q must have Optional: true", req.Name)
		}
	}
	if _, err := def.Generate(); err != nil {
		t.Fatalf("def.Generate() failed (validateUses/skills/crds): %v", err)
	}
}

func TestProbeIntegrationsGracefulWhenUnavailable(t *testing.T) {
	scheme := runtime.NewScheme()
	listKinds := map[schema.GroupVersionResource]string{
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		agentsAgentsGVR:       "AgentList",
		agentsRunsGVR:         "RunList",
		codeRepositoriesGVR:   "RepositoryList",
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, listKinds)
	dyn.PrependReactor("list", "*", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(action.GetResource().GroupResource(), "")
	})
	status := probeIntegrations(t.Context(), dyn)
	if status.Worksuite.Available || status.Agents.Available || status.Code.Available {
		t.Fatalf("expected all integrations unavailable on NotFound, got %+v", status)
	}
	if status.Worksuite.Group != worksuiteGroup || status.Agents.Group != agentsGroup || status.Code.Group != codeGroup {
		t.Fatalf("unexpected groups in status: %+v", status)
	}
}

func TestCreateDealBriefAndAccountQBRDoc(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ws := db.Workspace("ws-docs")
	ctx := t.Context()

	scheme := runtime.NewScheme()
	if err := crmv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	acct := &crmv1alpha1.Account{
		TypeMeta:   metav1.TypeMeta{APIVersion: crmv1alpha1.SchemeGroupVersion.String(), Kind: "Account"},
		ObjectMeta: metav1.ObjectMeta{Name: "acme", UID: types.UID("uid-acct")},
		Spec:       crmv1alpha1.AccountSpec{DisplayName: "Acme Cloud", Tier: "enterprise", ArrCents: 200_000_00},
	}
	contact := &crmv1alpha1.Contact{
		TypeMeta:   metav1.TypeMeta{APIVersion: crmv1alpha1.SchemeGroupVersion.String(), Kind: "Contact"},
		ObjectMeta: metav1.ObjectMeta{Name: "maya", UID: types.UID("uid-c1")},
		Spec:       crmv1alpha1.ContactSpec{AccountRef: "acme", FullName: "Maya Patel", Role: "champion", Email: "maya@acme.io"},
	}
	deal := &crmv1alpha1.Deal{
		TypeMeta:   metav1.TypeMeta{APIVersion: crmv1alpha1.SchemeGroupVersion.String(), Kind: "Deal"},
		ObjectMeta: metav1.ObjectMeta{Name: "acme-q1", UID: types.UID("uid-deal")},
		Spec: crmv1alpha1.DealSpec{
			AccountRef:  "acme",
			DisplayName: "Acme Q1 Expansion",
			AmountCents: 75_000_00,
			Stage:       crm.StageProposal,
		},
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		worksuiteLibrariesGVR: "DocumentLibraryList",
	}, acct, contact, deal)

	call := addon.Call{
		Caller:    &user.DefaultInfo{Name: "alice"},
		Workspace: dyn,
		Config:    &rest.Config{Host: "https://example.invalid"},
	}

	origCallVerb := callVerb
	t.Cleanup(func() { callVerb = origCallVerb })

	// 1. Graceful fallback when Worksuite returns 404.
	callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, lib, verb string, _ any, _ any) error {
		if lib != defaultWorksuiteLibrary || verb != "create-document" {
			t.Fatalf("expected virtual default/create-document, got %s/%s", lib, verb)
		}
		return &verbcall.Error{Verb: verb, Status: http.StatusNotFound, Code: "NotFound", Message: "not bound"}
	}
	unavail, err := runCreateDealBrief(ctx, call, ws, "acme-q1", createDocInput{})
	if err != nil {
		t.Fatalf("expected graceful unavailable result, got error: %v", err)
	}
	if unavail.Available || unavail.Library != "default" || unavail.Markdown == "" {
		t.Fatalf("unexpected unavailable brief result: %+v", unavail)
	}

	// 2. Success path publishes doc into virtual default library and logs CRM activity.
	callVerb = func(_ context.Context, _ *rest.Config, _ schema.GroupVersionResource, lib, verb string, input, out any) error {
		m := input.(map[string]any)
		raw, _ := json.Marshal(map[string]any{
			"document": map[string]any{
				"name":  m["name"],
				"title": m["title"],
				"uid":   "doc-uid-123",
			},
		})
		return json.Unmarshal(raw, out)
	}
	brief, err := runCreateDealBrief(ctx, call, ws, "acme-q1", createDocInput{})
	if err != nil {
		t.Fatalf("runCreateDealBrief success path: %v", err)
	}
	if !brief.Available || brief.Document == nil || brief.Document.UID != "doc-uid-123" || brief.Activity == nil {
		t.Fatalf("unexpected brief success result: %+v", brief)
	}

	qbr, err := runCreateAccountQBRDoc(ctx, call, ws, "acme", createDocInput{})
	if err != nil {
		t.Fatalf("runCreateAccountQBRDoc success path: %v", err)
	}
	if !qbr.Available || qbr.Document == nil || qbr.Activity == nil {
		t.Fatalf("unexpected qbr success result: %+v", qbr)
	}
}

func TestIntegrationsEndpointEnforcesRBAC(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	var integrationsEP *addon.Endpoint
	for _, ep := range endpoints(db) {
		if ep.Name == "integrations" {
			cp := ep
			integrationsEP = &cp
			break
		}
	}
	if integrationsEP == nil {
		t.Fatal("integrations endpoint not registered")
	}

	req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
	rec := httptest.NewRecorder()
	// Zero-value addon.Call has no authorizer/grant: must fail closed with HTTP 403.
	integrationsEP.Handle(rec, req, addon.Call{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("GET /integrations without RBAC grant returned %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
}

func TestRespondDomainErrorMapsWrappedAndVerbcallErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{
			name:       "wrapped badInputError",
			err:        fmt.Errorf("outer: %w", badInputError{"missing stage"}),
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "not found",
			err:        apierrors.NewNotFound(dealsResource.GroupResource(), "missing"),
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "wrapped verbcall 409 conflict",
			err:        fmt.Errorf("creating worksuite document: %w", &verbcall.Error{Verb: "create-document", Status: http.StatusConflict, Code: "AlreadyExists", Message: "doc exists"}),
			wantStatus: http.StatusConflict,
		},
		{
			name:       "wrapped verbcall 500 maps to 502 not 503",
			err:        fmt.Errorf("creating worksuite document: %w", &verbcall.Error{Verb: "create-document", Status: http.StatusInternalServerError, Code: "Internal", Message: "boom"}),
			wantStatus: http.StatusBadGateway,
		},
		{
			name:       "wrapped verbcall 0 maps to 502 not 503",
			err:        fmt.Errorf("creating worksuite document: %w", &verbcall.Error{Verb: "create-document", Code: "Internal", Message: "boom"}),
			wantStatus: http.StatusBadGateway,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", nil)
			rec := httptest.NewRecorder()
			respondDomainError(rec, req, tc.err)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.wantStatus, rec.Body.String())
			}
		})
	}
}

func TestVerbsAdvanceStageAndLogActivity(t *testing.T) {
	db := databasetest.Open(t, migrations.Files())
	ws := db.Workspace("ws-verbs")
	ctx := t.Context()

	scheme := runtime.NewScheme()
	if err := crmv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	acct := &crmv1alpha1.Account{
		TypeMeta:   metav1.TypeMeta{APIVersion: crmv1alpha1.SchemeGroupVersion.String(), Kind: "Account"},
		ObjectMeta: metav1.ObjectMeta{Name: "acme", UID: types.UID("uid-acct")},
		Spec:       crmv1alpha1.AccountSpec{DisplayName: "Acme Cloud", Tier: "enterprise"},
	}
	deal := &crmv1alpha1.Deal{
		TypeMeta:   metav1.TypeMeta{APIVersion: crmv1alpha1.SchemeGroupVersion.String(), Kind: "Deal"},
		ObjectMeta: metav1.ObjectMeta{Name: "acme-q1", UID: types.UID("uid-deal")},
		Spec: crmv1alpha1.DealSpec{
			AccountRef:  "acme",
			DisplayName: "Acme Q1 Expansion",
			AmountCents: 75_000_00,
			Stage:       crm.StageQualified,
		},
	}
	dyn := dynamicfake.NewSimpleDynamicClient(scheme, acct, deal)

	// Missing lossReason for closed-lost must fail.
	if _, err := advanceDealStage(ctx, dyn, ws, "acme-q1", "alice", advanceStageInput{Stage: crm.StageClosedLost}); err == nil {
		t.Fatal("expected error when lossReason missing for closed-lost")
	}

	// Valid transition logs stage_change and bumps statuses.
	res, err := advanceDealStage(ctx, dyn, ws, "acme-q1", "alice", advanceStageInput{
		Stage: crm.StageProposal,
		Note:  "Sent redlines and pricing table.",
	})
	if err != nil {
		t.Fatalf("advanceDealStage: %v", err)
	}
	if res["stage"] != crm.StageProposal {
		t.Fatalf("got stage %v, want proposal", res["stage"])
	}

	// Log a call on the deal and a meeting on the account.
	if _, err := logEntityActivity(ctx, dyn, ws, crm.EntityKindDeal, "acme-q1", "bob", logActivityInput{
		ActivityType: crm.ActivityCall,
		Subject:      "Pricing review call",
		Body:         "Agreed on annual prepay.",
	}); err != nil {
		t.Fatalf("logEntityActivity deal: %v", err)
	}
	if _, err := logEntityActivity(ctx, dyn, ws, crm.EntityKindAccount, "acme", "carol", logActivityInput{
		ActivityType: crm.ActivityMeeting,
		Subject:      "QBR kickoff",
		Body:         "Reviewed adoption metrics.",
	}); err != nil {
		t.Fatalf("logEntityActivity account: %v", err)
	}

	gotDeal, err := getDeal(ctx, dyn, "acme-q1")
	if err != nil {
		t.Fatal(err)
	}
	if gotDeal.Spec.Stage != crm.StageProposal || gotDeal.Spec.Probability == nil || *gotDeal.Spec.Probability != 50 {
		t.Fatalf("unexpected deal spec after advance: %+v", gotDeal.Spec)
	}
	if gotDeal.Status.ActivityCount != 2 {
		t.Fatalf("deal activityCount = %d, want 2", gotDeal.Status.ActivityCount)
	}
	gotAcct, err := getAccount(ctx, dyn, "acme")
	if err != nil {
		t.Fatal(err)
	}
	if gotAcct.Status.ActivityCount != 3 {
		t.Fatalf("account activityCount = %d, want 3", gotAcct.Status.ActivityCount)
	}
}
