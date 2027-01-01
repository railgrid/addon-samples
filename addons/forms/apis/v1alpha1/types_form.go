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

// ConditionReady is True once the Form definition is valid and its submission
// status is synchronized with the add-on database.
const ConditionReady = "Ready"

// Form publication states.
const (
	FormStateDraft     = "draft"
	FormStatePublished = "published"
	FormStateClosed    = "closed"
)

// Supported FormField types.
const (
	FieldTypeText     = "text"
	FieldTypeTextarea = "textarea"
	FieldTypeEmail    = "email"
	FieldTypeNumber   = "number"
	FieldTypeSelect   = "select"
	FieldTypeBoolean  = "boolean"
	FieldTypeRating   = "rating"
)

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=forms,scope=Cluster
// +kubebuilder:printcolumn:name="Title",type="string",JSONPath=".spec.title"
// +kubebuilder:printcolumn:name="Status",type="string",JSONPath=".spec.status"
// +kubebuilder:printcolumn:name="Category",type="string",JSONPath=".spec.category"
// +kubebuilder:printcolumn:name="Submissions",type="integer",JSONPath=".status.submissionCount"
// +kubebuilder:printcolumn:name="Completion",type="string",JSONPath=".status.completionRate"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// Form defines an interactive form, its field schema, conditional display
// rules, and publication lifecycle. Responses are stored as rows in the
// add-on's PostgreSQL database and rolled up into status.
type Form struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              FormSpec   `json:"spec,omitempty"`
	Status            FormStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// FormList is a list of Forms.
type FormList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Form `json:"items"`
}

// FormSpec describes the form's presentation, lifecycle, and fields.
type FormSpec struct {
	// Title is the human-readable form title.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=200
	Title string `json:"title"`

	// Description explains the form's purpose to respondents.
	//
	// +kubebuilder:validation:MaxLength=1000
	// +optional
	Description string `json:"description,omitempty"`

	// Status controls whether the form accepts submissions.
	//
	// +kubebuilder:validation:Enum=draft;published;closed
	// +kubebuilder:default=draft
	// +optional
	Status string `json:"status,omitempty"`

	// Category groups forms in the workspace dashboard (e.g. Onboarding, Security, Product).
	//
	// +kubebuilder:validation:MaxLength=64
	// +optional
	Category string `json:"category,omitempty"`

	// Fields defines the ordered list of prompts and conditional rules.
	//
	// +kubebuilder:validation:MaxItems=100
	// +listType=map
	// +listMapKey=key
	// +optional
	Fields []FormField `json:"fields,omitempty"`

	// AllowAnonymous permits submissions without an authenticated caller identity.
	// +optional
	AllowAnonymous bool `json:"allowAnonymous,omitempty"`

	// ConfirmationMessage is shown to respondents after submitting.
	//
	// +kubebuilder:validation:MaxLength=500
	// +optional
	ConfirmationMessage string `json:"confirmationMessage,omitempty"`

	// Tags provides optional classification labels for filtering.
	//
	// +kubebuilder:validation:MaxItems=20
	// +optional
	Tags []string `json:"tags,omitempty"`
}

// FormField describes one question or input inside a Form.
type FormField struct {
	// Key uniquely identifies this field within the form and in submission JSON.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^[a-zA-Z][a-zA-Z0-9_]*$`
	Key string `json:"key"`

	// Label is the question text shown to respondents.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=300
	Label string `json:"label"`

	// Type selects the input widget and validation rule.
	//
	// +kubebuilder:validation:Enum=text;textarea;email;number;select;boolean;rating
	Type string `json:"type"`

	// Required enforces a non-empty answer whenever the field is visible.
	// +optional
	Required bool `json:"required,omitempty"`

	// Options lists allowed values when Type is select.
	// +optional
	Options []string `json:"options,omitempty"`

	// Placeholder is an optional hint inside text, email, textarea, or number inputs.
	//
	// +kubebuilder:validation:MaxLength=200
	// +optional
	Placeholder string `json:"placeholder,omitempty"`

	// ShowIfField names another field whose value controls visibility of this field.
	// +optional
	ShowIfField string `json:"showIfField,omitempty"`

	// ShowIfEquals is the stringified value of ShowIfField required to show this field.
	// +optional
	ShowIfEquals string `json:"showIfEquals,omitempty"`
}

// FormStatus summarizes database-backed submission metrics for the Form.
type FormStatus struct {
	// SubmissionCount is the total number of submissions recorded for this Form.
	// +optional
	SubmissionCount int `json:"submissionCount,omitempty"`

	// LastSubmissionAt is when the most recent submission was recorded.
	// +optional
	LastSubmissionAt *metav1.Time `json:"lastSubmissionAt,omitempty"`

	// CompletionRate is the formatted average share of visible fields answered.
	// +optional
	CompletionRate string `json:"completionRate,omitempty"`

	// ObservedGeneration is the metadata generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// Conditions tracks the Form's readiness.
	//
	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
