/*
Copyright 2026 The Railgrid Contributors.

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

package contracts

import (
	"fmt"
	"strings"
	"time"

	contractsv1alpha1 "github.com/railgrid/addon-samples/addons/contracts/apis/v1alpha1"
)

// FormatCents formats an integer minor-unit amount (e.g. 1250000 cents) as a
// human-readable currency string (e.g. "$12,500.00").
func FormatCents(cents int64, currency string) string {
	cur := strings.ToUpper(strings.TrimSpace(currency))
	if cur == "" {
		cur = "USD"
	}
	neg := cents < 0
	if neg {
		cents = -cents
	}
	whole := cents / 100
	frac := cents % 100
	wholeStr := insertCommas(fmt.Sprintf("%d", whole))
	prefix := cur + " "
	switch cur {
	case "USD":
		prefix = "$"
	case "EUR":
		prefix = "€"
	case "GBP":
		prefix = "£"
	}
	sign := ""
	if neg {
		sign = "-"
	}
	return fmt.Sprintf("%s%s%s.%02d", sign, prefix, wholeStr, frac)
}

func insertCommas(digits string) string {
	if len(digits) <= 3 {
		return digits
	}
	var b strings.Builder
	rem := len(digits) % 3
	if rem > 0 {
		b.WriteString(digits[:rem])
		if len(digits) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(digits); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

// ParseDate parses either an RFC 3339 timestamp or a YYYY-MM-DD calendar date.
func ParseDate(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), true
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC(), true
	}
	return time.Time{}, false
}

// DaysUntilExpiry calculates integer calendar days until expiresAt relative to now.
func DaysUntilExpiry(expiresAt string, now time.Time) (int, bool) {
	exp, ok := ParseDate(expiresAt)
	if !ok {
		return 0, false
	}
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	target := time.Date(exp.Year(), exp.Month(), exp.Day(), 0, 0, 0, 0, time.UTC)
	return int(target.Sub(today).Hours() / 24), true
}

// RenewalRisk returns the renewal risk classification (none|upcoming|urgent|expired),
// integer days until expiry, and whether expiresAt was present and valid.
func RenewalRisk(state, expiresAt string, now time.Time) (string, int, bool) {
	days, hasExpiry := DaysUntilExpiry(expiresAt, now)
	if state == contractsv1alpha1.StateVoided || state == contractsv1alpha1.StateDraft {
		return contractsv1alpha1.RenewalRiskNone, days, hasExpiry
	}
	if state == contractsv1alpha1.StateExpired {
		return contractsv1alpha1.RenewalRiskExpired, days, hasExpiry
	}
	if !hasExpiry {
		return contractsv1alpha1.RenewalRiskNone, 0, false
	}
	switch {
	case days < 0:
		return contractsv1alpha1.RenewalRiskExpired, days, true
	case days <= 30:
		return contractsv1alpha1.RenewalRiskUrgent, days, true
	case days <= 90:
		return contractsv1alpha1.RenewalRiskUpcoming, days, true
	default:
		return contractsv1alpha1.RenewalRiskNone, days, true
	}
}

// EffectiveState normalizes an empty state to draft.
func EffectiveState(state string) string {
	s := strings.TrimSpace(state)
	if s == "" {
		return contractsv1alpha1.StateDraft
	}
	return s
}

// CanSend reports whether an agreement may transition to sent.
func CanSend(state string) bool {
	return EffectiveState(state) == contractsv1alpha1.StateDraft
}

// CanSign reports whether an agreement may accept a new signature.
func CanSign(state string) bool {
	s := EffectiveState(state)
	return s == contractsv1alpha1.StateSent || s == contractsv1alpha1.StatePartiallySigned
}

// CanVoid reports whether an agreement may be voided.
func CanVoid(state string) bool {
	return EffectiveState(state) != contractsv1alpha1.StateVoided
}

// CanRenew reports whether an agreement may be renewed.
func CanRenew(state string) bool {
	s := EffectiveState(state)
	return s == contractsv1alpha1.StateSigned || s == contractsv1alpha1.StateExpired
}

// ExtendExpiry adds termMonths to currentExpiresAt (if in the future) or to now,
// returning a YYYY-MM-DD date string.
func ExtendExpiry(currentExpiresAt string, termMonths int, now time.Time) string {
	if termMonths <= 0 {
		termMonths = 12
	}
	base := now.UTC()
	if exp, ok := ParseDate(currentExpiresAt); ok && exp.After(base) {
		base = exp
	}
	return base.AddDate(0, termMonths, 0).Format("2006-01-02")
}

// RenewalCalendarItem is the minimal per-agreement projection needed to compute
// ACV-at-risk rollups and monthly renewal calendar buckets.
type RenewalCalendarItem struct {
	State           string
	ExpiresAt       string
	ValueCents      int64
	AutoRenew       bool
	RenewalRisk     string
	DaysUntilExpiry *int
}

// RenewalBucket aggregates agreements and contract value expiring within a
// calendar window ("expired", a YYYY-MM month, or "later").
type RenewalBucket struct {
	Key            string `json:"key"`
	Label          string `json:"label"`
	Count          int    `json:"count"`
	ValueCents     int64  `json:"valueCents"`
	AutoRenewCount int    `json:"autoRenewCount"`
	UrgentCount    int    `json:"urgentCount"`
	Risk           string `json:"risk"`
}

// RenewalMetrics summarizes commercial ACV-at-risk exposure and renewal posture.
type RenewalMetrics struct {
	ACVAtRiskCents     int64           `json:"acvAtRiskCents"`
	ExpiredValueCents  int64           `json:"expiredValueCents"`
	UrgentValueCents   int64           `json:"urgentValueCents"`
	UpcomingValueCents int64           `json:"upcomingValueCents"`
	HealthyValueCents  int64           `json:"healthyValueCents"`
	AutoRenewCount     int             `json:"autoRenewCount"`
	ManualRenewCount   int             `json:"manualRenewCount"`
	Calendar           []RenewalBucket `json:"renewalCalendar"`
}

// ComputeRenewalMetrics computes ACV-at-risk totals and a 7-bucket renewal
// calendar ("expired" + current month and next 5 calendar months) from
// non-draft, non-voided agreements.
func ComputeRenewalMetrics(items []RenewalCalendarItem, now time.Time) RenewalMetrics {
	nowUTC := now.UTC()
	startOfMonth := time.Date(nowUTC.Year(), nowUTC.Month(), 1, 0, 0, 0, 0, time.UTC)

	buckets := make([]RenewalBucket, 0, 7)
	buckets = append(buckets, RenewalBucket{
		Key:   "expired",
		Label: "Overdue",
		Risk:  contractsv1alpha1.RenewalRiskExpired,
	})
	indexByKey := map[string]int{"expired": 0}
	for i := 0; i < 6; i++ {
		m := startOfMonth.AddDate(0, i, 0)
		key := m.Format("2006-01")
		risk := contractsv1alpha1.RenewalRiskNone
		if i == 0 {
			risk = contractsv1alpha1.RenewalRiskUrgent
		} else if i <= 2 {
			risk = contractsv1alpha1.RenewalRiskUpcoming
		}
		indexByKey[key] = len(buckets)
		buckets = append(buckets, RenewalBucket{
			Key:   key,
			Label: m.Format("Jan 06"),
			Risk:  risk,
		})
	}

	metrics := RenewalMetrics{Calendar: buckets}
	for _, it := range items {
		st := EffectiveState(it.State)
		if st == contractsv1alpha1.StateDraft || st == contractsv1alpha1.StateVoided {
			continue
		}
		if it.AutoRenew {
			metrics.AutoRenewCount++
		} else {
			metrics.ManualRenewCount++
		}

		switch it.RenewalRisk {
		case contractsv1alpha1.RenewalRiskExpired:
			metrics.ExpiredValueCents += it.ValueCents
			metrics.ACVAtRiskCents += it.ValueCents
		case contractsv1alpha1.RenewalRiskUrgent:
			metrics.UrgentValueCents += it.ValueCents
			metrics.ACVAtRiskCents += it.ValueCents
		case contractsv1alpha1.RenewalRiskUpcoming:
			metrics.UpcomingValueCents += it.ValueCents
			metrics.ACVAtRiskCents += it.ValueCents
		default:
			metrics.HealthyValueCents += it.ValueCents
		}

		exp, hasDate := ParseDate(it.ExpiresAt)
		var bucketIdx int
		var ok bool
		if it.RenewalRisk == contractsv1alpha1.RenewalRiskExpired || (hasDate && it.DaysUntilExpiry != nil && *it.DaysUntilExpiry < 0) {
			bucketIdx, ok = 0, true
		} else if hasDate {
			key := exp.Format("2006-01")
			bucketIdx, ok = indexByKey[key]
		}
		if ok {
			b := &metrics.Calendar[bucketIdx]
			b.Count++
			b.ValueCents += it.ValueCents
			if it.AutoRenew {
				b.AutoRenewCount++
			}
			if it.RenewalRisk == contractsv1alpha1.RenewalRiskUrgent || it.RenewalRisk == contractsv1alpha1.RenewalRiskExpired {
				b.UrgentCount++
			}
			if it.RenewalRisk == contractsv1alpha1.RenewalRiskExpired {
				b.Risk = contractsv1alpha1.RenewalRiskExpired
			} else if it.RenewalRisk == contractsv1alpha1.RenewalRiskUrgent && b.Risk != contractsv1alpha1.RenewalRiskExpired {
				b.Risk = contractsv1alpha1.RenewalRiskUrgent
			} else if it.RenewalRisk == contractsv1alpha1.RenewalRiskUpcoming && b.Risk == contractsv1alpha1.RenewalRiskNone {
				b.Risk = contractsv1alpha1.RenewalRiskUpcoming
			}
		}
	}

	return metrics
}
