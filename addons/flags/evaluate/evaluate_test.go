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

package evaluate

import (
	"fmt"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	flagsv1alpha1 "github.com/railgrid/addon-samples/addons/flags/apis/v1alpha1"
)

func TestBucketDeterministicAndBounded(t *testing.T) {
	first := Bucket("new-checkout", "production", "user-42")
	for i := 0; i < 10; i++ {
		if got := Bucket("new-checkout", "production", "user-42"); got != first {
			t.Fatalf("expected deterministic bucket %d, got %d on iteration %d", first, got, i)
		}
	}
	if first < 0 || first >= 100 {
		t.Fatalf("bucket %d out of range [0, 99]", first)
	}

	seen := map[int]bool{}
	for i := 0; i < 50; i++ {
		b := Bucket("new-checkout", "production", fmt.Sprintf("user-%d", i))
		if b < 0 || b >= 100 {
			t.Fatalf("bucket %d out of range [0, 99]", b)
		}
		seen[b] = true
	}
	if len(seen) < 20 {
		t.Fatalf("expected diverse buckets across 50 subjects, got only %d distinct values", len(seen))
	}

	// Ensure key and env participate in hash.
	otherEnv := Bucket("new-checkout", "staging", "user-42")
	otherKey := Bucket("old-checkout", "production", "user-42")
	if otherEnv == first && otherKey == first {
		t.Fatalf("expected bucket to vary across env or flag key (all were %d)", first)
	}
}

