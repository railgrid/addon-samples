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

// Package invoicing implements exact integer-cents invoice arithmetic,
// A/R aging classification, state transition guards, PostgreSQL ledger
// persistence, and RFC-4180 CSV export.
package invoicing

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	invv1alpha1 "github.com/railgrid/addon-samples/addons/invoicing/apis/v1alpha1"
)

// AgingBucket classifies an outstanding receivable balance by days past due.
type AgingBucket string

const (
	BucketCurrent AgingBucket = "current"
	Bucket1To30   AgingBucket = "1_30"
	Bucket31To60  AgingBucket = "31_60"
	Bucket61To90  AgingBucket = "61_90"
	Bucket90Plus  AgingBucket = "90_plus"
)

// ValidAgingBuckets defines the display order of A/R aging buckets.
var ValidAgingBuckets = []AgingBucket{
	BucketCurrent,
	Bucket1To30,
	Bucket31To60,
	Bucket61To90,
	Bucket90Plus,
}

// ValidPaymentMethods lists the accepted invoice payment methods.
var ValidPaymentMethods = []string{"ach", "wire", "card", "check", "credit"}

// Domain sentinel errors.
var (
	ErrInvalidState       = errors.New("invalid invoice state for this operation")
	ErrNoLineItems        = errors.New("invoice must have at least one line item before issuing")
	ErrOverpayment        = errors.New("payment amount exceeds balance due")
	ErrInvalidAmount      = errors.New("amount must be greater than zero")
	ErrInvalidQuantity    = errors.New("quantity must be greater than zero")
	ErrInvalidUnitPrice   = errors.New("unit price cents cannot be negative")
	ErrInvalidTaxRate     = errors.New("tax rate basis points must be between 0 and 10000")
	ErrInvalidMethod      = errors.New("payment method must be one of ach, wire, card, check, credit")
	ErrMissingDescription = errors.New("line item description is required")
	ErrMissingReason      = errors.New("void reason is required")
	ErrOverflow           = errors.New("monetary value overflows int64 cents")
	ErrNotFound           = errors.New("ledger row not found")
)

// LineItem represents a single billable row belonging to an Invoice.
type LineItem struct {
	ID             string    `json:"id"`
	InvoiceUID     string    `json:"invoiceUid"`
	InvoiceName    string    `json:"invoiceName"`
	Description    string    `json:"description"`
	Quantity       int       `json:"quantity"`
	UnitPriceCents int64     `json:"unitPriceCents"`
	AmountCents    int64     `json:"amountCents"`
	SortOrder      int       `json:"sortOrder"`
	CreatedAt      time.Time `json:"createdAt"`
}

// Payment represents a recorded settlement against an Invoice.
type Payment struct {
	ID          string    `json:"id"`
	InvoiceUID  string    `json:"invoiceUid"`
	InvoiceName string    `json:"invoiceName"`
	AmountCents int64     `json:"amountCents"`
	Method      string    `json:"method"`
	Reference   string    `json:"reference"`
	Note        string    `json:"note"`
	RecordedBy  string    `json:"recordedBy"`
	PaidAt      time.Time `json:"paidAt"`
}

// Totals holds exact integer-cents invoice calculations.
type Totals struct {
	LineItemCount   int   `json:"lineItemCount"`
	SubtotalCents   int64 `json:"subtotalCents"`
	TaxCents        int64 `json:"taxCents"`
	TotalCents      int64 `json:"totalCents"`
	PaidCents       int64 `json:"paidCents"`
	BalanceDueCents int64 `json:"balanceDueCents"`
}

// LineAmountCents multiplies quantity by unitPriceCents with overflow checks.
func LineAmountCents(quantity int, unitPriceCents int64) (int64, error) {
	if quantity <= 0 {
		return 0, ErrInvalidQuantity
	}
	if unitPriceCents < 0 {
		return 0, ErrInvalidUnitPrice
	}
	q := int64(quantity)
	if unitPriceCents > 0 && q > math.MaxInt64/unitPriceCents {
		return 0, ErrOverflow
	}
	return q * unitPriceCents, nil
}

