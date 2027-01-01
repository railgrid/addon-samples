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

// Package forms holds the forms add-on's domain logic (schema and conditional
// logic validation, answer validation, analytics aggregation, RFC-4180 CSV
// export) and every SQL statement against form_submissions. Every statement
// runs through database.Workspace so $1 is always the workspace.
package forms

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/mail"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	formsv1alpha1 "github.com/railgrid/addon-samples/addons/forms/apis/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

var (
	fieldKeyPattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,63}$`)
	filenamePattern = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)
	validStatuses   = map[string]bool{
		formsv1alpha1.FormStateDraft:     true,
		formsv1alpha1.FormStatePublished: true,
		formsv1alpha1.FormStateClosed:    true,
	}
	validFieldTypes = map[string]bool{
		formsv1alpha1.FieldTypeText:     true,
		formsv1alpha1.FieldTypeTextarea: true,
		formsv1alpha1.FieldTypeEmail:    true,
		formsv1alpha1.FieldTypeNumber:   true,
		formsv1alpha1.FieldTypeSelect:   true,
		formsv1alpha1.FieldTypeBoolean:  true,
		formsv1alpha1.FieldTypeRating:   true,
	}
)

// Submission is one row in form_submissions.
type Submission struct {
	ID              string         `json:"id"`
	FormUID         string         `json:"formUID"`
	FormName        string         `json:"formName"`
	SubmittedBy     string         `json:"submittedBy"`
	Answers         map[string]any `json:"answers"`
	Source          string         `json:"source"`
	DurationSeconds int            `json:"durationSeconds"`
	SubmittedAt     time.Time      `json:"submittedAt"`
}

// Filter scopes List queries.
type Filter struct {
	FormUID  string
	FormName string
	Limit    int
}

// StatsResult holds rolled-up counts for one Form.
type StatsResult struct {
	SubmissionCount  int        `json:"submissionCount"`
	LastSubmissionAt *time.Time `json:"lastSubmissionAt,omitempty"`
}

// FormSummary combines a Form CR's metadata/spec with database submission stats.
type FormSummary struct {
	Name                string     `json:"name"`
	UID                 string     `json:"uid"`
	Title               string     `json:"title"`
	Description         string     `json:"description,omitempty"`
	Status              string     `json:"status"`
	Category            string     `json:"category,omitempty"`
	FieldCount          int        `json:"fieldCount"`
	AllowAnonymous      bool       `json:"allowAnonymous"`
	Tags                []string   `json:"tags,omitempty"`
	SubmissionCount     int        `json:"submissionCount"`
	LastSubmissionAt    *time.Time `json:"lastSubmissionAt,omitempty"`
	CompletionRate      string     `json:"completionRate,omitempty"`
	CreationTimestamp   *time.Time `json:"creationTimestamp,omitempty"`
	ConditionalFieldCnt int        `json:"conditionalFieldCount"`
}

// Overview is returned by GET /overview.
type Overview struct {
	TotalForms        int           `json:"totalForms"`
	PublishedForms    int           `json:"publishedForms"`
	DraftForms        int           `json:"draftForms"`
	ClosedForms       int           `json:"closedForms"`
	TotalSubmissions  int           `json:"totalSubmissions"`
	AvgCompletionRate string        `json:"avgCompletionRate"`
	SubmissionsLast7d int           `json:"submissionsLast7d"`
	Forms             []FormSummary `json:"forms"`
}

// OptionCount summarizes categorical answer frequency.
type OptionCount struct {
	Value   string  `json:"value"`
	Count   int     `json:"count"`
	Percent float64 `json:"percent"`
}

// FieldAnalytics summarizes responses for a single FormField.
type FieldAnalytics struct {
	Key           string        `json:"key"`
	Label         string        `json:"label"`
	Type          string        `json:"type"`
	Required      bool          `json:"required"`
	Conditional   bool          `json:"conditional"`
	VisibleCount  int           `json:"visibleCount"`
	AnsweredCount int           `json:"answeredCount"`
	ResponseRate  float64       `json:"responseRate"`
	Options       []OptionCount `json:"options,omitempty"`
	Average       *float64      `json:"average,omitempty"`
	Min           *float64      `json:"min,omitempty"`
	Max           *float64      `json:"max,omitempty"`
	Samples       []string      `json:"samples,omitempty"`
}

// Analytics is returned by GET /analytics and get_form_analytics.
type Analytics struct {
	FormName           string           `json:"formName"`
	FormUID            string           `json:"formUID"`
	Title              string           `json:"title"`
	Status             string           `json:"status"`
	TotalSubmissions   int              `json:"totalSubmissions"`
	CompletionRate     string           `json:"completionRate"`
	AvgDurationSeconds float64          `json:"avgDurationSeconds"`
	LastSubmissionAt   *time.Time       `json:"lastSubmissionAt,omitempty"`
	Fields             []FieldAnalytics `json:"fields"`
}

// ExportFile holds an RFC-4180 CSV payload and suggested filename.
type ExportFile struct {
	Filename string `json:"filename"`
	CSV      string `json:"csv"`
	Count    int    `json:"count"`
}

// NewID generates a random 16-byte UUIDv4-formatted identifier.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("sub-%d", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	var out [36]byte
	hex.Encode(out[0:8], b[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], b[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], b[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], b[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], b[10:16])
	return string(out[:])
}

// EffectiveStatus normalizes an empty spec status to "draft".
func EffectiveStatus(status string) string {
	s := strings.TrimSpace(status)
	if s == "" {
		return formsv1alpha1.FormStateDraft
	}
	return s
}

// ValidateSpec verifies form metadata, fields, types, enum options, and
// conditional display references (including cycle detection).
func ValidateSpec(spec *formsv1alpha1.FormSpec) error {
	if spec == nil {
		return errors.New("form spec is required")
	}
	if strings.TrimSpace(spec.Title) == "" {
		return errors.New("form title is required")
	}
	if len(spec.Title) > 200 {
		return errors.New("form title must be at most 200 characters")
	}
	status := EffectiveStatus(spec.Status)
	if !validStatuses[status] {
		return fmt.Errorf("invalid form status %q: must be draft, published, or closed", spec.Status)
	}
	if len(spec.Fields) > 100 {
		return errors.New("a form may define at most 100 fields")
	}

	byKey := make(map[string]formsv1alpha1.FormField, len(spec.Fields))
	for i, f := range spec.Fields {
		if !fieldKeyPattern.MatchString(f.Key) {
			return fmt.Errorf("field[%d].key %q must start with a letter and contain only letters, digits, or underscores (max 64)", i, f.Key)
		}
		if _, dup := byKey[f.Key]; dup {
			return fmt.Errorf("duplicate field key %q", f.Key)
		}
		if strings.TrimSpace(f.Label) == "" {
			return fmt.Errorf("field %q label is required", f.Key)
		}
		if !validFieldTypes[f.Type] {
			return fmt.Errorf("field %q has invalid type %q", f.Key, f.Type)
		}
		if f.Type == formsv1alpha1.FieldTypeSelect {
			if len(f.Options) == 0 {
				return fmt.Errorf("select field %q requires at least one option", f.Key)
			}
			seen := make(map[string]bool, len(f.Options))
			for _, opt := range f.Options {
				trimmed := strings.TrimSpace(opt)
				if trimmed == "" {
					return fmt.Errorf("select field %q contains an empty option", f.Key)
				}
				if seen[trimmed] {
					return fmt.Errorf("select field %q contains duplicate option %q", f.Key, trimmed)
				}
				seen[trimmed] = true
			}
		}
		byKey[f.Key] = f
	}

	// Validate conditional references and detect cycles.
	for _, f := range spec.Fields {
		if f.ShowIfField == "" {
			continue
		}
		if f.ShowIfField == f.Key {
			return fmt.Errorf("field %q cannot depend on itself in showIfField", f.Key)
		}
		if _, ok := byKey[f.ShowIfField]; !ok {
			return fmt.Errorf("field %q references unknown showIfField %q", f.Key, f.ShowIfField)
		}
		visited := map[string]bool{f.Key: true}
		cur := f.ShowIfField
		for cur != "" {
			if visited[cur] {
				return fmt.Errorf("conditional visibility cycle detected involving field %q", f.Key)
			}
			visited[cur] = true
			parent, ok := byKey[cur]
			if !ok {
				break
			}
			cur = parent.ShowIfField
		}
	}
	return nil
}

// IsFieldVisible returns true when field's conditional rule (and its parent
// chain) is satisfied by answers.
func IsFieldVisible(field formsv1alpha1.FormField, fieldsByKey map[string]formsv1alpha1.FormField, answers map[string]any) bool {
	visited := map[string]bool{}
	cur := field
	for {
		if cur.ShowIfField == "" {
			return true
		}
		if visited[cur.Key] {
			return false
		}
		visited[cur.Key] = true
		val, exists := answers[cur.ShowIfField]
		if !exists || val == nil {
			return false
		}
		if !strings.EqualFold(stringifyAnswer(val), strings.TrimSpace(cur.ShowIfEquals)) {
			return false
		}
		parent, ok := fieldsByKey[cur.ShowIfField]
		if !ok {
			return true
		}
		cur = parent
	}
}

func indexFields(fields []formsv1alpha1.FormField) map[string]formsv1alpha1.FormField {
	byKey := make(map[string]formsv1alpha1.FormField, len(fields))
	for _, f := range fields {
		byKey[f.Key] = f
	}
	return byKey
}

func stringifyAnswer(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case bool:
		return strconv.FormatBool(x)
	case float64:
		if math.Trunc(x) == x {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	default:
		return fmt.Sprint(x)
	}
}

func isEmptyValue(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) == ""
	}
	return false
}

// ValidateAnswers validates and normalizes raw answers against the form's
// field definitions while respecting conditional showIfField visibility.
// Answers for hidden or unknown fields are omitted from the normalized map.
func ValidateAnswers(fields []formsv1alpha1.FormField, raw map[string]any) (map[string]any, error) {
	if raw == nil {
		raw = map[string]any{}
	}
	byKey := indexFields(fields)
	// First normalize basic types so conditional comparisons work consistently
	// regardless of whether callers sent "5" or 5, "true" or true.
	prelim := make(map[string]any, len(raw))
	for _, f := range fields {
		val, ok := raw[f.Key]
		if !ok || isEmptyValue(val) {
			continue
		}
		prelim[f.Key] = val
	}

	out := make(map[string]any, len(prelim))
	var problems []string

	for _, f := range fields {
		if !IsFieldVisible(f, byKey, prelim) {
			continue
		}
		val, present := prelim[f.Key]
		if !present || isEmptyValue(val) {
			if f.Required {
				problems = append(problems, fmt.Sprintf("%s (%s) is required", f.Label, f.Key))
			}
			continue
		}

		norm, err := validateFieldValue(f, val)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s (%s): %s", f.Label, f.Key, err.Error()))
			continue
		}
		out[f.Key] = norm
	}

	if len(problems) > 0 {
		return nil, errors.New(strings.Join(problems, "; "))
	}
	return out, nil
}

func validateFieldValue(f formsv1alpha1.FormField, val any) (any, error) {
	switch f.Type {
	case formsv1alpha1.FieldTypeText, formsv1alpha1.FieldTypeTextarea:
		s, ok := val.(string)
		if !ok {
			return nil, errors.New("must be text")
		}
		return strings.TrimSpace(s), nil

	case formsv1alpha1.FieldTypeEmail:
		s, ok := val.(string)
		if !ok {
			return nil, errors.New("must be an email address")
		}
		s = strings.TrimSpace(s)
		addr, err := mail.ParseAddress(s)
		if err != nil || !strings.Contains(addr.Address, "@") || !strings.Contains(strings.SplitN(addr.Address, "@", 2)[1], ".") {
			return nil, errors.New("must be a valid email address")
		}
		return addr.Address, nil

	case formsv1alpha1.FieldTypeNumber:
		num, err := parseFloat(val)
		if err != nil || math.IsNaN(num) || math.IsInf(num, 0) {
			return nil, errors.New("must be a valid number")
		}
		return num, nil

	case formsv1alpha1.FieldTypeBoolean:
		switch b := val.(type) {
		case bool:
			return b, nil
		case string:
			parsed, err := strconv.ParseBool(strings.TrimSpace(b))
			if err != nil {
				return nil, errors.New("must be true or false")
			}
			return parsed, nil
		default:
			return nil, errors.New("must be true or false")
		}

	case formsv1alpha1.FieldTypeRating:
		num, err := parseFloat(val)
		if err != nil || math.Trunc(num) != num || num < 1 || num > 5 {
			return nil, errors.New("must be an integer rating from 1 to 5")
		}
		return int(num), nil

	case formsv1alpha1.FieldTypeSelect:
		s := stringifyAnswer(val)
		for _, opt := range f.Options {
			if strings.TrimSpace(opt) == s {
				return s, nil
			}
		}
		return nil, fmt.Errorf("must be one of: %s", strings.Join(f.Options, ", "))

	default:
		return nil, fmt.Errorf("unsupported field type %q", f.Type)
	}
}

func parseFloat(val any) (float64, error) {
	switch x := val.(type) {
	case float64:
		return x, nil
	case float32:
		return float64(x), nil
	case int:
		return float64(x), nil
	case int64:
		return float64(x), nil
	case json.Number:
		return x.Float64()
	case string:
		return strconv.ParseFloat(strings.TrimSpace(x), 64)
	default:
		return 0, errors.New("not a number")
	}
}

// CompletionRateString computes the share of expected visible fields answered
// across submissions, formatted as an integer percentage (e.g. "94%").
func CompletionRateString(fields []formsv1alpha1.FormField, subs []Submission) string {
	if len(subs) == 0 {
		return "0%"
	}
	if len(fields) == 0 {
		return "100%"
	}
	byKey := indexFields(fields)
	var expected, answered int
	for _, sub := range subs {
		for _, f := range fields {
			if !IsFieldVisible(f, byKey, sub.Answers) {
				continue
			}
			expected++
			if v, ok := sub.Answers[f.Key]; ok && !isEmptyValue(v) {
				answered++
			}
		}
	}
	if expected == 0 {
		return "100%"
	}
	pct := int(math.Round(float64(answered) * 100 / float64(expected)))
	return fmt.Sprintf("%d%%", pct)
}

// ComputeAnalytics aggregates completion rates, distributions, rating averages,
// numeric stats, and sample text responses for one Form.
func ComputeAnalytics(form *formsv1alpha1.Form, subs []Submission) Analytics {
	out := Analytics{
		FormName:         form.Name,
		FormUID:          string(form.UID),
		Title:            form.Spec.Title,
		Status:           EffectiveStatus(form.Spec.Status),
		TotalSubmissions: len(subs),
		CompletionRate:   CompletionRateString(form.Spec.Fields, subs),
		Fields:           make([]FieldAnalytics, 0, len(form.Spec.Fields)),
	}
	if len(subs) > 0 {
		var durSum float64
		var latest time.Time
		for _, s := range subs {
			durSum += float64(s.DurationSeconds)
			if s.SubmittedAt.After(latest) {
				latest = s.SubmittedAt
			}
		}
		out.AvgDurationSeconds = math.Round((durSum/float64(len(subs)))*10) / 10
		t := latest.UTC()
		out.LastSubmissionAt = &t
	}

	byKey := indexFields(form.Spec.Fields)
	for _, f := range form.Spec.Fields {
		fa := FieldAnalytics{
			Key:         f.Key,
			Label:       f.Label,
			Type:        f.Type,
			Required:    f.Required,
			Conditional: f.ShowIfField != "",
		}
		counts := map[string]int{}
		var sum, minVal, maxVal float64
		numSeen := 0

		for _, s := range subs {
			if !IsFieldVisible(f, byKey, s.Answers) {
				continue
			}
			fa.VisibleCount++
			val, ok := s.Answers[f.Key]
			if !ok || isEmptyValue(val) {
				continue
			}
			fa.AnsweredCount++

			switch f.Type {
			case formsv1alpha1.FieldTypeSelect, formsv1alpha1.FieldTypeBoolean:
				counts[stringifyAnswer(val)]++
			case formsv1alpha1.FieldTypeRating:
				if num, err := parseFloat(val); err == nil {
					counts[strconv.Itoa(int(math.Round(num)))]++
					sum += num
					if numSeen == 0 || num < minVal {
						minVal = num
					}
					if numSeen == 0 || num > maxVal {
						maxVal = num
					}
					numSeen++
				}
			case formsv1alpha1.FieldTypeNumber:
				if num, err := parseFloat(val); err == nil {
					sum += num
					if numSeen == 0 || num < minVal {
						minVal = num
					}
					if numSeen == 0 || num > maxVal {
						maxVal = num
					}
					numSeen++
				}
			default:
				if len(fa.Samples) < 5 {
					fa.Samples = append(fa.Samples, stringifyAnswer(val))
				}
			}
		}

		if fa.VisibleCount > 0 {
			fa.ResponseRate = math.Round((float64(fa.AnsweredCount)*100/float64(fa.VisibleCount))*10) / 10
		}

		switch f.Type {
		case formsv1alpha1.FieldTypeSelect:
			fa.Options = make([]OptionCount, 0, len(f.Options))
			for _, opt := range f.Options {
				c := counts[opt]
				pct := 0.0
				if fa.AnsweredCount > 0 {
					pct = math.Round((float64(c)*100/float64(fa.AnsweredCount))*10) / 10
				}
				fa.Options = append(fa.Options, OptionCount{Value: opt, Count: c, Percent: pct})
			}
		case formsv1alpha1.FieldTypeBoolean:
			for _, opt := range []string{"true", "false"} {
				c := counts[opt]
				pct := 0.0
				if fa.AnsweredCount > 0 {
					pct = math.Round((float64(c)*100/float64(fa.AnsweredCount))*10) / 10
				}
				fa.Options = append(fa.Options, OptionCount{Value: opt, Count: c, Percent: pct})
			}
		case formsv1alpha1.FieldTypeRating:
			for _, opt := range []string{"5", "4", "3", "2", "1"} {
				c := counts[opt]
				pct := 0.0
				if fa.AnsweredCount > 0 {
					pct = math.Round((float64(c)*100/float64(fa.AnsweredCount))*10) / 10
				}
				fa.Options = append(fa.Options, OptionCount{Value: opt, Count: c, Percent: pct})
			}
			if numSeen > 0 {
				avg := math.Round((sum/float64(numSeen))*100) / 100
				fa.Average = &avg
				fa.Min = &minVal
				fa.Max = &maxVal
			}
		case formsv1alpha1.FieldTypeNumber:
			if numSeen > 0 {
				avg := math.Round((sum/float64(numSeen))*100) / 100
				fa.Average = &avg
				fa.Min = &minVal
				fa.Max = &maxVal
			}
		}

		out.Fields = append(out.Fields, fa)
	}
	return out
}

// BuildCSV renders submissions for form as an RFC-4180 CSV document.
func BuildCSV(form *formsv1alpha1.Form, subs []Submission) ExportFile {
	safeName := strings.Trim(filenamePattern.ReplaceAllString(form.Name, "-"), "-")
	if safeName == "" {
		safeName = "form"
	}

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.UseCRLF = true

	fieldKeys := make([]string, 0, len(form.Spec.Fields))
	header := []string{"id", "form_name", "submitted_by", "source", "duration_seconds", "submitted_at"}
	seen := map[string]bool{}
	for _, f := range form.Spec.Fields {
		fieldKeys = append(fieldKeys, f.Key)
		header = append(header, f.Key)
		seen[f.Key] = true
	}
	// Include any historical answer keys no longer in the schema, deterministically sorted.
	var extraKeys []string
	for _, s := range subs {
		for k := range s.Answers {
			if !seen[k] {
				extraKeys = append(extraKeys, k)
				seen[k] = true
			}
		}
	}
	sort.Strings(extraKeys)
	fieldKeys = append(fieldKeys, extraKeys...)
	header = append(header, extraKeys...)

	_ = w.Write(header)
	for _, s := range subs {
		row := make([]string, 0, len(header))
		row = append(row,
			s.ID,
			s.FormName,
			s.SubmittedBy,
			s.Source,
			strconv.Itoa(s.DurationSeconds),
			s.SubmittedAt.UTC().Format(time.RFC3339),
		)
		for _, k := range fieldKeys {
			row = append(row, stringifyAnswer(s.Answers[k]))
		}
		_ = w.Write(row)
	}
	w.Flush()

	return ExportFile{
		Filename: safeName + "-submissions.csv",
		CSV:      buf.String(),
		Count:    len(subs),
	}
}

// Insert stores a new submission row in the workspace.
func Insert(ctx context.Context, ws database.Workspace, sub Submission) error {
	if sub.ID == "" {
		sub.ID = NewID()
	}
	if sub.Source == "" {
		sub.Source = "console"
	}
	if sub.SubmittedAt.IsZero() {
		sub.SubmittedAt = time.Now().UTC()
	}
	if sub.Answers == nil {
		sub.Answers = map[string]any{}
	}
	answersJSON, err := json.Marshal(sub.Answers)
	if err != nil {
		return fmt.Errorf("marshaling answers: %w", err)
	}
	_, err = ws.Exec(ctx, `
		INSERT INTO form_submissions (
			workspace, id, form_uid, form_name, submitted_by, answers, source, duration_seconds, submitted_at
		) VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7, $8, $9)`,
		sub.ID, sub.FormUID, sub.FormName, sub.SubmittedBy, string(answersJSON), sub.Source, sub.DurationSeconds, sub.SubmittedAt.UTC(),
	)
	return err
}

// Get fetches one submission by ID within the workspace.
func Get(ctx context.Context, ws database.Workspace, id string) (*Submission, error) {
	rows, err := ws.Query(ctx, `
		SELECT id, form_uid, form_name, submitted_by, answers, source, duration_seconds, submitted_at
		FROM form_submissions
		WHERE workspace = $1 AND id = $2`, id)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
	}
	s, err := scanSubmission(rows)
	if err != nil {
		return nil, err
	}
	return &s, rows.Err()
}

// List returns submissions ordered newest-first, optionally filtered by formUID and/or formName.
func List(ctx context.Context, ws database.Workspace, f Filter) ([]Submission, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 1000 {
		limit = 1000
	}
	rows, err := ws.Query(ctx, `
		SELECT id, form_uid, form_name, submitted_by, answers, source, duration_seconds, submitted_at
		FROM form_submissions
		WHERE workspace = $1
		  AND ($2 = '' OR form_uid = $2)
		  AND ($3 = '' OR form_name = $3)
		ORDER BY submitted_at DESC, id ASC
		LIMIT $4`, f.FormUID, f.FormName, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Submission{}
	for rows.Next() {
		s, err := scanSubmission(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func scanSubmission(rows *database.Rows) (Submission, error) {
	var s Submission
	var rawAnswers []byte
	if err := rows.Scan(&s.ID, &s.FormUID, &s.FormName, &s.SubmittedBy, &rawAnswers, &s.Source, &s.DurationSeconds, &s.SubmittedAt); err != nil {
		return Submission{}, err
	}
	s.SubmittedAt = s.SubmittedAt.UTC()
	s.Answers = map[string]any{}
	if len(rawAnswers) > 0 {
		if err := json.Unmarshal(rawAnswers, &s.Answers); err != nil {
			return Submission{}, fmt.Errorf("decoding submission %s answers: %w", s.ID, err)
		}
	}
	return s, nil
}

// DeleteByID removes one submission belonging to formUID within the workspace.
func DeleteByID(ctx context.Context, ws database.Workspace, formUID, id string) (bool, error) {
	res, err := ws.Exec(ctx, `
		DELETE FROM form_submissions
		WHERE workspace = $1 AND form_uid = $2 AND id = $3`, formUID, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// DeleteByFormUID deletes every submission row belonging to formUID within the
// workspace (invoked by the Form finalizer before deletion completes).
func DeleteByFormUID(ctx context.Context, ws database.Workspace, formUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM form_submissions WHERE workspace = $1 AND form_uid = $2`, formUID)
	return err
}

