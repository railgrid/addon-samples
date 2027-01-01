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

// Package assessments contains deterministic vendor risk scoring, compliance
// basis-point math, exact integer spend rollups, expiry detection, CSV export
// with formula neutralization, and all Postgres queries for vendor_assessments.
package assessments

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	vendorsv1alpha1 "github.com/railgrid/addon-samples/addons/vendors/apis/v1alpha1"
)

// ExpiringSoonDays is the threshold window (inclusive) for upcoming SOC2, DPA,
// and contract renewal alerts.
const ExpiringSoonDays = 45

// ControlTemplate defines one default security control checklist item seeded
// for every SecurityReview.
type ControlTemplate struct {
	Code     string
	Domain   string
	Question string
	Severity string
}

// DefaultControls returns the 8 core SOC2/DPA/SSO/DR controls seeded when a
// SecurityReview is created.
func DefaultControls() []ControlTemplate {
	return []ControlTemplate{
		{
			Code:     "ACC-01",
			Domain:   "access",
			Question: "Does the vendor enforce SAML 2.0 or OIDC SSO with MFA for all workspace users?",
			Severity: "high",
		},
		{
			Code:     "ACC-02",
			Domain:   "access",
			Question: "Are role-based access controls (RBAC) and automated SCIM deprovisioning supported?",
			Severity: "medium",
		},
		{
			Code:     "ENC-01",
			Domain:   "encryption",
			Question: "Is customer data encrypted in transit (TLS 1.2+) and at rest (AES-256 or stronger)?",
			Severity: "critical",
		},
		{
			Code:     "CMP-01",
			Domain:   "compliance",
			Question: "Does the vendor maintain a current SOC 2 Type II or ISO 27001 attestation report?",
			Severity: "high",
		},
		{
			Code:     "PRV-01",
			Domain:   "privacy",
			Question: "Is a signed Data Processing Agreement (DPA) in place with an updated subprocessor list?",
			Severity: "high",
		},
		{
			Code:     "AVL-01",
			Domain:   "availability",
			Question: "Are automated backups, disaster recovery RPO/RTO targets, and annual DR tests documented?",
			Severity: "medium",
		},
		{
			Code:     "INC-01",
			Domain:   "incident_response",
			Question: "Does the vendor commit to security breach notification within 72 hours or less?",
			Severity: "critical",
		},
		{
			Code:     "INC-02",
			Domain:   "incident_response",
			Question: "Are independent penetration tests conducted at least annually with remediation SLAs?",
			Severity: "medium",
		},
	}
}

// RiskFactor explains one additive contribution to a vendor's 0..100 risk score.
type RiskFactor struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Points   int32  `json:"points"`
	Severity string `json:"severity"`
	Detail   string `json:"detail"`
}

// RiskBreakdown is the deterministic integer score and its contributing factors.
type RiskBreakdown struct {
	Total   int32        `json:"total"`
	Raw     int32        `json:"raw"`
	Tier    string       `json:"tier"`
	Factors []RiskFactor `json:"factors"`
}

// ExpiryStatus summarizes SOC2, DPA, and renewal date health relative to a date.
type ExpiryStatus struct {
	SOC2Missing      bool `json:"soc2Missing"`
	SOC2Expired      bool `json:"soc2Expired"`
	SOC2ExpiringSoon bool `json:"soc2ExpiringSoon"`
	SOC2DaysLeft     int  `json:"soc2DaysLeft"`
	HasSOC2Date      bool `json:"hasSoc2Date"`

	DPAMissing      bool `json:"dpaMissing"`
	DPAExpired      bool `json:"dpaExpired"`
	DPAExpiringSoon bool `json:"dpaExpiringSoon"`
	DPADaysLeft     int  `json:"dpaDaysLeft"`
	HasDPADate      bool `json:"hasDpaDate"`

	RenewalExpired bool `json:"renewalExpired"`
	RenewalSoon    bool `json:"renewalSoon"`
	RenewalDays    int  `json:"renewalDays"`
	HasRenewalDate bool `json:"hasRenewalDate"`
}

// WatchlistItem represents one upcoming or expired compliance/contract milestone.
type WatchlistItem struct {
	VendorName  string `json:"vendorName"`
	DisplayName string `json:"displayName"`
	Kind        string `json:"kind"` // soc2 | dpa | renewal
	Date        string `json:"date"`
	DaysLeft    int    `json:"daysLeft"`
	Expired     bool   `json:"expired"`
	RiskTier    string `json:"riskTier"`
	AutoRenew   bool   `json:"autoRenew,omitempty"`
}

