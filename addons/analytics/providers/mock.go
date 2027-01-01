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
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"time"
)

func decodeBase64(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

type mockProvider struct {
	projectID string
	now       func() time.Time
}

func newMockProvider(projectID string) Provider {
	if strings.TrimSpace(projectID) == "" {
		projectID = "demo-saas"
	}
	return &mockProvider{
		projectID: projectID,
		now:       func() time.Time { return time.Now().UTC().Truncate(24 * time.Hour) },
	}
}

func (m *mockProvider) Name() string { return ProviderMock }

func (m *mockProvider) Sync(_ context.Context) (SyncStatus, error) {
	h := seedHash(m.projectID, "sync")
	events := 24 + int(h%18)
	return SyncStatus{
		TrackedEvents: events,
		Message:       fmt.Sprintf("Synced %d deterministic SaaS events for project %q.", events, m.projectID),
	}, nil
}

func (m *mockProvider) RunQuery(_ context.Context, raw QueryInput) (*QueryResult, error) {
	in, err := ValidateQuery(raw)
	if err != nil {
		return nil, err
	}
	now := m.now()
	res := &QueryResult{
		Provider:       ProviderMock,
		InsightType:    in.InsightType,
		Events:         in.Events,
		RangeDays:      in.RangeDays,
		BreakdownBy:    in.BreakdownBy,
		FeatureFlagKey: in.FeatureFlagKey,
		GeneratedAt:    time.Now().UTC(),
	}

	switch in.InsightType {
	case InsightTrend:
		populateMockTrend(res, m.projectID, in, now)
	case InsightFunnel:
		populateMockFunnel(res, m.projectID, in)
	case InsightRetention:
		populateMockRetention(res, m.projectID, in, now)
	}

	if in.FeatureFlagKey != "" {
		res.FlagVariants = mockFlagVariants(m.projectID, in)
	}

	return res, nil
}

func populateMockTrend(res *QueryResult, projectID string, in QueryInput, anchor time.Time) {
	h := seedHash(projectID, in.InsightType, strings.Join(in.Events, ","), in.BreakdownBy)
	base := float64(420 + int(h%1400))
	days := in.RangeDays
	if days > 90 {
		days = 90
	}
	segments := []string{""}
	if in.BreakdownBy != "" {
		switch strings.ToLower(in.BreakdownBy) {
		case "platform", "device", "os":
			segments = []string{"web", "ios", "android"}
		case "plan", "tier":
			segments = []string{"enterprise", "pro", "free"}
		default:
			segments = []string{"organic", "referral", "paid"}
		}
	}

	var firstHalf, secondHalf float64
	var total float64
	for segIdx, seg := range segments {
		segFactor := 1.0
		if len(segments) > 1 {
			weights := []float64{0.52, 0.31, 0.17}
			segFactor = weights[segIdx%len(weights)]
		}
		for i := days - 1; i >= 0; i-- {
			day := anchor.AddDate(0, 0, -i)
			idx := days - 1 - i
			wave := 1.0 + 0.12*math.Sin(float64(idx+int(h%7))*0.55)
			growth := 1.0 + (float64(idx)/float64(max(days, 1)))*0.14
			jitter := float64(int(seedHash(projectID, seg, fmt.Sprintf("%d", idx))%19)-9) / 100.0
			val := math.Round(base * segFactor * wave * growth * (1.0 + jitter))
			if val < 1 {
				val = 1
			}
			res.Series = append(res.Series, SeriesPoint{
				Date:      day.Format("2006-01-02"),
				Value:     val,
				Breakdown: seg,
			})
			total += val
			if idx < days/2 {
				firstHalf += val
			} else {
				secondHalf += val
			}
		}
	}
	delta := 0.0
	if firstHalf > 0 {
		delta = ((secondHalf - firstHalf) / firstHalf) * 100.0
	}
	res.HeadlineValue = formatNumber(total)
	res.HeadlineLabel = fmt.Sprintf("Total %s (%dd)", in.Events[0], in.RangeDays)
	res.DeltaPercent = formatDelta(delta)
}

func populateMockFunnel(res *QueryResult, projectID string, in QueryInput) {
	h := seedHash(projectID, in.InsightType, strings.Join(in.Events, ","))
	startUsers := 3200 + int(h%8800)
	current := startUsers
	steps := make([]FunnelStep, 0, len(in.Events))
	for i, ev := range in.Events {
		drop := 0.0
		if i > 0 {
			stepHash := seedHash(projectID, ev, fmt.Sprintf("%d", i))
			rate := 0.48 + float64(stepHash%34)/100.0
			next := int(math.Round(float64(current) * rate))
			if next < 1 {
				next = 1
			}
			if current > 0 {
				drop = math.Round(((float64(current-next)/float64(current))*100)*10) / 10
			}
			current = next
		}
		conv := math.Round(((float64(current)/float64(startUsers))*100)*10) / 10
		steps = append(steps, FunnelStep{
			Event:         ev,
			Count:         current,
			ConversionPct: conv,
			DropoffPct:    drop,
		})
	}
	overall := steps[len(steps)-1].ConversionPct
	delta := float64(int(h%110)-35) / 10.0
	res.Funnel = steps
	res.HeadlineValue = fmt.Sprintf("%.1f%%", overall)
	res.HeadlineLabel = "Overall conversion"
	res.DeltaPercent = formatDelta(delta)
}

func populateMockRetention(res *QueryResult, projectID string, in QueryInput, anchor time.Time) {
	h := seedHash(projectID, in.InsightType, strings.Join(in.Events, ","))
	cohorts := 6
	rows := make([]RetentionRow, 0, cohorts)
	var week1Sum float64
	var week1Count float64
	for c := cohorts - 1; c >= 0; c-- {
		cohortStart := anchor.AddDate(0, 0, -c*7)
		size := 380 + int(seedHash(projectID, fmt.Sprintf("cohort-%d", c))%420)
		periods := make([]float64, 0, 6-c+1)
		periods = append(periods, 100.0)
		prev := 100.0
		maxP := min(6, c+1)
		for p := 1; p < maxP; p++ {
			ch := seedHash(projectID, strings.Join(in.Events, ","), fmt.Sprintf("c%d-p%d", c, p))
			decay := 0.56
			if p > 1 {
				decay = 0.78 + float64(ch%10)/100.0
			} else {
				decay = 0.36 + float64(ch%16)/100.0
			}
			val := math.Round((prev*decay)*10) / 10
			if val < 4.0 {
				val = 4.0
			}
			periods = append(periods, val)
			prev = val
			if p == 1 {
				week1Sum += val
				week1Count++
			}
		}
		rows = append(rows, RetentionRow{
			Cohort:  cohortStart.Format("2006-01-02"),
			Size:    size,
			Periods: periods,
		})
	}
	avgW1 := 0.0
	if week1Count > 0 {
		avgW1 = week1Sum / week1Count
	}
	delta := float64(int(h%80)-20) / 10.0
	res.Retention = rows
	res.HeadlineValue = fmt.Sprintf("%.1f%%", avgW1)
	res.HeadlineLabel = "Avg week-1 retention"
	res.DeltaPercent = formatDelta(delta)
}

func mockFlagVariants(projectID string, in QueryInput) []VariantLift {
	h := seedHash(projectID, in.FeatureFlagKey, strings.Join(in.Events, ","))
	controlUsers := 1800 + int(h%2200)
	variantUsers := 1750 + int((h>>8)%2200)
	controlConv := math.Round((18.0+float64(h%160)/10.0)*10) / 10
	lift := math.Round((-4.0+float64((h>>12)%220)/10.0)*10) / 10
	variantConv := math.Round((controlConv*(1.0+lift/100.0))*10) / 10
	if variantConv < 1.0 {
		variantConv = 1.0
	}
	return []VariantLift{
		{
			Variant:       "control",
			ConversionPct: controlConv,
			Users:         controlUsers,
			LiftPct:       0,
		},
		{
			Variant:       "variant-a",
			ConversionPct: variantConv,
			Users:         variantUsers,
			LiftPct:       lift,
		},
	}
}

func seedHash(parts ...string) uint64 {
	h := fnv.New64a()
	for _, p := range parts {
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{0})
	}
	return h.Sum64()
}
