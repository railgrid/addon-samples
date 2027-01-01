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

package controllers

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/dynamic"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	errorsv1alpha1 "github.com/railgrid/addon-samples/addons/error-triage/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/error-triage/providers"
)

const (
	// SecretNamespace is where referenced provider API token Secrets live.
	SecretNamespace = "default"
	// SecretOwnerLabel must match the add-on's core secrets claim.
	SecretOwnerLabel = "railgrid.ai/owner"
	// SecretOwnerValue is the expected label value.
	SecretOwnerValue = "error-triage"

	defaultPollIntervalMinutes = 5
	errorBackoffInterval       = time.Minute
)

var secretsGVR = schema.GroupVersionResource{Group: "", Version: "v1", Resource: "secrets"}

// ErrorSourceReconciler validates ErrorSources, polls external/mock providers
// via RequeueAfter, and upserts ErrorIssue objects in the workspace.
type ErrorSourceReconciler struct {
	manager  mcmanager.Manager
	registry *providers.Registry
}

// SetupErrorSources registers the ErrorSource reconciler on mgr.
func SetupErrorSources(registry *providers.Registry) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("errorsource").
			For(&errorsv1alpha1.ErrorSource{}).
			Complete(&ErrorSourceReconciler{manager: mgr, registry: registry})
	}
}

// ReadProviderToken fetches the API token from default/<secretRef> using the
// dynamic client scoped by the add-on's labeled secrets claim.
// The token value is never logged or included in returned errors.
func ReadProviderToken(ctx context.Context, dyn dynamic.Interface, secretRef string) (string, error) {
	name := strings.TrimSpace(secretRef)
	if name == "" {
		return "", fmt.Errorf("secretRef is required")
	}
	obj, err := dyn.Resource(secretsGVR).Namespace(SecretNamespace).Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		return "", fmt.Errorf("secret %s/%s not found (ensure label %s=%s is set)", SecretNamespace, name, SecretOwnerLabel, SecretOwnerValue)
	}
	if apierrors.IsForbidden(err) {
		return "", fmt.Errorf("secret %s/%s is not accessible (ensure label %s=%s is set)", SecretNamespace, name, SecretOwnerLabel, SecretOwnerValue)
	}
	if err != nil {
		return "", fmt.Errorf("reading secret %s/%s failed", SecretNamespace, name)
	}
	data, _, _ := unstructuredStringMap(obj.Object, "data")
	for _, key := range []string{"token", "apiKey", "api_key"} {
		if encoded, ok := data[key]; ok && encoded != "" {
			raw, decErr := base64.StdEncoding.DecodeString(encoded)
			if decErr != nil {
				return "", fmt.Errorf("secret %s/%s key %q is not valid base64", SecretNamespace, name, key)
			}
			if token := strings.TrimSpace(string(raw)); token != "" {
				return token, nil
			}
		}
	}
	return "", fmt.Errorf("secret %s/%s is missing non-empty key \"token\"", SecretNamespace, name)
}

func unstructuredStringMap(obj map[string]any, field string) (map[string]string, bool, error) {
	raw, ok := obj[field]
	if !ok || raw == nil {
		return nil, false, nil
	}
	m, ok := raw.(map[string]any)
	if !ok {
		return nil, false, fmt.Errorf("field %s is not a map", field)
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		if s, ok := v.(string); ok {
			out[k] = s
		}
	}
	return out, true, nil
}

func validateSource(src *errorsv1alpha1.ErrorSource) (string, int32, error) {
	providerName := strings.ToLower(strings.TrimSpace(src.Spec.Provider))
	if providerName == "" {
		providerName = errorsv1alpha1.ProviderMock
	}
	switch providerName {
	case errorsv1alpha1.ProviderMock, errorsv1alpha1.ProviderSentry, errorsv1alpha1.ProviderRollbar:
	default:
		return "", 0, fmt.Errorf("unsupported provider %q (expected mock, sentry, or rollbar)", src.Spec.Provider)
	}
	if base := strings.TrimSpace(src.Spec.BaseURL); base != "" {
		u, err := url.Parse(base)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return "", 0, fmt.Errorf("baseURL must be a valid http or https URL")
		}
	}
	if providerName == errorsv1alpha1.ProviderSentry {
		if strings.TrimSpace(src.Spec.Organization) == "" || strings.TrimSpace(src.Spec.Project) == "" {
			return "", 0, fmt.Errorf("sentry sources require organization and project")
		}
		if strings.TrimSpace(src.Spec.SecretRef) == "" {
			return "", 0, fmt.Errorf("sentry sources require secretRef")
		}
	}
	if providerName == errorsv1alpha1.ProviderRollbar {
		if strings.TrimSpace(src.Spec.SecretRef) == "" {
			return "", 0, fmt.Errorf("rollbar sources require secretRef")
		}
	}
	interval := src.Spec.PollIntervalMinutes
	if interval < 1 {
		interval = defaultPollIntervalMinutes
	}
	return providerName, interval, nil
}