// DaysUntil computes whole UTC calendar days from now to dateStr.
// Accepts YYYY-MM-DD or RFC 3339 timestamps (date portion is used).
func DaysUntil(dateStr string, now time.Time) (int, bool) {
	s := strings.TrimSpace(dateStr)
	if s == "" {
		return 0, false
	}
	var target time.Time
	var err error
	if len(s) >= 10 {
		target, err = time.Parse("2006-01-02", s[:10])
		if err != nil {
			target, err = time.Parse(time.RFC3339, s)
		}
	} else {
		target, err = time.Parse("2006-01-02", s)
	}
	if err != nil {
		return 0, false
	}
	nowUTC := now.UTC()
	today := time.Date(nowUTC.Year(), nowUTC.Month(), nowUTC.Day(), 0, 0, 0, 0, time.UTC)
	targetDay := time.Date(target.UTC().Year(), target.UTC().Month(), target.UTC().Day(), 0, 0, 0, 0, time.UTC)
	return int(targetDay.Sub(today) / (24 * time.Hour)), true
}

// ComputeExpiryStatus evaluates SOC2, DPA, and contract renewal dates using
// ExpiringSoonDays (45 days).
func ComputeExpiryStatus(spec *vendorsv1alpha1.VendorSpec, now time.Time) ExpiryStatus {
	var out ExpiryStatus
	if spec == nil {
		out.SOC2Missing = true
		out.DPAMissing = true
		return out
	}

	if d, ok := DaysUntil(spec.SOC2ExpiresAt, now); ok {
		out.HasSOC2Date = true
		out.SOC2DaysLeft = d
		out.SOC2Expired = d < 0
		out.SOC2ExpiringSoon = d >= 0 && d <= ExpiringSoonDays
	} else {
		out.SOC2Missing = true
	}

	if !spec.DPASigned {
		out.DPAMissing = true
	}
	if d, ok := DaysUntil(spec.DPAExpiresAt, now); ok {
		out.HasDPADate = true
		out.DPADaysLeft = d
		out.DPAExpired = d < 0
		out.DPAExpiringSoon = d >= 0 && d <= ExpiringSoonDays
	}

	if d, ok := DaysUntil(spec.RenewalDate, now); ok {
		out.HasRenewalDate = true
		out.RenewalDays = d
		out.RenewalExpired = d < 0
		out.RenewalSoon = d >= 0 && d <= ExpiringSoonDays
	}

	return out
}

