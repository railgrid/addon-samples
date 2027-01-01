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

// Package controllers holds the surveys add-on's reconcilers for Survey and
// Campaign objects across every workspace that binds the add-on.
package controllers

import (
	"context"
	"fmt"
	"math"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/cluster"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	ctrlhandler "sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
	mcbuilder "sigs.k8s.io/multicluster-runtime/pkg/builder"
	mchandler "sigs.k8s.io/multicluster-runtime/pkg/handler"
	mcmanager "sigs.k8s.io/multicluster-runtime/pkg/manager"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	surveysv1alpha1 "github.com/railgrid/addon-samples/addons/surveys/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/surveys/surveys"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// Finalizer holds a Survey until its response rows are deleted from Postgres.
const Finalizer = "surveys.samples.railgrid.ai/responses"

// SurveyReconciler manages the cleanup finalizer and computes live score
// rollups in Survey.status from survey_responses.
type SurveyReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupSurveys registers the Survey reconciler on mgr.
func SetupSurveys(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		return mcbuilder.ControllerManagedBy(mgr).
			Named("survey").
			For(&surveysv1alpha1.Survey{}).
			Complete(&SurveyReconciler{manager: mgr, db: db})
	}
}

// Reconcile ensures the cleanup finalizer is present, deletes response rows on
// Survey deletion, and updates Survey.status with exact rolled-up metrics.
func (r *SurveyReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var survey surveysv1alpha1.Survey
	if err := kube.Get(ctx, req.NamespacedName, &survey); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	if !survey.DeletionTimestamp.IsZero() {
		if !controllerutil.ContainsFinalizer(&survey, Finalizer) {
			return ctrl.Result{}, nil
		}
		if err := surveys.DeleteSurveyRows(ctx, ws, string(survey.UID)); err != nil {
			return ctrl.Result{}, err
		}
		controllerutil.RemoveFinalizer(&survey, Finalizer)
		return ctrl.Result{}, kube.Update(ctx, &survey)
	}

	if controllerutil.AddFinalizer(&survey, Finalizer) {
		return ctrl.Result{}, kube.Update(ctx, &survey)
	}

	surveyType := survey.Spec.Type
	if surveyType == "" {
		surveyType = surveysv1alpha1.SurveyTypeNPS
	}
	rollup, err := surveys.SummarizeSurvey(ctx, ws, string(survey.UID), surveyType)
	if err != nil {
		_ = setSurveyStatus(ctx, kube, &survey, nil, metav1.ConditionFalse, "DatabaseUnavailable", "Could not compute survey metrics from the database; retrying.")
		return ctrl.Result{}, err
	}

	msg := fmt.Sprintf("%d responses recorded; score %d.", rollup.ResponseCount, rollup.Score)
	return ctrl.Result{}, setSurveyStatus(ctx, kube, &survey, &rollup, metav1.ConditionTrue, "Synchronized", msg)
}

func setSurveyStatus(ctx context.Context, kube client.Client, survey *surveysv1alpha1.Survey, rollup *surveys.Rollup, status metav1.ConditionStatus, reason, message string) error {
	if rollup != nil {
		survey.Status.ResponseCount = rollup.ResponseCount
		survey.Status.Score = rollup.Score
		survey.Status.PromotersCount = rollup.PromotersCount
		survey.Status.PassivesCount = rollup.PassivesCount
		survey.Status.DetractorsCount = rollup.DetractorsCount
		if rollup.LastResponseAt != nil {
			ts := metav1.NewTime(*rollup.LastResponseAt)
			survey.Status.LastResponseAt = &ts
		} else {
			survey.Status.LastResponseAt = nil
		}
		survey.Status.ObservedGeneration = survey.Generation
	}
	meta.SetStatusCondition(&survey.Status.Conditions, metav1.Condition{
		Type:               surveysv1alpha1.ConditionReady,
		Status:             status,
		Reason:             reason,
		Message:            message,
		ObservedGeneration: survey.Generation,
	})
	return kube.Status().Update(ctx, survey)
}

// CampaignReconciler watches Campaigns and Surveys to keep Campaign.status
// synchronized with attributed response counts, completionPct, and score.
type CampaignReconciler struct {
	manager mcmanager.Manager
	db      *database.DB
}

