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
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/klog/v2"

	assetsv1alpha1 "github.com/railgrid/addon-samples/addons/assets/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/assets/assets"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

var (
	assetsGVR     = assetsv1alpha1.SchemeGroupVersion.WithResource("assets")
	categoriesGVR = assetsv1alpha1.SchemeGroupVersion.WithResource("assetcategories")
)

// checkAllowed asks kcp whether the caller holds verb on gvr (optionally named).
func checkAllowed(ctx context.Context, call addon.Call, gvr schema.GroupVersionResource, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group: gvr.Group, Version: gvr.Version, Resource: gvr.Resource, Name: name, Verb: verb,
	})
	if err != nil {
		return fmt.Errorf("authorization check failed for %s %s: %w", verb, gvr.Resource, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, gvr.Resource)
	}
	return nil
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func onlyPOST(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("verb requires POST, got %s", r.Method))
	return false
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "database operation failed")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}

func listAssets(ctx context.Context, ws dynamic.Interface) ([]assetsv1alpha1.Asset, error) {
	uList, err := ws.Resource(assetsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]assetsv1alpha1.Asset, 0, len(uList.Items))
	for _, item := range uList.Items {
		var a assetsv1alpha1.Asset
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func getAsset(ctx context.Context, ws dynamic.Interface, name string) (*assetsv1alpha1.Asset, *unstructured.Unstructured, error) {
	u, err := ws.Resource(assetsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, nil, err
	}
	var a assetsv1alpha1.Asset
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &a); err != nil {
		return nil, nil, err
	}
	return &a, u, nil
}