// ComputeRiskScore computes a deterministic 0..100 integer risk score from
// vendor classification, subprocessor status, SOC2/DPA/SSO posture, and open
// failed findings.
func ComputeRiskScore(vendor *vendorsv1alpha1.Vendor, assessments []Assessment, now time.Time) RiskBreakdown {
	var spec *vendorsv1alpha1.VendorSpec
	if vendor != nil {
		spec = &vendor.Spec
	}
	expiry := ComputeExpiryStatus(spec, now)
	factors := []RiskFactor{}
	var total int32

	add := func(key, label string, pts int32, sev, detail string) {
		if pts <= 0 {
			return
		}
		total += pts
		factors = append(factors, RiskFactor{
			Key:      key,
			Label:    label,
			Points:   pts,
			Severity: sev,
			Detail:   detail,
		})
	}

	if spec != nil {
		switch spec.DataClassification {
		case "restricted":
			add("data_classification", "Restricted data classification", 25, "critical", "Processes restricted/regulated customer or secret data.")
		case "confidential":
			add("data_classification", "Confidential data classification", 15, "high", "Processes confidential business or PII data.")
		case "internal":
			add("data_classification", "Internal data classification", 5, "low", "Processes internal operational data.")
		}

		if spec.Subprocessor {
			add("subprocessor", "Customer data subprocessor", 10, "high", "Acts as a subprocessor under customer privacy obligations.")
		}

		if expiry.SOC2Missing {
			add("soc2", "Missing SOC 2 report", 15, "high", "No SOC 2 expiration date recorded on vendor profile.")
		} else if expiry.SOC2Expired {
			add("soc2", "Expired SOC 2 report", 20, "critical", fmt.Sprintf("SOC 2 report expired %d days ago (%s).", -expiry.SOC2DaysLeft, spec.SOC2ExpiresAt))
		} else if expiry.SOC2ExpiringSoon {
			add("soc2", "SOC 2 expiring soon", 8, "medium", fmt.Sprintf("SOC 2 report expires in %d days (%s).", expiry.SOC2DaysLeft, spec.SOC2ExpiresAt))
		}

		if !spec.DPASigned {
			if spec.Subprocessor || spec.DataClassification == "restricted" || spec.DataClassification == "confidential" {
				add("dpa", "Missing signed DPA", 12, "high", "No executed DPA recorded for a sensitive or subprocessor vendor.")
			} else {
				add("dpa", "Missing signed DPA", 6, "low", "No executed DPA recorded.")
			}
		} else if expiry.DPAExpired {
			add("dpa", "Expired DPA", 15, "high", fmt.Sprintf("Signed DPA expired %d days ago (%s).", -expiry.DPADaysLeft, spec.DPAExpiresAt))
		} else if expiry.DPAExpiringSoon {
			add("dpa", "DPA expiring soon", 5, "medium", fmt.Sprintf("Signed DPA expires in %d days (%s).", expiry.DPADaysLeft, spec.DPAExpiresAt))
		}

		if !spec.SSOEnabled {
			add("sso", "SSO not enforced", 8, "medium", "SAML/OIDC single sign-on is not enabled for this vendor.")
		}
	}

	var openCrit, openHigh, openMed, openLow int32
	for _, a := range assessments {
		if a.Result == "fail" && a.RemediationStatus == "open" {
			switch a.Severity {
			case "critical":
				openCrit++
			case "high":
				openHigh++
			case "medium":
				openMed++
			default:
				openLow++
			}
		}
	}
	if openCrit > 0 {
		add("findings_critical", "Open critical findings", openCrit*15, "critical", fmt.Sprintf("%d unresolved critical security finding(s).", openCrit))
	}
	if openHigh > 0 {
		add("findings_high", "Open high findings", openHigh*8, "high", fmt.Sprintf("%d unresolved high severity finding(s).", openHigh))
	}
	if openMed > 0 {
		add("findings_medium", "Open medium findings", openMed*3, "medium", fmt.Sprintf("%d unresolved medium severity finding(s).", openMed))
	}
	if openLow > 0 {
		add("findings_low", "Open low findings", openLow, "low", fmt.Sprintf("%d unresolved low severity finding(s).", openLow))
	}

	raw := total
	if total > 100 {
		total = 100
	}
	tier := "low"
	switch {
	case total >= 70:
		tier = "critical"
	case total >= 45:
		tier = "high"
	case total >= 20:
		tier = "medium"
	}

	return RiskBreakdown{
		Total:   total,
		Raw:     raw,
		Tier:    tier,
		Factors: factors,
	}
}

// ComputeComplianceBps computes exact integer basis points:
// passed * 10000 / (passed + failed). Returns 0 when nothing is scored.
func ComputeComplianceBps(passed, failed int) int64 {
	scored := passed + failed
	if scored <= 0 {
		return 0
	}
	return int64(passed) * 10000 / int64(scored)
}

// SpendBucket represents exact integer spend rolled up under one dimension key.
type SpendBucket struct {
	Key                string `json:"key"`
	VendorCount        int    `json:"vendorCount"`
	AnnualSpendCents   int64  `json:"annualSpendCents"`
	MonthlySpendCents  int64  `json:"monthlySpendCents"`
	ShareBps           int64  `json:"shareBps"`
}

// SpendSummary aggregates annual and monthly spend across vendors using exact
// int64 cents.
type SpendSummary struct {
	TotalVendors            int           `json:"totalVendors"`
	TotalAnnualSpendCents   int64         `json:"totalAnnualSpendCents"`
	TotalMonthlySpendCents  int64         `json:"totalMonthlySpendCents"`
	ByCategory              []SpendBucket `json:"byCategory"`
	ByDepartment            []SpendBucket `json:"byDepartment"`
	ByRiskTier              []SpendBucket `json:"byRiskTier"`
}

