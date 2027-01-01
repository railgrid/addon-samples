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

// Package expenses implements the expenses add-on's domain rules (integer-cents
// math, policy violation evaluation, workflow state machine, RFC-4180 CSV
// export) and every SQL statement executed against PostgreSQL. Every database
// operation runs through database.Workspace so $1 is always the logical cluster.
package expenses

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	expensesv1alpha1 "github.com/railgrid/addon-samples/addons/expenses/apis/v1alpha1"
)

// ErrNotFound indicates a requested expense item does not exist in the workspace.
var ErrNotFound = errors.New("expense item not found")

// ErrInvalidInput indicates a caller supplied invalid expense item input.
var ErrInvalidInput = errors.New("invalid expense input")

// Item is a persisted expense line item row.
type Item struct {
	ID              string    `json:"id"`
	ReportUID       string    `json:"reportUID"`
	ReportName      string    `json:"reportName"`
	Merchant        string    `json:"merchant"`
	Category        string    `json:"category"`
	AmountCents     int64     `json:"amountCents"`
	Currency        string    `json:"currency"`
	IncurredOn      string    `json:"incurredOn"`
	ReceiptRef      string    `json:"receiptRef"`
	Memo            string    `json:"memo"`
	Reimbursable    bool      `json:"reimbursable"`
	PolicyViolation string    `json:"policyViolation"`
	CreatedAt       time.Time `json:"createdAt"`
}

// NewItem holds validated input for inserting a line item.
type NewItem struct {
	ID           string
	ReportUID    string
	ReportName   string
	Merchant     string
	Category     string
	AmountCents  int64
	Currency     string
	IncurredOn   string // YYYY-MM-DD
	ReceiptRef   string
	Memo         string
	Reimbursable bool
}

// AuditEntry is an immutable audit log record tied to an ExpenseReport.
type AuditEntry struct {
	ID          string    `json:"id"`
	ReportUID   string    `json:"reportUID"`
	ReportName  string    `json:"reportName"`
	Actor       string    `json:"actor"`
	Action      string    `json:"action"`
	Detail      string    `json:"detail"`
	AmountCents int64     `json:"amountCents"`
	CreatedAt   time.Time `json:"createdAt"`
}

// ReportTotals is the aggregated ledger summary for a single ExpenseReport.
type ReportTotals struct {
	ItemCount            int32
	TotalCents           int64
	PolicyViolationCount int32
	ReimbursableCents    int64
}

// ItemFilter scopes ListItems queries.
type ItemFilter struct {
	ReportUID      string
	Category       string
	ViolationsOnly bool
	Limit          int
}

// CategorySpend aggregates line-item spend for a category.
type CategorySpend struct {
	Category       string `json:"category"`
	TotalCents     int64  `json:"totalCents"`
	ItemCount      int32  `json:"itemCount"`
	ViolationCount int32  `json:"violationCount"`
	SharePct       int32  `json:"sharePct"`
}

// ComplianceSummary breaks down workspace-wide policy compliance across line items.
type ComplianceSummary struct {
	TotalItems              int32 `json:"totalItems"`
	CompliantItems          int32 `json:"compliantItems"`
	ViolatingItems          int32 `json:"violatingItems"`
	CompliancePct           int32 `json:"compliancePct"`
	MissingReceiptCount     int32 `json:"missingReceiptCount"`
	OverLimitCount          int32 `json:"overLimitCount"`
	DisallowedCategoryCount int32 `json:"disallowedCategoryCount"`
}

// DepartmentSpend aggregates report spend for a department.
type DepartmentSpend struct {
	Department         string `json:"department"`
	ReportCount        int32  `json:"reportCount"`
	TotalCents         int64  `json:"totalCents"`
	ApprovedSpendCents int64  `json:"approvedSpendCents"`
}

// PolicyBudgetBar captures budget utilization for one ExpensePolicy.
type PolicyBudgetBar struct {
	Name                 string `json:"name"`
	DisplayName          string `json:"displayName"`
	Currency             string `json:"currency"`
	MonthlyBudgetCents   int64  `json:"monthlyBudgetCents"`
	ApprovedSpendCents   int64  `json:"approvedSpendCents"`
	BudgetUtilizationPct int32  `json:"budgetUtilizationPct"`
	ReportCount          int32  `json:"reportCount"`
	PendingCount         int32  `json:"pendingCount"`
}

// ReportSnapshot is a compact view of an ExpenseReport for overview/summary responses.
type ReportSnapshot struct {
	Name                 string `json:"name"`
	UID                  string `json:"uid"`
	Title                string `json:"title"`
	EmployeeEmail        string `json:"employeeEmail"`
	Department           string `json:"department"`
	PolicyRef            string `json:"policyRef"`
	State                string `json:"state"`
	Currency             string `json:"currency"`
	ItemCount            int32  `json:"itemCount"`
	TotalCents           int64  `json:"totalCents"`
	ReimbursableCents    int64  `json:"reimbursableCents"`
	PolicyViolationCount int32  `json:"policyViolationCount"`
	SubmittedAt          string `json:"submittedAt,omitempty"`
	ApprovedAt           string `json:"approvedAt,omitempty"`
	ReimbursedAt         string `json:"reimbursedAt,omitempty"`
}

