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
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/workqueue"
	"sigs.k8s.io/controller-runtime/pkg/event"
	"sigs.k8s.io/multicluster-runtime/pkg/multicluster"
	mcreconcile "sigs.k8s.io/multicluster-runtime/pkg/reconcile"

	statusv1alpha1 "github.com/railgrid/addon-samples/addons/statuspage/apis/v1alpha1"
)

func TestIncidentToComponentsHandlerPreservesClusterAndMapsOldAndNew(t *testing.T) {
	const clusterID = multicluster.ClusterName("ws-cluster-42")
	h := newIncidentToComponentsEventHandler(clusterID)
	q := workqueue.NewTypedRateLimitingQueue(workqueue.DefaultTypedControllerRateLimiter[mcreconcile.Request]())
	defer q.ShutDown()

	oldInc := &statusv1alpha1.StatusIncident{
		ObjectMeta: metav1.ObjectMeta{Name: "inc-1"},
		Spec:       statusv1alpha1.StatusIncidentSpec{AffectedComponents: []string{"api", "auth"}},
	}
	newInc := &statusv1alpha1.StatusIncident{
		ObjectMeta: metav1.ObjectMeta{Name: "inc-1"},
		Spec:       statusv1alpha1.StatusIncidentSpec{AffectedComponents: []string{"auth", "billing"}},
	}
	h.Update(t.Context(), event.UpdateEvent{ObjectOld: oldInc, ObjectNew: newInc}, q)

	if q.Len() != 3 {
		t.Fatalf("expected 3 unique enqueued components (api, auth, billing), got %d", q.Len())
	}
	seen := map[string]bool{}
	for q.Len() > 0 {
		item, _ := q.Get()
		q.Done(item)
		if item.ClusterName != clusterID {
			t.Fatalf("clusterName lost: got %q, want %q", item.ClusterName, clusterID)
		}
		seen[item.Name] = true
	}
	for _, want := range []string{"api", "auth", "billing"} {
		if !seen[want] {
			t.Fatalf("missing component %q in enqueued set %+v", want, seen)
		}
	}
}