// ComputeSpendRollups rolls up vendor annual and monthly spend by category,
// department, and risk tier in exact int64 cents.
func ComputeSpendRollups(vendors []vendorsv1alpha1.Vendor) SpendSummary {
	var totalAnnual int64
	catMap := map[string]*SpendBucket{}
	deptMap := map[string]*SpendBucket{}
	tierMap := map[string]*SpendBucket{}

	accum := func(m map[string]*SpendBucket, key string, cents int64) {
		if key == "" {
			key = "unspecified"
		}
		b := m[key]
		if b == nil {
			b = &SpendBucket{Key: key}
			m[key] = b
		}
		b.VendorCount++
		b.AnnualSpendCents += cents
		b.MonthlySpendCents = b.AnnualSpendCents / 12
	}

	for _, v := range vendors {
		if v.Spec.Status == "deprecated" {
			continue
		}
		cents := v.Spec.AnnualSpendCents
		if cents < 0 {
			cents = 0
		}
		totalAnnual += cents
		accum(catMap, v.Spec.Category, cents)
		accum(deptMap, v.Spec.Department, cents)
		accum(tierMap, v.Spec.RiskTier, cents)
	}

	finalize := func(m map[string]*SpendBucket) []SpendBucket {
		out := make([]SpendBucket, 0, len(m))
		for _, b := range m {
			if totalAnnual > 0 {
				b.ShareBps = b.AnnualSpendCents * 10000 / totalAnnual
			}
			out = append(out, *b)
		}
		sort.Slice(out, func(i, j int) bool {
			if out[i].AnnualSpendCents != out[j].AnnualSpendCents {
				return out[i].AnnualSpendCents > out[j].AnnualSpendCents
			}
			return out[i].Key < out[j].Key
		})
		return out
	}

	return SpendSummary{
		TotalVendors:           len(vendors),
		TotalAnnualSpendCents:  totalAnnual,
		TotalMonthlySpendCents: totalAnnual / 12,
		ByCategory:             finalize(catMap),
		ByDepartment:           finalize(deptMap),
		ByRiskTier:             finalize(tierMap),
	}
}

// BuildWatchlist returns expired and soon-expiring (<= withinDays) SOC2, DPA,
// and contract renewal alerts, sorted most urgent first.
func BuildWatchlist(vendors []vendorsv1alpha1.Vendor, now time.Time, withinDays int) []WatchlistItem {
	if withinDays <= 0 {
		withinDays = ExpiringSoonDays
	}
	items := []WatchlistItem{}
	check := func(v *vendorsv1alpha1.Vendor, kind, dateStr string, autoRenew bool) {
		days, ok := DaysUntil(dateStr, now)
		if !ok || days > withinDays {
			return
		}
		items = append(items, WatchlistItem{
			VendorName:  v.Name,
			DisplayName: v.Spec.DisplayName,
			Kind:        kind,
			Date:        dateStr,
			DaysLeft:    days,
			Expired:     days < 0,
			RiskTier:    v.Spec.RiskTier,
			AutoRenew:   autoRenew,
		})
	}
	for i := range vendors {
		v := &vendors[i]
		if v.Spec.Status == "deprecated" {
			continue
		}
		check(v, "soc2", v.Spec.SOC2ExpiresAt, false)
		if v.Spec.DPASigned {
			check(v, "dpa", v.Spec.DPAExpiresAt, false)
		}
		check(v, "renewal", v.Spec.RenewalDate, v.Spec.AutoRenew)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].DaysLeft != items[j].DaysLeft {
			return items[i].DaysLeft < items[j].DaysLeft
		}
		if items[i].VendorName != items[j].VendorName {
			return items[i].VendorName < items[j].VendorName
		}
		return items[i].Kind < items[j].Kind
	})
	return items
}

// CompliancePosture summarizes SOC 2, DPA, SSO, and subprocessor coverage
// across active (non-deprecated) vendors.
type CompliancePosture struct {
	TotalActive      int `json:"totalActive"`
	SOC2Valid        int `json:"soc2Valid"`
	SOC2ExpiringSoon int `json:"soc2ExpiringSoon"`
	SOC2Expired      int `json:"soc2Expired"`
	SOC2Missing      int `json:"soc2Missing"`
	DPASigned        int `json:"dpaSigned"`
	DPAExpiringSoon  int `json:"dpaExpiringSoon"`
	DPAExpired       int `json:"dpaExpired"`
	DPAMissing       int `json:"dpaMissing"`
	SSOEnabled       int `json:"ssoEnabled"`
	SSOMissing       int `json:"ssoMissing"`
	Subprocessors    int `json:"subprocessors"`
}

