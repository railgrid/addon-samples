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

const (
	VideoProjectLabel = "railframe.samples.railgrid.ai/video-project"
	SeedMarketingDemo = "marketing-demo"
	SeedBlank         = "blank"
	ConditionReady    = "Ready"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=videoprojects,singular=videoproject,scope=Cluster,categories=railgrid
// +kubebuilder:printcolumn:name="Project",type=string,JSONPath=".status.projectName"
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=".status.conditions[?(@.type=='Ready')].status"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"
type VideoProject struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   VideoProjectSpec   `json:"spec,omitempty"`
	Status VideoProjectStatus `json:"status,omitempty"`
}

type VideoProjectSpec struct {
	// +kubebuilder:validation:Required
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`

	// +optional
	// +kubebuilder:validation:MaxLength=1024
	Description string `json:"description,omitempty"`

	// ProjectRef attaches an existing apps.ai.railgrid.ai Project instead of
	// creating a new simple-webapp Project.
	// +optional
	ProjectRef string `json:"projectRef,omitempty"`

	// +optional
	DefaultComposition string `json:"defaultComposition,omitempty"`

	// BrowserInstanceRef overrides automatic browser resolution
	// (apps-browser -> railframe-browser -> auto-provision).
	// +optional
	BrowserInstanceRef string `json:"browserInstanceRef,omitempty"`

	// +optional
	// +kubebuilder:validation:Enum=marketing-demo;blank
	// +kubebuilder:default=marketing-demo
	SeedTemplate string `json:"seedTemplate,omitempty"`

	// PreviewAccess controls whether newly created backing apps projects allow
	// public development preview embedding (recommended for Live Studio across
	// browsers with strict third-party cookie rules) or remain private.
	// +optional
	// +kubebuilder:validation:Enum=public;private
	PreviewAccess string `json:"previewAccess,omitempty"`
}

type SequenceMarkerSummary struct {
	Name             string `json:"name,omitempty"`
	From             int    `json:"from"`
	DurationInFrames int    `json:"durationInFrames,omitempty"`
}

type AudioTrackSummary struct {
	ID               string `json:"id,omitempty"`
	Src              string `json:"src"`
	Name             string `json:"name,omitempty"`
	StartFrame       int    `json:"startFrame,omitempty"`
	StartFrom        int    `json:"startFrom,omitempty"`
	EndAt            int    `json:"endAt,omitempty"`
	DurationInFrames int    `json:"durationInFrames,omitempty"`
	VolumePercent    int    `json:"volumePercent,omitempty"`
	PlaybackRatePct  int    `json:"playbackRatePct,omitempty"`
	Loop             bool   `json:"loop,omitempty"`
}

type CompositionSummary struct {
	ID               string                  `json:"id"`
	Title            string                  `json:"title,omitempty"`
	Kind             string                  `json:"kind,omitempty"`
	Folder           string                  `json:"folder,omitempty"`
	FPS              int                     `json:"fps"`
	Width            int                     `json:"width"`
	Height           int                     `json:"height"`
	DurationInFrames int                     `json:"durationInFrames"`
	DefaultPropsJSON string                  `json:"defaultPropsJson,omitempty"`
	Sequences        []SequenceMarkerSummary `json:"sequences,omitempty"`
	AudioTracks      []AudioTrackSummary     `json:"audioTracks,omitempty"`
}

type VideoProjectStatus struct {
	ObservedGeneration int64                `json:"observedGeneration,omitempty"`
	Phase              string               `json:"phase,omitempty"`
	ProjectName        string               `json:"projectName,omitempty"`
	PreviewURL         string               `json:"previewURL,omitempty"`
	PreviewPrivate     bool                 `json:"previewPrivate,omitempty"`
	BrowserInstance    string               `json:"browserInstance,omitempty"`
	ScaffoldSeeded     bool                 `json:"scaffoldSeeded,omitempty"`
	Compositions       []CompositionSummary `json:"compositions,omitempty"`
	Conditions         []metav1.Condition   `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
type VideoProjectList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []VideoProject `json:"items"`
}
