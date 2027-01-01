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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/rest"
	ktesting "k8s.io/client-go/testing"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database/databasetest"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
	recruitingv1alpha1 "github.com/railgrid/addon-samples/addons/recruiting/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/recruiting/migrations"
	"github.com/railgrid/addon-samples/addons/recruiting/recruiting"
)

func TestIsIntegrationUnavailable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"not found", apierrors.NewNotFound(schema.GroupResource{Group: "worksuite.railgrid.ai", Resource: "documents"}, "x"), true},
		{"forbidden", apierrors.NewForbidden(schema.GroupResource{Group: "code.railgrid.ai", Resource: "repositories"}, "x", nil), true},
		{"unauthorized", apierrors.NewUnauthorized("no token"), true},
		{"method not supported", apierrors.NewMethodNotSupported(schema.GroupResource{Resource: "documents"}, "list"), true},
		{"no match", &meta.NoResourceMatchError{PartialResource: schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}}, true},
		{"verbcall 404", &verbcall.Error{Status: http.StatusNotFound, Code: "NotFound", Message: "missing"}, true},
		{"verbcall 403", &verbcall.Error{Status: http.StatusForbidden, Code: "Forbidden", Message: "denied"}, true},
		{"verbcall 401", &verbcall.Error{Status: http.StatusUnauthorized, Message: "unauth"}, true},
		{"verbcall 405", &verbcall.Error{Status: http.StatusMethodNotAllowed, Message: "nope"}, true},
		{"verbcall 500", &verbcall.Error{Status: http.StatusInternalServerError, Message: "boom"}, false},
		{"generic db err", apierrors.NewInternalError(context.DeadlineExceeded), false},
	}
	for _, tc := range cases {
		if got := isIntegrationUnavailable(tc.err); got != tc.want {
			t.Fatalf("%s: isIntegrationUnavailable(%v) = %v, want %v", tc.name, tc.err, got, tc.want)
		}
	}
}

func TestIntegrationsEndpointRBACAndDegradation(t *testing.T) {
	eps := endpoints(database.New(database.Options{Migrations: migrations.Files()}))
	var integEP addon.Endpoint
	for _, ep := range eps {
		if ep.Name == "integrations" {
			integEP = ep
		}
	}
	if integEP.Handle == nil {
		t.Fatal("integrations endpoint missing")
	}

	// 1. Forbidden when caller lacks list permission (unconfigured Allowed denies safely with 403).
	req := httptest.NewRequest(http.MethodGet, "/integrations", nil)
	rr := httptest.NewRecorder()
	callDenied := addon.Call{}
	callDenied.Cluster = "ws-test"
	callDenied.Resource = "integrations"
	integEP.Handle(rr, req, callDenied)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when RBAC denies, got %d (%s)", rr.Code, rr.Body.String())
	}

	// 2. Method not allowed for POST.
	req = httptest.NewRequest(http.MethodPost, "/integrations", nil)
	rr = httptest.NewRecorder()
	integEP.Handle(rr, req, callDenied)
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405 for POST, got %d", rr.Code)
	}

	// 3. Nil Workspace degrades cleanly to available: false (never 500).
	out := buildIntegrations(t.Context(), callDenied)
	for _, key := range []string{"worksuite", "code", "agents"} {
		entry, ok := out[key].(map[string]any)
		if !ok || entry["available"] != false {
			t.Fatalf("expected %s.available=false, got %#v", key, out[key])
		}
	}

	// 4. Populated optional platform resources surface counts cleanly.
	scheme := runtime.NewScheme()
	_ = recruitingv1alpha1.AddToScheme(scheme)
	dyn := fake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		worksuiteDocumentsGVR: "DocumentList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
		codeRepositoriesGVR:   "RepositoryList",
		codePullRequestsGVR:   "PullRequestList",
		agentsAgentsGVR:       "AgentList",
	})
	dyn.PrependReactor("list", "documentlibraries", func(ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(worksuiteLibrariesGVR.GroupResource(), "documentlibraries")
	})
	callPop := addon.Call{Workspace: dyn}
	callPop.Cluster = "ws-pop"
	pop := buildIntegrations(t.Context(), callPop)
	wsMap := pop["worksuite"].(map[string]any)
	if wsMap["available"] != true {
		t.Fatalf("expected worksuite available=true when documents list succeeds, got %#v", wsMap)
	}
	libs := wsMap["libraries"].([]map[string]any)
	if len(libs) != 1 || libs[0]["name"] != "default" {
		t.Fatalf("expected virtual default library fallback, got %#v", libs)
	}
	if pop["code"].(map[string]any)["available"] != true {
		t.Fatalf("expected code available=true, got %#v", pop["code"])
	}
	if pop["agents"].(map[string]any)["available"] != true {
		t.Fatalf("expected agents available=true, got %#v", pop["agents"])
	}
}

