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

package recruiting

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Scorecard is one submitted structured interview evaluation.
type Scorecard struct {
	ID               string           `json:"id"`
	CandidateUID     string           `json:"candidateUid"`
	CandidateName    string           `json:"candidateName"`
	JobName          string           `json:"jobName"`
	Stage            string           `json:"stage"`
	InterviewerName  string           `json:"interviewerName"`
	InterviewerEmail string           `json:"interviewerEmail"`
	Recommendation   string           `json:"recommendation"`
	OverallScore     int32            `json:"overallScore"`
	CriteriaScores   map[string]int32 `json:"criteriaScores"`
	Strengths        string           `json:"strengths,omitempty"`
	Concerns         string           `json:"concerns,omitempty"`
	Summary          string           `json:"summary,omitempty"`
	SubmittedAt      time.Time        `json:"submittedAt"`
}

// ScorecardInput holds fields to persist a new Scorecard.
type ScorecardInput struct {
	CandidateUID     string
	CandidateName    string
	JobName          string
	Stage            string
	InterviewerName  string
	InterviewerEmail string
	Recommendation   string
	OverallScore     int32
	CriteriaScores   map[string]int32
	Strengths        string
	Concerns         string
	Summary          string
	SubmittedAt      time.Time
}

// CandidateScoreStats aggregates scorecard metrics for one candidate.
type CandidateScoreStats struct {
	Count          int32
	ScoreSum       int64
	StrongYesCount int32
	NoHireCount    int32
}

// SearchFilter filters interview scorecards.
type SearchFilter struct {
	Job            string
	Candidate      string
	Recommendation string
	Interviewer    string
	Query          string
	Limit          int
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "sc_" + hex.EncodeToString(b)
}

