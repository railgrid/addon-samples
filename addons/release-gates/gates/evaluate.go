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

// Package gates implements pure, deterministic deployment gate evaluation
// against FreezeWindows and DeployOverrides.
package gates

import (
	"fmt"
	"sort"
	"strings"
	"time"

	releasesv1alpha1 "github.com/railgrid/addon-samples/addons/release-gates/apis/v1alpha1"
)

// Decision is the result of evaluating whether a deploy is permitted.
type Decision struct {
	Allowed         bool   `json:"allowed"`
	BlockedByFreeze string `json:"blockedByFreeze,omitempty"`
	OverriddenBy    string `json:"overriddenBy,omitempty"`
	Reason          string `json:"reason"`
}

// EffectiveDurationMinutes returns the override duration, applying the default
// when unset.
func EffectiveDurationMinutes(minutes int) int {
	if minutes == 0 {
		return releasesv1alpha1.DefaultOverrideDurationMinutes
	}
	return minutes
}

// FreezePhaseAt computes a FreezeWindow's phase, active flag, and exact
// duration until its next scheduled state transition (if any).
func FreezePhaseAt(now time.Time, f *releasesv1alpha1.FreezeWindow) (phase string, active bool, next time.Duration, hasNext bool) {
	if f == nil || !f.Spec.EndsAt.After(f.Spec.StartsAt.Time) {
		return "", false, 0, false
	}
	if now.Before(f.Spec.StartsAt.Time) {
		return releasesv1alpha1.FreezePhaseScheduled, false, f.Spec.StartsAt.Sub(now), true
	}
	if !now.Before(f.Spec.EndsAt.Time) {
		return releasesv1alpha1.FreezePhaseEnded, false, 0, false
	}
	return releasesv1alpha1.FreezePhaseActive, true, f.Spec.EndsAt.Sub(now), true
}

// FreezeMatches reports whether f covers the given environment and service.
// When f.Spec.Services is empty, it covers all services in matching environments.
func FreezeMatches(f *releasesv1alpha1.FreezeWindow, env, service string) bool {
	if f == nil {
		return false
	}
	env = strings.TrimSpace(env)
	service = strings.TrimSpace(service)
	if env == "" {
		return false
	}
	if !containsFold(f.Spec.Environments, env) {
		return false
	}
	if len(f.Spec.Services) == 0 {
		return true
	}
	if service == "" {
		return false
	}
	return containsFold(f.Spec.Services, service)
}

// OverrideApplies reports whether o is an approved, unexpired override covering
// the specified freeze window, environment, and service at time now.
func OverrideApplies(now time.Time, o *releasesv1alpha1.DeployOverride, freezeName, env, service string) bool {
	if o == nil {
		return false
	}
	if o.Status.Phase != releasesv1alpha1.OverridePhaseApproved {
		return false
	}
	if o.Status.ExpiresAt == nil || !now.Before(o.Status.ExpiresAt.Time) {
		return false
	}
	if o.Spec.FreezeRef != freezeName {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(o.Spec.Environment), strings.TrimSpace(env)) {
		return false
	}
	overrideService := strings.TrimSpace(o.Spec.Service)
	if overrideService == "" {
		return true
	}
	return strings.EqualFold(overrideService, strings.TrimSpace(service))
}

// Evaluate checks whether a deploy for env and service is allowed at time now.
// Every active matching FreezeWindow blocks the deploy unless an Approved,
// unexpired DeployOverride targets that freeze, environment, and service.
func Evaluate(now time.Time, env, service string, freezes []releasesv1alpha1.FreezeWindow, overrides []releasesv1alpha1.DeployOverride) Decision {
	env = strings.TrimSpace(env)
	service = strings.TrimSpace(service)

	sortedFreezes := make([]releasesv1alpha1.FreezeWindow, len(freezes))
	copy(sortedFreezes, freezes)
	sort.Slice(sortedFreezes, func(i, j int) bool {
		return sortedFreezes[i].Name < sortedFreezes[j].Name
	})

	sortedOverrides := make([]releasesv1alpha1.DeployOverride, len(overrides))
	copy(sortedOverrides, overrides)
	sort.Slice(sortedOverrides, func(i, j int) bool {
		return sortedOverrides[i].Name < sortedOverrides[j].Name
	})

	var overriddenBy string
	var matchedActive []string

	for i := range sortedFreezes {
		f := &sortedFreezes[i]
		_, active, _, _ := FreezePhaseAt(now, f)
		if !active || !FreezeMatches(f, env, service) {
			continue
		}
		matchedActive = append(matchedActive, f.Name)

		var matchingOverride *releasesv1alpha1.DeployOverride
		for j := range sortedOverrides {
			o := &sortedOverrides[j]
			if OverrideApplies(now, o, f.Name, env, service) {
				matchingOverride = o
				break
			}
		}
		if matchingOverride == nil {
			target := targetLabel(env, service)
			reason := fmt.Sprintf("blocked by active freeze window %q for %s until %s", f.Name, target, f.Spec.EndsAt.UTC().Format(time.RFC3339))
			if msg := strings.TrimSpace(f.Spec.Reason); msg != "" {
				reason = fmt.Sprintf("%s (%s)", reason, msg)
			}
			return Decision{
				Allowed:         false,
				BlockedByFreeze: f.Name,
				Reason:          reason,
			}
		}
		overriddenBy = matchingOverride.Name
	}

	target := targetLabel(env, service)
	if len(matchedActive) > 0 {
		return Decision{
			Allowed:      true,
			OverriddenBy: overriddenBy,
			Reason:       fmt.Sprintf("allowed for %s by approved override %q covering active freeze %q", target, overriddenBy, strings.Join(matchedActive, ", ")),
		}
	}
	return Decision{
		Allowed: true,
		Reason:  fmt.Sprintf("allowed for %s: no active freeze window matches", target),
	}
}

func containsFold(items []string, needle string) bool {
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(item), needle) {
			return true
		}
	}
	return false
}

func targetLabel(env, service string) string {
	if service == "" {
		return env
	}
	return env + "/" + service
}
