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
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	schedulerv1alpha1 "github.com/railgrid/addon-samples/addons/scheduler/apis/v1alpha1"
	"github.com/railgrid/addon-samples/addons/scheduler/scheduler"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// endpoints are the add-on's read-only backend routes:
//
//	GET .../overview
//	GET .../slots?eventType=<name>&date=<YYYY-MM-DD>&days=<1..14>&timezone=<IANA>
//	GET .../bookings?eventType=<name>&status=<>&limit=100
//	GET .../integrations
func endpoints(db *database.DB) []addon.Endpoint {
	return []addon.Endpoint{
		{Name: "overview", Handle: handleOverview(db)},
		{Name: "slots", Handle: handleSlots(db)},
		{Name: "bookings", Handle: handleBookings(db)},
		{Name: "integrations", Handle: handleIntegrations()},
	}
}

type eventTypeSummary struct {
	Name                string `json:"name"`
	Title               string `json:"title"`
	Slug                string `json:"slug"`
	Description         string `json:"description,omitempty"`
	ScheduleRef         string `json:"scheduleRef"`
	HostEmail           string `json:"hostEmail"`
	DurationMinutes     int    `json:"durationMinutes"`
	BufferBeforeMinutes int    `json:"bufferBeforeMinutes"`
	BufferAfterMinutes  int    `json:"bufferAfterMinutes"`
	MaxPerDay           int    `json:"maxPerDay"`
	LocationType        string `json:"locationType"`
	LocationValue       string `json:"locationValue,omitempty"`
	Active              bool   `json:"active"`
	ColorToken          string `json:"colorToken"`
	UpcomingBookings    int    `json:"upcomingBookings"`
	TotalBookings       int    `json:"totalBookings"`
	CancelledCount      int    `json:"cancelledCount"`
}

