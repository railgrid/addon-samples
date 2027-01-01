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

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"

	contractsv1alpha1 "github.com/railgrid/addon-samples/addons/contracts/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/contracts/contracts"
)

type dbError struct {
	err error
}

func (e *dbError) Error() string { return e.err.Error() }
func (e *dbError) Unwrap() error { return e.err }

type agreementSummary struct {
	Name              string `json:"name"`
	UID               string `json:"uid"`
	Title             string `json:"title"`
	TemplateRef       string `json:"templateRef,omitempty"`
	Counterparty      string `json:"counterparty"`
	CounterpartyEmail string `json:"counterpartyEmail,omitempty"`
	Owner             string `json:"owner,omitempty"`
	Category          string `json:"category"`
	ValueCents        int64  `json:"valueCents"`
	Currency          string `json:"currency"`
	State             string `json:"state"`
	EffectiveDate     string `json:"effectiveDate,omitempty"`
	ExpiresAt         string `json:"expiresAt,omitempty"`
	AutoRenew         bool   `json:"autoRenew"`
	RenewalNoticeDays int32  `json:"renewalNoticeDays"`
	DocumentSHA256    string `json:"documentSHA256,omitempty"`
	SignerCount       int    `json:"signerCount"`
	SignedCount       int    `json:"signedCount"`
	ChainValid        bool   `json:"chainValid"`
	ChainHeadHash     string `json:"chainHeadHash"`
	DaysUntilExpiry   *int   `json:"daysUntilExpiry,omitempty"`
	RenewalRisk       string `json:"renewalRisk"`
	RedlineDoc        string `json:"redlineDoc,omitempty"`
	RedlineDocTitle   string `json:"redlineDocTitle,omitempty"`
	RedlineDocLibrary string `json:"redlineDocLibrary,omitempty"`
}

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{Name: "overview", Handle: handleOverview(db)},
		{Name: "audit", Handle: handleAudit(db)},
		{Name: "renewals", Handle: handleRenewals(db)},
		{Name: "integrations", Handle: handleIntegrations()},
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

func listAgreements(ctx context.Context, call addon.Call) ([]contractsv1alpha1.Agreement, error) {
	if call.Workspace == nil {
		return nil, &httpActionError{Status: http.StatusBadGateway, Code: "WorkspaceUnavailable", Message: "workspace client is not configured"}
	}
	uList, err := call.Workspace.Resource(agreementsGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]contractsv1alpha1.Agreement, 0, len(uList.Items))
	for _, item := range uList.Items {
		var ag contractsv1alpha1.Agreement
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &ag); err != nil {
			return nil, err
		}
		out = append(out, ag)
	}
	return out, nil
}

func countTemplates(ctx context.Context, call addon.Call) int {
	if call.Workspace == nil || !callerCanAccessExternal(ctx, call, templatesGVR, "", "", "list") {
		return 0
	}
	uList, err := call.Workspace.Resource(templatesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return 0
	}
	return len(uList.Items)
}

func buildAgreementSummary(ag contractsv1alpha1.Agreement, sigs []contracts.Signature, now time.Time) (agreementSummary, contracts.ChainVerificationResult) {
	chain := contracts.VerifySignatureChain(sigs)
	state := contracts.EffectiveState(ag.Spec.State)
	risk, days, hasExpiry := contracts.RenewalRisk(state, ag.Spec.ExpiresAt, now)
	var daysPtr *int
	if hasExpiry {
		d := days
		daysPtr = &d
	}
	cur := ag.Spec.Currency
	if cur == "" {
		cur = "USD"
	}
	cat := ag.Spec.Category
	if cat == "" {
		cat = "MSA"
	}
	return agreementSummary{
		Name:              ag.Name,
		UID:               string(ag.UID),
		Title:             ag.Spec.Title,
		TemplateRef:       ag.Spec.TemplateRef,
		Counterparty:      ag.Spec.Counterparty,
		CounterpartyEmail: ag.Spec.CounterpartyEmail,
		Owner:             ag.Spec.Owner,
		Category:          cat,
		ValueCents:        ag.Spec.ValueCents,
		Currency:          cur,
		State:             state,
		EffectiveDate:     ag.Spec.EffectiveDate,
		ExpiresAt:         ag.Spec.ExpiresAt,
		AutoRenew:         ag.Spec.AutoRenew,
		RenewalNoticeDays: ag.Spec.RenewalNoticeDays,
		DocumentSHA256:    ag.Spec.DocumentSHA256,
		SignerCount:       len(ag.Spec.Signers),
		SignedCount:       len(sigs),
		ChainValid:        chain.Valid,
		ChainHeadHash:     chain.HeadHash,
		DaysUntilExpiry:   daysPtr,
		RenewalRisk:       risk,
		RedlineDoc:        ag.Annotations[annotationRedlineDoc],
		RedlineDocTitle:   ag.Annotations[annotationRedlineDocTitle],
		RedlineDocLibrary: ag.Annotations[annotationRedlineDocLibrary],
	}, chain
}

