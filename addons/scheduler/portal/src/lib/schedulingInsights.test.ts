import { describe, expect, it } from 'vitest'
import type { AvailabilitySchedule, Booking } from '../addon'
import {
  INTAKE_PROMPT_ANNOTATION,
  buildInviteBlurb,
  computeHostLoad,
  consumeFollowUpHint,
  formatMultiTimezoneStrip,
  getIntakePrompt,
  saveFollowUpHint,
  scheduleWeeklyMinutes,
} from './schedulingInsights'

function makeSchedule(name: string, hostEmail: string, timezone: string, hoursPerDay = 8): AvailabilitySchedule {
  return {
    metadata: { name },
    spec: {
      displayName: name,
      hostEmail,
      timezone,
      windows: [1, 2, 3, 4, 5].map(dayOfWeek => ({
        dayOfWeek,
        startMinute: 9 * 60,
        endMinute: (9 + hoursPerDay) * 60,
      })),
    },
    status: { weeklyHours: hoursPerDay * 5 },
  }
}

function makeBooking(
  id: string,
  hostEmail: string,
  startsAt: string,
  durationMin: number,
  status: Booking['status'] = 'confirmed',
): Booking {
  const s = new Date(startsAt)
  const e = new Date(s.getTime() + durationMin * 60000)
  return {
    id,
    eventTypeUid: 'uid-1',
    eventTypeName: 'discovery-30',
    hostEmail,
    guestName: 'Guest',
    guestEmail: 'guest@acme.io',
    guestTimezone: 'UTC',
    startsAt: s.toISOString(),
    endsAt: e.toISOString(),
    bufferBeforeMin: 0,
    bufferAfterMin: 0,
    status,
    createdAt: s.toISOString(),
    updatedAt: s.toISOString(),
  }
}

describe('computeHostLoad', () => {
  it('computes upcoming bookings, minutes, capacity %, and load levels within 7d window', () => {
    const now = new Date('2027-01-04T08:00:00Z')
    const schedules = [
      makeSchedule('maya-pt', 'maya@acme.io', 'America/Los_Angeles', 4), // 20h = 1200m
      makeSchedule('liam-gmt', 'liam@acme.io', 'Europe/London', 8), // 40h = 2400m
    ]
    const bookings = [
      makeBooking('b1', 'MAYA@acme.io', '2027-01-04T17:00:00Z', 400),
      makeBooking('b2', 'maya@acme.io', '2027-01-05T17:00:00Z', 400), // 800/1200 = 66.7% heavy
      makeBooking('b3', 'maya@acme.io', '2027-01-06T17:00:00Z', 60, 'cancelled'), // excluded
      makeBooking('b4', 'maya@acme.io', '2027-01-20T17:00:00Z', 60), // >7d excluded
      makeBooking('b5', 'liam@acme.io', '2027-01-05T10:00:00Z', 60), // 60/2400 = 2.5% light
      makeBooking('b6', 'liam@acme.io', '2027-01-02T10:00:00Z', 60), // past excluded
    ]

    expect(scheduleWeeklyMinutes(schedules[0])).toBe(1200)
    const rows = computeHostLoad(schedules, bookings, now)
    expect(rows).toHaveLength(2)
    expect(rows[0].scheduleName).toBe('maya-pt')
    expect(rows[0].upcomingBookings).toBe(2)
    expect(rows[0].bookedMinutes).toBe(800)
    expect(rows[0].loadPct).toBeCloseTo(66.7, 1)
    expect(rows[0].level).toBe('heavy')
    expect(rows[0].nextBookingAt).toBe('2027-01-04T17:00:00.000Z')

    expect(rows[1].scheduleName).toBe('liam-gmt')
    expect(rows[1].upcomingBookings).toBe(1)
    expect(rows[1].bookedMinutes).toBe(60)
    expect(rows[1].level).toBe('light')
  })

  it('handles empty schedules and bookings cleanly', () => {
    expect(computeHostLoad([], [], new Date('2027-01-04T08:00:00Z'))).toEqual([])
  })
})