// ComputeCompliancePosture aggregates SOC 2, DPA, SSO, and subprocessor
// posture for all active (non-deprecated) vendors.
func ComputeCompliancePosture(vendors []vendorsv1alpha1.Vendor, now time.Time) CompliancePosture {
	var p CompliancePosture
	for i := range vendors {
		v := &vendors[i]
		if v.Spec.Status == "deprecated" {
			continue
		}
		p.TotalActive++
		exp := ComputeExpiryStatus(&v.Spec, now)
		switch {
		case exp.SOC2Expired:
			p.SOC2Expired++
		case exp.SOC2ExpiringSoon:
			p.SOC2ExpiringSoon++
		case exp.SOC2Missing:
			p.SOC2Missing++
		default:
			p.SOC2Valid++
		}
		if !v.Spec.DPASigned {
			p.DPAMissing++
		} else {
			p.DPASigned++
			if exp.DPAExpired {
				p.DPAExpired++
			} else if exp.DPAExpiringSoon {
				p.DPAExpiringSoon++
			}
		}
		if v.Spec.SSOEnabled {
			p.SSOEnabled++
		} else {
			p.SSOMissing++
		}
		if v.Spec.Subprocessor {
			p.Subprocessors++
		}
	}
	return p
}

// SanitizeCSVCell neutralizes spreadsheet formula injection (CWE-1236) by
// prefixing cells starting with =, +, -, @, \t, \r, \n, or leading whitespace
// before a formula trigger character with a single quote.
func SanitizeCSVCell(s string) string {
	if s == "" {
		return s
	}
	switch s[0] {
	case '=', '+', '-', '@', '\t', '\r', '\n':
		return "'" + s
	}
	trimmed := strings.TrimLeftFunc(s, unicode.IsSpace)
	if trimmed != s {
		if trimmed != "" {
			switch trimmed[0] {
			case '=', '+', '-', '@':
				return "'" + s
			}
		}
		return "'" + s
	}
	return s
}

// FormatVendorsCSV produces an RFC-4180 CSV export of vendors with CWE-1236
// formula neutralization applied to all free-text fields.
func FormatVendorsCSV(vendors []vendorsv1alpha1.Vendor, scores map[string]RiskBreakdown) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	header := []string{
		"name", "display_name", "domain", "category", "department", "owner_email",
		"status", "risk_tier", "risk_score", "data_classification",
		"annual_spend_cents", "annual_spend_usd", "renewal_date", "auto_renew",
		"soc2_expires_at", "dpa_signed", "dpa_expires_at", "sso_enabled", "subprocessor",
		"open_findings_count", "review_count",
	}
	if err := w.Write(header); err != nil {
		return nil, err
	}
	sorted := make([]vendorsv1alpha1.Vendor, len(vendors))
	copy(sorted, vendors)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	for _, v := range sorted {
		score := v.Status.RiskScore
		if rb, ok := scores[v.Name]; ok {
			score = rb.Total
		}
		row := []string{
			SanitizeCSVCell(v.Name),
			SanitizeCSVCell(v.Spec.DisplayName),
			SanitizeCSVCell(v.Spec.Domain),
			SanitizeCSVCell(v.Spec.Category),
			SanitizeCSVCell(v.Spec.Department),
			SanitizeCSVCell(v.Spec.OwnerEmail),
			SanitizeCSVCell(v.Spec.Status),
			SanitizeCSVCell(v.Spec.RiskTier),
			strconv.Itoa(int(score)),
			SanitizeCSVCell(v.Spec.DataClassification),
			strconv.FormatInt(v.Spec.AnnualSpendCents, 10),
			formatCentsPlain(v.Spec.AnnualSpendCents),
			SanitizeCSVCell(v.Spec.RenewalDate),
			strconv.FormatBool(v.Spec.AutoRenew),
			SanitizeCSVCell(v.Spec.SOC2ExpiresAt),
			strconv.FormatBool(v.Spec.DPASigned),
			SanitizeCSVCell(v.Spec.DPAExpiresAt),
			strconv.FormatBool(v.Spec.SSOEnabled),
			strconv.FormatBool(v.Spec.Subprocessor),
			strconv.Itoa(int(v.Status.OpenFindingsCount)),
			strconv.Itoa(int(v.Status.ReviewCount)),
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// formatCentsPlain formats integer USD cents as a plain decimal string (e.g.
// 125005 -> "1250.05") without using floating point math.
func formatCentsPlain(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	dollars := cents / 100
	rem := cents % 100
	if neg {
		return fmt.Sprintf("-%d.%02d", dollars, rem)
	}
	return fmt.Sprintf("%d.%02d", dollars, rem)
}
