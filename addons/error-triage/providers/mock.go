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

package providers

import (
	"context"

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
)

// MockProvider returns 5 realistic production exceptions for demos and testing.
type MockProvider struct{}

// NewMockProvider constructs a MockProvider.
func NewMockProvider() *MockProvider {
	return &MockProvider{}
}

func (m *MockProvider) Name() string { return errorsv1alpha1.ProviderMock }

func (m *MockProvider) ListIssues(_ context.Context, _ SourceConfig) ([]FetchedIssue, error) {
	return []FetchedIssue{
		{
			ExternalID: "mock-1001",
			Title:      "pq: deadlock detected on invoice_items row update",
			Culprit:    "billing/invoice.go:UpdateLineItems",
			Service:    "billing-api",
			Level:      errorsv1alpha1.LevelFatal,
			EventCount: 4821,
			UserCount:  612,
			FirstSeen:  "2026-12-26T08:14:22Z",
			LastSeen:   "2026-12-28T23:41:05Z",
			StackSummary: `pq: deadlock detected (SQLSTATE 40P01)
  at billing/invoice.go:184 UpdateLineItems()
  at billing/invoice.go:92  FinalizeInvoice()
  at api/handlers/billing.go:217 POST /v1/invoices/:id/finalize
  at net/http/server.go:2220 HandlerFunc.ServeHTTP()`,
		},
		{
			ExternalID: "mock-1002",
			Title:      "JWKS cache miss caused 502 spike during key rotation",
			Culprit:    "auth/jwks.go:VerifyBearerToken",
			Service:    "auth-gateway",
			Level:      errorsv1alpha1.LevelFatal,
			EventCount: 1943,
			UserCount:  1104,
			FirstSeen:  "2026-12-28T14:02:11Z",
			LastSeen:   "2026-12-28T23:39:48Z",
			StackSummary: `errors.New("jwks: unknown kid=rot-2026-12b after stale refresh")
  at auth/jwks.go:129 VerifyBearerToken()
  at middleware/auth.go:64 RequireSession()
  at gateway/proxy.go:142 ForwardRequest()
  at net/http/server.go:2220 HandlerFunc.ServeHTTP()`,
		},
		{
			ExternalID: "mock-1003",
			Title:      "TypeError: Cannot read properties of undefined (reading 'currency')",
			Culprit:    "src/checkout/pricing.ts:computeCartTotal",
			Service:    "checkout-worker",
			Level:      errorsv1alpha1.LevelError,
			EventCount: 937,
			UserCount:  284,
			FirstSeen:  "2026-12-27T11:20:03Z",
			LastSeen:   "2026-12-28T23:18:19Z",
			StackSummary: `TypeError: Cannot read properties of undefined (reading 'currency')
  at computeCartTotal (src/checkout/pricing.ts:47:28)
  at processOrderJob (src/workers/checkout.ts:112:19)
  at Queue.runJob (node_modules/bullmq/src/classes/worker.ts:388:12)`,
		},
		{
			ExternalID: "mock-1004",
			Title:      "TLS handshake timeout delivering webhook event evt_3Qx8P2",
			Culprit:    "webhooks/dispatch.go:deliverAttempt",
			Service:    "webhook-dispatcher",
			Level:      errorsv1alpha1.LevelError,
			EventCount: 512,
			UserCount:  91,
			FirstSeen:  "2026-12-25T19:45:00Z",
			LastSeen:   "2026-12-28T22:55:42Z",
			StackSummary: `net/http: TLS handshake timeout (client timeout 10s exceeded)
  at webhooks/dispatch.go:203 deliverAttempt()
  at webhooks/retry.go:88 ExecuteWithBackoff()
  at webhooks/worker.go:54 Run()`,
		},
		{
			ExternalID: "mock-1005",
			Title:      "Slow bulk index flush exceeded 2.5s latency budget",
			Culprit:    "search/indexer.go:flushBatch",
			Service:    "search-indexer",
			Level:      errorsv1alpha1.LevelWarning,
			EventCount: 328,
			UserCount:  47,
			FirstSeen:  "2026-12-24T06:30:15Z",
			LastSeen:   "2026-12-28T21:12:07Z",
			StackSummary: `warn: bulk flush took 3.84s (budget 2.50s, docs=500, retries=2)
  at search/indexer.go:154 flushBatch()
  at search/indexer.go:97 ConsumeChanges()
  at cmd/indexer/main.go:71 main()`,
		},
	}, nil
}

func (m *MockProvider) UpdateStatus(_ context.Context, _ SourceConfig, _, _ string) error {
	return nil
}
