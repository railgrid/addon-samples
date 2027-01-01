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

// Package controllers holds the contracts add-on's reconcilers.
package controllers

import (
	"context"
	"fmt"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	"github.com/railgrid/railgrid/pkg/addons/sdk/database"

	contractsv1alpha1 "github.com/railgrid/addon-samples/addons/contracts/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/contracts/contracts"
)

// AgreementReconciler maintains the audit finalizer, canonical document hash,
// live SHA-256 signature chain verification, and renewal risk status.
type AgreementReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// ContractTemplateReconciler aggregates agreement and active counts across all
// agreements referencing each ContractTemplate in a workspace.
type ContractTemplateReconciler struct {
	manager mcmanager.Manager
}

// SetupAgreements registers AgreementReconciler on mgr.
func SetupAgreements(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("agreement").
			For(&contractsv1alpha1.Agreement{}).
			Complete(&AgreementReconciler{manager: mgr, db: db})
	}
}

// SetupTemplates registers ContractTemplateReconciler on mgr.
func SetupTemplates() func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("contract-template").
			For(&contractsv1alpha1.ContractTemplate{}).
			Watches(&contractsv1alpha1.Agreement{}, mchandler.EnqueueRequestsFromMapFunc(func(_ context.Context, obj client.Object) []reconcile.Request {
				ag, ok := obj.(*contractsv1alpha1.Agreement)
				if !ok || ag.Spec.TemplateRef == "" {
					return nil
				}
				return []reconcile.Request{{NamespacedName: types.NamespacedName{Name: ag.Spec.TemplateRef}}}
			})).
			Complete(&ContractTemplateReconciler{manager: mgr})
	}
}

// Reconcile reconciles one Agreement against its live PostgreSQL signature chain.
func (r *AgreementReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	rows := r.db.Workspace(string(req.ClusterName))

	var ag contractsv1alpha1.Agreement
	if err := kube.Get(ctx, req.NamespacedName, &ag); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !ag.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&ag, contractsv1alpha1.FinalizerAudit) {
			return ctrl.Result{}, nil
		}
		if err := contracts.DeleteAgreementRows(ctx, rows, string(ag.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&ag, contractsv1alpha1.FinalizerAudit)
		return ctrl.Result{}, kube.Update(ctx, &ag)
	}

	specChanged := false
	if controllerutil.AddFinalizer(&ag, contractsv1alpha1.FinalizerAudit) {
		specChanged = true
	}
	if ag.Spec.DocumentSHA256 == "" {
		ag.Spec.DocumentSHA256 = contracts.ComputeDocumentHash(ag.Spec.Title, ag.Spec.Counterparty, ag.Spec.BodyMarkdown)
		specChanged = true
	}
	if ag.Spec.State == "" {
		ag.Spec.State = contractsv1alpha1.StateDraft
		specChanged = true
	}
	if specChanged {
		return ctrl.Result{}, kube.Update(ctx, &ag)
	}

	sigs, err := contracts.ListSignatures(ctx, rows, string(ag.UID))
	if err != nil {
		setAgreementCondition(&ag, metav1.ConditionFalse, "DatabaseUnavailable", "Could not read signature chain from PostgreSQL; retrying.")
		_ = kube.Status().Update(ctx, &ag)
		return ctrl.Result{}, err
	}

	chain := contracts.VerifySignatureChain(sigs)
	risk, days, hasExpiry := contracts.RenewalRisk(ag.Spec.State, ag.Spec.ExpiresAt, time.Now().UTC())
	days32 := int32(0)
	if hasExpiry {
		days32 = int32(days)
	}
	signerCount := int32(len(ag.Spec.Signers))
	signedCount := int32(len(sigs))

	condStatus := metav1.ConditionTrue
	condReason := "Verified"
	condMsg := fmt.Sprintf("Signature chain verified (%d/%d signed, risk=%s).", signedCount, signerCount, risk)
	if !chain.Valid {
		condStatus = metav1.ConditionFalse
		condReason = "ChainBroken"
		condMsg = chain.BrokenReason
	}

	prevCond := meta.FindStatusCondition(ag.Status.Conditions, contractsv1alpha1.ConditionReady)
	unchanged := ag.Status.ObservedGeneration == ag.Generation &&
		ag.Status.SignerCount == signerCount &&
		ag.Status.SignedCount == signedCount &&
		ag.Status.ChainValid == chain.Valid &&
		ag.Status.ChainHeadHash == chain.HeadHash &&
		ag.Status.DaysUntilExpiry == days32 &&
		ag.Status.RenewalRisk == risk &&
		prevCond != nil &&
		prevCond.Status == condStatus &&
		prevCond.Reason == condReason &&
		prevCond.Message == condMsg

	if unchanged {
		return ctrl.Result{}, nil
	}

	ag.Status.SignerCount = signerCount
	ag.Status.SignedCount = signedCount
	ag.Status.ChainValid = chain.Valid
	ag.Status.ChainHeadHash = chain.HeadHash
	ag.Status.DaysUntilExpiry = days32
	ag.Status.RenewalRisk = risk
	ag.Status.ObservedGeneration = ag.Generation
	setAgreementCondition(&ag, condStatus, condReason, condMsg)

	return ctrl.Result{}, kube.Status().Update(ctx, &ag)
}

func setAgreementCondition(ag *contractsv1alpha1.Agreement, status metav1.ConditionStatus, reason, message string) {
	meta.SetStatusCondition(&ag.Status.Conditions, metav1.Condition{
		Type:               contractsv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: ag.Generation,
	})
}

// Reconcile aggregates Agreement counts onto one ContractTemplate.
func (r *ContractTemplateReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()

	var tmpl contractsv1alpha1.ContractTemplate
	if err := kube.Get(ctx, req.NamespacedName, &tmpl); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var list contractsv1alpha1.AgreementList
	if err := kube.List(ctx, &list); err != nil {
		return ctrl.Result{}, err
	}
	var total, active int32
	for _, ag := range list.Items {
		if ag.Spec.TemplateRef != tmpl.Name {
			continue
		}
		total++
		switch contracts.EffectiveState(ag.Spec.State) {
		case contractsv1alpha1.StateSent, contractsv1alpha1.StatePartiallySigned, contractsv1alpha1.StateSigned:
			active++
		}
	}

	prevCond := meta.FindStatusCondition(tmpl.Status.Conditions, contractsv1alpha1.ConditionReady)
	msg := fmt.Sprintf("%d agreements (%d active).", total, active)
	if tmpl.Status.ObservedGeneration == tmpl.Generation &&
		tmpl.Status.AgreementCount == total &&
		tmpl.Status.ActiveCount == active &&
		prevCond != nil && prevCond.Status == metav1.ConditionTrue && prevCond.Message == msg {
		return ctrl.Result{}, nil
	}

	tmpl.Status.AgreementCount = total
	tmpl.Status.ActiveCount = active
	tmpl.Status.ObservedGeneration = tmpl.Generation
	meta.SetStatusCondition(&tmpl.Status.Conditions, metav1.Condition{
		Type:               contractsv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Reconciled",
		Message:            msg,
		ObservedGeneration: tmpl.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &tmpl)
}
