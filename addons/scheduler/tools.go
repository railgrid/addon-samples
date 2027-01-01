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
	"fmt"
	"strings"
	"time"

	"github.com/railgrid/addon-samples/addons/scheduler/scheduler"
	"github.com/railgrid/railgrid/pkg/addons/sdk/addon"
	"github.com/railgrid/railgrid/pkg/addons/sdk/database"
)

// tools are the add-on's MCP tools. Every tool enforces call.Allowed before acting.
func tools(db *database.DB) []addon.Tool {
	return []addon.Tool{
		{
			Name:        "list_event_types",
			Description: "List bookable event types in this workspace, including duration, buffers, location, host, active state, and upcoming booking counts.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := mayReadResource(ctx, call, eventTypesGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				items, err := listEventTypesFromWorkspace(ctx, call)
				if err != nil {
					return nil, fmt.Errorf("listing event types failed: %w", err)
				}
				return map[string]any{"eventTypes": items}, nil
			},
		},
		{
			Name:        "list_schedules",
			Description: "List availability schedules in this workspace, including timezone, recurring weekly windows, and blocked dates.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := mayReadResource(ctx, call, availabilitySchedulesGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				items, err := listSchedulesFromWorkspace(ctx, call)
				if err != nil {
					return nil, fmt.Errorf("listing schedules failed: %w", err)
				}
				return map[string]any{"schedules": items}, nil
			},
		},
		{
			Name:        "get_available_slots",
			Description: "Compute conflict-free bookable time slots for an EventType formatted in the guest's IANA timezone.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"eventType": map[string]any{"type": "string", "description": "EventType object name."},
					"date":      map[string]any{"type": "string", "description": "Start date YYYY-MM-DD in host timezone (defaults to today)."},
					"days":      map[string]any{"type": "integer", "description": "Number of days to inspect (1..14, defaults to 7)."},
					"timezone":  map[string]any{"type": "string", "description": "Guest IANA timezone (defaults to UTC)."},
				},
				"required":             []string{"eventType"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					EventType string `json:"eventType"`
					Date      string `json:"date"`
					Days      int    `json:"days"`
					Timezone  string `json:"timezone"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayReadResource(ctx, call, eventTypesGVR.Resource, in.EventType, "get"); err != nil {
					return nil, err
				}
				if err := mayReadResource(ctx, call, availabilitySchedulesGVR.Resource, "", "get"); err != nil {
					return nil, err
				}
				et, sched, err := loadEventTypeAndSchedule(ctx, call, in.EventType)
				if err != nil {
					return nil, err
				}
				if sched == nil {
					return nil, fmt.Errorf("availability schedule %q not found", et.Spec.ScheduleRef)
				}
				hostLoc, hostTZ, err := scheduler.LoadTimezone(sched.Spec.Timezone)
				if err != nil {
					return nil, err
				}
				now := time.Now().UTC()
				startDate := now.In(hostLoc)
				if strings.TrimSpace(in.Date) != "" {
					startDate, err = time.ParseInLocation("2006-01-02", strings.TrimSpace(in.Date), hostLoc)
					if err != nil {
						return nil, fmt.Errorf("date must be YYYY-MM-DD")
					}
				}
				days := in.Days
				if days <= 0 {
					days = 7
				}
				if days > 14 {
					days = 14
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
					return nil, err
				}
				slots, err := scheduler.GenerateSlots(scheduler.SlotOptions{
					Schedule:      sched,
					EventType:     et,
					StartDate:     startDate,
					Days:          days,
					GuestTimezone: in.Timezone,
					Now:           now,
					Existing:      existing,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"eventType":    et.Name,
					"hostTimezone": hostTZ,
					"timezone":     in.Timezone,
					"slots":        slots,
				}, nil
			},
		},
		{
			Name:        "book_meeting",
			Description: "Transactionally book a conflict-free meeting slot for an EventType with advisory-lock double-booking protection.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"eventType":     map[string]any{"type": "string", "description": "EventType object name."},
					"startsAt":      map[string]any{"type": "string", "description": "Start time in RFC 3339 format."},
					"guestName":     map[string]any{"type": "string", "description": "Guest display name."},
					"guestEmail":    map[string]any{"type": "string", "description": "Guest email address."},
					"guestTimezone": map[string]any{"type": "string", "description": "Guest IANA timezone (defaults to UTC)."},
					"notes":         map[string]any{"type": "string", "description": "Optional meeting notes."},
				},
				"required":             []string{"eventType", "startsAt", "guestName", "guestEmail"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					EventType     string `json:"eventType"`
					StartsAt      string `json:"startsAt"`
					GuestName     string `json:"guestName"`
					GuestEmail    string `json:"guestEmail"`
					GuestTimezone string `json:"guestTimezone"`
					Notes         string `json:"notes"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayMutateEventType(ctx, call, in.EventType); err != nil {
					return nil, err
				}
				startsAt, err := time.Parse(time.RFC3339, strings.TrimSpace(in.StartsAt))
				if err != nil {
					return nil, fmt.Errorf("startsAt must be RFC 3339")
				}
				et, sched, err := loadEventTypeAndSchedule(ctx, call, in.EventType)
				if err != nil {
					return nil, err
				}
				if !et.Spec.Active {
					return nil, scheduler.ErrInactive
				}
				durationMin := et.Spec.DurationMinutes
				if durationMin <= 0 {
					durationMin = 30
				}
				b, err := scheduler.BookSlot(ctx, db.Workspace(call.Cluster), scheduler.BookRequest{
					EventTypeUID:    string(et.UID),
					EventTypeName:   et.Name,
					HostEmail:       et.Spec.HostEmail,
					GuestName:       in.GuestName,
					GuestEmail:      in.GuestEmail,
					GuestTimezone:   in.GuestTimezone,
					StartsAt:        startsAt,
					EndsAt:          startsAt.Add(time.Duration(durationMin) * time.Minute),
					BufferBeforeMin: et.Spec.BufferBeforeMinutes,
					BufferAfterMin:  et.Spec.BufferAfterMinutes,
					MaxPerDay:       et.Spec.MaxPerDay,
					Notes:           in.Notes,
					Schedule:        sched,
				})
				if err != nil {
					return nil, err
				}
				refreshEventTypeStatusBestEffort(ctx, db, call, et.Name)
				return b, nil
			},
		},
		{
			Name:        "reschedule_meeting",
			Description: "Transactionally move an existing meeting booking to a new conflict-free slot.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"eventType":     map[string]any{"type": "string", "description": "EventType object name."},
					"bookingId":     map[string]any{"type": "string", "description": "Booking ID to reschedule."},
					"startsAt":      map[string]any{"type": "string", "description": "New start time in RFC 3339 format."},
					"guestTimezone": map[string]any{"type": "string", "description": "Optional updated guest IANA timezone."},
				},
				"required":             []string{"eventType", "bookingId", "startsAt"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in rescheduleToolArgs
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				return executeRescheduleTool(ctx, db, call, in)
			},
		},
		{
			Name:        "cancel_meeting",
			Description: "Cancel an existing booking and immediately release its slot.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"eventType": map[string]any{"type": "string", "description": "EventType object name."},
					"bookingId": map[string]any{"type": "string", "description": "Booking ID to cancel."},
					"reason":    map[string]any{"type": "string", "description": "Optional cancellation reason."},
				},
				"required":             []string{"eventType", "bookingId"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					EventType string `json:"eventType"`
					BookingID string `json:"bookingId"`
					Reason    string `json:"reason"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayMutateEventType(ctx, call, in.EventType); err != nil {
					return nil, err
				}
				cur, err := scheduler.GetBooking(ctx, db.Workspace(call.Cluster), in.BookingID)
				if err != nil {
					return nil, err
				}
				if cur.EventTypeName != in.EventType {
					return nil, fmt.Errorf("%w: booking %s does not belong to event type %s", scheduler.ErrInvalidInput, in.BookingID, in.EventType)
				}
				b, err := scheduler.CancelBooking(ctx, db.Workspace(call.Cluster), in.BookingID, in.Reason)
				if err != nil {
					return nil, err
				}
				refreshEventTypeStatusBestEffort(ctx, db, call, in.EventType)
				return b, nil
			},
		},
		{
			Name:        "list_bookings",
			Description: "List bookings in this workspace filtered optionally by event type name or status.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"eventType": map[string]any{"type": "string", "description": "Optional EventType object name."},
					"status":    map[string]any{"type": "string", "description": "Optional status filter: confirmed, rescheduled, or cancelled."},
					"limit":     map[string]any{"type": "integer", "description": "Max bookings to return (1..500, default 100)."},
				},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					EventType string `json:"eventType"`
					Status    string `json:"status"`
					Limit     int    `json:"limit"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				verb := "list"
				if in.EventType != "" {
					verb = "get"
				}
				if err := mayReadResource(ctx, call, eventTypesGVR.Resource, in.EventType, verb); err != nil {
					return nil, err
				}
				items, err := scheduler.ListBookings(ctx, db.Workspace(call.Cluster), scheduler.BookingFilter{
					EventTypeName: in.EventType,
					Status:        in.Status,
					Limit:         in.Limit,
				})
				if err != nil {
					return nil, err
				}
				return map[string]any{"bookings": items}, nil
			},
		},
		{
			Name:        "get_integrations",
			Description: "Check live availability and counts for optional Railgrid platform integrations (Worksuite documents and Agents).",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, _ json.RawMessage) (any, error) {
				if err := mayReadResource(ctx, call, eventTypesGVR.Resource, "", "list"); err != nil {
					return nil, err
				}
				return integrationsReport{
					Worksuite: probeWorksuite(ctx, call),
					Agents:    probeAgents(ctx, call),
				}, nil
			},
		},
		{
			Name:        "reschedule_booking",
			Description: "Atomically reschedule an existing booking inside a Postgres transaction with advisory-lock conflict checking.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"eventType":     map[string]any{"type": "string", "description": "EventType object name."},
					"bookingId":     map[string]any{"type": "string", "description": "Booking ID to reschedule."},
					"startsAt":      map[string]any{"type": "string", "description": "New start time in RFC 3339 format."},
					"guestTimezone": map[string]any{"type": "string", "description": "Optional updated guest IANA timezone."},
					"notes":         map[string]any{"type": "string", "description": "Optional updated meeting notes."},
				},
				"required":             []string{"eventType", "bookingId", "startsAt"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in rescheduleToolArgs
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				return executeRescheduleTool(ctx, db, call, in)
			},
		},
		{
			Name:        "create_meeting_doc",
			Description: "Generate a Worksuite Meeting Notes document pre-filled with event type details, booking metadata, guest info, agenda, and optional CRM context.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"eventType":  map[string]any{"type": "string", "description": "EventType object name."},
					"bookingId":  map[string]any{"type": "string", "description": "Optional booking ID to include guest and schedule details."},
					"title":      map[string]any{"type": "string", "description": "Optional document title override."},
					"agenda":     map[string]any{"type": "string", "description": "Optional custom agenda markdown."},
					"crmContext": map[string]any{"type": "string", "description": "Optional CRM account/deal context markdown."},
					"library":    map[string]any{"type": "string", "description": "Optional Worksuite DocumentLibrary name."},
				},
				"required":             []string{"eventType"},
				"additionalProperties": false,
			},
			Handle: func(ctx context.Context, call addon.Call, arguments json.RawMessage) (any, error) {
				var in struct {
					EventType  string `json:"eventType"`
					BookingID  string `json:"bookingId"`
					Title      string `json:"title"`
					Agenda     string `json:"agenda"`
					CRMContext string `json:"crmContext"`
					Library    string `json:"library"`
				}
				if err := decodeToolArgs(arguments, &in); err != nil {
					return nil, err
				}
				if err := mayMutateEventType(ctx, call, in.EventType); err != nil {
					return nil, err
				}
				return createMeetingDoc(ctx, db, call, in.EventType, createMeetingDocInput{
					BookingID:  in.BookingID,
					Title:      in.Title,
					Agenda:     in.Agenda,
					CRMContext: in.CRMContext,
					Library:    in.Library,
				})
			},
		},
	}
}