// Stats returns the submission count and most recent timestamp for one Form.
func Stats(ctx context.Context, ws database.Workspace, formUID string) (StatsResult, error) {
	rows, err := ws.Query(ctx, `
		SELECT count(*), max(submitted_at)
		FROM form_submissions
		WHERE workspace = $1 AND form_uid = $2`, formUID)
	if err != nil {
		return StatsResult{}, err
	}
	defer func() { _ = rows.Close() }()
	var res StatsResult
	if rows.Next() {
		var last sql.NullTime
		if err := rows.Scan(&res.SubmissionCount, &last); err != nil {
			return StatsResult{}, err
		}
		if last.Valid {
			t := last.Time.UTC()
			res.LastSubmissionAt = &t
		}
	}
	return res, rows.Err()
}

// AllStats returns submission counts and latest timestamps grouped by form_uid.
func AllStats(ctx context.Context, ws database.Workspace) (map[string]StatsResult, error) {
	rows, err := ws.Query(ctx, `
		SELECT form_uid, count(*), max(submitted_at)
		FROM form_submissions
		WHERE workspace = $1
		GROUP BY form_uid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]StatsResult{}
	for rows.Next() {
		var uid string
		var res StatsResult
		var last sql.NullTime
		if err := rows.Scan(&uid, &res.SubmissionCount, &last); err != nil {
			return nil, err
		}
		if last.Valid {
			t := last.Time.UTC()
			res.LastSubmissionAt = &t
		}
		out[uid] = res
	}
	return out, rows.Err()
}

// CountSince returns the total number of submissions in the workspace at or after since.
func CountSince(ctx context.Context, ws database.Workspace, since time.Time) (int, error) {
	rows, err := ws.Query(ctx, `
		SELECT count(*)
		FROM form_submissions
		WHERE workspace = $1 AND submitted_at >= $2`, since.UTC())
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var n int
	if rows.Next() {
		if err := rows.Scan(&n); err != nil {
			return 0, err
		}
	}
	return n, rows.Err()
}