// TaxCents computes half-up rounded tax in exact integer cents:
//
//	tax = (subtotalCents * taxRateBps + 5000) / 10000
//
// No floating-point arithmetic is used.
func TaxCents(subtotalCents int64, taxRateBps int) int64 {
	if subtotalCents <= 0 || taxRateBps <= 0 {
		return 0
	}
	bps := int64(taxRateBps)
	// Avoid int64 overflow for very large amounts using quotient/remainder split.
	q := subtotalCents / 10000
	r := subtotalCents % 10000
	return q*bps + (r*bps+5000)/10000
}

// ComputeTotals computes exact integer-cents totals from line items, tax rate
// in basis points, and recorded payments. BalanceDueCents is clamped at zero.
func ComputeTotals(lines []LineItem, taxRateBps int, payments []Payment) Totals {
	var subtotal int64
	for _, l := range lines {
		amt := l.AmountCents
		if amt == 0 && l.Quantity > 0 && l.UnitPriceCents > 0 {
			amt = int64(l.Quantity) * l.UnitPriceCents
		}
		subtotal += amt
	}
	tax := TaxCents(subtotal, taxRateBps)
	total := subtotal + tax

	var paid int64
	for _, p := range payments {
		if p.AmountCents > 0 {
			paid += p.AmountCents
		}
	}
	balance := total - paid
	if balance < 0 {
		balance = 0
	}
	return Totals{
		LineItemCount:   len(lines),
		SubtotalCents:   subtotal,
		TaxCents:        tax,
		TotalCents:      total,
		PaidCents:       paid,
		BalanceDueCents: balance,
	}
}

// EffectiveState normalizes an empty state to draft.
func EffectiveState(state invv1alpha1.InvoiceState) invv1alpha1.InvoiceState {
	if state == "" {
		return invv1alpha1.InvoiceStateDraft
	}
	return state
}

// IsOpenState reports whether the invoice carries collectible receivables.
func IsOpenState(state invv1alpha1.InvoiceState) bool {
	s := EffectiveState(state)
	return s == invv1alpha1.InvoiceStateIssued || s == invv1alpha1.InvoiceStatePartiallyPaid
}

// DaysPastDue returns calendar days past dueAt (UTC) for open invoices with a
// positive balance due. Returns 0 when not overdue or when dueAt is empty/invalid.
func DaysPastDue(dueAt string, balanceDueCents int64, state invv1alpha1.InvoiceState, now time.Time) int {
	if !IsOpenState(state) || balanceDueCents <= 0 || strings.TrimSpace(dueAt) == "" {
		return 0
	}
	due, err := time.Parse("2006-01-02", strings.TrimSpace(dueAt))
	if err != nil {
		return 0
	}
	utcNow := now.UTC()
	today := time.Date(utcNow.Year(), utcNow.Month(), utcNow.Day(), 0, 0, 0, 0, time.UTC)
	diff := today.Sub(due)
	if diff <= 0 {
		return 0
	}
	return int(diff / (24 * time.Hour))
}

// IsOverdue reports whether an invoice is strictly past due.
func IsOverdue(dueAt string, balanceDueCents int64, state invv1alpha1.InvoiceState, now time.Time) bool {
	return DaysPastDue(dueAt, balanceDueCents, state, now) > 0
}

// ClassifyAging places an invoice into an A/R aging bucket based on days past due.
func ClassifyAging(dueAt string, balanceDueCents int64, state invv1alpha1.InvoiceState, now time.Time) AgingBucket {
	days := DaysPastDue(dueAt, balanceDueCents, state, now)
	switch {
	case days <= 0:
		return BucketCurrent
	case days <= 30:
		return Bucket1To30
	case days <= 60:
		return Bucket31To60
	case days <= 90:
		return Bucket61To90
	default:
		return Bucket90Plus
	}
}

// ValidateEditLines enforces that line items may only be mutated in draft state.
func ValidateEditLines(state invv1alpha1.InvoiceState) error {
	if EffectiveState(state) != invv1alpha1.InvoiceStateDraft {
		return fmt.Errorf("%w: line items can only be modified while invoice is draft (current: %s)", ErrInvalidState, EffectiveState(state))
	}
	return nil
}

