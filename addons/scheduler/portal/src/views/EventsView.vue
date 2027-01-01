<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  Building2,
  Calendar,
  CalendarClock,
  CalendarPlus,
  Check,
  Clock,
  Code2,
  Copy,
  ExternalLink,
  MapPin,
  Phone,
  Plus,
  RefreshCw,
  Sparkles,
  Users,
  Video,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  GROUP,
  NAME_PATTERN,
  VERSION,
  formatDateTime,
  locationLabel,
  pluralize,
  type AvailabilitySchedule,
  type ColorToken,
  type EventType,
  type EventTypeSummary,
  type IntegrationsResponse,
  type LocationType,
  type OverviewResponse,
} from '../addon'
import { errorMessage, type SchedulerAPI } from '../api'
import type { SchedulerContext } from '../context'
import { buildBookingEmbedSnippets } from '../lib/exports'
import { formatArrCompact, matchCrmGuest, probeCrmDirectory, type CrmDirectory } from '../lib/railgridIntegrations'
import { INTAKE_PROMPT_ANNOTATION, buildInviteBlurb } from '../lib/schedulingInsights'
import { routePath } from '../routes'
import { seedDemoWorkspace } from '../seed'

const props = defineProps<{
  api: SchedulerAPI
  ctx: SchedulerContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const loading = ref(true)
const seeding = ref(false)
const loadError = ref('')
const overview = ref<OverviewResponse | null>(null)
const schedules = ref<AvailabilitySchedule[]>([])
const integrations = ref<IntegrationsResponse | null>(null)
const crmDir = ref<CrmDirectory | null>(null)
const toggling = ref<string | null>(null)
const copiedSlug = ref<string | null>(null)
const embedTarget = ref<EventTypeSummary | null>(null)
const embedTab = ref<'directLink' | 'htmlIframe' | 'markdownLink' | 'inviteBlurb'>('inviteBlurb')
const embedCopied = ref(false)
const embedNextSlot = ref('')
const embedNextSlotLoading = ref(false)
const embedBlurbCopied = ref(false)

const showCreate = ref(false)
const creating = ref(false)
const createError = ref('')
const formName = ref('')
const formTitle = ref('')
const formDescription = ref('')
const formIntakePrompt = ref('')
const formHostEmail = ref('')
const formScheduleRef = ref('')
const formDuration = ref('30')
const formBufferBefore = ref('0')
const formBufferAfter = ref('10')
const formMaxPerDay = ref('0')
const formLocationType = ref<LocationType>('video')
const formLocationValue = ref('')
const formColorToken = ref<ColorToken>('accent')

const scheduleOptions = computed(() =>
  schedules.value.map(s => ({
    value: s.metadata.name,
    label: `${s.spec?.displayName || s.metadata.name} (${s.spec?.timezone || 'UTC'})`,
  })),
)

const durationOptions = [
  { value: '15', label: '15 minutes' },
  { value: '30', label: '30 minutes' },
  { value: '45', label: '45 minutes' },
  { value: '60', label: '60 minutes' },
  { value: '90', label: '90 minutes' },
]

const locationOptions = [
  { value: 'video', label: 'Video call' },
  { value: 'phone', label: 'Phone call' },
  { value: 'in_person', label: 'In person' },
  { value: 'custom', label: 'Custom location' },
]

const colorOptions = [
  { value: 'accent', label: 'Violet (Accent)' },
  { value: 'info', label: 'Blue (Info)' },
  { value: 'success', label: 'Green (Success)' },
  { value: 'warning', label: 'Amber (Warning)' },
]

const maxEventBookings = computed(() => {
  const list = overview.value?.eventTypes ?? []
  return Math.max(1, ...list.map(e => e.totalBookings))
})

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const [ov, scheds, ints, crm] = await Promise.all([
      props.api.overview(),
      props.api.listSchedules(),
      props.api.integrations().catch(() => null),
      probeCrmDirectory(props.ctx).catch(() => null),
    ])
    overview.value = ov
    schedules.value = scheds
    integrations.value = ints
    crmDir.value = crm
    if (!formScheduleRef.value && scheds.length > 0) {
      formScheduleRef.value = scheds[0].metadata.name
      if (!formHostEmail.value && scheds[0].spec?.hostEmail) {
        formHostEmail.value = scheds[0].spec.hostEmail
      }
    }
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

async function handleSeed() {
  seeding.value = true
  try {
    const res = await seedDemoWorkspace(props.api)
    toast(
      'ok',
      `Seeded ${pluralize(res.schedules, 'schedule')}, ${pluralize(res.eventTypes, 'event type')}, and ${pluralize(res.bookings, 'booking')}.`,
    )
    await load()
  } catch (err) {
    toast('error', `Seed failed: ${errorMessage(err)}`)
  } finally {
    seeding.value = false
  }
}

async function handleToggle(et: EventTypeSummary) {
  toggling.value = et.name
  try {
    const res = await props.api.toggleActive(et.name, { active: !et.active })
    toast('ok', `${et.title} ${res.active ? 'activated' : 'paused'}.`)
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    toggling.value = null
  }
}

async function copyBookingLink(et: EventTypeSummary) {
  const path = routePath({ page: 'event-detail', name: et.name })
  const target = props.href(path) || `/${path}`
  try {
    await navigator.clipboard.writeText(target)
    copiedSlug.value = et.name
    toast('ok', `Copied booking link for ${et.title}.`)
    setTimeout(() => {
      if (copiedSlug.value === et.name) copiedSlug.value = null
    }, 1800)
  } catch {
    toast('ok', `Booking path: ${target}`)
  }
}

const embedScheduleTimezone = computed(() => {
  if (!embedTarget.value) return 'UTC'
  return schedules.value.find(s => s.metadata.name === embedTarget.value?.scheduleRef)?.spec?.timezone || 'UTC'
})

const embedSnippets = computed(() => {
  if (!embedTarget.value) return null
  const path = routePath({ page: 'event-detail', name: embedTarget.value.name })
  const rel = props.href(path) || `/${path}`
  const url = typeof window !== 'undefined' && rel.startsWith('/') ? `${window.location.origin}${rel}` : rel
  const base = buildBookingEmbedSnippets(embedTarget.value.title, url)
  const inviteBlurb = buildInviteBlurb({
    title: embedTarget.value.title,
    hostEmail: embedTarget.value.hostEmail,
    durationMinutes: embedTarget.value.durationMinutes,
    locationLabel: locationLabel(embedTarget.value.locationType),
    locationValue: embedTarget.value.locationValue,
    timezone: embedScheduleTimezone.value,
    nextSlotDisplay: embedNextSlot.value || undefined,
    url,
  })
  return { ...base, inviteBlurb }
})

async function openEmbedModal(et: EventTypeSummary) {
  embedTarget.value = et
  embedTab.value = 'inviteBlurb'
  embedCopied.value = false
  embedBlurbCopied.value = false
  embedNextSlot.value = ''
  embedNextSlotLoading.value = true
  try {
    const res = await props.api.slots({
      eventType: et.name,
      days: 7,
      timezone: schedules.value.find(s => s.metadata.name === et.scheduleRef)?.spec?.timezone || 'UTC',
    })
    if (embedTarget.value?.name === et.name && res.slots.length > 0) {
      embedNextSlot.value = res.slots[0].displayStart
    }
  } catch {
    // Graceful empty next-slot preview.
  } finally {
    if (embedTarget.value?.name === et.name) embedNextSlotLoading.value = false
  }
}

async function copyInviteBlurbQuick() {
  const val = embedSnippets.value?.inviteBlurb
  if (!val) return
  try {
    await navigator.clipboard.writeText(val)
    embedBlurbCopied.value = true
    toast('ok', 'Invite blurb copied to clipboard.')
    setTimeout(() => (embedBlurbCopied.value = false), 1800)
  } catch {
    toast('error', 'Clipboard unavailable; copy manually from the box.')
  }
}

async function copyActiveEmbed() {
  const val = embedSnippets.value?.[embedTab.value]
  if (!val) return
  try {
    await navigator.clipboard.writeText(val)
    embedCopied.value = true
    toast('ok', 'Snippet copied to clipboard.')
    setTimeout(() => (embedCopied.value = false), 1800)
  } catch {
    toast('error', 'Clipboard unavailable; copy manually from the snippet box.')
  }
}

function openCreate() {
  createError.value = ''
  formName.value = ''
  formTitle.value = ''
  formDescription.value = ''
  formIntakePrompt.value = ''
  formDuration.value = '30'
  formBufferBefore.value = '0'
  formBufferAfter.value = '10'
  formMaxPerDay.value = '0'
  formLocationType.value = 'video'
  formLocationValue.value = ''
  formColorToken.value = 'accent'
  if (schedules.value.length > 0) {
    formScheduleRef.value = schedules.value[0].metadata.name
    formHostEmail.value = schedules.value[0].spec?.hostEmail || ''
  }
  showCreate.value = true
}

function syncSlugFromTitle() {
  if (!formName.value) {
    formName.value = formTitle.value
      .toLowerCase()
      .replace(/[^a-z0-9]+/g, '-')
      .replace(/^-+|-+$/g, '')
      .slice(0, 64)
  }
}

async function submitCreate() {
  createError.value = ''
  const name = formName.value.trim()
  const title = formTitle.value.trim()
  const hostEmail = formHostEmail.value.trim()
  const scheduleRef = formScheduleRef.value.trim()

  if (!NAME_PATTERN.test(name)) {
    createError.value = 'Name must be lowercase letters, numbers, and hyphens.'
    return
  }
  if (!title) {
    createError.value = 'Title is required.'
    return
  }
  if (!hostEmail) {
    createError.value = 'Host email is required.'
    return
  }
  if (!scheduleRef) {
    createError.value = 'Select an availability schedule first.'
    return
  }

  creating.value = true
  try {
    const intake = formIntakePrompt.value.trim()
    const et: EventType = {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'EventType',
      metadata: {
        name,
        ...(intake ? { annotations: { [INTAKE_PROMPT_ANNOTATION]: intake } } : {}),
      },
      spec: {
        title,
        slug: name,
        description: formDescription.value.trim() || undefined,
        scheduleRef,
        hostEmail,
        durationMinutes: Number(formDuration.value) || 30,
        bufferBeforeMinutes: Math.max(0, Number(formBufferBefore.value) || 0),
        bufferAfterMinutes: Math.max(0, Number(formBufferAfter.value) || 0),
        maxPerDay: Math.max(0, Number(formMaxPerDay.value) || 0),
        locationType: formLocationType.value,
        locationValue: formLocationValue.value.trim() || undefined,
        active: true,
        colorToken: formColorToken.value,
      },
    }
    await props.api.createEventType(et)
    showCreate.value = false
    toast('ok', `Created event type ${title}.`)
    await load()
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    creating.value = false
  }
}

function statusPillClass(status: string): string {
  if (status === 'cancelled') return 'sc-pill sc-pill--danger'
  if (status === 'rescheduled') return 'sc-pill sc-pill--warning'
  return 'sc-pill sc-pill--success'
}

function locIcon(type: string) {
  if (type === 'phone') return Phone
  if (type === 'in_person') return MapPin
  return Video
}

function utilPercent(et: EventTypeSummary): number {
  if (et.totalBookings <= 0) return 0
  return Math.max(6, Math.round((et.totalBookings / maxEventBookings.value) * 100))
}

function guestCrm(email: string) {
  return matchCrmGuest(crmDir.value, email)
}

onMounted(load)
</script>

<template>
  <div class="sc-header">
    <div class="sc-header-text">
      <h1 class="sc-title">Event types</h1>
      <p class="sc-subtitle">Shareable booking pages with conflict-free slots, buffer protection, and live Railgrid context.</p>
    </div>
    <div class="sc-actions">
      <button class="k-btn k-btn--ghost sc-btn-icon" type="button" :disabled="loading" @click="load">
        <RefreshCw :size="14" />
        Refresh
      </button>
      <button class="k-btn k-btn--ghost sc-btn-icon" type="button" :disabled="seeding" @click="handleSeed">
        <Sparkles :size="14" />
        {{ seeding ? 'Seeding...' : 'Seed demo' }}
      </button>
      <button class="k-btn k-btn--primary sc-btn-icon" type="button" @click="openCreate">
        <Plus :size="14" />
        New event type
      </button>
    </div>
  </div>

  <div class="sc-integrations-bar">
    <span class="sc-integrations-label">Connected</span>
    <span class="sc-int-pill" :class="{ 'sc-int-pill--on': integrations?.worksuite?.available }">
      <span class="sc-int-dot" />
      Worksuite Docs
      <template v-if="integrations?.worksuite?.available">({{ integrations.worksuite.documentCount }})</template>
      <template v-else>(optional)</template>
    </span>
    <span class="sc-int-pill" :class="{ 'sc-int-pill--on': integrations?.agents?.available }">
      <span class="sc-int-dot" />
      Meeting Agents
      <template v-if="integrations?.agents?.available">({{ integrations.agents.agentCount }})</template>
      <template v-else>(optional)</template>
    </span>
    <span class="sc-int-pill" :class="{ 'sc-int-pill--on': crmDir?.available }">
      <span class="sc-int-dot" />
      CRM Context
      <template v-if="crmDir?.available">({{ crmDir.accounts.length }} accts)</template>
      <template v-else>(optional)</template>
    </span>
  </div>

  <div v-if="loadError" class="sc-notice sc-notice--danger">
    <AlertCircle :size="14" />
    <span>{{ loadError }}</span>
  </div>

  <div class="sc-kpi-grid">
    <div class="sc-kpi-card">
      <span class="sc-kpi-label">Active event types</span>
      <span class="sc-kpi-value">{{ overview?.activeEventTypes ?? 0 }}</span>
      <span class="sc-kpi-meta">{{ pluralize(overview?.totalEventTypes ?? 0, 'total template') }}</span>
    </div>
    <div class="sc-kpi-card">
      <span class="sc-kpi-label">Upcoming bookings</span>
      <span class="sc-kpi-value">{{ overview?.upcomingBookings ?? 0 }}</span>
      <span class="sc-kpi-meta">{{ pluralize(overview?.schedulesCount ?? schedules.length, 'schedule') }} active</span>
    </div>
    <div class="sc-kpi-card">
      <span class="sc-kpi-label">Weekly fill rate</span>
      <span class="sc-kpi-value">{{ (overview?.utilization?.fillRatePct ?? 0).toFixed(1) }}%</span>
      <span class="sc-kpi-meta">{{ overview?.utilization?.totalBookedMinutes ?? 0 }} min booked (next 7d)</span>
    </div>
    <div class="sc-kpi-card">
      <span class="sc-kpi-label">Cancellation rate</span>
      <span class="sc-kpi-value">{{ (overview?.cancellationRate ?? 0).toFixed(1) }}%</span>
      <span class="sc-kpi-meta">{{ pluralize(overview?.cancelledCount ?? 0, 'cancelled booking') }}</span>
    </div>
  </div>

  <section class="sc-section">
    <div class="sc-section-head">
      <h2 class="sc-section-title">
        <CalendarClock :size="15" />
        Bookable event types
      </h2>
      <a
        class="k-btn k-btn--ghost sc-btn-icon"
        :href="href(routePath({ page: 'schedules' }))"
        @click="go(routePath({ page: 'schedules' }), $event)"
      >
        <Calendar :size="13" />
        Schedule builder
      </a>
    </div>

    <div v-if="loading && !overview" class="sc-empty">Loading event types...</div>
    <div v-else-if="!overview?.eventTypes.length" class="sc-empty">
      <CalendarPlus :size="28" />
      <p style="margin: 0;">No event types configured yet. Seed a demo workspace or create your first event type.</p>
      <div class="sc-actions">
        <button class="k-btn k-btn--ghost sc-btn-icon" type="button" :disabled="seeding" @click="handleSeed">
          <Sparkles :size="14" />
          Seed demo workspace
        </button>
        <button class="k-btn k-btn--primary sc-btn-icon" type="button" @click="openCreate">
          <Plus :size="14" />
          New event type
        </button>
      </div>
    </div>
    <div v-else class="sc-event-grid">
      <article
        v-for="et in overview.eventTypes"
        :key="et.name"
        class="sc-event-card"
        :class="{ 'sc-event-card--paused': !et.active }"
      >
        <div class="sc-card-head">
          <div class="sc-card-title-wrap">
            <div class="sc-card-title-row">
              <span class="sc-dot" :class="`sc-dot--${et.colorToken || 'accent'}`" />
              <h3 class="sc-card-title">{{ et.title }}</h3>
            </div>
            <p class="sc-card-sub">
              {{ et.hostEmail }} &middot; <span class="sc-card-slug">/events/{{ et.slug }}</span>
            </p>
          </div>
          <button
            type="button"
            role="switch"
            :aria-checked="et.active"
            :aria-label="et.active ? `Pause ${et.title}` : `Activate ${et.title}`"
            class="sc-switch"
            :class="{ 'sc-switch--on': et.active }"
            :disabled="toggling === et.name"
            :title="et.active ? 'Accepting bookings (click to pause)' : 'Paused (click to activate)'"
            @click="handleToggle(et)"
          >
            <span class="sc-switch-knob" />
          </button>
        </div>

        <p v-if="et.description" class="sc-card-desc">{{ et.description }}</p>

        <div class="sc-pill-row">
          <span class="sc-pill sc-pill--accent">
            <Clock :size="11" />
            {{ et.durationMinutes }} min
          </span>
          <span v-if="et.bufferBeforeMinutes || et.bufferAfterMinutes" class="sc-pill">
            Buffer {{ et.bufferBeforeMinutes }}/{{ et.bufferAfterMinutes }}m
          </span>
          <span class="sc-pill">
            <component :is="locIcon(et.locationType)" :size="11" />
            {{ locationLabel(et.locationType) }}
          </span>
          <span v-if="et.maxPerDay > 0" class="sc-pill">Cap {{ et.maxPerDay }}/day</span>
          <span class="sc-pill" :class="et.active ? 'sc-pill--success' : 'sc-pill--warning'">
            {{ et.active ? 'Active' : 'Paused' }}
          </span>
        </div>

        <div class="sc-util-mini">
          <div class="sc-util-track" :title="`${et.totalBookings} total bookings`">
            <div
              class="sc-util-fill"
              :class="`sc-util-fill--${et.colorToken || 'accent'}`"
              :style="{ width: `${utilPercent(et)}%` }"
            />
          </div>
          <span class="sc-util-text">
            <Users :size="11" style="vertical-align: -1px; margin-right: 2px;" />
            {{ et.upcomingBookings }} upcoming &middot; {{ et.totalBookings }} total
          </span>
        </div>

        <div class="sc-card-foot">
          <div class="sc-actions">
            <button class="k-btn k-btn--ghost sc-icon-btn" type="button" @click="copyBookingLink(et)">
              <Check v-if="copiedSlug === et.name" :size="12" />
              <Copy v-else :size="12" />
              {{ copiedSlug === et.name ? 'Copied' : 'Copy link' }}
            </button>
            <button class="k-btn k-btn--ghost sc-icon-btn" type="button" title="Copy embed snippet" @click="openEmbedModal(et)">
              <Code2 :size="12" />
              Embed
            </button>
          </div>
          <a
            class="k-btn k-btn--primary sc-icon-btn"
            :href="href(routePath({ page: 'event-detail', name: et.name }))"
            @click="go(routePath({ page: 'event-detail', name: et.name }), $event)"
          >
            <ExternalLink :size="12" />
            Preview Booking Page
          </a>
        </div>
      </article>
    </div>
  </section>

  <section class="sc-section">
    <div class="sc-section-head">
      <h2 class="sc-section-title">
        <Calendar :size="15" />
        Upcoming bookings
      </h2>
      <a
        class="k-btn k-btn--ghost"
        :href="href(routePath({ page: 'bookings' }))"
        @click="go(routePath({ page: 'bookings' }), $event)"
      >
        Open bookings ledger
      </a>
    </div>
    <div v-if="!overview?.nextBookings?.length" class="sc-empty">No upcoming bookings scheduled.</div>
    <div v-else class="sc-table-wrap">
      <table class="k-table">
        <colgroup>
          <col style="width: 30%;" />
          <col style="width: 24%;" />
          <col style="width: 20%;" />
          <col style="width: 14%;" />
          <col style="width: 108px;" />
        </colgroup>
        <thead>
          <tr>
            <th>Guest</th>
            <th>Event type</th>
            <th>Start time</th>
            <th>Status</th>
            <th class="sc-num">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="b in overview.nextBookings" :key="b.id">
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
              <div class="sc-cell-primary">{{ b.eventTypeName }}</div>
              <div class="sc-cell-sub">{{ b.hostEmail }}</div>
            </td>
            <td>
              <div class="sc-cell-primary sc-tabular">{{ formatDateTime(b.startsAt, b.guestTimezone) }}</div>
              <div class="sc-cell-sub">{{ b.guestTimezone }}</div>
            </td>
            <td>
              <span :class="statusPillClass(b.status)">{{ b.status }}</span>
            </td>
            <td class="sc-num">
              <div class="sc-row-actions">
                <a
                  class="k-btn k-btn--ghost sc-icon-btn"
                  :href="href(routePath({ page: 'event-detail', name: b.eventTypeName }))"
                  @click="go(routePath({ page: 'event-detail', name: b.eventTypeName }), $event)"
                >
                  Open
                </a>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <ModalDialog
    :open="!!embedTarget"
    :title="`Share & embed — ${embedTarget?.title || ''}`"
    size="md"
    @close="embedTarget = null"
  >
    <div v-if="embedTarget && embedSnippets" class="sc-app" style="padding-bottom: 0; gap: 12px;">
      <div class="sc-tinted-panel" style="display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px;">
        <div>
          <div class="sc-kpi-label" style="font-size: 10px;">Duration &amp; Location</div>
          <div style="font-size: 12.5px; font-weight: 600; margin-top: 2px;" class="sc-tabular">
            {{ embedTarget.durationMinutes }} min &middot; {{ locationLabel(embedTarget.locationType) }}
          </div>
        </div>
        <div>
          <div class="sc-kpi-label" style="font-size: 10px;">Host &amp; Timezone</div>
          <div style="font-size: 12.5px; font-weight: 600; margin-top: 2px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">
            {{ embedScheduleTimezone }}
          </div>
        </div>
        <div style="grid-column: 1 / -1;">
          <div class="sc-kpi-label" style="font-size: 10px;">Next Open Slot</div>
          <div style="font-size: 12.5px; font-weight: 500; margin-top: 2px;" class="sc-tabular">
            <template v-if="embedNextSlotLoading">Checking availability...</template>
            <template v-else-if="embedNextSlot">{{ embedNextSlot }}</template>
            <template v-else>No open slot in the next 7 days</template>
          </div>
        </div>
      </div>

      <div class="sc-segmented" role="tablist" aria-label="Embed snippet type" style="align-self: flex-start; flex-wrap: wrap;">
        <button
          type="button"
          role="tab"
          :aria-selected="embedTab === 'inviteBlurb'"
          class="sc-seg-btn"
          :class="{ 'sc-seg-btn--active': embedTab === 'inviteBlurb' }"
          @click="embedTab = 'inviteBlurb'; embedCopied = false"
        >
          Invite Blurb
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="embedTab === 'htmlIframe'"
          class="sc-seg-btn"
          :class="{ 'sc-seg-btn--active': embedTab === 'htmlIframe' }"
          @click="embedTab = 'htmlIframe'; embedCopied = false"
        >
          HTML Embed
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="embedTab === 'markdownLink'"
          class="sc-seg-btn"
          :class="{ 'sc-seg-btn--active': embedTab === 'markdownLink' }"
          @click="embedTab = 'markdownLink'; embedCopied = false"
        >
          Markdown
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="embedTab === 'directLink'"
          class="sc-seg-btn"
          :class="{ 'sc-seg-btn--active': embedTab === 'directLink' }"
          @click="embedTab = 'directLink'; embedCopied = false"
        >
          Direct URL
        </button>
      </div>
      <div class="sc-doc-preview" style="max-height: 170px;">{{ embedSnippets[embedTab] }}</div>
      <div class="sc-modal-footer" style="justify-content: space-between; flex-wrap: wrap;">
        <button class="k-btn k-btn--ghost sc-icon-btn" type="button" @click="copyInviteBlurbQuick">
          <Check v-if="embedBlurbCopied" :size="12" />
          <Copy v-else :size="12" />
          {{ embedBlurbCopied ? 'Copied blurb' : 'Copy Invite Blurb' }}
        </button>
        <div class="sc-actions">
          <button class="k-btn k-btn--ghost" type="button" @click="embedTarget = null">Close</button>
          <button class="k-btn k-btn--primary sc-icon-btn" type="button" @click="copyActiveEmbed">
            <Check v-if="embedCopied" :size="12" />
            <Copy v-else :size="12" />
            {{ embedCopied ? 'Copied' : 'Copy snippet' }}
          </button>
        </div>
      </div>
    </div>
  </ModalDialog>

  <ModalDialog :open="showCreate" title="New event type" size="md" @close="showCreate = false">
    <div class="sc-app" style="padding-bottom: 0; gap: 12px;">
      <div v-if="createError" class="sc-notice sc-notice--danger">
        <AlertCircle :size="14" />
        <span>{{ createError }}</span>
      </div>
      <div class="sc-form-grid">
        <div class="sc-field">
          <label class="sc-field-label">Title</label>
          <input v-model="formTitle" class="k-input" type="text" placeholder="Product Discovery Call" @blur="syncSlugFromTitle" />
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Resource name / slug</label>
          <input v-model="formName" class="k-input" type="text" placeholder="product-discovery-30" />
        </div>
        <div class="sc-field sc-form-full">
          <label class="sc-field-label">Description</label>
          <input v-model="formDescription" class="k-input" type="text" placeholder="Short agenda shown to guests" />
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Availability schedule</label>
          <FormSelect v-model="formScheduleRef" :options="scheduleOptions" placeholder="Select schedule" />
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Host email</label>
          <input v-model="formHostEmail" class="k-input" type="email" placeholder="maya.chen@acme.io" />
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Duration</label>
          <FormSelect v-model="formDuration" :options="durationOptions" />
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Max per day (0 = unlimited)</label>
          <input v-model="formMaxPerDay" class="k-input" type="number" min="0" max="100" />
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Buffer before (min)</label>
          <input v-model="formBufferBefore" class="k-input" type="number" min="0" max="180" />
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Buffer after (min)</label>
          <input v-model="formBufferAfter" class="k-input" type="number" min="0" max="180" />
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Location type</label>
          <FormSelect v-model="formLocationType" :options="locationOptions" />
        </div>
        <div class="sc-field">
          <label class="sc-field-label">Accent token</label>
          <FormSelect v-model="formColorToken" :options="colorOptions" />
        </div>
        <div class="sc-field sc-form-full">
          <label class="sc-field-label">Location value</label>
          <input v-model="formLocationValue" class="k-input" type="text" placeholder="meet.acme.io/room or address" />
        </div>
        <div class="sc-field sc-form-full">
          <label class="sc-field-label">Intake / agenda prompt (optional)</label>
          <input v-model="formIntakePrompt" class="k-input" type="text" placeholder="Shown above guest notes on the booking page" />
        </div>
      </div>
      <div class="sc-modal-footer">
        <button class="k-btn k-btn--ghost" type="button" @click="showCreate = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="button" :disabled="creating" @click="submitCreate">
          {{ creating ? 'Creating...' : 'Create event type' }}
        </button>
      </div>
    </div>
  </ModalDialog>
</template>