func TestPublishPacketDegradesGracefullyWithoutWorksuite(t *testing.T) {
	origCheck := checkAllowed
	checkAllowed = func(context.Context, addon.Call, schema.GroupVersionResource, string, string) error { return nil }
	t.Cleanup(func() { checkAllowed = origCheck })

	db := databasetest.Open(t, migrations.Files())
	ctx := t.Context()

	scheme := runtime.NewScheme()
	if err := recruitingv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	job := &recruitingv1alpha1.JobOpening{
		ObjectMeta: metav1.ObjectMeta{Name: "staff-eng", UID: "job-uid-1"},
		Spec: recruitingv1alpha1.JobOpeningSpec{
			Title:          "Staff Platform Engineer",
			Code:           "REQ-2026-014",
			HiringManager:  "Maya Lin",
			Recruiter:      "Jordan Brooks",
			RubricCriteria: []string{"Technical Depth", "System Design"},
		},
	}
	cand := &recruitingv1alpha1.Candidate{
		ObjectMeta: metav1.ObjectMeta{Name: "elena-rostova", UID: "cand-uid-1"},
		Spec: recruitingv1alpha1.CandidateSpec{
			JobRef:         "staff-eng",
			FullName:       "Elena Rostova",
			Email:          "elena@example.org",
			Source:         "referral",
			Stage:          "offer",
			CurrentCompany: "CloudScale",
			AppliedAt:      "2026-12-10",
			StageEnteredAt: "2026-12-27",
		},
	}
	dyn := fake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		jobOpeningsRes:        "JobOpeningList",
		candidatesRes:         "CandidateList",
		worksuiteLibrariesGVR: "DocumentLibraryList",
	}, job, cand)

	// Return NotFound for documentlibraries to verify graceful fallback to virtual "default".
	dyn.PrependReactor("list", "documentlibraries", func(ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewNotFound(worksuiteLibrariesGVR.GroupResource(), "documentlibraries")
	})

	ws := db.Workspace("ws-packet")
	if _, err := recruiting.SubmitScorecard(ctx, ws, recruiting.ScorecardInput{
		CandidateUID:     "cand-uid-1",
		CandidateName:    "elena-rostova",
		JobName:          "staff-eng",
		Stage:            "onsite",
		InterviewerName:  "Maya Lin",
		InterviewerEmail: "maya@company.io",
		Recommendation:   recruiting.RecStrongYes,
		OverallScore:     4,
		CriteriaScores:   map[string]int32{"Technical Depth": 4, "System Design": 4},
		Strengths:        "Clear architectural rigor.",
		Summary:          "Strong hire.",
	}); err != nil {
		t.Fatal(err)
	}

	// Case A: nil call.Config -> HTTP 200 available:false + previewMarkdown
	callNilCfg := addon.Call{
		Workspace: dyn,
	}
	callNilCfg.Cluster = "ws-packet"
	out, status, _, err := executePublishPacket(ctx, db, callNilCfg, "elena-rostova", publishPacketInput{CustomNotes: "Ready for VP sign-off."})
	if err != nil || status != http.StatusOK {
		t.Fatalf("expected 200 with nil config, got status=%d err=%v", status, err)
	}
	if out["available"] != false || out["libraryName"] != "default" {
		t.Fatalf("unexpected fallback output: %#v", out)
	}
	md, _ := out["previewMarkdown"].(string)
	if !strings.Contains(md, "Elena Rostova") || !strings.Contains(md, "Strong Hire") || !strings.Contains(md, "Ready for VP sign-off.") {
		t.Fatalf("previewMarkdown missing expected sections:\n%s", md)
	}

	// Case B: Worksuite virtual create-document returns 404 -> HTTP 200 available:false + previewMarkdown
	var hitDefaultCreate bool
	var hitGetDefault bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && strings.Contains(r.URL.Path, "documentlibraries/default") {
			hitGetDefault = true
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "documentlibraries/default/create-document") {
			hitDefaultCreate = true
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"kind":"Status","status":"Failure","message":"not found","code":404}`))
	}))
	defer srv.Close()

	callWith404 := callNilCfg
	callWith404.Config = &rest.Config{Host: srv.URL}
	out404, status404, _, err404 := executePublishPacket(ctx, db, callWith404, "elena-rostova", publishPacketInput{})
	if err404 != nil || status404 != http.StatusOK || out404["available"] != false {
		t.Fatalf("expected 200 available:false on 404, got status=%d err=%v out=%#v", status404, err404, out404)
	}
	if hitGetDefault {
		t.Fatal("must NEVER pre-GET documentlibraries/default")
	}
	if !hitDefaultCreate {
		t.Fatal("expected direct POST to documentlibraries/default/create-document")
	}

	// Case C: Worksuite succeeds -> returns available:true and saves docRef
	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"result":{"document":{"name":"interview-elena-123","title":"Interview Packet: Elena Rostova"}}}`))
	}))
	defer srvOK.Close()

	callOK := callNilCfg
	callOK.Config = &rest.Config{Host: srvOK.URL}
	outOK, statusOK, _, errOK := executePublishPacket(ctx, db, callOK, "elena-rostova", publishPacketInput{})
	if errOK != nil || statusOK != http.StatusOK || outOK["available"] != true || outOK["documentRef"] != "interview-elena-123" {
		t.Fatalf("expected 200 available:true, got status=%d err=%v out=%#v", statusOK, errOK, outOK)
	}

	// Verify Candidate CR persisted InterviewPacketDocRef.
	got, err := getCandidate(ctx, callOK, "elena-rostova")
	if err != nil || got.Spec.InterviewPacketDocRef != "interview-elena-123" {
		t.Fatalf("expected candidate interviewPacketDocRef persisted, got %+v err=%v", got, err)
	}
}

