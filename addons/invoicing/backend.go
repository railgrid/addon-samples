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

package main

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	invv1alpha1 "github.com/railgrid/addon-samples/addons/invoicing/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/invoicing/invoicing"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

type agingBucketDTO struct {
	Bucket       invoicing.AgingBucket `json:"bucket"`
	Label        string                `json:"label"`
	InvoiceCount int                   `json:"invoiceCount"`
	AmountCents  int64                 `json:"amountCents"`
}

type customerAgingDTO struct {
	Name             string `json:"name"`
	DisplayName      string `json:"displayName"`
	BillingEmail     string `json:"billingEmail"`
	Currency         string `json:"currency"`
	PaymentTermsDays int    `json:"paymentTermsDays"`
	InvoiceCount     int    `json:"invoiceCount"`
	OverdueCount     int    `json:"overdueCount"`
	CurrentCents     int64  `json:"currentCents"`
	Bucket1To30Cents int64  `json:"bucket1To30Cents"`
	Bucket31To60Cents int64 `json:"bucket31To60Cents"`
	Bucket61To90Cents int64 `json:"bucket61To90Cents"`
	Bucket90PlusCents int64 `json:"bucket90PlusCents"`
	OpenBalanceCents int64  `json:"openBalanceCents"`
	TotalPaidCents   int64  `json:"totalPaidCents"`
}

type agingInvoiceDTO struct {
	Name            string                   `json:"name"`
	InvoiceNumber   string                   `json:"invoiceNumber"`
	CustomerRef     string                   `json:"customerRef"`
	CustomerName    string                   `json:"customerName"`
	Currency        string                   `json:"currency"`
	State           invv1alpha1.InvoiceState `json:"state"`
	IssuedAt        string                   `json:"issuedAt"`
	DueAt           string                   `json:"dueAt"`
	DaysPastDue     int                      `json:"daysPastDue"`
	Bucket          invoicing.AgingBucket    `json:"bucket"`
	TotalCents      int64                    `json:"totalCents"`
	PaidCents       int64                    `json:"paidCents"`
	BalanceDueCents int64                    `json:"balanceDueCents"`
}

type monthlyCollectionDTO struct {
	Month          string `json:"month"`
	Label          string `json:"label"`
	CollectedCents int64  `json:"collectedCents"`
	InvoicedCents  int64  `json:"invoicedCents"`
	PaymentCount   int    `json:"paymentCount"`
}

type agingReportDTO struct {
	AsOf                string                 `json:"asOf"`
	TotalOpenCents      int64                  `json:"totalOpenCents"`
	TotalOverdueCents   int64                  `json:"totalOverdueCents"`
	TotalCollectedCents int64                  `json:"totalCollectedCents"`
	Collected30dCents   int64                  `json:"collected30dCents"`
	Collected90dCents   int64                  `json:"collected90dCents"`
	CollectionRateBps   int                    `json:"collectionRateBps"`
	AverageDaysToPay    int                    `json:"averageDaysToPay"`
	Bucket0To30Cents    int64                  `json:"bucket0To30Cents"`
	OpenInvoiceCount    int                    `json:"openInvoiceCount"`
	Buckets             []agingBucketDTO       `json:"buckets"`
	MonthlyCollections  []monthlyCollectionDTO `json:"monthlyCollections"`
	Customers           []customerAgingDTO     `json:"customers"`
	Invoices            []agingInvoiceDTO      `json:"invoices"`
}

func bucketLabel(b invoicing.AgingBucket) string {
	switch b {
	case invoicing.BucketCurrent:
		return "Current"
	case invoicing.Bucket1To30:
		return "1–30d"
	case invoicing.Bucket31To60:
		return "31–60d"
	case invoicing.Bucket61To90:
		return "61–90d"
	case invoicing.Bucket90Plus:
		return "90d+"
	default:
		return string(b)
	}
}

