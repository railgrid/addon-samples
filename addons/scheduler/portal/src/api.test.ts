import { describe, expect, it } from 'vitest'
import { endpointResult, schedulerAPI } from './api'

function fakeFetch(answer: (url: string, init?: RequestInit) => Response) {
  const calls: Array<{ url: string; init?: RequestInit }> = []
  const fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    calls.push({ url, init })
    return answer(url, init)
  }
  return { fetch, calls }
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const apiBase = '/clusters/team1/apis/scheduler.samples.railgrid.ai/v1alpha1'

describe('schedulerAPI', () => {
  it('calls GET /overview, /slots, and /bookings through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { bookings: [], slots: [] } }))
    const api = schedulerAPI({ fetch, cluster: 'team1' })
    await api.overview()
    await api.integrations()
    await api.slots({ eventType: 'intro-30', date: '2027-01-04', days: 7, timezone: 'America/New_York' })
    await api.bookings({ eventType: 'intro-30', status: 'confirmed', limit: 50 })

    expect(calls[0].init?.method).toBe('GET')
    expect(calls[0].url).toBe(`${apiBase}/overview`)
    expect(calls[1].url).toBe(`${apiBase}/integrations`)
    expect(calls[2].url).toBe(`${apiBase}/slots?eventType=intro-30&date=2027-01-04&days=7&timezone=America%2FNew_York`)
    expect(calls[3].url).toBe(`${apiBase}/bookings?eventType=intro-30&status=confirmed&limit=50`)
  })

  it('wraps every verb POST body in {"input": ...}', async () => {
    const { fetch, calls } = fakeFetch(() => json({ result: { id: 'bk_1', active: false } }))
    const api = schedulerAPI({ fetch, cluster: 'team1' })

    await api.book('intro-30', {
      startsAt: '2027-01-04T17:00:00Z',
      guestName: 'Elena',
      guestEmail: 'elena@example.com',
      guestTimezone: 'UTC',
    })
    await api.reschedule('intro-30', {
      bookingId: 'bk_1',
      startsAt: '2027-01-05T17:00:00Z',
    })
    await api.rescheduleBooking('intro-30', {
      bookingId: 'bk_1',
      startsAt: '2027-01-06T17:00:00Z',
    })
    await api.cancel('intro-30', { bookingId: 'bk_1', reason: 'Conflict' })
    await api.toggleActive('intro-30', { active: false })
    await api.createMeetingDoc('intro-30', { bookingId: 'bk_1', agenda: 'Kickoff' })

    expect(calls).toHaveLength(6)
    expect(calls[0].url).toBe(`${apiBase}/eventtypes/intro-30/book`)
    expect(calls[1].url).toBe(`${apiBase}/eventtypes/intro-30/reschedule`)
    expect(calls[2].url).toBe(`${apiBase}/eventtypes/intro-30/reschedule-booking`)
    expect(calls[3].url).toBe(`${apiBase}/eventtypes/intro-30/cancel`)
    expect(calls[4].url).toBe(`${apiBase}/eventtypes/intro-30/toggle-active`)
    expect(calls[5].url).toBe(`${apiBase}/eventtypes/intro-30/create-meeting-doc`)

    for (const call of calls) {
      expect(call.init?.method).toBe('POST')
      const parsed = JSON.parse(String(call.init?.body)) as Record<string, unknown>
      expect(Object.keys(parsed)).toEqual(['input'])
      expect(parsed.input).toBeTruthy()
    }
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({
      input: {
        startsAt: '2027-01-04T17:00:00Z',
        guestName: 'Elena',
        guestEmail: 'elena@example.com',
        guestTimezone: 'UTC',
      },
    })
    expect(JSON.parse(String(calls[1].init?.body))).toEqual({
      input: {
        bookingId: 'bk_1',
        startsAt: '2027-01-05T17:00:00Z',
      },
    })
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({
      input: {
        bookingId: 'bk_1',
        startsAt: '2027-01-06T17:00:00Z',
      },
    })
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({
      input: { bookingId: 'bk_1', reason: 'Conflict' },
    })
    expect(JSON.parse(String(calls[4].init?.body))).toEqual({
      input: { active: false },
    })
    expect(JSON.parse(String(calls[5].init?.body))).toEqual({
      input: { bookingId: 'bk_1', agenda: 'Kickoff' },
    })
  })
})

describe('endpointResult', () => {
  it('throws the add-on error message', async () => {
    await expect(endpointResult(json({ error: { code: 'Conflict', message: 'slot conflicts with an existing booking' } }, 409))).rejects.toThrow(
      'slot conflicts with an existing booking',
    )
  })
  it('throws kcp Status refusal message', async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'eventtypes is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