// Overview is returned by GET /overview.
type Overview struct {
	TotalReports         int32             `json:"totalReports"`
	PendingApprovals     int32             `json:"pendingApprovals"`
	TotalSpendCents      int64             `json:"totalSpendCents"`
	ApprovedSpendCents   int64             `json:"approvedSpendCents"`
	ReimbursedSpendCents int64             `json:"reimbursedSpendCents"`
	PolicyViolations     int32             `json:"policyViolations"`
	Compliance           ComplianceSummary `json:"compliance"`
	MonthlyByCategory    []CategorySpend   `json:"monthlyByCategory"`
	PolicyBudgets        []PolicyBudgetBar `json:"policyBudgets"`
	RecentReports        []ReportSnapshot  `json:"recentReports"`
}

// Summary is returned by GET /summary.
type Summary struct {
	TotalSpendCents      int64             `json:"totalSpendCents"`
	ApprovedSpendCents   int64             `json:"approvedSpendCents"`
	ReimbursedSpendCents int64             `json:"reimbursedSpendCents"`
	Compliance           ComplianceSummary `json:"compliance"`
	ByDepartment         []DepartmentSpend `json:"byDepartment"`
	ByCategory           []CategorySpend   `json:"byCategory"`
	AuditTrail           []AuditEntry      `json:"auditTrail"`
}

// PolicyAggregation holds report counts and spend derived for one ExpensePolicy.
type PolicyAggregation struct {
	ReportCount          int32
	PendingCount         int32
	ApprovedSpendCents   int64
	BudgetUtilizationPct int32
}

// NewID generates a random 12-byte hex identifier.
func NewID(prefix string) string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}

// NormalizeCurrency uppercases a currency code and defaults empty to USD.
func NormalizeCurrency(c string) string {
	c = strings.ToUpper(strings.TrimSpace(c))
	if len(c) != 3 {
		return "USD"
	}
	return c
}

// NormalizeState defaults an empty report state to draft.
func NormalizeState(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return expensesv1alpha1.StateDraft
	}
	return s
}

// FormatCents formats integer minor units (e.g. 12345 -> "123.45") without floating point math.
func FormatCents(cents int64) string {
	neg := cents < 0
	if neg {
		cents = -cents
	}
	whole := cents / 100
	frac := cents % 100
	if neg {
		return fmt.Sprintf("-%d.%02d", whole, frac)
	}
	return fmt.Sprintf("%d.%02d", whole, frac)
}

// BudgetUtilizationPct returns spent / budget as a whole percentage clamped to 0..100.
// Integer-only math guarantees a single 0..100 scale with no floating-point drift.
func BudgetUtilizationPct(spentCents, budgetCents int64) int32 {
	if budgetCents <= 0 || spentCents <= 0 {
		return 0
	}
	if spentCents >= budgetCents {
		return 100
	}
	// Round half up: (spent * 100 + budget/2) / budget, guarded against overflow.
	pct := (spentCents*100 + budgetCents/2) / budgetCents
	if pct > 100 {
		return 100
	}
	if pct < 0 {
		return 0
	}
	return int32(pct)
}

// ValidTransition validates lifecycle transitions between ExpenseReport states.
func ValidTransition(from, to string) bool {
	from = NormalizeState(from)
	to = NormalizeState(to)
	switch from {
	case expensesv1alpha1.StateDraft:
		return to == expensesv1alpha1.StateSubmitted
	case expensesv1alpha1.StateSubmitted:
		return to == expensesv1alpha1.StateApproved || to == expensesv1alpha1.StateRejected
	case expensesv1alpha1.StateApproved:
		return to == expensesv1alpha1.StateReimbursed
	case expensesv1alpha1.StateRejected:
		return to == expensesv1alpha1.StateDraft || to == expensesv1alpha1.StateSubmitted
	default:
		return false
	}
}

// EvaluatePolicy checks a line item against the policy's rules and returns
// a semicolon-separated explanation of violations, or empty string if compliant.
func EvaluatePolicy(policy *expensesv1alpha1.ExpensePolicy, item NewItem) string {
	if policy == nil {
		return ""
	}
	var reasons []string
	spec := policy.Spec

	if len(spec.Categories) > 0 {
		want := strings.ToLower(strings.TrimSpace(item.Category))
		allowed := false
		for _, c := range spec.Categories {
			if strings.ToLower(strings.TrimSpace(c)) == want {
				allowed = true
				break
			}
		}
		if !allowed {
			reasons = append(reasons, fmt.Sprintf("category %q not allowed by policy %s", item.Category, policy.Name))
		}
	}

	if spec.MaxItemAmountCents > 0 && item.AmountCents > spec.MaxItemAmountCents {
		cur := NormalizeCurrency(item.Currency)
		reasons = append(reasons, fmt.Sprintf("amount %s %s exceeds max %s %s", cur, FormatCents(item.AmountCents), cur, FormatCents(spec.MaxItemAmountCents)))
	}

	if spec.ReceiptRequiredOverCents > 0 && item.AmountCents > spec.ReceiptRequiredOverCents && strings.TrimSpace(item.ReceiptRef) == "" {
		cur := NormalizeCurrency(item.Currency)
		reasons = append(reasons, fmt.Sprintf("receipt required over %s %s", cur, FormatCents(spec.ReceiptRequiredOverCents)))
	}

	return strings.Join(reasons, "; ")
}

