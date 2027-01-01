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

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"

	"github.com/railgrid/addon-samples/addons/scheduler/scheduler"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
	"github.com/railgrid/railgrid/pkg/addons/sdk/verbcall"
)

// verbs are the add-on's mutating actions on EventTypes. All are POST-only,
// enforce call.Allowed, and decode their JSON body via addon.Input ({"input": ...}).
func verbs(db *database.DB) []addon.Verb {
	return []addon.Verb{
		{Resource: eventTypesGVR.Resource, Name: "book", Handle: handleBookVerb(db)},
		{Resource: eventTypesGVR.Resource, Name: "reschedule", Handle: handleRescheduleVerb(db)},
		{Resource: eventTypesGVR.Resource, Name: "reschedule-booking", Handle: handleRescheduleVerb(db)},
		{Resource: eventTypesGVR.Resource, Name: "cancel", Handle: handleCancelVerb(db)},
		{Resource: eventTypesGVR.Resource, Name: "toggle-active", Handle: handleToggleActiveVerb(db)},
		{Resource: eventTypesGVR.Resource, Name: "create-meeting-doc", Handle: handleCreateMeetingDocVerb(db)},
	}
}

type bookInput struct {
	StartsAt              string `json:"startsAt"`
	EndsAt                string `json:"endsAt,omitempty"`
	GuestName             string `json:"guestName"`
	GuestEmail            string `json:"guestEmail"`
	GuestTimezone         string `json:"guestTimezone,omitempty"`
	Notes                 string `json:"notes,omitempty"`
	SkipAvailabilityCheck bool   `json:"skipAvailabilityCheck,omitempty"`
}

func handleBookVerb(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayMutateEventType(r.Context(), call, call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in bookInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		startsAt, err := time.Parse(time.RFC3339, strings.TrimSpace(in.StartsAt))
		if err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", "startsAt must be an RFC 3339 timestamp")
			return
		}
		ctx := r.Context()
		et, sched, err := loadEventTypeAndSchedule(ctx, call, call.Name)
		if err != nil {
			if apierrors.IsNotFound(err) {
				addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
				return
			}
			addon.Fail(w, http.StatusInternalServerError, "WorkspaceError", err.Error())
			return
		}
		if !et.Spec.Active {
			addon.Fail(w, http.StatusConflict, "EventTypeInactive", "this event type is paused and not accepting new bookings")
			return
		}
		durationMin := et.Spec.DurationMinutes
		if durationMin <= 0 {
			durationMin = 30
		}
		endsAt := startsAt.Add(time.Duration(durationMin) * time.Minute)
		if rawEnd := strings.TrimSpace(in.EndsAt); rawEnd != "" {
			parsedEnd, err := time.Parse(time.RFC3339, rawEnd)
			if err != nil {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "endsAt must be an RFC 3339 timestamp")
				return
			}
			endsAt = parsedEnd
		}

		booking, err := scheduler.BookSlot(ctx, db.Workspace(call.Cluster), scheduler.BookRequest{
			EventTypeUID:          string(et.UID),
			EventTypeName:         et.Name,
			HostEmail:             et.Spec.HostEmail,
			GuestName:             in.GuestName,
			GuestEmail:            in.GuestEmail,
			GuestTimezone:         in.GuestTimezone,
			StartsAt:              startsAt,
			EndsAt:                endsAt,
			BufferBeforeMin:       et.Spec.BufferBeforeMinutes,
			BufferAfterMin:        et.Spec.BufferAfterMinutes,
			MaxPerDay:             et.Spec.MaxPerDay,
			Notes:                 in.Notes,
			Schedule:              sched,
			SkipAvailabilityCheck: in.SkipAvailabilityCheck,
		})
		if err != nil {
			writeSchedulerError(w, r, err)
			return
		}
		refreshEventTypeStatusBestEffort(ctx, db, call, et.Name)
		addon.Result(w, booking)
	}
}

type rescheduleInput struct {
	BookingID     string  `json:"bookingId"`
	StartsAt      string  `json:"startsAt"`
	EndsAt        string  `json:"endsAt,omitempty"`
	GuestTimezone string  `json:"guestTimezone,omitempty"`
	Notes         *string `json:"notes,omitempty"`
}

func handleRescheduleVerb(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayMutateEventType(r.Context(), call, call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in rescheduleInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		startsAt, err := time.Parse(time.RFC3339, strings.TrimSpace(in.StartsAt))
		if err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", "startsAt must be an RFC 3339 timestamp")
			return
		}
		ctx := r.Context()
		et, sched, err := loadEventTypeAndSchedule(ctx, call, call.Name)
		if err != nil {
			if apierrors.IsNotFound(err) {
				addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
				return
			}
			addon.Fail(w, http.StatusInternalServerError, "WorkspaceError", err.Error())
			return
		}
		durationMin := et.Spec.DurationMinutes
		if durationMin <= 0 {
			durationMin = 30
		}
		endsAt := startsAt.Add(time.Duration(durationMin) * time.Minute)
		if rawEnd := strings.TrimSpace(in.EndsAt); rawEnd != "" {
			parsedEnd, err := time.Parse(time.RFC3339, rawEnd)
			if err != nil {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "endsAt must be an RFC 3339 timestamp")
				return
			}
			endsAt = parsedEnd
		}
		cur, err := scheduler.GetBooking(ctx, db.Workspace(call.Cluster), in.BookingID)
		if err != nil {
			writeSchedulerError(w, r, err)
			return
		}
		if cur.EventTypeName != et.Name {
			addon.Fail(w, http.StatusBadRequest, "BadInput", fmt.Sprintf("booking %s does not belong to event type %s", in.BookingID, et.Name))
			return
		}
		booking, err := scheduler.RescheduleBooking(ctx, db.Workspace(call.Cluster), scheduler.RescheduleRequest{
			BookingID:     in.BookingID,
			StartsAt:      startsAt,
			EndsAt:        endsAt,
			GuestTimezone: in.GuestTimezone,
			Notes:         in.Notes,
			MaxPerDay:     et.Spec.MaxPerDay,
			Schedule:      sched,
		})
		if err != nil {
			writeSchedulerError(w, r, err)
			return
		}
		refreshEventTypeStatusBestEffort(ctx, db, call, et.Name)
		addon.Result(w, booking)
	}
}