func handleOverview(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		if err := mayReadResource(r.Context(), call, eventTypesGVR.Resource, "", "list"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		if err := mayReadResource(r.Context(), call, availabilitySchedulesGVR.Resource, "", "list"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		ctx := r.Context()
		ws := db.Workspace(call.Cluster)
		now := time.Now().UTC()

		eventTypes, err := listEventTypesFromWorkspace(ctx, call)
		if err != nil {
			klog.FromContext(ctx).Error(err, "listing EventTypes failed")
			addon.Fail(w, http.StatusInternalServerError, "WorkspaceError", "could not list event types")
			return
		}
		schedules, err := listSchedulesFromWorkspace(ctx, call)
		if err != nil {
			klog.FromContext(ctx).Error(err, "listing AvailabilitySchedules failed")
			addon.Fail(w, http.StatusInternalServerError, "WorkspaceError", "could not list availability schedules")
			return
		}
		metrics, err := scheduler.ComputeWorkspaceMetrics(ctx, ws, now)
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		allBookings, err := scheduler.ListBookings(ctx, ws, scheduler.BookingFilter{Limit: 500})
		if err != nil {
			databaseFailed(w, r, err)
			return
		}

		statsByUID := map[string]scheduler.BookingStats{}
		nextBookings := []scheduler.Booking{}
		for _, b := range allBookings {
			st := statsByUID[b.EventTypeUID]
			st.Total++
			if b.Status == scheduler.StatusCancelled {
				st.Cancelled++
			} else if b.EndsAt.After(now) {
				st.Upcoming++
				if len(nextBookings) < 10 {
					nextBookings = append(nextBookings, b)
				}
			}
			statsByUID[b.EventTypeUID] = st
		}

		activeCount := 0
		summaries := make([]eventTypeSummary, 0, len(eventTypes))
		for _, et := range eventTypes {
			if et.Spec.Active {
				activeCount++
			}
			st := statsByUID[string(et.UID)]
			locType := et.Spec.LocationType
			if locType == "" {
				locType = "video"
			}
			color := et.Spec.ColorToken
			if color == "" {
				color = "accent"
			}
			summaries = append(summaries, eventTypeSummary{
				Name:                et.Name,
				Title:               et.Spec.Title,
				Slug:                et.Spec.Slug,
				Description:         et.Spec.Description,
				ScheduleRef:         et.Spec.ScheduleRef,
				HostEmail:           et.Spec.HostEmail,
				DurationMinutes:     et.Spec.DurationMinutes,
				BufferBeforeMinutes: et.Spec.BufferBeforeMinutes,
				BufferAfterMinutes:  et.Spec.BufferAfterMinutes,
				MaxPerDay:           et.Spec.MaxPerDay,
				LocationType:        locType,
				LocationValue:       et.Spec.LocationValue,
				Active:              et.Spec.Active,
				ColorToken:          color,
				UpcomingBookings:    st.Upcoming,
				TotalBookings:       st.Total,
				CancelledCount:      st.Cancelled,
			})
		}
		sort.Slice(summaries, func(i, j int) bool {
			return summaries[i].Title < summaries[j].Title
		})

		utilization := scheduler.ComputeWeeklyUtilization(allBookings, eventTypes, schedules, now)

		addon.Result(w, map[string]any{
			"activeEventTypes": activeCount,
			"totalEventTypes":  len(eventTypes),
			"upcomingBookings": metrics.UpcomingBookings,
			"bookingsLast7d":   metrics.BookingsLast7d,
			"cancellationRate": metrics.CancellationRate,
			"totalBookings":    metrics.TotalBookings,
			"cancelledCount":   metrics.CancelledCount,
			"schedulesCount":   len(schedules),
			"eventTypes":       summaries,
			"nextBookings":     nextBookings,
			"utilization":      utilization,
		})
	}
}

func handleSlots(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		q := r.URL.Query()
		eventTypeName := strings.TrimSpace(q.Get("eventType"))
		if eventTypeName == "" {
			addon.Fail(w, http.StatusBadRequest, "BadInput", "eventType query parameter is required")
			return
		}
		if err := mayReadResource(r.Context(), call, eventTypesGVR.Resource, eventTypeName, "get"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		if err := mayReadResource(r.Context(), call, availabilitySchedulesGVR.Resource, "", "get"); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}

		days := 7
		if raw := strings.TrimSpace(q.Get("days")); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 14 {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "days must be an integer between 1 and 14")
				return
			}
			days = parsed
		}
		guestTZ := strings.TrimSpace(q.Get("timezone"))
		if _, _, err := scheduler.LoadTimezone(guestTZ); err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}

		ctx := r.Context()
		et, sched, err := loadEventTypeAndSchedule(ctx, call, eventTypeName)
		if err != nil {
			if apierrors.IsNotFound(err) {
				addon.Fail(w, http.StatusNotFound, "NotFound", err.Error())
				return
			}
			addon.Fail(w, http.StatusInternalServerError, "WorkspaceError", err.Error())
			return
		}
		if sched == nil {
			addon.Fail(w, http.StatusBadRequest, "ScheduleNotFound", fmt.Sprintf("availability schedule %q not found", et.Spec.ScheduleRef))
			return
		}

		hostLoc, hostTZ, err := scheduler.LoadTimezone(sched.Spec.Timezone)
		if err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadSchedule", err.Error())
			return
		}
		now := time.Now().UTC()
		startDate := now.In(hostLoc)
		if rawDate := strings.TrimSpace(q.Get("date")); rawDate != "" {
			parsed, err := time.ParseInLocation("2006-01-02", rawDate, hostLoc)
			if err != nil {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "date must be YYYY-MM-DD")
				return
			}
			startDate = parsed
		}

		rangeStart := time.Date(startDate.Year(), startDate.Month(), startDate.Day(), 0, 0, 0, 0, hostLoc).UTC().Add(-24 * time.Hour)
		rangeEnd := rangeStart.Add(time.Duration(days+2) * 24 * time.Hour)
		existing, err := scheduler.ListBookings(ctx, db.Workspace(call.Cluster), scheduler.BookingFilter{
			HostEmail: et.Spec.HostEmail,
			From:      rangeStart,
			To:        rangeEnd,
			Limit:     500,
		})
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		slots, err := scheduler.GenerateSlots(scheduler.SlotOptions{
			Schedule:      sched,
			EventType:     et,
			StartDate:     startDate,
			Days:          days,
			GuestTimezone: guestTZ,
			Now:           now,
			Existing:      existing,
		})
		if err != nil {
			addon.Fail(w, http.StatusBadRequest, "BadInput", err.Error())
			return
		}
		if guestTZ == "" {
			guestTZ = "UTC"
		}
		addon.Result(w, map[string]any{
			"eventType":    et.Name,
			"hostTimezone": hostTZ,
			"timezone":     guestTZ,
			"date":         startDate.Format("2006-01-02"),
			"days":         days,
			"slots":        slots,
		})
	}
}

func handleBookings(db *database.DB) func(http.ResponseWriter, *http.Request, addon.Call) {
	return func(w http.ResponseWriter, r *http.Request, call addon.Call) {
		if !onlyGET(w, r, call) {
			return
		}
		q := r.URL.Query()
		eventTypeName := strings.TrimSpace(q.Get("eventType"))
		status := strings.TrimSpace(q.Get("status"))
		if status != "" && status != scheduler.StatusConfirmed && status != scheduler.StatusRescheduled && status != scheduler.StatusCancelled {
			addon.Fail(w, http.StatusBadRequest, "BadInput", "status must be confirmed, rescheduled, or cancelled")
			return
		}
		limit := 100
		if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 1 || parsed > 500 {
				addon.Fail(w, http.StatusBadRequest, "BadInput", "limit must be between 1 and 500")
				return
			}
			limit = parsed
		}

		verb := "list"
		if eventTypeName != "" {
			verb = "get"
		}
		if err := mayReadResource(r.Context(), call, eventTypesGVR.Resource, eventTypeName, verb); err != nil {
			addon.Fail(w, http.StatusForbidden, "Forbidden", err.Error())
			return
		}
		bookings, err := scheduler.ListBookings(r.Context(), db.Workspace(call.Cluster), scheduler.BookingFilter{
			EventTypeName: eventTypeName,
			Status:        status,
			Limit:         limit,
		})
		if err != nil {
			databaseFailed(w, r, err)
			return
		}
		addon.Result(w, map[string]any{
			"bookings": bookings,
		})
	}
}

