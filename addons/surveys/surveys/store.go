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

package surveys

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	surveysv1alpha1 "github.com/railgrid/addon-samples/addons/surveys/apis/v1alpha1"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// ErrNotFound is returned when a response row does not exist in the workspace.
var ErrNotFound = errors.New("survey response not found")

// Filter narrows ListResponses queries.
type Filter struct {
	SurveyUID  string
	SurveyName string
	Campaign   string
	Sentiment  string
	Segment    string
	Tag        string
	Query      string
	Limit      int
}

// InsertResponse validates, normalizes, and inserts one response row into the workspace.
func InsertResponse(ctx context.Context, ws database.Workspace, surveyType surveysv1alpha1.SurveyType, r Response) (Response, error) {
	sentiment, err := ClassifyScore(surveyType, r.Score)
	if err != nil {
		return Response{}, err
	}
	if strings.TrimSpace(r.SurveyUID) == "" || strings.TrimSpace(r.SurveyName) == "" {
		return Response{}, errors.New("surveyUid and surveyName are required")
	}
	if strings.TrimSpace(r.ID) == "" {
		r.ID = "resp-" + uuid.NewString()
	}
	r.CampaignRef = strings.TrimSpace(r.CampaignRef)
	r.Respondent = strings.TrimSpace(r.Respondent)
	r.Segment = NormalizeSegment(r.Segment)
	r.Sentiment = sentiment
	r.Comment = strings.TrimSpace(r.Comment)
	r.Tags = NormalizeTags(r.Tags)
	r.Source = NormalizeSource(r.Source)
	if r.RespondedAt.IsZero() {
		r.RespondedAt = time.Now().UTC()
	} else {
		r.RespondedAt = r.RespondedAt.UTC()
	}

	_, err = ws.Exec(ctx, `INSERT INTO survey_responses (
		workspace, id, survey_uid, survey_name, campaign_ref, respondent,
		segment, score, sentiment, comment, tags, source, responded_at
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		r.ID,
		r.SurveyUID,
		r.SurveyName,
		r.CampaignRef,
		r.Respondent,
		r.Segment,
		r.Score,
		r.Sentiment,
		r.Comment,
		pq.Array(r.Tags),
		r.Source,
		r.RespondedAt,
	)
	if err != nil {
		return Response{}, err
	}
	return r, nil
}

// GetResponse fetches a single response row by id inside the workspace.
func GetResponse(ctx context.Context, ws database.Workspace, id string) (Response, error) {
	rows, err := ws.Query(ctx, `SELECT id, survey_uid, survey_name, campaign_ref, respondent,
		segment, score, sentiment, comment, tags, source, responded_at
		FROM survey_responses WHERE workspace = $1 AND id = $2`, strings.TrimSpace(id))
	if err != nil {
		return Response{}, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Response{}, err
		}
		return Response{}, ErrNotFound
	}
	resp, err := scanResponse(rows)
	if err != nil {
		return Response{}, err
	}
	return resp, rows.Err()
}

// UpdateResponseTags replaces the tags array on one response row inside a workspace
// (and optionally restricts the match to surveyUID).
func UpdateResponseTags(ctx context.Context, ws database.Workspace, surveyUID, id string, tags []string) (Response, error) {
	cleanID := strings.TrimSpace(id)
	if cleanID == "" {
		return Response{}, errors.New("response id is required")
	}
	cleanTags := NormalizeTags(tags)
	var (
		rows *database.Rows
		err  error
	)
	if strings.TrimSpace(surveyUID) != "" {
		rows, err = ws.Query(ctx, `UPDATE survey_responses
			SET tags = $4
			WHERE workspace = $1 AND id = $2 AND survey_uid = $3
			RETURNING id, survey_uid, survey_name, campaign_ref, respondent,
				segment, score, sentiment, comment, tags, source, responded_at`,
			cleanID, strings.TrimSpace(surveyUID), pq.Array(cleanTags))
	} else {
		rows, err = ws.Query(ctx, `UPDATE survey_responses
			SET tags = $3
			WHERE workspace = $1 AND id = $2
			RETURNING id, survey_uid, survey_name, campaign_ref, respondent,
				segment, score, sentiment, comment, tags, source, responded_at`,
			cleanID, pq.Array(cleanTags))
	}
	if err != nil {
		return Response{}, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Response{}, err
		}
		return Response{}, ErrNotFound
	}
	updated, err := scanResponse(rows)
	if err != nil {
		return Response{}, err
	}
	return updated, rows.Err()
}

// ListResponses returns workspace-scoped responses ordered newest first.
func ListResponses(ctx context.Context, ws database.Workspace, f Filter) ([]Response, error) {
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	sentiment := strings.TrimSpace(strings.ToLower(f.Sentiment))
	if sentiment != "" && !IsValidSentiment(sentiment) {
		return nil, fmt.Errorf("invalid sentiment filter %q", sentiment)
	}
	segment := strings.TrimSpace(strings.ToLower(f.Segment))
	tag := strings.TrimSpace(strings.ToLower(f.Tag))
	queryText := strings.TrimSpace(f.Query)
	likePattern := ""
	if queryText != "" {
		likePattern = "%" + strings.ToLower(queryText) + "%"
	}

	rows, err := ws.Query(ctx, `SELECT id, survey_uid, survey_name, campaign_ref, respondent,
		segment, score, sentiment, comment, tags, source, responded_at
		FROM survey_responses
		WHERE workspace = $1
		  AND ($2 = '' OR survey_uid = $2)
		  AND ($3 = '' OR survey_name = $3)
		  AND ($4 = '' OR campaign_ref = $4)
		  AND ($5 = '' OR sentiment = $5)
		  AND ($6 = '' OR segment = $6)
		  AND ($7 = '' OR $7 = ANY(tags))
		  AND ($8 = '' OR lower(comment) LIKE $8 OR lower(respondent) LIKE $8 OR lower(survey_name) LIKE $8)
		ORDER BY responded_at DESC, id DESC
		LIMIT $9`,
		strings.TrimSpace(f.SurveyUID),
		strings.TrimSpace(f.SurveyName),
		strings.TrimSpace(f.Campaign),
		sentiment,
		segment,
		tag,
		likePattern,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Response{}
	for rows.Next() {
		r, err := scanResponse(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Rollup holds lightweight counters for CRD status synchronization.
type Rollup struct {
	ResponseCount   int64
	Score           int
	PromotersCount  int64
	PassivesCount   int64
	DetractorsCount int64
	LastResponseAt  *time.Time
}

// SummarizeSurvey computes live rollup counters for a single Survey UID.
func SummarizeSurvey(ctx context.Context, ws database.Workspace, surveyUID string, surveyType surveysv1alpha1.SurveyType) (Rollup, error) {
	rows, err := ws.Query(ctx, `SELECT
		COUNT(*) FILTER (WHERE sentiment IN ('promoter', 'positive')) AS promoters,
		COUNT(*) FILTER (WHERE sentiment IN ('passive', 'neutral')) AS passives,
		COUNT(*) FILTER (WHERE sentiment IN ('detractor', 'negative')) AS detractors,
		MAX(responded_at) AS last_at
		FROM survey_responses
		WHERE workspace = $1 AND survey_uid = $2`, strings.TrimSpace(surveyUID))
	if err != nil {
		return Rollup{}, err
	}
	defer func() { _ = rows.Close() }()
	return scanRollup(rows, surveyType)
}

// SummarizeCampaign computes live rollup counters for responses attributed to campaignName
// on the referenced surveyUID.
func SummarizeCampaign(ctx context.Context, ws database.Workspace, surveyUID, campaignName string, surveyType surveysv1alpha1.SurveyType) (Rollup, error) {
	rows, err := ws.Query(ctx, `SELECT
		COUNT(*) FILTER (WHERE sentiment IN ('promoter', 'positive')) AS promoters,
		COUNT(*) FILTER (WHERE sentiment IN ('passive', 'neutral')) AS passives,
		COUNT(*) FILTER (WHERE sentiment IN ('detractor', 'negative')) AS detractors,
		MAX(responded_at) AS last_at
		FROM survey_responses
		WHERE workspace = $1 AND survey_uid = $2 AND campaign_ref = $3`,
		strings.TrimSpace(surveyUID), strings.TrimSpace(campaignName))
	if err != nil {
		return Rollup{}, err
	}
	defer func() { _ = rows.Close() }()
	return scanRollup(rows, surveyType)
}

// DeleteSurveyRows deletes all response rows owned by surveyUID in the workspace.
func DeleteSurveyRows(ctx context.Context, ws database.Workspace, surveyUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM survey_responses WHERE workspace = $1 AND survey_uid = $2`, strings.TrimSpace(surveyUID))
	return err
}