// CanAutoApprove returns true when the policy allows automatic approval for a
// submitted report with zero violations and total within the threshold.
func CanAutoApprove(policy *expensesv1alpha1.ExpensePolicy, totalCents int64, violationCount int32) bool {
	if policy == nil {
		return false
	}
	if policy.Spec.AutoApproveUnderCents <= 0 {
		return false
	}
	if violationCount > 0 || totalCents <= 0 {
		return false
	}
	return totalCents <= policy.Spec.AutoApproveUnderCents
}

// AggregatePolicy computes report counts, pending approvals, approved/reimbursed
// spend, and budget utilization percentage for a single ExpensePolicy.
func AggregatePolicy(policy *expensesv1alpha1.ExpensePolicy, reports []expensesv1alpha1.ExpenseReport) PolicyAggregation {
	var agg PolicyAggregation
	for i := range reports {
		r := &reports[i]
		if r.Spec.PolicyRef != policy.Name {
			continue
		}
		agg.ReportCount++
		state := NormalizeState(r.Spec.State)
		switch state {
		case expensesv1alpha1.StateSubmitted:
			agg.PendingCount++
		case expensesv1alpha1.StateApproved, expensesv1alpha1.StateReimbursed:
			agg.ApprovedSpendCents += r.Status.TotalCents
		}
	}
	agg.BudgetUtilizationPct = BudgetUtilizationPct(agg.ApprovedSpendCents, policy.Spec.MonthlyBudgetCents)
	return agg
}

// EscapeLike escapes SQL LIKE/ILIKE wildcard characters (\\, %, _) for literal substring matching.
func EscapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// CSVSafeCell guards against spreadsheet formula injection (CWE-1236) by
// prefixing cells that start with =, +, -, @, tab, CR, or LF (including after
// leading whitespace) with a single quote.
func CSVSafeCell(s string) string {
	if s == "" {
		return ""
	}
	first := s[0]
	if first == '=' || first == '+' || first == '-' || first == '@' || first == '\t' || first == '\r' || first == '\n' {
		return "'" + s
	}
	trimmed := strings.TrimLeft(s, " \t\r\n")
	if trimmed != "" && trimmed != s {
		tf := trimmed[0]
		if tf == '=' || tf == '+' || tf == '-' || tf == '@' {
			return "'" + s
		}
	}
	return s
}

