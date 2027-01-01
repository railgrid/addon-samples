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
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"

	crmv1alpha1 "github.com/railgrid/addon-samples/addons/crm/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/crm/crm"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

type advanceStageInput struct {
	Stage       string `json:"stage"`
	Note        string `json:"note"`
	LossReason  string `json:"lossReason"`
	Probability *int   `json:"probability"`
}

type logActivityInput struct {
	ActivityType string `json:"activityType"`
	Subject      string `json:"subject"`
	Body         string `json:"body"`
	OccurredAt   string `json:"occurredAt"`
}

type createDocInput struct {
	Library string `json:"library,omitempty"`
	Title   string `json:"title,omitempty"`
}

// verbs declares the object-scoped actions on cluster-scoped CRM kinds:
//   - deals/advance-stage
//   - deals/log-activity
//   - deals/create-brief
//   - accounts/log-activity
//   - accounts/create-qbr-doc
func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: dealsResource.Resource,
			Name:     "advance-stage",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in advanceStageInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := allowResource(r.Context(), call, dealsResource.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				res, err := advanceDealStage(r.Context(), call.Workspace, db.Workspace(call.Cluster), call.Name, callerName(call), in)
				if err != nil {
					respondDomainError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: dealsResource.Resource,
			Name:     "log-activity",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in logActivityInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := allowResource(r.Context(), call, dealsResource.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				act, err := logEntityActivity(r.Context(), call.Workspace, db.Workspace(call.Cluster), crm.EntityKindDeal, call.Name, callerName(call), in)
				if err != nil {
					respondDomainError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"activity": act})
			},
		},
		{
			Resource: accountsResource.Resource,
			Name:     "log-activity",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in logActivityInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := allowResource(r.Context(), call, accountsResource.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				act, err := logEntityActivity(r.Context(), call.Workspace, db.Workspace(call.Cluster), crm.EntityKindAccount, call.Name, callerName(call), in)
				if err != nil {
					respondDomainError(w, r, err)
					return
				}
				addon.Result(w, map[string]any{"activity": act})
			},
		},
		{
			Resource: dealsResource.Resource,
			Name:     "create-brief",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in createDocInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := allowResource(r.Context(), call, dealsResource.Resource, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := allowResource(r.Context(), call, dealsResource.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				res, err := runCreateDealBrief(r.Context(), call, db.Workspace(call.Cluster), call.Name, in)
				if err != nil {
					respondDomainError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
		{
			Resource: accountsResource.Resource,
			Name:     "create-qbr-doc",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				var in createDocInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				if err := allowResource(r.Context(), call, accountsResource.Resource, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				if err := allowResource(r.Context(), call, accountsResource.Resource, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				res, err := runCreateAccountQBRDoc(r.Context(), call, db.Workspace(call.Cluster), call.Name, in)
				if err != nil {
					respondDomainError(w, r, err)
					return
				}
				addon.Result(w, res)
			},
		},
	}
}

func runCreateDealBrief(ctx context.Context, call addon.Call, ws database.Workspace, name string, in createDocInput) (WorksuiteDocResult, error) {
	if strings.TrimSpace(name) == "" {
		return WorksuiteDocResult{}, badInputError{"deal name is required"}
	}
	deal, err := getDeal(ctx, call.Workspace, name)
	if err != nil {
		return WorksuiteDocResult{}, err
	}
	var acct *crmv1alpha1.Account
	if deal.Spec.AccountRef != "" {
		if ok, _ := checkAllowed(ctx, call, accountsResource.Resource, deal.Spec.AccountRef, "get"); ok {
			if a, aErr := getAccount(ctx, call.Workspace, deal.Spec.AccountRef); aErr == nil {
				acct = a
			}
		}
	}
	var contacts []crmv1alpha1.Contact
	if ok, _ := checkAllowed(ctx, call, contactsResource.Resource, "", "list"); ok && deal.Spec.AccountRef != "" {
		if all, cErr := listContacts(ctx, call.Workspace); cErr == nil {
			for _, c := range all {
				if c.Spec.AccountRef == deal.Spec.AccountRef {
					contacts = append(contacts, c)
				}
			}
		}
	}
	acts, _ := crm.ListActivities(ctx, ws, crm.ActivityFilter{
		EntityKind: crm.EntityKindDeal,
		EntityUID:  string(deal.UID),
		Limit:      20,
	})
	now := time.Now().UTC()
	title := strings.TrimSpace(in.Title)
	if title == "" {
		display := deal.Spec.DisplayName
		if display == "" {
			display = deal.Name
		}
		title = "Deal Brief: " + display
	}
	docName := slugifyDealName("deal-brief-" + deal.Name)
	markdown := crm.BuildDealBriefMarkdown(*deal, acct, contacts, acts, now)
	res, err := createWorksuiteDocument(ctx, call, in.Library, docName, title, markdown)
	if err != nil {
		return WorksuiteDocResult{}, err
	}
	if res.Available && res.Document != nil {
		act, logErr := crm.LogActivity(ctx, ws, crm.Activity{
			EntityKind:   crm.EntityKindDeal,
			EntityUID:    string(deal.UID),
			EntityName:   deal.Name,
			ActivityType: crm.ActivityNote,
			Subject:      "Created Worksuite Deal Brief: " + res.Document.Title,
			Body:         fmt.Sprintf("Document `%s` published in Worksuite library `%s`.", res.Document.Name, res.Library),
			Actor:        callerName(call),
			OccurredAt:   now,
		})
		if logErr == nil {
			res.Activity = act
			if count, last, countErr := crm.CountActivities(ctx, ws, crm.EntityKindDeal, string(deal.UID)); countErr == nil {
				deal.Status.ActivityCount = count
				if last != nil {
					t := metav1.NewTime(*last)
					deal.Status.LastActivityAt = &t
				}
				_, _ = updateDealStatus(ctx, call.Workspace, deal)
			}
			bumpAccountActivityStatus(ctx, call.Workspace, ws, deal.Spec.AccountRef)
		}
	}
	return res, nil
}

func runCreateAccountQBRDoc(ctx context.Context, call addon.Call, ws database.Workspace, name string, in createDocInput) (WorksuiteDocResult, error) {
	if strings.TrimSpace(name) == "" {
		return WorksuiteDocResult{}, badInputError{"account name is required"}
	}
	acct, err := getAccount(ctx, call.Workspace, name)
	if err != nil {
		return WorksuiteDocResult{}, err
	}
	var deals []crmv1alpha1.Deal
	entityUIDs := []string{string(acct.UID)}
	if ok, _ := checkAllowed(ctx, call, dealsResource.Resource, "", "list"); ok {
		if all, dErr := listDeals(ctx, call.Workspace); dErr == nil {
			for _, d := range all {
				if d.Spec.AccountRef == name {
					deals = append(deals, d)
					if d.UID != "" {
						entityUIDs = append(entityUIDs, string(d.UID))
					}
				}
			}
		}
	}
	var contacts []crmv1alpha1.Contact
	if ok, _ := checkAllowed(ctx, call, contactsResource.Resource, "", "list"); ok {
		if all, cErr := listContacts(ctx, call.Workspace); cErr == nil {
			for _, c := range all {
				if c.Spec.AccountRef == name {
					contacts = append(contacts, c)
				}
			}
		}
	}
	acts, _ := crm.ListActivities(ctx, ws, crm.ActivityFilter{
		EntityUIDs:   entityUIDs,
		AllowedKinds: []string{crm.EntityKindAccount, crm.EntityKindDeal},
		Limit:        25,
	})
	now := time.Now().UTC()
	title := strings.TrimSpace(in.Title)
	if title == "" {
		display := acct.Spec.DisplayName
		if display == "" {
			display = acct.Name
		}
		title = fmt.Sprintf("Executive QBR: %s (%s)", display, now.Format("2006-01"))
	}
	docName := slugifyDealName("qbr-" + acct.Name)
	markdown := crm.BuildAccountQBRMarkdown(*acct, deals, contacts, acts, now)
	res, err := createWorksuiteDocument(ctx, call, in.Library, docName, title, markdown)
	if err != nil {
		return WorksuiteDocResult{}, err
	}
	if res.Available && res.Document != nil {
		act, logErr := crm.LogActivity(ctx, ws, crm.Activity{
			EntityKind:   crm.EntityKindAccount,
			EntityUID:    string(acct.UID),
			EntityName:   acct.Name,
			ActivityType: crm.ActivityNote,
			Subject:      "Created Worksuite QBR Doc: " + res.Document.Title,
			Body:         fmt.Sprintf("Document `%s` published in Worksuite library `%s`.", res.Document.Name, res.Library),
			Actor:        callerName(call),
			OccurredAt:   now,
		})
		if logErr == nil {
			res.Activity = act
			bumpAccountActivityStatus(ctx, call.Workspace, ws, acct.Name)
		}
	}
	return res, nil
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s accepts POST only", call.Resource))
	return false
}

func callerName(call addon.Call) string {
	if call.Caller == nil || strings.TrimSpace(call.Caller.GetName()) == "" {
		return "unknown"
	}
	return call.Caller.GetName()
}

type badInputError struct{ msg string }

func (e badInputError) Error() string { return e.msg }

func respondDomainError(w http.ResponseWriter, r *http.Request, err error) {
	var bad badInputError
	var vErr *verbcall.Error
	switch {
	case errors.As(err, &bad):
		addon.Fail(w, http.StatusBadRequest, "BadInput", bad.Error())
	case apierrors.IsNotFound(err):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case errors.As(err, &vErr):
		status := vErr.Status
		code := vErr.Code
		msg := vErr.Message
		if msg == "" {
			msg = vErr.Error()
		}
		if status >= 400 && status < 500 {
			if code == "" {
				code = "UpstreamRejected"
			}
			addon.Fail(w, status, code, msg)
			return
		}
		if code == "" {
			code = "UpstreamError"
		}
		addon.Fail(w, http.StatusBadGateway, code, msg)
	default:
		databaseFailed(w, r, err)
	}
}

func advanceDealStage(ctx context.Context, dyn dynamic.Interface, ws database.Workspace, name, actor string, in advanceStageInput) (map[string]any, error) {
	if strings.TrimSpace(name) == "" {
		return nil, badInputError{"deal name is required"}
	}
	target := strings.TrimSpace(in.Stage)
	deal, err := getDeal(ctx, dyn, name)
	if err != nil {
		return nil, err
	}
	if err := crm.ValidateStageTransition(deal.Spec.Stage, target, in.LossReason); err != nil {
		return nil, badInputError{err.Error()}
	}
	if in.Probability != nil && (*in.Probability < 0 || *in.Probability > 100) {
		return nil, badInputError{"probability must be between 0 and 100"}
	}

	prevStage := deal.Spec.Stage
	deal.Spec.Stage = target
	if in.Probability != nil {
		p := *in.Probability
		deal.Spec.Probability = &p
	} else {
		p := crm.DefaultProbabilityForStage(target)
		deal.Spec.Probability = &p
	}
	if target == crm.StageClosedLost {
		deal.Spec.LossReason = strings.TrimSpace(in.LossReason)
	} else if prevStage == crm.StageClosedLost {
		deal.Spec.LossReason = ""
	}
	if deal.Annotations == nil {
		deal.Annotations = map[string]string{}
	}
	deal.Annotations[crmv1alpha1.AnnotationLastStage] = target

	updatedDeal, err := updateDeal(ctx, dyn, deal)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	subject := fmt.Sprintf("Stage changed: %s → %s", crm.StageLabel(prevStage), crm.StageLabel(target))
	body := strings.TrimSpace(in.Note)
	if target == crm.StageClosedLost && strings.TrimSpace(in.LossReason) != "" {
		reasonLine := "Loss reason: " + strings.TrimSpace(in.LossReason)
		if body == "" {
			body = reasonLine
		} else {
			body = body + "\n" + reasonLine
		}
	}
	act, err := crm.LogActivity(ctx, ws, crm.Activity{
		EntityKind:   crm.EntityKindDeal,
		EntityUID:    string(updatedDeal.UID),
		EntityName:   updatedDeal.Name,
		ActivityType: crm.ActivityStageChange,
		Subject:      subject,
		Body:         body,
		Actor:        actor,
		OccurredAt:   now,
	})
	if err != nil {
		return nil, err
	}

	// Update status velocity and activity counter immediately for crisp UX.
	entered := metav1.NewTime(now)
	updatedDeal.Status.StageEnteredAt = &entered
	updatedDeal.Status.DaysInStage = 0
	if count, last, countErr := crm.CountActivities(ctx, ws, crm.EntityKindDeal, string(updatedDeal.UID)); countErr == nil {
		updatedDeal.Status.ActivityCount = count
		if last != nil {
			t := metav1.NewTime(*last)
			updatedDeal.Status.LastActivityAt = &t
		}
	}
	_, _ = updateDealStatus(ctx, dyn, updatedDeal)
	bumpAccountActivityStatus(ctx, dyn, ws, updatedDeal.Spec.AccountRef)

	return map[string]any{
		"deal":          updatedDeal,
		"previousStage": prevStage,
		"stage":         target,
		"activity":      act,
	}, nil
}

func logEntityActivity(ctx context.Context, dyn dynamic.Interface, ws database.Workspace, entityKind, name, actor string, in logActivityInput) (crm.Activity, error) {
	if !crm.IsValidUserActivityType(strings.TrimSpace(in.ActivityType)) {
		return crm.Activity{}, badInputError{"activityType must be one of note, call, email, meeting"}
	}
	if strings.TrimSpace(in.Subject) == "" {
		return crm.Activity{}, badInputError{"subject is required"}
	}
	occurredAt := time.Now().UTC()
	if strings.TrimSpace(in.OccurredAt) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(in.OccurredAt))
		if err != nil {
			return crm.Activity{}, badInputError{"occurredAt must be an RFC 3339 timestamp"}
		}
		occurredAt = t.UTC()
	}

	var uid, accountRef string
	var dealObj *crmv1alpha1.Deal
	var acctObj *crmv1alpha1.Account
	switch entityKind {
	case crm.EntityKindDeal:
		d, err := getDeal(ctx, dyn, name)
		if err != nil {
			return crm.Activity{}, err
		}
		uid = string(d.UID)
		accountRef = d.Spec.AccountRef
		dealObj = d
	case crm.EntityKindAccount:
		a, err := getAccount(ctx, dyn, name)
		if err != nil {
			return crm.Activity{}, err
		}
		uid = string(a.UID)
		accountRef = a.Name
		acctObj = a
	default:
		return crm.Activity{}, badInputError{"entityKind must be Account or Deal"}
	}

	act, err := crm.LogActivity(ctx, ws, crm.Activity{
		EntityKind:   entityKind,
		EntityUID:    uid,
		EntityName:   name,
		ActivityType: strings.TrimSpace(in.ActivityType),
		Subject:      strings.TrimSpace(in.Subject),
		Body:         strings.TrimSpace(in.Body),
		Actor:        actor,
		OccurredAt:   occurredAt,
	})
	if err != nil {
		return crm.Activity{}, err
	}

	if dealObj != nil {
		if count, last, countErr := crm.CountActivities(ctx, ws, crm.EntityKindDeal, uid); countErr == nil {
			dealObj.Status.ActivityCount = count
			if last != nil {
				t := metav1.NewTime(*last)
				dealObj.Status.LastActivityAt = &t
			}
			_, _ = updateDealStatus(ctx, dyn, dealObj)
		}
	}
	if acctObj != nil {
		bumpAccountActivityStatus(ctx, dyn, ws, acctObj.Name)
	} else if accountRef != "" {
		bumpAccountActivityStatus(ctx, dyn, ws, accountRef)
	}
	return act, nil
}

func bumpAccountActivityStatus(ctx context.Context, dyn dynamic.Interface, ws database.Workspace, accountName string) {
	acct, err := getAccount(ctx, dyn, accountName)
	if err != nil {
		return
	}
	deals, err := listDeals(ctx, dyn)
	if err != nil {
		return
	}
	var dealUIDs []string
	for _, d := range deals {
		if d.Spec.AccountRef == accountName && d.UID != "" {
			dealUIDs = append(dealUIDs, string(d.UID))
		}
	}
	count, last, err := crm.CountAccountActivities(ctx, ws, string(acct.UID), dealUIDs)
	if err != nil {
		return
	}
	acct.Status.ActivityCount = count
	if last != nil {
		t := metav1.NewTime(*last)
		acct.Status.LastActivityAt = &t
	}
	_, _ = updateAccountStatus(ctx, dyn, acct)
}

func toUnstructured(obj any) (*unstructured.Unstructured, error) {
	m, err := runtime.DefaultUnstructuredConverter.ToUnstructured(obj)
	if err != nil {
		return nil, err
	}
	return &unstructured.Unstructured{Object: m}, nil
}

func getAccount(ctx context.Context, dyn dynamic.Interface, name string) (*crmv1alpha1.Account, error) {
	u, err := dyn.Resource(accountsResource).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out crmv1alpha1.Account
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func getDeal(ctx context.Context, dyn dynamic.Interface, name string) (*crmv1alpha1.Deal, error) {
	u, err := dyn.Resource(dealsResource).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var out crmv1alpha1.Deal
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateDeal(ctx context.Context, dyn dynamic.Interface, deal *crmv1alpha1.Deal) (*crmv1alpha1.Deal, error) {
	u, err := toUnstructured(deal)
	if err != nil {
		return nil, err
	}
	res, err := dyn.Resource(dealsResource).Update(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out crmv1alpha1.Deal
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(res.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateDealStatus(ctx context.Context, dyn dynamic.Interface, deal *crmv1alpha1.Deal) (*crmv1alpha1.Deal, error) {
	u, err := toUnstructured(deal)
	if err != nil {
		return nil, err
	}
	res, err := dyn.Resource(dealsResource).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out crmv1alpha1.Deal
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(res.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateAccountStatus(ctx context.Context, dyn dynamic.Interface, acct *crmv1alpha1.Account) (*crmv1alpha1.Account, error) {
	u, err := toUnstructured(acct)
	if err != nil {
		return nil, err
	}
	res, err := dyn.Resource(accountsResource).UpdateStatus(ctx, u, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out crmv1alpha1.Account
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(res.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func createDealObject(ctx context.Context, dyn dynamic.Interface, deal *crmv1alpha1.Deal) (*crmv1alpha1.Deal, error) {
	u, err := toUnstructured(deal)
	if err != nil {
		return nil, err
	}
	res, err := dyn.Resource(dealsResource).Create(ctx, u, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	var out crmv1alpha1.Deal
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(res.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func listAccounts(ctx context.Context, dyn dynamic.Interface) ([]crmv1alpha1.Account, error) {
	ul, err := dyn.Resource(accountsResource).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]crmv1alpha1.Account, 0, len(ul.Items))
	for _, item := range ul.Items {
		var a crmv1alpha1.Account
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &a); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func listContacts(ctx context.Context, dyn dynamic.Interface) ([]crmv1alpha1.Contact, error) {
	ul, err := dyn.Resource(contactsResource).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]crmv1alpha1.Contact, 0, len(ul.Items))
	for _, item := range ul.Items {
		var c crmv1alpha1.Contact
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func listDeals(ctx context.Context, dyn dynamic.Interface) ([]crmv1alpha1.Deal, error) {
	ul, err := dyn.Resource(dealsResource).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]crmv1alpha1.Deal, 0, len(ul.Items))
	for _, item := range ul.Items {
		var d crmv1alpha1.Deal
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}