type rescheduleToolArgs struct {
	EventType     string  `json:"eventType"`
	BookingID     string  `json:"bookingId"`
	StartsAt      string  `json:"startsAt"`
	GuestTimezone string  `json:"guestTimezone"`
	Notes         *string `json:"notes"`
}

func executeRescheduleTool(ctx context.Context, db *database.DB, call addon.Call, in rescheduleToolArgs) (any, error) {
	if err := mayMutateEventType(ctx, call, in.EventType); err != nil {
		return nil, err
	}
	startsAt, err := time.Parse(time.RFC3339, strings.TrimSpace(in.StartsAt))
	if err != nil {
		return nil, fmt.Errorf("startsAt must be RFC 3339")
	}
	et, sched, err := loadEventTypeAndSchedule(ctx, call, in.EventType)
	if err != nil {
		return nil, err
	}
	cur, err := scheduler.GetBooking(ctx, db.Workspace(call.Cluster), in.BookingID)
	if err != nil {
		return nil, err
	}
	if cur.EventTypeName != et.Name {
		return nil, fmt.Errorf("%w: booking %s does not belong to event type %s", scheduler.ErrInvalidInput, in.BookingID, et.Name)
	}
	durationMin := et.Spec.DurationMinutes
	if durationMin <= 0 {
		durationMin = 30
	}
	b, err := scheduler.RescheduleBooking(ctx, db.Workspace(call.Cluster), scheduler.RescheduleRequest{
		BookingID:     in.BookingID,
		StartsAt:      startsAt,
		EndsAt:        startsAt.Add(time.Duration(durationMin) * time.Minute),
		GuestTimezone: in.GuestTimezone,
		Notes:         in.Notes,
		MaxPerDay:     et.Spec.MaxPerDay,
		Schedule:      sched,
	})
	if err != nil {
		return nil, err
	}
	refreshEventTypeStatusBestEffort(ctx, db, call, et.Name)
	return b, nil
}

func decodeToolArgs(arguments json.RawMessage, into any) error {
	if len(arguments) == 0 {
		return nil
	}
	if err := json.Unmarshal(arguments, into); err != nil {
		return fmt.Errorf("invalid tool arguments: %w", err)
	}
	return nil
}
