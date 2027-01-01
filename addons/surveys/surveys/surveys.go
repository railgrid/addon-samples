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

// Package surveys implements exact NPS, CSAT, and CES scoring math,
// validation, theme/segment aggregation, trend rollups, RFC-4180 CSV export,
// and workspace-scoped PostgreSQL persistence for addon-surveys.
package surveys

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	surveysv1alpha1 "github.com/railgrid/addon-samples/addons/surveys/apis/v1alpha1"
)

// Sentiment values persisted in survey_responses.sentiment.
const (
	SentimentPromoter  = "promoter"
	SentimentPassive   = "passive"
	SentimentDetractor = "detractor"
	SentimentPositive  = "positive"
	SentimentNeutral   = "neutral"
	SentimentNegative  = "negative"
)

// Source values persisted in survey_responses.source.
const (
	SourceConsole = "console"
	SourceMCP     = "mcp"
	SourceAPI     = "api"
)

// Response represents one row in survey_responses.
type Response struct {
	ID          string    `json:"id"`
	SurveyUID   string    `json:"surveyUid"`
	SurveyName  string    `json:"surveyName"`
	CampaignRef string    `json:"campaignRef,omitempty"`
	Respondent  string    `json:"respondent,omitempty"`
	Segment     string    `json:"segment"`
	Score       int       `json:"score"`
	Sentiment   string    `json:"sentiment"`
	Comment     string    `json:"comment,omitempty"`
	Tags        []string  `json:"tags"`
	Source      string    `json:"source"`
	RespondedAt time.Time `json:"respondedAt"`
}

// ScoreBucket is one bar in the exact score distribution histogram.
type ScoreBucket struct {
	Score     int    `json:"score"`
	Count     int64  `json:"count"`
	Pct       int    `json:"pct"`
	Sentiment string `json:"sentiment"`
}

// SegmentSummary holds exact rolled-up metrics for one respondent segment.
type SegmentSummary struct {
	Segment         string `json:"segment"`
	ResponseCount   int64  `json:"responseCount"`
	Score           int    `json:"score"`
	PromotersCount  int64  `json:"promotersCount"`
	PassivesCount   int64  `json:"passivesCount"`
	DetractorsCount int64  `json:"detractorsCount"`
}

// TagCount reports how often a verbatim theme tag appears.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int64  `json:"count"`
}

// DailyTrendPoint is one day in a 14-day score and response volume trend.
type DailyTrendPoint struct {
	Date          string `json:"date"`
	ResponseCount int64  `json:"responseCount"`
	Score         int    `json:"score"`
}

// ScoreSummary is the complete exact breakdown of a survey's responses.
type ScoreSummary struct {
	SurveyType      surveysv1alpha1.SurveyType `json:"type"`
	MinScore        int                        `json:"minScore"`
	MaxScore        int                        `json:"maxScore"`
	ResponseCount   int64                      `json:"responseCount"`
	Score           int                        `json:"score"`
	PromotersCount  int64                      `json:"promotersCount"`
	PassivesCount   int64                      `json:"passivesCount"`
	DetractorsCount int64                      `json:"detractorsCount"`
	LastResponseAt  *time.Time                 `json:"lastResponseAt,omitempty"`
	Distribution    []ScoreBucket              `json:"distribution"`
	Segments        []SegmentSummary           `json:"segments"`
	Themes          []TagCount                 `json:"themes"`
	Trend           []DailyTrendPoint          `json:"trend"`
}

// ScoreRange returns the inclusive [min, max] integer range for a survey type.
func ScoreRange(t surveysv1alpha1.SurveyType) (int, int, error) {
	switch t {
	case surveysv1alpha1.SurveyTypeNPS:
		return 0, 10, nil
	case surveysv1alpha1.SurveyTypeCSAT:
		return 1, 5, nil
	case surveysv1alpha1.SurveyTypeCES:
		return 1, 7, nil
	default:
		return 0, 0, fmt.Errorf("unsupported survey type %q (expected nps, csat, or ces)", t)
	}
}

// ValidateScore ensures score falls within the exact integer range for t.
func ValidateScore(t surveysv1alpha1.SurveyType, score int) error {
	minVal, maxVal, err := ScoreRange(t)
	if err != nil {
		return err
	}
	if score < minVal || score > maxVal {
		return fmt.Errorf("score %d is out of range for %s survey (expected %d..%d)", score, strings.ToUpper(string(t)), minVal, maxVal)
	}
	return nil
}

