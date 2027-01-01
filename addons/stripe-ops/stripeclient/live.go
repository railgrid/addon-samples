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
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is the production Stripe REST API origin.
const DefaultBaseURL = "https://api.stripe.com"

// LiveClient calls the Stripe REST API over HTTPS using a bearer API key.
// The API key is never included in errors, logs, or returned structs.
type LiveClient struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

// LiveOption configures a LiveClient (used to inject httptest.Server URLs in tests).
type LiveOption func(*LiveClient)

// WithBaseURL overrides the Stripe API origin (e.g. an httptest.Server URL).
func WithBaseURL(baseURL string) LiveOption {
	return func(c *LiveClient) {
		if trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/"); trimmed != "" {
			c.baseURL = trimmed
		}
	}
}

// WithHTTPClient overrides the underlying http.Client.
func WithHTTPClient(client *http.Client) LiveOption {
	return func(c *LiveClient) {
		if client != nil {
			c.httpClient = client
		}
	}
}

// NewLive constructs a LiveClient for the given API key.
func NewLive(apiKey string, opts ...LiveOption) (*LiveClient, error) {
	key := strings.TrimSpace(apiKey)
	if key == "" {
		return nil, fmt.Errorf("stripe apiKey is empty")
	}
	c := &LiveClient{
		baseURL:    DefaultBaseURL,
		apiKey:     key,
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c, nil
}

func (c *LiveClient) sanitizeMessage(msg string) string {
	if c.apiKey != "" {
		msg = strings.ReplaceAll(msg, c.apiKey, "[REDACTED]")
	}
	return msg
}

func (c *LiveClient) do(ctx context.Context, method, path string, query url.Values, form url.Values, out any) error {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return fmt.Errorf("building stripe request: %s", c.sanitizeMessage(err.Error()))
	}
	req.Header.Set("Authorization", "Bearer "+c.apiKey)
	req.Header.Set("Accept", "application/json")
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("stripe request to %s failed: %s", path, c.sanitizeMessage(err.Error()))
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("reading stripe response from %s: %s", path, c.sanitizeMessage(err.Error()))
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var errEnv struct {
			Error struct {
				Type    string `json:"type"`
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &errEnv) == nil && errEnv.Error.Message != "" {
			return fmt.Errorf("stripe API error (%d %s): %s", resp.StatusCode, errEnv.Error.Code, c.sanitizeMessage(errEnv.Error.Message))
		}
		return fmt.Errorf("stripe API error (%d): request to %s rejected", resp.StatusCode, path)
	}

	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("decoding stripe response from %s: %w", path, err)
		}
	}
	return nil
}