func toRenewalCalendarItems(summaries []agreementSummary) []contracts.RenewalCalendarItem {
	out := make([]contracts.RenewalCalendarItem, len(summaries))
	for i, s := range summaries {
		out[i] = contracts.RenewalCalendarItem{
			State:           s.State,
			ExpiresAt:       s.ExpiresAt,
			ValueCents:      s.ValueCents,
			AutoRenew:       s.AutoRenew,
			RenewalRisk:     s.RenewalRisk,
			DaysUntilExpiry: s.DaysUntilExpiry,
		}
	}
	return out
}

func handleOverview(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		if err := requireAgreementVerb(r.Context(), call, "", "list"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		ags, err := listAgreements(r.Context(), call)
		if err != nil {
			writeActionError(w, r, err)
			return
		}
		allSigs, err := contracts.ListAllSignatures(r.Context(), db.Workspace(call.Cluster))
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		byUID := map[string][]contracts.Signature{}
		for _, s := range allSigs {
			byUID[s.AgreementUID] = append(byUID[s.AgreementUID], s)
		}

		now := time.Now().UTC()
		var (
			awaiting, executed, draft, voided, expired int
			expiringSoon, chainVerified, chainBroken   int
			activeValueCents, pipelineValueCents       int64
		)
		summaries := make([]agreementSummary, 0, len(ags))
		for _, ag := range ags {
			sum, chain := buildAgreementSummary(ag, byUID[string(ag.UID)], now)
			summaries = append(summaries, sum)
			switch sum.State {
			case contractsv1alpha1.StateDraft:
				draft++
			case contractsv1alpha1.StateSent, contractsv1alpha1.StatePartiallySigned:
				awaiting++
				pipelineValueCents += sum.ValueCents
			case contractsv1alpha1.StateSigned:
				executed++
				activeValueCents += sum.ValueCents
			case contractsv1alpha1.StateExpired:
				expired++
			case contractsv1alpha1.StateVoided:
				voided++
			}
			if sum.RenewalRisk == contractsv1alpha1.RenewalRiskUpcoming || sum.RenewalRisk == contractsv1alpha1.RenewalRiskUrgent {
				expiringSoon++
			}
			if chain.Valid {
				chainVerified++
			} else {
				chainBroken++
			}
		}
		sort.Slice(summaries, func(i, j int) bool { return summaries[i].Name < summaries[j].Name })

		renewalMetrics := contracts.ComputeRenewalMetrics(toRenewalCalendarItems(summaries), now)

		addon.Result(w, map[string]any{
			"totalAgreements":       len(summaries),
			"awaitingSignature":     awaiting,
			"executedCount":         executed,
			"draftCount":            draft,
			"expiredCount":          expired,
			"voidedCount":           voided,
			"totalActiveValueCents": activeValueCents,
			"pipelineValueCents":    pipelineValueCents,
			"expiringSoonCount":     expiringSoon,
			"chainVerifiedCount":    chainVerified,
			"chainBrokenCount":      chainBroken,
			"templateCount":         countTemplates(r.Context(), call),
			"acvAtRiskCents":        renewalMetrics.ACVAtRiskCents,
			"expiredValueCents":     renewalMetrics.ExpiredValueCents,
			"urgentValueCents":      renewalMetrics.UrgentValueCents,
			"upcomingValueCents":    renewalMetrics.UpcomingValueCents,
			"healthyValueCents":     renewalMetrics.HealthyValueCents,
			"autoRenewCount":        renewalMetrics.AutoRenewCount,
			"manualRenewCount":      renewalMetrics.ManualRenewCount,
			"renewalCalendar":       renewalMetrics.Calendar,
			"agreements":            summaries,
		})
	}
}

func handleAudit(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		agreementName := strings.TrimSpace(r.URL.Query().Get("agreement"))
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		verb := "list"
		if agreementName != "" {
			verb = "get"
		}
		if err := requireAgreementVerb(r.Context(), call, agreementName, verb); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		ws := db.Workspace(call.Cluster)
		if agreementName != "" {
			// Verify agreement ownership inside this workspace before reading Postgres rows.
			ag, err := loadAgreement(r.Context(), call, agreementName)
			if err != nil {
				writeActionError(w, r, err)
				return
			}
			sigs, err := contracts.ListSignatures(r.Context(), ws, string(ag.UID))
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			events, err := contracts.ListEventsFiltered(r.Context(), ws, string(ag.UID), query, 100)
			if err != nil {
				databaseFailed(w, r, err)
				return
			}
			chain := contracts.VerifySignatureChain(sigs)
			addon.Result(w, map[string]any{
				"agreement":         agreementName,
				"signatures":        sigs,
				"events":            events,
				"chainVerification": chain,
			})
			return
		}

		sigs, err := contracts.ListAllSignatures(r.Context(), ws)
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		events, err := contracts.ListEventsFiltered(r.Context(), ws, "", query, 100)
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		byUID := map[string][]contracts.Signature{}
		for _, s := range sigs {
			byUID[s.AgreementUID] = append(byUID[s.AgreementUID], s)
		}
		verifications := map[string]contracts.ChainVerificationResult{}
		for uid, list := range byUID {
			verifications[uid] = contracts.VerifySignatureChain(list)
		}
		addon.Result(w, map[string]any{
			"signatures":         sigs,
			"events":             events,
			"chainVerifications": verifications,
		})
	}
}