// SetupCampaigns registers the Campaign reconciler on mgr.
func SetupCampaigns(db *database.DB) func(mcmanager.Manager) error {
	return func(mgr mcmanager.Manager) error {
		r := &CampaignReconciler{manager: mgr, db: db}
		return mcbuilder.ControllerManagedBy(mgr).
			Named("campaign").
			For(&surveysv1alpha1.Campaign{}).
			Watches(&surveysv1alpha1.Survey{}, r.watchSurveyToCampaigns()).
			Complete(r)
	}
}

func (r *CampaignReconciler) watchSurveyToCampaigns() mchandler.EventHandlerFunc {
	return func(clusterName multicluster.ClusterName, cl cluster.Cluster) mchandler.EventHandler {
		kube := cl.GetClient()
		return mchandler.ForCluster(ctrlhandler.EnqueueRequestsFromMapFunc(func(ctx context.Context, obj client.Object) []reconcile.Request {
			var list surveysv1alpha1.CampaignList
			if err := kube.List(ctx, &list); err != nil {
				return nil
			}
			surveyName := obj.GetName()
			var reqs []reconcile.Request
			for _, c := range list.Items {
				if c.Spec.SurveyRef == surveyName {
					reqs = append(reqs, reconcile.Request{NamespacedName: types.NamespacedName{Name: c.Name}})
				}
			}
			return reqs
		}), clusterName)
	}
}

// Reconcile updates Campaign.status from the referenced Survey and attributed responses.
func (r *CampaignReconciler) Reconcile(ctx context.Context, req mcreconcile.Request) (ctrl.Result, error) {
	workspace, err := r.manager.GetCluster(ctx, req.ClusterName)
	if err != nil {
		return ctrl.Result{}, err
	}
	kube := workspace.GetClient()
	ws := r.db.Workspace(string(req.ClusterName))

	var campaign surveysv1alpha1.Campaign
	if err := kube.Get(ctx, req.NamespacedName, &campaign); err != nil {
		if apierrors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}

	var survey surveysv1alpha1.Survey
	if err := kube.Get(ctx, types.NamespacedName{Name: campaign.Spec.SurveyRef}, &survey); err != nil {
		if apierrors.IsNotFound(err) {
			campaign.Status.ResponseCount = 0
			campaign.Status.CompletionPct = 0
			campaign.Status.Score = 0
			campaign.Status.ObservedGeneration = campaign.Generation
			meta.SetStatusCondition(&campaign.Status.Conditions, metav1.Condition{
				Type:               surveysv1alpha1.ConditionReady,
				Status:             metav1.ConditionFalse,
				Reason:             "SurveyNotFound",
				Message:            fmt.Sprintf("Referenced survey %q was not found.", campaign.Spec.SurveyRef),
				ObservedGeneration: campaign.Generation,
			})
			return ctrl.Result{}, kube.Status().Update(ctx, &campaign)
		}
		return ctrl.Result{}, err
	}

	surveyType := survey.Spec.Type
	if surveyType == "" {
		surveyType = surveysv1alpha1.SurveyTypeNPS
	}
	rollup, err := surveys.SummarizeCampaign(ctx, ws, string(survey.UID), campaign.Name, surveyType)
	if err != nil {
		meta.SetStatusCondition(&campaign.Status.Conditions, metav1.Condition{
			Type:               surveysv1alpha1.ConditionReady,
			Status:             metav1.ConditionFalse,
			Reason:             "DatabaseUnavailable",
			Message:            "Could not compute campaign metrics from the database; retrying.",
			ObservedGeneration: campaign.Generation,
		})
		_ = kube.Status().Update(ctx, &campaign)
		return ctrl.Result{}, err
	}

	completionPct := 0
	if campaign.Spec.TargetResponses > 0 {
		pct := int(math.Round(float64(rollup.ResponseCount) * 100.0 / float64(campaign.Spec.TargetResponses)))
		if pct > 100 {
			pct = 100
		}
		if pct < 0 {
			pct = 0
		}
		completionPct = pct
	}

	campaign.Status.ResponseCount = rollup.ResponseCount
	campaign.Status.CompletionPct = completionPct
	campaign.Status.Score = rollup.Score
	campaign.Status.ObservedGeneration = campaign.Generation
	meta.SetStatusCondition(&campaign.Status.Conditions, metav1.Condition{
		Type:               surveysv1alpha1.ConditionReady,
		Status:             metav1.ConditionTrue,
		Reason:             "Synchronized",
		Message:            fmt.Sprintf("%d responses (%d%% of target); score %d.", rollup.ResponseCount, completionPct, rollup.Score),
		ObservedGeneration: campaign.Generation,
	})
	return ctrl.Result{}, kube.Status().Update(ctx, &campaign)
}
