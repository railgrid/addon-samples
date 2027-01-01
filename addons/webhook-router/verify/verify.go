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

// Package verify handles constant-time HMAC-SHA256 webhook signature
// verification, event filtering, header lookup, and header redaction.
package verify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const sha256Prefix = "sha256="

// SignHMACSHA256 computes the canonical "sha256=<hex>" HMAC-SHA256 signature
// for payload signed with secret.
func SignHMACSHA256(secret, payload []byte) string {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(payload)
	return sha256Prefix + hex.EncodeToString(mac.Sum(nil))
}

// VerifyHMACSHA256 validates signature against the HMAC-SHA256 digest of
// payload using secret with constant-time hmac.Equal comparison. Both
// "sha256=<hex>" (case-insensitive prefix) and raw "<hex>" formats are
// accepted.
func VerifyHMACSHA256(secret, payload []byte, signature string) bool {
	if len(secret) == 0 {
		return false
	}
	sig := strings.TrimSpace(signature)
	if sig == "" {
		return false
	}
	if len(sig) >= len(sha256Prefix) && strings.EqualFold(sig[:len(sha256Prefix)], sha256Prefix) {
		sig = sig[len(sha256Prefix):]
	}
	provided, err := hex.DecodeString(sig)
	if err != nil || len(provided) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(payload)
	expected := mac.Sum(nil)
	return hmac.Equal(provided, expected)
}

// MatchesEventFilter reports whether eventType passes filter. An empty filter
// accepts every event type. Entries match exactly or with a trailing "*"
// wildcard prefix (for example, "invoice.*" matches "invoice.paid").
func MatchesEventFilter(filter []string, eventType string) bool {
	if len(filter) == 0 {
		return true
	}
	eventType = strings.TrimSpace(eventType)
	hasNonEmpty := false
	for _, raw := range filter {
		pattern := strings.TrimSpace(raw)
		if pattern == "" {
			continue
		}
		hasNonEmpty = true
		if pattern == "*" {
			return true
		}
		if strings.HasSuffix(pattern, "*") {
			prefix := strings.TrimSuffix(pattern, "*")
			if strings.HasPrefix(eventType, prefix) {
				return true
			}
			continue
		}
		if pattern == eventType {
			return true
		}
	}
	return !hasNonEmpty
}

// LookupHeader returns the value of header name from headers, matching
// header names case-insensitively.
func LookupHeader(headers map[string]string, name string) string {
	if len(headers) == 0 || name == "" {
		return ""
	}
	if v, ok := headers[name]; ok {
		return v
	}
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

var sensitiveHeaders = map[string]bool{
	"authorization":       true,
	"proxy-authorization": true,
	"cookie":              true,
	"set-cookie":          true,
	"x-api-key":           true,
}

// SanitizeHeaders copies headers and redacts common credential headers before
// persisting or returning delivery metadata.
func SanitizeHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(headers))
	for k, v := range headers {
		if sensitiveHeaders[strings.ToLower(strings.TrimSpace(k))] {
			out[k] = "[redacted]"
			continue
		}
		out[k] = v
	}
	return out
}