// SubmitScorecard inserts a structured interview scorecard inside a transaction
// protected by pg_advisory_xact_lock on (workspace, candidate_uid, stage, lower(email)).
// Duplicate submissions from the same reviewer at the same stage return ErrDuplicateReviewer.
func SubmitScorecard(ctx context.Context, ws database.Workspace, in ScorecardInput) (Scorecard, error) {
	in.CandidateUID = strings.TrimSpace(in.CandidateUID)
	in.CandidateName = strings.TrimSpace(in.CandidateName)
	in.JobName = strings.TrimSpace(in.JobName)
	in.Stage = strings.TrimSpace(in.Stage)
	in.InterviewerName = strings.TrimSpace(in.InterviewerName)
	in.InterviewerEmail = strings.ToLower(strings.TrimSpace(in.InterviewerEmail))
	in.Recommendation = strings.TrimSpace(in.Recommendation)
	in.Strengths = strings.TrimSpace(in.Strengths)
	in.Concerns = strings.TrimSpace(in.Concerns)
	in.Summary = strings.TrimSpace(in.Summary)
	if in.CriteriaScores == nil {
		in.CriteriaScores = map[string]int32{}
	}
	if in.SubmittedAt.IsZero() {
		in.SubmittedAt = time.Now().UTC()
	} else {
		in.SubmittedAt = in.SubmittedAt.UTC()
	}
	if err := ValidateScorecardInput(in); err != nil {
		return Scorecard{}, err
	}

	criteriaJSON, err := json.Marshal(in.CriteriaScores)
	if err != nil {
		return Scorecard{}, fmt.Errorf("marshaling criteria scores: %w", err)
	}
	id := newID()
	lockKey := fmt.Sprintf("scorecard:%s:%s:%s", in.CandidateUID, in.Stage, in.InterviewerEmail)

	var out Scorecard
	err = ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, lockKey); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (
			SELECT 1 FROM interview_scorecards
			WHERE workspace = $1 AND candidate_uid = $2 AND stage = $3 AND lower(interviewer_email) = lower($4)
		)`, in.CandidateUID, in.Stage, in.InterviewerEmail).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrDuplicateReviewer
		}
		_, err := tx.Exec(ctx, `INSERT INTO interview_scorecards (
			workspace, id, candidate_uid, candidate_name, job_name, stage,
			interviewer_name, interviewer_email, recommendation, overall_score,
			criteria_scores_json, strengths, concerns, summary, submitted_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::jsonb, $12, $13, $14, $15)`,
			id, in.CandidateUID, in.CandidateName, in.JobName, in.Stage,
			in.InterviewerName, in.InterviewerEmail, in.Recommendation, in.OverallScore,
			string(criteriaJSON), in.Strengths, in.Concerns, in.Summary, in.SubmittedAt)
		if err != nil {
			var pqErr *pq.Error
			if errors.As(err, &pqErr) && pqErr.Code == "23505" {
				return ErrDuplicateReviewer
			}
			return err
		}
		out = Scorecard{
			ID:               id,
			CandidateUID:     in.CandidateUID,
			CandidateName:    in.CandidateName,
			JobName:          in.JobName,
			Stage:            in.Stage,
			InterviewerName:  in.InterviewerName,
			InterviewerEmail: in.InterviewerEmail,
			Recommendation:   in.Recommendation,
			OverallScore:     in.OverallScore,
			CriteriaScores:   in.CriteriaScores,
			Strengths:        in.Strengths,
			Concerns:         in.Concerns,
			Summary:          in.Summary,
			SubmittedAt:      in.SubmittedAt,
		}
		return nil
	})
	return out, err
}

// WithStageTransitionLock runs fn inside a transaction holding deterministic
// pg_advisory_xact_lock locks on the job opening (headcount guard) and candidate.
func WithStageTransitionLock(ctx context.Context, ws database.Workspace, jobName, candidateUID string, fn func() error) error {
	jobKey := fmt.Sprintf("job-headcount:%s", strings.TrimSpace(jobName))
	candKey := fmt.Sprintf("candidate-stage:%s", strings.TrimSpace(candidateUID))
	first, second := jobKey, candKey
	if second < first {
		first, second = second, first
	}
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, first); err != nil {
			return err
		}
		if second != first {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, second); err != nil {
				return err
			}
		}
		return fn()
	})
}

// ListByCandidate returns all scorecards for one candidate UID, newest first.
func ListByCandidate(ctx context.Context, ws database.Workspace, candidateUID string) ([]Scorecard, error) {
	return queryScorecards(ctx, ws, `SELECT id, candidate_uid, candidate_name, job_name, stage,
		interviewer_name, interviewer_email, recommendation, overall_score,
		criteria_scores_json, strengths, concerns, summary, submitted_at
		FROM interview_scorecards
		WHERE workspace = $1 AND candidate_uid = $2
		ORDER BY submitted_at DESC, id DESC`, candidateUID)
}

// EscapeLike escapes SQL LIKE/ILIKE wildcard characters using backslash as the escape character.
func EscapeLike(raw string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(raw)
}

// SearchScorecards queries scorecards with optional filters.
func SearchScorecards(ctx context.Context, ws database.Workspace, f SearchFilter) ([]Scorecard, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	pattern := ""
	if q := strings.TrimSpace(f.Query); q != "" {
		pattern = "%" + EscapeLike(q) + "%"
	}
	interviewer := ""
	if v := strings.TrimSpace(f.Interviewer); v != "" {
		interviewer = "%" + EscapeLike(v) + "%"
	}
	return queryScorecards(ctx, ws, `SELECT id, candidate_uid, candidate_name, job_name, stage,
		interviewer_name, interviewer_email, recommendation, overall_score,
		criteria_scores_json, strengths, concerns, summary, submitted_at
		FROM interview_scorecards
		WHERE workspace = $1
		  AND ($2 = '' OR job_name = $2)
		  AND ($3 = '' OR candidate_name = $3)
		  AND ($4 = '' OR recommendation = $4)
		  AND ($5 = '' OR interviewer_name ILIKE $5 ESCAPE '\' OR interviewer_email ILIKE $5 ESCAPE '\')
		  AND ($6 = '' OR strengths ILIKE $6 ESCAPE '\' OR concerns ILIKE $6 ESCAPE '\' OR summary ILIKE $6 ESCAPE '\' OR candidate_name ILIKE $6 ESCAPE '\')
		ORDER BY submitted_at DESC, id DESC
		LIMIT $7`,
		strings.TrimSpace(f.Job),
		strings.TrimSpace(f.Candidate),
		strings.TrimSpace(f.Recommendation),
		interviewer,
		pattern,
		limit,
	)
}

// StatsByCandidate returns aggregated scorecard statistics keyed by candidate UID.
func StatsByCandidate(ctx context.Context, ws database.Workspace) (map[string]CandidateScoreStats, error) {
	rows, err := ws.Query(ctx, `SELECT candidate_uid,
		COUNT(*)::int,
		COALESCE(SUM(overall_score), 0)::bigint,
		COUNT(*) FILTER (WHERE recommendation = 'strong_yes')::int,
		COUNT(*) FILTER (WHERE recommendation IN ('no', 'strong_no'))::int
		FROM interview_scorecards
		WHERE workspace = $1
		GROUP BY candidate_uid`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]CandidateScoreStats{}
	for rows.Next() {
		var uid string
		var st CandidateScoreStats
		if err := rows.Scan(&uid, &st.Count, &st.ScoreSum, &st.StrongYesCount, &st.NoHireCount); err != nil {
			return nil, err
		}
		out[uid] = st
	}
	return out, rows.Err()
}

// StatsForCandidate returns aggregated scorecard statistics for one candidate UID.
func StatsForCandidate(ctx context.Context, ws database.Workspace, candidateUID string) (CandidateScoreStats, error) {
	var st CandidateScoreStats
	err := ws.QueryRow(ctx, `SELECT
		COUNT(*)::int,
		COALESCE(SUM(overall_score), 0)::bigint,
		COUNT(*) FILTER (WHERE recommendation = 'strong_yes')::int,
		COUNT(*) FILTER (WHERE recommendation IN ('no', 'strong_no'))::int
		FROM interview_scorecards
		WHERE workspace = $1 AND candidate_uid = $2`, candidateUID).
		Scan(&st.Count, &st.ScoreSum, &st.StrongYesCount, &st.NoHireCount)
	return st, err
}

// CountsByJob returns scorecard counts keyed by job_name.
func CountsByJob(ctx context.Context, ws database.Workspace) (map[string]int32, error) {
	rows, err := ws.Query(ctx, `SELECT job_name, COUNT(*)::int
		FROM interview_scorecards
		WHERE workspace = $1
		GROUP BY job_name`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[string]int32{}
	for rows.Next() {
		var job string
		var cnt int32
		if err := rows.Scan(&job, &cnt); err != nil {
			return nil, err
		}
		out[job] = cnt
	}
	return out, rows.Err()
}

// CountByJob returns total scorecards linked to one job opening name.
func CountByJob(ctx context.Context, ws database.Workspace, jobName string) (int32, error) {
	var cnt int32
	err := ws.QueryRow(ctx, `SELECT COUNT(*)::int FROM interview_scorecards WHERE workspace = $1 AND job_name = $2`, jobName).Scan(&cnt)
	return cnt, err
}

// DeleteByCandidate removes all interview scorecards for a candidate UID.
func DeleteByCandidate(ctx context.Context, ws database.Workspace, candidateUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM interview_scorecards WHERE workspace = $1 AND candidate_uid = $2`, candidateUID)
	return err
}