// ExportItemsCSV renders expense items in formula-safe RFC-4180 CSV format.
func ExportItemsCSV(items []Item) string {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{
		"id",
		"report_name",
		"report_uid",
		"incurred_on",
		"merchant",
		"category",
		"amount_cents",
		"amount",
		"currency",
		"reimbursable",
		"receipt_ref",
		"memo",
		"policy_violation",
		"created_at",
	})
	for _, it := range items {
		_ = w.Write([]string{
			CSVSafeCell(it.ID),
			CSVSafeCell(it.ReportName),
			CSVSafeCell(it.ReportUID),
			CSVSafeCell(it.IncurredOn),
			CSVSafeCell(it.Merchant),
			CSVSafeCell(it.Category),
			strconv.FormatInt(it.AmountCents, 10),
			FormatCents(it.AmountCents),
			CSVSafeCell(it.Currency),
			strconv.FormatBool(it.Reimbursable),
			CSVSafeCell(it.ReceiptRef),
			CSVSafeCell(it.Memo),
			CSVSafeCell(it.PolicyViolation),
			it.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
	w.Flush()
	return buf.String()
}

// ValidateIncurredOn checks that date is YYYY-MM-DD, returning today (UTC) if empty.
func ValidateIncurredOn(dateStr string) (string, error) {
	dateStr = strings.TrimSpace(dateStr)
	if dateStr == "" {
		return time.Now().UTC().Format("2006-01-02"), nil
	}
	t, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return "", fmt.Errorf("incurredOn must be YYYY-MM-DD (got %q)", dateStr)
	}
	return t.Format("2006-01-02"), nil
}

// AddItem inserts a new expense line item into the workspace ledger.
func AddItem(ctx context.Context, ws database.Workspace, in NewItem, policy *expensesv1alpha1.ExpensePolicy) (Item, error) {
	if strings.TrimSpace(in.ReportUID) == "" || strings.TrimSpace(in.ReportName) == "" {
		return Item{}, fmt.Errorf("%w: report UID and name are required", ErrInvalidInput)
	}
	if strings.TrimSpace(in.Merchant) == "" {
		return Item{}, fmt.Errorf("%w: merchant is required", ErrInvalidInput)
	}
	if strings.TrimSpace(in.Category) == "" {
		return Item{}, fmt.Errorf("%w: category is required", ErrInvalidInput)
	}
	if in.AmountCents <= 0 {
		return Item{}, fmt.Errorf("%w: amountCents must be positive", ErrInvalidInput)
	}
	incurredOn, err := ValidateIncurredOn(in.IncurredOn)
	if err != nil {
		return Item{}, fmt.Errorf("%w: %v", ErrInvalidInput, err)
	}
	in.IncurredOn = incurredOn
	in.Currency = NormalizeCurrency(in.Currency)
	in.Merchant = strings.TrimSpace(in.Merchant)
	in.Category = strings.TrimSpace(in.Category)
	in.ReceiptRef = strings.TrimSpace(in.ReceiptRef)
	in.Memo = strings.TrimSpace(in.Memo)
	if in.ID == "" {
		in.ID = NewID("item")
	}
	violation := EvaluatePolicy(policy, in)

	var out Item
	var incurred time.Time
	err = ws.QueryRow(ctx, `
		INSERT INTO expense_items (
			workspace, id, report_uid, report_name, merchant, category,
			amount_cents, currency, incurred_on, receipt_ref, memo, reimbursable, policy_violation
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::date, $10, $11, $12, $13)
		RETURNING id, report_uid, report_name, merchant, category, amount_cents, currency,
		          incurred_on, receipt_ref, memo, reimbursable, policy_violation, created_at`,
		in.ID, in.ReportUID, in.ReportName, in.Merchant, in.Category,
		in.AmountCents, in.Currency, in.IncurredOn, in.ReceiptRef, in.Memo, in.Reimbursable, violation,
	).Scan(
		&out.ID, &out.ReportUID, &out.ReportName, &out.Merchant, &out.Category,
		&out.AmountCents, &out.Currency, &incurred, &out.ReceiptRef, &out.Memo,
		&out.Reimbursable, &out.PolicyViolation, &out.CreatedAt,
	)
	if err != nil {
		return Item{}, err
	}
	out.IncurredOn = incurred.UTC().Format("2006-01-02")
	out.CreatedAt = out.CreatedAt.UTC()
	return out, nil
}

// GetItem fetches a single line item by ID within the workspace.
func GetItem(ctx context.Context, ws database.Workspace, id string) (Item, error) {
	var out Item
	var incurred time.Time
	err := ws.QueryRow(ctx, `
		SELECT id, report_uid, report_name, merchant, category, amount_cents, currency,
		       incurred_on, receipt_ref, memo, reimbursable, policy_violation, created_at
		FROM expense_items
		WHERE workspace = $1 AND id = $2`,
		id,
	).Scan(
		&out.ID, &out.ReportUID, &out.ReportName, &out.Merchant, &out.Category,
		&out.AmountCents, &out.Currency, &incurred, &out.ReceiptRef, &out.Memo,
		&out.Reimbursable, &out.PolicyViolation, &out.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, err
	}
	out.IncurredOn = incurred.UTC().Format("2006-01-02")
	out.CreatedAt = out.CreatedAt.UTC()
	return out, nil
}

// DeleteItem deletes a line item belonging to reportUID in the workspace and
// returns the deleted item.
func DeleteItem(ctx context.Context, ws database.Workspace, reportUID, id string) (Item, error) {
	var out Item
	var incurred time.Time
	err := ws.QueryRow(ctx, `
		DELETE FROM expense_items
		WHERE workspace = $1 AND report_uid = $2 AND id = $3
		RETURNING id, report_uid, report_name, merchant, category, amount_cents, currency,
		          incurred_on, receipt_ref, memo, reimbursable, policy_violation, created_at`,
		reportUID, id,
	).Scan(
		&out.ID, &out.ReportUID, &out.ReportName, &out.Merchant, &out.Category,
		&out.AmountCents, &out.Currency, &incurred, &out.ReceiptRef, &out.Memo,
		&out.Reimbursable, &out.PolicyViolation, &out.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, err
	}
	out.IncurredOn = incurred.UTC().Format("2006-01-02")
	out.CreatedAt = out.CreatedAt.UTC()
	return out, nil
}

// ListItems queries expense line items scoped by workspace and optional filters.
func ListItems(ctx context.Context, ws database.Workspace, f ItemFilter) ([]Item, error) {
	limit := f.Limit
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := ws.Query(ctx, `
		SELECT id, report_uid, report_name, merchant, category, amount_cents, currency,
		       incurred_on, receipt_ref, memo, reimbursable, policy_violation, created_at
		FROM expense_items
		WHERE workspace = $1
		  AND ($2 = '' OR report_uid = $2)
		  AND ($3 = '' OR lower(category) = lower($3))
		  AND (NOT $4 OR policy_violation <> '')
		ORDER BY incurred_on DESC, created_at DESC
		LIMIT $5`,
		strings.TrimSpace(f.ReportUID),
		strings.TrimSpace(f.Category),
		f.ViolationsOnly,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Item{}
	for rows.Next() {
		var it Item
		var incurred time.Time
		if err := rows.Scan(
			&it.ID, &it.ReportUID, &it.ReportName, &it.Merchant, &it.Category,
			&it.AmountCents, &it.Currency, &incurred, &it.ReceiptRef, &it.Memo,
			&it.Reimbursable, &it.PolicyViolation, &it.CreatedAt,
		); err != nil {
			return nil, err
		}
		it.IncurredOn = incurred.UTC().Format("2006-01-02")
		it.CreatedAt = it.CreatedAt.UTC()
		out = append(out, it)
	}
	return out, rows.Err()
}

// ListReportItems returns all line items for a single report.
func ListReportItems(ctx context.Context, ws database.Workspace, reportUID string) ([]Item, error) {
	return ListItems(ctx, ws, ItemFilter{ReportUID: reportUID, Limit: 1000})
}

// ReevaluateReportItems recomputes policy_violation for all items on a report
// using the current ExpensePolicy (or clearing violations if policy is nil).
func ReevaluateReportItems(ctx context.Context, ws database.Workspace, reportUID string, policy *expensesv1alpha1.ExpensePolicy) error {
	items, err := ListReportItems(ctx, ws, reportUID)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		return nil
	}
	return ws.Tx(ctx, func(tx *database.Tx) error {
		for _, it := range items {
			violation := EvaluatePolicy(policy, NewItem{
				Category:    it.Category,
				AmountCents: it.AmountCents,
				Currency:    it.Currency,
				ReceiptRef:  it.ReceiptRef,
			})
			if violation == it.PolicyViolation {
				continue
			}
			if _, err := tx.Exec(ctx, `
				UPDATE expense_items
				SET policy_violation = $3
				WHERE workspace = $1 AND id = $2`,
				it.ID, violation,
			); err != nil {
				return err
			}
		}
		return nil
	})
}

// ComputeReportTotals aggregates item count, total cents, violation count, and
// reimbursable cents for one report in PostgreSQL using integer arithmetic.
func ComputeReportTotals(ctx context.Context, ws database.Workspace, reportUID string) (ReportTotals, error) {
	var t ReportTotals
	err := ws.QueryRow(ctx, `
		SELECT
			COUNT(*)::int,
			COALESCE(SUM(amount_cents), 0)::bigint,
			COALESCE(SUM(CASE WHEN policy_violation <> '' THEN 1 ELSE 0 END), 0)::int,
			COALESCE(SUM(CASE WHEN reimbursable THEN amount_cents ELSE 0 END), 0)::bigint
		FROM expense_items
		WHERE workspace = $1 AND report_uid = $2`,
		reportUID,
	).Scan(&t.ItemCount, &t.TotalCents, &t.PolicyViolationCount, &t.ReimbursableCents)
	return t, err
}

// AppendAudit inserts an immutable audit log record for an ExpenseReport.
func AppendAudit(ctx context.Context, ws database.Workspace, reportUID, reportName, actor, action, detail string, amountCents int64) (AuditEntry, error) {
	id := NewID("aud")
	if strings.TrimSpace(actor) == "" {
		actor = "system"
	}
	var out AuditEntry
	err := ws.QueryRow(ctx, `
		INSERT INTO expense_audit_log (
			workspace, id, report_uid, report_name, actor, action, detail, amount_cents
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		RETURNING id, report_uid, report_name, actor, action, detail, amount_cents, created_at`,
		id, reportUID, reportName, strings.TrimSpace(actor), strings.TrimSpace(action), strings.TrimSpace(detail), amountCents,
	).Scan(
		&out.ID, &out.ReportUID, &out.ReportName, &out.Actor, &out.Action, &out.Detail, &out.AmountCents, &out.CreatedAt,
	)
	if err != nil {
		return AuditEntry{}, err
	}
	out.CreatedAt = out.CreatedAt.UTC()
	return out, nil
}

// ListAudit returns audit trail rows for a report (or workspace-wide if reportUID is empty).
func ListAudit(ctx context.Context, ws database.Workspace, reportUID string, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := ws.Query(ctx, `
		SELECT id, report_uid, report_name, actor, action, detail, amount_cents, created_at
		FROM expense_audit_log
		WHERE workspace = $1
		  AND ($2 = '' OR report_uid = $2)
		ORDER BY created_at DESC
		LIMIT $3`,
		strings.TrimSpace(reportUID), limit,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []AuditEntry{}
	for rows.Next() {
		var a AuditEntry
		if err := rows.Scan(
			&a.ID, &a.ReportUID, &a.ReportName, &a.Actor, &a.Action, &a.Detail, &a.AmountCents, &a.CreatedAt,
		); err != nil {
			return nil, err
		}
		a.CreatedAt = a.CreatedAt.UTC()
		out = append(out, a)
	}
	return out, rows.Err()
}

// DeleteReportRows deletes all expense_items and expense_audit_log rows owned
// by reportUID in a single transaction. Called by the finalizer before releasing
// a deleted ExpenseReport.
func DeleteReportRows(ctx context.Context, ws database.Workspace, reportUID string) error {
	return ws.Tx(ctx, func(tx *database.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM expense_items WHERE workspace = $1 AND report_uid = $2`, reportUID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM expense_audit_log WHERE workspace = $1 AND report_uid = $2`, reportUID); err != nil {
			return err
		}
		return nil
	})
}

// SpendByCategory aggregates spend and violation counts for all items in the workspace
// (optionally since a date YYYY-MM-DD).
func SpendByCategory(ctx context.Context, ws database.Workspace, sinceDate string) ([]CategorySpend, error) {
	rows, err := ws.Query(ctx, `
		SELECT
			category,
			COALESCE(SUM(amount_cents), 0)::bigint AS total_cents,
			COUNT(*)::int AS item_count,
			COALESCE(SUM(CASE WHEN policy_violation <> '' THEN 1 ELSE 0 END), 0)::int AS violation_count
		FROM expense_items
		WHERE workspace = $1
		  AND ($2 = '' OR incurred_on >= $2::date)
		GROUP BY category
		ORDER BY total_cents DESC, category ASC`,
		strings.TrimSpace(sinceDate),
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []CategorySpend{}
	var grandTotal int64
	for rows.Next() {
		var c CategorySpend
		if err := rows.Scan(&c.Category, &c.TotalCents, &c.ItemCount, &c.ViolationCount); err != nil {
			return nil, err
		}
		grandTotal += c.TotalCents
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if grandTotal > 0 {
		for i := range out {
			out[i].SharePct = BudgetUtilizationPct(out[i].TotalCents, grandTotal)
		}
	}
	return out, nil
}

// ComputeCompliance summarizes policy compliance across all items in the workspace.
func ComputeCompliance(ctx context.Context, ws database.Workspace) (ComplianceSummary, error) {
	var c ComplianceSummary
	err := ws.QueryRow(ctx, `
		SELECT
			COUNT(*)::int AS total_items,
			COALESCE(SUM(CASE WHEN policy_violation = '' THEN 1 ELSE 0 END), 0)::int AS compliant_items,
			COALESCE(SUM(CASE WHEN policy_violation <> '' THEN 1 ELSE 0 END), 0)::int AS violating_items,
			COALESCE(SUM(CASE WHEN policy_violation ILIKE '%receipt required%' THEN 1 ELSE 0 END), 0)::int AS missing_receipt,
			COALESCE(SUM(CASE WHEN policy_violation ILIKE '%exceeds max%' THEN 1 ELSE 0 END), 0)::int AS over_limit,
			COALESCE(SUM(CASE WHEN policy_violation ILIKE '%not allowed by policy%' THEN 1 ELSE 0 END), 0)::int AS disallowed_cat
		FROM expense_items
		WHERE workspace = $1`,
	).Scan(
		&c.TotalItems,
		&c.CompliantItems,
		&c.ViolatingItems,
		&c.MissingReceiptCount,
		&c.OverLimitCount,
		&c.DisallowedCategoryCount,
	)
	if err != nil {
		return ComplianceSummary{}, err
	}
	if c.TotalItems == 0 {
		c.CompliancePct = 100
	} else {
		c.CompliancePct = BudgetUtilizationPct(int64(c.CompliantItems), int64(c.TotalItems))
	}
	return c, nil
}

// BuildOverview computes workspace-wide KPIs, compliance rollup, category breakdown, policy budget bars, and recent reports.
func BuildOverview(
	ctx context.Context,
	ws database.Workspace,
	reports []expensesv1alpha1.ExpenseReport,
	policies []expensesv1alpha1.ExpensePolicy,
) (Overview, error) {
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).Format("2006-01-02")

	monthlyByCat, err := SpendByCategory(ctx, ws, monthStart)
	if err != nil {
		return Overview{}, err
	}
	// If no items incurred in the current calendar month yet, fall back to all-time so dashboards remain informative.
	if len(monthlyByCat) == 0 {
		monthlyByCat, err = SpendByCategory(ctx, ws, "")
		if err != nil {
			return Overview{}, err
		}
	}
	compliance, err := ComputeCompliance(ctx, ws)
	if err != nil {
		return Overview{}, err
	}

	ov := Overview{
		TotalReports:      int32(len(reports)),
		Compliance:        compliance,
		MonthlyByCategory: monthlyByCat,
		PolicyBudgets:     make([]PolicyBudgetBar, 0, len(policies)),
		RecentReports:     make([]ReportSnapshot, 0, len(reports)),
	}

	sorted := make([]expensesv1alpha1.ExpenseReport, len(reports))
	copy(sorted, reports)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].CreationTimestamp.Time.After(sorted[j].CreationTimestamp.Time)
	})

	for i := range sorted {
		r := &sorted[i]
		state := NormalizeState(r.Spec.State)
		ov.TotalSpendCents += r.Status.TotalCents
		ov.PolicyViolations += r.Status.PolicyViolationCount
		switch state {
		case expensesv1alpha1.StateSubmitted:
			ov.PendingApprovals++
		case expensesv1alpha1.StateApproved:
			ov.ApprovedSpendCents += r.Status.TotalCents
		case expensesv1alpha1.StateReimbursed:
			ov.ApprovedSpendCents += r.Status.TotalCents
			ov.ReimbursedSpendCents += r.Status.TotalCents
		}
		if len(ov.RecentReports) < 10 {
			ov.RecentReports = append(ov.RecentReports, snapshotReport(r))
		}
	}

	for i := range policies {
		p := &policies[i]
		agg := AggregatePolicy(p, reports)
		ov.PolicyBudgets = append(ov.PolicyBudgets, PolicyBudgetBar{
			Name:                 p.Name,
			DisplayName:          p.Spec.DisplayName,
			Currency:             NormalizeCurrency(p.Spec.Currency),
			MonthlyBudgetCents:   p.Spec.MonthlyBudgetCents,
			ApprovedSpendCents:   agg.ApprovedSpendCents,
			BudgetUtilizationPct: agg.BudgetUtilizationPct,
			ReportCount:          agg.ReportCount,
			PendingCount:         agg.PendingCount,
		})
	}
	return ov, nil
}