func buildAgingReport(ctx context.Context, db *database.DB, call addon.Call, now time.Time) (*agingReportDTO, error) {
	invoices, customers, _, paymentsByUID, err := buildEnrichedInvoices(ctx, db, call, now)
	if err != nil {
		return nil, err
	}

	customerMap := make(map[string]*customerAgingDTO, len(customers))
	for _, c := range customers {
		curr := c.Spec.Currency
		if curr == "" {
			curr = "USD"
		}
		terms := c.Spec.PaymentTermsDays
		if terms == 0 {
			terms = 30
		}
		customerMap[c.Name] = &customerAgingDTO{
			Name:             c.Name,
			DisplayName:      c.Spec.DisplayName,
			BillingEmail:     c.Spec.BillingEmail,
			Currency:         curr,
			PaymentTermsDays: terms,
		}
	}

	bucketIndex := make(map[invoicing.AgingBucket]*agingBucketDTO, len(invoicing.ValidAgingBuckets))
	buckets := make([]agingBucketDTO, 0, len(invoicing.ValidAgingBuckets))
	for _, b := range invoicing.ValidAgingBuckets {
		buckets = append(buckets, agingBucketDTO{Bucket: b, Label: bucketLabel(b)})
	}
	for i := range buckets {
		bucketIndex[buckets[i].Bucket] = &buckets[i]
	}

	// Build 6-month collection & billing series (UTC calendar months ending at now).
	monthStart := time.Date(now.UTC().Year(), now.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
	monthly := make([]monthlyCollectionDTO, 6)
	monthlyIndex := make(map[string]*monthlyCollectionDTO, 6)
	for i := 0; i < 6; i++ {
		m := monthStart.AddDate(0, -(5 - i), 0)
		key := m.Format("2006-01")
		monthly[i] = monthlyCollectionDTO{
			Month: key,
			Label: m.Format("Jan"),
		}
		monthlyIndex[key] = &monthly[i]
	}

	cutoff30d := now.UTC().AddDate(0, 0, -30)
	cutoff90d := now.UTC().AddDate(0, 0, -90)
	var (
		totalBilledCents int64
		daysToPaySum     int64
		daysToPayCount   int64
	)

	report := &agingReportDTO{
		AsOf:               now.UTC().Format("2006-01-02"),
		MonthlyCollections: monthly,
		Invoices:           make([]agingInvoiceDTO, 0),
	}

	for _, inv := range invoices {
		state := invoicing.EffectiveState(inv.Spec.State)
		if state == invv1alpha1.InvoiceStateVoided {
			continue
		}
		ca, ok := customerMap[inv.Spec.CustomerRef]
		if !ok {
			ca = &customerAgingDTO{
				Name:             inv.Spec.CustomerRef,
				DisplayName:      inv.Spec.CustomerRef,
				Currency:         defaultCurrency(inv.Spec.Currency),
				PaymentTermsDays: 30,
			}
			customerMap[inv.Spec.CustomerRef] = ca
		}
		ca.InvoiceCount++
		ca.TotalPaidCents += inv.Status.PaidCents

		if state != invv1alpha1.InvoiceStateDraft {
			totalBilledCents += inv.Status.TotalCents
			if len(inv.Spec.IssuedAt) >= 7 {
				if mp, exists := monthlyIndex[inv.Spec.IssuedAt[:7]]; exists {
					mp.InvoicedCents += inv.Status.TotalCents
				}
			}
		}

		var issuedTime time.Time
		hasIssuedTime := false
		if inv.Spec.IssuedAt != "" {
			if parsed, pErr := time.Parse("2006-01-02", inv.Spec.IssuedAt); pErr == nil {
				issuedTime = parsed
				hasIssuedTime = true
			}
		}
		for _, p := range paymentsByUID[string(inv.UID)] {
			if p.AmountCents <= 0 {
				continue
			}
			paidUTC := p.PaidAt.UTC()
			report.TotalCollectedCents += p.AmountCents
			if !paidUTC.Before(cutoff30d) {
				report.Collected30dCents += p.AmountCents
			}
			if !paidUTC.Before(cutoff90d) {
				report.Collected90dCents += p.AmountCents
			}
			if mp, exists := monthlyIndex[paidUTC.Format("2006-01")]; exists {
				mp.CollectedCents += p.AmountCents
				mp.PaymentCount++
			}
			if hasIssuedTime {
				paidDay := time.Date(paidUTC.Year(), paidUTC.Month(), paidUTC.Day(), 0, 0, 0, 0, time.UTC)
				diff := int64(paidDay.Sub(issuedTime) / (24 * time.Hour))
				if diff < 0 {
					diff = 0
				}
				daysToPaySum += diff
				daysToPayCount++
			}
		}

		if !invoicing.IsOpenState(state) || inv.Status.BalanceDueCents <= 0 {
			continue
		}

		days := inv.Status.DaysPastDue
		bucket := invoicing.ClassifyAging(inv.Spec.DueAt, inv.Status.BalanceDueCents, state, now)
		bal := inv.Status.BalanceDueCents

		report.TotalOpenCents += bal
		report.OpenInvoiceCount++
		if days > 0 {
			report.TotalOverdueCents += bal
			ca.OverdueCount++
		}
		ca.OpenBalanceCents += bal

		bd := bucketIndex[bucket]
		bd.InvoiceCount++
		bd.AmountCents += bal

		switch bucket {
		case invoicing.BucketCurrent:
			ca.CurrentCents += bal
			report.Bucket0To30Cents += bal
		case invoicing.Bucket1To30:
			ca.Bucket1To30Cents += bal
			report.Bucket0To30Cents += bal
		case invoicing.Bucket31To60:
			ca.Bucket31To60Cents += bal
		case invoicing.Bucket61To90:
			ca.Bucket61To90Cents += bal
		case invoicing.Bucket90Plus:
			ca.Bucket90PlusCents += bal
		}

		report.Invoices = append(report.Invoices, agingInvoiceDTO{
			Name:            inv.Name,
			InvoiceNumber:   inv.Spec.InvoiceNumber,
			CustomerRef:     inv.Spec.CustomerRef,
			CustomerName:    ca.DisplayName,
			Currency:        defaultCurrency(inv.Spec.Currency),
			State:           state,
			IssuedAt:        inv.Spec.IssuedAt,
			DueAt:           inv.Spec.DueAt,
			DaysPastDue:     days,
			Bucket:          bucket,
			TotalCents:      inv.Status.TotalCents,
			PaidCents:       inv.Status.PaidCents,
			BalanceDueCents: bal,
		})
	}

	if totalBilledCents > 0 {
		q := report.TotalCollectedCents / totalBilledCents
		r := report.TotalCollectedCents % totalBilledCents
		rate := int(q*10000 + (r*10000+totalBilledCents/2)/totalBilledCents)
		if rate > 10000 {
			rate = 10000
		}
		if rate < 0 {
			rate = 0
		}
		report.CollectionRateBps = rate
	}
	if daysToPayCount > 0 {
		report.AverageDaysToPay = int((daysToPaySum + daysToPayCount/2) / daysToPayCount)
	}

	report.Buckets = buckets
	custList := make([]customerAgingDTO, 0, len(customerMap))
	for _, ca := range customerMap {
		custList = append(custList, *ca)
	}
	sort.Slice(custList, func(i, j int) bool {
		if custList[i].OpenBalanceCents != custList[j].OpenBalanceCents {
			return custList[i].OpenBalanceCents > custList[j].OpenBalanceCents
		}
		return custList[i].DisplayName < custList[j].DisplayName
	})
	report.Customers = custList

	sort.Slice(report.Invoices, func(i, j int) bool {
		if report.Invoices[i].DaysPastDue != report.Invoices[j].DaysPastDue {
			return report.Invoices[i].DaysPastDue > report.Invoices[j].DaysPastDue
		}
		return report.Invoices[i].BalanceDueCents > report.Invoices[j].BalanceDueCents
	})
	return report, nil
}

func defaultCurrency(c string) string {
	if strings.TrimSpace(c) == "" {
		return "USD"
	}
	return c
}

func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{
			Name: "overview",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "list", ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, "customeraccounts", "list", ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				now := time.Now().UTC()
				invoices, customers, _, paymentsByUID, err := buildEnrichedInvoices(r.Context(), db, call, now)
				if err != nil {
					writeUpstreamOrDomainError(w, r, err)
					return
				}
				cutoff30d := now.AddDate(0, 0, -30)
				var (
					openCents        int64
					overdueCents     int64
					collected30d     int64
					draftTotalCents  int64
					openCount        int
					overdueCount     int
					draftCount       int
					paidCount        int
					voidedCount      int
				)
				customerNames := make(map[string]string, len(customers))
				customerOpen := make(map[string]int64, len(customers))
				customerPaid := make(map[string]int64, len(customers))
				customerCountInv := make(map[string]int, len(customers))
				customerOverdue := make(map[string]int, len(customers))
				for _, c := range customers {
					customerNames[c.Name] = c.Spec.DisplayName
				}

				for _, inv := range invoices {
					state := invoicing.EffectiveState(inv.Spec.State)
					for _, p := range paymentsByUID[string(inv.UID)] {
						if !p.PaidAt.Before(cutoff30d) {
							collected30d += p.AmountCents
						}
					}
					if state == invv1alpha1.InvoiceStateVoided {
						voidedCount++
						continue
					}
					customerCountInv[inv.Spec.CustomerRef]++
					customerPaid[inv.Spec.CustomerRef] += inv.Status.PaidCents
					switch state {
					case invv1alpha1.InvoiceStateDraft:
						draftCount++
						draftTotalCents += inv.Status.TotalCents
					case invv1alpha1.InvoiceStatePaid:
						paidCount++
					case invv1alpha1.InvoiceStateIssued, invv1alpha1.InvoiceStatePartiallyPaid:
						openCount++
						openCents += inv.Status.BalanceDueCents
						customerOpen[inv.Spec.CustomerRef] += inv.Status.BalanceDueCents
						if inv.Status.Overdue {
							overdueCount++
							overdueCents += inv.Status.BalanceDueCents
							customerOverdue[inv.Spec.CustomerRef]++
						}
					}
				}

				customerSummaries := make([]map[string]any, 0, len(customers))
				for _, c := range customers {
					customerSummaries = append(customerSummaries, map[string]any{
						"name":             c.Name,
						"displayName":      c.Spec.DisplayName,
						"billingEmail":     c.Spec.BillingEmail,
						"currency":         defaultCurrency(c.Spec.Currency),
						"paymentTermsDays": c.Spec.PaymentTermsDays,
						"invoiceCount":     customerCountInv[c.Name],
						"openBalanceCents": customerOpen[c.Name],
						"totalPaidCents":   customerPaid[c.Name],
						"overdueCount":     customerOverdue[c.Name],
					})
				}

				recent := make([]map[string]any, 0, len(invoices))
				for _, inv := range invoices {
					state := invoicing.EffectiveState(inv.Spec.State)
					cname := customerNames[inv.Spec.CustomerRef]
					if cname == "" {
						cname = inv.Spec.CustomerRef
					}
					recent = append(recent, map[string]any{
						"name":            inv.Name,
						"invoiceNumber":   inv.Spec.InvoiceNumber,
						"customerRef":     inv.Spec.CustomerRef,
						"customerName":    cname,
						"currency":        defaultCurrency(inv.Spec.Currency),
						"state":           state,
						"issuedAt":        inv.Spec.IssuedAt,
						"dueAt":           inv.Spec.DueAt,
						"lineItemCount":   inv.Status.LineItemCount,
						"subtotalCents":   inv.Status.SubtotalCents,
						"taxCents":        inv.Status.TaxCents,
						"totalCents":      inv.Status.TotalCents,
						"paidCents":       inv.Status.PaidCents,
						"balanceDueCents": inv.Status.BalanceDueCents,
						"overdue":         inv.Status.Overdue,
						"daysPastDue":     inv.Status.DaysPastDue,
						"agingBucket":     invoicing.ClassifyAging(inv.Spec.DueAt, inv.Status.BalanceDueCents, state, now),
					})
				}

				addon.Result(w, map[string]any{
					"asOf": now.Format("2006-01-02"),
					"kpis": map[string]any{
						"openReceivablesCents": openCents,
						"overdueCents":         overdueCents,
						"collected30dCents":    collected30d,
						"draftTotalCents":      draftTotalCents,
						"openInvoiceCount":     openCount,
						"overdueInvoiceCount":  overdueCount,
						"draftInvoiceCount":    draftCount,
						"paidInvoiceCount":     paidCount,
						"voidedInvoiceCount":   voidedCount,
						"customerCount":        len(customers),
					},
					"recentInvoices": recent,
					"customers":      customerSummaries,
				})
			},
		},
		{
			Name: "aging",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "list", ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := checkAllowed(r.Context(), call, "customeraccounts", "list", ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				report, err := buildAgingReport(r.Context(), db, call, time.Now().UTC())
				if err != nil {
					writeUpstreamOrDomainError(w, r, err)
					return
				}
				addon.Result(w, report)
			},
		},
		{
			Name: "invoice-detail",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				name := call.Name
				if name == "" {
					name = strings.TrimSpace(r.URL.Query().Get("name"))
				}
				if name == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "invoice name is required")
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "get", name); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				detail, err := loadInvoiceDetail(r.Context(), db, call, name, time.Now().UTC())
				if err != nil {
					writeUpstreamOrDomainError(w, r, err)
					return
				}
				if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
					cnames := map[string]string{}
					if detail.Customer != nil {
						cnames[detail.Customer.Name] = detail.Customer.Spec.DisplayName
					}
					inv := *detail.Invoice
					inv.Status.SubtotalCents = detail.Totals.SubtotalCents
					inv.Status.TaxCents = detail.Totals.TaxCents
					inv.Status.TotalCents = detail.Totals.TotalCents
					inv.Status.PaidCents = detail.Totals.PaidCents
					inv.Status.BalanceDueCents = detail.Totals.BalanceDueCents
					rows := invoicing.BuildCSVRows([]invv1alpha1.Invoice{inv}, cnames, time.Now().UTC())
					w.Header().Set("Content-Type", "text/csv; charset=utf-8")
					w.Header().Set("Content-Disposition", `attachment; filename="`+sanitizeDownloadFilename(inv.Name)+`.csv"`)
					_ = invoicing.WriteInvoicesCSV(w, rows)
					return
				}
				addon.Result(w, detail)
			},
		},
		{
			Name: "export",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
				name := call.Name
				if name == "" {
					name = strings.TrimSpace(r.URL.Query().Get("invoice"))
				}
				if name != "" && format != "csv" {
					if err := checkAllowed(r.Context(), call, "invoices", "get", name); err != nil {
						addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
						return
					}
					detail, err := loadInvoiceDetail(r.Context(), db, call, name, time.Now().UTC())
					if err != nil {
						writeUpstreamOrDomainError(w, r, err)
						return
					}
					addon.Result(w, detail)
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "list", ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				now := time.Now().UTC()
				invoices, customers, linesByUID, paymentsByUID, err := buildEnrichedInvoices(r.Context(), db, call, now)
				if err != nil {
					writeUpstreamOrDomainError(w, r, err)
					return
				}
				cnames := make(map[string]string, len(customers))
				for _, c := range customers {
					cnames[c.Name] = c.Spec.DisplayName
				}
				if format == "csv" {
					rows := invoicing.BuildCSVRows(invoices, cnames, now)
					w.Header().Set("Content-Type", "text/csv; charset=utf-8")
					w.Header().Set("Content-Disposition", `attachment; filename="invoices-ledger.csv"`)
					_ = invoicing.WriteInvoicesCSV(w, rows)
					return
				}
				addon.Result(w, map[string]any{
					"asOf":      now.Format("2006-01-02"),
					"invoices":  invoices,
					"customers": customers,
					"lines":     linesByUID,
					"payments":  paymentsByUID,
				})
			},
		},
		{
			Name: "integrations",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyGET(w, r, call) {
					return
				}
				if err := checkAllowed(r.Context(), call, "invoices", "list", ""); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				addon.Result(w, gatherIntegrations(r.Context(), call))
			},
		},
	}
}