type cancelInput struct {
	BookingID string `json:"bookingId"`
	Reason    string `json:"reason,omitempty"`
}

func handleCancelVerb(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayMutateEventType(r.Context(), call, call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in cancelInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		ctx := r.Context()
		cur, err := scheduler.GetBooking(ctx, db.Workspace(call.Cluster), in.BookingID)
		if err != nil {
			writeSchedulerError(w, r, err)
			return
		}
		if cur.EventTypeName != call.Name {
			addon.Fail(w, http.StatusBadRequest, "BadInput", fmt.Sprintf("booking %s does not belong to event type %s", in.BookingID, call.Name))
			return
		}
		booking, err := scheduler.CancelBooking(ctx, db.Workspace(call.Cluster), in.BookingID, in.Reason)
		if err != nil {
			writeSchedulerError(w, r, err)
			return
		}
		refreshEventTypeStatusBestEffort(ctx, db, call, call.Name)
		addon.Result(w, booking)
	}
}

type toggleActiveInput struct {
	Active *bool `json:"active,omitempty"`
}

func handleToggleActiveVerb(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayMutateEventType(r.Context(), call, call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in toggleActiveInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		ctx := r.Context()
		et, err := getEventTypeFromWorkspace(ctx, call, call.Name)
		if err != nil {
			if apierrors.IsNotFound(err) {
				addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
				return
			}
			addon.Fail(w, http.StatusInternalServerError, "WorkspaceError", err.Error())
			return
		}
		next := !et.Spec.Active
		if in.Active != nil {
			next = *in.Active
		}
		et.Spec.Active = next
		u, err := toUnstructured(et)
		if err != nil {
			addon.Fail(w, http.StatusInternalServerError, "EncodeError", err.Error())
			return
		}
		updated, err := call.Workspace.Resource(eventTypesGVR).Update(ctx, u, metav1.UpdateOptions{})
		if err != nil {
			addon.Fail(w, http.StatusInternalServerError, "WorkspaceError", fmt.Sprintf("could not update event type: %v", err))
			return
		}
		_ = db
		addon.Result(w, map[string]any{
			"name":   updated.GetName(),
			"active": next,
		})
	}
}

func handleCreateMeetingDocVerb(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyPOST(w, r, call) {
			return
		}
		if err := mayMutateEventType(r.Context(), call, call.Name); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		var in createMeetingDocInput
		if err := addon.Input(r, &in); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		res, err := createMeetingDoc(r.Context(), db, call, call.Name, in)
		if err != nil {
			if apierrors.IsNotFound(err) {
				addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
				return
			}
			writeSchedulerError(w, r, err)
			return
		}
		addon.Result(w, res)
	}
}

func writeSchedulerError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *verbcall.Error
	switch {
	case errors.Is(err, scheduler.ErrConflict), errors.Is(err, scheduler.ErrMaxPerDay):
		addon.Fail(w, http.StatusConflict, "Conflict", err.Error())
	case errors.Is(err, scheduler.ErrNotFound):
		addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
	case errors.Is(err, scheduler.ErrOutsideAvailability), errors.Is(err, scheduler.ErrInvalidInput), errors.Is(err, scheduler.ErrInactive):
		addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
	case errors.As(err, &ve):
		status := ve.Status
		if status < 400 || status >= 600 || status == http.StatusServiceUnavailable {
			status = http.StatusBadGateway
		}
		code := ve.Code
		if code == "" {
			code = "UpstreamError"
		}
		addon.Fail(w, status, code, ve.Error())
	default:
		databaseFailed(w, r, err)
	}
}

func refreshEventTypeStatusBestEffort(ctx context.Context, db *database.DB, call addon.Call, name string) {
	et, err := getEventTypeFromWorkspace(ctx, call, name)
	if err != nil {
		return
	}
	stats, err := scheduler.EventTypeStats(ctx, db.Workspace(call.Cluster), string(et.UID), time.Now().UTC())
	if err != nil {
		return
	}
	et.Status.UpcomingBookings = stats.Upcoming
	et.Status.TotalBookings = stats.Total
	et.Status.CancelledCount = stats.Cancelled
	u, err := toUnstructured(et)
	if err != nil {
		return
	}
	if _, err := call.Workspace.Resource(eventTypesGVR).UpdateStatus(ctx, u, metav1.UpdateOptions{}); err != nil {
		klog.FromContext(ctx).V(2).Info("best-effort status refresh skipped", "eventType", name, "err", err)
	}
}
