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
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/discovery"
	"k8s.io/klog/v2"
	sigsyaml "sigs.k8s.io/yaml"

	experimentsv1alpha1 "github.com/railgrid/addon-samples/addons/experiments/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/experiments/experiments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

// Optional platform add-on GVRs. Every call against these MUST degrade
// gracefully via isOptionalAPIUnavailable when unbound or forbidden.
var (
	semanticModelsGVR = schema.GroupVersionResource{Group: "semantic-ai.railgrid.ai", Version: "v1alpha1", Resource: "semanticmodels"}
	warehousesGVR     = schema.GroupVersionResource{Group: "data-warehouse.railgrid.ai", Version: "v1alpha1", Resource: "warehouses"}
	warehouseTblsGVR  = schema.GroupVersionResource{Group: "data-warehouse.railgrid.ai", Version: "v1alpha1", Resource: "tables"}
	worksuiteDocsGVR  = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documents"}
	worksuiteLibsGVR  = schema.GroupVersionResource{Group: "worksuite.railgrid.ai", Version: "v1alpha1", Resource: "documentlibraries"}
	codeReposGVR      = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "repositories"}
	codePRsGVR        = schema.GroupVersionResource{Group: "code.railgrid.ai", Version: "v1alpha1", Resource: "pullrequests"}
	factoryPipesGVR   = schema.GroupVersionResource{Group: "factory.providers.railgrid.ai", Version: "v1alpha1", Resource: "pipelines"}
	factoryItemsGVR   = schema.GroupVersionResource{Group: "factory.providers.railgrid.ai", Version: "v1alpha1", Resource: "workitems"}
	agentsGVR         = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "agents"}
	agentRunsGVR      = schema.GroupVersionResource{Group: "agents.ai.railgrid.ai", Version: "v1alpha1", Resource: "runs"}
)

const integrationProbeTimeout = 5 * time.Second

// IntegrationResource is a brief summary of a live resource from a bound platform add-on.
type IntegrationResource struct {
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName,omitempty"`
	Kind        string            `json:"kind,omitempty"`
	Subtitle    string            `json:"subtitle,omitempty"`
	Status      string            `json:"status,omitempty"`
	URL         string            `json:"url,omitempty"`
	Meta        map[string]string `json:"meta,omitempty"`
}

// IntegrationStatus reports live availability and brief resources for one platform add-on.
type IntegrationStatus struct {
	Addon          string                `json:"addon"`
	Group          string                `json:"group"`
	Available      bool                  `json:"available"`
	Count          int                   `json:"count"`
	SecondaryCount int                   `json:"secondaryCount,omitempty"`
	Reason         string                `json:"reason,omitempty"`
	Items          []IntegrationResource `json:"items"`
	Secondary      []IntegrationResource `json:"secondary,omitempty"`
}

// IntegrationsResponse is returned by GET /integrations and get_integrations.
type IntegrationsResponse struct {
	Order        []string                     `json:"order"`
	Integrations map[string]IntegrationStatus `json:"integrations"`
}

// isOptionalAPIUnavailable identifies errors caused by an optional platform
// add-on not being bound in the workspace or refusing access.
func isOptionalAPIUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if apierrors.IsNotFound(err) ||
		apierrors.IsForbidden(err) ||
		apierrors.IsUnauthorized(err) ||
		apierrors.IsMethodNotSupported(err) ||
		meta.IsNoMatchError(err) ||
		discovery.IsGroupDiscoveryFailedError(err) {
		return true
	}
	var vcErr *verbcall.Error
	if errors.As(err, &vcErr) && vcErr != nil {
		if vcErr.Status == http.StatusNotFound ||
			vcErr.Status == http.StatusForbidden ||
			vcErr.Status == http.StatusUnauthorized ||
			vcErr.Code == "resource_not_found" ||
			vcErr.Code == "resource_forbidden" ||
			vcErr.Code == "action_not_found" {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"could not find the requested resource",
		"the server could not find the requested resource",
		"no matches for kind",
		"is forbidden",
		"http 404",
		"http 403",
		"http 401",
		"http 405",
		"not found",
		"no client config",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func unavailableReason(err error) string {
	if err == nil {
		return "not bound in this workspace"
	}
	if apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err) {
		return "permission not granted in this workspace"
	}
	return "not bound in this workspace"
}

func probeIntegrations(ctx context.Context, call addon.Call) IntegrationsResponse {
	order := []string{"code", "worksuite", "factory", "agents", "semantic-ai", "data-warehouse"}
	results := make(map[string]IntegrationStatus, len(order))
	var mu sync.Mutex
	var wg sync.WaitGroup

	run := func(key string, fn func(context.Context) IntegrationStatus) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pCtx, cancel := context.WithTimeout(ctx, integrationProbeTimeout)
			defer cancel()
			st := fn(pCtx)
			mu.Lock()
			results[key] = st
			mu.Unlock()
		}()
	}

	run("semantic-ai", func(pCtx context.Context) IntegrationStatus {
		return probeSemanticAI(pCtx, call)
	})
	run("data-warehouse", func(pCtx context.Context) IntegrationStatus {
		return probeDataWarehouse(pCtx, call)
	})
	run("worksuite", func(pCtx context.Context) IntegrationStatus {
		return probeWorksuite(pCtx, call)
	})
	run("code", func(pCtx context.Context) IntegrationStatus {
		return probeCode(pCtx, call)
	})
	run("factory", func(pCtx context.Context) IntegrationStatus {
		return probeFactory(pCtx, call)
	})
	run("agents", func(pCtx context.Context) IntegrationStatus {
		return probeAgents(pCtx, call)
	})

	wg.Wait()
	return IntegrationsResponse{Order: order, Integrations: results}
}

func listOptional(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource) (*unstructured.UnstructuredList, bool, error) {
	if call.Workspace == nil {
		return nil, false, errors.New("workspace client unavailable")
	}
	ul, err := call.Workspace.Resource(gvr).List(ctx, metav1.ListOptions{Limit: 50})
	if err != nil {
		if isOptionalAPIUnavailable(err) {
			return nil, false, err
		}
		return nil, false, err
	}
	return ul, true, nil
}

func probeSemanticAI(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "semantic-ai", Group: semanticModelsGVR.Group, Items: []IntegrationResource{}}
	ul, ok, err := listOptional(ctx, call, semanticModelsGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(ul.Items)
	for _, item := range ul.Items {
		displayName, _, _ := unstructured.NestedString(item.Object, "spec", "displayName")
		if displayName == "" {
			displayName = item.GetName()
		}
		desc, _, _ := unstructured.NestedString(item.Object, "spec", "description")
		ready, _, _ := unstructured.NestedBool(item.Object, "status", "ready")
		status := "Draft"
		if ready {
			status = "Ready"
		}
		metaMap := map[string]string{}
		if ds, found, _ := unstructured.NestedSlice(item.Object, "spec", "document", "datasets"); found && len(ds) > 0 {
			var names []string
			for _, raw := range ds {
				if m, ok := raw.(map[string]any); ok {
					if n, _ := m["name"].(string); n != "" {
						names = append(names, n)
					}
				}
			}
			if len(names) > 0 {
				metaMap["datasets"] = strings.Join(names, ",")
			}
		}
		st.Items = append(st.Items, IntegrationResource{
			Name:        item.GetName(),
			DisplayName: displayName,
			Kind:        "SemanticModel",
			Subtitle:    desc,
			Status:      status,
			Meta:        metaMap,
		})
	}
	return st
}

