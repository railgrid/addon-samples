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

package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	vendorsv1alpha1 "github.com/railgrid/addon-samples/addons/vendors/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/vendors/assessments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

var (
	errBadInput             = errors.New("bad input")
	errCriticalFindingsOpen = errors.New("critical findings remain open")
	nonDNSChars             = regexp.MustCompile(`[^a-z0-9-]+`)
)

func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "vendors",
			Name:     "start-review",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in startReviewInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, vendorsRes.Resource, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, securityReviewsRes.Resource, "", "create"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := startReviewAction(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleActionError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "securityreviews",
			Name:     "record-assessment",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in recordAssessmentInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, securityReviewsRes.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := recordAssessmentAction(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleActionError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "securityreviews",
			Name:     "complete-review",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in completeReviewInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, securityReviewsRes.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := completeReviewAction(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleActionError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "securityreviews",
			Name:     "update-remediation",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in updateRemediationInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, securityReviewsRes.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := updateRemediationAction(r.Context(), db.Workspace(call.Cluster), call, call.Name, in)
				if err != nil {
					handleActionError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Resource: "securityreviews",
			Name:     "publish-risk-memo",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in PublishRiskMemoInput
				if r.ContentLength > 0 {
					if err := addon.Input(r, &in); err != nil {
						addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
						return
					}
				}
				if err := checkAllowed(r.Context(), call, securityReviewsRes.Resource, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := publishRiskMemoAction(r.Context(), db, call, call.Name, in)
				if err != nil {
					handleActionError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s expects POST, got %s", call.Resource, r.Method))
	return false
}

func handleActionError(w http.ResponseWriter, r *http.Request, err error) {
	handleDomainError(w, r, err)
}

type startReviewInput struct {
	Title         string `json:"title"`
	ReviewType    string `json:"reviewType"`
	ReviewerEmail string `json:"reviewerEmail"`
	TargetDate    string `json:"targetDate"`
	Summary       string `json:"summary"`
}

type recordAssessmentInput struct {
	ControlCode       string `json:"controlCode"`
	Result            string `json:"result"`
	Severity          string `json:"severity"`
	FindingNote       string `json:"findingNote"`
	RemediationDue    string `json:"remediationDue"`
	RemediationStatus string `json:"remediationStatus"`
}

type completeReviewInput struct {
	Status         string `json:"status"`
	Summary        string `json:"summary"`
	ConditionsNote string `json:"conditionsNote"`
	OverrideReason string `json:"overrideReason"`
}

type updateRemediationInput struct {
	ControlCode       string `json:"controlCode"`
	RemediationStatus string `json:"remediationStatus"`
	FindingNote       string `json:"findingNote"`
	RemediationDue    string `json:"remediationDue"`
}

var validReviewTypes = map[string]bool{
	"onboarding": true, "annual": true, "incident": true, "renewal": true,
}

func makeReviewName(vendorName, reviewType string) string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	base := nonDNSChars.ReplaceAllString(strings.ToLower(vendorName+"-"+reviewType), "-")
	base = strings.Trim(base, "-")
	if len(base) > 48 {
		base = strings.Trim(base[:48], "-")
	}
	return fmt.Sprintf("%s-%s", base, hex.EncodeToString(b))
}

func callerIdentity(call addon.Call) string {
	if call.Caller != nil && call.Caller.GetName() != "" {
		return call.Caller.GetName()
	}
	return "system"
}

func startReviewAction(ctx context.Context, ws database.Workspace, call addon.Call, vendorName string, in startReviewInput) (map[string]any, error) {
	vendor, err := getVendor(ctx, call, vendorName)
	if err != nil {
		return nil, err
	}
	revType := strings.ToLower(strings.TrimSpace(in.ReviewType))
	if revType == "" {
		revType = "onboarding"
	}
	if !validReviewTypes[revType] {
		return nil, fmt.Errorf("%w: reviewType must be onboarding, annual, incident, or renewal", errBadInput)
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		label := vendor.Spec.DisplayName
		if label == "" {
			label = vendor.Name
		}
		title = fmt.Sprintf("%s %s security review", label, revType)
	}
	targetDate := strings.TrimSpace(in.TargetDate)
	if targetDate == "" {
		targetDate = time.Now().UTC().Add(14 * 24 * time.Hour).Format("2006-01-02")
	}

	rev := &vendorsv1alpha1.SecurityReview{
		TypeMeta: metav1.TypeMeta{
			APIVersion: vendorsv1alpha1.SchemeGroupVersion.String(),
			Kind:       "SecurityReview",
		},
		ObjectMeta: metav1.ObjectMeta{
			Name: makeReviewName(vendor.Name, revType),
		},
		Spec: vendorsv1alpha1.SecurityReviewSpec{
			VendorRef:     vendor.Name,
			Title:         title,
			ReviewType:    revType,
			ReviewerEmail: strings.TrimSpace(in.ReviewerEmail),
			Status:        "in_progress",
			TargetDate:    targetDate,
			Summary:       strings.TrimSpace(in.Summary),
		},
	}

	created, err := createSecurityReview(ctx, call, rev)
	if err != nil {
		return nil, err
	}

	rows, err := assessments.EnsureDefaultChecklist(ctx, ws, string(created.UID), created.Name, string(vendor.UID), vendor.Name)
	if err != nil {
		return nil, err
	}
	summary := assessments.Summarize(rows)
	created.Status.AssessmentCount = summary.AssessmentCount
	created.Status.PassedCount = summary.PassedCount
	created.Status.FailedCount = summary.FailedCount
	created.Status.NACount = summary.NACount
	created.Status.OpenFindingsCount = summary.OpenFindingsCount
	created.Status.ComplianceBps = summary.ComplianceBps
	_ = updateSecurityReviewStatus(ctx, call, created)

	return map[string]any{
		"review":      created,
		"assessments": rows,
		"summary":     summary,
	}, nil
}

func recordAssessmentAction(ctx context.Context, ws database.Workspace, call addon.Call, reviewName string, in recordAssessmentInput) (map[string]any, error) {
	rev, err := getSecurityReview(ctx, call, reviewName)
	if err != nil {
		return nil, err
	}
	var vendorUID string
	var vendor *vendorsv1alpha1.Vendor
	if rev.Spec.VendorRef != "" {
		if checkAllowed(ctx, call, vendorsRes.Resource, rev.Spec.VendorRef, "get") == nil {
			if v, err := getVendor(ctx, call, rev.Spec.VendorRef); err == nil {
				vendor = v
				vendorUID = string(v.UID)
			}
		}
	}

	row, summary, err := assessments.RecordAssessment(ctx, ws, string(rev.UID), rev.Name, vendorUID, rev.Spec.VendorRef, assessments.RecordInput{
		ControlCode:       in.ControlCode,
		Result:            in.Result,
		Severity:          in.Severity,
		FindingNote:       in.FindingNote,
		RemediationDue:    in.RemediationDue,
		RemediationStatus: in.RemediationStatus,
		AssessedBy:        callerIdentity(call),
	})
	if err != nil {
		return nil, err
	}

	rev.Status.AssessmentCount = summary.AssessmentCount
	rev.Status.PassedCount = summary.PassedCount
	rev.Status.FailedCount = summary.FailedCount
	rev.Status.NACount = summary.NACount
	rev.Status.OpenFindingsCount = summary.OpenFindingsCount
	rev.Status.ComplianceBps = summary.ComplianceBps
	_ = updateSecurityReviewStatus(ctx, call, rev)

	if vendor != nil {
		_ = syncVendorRiskStatus(ctx, ws, call, vendor)
	}

	return map[string]any{
		"assessment": row,
		"summary":    summary,
	}, nil
}

// EvaluateCompleteReviewDecision validates whether a SecurityReview may be
// finalized with the requested status given its current open critical failed
// findings and optional overrideReason.
func EvaluateCompleteReviewDecision(status string, summary assessments.ReviewSummary, overrideReason string) error {
	switch status {
	case "approved", "conditional", "rejected":
	default:
		return fmt.Errorf("%w: status must be approved, conditional, or rejected", errBadInput)
	}
	if status == "approved" && summary.OpenCriticalFailedCount > 0 && strings.TrimSpace(overrideReason) == "" {
		return fmt.Errorf("%w: cannot approve review with %d open critical finding(s); resolve them, choose conditional, or supply an overrideReason", errCriticalFindingsOpen, summary.OpenCriticalFailedCount)
	}
	return nil
}

func completeReviewAction(ctx context.Context, ws database.Workspace, call addon.Call, reviewName string, in completeReviewInput) (map[string]any, error) {
	status := strings.ToLower(strings.TrimSpace(in.Status))
	overrideReason := strings.TrimSpace(in.OverrideReason)

	rev, err := getSecurityReview(ctx, call, reviewName)
	if err != nil {
		return nil, err
	}

	summary, err := assessments.SummarizeReview(ctx, ws, string(rev.UID))
	if err != nil {
		return nil, err
	}
	if err := EvaluateCompleteReviewDecision(status, summary, overrideReason); err != nil {
		return nil, err
	}

	rev.Spec.Status = status
	rev.Spec.CompletedAt = time.Now().UTC().Format(time.RFC3339)
	if s := strings.TrimSpace(in.Summary); s != "" {
		rev.Spec.Summary = s
	}
	note := strings.TrimSpace(in.ConditionsNote)
	if overrideReason != "" {
		if note != "" {
			note = note + " | Override: " + overrideReason
		} else {
			note = "Override: " + overrideReason
		}
	}
	if note != "" {
		rev.Spec.ConditionsNote = note
	}

	updated, err := updateSecurityReview(ctx, call, rev)
	if err != nil {
		return nil, err
	}
	updated.Status.AssessmentCount = summary.AssessmentCount
	updated.Status.PassedCount = summary.PassedCount
	updated.Status.FailedCount = summary.FailedCount
	updated.Status.NACount = summary.NACount
	updated.Status.OpenFindingsCount = summary.OpenFindingsCount
	updated.Status.ComplianceBps = summary.ComplianceBps
	_ = updateSecurityReviewStatus(ctx, call, updated)

	if updated.Spec.VendorRef != "" && checkAllowed(ctx, call, vendorsRes.Resource, updated.Spec.VendorRef, "get") == nil {
		if v, err := getVendor(ctx, call, updated.Spec.VendorRef); err == nil {
			_ = syncVendorRiskStatus(ctx, ws, call, v)
		}
	}

	return map[string]any{
		"review":  updated,
		"summary": summary,
	}, nil
}

func updateRemediationAction(ctx context.Context, ws database.Workspace, call addon.Call, reviewName string, in updateRemediationInput) (map[string]any, error) {
	rev, err := getSecurityReview(ctx, call, reviewName)
	if err != nil {
		return nil, err
	}

	row, summary, err := assessments.UpdateRemediation(ctx, ws, string(rev.UID), assessments.RemediationInput{
		ControlCode:       in.ControlCode,
		RemediationStatus: in.RemediationStatus,
		FindingNote:       in.FindingNote,
		RemediationDue:    in.RemediationDue,
		AssessedBy:        callerIdentity(call),
	})
	if err != nil {
		return nil, err
	}

	rev.Status.AssessmentCount = summary.AssessmentCount
	rev.Status.PassedCount = summary.PassedCount
	rev.Status.FailedCount = summary.FailedCount
	rev.Status.NACount = summary.NACount
	rev.Status.OpenFindingsCount = summary.OpenFindingsCount
	rev.Status.ComplianceBps = summary.ComplianceBps
	_ = updateSecurityReviewStatus(ctx, call, rev)

	if rev.Spec.VendorRef != "" && checkAllowed(ctx, call, vendorsRes.Resource, rev.Spec.VendorRef, "get") == nil {
		if v, err := getVendor(ctx, call, rev.Spec.VendorRef); err == nil {
			_ = syncVendorRiskStatus(ctx, ws, call, v)
		}
	}

	return map[string]any{
		"assessment": row,
		"summary":    summary,
	}, nil
}

func publishRiskMemoAction(ctx context.Context, db *database.DB, call addon.Call, reviewName string, in PublishRiskMemoInput) (WorksuiteRiskMemoResult, error) {
	rev, err := getSecurityReview(ctx, call, reviewName)
	if err != nil {
		return WorksuiteRiskMemoResult{}, err
	}
	var vendor *vendorsv1alpha1.Vendor
	if rev.Spec.VendorRef != "" && checkAllowed(ctx, call, vendorsRes.Resource, rev.Spec.VendorRef, "get") == nil {
		if v, err := getVendor(ctx, call, rev.Spec.VendorRef); err == nil {
			vendor = v
		}
	}
	return publishRiskMemoToWorksuite(ctx, db, call, rev, vendor, in, time.Now().UTC())
}

func syncVendorRiskStatus(ctx context.Context, ws database.Workspace, call addon.Call, vendor *vendorsv1alpha1.Vendor) error {
	rows, err := assessments.ListByVendor(ctx, ws, string(vendor.UID))
	if err != nil {
		return err
	}
	reviews, err := listSecurityReviews(ctx, call)
	if err != nil {
		return err
	}
	var reviewCount int32
	for _, rev := range reviews {
		if rev.Spec.VendorRef == vendor.Name && rev.DeletionTimestamp.IsZero() {
			reviewCount++
		}
	}
	now := time.Now().UTC()
	expiry := assessments.ComputeExpiryStatus(&vendor.Spec, now)
	risk := assessments.ComputeRiskScore(vendor, rows, now)
	var openFindings int32
	for _, a := range rows {
		if a.Result == "fail" && a.RemediationStatus == "open" {
			openFindings++
		}
	}
	vendor.Status.RiskScore = risk.Total
	vendor.Status.ReviewCount = reviewCount
	vendor.Status.OpenFindingsCount = openFindings
	vendor.Status.SOC2ExpiringSoon = expiry.SOC2ExpiringSoon
	vendor.Status.SOC2Expired = expiry.SOC2Expired
	vendor.Status.RenewalSoon = expiry.RenewalSoon
	return updateVendorStatus(ctx, call, vendor)
}

func toUnstructured(obj runtime.Object) (*unstructured.Unstructured, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	return &unstructured.Unstructured{Object: m}, nil
}

func listVendors(ctx context.Context, call addon.Call) ([]vendorsv1alpha1.Vendor, error) {
	ul, err := call.Workspace.Resource(vendorsRes).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]vendorsv1alpha1.Vendor, 0, len(ul.Items))
	for _, item := range ul.Items {
		var v vendorsv1alpha1.Vendor
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func getVendor(ctx context.Context, call addon.Call, name string) (*vendorsv1alpha1.Vendor, error) {
	u, err := call.Workspace.Resource(vendorsRes).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var v vendorsv1alpha1.Vendor
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &v); err != nil {
		return nil, err
	}
	return &v, nil
}

func updateVendorStatus(ctx context.Context, call addon.Call, v *vendorsv1alpha1.Vendor) error {
	u, err := toUnstructured(v)
	if err != nil {
		return err
	}
	_, err = call.Workspace.Resource(vendorsRes).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	return err
}

func listSecurityReviews(ctx context.Context, call addon.Call) ([]vendorsv1alpha1.SecurityReview, error) {
	ul, err := call.Workspace.Resource(securityReviewsRes).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]vendorsv1alpha1.SecurityReview, 0, len(ul.Items))
	for _, item := range ul.Items {
		var rev vendorsv1alpha1.SecurityReview
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &rev); err != nil {
			return nil, err
		}
		out = append(out, rev)
	}
	return out, nil
}