func (r *ErrorSourceReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	cl := workspace.GetClient()

	var src errorsv1alpha1.ErrorSource
	if err := cl.Get(ctx, req.NamespacedName, &src); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	if !src.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, nil
	}

	providerName, intervalMinutes, valErr := validateSource(&src)
	if valErr != nil {
		r.updateStatus(ctx, cl, &src, metav1.ConditionFalse, "InvalidSpec", valErr.Error(), metav1.ConditionFalse, "InvalidSpec", valErr.Error(), valErr.Error(), nil)
		return ctrl.Result{}, nil
	}

	prov, err := r.registry.Get(providerName)
	if err != nil {
		r.updateStatus(ctx, cl, &src, metav1.ConditionFalse, "UnsupportedProvider", err.Error(), metav1.ConditionFalse, "UnsupportedProvider", err.Error(), err.Error(), nil)
		return ctrl.Result{}, nil
	}

	cfg := providers.SourceConfig{
		Organization: strings.TrimSpace(src.Spec.Organization),
		Project:      strings.TrimSpace(src.Spec.Project),
		BaseURL:      strings.TrimSpace(src.Spec.BaseURL),
	}
	if providerName != errorsv1alpha1.ProviderMock {
		dyn, err := dynamic.NewForConfig(workspace.GetConfig())
		if err != nil {
			msg := "could not initialize workspace client for secret lookup"
			r.updateStatus(ctx, cl, &src, metav1.ConditionTrue, "Valid", "Source spec is valid.", metav1.ConditionFalse, "ClientError", msg, msg, nil)
			return ctrl.Result{RequeueAfter: errorBackoffInterval}, nil
		}
		token, err := ReadProviderToken(ctx, dyn, src.Spec.SecretRef)
		if err != nil {
			r.updateStatus(ctx, cl, &src, metav1.ConditionTrue, "Valid", "Source spec is valid.", metav1.ConditionFalse, "SecretUnavailable", err.Error(), err.Error(), nil)
			return ctrl.Result{RequeueAfter: errorBackoffInterval}, nil
		}
		cfg.Token = token
	}

	fetched, err := prov.ListIssues(ctx, cfg)
	if err != nil {
		r.updateStatus(ctx, cl, &src, metav1.ConditionTrue, "Valid", "Source spec is valid.", metav1.ConditionFalse, "SyncFailed", err.Error(), err.Error(), nil)
		return ctrl.Result{RequeueAfter: errorBackoffInterval}, nil
	}

	if err := upsertFetchedIssues(ctx, cl, src.Name, fetched); err != nil {
		msg := fmt.Sprintf("failed to sync issues: %v", err)
		r.updateStatus(ctx, cl, &src, metav1.ConditionTrue, "Valid", "Source spec is valid.", metav1.ConditionFalse, "SyncFailed", msg, msg, nil)
		return ctrl.Result{RequeueAfter: errorBackoffInterval}, nil
	}

	openCount, err := countOpenIssues(ctx, cl, src.Name)
	if err != nil {
		return ctrl.Result{RequeueAfter: errorBackoffInterval}, err
	}

	now := metav1.NewTime(time.Now().UTC())
	src.Status.OpenIssueCount = openCount
	r.updateStatus(
		ctx,
		cl,
		&src,
		metav1.ConditionTrue, "Valid", "Source spec is valid.",
		metav1.ConditionTrue, "Synced", fmt.Sprintf("Synced %d issue(s) from %s (%d open).", len(fetched), providerName, openCount),
		"",
		&now,
	)

	return ctrl.Result{RequeueAfter: time.Duration(intervalMinutes) * time.Minute}, nil
}

