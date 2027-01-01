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

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ConditionReady is True once the add-on has synchronized the object's status
// for its current generation.
const ConditionReady = "Ready"

// SurveyType identifies the scoring scale and methodology of a Survey.
type SurveyType string

const (
	SurveyTypeNPS  SurveyType = "nps"
	SurveyTypeCSAT SurveyType = "csat"
	SurveyTypeCES  SurveyType = "ces"
)

// SurveyState represents the lifecycle state of a Survey.
type SurveyState string

const (
	SurveyStateDraft  SurveyState = "draft"
	SurveyStateLive   SurveyState = "live"
	SurveyStateClosed SurveyState = "closed"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=surveys,scope=Cluster
// +kubebuilder:printcolumn:name="Type",type="string",JSONPath=".spec.type"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Score",type="integer",JSONPath=".status.score"
// +kubebuilder:printcolumn:name="Responses",type="integer",JSONPath=".status.responseCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Survey defines an NPS, CSAT, or CES feedback instrument whose responses are
// stored in the add-on's PostgreSQL database.
type Survey struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              SurveySpec   `json:"spec,omitempty"`
	Status            SurveyStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SurveyList is a list of Surveys.
type SurveyList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Survey `json:"items"`
}

// SurveySpec describes a Survey's prompt, scale, lifecycle, and targeting metadata.
type SurveySpec struct {
	// Title is the human-readable name shown in dashboards.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`

	// Prompt is the main question asked of respondents.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=1000
	Prompt string `json:"prompt"`

	// Type selects the scoring methodology: nps (0-10), csat (1-5), or ces (1-7).
	// +kubebuilder:validation:Enum=nps;csat;ces
	// +kubebuilder:default=nps
	Type SurveyType `json:"type"`

	// State tracks the survey lifecycle: draft, live, or closed.
	// +kubebuilder:validation:Enum=draft;live;closed
	// +kubebuilder:default=draft
	// +optional
	State SurveyState `json:"state,omitempty"`

	// SegmentLabel describes the segmentation axis used for breakdowns (e.g., "Account Tier").
	// +kubebuilder:validation:MaxLength=120
	// +optional
	SegmentLabel string `json:"segmentLabel,omitempty"`

	// Owner identifies the team or person responsible for acting on feedback.
	// +kubebuilder:validation:MaxLength=128
	// +optional
	Owner string `json:"owner,omitempty"`

	// FollowUpPrompt asks respondents to explain their score with verbatim feedback.
	// +kubebuilder:validation:MaxLength=500
	// +optional
	FollowUpPrompt string `json:"followUpPrompt,omitempty"`

	// AllowAnonymous permits responses without a respondent identifier.
	// +optional
	AllowAnonymous bool `json:"allowAnonymous,omitempty"`

	// Tags categorize the survey for filtering and reporting.
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`

	// LaunchedAt records when the survey moved from draft to live.
	// +optional
	LaunchedAt *metav1.Time `json:"launchedAt,omitempty"`

	// ClosedAt records when the survey moved from live to closed.
	// +optional
	ClosedAt *metav1.Time `json:"closedAt,omitempty"`
}

// SurveyStatus holds rolled-up metrics computed from survey_responses.
type SurveyStatus struct {
	// ResponseCount is the total number of recorded responses.
	// +optional
	ResponseCount int64 `json:"responseCount,omitempty"`

	// Score is the exact rounded score: NPS (-100..100), or CSAT/CES (0..100%).
	// +optional
	Score int `json:"score,omitempty"`

	// PromotersCount counts NPS promoters (9-10) or CSAT/CES positive responses.
	// +optional
	PromotersCount int64 `json:"promotersCount,omitempty"`

	// PassivesCount counts NPS passives (7-8) or CSAT/CES neutral responses.
	// +optional
	PassivesCount int64 `json:"passivesCount,omitempty"`

	// DetractorsCount counts NPS detractors (0-6) or CSAT/CES negative responses.
	// +optional
	DetractorsCount int64 `json:"detractorsCount,omitempty"`

	// LastResponseAt is the timestamp of the most recent response.
	// +optional
	LastResponseAt *metav1.Time `json:"lastResponseAt,omitempty"`

	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report readiness and reconciliation status.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// CampaignChannel identifies how a survey campaign reaches its audience.
type CampaignChannel string

const (
	CampaignChannelConsole     CampaignChannel = "console"
	CampaignChannelInApp       CampaignChannel = "in-app"
	CampaignChannelEmailDigest CampaignChannel = "email-digest"
	CampaignChannelMCP         CampaignChannel = "mcp"
)

// CampaignState represents the lifecycle state of a Campaign.
type CampaignState string

const (
	CampaignStateDraft     CampaignState = "draft"
	CampaignStateActive    CampaignState = "active"
	CampaignStatePaused    CampaignState = "paused"
	CampaignStateCompleted CampaignState = "completed"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=campaigns,scope=Cluster
// +kubebuilder:printcolumn:name="Survey",type="string",JSONPath=".spec.surveyRef"
// +kubebuilder:printcolumn:name="Channel",type="string",JSONPath=".spec.channel"
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".spec.state"
// +kubebuilder:printcolumn:name="Responses",type="integer",JSONPath=".status.responseCount"
// +kubebuilder:printcolumn:name="Completion",type="integer",JSONPath=".status.completionPct"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Campaign coordinates distribution and target response tracking for a Survey.
type Campaign struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              CampaignSpec   `json:"spec,omitempty"`
	Status            CampaignStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// CampaignList is a list of Campaigns.
type CampaignList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Campaign `json:"items"`
}

// CampaignSpec describes a distribution campaign targeting a Survey.
type CampaignSpec struct {
	// DisplayName is the human-readable campaign title.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	DisplayName string `json:"displayName"`

	// Description summarizes the campaign goal and cadence.
	// +kubebuilder:validation:MaxLength=1000
	// +optional
	Description string `json:"description,omitempty"`

	// SurveyRef is the metadata.name of the Survey this campaign collects responses for.
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	SurveyRef string `json:"surveyRef"`

	// Channel selects the delivery channel.
	// +kubebuilder:validation:Enum=console;in-app;email-digest;mcp
	// +kubebuilder:default=console
	// +optional
	Channel CampaignChannel `json:"channel,omitempty"`

	// Audience describes the targeted respondent segment.
	// +kubebuilder:validation:MaxLength=200
	// +optional
	Audience string `json:"audience,omitempty"`

	// State tracks the campaign lifecycle.
	// +kubebuilder:validation:Enum=draft;active;paused;completed
	// +kubebuilder:default=draft
	// +optional
	State CampaignState `json:"state,omitempty"`

	// TargetResponses is the response goal used to compute completionPct.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=1000000
	// +optional
	TargetResponses int `json:"targetResponses,omitempty"`
}

// CampaignStatus holds progress and score metrics computed from survey_responses.
type CampaignStatus struct {
	// ResponseCount is the number of responses attributed to this campaign (or its survey when campaign_ref matches).
	// +optional
	ResponseCount int64 `json:"responseCount,omitempty"`

	// CompletionPct is the rounded percentage (0..100) toward TargetResponses.
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	// +optional
	CompletionPct int `json:"completionPct,omitempty"`

	// Score is the exact rounded score computed from attributed responses.
	// +optional
	Score int `json:"score,omitempty"`

	// ObservedGeneration is the metadata.generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions report readiness and reconciliation status.
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