// ClassifyScore maps an integer score to its exact sentiment label for t.
func ClassifyScore(t surveysv1alpha1.SurveyType, score int) (string, error) {
	if err := ValidateScore(t, score); err != nil {
		return "", err
	}
	switch t {
	case surveysv1alpha1.SurveyTypeNPS:
		switch {
		case score >= 9:
			return SentimentPromoter, nil
		case score >= 7:
			return SentimentPassive, nil
		default:
			return SentimentDetractor, nil
		}
	case surveysv1alpha1.SurveyTypeCSAT:
		switch {
		case score >= 4:
			return SentimentPositive, nil
		case score == 3:
			return SentimentNeutral, nil
		default:
			return SentimentNegative, nil
		}
	case surveysv1alpha1.SurveyTypeCES:
		switch {
		case score >= 5:
			return SentimentPositive, nil
		case score == 4:
			return SentimentNeutral, nil
		default:
			return SentimentNegative, nil
		}
	default:
		return "", fmt.Errorf("unsupported survey type %q", t)
	}
}

// ComputeScore calculates the exact rounded headline score from bucket counts:
//   - NPS:  round(((promoters - detractors) / total) * 100)  in [-100..100]
//   - CSAT: round((positive / total) * 100)                  in [0..100]
//   - CES:  round((positive / total) * 100)                  in [0..100]
func ComputeScore(t surveysv1alpha1.SurveyType, promoters, passives, detractors int64) int {
	total := promoters + passives + detractors
	if total <= 0 {
		return 0
	}
	switch t {
	case surveysv1alpha1.SurveyTypeNPS:
		return int(math.Round(float64(promoters-detractors) * 100.0 / float64(total)))
	case surveysv1alpha1.SurveyTypeCSAT, surveysv1alpha1.SurveyTypeCES:
		return int(math.Round(float64(promoters) * 100.0 / float64(total)))
	default:
		return 0
	}
}

// BucketForSentiment classifies a sentiment string into the 3-bucket model
// (promoters/positive, passives/neutral, detractors/negative).
func BucketForSentiment(sentiment string) (promoters, passives, detractors int64) {
	switch sentiment {
	case SentimentPromoter, SentimentPositive:
		return 1, 0, 0
	case SentimentPassive, SentimentNeutral:
		return 0, 1, 0
	case SentimentDetractor, SentimentNegative:
		return 0, 0, 1
	default:
		return 0, 0, 0
	}
}

// NormalizeSegment cleans a segment label and defaults blanks to "unknown".
func NormalizeSegment(segment string) string {
	s := strings.TrimSpace(strings.ToLower(segment))
	if s == "" {
		return "unknown"
	}
	return s
}

