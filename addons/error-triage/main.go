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

// The error-triage add-on: aggregates production exceptions from mock, Sentry,
// and Rollbar sources into ErrorIssue objects, records durable triage audit
// trails in Postgres, and exposes triage verbs, MCP tools, and console pages.
package main

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"

	extensionsv1alpha1 "github.com/railgrid/railgrid/apis/extensions/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/install"

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/error-triage/controllers"
	"github.com/railgrid/addon-samples/addons/error-triage/migrations"
	"github.com/railgrid/addon-samples/addons/error-triage/providers"
	"github.com/railgrid/addon-samples/addons/error-triage/triage"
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
	errorIssues  = errorsv1alpha1.SchemeGroupVersion.WithResource("errorissues")
	errorSources = errorsv1alpha1.SchemeGroupVersion.WithResource("errorsources")
)

func loadIssue(w http.ResponseWriter, r *http.Request, call addon.Call) (*errorsv1alpha1.ErrorIssue, bool) {
	obj, err := call.Workspace.Resource(errorIssues).Get(r.Context(), call.Name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", "no ErrorIssue "+call.Name)
		return nil, false
	}
	if err != nil {
		addon.Fail(w, http.StatusBadGateway, "Unavailable", "reading the ErrorIssue failed")
		return nil, false
	}
	var issue errorsv1alpha1.ErrorIssue
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &issue); err != nil {
		addon.Fail(w, http.StatusInternalServerError, "Internal", "the ErrorIssue cannot be read")
		return nil, false
	}
	return &issue, true
}

func updateIssueStatus(ctx context.Context, call addon.Call, issue *errorsv1alpha1.ErrorIssue) error {
	phase := triage.EffectivePhase(issue.Status)
	issue.Status.Phase = phase
	issue.Status.ObservedGeneration = issue.Generation
	meta.SetStatusCondition(&issue.Status.Conditions, metav1.Condition{
		Type:               errorsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             phase,
		Message:            "ErrorIssue is " + phase + ".",
		ObservedGeneration: issue.Generation,
	})
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(issue)
	if err != nil {
		return err
	}
	u := &unstructured.Unstructured{Object: raw}
	_, err = call.Workspace.Resource(errorIssues).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	return err
}

// syncUpstreamStatus pushes a phase change to Sentry or Rollbar if applicable.
// Failures are returned as a human-readable suffix without failing local triage.
func syncUpstreamStatus(ctx context.Context, registry *providers.Registry, call addon.Call, issue *errorsv1alpha1.ErrorIssue, phase string) string {
	if strings.TrimSpace(issue.Spec.SourceRef) == "" || strings.TrimSpace(issue.Spec.ExternalID) == "" {
		return ""
	}
	rawSrc, err := call.Workspace.Resource(errorSources).Get(ctx, issue.Spec.SourceRef, metav1.GetOptions{})
	if err != nil {
		return ""
	}
	var src errorsv1alpha1.ErrorSource
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(rawSrc.Object, &src); err != nil {
		return ""
	}
	provName := strings.ToLower(strings.TrimSpace(src.Spec.Provider))
	if provName == "" || provName == errorsv1alpha1.ProviderMock {
		return ""
	}
	prov, err := registry.Get(provName)
	if err != nil {
		return ""
	}
	token, err := controllers.ReadProviderToken(ctx, call.Workspace, src.Spec.SecretRef)
	if err != nil {
		klog.FromContext(ctx).Info("Skipping upstream status sync; secret unavailable", "source", src.Name, "provider", provName)
		return " (upstream sync skipped: secret unavailable)"
	}
	cfg := providers.SourceConfig{
		Organization: src.Spec.Organization,
		Project:      src.Spec.Project,
		BaseURL:      src.Spec.BaseURL,
		Token:        token,
	}
	if err := prov.UpdateStatus(ctx, cfg, issue.Spec.ExternalID, phase); err != nil {
		klog.FromContext(ctx).Error(err, "Upstream provider status sync failed", "source", src.Name, "provider", provName, "issue", issue.Name)
		return " (upstream sync failed)"
	}
	return " (synced to " + provName + ")"
}

func assignIssue(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		var in triage.AssignInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		issue, ok := loadIssue(w, r, call)
		if !ok {
			return
		}
		nextStatus, detail, err := triage.ApplyAssign(issue.Status, in)
		if err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		now := time.Now().UTC()
		entry, err := triage.Record(r.Context(), db.Workspace(call.Cluster), string(issue.UID), triage.ActionAssign, call.Caller.GetName(), detail, now)
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		issue.Status = nextStatus
		if err := updateIssueStatus(r.Context(), call, issue); err != nil {
			addon.Fail(w, http.StatusBadGateway, "UpdateFailed", "updating ErrorIssue status failed")
			return
		}
		addon.Result(w, map[string]any{"status": issue.Status, "entry": entry})
	}
}

