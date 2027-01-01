<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { AlertTriangle, CalendarDays, CheckCircle2, LayoutDashboard, RefreshCw } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  addDaysISO,
  formatDateRange,
  formatHours,
  formatShortDate,
  leaveTypeLabel,
  pluralize,
  type CalendarEntry,
  type CalendarResponse,
} from '../addon'
import { errorMessage, type TimeoffAPI } from '../api'
import type { TimeoffContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: TimeoffAPI
  ctx: TimeoffContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const data = ref<CalendarResponse | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const fromDate = ref('')
const windowWeeks = ref('4')
const selectedDepartment = ref('')

const weekOptions = [
  { value: '2', label: '2 weeks' },
  { value: '4', label: '4 weeks' },
  { value: '6', label: '6 weeks' },
  { value: '8', label: '8 weeks' },
]

async function load() {
  loading.value = true
  try {
    const query: { from?: string; to?: string; department?: string } = {}
    if (fromDate.value) {
      query.from = fromDate.value
      const days = Number.parseInt(windowWeeks.value, 10) * 7 - 1
      query.to = addDaysISO(fromDate.value, days)
    }
    if (selectedDepartment.value) {
      query.department = selectedDepartment.value
    }
    const out = await props.api.calendar(query)
    data.value = out
    if (!fromDate.value) {
      fromDate.value = out.from
    }
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }), load)

const overviewPath = routePath({ page: 'overview' })
const employeePath = (name: string) => routePath({ page: 'employee', name })

const departmentOptions = computed(() => [
  { value: '', label: 'All departments' },
  ...(data.value?.departments ?? []).map(d => ({ value: d, label: d })),
])

const holidaySet = computed(() => new Set(data.value?.holidays ?? []))
const conflicts = computed(() => data.value?.departmentConflicts ?? [])
const activeConflicts = computed(() => conflicts.value.filter(c => c.hasConflict))
const policies = computed(() => data.value?.policies ?? [])

interface DayColumn {
  iso: string
  dow: string
  dayNum: number
  weekend: boolean
  holiday: boolean
  today: boolean
}

const DOW_LABELS = ['S', 'M', 'T', 'W', 'T', 'F', 'S']

const days = computed<DayColumn[]>(() => {
  if (!data.value) return []
  const list: DayColumn[] = []
  let cur = data.value.from
  const end = data.value.to
  const todayISO = data.value.today
  while (cur <= end && list.length < 92) {
    const dt = new Date(`${cur}T00:00:00Z`)
    const wd = dt.getUTCDay()
    list.push({
      iso: cur,
      dow: DOW_LABELS[wd],
      dayNum: dt.getUTCDate(),
      weekend: wd === 0 || wd === 6,
      holiday: holidaySet.value.has(cur),
      today: cur === todayISO,
    })
    cur = addDaysISO(cur, 1)
  }
  return list
})

const groupedEntries = computed(() => {
  const byDept = new Map<string, CalendarEntry[]>()
  for (const e of data.value?.entries ?? []) {
    const arr = byDept.get(e.department) ?? []
    arr.push(e)
    byDept.set(e.department, arr)
  }
  return [...byDept.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([department, entries]) => ({
    department,
    entries,
    conflict: conflicts.value.find(c => c.department === department),
  }))
})

function barStyle(entry: CalendarEntry): Record<string, string> {
  const list = days.value
  if (list.length === 0) return {}
  const total = list.length
  const winStart = list[0].iso
  const winEnd = list[total - 1].iso
  const clampedStart = entry.startDate < winStart ? winStart : entry.startDate
  const clampedEnd = entry.endDate > winEnd ? winEnd : entry.endDate
  const startIdx = list.findIndex(d => d.iso === clampedStart)
  const endIdx = list.findIndex(d => d.iso === clampedEnd)
  if (startIdx < 0 || endIdx < 0) return { display: 'none' }
  const left = (startIdx / total) * 100
  const width = ((endIdx - startIdx + 1) / total) * 100
  return {
    left: `calc(${left}% + 2px)`,
    width: `calc(${width}% - 4px)`,
  }
}

function barClass(entry: CalendarEntry): string {
  if (entry.status === 'pending') return 'to-bar to-bar--pending'
  if (entry.leaveType === 'sick') return 'to-bar to-bar--sick'
  return 'to-bar to-bar--approved'
}

