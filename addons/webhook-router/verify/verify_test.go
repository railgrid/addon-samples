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

package verify_test

import (
	"strings"
	"testing"

	"github.com/railgrid/addon-samples/addons/webhook-router/verify"
)

func TestVerifyHMACSHA256(t *testing.T) {
	secret := []byte("whsec_test_signing_key")
	payload := []byte(`{"id":"evt_123","type":"invoice.paid","amount":4900}`)
	prefixed := verify.SignHMACSHA256(secret, payload)
	if !strings.HasPrefix(prefixed, "sha256=") {
		t.Fatalf("expected sha256= prefix, got %q", prefixed)
	}
	rawHex := strings.TrimPrefix(prefixed, "sha256=")

	t.Run("valid sha256= signature", func(t *testing.T) {
		if !verify.VerifyHMACSHA256(secret, payload, prefixed) {
			t.Fatal("expected prefixed sha256= signature to verify")
		}
		if !verify.VerifyHMACSHA256(secret, payload, "SHA256="+strings.ToUpper(rawHex)) {
			t.Fatal("expected uppercase SHA256= signature to verify")
		}
	})

	t.Run("valid raw hex signature", func(t *testing.T) {
		if !verify.VerifyHMACSHA256(secret, payload, rawHex) {
			t.Fatal("expected raw hex signature to verify")
		}
		if !verify.VerifyHMACSHA256(secret, payload, "  "+rawHex+"\n") {
			t.Fatal("expected trimmed raw hex signature to verify")
		}
	})

	t.Run("invalid signature", func(t *testing.T) {
		bad := "sha256=" + strings.Repeat("a", 64)
		if verify.VerifyHMACSHA256(secret, payload, bad) {
			t.Fatal("expected wrong signature to fail")
		}
		if verify.VerifyHMACSHA256(secret, payload, "") {
			t.Fatal("expected empty signature to fail")
		}
		if verify.VerifyHMACSHA256(secret, payload, "sha256=not-hex") {
			t.Fatal("expected malformed hex signature to fail")
		}
		if verify.VerifyHMACSHA256(secret, payload, "sha256=abcd") {
			t.Fatal("expected short signature to fail")
		}
		if verify.VerifyHMACSHA256(nil, payload, prefixed) {
			t.Fatal("expected empty secret to fail")
		}
		if verify.VerifyHMACSHA256([]byte("other-secret"), payload, prefixed) {
			t.Fatal("expected mismatched secret to fail")
		}
	})

	t.Run("tampered body", func(t *testing.T) {
		tampered := []byte(`{"id":"evt_123","type":"invoice.paid","amount":100}`)
		if verify.VerifyHMACSHA256(secret, tampered, prefixed) {
			t.Fatal("expected tampered body with sha256= sig to fail")
		}
		if verify.VerifyHMACSHA256(secret, tampered, rawHex) {
			t.Fatal("expected tampered body with raw hex sig to fail")
		}
	})
}

func TestMatchesEventFilter(t *testing.T) {
	cases := []struct {
		name   string
		filter []string
		event  string
		want   bool
	}{
		{"empty filter allows all", nil, "invoice.paid", true},
		{"blank filter entries allow all", []string{"", "  "}, "invoice.paid", true},
		{"exact match", []string{"invoice.paid", "customer.created"}, "invoice.paid", true},
		{"exact mismatch", []string{"invoice.paid", "customer.created"}, "charge.failed", false},
		{"wildcard all", []string{"*"}, "anything.here", true},
		{"prefix wildcard match", []string{"invoice.*"}, "invoice.payment_failed", true},
		{"prefix wildcard mismatch", []string{"invoice.*"}, "customer.created", false},
		{"trimmed entries", []string{"  push  "}, "push", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := verify.MatchesEventFilter(tc.filter, tc.event); got != tc.want {
				t.Fatalf("MatchesEventFilter(%v, %q) = %v, want %v", tc.filter, tc.event, got, tc.want)
			}
		})
	}
}

func TestHeadersHelpers(t *testing.T) {
	headers := map[string]string{
		"X-Signature-256": "sha256=deadbeef",
		"Authorization":   "Bearer super-secret",
		"Content-Type":    "application/json",
	}
	if got := verify.LookupHeader(headers, "x-signature-256"); got != "sha256=deadbeef" {
		t.Fatalf("LookupHeader = %q, want sha256=deadbeef", got)
	}
	sanitized := verify.SanitizeHeaders(headers)
	if sanitized["Authorization"] != "[redacted]" {
		t.Fatalf("expected Authorization to be redacted, got %q", sanitized["Authorization"])
	}
	if sanitized["Content-Type"] != "application/json" {
		t.Fatalf("unexpected Content-Type: %q", sanitized["Content-Type"])
	}
}