func resolveIssue(db *database.DB, registry *providers.Registry) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		var in triage.ResolveInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		issue, ok := loadIssue(w, r, call)
		if !ok {
			return
		}
		now := time.Now().UTC()
		nextStatus, detail, err := triage.ApplyResolve(issue.Status, call.Caller.GetName(), now, in)
		if err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		detail += syncUpstreamStatus(r.Context(), registry, call, issue, errorsv1alpha1.PhaseResolved)
		entry, err := triage.Record(r.Context(), db.Workspace(call.Cluster), string(issue.UID), triage.ActionResolve, call.Caller.GetName(), detail, now)
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		issue.Status = nextStatus
		if err := updateIssueStatus(r.Context(), call, issue); err != nil {
			addon.Fail(w, http.StatusBadGateway, "UpdateFailed", "updating ErrorIssue status failed")
			return
		}
		addon.Result(w, map[string]any{"status": issue.Status, "entry": entry})
	}
}

func ignoreIssue(db *database.DB, registry *providers.Registry) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		var in triage.IgnoreInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		issue, ok := loadIssue(w, r, call)
		if !ok {
			return
		}
		nextStatus, detail, err := triage.ApplyIgnore(issue.Status, in)
		if err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		now := time.Now().UTC()
		detail += syncUpstreamStatus(r.Context(), registry, call, issue, errorsv1alpha1.PhaseIgnored)
		entry, err := triage.Record(r.Context(), db.Workspace(call.Cluster), string(issue.UID), triage.ActionIgnore, call.Caller.GetName(), detail, now)
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		issue.Status = nextStatus
		if err := updateIssueStatus(r.Context(), call, issue); err != nil {
			addon.Fail(w, http.StatusBadGateway, "UpdateFailed", "updating ErrorIssue status failed")
			return
		}
		addon.Result(w, map[string]any{"status": issue.Status, "entry": entry})
	}
}

func reopenIssue(db *database.DB, registry *providers.Registry) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		var in triage.ReopenInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		issue, ok := loadIssue(w, r, call)
		if !ok {
			return
		}
		nextStatus, detail, err := triage.ApplyReopen(issue.Status, in)
		if err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		now := time.Now().UTC()
		detail += syncUpstreamStatus(r.Context(), registry, call, issue, errorsv1alpha1.PhaseUnresolved)
		entry, err := triage.Record(r.Context(), db.Workspace(call.Cluster), string(issue.UID), triage.ActionReopen, call.Caller.GetName(), detail, now)
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		issue.Status = nextStatus
		if err := updateIssueStatus(r.Context(), call, issue); err != nil {
			addon.Fail(w, http.StatusBadGateway, "UpdateFailed", "updating ErrorIssue status failed")
			return
		}
		addon.Result(w, map[string]any{"status": issue.Status, "entry": entry})
	}
}

func readTriageLog(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		issue, ok := loadIssue(w, r, call)
		if !ok {
			return
		}
		entries, err := triage.List(r.Context(), db.Workspace(call.Cluster), string(issue.UID), limit)
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		addon.Result(w, map[string]any{"entries": entries})
	}
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}

func main() {
	db := database.New(database.Options{Migrations: migrations.Files()})
	registry := providers.DefaultRegistry()
	addon.Main(definition(db, registry))
}

func definition(db *database.DB, registry *providers.Registry) addon.Addon {
	return addon.Addon{
		Name:        "error-triage",
		Group:       errorsv1alpha1.GroupName,
		Version:     errorsv1alpha1.Version,
		AddToScheme: errorsv1alpha1.AddToScheme,
		CRDs:        crds(),
		Spec: extensionsv1alpha1.AddonSpec{
			Description: "Production error triage queue with mock, Sentry, and Rollbar sources and durable Postgres audit logs.",
		},
		Claims: []install.Claim{
			{
				Group:       "",
				Resource:    "secrets",
				Verbs:       []string{"get"},
				MatchLabels: map[string]string{controllers.SecretOwnerLabel: controllers.SecretOwnerValue},
			},
		},
		Verbs: []addon.Verb{
			{Resource: "errorissues", Name: "assign", Handle: assignIssue(db)},
			{Resource: "errorissues", Name: "resolve", Handle: resolveIssue(db, registry)},
			{Resource: "errorissues", Name: "ignore", Handle: ignoreIssue(db, registry)},
			{Resource: "errorissues", Name: "reopen", Handle: reopenIssue(db, registry)},
			{Resource: "errorissues", Name: "triage-log", ReadOnly: true, Handle: readTriageLog(db)},
		},
		Tools: tools(db, registry),
		Controllers: []func(mcmanager.Manager) error{
			controllers.SetupErrorSources(registry),
			controllers.SetupErrorIssues(db),
		},
		Dependencies: []addon.Dependency{db},
		UI: &addon.UI{
			Files: portalFiles(),
			Pages: []extensionsv1alpha1.AddonPage{
				{DisplayName: "Error Queue", Path: "issues"},
				{DisplayName: "Sources", Path: "sources"},
			},
			ResourceRoutes: []extensionsv1alpha1.AddonResourceRoute{
				{Resource: "errorissues", PathTemplate: "issues/{name}"},
				{Resource: "errorsources", PathTemplate: "sources/{name}"},
			},
		},
	}
}
