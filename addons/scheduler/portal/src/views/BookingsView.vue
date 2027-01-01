<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  BarChart3,
  Bot,
  Building2,
  Calendar,
  CalendarPlus,
  Download,
  FileText,
  PanelRightClose,
  RefreshCw,
  Search,
  Sparkles,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  formatDateTime,
  pluralize,
  type Booking,
  type MeetingDocResult,
  type OverviewResponse,
} from '../addon'
import { errorMessage, type SchedulerAPI } from '../api'
import type { SchedulerContext } from '../context'
import MeetingDocModal from '../components/MeetingDocModal.vue'
import { buildBookingIcs, buildBookingsCsv, downloadTextFile } from '../lib/exports'
import {
  formatArrCompact,
  formatCrmContextSummary,
  logMeetingToCrm,
  matchCrmGuest,
  probeCrmDirectory,
  type CrmDirectory,
} from '../lib/railgridIntegrations'
import { saveFollowUpHint } from '../lib/schedulingInsights'
import { routePath } from '../routes'

const props = defineProps<{
  api: SchedulerAPI
  ctx: SchedulerContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

type BookingTab = 'upcoming' | 'past' | 'cancelled'

const loading = ref(true)
const loadError = ref('')
const bookings = ref<Booking[]>([])
const overview = ref<OverviewResponse | null>(null)
const crmDir = ref<CrmDirectory | null>(null)
const activeTab = ref<BookingTab>('upcoming')
const eventTypeFilter = ref<string>('all')
const searchText = ref('')
const showAgentDrawer = ref(false)
const prepBooking = ref<Booking | null>(null)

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

// Agent thread setup using vendored agentkit
const workspaceAgents = useWorkspaceAgents(() => props.ctx)
const thread = useAgentThread(() => props.ctx, {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx.subPath,
})

const nowMs = computed(() => Date.now())

const upcomingList = computed(() =>
  bookings.value.filter(b => b.status !== 'cancelled' && new Date(b.endsAt).getTime() >= nowMs.value),
)
const pastList = computed(() =>
  bookings.value.filter(b => b.status !== 'cancelled' && new Date(b.endsAt).getTime() < nowMs.value),
)
const cancelledList = computed(() => bookings.value.filter(b => b.status === 'cancelled'))

const eventTypeFilterOptions = computed(() => {
  const names = new Set<string>()
  for (const et of overview.value?.eventTypes ?? []) names.add(et.name)
  for (const b of bookings.value) names.add(b.eventTypeName)
  return [
    { value: 'all', label: 'All event types' },
    ...Array.from(names)
      .sort()
      .map(name => {
        const title = overview.value?.eventTypes.find(e => e.name === name)?.title
        return { value: name, label: title || name }
      }),
  ]
})

const tabBookings = computed(() => {
  const base =
    activeTab.value === 'upcoming'
      ? upcomingList.value
      : activeTab.value === 'past'
        ? pastList.value
        : cancelledList.value
  const filteredByEvent =
    eventTypeFilter.value === 'all' ? base : base.filter(b => b.eventTypeName === eventTypeFilter.value)
  const q = searchText.value.trim().toLowerCase()
  if (!q) return filteredByEvent
  return filteredByEvent.filter(
    b =>
      b.guestName.toLowerCase().includes(q) ||
      b.guestEmail.toLowerCase().includes(q) ||
      b.eventTypeName.toLowerCase().includes(q) ||
      b.hostEmail.toLowerCase().includes(q) ||
      (matchCrmGuest(crmDir.value, b.guestEmail)?.accountDisplayName.toLowerCase().includes(q) ?? false),
  )
})

const dailyBars = computed(() => overview.value?.utilization?.daily ?? [])
const maxDailyCount = computed(() =>
  Math.max(1, ...dailyBars.value.map(d => d.count + d.cancelled)),
)

const prepPrompt = computed(() => {
  const b = prepBooking.value
  if (!b) return 'Summarize my upcoming meetings this week and highlight any prep actions.'
  const match = matchCrmGuest(crmDir.value, b.guestEmail)
  const crmNote = match ? ` CRM context: ${match.accountDisplayName} (${match.tier || 'account'}${match.arrCents ? `, ${formatArrCompact(match.arrCents)}` : ''}).` : ''
  return `Prepare a concise pre-meeting brief and suggested agenda for my "${b.eventTypeName}" meeting with ${b.guestName} (${b.guestEmail}) at ${formatDateTime(b.startsAt, b.guestTimezone)} ${b.guestTimezone}.${b.notes ? ` Guest notes: "${b.notes}".` : ''}${crmNote}`
})

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const [bk, ov, crm] = await Promise.all([
      props.api.bookings({ limit: 300 }),
      props.api.overview().catch(() => null),
      probeCrmDirectory(props.ctx).catch(() => null),
    ])
    bookings.value = bk.bookings
    overview.value = ov
    crmDir.value = crm
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function openPrepDrawer(b?: Booking) {
  prepBooking.value = b ?? null
  showAgentDrawer.value = true
}

async function handleCreateMeetingDoc(b: Booking) {
  docBusyId.value = b.id
  try {
    const match = matchCrmGuest(crmDir.value, b.guestEmail)
    const res = await props.api.createMeetingDoc(b.eventTypeName, {
      bookingId: b.id,
      crmContext: match ? formatCrmContextSummary(match) : undefined,
    })
    docModalResult.value = res
    toast('ok', res.available ? `Created Worksuite doc "${res.title}".` : 'Worksuite unbound — showing preview Markdown.')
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
      subject: `Meeting: ${b.eventTypeName} with ${b.guestName}`,
      body: `Booking ID: ${b.id}\nStatus: ${b.status}\nTime: ${formatDateTime(b.startsAt, b.guestTimezone)} (${b.guestTimezone})\nNotes: ${b.notes || 'None'}`,
      occurredAt: b.startsAt,
    })
    toast('ok', `Logged meeting to CRM account ${match.accountDisplayName}.`)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    crmBusyId.value = null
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
    await props.api.rescheduleBooking(rescheduleTarget.value.eventTypeName, {
      bookingId: rescheduleTarget.value.id,
      startsAt: iso,
      guestTimezone: rescheduleTarget.value.guestTimezone,
    })
    toast('ok', 'Booking rescheduled.')
    rescheduleTarget.value = null
    await load()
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
    await props.api.cancel(cancelTarget.value.eventTypeName, {
      bookingId: cancelTarget.value.id,
      reason: cancelReason.value.trim() || undefined,
    })
    toast('ok', 'Booking cancelled and slot freed.')
    cancelTarget.value = null
    await load()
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

function barHeight(count: number): number {
  if (count <= 0) return 0
  return Math.max(8, Math.round((count / maxDailyCount.value) * 100))
}

function isActionable(b: Booking): boolean {
  return b.status !== 'cancelled' && new Date(b.endsAt).getTime() >= nowMs.value
}

function handleDownloadIcs(b: Booking) {
  const ics = buildBookingIcs(b)
  downloadTextFile(`${b.eventTypeName}-${b.id}.ics`, ics, 'text/calendar;charset=utf-8')
  toast('ok', 'Downloaded .ics calendar invite.')
}

function handleExportCsv() {
  const rows = tabBookings.value.length > 0 ? tabBookings.value : bookings.value
  const csv = buildBookingsCsv(rows)
  downloadTextFile(`scheduler-bookings-${activeTab.value}.csv`, csv, 'text/csv;charset=utf-8')
  toast('ok', `Exported ${pluralize(rows.length, 'booking')} to CSV.`)
}

function handleBookFollowUp(b: Booking) {
  saveFollowUpHint({
    eventTypeName: b.eventTypeName,
    guestName: b.guestName,
    guestEmail: b.guestEmail,
    guestTimezone: b.guestTimezone,
    notes: `Follow-up to booking ${b.id} (${formatDateTime(b.startsAt, b.guestTimezone)} ${b.guestTimezone}).`,
  })
  props.go(routePath({ page: 'event-detail', name: b.eventTypeName }))
}

function setHostViewState(state: Record<string, unknown> | null): void {
  const host = props.ctx as unknown as { setViewState?: (s: Record<string, unknown> | null) => void }
  host.setViewState?.(state)
}

onMounted(() => {
  setHostViewState({ mode: 'bookings-prep', skillTags: ['scheduler', 'meetings'] })
  void load()
})

onBeforeUnmount(() => {
  setHostViewState(null)
})
</script>

<template>
  <div class="sc-header">
    <div class="sc-header-text">
      <h1 class="sc-title">Bookings &amp; utilization</h1>
      <p class="sc-subtitle">Manage upcoming meetings, CRM account context, Worksuite notes, and pre-meeting prep.</p>
    </div>
    <div class="sc-actions">
      <button
        class="k-btn k-btn--ghost sc-btn-icon"
        type="button"
        :disabled="!bookings.length"
        @click="handleExportCsv"
      >
        <Download :size="14" />
        Export CSV
      </button>
      <button class="k-btn k-btn--ghost sc-btn-icon" type="button" :disabled="loading" @click="load">
        <RefreshCw :size="14" />
        Refresh
      </button>
      <button
        class="k-btn sc-btn-icon"
        :class="showAgentDrawer ? 'k-btn--primary' : 'k-btn--ghost'"
        type="button"
        @click="showAgentDrawer = !showAgentDrawer"
      >
        <PanelRightClose v-if="showAgentDrawer" :size="14" />
        <Bot v-else :size="14" />
        Prep Agent
      </button>
    </div>
  </div>

  <div v-if="loadError" class="sc-notice sc-notice--danger">
    <AlertCircle :size="14" />
    <span>{{ loadError }}</span>
  </div>

  <!-- Weekly Utilization SVG Chart Card -->
  <section v-if="overview?.utilization" class="sc-section">
    <div class="sc-section-head">
      <h2 class="sc-section-title">
        <BarChart3 :size="15" />
        Weekly utilization (next 7 days)
      </h2>
      <div class="sc-pill-row">
        <span class="sc-pill sc-pill--accent sc-tabular">Fill rate {{ overview.utilization.fillRatePct.toFixed(1) }}%</span>
        <span class="sc-pill sc-tabular">{{ overview.utilization.totalBookedMinutes }} min booked</span>
        <span class="sc-pill sc-tabular" :class="overview.utilization.cancelRatePct > 20 ? 'sc-pill--warning' : ''">
          Cancel rate {{ overview.utilization.cancelRatePct.toFixed(1) }}%
        </span>
      </div>
    </div>

      <div class="sc-util-grid">
      <div>
        <svg class="sc-chart-svg" viewBox="0 0 600 156" preserveAspectRatio="xMinYMid meet" role="img" aria-label="Bookings per day over the next 7 days">
          <!-- baseline -->
          <line x1="8" y1="120" x2="592" y2="120" stroke="var(--color-border-subtle, #e7e6f1)" stroke-width="1" />
          <line x1="8" y1="68" x2="592" y2="68" stroke="var(--color-border-subtle, #e7e6f1)" stroke-width="1" stroke-dasharray="3 3" />
          <line x1="8" y1="18" x2="592" y2="18" stroke="var(--color-border-subtle, #e7e6f1)" stroke-width="1" stroke-dasharray="3 3" />

          <g v-for="(d, idx) in dailyBars" :key="d.date" :transform="`translate(${18 + idx * 82}, 0)`">
            <!-- confirmed bar -->
            <rect
              v-if="d.count > 0"
              x="14"
              :y="120 - barHeight(d.count)"
              width="36"
              :height="barHeight(d.count)"
              :rx="d.cancelled > 0 ? 1 : 3"
              fill="var(--color-accent, #6b48e8)"
            />
            <!-- cancelled stacked top -->
            <rect
              v-if="d.cancelled > 0"
              x="14"
              :y="120 - barHeight(d.count + d.cancelled)"
              width="36"
              :height="Math.max(4, barHeight(d.count + d.cancelled) - barHeight(d.count))"
              rx="3"
              fill="var(--color-danger, #b22a32)"
              opacity="0.82"
            />
            <!-- zero marker -->
            <rect
              v-if="d.count === 0 && d.cancelled === 0"
              x="14"
              y="117"
              width="36"
              height="3"
              rx="1.5"
              fill="var(--color-surface-overlay, #eaeaf2)"
            />
            <!-- count label -->
            <text
              v-if="d.count + d.cancelled > 0"
              x="32"
              :y="113 - barHeight(d.count + d.cancelled)"
              text-anchor="middle"
              font-size="11"
              font-weight="600"
              fill="var(--color-text-secondary, #565975)"
            >
              {{ d.count + d.cancelled }}
            </text>
            <!-- weekday label -->
            <text
              x="32"
              y="139"
              text-anchor="middle"
              font-size="11.5"
              fill="var(--color-text-muted, #60637b)"
            >
              {{ d.label }}
            </text>
          </g>
        </svg>
        <div style="display: flex; align-items: center; gap: 14px; font-size: 11px; color: var(--color-text-muted, #60637b); padding: 2px 8px 0;">
          <span style="display: inline-flex; align-items: center; gap: 5px;">
            <span class="sc-dot sc-dot--accent" style="width: 7px; height: 7px;" /> Confirmed / Rescheduled
          </span>
          <span style="display: inline-flex; align-items: center; gap: 5px;">
            <span class="sc-dot sc-dot--danger" style="width: 7px; height: 7px;" /> Cancelled
          </span>
        </div>
      </div>

      <div class="sc-top-et-list">
        <div class="sc-kpi-label">Top event types</div>
        <div v-if="!overview.utilization.topEventTypes?.length" class="sc-cell-sub">No booking volume yet.</div>
        <div v-for="et in overview.utilization.topEventTypes" :key="et.name" class="sc-top-et-row">
          <div class="sc-top-et-head">
            <span style="display: inline-flex; align-items: center; gap: 6px; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">
              <span class="sc-dot" :class="`sc-dot--${et.colorToken || 'accent'}`" />
              {{ et.title }}
            </span>
            <span class="sc-cell-sub sc-tabular">{{ et.bookedMinutes }}m ({{ et.sharePct.toFixed(0) }}%)</span>
          </div>
          <div class="sc-top-et-track">
            <div
              class="sc-util-fill"
              :class="`sc-util-fill--${et.colorToken || 'accent'}`"
              :style="{ width: `${Math.max(4, Math.round(et.sharePct))}%` }"
            />
          </div>
        </div>
      </div>
    </div>
  </section>

  <!-- Main Ledger + Slide-Over Prep Agent Drawer -->
  <div class="sc-bookings-layout">
    <section class="sc-section">
      <div class="sc-section-head">
        <div class="sc-segmented" role="tablist" aria-label="Booking timeframe">
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'upcoming'"
            class="sc-seg-btn"
            :class="{ 'sc-seg-btn--active': activeTab === 'upcoming' }"
            @click="activeTab = 'upcoming'"
          >
            Upcoming <span class="sc-tab-count">{{ upcomingList.length }}</span>
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'past'"
            class="sc-seg-btn"
            :class="{ 'sc-seg-btn--active': activeTab === 'past' }"
            @click="activeTab = 'past'"
          >
            Past <span class="sc-tab-count">{{ pastList.length }}</span>
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'cancelled'"
            class="sc-seg-btn"
            :class="{ 'sc-seg-btn--active': activeTab === 'cancelled' }"
            @click="activeTab = 'cancelled'"
          >
            Cancelled <span class="sc-tab-count">{{ cancelledList.length }}</span>
          </button>
        </div>

        <div class="sc-toolbar">
          <div style="width: 190px;">
            <FormSelect v-model="eventTypeFilter" :options="eventTypeFilterOptions" />
          </div>
          <div style="position: relative; width: 220px;">
            <Search :size="13" style="position: absolute; left: 9px; top: 50%; transform: translateY(-50%); color: var(--color-text-muted, #60637b);" />
            <input v-model="searchText" class="k-input" type="text" placeholder="Search guest, event, CRM..." aria-label="Search bookings" style="padding-left: 28px; width: 100%;" />
          </div>
        </div>
      </div>

      <div v-if="loading && !bookings.length" class="sc-empty">Loading bookings...</div>
      <div v-else-if="!tabBookings.length" class="sc-empty">
        <Calendar :size="22" />
        <span>No {{ activeTab }} bookings match the current filter.</span>
      </div>
      <div v-else class="sc-table-wrap">
        <table class="k-table" style="min-width: 820px;">
          <colgroup>
            <col style="width: 23%;" />
            <col style="width: 15%;" />
            <col style="width: 14%;" />
            <col style="width: 98px;" />
            <col style="width: 348px;" />
          </colgroup>
          <thead>
            <tr>
              <th>Guest &amp; CRM</th>
              <th>Event type</th>
              <th>Start time</th>
              <th>Status</th>
              <th class="sc-num">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="b in tabBookings" :key="b.id">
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
                <a
                  class="sc-cell-primary"
                  style="color: var(--color-accent, #6b48e8); text-decoration: none; display: block;"
                  :href="href(routePath({ page: 'event-detail', name: b.eventTypeName }))"
                  @click="go(routePath({ page: 'event-detail', name: b.eventTypeName }), $event)"
                >
                  {{ b.eventTypeName }}
                </a>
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
                  <button
                    class="k-btn k-btn--ghost sc-icon-btn"
                    type="button"
                    title="Download .ics calendar invite"
                    aria-label="Download calendar invite"
                    @click="handleDownloadIcs(b)"
                  >
                    <Download :size="12" />
                  </button>
                  <button
                    class="k-btn k-btn--ghost sc-icon-btn"
                    type="button"
                    title="Prepare brief with Agent"
                    @click="openPrepDrawer(b)"
                  >
                    <Sparkles :size="12" />
                    Prep
                  </button>
                  <button
                    class="k-btn k-btn--ghost sc-icon-btn"
                    type="button"
                    :disabled="docBusyId === b.id"
                    title="Create Meeting Notes in Worksuite"
                    @click="handleCreateMeetingDoc(b)"
                  >
                    <FileText :size="12" />
                    Doc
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
                  <button
                    v-else-if="b.status !== 'cancelled'"
                    class="k-btn k-btn--primary sc-icon-btn"
                    type="button"
                    title="Book a follow-up meeting with this guest"
                    @click="handleBookFollowUp(b)"
                  >
                    <CalendarPlus :size="12" />
                    Follow-up
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- Slide-Over Pre-Meeting Prep Agent Drawer -->
    <div v-if="showAgentDrawer" class="sc-drawer-backdrop" aria-hidden="true" @click="showAgentDrawer = false" />
    <aside v-if="showAgentDrawer" class="sc-agent-drawer" aria-label="Pre-Meeting Prep Agent">
      <div class="sc-section-head">
        <h2 class="sc-section-title">
          <Bot :size="15" />
          Pre-Meeting Prep
        </h2>
        <button class="k-btn k-btn--ghost sc-icon-btn" type="button" aria-label="Close drawer" @click="showAgentDrawer = false">
          <PanelRightClose :size="13" />
        </button>
      </div>
      <div style="padding: 8px 12px; border-bottom: 1px solid var(--color-border-subtle, #e7e6f1); display: flex; gap: 6px; flex-wrap: wrap;">
        <AgentPicker
          v-model="workspaceAgents.selectedName.value"
          :agents="workspaceAgents.agents.value"
          :loading="workspaceAgents.loading.value"
        />
        <AgentSessionPicker :thread="thread" />
      </div>
      <div class="sc-agent-drawer-body">
        <AgentThread
          :thread="thread"
          :framed="false"
          placeholder="Ask to prep agenda, notes, or reschedule..."
        >
          <template #empty="{ send, busy }">
            <div class="k-ai-thread__empty">
              <p class="k-ai-thread__empty-title" style="font-size: 14px;">Pre-meeting concierge</p>
              <div class="k-ai-chip-row k-ai-chip-row--centered">
                <button class="k-ai-chip" type="button" :disabled="busy" @click="send(prepPrompt)">
                  {{ prepBooking ? `Prep: ${prepBooking.guestName}` : 'Brief this week' }}
                </button>
                <button
                  class="k-ai-chip"
                  type="button"
                  :disabled="busy"
                  @click="send(`List open slots and propose 3 alternatives across ${pluralize(upcomingList.length, 'booking')}.`)"
                >
                  Check open slots
                </button>
              </div>
            </div>
          </template>
          <template #composer-before="{ send, busy }">
            <div v-if="prepBooking && thread.messages.value.length" class="k-ai-chip-row">
              <button class="k-ai-chip" type="button" :disabled="busy" @click="send(prepPrompt)">
                Brief {{ prepBooking.guestName }}
              </button>
            </div>
          </template>
        </AgentThread>
      </div>
    </aside>
  </div>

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
        Cancel {{ cancelTarget?.guestName }}'s booking and release the slot?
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
