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
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apiserver/pkg/authentication/user"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/virtualworkspace"
	flagsv1alpha1 "github.com/railgrid/addon-samples/addons/flags/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/flags/evaluate"
)

// TestTheAddonInstalls checks that the Go API group, CRD group, verbs, and
// UI resource routes agree before deploying.
func TestTheAddonInstalls(t *testing.T) {
	if _, err := definition().Generate(); err != nil {
		t.Fatalf("the add-on would not install: %v", err)
	}
}

func TestApplyToggleAndKillSwitch(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	flag := &flagsv1alpha1.Flag{
		ObjectMeta: metav1.ObjectMeta{Name: "checkout-v2", Generation: 2},
		Spec: flagsv1alpha1.FlagSpec{
			Key:          "checkout-v2",
			DefaultValue: false,
			Environments: []flagsv1alpha1.EnvironmentRule{
				{
					Name:           "production",
					Enabled:        false,
					RolloutPercent: 25,
					AllowList:      []string{"beta-1"},
					DenyList:       []string{"blocked-1"},
				},
			},
		},
	}

	// Update existing env preserves allow/deny lists and rollout when omitted.
	rule, err := applyToggle(flag, "production", true, nil, "alice@example.com", now)
	if err != nil {
		t.Fatalf("applyToggle failed: %v", err)
	}
	if !rule.Enabled || rule.RolloutPercent != 25 {
		t.Fatalf("unexpected rule after toggle: %+v", rule)
	}
	if len(rule.AllowList) != 1 || rule.AllowList[0] != "beta-1" {
		t.Fatalf("expected allowList preserved, got %+v", rule.AllowList)
	}
	if flag.Status.LastToggledBy != "alice@example.com" {
		t.Fatalf("expected lastToggledBy alice@example.com, got %q", flag.Status.LastToggledBy)
	}
	if flag.Status.LastToggledAt == nil || !flag.Status.LastToggledAt.Time.Equal(now) {
		t.Fatalf("expected lastToggledAt %v, got %v", now, flag.Status.LastToggledAt)
	}
	if flag.Status.ActiveEnvironments != 1 {
		t.Fatalf("expected 1 active environment, got %d", flag.Status.ActiveEnvironments)
	}

	// Upsert new environment with explicit rolloutPercent.
	pct := 40
	staging, err := applyToggle(flag, "staging", true, &pct, "bob@example.com", now.Add(time.Minute))
	if err != nil {
		t.Fatalf("applyToggle upsert failed: %v", err)
	}
	if staging.Name != "staging" || !staging.Enabled || staging.RolloutPercent != 40 {
		t.Fatalf("unexpected upserted rule: %+v", staging)
	}
	if flag.Status.ActiveEnvironments != 2 {
		t.Fatalf("expected 2 active environments, got %d", flag.Status.ActiveEnvironments)
	}

	// Reject out-of-range rolloutPercent.
	bad := 150
	if _, err := applyToggle(flag, "staging", true, &bad, "bob@example.com", now); err == nil {
		t.Fatalf("expected error for rolloutPercent > 100")
	}

	// Kill switch sets spec.killSwitch, zeroes activeEnvironments, records actor.
	applyKillSwitch(flag, true, "oncall@example.com", now.Add(2*time.Minute))
	if !flag.Spec.KillSwitch {
		t.Fatalf("expected killSwitch true")
	}
	if flag.Status.ActiveEnvironments != 0 {
		t.Fatalf("expected 0 activeEnvironments while kill switch active, got %d", flag.Status.ActiveEnvironments)
	}
	if flag.Status.LastToggledBy != "oncall@example.com" {
		t.Fatalf("expected lastToggledBy oncall@example.com, got %q", flag.Status.LastToggledBy)
	}

	// Releasing kill switch restores activeEnvironments count.
	applyKillSwitch(flag, false, "oncall@example.com", now.Add(3*time.Minute))
	if flag.Spec.KillSwitch || flag.Status.ActiveEnvironments != 2 {
		t.Fatalf("expected killSwitch false and 2 activeEnvironments, got %v / %d", flag.Spec.KillSwitch, flag.Status.ActiveEnvironments)
	}
}

