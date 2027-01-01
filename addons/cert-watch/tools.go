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
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	certsv1alpha1 "github.com/railgrid/addon-samples/addons/cert-watch/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/cert-watch/controllers"
	"github.com/railgrid/addon-samples/addons/cert-watch/probe"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
)

var tools = []addon.Tool{
	{
		Name:        "check_endpoint",
		Title:       "Check Endpoint Certificate",
		Description: "Run an immediate TLS certificate probe for a WatchedEndpoint, persist its updated status, and return the result.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"name": map[string]any{"type": "string", "description": "Object name of the WatchedEndpoint to probe."},
			},
			"required":             []any{"name"},
			"additionalProperties": false,
		},
		Handle: checkEndpointTool,
	},
	{
		Name:        "list_expiring_certs",
		Title:       "List Expiring Certificates",
		Description: "List WatchedEndpoint certificates expiring within the given number of days (default 30), including unreachable and expired endpoints.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true},
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"withinDays": map[string]any{"type": "integer", "minimum": 0, "description": "Include certificates with days remaining less than or equal to this value (default 30)."},
			},
			"additionalProperties": false,
		},
		Handle: listExpiringCertsTool,
	},
}

type endpointSummary struct {
	Name          string                       `json:"name"`
	DisplayName   string                       `json:"displayName,omitempty"`
	Host          string                       `json:"host"`
	Port          int                          `json:"port"`
	ProbeMode     certsv1alpha1.ProbeMode      `json:"probeMode"`
	Health        certsv1alpha1.EndpointHealth `json:"health,omitempty"`
	DaysRemaining int                          `json:"daysRemaining"`
	NotAfter      string                       `json:"notAfter,omitempty"`
	Issuer        string                       `json:"issuer,omitempty"`
	LastCheckedAt string                       `json:"lastCheckedAt,omitempty"`
	LastError     string                       `json:"lastError,omitempty"`
}

func summarizeEndpoint(ep *certsv1alpha1.WatchedEndpoint) endpointSummary {
	s := endpointSummary{
		Name:          ep.Name,
		DisplayName:   ep.Spec.DisplayName,
		Host:          ep.Spec.Host,
		Port:          ep.EffectivePort(),
		ProbeMode:     ep.EffectiveProbeMode(),
		Health:        ep.Status.Health,
		DaysRemaining: ep.Status.DaysRemaining,
		Issuer:        ep.Status.Issuer,
		LastError:     ep.Status.LastError,
	}
	if ep.Status.NotAfter != nil {
		s.NotAfter = ep.Status.NotAfter.UTC().Format(time.RFC3339)
	}
	if ep.Status.LastCheckedAt != nil {
		s.LastCheckedAt = ep.Status.LastCheckedAt.UTC().Format(time.RFC3339)
	}
	return s
}

func may(ctx context.Context, call addon.Call, verb, subresource string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:       watchedEndpoints.Group,
		Version:     watchedEndpoints.Version,
		Resource:    watchedEndpoints.Resource,
		Subresource: subresource,
		Verb:        verb,
	})
	if err != nil {
		return fmt.Errorf("asking whether you may %s watchedendpoints failed: %w", verb, err)
	}
	if !allowed {
		if subresource != "" {
			return fmt.Errorf("you may not %s watchedendpoints/%s in this workspace", verb, subresource)
		}
		return fmt.Errorf("you may not %s watchedendpoints in this workspace", verb)
	}
	return nil
}

func checkEndpointTool(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	var in struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(arguments, &in); err != nil {
		return nil, fmt.Errorf("arguments must be {\"name\": \"...\"}: %w", err)
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if err := may(ctx, call, "get", ""); err != nil {
		return nil, err
	}
	if err := may(ctx, call, "update", "status"); err != nil {
		return nil, err
	}

	call.Name = in.Name
	ep, err := loadEndpoint(ctx, call)
	if apierrors.IsNotFound(err) {
		return nil, fmt.Errorf("no WatchedEndpoint named %s in this workspace", in.Name)
	}
	if err != nil {
		return nil, fmt.Errorf("reading WatchedEndpoint %s failed: %w", in.Name, err)
	}

	res := defaultProber.Probe(ctx, probe.RequestFromEndpoint(ep, time.Now().UTC()))
	controllers.ApplyProbeResult(ep, res)
	if _, err := persistEndpointStatus(ctx, call, ep); err != nil {
		return nil, fmt.Errorf("updating status for WatchedEndpoint %s failed: %w", in.Name, err)
	}
	return map[string]any{
		"endpoint": summarizeEndpoint(ep),
		"result":   res,
	}, nil
}

func listExpiringCertsTool(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
	if err := may(ctx, call, "list", ""); err != nil {
		return nil, err
	}
	withinDays := certsv1alpha1.DefaultWarnDaysBeforeExpiry
	if len(strings.TrimSpace(string(arguments))) > 0 {
		var in struct {
			WithinDays *int `json:"withinDays"`
		}
		if err := json.Unmarshal(arguments, &in); err != nil {
			return nil, fmt.Errorf("arguments must be {\"withinDays\": <integer>}: %w", err)
		}
		if in.WithinDays != nil {
			if *in.WithinDays < 0 {
				return nil, fmt.Errorf("withinDays must be >= 0")
			}
			withinDays = *in.WithinDays
		}
	}

	list, err := call.Workspace.Resource(watchedEndpoints).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("listing WatchedEndpoints failed: %w", err)
	}

	expiring := []endpointSummary{}
	for i := range list.Items {
		var ep certsv1alpha1.WatchedEndpoint
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &ep); err != nil {
			return nil, err
		}
		if ep.Status.LastCheckedAt == nil {
			continue
		}
		if ep.Status.Health == certsv1alpha1.HealthUnreachable || ep.Status.DaysRemaining <= withinDays {
			expiring = append(expiring, summarizeEndpoint(&ep))
		}
	}

	sort.Slice(expiring, func(i, j int) bool {
		if expiring[i].Health == certsv1alpha1.HealthUnreachable && expiring[j].Health != certsv1alpha1.HealthUnreachable {
			return true
		}
		if expiring[j].Health == certsv1alpha1.HealthUnreachable && expiring[i].Health != certsv1alpha1.HealthUnreachable {
			return false
		}
		if expiring[i].DaysRemaining != expiring[j].DaysRemaining {
			return expiring[i].DaysRemaining < expiring[j].DaysRemaining
		}
		return expiring[i].Name < expiring[j].Name
	})

	return map[string]any{
		"withinDays":     withinDays,
		"totalEndpoints": len(list.Items),
		"count":          len(expiring),
		"expiring":       expiring,
	}, nil
}
