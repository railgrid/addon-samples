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
	"errors"
	"fmt"
	"net/http"
	"sort"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/klog/v2"

	vendorsv1alpha1 "github.com/railgrid/addon-samples/addons/vendors/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/vendors/assessments"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, vendorsRes.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, securityReviewsRes.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := buildOverview(r.Context(), db.Workspace(call.Cluster), call, time.Now().UTC())
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, vendorsRes.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, probeIntegrations(r.Context(), call))
			},
		},
		{
			Name: "vendor-detail",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if call.Name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "vendor name is required: GET .../vendor-detail/<name>")
					return
				}
				if err := checkAllowed(r.Context(), call, vendorsRes.Resource, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, securityReviewsRes.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := buildVendorDetail(r.Context(), db.Workspace(call.Cluster), call, call.Name, time.Now().UTC())
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "review-detail",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if call.Name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "security review name is required: GET .../review-detail/<name>")
					return
				}
				if err := checkAllowed(r.Context(), call, securityReviewsRes.Resource, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := buildReviewDetail(r.Context(), db.Workspace(call.Cluster), call, call.Name, time.Now().UTC())
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "export",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, vendorsRes.Resource, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				vendors, err := listVendors(r.Context(), call)
				if err != nil {
					handleDomainError(w, r, err)
					return
				}
				allRows, err := assessments.ListAll(r.Context(), db.Workspace(call.Cluster))
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				byVendor := groupAssessmentsByVendor(allRows)
				now := time.Now().UTC()
				scores := make(map[string]assessments.RiskBreakdown, len(vendors))
				for i := range vendors {
					v := &vendors[i]
					scores[v.Name] = assessments.ComputeRiskScore(v, byVendor[string(v.UID)], now)
				}
				csvBytes, err := assessments.FormatVendorsCSV(vendors, scores)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				w.Header().Set("Content-Type", "text/csv; charset=utf-8")
				w.Header().Set("Content-Disposition", `attachment; filename="vendors-export.csv"`)
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(csvBytes)
			},
		},
	}
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

var checkResourceAccess = func(ctx context.Context, call addon.Call, attrs authorizationv1.ResourceAttributes) (bool, error) {
	return call.Allowed(ctx, attrs)
}