func (c *LiveClient) Account(ctx context.Context) (AccountInfo, error) {
	var resp struct {
		ID              string `json:"id"`
		DefaultCurrency string `json:"default_currency"`
		Settings        struct {
			Dashboard struct {
				DisplayName string `json:"display_name"`
			} `json:"dashboard"`
		} `json:"settings"`
		BusinessProfile struct {
			Name string `json:"name"`
		} `json:"business_profile"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/account", nil, nil, &resp); err != nil {
		return AccountInfo{}, err
	}
	name := strings.TrimSpace(resp.Settings.Dashboard.DisplayName)
	if name == "" {
		name = strings.TrimSpace(resp.BusinessProfile.Name)
	}
	if name == "" {
		name = resp.ID
	}
	currency := strings.ToLower(strings.TrimSpace(resp.DefaultCurrency))
	if currency == "" {
		currency = "usd"
	}
	return AccountInfo{Name: name, Currency: currency}, nil
}

type stripeCustomerObj struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Currency string `json:"currency"`
	Created  int64  `json:"created"`
}

func (c *LiveClient) LookupCustomer(ctx context.Context, query string) (LookupResult, error) {
	q := strings.TrimSpace(query)
	var rawCustomers []stripeCustomerObj

	if strings.HasPrefix(q, "cus_") {
		var single stripeCustomerObj
		if err := c.do(ctx, http.MethodGet, "/v1/customers/"+url.PathEscape(q), nil, nil, &single); err != nil {
			return LookupResult{}, err
		}
		rawCustomers = append(rawCustomers, single)
	} else {
		params := url.Values{"limit": {"10"}}
		if q != "" {
			params.Set("email", q)
		}
		var list struct {
			Data []stripeCustomerObj `json:"data"`
		}
		if err := c.do(ctx, http.MethodGet, "/v1/customers", params, nil, &list); err != nil {
			return LookupResult{}, err
		}
		rawCustomers = list.Data
	}

	result := LookupResult{
		Mode:          "live",
		AccountName:   "Stripe Live",
		Query:         q,
		Customers:     make([]Customer, 0, len(rawCustomers)),
		Subscriptions: []Subscription{},
		Charges:       []Charge{},
	}

	for _, sc := range rawCustomers {
		result.Customers = append(result.Customers, Customer{
			ID:       sc.ID,
			Name:     sc.Name,
			Email:    sc.Email,
			Currency: sc.Currency,
			Created:  sc.Created,
		})

		subParams := url.Values{"customer": {sc.ID}, "limit": {"5"}}
		var subList struct {
			Data []struct {
				ID               string `json:"id"`
				Customer         string `json:"customer"`
				Status           string `json:"status"`
				CurrentPeriodEnd int64  `json:"current_period_end"`
				Items            struct {
					Data []struct {
						Price struct {
							Nickname   string `json:"nickname"`
							UnitAmount int64  `json:"unit_amount"`
							Currency   string `json:"currency"`
						} `json:"price"`
					} `json:"data"`
				} `json:"items"`
			} `json:"data"`
		}
		if err := c.do(ctx, http.MethodGet, "/v1/subscriptions", subParams, nil, &subList); err != nil {
			return LookupResult{}, err
		}
		for _, sub := range subList.Data {
			planName := "Subscription"
			var amount int64
			currency := sc.Currency
			if len(sub.Items.Data) > 0 {
				price := sub.Items.Data[0].Price
				if price.Nickname != "" {
					planName = price.Nickname
				}
				amount = price.UnitAmount
				if price.Currency != "" {
					currency = price.Currency
				}
			}
			result.Subscriptions = append(result.Subscriptions, Subscription{
				ID:                 sub.ID,
				CustomerID:         sc.ID,
				PlanName:           planName,
				Status:             sub.Status,
				AmountCents:        amount,
				Currency:           currency,
				CurrentPeriodEndAt: formatUnixRFC3339(sub.CurrentPeriodEnd),
			})
		}

		chParams := url.Values{"customer": {sc.ID}, "limit": {"10"}}
		var chList struct {
			Data []struct {
				ID             string `json:"id"`
				Customer       string `json:"customer"`
				Amount         int64  `json:"amount"`
				AmountRefunded int64  `json:"amount_refunded"`
				Currency       string `json:"currency"`
				Status         string `json:"status"`
				Description    string `json:"description"`
				Created        int64  `json:"created"`
			} `json:"data"`
		}
		if err := c.do(ctx, http.MethodGet, "/v1/charges", chParams, nil, &chList); err != nil {
			return LookupResult{}, err
		}
		for _, ch := range chList.Data {
			result.Charges = append(result.Charges, Charge{
				ID:             ch.ID,
				CustomerID:     sc.ID,
				CustomerEmail:  sc.Email,
				AmountCents:    ch.Amount,
				AmountRefunded: ch.AmountRefunded,
				Currency:       ch.Currency,
				Status:         ch.Status,
				Description:    ch.Description,
				CreatedAt:      formatUnixRFC3339(ch.Created),
			})
		}
	}

	return result, nil
}

func (c *LiveClient) CreateRefund(ctx context.Context, chargeID string, amountCents int64, reason, notes string) (RefundResult, error) {
	chargeID = strings.TrimSpace(chargeID)
	if chargeID == "" {
		return RefundResult{}, fmt.Errorf("chargeID is required")
	}
	if amountCents <= 0 {
		return RefundResult{}, fmt.Errorf("amountCents must be positive")
	}

	form := url.Values{
		"charge": {chargeID},
		"amount": {strconv.FormatInt(amountCents, 10)},
	}
	if r := strings.TrimSpace(reason); r != "" {
		form.Set("reason", r)
	}
	if n := strings.TrimSpace(notes); n != "" {
		form.Set("metadata[notes]", n)
	}

	var resp struct {
		ID       string `json:"id"`
		Charge   string `json:"charge"`
		Amount   int64  `json:"amount"`
		Currency string `json:"currency"`
		Reason   string `json:"reason"`
		Status   string `json:"status"`
		Created  int64  `json:"created"`
	}
	if err := c.do(ctx, http.MethodPost, "/v1/refunds", nil, form, &resp); err != nil {
		return RefundResult{}, err
	}
	return RefundResult{
		ID:          resp.ID,
		ChargeID:    resp.Charge,
		AmountCents: resp.Amount,
		Currency:    resp.Currency,
		Reason:      resp.Reason,
		Status:      resp.Status,
		CreatedAt:   formatUnixRFC3339(resp.Created),
	}, nil
}
