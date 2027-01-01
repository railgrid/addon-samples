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

package assessments

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// ErrNotFound is returned when an assessment row does not exist.
var ErrNotFound = errors.New("assessment not found")

// ErrInvalidInput is returned when an assessment or remediation input violates domain rules.
var ErrInvalidInput = errors.New("invalid assessment input")

// Assessment is one control questionnaire row stored in vendor_assessments.
type Assessment struct {
	ID                string     `json:"id"`
	ReviewUID         string     `json:"reviewUid"`
	ReviewName        string     `json:"reviewName"`
	VendorUID         string     `json:"vendorUid"`
	VendorName        string     `json:"vendorName"`
	ControlCode       string     `json:"controlCode"`
	Domain            string     `json:"domain"`
	Question          string     `json:"question"`
	Result            string     `json:"result"`
	Severity          string     `json:"severity"`
	FindingNote       string     `json:"findingNote"`
	RemediationDue    string     `json:"remediationDue"`
	RemediationStatus string     `json:"remediationStatus"`
	AssessedBy        string     `json:"assessedBy"`
	AssessedAt        *time.Time `json:"assessedAt,omitempty"`
}

// ReviewSummary aggregates checklist results for a SecurityReview.
type ReviewSummary struct {
	AssessmentCount         int32 `json:"assessmentCount"`
	PassedCount             int32 `json:"passedCount"`
	FailedCount             int32 `json:"failedCount"`
	NACount                 int32 `json:"naCount"`
	PendingCount            int32 `json:"pendingCount"`
	OpenFindingsCount       int32 `json:"openFindingsCount"`
	OpenCriticalFailedCount int32 `json:"openCriticalFailedCount"`
	ComplianceBps           int64 `json:"complianceBps"`
}

// RecordInput describes an update to one control item in a SecurityReview.
type RecordInput struct {
	ControlCode       string
	Result            string
	Severity          string
	FindingNote       string
	RemediationDue    string
	RemediationStatus string
	AssessedBy        string
}

// RemediationInput transitions a failed finding's remediation state.
type RemediationInput struct {
	ControlCode       string
	RemediationStatus string
	FindingNote       string
	RemediationDue    string
	AssessedBy        string
}

var validResults = map[string]bool{"pending": true, "pass": true, "fail": true, "na": true}
var validSeverities = map[string]bool{"critical": true, "high": true, "medium": true, "low": true}
var validRemediations = map[string]bool{"none": true, "open": true, "mitigated": true, "accepted": true}

// Summarize computes aggregate counts and exact basis-point compliance from a
// list of assessments.
func Summarize(rows []Assessment) ReviewSummary {
	var s ReviewSummary
	for _, a := range rows {
		s.AssessmentCount++
		switch a.Result {
		case "pass":
			s.PassedCount++
		case "fail":
			s.FailedCount++
			if a.RemediationStatus == "open" {
				s.OpenFindingsCount++
				if a.Severity == "critical" {
					s.OpenCriticalFailedCount++
				}
			}
		case "na":
			s.NACount++
		default:
			s.PendingCount++
		}
	}
	s.ComplianceBps = ComputeComplianceBps(int(s.PassedCount), int(s.FailedCount))
	return s
}

func newID(reviewUID, controlCode string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	prefix := reviewUID
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	return fmt.Sprintf("asmt-%s-%s-%s", prefix, strings.ToLower(controlCode), hex.EncodeToString(b))
}