func checkAllowed(ctx context.Context, call addon.Call, resource, name, verb string) error {
	allowed, err := checkResourceAccess(ctx, call, authorizationv1.ResourceAttributes{
		Group:    vendorsv1alpha1.GroupName,
		Version:  vendorsv1alpha1.Version,
		Resource: resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s %s: %w", verb, resource, err)
	}
	if !allowed {
		return errors.New("you may not " + verb + " " + resource + " in this workspace")
	}
	return nil
}

func handleDomainError(w http.ResponseWriter, r *http.Request, err error) {
	var vcErr *verbcall.Error
	if errors.As(err, &vcErr) && vcErr != nil {
		status := vcErr.Status
		code := vcErr.Code
		if code == "" {
			code = "UpstreamError"
		}
		switch status {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden,
			http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusConflict, http.StatusUnprocessableEntity:
			addon.Fail(w, status, code, vcErr.Error())
		default:
			addon.Fail(w, http.StatusBadGateway, code, vcErr.Error())
		}
		return
	}
	switch {
	case errors.Is(err, errBadInput), errors.Is(err, assessments.ErrInvalidInput),
		apierrors.IsInvalid(err), apierrors.IsBadRequest(err):
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
	case apierrors.IsUnauthorized(err):
		addon.Fail(w, http.StatusUnauthorized, "Unauthorized", err.Error())
	case apierrors.IsForbidden(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	case apierrors.IsNotFound(err), errors.Is(err, assessments.ErrNotFound):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsConflict(err), errors.Is(err, errCriticalFindingsOpen):
		code := "Conflict"
		if errors.Is(err, errCriticalFindingsOpen) {
			code = "CriticalFindingsOpen"
		}
		addon.Fail(w, http.StatusConflict, code, err.Error())
	case apierrors.IsMethodNotSupported(err):
		addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", err.Error())
	default:
		databaseFailed(w, r, err)
	}
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The add-on request failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}

type vendorOverviewRow struct {
	Vendor            vendorsv1alpha1.Vendor    `json:"vendor"`
	RiskScore         int32                     `json:"riskScore"`
	ComputedTier      string                    `json:"computedTier"`
	ReviewCount       int                       `json:"reviewCount"`
	OpenFindingsCount int                       `json:"openFindingsCount"`
	Expiry            assessments.ExpiryStatus  `json:"expiry"`
	RiskBreakdown     assessments.RiskBreakdown `json:"riskBreakdown"`
}

func groupAssessmentsByVendor(rows []assessments.Assessment) map[string][]assessments.Assessment {
	out := make(map[string][]assessments.Assessment)
	for _, a := range rows {
		out[a.VendorUID] = append(out[a.VendorUID], a)
	}
	return out
}

func groupAssessmentsByReview(rows []assessments.Assessment) map[string][]assessments.Assessment {
	out := make(map[string][]assessments.Assessment)
	for _, a := range rows {
		out[a.ReviewUID] = append(out[a.ReviewUID], a)
	}
	return out
}

func buildOverview(ctx context.Context, ws database.Workspace, call addon.Call, now time.Time) (map[string]any, error) {
	vendors, err := listVendors(ctx, call)
	if err != nil {
		return nil, err
	}
	reviews, err := listSecurityReviews(ctx, call)
	if err != nil {
		return nil, err
	}
	allRows, err := assessments.ListAll(ctx, ws)
	if err != nil {
		return nil, err
	}
	byVendor := groupAssessmentsByVendor(allRows)
	reviewCounts := map[string]int{}
	for _, rev := range reviews {
		if rev.DeletionTimestamp.IsZero() {
			reviewCounts[rev.Spec.VendorRef]++
		}
	}

	spend := assessments.ComputeSpendRollups(vendors)
	watchlist := assessments.BuildWatchlist(vendors, now, assessments.ExpiringSoonDays)
	posture := assessments.ComputeCompliancePosture(vendors, now)

	var highRiskCount, criticalRiskCount, openFindingsCount, openCriticalFindingsCount int
	var expiringComplianceCount, expiredComplianceCount int
	var scoreSum int64

	enriched := make([]vendorOverviewRow, 0, len(vendors))
	for i := range vendors {
		v := vendors[i]
		vRows := byVendor[string(v.UID)]
		expiry := assessments.ComputeExpiryStatus(&v.Spec, now)
		rb := assessments.ComputeRiskScore(&v, vRows, now)
		var openCount int
		for _, a := range vRows {
			if a.Result == "fail" && a.RemediationStatus == "open" {
				openCount++
				openFindingsCount++
				if a.Severity == "critical" {
					openCriticalFindingsCount++
				}
			}
		}
		if rb.Total >= 70 || v.Spec.RiskTier == "critical" {
			criticalRiskCount++
		} else if rb.Total >= 45 || v.Spec.RiskTier == "high" {
			highRiskCount++
		}
		if expiry.SOC2Expired || expiry.DPAExpired {
			expiredComplianceCount++
		} else if expiry.SOC2ExpiringSoon || expiry.DPAExpiringSoon {
			expiringComplianceCount++
		}
		scoreSum += int64(rb.Total)
		enriched = append(enriched, vendorOverviewRow{
			Vendor:            v,
			RiskScore:         rb.Total,
			ComputedTier:      rb.Tier,
			ReviewCount:       reviewCounts[v.Name],
			OpenFindingsCount: openCount,
			Expiry:            expiry,
			RiskBreakdown:     rb,
		})
	}
	sort.Slice(enriched, func(i, j int) bool {
		if enriched[i].RiskScore != enriched[j].RiskScore {
			return enriched[i].RiskScore > enriched[j].RiskScore
		}
		return enriched[i].Vendor.Spec.AnnualSpendCents > enriched[j].Vendor.Spec.AnnualSpendCents
	})

	var avgRiskScore int64
	if len(vendors) > 0 {
		avgRiskScore = scoreSum / int64(len(vendors))
	}

	sort.Slice(reviews, func(i, j int) bool {
		return reviews[i].CreationTimestamp.After(reviews[j].CreationTimestamp.Time)
	})

	return map[string]any{
		"kpis": map[string]any{
			"totalVendors":              len(vendors),
			"totalAnnualSpendCents":     spend.TotalAnnualSpendCents,
			"totalMonthlySpendCents":    spend.TotalMonthlySpendCents,
			"criticalRiskCount":         criticalRiskCount,
			"highRiskCount":             highRiskCount,
			"expiringComplianceCount":   expiringComplianceCount,
			"expiredComplianceCount":    expiredComplianceCount,
			"openFindingsCount":         openFindingsCount,
			"openCriticalFindingsCount": openCriticalFindingsCount,
			"averageRiskScore":          avgRiskScore,
			"reviewCount":               len(reviews),
		},
		"spend":             spend,
		"compliancePosture": posture,
		"vendors":           enriched,
		"watchlist":         watchlist,
		"reviews":           reviews,
	}, nil
}

func buildVendorDetail(ctx context.Context, ws database.Workspace, call addon.Call, name string, now time.Time) (map[string]any, error) {
	vendor, err := getVendor(ctx, call, name)
	if err != nil {
		return nil, err
	}
	allReviews, err := listSecurityReviews(ctx, call)
	if err != nil {
		return nil, err
	}
	rows, err := assessments.ListByVendor(ctx, ws, string(vendor.UID))
	if err != nil {
		return nil, err
	}
	byReview := groupAssessmentsByReview(rows)

	type reviewRow struct {
		Review  vendorsv1alpha1.SecurityReview `json:"review"`
		Summary assessments.ReviewSummary      `json:"summary"`
	}
	vendorReviews := []reviewRow{}
	for _, rev := range allReviews {
		if rev.Spec.VendorRef == vendor.Name && rev.DeletionTimestamp.IsZero() {
			vendorReviews = append(vendorReviews, reviewRow{
				Review:  rev,
				Summary: assessments.Summarize(byReview[string(rev.UID)]),
			})
		}
	}
	sort.Slice(vendorReviews, func(i, j int) bool {
		return vendorReviews[i].Review.CreationTimestamp.After(vendorReviews[j].Review.CreationTimestamp.Time)
	})

	openFindings := []assessments.Assessment{}
	for _, a := range rows {
		if a.Result == "fail" && a.RemediationStatus == "open" {
			openFindings = append(openFindings, a)
		}
	}

	expiry := assessments.ComputeExpiryStatus(&vendor.Spec, now)
	risk := assessments.ComputeRiskScore(vendor, rows, now)

	return map[string]any{
		"vendor":        vendor,
		"riskBreakdown": risk,
		"expiry":        expiry,
		"reviews":       vendorReviews,
		"openFindings":  openFindings,
		"findingsCount": len(openFindings),
	}, nil
}

func buildReviewDetail(ctx context.Context, ws database.Workspace, call addon.Call, name string, now time.Time) (map[string]any, error) {
	rev, err := getSecurityReview(ctx, call, name)
	if err != nil {
		return nil, err
	}
	var vendor *vendorsv1alpha1.Vendor
	if rev.Spec.VendorRef != "" {
		if err := checkAllowed(ctx, call, vendorsRes.Resource, rev.Spec.VendorRef, "get"); err == nil {
			if v, err := getVendor(ctx, call, rev.Spec.VendorRef); err == nil {
				vendor = v
			}
		}
	}

	rows, err := assessments.ListByReview(ctx, ws, string(rev.UID))
	if err != nil {
		return nil, err
	}
	// If checklist rows haven't been seeded yet by the reconciler, seed atomically now.
	if len(rows) == 0 {
		var vendorUID string
		if vendor != nil {
			vendorUID = string(vendor.UID)
		}
		rows, err = assessments.EnsureDefaultChecklist(ctx, ws, string(rev.UID), rev.Name, vendorUID, rev.Spec.VendorRef)
		if err != nil {
			return nil, err
		}
	}
	summary := assessments.Summarize(rows)
	var riskBreakdown *assessments.RiskBreakdown
	if vendor != nil {
		vendorRows, err := assessments.ListByVendor(ctx, ws, string(vendor.UID))
		if err == nil {
			rb := assessments.ComputeRiskScore(vendor, vendorRows, now)
			riskBreakdown = &rb
		}
	}

	return map[string]any{
		"review":        rev,
		"vendor":        vendor,
		"assessments":   rows,
		"summary":       summary,
		"riskBreakdown": riskBreakdown,
	}, nil
}