func TestBuildInterviewPacketMarkdownEmptyStageSafe(t *testing.T) {
	md := buildInterviewPacketMarkdown(
		recruiting.CandidateView{Name: "new-cand", FullName: "New Cand", Email: "new@ex.com", JobRef: "role-1"},
		nil,
		nil,
		nil,
		recruiting.ComputeConsensus(nil),
		"",
	)
	if !strings.Contains(md, "# Interview Packet & Offer Brief: New Cand") || !strings.Contains(md, "Pending") {
		t.Fatalf("unexpected markdown:\n%s", md)
	}
	_ = time.Now()
}

func TestQABackendErrorAndRBACFixes(t *testing.T) {
	// classifyKubeListErr never misclassifies K8s failures as 503 DatabaseUnavailable.
	if st, code, _ := classifyKubeListErr(apierrors.NewBadRequest("bad selector")); st != http.StatusBadRequest || code != "BadInput" {
		t.Fatalf("expected 400 BadInput, got %d %s", st, code)
	}
	if st, code, _ := classifyKubeListErr(apierrors.NewForbidden(jobOpeningsRes.GroupResource(), "", nil)); st != http.StatusForbidden || code != "Forbidden" {
		t.Fatalf("expected 403 Forbidden, got %d %s", st, code)
	}
	if st, code, _ := classifyKubeListErr(apierrors.NewInternalError(context.DeadlineExceeded)); st != http.StatusBadGateway || code != "UpstreamError" {
		t.Fatalf("expected 502 UpstreamError, got %d %s", st, code)
	}

	// executeUpdateJobState maps K8s BadRequest -> 400 BadInput and generic K8s error -> 502 UpstreamError.
	scheme := runtime.NewScheme()
	_ = recruitingv1alpha1.AddToScheme(scheme)
	dynBad := fake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		jobOpeningsRes: "JobOpeningList",
		candidatesRes:  "CandidateList",
	})
	dynBad.PrependReactor("get", "jobopenings", func(ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewBadRequest("malformed request")
	})
	call := addon.Call{Workspace: dynBad}
	call.Cluster = "ws-err"
	if _, st, code, err := executeUpdateJobState(t.Context(), call, "req-1", updateJobStateInput{State: "paused"}); err == nil || st != http.StatusBadRequest || code != "BadInput" {
		t.Fatalf("expected 400 BadInput, got st=%d code=%s err=%v", st, code, err)
	}

	// executeAdvanceStage with empty JobRef must NOT call checkAllowed for jobopenings.
	origCheck := checkAllowed
	var jobSARCalls int
	checkAllowed = func(_ context.Context, _ addon.Call, gvr schema.GroupVersionResource, _ string, _ string) error {
		if gvr == jobOpeningsRes {
			jobSARCalls++
		}
		return nil
	}
	t.Cleanup(func() { checkAllowed = origCheck })

	db := databasetest.Open(t, migrations.Files())
	candNoJob := &recruitingv1alpha1.Candidate{
		ObjectMeta: metav1.ObjectMeta{Name: "unlinked-cand", UID: "uid-unlinked"},
		Spec:       recruitingv1alpha1.CandidateSpec{FullName: "Unlinked", Email: "u@ex.com", Stage: "applied"},
	}
	dynCand := fake.NewSimpleDynamicClientWithCustomListKinds(scheme, map[schema.GroupVersionResource]string{
		jobOpeningsRes: "JobOpeningList",
		candidatesRes:  "CandidateList",
	}, candNoJob)
	callCand := addon.Call{Workspace: dynCand}
	callCand.Cluster = "ws-unlinked"
	if _, st, code, err := executeAdvanceStage(t.Context(), db, callCand, "unlinked-cand", advanceStageInput{Stage: "screen"}); err != nil {
		t.Fatalf("advanceStage empty jobRef failed: st=%d code=%s err=%v", st, code, err)
	}
	if jobSARCalls != 0 {
		t.Fatalf("expected 0 jobopenings SAR calls for empty jobRef, got %d", jobSARCalls)
	}
}