// ValidateIssue enforces that an invoice is draft and has at least one line item.
func ValidateIssue(state invv1alpha1.InvoiceState, lineItemCount int) error {
	if EffectiveState(state) != invv1alpha1.InvoiceStateDraft {
		return fmt.Errorf("%w: only draft invoices can be issued (current: %s)", ErrInvalidState, EffectiveState(state))
	}
	if lineItemCount < 1 {
		return ErrNoLineItems
	}
	return nil
}

// ValidateRecordPayment enforces open state, valid method, positive amount, and
// rejects overpayments beyond balanceDueCents.
func ValidateRecordPayment(state invv1alpha1.InvoiceState, amountCents, balanceDueCents int64, method string) error {
	if !IsOpenState(state) {
		return fmt.Errorf("%w: payments can only be recorded on issued or partially_paid invoices (current: %s)", ErrInvalidState, EffectiveState(state))
	}
	if amountCents <= 0 {
		return ErrInvalidAmount
	}
	if amountCents > balanceDueCents {
		return fmt.Errorf("%w: payment %s exceeds balance due %s", ErrOverpayment, FormatCents(amountCents), FormatCents(balanceDueCents))
	}
	if !slices.Contains(ValidPaymentMethods, method) {
		return fmt.Errorf("%w: got %q", ErrInvalidMethod, method)
	}
	return nil
}

// NextStateAfterPayment determines whether a payment moves the invoice to
// paid or partially_paid.
func NextStateAfterPayment(balanceDueCents, paymentAmountCents int64) invv1alpha1.InvoiceState {
	if paymentAmountCents >= balanceDueCents {
		return invv1alpha1.InvoiceStatePaid
	}
	return invv1alpha1.InvoiceStatePartiallyPaid
}

// ValidateVoid enforces that paid or already-voided invoices cannot be voided,
// and that a non-empty reason is supplied.
func ValidateVoid(state invv1alpha1.InvoiceState, reason string) error {
	s := EffectiveState(state)
	if s == invv1alpha1.InvoiceStateVoided {
		return fmt.Errorf("%w: invoice is already voided", ErrInvalidState)
	}
	if s == invv1alpha1.InvoiceStatePaid {
		return fmt.Errorf("%w: paid invoices cannot be voided", ErrInvalidState)
	}
	if strings.TrimSpace(reason) == "" {
		return ErrMissingReason
	}
	return nil
}

// ValidateLineInput validates fields for creating a line item.
func ValidateLineInput(description string, quantity int, unitPriceCents int64) (int64, error) {
	if strings.TrimSpace(description) == "" {
		return 0, ErrMissingDescription
	}
	return LineAmountCents(quantity, unitPriceCents)
}

// ValidateTaxRateBps verifies basis points are in [0, 10000].
func ValidateTaxRateBps(bps int) error {
	if bps < 0 || bps > 10000 {
		return ErrInvalidTaxRate
	}
	return nil
}

// ValidateDate validates an optional YYYY-MM-DD date string.
func ValidateDate(date string) error {
	if strings.TrimSpace(date) == "" {
		return nil
	}
	if _, err := time.Parse("2006-01-02", strings.TrimSpace(date)); err != nil {
		return fmt.Errorf("date %q must use YYYY-MM-DD format", date)
	}
	return nil
}

// DefaultDueDate computes issuedAt + paymentTermsDays as YYYY-MM-DD (UTC).
func DefaultDueDate(issuedAt string, paymentTermsDays int) string {
	base, err := time.Parse("2006-01-02", strings.TrimSpace(issuedAt))
	if err != nil {
		utc := time.Now().UTC()
		base = time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	}
	if paymentTermsDays < 0 {
		paymentTermsDays = 0
	}
	return base.AddDate(0, 0, paymentTermsDays).Format("2006-01-02")
}

// FormatCents formats integer cents as a decimal string (e.g. 12345 -> "123.45")
// using pure integer arithmetic.
func FormatCents(cents int64) string {
	neg := cents < 0
	if neg {
		// Handle math.MinInt64 safely without overflow.
		if cents == math.MinInt64 {
			return "-92233720368547758.08"
		}
		cents = -cents
	}
	whole := cents / 100
	frac := cents % 100
	if neg {
		return fmt.Sprintf("-%d.%02d", whole, frac)
	}
	return fmt.Sprintf("%d.%02d", whole, frac)
}