func listCategories(ctx context.Context, ws dynamic.Interface) ([]assetsv1alpha1.AssetCategory, error) {
	uList, err := ws.Resource(categoriesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]assetsv1alpha1.AssetCategory, 0, len(uList.Items))
	for _, item := range uList.Items {
		var c assetsv1alpha1.AssetCategory
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func categoryMap(cats []assetsv1alpha1.AssetCategory) map[string]assetsv1alpha1.AssetCategory {
	m := make(map[string]assetsv1alpha1.AssetCategory, len(cats))
	for _, c := range cats {
		m[c.Name] = c
	}
	return m
}

func patchAssetSpecAndStatus(ctx context.Context, ws dynamic.Interface, name string, newState *string, newAssignedTo *string, counts *assets.AssetCounts, bookValue *int64, expSoon, expired *bool) error {
	u, err := ws.Resource(assetsGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if newState != nil || newAssignedTo != nil {
		if newState != nil {
			if err := unstructured.SetNestedField(u.Object, *newState, "spec", "state"); err != nil {
				return err
			}
		}
		if newAssignedTo != nil {
			if err := unstructured.SetNestedField(u.Object, *newAssignedTo, "spec", "assignedTo"); err != nil {
				return err
			}
		}
		u, err = ws.Resource(assetsGVR).Update(ctx, u, metav1.UpdateOptions{})
		if err != nil {
			return err
		}
	}
	if counts != nil {
		if err := unstructured.SetNestedField(u.Object, int64(counts.SeatsUsed), "status", "seatsUsed"); err != nil {
			return err
		}
		if err := unstructured.SetNestedField(u.Object, int64(counts.AssignmentCount), "status", "assignmentCount"); err != nil {
			return err
		}
		if err := unstructured.SetNestedField(u.Object, int64(counts.MaintenanceCount), "status", "maintenanceCount"); err != nil {
			return err
		}
	}
	if bookValue != nil {
		if err := unstructured.SetNestedField(u.Object, *bookValue, "status", "bookValueCents"); err != nil {
			return err
		}
	}
	if expSoon != nil {
		if err := unstructured.SetNestedField(u.Object, *expSoon, "status", "warrantyExpiringSoon"); err != nil {
			return err
		}
	}
	if expired != nil {
		if err := unstructured.SetNestedField(u.Object, *expired, "status", "warrantyExpired"); err != nil {
			return err
		}
	}
	_, err = ws.Resource(assetsGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	return err
}

func parseOptionalTime(raw string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	t, ok := assets.ParseFlexDate(raw)
	if !ok {
		return nil, fmt.Errorf("invalid date %q (use YYYY-MM-DD or RFC 3339)", raw)
	}
	return &t, nil
}

// --- Shared domain operations used by both verbs and MCP tools ---

type checkoutReq struct {
	AssigneeName  string `json:"assigneeName"`
	AssigneeEmail string `json:"assigneeEmail"`
	Department    string `json:"department"`
	SeatCount     int32  `json:"seatCount"`
	DueReturnAt   string `json:"dueReturnAt"`
	Note          string `json:"note"`
}

func performCheckout(ctx context.Context, db *database.DB, call addon.Call, name string, req checkoutReq) (map[string]any, int, string, error) {
	asset, _, err := getAsset(ctx, call.Workspace, name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("asset %q not found", name)
		}
		return nil, http.StatusInternalServerError, "KubeError", err
	}
	if asset.Spec.State == assetsv1alpha1.AssetStateRetired {
		return nil, http.StatusConflict, "AssetRetired", fmt.Errorf("cannot check out retired asset %q", name)
	}
	due, err := parseOptionalTime(req.DueReturnAt)
	if err != nil {
		return nil, http.StatusBadRequest, "BadInput", err
	}
	totalSeats := asset.Spec.TotalSeats
	if totalSeats <= 0 {
		totalSeats = 1
	}
	asg, counts, err := assets.Checkout(ctx, db.Workspace(call.Cluster), assets.CheckoutInput{
		AssetUID:      string(asset.UID),
		AssetName:     asset.Name,
		AssigneeName:  req.AssigneeName,
		AssigneeEmail: req.AssigneeEmail,
		Department:    req.Department,
		SeatCount:     req.SeatCount,
		DueReturnAt:   due,
		Note:          req.Note,
		RecordedBy:    call.Caller.GetName(),
		Now:           time.Now().UTC(),
	}, totalSeats)
	if err != nil {
		if errors.Is(err, assets.ErrInvalidInput) {
			return nil, http.StatusBadRequest, "BadInput", err
		}
		if errors.Is(err, assets.ErrSeatCapacityExceeded) {
			return nil, http.StatusConflict, "SeatCapacityExceeded", err
		}
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	newState := asset.Spec.State
	if newState == "" || newState == assetsv1alpha1.AssetStateInStock {
		newState = assetsv1alpha1.AssetStateAssigned
	}
	assignedTo := counts.PrimaryAssignee
	_ = patchAssetSpecAndStatus(ctx, call.Workspace, name, &newState, &assignedTo, &counts, nil, nil, nil)
	return map[string]any{
		"assignment": asg,
		"seatsUsed":  counts.SeatsUsed,
		"totalSeats": totalSeats,
		"state":      newState,
		"assignedTo": assignedTo,
	}, 0, "", nil
}

type checkinReq struct {
	AssignmentID string `json:"assignmentId"`
	Note         string `json:"note"`
}

func performCheckin(ctx context.Context, db *database.DB, call addon.Call, name string, req checkinReq) (map[string]any, int, string, error) {
	asset, _, err := getAsset(ctx, call.Workspace, name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("asset %q not found", name)
		}
		return nil, http.StatusInternalServerError, "KubeError", err
	}
	asg, counts, err := assets.Checkin(ctx, db.Workspace(call.Cluster), assets.CheckinInput{
		AssetUID:     string(asset.UID),
		AssignmentID: req.AssignmentID,
		Note:         req.Note,
		Now:          time.Now().UTC(),
	})
	if err != nil {
		if errors.Is(err, assets.ErrAssignmentNotFound) {
			return nil, http.StatusNotFound, "AssignmentNotFound", err
		}
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	newState := asset.Spec.State
	if counts.SeatsUsed == 0 && (newState == "" || newState == assetsv1alpha1.AssetStateAssigned) {
		newState = assetsv1alpha1.AssetStateInStock
	}
	assignedTo := counts.PrimaryAssignee
	_ = patchAssetSpecAndStatus(ctx, call.Workspace, name, &newState, &assignedTo, &counts, nil, nil, nil)
	return map[string]any{
		"assignment": asg,
		"seatsUsed":  counts.SeatsUsed,
		"state":      newState,
		"assignedTo": assignedTo,
	}, 0, "", nil
}

type maintenanceReq struct {
	Kind        string `json:"kind"`
	Summary     string `json:"summary"`
	CostCents   int64  `json:"costCents"`
	PerformedBy string `json:"performedBy"`
	PerformedAt string `json:"performedAt"`
	NextDueAt   string `json:"nextDueAt"`
	SetState    string `json:"setState"`
}

func performLogMaintenance(ctx context.Context, db *database.DB, call addon.Call, name string, req maintenanceReq) (map[string]any, int, string, error) {
	asset, _, err := getAsset(ctx, call.Workspace, name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("asset %q not found", name)
		}
		return nil, http.StatusInternalServerError, "KubeError", err
	}
	performedAt, err := parseOptionalTime(req.PerformedAt)
	if err != nil {
		return nil, http.StatusBadRequest, "BadInput", err
	}
	nextDueAt, err := parseOptionalTime(req.NextDueAt)
	if err != nil {
		return nil, http.StatusBadRequest, "BadInput", err
	}
	performedBy := strings.TrimSpace(req.PerformedBy)
	if performedBy == "" {
		performedBy = call.Caller.GetName()
	}
	ev, counts, err := assets.LogMaintenance(ctx, db.Workspace(call.Cluster), assets.MaintenanceInput{
		AssetUID:    string(asset.UID),
		AssetName:   asset.Name,
		Kind:        req.Kind,
		Summary:     req.Summary,
		CostCents:   req.CostCents,
		PerformedBy: performedBy,
		PerformedAt: performedAt,
		NextDueAt:   nextDueAt,
	})
	if err != nil {
		if errors.Is(err, assets.ErrInvalidInput) {
			return nil, http.StatusBadRequest, "BadInput", err
		}
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	var statePtr *string
	if strings.TrimSpace(req.SetState) != "" {
		target := strings.TrimSpace(req.SetState)
		if err := assets.CanTransitionState(asset.Spec.State, target, counts.SeatsUsed, false); err != nil {
			return nil, http.StatusConflict, "InvalidTransition", err
		}
		statePtr = &target
	}
	_ = patchAssetSpecAndStatus(ctx, call.Workspace, name, statePtr, nil, &counts, nil, nil, nil)
	finalState := asset.Spec.State
	if statePtr != nil {
		finalState = *statePtr
	}
	return map[string]any{
		"event":            ev,
		"maintenanceCount": counts.MaintenanceCount,
		"state":            finalState,
	}, 0, "", nil
}

type setStateReq struct {
	State string `json:"state"`
	Force bool   `json:"force"`
	Note  string `json:"note"`
}

func performSetState(ctx context.Context, db *database.DB, call addon.Call, name string, req setStateReq) (map[string]any, int, string, error) {
	asset, _, err := getAsset(ctx, call.Workspace, name)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, http.StatusNotFound, "NotFound", fmt.Errorf("asset %q not found", name)
		}
		return nil, http.StatusInternalServerError, "KubeError", err
	}
	ws := db.Workspace(call.Cluster)
	counts, err := assets.GetAssetCounts(ctx, ws, string(asset.UID))
	if err != nil {
		return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
	}
	target := strings.TrimSpace(req.State)
	if err := assets.CanTransitionState(asset.Spec.State, target, counts.SeatsUsed, req.Force); err != nil {
		return nil, http.StatusConflict, "InvalidTransition", err
	}
	var autoReturned int64
	if req.Force && counts.SeatsUsed > 0 && (target == assetsv1alpha1.AssetStateRetired || target == assetsv1alpha1.AssetStateInStock) {
		note := strings.TrimSpace(req.Note)
		if note == "" {
			note = fmt.Sprintf("Returned on forced transition to %s", target)
		}
		autoReturned, counts, err = assets.ReturnAllActive(ctx, ws, string(asset.UID), note, time.Now().UTC())
		if err != nil {
			return nil, http.StatusServiceUnavailable, "DatabaseUnavailable", err
		}
	}
	assignedTo := counts.PrimaryAssignee
	_ = patchAssetSpecAndStatus(ctx, call.Workspace, name, &target, &assignedTo, &counts, nil, nil, nil)
	return map[string]any{
		"name":         name,
		"state":        target,
		"seatsUsed":    counts.SeatsUsed,
		"autoReturned": autoReturned,
		"assignedTo":   assignedTo,
	}, 0, "", nil
}

// --- Read model builders shared by endpoints and MCP tools ---

type assetSummary struct {
	Name                   string `json:"name"`
	AssetTag               string `json:"assetTag"`
	DisplayName            string `json:"displayName"`
	CategoryRef            string `json:"categoryRef"`
	CategoryName           string `json:"categoryName"`
	AssetType              string `json:"assetType"`
	State                  string `json:"state"`
	SerialNumber           string `json:"serialNumber"`
	Vendor                 string `json:"vendor"`
	Location               string `json:"location"`
	PurchaseDate           string `json:"purchaseDate"`
	WarrantyExpiresAt      string `json:"warrantyExpiresAt"`
	PurchasePriceCents     int64  `json:"purchasePriceCents"`
	BookValueCents         int64  `json:"bookValueCents"`
	MonthlyCostCents       int64  `json:"monthlyCostCents"`
	AnnualRunRateCents     int64  `json:"annualRunRateCents"`
	TotalSeats             int32  `json:"totalSeats"`
	SeatsUsed              int32  `json:"seatsUsed"`
	SeatUtilizationBps     int64  `json:"seatUtilizationBps"`
	AssignedTo             string `json:"assignedTo"`
	AssignmentCount        int32  `json:"assignmentCount"`
	MaintenanceCount       int32  `json:"maintenanceCount"`
	WarrantyExpiringSoon   bool   `json:"warrantyExpiringSoon"`
	WarrantyExpired        bool   `json:"warrantyExpired"`
	DaysUntilWarranty      int    `json:"daysUntilWarranty"`
	HasWarrantyDate        bool   `json:"hasWarrantyDate"`
	LicenseAlert           string `json:"licenseAlert,omitempty"`
	MonthlyDeprCents       int64  `json:"monthlyDepreciationCents"`
	CategoryDeprMonths     int32  `json:"depreciationMonths"`
	Notes                  string `json:"notes"`
}

func summarizeAsset(a assetsv1alpha1.Asset, cats map[string]assetsv1alpha1.AssetCategory, counts assets.AssetCounts, now time.Time) assetSummary {
	var depMonths int32
	catName := a.Spec.CategoryRef
	if c, ok := cats[a.Spec.CategoryRef]; ok {
		depMonths = c.Spec.DepreciationMonths
		if c.Spec.DisplayName != "" {
			catName = c.Spec.DisplayName
		}
	}
	totalSeats := a.Spec.TotalSeats
	if totalSeats <= 0 {
		totalSeats = 1
	}
	state := a.Spec.State
	if state == "" {
		state = assetsv1alpha1.AssetStateInStock
	}
	bookVal := assets.BookValueCents(a.Spec.PurchasePriceCents, a.Spec.PurchaseDate, depMonths, now)
	expSoon, expired, days, hasDate := assets.WarrantyStatus(a.Spec.WarrantyExpiresAt, now)
	utilBps := assets.SeatUtilizationBps(counts.SeatsUsed, totalSeats)
	alert := ""
	if a.Spec.AssetType == assetsv1alpha1.AssetKindSaaSLicense {
		alert = assets.LicenseAlert(counts.SeatsUsed, totalSeats)
	}
	return assetSummary{
		Name:               a.Name,
		AssetTag:           a.Spec.AssetTag,
		DisplayName:        a.Spec.DisplayName,
		CategoryRef:        a.Spec.CategoryRef,
		CategoryName:       catName,
		AssetType:          a.Spec.AssetType,
		State:              state,
		SerialNumber:       a.Spec.SerialNumber,
		Vendor:             a.Spec.Vendor,
		Location:           a.Spec.Location,
		PurchaseDate:       a.Spec.PurchaseDate,
		WarrantyExpiresAt:  a.Spec.WarrantyExpiresAt,
		PurchasePriceCents: a.Spec.PurchasePriceCents,
		BookValueCents:     bookVal,
		MonthlyCostCents:   a.Spec.MonthlyCostCents,
		AnnualRunRateCents: assets.AnnualRunRateCents(a.Spec.MonthlyCostCents),
		TotalSeats:         totalSeats,
		SeatsUsed:          counts.SeatsUsed,
		SeatUtilizationBps: utilBps,
		AssignedTo:         a.Spec.AssignedTo,
		AssignmentCount:    counts.AssignmentCount,
		MaintenanceCount:   counts.MaintenanceCount,
		WarrantyExpiringSoon: expSoon,
		WarrantyExpired:    expired,
		DaysUntilWarranty:  days,
		HasWarrantyDate:    hasDate,
		LicenseAlert:       alert,
		MonthlyDeprCents:   assets.MonthlyDepreciationCents(a.Spec.PurchasePriceCents, depMonths),
		CategoryDeprMonths: depMonths,
		Notes:              a.Spec.Notes,
	}
}

func buildOverview(ctx context.Context, db *database.DB, call addon.Call) (map[string]any, error) {
	allAssets, err := listAssets(ctx, call.Workspace)
	if err != nil {
		return nil, err
	}
	allCats, err := listCategories(ctx, call.Workspace)
	if err != nil {
		return nil, err
	}
	cats := categoryMap(allCats)
	countsMap, err := assets.AllAssetCounts(ctx, db.Workspace(call.Cluster))
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()

	var totalPurchase, totalBook, monthlySaaS int64
	var assignedCount, inStockCount, maintenanceCount, retiredCount int
	var expiringSoonCount, expiredCount int
	var totalSeats, seatsUsed int32

	type catAgg struct {
		Name             string `json:"name"`
		DisplayName      string `json:"displayName"`
		Kind             string `json:"kind"`
		AssetCount       int    `json:"assetCount"`
		AssignedCount    int    `json:"assignedCount"`
		BookValueCents   int64  `json:"bookValueCents"`
		MonthlyCostCents int64  `json:"monthlyCostCents"`
	}
	catAggs := map[string]*catAgg{}
	for _, c := range allCats {
		catAggs[c.Name] = &catAgg{
			Name:        c.Name,
			DisplayName: c.Spec.DisplayName,
			Kind:        c.Spec.Kind,
		}
	}

	summaries := make([]assetSummary, 0, len(allAssets))
	attention := []map[string]any{}

	for _, a := range allAssets {
		counts := countsMap[string(a.UID)]
		s := summarizeAsset(a, cats, counts, now)
		summaries = append(summaries, s)

		if s.State != assetsv1alpha1.AssetStateRetired {
			totalPurchase += s.PurchasePriceCents
			totalBook += s.BookValueCents
			monthlySaaS += s.MonthlyCostCents
			if s.AssetType == assetsv1alpha1.AssetKindSaaSLicense {
				totalSeats += s.TotalSeats
				seatsUsed += s.SeatsUsed
			}
		}
		switch s.State {
		case assetsv1alpha1.AssetStateAssigned:
			assignedCount++
		case assetsv1alpha1.AssetStateInStock:
			inStockCount++
		case assetsv1alpha1.AssetStateMaintenance:
			maintenanceCount++
		case assetsv1alpha1.AssetStateRetired:
			retiredCount++
		}
		if s.State != assetsv1alpha1.AssetStateRetired {
			if s.WarrantyExpired {
				expiredCount++
				attention = append(attention, map[string]any{
					"severity": "danger",
					"kind":     "warranty_expired",
					"asset":    s.Name,
					"assetTag": s.AssetTag,
					"title":    s.DisplayName,
					"message":  fmt.Sprintf("Expired %d day(s) ago (%s)", -s.DaysUntilWarranty, s.WarrantyExpiresAt),
				})
			} else if s.WarrantyExpiringSoon {
				expiringSoonCount++
				attention = append(attention, map[string]any{
					"severity": "warning",
					"kind":     "warranty_expiring",
					"asset":    s.Name,
					"assetTag": s.AssetTag,
					"title":    s.DisplayName,
					"message":  fmt.Sprintf("Due in %d day(s) (%s)", s.DaysUntilWarranty, s.WarrantyExpiresAt),
				})
			}
			if s.LicenseAlert == "oversubscribed" || s.LicenseAlert == "underutilized" || s.LicenseAlert == "near_full" {
				sev := "info"
				if s.LicenseAlert == "oversubscribed" {
					sev = "danger"
				} else if s.LicenseAlert == "near_full" {
					sev = "warning"
				}
				attention = append(attention, map[string]any{
					"severity": sev,
					"kind":     "license_" + s.LicenseAlert,
					"asset":    s.Name,
					"assetTag": s.AssetTag,
					"title":    s.DisplayName,
					"message":  fmt.Sprintf("%d/%d seats used (%d.%02d%%)", s.SeatsUsed, s.TotalSeats, s.SeatUtilizationBps/100, s.SeatUtilizationBps%100),
				})
			}
		}
		if s.CategoryRef != "" {
			agg, ok := catAggs[s.CategoryRef]
			if !ok {
				agg = &catAgg{Name: s.CategoryRef, DisplayName: s.CategoryRef, Kind: s.AssetType}
				catAggs[s.CategoryRef] = agg
			}
			agg.AssetCount++
			if s.State == assetsv1alpha1.AssetStateAssigned {
				agg.AssignedCount++
			}
			if s.State != assetsv1alpha1.AssetStateRetired {
				agg.BookValueCents += s.BookValueCents
				agg.MonthlyCostCents += s.MonthlyCostCents
			}
		}
	}

	breakdown := make([]*catAgg, 0, len(catAggs))
	for _, agg := range catAggs {
		breakdown = append(breakdown, agg)
	}
	sort.Slice(breakdown, func(i, j int) bool { return breakdown[i].DisplayName < breakdown[j].DisplayName })

	return map[string]any{
		"kpis": map[string]any{
			"totalAssets":            len(allAssets),
			"assignedCount":          assignedCount,
			"inStockCount":           inStockCount,
			"maintenanceCount":       maintenanceCount,
			"retiredCount":           retiredCount,
			"totalPurchaseCents":     totalPurchase,
			"totalBookValueCents":    totalBook,
			"monthlySaaSCostCents":   monthlySaaS,
			"annualSaaSRunRateCents": assets.AnnualRunRateCents(monthlySaaS),
			"warrantiesExpiringSoon": expiringSoonCount,
			"warrantiesExpired":      expiredCount,
			"totalSeats":             totalSeats,
			"seatsUsed":              seatsUsed,
			"seatUtilizationBps":     assets.SeatUtilizationBps(seatsUsed, totalSeats),
		},
		"categoryBreakdown": breakdown,
		"assets":            summaries,
		"attention":         attention,
	}, nil
}

func buildAssetDetail(ctx context.Context, db *database.DB, call addon.Call, name string) (map[string]any, assetSummary, []assets.Assignment, []assets.MaintenanceEvent, error) {
	asset, _, err := getAsset(ctx, call.Workspace, name)
	if err != nil {
		return nil, assetSummary{}, nil, nil, err
	}
	allCats, err := listCategories(ctx, call.Workspace)
	if err != nil {
		return nil, assetSummary{}, nil, nil, err
	}
	cats := categoryMap(allCats)
	ws := db.Workspace(call.Cluster)
	counts, err := assets.GetAssetCounts(ctx, ws, string(asset.UID))
	if err != nil {
		return nil, assetSummary{}, nil, nil, err
	}
	asgs, err := assets.ListAssignments(ctx, ws, string(asset.UID))
	if err != nil {
		return nil, assetSummary{}, nil, nil, err
	}
	mnts, err := assets.ListMaintenance(ctx, ws, string(asset.UID))
	if err != nil {
		return nil, assetSummary{}, nil, nil, err
	}
	sum := summarizeAsset(*asset, cats, counts, time.Now().UTC())
	var catObj *assetsv1alpha1.AssetCategory
	if c, ok := cats[asset.Spec.CategoryRef]; ok {
		cc := c
		catObj = &cc
	}
	out := map[string]any{
		"asset":       asset,
		"category":    catObj,
		"summary":     sum,
		"assignments": asgs,
		"maintenance": mnts,
	}
	return out, sum, asgs, mnts, nil
}

func buildLicenses(ctx context.Context, db *database.DB, call addon.Call, onlyAlerts bool) (map[string]any, error) {
	allAssets, err := listAssets(ctx, call.Workspace)
	if err != nil {
		return nil, err
	}
	allCats, err := listCategories(ctx, call.Workspace)
	if err != nil {
		return nil, err
	}
	cats := categoryMap(allCats)
	ws := db.Workspace(call.Cluster)
	countsMap, err := assets.AllAssetCounts(ctx, ws)
	if err != nil {
		return nil, err
	}
	upcomingMnt, err := assets.UpcomingMaintenanceDue(ctx, ws, time.Now().UTC(), 60)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()

	type licenseRow struct {
		assetSummary
		CostPerSeatCents     int64 `json:"costPerSeatCents"`
		CostPerUsedSeatCents int64 `json:"costPerUsedSeatCents"`
	}
	licenses := []licenseRow{}
	renewals := []assetSummary{}
	var totalSeats, usedSeats int32
	var monthlyTotal int64
	var alertCount int

	for _, a := range allAssets {
		counts := countsMap[string(a.UID)]
		s := summarizeAsset(a, cats, counts, now)
		if s.State != assetsv1alpha1.AssetStateRetired && (s.WarrantyExpired || s.WarrantyExpiringSoon) {
			renewals = append(renewals, s)
		}
		if s.AssetType != assetsv1alpha1.AssetKindSaaSLicense {
			continue
		}
		if s.State == assetsv1alpha1.AssetStateRetired {
			continue
		}
		isAlert := s.LicenseAlert != "healthy"
		if isAlert {
			alertCount++
		}
		totalSeats += s.TotalSeats
		usedSeats += s.SeatsUsed
		monthlyTotal += s.MonthlyCostCents
		if onlyAlerts && !isAlert {
			continue
		}
		licenses = append(licenses, licenseRow{
			assetSummary:         s,
			CostPerSeatCents:     assets.CostPerSeatCents(s.MonthlyCostCents, s.TotalSeats),
			CostPerUsedSeatCents: assets.CostPerSeatCents(s.MonthlyCostCents, s.SeatsUsed),
		})
	}
	sort.Slice(renewals, func(i, j int) bool { return renewals[i].DaysUntilWarranty < renewals[j].DaysUntilWarranty })

	return map[string]any{
		"summary": map[string]any{
			"poolCount":              len(licenses),
			"alertCount":             alertCount,
			"totalSeats":             totalSeats,
			"seatsUsed":              usedSeats,
			"seatUtilizationBps":     assets.SeatUtilizationBps(usedSeats, totalSeats),
			"monthlySaaSCostCents":   monthlyTotal,
			"annualSaaSRunRateCents": assets.AnnualRunRateCents(monthlyTotal),
			"renewalsSoonCount":      len(renewals),
		},
		"licenses":            licenses,
		"upcomingRenewals":    renewals,
		"upcomingMaintenance": upcomingMnt,
		"categories":          allCats,
	}, nil
}

// --- Verbs & Endpoints registration ---

func assetVerbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: "assets",
			Name:     "checkout",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := checkAllowed(r.Context(), call, assetsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in checkoutReq
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, status, code, err := performCheckout(r.Context(), db, call, call.Name, in)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "assets",
			Name:     "checkin",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := checkAllowed(r.Context(), call, assetsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in checkinReq
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, status, code, err := performCheckin(r.Context(), db, call, call.Name, in)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "assets",
			Name:     "log-maintenance",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := checkAllowed(r.Context(), call, assetsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in maintenanceReq
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, status, code, err := performLogMaintenance(r.Context(), db, call, call.Name, in)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: "assets",
			Name:     "set-state",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r) {
					return
				}
				if err := checkAllowed(r.Context(), call, assetsGVR, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in setStateReq
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				res, status, code, err := performSetState(r.Context(), db, call, call.Name, in)
				if err != nil {
					if status == http.StatusServiceUnavailable {
						databaseFailed(w, r, err)
						return
					}
					addon.Fail(w, status, code, err.Error())
					return
				}
				addon.Result(w, res)
			},
		},
	}
}

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, assetsGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, err := buildOverview(r.Context(), db, call)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "asset-detail",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if call.Name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "asset name is required: GET .../asset-detail/<name>")
					return
				}
				if err := checkAllowed(r.Context(), call, assetsGVR, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				out, sum, _, _, err := buildAssetDetail(r.Context(), db, call, call.Name)
				if err != nil {
					if apierrors.IsNotFound(err) {
						addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("asset %q not found", call.Name))
						return
					}
					databaseFailed(w, r, err)
					return
				}
				if r.URL.Query().Get("format") == "csv" {
					wStatus := "ok"
					if sum.WarrantyExpired {
						wStatus = "expired"
					} else if sum.WarrantyExpiringSoon {
						wStatus = "expiring_soon"
					} else if !sum.HasWarrantyDate {
						wStatus = "none"
					}
					body, err := assets.ExportCSV([]assets.ExportRow{{
						Name:               sum.Name,
						AssetTag:           sum.AssetTag,
						DisplayName:        sum.DisplayName,
						CategoryRef:        sum.CategoryRef,
						AssetType:          sum.AssetType,
						State:              sum.State,
						Vendor:             sum.Vendor,
						SerialNumber:       sum.SerialNumber,
						Location:           sum.Location,
						AssignedTo:         sum.AssignedTo,
						TotalSeats:         sum.TotalSeats,
						SeatsUsed:          sum.SeatsUsed,
						UtilizationBps:     sum.SeatUtilizationBps,
						PurchaseDate:       sum.PurchaseDate,
						WarrantyExpiresAt:  sum.WarrantyExpiresAt,
						WarrantyStatus:     wStatus,
						PurchasePriceCents: sum.PurchasePriceCents,
						BookValueCents:     sum.BookValueCents,
						MonthlyCostCents:   sum.MonthlyCostCents,
						AnnualRunRateCents: sum.AnnualRunRateCents,
						MaintenanceCount:   sum.MaintenanceCount,
					}})
					if err != nil {
						addon.Fail(w, http.StatusInternalServerError, "ExportFailed", err.Error())
						return
					}
					w.Header().Set("Content-Type", "text/csv; charset=utf-8")
					w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.csv"`, sum.Name))
					_, _ = w.Write([]byte(body))
					return
				}
				addon.Result(w, out)
			},
		},
		{
			Name: "licenses",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, assetsGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				onlyAlerts := r.URL.Query().Get("alerts") == "true"
				out, err := buildLicenses(r.Context(), db, call, onlyAlerts)
				if err != nil {
					databaseFailed(w, r, err)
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
				if err := checkAllowed(r.Context(), call, assetsGVR, "", "list"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				allAssets, err := listAssets(r.Context(), call.Workspace)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				allCats, err := listCategories(r.Context(), call.Workspace)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				cats := categoryMap(allCats)
				countsMap, err := assets.AllAssetCounts(r.Context(), db.Workspace(call.Cluster))
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				now := time.Now().UTC()
				rows := make([]assets.ExportRow, 0, len(allAssets))
				for _, a := range allAssets {
					s := summarizeAsset(a, cats, countsMap[string(a.UID)], now)
					wStatus := "ok"
					if s.WarrantyExpired {
						wStatus = "expired"
					} else if s.WarrantyExpiringSoon {
						wStatus = "expiring_soon"
					} else if !s.HasWarrantyDate {
						wStatus = "none"
					}
					rows = append(rows, assets.ExportRow{
						Name:               s.Name,
						AssetTag:           s.AssetTag,
						DisplayName:        s.DisplayName,
						CategoryRef:        s.CategoryRef,
						AssetType:          s.AssetType,
						State:              s.State,
						Vendor:             s.Vendor,
						SerialNumber:       s.SerialNumber,
						Location:           s.Location,
						AssignedTo:         s.AssignedTo,
						TotalSeats:         s.TotalSeats,
						SeatsUsed:          s.SeatsUsed,
						UtilizationBps:     s.SeatUtilizationBps,
						PurchaseDate:       s.PurchaseDate,
						WarrantyExpiresAt:  s.WarrantyExpiresAt,
						WarrantyStatus:     wStatus,
						PurchasePriceCents: s.PurchasePriceCents,
						BookValueCents:     s.BookValueCents,
						MonthlyCostCents:   s.MonthlyCostCents,
						AnnualRunRateCents: s.AnnualRunRateCents,
						MaintenanceCount:   s.MaintenanceCount,
					})
				}
				body, err := assets.ExportCSV(rows)
				if err != nil {
					addon.Fail(w, http.StatusInternalServerError, "ExportFailed", err.Error())
					return
				}
				w.Header().Set("Content-Type", "text/csv; charset=utf-8")
				w.Header().Set("Content-Disposition", `attachment; filename="assets-inventory.csv"`)
				_, _ = w.Write([]byte(body))
			},
		},
	}
}