func getSecurityReview(ctx context.Context, call addon.Call, name string) (*vendorsv1alpha1.SecurityReview, error) {
	u, err := call.Workspace.Resource(securityReviewsRes).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var rev vendorsv1alpha1.SecurityReview
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &rev); err != nil {
		return nil, err
	}
	return &rev, nil
}

func createSecurityReview(ctx context.Context, call addon.Call, rev *vendorsv1alpha1.SecurityReview) (*vendorsv1alpha1.SecurityReview, error) {
	u, err := toUnstructured(rev)
	if err != nil {
		return nil, err
	}
	created, err := call.Workspace.Resource(securityReviewsRes).Create(ctx, u, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	var out vendorsv1alpha1.SecurityReview
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(created.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateSecurityReview(ctx context.Context, call addon.Call, rev *vendorsv1alpha1.SecurityReview) (*vendorsv1alpha1.SecurityReview, error) {
	u, err := toUnstructured(rev)
	if err != nil {
		return nil, err
	}
	updated, err := call.Workspace.Resource(securityReviewsRes).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out vendorsv1alpha1.SecurityReview
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateSecurityReviewStatus(ctx context.Context, call addon.Call, rev *vendorsv1alpha1.SecurityReview) error {
	u, err := toUnstructured(rev)
	if err != nil {
		return err
	}
	_, err = call.Workspace.Resource(securityReviewsRes).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	return err
}
