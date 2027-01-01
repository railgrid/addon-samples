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

package v1alpha1

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=renderjobs,singular=renderjob,scope=Cluster,categories=railgrid
// +kubebuilder:printcolumn:name="Video",type=string,JSONPath=".spec.videoProjectRef"
// +kubebuilder:printcolumn:name="Composition",type=string,JSONPath=".spec.compositionId"
// +kubebuilder:printcolumn:name="Mode",type=string,JSONPath=".spec.mode"
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
type RenderJob struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   RenderJobSpec   `json:"spec,omitempty"`
	Status RenderJobStatus `json:"status,omitempty"`
}

type RenderJobSpec struct {
	// +kubebuilder:validation:Required
	VideoProjectRef string `json:"videoProjectRef"`
	// +kubebuilder:validation:Required
	CompositionID string `json:"compositionId"`
	// +kubebuilder:validation:Enum=storyboard;mp4-client
	// +kubebuilder:default=storyboard
	Mode string `json:"mode,omitempty"`

	FPS           int    `json:"fps,omitempty"`
	Width         int    `json:"width,omitempty"`
	Height        int    `json:"height,omitempty"`
	StartFrame    int    `json:"startFrame,omitempty"`
	EndFrame      int    `json:"endFrame,omitempty"`
	PropsJSON     string `json:"propsJson,omitempty"`
	KeyframeCount int    `json:"keyframeCount,omitempty"`
}

type RenderJobStatus struct {
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`
	// Pending | Capturing | Completed | Failed
	Phase          string             `json:"phase,omitempty"`
	FramesCaptured int                `json:"framesCaptured,omitempty"`
	TotalFrames    int                `json:"totalFrames,omitempty"`
	RenderID       string             `json:"renderId,omitempty"`
	Error          string             `json:"error,omitempty"`
	Conditions     []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
type RenderJobList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []RenderJob `json:"items"`
}