func acquireReviewLock(ctx context.Context, tx *database.Tx, reviewUID string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))`, reviewUID)
	return err
}

// EnsureDefaultChecklist atomically seeds the 8 default control rows for a
// SecurityReview under a workspace+review Postgres advisory lock.
func EnsureDefaultChecklist(ctx context.Context, ws database.Workspace, reviewUID, reviewName, vendorUID, vendorName string) ([]Assessment, error) {
	if reviewUID == "" {
		return nil, fmt.Errorf("%w: reviewUID is required", ErrInvalidInput)
	}
	var out []Assessment
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := acquireReviewLock(ctx, tx, reviewUID); err != nil {
			return err
		}
		for _, tpl := range DefaultControls() {
			_, err := tx.Exec(ctx, `INSERT INTO vendor_assessments (
				workspace, id, review_uid, review_name, vendor_uid, vendor_name,
				control_code, domain, question, result, severity, remediation_status
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'pending', $10, 'none')
			ON CONFLICT (workspace, review_uid, control_code) DO NOTHING`,
				newID(reviewUID, tpl.Code), reviewUID, reviewName, vendorUID, vendorName,
				tpl.Code, tpl.Domain, tpl.Question, tpl.Severity,
			)
			if err != nil {
				return err
			}
		}
		var err error
		out, err = queryTx(ctx, tx, selectCols+` WHERE workspace = $1 AND review_uid = $2 ORDER BY control_code`, reviewUID)
		return err
	})
	return out, err
}

// RecordAssessment updates one control checklist row under an advisory lock,
// enforcing valid result/severity/remediation combinations, and returns the
// updated row plus recomputed ReviewSummary.
func RecordAssessment(ctx context.Context, ws database.Workspace, reviewUID, reviewName, vendorUID, vendorName string, in RecordInput) (Assessment, ReviewSummary, error) {
	code := strings.ToUpper(strings.TrimSpace(in.ControlCode))
	res := strings.ToLower(strings.TrimSpace(in.Result))
	if code == "" {
		return Assessment{}, ReviewSummary{}, fmt.Errorf("%w: controlCode is required", ErrInvalidInput)
	}
	if !validResults[res] {
		return Assessment{}, ReviewSummary{}, fmt.Errorf("%w: result must be pending, pass, fail, or na", ErrInvalidInput)
	}
	sev := strings.ToLower(strings.TrimSpace(in.Severity))
	if sev != "" && !validSeverities[sev] {
		return Assessment{}, ReviewSummary{}, fmt.Errorf("%w: severity must be critical, high, medium, or low", ErrInvalidInput)
	}
	remStatus := strings.ToLower(strings.TrimSpace(in.RemediationStatus))
	if remStatus != "" && !validRemediations[remStatus] {
		return Assessment{}, ReviewSummary{}, fmt.Errorf("%w: remediationStatus must be none, open, mitigated, or accepted", ErrInvalidInput)
	}
	switch res {
	case "fail":
		if remStatus == "" || remStatus == "none" {
			remStatus = "open"
		}
	default:
		remStatus = "none"
	}

	var updated Assessment
	var summary ReviewSummary
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := acquireReviewLock(ctx, tx, reviewUID); err != nil {
			return err
		}
		// Ensure the default controls exist if called before reconciler ran.
		for _, tpl := range DefaultControls() {
			_, err := tx.Exec(ctx, `INSERT INTO vendor_assessments (
				workspace, id, review_uid, review_name, vendor_uid, vendor_name,
				control_code, domain, question, result, severity, remediation_status
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'pending', $10, 'none')
			ON CONFLICT (workspace, review_uid, control_code) DO NOTHING`,
				newID(reviewUID, tpl.Code), reviewUID, reviewName, vendorUID, vendorName,
				tpl.Code, tpl.Domain, tpl.Question, tpl.Severity,
			)
			if err != nil {
				return err
			}
		}

		now := time.Now().UTC()
		rows, err := queryTx(ctx, tx, `UPDATE vendor_assessments
			SET result = $4,
				severity = CASE WHEN $5 = '' THEN severity ELSE $5 END,
				finding_note = $6,
				remediation_due = $7,
				remediation_status = $8,
				assessed_by = $9,
				assessed_at = $10,
				review_name = CASE WHEN $11 = '' THEN review_name ELSE $11 END,
				vendor_uid = CASE WHEN $12 = '' THEN vendor_uid ELSE $12 END,
				vendor_name = CASE WHEN $13 = '' THEN vendor_name ELSE $13 END
			WHERE workspace = $1 AND review_uid = $2 AND control_code = $3
			RETURNING `+rawCols,
			reviewUID, code, res, sev,
			strings.TrimSpace(in.FindingNote),
			strings.TrimSpace(in.RemediationDue),
			remStatus,
			strings.TrimSpace(in.AssessedBy),
			now,
			reviewName, vendorUID, vendorName,
		)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return fmt.Errorf("%w: control %s in review %s", ErrNotFound, code, reviewName)
		}
		updated = rows[0]

		all, err := queryTx(ctx, tx, selectCols+` WHERE workspace = $1 AND review_uid = $2 ORDER BY control_code`, reviewUID)
		if err != nil {
			return err
		}
		summary = Summarize(all)
		return nil
	})
	return updated, summary, err
}

// UpdateRemediation transitions a failed control finding's remediation status
// to open, mitigated, or accepted under an advisory lock.
func UpdateRemediation(ctx context.Context, ws database.Workspace, reviewUID string, in RemediationInput) (Assessment, ReviewSummary, error) {
	code := strings.ToUpper(strings.TrimSpace(in.ControlCode))
	status := strings.ToLower(strings.TrimSpace(in.RemediationStatus))
	if code == "" {
		return Assessment{}, ReviewSummary{}, fmt.Errorf("%w: controlCode is required", ErrInvalidInput)
	}
	if status != "open" && status != "mitigated" && status != "accepted" {
		return Assessment{}, ReviewSummary{}, fmt.Errorf("%w: remediationStatus must be open, mitigated, or accepted", ErrInvalidInput)
	}

	var updated Assessment
	var summary ReviewSummary
	err := ws.Tx(ctx, func(tx *database.Tx) error {
		if err := acquireReviewLock(ctx, tx, reviewUID); err != nil {
			return err
		}
		existing, err := queryTx(ctx, tx, selectCols+` WHERE workspace = $1 AND review_uid = $2 AND control_code = $3`, reviewUID, code)
		if err != nil {
			return err
		}
		if len(existing) == 0 {
			return fmt.Errorf("%w: control %s", ErrNotFound, code)
		}
		if existing[0].Result != "fail" {
			return fmt.Errorf("%w: remediation can only be updated on failed controls (current result: %s)", ErrInvalidInput, existing[0].Result)
		}

		now := time.Now().UTC()
		rows, err := queryTx(ctx, tx, `UPDATE vendor_assessments
			SET remediation_status = $4,
				finding_note = CASE WHEN $5 = '' THEN finding_note ELSE $5 END,
				remediation_due = CASE WHEN $6 = '' THEN remediation_due ELSE $6 END,
				assessed_by = CASE WHEN $7 = '' THEN assessed_by ELSE $7 END,
				assessed_at = $8
			WHERE workspace = $1 AND review_uid = $2 AND control_code = $3
			RETURNING `+rawCols,
			reviewUID, code, status,
			strings.TrimSpace(in.FindingNote),
			strings.TrimSpace(in.RemediationDue),
			strings.TrimSpace(in.AssessedBy),
			now,
		)
		if err != nil {
			return err
		}
		updated = rows[0]

		all, err := queryTx(ctx, tx, selectCols+` WHERE workspace = $1 AND review_uid = $2 ORDER BY control_code`, reviewUID)
		if err != nil {
			return err
		}
		summary = Summarize(all)
		return nil
	})
	return updated, summary, err
}

// ListByReview returns all control rows for a SecurityReview ordered by control_code.
func ListByReview(ctx context.Context, ws database.Workspace, reviewUID string) ([]Assessment, error) {
	return queryWS(ctx, ws, selectCols+` WHERE workspace = $1 AND review_uid = $2 ORDER BY control_code`, reviewUID)
}

// ListByVendor returns all control rows belonging to a Vendor.
func ListByVendor(ctx context.Context, ws database.Workspace, vendorUID string) ([]Assessment, error) {
	return queryWS(ctx, ws, selectCols+` WHERE workspace = $1 AND vendor_uid = $2 ORDER BY review_name, control_code`, vendorUID)
}

// ListOpenFindings returns all failed controls with remediation_status='open'.
// If vendorUID is non-empty, results are scoped to that vendor.
func ListOpenFindings(ctx context.Context, ws database.Workspace, vendorUID string) ([]Assessment, error) {
	if vendorUID == "" {
		return queryWS(ctx, ws, selectCols+` WHERE workspace = $1 AND result = 'fail' AND remediation_status = 'open'
			ORDER BY CASE severity WHEN 'critical' THEN 1 WHEN 'high' THEN 2 WHEN 'medium' THEN 3 ELSE 4 END, vendor_name, control_code`)
	}
	return queryWS(ctx, ws, selectCols+` WHERE workspace = $1 AND vendor_uid = $2 AND result = 'fail' AND remediation_status = 'open'
		ORDER BY CASE severity WHEN 'critical' THEN 1 WHEN 'high' THEN 2 WHEN 'medium' THEN 3 ELSE 4 END, review_name, control_code`, vendorUID)
}

// ListAll returns all assessment rows for the workspace.
func ListAll(ctx context.Context, ws database.Workspace) ([]Assessment, error) {
	return queryWS(ctx, ws, selectCols+` WHERE workspace = $1 ORDER BY vendor_name, review_name, control_code`)
}

// SummarizeReview computes ReviewSummary for a SecurityReview.
func SummarizeReview(ctx context.Context, ws database.Workspace, reviewUID string) (ReviewSummary, error) {
	rows, err := ListByReview(ctx, ws, reviewUID)
	if err != nil {
		return ReviewSummary{}, err
	}
	return Summarize(rows), nil
}

// DeleteByReview removes all assessment rows owned by a SecurityReview UID.
func DeleteByReview(ctx context.Context, ws database.Workspace, reviewUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM vendor_assessments WHERE workspace = $1 AND review_uid = $2`, reviewUID)
	return err
}

