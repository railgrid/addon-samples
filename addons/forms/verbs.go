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
	"fmt"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/dynamic"
	"k8s.io/klog/v2"

	formsv1alpha1 "github.com/railgrid/addon-samples/addons/forms/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/forms/forms"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

type submitInput struct {
	Answers         map[string]any `json:"answers"`
	SubmittedBy     string         `json:"submittedBy,omitempty"`
	Source          string         `json:"source,omitempty"`
	DurationSeconds int            `json:"durationSeconds,omitempty"`
	SubmittedAt     string         `json:"submittedAt,omitempty"`
}

type deleteSubmissionInput struct {
	ID string `json:"id"`
}

// verbs declares all mutating actions exposed on cluster-scoped Form objects.
// Every handler verifies caller authorization via call.Allowed and decodes
// payloads via addon.Input ({"input": ...} envelope).
func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{
			Resource: formsResource.Resource,
			Name:     "submit",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccessForm(r.Context(), call, call.Name, "get"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in submitInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				form, err := getForm(r.Context(), call.Workspace, call.Name)
				if err != nil {
					handleFormLookupError(w, call.Name, err)
					return
				}
				if forms.EffectiveStatus(form.Spec.Status) != formsv1alpha1.FormStatePublished {
					addon.Fail(w, http.StatusConflict, "FormNotPublished",
						fmt.Sprintf("form %q is %s and does not accept submissions", form.Name, forms.EffectiveStatus(form.Spec.Status)))
					return
				}
				if in.DurationSeconds < 0 {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "durationSeconds must be zero or positive")
					return
				}
				answers, err := forms.ValidateAnswers(form.Spec.Fields, in.Answers)
				if err != nil {
					addon.Fail(w, http.StatusBadRequest, "ValidationFailed", err.Error())
					return
				}

				submittedBy := strings.TrimSpace(in.SubmittedBy)
				if submittedBy == "" && call.Caller != nil {
					submittedBy = strings.TrimSpace(call.Caller.GetName())
				}
				if submittedBy == "" {
					if !form.Spec.AllowAnonymous {
						addon.Fail(w, http.StatusForbidden, "AnonymousDisallowed", "this form requires an authenticated submitter")
						return
					}
					submittedBy = "anonymous"
				}
				if len(submittedBy) > 200 {
					submittedBy = submittedBy[:200]
				}
				source := strings.TrimSpace(in.Source)
				if source == "" {
					source = "console"
				}
				submittedAt := time.Now().UTC()
				if strings.TrimSpace(in.SubmittedAt) != "" {
					if parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(in.SubmittedAt)); err == nil && !parsed.After(time.Now().Add(time.Minute)) {
						submittedAt = parsed.UTC()
					}
				}

				sub := forms.Submission{
					ID:              forms.NewID(),
					FormUID:         string(form.UID),
					FormName:        form.Name,
					SubmittedBy:     submittedBy,
					Answers:         answers,
					Source:          source,
					DurationSeconds: in.DurationSeconds,
					SubmittedAt:     submittedAt,
				}
				ws := db.Workspace(call.Cluster)
				if err := forms.Insert(r.Context(), ws, sub); err != nil {
					databaseFailed(w, r, err)
					return
				}
				count := refreshFormStatus(r.Context(), call.Workspace, ws, form)
				msg := strings.TrimSpace(form.Spec.ConfirmationMessage)
				if msg == "" {
					msg = "Thank you — your response has been recorded."
				}
				addon.Result(w, map[string]any{
					"submission":          sub,
					"confirmationMessage": msg,
					"submissionCount":     count,
				})
			},
		},
		{
			Resource: formsResource.Resource,
			Name:     "publish",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccessForm(r.Context(), call, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var _empty map[string]any
				if err := addon.Input(r, &_empty); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				form, err := getForm(r.Context(), call.Workspace, call.Name)
				if err != nil {
					handleFormLookupError(w, call.Name, err)
					return
				}
				form.Spec.Status = formsv1alpha1.FormStatePublished
				if err := forms.ValidateSpec(&form.Spec); err != nil {
					addon.Fail(w, http.StatusBadRequest, "ValidationFailed", err.Error())
					return
				}
				if len(form.Spec.Fields) == 0 {
					addon.Fail(w, http.StatusBadRequest, "ValidationFailed", "add at least one field before publishing a form")
					return
				}
				updated, err := updateForm(r.Context(), call.Workspace, form)
				if err != nil {
					addon.Fail(w, http.StatusInternalServerError, "UpdateFailed", err.Error())
					return
				}
				addon.Result(w, map[string]any{"name": updated.Name, "status": updated.Spec.Status})
			},
		},
		{
			Resource: formsResource.Resource,
			Name:     "close",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccessForm(r.Context(), call, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var _empty map[string]any
				if err := addon.Input(r, &_empty); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				form, err := getForm(r.Context(), call.Workspace, call.Name)
				if err != nil {
					handleFormLookupError(w, call.Name, err)
					return
				}
				form.Spec.Status = formsv1alpha1.FormStateClosed
				updated, err := updateForm(r.Context(), call.Workspace, form)
				if err != nil {
					addon.Fail(w, http.StatusInternalServerError, "UpdateFailed", err.Error())
					return
				}
				addon.Result(w, map[string]any{"name": updated.Name, "status": updated.Spec.Status})
			},
		},
		{
			Resource: formsResource.Resource,
			Name:     "delete-submission",
			Handle: func(w http.ResponseWriter, r *http.Request, call addon.Call) {
				if !onlyPOST(w, r, call) {
					return
				}
				if err := mayAccessForm(r.Context(), call, call.Name, "update"); err != nil {
					addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
					return
				}
				var in deleteSubmissionInput
				if err := addon.Input(r, &in); err != nil {
					addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
					return
				}
				id := strings.TrimSpace(in.ID)
				if id == "" {
					addon.Fail(w, http.StatusBadRequest, "BadInput", "submission id is required")
					return
				}
				form, err := getForm(r.Context(), call.Workspace, call.Name)
				if err != nil {
					handleFormLookupError(w, call.Name, err)
					return
				}
				ws := db.Workspace(call.Cluster)
				deleted, err := forms.DeleteByID(r.Context(), ws, string(form.UID), id)
				if err != nil {
					databaseFailed(w, r, err)
					return
				}
				if !deleted {
					addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("submission %q not found on form %q", id, form.Name))
					return
				}
				count := refreshFormStatus(r.Context(), call.Workspace, ws, form)
				addon.Result(w, map[string]any{"deleted": true, "id": id, "submissionCount": count})
			},
		},
	}
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("verb %s only accepts POST", call.Resource))
	return false
}

