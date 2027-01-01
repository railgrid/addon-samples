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

// Package controllers holds the k8s-access add-on's reconcilers.
package controllers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/railgrid/railgrid/pkg/addons/sdk/edges"
	accessv1alpha1 "github.com/railgrid/addon-samples/addons/k8s-access/apis/v1alpha1"
)

// EdgeClientFactory constructs a Kubernetes client for an edge cluster
// reachable through the edges add-on proxy.
type EdgeClientFactory func(workspaceConfig *rest.Config, clusterName string) (kubernetes.Interface, error)

// EdgeClusterStatus describes whether a referenced KubernetesCluster edge exists
// and is connected.
type EdgeClusterStatus struct {
	Exists    bool
	Connected bool
	Reason    string
	Message   string
}

// EdgeClusterLookup inspects a workspace's KubernetesCluster edge object.
type EdgeClusterLookup func(ctx context.Context, workspaceConfig *rest.Config, clusterName string) EdgeClusterStatus

// DefaultEdgeClientFactory builds a clientset targeting the edge cluster via
// edges.KubernetesConfig.
func DefaultEdgeClientFactory(workspaceConfig *rest.Config, clusterName string) (kubernetes.Interface, error) {
	cfg, err := edges.KubernetesConfig(workspaceConfig, clusterName)
	if err != nil {
		return nil, err
	}
	return kubernetes.NewForConfig(cfg)
}

// DefaultEdgeClusterLookup checks the workspace's edges.KubernetesClusters
// object and gracefully handles missing resources, 0 edges, or unavailable
// edges add-on endpoints.
func DefaultEdgeClusterLookup(ctx context.Context, workspaceConfig *rest.Config, clusterName string) EdgeClusterStatus {
	if workspaceConfig == nil {
		return EdgeClusterStatus{
			Exists:    false,
			Connected: false,
			Reason:    "WorkspaceConfigMissing",
			Message:   "no workspace client configuration available",
		}
	}
	dyn, err := dynamic.NewForConfig(workspaceConfig)
	if err != nil {
		return EdgeClusterStatus{
			Exists:    false,
			Connected: false,
			Reason:    "EdgeClientError",
			Message:   err.Error(),
		}
	}
	obj, err := dyn.Resource(edges.KubernetesClusters).Get(ctx, clusterName, metav1.GetOptions{})
	if err != nil {
		if apierrors.IsNotFound(err) {
			return EdgeClusterStatus{
				Exists:    false,
				Connected: false,
				Reason:    "ClusterNotFound",
				Message:   fmt.Sprintf("edge KubernetesCluster %q not found in workspace", clusterName),
			}
		}
		if isBadGateway(err) {
			return EdgeClusterStatus{
				Exists:    true,
				Connected: false,
				Reason:    "ClusterUnreachable",
				Message:   fmt.Sprintf("edge cluster %q is unreachable: %v", clusterName, err),
			}
		}
		return EdgeClusterStatus{
			Exists:    false,
			Connected: false,
			Reason:    "ClusterLookupFailed",
			Message:   fmt.Sprintf("checking edge cluster %q failed: %v", clusterName, err),
		}
	}
	connected, found, err := unstructured.NestedBool(obj.Object, "status", "connected")
	if err != nil {
		return EdgeClusterStatus{
			Exists:    true,
			Connected: false,
			Reason:    "ClusterStatusInvalid",
			Message:   fmt.Sprintf("reading connected status for %q failed: %v", clusterName, err),
		}
	}
	if !found || !connected {
		return EdgeClusterStatus{
			Exists:    true,
			Connected: false,
			Reason:    "ClusterDisconnected",
			Message:   fmt.Sprintf("edge cluster %q is not connected", clusterName),
		}
	}
	return EdgeClusterStatus{
		Exists:    true,
		Connected: true,
		Reason:    "Reachable",
		Message:   fmt.Sprintf("edge cluster %q is connected", clusterName),
	}
}

func isBadGateway(err error) bool {
	var statusErr *apierrors.StatusError
	if errors.As(err, &statusErr) && statusErr.ErrStatus.Code == http.StatusBadGateway {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "502") || strings.Contains(msg, "bad gateway")
}

// BindingName returns a deterministic, DNS-1123-safe RBAC binding name for a grant.
func BindingName(grant *accessv1alpha1.AccessGrant) string {
	base := "k8s-access-" + sanitizeDNSLabel(grant.Name)
	uid := strings.TrimSpace(string(grant.UID))
	if uid == "" {
		if len(base) > 63 {
			base = strings.TrimRight(base[:63], "-")
		}
		return base
	}
	sum := sha256.Sum256([]byte(uid))
	suffix := "-" + hex.EncodeToString(sum[:4])
	maxBase := 63 - len(suffix)
	if len(base) > maxBase {
		base = strings.TrimRight(base[:maxBase], "-")
	}
	return base + suffix
}

func sanitizeDNSLabel(in string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(in) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
				b.WriteByte('-')
			}
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "grant"
	}
	return out
}

func bindingLabels(grant *accessv1alpha1.AccessGrant) map[string]string {
	labels := map[string]string{
		accessv1alpha1.ManagedByLabel: accessv1alpha1.ManagedByValue,
	}
	if grant.UID != "" {
		labels[accessv1alpha1.GrantUIDLabel] = string(grant.UID)
	}
	return labels
}

