# `addon-scheduler` Specification

## Overview

`addon-scheduler` is a standalone, self-hosted scheduling and booking add-on for Railgrid (Calendly / Cal.com replacement) requiring **zero external SaaS keys**.

- **Add-on name:** `scheduler`
- **API group / version:** `scheduler.samples.railgrid.ai/v1alpha1`
- **Module:** `github.com/railgrid/addon-samples/addons/scheduler`

## Custom Resource Definitions (Cluster-Scoped)

1. **`AvailabilitySchedule` (`availabilityschedules`)**
   - `spec`: `displayName`, `hostEmail`, `timezone` (IANA, default `UTC`), `windows` (`dayOfWeek` 0..6, `startMinute` 0..1439, `endMinute` 1..1440), `blockedDates` (`YYYY-MM-DD`).
   - `status`: `weeklyHours` (`int64`), `eventTypeCount` (`int`), `observedGeneration` (`int64`), `conditions`.
2. **`EventType` (`eventtypes`)**
   - `spec`: `title`, `slug`, `description`, `scheduleRef`, `hostEmail`, `durationMinutes` (`int`), `bufferBeforeMinutes` (`int`), `bufferAfterMinutes` (`int`), `maxPerDay` (`int`), `locationType` (`video` | `phone` | `in_person` | `custom`), `locationValue`, `active` (`bool`), `colorToken` (`accent` | `success` | `info` | `warning`).
   - `status`: `upcomingBookings` (`int`), `totalBookings` (`int`), `cancelledCount` (`int`), `observedGeneration` (`int64`), `conditions`.

All integer fields use exact `int`/`int64` types with zero `allowDangerousTypes`.

## PostgreSQL Schema (`migrations/0001_create_scheduler.sql`)

Single workspace-scoped table `scheduler_bookings` protected by `sdk/database` `FORCE ROW LEVEL SECURITY` (`railgrid_workspace` policy comparing `workspace` against `current_setting('railgrid.workspace', true)` for both `USING` and `WITH CHECK`).

- Primary key: `(workspace, id)`
- Indexes: `(workspace, host_email, starts_at)` and `(workspace, event_type_uid, starts_at)`
- Constraints: `CHECK (ends_at > starts_at)`, `CHECK (buffer_before_min >= 0)`, `CHECK (buffer_after_min >= 0)`, `CHECK (status IN ('confirmed', 'rescheduled', 'cancelled'))`

## Slot Generation & Double-Booking Prevention

- `scheduler.GenerateSlots` converts host IANA availability windows into concrete UTC intervals, formats `DisplayStart`/`DisplayEnd` in the guest IANA timezone, skips `blockedDates` and past slots, enforces `bufferBeforeMinutes`/`bufferAfterMinutes` around existing non-cancelled bookings using exact overlap math `!(newEnd <= existStart || newStart >= existEnd)`, and enforces `maxPerDay`.
- `scheduler.BookSlot` and `scheduler.RescheduleBooking` acquire `pg_advisory_xact_lock(hashtextextended($1 || ':' || $2, 0))` per `(workspace, host_email)` inside a transaction before checking conflicts and `maxPerDay`.

## Verbs (POST-only, `{"input": ...}`, `call.Allowed`)

- `eventtypes/<name>/book` (returns `409 Conflict` on overlap or `maxPerDay` breach)
- `eventtypes/<name>/reschedule`
- `eventtypes/<name>/cancel`
- `eventtypes/<name>/toggle-active`

## Read Endpoints (GET-only, `call.Allowed`)

- `/overview`
- `/slots?eventType=<name>&date=<YYYY-MM-DD>&days=<1..14>&timezone=<IANA>`
- `/bookings?eventType=<name>&status=<>&limit=100`

## MCP Tools (`call.Allowed`)

`list_event_types`, `list_schedules`, `get_available_slots`, `book_meeting`, `reschedule_meeting`, `cancel_meeting`, `list_bookings`.

## Console UI

Built with Vue 3 + Vite (`railgrid-addon-scheduler-portal`, `RailgridAddonScheduler`, element `<railgrid-addon-scheduler>`, scoped CSS under `.sc-app`), using Violet Circuit light-default tokens, Lucide icons, `<FormSelect>`, and `ctx.fetch` exclusively.
