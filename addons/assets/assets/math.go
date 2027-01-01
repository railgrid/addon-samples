/*
Copyright 2026 The Railgrid Contrib Authors.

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

// Package assets holds exact integer domain math (depreciation, seat
// utilization, warranty status, CSV export, state transitions) for addon-assets.
package assets

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	assetsv1alpha1 "github.com/railgrid/addon-samples/addons/assets/apis/v1alpha1"
)

const (
	// WarrantySoonDays is the threshold window for "expiring soon" alerts.
	WarrantySoonDays = 30
	// UnderutilizedThresholdBps marks SaaS pools using less than 50% of seats.
	UnderutilizedThresholdBps = 5000
	// NearFullThresholdBps marks SaaS pools using at least 85% of seats.
	NearFullThresholdBps = 8500
)

// ParseFlexDate parses YYYY-MM-DD, RFC3339, or RFC3339Nano timestamps in UTC.
func ParseFlexDate(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// ElapsedWholeMonths returns whole calendar months between start and now,
// never negative.
func ElapsedWholeMonths(start, now time.Time) int64 {
	s := start.UTC()
	n := now.UTC()
	if !n.After(s) {
		return 0
	}
	months := int64(n.Year()-s.Year())*12 + int64(n.Month()-s.Month())
	if n.Day() < s.Day() {
		months--
	}
	if months < 0 {
		return 0
	}
	return months
}

// BookValueCents computes straight-line depreciated book value in exact integer
// cents using big.Int to avoid int64 overflow even for very large values.
// If depreciationMonths <= 0 or purchaseDate is unset/invalid, returns
// purchasePriceCents unchanged (clamped >= 0).
func BookValueCents(purchasePriceCents int64, purchaseDate string, depreciationMonths int32, now time.Time) int64 {
	if purchasePriceCents <= 0 {
		return 0
	}
	if depreciationMonths <= 0 {
		return purchasePriceCents
	}
	purchased, ok := ParseFlexDate(purchaseDate)
	if !ok {
		return purchasePriceCents
	}
	elapsed := ElapsedWholeMonths(purchased, now)
	useful := int64(depreciationMonths)
	if elapsed >= useful {
		return 0
	}
	if elapsed <= 0 {
		return purchasePriceCents
	}
	remaining := useful - elapsed
	num := new(big.Int).Mul(big.NewInt(purchasePriceCents), big.NewInt(remaining))
	quo := new(big.Int).Quo(num, big.NewInt(useful))
	return quo.Int64()
}

// MonthlyDepreciationCents returns the rounded-down monthly straight-line
// depreciation amount in exact integer cents.
func MonthlyDepreciationCents(purchasePriceCents int64, depreciationMonths int32) int64 {
	if purchasePriceCents <= 0 || depreciationMonths <= 0 {
		return 0
	}
	return purchasePriceCents / int64(depreciationMonths)
}

// AnnualRunRateCents multiplies monthly recurring cost by 12 using saturated
// integer arithmetic (no floats).
func AnnualRunRateCents(monthlyCostCents int64) int64 {
	if monthlyCostCents <= 0 {
		return 0
	}
	res := new(big.Int).Mul(big.NewInt(monthlyCostCents), big.NewInt(12))
	if !res.IsInt64() {
		return (1<<63 - 1)
	}
	return res.Int64()
}

// SeatUtilizationBps computes seatsUsed * 10000 / totalSeats as exact integer
// basis points (0..10000+). Returns 0 if totalSeats <= 0 or seatsUsed <= 0.
func SeatUtilizationBps(seatsUsed, totalSeats int32) int64 {
	if totalSeats <= 0 || seatsUsed <= 0 {
		return 0
	}
	num := new(big.Int).Mul(big.NewInt(int64(seatsUsed)), big.NewInt(10000))
	quo := new(big.Int).Quo(num, big.NewInt(int64(totalSeats)))
	return quo.Int64()
}

// CostPerSeatCents returns floor(monthlyCostCents / seats) for seats > 0.
func CostPerSeatCents(monthlyCostCents int64, seats int32) int64 {
	if monthlyCostCents <= 0 || seats <= 0 {
		return 0
	}
	return monthlyCostCents / int64(seats)
}

// WarrantyStatus classifies a warranty/renewal date relative to now (UTC day
// granularity). Returns (expiringSoon, expired, daysRemaining).
// When the date is empty or invalid, returns (false, false, 0, false).
func WarrantyStatus(warrantyExpiresAt string, now time.Time) (expiringSoon bool, expired bool, daysRemaining int, hasDate bool) {
	exp, ok := ParseFlexDate(warrantyExpiresAt)
	if !ok {
		return false, false, 0, false
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	expDay := time.Date(exp.Year(), exp.Month(), exp.Day(), 0, 0, 0, 0, time.UTC)
	days := int(expDay.Sub(today) / (24 * time.Hour))
	if days < 0 {
		return false, true, days, true
	}
	if days <= WarrantySoonDays {
		return true, false, days, true
	}
	return false, false, days, true
}

// LicenseAlert returns the seat utilization alert classification for a SaaS pool.
func LicenseAlert(seatsUsed, totalSeats int32) string {
	if totalSeats <= 0 {
		totalSeats = 1
	}
	if seatsUsed > totalSeats {
		return "oversubscribed"
	}
	if seatsUsed == totalSeats {
		return "full"
	}
	bps := SeatUtilizationBps(seatsUsed, totalSeats)
	if bps >= NearFullThresholdBps {
		return "near_full"
	}
	if bps < UnderutilizedThresholdBps {
		return "underutilized"
	}
	return "healthy"
}

// ValidAssetState reports whether state is a supported lifecycle state.
func ValidAssetState(state string) bool {
	switch state {
	case assetsv1alpha1.AssetStateInStock,
		assetsv1alpha1.AssetStateAssigned,
		assetsv1alpha1.AssetStateMaintenance,
		assetsv1alpha1.AssetStateRetired:
		return true
	default:
		return false
	}
}

// ValidAssetType reports whether assetType is a supported asset kind.
func ValidAssetType(assetType string) bool {
	switch assetType {
	case assetsv1alpha1.AssetKindHardware,
		assetsv1alpha1.AssetKindSaaSLicense,
		assetsv1alpha1.AssetKindCloudDevice,
		assetsv1alpha1.AssetKindPeripheral:
		return true
	default:
		return false
	}
}

// ValidMaintenanceKind reports whether kind is a supported maintenance event kind.
func ValidMaintenanceKind(kind string) bool {
	switch kind {
	case "repair", "inspection", "firmware", "renewal", "incident":
		return true
	default:
		return false
	}
}

// CanTransitionState guards invalid lifecycle state changes.
// Retiring an asset while active seats are still checked out is rejected unless force is true.
func CanTransitionState(from, to string, activeSeats int32, force bool) error {
	if !ValidAssetState(to) {
		return fmt.Errorf("invalid target state %q (must be in_stock, assigned, maintenance, or retired)", to)
	}
	if from == "" {
		from = assetsv1alpha1.AssetStateInStock
	}
	if to == assetsv1alpha1.AssetStateRetired && activeSeats > 0 && !force {
		return fmt.Errorf("cannot retire asset while %d active seat(s) are checked out; check them in first or set force=true", activeSeats)
	}
	if to == assetsv1alpha1.AssetStateInStock && activeSeats > 0 && !force {
		return fmt.Errorf("cannot mark asset in_stock while %d active seat(s) are checked out; check them in first", activeSeats)
	}
	if to == assetsv1alpha1.AssetStateAssigned && activeSeats == 0 && !force {
		return errors.New("use the checkout verb to assign an asset with an assignee")
	}
	return nil
}

// FormatCentsUSD formats integer cents as a plain decimal string (e.g. "1234.56")
// without floats, safe for RFC-4180 CSV exports.
func FormatCentsUSD(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	dollars := cents / 100
	rem := cents % 100
	out := fmt.Sprintf("%d.%02d", dollars, rem)
	if neg {
		return "-" + out
	}
	return out
}

// SanitizeCSVCell guards against spreadsheet formula injection (CWE-1236)
// by prefixing dangerous leading characters with a single quote.
func SanitizeCSVCell(s string) string {
	if s == "" {
		return ""
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " ")
	if trimmed != "" {
		switch trimmed[0] {
		case '=', '+', '-', '@', '\t', '\r':
			return "'" + s
		}
	}
	return s
}

// ExportRow is one row in the RFC-4180 asset inventory CSV export.
type ExportRow struct {
	Name               string
	AssetTag           string
	DisplayName        string
	CategoryRef        string
	AssetType          string
	State              string
	Vendor             string
	SerialNumber       string
	Location           string
	AssignedTo         string
	TotalSeats         int32
	SeatsUsed          int32
	UtilizationBps     int64
	PurchaseDate       string
	WarrantyExpiresAt  string
	WarrantyStatus     string
	PurchasePriceCents int64
	BookValueCents     int64
	MonthlyCostCents   int64
	AnnualRunRateCents int64
	MaintenanceCount   int32
}

// ExportCSV renders inventory rows as RFC-4180 CSV with formula-injection protection.
func ExportCSV(rows []ExportRow) (string, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{
		"name", "asset_tag", "display_name", "category", "type", "state",
		"vendor", "serial_number", "location", "assigned_to",
		"seats_used", "total_seats", "utilization_pct",
		"purchase_date", "warranty_expires_at", "warranty_status",
		"purchase_price_usd", "book_value_usd", "monthly_cost_usd", "annual_run_rate_usd",
		"maintenance_events",
	}
	if err := w.Write(header); err != nil {
		return "", err
	}
	for _, r := range rows {
		pct := fmt.Sprintf("%d.%02d%%", r.UtilizationBps/100, r.UtilizationBps%100)
		rec := []string{
			SanitizeCSVCell(r.Name),
			SanitizeCSVCell(r.AssetTag),
			SanitizeCSVCell(r.DisplayName),
			SanitizeCSVCell(r.CategoryRef),
			SanitizeCSVCell(r.AssetType),
			SanitizeCSVCell(r.State),
			SanitizeCSVCell(r.Vendor),
			SanitizeCSVCell(r.SerialNumber),
			SanitizeCSVCell(r.Location),
			SanitizeCSVCell(r.AssignedTo),
			strconv.FormatInt(int64(r.SeatsUsed), 10),
			strconv.FormatInt(int64(r.TotalSeats), 10),
			pct,
			SanitizeCSVCell(r.PurchaseDate),
			SanitizeCSVCell(r.WarrantyExpiresAt),
			SanitizeCSVCell(r.WarrantyStatus),
			FormatCentsUSD(r.PurchasePriceCents),
			FormatCentsUSD(r.BookValueCents),
			FormatCentsUSD(r.MonthlyCostCents),
			FormatCentsUSD(r.AnnualRunRateCents),
			strconv.FormatInt(int64(r.MaintenanceCount), 10),
		}
		if err := w.Write(rec); err != nil {
			return "", err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", err
	}
	return buf.String(), nil
}