// BuildSummary computes department spend, category spend, and recent audit entries.
func BuildSummary(
	ctx context.Context,
	ws database.Workspace,
	reports []expensesv1alpha1.ExpenseReport,
	reportUID string,
) (Summary, error) {
	byCat, err := SpendByCategory(ctx, ws, "")
	if err != nil {
		return Summary{}, err
	}
	audit, err := ListAudit(ctx, ws, reportUID, 100)
	if err != nil {
		return Summary{}, err
	}
	compliance, err := ComputeCompliance(ctx, ws)
	if err != nil {
		return Summary{}, err
	}

	deptMap := map[string]*DepartmentSpend{}
	sum := Summary{
		Compliance: compliance,
		ByCategory: byCat,
		AuditTrail: audit,
	}
	for i := range reports {
		r := &reports[i]
		dept := strings.TrimSpace(r.Spec.Department)
		if dept == "" {
			dept = "Unassigned"
		}
		ds, ok := deptMap[dept]
		if !ok {
			ds = &DepartmentSpend{Department: dept}
			deptMap[dept] = ds
		}
		ds.ReportCount++
		ds.TotalCents += r.Status.TotalCents
		sum.TotalSpendCents += r.Status.TotalCents

		state := NormalizeState(r.Spec.State)
		if state == expensesv1alpha1.StateApproved || state == expensesv1alpha1.StateReimbursed {
			ds.ApprovedSpendCents += r.Status.TotalCents
			sum.ApprovedSpendCents += r.Status.TotalCents
		}
		if state == expensesv1alpha1.StateReimbursed {
			sum.ReimbursedSpendCents += r.Status.TotalCents
		}
	}

	byDept := make([]DepartmentSpend, 0, len(deptMap))
	for _, ds := range deptMap {
		byDept = append(byDept, *ds)
	}
	sort.Slice(byDept, func(i, j int) bool {
		if byDept[i].TotalCents != byDept[j].TotalCents {
			return byDept[i].TotalCents > byDept[j].TotalCents
		}
		return byDept[i].Department < byDept[j].Department
	})
	sum.ByDepartment = byDept
	return sum, nil
}

