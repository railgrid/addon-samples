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

package stripeclient_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/railgrid/addon-samples/addons/stripe-ops/stripeclient"
)

func TestMockLookupCustomer(t *testing.T) {
	mock := stripeclient.NewMock()
	ctx := t.Context()

	all, err := mock.LookupCustomer(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Customers) != 5 {
		t.Fatalf("expected 5 seeded mock customers, got %d", len(all.Customers))
	}
	if len(all.Subscriptions) != 5 {
		t.Fatalf("expected 5 seeded subscriptions, got %d", len(all.Subscriptions))
	}
	if len(all.Charges) != 10 {
		t.Fatalf("expected 10 seeded charges, got %d", len(all.Charges))
	}

	byEmail, err := mock.LookupCustomer(ctx, "initech@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(byEmail.Customers) != 1 || byEmail.Customers[0].ID != "cus_mock_initech" {
		t.Fatalf("expected initech match, got %+v", byEmail.Customers)
	}
	if len(byEmail.Charges) != 2 {
		t.Fatalf("expected 2 charges for initech, got %d", len(byEmail.Charges))
	}

	byID, err := mock.LookupCustomer(ctx, "cus_mock_acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(byID.Customers) != 1 || byID.Customers[0].Email != "acme@example.com" {
		t.Fatalf("expected acme match by ID, got %+v", byID.Customers)
	}

	empty, err := mock.LookupCustomer(ctx, "nobody@missing.test")
	if err != nil {
		t.Fatal(err)
	}
	if len(empty.Customers) != 0 || len(empty.Charges) != 0 {
		t.Fatalf("expected no matches, got %+v", empty)
	}
}

func TestMockCreateRefund(t *testing.T) {
	mock := stripeclient.NewMock()
	ctx := t.Context()

	r1, err := mock.CreateRefund(ctx, "ch_mock_initech_001", 7900, "duplicate", "Duplicate billing retry")
	if err != nil {
		t.Fatal(err)
	}
	r2, err := mock.CreateRefund(ctx, "ch_mock_initech_001", 7900, "duplicate", "Duplicate billing retry")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(r1.ID, "re_mock_") || r1.ID != r2.ID {
		t.Fatalf("expected deterministic mock refund ID, got %q and %q", r1.ID, r2.ID)
	}

	if _, err := mock.CreateRefund(ctx, "ch_mock_globex_002", 12000, "requested_by_customer", ""); err == nil {
		t.Fatal("expected error when refund exceeds remaining refundable balance (15000 - 5000 = 10000)")
	}
	if _, err := mock.CreateRefund(ctx, "ch_does_not_exist", 100, "duplicate", ""); err == nil {
		t.Fatal("expected error for unknown mock charge")
	}
}

func TestLiveClientAgainstHTTPTestServer(t *testing.T) {
	const testKey = "sk_test_super_secret_do_not_leak"
	var sawAuth, sawRefundForm bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+testKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sawAuth = true
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/account":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":               "acct_123",
				"default_currency": "usd",
				"settings":         map[string]any{"dashboard": map[string]any{"display_name": "Acme Production"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/customers":
			if r.URL.Query().Get("email") != "acme@example.com" {
				t.Errorf("unexpected email query: %q", r.URL.Query().Get("email"))
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": "cus_live_1", "name": "Acme Corp", "email": "acme@example.com", "currency": "usd", "created": 1736985600},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/customers/cus_live_1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "cus_live_1", "name": "Acme Corp", "email": "acme@example.com", "currency": "usd", "created": 1736985600,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/subscriptions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{
						"id":                 "sub_live_1",
						"customer":           "cus_live_1",
						"status":             "active",
						"current_period_end": 1767225600,
						"items": map[string]any{
							"data": []map[string]any{
								{"price": map[string]any{"nickname": "Enterprise", "unit_amount": 120000, "currency": "usd"}},
							},
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/charges":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"id": "ch_live_1", "customer": "cus_live_1", "amount": 24900, "amount_refunded": 0, "currency": "usd", "status": "succeeded", "description": "Seats", "created": 1765376520},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/refunds":
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse form: %v", err)
			}
			if r.FormValue("charge") == "ch_live_1" && r.FormValue("amount") == "24900" && r.FormValue("reason") == "requested_by_customer" && r.FormValue("metadata[notes]") == "Support ticket #99" {
				sawRefundForm = true
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       "re_live_1",
				"charge":   "ch_live_1",
				"amount":   24900,
				"currency": "usd",
				"reason":   "requested_by_customer",
				"status":   "succeeded",
				"created":  1765376590,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := stripeclient.NewLive(testKey, stripeclient.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()

	acct, err := client.Account(ctx)
	if err != nil || acct.Name != "Acme Production" || acct.Currency != "usd" {
		t.Fatalf("Account() = %+v, %v", acct, err)
	}

	lookup, err := client.LookupCustomer(ctx, "acme@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(lookup.Customers) != 1 || len(lookup.Subscriptions) != 1 || len(lookup.Charges) != 1 {
		t.Fatalf("unexpected lookup result: %+v", lookup)
	}
	if lookup.Subscriptions[0].PlanName != "Enterprise" {
		t.Fatalf("unexpected plan name: %+v", lookup.Subscriptions[0])
	}

	lookupByID, err := client.LookupCustomer(ctx, "cus_live_1")
	if err != nil || len(lookupByID.Customers) != 1 {
		t.Fatalf("LookupCustomer(byID) = %+v, %v", lookupByID, err)
	}

	refund, err := client.CreateRefund(ctx, "ch_live_1", 24900, "requested_by_customer", "Support ticket #99")
	if err != nil {
		t.Fatal(err)
	}
	if refund.ID != "re_live_1" || refund.Status != "succeeded" {
		t.Fatalf("unexpected refund: %+v", refund)
	}
	if !sawAuth || !sawRefundForm {
		t.Fatalf("expected auth=%v and refundForm=%v", sawAuth, sawRefundForm)
	}
}

func TestLiveClientNeverLeaksAPIKeyInErrors(t *testing.T) {
	const testKey = "sk_live_secret_value_99999"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{
				"type":    "invalid_request_error",
				"code":    "api_key_expired",
				"message": "Invalid API Key provided: " + testKey,
			},
		})
	}))
	defer srv.Close()

	client, err := stripeclient.NewLive(testKey, stripeclient.WithBaseURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Account(t.Context())
	if err == nil {
		t.Fatal("expected error from 401 response")
	}
	if strings.Contains(err.Error(), testKey) {
		t.Fatalf("API key leaked in error: %v", err)
	}
}
