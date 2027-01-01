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

package stripeclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

const (
	MockAccountName = "Stripe Ops Demo (Mock)"
	MockCurrency    = "usd"
)

// MockClient serves deterministic SaaS billing fixtures with zero credentials.
// It holds no mutable state so refunds behave identically across replicas.
type MockClient struct {
	accountName string
}

// NewMock returns a deterministic mock Stripe client.
func NewMock() *MockClient {
	return &MockClient{accountName: MockAccountName}
}

func (m *MockClient) Account(_ context.Context) (AccountInfo, error) {
	return AccountInfo{Name: m.accountName, Currency: MockCurrency}, nil
}

func (m *MockClient) LookupCustomer(_ context.Context, query string) (LookupResult, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	allCustomers, allSubs, allCharges := mockFixtures()

	matchedIDs := map[string]bool{}
	customers := []Customer{}
	for _, c := range allCustomers {
		if q == "" ||
			strings.Contains(strings.ToLower(c.Email), q) ||
			strings.Contains(strings.ToLower(c.ID), q) ||
			strings.Contains(strings.ToLower(c.Name), q) {
			customers = append(customers, c)
			matchedIDs[c.ID] = true
		}
	}

	subs := []Subscription{}
	for _, s := range allSubs {
		if matchedIDs[s.CustomerID] {
			subs = append(subs, s)
		}
	}

	charges := []Charge{}
	for _, ch := range allCharges {
		if matchedIDs[ch.CustomerID] {
			charges = append(charges, ch)
		}
	}

	return LookupResult{
		Mode:          "mock",
		AccountName:   m.accountName,
		Query:         strings.TrimSpace(query),
		Customers:     customers,
		Subscriptions: subs,
		Charges:       charges,
	}, nil
}

