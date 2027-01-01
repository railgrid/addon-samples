import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  bookingsEndpoint,
  eventTypesRef,
  integrationsEndpoint,
  overviewEndpoint,
  schedulesRef,
  slotsEndpoint,
  type AvailabilitySchedule,
  type Booking,
  type BookingStatus,
  type EventType,
  type IntegrationsResponse,
  type MeetingDocResult,
  type OverviewResponse,
  type SlotsResponse,
} from './addon'
import type { SchedulerContext } from './context'

export interface SlotsQuery {
  eventType: string
  date?: string
  days?: number
  timezone?: string
}

export interface BookingsQuery {
  eventType?: string
  status?: BookingStatus | ''
  limit?: number
}

export interface BookVerbInput {
  startsAt: string
  endsAt?: string
  guestName: string
  guestEmail: string
  guestTimezone?: string
  notes?: string
  skipAvailabilityCheck?: boolean
}

export interface RescheduleVerbInput {
  bookingId: string
  startsAt: string
  endsAt?: string
  guestTimezone?: string
  notes?: string
}

export interface CancelVerbInput {
  bookingId: string
  reason?: string
}

export interface ToggleActiveVerbInput {
  active?: boolean
}

export interface CreateMeetingDocInput {
  bookingId?: string
  title?: string
  agenda?: string
  crmContext?: string
  library?: string
  parentName?: string
}

export interface SchedulerAPI {
  kube: KubeClient
  overview(): Promise<OverviewResponse>
  integrations(): Promise<IntegrationsResponse>
  slots(query: SlotsQuery): Promise<SlotsResponse>
  bookings(query?: BookingsQuery): Promise<{ bookings: Booking[] }>
  listEventTypes(): Promise<EventType[]>
  getEventType(name: string): Promise<EventType>
  createEventType(et: EventType): Promise<EventType>
  updateEventType(et: EventType): Promise<EventType>
  deleteEventType(name: string, uid?: string): Promise<void>
  listSchedules(): Promise<AvailabilitySchedule[]>
  getSchedule(name: string): Promise<AvailabilitySchedule>
  createSchedule(schedule: AvailabilitySchedule): Promise<AvailabilitySchedule>
  updateSchedule(schedule: AvailabilitySchedule): Promise<AvailabilitySchedule>
  deleteSchedule(name: string, uid?: string): Promise<void>
  book(eventTypeName: string, input: BookVerbInput): Promise<Booking>
  reschedule(eventTypeName: string, input: RescheduleVerbInput): Promise<Booking>
  rescheduleBooking(eventTypeName: string, input: RescheduleVerbInput): Promise<Booking>
  cancel(eventTypeName: string, input: CancelVerbInput): Promise<Booking>
  toggleActive(eventTypeName: string, input: ToggleActiveVerbInput): Promise<{ name: string; active: boolean }>
  createMeetingDoc(eventTypeName: string, input: CreateMeetingDocInput): Promise<MeetingDocResult>
  watchEventTypes(name?: string): WatchTarget
  watchSchedules(): WatchTarget
}

export function schedulerAPI(ctx: Pick<SchedulerContext, 'fetch' | 'cluster'>): SchedulerAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'scheduler-portal' })

  const getEndpoint = async <T>(ref: KubeResourceRef, query: Record<string, string | undefined>): Promise<T> => {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(query)) {
      if (v !== undefined && v !== '') params.set(k, v)
    }
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const postVerb = async <T>(eventTypeName: string, verb: string, input: object): Promise<T> => {
    const path = kubeResourcePath(ctx.cluster, eventTypesRef, { name: eventTypeName, subresource: verb })
    const res = await ctx.fetch(path, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(res)
  }

  return {
    kube,
    overview: () => getEndpoint<OverviewResponse>(overviewEndpoint, {}),
    integrations: () => getEndpoint<IntegrationsResponse>(integrationsEndpoint, {}),
    slots: query =>
      getEndpoint<SlotsResponse>(slotsEndpoint, {
        eventType: query.eventType,
        date: query.date,
        days: query.days ? String(query.days) : undefined,
        timezone: query.timezone,
      }),
    bookings: (query = {}) =>
      getEndpoint<{ bookings: Booking[] }>(bookingsEndpoint, {
        eventType: query.eventType,
        status: query.status,
        limit: query.limit ? String(query.limit) : undefined,
      }),
    listEventTypes: () => kube.listAll<EventType>(eventTypesRef),
    getEventType: name => kube.get<EventType>(eventTypesRef, name),
    createEventType: et => kube.create<EventType>(eventTypesRef, et),
    updateEventType: et => kube.update<EventType>(eventTypesRef, et),
    async deleteEventType(name, uid) {
      await kube.delete(eventTypesRef, name, uid ? { preconditions: { uid } } : {})
    },
    listSchedules: () => kube.listAll<AvailabilitySchedule>(schedulesRef),
    getSchedule: name => kube.get<AvailabilitySchedule>(schedulesRef, name),
    createSchedule: s => kube.create<AvailabilitySchedule>(schedulesRef, s),
    updateSchedule: s => kube.update<AvailabilitySchedule>(schedulesRef, s),
    async deleteSchedule(name, uid) {
      await kube.delete(schedulesRef, name, uid ? { preconditions: { uid } } : {})
    },
    book: (name, input) => postVerb<Booking>(name, 'book', input),
    reschedule: (name, input) => postVerb<Booking>(name, 'reschedule', input),
    rescheduleBooking: (name, input) => postVerb<Booking>(name, 'reschedule-booking', input),
    cancel: (name, input) => postVerb<Booking>(name, 'cancel', input),
    toggleActive: (name, input) => postVerb<{ name: string; active: boolean }>(name, 'toggle-active', input),
    createMeetingDoc: (name, input) => postVerb<MeetingDocResult>(name, 'create-meeting-doc', input),
    watchEventTypes: name => ({
      cluster: ctx.cluster,
      ref: eventTypesRef,
      ...(name ? { fieldSelector: `metadata.name=${name}` } : {}),
    }),
    watchSchedules: () => ({ cluster: ctx.cluster, ref: schedulesRef }),
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response: fall back to status line.
  }
  if (!response.ok || body.error) {
    const message = body.error?.message || body.message || `${response.status} ${response.statusText}`.trim()
    throw new Error(message)
  }
  return body.result as T
}

export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  return String(error)
}