func probeDataWarehouse(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "data-warehouse", Group: warehouseTblsGVR.Group, Items: []IntegrationResource{}, Secondary: []IntegrationResource{}}
	tbls, ok, err := listOptional(ctx, call, warehouseTblsGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(tbls.Items)
	for _, item := range tbls.Items {
		displayName, _, _ := unstructured.NestedString(item.Object, "spec", "displayName")
		if displayName == "" {
			displayName = item.GetName()
		}
		catalog, _, _ := unstructured.NestedString(item.Object, "spec", "catalog")
		schemaName, _, _ := unstructured.NestedString(item.Object, "spec", "schema")
		tableName, _, _ := unstructured.NestedString(item.Object, "spec", "table")
		warehouseRef, _, _ := unstructured.NestedString(item.Object, "spec", "warehouseRef")
		fq := strings.Trim(strings.Join(nonEmpty(catalog, schemaName, tableName), "."), ".")
		st.Items = append(st.Items, IntegrationResource{
			Name:        item.GetName(),
			DisplayName: displayName,
			Kind:        "Table",
			Subtitle:    fq,
			Meta: map[string]string{
				"uid":          string(item.GetUID()),
				"warehouseRef": warehouseRef,
				"qualified":    fq,
			},
		})
	}
	if whs, whOK, _ := listOptional(ctx, call, warehousesGVR); whOK {
		st.SecondaryCount = len(whs.Items)
		for _, item := range whs.Items {
			dn, _, _ := unstructured.NestedString(item.Object, "spec", "displayName")
			if dn == "" {
				dn = item.GetName()
			}
			st.Secondary = append(st.Secondary, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: dn,
				Kind:        "Warehouse",
			})
		}
	}
	return st
}

func probeWorksuite(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "worksuite", Group: worksuiteDocsGVR.Group, Items: []IntegrationResource{}, Secondary: []IntegrationResource{}}
	docs, ok, err := listOptional(ctx, call, worksuiteDocsGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(docs.Items)
	for _, item := range docs.Items {
		title, _, _ := unstructured.NestedString(item.Object, "spec", "title")
		if title == "" {
			title = item.GetName()
		}
		st.Items = append(st.Items, IntegrationResource{
			Name:        item.GetName(),
			DisplayName: title,
			Kind:        "Document",
		})
	}
	if libs, libOK, _ := listOptional(ctx, call, worksuiteLibsGVR); libOK {
		st.SecondaryCount = len(libs.Items)
		for _, item := range libs.Items {
			st.Secondary = append(st.Secondary, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: item.GetName(),
				Kind:        "DocumentLibrary",
			})
		}
	}
	return st
}

func probeCode(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "code", Group: codeReposGVR.Group, Items: []IntegrationResource{}, Secondary: []IntegrationResource{}}
	repos, ok, err := listOptional(ctx, call, codeReposGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(repos.Items)
	for _, item := range repos.Items {
		repoName, _, _ := unstructured.NestedString(item.Object, "spec", "name")
		owner, _, _ := unstructured.NestedString(item.Object, "spec", "owner")
		branch, _, _ := unstructured.NestedString(item.Object, "spec", "defaultBranch")
		desc, _, _ := unstructured.NestedString(item.Object, "spec", "description")
		if branch == "" {
			branch = "main"
		}
		display := item.GetName()
		if owner != "" && repoName != "" {
			display = owner + "/" + repoName
		} else if repoName != "" {
			display = repoName
		}
		st.Items = append(st.Items, IntegrationResource{
			Name:        item.GetName(),
			DisplayName: display,
			Kind:        "Repository",
			Subtitle:    desc,
			Meta: map[string]string{
				"defaultBranch": branch,
				"repoName":      repoName,
				"owner":         owner,
			},
		})
	}
	sort.Slice(st.Items, func(i, j int) bool { return st.Items[i].Name < st.Items[j].Name })

	if prs, prOK, _ := listOptional(ctx, call, codePRsGVR); prOK {
		st.SecondaryCount = len(prs.Items)
		for _, item := range prs.Items {
			title, _, _ := unstructured.NestedString(item.Object, "spec", "title")
			repoRef, _, _ := unstructured.NestedString(item.Object, "spec", "repositoryRef")
			branch, _, _ := unstructured.NestedString(item.Object, "spec", "branch")
			prState, _, _ := unstructured.NestedString(item.Object, "status", "phase")
			if prState == "" {
				prState, _, _ = unstructured.NestedString(item.Object, "status", "state")
			}
			if prState == "" {
				prState = "open"
			}
			prURL, _, _ := unstructured.NestedString(item.Object, "status", "htmlURL")
			if prURL == "" {
				prURL, _, _ = unstructured.NestedString(item.Object, "status", "url")
			}
			num, _, _ := unstructured.NestedInt64(item.Object, "status", "number")
			if num == 0 {
				num, _, _ = unstructured.NestedInt64(item.Object, "spec", "number")
			}
			st.Secondary = append(st.Secondary, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: title,
				Kind:        "PullRequest",
				Subtitle:    branch,
				Status:      prState,
				URL:         prURL,
				Meta: map[string]string{
					"repositoryRef": repoRef,
					"branch":        branch,
					"number":        strconv.FormatInt(num, 10),
				},
			})
		}
	}
	return st
}

func probeFactory(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "factory", Group: factoryPipesGVR.Group, Items: []IntegrationResource{}, Secondary: []IntegrationResource{}}
	pipes, ok, err := listOptional(ctx, call, factoryPipesGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(pipes.Items)
	for _, item := range pipes.Items {
		dn, _, _ := unstructured.NestedString(item.Object, "spec", "displayName")
		if dn == "" {
			dn = item.GetName()
		}
		repoRef, _, _ := unstructured.NestedString(item.Object, "spec", "repositoryRef")
		ready, _, _ := unstructured.NestedBool(item.Object, "status", "ready")
		status := "NotReady"
		if ready {
			status = "Ready"
		}
		st.Items = append(st.Items, IntegrationResource{
			Name:        item.GetName(),
			DisplayName: dn,
			Kind:        "Pipeline",
			Subtitle:    repoRef,
			Status:      status,
			Meta: map[string]string{
				"repositoryRef": repoRef,
			},
		})
	}
	if items, itemOK, _ := listOptional(ctx, call, factoryItemsGVR); itemOK {
		st.SecondaryCount = len(items.Items)
		for _, item := range items.Items {
			title, _, _ := unstructured.NestedString(item.Object, "spec", "title")
			pipeRef, _, _ := unstructured.NestedString(item.Object, "spec", "pipelineRef")
			state, _, _ := unstructured.NestedString(item.Object, "spec", "state")
			phase, _, _ := unstructured.NestedString(item.Object, "status", "phase")
			if phase == "" {
				phase = state
			}
			prURL, _, _ := unstructured.NestedString(item.Object, "status", "pullRequest", "url")
			st.Secondary = append(st.Secondary, IntegrationResource{
				Name:        item.GetName(),
				DisplayName: title,
				Kind:        "WorkItem",
				Subtitle:    pipeRef,
				Status:      phase,
				URL:         prURL,
				Meta: map[string]string{
					"pipelineRef": pipeRef,
					"state":       state,
				},
			})
		}
	}
	return st
}