func (m *MockClient) CreateRefund(_ context.Context, chargeID string, amountCents int64, reason, notes string) (RefundResult, error) {
	chargeID = strings.TrimSpace(chargeID)
	if chargeID == "" {
		return RefundResult{}, fmt.Errorf("chargeID is required")
	}
	if amountCents <= 0 {
		return RefundResult{}, fmt.Errorf("amountCents must be positive")
	}

	_, _, allCharges := mockFixtures()
	var matched *Charge
	for i := range allCharges {
		if allCharges[i].ID == chargeID {
			matched = &allCharges[i]
			break
		}
	}
	if matched == nil {
		return RefundResult{}, fmt.Errorf("mock charge %q not found", chargeID)
	}
	refundable := matched.AmountCents - matched.AmountRefunded
	if amountCents > refundable {
		return RefundResult{}, fmt.Errorf("refund amount %d cents exceeds refundable balance %d cents on charge %s", amountCents, refundable, chargeID)
	}

	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s", chargeID, amountCents, reason, strings.TrimSpace(notes))))
	return RefundResult{
		ID:          "re_mock_" + hex.EncodeToString(sum[:6]),
		ChargeID:    chargeID,
		AmountCents: amountCents,
		Currency:    matched.Currency,
		Reason:      reason,
		Status:      "succeeded",
		CreatedAt:   time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func mockFixtures() ([]Customer, []Subscription, []Charge) {
	customers := []Customer{
		{ID: "cus_mock_acme", Name: "Acme Corp", Email: "acme@example.com", Currency: "usd", Created: 1736985600},
		{ID: "cus_mock_northwind", Name: "Northwind Labs", Email: "northwind@example.com", Currency: "usd", Created: 1739577600},
		{ID: "cus_mock_globex", Name: "Globex Systems", Email: "globex@example.com", Currency: "usd", Created: 1742083200},
		{ID: "cus_mock_initech", Name: "Initech Software", Email: "initech@example.com", Currency: "usd", Created: 1744675200},
		{ID: "cus_mock_umbrella", Name: "Umbrella Health", Email: "umbrella@example.com", Currency: "usd", Created: 1747267200},
	}

	subscriptions := []Subscription{
		{ID: "sub_mock_acme_ent", CustomerID: "cus_mock_acme", PlanName: "Enterprise Annual", Status: "active", AmountCents: 120000, Currency: "usd", CurrentPeriodEndAt: "2027-01-15T00:00:00Z"},
		{ID: "sub_mock_northwind_grw", CustomerID: "cus_mock_northwind", PlanName: "Growth Monthly", Status: "active", AmountCents: 19900, Currency: "usd", CurrentPeriodEndAt: "2027-01-18T00:00:00Z"},
		{ID: "sub_mock_globex_scl", CustomerID: "cus_mock_globex", PlanName: "Scale Monthly", Status: "active", AmountCents: 45000, Currency: "usd", CurrentPeriodEndAt: "2027-01-22T00:00:00Z"},
		{ID: "sub_mock_initech_pro", CustomerID: "cus_mock_initech", PlanName: "Pro Monthly", Status: "active", AmountCents: 7900, Currency: "usd", CurrentPeriodEndAt: "2027-01-25T00:00:00Z"},
		{ID: "sub_mock_umbrella_team", CustomerID: "cus_mock_umbrella", PlanName: "Team Monthly", Status: "past_due", AmountCents: 29900, Currency: "usd", CurrentPeriodEndAt: "2027-01-05T00:00:00Z"},
	}

	charges := []Charge{
		{ID: "ch_mock_acme_001", CustomerID: "cus_mock_acme", CustomerEmail: "acme@example.com", AmountCents: 24900, AmountRefunded: 0, Currency: "usd", Status: "succeeded", Description: "Additional seat pack (Q4)", CreatedAt: "2026-12-10T14:22:00Z"},
		{ID: "ch_mock_acme_002", CustomerID: "cus_mock_acme", CustomerEmail: "acme@example.com", AmountCents: 120000, AmountRefunded: 0, Currency: "usd", Status: "succeeded", Description: "Enterprise Annual renewal", CreatedAt: "2026-11-15T09:00:00Z"},
		{ID: "ch_mock_northwind_001", CustomerID: "cus_mock_northwind", CustomerEmail: "northwind@example.com", AmountCents: 19900, AmountRefunded: 0, Currency: "usd", Status: "succeeded", Description: "Growth Monthly invoice #2041", CreatedAt: "2026-12-18T11:05:00Z"},
		{ID: "ch_mock_northwind_002", CustomerID: "cus_mock_northwind", CustomerEmail: "northwind@example.com", AmountCents: 4900, AmountRefunded: 0, Currency: "usd", Status: "succeeded", Description: "Usage overage add-on", CreatedAt: "2026-12-03T16:40:00Z"},
		{ID: "ch_mock_globex_001", CustomerID: "cus_mock_globex", CustomerEmail: "globex@example.com", AmountCents: 45000, AmountRefunded: 0, Currency: "usd", Status: "succeeded", Description: "Scale Monthly invoice #8812", CreatedAt: "2026-12-22T08:15:00Z"},
		{ID: "ch_mock_globex_002", CustomerID: "cus_mock_globex", CustomerEmail: "globex@example.com", AmountCents: 15000, AmountRefunded: 5000, Currency: "usd", Status: "succeeded", Description: "Dedicated sandbox hours", CreatedAt: "2026-12-01T10:30:00Z"},
		{ID: "ch_mock_initech_001", CustomerID: "cus_mock_initech", CustomerEmail: "initech@example.com", AmountCents: 7900, AmountRefunded: 0, Currency: "usd", Status: "succeeded", Description: "Pro Monthly (duplicate retry)", CreatedAt: "2026-12-25T06:12:00Z"},
		{ID: "ch_mock_initech_002", CustomerID: "cus_mock_initech", CustomerEmail: "initech@example.com", AmountCents: 7900, AmountRefunded: 0, Currency: "usd", Status: "succeeded", Description: "Pro Monthly invoice #5120", CreatedAt: "2026-12-25T06:10:00Z"},
		{ID: "ch_mock_umbrella_001", CustomerID: "cus_mock_umbrella", CustomerEmail: "umbrella@example.com", AmountCents: 29900, AmountRefunded: 0, Currency: "usd", Status: "succeeded", Description: "Team Monthly invoice #3304", CreatedAt: "2026-12-05T13:45:00Z"},
		{ID: "ch_mock_umbrella_002", CustomerID: "cus_mock_umbrella", CustomerEmail: "umbrella@example.com", AmountCents: 95000, AmountRefunded: 0, Currency: "usd", Status: "succeeded", Description: "Annual compliance add-on", CreatedAt: "2026-11-28T17:20:00Z"},
	}

	return customers, subscriptions, charges
}