function openEntry(entry: CalendarEntry) {
  if (entry.objectName) {
    props.go(employeePath(entry.objectName))
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Team OOO Calendar"
    subtitle="Multi-week out-of-office schedule, department coverage conflicts, and leave policy catalog."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <div class="to-toolbar-actions">
        <a class="k-btn k-btn--ghost" :href="href(overviewPath)" @click="go(overviewPath, $event)">
          <LayoutDashboard :size="14" aria-hidden="true" />
          <span class="to-btn-label">Time off overview</span>
        </a>
        <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="load">
          <RefreshCw :size="14" aria-hidden="true" />
          <span class="to-btn-label">Refresh</span>
        </button>
      </div>
    </template>

    <div class="to-sections">
      <!-- Filter Controls -->
      <div class="to-filters">
        <div class="to-field to-field--inline">
          <label class="to-field-label" for="cal-from">From date</label>
          <input id="cal-from" v-model="fromDate" class="k-input" type="date" @change="load" />
        </div>
        <div class="to-field to-field--inline">
          <label class="to-field-label" for="cal-weeks">Window</label>
          <FormSelect id="cal-weeks" v-model="windowWeeks" :options="weekOptions" @update:model-value="load" />
        </div>
        <div class="to-field to-field--inline">
          <label class="to-field-label" for="cal-dept">Department</label>
          <FormSelect id="cal-dept" v-model="selectedDepartment" :options="departmentOptions" @update:model-value="load" />
        </div>
      </div>

      <!-- Conflict Alert Banner -->
      <InlineNotification
        v-if="loaded && activeConflicts.length > 0"
        tone="warning"
        :message="`Coverage conflict detected in ${pluralize(activeConflicts.length, 'department')}: ${activeConflicts.map(c => `${c.department} (peak ${c.maxConcurrent} OOO on ${formatShortDate(c.peakDate)})`).join(', ')}.`"
      />
      <InlineNotification
        v-else-if="loaded && !error && groupedEntries.length > 0"
        tone="info"
        message="No simultaneous department coverage conflicts detected in this date window."
      />

      <!-- Department Coverage Cards -->
      <div v-if="conflicts.length > 0" class="to-conflict-grid">
        <div
          v-for="c in conflicts"
          :key="c.department"
          class="to-conflict-card"
          :class="{ 'to-conflict-card--warn': c.hasConflict }"
        >
          <div class="to-section-head">
            <span class="to-cell-title">{{ c.department }}</span>
            <span class="to-pill" :class="c.hasConflict ? 'to-pill--warning' : 'to-pill--success'">
              <AlertTriangle v-if="c.hasConflict" :size="12" aria-hidden="true" />
              <CheckCircle2 v-else :size="12" aria-hidden="true" />
              {{ c.hasConflict ? `Peak ${c.maxConcurrent} OOO` : 'Clear' }}
            </span>
          </div>
          <span v-if="c.hasConflict" class="to-cell-sub">
            {{ pluralize(c.conflictDays.length, 'overlap day') }} · peak {{ formatShortDate(c.peakDate) }}
          </span>
          <span v-else class="to-cell-sub">Max {{ c.maxConcurrent }} simultaneous OOO in window</span>
        </div>
      </div>

      <!-- Horizontal Multi-Week Timeline -->
      <ResourceSectionCard
        title="Out-of-office timeline"
        :description="data ? `${formatDateRange(data.from, data.to)}` : 'Multi-week team view'"
      >
        <div class="to-legend" style="margin-bottom: 12px">
          <span class="to-legend-item"><span class="to-swatch to-swatch--approved"></span> Approved</span>
          <span class="to-legend-item"><span class="to-swatch to-swatch--pending"></span> Pending</span>
          <span class="to-legend-item"><span class="to-swatch to-swatch--holiday"></span> Policy holiday</span>
        </div>

        <div class="to-timeline-wrap">
          <div v-if="groupedEntries.length === 0" class="to-empty">
            No approved or pending time off overlaps this window.
          </div>
          <div v-else class="to-timeline">
            <div class="to-timeline-header">
              <div class="to-timeline-label">
                <span class="to-field-label">Team member</span>
              </div>
              <div class="to-timeline-days" :style="{ gridTemplateColumns: `repeat(${days.length}, minmax(0, 1fr))` }">
                <div
                  v-for="d in days"
                  :key="d.iso"
                  class="to-timeline-day-cell"
                  :class="{
                    'to-timeline-day-cell--weekend': d.weekend,
                    'to-timeline-day-cell--holiday': d.holiday,
                    'to-timeline-day-cell--today': d.today,
                  }"
                  :title="`${formatShortDate(d.iso)}${d.holiday ? ' (Holiday)' : ''}`"
                >
                  <div>{{ d.dow }}</div>
                  <div>{{ d.dayNum }}</div>
                </div>
              </div>
            </div>

            <template v-for="group in groupedEntries" :key="group.department">
              <div class="to-timeline-dept-row">
                <span>{{ group.department }}</span>
                <span
                  class="to-pill"
                  :class="group.conflict?.hasConflict ? 'to-pill--warning' : ''"
                >
                  <template v-if="group.conflict?.hasConflict">Overlap peak: {{ group.conflict.maxConcurrent }}</template>
                  <template v-else>{{ pluralize(group.entries.length, 'entry', 'entries') }}</template>
                </span>
              </div>

              <div v-for="entry in group.entries" :key="entry.id" class="to-timeline-row">
                <div class="to-timeline-label">
                  <a
                    v-if="entry.objectName"
                    class="to-row-link"
                    :href="href(employeePath(entry.objectName))"
                    @click="go(employeePath(entry.objectName), $event)"
                  >{{ entry.employeeName }}</a>
                  <span v-else class="to-cell-title">{{ entry.employeeName }}</span>
                  <span class="to-cell-sub">{{ leaveTypeLabel(entry.leaveType) }} · {{ formatHours(entry.hours) }}</span>
                </div>
                <div class="to-timeline-track" :style="{ gridTemplateColumns: `repeat(${days.length}, minmax(0, 1fr))` }">
                  <div
                    v-for="d in days"
                    :key="`${entry.id}:${d.iso}`"
                    class="to-timeline-bg-cell"
                    :class="{
                      'to-timeline-bg-cell--weekend': d.weekend,
                      'to-timeline-bg-cell--holiday': d.holiday,
                      'to-timeline-bg-cell--today': d.today,
                    }"
                  ></div>
                  <button
                    type="button"
                    :class="barClass(entry)"
                    :style="barStyle(entry)"
                    :title="`${entry.employeeName}: ${formatDateRange(entry.startDate, entry.endDate)} (${formatHours(entry.hours)}, ${entry.status})`"
                    @click="openEntry(entry)"
                  >
                    {{ leaveTypeLabel(entry.leaveType) }} · {{ formatHours(entry.hours) }}
                  </button>
                </div>
              </div>
            </template>
          </div>
        </div>
      </ResourceSectionCard>

      <!-- Policies Summary Cards -->
      <ResourceSectionCard
        title="Leave policies"
        :description="policies.length ? pluralize(policies.length, 'policy', 'policies') : 'No leave policies configured yet.'"
      >
        <div v-if="policies.length === 0" class="to-empty">
          No leave policies found in this workspace.
        </div>
        <div v-else class="to-policy-grid">
          <div v-for="p in policies" :key="p.name" class="to-policy-card">
            <div class="to-policy-head">
              <div style="min-width: 0">
                <h3 class="to-policy-title">{{ p.displayName }}</h3>
                <span class="to-cell-sub">{{ p.slug }}</span>
              </div>
              <StatusBadge :status="leaveTypeLabel(p.leaveType)" :tone="p.active ? 'success' : 'muted'" />
            </div>
            <div class="to-policy-meta">
              <div class="to-policy-meta-item">
                <span class="to-policy-meta-label">Annual accrual</span>
                <span class="to-policy-meta-value">{{ formatHours(p.annualAccrualHours) }}</span>
              </div>
              <div class="to-policy-meta-item">
                <span class="to-policy-meta-label">Carryover cap</span>
                <span class="to-policy-meta-value">{{ formatHours(p.carryoverCapHours) }}</span>
              </div>
              <div class="to-policy-meta-item">
                <span class="to-policy-meta-label">Max negative</span>
                <span class="to-policy-meta-value">{{ p.maxNegativeHours ? `-${p.maxNegativeHours}h` : '0h' }}</span>
              </div>
              <div class="to-policy-meta-item">
                <span class="to-policy-meta-label">Approval</span>
                <span class="to-policy-meta-value">{{ p.requiresApproval ? 'Required' : 'Auto' }}</span>
              </div>
              <div class="to-policy-meta-item">
                <span class="to-policy-meta-label">Employees</span>
                <span class="to-policy-meta-value">{{ p.employeeCount }}</span>
              </div>
              <div class="to-policy-meta-item">
                <span class="to-policy-meta-label">Approved YTD</span>
                <span class="to-policy-meta-value">{{ formatHours(p.approvedHoursYTD) }}</span>
              </div>
            </div>
            <div class="to-section-head">
              <span class="to-pill">
                <CalendarDays :size="11" aria-hidden="true" />
                {{ pluralize(p.holidays.length, 'holiday') }}
              </span>
              <span v-if="p.pendingCount > 0" class="to-pill to-pill--warning">
                {{ pluralize(p.pendingCount, 'pending', 'pending') }}
              </span>
            </div>
          </div>
        </div>
      </ResourceSectionCard>
    </div>
  </ResourcePage>
</template>