func scanRollup(rows *database.Rows, surveyType surveysv1alpha1.SurveyType) (Rollup, error) {
	var r Rollup
	if !rows.Next() {
		return r, rows.Err()
	}
	var lastAt sql.NullTime
	if err := rows.Scan(&r.PromotersCount, &r.PassivesCount, &r.DetractorsCount, &lastAt); err != nil {
		return Rollup{}, err
	}
	r.ResponseCount = r.PromotersCount + r.PassivesCount + r.DetractorsCount
	r.Score = ComputeScore(surveyType, r.PromotersCount, r.PassivesCount, r.DetractorsCount)
	if lastAt.Valid {
		ts := lastAt.Time.UTC()
		r.LastResponseAt = &ts
	}
	return r, rows.Err()
}

func scanResponse(rows *database.Rows) (Response, error) {
	var r Response
	var tags pq.StringArray
	if err := rows.Scan(
		&r.ID,
		&r.SurveyUID,
		&r.SurveyName,
		&r.CampaignRef,
		&r.Respondent,
		&r.Segment,
		&r.Score,
		&r.Sentiment,
		&r.Comment,
		&tags,
		&r.Source,
		&r.RespondedAt,
	); err != nil {
		return Response{}, err
	}
	r.RespondedAt = r.RespondedAt.UTC()
	if tags == nil {
		r.Tags = []string{}
	} else {
		r.Tags = []string(tags)
	}
	return r, nil
}