func TestEvaluatePrecedence(t *testing.T) {
	baseFlag := func() *flagsv1alpha1.Flag {
		return &flagsv1alpha1.Flag{
			ObjectMeta: metav1.ObjectMeta{Name: "new-checkout"},
			Spec: flagsv1alpha1.FlagSpec{
				Key:          "new-checkout",
				DefaultValue: true,
				KillSwitch:   false,
				Environments: []flagsv1alpha1.EnvironmentRule{
					{
						Name:           "production",
						Enabled:        true,
						RolloutPercent: 100,
						AllowList:      []string{"vip-user", "both-user"},
						DenyList:       []string{"blocked-user", "both-user"},
					},
				},
			},
		}
	}

	t.Run("killSwitch beats allowList and rollout 100", func(t *testing.T) {
		flag := baseFlag()
		flag.Spec.KillSwitch = true

		res := Evaluate(flag, "production", "vip-user")
		if res.Value {
			t.Fatalf("expected false when killSwitch is active, got true")
		}
		if res.Reason != ReasonKillSwitch {
			t.Fatalf("expected reason %q, got %q", ReasonKillSwitch, res.Reason)
		}
		if res.Key != "new-checkout" || res.Environment != "production" {
			t.Fatalf("unexpected key/env: %+v", res)
		}
	})

	t.Run("denyList beats allowList and rollout 100", func(t *testing.T) {
		flag := baseFlag()
		res := Evaluate(flag, "production", "both-user")
		if res.Value {
			t.Fatalf("expected false when subject is in both denyList and allowList")
		}
		if res.Reason != ReasonDenyList {
			t.Fatalf("expected reason %q, got %q", ReasonDenyList, res.Reason)
		}
	})

	t.Run("allowList beats disabled environment and rollout 0", func(t *testing.T) {
		flag := baseFlag()
		flag.Spec.Environments[0].Enabled = false
		flag.Spec.Environments[0].RolloutPercent = 0

		res := Evaluate(flag, "production", "vip-user")
		if !res.Value {
			t.Fatalf("expected true for allowList subject even when env disabled")
		}
		if res.Reason != ReasonAllowList {
			t.Fatalf("expected reason %q, got %q", ReasonAllowList, res.Reason)
		}
	})

	t.Run("disabled environment returns false even with rollout 100 and default true", func(t *testing.T) {
		flag := baseFlag()
		flag.Spec.Environments[0].Enabled = false
		flag.Spec.Environments[0].RolloutPercent = 100

		res := Evaluate(flag, "production", "normal-user")
		if res.Value {
			t.Fatalf("expected false when environment is disabled")
		}
		if res.Reason != ReasonEnvDisabled {
			t.Fatalf("expected reason %q, got %q", ReasonEnvDisabled, res.Reason)
		}
	})

	t.Run("rollout 100 always true", func(t *testing.T) {
		flag := baseFlag()
		flag.Spec.Environments[0].RolloutPercent = 100
		res := Evaluate(flag, "production", "normal-user")
		if !res.Value || res.Reason != ReasonRolloutIn {
			t.Fatalf("expected true/%s, got %v/%s", ReasonRolloutIn, res.Value, res.Reason)
		}
	})

	t.Run("rollout 0 always false", func(t *testing.T) {
		flag := baseFlag()
		flag.Spec.Environments[0].RolloutPercent = 0
		res := Evaluate(flag, "production", "normal-user")
		if res.Value || res.Reason != ReasonRolloutOut {
			t.Fatalf("expected false/%s, got %v/%s", ReasonRolloutOut, res.Value, res.Reason)
		}
	})

	t.Run("partial rollout uses deterministic bucket", func(t *testing.T) {
		flag := baseFlag()
		flag.Spec.Environments[0].RolloutPercent = 50

		var inSubject, outSubject string
		for i := 0; i < 200 && (inSubject == "" || outSubject == ""); i++ {
			sub := fmt.Sprintf("acct-%d", i)
			b := Bucket("new-checkout", "production", sub)
			if b < 50 && inSubject == "" {
				inSubject = sub
			}
			if b >= 50 && outSubject == "" {
				outSubject = sub
			}
		}
		if inSubject == "" || outSubject == "" {
			t.Fatalf("failed to find subjects both inside and outside 50%% rollout")
		}

		inRes := Evaluate(flag, "production", inSubject)
		if !inRes.Value || inRes.Reason != ReasonRolloutIn {
			t.Fatalf("expected %s (bucket %d) in rollout: %+v", inSubject, inRes.Bucket, inRes)
		}
		outRes := Evaluate(flag, "production", outSubject)
		if outRes.Value || outRes.Reason != ReasonRolloutOut {
			t.Fatalf("expected %s (bucket %d) out of rollout: %+v", outSubject, outRes.Bucket, outRes)
		}
	})

	t.Run("missing environment falls back to defaultValue", func(t *testing.T) {
		flag := baseFlag()
		res := Evaluate(flag, "qa", "normal-user")
		if !res.Value || res.Reason != ReasonDefault {
			t.Fatalf("expected true/%s from defaultValue, got %v/%s", ReasonDefault, res.Value, res.Reason)
		}

		flag.Spec.DefaultValue = false
		res = Evaluate(flag, "qa", "normal-user")
		if res.Value || res.Reason != ReasonDefault {
			t.Fatalf("expected false/%s from defaultValue, got %v/%s", ReasonDefault, res.Value, res.Reason)
		}
	})

	t.Run("case-insensitive environment lookup", func(t *testing.T) {
		flag := baseFlag()
		res := Evaluate(flag, "PRODUCTION", "vip-user")
		if !res.Value || res.Reason != ReasonAllowList {
			t.Fatalf("expected case-insensitive rule match, got %+v", res)
		}
	})
}

func TestActiveEnvironments(t *testing.T) {
	flag := &flagsv1alpha1.Flag{
		Spec: flagsv1alpha1.FlagSpec{
			Key: "dark-mode",
			Environments: []flagsv1alpha1.EnvironmentRule{
				{Name: "development", Enabled: true, RolloutPercent: 100},
				{Name: "staging", Enabled: true, RolloutPercent: 50},
				{Name: "production", Enabled: false, RolloutPercent: 0},
			},
		},
	}
	if got := ActiveEnvironments(flag); got != 2 {
		t.Fatalf("expected 2 active environments, got %d", got)
	}
	flag.Spec.KillSwitch = true
	if got := ActiveEnvironments(flag); got != 0 {
		t.Fatalf("expected 0 active environments with killSwitch active, got %d", got)
	}
}
