import { GROUP, VERSION, type AvailabilitySchedule, type AvailabilityWindow, type EventType } from './addon'
import type { SchedulerAPI } from './api'

function weekdayWindows(days: number[], startHour: number, endHour: number): AvailabilityWindow[] {
  return days.map(dayOfWeek => ({
    dayOfWeek,
    startMinute: startHour * 60,
    endMinute: endHour * 60,
  }))
}

function nextWeekday(base: Date, daysAhead: number): Date {
  const d = new Date(Date.UTC(base.getUTCFullYear(), base.getUTCMonth(), base.getUTCDate() + daysAhead, 0, 0, 0))
  while (d.getUTCDay() === 0 || d.getUTCDay() === 6) {
    d.setUTCDate(d.getUTCDate() + 1)
  }
  return d
}

function isoAt(day: Date, hourUTC: number, minuteUTC = 0): string {
  const d = new Date(Date.UTC(day.getUTCFullYear(), day.getUTCMonth(), day.getUTCDate(), hourUTC, minuteUTC, 0))
  return d.toISOString().replace(/\.\d{3}Z$/, 'Z')
}

export async function seedDemoWorkspace(api: SchedulerAPI): Promise<{ schedules: number; eventTypes: number; bookings: number }> {
  const now = new Date()
  const blockedDay = nextWeekday(now, 14).toISOString().slice(0, 10)

  const schedules: AvailabilitySchedule[] = [
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'AvailabilitySchedule',
      metadata: { name: 'core-hours-pt' },
      spec: {
        displayName: 'Core Product Hours (PT)',
        hostEmail: 'maya.chen@acme.io',
        timezone: 'America/Los_Angeles',
        windows: weekdayWindows([1, 2, 3, 4, 5], 9, 17),
        blockedDates: [blockedDay],
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'AvailabilitySchedule',
      metadata: { name: 'emea-office-hours' },
      spec: {
        displayName: 'EMEA Engineering Hours (GMT)',
        hostEmail: 'liam.patel@acme.io',
        timezone: 'Europe/London',
        windows: weekdayWindows([1, 2, 3, 4, 5], 9, 17),
        blockedDates: [],
      },
    },
  ]

  let createdSchedules = 0
  for (const s of schedules) {
    try {
      await api.getSchedule(s.metadata.name)
    } catch {
      await api.createSchedule(s)
      createdSchedules++
    }
  }

  const eventTypes: EventType[] = [
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'EventType',
      metadata: { name: 'product-discovery-30' },
      spec: {
        title: 'Product Discovery Call',
        slug: 'product-discovery-30',
        description: 'Walk through platform requirements, roadmap fit, and deployment timeline.',
        scheduleRef: 'core-hours-pt',
        hostEmail: 'maya.chen@acme.io',
        durationMinutes: 30,
        bufferBeforeMinutes: 5,
        bufferAfterMinutes: 10,
        maxPerDay: 5,
        locationType: 'video',
        locationValue: 'meet.acme.io/discovery',
        active: true,
        colorToken: 'accent',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'EventType',
      metadata: { name: 'architecture-deep-dive' },
      spec: {
        title: 'Architecture Deep Dive',
        slug: 'architecture-deep-dive',
        description: 'Technical review of multi-cluster topology, security posture, and SLO targets.',
        scheduleRef: 'emea-office-hours',
        hostEmail: 'liam.patel@acme.io',
        durationMinutes: 60,
        bufferBeforeMinutes: 10,
        bufferAfterMinutes: 15,
        maxPerDay: 3,
        locationType: 'video',
        locationValue: 'meet.acme.io/arch',
        active: true,
        colorToken: 'info',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'EventType',
      metadata: { name: 'quick-intro-15' },
      spec: {
        title: 'Quick Intro Chat',
        slug: 'quick-intro-15',
        description: 'Fast 15-minute triage call to connect with the right engineering lead.',
        scheduleRef: 'core-hours-pt',
        hostEmail: 'maya.chen@acme.io',
        durationMinutes: 15,
        bufferBeforeMinutes: 0,
        bufferAfterMinutes: 5,
        maxPerDay: 8,
        locationType: 'phone',
        locationValue: '+1 (415) 555-0194',
        active: true,
        colorToken: 'success',
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'EventType',
      metadata: { name: 'exec-briefing-45' },
      spec: {
        title: 'Executive Briefing',
        slug: 'exec-briefing-45',
        description: 'Quarterly leadership briefing hosted in our San Francisco studio.',
        scheduleRef: 'core-hours-pt',
        hostEmail: 'maya.chen@acme.io',
        durationMinutes: 45,
        bufferBeforeMinutes: 15,
        bufferAfterMinutes: 15,
        maxPerDay: 2,
        locationType: 'in_person',
        locationValue: '548 Market St, Suite 400, SF',
        active: true,
        colorToken: 'warning',
      },
    },
  ]

  let createdEvents = 0
  for (const et of eventTypes) {
    try {
      await api.getEventType(et.metadata.name)
    } catch {
      await api.createEventType(et)
      createdEvents++
    }
  }

  const d1 = nextWeekday(now, 1)
  const d2 = nextWeekday(now, 2)
  const d3 = nextWeekday(now, 3)

  const demoBookings = [
    {
      eventType: 'product-discovery-30',
      startsAt: isoAt(d1, 17, 0), // 09:00 PT
      guestName: 'Elena Alvarez',
      guestEmail: 'elena@northstar.dev',
      guestTimezone: 'America/New_York',
      notes: 'Evaluating self-hosted scheduling for 120 engineers.',
      cancel: false,
    },
    {
      eventType: 'quick-intro-15',
      startsAt: isoAt(d1, 19, 0), // 11:00 PT
      guestName: 'Marcus Wright',
      guestEmail: 'marcus@kestrel.io',
      guestTimezone: 'America/Chicago',
      notes: 'Quick intro ahead of vendor consolidation.',
      cancel: false,
    },
    {
      eventType: 'architecture-deep-dive',
      startsAt: isoAt(d1, 10, 0), // 10:00 GMT
      guestName: 'Sora Takahashi',
      guestEmail: 'sora@hikari.jp',
      guestTimezone: 'Asia/Tokyo',
      notes: 'Reviewing advisory locks and RLS isolation.',
      cancel: false,
    },
    {
      eventType: 'exec-briefing-45',
      startsAt: isoAt(d2, 18, 0), // 10:00 PT
      guestName: 'Claire Dubois',
      guestEmail: 'claire@lumencloud.eu',
      guestTimezone: 'Europe/Berlin',
      notes: 'Q1 platform partnership discussion.',
      cancel: false,
    },
    {
      eventType: 'architecture-deep-dive',
      startsAt: isoAt(d2, 14, 0), // 14:00 GMT
      guestName: 'Noah Lindqvist',
      guestEmail: 'noah@fjord.se',
      guestTimezone: 'Europe/Berlin',
      notes: 'Multi-region calendar failover review.',
      cancel: false,
    },
    {
      eventType: 'product-discovery-30',
      startsAt: isoAt(d3, 20, 0), // 12:00 PT
      guestName: 'Priya Nair',
      guestEmail: 'priya@vectordata.ai',
      guestTimezone: 'America/Los_Angeles',
      notes: 'Initial scoping call.',
      cancel: true,
    },
  ]

  let createdBookings = 0
  for (const b of demoBookings) {
    try {
      const created = await api.book(b.eventType, {
        startsAt: b.startsAt,
        guestName: b.guestName,
        guestEmail: b.guestEmail,
        guestTimezone: b.guestTimezone,
        notes: b.notes,
        skipAvailabilityCheck: true,
      })
      createdBookings++
      if (b.cancel && created?.id) {
        await api.cancel(b.eventType, { bookingId: created.id, reason: 'Guest requested next week' })
      }
    } catch {
      // Ignore conflict if demo workspace was already seeded.
    }
  }

  return { schedules: createdSchedules, eventTypes: createdEvents, bookings: createdBookings }
}