func onlyGET(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodGet {
		return true
	}
	w.Header().Set("Allow", http.MethodGet)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s is read-only: %s is not served", call.Resource, r.Method))
	return false
}

func onlyPOST(w http.ResponseWriter, r *http.Request, call addon.Call) bool {
	if r.Method == http.MethodPost {
		return true
	}
	w.Header().Set("Allow", http.MethodPost)
	addon.Fail(w, http.StatusMethodNotAllowed, "MethodNotAllowed", fmt.Sprintf("%s requires POST: %s is not served", call.Resource, r.Method))
	return false
}

func mayReadResource(ctx context.Context, call addon.Call, resource, name, verb string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    schedulerv1alpha1.GroupName,
		Version:  schedulerv1alpha1.Version,
		Resource: resource,
		Name:     name,
		Verb:     verb,
	})
	if err != nil {
		return fmt.Errorf("checking permission to %s %s failed: %w", verb, resource, err)
	}
	if !allowed {
		return fmt.Errorf("you may not %s %s in this workspace", verb, resource)
	}
	return nil
}

func mayMutateEventType(ctx context.Context, call addon.Call, name string) error {
	allowed, err := call.Allowed(ctx, authorizationv1.ResourceAttributes{
		Group:    schedulerv1alpha1.GroupName,
		Version:  schedulerv1alpha1.Version,
		Resource: eventTypesGVR.Resource,
		Name:     name,
		Verb:     "update",
	})
	if err != nil {
		return fmt.Errorf("checking permission to update eventtypes/%s failed: %w", name, err)
	}
	if !allowed {
		return errors.New("you may not update event types in this workspace")
	}
	return nil
}

func databaseFailed(w http.ResponseWriter, r *http.Request, err error) {
	klog.FromContext(r.Context()).Error(err, "The database failed a call")
	w.Header().Set("Retry-After", "5")
	addon.Fail(w, http.StatusServiceUnavailable, "DatabaseUnavailable", "the add-on's database cannot serve this now; try again shortly")
}

func listEventTypesFromWorkspace(ctx context.Context, call addon.Call) ([]schedulerv1alpha1.EventType, error) {
	ul, err := call.Workspace.Resource(eventTypesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]schedulerv1alpha1.EventType, 0, len(ul.Items))
	for i := range ul.Items {
		var et schedulerv1alpha1.EventType
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(ul.Items[i].Object, &et); err != nil {
			return nil, err
		}
		out = append(out, et)
	}
	return out, nil
}

func listSchedulesFromWorkspace(ctx context.Context, call addon.Call) ([]schedulerv1alpha1.AvailabilitySchedule, error) {
	ul, err := call.Workspace.Resource(availabilitySchedulesGVR).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]schedulerv1alpha1.AvailabilitySchedule, 0, len(ul.Items))
	for i := range ul.Items {
		var s schedulerv1alpha1.AvailabilitySchedule
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(ul.Items[i].Object, &s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func getEventTypeFromWorkspace(ctx context.Context, call addon.Call, name string) (*schedulerv1alpha1.EventType, error) {
	u, err := call.Workspace.Resource(eventTypesGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var et schedulerv1alpha1.EventType
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &et); err != nil {
		return nil, err
	}
	return &et, nil
}

func getScheduleFromWorkspace(ctx context.Context, call addon.Call, name string) (*schedulerv1alpha1.AvailabilitySchedule, error) {
	u, err := call.Workspace.Resource(availabilitySchedulesGVR).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	var s schedulerv1alpha1.AvailabilitySchedule
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func loadEventTypeAndSchedule(ctx context.Context, call addon.Call, eventTypeName string) (*schedulerv1alpha1.EventType, *schedulerv1alpha1.AvailabilitySchedule, error) {
	et, err := getEventTypeFromWorkspace(ctx, call, eventTypeName)
	if err != nil {
		return nil, nil, err
	}
	if et.Spec.ScheduleRef == "" {
		return et, nil, nil
	}
	sched, err := getScheduleFromWorkspace(ctx, call, et.Spec.ScheduleRef)
	if err != nil {
		if apierrors.IsNotFound(err) {
			return et, nil, nil
		}
		return nil, nil, err
	}
	return et, sched, nil
}

func toUnstructured(obj any) (*unstructured.Unstructured, error) {
	raw, err := json.Marshal(obj)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &unstructured.Unstructured{Object: m}, nil
}
