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

// Package stripeclient talks to either the live Stripe REST API or a
// deterministic in-process mock fixture store when mode is "mock".
// API keys are never logged or included in returned errors.
package stripeclient

import (
	"context"
	"time"
)

// AccountInfo summarizes a Stripe account for StripeConnection status.
type AccountInfo struct {
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

// Customer represents a Stripe customer record.
type Customer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Currency string `json:"currency"`
	Created  int64  `json:"created"`
}

// Subscription represents a Stripe subscription record.
type Subscription struct {
	ID                 string `json:"id"`
	CustomerID         string `json:"customerID"`
	PlanName           string `json:"planName"`
	Status             string `json:"status"`
	AmountCents        int64  `json:"amountCents"`
	Currency           string `json:"currency"`
	CurrentPeriodEndAt string `json:"currentPeriodEndAt"`
}

// Charge represents a Stripe charge record.
type Charge struct {
	ID             string `json:"id"`
	CustomerID     string `json:"customerID"`
	CustomerEmail  string `json:"customerEmail"`
	AmountCents    int64  `json:"amountCents"`
	AmountRefunded int64  `json:"amountRefunded"`
	Currency       string `json:"currency"`
	Status         string `json:"status"`
	Description    string `json:"description"`
	CreatedAt      string `json:"createdAt"`
}

// LookupResult groups customer billing records returned by lookup-customer.
type LookupResult struct {
	Mode          string         `json:"mode"`
	AccountName   string         `json:"accountName"`
	Query         string         `json:"query"`
	Customers     []Customer     `json:"customers"`
	Subscriptions []Subscription `json:"subscriptions"`
	Charges       []Charge       `json:"charges"`
}

// RefundResult is returned when a refund is created via Stripe or mock mode.
type RefundResult struct {
	ID          string `json:"id"`
	ChargeID    string `json:"chargeID"`
	AmountCents int64  `json:"amountCents"`
	Currency    string `json:"currency"`
	Reason      string `json:"reason"`
	Status      string `json:"status"`
	CreatedAt   string `json:"createdAt"`
}

// Client is implemented by both the deterministic mock client and live REST client.
type Client interface {
	Account(ctx context.Context) (AccountInfo, error)
	LookupCustomer(ctx context.Context, query string) (LookupResult, error)
	CreateRefund(ctx context.Context, chargeID string, amountCents int64, reason, notes string) (RefundResult, error)
}

func formatUnixRFC3339(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return time.Unix(ts, 0).UTC().Format(time.RFC3339)
}
