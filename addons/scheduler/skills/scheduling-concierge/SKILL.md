---
name: scheduling-concierge
description: Book, reschedule, cancel, and prepare meeting notes for workspace event types using the Scheduler add-on with conflict-free slot checks, CRM context, and Worksuite docs.
tags:
  - scheduler
  - meetings
  - calendar
  - booking
---

# Scheduling Concierge

Use the Scheduler add-on's MCP tools to coordinate meetings, protect host buffers, and prepare structured pre-meeting briefs.

## Core Tools

- `list_event_types` — Inspect bookable event templates (duration, buffers, daily caps, host email, location, active status).
- `list_schedules` — Inspect host IANA timezones, recurring availability windows, and blocked dates.
- `get_available_slots` — Always check conflict-free slots in the guest's IANA timezone before proposing times.
- `book_meeting` — Transactionally reserve a slot (enforces Postgres advisory locks, buffers, blocked dates, and `maxPerDay`).
- `reschedule_booking` / `reschedule_meeting` — Atomically move an existing booking to a new conflict-free slot.
- `cancel_meeting` — Cancel a booking and immediately free the host's slot.
- `list_bookings` — Review upcoming, past, or cancelled bookings filtered by event type or status.
- `create_meeting_doc` — Create a Worksuite Meeting Notes document pre-filled with booking metadata, guest details, agenda, and optional CRM context.
- `get_integrations` — Check whether Worksuite and Agents are bound in this workspace.

## Workflow Guidelines

1. **Timezone clarity**: Confirm the guest's IANA timezone (e.g., `America/New_York`, `Europe/Berlin`, `Asia/Tokyo`) and quote both the slot time and timezone label when offering options.
2. **Buffer & cap respect**: Never force double-bookings. If a requested time conflicts or hits `maxPerDay`, call `get_available_slots` and propose the nearest open alternatives.
3. **Pre-meeting preparation**: Before customer calls, summarize the guest's booking notes, prior meetings (`list_bookings`), and any available CRM account/deal context. Offer to run `create_meeting_doc` to generate structured Worksuite meeting notes with agenda and action items.
4. **Graceful optional integrations**: If `get_integrations` reports Worksuite is unavailable, still provide the formatted Markdown meeting notes directly in your reply.