func probeAgents(ctx context.Context, call addon.Call) IntegrationStatus {
	st := IntegrationStatus{Addon: "agents", Group: agentsGVR.Group, Items: []IntegrationResource{}}
	ags, ok, err := listOptional(ctx, call, agentsGVR)
	if !ok {
		st.Reason = unavailableReason(err)
		return st
	}
	st.Available = true
	st.Count = len(ags.Items)
	for _, item := range ags.Items {
		dn, _, _ := unstructured.NestedString(item.Object, "spec", "displayName")
		if dn == "" {
			dn = item.GetName()
		}
		desc, _, _ := unstructured.NestedString(item.Object, "spec", "description")
		rt, _, _ := unstructured.NestedString(item.Object, "spec", "runtime", "type")
		st.Items = append(st.Items, IntegrationResource{
			Name:        item.GetName(),
			DisplayName: dn,
			Kind:        "Agent",
			Subtitle:    desc,
			Status:      rt,
		})
	}
	if runs, rOK, _ := listOptional(ctx, call, agentRunsGVR); rOK {
		st.SecondaryCount = len(runs.Items)
	}
	return st
}

func nonEmpty(vals ...string) []string {
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// --- Verb 1: sync-warehouse-metrics ---

// SyncWarehouseInput configures a warehouse or Semantic AI metric sync.
type SyncWarehouseInput struct {
	MetricRef        string `json:"metricRef,omitempty"`
	SemanticModelRef string `json:"semanticModelRef,omitempty"`
	SemanticDataset  string `json:"semanticDataset,omitempty"`
	SemanticMetric   string `json:"semanticMetric,omitempty"`
	TableRef         string `json:"tableRef,omitempty"`
	SQLTemplate      string `json:"sqlTemplate,omitempty"`
	DryRun           bool   `json:"dryRun,omitempty"`
}

// SyncWarehouseResult summarizes compiled SQL and live ingestion results,
// gracefully degrading with available: false when optional add-ons are unbound.
type SyncWarehouseResult struct {
	Available          bool                           `json:"available"`
	SemanticAvailable  bool                           `json:"semanticAvailable"`
	WarehouseAvailable bool                           `json:"warehouseAvailable"`
	Source             string                         `json:"source"` // semantic-ai | data-warehouse | preview
	MetricRef          string                         `json:"metricRef"`
	SemanticModelRef   string                         `json:"semanticModelRef,omitempty"`
	TableRef           string                         `json:"tableRef,omitempty"`
	PreviewSQL         string                         `json:"previewSQL"`
	CompiledSQL        string                         `json:"compiledSQL,omitempty"`
	IngestedEvents     int                            `json:"ingestedEvents"`
	RowCount           int                            `json:"rowCount"`
	Message            string                         `json:"message"`
	Results            *experiments.ExperimentResults `json:"results,omitempty"`
}

var safeSQLIdent = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.\-]{0,127}$`)

func sanitizeSQLStringLiteral(s string) string {
	// Strictly escape single quotes and strip control characters for read-only preview SQL.
	clean := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == ';' {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	return "'" + strings.ReplaceAll(clean, "'", "''") + "'"
}

func sanitizeSQLIdentifier(s, fallback string) string {
	t := strings.TrimSpace(s)
	if safeSQLIdent.MatchString(t) {
		return t
	}
	return fallback
}

func buildPreviewSQL(exp *experimentsv1alpha1.Experiment, metricRef, eventName, tableRef, sqlTemplate string) string {
	if trimmed := strings.TrimSpace(sqlTemplate); trimmed != "" {
		rendered := strings.ReplaceAll(trimmed, "{{experiment_name}}", sanitizeSQLStringLiteral(exp.Name))
		rendered = strings.ReplaceAll(rendered, "{{metric_name}}", sanitizeSQLStringLiteral(metricRef))
		rendered = strings.ReplaceAll(rendered, "{{event_name}}", sanitizeSQLStringLiteral(eventName))
		return rendered
	}
	tbl := sanitizeSQLIdentifier(tableRef, "analytics.experiment_events")
	expLit := sanitizeSQLStringLiteral(exp.Name)
	evtLit := sanitizeSQLStringLiteral(eventName)
	return fmt.Sprintf(`-- Experiment: %s | Metric: %s
SELECT
  CAST(event_timestamp AS DATE) AS day,
  variant_key,
  COALESCE(segment, 'all') AS segment,
  COUNT(DISTINCT CASE WHEN event_type = 'exposure' THEN subject_id END) AS exposures,
  COUNT(DISTINCT CASE WHEN event_type = 'conversion' AND event_name = %s THEN subject_id END) AS conversions,
  COALESCE(SUM(CASE WHEN event_type = 'conversion' AND event_name = %s THEN metric_value ELSE 0 END), 0) AS value_sum