func snapshotReport(r *expensesv1alpha1.ExpenseReport) ReportSnapshot {
	return ReportSnapshot{
		Name:                 r.Name,
		UID:                  string(r.UID),
		Title:                r.Spec.Title,
		EmployeeEmail:        r.Spec.EmployeeEmail,
		Department:           r.Spec.Department,
		PolicyRef:            r.Spec.PolicyRef,
		State:                NormalizeState(r.Spec.State),
		Currency:             NormalizeCurrency(r.Spec.Currency),
		ItemCount:            r.Status.ItemCount,
		TotalCents:           r.Status.TotalCents,
		ReimbursableCents:    r.Status.ReimbursableCents,
		PolicyViolationCount: r.Status.PolicyViolationCount,
		SubmittedAt:          r.Spec.SubmittedAt,
		ApprovedAt:           r.Spec.ApprovedAt,
		ReimbursedAt:         r.Spec.ReimbursedAt,
	}
}

// BuildAuditPacketMarkdown renders a structured audit packet ready to publish
// into Worksuite Documents (or download/copy locally when Worksuite is absent).
func BuildAuditPacketMarkdown(
	report *expensesv1alpha1.ExpenseReport,
	policy *expensesv1alpha1.ExpensePolicy,
	items []Item,
	audit []AuditEntry,
) string {
	var b strings.Builder
	cur := NormalizeCurrency(report.Spec.Currency)
	state := NormalizeState(report.Spec.State)
	var totalCents, reimbursableCents int64
	var violationCount int
	for _, it := range items {
		totalCents += it.AmountCents
		if it.Reimbursable {
			reimbursableCents += it.AmountCents
		}
		if strings.TrimSpace(it.PolicyViolation) != "" {
			violationCount++
		}
	}

	escapeMD := func(s string) string {
		s = strings.ReplaceAll(s, "\r\n", " ")
		s = strings.ReplaceAll(s, "\n", " ")
		s = strings.ReplaceAll(s, "|", `\|`)
		return strings.TrimSpace(s)
	}

	title := strings.TrimSpace(report.Spec.Title)
	if title == "" {
		title = report.Name
	}

	fmt.Fprintf(&b, "# Expense Audit Packet: %s\n\n", escapeMD(title))
	fmt.Fprintf(&b, "- **Report Name:** `%s`\n", report.Name)
	fmt.Fprintf(&b, "- **Status:** `%s`\n", state)
	fmt.Fprintf(&b, "- **Employee:** %s\n", escapeMD(report.Spec.EmployeeEmail))
	if dept := strings.TrimSpace(report.Spec.Department); dept != "" {
		fmt.Fprintf(&b, "- **Department:** %s\n", escapeMD(dept))
	}
	if policy != nil {
		label := strings.TrimSpace(policy.Spec.DisplayName)
		if label == "" {
			label = policy.Name
		}
		fmt.Fprintf(&b, "- **Policy:** %s (`%s`)\n", escapeMD(label), policy.Name)
	} else if strings.TrimSpace(report.Spec.PolicyRef) != "" {
		fmt.Fprintf(&b, "- **Policy:** `%s`\n", report.Spec.PolicyRef)
	}
	fmt.Fprintf(&b, "- **Total Spend:** %s %s (%d items)\n", cur, FormatCents(totalCents), len(items))
	fmt.Fprintf(&b, "- **Reimbursable Total:** %s %s\n", cur, FormatCents(reimbursableCents))
	fmt.Fprintf(&b, "- **Policy Violations:** %d\n", violationCount)
	if report.Spec.SubmittedAt != "" {
		fmt.Fprintf(&b, "- **Submitted At:** %s\n", report.Spec.SubmittedAt)
	}
	if report.Spec.ApprovedBy != "" {
		fmt.Fprintf(&b, "- **Approved By:** %s (%s)\n", escapeMD(report.Spec.ApprovedBy), report.Spec.ApprovedAt)
	}
	if report.Spec.ReimbursedAt != "" {
		fmt.Fprintf(&b, "- **Reimbursed At:** %s\n", report.Spec.ReimbursedAt)
	}
	if report.Spec.RejectionReason != "" {
		fmt.Fprintf(&b, "- **Rejection Reason:** %s\n", escapeMD(report.Spec.RejectionReason))
	}
	if notes := strings.TrimSpace(report.Spec.Notes); notes != "" {
		fmt.Fprintf(&b, "\n## Business Justification\n\n%s\n", notes)
	}

	b.WriteString("\n## Policy Compliance Summary\n\n")
	if violationCount == 0 {
		b.WriteString("All recorded line items satisfy the governing policy rules.\n")
	} else {
		fmt.Fprintf(&b, "**%d flagged line item(s)** require reviewer sign-off:\n\n", violationCount)
		for _, it := range items {
			if strings.TrimSpace(it.PolicyViolation) == "" {
				continue
			}
			fmt.Fprintf(&b, "- **%s** (%s, %s %s): %s\n",
				escapeMD(it.Merchant),
				it.IncurredOn,
				it.Currency,
				FormatCents(it.AmountCents),
				escapeMD(it.PolicyViolation),
			)
		}
	}

	b.WriteString("\n## Itemized Ledger\n\n")
	if len(items) == 0 {
		b.WriteString("No line items recorded.\n")
	} else {
		b.WriteString("| Date | Merchant | Category | Receipt | Reimbursable | Amount | Policy Status |\n")
		b.WriteString("| --- | --- | --- | --- | --- | ---: | --- |\n")
		for _, it := range items {
			rcpt := strings.TrimSpace(it.ReceiptRef)
			if rcpt == "" {
				rcpt = "Missing"
			}
			reimb := "Yes"
			if !it.Reimbursable {
				reimb = "No"
			}
			pStatus := "Compliant"
			if strings.TrimSpace(it.PolicyViolation) != "" {
				pStatus = "Flagged: " + escapeMD(it.PolicyViolation)
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s %s | %s |\n",
				it.IncurredOn,
				escapeMD(it.Merchant),
				escapeMD(it.Category),
				escapeMD(rcpt),
				reimb,
				it.Currency,
				FormatCents(it.AmountCents),
				pStatus,
			)
		}
	}

	b.WriteString("\n## Immutable Audit Trail\n\n")
	if len(audit) == 0 {
		b.WriteString("No audit events recorded.\n")
	} else {
		b.WriteString("| Timestamp (UTC) | Action | Actor | Detail |\n")
		b.WriteString("| --- | --- | --- | --- |\n")
		for _, ev := range audit {
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n",
				ev.CreatedAt.UTC().Format(time.RFC3339),
				escapeMD(ev.Action),
				escapeMD(ev.Actor),
				escapeMD(ev.Detail),
			)
		}
	}

	return b.String()
}