func computeRenewals(ctx context.Context, db *database.DB, call addon.Call, withinDays int) (map[string]any, error) {
	if withinDays <= 0 {
		withinDays = 90
	}
	if withinDays > 730 {
		withinDays = 730
	}
	ags, err := listAgreements(ctx, call)
	if err != nil {
		return nil, err
	}
	allSigs, err := contracts.ListAllSignatures(ctx, db.Workspace(call.Cluster))
	if err != nil {
		return nil, &dbError{err: err}
	}
	byUID := map[string][]contracts.Signature{}
	for _, s := range allSigs {
		byUID[s.AgreementUID] = append(byUID[s.AgreementUID], s)
	}
	now := time.Now().UTC()
	var expiredCount, urgentCount, upcomingCount int
	allSummaries := make([]agreementSummary, 0, len(ags))
	items := make([]agreementSummary, 0)
	for _, ag := range ags {
		sum, _ := buildAgreementSummary(ag, byUID[string(ag.UID)], now)
		allSummaries = append(allSummaries, sum)
		if sum.State == contractsv1alpha1.StateVoided || sum.State == contractsv1alpha1.StateDraft {
			continue
		}
		if sum.DaysUntilExpiry == nil && sum.State != contractsv1alpha1.StateExpired {
			continue
		}
		if sum.State == contractsv1alpha1.StateExpired || (sum.DaysUntilExpiry != nil && *sum.DaysUntilExpiry <= withinDays) {
			items = append(items, sum)
			switch sum.RenewalRisk {
			case contractsv1alpha1.RenewalRiskExpired:
				expiredCount++
			case contractsv1alpha1.RenewalRiskUrgent:
				urgentCount++
			case contractsv1alpha1.RenewalRiskUpcoming:
				upcomingCount++
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		di, dj := 999999, 999999
		if items[i].DaysUntilExpiry != nil {
			di = *items[i].DaysUntilExpiry
		}
		if items[j].DaysUntilExpiry != nil {
			dj = *items[j].DaysUntilExpiry
		}
		if di != dj {
			return di < dj
		}
		return items[i].Name < items[j].Name
	})

	metrics := contracts.ComputeRenewalMetrics(toRenewalCalendarItems(allSummaries), now)

	return map[string]any{
		"withinDays":         withinDays,
		"expiredCount":       expiredCount,
		"urgentCount":        urgentCount,
		"upcomingCount":      upcomingCount,
		"acvAtRiskCents":     metrics.ACVAtRiskCents,
		"expiredValueCents":  metrics.ExpiredValueCents,
		"urgentValueCents":   metrics.UrgentValueCents,
		"upcomingValueCents": metrics.UpcomingValueCents,
		"healthyValueCents":  metrics.HealthyValueCents,
		"autoRenewCount":     metrics.AutoRenewCount,
		"manualRenewCount":   metrics.ManualRenewCount,
		"renewalCalendar":    metrics.Calendar,
		"renewals":           items,
	}, nil
}

func handleRenewals(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		if err := requireAgreementVerb(r.Context(), call, "", "list"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		withinDays := 90
		if raw := strings.TrimSpace(r.URL.Query().Get("withinDays")); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 730 {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "withinDays must be an integer between 1 and 730")
				return
			}
			withinDays = parsed
		}
		res, err := computeRenewals(r.Context(), db, call, withinDays)
		if err != nil {
			writeActionError(w, r, err)
			return
		}
		addon.Result(w, res)
	}
}

// writeActionError maps domain, Kubernetes API, verbcall, and database errors
// to accurate HTTP status codes without masking K8s or verbcall failures as
// 503 DatabaseUnavailable.
func writeActionError(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	var dbErr *dbError
	if errors.As(err, &dbErr) {
		databaseFailed(w, r, dbErr.err)
		return
	}
	var actionErr *httpActionError
	if errors.As(err, &actionErr) {
		addon.Fail(w, actionErr.Status, actionErr.Code, actionErr.Message)
		return
	}
	var ve *verbcall.Error
	if errors.As(err, &ve) {
		status := http.StatusBadGateway
		if ve.Status >= 400 && ve.Status < 500 {
			status = ve.Status
		}
		code := ve.Code
		if code == "" {
			code = "UpstreamVerbError"
		}
		addon.Fail(w, status, code, ve.Error())
		return
	}
	switch {
	case errors.Is(err, contracts.ErrAlreadySigned):
		addon.Fail(w, http.StatusConflict, "AlreadySigned", err.Error())
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case apierrors.IsForbidden(err) || apierrors.IsUnauthorized(err):
		addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
	case apierrors.IsInvalid(err) || apierrors.IsBadRequest(err):
		addon.Fail(w, http.StatusBadRequest, "InvalidRequest", err.Error())
	case apierrors.IsConflict(err) || apierrors.IsAlreadyExists(err):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	default:
		klog.FromContext(r.Context()).Error(err, "Action failed")
		addon.Fail(w, http.StatusBadGateway, "UpstreamError", err.Error())
	}
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}