func TestVerbHandlers(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := flagsv1alpha1.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	seed := &flagsv1alpha1.Flag{
		TypeMeta:   metav1.TypeMeta{APIVersion: flagsv1alpha1.SchemeGroupVersion.String(), Kind: "Flag"},
		ObjectMeta: metav1.ObjectMeta{Name: "dark-mode", Generation: 1},
		Spec: flagsv1alpha1.FlagSpec{
			Key:          "dark-mode",
			DefaultValue: false,
			Environments: []flagsv1alpha1.EnvironmentRule{
				{Name: "production", Enabled: true, RolloutPercent: 100, DenyList: []string{"blocked"}},
			},
		},
	}
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(seed)
	if err != nil {
		t.Fatalf("ToUnstructured: %v", err)
	}
	gvrList := map[schema.GroupVersionResource]string{
		flagsResource: "FlagList",
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(scheme, gvrList, &unstructured.Unstructured{Object: raw})

	call := addon.Call{
		Request:   virtualworkspace.Request{Name: "dark-mode"},
		Caller:    &user.DefaultInfo{Name: "tester@example.com"},
		Workspace: dyn,
	}

	// evaluate verb respects denyList.
	evalReq := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{"environment":"production","subject":"blocked"}}`))
	evalRec := httptest.NewRecorder()
	handleEvaluate(evalRec, evalReq, call)
	if evalRec.Code != http.StatusOK {
		t.Fatalf("evaluate status %d: %s", evalRec.Code, evalRec.Body.String())
	}
	var evalResp struct {
		Result evaluate.Result `json:"result"`
	}
	if err := json.Unmarshal(evalRec.Body.Bytes(), &evalResp); err != nil {
		t.Fatalf("decode evaluate response: %v", err)
	}
	if evalResp.Result.Value || evalResp.Result.Reason != evaluate.ReasonDenyList {
		t.Fatalf("unexpected evaluate result: %+v", evalResp.Result)
	}

	// toggle verb updates rule and records audit fields.
	togReq := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{"environment":"staging","enabled":true,"rolloutPercent":50,"note":"rollout"}}`))
	togRec := httptest.NewRecorder()
	handleToggle(togRec, togReq, call)
	if togRec.Code != http.StatusOK {
		t.Fatalf("toggle status %d: %s", togRec.Code, togRec.Body.String())
	}
	var togResp struct {
		Result toggleOutput `json:"result"`
	}
	if err := json.Unmarshal(togRec.Body.Bytes(), &togResp); err != nil {
		t.Fatalf("decode toggle response: %v", err)
	}
	if togResp.Result.Environment != "staging" || !togResp.Result.Enabled || togResp.Result.RolloutPercent != 50 {
		t.Fatalf("unexpected toggle result: %+v", togResp.Result)
	}
	if togResp.Result.LastToggledBy != "tester@example.com" || togResp.Result.ActiveEnvironments != 2 {
		t.Fatalf("unexpected toggle audit/count: %+v", togResp.Result)
	}

	// kill-switch verb disables all evaluations.
	ksReq := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{"active":true,"note":"incident-123"}}`))
	ksRec := httptest.NewRecorder()
	handleKillSwitch(ksRec, ksReq, call)
	if ksRec.Code != http.StatusOK {
		t.Fatalf("kill-switch status %d: %s", ksRec.Code, ksRec.Body.String())
	}
	var ksResp struct {
		Result killSwitchOutput `json:"result"`
	}
	if err := json.Unmarshal(ksRec.Body.Bytes(), &ksResp); err != nil {
		t.Fatalf("decode kill-switch response: %v", err)
	}
	if !ksResp.Result.KillSwitch || ksResp.Result.ActiveEnvironments != 0 {
		t.Fatalf("unexpected kill-switch result: %+v", ksResp.Result)
	}

	// evaluate now returns kill_switch.
	evalReq2 := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"input":{"environment":"production","subject":"alice"}}`))
	evalRec2 := httptest.NewRecorder()
	handleEvaluate(evalRec2, evalReq2, call)
	if evalRec2.Code != http.StatusOK {
		t.Fatalf("evaluate after kill-switch status %d: %s", evalRec2.Code, evalRec2.Body.String())
	}
	var evalResp2 struct {
		Result evaluate.Result `json:"result"`
	}
	if err := json.Unmarshal(evalRec2.Body.Bytes(), &evalResp2); err != nil {
		t.Fatalf("decode evaluate response: %v", err)
	}
	if evalResp2.Result.Value || evalResp2.Result.Reason != evaluate.ReasonKillSwitch {
		t.Fatalf("expected kill_switch, got %+v", evalResp2.Result)
	}
}
