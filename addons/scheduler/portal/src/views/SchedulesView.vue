<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  Calendar,
  CalendarOff,
  Clock,
  Globe,
  Plus,
  RefreshCw,
  Save,
  Trash2,
  Users,
  X,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import {
  DAY_LABELS,
  GROUP,
  NAME_PATTERN,
  TIMEZONE_OPTIONS,
  VERSION,
  formatDateTime,
  formatMinutes,
  parseTimeToMinutes,
  pluralize,
  type AvailabilitySchedule,
  type AvailabilityWindow,
  type Booking,
} from '../addon'
import { errorMessage, type SchedulerAPI } from '../api'
import { computeHostLoad } from '../lib/schedulingInsights'

const props = defineProps<{
  api: SchedulerAPI
  focusName?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

interface DraftRange {
  start: string
  end: string
}

const ORDERED_DAYS = [1, 2, 3, 4, 5, 6, 0] as const // Mon..Sun

const loading = ref(true)
const saving = ref(false)
const loadError = ref('')
const saveError = ref('')
const schedules = ref<AvailabilitySchedule[]>([])
const bookings = ref<Booking[]>([])
const activeName = ref('')

// Visual builder state for active schedule
const draftTimezone = ref('America/Los_Angeles')
const draftRanges = ref<Record<number, DraftRange[]>>({
  0: [],
  1: [{ start: '09:00', end: '17:00' }],
  2: [{ start: '09:00', end: '17:00' }],
  3: [{ start: '09:00', end: '17:00' }],
  4: [{ start: '09:00', end: '17:00' }],
  5: [{ start: '09:00', end: '17:00' }],
  6: [],
})
const draftBlockedDates = ref<string[]>([])
const newOverrideDate = ref('')
const dirty = ref(false)

// New schedule modal
const showCreate = ref(false)
const createError = ref('')
const createName = ref('')
const createDisplayName = ref('')
const createHostEmail = ref('')
const createTimezone = ref('America/Los_Angeles')

const timezoneOptions = [...TIMEZONE_OPTIONS]

const activeSchedule = computed(() => schedules.value.find(s => s.metadata.name === activeName.value) ?? null)
const hostLoadRows = computed(() => computeHostLoad(schedules.value, bookings.value))

const totalWeeklyMinutes = computed(() => {
  let total = 0
  for (const d of ORDERED_DAYS) {
    total += dayMinutes(d)
  }
  return total
})

const totalWeeklyHoursLabel = computed(() => {
  const h = totalWeeklyMinutes.value / 60
  return Number.isInteger(h) ? `${h}h` : `${h.toFixed(1)}h`
})

function dayMinutes(day: number): number {
  let sum = 0
  for (const r of draftRanges.value[day] ?? []) {
    const s = parseTimeToMinutes(r.start)
    const e = parseTimeToMinutes(r.end)
    if (e > s) sum += e - s
  }
  return sum
}

function hydrateBuilder(sched: AvailabilitySchedule) {
  draftTimezone.value = sched.spec?.timezone || 'UTC'
  const next: Record<number, DraftRange[]> = { 0: [], 1: [], 2: [], 3: [], 4: [], 5: [], 6: [] }
  for (const w of sched.spec?.windows ?? []) {
    const d = w.dayOfWeek
    if (d >= 0 && d <= 6) {
      next[d].push({ start: formatMinutes(w.startMinute), end: formatMinutes(w.endMinute) })
    }
  }
  for (const d of ORDERED_DAYS) {
    next[d].sort((a, b) => parseTimeToMinutes(a.start) - parseTimeToMinutes(b.start))
  }
  draftRanges.value = next
  draftBlockedDates.value = [...(sched.spec?.blockedDates ?? [])].sort()
  dirty.value = false
  saveError.value = ''
}

async function load() {
  loading.value = true
  loadError.value = ''
  try {
    const [list, bk] = await Promise.all([
      props.api.listSchedules(),
      props.api.bookings({ limit: 300 }).catch(() => ({ bookings: [] as Booking[] })),
    ])
    schedules.value = list
    bookings.value = bk.bookings
    if (list.length > 0) {
      const target =
        (props.focusName && list.find(s => s.metadata.name === props.focusName)?.metadata.name) ||
        (activeName.value && list.find(s => s.metadata.name === activeName.value)?.metadata.name) ||
        list[0].metadata.name
      activeName.value = target
      const found = list.find(s => s.metadata.name === target)
      if (found) hydrateBuilder(found)
    } else {
      activeName.value = ''
    }
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function selectSchedule(name: string) {
  activeName.value = name
  const found = schedules.value.find(s => s.metadata.name === name)
  if (found) hydrateBuilder(found)
}

function toggleDayEnabled(day: number) {
  const cur = draftRanges.value[day] ?? []
  if (cur.length > 0) {
    draftRanges.value[day] = []
  } else {
    draftRanges.value[day] = [{ start: '09:00', end: '17:00' }]
  }
  dirty.value = true
}

function addWindow(day: number) {
  const cur = draftRanges.value[day] ?? []
  const last = cur[cur.length - 1]
  if (last) {
    const endM = parseTimeToMinutes(last.end)
    const nextStart = Math.min(1380, endM + 60)
    const nextEnd = Math.min(1440, nextStart + 180)
    cur.push({ start: formatMinutes(nextStart), end: formatMinutes(nextEnd > nextStart ? nextEnd : 1440) })
  } else {
    cur.push({ start: '09:00', end: '17:00' })
  }
  draftRanges.value[day] = [...cur]
  dirty.value = true
}

function removeWindow(day: number, idx: number) {
  const cur = draftRanges.value[day] ?? []
  draftRanges.value[day] = cur.filter((_, i) => i !== idx)
  dirty.value = true
}

function copyMondayToWeekdays() {
  const mon = (draftRanges.value[1] ?? []).map(r => ({ ...r }))
  for (const d of [2, 3, 4, 5]) {
    draftRanges.value[d] = mon.map(r => ({ ...r }))
  }
  dirty.value = true
  toast('ok', 'Copied Monday hours to Tue–Fri.')
}

function addBlockedDate() {
  const val = newOverrideDate.value.trim()
  if (!val || !/^\d{4}-\d{2}-\d{2}$/.test(val)) return
  if (!draftBlockedDates.value.includes(val)) {
    draftBlockedDates.value = [...draftBlockedDates.value, val].sort()
    dirty.value = true
  }
  newOverrideDate.value = ''
}

function removeBlockedDate(d: string) {
  draftBlockedDates.value = draftBlockedDates.value.filter(x => x !== d)
  dirty.value = true
}

function segStyle(r: DraftRange) {
  const s = parseTimeToMinutes(r.start)
  const e = parseTimeToMinutes(r.end)
  if (e <= s) return { left: '0%', width: '0%' }
  return {
    left: `${(s / 1440) * 100}%`,
    width: `${((e - s) / 1440) * 100}%`,
  }
}

async function saveActive() {
  if (!activeSchedule.value) return
  saveError.value = ''
  const windows: AvailabilityWindow[] = []
  for (const day of ORDERED_DAYS) {
    for (const r of draftRanges.value[day] ?? []) {
      const startMinute = parseTimeToMinutes(r.start)
      const endMinute = parseTimeToMinutes(r.end)
      if (endMinute <= startMinute) {
        saveError.value = `${DAY_LABELS[day]}: end time (${r.end}) must be after start time (${r.start}).`
        return
      }
      windows.push({ dayOfWeek: day, startMinute, endMinute })
    }
  }
  saving.value = true
  try {
    const updated: AvailabilitySchedule = {
      ...activeSchedule.value,
      spec: {
        displayName: activeSchedule.value.spec?.displayName || activeSchedule.value.metadata.name,
        hostEmail: activeSchedule.value.spec?.hostEmail || '',
        timezone: draftTimezone.value,
        windows,
        blockedDates: draftBlockedDates.value,
      },
    }
    await props.api.updateSchedule(updated)
    toast('ok', `Saved availability for ${updated.spec?.displayName}.`)
    await load()
  } catch (err) {
    saveError.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}

function openCreate() {
  createError.value = ''
  createName.value = ''
  createDisplayName.value = ''
  createHostEmail.value = ''
  createTimezone.value = 'America/Los_Angeles'
  showCreate.value = true
}

async function submitCreate() {
  createError.value = ''
  const name = createName.value.trim()
  if (!NAME_PATTERN.test(name)) {
    createError.value = 'Resource name must be lowercase letters, numbers, and hyphens.'
    return
  }
  if (!createDisplayName.value.trim() || !createHostEmail.value.trim()) {
    createError.value = 'Display name and host email are required.'
    return
  }
  saving.value = true
  try {
    const created: AvailabilitySchedule = {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'AvailabilitySchedule',
      metadata: { name },
      spec: {
        displayName: createDisplayName.value.trim(),
        hostEmail: createHostEmail.value.trim(),
        timezone: createTimezone.value,
        windows: [1, 2, 3, 4, 5].map(dayOfWeek => ({ dayOfWeek, startMinute: 540, endMinute: 1020 })),
        blockedDates: [],
      },
    }
    await props.api.createSchedule(created)
    showCreate.value = false
    activeName.value = name
    toast('ok', `Created schedule ${created.spec?.displayName}.`)
    await load()
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}

async function deleteActive() {
  const sched = activeSchedule.value
  if (!sched) return
  const ok = await confirmDialog({
    title: `Delete ${sched.spec?.displayName || sched.metadata.name}?`,
    message: 'Event types referencing this schedule will report ScheduleNotFound until reassigned.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteSchedule(sched.metadata.name, sched.metadata.uid)
    toast('ok', `Deleted ${sched.metadata.name}.`)
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  }
}

watch(draftTimezone, () => {
  if (activeSchedule.value && draftTimezone.value !== (activeSchedule.value.spec?.timezone || 'UTC')) {
    dirty.value = true
  }
})

onMounted(load)
</script>

<template>
  <div class="sc-header">
    <div class="sc-header-text">
      <h1 class="sc-title">Availability schedules</h1>
      <p class="sc-subtitle">Configure recurring weekly windows, split shifts, 24-hour coverage, and holiday overrides.</p>
    </div>
    <div class="sc-actions">
      <button class="k-btn k-btn--ghost sc-btn-icon" type="button" :disabled="loading" @click="load">
        <RefreshCw :size="14" />
        Refresh
      </button>
      <button class="k-btn k-btn--primary sc-btn-icon" type="button" @click="openCreate">
        <Plus :size="14" />
        New schedule
      </button>
    </div>
  </div>

  <div v-if="loadError" class="sc-notice sc-notice--danger">
    <AlertCircle :size="14" />
    <span>{{ loadError }}</span>
  </div>

  <div v-if="loading && !schedules.length" class="sc-section">
    <div class="sc-empty">Loading schedules...</div>
  </div>
  <div v-else-if="!schedules.length" class="sc-section">
    <div class="sc-empty">
      <Clock :size="26" />
      <p style="margin: 0;">No availability schedules yet. Create one to start generating conflict-free slots.</p>
      <button class="k-btn k-btn--primary sc-btn-icon" type="button" @click="openCreate">
        <Plus :size="14" />
        New schedule
      </button>
    </div>
  </div>

  <template v-else-if="activeSchedule">
    <!-- Host Load & Coverage Summary -->
    <section v-if="hostLoadRows.length" class="sc-section" aria-label="Host load and coverage summary">
      <div class="sc-section-head">
        <h2 class="sc-section-title">
          <Users :size="15" />
          Host load &amp; coverage (next 7 days)
        </h2>
        <span class="sc-cell-sub">Click a schedule to inspect or rebalance hours</span>
      </div>
      <div class="sc-host-load-grid">
        <button
          v-for="row in hostLoadRows"
          :key="row.scheduleName"
          type="button"
          class="sc-host-load-card"
          :class="{ 'sc-host-load-card--active': row.scheduleName === activeName }"
          :aria-label="`Select schedule ${row.displayName}`"
          @click="selectSchedule(row.scheduleName)"
        >
          <div class="sc-host-load-head">
            <div style="min-width: 0;">
              <div class="sc-cell-primary">{{ row.displayName }}</div>
              <div class="sc-cell-sub">{{ row.hostEmail }} &middot; {{ row.timezone }}</div>
            </div>
            <span
              class="sc-pill sc-tabular"
              :class="row.level === 'heavy' ? 'sc-pill--warning' : row.level === 'balanced' ? 'sc-pill--accent' : 'sc-pill--success'"
            >
              {{ row.loadPct.toFixed(1) }}%
            </span>
          </div>
          <div class="sc-host-load-bar" aria-hidden="true">
            <div
              class="sc-host-load-fill"
              :class="`sc-host-load-fill--${row.level}`"
              :style="{ width: `${row.bookedMinutes > 0 ? Math.max(4, Math.round(row.loadPct)) : 0}%` }"
            />
          </div>
          <div style="display: flex; align-items: center; justify-content: space-between; gap: 6px; font-size: 11px; color: var(--color-text-muted, #60637b);" class="sc-tabular">
            <span>{{ pluralize(row.upcomingBookings, 'upcoming') }} &middot; {{ row.bookedMinutes }}m / {{ row.weeklyCapacityMinutes }}m</span>
            <span v-if="row.nextBookingAt">Next {{ formatDateTime(row.nextBookingAt, row.timezone) }}</span>
            <span v-else>Open</span>
          </div>
        </button>
      </div>
    </section>

    <div class="sc-sched-tabs">
      <button
        v-for="s in schedules"
        :key="s.metadata.name"
        type="button"
        class="sc-sched-tab"
        :class="{ 'sc-sched-tab--active': s.metadata.name === activeName }"
        @click="selectSchedule(s.metadata.name)"
      >
        <Calendar :size="13" />
        <span>{{ s.spec?.displayName || s.metadata.name }}</span>
        <span class="sc-pill sc-tabular">{{ s.status?.weeklyHours ?? 0 }}h</span>
      </button>
    </div>

    <div class="sc-builder-layout">
      <!-- Visual Weekly Hours Builder -->
      <section class="sc-section">
        <div class="sc-section-head">
          <div>
            <h2 class="sc-section-title">
              <Clock :size="15" />
              {{ activeSchedule.spec?.displayName || activeSchedule.metadata.name }}
            </h2>
            <div class="sc-cell-sub" style="margin-top: 2px;">
              {{ activeSchedule.spec?.hostEmail }} &middot; {{ totalWeeklyHoursLabel }}/week &middot; {{ pluralize(activeSchedule.status?.eventTypeCount ?? 0, 'event type') }}
            </div>
          </div>
          <div class="sc-actions">
            <button class="k-btn k-btn--ghost sc-icon-btn" type="button" @click="copyMondayToWeekdays">
              Copy Mon &rarr; Fri
            </button>
            <button class="k-btn k-btn--danger sc-icon-btn" type="button" @click="deleteActive">
              <Trash2 :size="12" />
              Delete
            </button>
            <button
              class="k-btn sc-icon-btn"
              :class="dirty ? 'k-btn--primary' : 'k-btn--ghost'"
              type="button"
              :disabled="saving || !dirty"
              @click="saveActive"
            >
              <Save :size="12" />
              {{ saving ? 'Saving...' : dirty ? 'Save changes' : 'Saved' }}
            </button>
          </div>
        </div>

        <div v-if="saveError" style="padding: 10px 16px 0;">
          <div class="sc-notice sc-notice--danger">
            <AlertCircle :size="14" />
            <span>{{ saveError }}</span>
          </div>
        </div>

        <div>
          <div v-for="day in ORDERED_DAYS" :key="day" class="sc-day-row">
            <div class="sc-day-switch-wrap">
              <button
                type="button"
                role="switch"
                :aria-checked="(draftRanges[day]?.length ?? 0) > 0"
                :aria-label="`Toggle ${DAY_LABELS[day]}`"
                class="sc-switch"
                :class="{ 'sc-switch--on': (draftRanges[day]?.length ?? 0) > 0 }"
                @click="toggleDayEnabled(day)"
              >
                <span class="sc-switch-knob" />
              </button>
              <span class="sc-day-name" :class="{ 'sc-day-name--off': !(draftRanges[day]?.length) }">
                {{ DAY_LABELS[day] }}
              </span>
            </div>

            <div class="sc-windows-col">
              <template v-if="draftRanges[day]?.length">
                <div v-for="(range, idx) in draftRanges[day]" :key="idx" class="sc-window-row">
                  <input
                    v-model="range.start"
                    type="time"
                    class="k-input sc-time-input"
                    @input="dirty = true"
                  />
                  <span class="sc-cell-sub">&ndash;</span>
                  <input
                    v-model="range.end"
                    type="time"
                    class="k-input sc-time-input"
                    @input="dirty = true"
                  />
                  <button
                    v-if="idx === draftRanges[day].length - 1"
                    type="button"
                    class="k-btn k-btn--ghost sc-icon-btn"
                    title="Add split window"
                    aria-label="Add split window"
                    @click="addWindow(day)"
                  >
                    <Plus :size="12" />
                    Add
                  </button>
                  <button
                    v-if="draftRanges[day].length > 1"
                    type="button"
                    class="k-btn k-btn--danger sc-icon-btn"
                    aria-label="Remove window"
                    @click="removeWindow(day, idx)"
                  >
                    <X :size="12" />
                  </button>
                </div>
                <div class="sc-coverage-bar" aria-hidden="true">
                  <div
                    v-for="(range, idx) in draftRanges[day]"
                    :key="`bar-${idx}`"
                    class="sc-coverage-seg"
                    :style="segStyle(range)"
                  />
                </div>
                <div v-if="day === 1" class="sc-coverage-ticks">
                  <span>00:00</span><span>06:00</span><span>12:00</span><span>18:00</span><span>24:00</span>
                </div>
              </template>
              <span v-else class="sc-cell-sub" style="padding-top: 6px;">Unavailable</span>
            </div>

            <div class="sc-day-hours">
              {{ dayMinutes(day) > 0 ? `${(dayMinutes(day) / 60).toFixed(dayMinutes(day) % 60 === 0 ? 0 : 1)}h` : '—' }}
            </div>
          </div>
        </div>
      </section>

      <!-- Side Column: Timezone & Date Overrides -->
      <div style="display: flex; flex-direction: column; gap: 14px;">
        <section class="sc-section">
          <div class="sc-section-head">
            <h2 class="sc-section-title">
              <Globe :size="15" />
              Schedule timezone
            </h2>
          </div>
          <div style="padding: 14px; display: flex; flex-direction: column; gap: 8px;">
            <FormSelect v-model="draftTimezone" :options="timezoneOptions" />
            <span class="sc-cell-sub">Recurring windows are evaluated in this IANA timezone.</span>
          </div>
        </section>

        <section class="sc-section">
          <div class="sc-section-head">
            <h2 class="sc-section-title">
              <CalendarOff :size="15" />
              Date overrides ({{ draftBlockedDates.length }})
            </h2>
          </div>
          <div style="padding: 14px; display: flex; flex-direction: column; gap: 12px;">
            <p style="margin: 0; font-size: 12px; color: var(--color-text-secondary, #565975);">
              Block holidays, offsites, or OOO days so no slots are offered.
            </p>
            <div style="display: flex; gap: 8px;">
              <input v-model="newOverrideDate" class="k-input" type="date" style="flex: 1;" />
              <button class="k-btn k-btn--ghost sc-icon-btn" type="button" @click="addBlockedDate">
                <Plus :size="12" />
                Add
              </button>
            </div>
            <div v-if="!draftBlockedDates.length" class="sc-cell-sub">No blocked dates configured.</div>
            <div v-else class="sc-pill-row">
              <span v-for="bd in draftBlockedDates" :key="bd" class="sc-pill sc-pill--warning" style="gap: 6px;">
                {{ bd }}
                <button
                  type="button"
                  style="border: none; background: transparent; padding: 0; cursor: pointer; color: inherit; display: inline-flex;"
                  :aria-label="`Remove blocked date ${bd}`"
                  @click="removeBlockedDate(bd)"
                >
                  <X :size="11" />
                </button>
              </span>
            </div>
          </div>
        </section>
      </div>
    </div>
  </template>

  <ModalDialog :open="showCreate" title="New availability schedule" size="sm" @close="showCreate = false">
    <div class="sc-app" style="padding-bottom: 0; gap: 12px;">
      <div v-if="createError" class="sc-notice sc-notice--danger">
        <AlertCircle :size="14" />
        <span>{{ createError }}</span>
      </div>
      <div class="sc-field">
        <label class="sc-field-label">Display name</label>
        <input v-model="createDisplayName" class="k-input" type="text" placeholder="Core Product Hours (PT)" />
      </div>
      <div class="sc-field">
        <label class="sc-field-label">Resource name</label>
        <input v-model="createName" class="k-input" type="text" placeholder="core-hours-pt" />
      </div>
      <div class="sc-field">
        <label class="sc-field-label">Host email</label>
        <input v-model="createHostEmail" class="k-input" type="email" placeholder="maya.chen@acme.io" />
      </div>
      <div class="sc-field">
        <label class="sc-field-label">IANA timezone</label>
        <FormSelect v-model="createTimezone" :options="timezoneOptions" />
      </div>
      <div class="sc-modal-footer">
        <button class="k-btn k-btn--ghost" type="button" @click="showCreate = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="button" :disabled="saving" @click="submitCreate">
          {{ saving ? 'Creating...' : 'Create schedule' }}
        </button>
      </div>
    </div>
  </ModalDialog>
</template>