// DeleteByJob removes all interview scorecards for a job opening name.
func DeleteByJob(ctx context.Context, ws database.Workspace, jobName string) error {
	_, err := ws.Exec(ctx, `DELETE FROM interview_scorecards WHERE workspace = $1 AND job_name = $2`, jobName)
	return err
}

func queryScorecards(ctx context.Context, ws database.Workspace, statement string, args ...any) ([]Scorecard, error) {
	rows, err := ws.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []Scorecard{}
	for rows.Next() {
		var sc Scorecard
		var rawCriteria []byte
		if err := rows.Scan(
			&sc.ID, &sc.CandidateUID, &sc.CandidateName, &sc.JobName, &sc.Stage,
			&sc.InterviewerName, &sc.InterviewerEmail, &sc.Recommendation, &sc.OverallScore,
			&rawCriteria, &sc.Strengths, &sc.Concerns, &sc.Summary, &sc.SubmittedAt,
		); err != nil {
			return nil, err
		}
		sc.CriteriaScores = map[string]int32{}
		if len(rawCriteria) > 0 {
			_ = json.Unmarshal(rawCriteria, &sc.CriteriaScores)
		}
		sc.SubmittedAt = sc.SubmittedAt.UTC()
		out = append(out, sc)
	}
	return out, rows.Err()
}
