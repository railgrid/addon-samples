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

// Package evaluate implements deterministic feature-flag evaluation using
// FNV-1a percentage bucketing and explicit rule precedence.
package evaluate

import (
	"fmt"
	"hash/fnv"
	"strings"

	flagsv1alpha1 "github.com/railgrid/addon-samples/addons/flags/apis/v1alpha1"
)

const (
	ReasonKillSwitch  = "kill_switch"
	ReasonDenyList    = "deny_list"
	ReasonAllowList   = "allow_list"
	ReasonEnvDisabled = "env_disabled"
	ReasonRolloutIn   = "rollout_in"
	ReasonRolloutOut  = "rollout_out"
	ReasonDefault     = "default"
)

// Result is the output of evaluating a Flag for an environment and subject.
type Result struct {
	Key         string `json:"key"`
	Environment string `json:"environment"`
	Value       bool   `json:"value"`
	Reason      string `json:"reason"`
	MatchedRule string `json:"matchedRule,omitempty"`
	Bucket      int    `json:"bucket"`
}

// Bucket returns a deterministic integer in [0, 99] computed with 32-bit
// FNV-1a over "<flagKey>:<env>:<subject>".
func Bucket(flagKey, env, subject string) int {
	h := fnv.New32a()
	_, _ = fmt.Fprintf(h, "%s:%s:%s", flagKey, env, subject)
	return int(h.Sum32() % 100)
}

// Evaluate computes the flag value for env and subject using strict precedence:
//  1. killSwitch   -> false (kill_switch)
//  2. denyList     -> false (deny_list)
//  3. allowList    -> true  (allow_list)
//  4. !env.enabled -> false (env_disabled)
//  5. rollout      -> FNV-1a("<flagKey>:<env>:<subject>") % 100 < rolloutPercent
//     (rollout_in / rollout_out; 100 is always true, 0 is always false)
//  6. defaultValue -> flag.Spec.DefaultValue (default)
func Evaluate(flag *flagsv1alpha1.Flag, env, subject string) Result {
	flagKey := strings.TrimSpace(flag.Spec.Key)
	if flagKey == "" {
		flagKey = flag.Name
	}
	env = strings.TrimSpace(env)
	subject = strings.TrimSpace(subject)
	bucket := Bucket(flagKey, env, subject)

	if flag.Spec.KillSwitch {
		return Result{
			Key:         flagKey,
			Environment: env,
			Value:       false,
			Reason:      ReasonKillSwitch,
			MatchedRule: "killSwitch",
			Bucket:      bucket,
		}
	}

	if rule := FindEnvironmentRule(flag.Spec.Environments, env); rule != nil {
		if subject != "" && containsExact(rule.DenyList, subject) {
			return Result{
				Key:         flagKey,
				Environment: env,
				Value:       false,
				Reason:      ReasonDenyList,
				MatchedRule: rule.Name + ":denyList",
				Bucket:      bucket,
			}
		}
		if subject != "" && containsExact(rule.AllowList, subject) {
			return Result{
				Key:         flagKey,
				Environment: env,
				Value:       true,
				Reason:      ReasonAllowList,
				MatchedRule: rule.Name + ":allowList",
				Bucket:      bucket,
			}
		}
		if !rule.Enabled {
			return Result{
				Key:         flagKey,
				Environment: env,
				Value:       false,
				Reason:      ReasonEnvDisabled,
				MatchedRule: rule.Name,
				Bucket:      bucket,
			}
		}
		if rule.RolloutPercent >= 100 {
			return Result{
				Key:         flagKey,
				Environment: env,
				Value:       true,
				Reason:      ReasonRolloutIn,
				MatchedRule: rule.Name + ":rollout=100",
				Bucket:      bucket,
			}
		}
		if rule.RolloutPercent <= 0 {
			return Result{
				Key:         flagKey,
				Environment: env,
				Value:       false,
				Reason:      ReasonRolloutOut,
				MatchedRule: rule.Name + ":rollout=0",
				Bucket:      bucket,
			}
		}
		if bucket < rule.RolloutPercent {
			return Result{
				Key:         flagKey,
				Environment: env,
				Value:       true,
				Reason:      ReasonRolloutIn,
				MatchedRule: fmt.Sprintf("%s:rollout=%d", rule.Name, rule.RolloutPercent),
				Bucket:      bucket,
			}
		}
		return Result{
			Key:         flagKey,
			Environment: env,
			Value:       false,
			Reason:      ReasonRolloutOut,
			MatchedRule: fmt.Sprintf("%s:rollout=%d", rule.Name, rule.RolloutPercent),
			Bucket:      bucket,
		}
	}

	return Result{
		Key:         flagKey,
		Environment: env,
		Value:       flag.Spec.DefaultValue,
		Reason:      ReasonDefault,
		MatchedRule: "defaultValue",
		Bucket:      bucket,
	}
}

// FindEnvironmentRule returns a pointer to the first rule matching env
// (case-insensitively), or nil when none exists.
func FindEnvironmentRule(rules []flagsv1alpha1.EnvironmentRule, env string) *flagsv1alpha1.EnvironmentRule {
	target := strings.TrimSpace(env)
	for i := range rules {
		if strings.EqualFold(strings.TrimSpace(rules[i].Name), target) {
			return &rules[i]
		}
	}
	return nil
}

// ActiveEnvironments returns the count of enabled environment rules when the
// kill switch is inactive, or 0 when the kill switch is active.
func ActiveEnvironments(flag *flagsv1alpha1.Flag) int {
	if flag.Spec.KillSwitch {
		return 0
	}
	count := 0
	for _, rule := range flag.Spec.Environments {
		if rule.Enabled {
			count++
		}
	}
	return count
}

func containsExact(list []string, target string) bool {
	for _, item := range list {
		if strings.TrimSpace(item) == target {
			return true
		}
	}
	return false
}