// DeleteByVendor removes all assessment rows associated with a Vendor UID.
func DeleteByVendor(ctx context.Context, ws database.Workspace, vendorUID string) error {
	_, err := ws.Exec(ctx, `DELETE FROM vendor_assessments WHERE workspace = $1 AND vendor_uid = $2`, vendorUID)
	return err
}

const rawCols = `id, review_uid, review_name, vendor_uid, vendor_name,
	control_code, domain, question, result, severity,
	finding_note, remediation_due, remediation_status, assessed_by, assessed_at`

const selectCols = `SELECT ` + rawCols + ` FROM vendor_assessments`

func scanRows(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}) ([]Assessment, error) {
	out := []Assessment{}
	for rows.Next() {
		var a Assessment
		var assessedAt sql.NullTime
		if err := rows.Scan(
			&a.ID, &a.ReviewUID, &a.ReviewName, &a.VendorUID, &a.VendorName,
			&a.ControlCode, &a.Domain, &a.Question, &a.Result, &a.Severity,
			&a.FindingNote, &a.RemediationDue, &a.RemediationStatus, &a.AssessedBy, &assessedAt,
		); err != nil {
			return nil, err
		}
		if assessedAt.Valid {
			t := assessedAt.Time.UTC()
			a.AssessedAt = &t
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func queryWS(ctx context.Context, ws database.Workspace, statement string, args ...any) ([]Assessment, error) {
	rows, err := ws.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanRows(rows)
}

func queryTx(ctx context.Context, tx *database.Tx, statement string, args ...any) ([]Assessment, error) {
	rows, err := tx.Query(ctx, statement, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	return scanRows(rows)
}
