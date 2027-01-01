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

// ConditionReady is True once the add-on has reconciled the resource for its
// current generation.
const ConditionReady = "Ready"

// AvailabilityWindow defines a recurring weekly bookable interval in the
// host's local timezone.
type AvailabilityWindow struct {
	// DayOfWeek is the weekday (0 = Sunday .. 6 = Saturday).
	//
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=6
	DayOfWeek int `json:"dayOfWeek"`

	// StartMinute is the inclusive start offset in minutes from midnight (0..1439).
	//
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=1439
	StartMinute int `json:"startMinute"`

	// EndMinute is the exclusive end offset in minutes from midnight (1..1440).
	//
	// +kubebuilder:validation:Minimum=1
	// +kubebuilder:validation:Maximum=1440
	EndMinute int `json:"endMinute"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=availabilityschedules,scope=Cluster
// +kubebuilder:printcolumn:name="Host",type="string",JSONPath=".spec.hostEmail"
// +kubebuilder:printcolumn:name="Timezone",type="string",JSONPath=".spec.timezone"
// +kubebuilder:printcolumn:name="Hours/Wk",type="integer",JSONPath=".status.weeklyHours"
// +kubebuilder:printcolumn:name="Events",type="integer",JSONPath=".status.eventTypeCount"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// AvailabilitySchedule declares a host's recurring weekly availability windows,
// timezone, and blocked dates.
type AvailabilitySchedule struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              AvailabilityScheduleSpec   `json:"spec,omitempty"`
	Status            AvailabilityScheduleStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// AvailabilityScheduleList is a list of AvailabilitySchedules.
type AvailabilityScheduleList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []AvailabilitySchedule `json:"items"`
}

// AvailabilityScheduleSpec defines a host's working hours and date overrides.
type AvailabilityScheduleSpec struct {
	// DisplayName is a human-readable label for the schedule.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	DisplayName string `json:"displayName"`

	// HostEmail identifies the host whose calendar this schedule governs.
	//
	// +kubebuilder:validation:MinLength=3
	// +kubebuilder:validation:MaxLength=254
	HostEmail string `json:"hostEmail"`

	// Timezone is an IANA timezone identifier (for example, America/Los_Angeles).
	//
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:default="UTC"
	// +optional
	Timezone string `json:"timezone,omitempty"`

	// Windows lists recurring weekly availability intervals.
	//
	// +kubebuilder:validation:MaxItems=70
	// +optional
	Windows []AvailabilityWindow `json:"windows,omitempty"`

	// BlockedDates lists specific local calendar dates (YYYY-MM-DD) when the
	// host is unavailable.
	//
	// +kubebuilder:validation:MaxItems=366
	// +optional
	BlockedDates []string `json:"blockedDates,omitempty"`
}

// AvailabilityScheduleStatus reports computed schedule metrics.
type AvailabilityScheduleStatus struct {
	// WeeklyHours is the total recurring weekly hours rounded to whole hours.
	// +optional
	WeeklyHours int64 `json:"weeklyHours,omitempty"`

	// EventTypeCount is how many EventTypes reference this schedule.
	// +optional
	EventTypeCount int `json:"eventTypeCount,omitempty"`

	// ObservedGeneration is the metadata generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:path=eventtypes,scope=Cluster
// +kubebuilder:printcolumn:name="Title",type="string",JSONPath=".spec.title"
// +kubebuilder:printcolumn:name="Duration",type="integer",JSONPath=".spec.durationMinutes"
// +kubebuilder:printcolumn:name="Host",type="string",JSONPath=".spec.hostEmail"
// +kubebuilder:printcolumn:name="Active",type="boolean",JSONPath=".spec.active"
// +kubebuilder:printcolumn:name="Upcoming",type="integer",JSONPath=".status.upcomingBookings"
// +kubebuilder:printcolumn:name="Age",type="date",JSONPath=".metadata.creationTimestamp"

// EventType defines a bookable meeting template backed by an
// AvailabilitySchedule and stored bookings in Postgres.
type EventType struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              EventTypeSpec   `json:"spec,omitempty"`
	Status            EventTypeStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// EventTypeList is a list of EventTypes.
type EventTypeList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []EventType `json:"items"`
}

// EventTypeSpec defines a bookable event type configuration.
type EventTypeSpec struct {
	// Title is the meeting title shown to guests.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=128
	Title string `json:"title"`

	// Slug is the short URL-safe identifier for this event type.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=64
	// +kubebuilder:validation:Pattern=`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`
	Slug string `json:"slug"`

	// Description explains the purpose and agenda of the meeting.
	//
	// +kubebuilder:validation:MaxLength=1024
	// +optional
	Description string `json:"description,omitempty"`

	// ScheduleRef is the object name of the AvailabilitySchedule governing this event type.
	//
	// +kubebuilder:validation:MinLength=1
	// +kubebuilder:validation:MaxLength=253
	ScheduleRef string `json:"scheduleRef"`

	// HostEmail identifies the host taking bookings for this event type.
	//
	// +kubebuilder:validation:MinLength=3
	// +kubebuilder:validation:MaxLength=254
	HostEmail string `json:"hostEmail"`

	// DurationMinutes is the meeting length in minutes.
	//
	// +kubebuilder:validation:Minimum=5
	// +kubebuilder:validation:Maximum=480
	// +kubebuilder:default=30
	DurationMinutes int `json:"durationMinutes"`

	// BufferBeforeMinutes is required free time immediately before a booking.
	//
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=180
	// +kubebuilder:default=0
	// +optional
	BufferBeforeMinutes int `json:"bufferBeforeMinutes,omitempty"`

	// BufferAfterMinutes is required free time immediately after a booking.
	//
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=180
	// +kubebuilder:default=0
	// +optional
	BufferAfterMinutes int `json:"bufferAfterMinutes,omitempty"`

	// MaxPerDay limits non-cancelled bookings per host local date (0 = unlimited).
	//
	// +kubebuilder:validation:Minimum=0
	// +kubebuilder:validation:Maximum=100
	// +kubebuilder:default=0
	// +optional
	MaxPerDay int `json:"maxPerDay,omitempty"`

	// LocationType describes how the meeting takes place.
	//
	// +kubebuilder:validation:Enum=video;phone;in_person;custom
	// +kubebuilder:default="video"
	// +optional
	LocationType string `json:"locationType,omitempty"`

	// LocationValue carries the room link, phone number, address, or custom instructions.
	//
	// +kubebuilder:validation:MaxLength=512
	// +optional
	LocationValue string `json:"locationValue,omitempty"`

	// Active controls whether new bookings are accepted.
	//
	// +kubebuilder:default=true
	// +optional
	Active bool `json:"active"`

	// ColorToken chooses the semantic accent color for cards and badges.
	//
	// +kubebuilder:validation:Enum=accent;success;info;warning
	// +kubebuilder:default="accent"
	// +optional
	ColorToken string `json:"colorToken,omitempty"`
}

// EventTypeStatus reports booking counters maintained by the reconciler.
type EventTypeStatus struct {
	// UpcomingBookings counts non-cancelled bookings ending after now.
	// +optional
	UpcomingBookings int `json:"upcomingBookings,omitempty"`

	// TotalBookings counts all bookings recorded for this event type.
	// +optional
	TotalBookings int `json:"totalBookings,omitempty"`

	// CancelledCount counts cancelled bookings recorded for this event type.
	// +optional
	CancelledCount int `json:"cancelledCount,omitempty"`

	// ObservedGeneration is the metadata generation last reconciled.
	// +optional
	ObservedGeneration int64 `json:"observedGeneration,omitempty"`

	// +optional
	// +listType=map
	// +listMapKey=type
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}