func bindingAnnotations(policy *accessv1alpha1.AccessPolicy, grant *accessv1alpha1.AccessGrant) map[string]string {
	ann := map[string]string{
		accessv1alpha1.GrantPolicyAnnotation: policy.Name,
		accessv1alpha1.GrantNameAnnotation:   grant.Name,
	}
	if grant.Status.ExpiresAt != nil {
		ann[accessv1alpha1.GrantExpiresAnnotation] = grant.Status.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	return ann
}

func desiredRoleRef(policy *accessv1alpha1.AccessPolicy) rbacv1.RoleRef {
	return rbacv1.RoleRef{
		APIGroup: rbacv1.GroupName,
		Kind:     "ClusterRole",
		Name:     policy.Spec.RoleName,
	}
}

func desiredSubjects(grant *accessv1alpha1.AccessGrant) []rbacv1.Subject {
	return []rbacv1.Subject{
		{
			Kind:     rbacv1.UserKind,
			APIGroup: rbacv1.GroupName,
			Name:     grant.Spec.Subject,
		},
	}
}

// EnsureBinding creates or updates a RoleBinding (when policy.Spec.Namespace != "")
// or ClusterRoleBinding (when policy.Spec.Namespace == "") on the edge cluster.
func EnsureBinding(ctx context.Context, kube kubernetes.Interface, policy *accessv1alpha1.AccessPolicy, grant *accessv1alpha1.AccessGrant) (string, error) {
	name := grant.Status.BindingName
	if name == "" {
		name = BindingName(grant)
	}
	labels := bindingLabels(grant)
	annotations := bindingAnnotations(policy, grant)
	roleRef := desiredRoleRef(policy)
	subjects := desiredSubjects(grant)

	if ns := strings.TrimSpace(policy.Spec.Namespace); ns != "" {
		existing, err := kube.RbacV1().RoleBindings(ns).Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			rb := &rbacv1.RoleBinding{
				ObjectMeta: metav1.ObjectMeta{
					Name:        name,
					Namespace:   ns,
					Labels:      labels,
					Annotations: annotations,
				},
				RoleRef:  roleRef,
				Subjects: subjects,
			}
			if _, err := kube.RbacV1().RoleBindings(ns).Create(ctx, rb, metav1.CreateOptions{}); err != nil {
				return "", err
			}
			return name, nil
		}
		if err != nil {
			return "", err
		}
		if !reflect.DeepEqual(existing.RoleRef, roleRef) {
			if err := kube.RbacV1().RoleBindings(ns).Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
				return "", err
			}
			rb := &rbacv1.RoleBinding{
				ObjectMeta: metav1.ObjectMeta{
					Name:        name,
					Namespace:   ns,
					Labels:      labels,
					Annotations: annotations,
				},
				RoleRef:  roleRef,
				Subjects: subjects,
			}
			if _, err := kube.RbacV1().RoleBindings(ns).Create(ctx, rb, metav1.CreateOptions{}); err != nil {
				return "", err
			}
			return name, nil
		}
		if !reflect.DeepEqual(existing.Subjects, subjects) || !reflect.DeepEqual(existing.Labels, labels) || !reflect.DeepEqual(existing.Annotations, annotations) {
			updated := existing.DeepCopy()
			updated.Subjects = subjects
			updated.Labels = labels
			updated.Annotations = annotations
			if _, err := kube.RbacV1().RoleBindings(ns).Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
				return "", err
			}
		}
		return name, nil
	}

	existing, err := kube.RbacV1().ClusterRoleBindings().Get(ctx, name, metav1.GetOptions{})
	if apierrors.IsNotFound(err) {
		crb := &rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{
				Name:        name,
				Labels:      labels,
				Annotations: annotations,
			},
			RoleRef:  roleRef,
			Subjects: subjects,
		}
		if _, err := kube.RbacV1().ClusterRoleBindings().Create(ctx, crb, metav1.CreateOptions{}); err != nil {
			return "", err
		}
		return name, nil
	}
	if err != nil {
		return "", err
	}
	if !reflect.DeepEqual(existing.RoleRef, roleRef) {
		if err := kube.RbacV1().ClusterRoleBindings().Delete(ctx, name, metav1.DeleteOptions{}); err != nil && !apierrors.IsNotFound(err) {
			return "", err
		}
		crb := &rbacv1.ClusterRoleBinding{
			ObjectMeta: metav1.ObjectMeta{
				Name:        name,
				Labels:      labels,
				Annotations: annotations,
			},
			RoleRef:  roleRef,
			Subjects: subjects,
		}
		if _, err := kube.RbacV1().ClusterRoleBindings().Create(ctx, crb, metav1.CreateOptions{}); err != nil {
			return "", err
		}
		return name, nil
	}
	if !reflect.DeepEqual(existing.Subjects, subjects) || !reflect.DeepEqual(existing.Labels, labels) || !reflect.DeepEqual(existing.Annotations, annotations) {
		updated := existing.DeepCopy()
		updated.Subjects = subjects
		updated.Labels = labels
		updated.Annotations = annotations
		if _, err := kube.RbacV1().ClusterRoleBindings().Update(ctx, updated, metav1.UpdateOptions{}); err != nil {
			return "", err
		}
	}
	return name, nil
}

// DeleteBinding removes a grant's RoleBinding or ClusterRoleBinding from the
// edge cluster, ignoring NotFound errors.
func DeleteBinding(ctx context.Context, kube kubernetes.Interface, policy *accessv1alpha1.AccessPolicy, bindingName string) error {
	if bindingName == "" {
		return nil
	}
	if ns := strings.TrimSpace(policy.Spec.Namespace); ns != "" {
		err := kube.RbacV1().RoleBindings(ns).Delete(ctx, bindingName, metav1.DeleteOptions{})
		if apierrors.IsNotFound(err) {
			return nil
		}
		return err
	}
	err := kube.RbacV1().ClusterRoleBindings().Delete(ctx, bindingName, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}