FROM %s
WHERE experiment_name = %s
GROUP BY 1, 2, 3
ORDER BY 1 ASC, 2 ASC
LIMIT 1000`, exp.Name, metricRef, evtLit, evtLit, tbl, expLit)
}

func syncWarehouseMetrics(ctx context.Context, db *database.DB, call addon.Call, exp *experimentsv1alpha1.Experiment, in SyncWarehouseInput) (*SyncWarehouseResult, error) {
	metricRef := strings.TrimSpace(in.MetricRef)
	if metricRef == "" {
		metricRef = exp.Spec.PrimaryMetricRef
	}
	metricsMap := loadMetricsMap(ctx, call)
	md, hasMD := metricsMap[metricRef]

	eventName := metricRef
	semanticModelRef := strings.TrimSpace(in.SemanticModelRef)
	semanticDataset := strings.TrimSpace(in.SemanticDataset)
	semanticMetric := strings.TrimSpace(in.SemanticMetric)
	tableRef := strings.TrimSpace(in.TableRef)
	sqlTemplate := strings.TrimSpace(in.SQLTemplate)

	if hasMD {
		if md.Spec.EventName != "" {
			eventName = md.Spec.EventName
		}
		if semanticModelRef == "" {
			semanticModelRef = md.Spec.SemanticModelRef
		}
		if semanticDataset == "" {
			semanticDataset = md.Spec.SemanticDataset
		}
		if semanticMetric == "" {
			semanticMetric = md.Spec.SemanticMetric
		}
		if tableRef == "" {
			tableRef = md.Spec.WarehouseTableRef
		}
		if sqlTemplate == "" {
			sqlTemplate = md.Spec.SQLTemplate
		}
	}

	previewSQL := buildPreviewSQL(exp, metricRef, eventName, tableRef, sqlTemplate)
	out := &SyncWarehouseResult{
		MetricRef:        metricRef,
		SemanticModelRef: semanticModelRef,
		TableRef:         tableRef,
		Source:           "preview",
		PreviewSQL:       previewSQL,
	}

	// Probe Semantic AI availability and optionally compile governed SQL via verbcall.
	if semanticModels, ok, _ := listOptional(ctx, call, semanticModelsGVR); ok {
		out.SemanticAvailable = true
		if semanticModelRef == "" && len(semanticModels.Items) > 0 {
			semanticModelRef = semanticModels.Items[0].GetName()
			out.SemanticModelRef = semanticModelRef
		}
	}

	compiledSQL := previewSQL
	var tableUID string

	if out.SemanticAvailable && semanticModelRef != "" && call.Config != nil {
		var desc struct {
			RevisionRef string `json:"revisionRef"`
			Model       *struct {
				Datasets []struct {
					Name    string `json:"name"`
					Metrics []struct {
						Name string `json:"name"`
					} `json:"metrics"`
				} `json:"datasets"`
			} `json:"model"`
		}
		if err := verbcall.Call(ctx, call.Config, semanticModelsGVR, semanticModelRef, "describe-model", map[string]any{}, &desc); err != nil {
			if isOptionalAPIUnavailable(err) {
				out.SemanticAvailable = false
			} else {
				klog.FromContext(ctx).Info("semantic-ai describe-model returned non-fatal error", "model", semanticModelRef, "err", err)
			}
		} else {
			if semanticDataset == "" && desc.Model != nil && len(desc.Model.Datasets) > 0 {
				semanticDataset = desc.Model.Datasets[0].Name
				if semanticMetric == "" && len(desc.Model.Datasets[0].Metrics) > 0 {
					semanticMetric = desc.Model.Datasets[0].Metrics[0].Name
				}
			}
			if desc.RevisionRef != "" && semanticDataset != "" && semanticMetric != "" {
				var gen struct {
					SQL       string `json:"sql"`
					Execution *struct {
						TableRef string `json:"tableRef"`
						TableUID string `json:"tableUID"`
					} `json:"execution"`
				}
				genIn := map[string]any{
					"revisionRef": desc.RevisionRef,
					"dataset":     semanticDataset,
					"dimensions":  []string{"variant_key"},
					"metrics":     []string{semanticMetric},
					"limit":       500,
				}
				if err := verbcall.Call(ctx, call.Config, semanticModelsGVR, semanticModelRef, "generate-sql", genIn, &gen); err == nil && strings.TrimSpace(gen.SQL) != "" {
					compiledSQL = gen.SQL
					out.CompiledSQL = gen.SQL
					out.Source = "semantic-ai"
					if gen.Execution != nil {
						if tableRef == "" && gen.Execution.TableRef != "" {
							tableRef = gen.Execution.TableRef
							out.TableRef = tableRef
						}
						tableUID = gen.Execution.TableUID
					}
				}
			}
		}
	}

	// Probe Data Warehouse availability and execute SQL when bound and not dry-run.
	if tbls, ok, _ := listOptional(ctx, call, warehouseTblsGVR); ok {
		out.WarehouseAvailable = true
		if tableRef == "" && len(tbls.Items) > 0 {
			tableRef = tbls.Items[0].GetName()
			out.TableRef = tableRef
		}
		if tableRef != "" && tableUID == "" {
			for _, item := range tbls.Items {
				if item.GetName() == tableRef {
					tableUID = string(item.GetUID())
					break
				}
			}
		}
	}

	out.Available = out.SemanticAvailable || out.WarehouseAvailable
	if !out.Available {
		out.Message = "Semantic AI and Data Warehouse are not bound in this workspace. Inspect or copy the ready-to-run preview SQL, or bind either add-on to enable live sync."
		return out, nil
	}
	if in.DryRun {
		out.CompiledSQL = compiledSQL
		out.Message = "Dry-run completed: SQL compiled without ingesting rows."
		return out, nil
	}
	if !out.WarehouseAvailable || tableRef == "" || tableUID == "" || call.Config == nil {
		out.CompiledSQL = compiledSQL
		out.Message = "Compiled governed SQL; bind Data Warehouse and select a Table to execute live ingestion."
		return out, nil
	}

	var execRes struct {
		Rows        []map[string]any `json:"rows"`
		CompiledSQL string           `json:"compiledSQL"`
		TotalRows   int64            `json:"totalRowCount"`
	}
	execIn := map[string]any{
		"mode":     "start",
		"tableUID": tableUID,
		"sql":      compiledSQL,
	}
	if err := verbcall.Call(ctx, call.Config, warehouseTblsGVR, tableRef, "execute-sql", execIn, &execRes); err != nil {
		if isOptionalAPIUnavailable(err) {
			out.WarehouseAvailable = false
			out.Available = out.SemanticAvailable
			out.Message = "Data Warehouse table execution is not available in this workspace. Preview SQL is ready below."
			return out, nil
		}
		out.CompiledSQL = compiledSQL
		out.Message = fmt.Sprintf("Warehouse query did not execute (%v); preview SQL is ready to refine.", err)
		return out, nil
	}

	if execRes.CompiledSQL != "" {
		out.CompiledSQL = execRes.CompiledSQL
	} else {
		out.CompiledSQL = compiledSQL
	}
	if out.Source == "preview" {
		out.Source = "data-warehouse"
	}
	out.RowCount = len(execRes.Rows)

	events := mapWarehouseRowsToEvents(exp, metricRef, execRes.Rows)
	if len(events) > 0 && db != nil {
		ws := db.Workspace(call.Cluster)
		recorded, err := experiments.RecordEvents(ctx, ws, exp, events)
		if err != nil {
			out.Message = fmt.Sprintf("Executed warehouse query (%d rows), but event ingestion skipped invalid rows: %v", len(execRes.Rows), err)
			return out, nil
		}
		out.IngestedEvents = recorded
		if res, err := experiments.ComputeResultsWithMetrics(ctx, ws, exp, metricsMap); err == nil {
			out.Results = res
			_ = updateExperimentStatusFromResults(ctx, call, exp, res)
		}
		out.Message = fmt.Sprintf("Synced %d events from %d warehouse rows via %s.", recorded, len(execRes.Rows), tableRef)
		return out, nil
	}
	out.Message = fmt.Sprintf("Executed query against %s (%d rows returned; 0 matching variant events ingested).", tableRef, len(execRes.Rows))
	return out, nil
}

func mapWarehouseRowsToEvents(exp *experimentsv1alpha1.Experiment, metricRef string, rows []map[string]any) []experiments.EventInput {
	validVariants := make(map[string]bool, len(exp.Spec.Variants))
	for _, v := range exp.Spec.Variants {
		validVariants[v.Key] = true
	}
	var out []experiments.EventInput
	for rowIdx, row := range rows {
		if len(out) >= experiments.MaxBatchEvents {
			break
		}
		vKey := rowString(row, "variant_key", "variant", "arm")
		if vKey == "" || !validVariants[vKey] {
			continue
		}
		seg := rowString(row, "segment", "dimension", "cohort")
		day := rowString(row, "day", "event_date", "date")
		occurred := ""
		if len(day) == 10 {
			occurred = day + "T12:00:00Z"
		}
		// Row-level event format.
		if subj := rowString(row, "subject_id", "user_id"); subj != "" {
			etype := strings.ToLower(rowString(row, "event_type"))
			if etype != "exposure" && etype != "conversion" {
				etype = "exposure"
			}
			out = append(out, experiments.EventInput{
				SubjectID:  subj,
				VariantKey: vKey,
				EventType:  etype,
				MetricName: metricRef,
				Segment:    seg,
				Value:      rowFloat(row, "value", "metric_value"),
				OccurredAt: occurred,
			})
			continue
		}
		// Aggregated counts format (bounded per row so we respect MaxBatchEvents).
		exposures := int(math.Min(float64(rowInt(row, "exposures")), 100))
		conversions := int(math.Min(float64(rowInt(row, "conversions")), 100))
		for i := 0; i < exposures && len(out) < experiments.MaxBatchEvents; i++ {
			out = append(out, experiments.EventInput{
				ID:         fmt.Sprintf("wh-%s-%d-e-%d", exp.Name, rowIdx, i),
				SubjectID:  fmt.Sprintf("wh-%s-%d-%d", vKey, rowIdx, i),
				VariantKey: vKey,
				EventType:  "exposure",
				MetricName: metricRef,
				Segment:    seg,
				OccurredAt: occurred,
			})
		}
		for i := 0; i < conversions && len(out) < experiments.MaxBatchEvents; i++ {
			out = append(out, experiments.EventInput{
				ID:         fmt.Sprintf("wh-%s-%d-c-%d", exp.Name, rowIdx, i),
				SubjectID:  fmt.Sprintf("wh-%s-%d-%d", vKey, rowIdx, i),
				VariantKey: vKey,
				EventType:  "conversion",
				MetricName: metricRef,
				Segment:    seg,
				Value:      1,
				OccurredAt: occurred,
			})
		}
	}
	return out
}

func rowString(row map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := row[k]; ok && v != nil {
			if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && s != "<nil>" {
				return s
			}
		}
	}
	return ""
}

func rowInt(row map[string]any, keys ...string) int64 {
	for _, k := range keys {
		if v, ok := row[k]; ok && v != nil {
			switch n := v.(type) {
			case float64:
				return int64(n)
			case int64:
				return n
			case int:
				return int64(n)
			case string:
				if p, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64); err == nil {
					return p
				}
			}
		}
	}
	return 0
}

func rowFloat(row map[string]any, keys ...string) float64 {
	for _, k := range keys {
		if v, ok := row[k]; ok && v != nil {
			switch n := v.(type) {
			case float64:
				return n
			case int64:
				return float64(n)
			case int:
				return float64(n)
			case string:
				if p, err := strconv.ParseFloat(strings.TrimSpace(n), 64); err == nil {
					return p
				}
			}
		}
	}
	return 1
}

// --- Verb 2: publish-readout ---

// PublishReadoutInput configures publishing an Experiment Readout to Worksuite.
type PublishReadoutInput struct {
	Title       string `json:"title,omitempty"`
	LibraryName string `json:"libraryName,omitempty"`
	Notes       string `json:"notes,omitempty"`
}

// PublishReadoutResult returns the published Worksuite Document reference and
// compiled Markdown readout (or available: false when Worksuite is unbound).
type PublishReadoutResult struct {
	Available   bool                            `json:"available"`
	DocumentRef string                          `json:"documentRef,omitempty"`
	Title       string                          `json:"title"`
	Library     string                          `json:"library,omitempty"`
	Markdown    string                          `json:"markdown"`
	Message     string                          `json:"message"`
	Experiment  *experimentsv1alpha1.Experiment `json:"experiment,omitempty"`
}

func compileReadoutMarkdown(exp *experimentsv1alpha1.Experiment, res *experiments.ExperimentResults, extraNotes string) string {
	var b strings.Builder
	title := exp.Spec.DisplayName
	if title == "" {
		title = exp.Name
	}

	verdict := "KEEP RUNNING — COLLECTING SAMPLE"
	verdictReason := "No statistically significant lift yet; continue running until target sample size and 80% power are reached."
	if res.SampleRatioMismatch || res.SRMWarning {
		verdict = "HOLD — INVESTIGATE SAMPLE RATIO MISMATCH (SRM)"
		verdictReason = fmt.Sprintf("Traffic split deviated from configured weights (chi-square = %.2f, p = %s). Do not ship until bucketing and telemetry parity are verified.", res.SRMChiSquared, experiments.FormatPValue(res.SRMPValue))
	} else {
		hasGuardrailRegression := false
		for _, mr := range res.MetricResults {
			if mr.Role != "primary" {
				for _, vp := range mr.Variants {
					if vp.Outcome == "regression" {
						hasGuardrailRegression = true
					}
				}
			}
		}
		if hasGuardrailRegression {
			verdict = "ROLL BACK / HOLD — GUARDRAIL REGRESSION DETECTED"
			verdictReason = "A guardrail metric regressed significantly. Mitigate guardrail impact before launching."
		} else if res.Significant && res.BestLiftValue > 0 {
			verdict = fmt.Sprintf("SHIP TREATMENT (%s)", res.BestVariantKey)
			verdictReason = fmt.Sprintf("Primary metric achieved %s relative lift (95%% CI [%+.1f%%, %+.1f%%], p = %s) with no SRM or guardrail regressions.", res.BestLiftPct, res.BestCILower, res.BestCIUpper, res.PValue)
		} else if res.Significant && res.BestLiftValue < 0 {
			verdict = "ROLL BACK — SIGNIFICANT NEGATIVE LIFT"
			verdictReason = fmt.Sprintf("Treatment underperformed control (%s relative lift, p = %s). Retain control.", res.BestLiftPct, res.PValue)
		}
	}

	fmt.Fprintf(&b, "# Experiment Readout: %s\n\n", title)
	fmt.Fprintf(&b, "> **Recommendation: %s**\n> %s\n\n", verdict, verdictReason)

	b.WriteString("## Summary\n\n")
	b.WriteString("| Field | Value |\n| --- | --- |\n")
	fmt.Fprintf(&b, "| Experiment ID | `%s` |\n", exp.Name)
	fmt.Fprintf(&b, "| State | %s |\n", res.State)
	if exp.Spec.Owner != "" {
		fmt.Fprintf(&b, "| Owner | %s |\n", exp.Spec.Owner)
	}
	fmt.Fprintf(&b, "| Primary Metric | `%s` |\n", exp.Spec.PrimaryMetricRef)
	fmt.Fprintf(&b, "| Traffic Allocation | %d%% |\n", res.TrafficAllocation)
	fmt.Fprintf(&b, "| Confidence Level | %.0f%% |\n", res.ConfidenceLevel*100)
	fmt.Fprintf(&b, "| Exposures / Target | %d / %d |\n", res.TotalExposures, res.TargetSampleSize)
	if exp.Spec.RepositoryRef != "" {
		fmt.Fprintf(&b, "| Linked Repository | `%s` |\n", exp.Spec.RepositoryRef)
	}
	if exp.Spec.FeatureFlagKey != "" {
		fmt.Fprintf(&b, "| Feature Flag Key | `%s` |\n", exp.Spec.FeatureFlagKey)
	}
	fmt.Fprintf(&b, "| Generated At | %s |\n\n", time.Now().UTC().Format(time.RFC3339))

	if exp.Spec.Hypothesis != "" {
		fmt.Fprintf(&b, "## Hypothesis\n\n%s\n\n", exp.Spec.Hypothesis)
	}

	b.WriteString("## Data Quality & SRM Check\n\n")
	srmStatus := "PASS"
	if res.SampleRatioMismatch {
		srmStatus = "CRITICAL SRM ALERT (p < 0.001)"
	} else if res.SRMWarning {
		srmStatus = "SRM WARNING (p < 0.01)"
	}
	fmt.Fprintf(&b, "- **Status:** %s\n", srmStatus)
	fmt.Fprintf(&b, "- **Chi-Squared Statistic:** `%.3f` | **SRM p-value:** `%s`\n", res.SRMChiSquared, experiments.FormatPValue(res.SRMPValue))
	for _, v := range res.Variants {
		fmt.Fprintf(&b, "- **%s (`%s`):** Expected %.1f%% vs Observed %.1f%% (%d exposures)\n", v.Name, v.Key, v.ExpectedSharePct, v.ObservedSharePct, v.Exposures)
	}
	b.WriteString("\n")

	b.WriteString("## Pulse Scoreboard (Primary & Guardrail Metrics)\n\n")
	b.WriteString("| Metric | Role | Variant | Control | Treatment | Rel. Lift | 95% CI | p-value | Power | Verdict |\n")
	b.WriteString("| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |\n")
	for _, mr := range res.MetricResults {
		for _, vp := range mr.Variants {
			fmt.Fprintf(&b, "| %s | %s | %s | %.2f%% | %.2f%% | %s | [%+.1f%%, %+.1f%%] | %s | %.0f%% | %s |\n",
				mr.DisplayName,
				mr.Role,
				vp.VariantName,
				vp.ControlRatePct,
				vp.TreatRatePct,
				experiments.FormatLiftPct(vp.RelativeLiftPct),
				vp.CILower,
				vp.CIUpper,
				experiments.FormatPValue(vp.PValue),
				vp.ObservedPower*100,
				strings.ToUpper(vp.Outcome),
			)
		}
	}
	b.WriteString("\n")

	if len(res.Segments) > 0 {
		b.WriteString("## Segment Breakdown\n\n")
		b.WriteString("| Segment | Exposures | Best Rel. Lift | p-value | Significant |\n")
		b.WriteString("| --- | ---: | ---: | ---: | --- |\n")
		for _, seg := range res.Segments {
			sigStr := "No"
			if seg.Significant {
				sigStr = "Yes"
			}
			fmt.Fprintf(&b, "| %s | %d | %s | %s | %s |\n", seg.Segment, seg.TotalExposures, seg.BestLiftPct, seg.PValue, sigStr)
		}
		b.WriteString("\n")
	}

	notes := strings.TrimSpace(extraNotes)
	if notes == "" {
		notes = strings.TrimSpace(exp.Spec.ConclusionNotes)
	}
	if notes != "" {
		fmt.Fprintf(&b, "## Notes & Next Steps\n\n%s\n", notes)
	}
	return b.String()
}

func publishExperimentReadout(ctx context.Context, db *database.DB, call addon.Call, exp *experimentsv1alpha1.Experiment, in PublishReadoutInput) (*PublishReadoutResult, error) {
	metricsMap := loadMetricsMap(ctx, call)
	var results *experiments.ExperimentResults
	if db != nil {
		var err error
		results, err = experiments.ComputeResultsWithMetrics(ctx, db.Workspace(call.Cluster), exp, metricsMap)
		if err != nil {
			return nil, err
		}
	} else {
		results = &experiments.ExperimentResults{
			ExperimentName:    exp.Name,
			DisplayName:       exp.Spec.DisplayName,
			State:             experiments.EffectiveState(exp.Spec.State),
			PrimaryMetricRef:  exp.Spec.PrimaryMetricRef,
			ConfidenceLevel:   experiments.EffectiveConfidence(exp.Spec.ConfidenceLevel),
			TrafficAllocation: experiments.EffectiveAllocation(exp.Spec.TrafficAllocationPct),
			TargetSampleSize:  exp.Spec.TargetSampleSize,
			BestLiftPct:       "0.0%",
			PValue:            "1.0000",
			PValueFloat:       1,
			SRMPValue:         1,
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		nameLabel := exp.Spec.DisplayName
		if nameLabel == "" {
			nameLabel = exp.Name
		}
		title = fmt.Sprintf("Experiment Readout: %s", nameLabel)
	}
	markdown := compileReadoutMarkdown(exp, results, in.Notes)

	// Discover Worksuite DocumentLibrary; Worksuite serves `documentlibraries/default`
	// virtually even when 0 DocumentLibrary CRs exist, so never pre-GET or POST it.
	libName := strings.TrimSpace(in.LibraryName)
	if libName == "" {
		if libs, ok, err := listOptional(ctx, call, worksuiteLibsGVR); ok {
			if len(libs.Items) > 0 {
				libName = libs.Items[0].GetName()
			} else {
				libName = "default"
			}
		} else {
			if isOptionalAPIUnavailable(err) {
				return &PublishReadoutResult{
					Available: false,
					Title:     title,
					Markdown:  markdown,
					Message:   "Worksuite is not bound in this workspace. Copy the compiled readout Markdown below.",
				}, nil
			}
			libName = "default"
		}
	}

	if call.Config == nil {
		return &PublishReadoutResult{
			Available: false,
			Title:     title,
			Library:   libName,
			Markdown:  markdown,
			Message:   "Worksuite verb client is unavailable in this environment. Copy the compiled readout Markdown below.",
		}, nil
	}

	docSlug := suffixedDNSName("readout-", exp.Name)
	payload := map[string]any{
		"name":     docSlug,
		"title":    title,
		"markdown": markdown,
	}
	var createResp struct {
		Document struct {
			Name  string `json:"name"`
			Title string `json:"title"`
		} `json:"document"`
	}
	if err := verbcall.Call(ctx, call.Config, worksuiteLibsGVR, libName, "create-document", payload, &createResp); err != nil {
		if isOptionalAPIUnavailable(err) {
			return &PublishReadoutResult{
				Available: false,
				Title:     title,
				Library:   libName,
				Markdown:  markdown,
				Message:   "Worksuite is not bound or document creation is unavailable in this workspace. Copy the compiled readout Markdown below.",
			}, nil
		}
		return nil, fmt.Errorf("worksuite create-document failed: %w", err)
	}

	docRef := createResp.Document.Name
	if docRef == "" {
		docRef = docSlug
	}
	exp.Spec.LinkedDocumentRef = docRef
	updated, err := updateExperiment(ctx, call, exp)
	if err != nil {
		klog.FromContext(ctx).Error(err, "Failed to save linkedDocumentRef on experiment", "experiment", exp.Name, "documentRef", docRef)
		updated = exp
	}

	return &PublishReadoutResult{
		Available:   true,
		DocumentRef: docRef,
		Title:       title,
		Library:     libName,
		Markdown:    markdown,
		Message:     fmt.Sprintf("Published Experiment Readout to Worksuite document %s.", docRef),
		Experiment:  updated,
	}, nil
}

// --- Verb 3: create-rollout-workitem ---

// CreateRolloutWorkItemInput configures creating a Draft Factory WorkItem for rollout/cleanup.
type CreateRolloutWorkItemInput struct {
	PipelineRef    string `json:"pipelineRef,omitempty"`
	Title          string `json:"title,omitempty"`
	FeatureFlagKey string `json:"featureFlagKey,omitempty"`
	WinningVariant string `json:"winningVariant,omitempty"`
	Action         string `json:"action,omitempty"` // rollout | cleanup | rollback
	Notes          string `json:"notes,omitempty"`
}

// CreateRolloutWorkItemResult returns the created Draft Factory WorkItem coordinates.
type CreateRolloutWorkItemResult struct {
	Available          bool                            `json:"available"`
	Created            bool                            `json:"created"`
	SchemaLag          bool                            `json:"schemaLag,omitempty"`
	WorkItemRef        string                          `json:"workItemRef,omitempty"`
	PipelineRef        string                          `json:"pipelineRef,omitempty"`
	State              string                          `json:"state,omitempty"` // ALWAYS "Draft"
	Title              string                          `json:"title,omitempty"`
	AcceptanceCriteria []string                        `json:"acceptanceCriteria,omitempty"`
	Remediation        string                          `json:"remediation,omitempty"`
	PayloadYAML        string                          `json:"payloadYAML,omitempty"`
	PayloadJSON        string                          `json:"payloadJSON,omitempty"`
	Message            string                          `json:"message"`
	Experiment         *experimentsv1alpha1.Experiment `json:"experiment,omitempty"`
}

func isFactoryDraftEnumRejection(err error) bool {
	if err == nil {
		return false
	}
	if !apierrors.IsInvalid(err) && !apierrors.IsBadRequest(err) {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "draft") ||
		strings.Contains(msg, "spec.state") ||
		(strings.Contains(msg, "state") && (strings.Contains(msg, "unsupported value") || strings.Contains(msg, "supported values") || strings.Contains(msg, "enum")))
}

func formatDraftWorkItemPayloads(obj map[string]any) (yamlText, jsonText string) {
	if rawJSON, err := json.MarshalIndent(obj, "", "  "); err == nil {
		jsonText = string(rawJSON)
	}
	if rawYAML, err := sigsyaml.Marshal(obj); err == nil {
		yamlText = string(rawYAML)
	}
	return yamlText, jsonText
}

func createRolloutWorkItem(ctx context.Context, db *database.DB, call addon.Call, exp *experimentsv1alpha1.Experiment, in CreateRolloutWorkItemInput) (*CreateRolloutWorkItemResult, error) {
	pipes, ok, err := listOptional(ctx, call, factoryPipesGVR)
	if !ok {
		return &CreateRolloutWorkItemResult{
			Available: false,
			Created:   false,
			Message:   "Factory add-on is not bound in this workspace. Bind Factory to create Draft rollout WorkItems.",
		}, nil
	}
	_ = err

	pipelineRef := strings.TrimSpace(in.PipelineRef)
	if pipelineRef == "" {
		// Prefer a pipeline matching the experiment's linked RepositoryRef.
		if exp.Spec.RepositoryRef != "" {
			for _, p := range pipes.Items {
				repoRef, _, _ := unstructured.NestedString(p.Object, "spec", "repositoryRef")
				if repoRef == exp.Spec.RepositoryRef {
					pipelineRef = p.GetName()
					break
				}
			}
		}
		if pipelineRef == "" && len(pipes.Items) > 0 {
			pipelineRef = pipes.Items[0].GetName()
		}
	}
	if pipelineRef == "" {
		return &CreateRolloutWorkItemResult{
			Available: true,
			Created:   false,
			Message:   "Factory is connected, but no Pipelines exist in this workspace yet. Create a Factory Pipeline first.",
		}, nil
	}

	metricsMap := loadMetricsMap(ctx, call)
	var results *experiments.ExperimentResults
	if db != nil {
		results, _ = experiments.ComputeResultsWithMetrics(ctx, db.Workspace(call.Cluster), exp, metricsMap)
	}

	winner := strings.TrimSpace(in.WinningVariant)
	if winner == "" {
		winner = strings.TrimSpace(exp.Spec.WinningVariant)
	}
	if winner == "" && results != nil {
		winner = results.BestVariantKey
	}
	if winner == "" {
		winner = "treatment"
	}

	flagKey := strings.TrimSpace(in.FeatureFlagKey)
	if flagKey == "" {
		flagKey = strings.TrimSpace(exp.Spec.FeatureFlagKey)
	}
	if flagKey == "" {
		flagKey = "exp_" + strings.ReplaceAll(exp.Name, "-", "_")
	}

	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action != "cleanup" && action != "rollback" {
		action = "rollout"
	}

	expTitle := exp.Spec.DisplayName
	if expTitle == "" {
		expTitle = exp.Name
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		switch action {
		case "cleanup":
			title = fmt.Sprintf("Clean up experiment flag %s after shipping %s (%s)", flagKey, winner, expTitle)
		case "rollback":
			title = fmt.Sprintf("Roll back experiment %s and remove flag %s", expTitle, flagKey)
		default:
			title = fmt.Sprintf("Roll out winning variant %q for %s (flag: %s)", winner, expTitle, flagKey)
		}
	}
	if len(title) > 200 {
		title = title[:197] + "..."
	}

	var desc strings.Builder
	fmt.Fprintf(&desc, "## Experiment Rollout & Flag Cleanup\n\n")
	fmt.Fprintf(&desc, "- **Experiment:** `%s` (%s)\n", exp.Name, expTitle)
	fmt.Fprintf(&desc, "- **Action:** `%s`\n", action)
	fmt.Fprintf(&desc, "- **Winning Variant:** `%s`\n", winner)
	fmt.Fprintf(&desc, "- **Feature Flag Key:** `%s`\n", flagKey)
	if exp.Spec.RepositoryRef != "" {
		fmt.Fprintf(&desc, "- **Repository:** `%s`\n", exp.Spec.RepositoryRef)
	}
	if exp.Spec.LinkedDocumentRef != "" {
		fmt.Fprintf(&desc, "- **Worksuite Readout:** `%s`\n", exp.Spec.LinkedDocumentRef)
	}
	if results != nil {
		fmt.Fprintf(&desc, "- **Observed Lift:** `%s` (95%% CI `[%+.1f%%, %+.1f%%]`, p = `%s`, exposures = `%d`, SRM = `%v`)\n",
			results.BestLiftPct, results.BestCILower, results.BestCIUpper, results.PValue, results.TotalExposures, results.SampleRatioMismatch)
	}
	if exp.Spec.Hypothesis != "" {
		fmt.Fprintf(&desc, "\n### Hypothesis\n%s\n", exp.Spec.Hypothesis)
	}
	if extra := strings.TrimSpace(in.Notes); extra != "" {
		fmt.Fprintf(&desc, "\n### Operator Notes\n%s\n", extra)
	}
	desc.WriteString("\n### Implementation Instructions\n")
	if action == "rollback" {
		fmt.Fprintf(&desc, "1. Permanently disable feature flag `%s` and serve the control experience.\n", flagKey)
		fmt.Fprintf(&desc, "2. Remove unused treatment variant `%s` code paths and assignment hooks for `%s`.\n", winner, exp.Name)
		desc.WriteString("3. Confirm unit tests and telemetry checks pass cleanly.\n")
	} else {
		fmt.Fprintf(&desc, "1. Promote winning variant `%s` to 100%% default behavior and remove the experiment gate for `%s`.\n", winner, flagKey)
		fmt.Fprintf(&desc, "2. Remove dead control branch code and SHA-256 bucketing lookups for `%s`.\n", exp.Name)
		desc.WriteString("3. Update tests to assert the winning variant behavior and verify guardrail metrics.\n")
	}

	criteria := []string{
		fmt.Sprintf("Feature flag `%s` is cleaned up and default path matches `%s` (%s)", flagKey, winner, action),
		fmt.Sprintf("Dead experiment branching for `%s` is removed cleanly", exp.Name),
		"All unit, typecheck, and integration tests pass",
		"Guardrail telemetry remains healthy with zero regressions",
	}

	criteriaAny := make([]any, len(criteria))
	for i, c := range criteria {
		criteriaAny[i] = c
	}

	workItemName := suffixedDNSName("exp-rollout-", exp.Name)
	// CRITICAL: ALWAYS create Factory WorkItems with state: "Draft" (NEVER "Active").
	const forcedDraftState = "Draft"
	wi := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": factoryItemsGVR.Group + "/" + factoryItemsGVR.Version,
			"kind":       "WorkItem",
			"metadata": map[string]any{
				"name": workItemName,
			},
			"spec": map[string]any{
				"pipelineRef":        pipelineRef,
				"title":              title,
				"description":        desc.String(),
				"acceptanceCriteria": criteriaAny,
				"state":              forcedDraftState,
			},
		},
	}

	payloadYAML, payloadJSON := formatDraftWorkItemPayloads(wi.Object)

	created, err := call.Workspace.Resource(factoryItemsGVR).Create(ctx, wi, metav1.CreateOptions{})
	if err != nil {
		if isOptionalAPIUnavailable(err) {
			return &CreateRolloutWorkItemResult{
				Available:          false,
				Created:            false,
				State:              forcedDraftState,
				PipelineRef:        pipelineRef,
				Title:              title,
				AcceptanceCriteria: criteria,
				PayloadYAML:        payloadYAML,
				PayloadJSON:        payloadJSON,
				Message:            "Factory WorkItem creation is unavailable in this workspace.",
			}, nil
		}
		if isFactoryDraftEnumRejection(err) {
			return &CreateRolloutWorkItemResult{
				Available:          true,
				Created:            false,
				SchemaLag:          true,
				PipelineRef:        pipelineRef,
				State:              forcedDraftState,
				Title:              title,
				AcceptanceCriteria: criteria,
				PayloadYAML:        payloadYAML,
				PayloadJSON:        payloadJSON,
				Remediation:        "This cluster's Factory WorkItem CRD does not yet allow state: \"Draft\". To prevent unintended autonomous PR execution, Experiments never submits state: \"Active\". Upgrade the Factory add-on CRD to accept Draft or review & apply the Draft manifest below once updated.",
				Message:            "Factory CRD rejected state: \"Draft\" (older cluster schema). Ready-to-copy Draft YAML/JSON manifest is available below.",
			}, nil
		}
		return nil, fmt.Errorf("creating Draft Factory WorkItem: %w", err)
	}

	createdName := created.GetName()
	if createdName == "" {
		createdName = workItemName
	}
	exp.Spec.LinkedWorkItemRef = createdName
	if exp.Spec.FeatureFlagKey == "" && flagKey != "" {
		exp.Spec.FeatureFlagKey = flagKey
	}
	updated, err := updateExperiment(ctx, call, exp)
	if err != nil {
		klog.FromContext(ctx).Error(err, "Failed to save linkedWorkItemRef on experiment", "experiment", exp.Name, "workItemRef", createdName)
		updated = exp
	}

	return &CreateRolloutWorkItemResult{
		Available:          true,
		Created:            true,
		WorkItemRef:        createdName,
		PipelineRef:        pipelineRef,
		State:              forcedDraftState,
		Title:              title,
		AcceptanceCriteria: criteria,
		PayloadYAML:        payloadYAML,
		PayloadJSON:        payloadJSON,
		Message:            fmt.Sprintf("Created Draft Factory WorkItem %s on pipeline %s.", createdName, pipelineRef),
		Experiment:         updated,
	}, nil
}

func loadMetricsMap(ctx context.Context, call addon.Call) map[string]experimentsv1alpha1.MetricDefinition {
	out := make(map[string]experimentsv1alpha1.MetricDefinition)
	if call.Workspace == nil {
		return out
	}
	list, err := listMetrics(ctx, call)
	if err != nil {
		return out
	}
	for _, m := range list {
		out[m.Name] = m
	}
	return out
}

// suffixedDNSName truncates the base slug to 54 chars before appending a
// random 8-char hex suffix so DNS labels stay <= 63 chars and never lose uniqueness.
func suffixedDNSName(prefix, name string) string {
	base := sanitizeDNSName(prefix+name, 54)
	return base + "-" + shortRandHex(4)
}

func sanitizeDNSName(raw string, maxLen int) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(raw) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= maxLen {
			break
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "item-" + shortRandHex(4)
	}
	return s
}

func shortRandHex(n int) string {
	buf := make([]byte, n)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}