func handleFormLookupError(w http.ResponseWriter, name string, err error) {
	if apierrors.IsNotFound(err) {
		addon.Fail(w, http.StatusNotFound, "NotFound", fmt.Sprintf("form %q was not found", name))
		return
	}
	addon.Fail(w, http.StatusInternalServerError, "LookupFailed", err.Error())
}

func getForm(ctx context.Context, dyn dynamic.Interface, name string) (*formsv1alpha1.Form, error) {
	obj, err := dyn.Resource(formsResource).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var f formsv1alpha1.Form
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(obj.Object, &f); err != nil {
		return nil, fmt.Errorf("decoding form %q: %w", name, err)
	}
	return &f, nil
}

func listForms(ctx context.Context, dyn dynamic.Interface) ([]formsv1alpha1.Form, error) {
	list, err := dyn.Resource(formsResource).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]formsv1alpha1.Form, 0, len(list.Items))
	for _, item := range list.Items {
		var f formsv1alpha1.Form
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &f); err != nil {
			return nil, fmt.Errorf("decoding form %q: %w", item.GetName(), err)
		}
		out = append(out, f)
	}
	return out, nil
}

func findForm(ctx context.Context, dyn dynamic.Interface, name, uid string) (*formsv1alpha1.Form, error) {
	if strings.TrimSpace(name) != "" {
		return getForm(ctx, dyn, strings.TrimSpace(name))
	}
	if strings.TrimSpace(uid) == "" {
		return nil, fmt.Errorf("either form or formUID is required")
	}
	all, err := listForms(ctx, dyn)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if string(all[i].UID) == strings.TrimSpace(uid) {
			return &all[i], nil
		}
	}
	return nil, apierrors.NewNotFound(formsResource.GroupResource(), uid)
}

func createForm(ctx context.Context, dyn dynamic.Interface, f *formsv1alpha1.Form) (*formsv1alpha1.Form, error) {
	f.TypeMeta = metav1.TypeMeta{
		APIVersion: formsv1alpha1.SchemeGroupVersion.String(),
		Kind:       "Form",
	}
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(f)
	if err != nil {
		return nil, err
	}
	created, err := dyn.Resource(formsResource).Create(ctx, &unstructured.Unstructured{Object: raw}, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	var out formsv1alpha1.Form
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(created.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func updateForm(ctx context.Context, dyn dynamic.Interface, f *formsv1alpha1.Form) (*formsv1alpha1.Form, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(f)
	if err != nil {
		return nil, err
	}
	updated, err := dyn.Resource(formsResource).Update(ctx, &unstructured.Unstructured{Object: raw}, metav1.UpdateOptions{})
	if err != nil {
		return nil, err
	}
	var out formsv1alpha1.Form
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(updated.Object, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func refreshFormStatus(ctx context.Context, dyn dynamic.Interface, ws database.Workspace, form *formsv1alpha1.Form) int {
	stats, err := forms.Stats(ctx, ws, string(form.UID))
	if err != nil {
		klog.FromContext(ctx).Error(err, "could not read submission stats for status refresh", "form", form.Name)
		return form.Status.SubmissionCount
	}
	completionRate := "0%"
	if stats.SubmissionCount > 0 {
		if subs, err := forms.List(ctx, ws, forms.Filter{FormUID: string(form.UID), Limit: 1000}); err == nil {
			completionRate = forms.CompletionRateString(form.Spec.Fields, subs)
		}
	}
	var lastAt *metav1.Time
	if stats.LastSubmissionAt != nil {
		t := metav1.NewTime(stats.LastSubmissionAt.UTC())
		lastAt = &t
	}
	form.Status.SubmissionCount = stats.SubmissionCount
	form.Status.LastSubmissionAt = lastAt
	form.Status.CompletionRate = completionRate
	form.Status.ObservedGeneration = form.Generation
	meta.SetStatusCondition(&form.Status.Conditions, metav1.Condition{
		Type:               formsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Synced",
		Message:            fmt.Sprintf("Form %s (%d fields, %d submissions).", forms.EffectiveStatus(form.Spec.Status), len(form.Spec.Fields), stats.SubmissionCount),
		ObservedGeneration: form.Generation,
	})
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(form)
	if err != nil {
		return stats.SubmissionCount
	}
	if _, err := dyn.Resource(formsResource).UpdateStatus(ctx, &unstructured.Unstructured{Object: raw}, metav1.UpdateOptions{}); err != nil {
		klog.FromContext(ctx).V(2).Info("status refresh deferred to reconciler", "form", form.Name, "err", err.Error())
	}
	return stats.SubmissionCount
}