// NormalizeTags trims, lowercases, deduplicates, and preserves sorted order of theme tags.
func NormalizeTags(tags []string) []string {
	if len(tags) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, raw := range tags {
		tag := strings.TrimSpace(strings.ToLower(raw))
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	sort.Strings(out)
	return out
}

// NormalizeSource validates and normalizes a response ingestion source.
func NormalizeSource(source string) string {
	switch strings.TrimSpace(strings.ToLower(source)) {
	case SourceMCP:
		return SourceMCP
	case SourceAPI:
		return SourceAPI
	default:
		return SourceConsole
	}
}

// IsValidSentiment checks whether sentiment is one of the allowed labels.
func IsValidSentiment(sentiment string) bool {
	return slices.Contains([]string{
		SentimentPromoter,
		SentimentPassive,
		SentimentDetractor,
		SentimentPositive,
		SentimentNeutral,
		SentimentNegative,
	}, sentiment)
}

// ComputeSummary builds exact metrics, score distribution histogram, segment
// breakdown, theme tag counts, and a 14-day UTC trend series anchored at now.
func ComputeSummary(t surveysv1alpha1.SurveyType, responses []Response, now time.Time) ScoreSummary {
	minScore, maxScore, err := ScoreRange(t)
	if err != nil {
		t = surveysv1alpha1.SurveyTypeNPS
		minScore, maxScore = 0, 10
	}
	summary := ScoreSummary{
		SurveyType:   t,
		MinScore:     minScore,
		MaxScore:     maxScore,
		Distribution: make([]ScoreBucket, 0, maxScore-minScore+1),
		Segments:     []SegmentSummary{},
		Themes:       []TagCount{},
		Trend:        make([]DailyTrendPoint, 0, 14),
	}

	distCounts := make(map[int]int64, maxScore-minScore+1)
	type accum struct {
		prom, pass, det int64
	}
	segMap := make(map[string]*accum)
	tagMap := make(map[string]int64)
	dayMap := make(map[string]*accum)

	var lastAt time.Time
	for _, r := range responses {
		p, pa, d := BucketForSentiment(r.Sentiment)
		if p+pa+d == 0 {
			if cls, cerr := ClassifyScore(t, r.Score); cerr == nil {
				p, pa, d = BucketForSentiment(cls)
			}
		}
		summary.ResponseCount++
		summary.PromotersCount += p
		summary.PassivesCount += pa
		summary.DetractorsCount += d
		distCounts[r.Score]++

		seg := NormalizeSegment(r.Segment)
		sa, ok := segMap[seg]
		if !ok {
			sa = &accum{}
			segMap[seg] = sa
		}
		sa.prom += p
		sa.pass += pa
		sa.det += d

		for _, tag := range NormalizeTags(r.Tags) {
			tagMap[tag]++
		}

		utc := r.RespondedAt.UTC()
		if utc.After(lastAt) {
			lastAt = utc
		}
		dayKey := utc.Format("2006-01-02")
		da, ok := dayMap[dayKey]
		if !ok {
			da = &accum{}
			dayMap[dayKey] = da
		}
		da.prom += p
		da.pass += pa
		da.det += d
	}

	summary.Score = ComputeScore(t, summary.PromotersCount, summary.PassivesCount, summary.DetractorsCount)
	if !lastAt.IsZero() {
		ts := lastAt
		summary.LastResponseAt = &ts
	}

	for s := minScore; s <= maxScore; s++ {
		count := distCounts[s]
		pct := 0
		if summary.ResponseCount > 0 {
			pct = int(math.Round(float64(count) * 100.0 / float64(summary.ResponseCount)))
		}
		sent, _ := ClassifyScore(t, s)
		summary.Distribution = append(summary.Distribution, ScoreBucket{
			Score:     s,
			Count:     count,
			Pct:       pct,
			Sentiment: sent,
		})
	}

	for seg, sa := range segMap {
		summary.Segments = append(summary.Segments, SegmentSummary{
			Segment:         seg,
			ResponseCount:   sa.prom + sa.pass + sa.det,
			Score:           ComputeScore(t, sa.prom, sa.pass, sa.det),
			PromotersCount:  sa.prom,
			PassivesCount:   sa.pass,
			DetractorsCount: sa.det,
		})
	}
	sort.Slice(summary.Segments, func(i, j int) bool {
		if summary.Segments[i].ResponseCount != summary.Segments[j].ResponseCount {
			return summary.Segments[i].ResponseCount > summary.Segments[j].ResponseCount
		}
		return summary.Segments[i].Segment < summary.Segments[j].Segment
	})

	for tag, count := range tagMap {
		summary.Themes = append(summary.Themes, TagCount{Tag: tag, Count: count})
	}
	sort.Slice(summary.Themes, func(i, j int) bool {
		if summary.Themes[i].Count != summary.Themes[j].Count {
			return summary.Themes[i].Count > summary.Themes[j].Count
		}
		return summary.Themes[i].Tag < summary.Themes[j].Tag
	})

	today := now.UTC()
	baseDay := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	for i := 13; i >= 0; i-- {
		dayKey := baseDay.AddDate(0, 0, -i).Format("2006-01-02")
		pt := DailyTrendPoint{Date: dayKey}
		if da, ok := dayMap[dayKey]; ok {
			pt.ResponseCount = da.prom + da.pass + da.det
			pt.Score = ComputeScore(t, da.prom, da.pass, da.det)
		}
		summary.Trend = append(summary.Trend, pt)
	}

	return summary
}

// ExportCSV renders responses as RFC-4180 CSV bytes.
func ExportCSV(rows []Response) ([]byte, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write([]string{
		"id",
		"survey_name",
		"campaign_ref",
		"respondent",
		"segment",
		"score",
		"sentiment",
		"tags",
		"comment",
		"source",
		"responded_at",
	}); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if err := w.Write([]string{
			r.ID,
			r.SurveyName,
			r.CampaignRef,
			r.Respondent,
			r.Segment,
			strconv.Itoa(r.Score),
			r.Sentiment,
			strings.Join(r.Tags, "|"),
			r.Comment,
			r.Source,
			r.RespondedAt.UTC().Format(time.RFC3339),
		}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
