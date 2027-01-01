<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  ArrowLeft,
  Building2,
  Calendar,
  CalendarCheck2,
  Check,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Clock,
  Copy,
  Download,
  FileText,
  Globe,
  MapPin,
  Pause,
  Phone,
  Play,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Video,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import {
  TIMEZONE_OPTIONS,
  formatDateHeading,
  formatDateTime,
  formatSlotTime,
  locationLabel,
  pluralize,
  todayDateString,
  type Booking,
  type EventType,
  type MeetingDocResult,
  type Slot,
} from '../addon'
import { errorMessage, type SchedulerAPI } from '../api'
import type { SchedulerContext } from '../context'
import MeetingDocModal from '../components/MeetingDocModal.vue'
import { buildBookingIcs, downloadTextFile } from '../lib/exports'
import {
  formatArrCompact,
  formatCrmContextSummary,
  logMeetingToCrm,
  matchCrmGuest,
  probeCrmDirectory,
  type CrmDirectory,
} from '../lib/railgridIntegrations'
import { consumeFollowUpHint, formatMultiTimezoneStrip, getIntakePrompt } from '../lib/schedulingInsights'
import { routePath } from '../routes'

const props = defineProps<{
  api: SchedulerAPI
  ctx: SchedulerContext
  name: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const loading = ref(true)
const slotsLoading = ref(false)
const loadError = ref('')
const eventType = ref<EventType | null>(null)
const bookings = ref<Booking[]>([])
const slots = ref<Slot[]>([])
const hostTimezone = ref('UTC')
const crmDir = ref<CrmDirectory | null>(null)

const todayStr = todayDateString()
const nowDate = new Date()
const viewYear = ref(nowDate.getFullYear())
const viewMonth = ref(nowDate.getMonth()) // 0-indexed
const selectedDate = ref(todayStr)
const guestTimezone = ref(Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC')
const use12h = ref(true)
const selectedSlot = ref<Slot | null>(null)

const guestName = ref('')
const guestEmail = ref('')
const guestNotes = ref('')
const logToCrmChecked = ref(true)
const bookingBusy = ref(false)
const bookingError = ref('')
const confirmedBooking = ref<Booking | null>(null)
const copiedLink = ref(false)
const followUpGuestLabel = ref('')

const docBusyId = ref<string | null>(null)
const docModalResult = ref<MeetingDocResult | null>(null)
const crmBusyId = ref<string | null>(null)

const rescheduleTarget = ref<Booking | null>(null)
const rescheduleStart = ref('')
const rescheduleBusy = ref(false)
const rescheduleError = ref('')

const cancelTarget = ref<Booking | null>(null)
const cancelReason = ref('')
const cancelBusy = ref(false)

const timezoneOptions = computed(() => {
  const exists = TIMEZONE_OPTIONS.some(o => o.value === guestTimezone.value)
  if (exists) return [...TIMEZONE_OPTIONS]
  return [{ value: guestTimezone.value, label: guestTimezone.value }, ...TIMEZONE_OPTIONS]
})

const hostInitials = computed(() => {
  const raw = eventType.value?.spec?.hostEmail || props.name
  const local = raw.split('@')[0] || raw
  const parts = local.split(/[._-]/).filter(Boolean)
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase()
  return local.slice(0, 2).toUpperCase()
})

const bookingPath = computed(() => {
  const path = routePath({ page: 'event-detail', name: props.name })
  return props.href(path) || `/${path}`
})

const liveCrmMatch = computed(() => matchCrmGuest(crmDir.value, guestEmail.value))
const intakePrompt = computed(() => getIntakePrompt(eventType.value?.metadata?.annotations))

const selectedSlotTzStrip = computed(() =>
  selectedSlot.value
    ? formatMultiTimezoneStrip(selectedSlot.value.startsAt, guestTimezone.value, hostTimezone.value, use12h.value)
    : [],
)

const confirmedTzStrip = computed(() =>
  confirmedBooking.value
    ? formatMultiTimezoneStrip(
        confirmedBooking.value.startsAt,
        confirmedBooking.value.guestTimezone,
        hostTimezone.value,
        use12h.value,
      )
    : [],
)

const slotsByDate = computed(() => {
  const map = new Map<string, Slot[]>()
  for (const s of slots.value) {
    const arr = map.get(s.date) ?? []
    arr.push(s)
    map.set(s.date, arr)
  }
  return map
})

const selectedDateSlots = computed(() => slotsByDate.value.get(selectedDate.value) ?? [])

const monthLabel = computed(() => {
  const d = new Date(Date.UTC(viewYear.value, viewMonth.value, 1, 12, 0, 0))
  return new Intl.DateTimeFormat('en-US', { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(d)
})

interface CalendarCell {
  dateStr: string
  day: number
  inMonth: boolean
  isToday: boolean
  isPast: boolean
  availableCount: number
}

const calendarCells = computed<CalendarCell[]>(() => {
  const first = new Date(Date.UTC(viewYear.value, viewMonth.value, 1, 12, 0, 0))
  const startDow = first.getUTCDay() // 0 Sun..6 Sat
  const daysInMonth = new Date(Date.UTC(viewYear.value, viewMonth.value + 1, 0, 12, 0, 0)).getUTCDate()
  const cells: CalendarCell[] = []

  const fmt = (y: number, m: number, d: number) => {
    const dt = new Date(Date.UTC(y, m, d, 12, 0, 0))
    return `${dt.getUTCFullYear()}-${String(dt.getUTCMonth() + 1).padStart(2, '0')}-${String(dt.getUTCDate()).padStart(2, '0')}`
  }

  for (let i = 0; i < startDow; i++) {
    const dayNum = new Date(Date.UTC(viewYear.value, viewMonth.value, -startDow + i + 1, 12, 0, 0)).getUTCDate()
    const dateStr = fmt(viewYear.value, viewMonth.value, -startDow + i + 1)
    cells.push({
      dateStr,
      day: dayNum,
      inMonth: false,
      isToday: dateStr === todayStr,
      isPast: dateStr < todayStr,
      availableCount: slotsByDate.value.get(dateStr)?.length ?? 0,
    })
  }
  for (let d = 1; d <= daysInMonth; d++) {
    const dateStr = fmt(viewYear.value, viewMonth.value, d)
    cells.push({
      dateStr,
      day: d,
      inMonth: true,
      isToday: dateStr === todayStr,
      isPast: dateStr < todayStr,
      availableCount: slotsByDate.value.get(dateStr)?.length ?? 0,
    })
  }
  const rem = (7 - (cells.length % 7)) % 7
  for (let i = 1; i <= rem; i++) {
    const dateStr = fmt(viewYear.value, viewMonth.value + 1, i)
    cells.push({
      dateStr,
      day: i,
      inMonth: false,
      isToday: dateStr === todayStr,
      isPast: dateStr < todayStr,
      availableCount: slotsByDate.value.get(dateStr)?.length ?? 0,
    })
  }
  return cells
})

const locIcon = computed(() => {
  const t = eventType.value?.spec?.locationType
  if (t === 'phone') return Phone
  if (t === 'in_person') return MapPin
  return Video
})

function fetchAnchorDate(): string {
  const monthStart = `${viewYear.value}-${String(viewMonth.value + 1).padStart(2, '0')}-01`
  return monthStart > todayStr ? monthStart : todayStr
}

async function loadSlotsForWindow(anchor?: string) {
  slotsLoading.value = true
  try {
    const base = anchor || fetchAnchorDate()
    const [y, m, d] = base.split('-').map(Number)
    const secondDate = new Date(Date.UTC(y, (m || 1) - 1, (d || 1) + 14, 12, 0, 0))
    const secondStr = secondDate.toISOString().slice(0, 10)

    // Backend allows up to 14 days per query; fetch two adjacent windows for rich month dots.
    const [w1, w2] = await Promise.all([
      props.api.slots({ eventType: props.name, date: base, days: 14, timezone: guestTimezone.value }),
      props.api
        .slots({ eventType: props.name, date: secondStr, days: 14, timezone: guestTimezone.value })
        .catch(() => ({ slots: [] as Slot[], hostTimezone: '' })),
    ])
    const dedup = new Map<string, Slot>()
    for (const s of [...w1.slots, ...w2.slots]) dedup.set(s.startsAt, s)
    slots.value = Array.from(dedup.values()).sort((a, b) => a.startsAt.localeCompare(b.startsAt))
    hostTimezone.value = w1.hostTimezone || hostTimezone.value

    if (!slotsByDate.value.has(selectedDate.value) && slots.value.length > 0) {
      selectedDate.value = slots.value[0].date
    }
    if (selectedSlot.value && !dedup.has(selectedSlot.value.startsAt)) {
      selectedSlot.value = null
    }
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    slotsLoading.value = false
  }
}

async function loadAll() {
  loading.value = true
  loadError.value = ''
  try {
    const [et, bk, crm] = await Promise.all([
      props.api.getEventType(props.name),
      props.api.bookings({ eventType: props.name, limit: 100 }),
      probeCrmDirectory(props.ctx).catch(() => null),
    ])
    eventType.value = et
    bookings.value = bk.bookings
    crmDir.value = crm
    await loadSlotsForWindow()
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function shiftMonth(delta: number) {
  const next = new Date(Date.UTC(viewYear.value, viewMonth.value + delta, 1, 12, 0, 0))
  viewYear.value = next.getUTCFullYear()
  viewMonth.value = next.getUTCMonth()
  void loadSlotsForWindow()
}

function selectCalendarDay(cell: CalendarCell) {
  if (cell.isPast || cell.availableCount === 0) return
  selectedDate.value = cell.dateStr
  selectedSlot.value = null
  confirmedBooking.value = null
  bookingError.value = ''
}

async function copyLink() {
  try {
    await navigator.clipboard.writeText(bookingPath.value)
    copiedLink.value = true
    toast('ok', 'Booking link copied.')
    setTimeout(() => (copiedLink.value = false), 1800)
  } catch {
    toast('ok', `Booking path: ${bookingPath.value}`)
  }
}

async function submitBooking() {
  if (!selectedSlot.value) return
  bookingError.value = ''
  if (!guestName.value.trim() || !guestEmail.value.trim()) {
    bookingError.value = 'Guest name and email are required.'
    return
  }
  bookingBusy.value = true
  try {
    const created = await props.api.book(props.name, {
      startsAt: selectedSlot.value.startsAt,
      endsAt: selectedSlot.value.endsAt,
      guestName: guestName.value.trim(),
      guestEmail: guestEmail.value.trim(),
      guestTimezone: guestTimezone.value,
      notes: guestNotes.value.trim() || undefined,
    })

    const match = matchCrmGuest(crmDir.value, created.guestEmail)
    if (logToCrmChecked.value && match) {
      await logMeetingToCrm(props.ctx, {
        accountName: match.accountName,
        subject: `Booked: ${eventType.value?.spec?.title || props.name} with ${created.guestName}`,
        body: `Booking ID: ${created.id}\nTime: ${formatDateTime(created.startsAt, created.guestTimezone, use12h.value)} (${created.guestTimezone})\nNotes: ${created.notes || 'None'}`,
        occurredAt: created.startsAt,
      }).catch(err => toast('error', `CRM log skipped: ${errorMessage(err)}`))
    }

    confirmedBooking.value = created
    selectedSlot.value = null
    guestName.value = ''
    guestEmail.value = ''
    guestNotes.value = ''
    followUpGuestLabel.value = ''
    toast('ok', `Confirmed meeting for ${created.guestName}.`)
    await loadAll()
  } catch (err) {
    bookingError.value = errorMessage(err)
  } finally {
    bookingBusy.value = false
  }
}

async function handleCreateMeetingDoc(b: Booking) {
  docBusyId.value = b.id
  try {
    const match = matchCrmGuest(crmDir.value, b.guestEmail)
    const res = await props.api.createMeetingDoc(props.name, {
      bookingId: b.id,
      crmContext: match ? formatCrmContextSummary(match) : undefined,
    })
    docModalResult.value = res
    if (res.available) {
      toast('ok', `Created Worksuite doc "${res.title}".`)
    } else {
      toast('ok', 'Worksuite unavailable — showing Markdown preview.')
    }
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    docBusyId.value = null
  }
}

async function handleLogToCrm(b: Booking) {
  const match = matchCrmGuest(crmDir.value, b.guestEmail)
  if (!match) return
  crmBusyId.value = b.id
  try {
    await logMeetingToCrm(props.ctx, {
      accountName: match.accountName,
      subject: `Meeting: ${eventType.value?.spec?.title || props.name} with ${b.guestName}`,
      body: `Booking ID: ${b.id}\nStatus: ${b.status}\nTime: ${formatDateTime(b.startsAt, b.guestTimezone, use12h.value)} (${b.guestTimezone})\nNotes: ${b.notes || 'None'}`,
      occurredAt: b.startsAt,
    })
    toast('ok', `Logged meeting to CRM account ${match.accountDisplayName}.`)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    crmBusyId.value = null
  }
}

async function handleToggleActive() {
  if (!eventType.value) return
  try {
    const next = !(eventType.value.spec?.active ?? true)
    await props.api.toggleActive(props.name, { active: next })
    toast('ok', `Event type ${next ? 'resumed' : 'paused'}.`)
    await loadAll()
  } catch (err) {
    toast('error', errorMessage(err))
  }
}

async function handleDelete() {
  const ok = await confirmDialog({
    title: `Delete ${eventType.value?.spec?.title || props.name}?`,
    message: 'This deletes the EventType and cleans up all associated booking rows via finalizer.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteEventType(props.name, eventType.value?.metadata.uid)
    toast('ok', `Deleted ${props.name}.`)
    props.go(routePath({ page: 'events' }))
  } catch (err) {
    toast('error', errorMessage(err))
  }
}

function openReschedule(b: Booking) {
  rescheduleTarget.value = b
  rescheduleStart.value = b.startsAt.slice(0, 16)
  rescheduleError.value = ''
}

async function submitReschedule() {
  if (!rescheduleTarget.value || !rescheduleStart.value) return
  rescheduleBusy.value = true
  rescheduleError.value = ''
  try {
    const iso = new Date(`${rescheduleStart.value}:00Z`).toISOString().replace(/\.\d{3}Z$/, 'Z')
    await props.api.rescheduleBooking(props.name, {
      bookingId: rescheduleTarget.value.id,
      startsAt: iso,
      guestTimezone: rescheduleTarget.value.guestTimezone,
    })
    toast('ok', 'Booking rescheduled.')
    rescheduleTarget.value = null
    await loadAll()
  } catch (err) {
    rescheduleError.value = errorMessage(err)
  } finally {
    rescheduleBusy.value = false
  }
}

function openCancel(b: Booking) {
  cancelTarget.value = b
  cancelReason.value = ''
}

async function submitCancel() {
  if (!cancelTarget.value) return
  cancelBusy.value = true
  try {
    await props.api.cancel(props.name, {
      bookingId: cancelTarget.value.id,
      reason: cancelReason.value.trim() || undefined,
    })
    toast('ok', 'Booking cancelled and slot freed.')
    cancelTarget.value = null
    await loadAll()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    cancelBusy.value = false
  }
}

function statusPillClass(status: string): string {
  if (status === 'cancelled') return 'sc-pill sc-pill--danger'
  if (status === 'rescheduled') return 'sc-pill sc-pill--warning'
  return 'sc-pill sc-pill--success'
}

function guestCrm(email: string) {
  return matchCrmGuest(crmDir.value, email)
}

function isActionable(b: Booking): boolean {
  return b.status !== 'cancelled' && new Date(b.endsAt).getTime() >= Date.now()
}

function handleDownloadIcs(b: Booking) {
  const ics = buildBookingIcs(b, { eventType: eventType.value })
  downloadTextFile(`${b.eventTypeName}-${b.id}.ics`, ics, 'text/calendar;charset=utf-8')
  toast('ok', 'Downloaded .ics calendar invite.')
}

watch(guestTimezone, () => {
  if (eventType.value) void loadSlotsForWindow()
})

onMounted(() => {
  const hint = consumeFollowUpHint(props.name)
  if (hint) {
    guestName.value = hint.guestName
    guestEmail.value = hint.guestEmail
    if (hint.guestTimezone) guestTimezone.value = hint.guestTimezone
    if (hint.notes) guestNotes.value = hint.notes
    followUpGuestLabel.value = hint.guestName
  }
  void loadAll()
})
</script>

<template>
  <div class="sc-header">
    <div class="sc-header-text">
      <div style="margin-bottom: 4px;">
        <a
          class="k-btn k-btn--text sc-btn-icon"
          style="padding-left: 0;"
          :href="href(routePath({ page: 'events' }))"
          @click="go(routePath({ page: 'events' }), $event)"
        >
          <ArrowLeft :size="13" />
          All event types
        </a>
      </div>
      <h1 class="sc-title">{{ eventType?.spec?.title || name }}</h1>
    </div>
    <div class="sc-actions">
      <button class="k-btn k-btn--ghost sc-btn-icon" type="button" :disabled="loading" @click="loadAll">
        <RefreshCw :size="14" />
        Refresh
      </button>
      <button v-if="eventType" class="k-btn k-btn--ghost sc-btn-icon" type="button" @click="handleToggleActive">
        <Pause v-if="eventType.spec?.active !== false" :size="14" />
        <Play v-else :size="14" />
        {{ eventType.spec?.active !== false ? 'Pause' : 'Resume' }}
      </button>
      <button v-if="eventType" class="k-btn k-btn--danger sc-btn-icon" type="button" @click="handleDelete">
        <Trash2 :size="14" />
        Delete
      </button>
    </div>
  </div>

  <div v-if="loadError" class="sc-notice sc-notice--danger">
    <AlertCircle :size="14" />
    <span>{{ loadError }}</span>
  </div>

  <!-- Cal.com 3-Column Booking Studio -->
  <section class="sc-booking-studio">
    <!-- Column 1: Host & Event Summary -->
    <div class="sc-studio-col">
      <div class="sc-host-row">
        <div class="sc-host-avatar">{{ hostInitials }}</div>
        <div style="min-width: 0;">
          <div class="sc-cell-primary">{{ eventType?.spec?.hostEmail || 'Host' }}</div>
          <div class="sc-cell-sub">Host &middot; {{ hostTimezone }}</div>
        </div>
      </div>

      <div>
        <div class="sc-card-title-row">
          <span class="sc-dot" :class="`sc-dot--${eventType?.spec?.colorToken || 'accent'}`" />
          <h2 style="margin: 0; font-size: 16px; font-weight: 600;">{{ eventType?.spec?.title || name }}</h2>
        </div>
        <p v-if="eventType?.spec?.description" class="sc-card-desc" style="margin-top: 8px; -webkit-line-clamp: 5;">
          {{ eventType.spec.description }}
        </p>
      </div>

      <div class="sc-studio-meta-list">
        <div class="sc-studio-meta-item">
          <Clock :size="14" />
          <span class="sc-tabular">{{ eventType?.spec?.durationMinutes ?? 30 }} minutes</span>
        </div>
        <div class="sc-studio-meta-item">
          <component :is="locIcon" :size="14" />
          <span>
            {{ locationLabel(eventType?.spec?.locationType) }}
            <template v-if="eventType?.spec?.locationValue"> &middot; {{ eventType.spec.locationValue }}</template>
          </span>
        </div>
        <div v-if="eventType?.spec?.bufferBeforeMinutes || eventType?.spec?.bufferAfterMinutes" class="sc-studio-meta-item">
          <ShieldCheck :size="14" />
          <span class="sc-tabular">
            Buffers: {{ eventType?.spec?.bufferBeforeMinutes ?? 0 }}m before / {{ eventType?.spec?.bufferAfterMinutes ?? 0 }}m after
          </span>
        </div>
        <div v-if="(eventType?.spec?.maxPerDay ?? 0) > 0" class="sc-studio-meta-item">
          <Calendar :size="14" />
          <span class="sc-tabular">Daily cap: {{ eventType?.spec?.maxPerDay }} bookings/day</span>
        </div>
        <div class="sc-studio-meta-item">
          <Globe :size="14" />
          <span>{{ hostTimezone }} (host calendar)</span>
        </div>
      </div>

      <div class="sc-copy-link-box">
        <span class="sc-card-slug" style="overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">
          /events/{{ eventType?.spec?.slug || name }}
        </span>
        <button class="k-btn k-btn--ghost sc-icon-btn" type="button" @click="copyLink">
          <Check v-if="copiedLink" :size="12" />
          <Copy v-else :size="12" />
          {{ copiedLink ? 'Copied' : 'Copy' }}
        </button>
      </div>
    </div>

    <!-- Column 2: Interactive Month Calendar Grid -->
    <div class="sc-studio-col">
      <div class="sc-cal-header">
        <span class="sc-cal-month">{{ monthLabel }}</span>
        <div class="sc-actions">
          <button class="k-btn k-btn--ghost sc-icon-btn" type="button" aria-label="Previous month" @click="shiftMonth(-1)">
            <ChevronLeft :size="14" />
          </button>
          <button class="k-btn k-btn--ghost sc-icon-btn" type="button" aria-label="Next month" @click="shiftMonth(1)">
            <ChevronRight :size="14" />
          </button>
        </div>
      </div>

      <div class="sc-cal-weekdays">
        <span>Sun</span><span>Mon</span><span>Tue</span><span>Wed</span><span>Thu</span><span>Fri</span><span>Sat</span>
      </div>

      <div class="sc-cal-grid">
        <button
          v-for="cell in calendarCells"
          :key="cell.dateStr"
          type="button"
          class="sc-cal-day"
          :class="{
            'sc-cal-day--outside': !cell.inMonth,
            'sc-cal-day--available': !cell.isPast && cell.availableCount > 0,
            'sc-cal-day--today': cell.isToday,
            'sc-cal-day--selected': cell.dateStr === selectedDate && cell.inMonth,
          }"
          :disabled="cell.isPast || cell.availableCount === 0"
          :title="cell.availableCount > 0 ? `${pluralize(cell.availableCount, 'slot')} available` : 'Unavailable'"
          @click="selectCalendarDay(cell)"
        >
          <span>{{ cell.day }}</span>
          <span v-if="!cell.isPast && cell.availableCount > 0" class="sc-cal-dot" />
        </button>
      </div>

      <div class="sc-cal-legend">
        <span style="display: inline-flex; align-items: center; gap: 5px;">
          <span class="sc-cal-dot" style="display: inline-block;" /> Open slots
        </span>
        <span class="sc-tabular">{{ pluralize(slots.length, 'slot') }} in window</span>
      </div>
    </div>

    <!-- Column 3: Timezone, 12h/24h Slots & Instant Booking Form / Confirmation -->
    <div class="sc-studio-col">
      <template v-if="confirmedBooking">
        <div class="sc-confirm-card">
          <div style="display: flex; align-items: center; gap: 8px; color: var(--color-success, #067246); font-weight: 600;">
            <CalendarCheck2 :size="18" />
            <span>Booking confirmed</span>
          </div>
          <div style="font-size: 13px; color: var(--color-text-primary, #14152a);">
            <strong>{{ confirmedBooking.guestName }}</strong> ({{ confirmedBooking.guestEmail }})
          </div>
          <div class="sc-pill sc-pill--accent" style="align-self: flex-start;">
            <Clock :size="12" />
            {{ formatDateTime(confirmedBooking.startsAt, confirmedBooking.guestTimezone, use12h) }} &middot; {{ confirmedBooking.guestTimezone }}
          </div>
          <div class="sc-tz-strip" aria-label="Confirmed time across timezones">
            <div v-for="tz in confirmedTzStrip" :key="tz.role" class="sc-tz-chip">
              <span class="sc-tz-role">
                <span>{{ tz.role }}</span>
                <span v-if="tz.subLabel">{{ tz.subLabel }}</span>
              </span>
              <span class="sc-tz-time">{{ tz.formatted }}</span>
              <span v-if="!tz.sameDay" class="sc-tz-day-shift">Next/Prev day</span>
            </div>
          </div>
          <div class="sc-cell-sub">ID: <code>{{ confirmedBooking.id }}</code></div>
          <div class="sc-actions" style="flex-wrap: wrap;">
            <button
              class="k-btn k-btn--primary sc-icon-btn"
              type="button"
              :disabled="docBusyId === confirmedBooking.id"
              @click="handleCreateMeetingDoc(confirmedBooking)"
            >
              <FileText :size="12" />
              {{ docBusyId === confirmedBooking.id ? 'Creating...' : 'Create Meeting Notes' }}
            </button>
            <button
              class="k-btn k-btn--ghost sc-icon-btn"
              type="button"
              @click="handleDownloadIcs(confirmedBooking)"
            >
              <Download :size="12" />
              .ics Invite
            </button>
            <button class="k-btn k-btn--ghost sc-icon-btn" type="button" @click="confirmedBooking = null">
              Book another slot
            </button>
          </div>
        </div>
      </template>

      <template v-else-if="selectedSlot">
        <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px;">
          <strong style="font-size: 13.5px;">Confirm details</strong>
          <button class="k-btn k-btn--text sc-icon-btn" type="button" @click="selectedSlot = null; bookingError = ''">
            Change time
          </button>
        </div>

        <div class="sc-pill sc-pill--accent" style="align-self: flex-start;">
          <Clock :size="12" />
          {{ formatDateHeading(selectedSlot.date) }} &middot; {{ formatSlotTime(selectedSlot.startsAt, guestTimezone, use12h) }}
        </div>

        <div class="sc-tz-strip" aria-label="Selected slot across timezones">
          <div v-for="tz in selectedSlotTzStrip" :key="tz.role" class="sc-tz-chip">
            <span class="sc-tz-role">
              <span>{{ tz.role }}</span>
              <span v-if="tz.subLabel">{{ tz.subLabel }}</span>
            </span>
            <span class="sc-tz-time">{{ tz.formatted }}</span>
            <span v-if="!tz.sameDay" class="sc-tz-day-shift">Next/Prev day</span>
          </div>
        </div>

        <div v-if="followUpGuestLabel" class="sc-followup-chip">
          Follow-up pre-filled for <strong>{{ followUpGuestLabel }}</strong>
        </div>

        <div v-if="bookingError" class="sc-notice sc-notice--danger">
          <AlertCircle :size="14" />
          <span>{{ bookingError }}</span>
        </div>

        <div class="sc-field">
          <label class="sc-field-label">Guest name</label>
          <input v-model="guestName" class="k-input" type="text" placeholder="Jordan Rivera" />
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Guest email</label>
          <input v-model="guestEmail" class="k-input" type="email" placeholder="jordan@company.com" />
          <span v-if="liveCrmMatch" class="sc-crm-badge">
            <Building2 :size="10" />
            Matched: {{ liveCrmMatch.accountDisplayName }}
            <template v-if="formatArrCompact(liveCrmMatch.arrCents)"> &middot; {{ formatArrCompact(liveCrmMatch.arrCents) }}</template>
          </span>
        </div>
        <div v-if="intakePrompt" class="sc-notice" style="font-size: 11.5px; padding: 7px 10px;">
          <span><strong>Host prompt:</strong> {{ intakePrompt }}</span>
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Agenda / notes</label>
          <textarea v-model="guestNotes" class="k-input" rows="2" :placeholder="intakePrompt || 'Topics to cover'"></textarea>
        </div>
        <label v-if="liveCrmMatch" class="sc-checkbox-row">
          <input v-model="logToCrmChecked" type="checkbox" />
          Log meeting to CRM account ({{ liveCrmMatch.accountDisplayName }})
        </label>
        <button class="k-btn k-btn--primary" type="button" :disabled="bookingBusy" @click="submitBooking">
          <CheckCircle2 :size="14" style="margin-right: 5px; vertical-align: -2px;" />
          {{ bookingBusy ? 'Confirming...' : 'Confirm booking' }}
        </button>
      </template>

      <template v-else>
        <div style="display: flex; align-items: center; justify-content: space-between; gap: 8px;">
          <strong style="font-size: 13.5px;">{{ formatDateHeading(selectedDate) }}</strong>
          <div class="sc-segmented" role="group" aria-label="Time format">
            <button
              type="button"
              class="sc-seg-btn"
              :class="{ 'sc-seg-btn--active': use12h }"
              @click="use12h = true"
            >
              12h
            </button>
            <button
              type="button"
              class="sc-seg-btn"
              :class="{ 'sc-seg-btn--active': !use12h }"
              @click="use12h = false"
            >
              24h
            </button>
          </div>
        </div>

        <FormSelect v-model="guestTimezone" :options="timezoneOptions" />

        <div v-if="eventType?.spec?.active === false" class="sc-notice">
          <Pause :size="14" />
          <span>Paused — resume this event type to accept bookings.</span>
        </div>
        <div v-else-if="slotsLoading" class="sc-empty" style="padding: 20px 8px;">Checking availability...</div>
        <div v-else-if="!selectedDateSlots.length" class="sc-empty" style="padding: 20px 8px;">
          <Globe :size="20" />
          <p style="margin: 0; font-size: 12px;">No open slots on this date. Pick a highlighted day in the calendar.</p>
        </div>
        <div v-else class="sc-slot-list">
          <button
            v-for="slot in selectedDateSlots"
            :key="slot.startsAt"
            type="button"
            class="sc-slot-btn"
            @click="selectedSlot = slot; bookingError = ''"
          >
            {{ formatSlotTime(slot.startsAt, guestTimezone, use12h) }}
          </button>
        </div>
      </template>
    </div>
  </section>

  <!-- Event Bookings Ledger -->
  <section class="sc-section">
    <div class="sc-section-head">
      <h2 class="sc-section-title">
        <Calendar :size="15" />
        Bookings for this event type ({{ pluralize(bookings.length, 'booking') }})
      </h2>
    </div>
    <div v-if="!bookings.length" class="sc-empty">No bookings recorded yet.</div>
    <div v-else class="sc-table-wrap">
      <table class="k-table">
        <colgroup>
          <col style="width: 23%;" />
          <col style="width: 17%;" />
          <col style="width: 11%;" />
          <col style="width: 13%;" />
          <col style="width: 36%;" />
        </colgroup>
        <thead>
          <tr>
            <th>Guest</th>
            <th>Start time</th>
            <th>Status</th>
            <th>Notes</th>
            <th class="sc-num">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="b in bookings" :key="b.id">
            <td>
              <div class="sc-cell-primary">{{ b.guestName }}</div>
              <div class="sc-cell-sub">{{ b.guestEmail }}</div>
              <span v-if="guestCrm(b.guestEmail)" class="sc-crm-badge">
                <Building2 :size="10" />
                {{ guestCrm(b.guestEmail)?.accountDisplayName }}
                <template v-if="formatArrCompact(guestCrm(b.guestEmail)?.arrCents)">
                  &middot; {{ formatArrCompact(guestCrm(b.guestEmail)?.arrCents) }}
                </template>
              </span>
            </td>
            <td>
              <div class="sc-cell-primary sc-tabular">{{ formatDateTime(b.startsAt, b.guestTimezone, use12h) }}</div>
              <div class="sc-cell-sub">{{ b.guestTimezone }}</div>
            </td>
            <td>
              <span :class="statusPillClass(b.status)">{{ b.status }}</span>
            </td>
            <td>
              <div class="sc-cell-sub">{{ b.cancelReason || b.notes || '—' }}</div>
            </td>
            <td class="sc-num">
              <div class="sc-row-actions">
                <button
                  class="k-btn k-btn--ghost sc-icon-btn"
                  type="button"
                  title="Download .ics calendar invite"
                  aria-label="Download calendar invite"
                  @click="handleDownloadIcs(b)"
                >
                  <Download :size="12" />
                  .ics
                </button>
                <button
                  class="k-btn k-btn--ghost sc-icon-btn"
                  type="button"
                  :disabled="docBusyId === b.id"
                  title="Create Meeting Notes in Worksuite"
                  @click="handleCreateMeetingDoc(b)"
                >
                  <FileText :size="12" />
                  Docs
                </button>
                <button
                  v-if="guestCrm(b.guestEmail)"
                  class="k-btn k-btn--ghost sc-icon-btn"
                  type="button"
                  :disabled="crmBusyId === b.id"
                  title="Log meeting to CRM account"
                  @click="handleLogToCrm(b)"
                >
                  <Building2 :size="12" />
                  CRM
                </button>
                <template v-if="isActionable(b)">
                  <button class="k-btn k-btn--ghost sc-icon-btn" type="button" @click="openReschedule(b)">Move</button>
                  <button class="k-btn k-btn--danger sc-icon-btn" type="button" @click="openCancel(b)">Cancel</button>
                </template>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <!-- Meeting Doc Modal -->
  <MeetingDocModal :result="docModalResult" :ctx="ctx" @close="docModalResult = null" />

  <ModalDialog :open="!!rescheduleTarget" title="Reschedule booking" size="sm" @close="rescheduleTarget = null">
    <div class="sc-app" style="padding-bottom: 0; gap: 12px;">
      <div v-if="rescheduleError" class="sc-notice sc-notice--danger">
        <AlertCircle :size="14" />
        <span>{{ rescheduleError }}</span>
      </div>
      <div class="sc-field">
        <label class="sc-field-label">New start time (UTC)</label>
        <input v-model="rescheduleStart" class="k-input" type="datetime-local" />
      </div>
      <div class="sc-modal-footer">
        <button class="k-btn k-btn--ghost" type="button" @click="rescheduleTarget = null">Close</button>
        <button class="k-btn k-btn--primary" type="button" :disabled="rescheduleBusy" @click="submitReschedule">
          {{ rescheduleBusy ? 'Saving...' : 'Save new time' }}
        </button>
      </div>
    </div>
  </ModalDialog>

  <ModalDialog :open="!!cancelTarget" title="Cancel booking" size="sm" danger @close="cancelTarget = null">
    <div class="sc-app" style="padding-bottom: 0; gap: 12px;">
      <p style="margin: 0; font-size: 13px; color: var(--color-text-secondary, #565975);">
        Cancel {{ cancelTarget?.guestName }}'s booking and immediately free the slot?
      </p>
      <div class="sc-field">
        <label class="sc-field-label">Reason (optional)</label>
        <input v-model="cancelReason" class="k-input" type="text" placeholder="Schedule conflict" />
      </div>
      <div class="sc-modal-footer">
        <button class="k-btn k-btn--ghost" type="button" @click="cancelTarget = null">Keep</button>
        <button class="k-btn k-btn--danger-solid" type="button" :disabled="cancelBusy" @click="submitCancel">
          {{ cancelBusy ? 'Cancelling...' : 'Cancel booking' }}
        </button>
      </div>
    </div>
  </ModalDialog>
</template>