describe('formatMultiTimezoneStrip', () => {
  it('renders Guest, Host, and UTC times simultaneously across DST and day boundaries', () => {
    // 2027-01-05T02:00:00Z = Jan 4 18:00 PST (Los Angeles) = Jan 5 11:00 JST (Tokyo)
    const items = formatMultiTimezoneStrip('2027-01-05T02:00:00Z', 'America/Los_Angeles', 'Asia/Tokyo', false)
    expect(items).toHaveLength(3)
    expect(items[0].role).toBe('Guest')
    expect(items[0].label).toMatch(/PST|GMT-8/)
    expect(items[0].sameDay).toBe(true)

    expect(items[1].role).toBe('Host')
    expect(items[1].label).toMatch(/JST|GMT\+9/)
    expect(items[1].sameDay).toBe(false)

    expect(items[2].role).toBe('UTC')
    expect(items[2].label).toBe('UTC')
    expect(items[2].subLabel).toBe('')
    expect(items[2].formatted).toContain('02:00')
    expect(items[0].subLabel).toBe(items[0].label)
  })
})

describe('buildInviteBlurb and intake prompt helper', () => {
  it('formats concise share blurb with optional next slot and intake prompt', () => {
    const full = buildInviteBlurb({
      title: 'Product Discovery Call',
      hostEmail: 'maya.chen@acme.io',
      durationMinutes: 30,
      locationLabel: 'Video',
      locationValue: 'meet.acme.io/discovery',
      timezone: 'America/Los_Angeles',
      nextSlotDisplay: '2027-01-04 17:00 UTC',
      url: 'https://console.example/addons/scheduler/events/product-discovery-30',
      intakePrompt: 'Share your current tooling and team size.',
    })
    expect(full).toContain('Product Discovery Call (30 min)')
    expect(full).toContain('Next open slot: 2027-01-04 17:00 UTC')
    expect(full).toContain('Before we meet: Share your current tooling and team size.')
    expect(full).toContain('Book a time: https://console.example/addons/scheduler/events/product-discovery-30')

    const minimal = buildInviteBlurb({
      title: 'Quick Intro',
      hostEmail: 'liam@acme.io',
      durationMinutes: 15,
      locationLabel: 'Phone',
      url: 'https://console.example/events/intro',
    })
    expect(minimal).not.toContain('Next open slot:')
    expect(minimal).not.toContain('Before we meet:')
  })

  it('reads intake prompt from annotation safely', () => {
    expect(getIntakePrompt(undefined)).toBe('')
    expect(getIntakePrompt({ [INTAKE_PROMPT_ANNOTATION]: '  Please share agenda links  ' })).toBe('Please share agenda links')
  })
})

describe('follow-up hint storage', () => {
  it('stores, matches eventTypeName, and consumes once', () => {
    const store = new Map<string, string>()
    const original = globalThis.sessionStorage
    Object.defineProperty(globalThis, 'sessionStorage', {
      configurable: true,
      value: {
        getItem: (k: string) => store.get(k) ?? null,
        setItem: (k: string, v: string) => { store.set(k, v) },
        removeItem: (k: string) => { store.delete(k) },
      },
    })
    try {
      saveFollowUpHint({
        eventTypeName: 'discovery-30',
        guestName: 'Elena Alvarez',
        guestEmail: 'elena@northstar.dev',
        guestTimezone: 'America/New_York',
      })
      expect(consumeFollowUpHint('other-event')).toBeNull()
      const got = consumeFollowUpHint('discovery-30')
      expect(got?.guestName).toBe('Elena Alvarez')
      expect(got?.guestEmail).toBe('elena@northstar.dev')
      expect(consumeFollowUpHint('discovery-30')).toBeNull()
    } finally {
      Object.defineProperty(globalThis, 'sessionStorage', {
        configurable: true,
        value: original,
      })
    }
  })
})