func upsertFetchedIssues(ctx context.Context, cl client.Client, sourceName string, fetched []providers.FetchedIssue) error {
	for _, item := range fetched {
		if strings.TrimSpace(item.ExternalID) == "" || strings.TrimSpace(item.Title) == "" {
			continue
		}
		objName := providers.IssueObjectName(sourceName, item.ExternalID)
		var existing errorsv1alpha1.ErrorIssue
		err := cl.Get(ctx, types.NamespacedName{Name: objName}, &existing)
		desiredSpec := errorsv1alpha1.ErrorIssueSpec{
			SourceRef:    sourceName,
			ExternalID:   item.ExternalID,
			Title:        item.Title,
			Culprit:      item.Culprit,
			Service:      item.Service,
			Level:        providers.NormalizeLevel(item.Level),
			EventCount:   item.EventCount,
			UserCount:    item.UserCount,
			FirstSeen:    item.FirstSeen,
			LastSeen:     item.LastSeen,
			StackSummary: item.StackSummary,
		}
		if apierrors.IsNotFound(err) {
			issue := errorsv1alpha1.ErrorIssue{
				ObjectMeta: metav1.ObjectMeta{
					Name: objName,
					Labels: map[string]string{
						"errors.samples.railgrid.ai/source": sourceName,
					},
				},
				Spec: desiredSpec,
			}
			if err := cl.Create(ctx, &issue); err != nil && !apierrors.IsAlreadyExists(err) {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		// Preserve user-controlled repositoryRef when syncing.
		desiredSpec.RepositoryRef = existing.Spec.RepositoryRef
		if existing.Spec == desiredSpec {
			continue
		}
		existing.Spec = desiredSpec
		if err := cl.Update(ctx, &existing); err != nil {
			return err
		}
	}
	return nil
}

func countOpenIssues(ctx context.Context, cl client.Client, sourceName string) (int, error) {
	var list errorsv1alpha1.ErrorIssueList
	if err := cl.List(ctx, &list); err != nil {
		return 0, err
	}
	open := 0
	for _, iss := range list.Items {
		if iss.Spec.SourceRef != sourceName {
			continue
		}
		switch iss.Status.Phase {
		case "", errorsv1alpha1.PhaseUnresolved, errorsv1alpha1.PhaseTriaged:
			open++
		}
	}
	return open, nil
}

func (r *ErrorSourceReconciler) updateStatus(
	ctx context.Context,
	cl client.Client,
	src *errorsv1alpha1.ErrorSource,
	valStatus metav1.ConditionStatus, valReason, valMsg string,
	readyStatus metav1.ConditionStatus, readyReason, readyMsg string,
	lastError string,
	lastSyncedAt *metav1.Time,
) {
	valCond := metav1.Condition{
		Type:               errorsv1alpha1.ConditionValidated,
		Status:             valStatus,
		Reason:             valReason,
		Message:            valMsg,
		ObservedGeneration: src.Generation,
	}
	readyCond := metav1.Condition{
		Type:               errorsv1alpha1.ConditionReady,
		Status:             readyStatus,
		Reason:             readyReason,
		Message:            readyMsg,
		ObservedGeneration: src.Generation,
	}

	curVal := meta.FindStatusCondition(src.Status.Conditions, errorsv1alpha1.ConditionValidated)
	curReady := meta.FindStatusCondition(src.Status.Conditions, errorsv1alpha1.ConditionReady)
	if lastSyncedAt == nil &&
		src.Status.ObservedGeneration == src.Generation &&
		src.Status.LastError == lastError &&
		curVal != nil && curVal.Status == valCond.Status && curVal.Reason == valCond.Reason && curVal.Message == valCond.Message &&
		curReady != nil && curReady.Status == readyCond.Status && curReady.Reason == readyCond.Reason && curReady.Message == readyCond.Message {
		return
	}

	src.Status.ObservedGeneration = src.Generation
	src.Status.LastError = lastError
	if lastSyncedAt != nil {
		src.Status.LastSyncedAt = lastSyncedAt
	}
	meta.SetStatusCondition(&src.Status.Conditions, valCond)
	meta.SetStatusCondition(&src.Status.Conditions, readyCond)
	_ = cl.Status().Update(ctx, src)
}
