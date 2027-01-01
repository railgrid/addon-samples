<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  BarChart3,
  BookOpen,
  CheckCircle2,
  Clock,
  Download,
  History,
  Search,
  TrendingUp,
  Workflow,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  executionStateLabel,
  formatBpsPercent,
  formatDuration,
  formatShortDate,
  pluralize,
  type HistoryResponse,
  type IntegrationsResponse,
  type Runbook,
} from '../addon'
import { errorMessage, triggerCSVDownload, type RunbooksAPI } from '../api'
import AutomateStepModal from '../components/AutomateStepModal.vue'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import type { RunbooksContext } from '../context'
import { probeStatuspageDirectory, type StatuspageDirectory } from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: RunbooksAPI
  ctx: RunbooksContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const data = ref<HistoryResponse | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const statuspage = ref<StatuspageDirectory | null>(null)
const runbooksByName = ref<Record<string, Runbook>>({})
const exporting = ref(false)

const search = ref('')
const stateFilter = ref('all')
const envFilter = ref('all')

const automateOpen = ref(false)
const automateRunbook = ref<Runbook | null>(null)
const automateStepId = ref<string | undefined>(undefined)

const stateOptions: FormSelectOption[] = [
  { value: 'all', label: 'All states' },
  { value: 'running', label: 'Running' },
  { value: 'completed', label: 'Completed' },
  { value: 'failed', label: 'Failed' },
  { value: 'aborted', label: 'Aborted' },
]

const envOptions: FormSelectOption[] = [
  { value: 'all', label: 'All environments' },
  { value: 'prod', label: 'Production' },
  { value: 'staging', label: 'Staging' },
  { value: 'dev', label: 'Development' },
]

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const [hist, rbs, integ, sp] = await Promise.all([
      props.api.history({
        state: stateFilter.value === 'all' ? undefined : stateFilter.value,
        environment: envFilter.value === 'all' ? undefined : envFilter.value,
        q: search.value.trim() || undefined,
        limit: 200,
      }),
      props.api.listRunbooks().catch(() => [] as Runbook[]),
      props.api.integrations().catch(() => null),
      probeStatuspageDirectory(props.ctx).catch(() => null),
    ])
    data.value = hist
    const map: Record<string, Runbook> = {}
    for (const r of rbs) map[r.metadata.name] = r
    runbooksByName.value = map
    if (integ) integrations.value = integ
    if (sp) statuspage.value = sp
    loaded.value = true
    publishState()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function publishState(): void {
  if (!props.ctx.publishViewState) return
  props.ctx.publishViewState({
    mode: 'history',
    location: {
      totalExecutions: data.value?.totalCount ?? 0,
      stateFilter: stateFilter.value,
      envFilter: envFilter.value,
    },
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['runbooks', 'sre'] } : {}),
  })
}

onMounted(load)
onBeforeUnmount(() => props.ctx.publishViewState?.(null))
watch([stateFilter, envFilter], load)
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchExecutions(), props.api.watchRunbooks()] }), load)

const executions = computed(() => data.value?.executions ?? [])
const reliability = computed(() => data.value?.reliability ?? [])
const bottlenecks = computed(() => data.value?.bottlenecks ?? [])

// Reliability KPI Strip metrics (exact integer arithmetic)
const kpis = computed(() => {
  const list = executions.value
  let succeeded = 0
  let failed = 0
  let running = 0
  let totalDur = 0
  let timed = 0
  const durations: number[] = []
  for (const e of list) {
    if (e.state === 'completed') succeeded++
    else if (e.state === 'failed' || e.state === 'aborted') failed++
    else running++
    if (e.state !== 'running' && e.durationSeconds > 0) {
      totalDur += e.durationSeconds
      timed++
      durations.push(e.durationSeconds)
    }
  }
  const terminal = succeeded + failed
  const successRateBps = terminal > 0 ? Math.floor((succeeded * 10000) / terminal) : 0
  const mttrSeconds = timed > 0 ? Math.floor(totalDur / timed) : 0
  durations.sort((a, b) => a - b)
  const p90Seconds = durations.length > 0 ? durations[Math.min(durations.length - 1, Math.floor(durations.length * 0.9))] : 0
  const failingSteps = bottlenecks.value.filter(b => b.failedRuns > 0).length
  return {
    total: data.value?.totalCount ?? list.length,
    succeeded,
    failed,
    running,
    successRateBps,
    mttrSeconds,
    p90Seconds,
    failingSteps,
  }
})

// SVG Chart 1: Per-Runbook Success Rate & MTTR horizontal analytics
const reliabilityBars = computed(() => {
  return reliability.value.slice(0, 6).map((item, index) => {
    const pct = Math.min(100, Math.max(0, Math.round(item.successRateBps / 100)))
    const shortTitle = item.title.length > 24 ? `${item.title.slice(0, 23)}…` : item.title
    const tone =
      item.executionCount === 0
        ? 'muted'
        : item.successRateBps >= 8000
          ? 'success'
          : item.successRateBps >= 5000
            ? 'warning'
            : 'danger'
    return {
      key: item.name,
      y: 20 + index * 34,
      title: shortTitle,
      pct,
      pctLabel: item.executionCount > 0 ? formatBpsPercent(item.successRateBps) : '—',
      mttrLabel: item.avgDurationSeconds > 0 ? `${formatDuration(item.avgDurationSeconds)} / ${item.estimatedMinutes}m` : `${item.estimatedMinutes}m est`,
      barWidth: Math.max(pct > 0 ? 6 : 0, Math.round((pct / 100) * 165)),
      tone,
    }
  })
})

const reliabilitySvgHeight = computed(() => Math.max(148, 36 + reliabilityBars.value.length * 34))

// SVG Chart 2: Recent Execution MTTR & Outcome trend
const trendBars = computed(() => {
  const recent = [...executions.value].slice(0, 10).reverse()
  if (recent.length === 0) return { items: [], maxSec: 60, mttrY: 132 }
  const maxSec = Math.max(60, ...recent.map(r => Math.max(r.durationSeconds, (r.estimatedMinutes || 1) * 60)))
  const chartHeight = 104
  const baselineY = 132
  const plotStart = 44
  const plotWidth = 424
  const slotWidth = plotWidth / Math.max(1, recent.length)
  const barWidth = Math.max(18, Math.min(34, Math.floor(slotWidth - 18)))
  const items = recent.map((ex, i) => {
    const h = Math.max(6, Math.round((ex.durationSeconds / maxSec) * chartHeight))
    const x = Math.round(plotStart + i * slotWidth + (slotWidth - barWidth) / 2)
    const y = baselineY - h
    let label = ex.incidentRef || ex.name.slice(-6)
    if (label.startsWith('INC-2026-')) label = `#${label.slice(9)}`
    else if (label.length > 8) label = label.slice(-8)
    return {
      key: ex.name,
      x,
      y,
      barWidth,
      height: h,
      state: ex.state,
      durationLabel: formatDuration(ex.durationSeconds),
      label,
      title: `${ex.title} (${ex.state}, ${formatDuration(ex.durationSeconds)})`,
    }
  })
  const mttrY = Math.max(22, baselineY - Math.round((kpis.value.mttrSeconds / maxSec) * chartHeight))
  return { items, maxSec, mttrY }
})

let searchTimer: number | undefined
watch(search, () => {
  window.clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => {
    void load()
  }, 200)
})

function openAutomateBottleneck(runbookName: string, stepId: string): void {
  const rb = runbooksByName.value[runbookName]
  if (!rb) {
    toast('error', `Runbook ${runbookName} is no longer in the catalog`)
    return
  }
  automateRunbook.value = rb
  automateStepId.value = stepId
  automateOpen.value = true
}

async function handleExport(): Promise<void> {
  if (exporting.value) return
  exporting.value = true
  try {
    const csv = await props.api.exportCSV({
      kind: 'history',
      state: stateFilter.value === 'all' ? undefined : stateFilter.value,
      environment: envFilter.value === 'all' ? undefined : envFilter.value,
      q: search.value.trim() || undefined,
    })
    triggerCSVDownload(csv, 'runbook-history.csv')
    toast('ok', 'Exported execution history CSV')
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    exporting.value = false
  }
}

function statePillClass(state: string): string {
  switch (state) {
    case 'completed':
      return 'rb-pill--success'
    case 'failed':
      return 'rb-pill--failed'
    case 'aborted':
      return 'rb-pill--warning'
    default:
      return 'rb-pill--running'
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Execution History & Reliability"
    subtitle="MTTR analytics, per-runbook success rates, step failure hotspots, and formula-safe audit export."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :retryable="true"
    @retry="load"
  >
    <template #actions>
      <div class="rb-header-actions">
        <nav class="rb-nav-pills" aria-label="Runbooks navigation">
          <a class="rb-nav-pill" :href="href('runbooks')" @click="go('runbooks', $event)">
            <BookOpen :size="14" aria-hidden="true" />
            <span>Catalog</span>
          </a>
          <a class="rb-nav-pill is-active" :href="href('history')" @click="go('history', $event)">
            <History :size="14" aria-hidden="true" />
            <span>History</span>
          </a>
        </nav>
        <button type="button" class="k-btn k-btn--ghost" :disabled="exporting" @click="handleExport">
          <Download :size="14" aria-hidden="true" />
          <span>Export CSV</span>
        </button>
      </div>
    </template>

    <!-- Connected Platform Apps Bar -->
    <ConnectedAppsBar :integrations="integrations" :statuspage="statuspage" :loading="loading" />

    <!-- Reliability KPI Strip -->
    <div class="rb-kpi-grid">
      <div class="rb-kpi-card">
        <div class="rb-kpi-top">
          <span class="rb-kpi-label">Total Executions</span>
          <Activity :size="15" class="rb-kpi-icon" aria-hidden="true" />
        </div>
        <div class="rb-kpi-value">{{ kpis.total }}</div>
        <div class="rb-kpi-sub">{{ kpis.running }} running · {{ kpis.succeeded }} passed · {{ kpis.failed }} failed</div>
      </div>
      <div class="rb-kpi-card">
        <div class="rb-kpi-top">
          <span class="rb-kpi-label">Success Rate</span>
          <CheckCircle2 :size="15" class="rb-kpi-icon" aria-hidden="true" />
        </div>
        <div class="rb-kpi-value">{{ formatBpsPercent(kpis.successRateBps) }}</div>
        <div class="rb-kpi-sub">Across terminal executions</div>
      </div>
      <div class="rb-kpi-card">
        <div class="rb-kpi-top">
          <span class="rb-kpi-label">Mean MTTR</span>
          <Clock :size="15" class="rb-kpi-icon" aria-hidden="true" />
        </div>
        <div class="rb-kpi-value">{{ formatDuration(kpis.mttrSeconds) }}</div>
        <div class="rb-kpi-sub">P90 duration: {{ formatDuration(kpis.p90Seconds) }}</div>
      </div>
      <div class="rb-kpi-card">
        <div class="rb-kpi-top">
          <span class="rb-kpi-label">Step Hotspots</span>
          <AlertTriangle :size="15" class="rb-kpi-icon" aria-hidden="true" />
        </div>
        <div class="rb-kpi-value">{{ kpis.failingSteps }}</div>
        <div class="rb-kpi-sub">Steps with recorded failures</div>
      </div>
    </div>

    <!-- MTTR & Success-Rate SVG Analytics -->
    <div class="rb-split-grid">
      <ResourceSectionCard title="Success Rate & MTTR by Runbook">
        <template #icon><BarChart3 :size="15" aria-hidden="true" /></template>
        <div v-if="reliabilityBars.length === 0" class="rb-muted" style="font-size: 13px">
          No runbook reliability metrics recorded yet.
        </div>
        <div v-else class="rb-svg-wrap">
          <svg
            class="rb-chart-svg"
            :viewBox="`0 0 520 ${reliabilitySvgHeight}`"
            role="img"
            aria-label="Runbook success rate and average MTTR chart"
          >
            <title>Runbook Success Rate and MTTR vs SLA</title>
            <!-- Gridlines for 0%, 50%, 80%, 100% -->
            <line x1="168" y1="12" x2="168" :y2="reliabilitySvgHeight - 16" class="rb-svg-grid" />
            <line x1="250" y1="12" x2="250" :y2="reliabilitySvgHeight - 16" class="rb-svg-grid" stroke-dasharray="2 3" />
            <line x1="300" y1="12" x2="300" :y2="reliabilitySvgHeight - 16" class="rb-svg-grid" stroke-dasharray="2 3" />
            <line x1="333" y1="12" x2="333" :y2="reliabilitySvgHeight - 16" class="rb-svg-grid" />

            <text x="168" :y="reliabilitySvgHeight - 3" class="rb-svg-axis" text-anchor="middle">0%</text>
            <text x="250" :y="reliabilitySvgHeight - 3" class="rb-svg-axis" text-anchor="middle">50%</text>
            <text x="300" :y="reliabilitySvgHeight - 3" class="rb-svg-axis" text-anchor="middle">80%</text>
            <text x="333" :y="reliabilitySvgHeight - 3" class="rb-svg-axis" text-anchor="middle">100%</text>

            <g v-for="bar in reliabilityBars" :key="bar.key">
              <text x="2" :y="bar.y + 12" class="rb-svg-label">{{ bar.title }}</text>
              <rect x="168" :y="bar.y + 1" width="165" height="14" rx="3" class="rb-svg-track" />
              <rect
                x="168"
                :y="bar.y + 1"
                :width="bar.barWidth"
                height="14"
                rx="3"
                :class="`rb-svg-bar--${bar.tone}`"
              />
              <text x="345" :y="bar.y + 12" class="rb-svg-value">{{ bar.pctLabel }}</text>
              <text x="518" :y="bar.y + 12" class="rb-svg-meta" text-anchor="end">{{ bar.mttrLabel }}</text>
            </g>
          </svg>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard title="Recent Execution MTTR & Outcomes">
        <template #icon><TrendingUp :size="15" aria-hidden="true" /></template>
        <div v-if="trendBars.items.length === 0" class="rb-muted" style="font-size: 13px">
          Run a runbook to populate execution duration trends.
        </div>
        <div v-else class="rb-svg-wrap">
          <svg
            class="rb-chart-svg"
            viewBox="0 0 480 166"
            role="img"
            aria-label="Recent execution durations and outcome chart"
          >
            <title>Recent Execution Duration and Outcome Trend</title>
            <!-- Horizontal gridlines -->
            <line x1="40" y1="18" x2="468" y2="18" class="rb-svg-grid" stroke-dasharray="2 3" />
            <line x1="40" y1="75" x2="468" y2="75" class="rb-svg-grid" stroke-dasharray="2 3" />
            <line x1="40" y1="132" x2="468" y2="132" class="rb-svg-grid" />

            <!-- Y axis ticks -->
            <text x="34" y="21" class="rb-svg-axis" text-anchor="end">{{ formatDuration(trendBars.maxSec) }}</text>
            <text x="34" y="78" class="rb-svg-axis" text-anchor="end">{{ formatDuration(Math.round(trendBars.maxSec / 2)) }}</text>
            <text x="34" y="135" class="rb-svg-axis" text-anchor="end">0s</text>

            <!-- Mean MTTR dashed reference line -->
            <line
              v-if="kpis.mttrSeconds > 0"
              x1="40"
              :y1="trendBars.mttrY"
              x2="468"
              :y2="trendBars.mttrY"
              class="rb-svg-mttr-line"
            />

            <!-- Bars -->
            <g v-for="item in trendBars.items" :key="item.key">
              <title>{{ item.title }}</title>
              <rect
                :x="item.x"
                :y="item.y"
                :width="item.barWidth"
                :height="item.height"
                rx="3"
                :class="`rb-svg-state--${item.state}`"
              />
              <text
                :x="item.x + item.barWidth / 2"
                :y="Math.max(12, item.y - 4)"
                class="rb-svg-axis"
                text-anchor="middle"
              >
                {{ item.durationLabel }}
              </text>
              <text
                :x="item.x + item.barWidth / 2"
                y="149"
                class="rb-svg-axis"
                text-anchor="middle"
              >
                {{ item.label }}
              </text>
            </g>
          </svg>
          <div class="rb-chart-legend">
            <span class="rb-legend-item"><span class="rb-legend-dot is-completed" />Completed</span>
            <span class="rb-legend-item"><span class="rb-legend-dot is-running" />Running</span>
            <span class="rb-legend-item"><span class="rb-legend-dot is-failed" />Failed</span>
            <span class="rb-legend-item"><span class="rb-legend-dot is-aborted" />Aborted</span>
            <span v-if="kpis.mttrSeconds > 0" class="rb-legend-item rb-legend-item--mttr">
              <span class="rb-legend-dash" />Mean MTTR: {{ formatDuration(kpis.mttrSeconds) }}
            </span>
          </div>
        </div>
      </ResourceSectionCard>
    </div>

    <!-- Step Bottlenecks & Failure Hotspots -->
    <ResourceSectionCard title="Step Bottlenecks & Automation Candidates">
      <template #icon><AlertTriangle :size="15" aria-hidden="true" /></template>
      <div v-if="bottlenecks.length === 0" class="rb-muted" style="font-size: 13px">
        No step execution metrics recorded yet.
      </div>
      <div v-else class="rb-bottleneck-grid">
        <div v-for="b in bottlenecks.slice(0, 6)" :key="`${b.runbookName}:${b.stepId}`" class="rb-bottleneck-card">
          <div class="rb-bar-top">
            <span class="rb-bar-label">{{ b.title }}</span>
            <button
              v-if="runbooksByName[b.runbookName]"
              type="button"
              class="k-btn k-btn--ghost rb-btn-xs"
              @click="openAutomateBottleneck(b.runbookName, b.stepId)"
            >
              <Workflow :size="11" aria-hidden="true" />
              <span>Automate</span>
            </button>
          </div>
          <div class="rb-bar-top">
            <span class="rb-muted" style="font-size: 11.5px">{{ b.runbookName }}</span>
            <span class="rb-bar-meta rb-tabular">
              {{ b.failedRuns }} failed · {{ b.skippedRuns }} skipped · {{ formatDuration(b.avgDurationSeconds) }} avg
            </span>
          </div>
          <div class="rb-progress-track">
            <div
              class="rb-progress-fill"
              :class="b.failedRuns > 0 ? 'is-failed' : ''"
              :style="{ width: `${Math.min(100, Math.max(b.failedRuns > 0 ? 14 : 5, Math.round(b.failureRateBps / 100)))}%` }"
            />
          </div>
        </div>
      </div>
    </ResourceSectionCard>

    <!-- Filter Toolbar -->
    <div class="rb-toolbar">
      <div class="rb-filters">
        <div class="rb-search-wrap">
          <Search :size="14" class="rb-search-icon" aria-hidden="true" />
          <input
            v-model="search"
            type="search"
            class="k-input rb-search-input"
            placeholder="Search executions, incident ref, summary…"
            aria-label="Search execution history"
          />
        </div>
        <div class="rb-select-wrap">
          <FormSelect v-model="stateFilter" :options="stateOptions" aria-label="Filter by state" size="sm" />
        </div>
        <div class="rb-select-wrap">
          <FormSelect v-model="envFilter" :options="envOptions" aria-label="Filter by environment" size="sm" />
        </div>
      </div>
      <span class="rb-muted rb-nowrap rb-tabular">{{ pluralize(data?.totalCount ?? executions.length, 'execution') }}</span>
    </div>

    <!-- Audit Table -->
    <div class="rb-table-card">
      <div v-if="executions.length === 0" class="rb-empty">
        <History :size="28" aria-hidden="true" />
        <div>No executions match the current filter.</div>
      </div>
      <table v-else class="k-table">
        <colgroup>
          <col />
          <col style="width: 102px" />
          <col style="width: 82px" />
          <col style="width: 90px" />
          <col style="width: 92px" />
          <col style="width: 126px" />
          <col style="width: 96px" />
        </colgroup>
        <thead>
          <tr>
            <th>Execution</th>
            <th>State</th>
            <th>Env</th>
            <th class="rb-num">Progress</th>
            <th class="rb-num">Duration</th>
            <th class="rb-num">Started</th>
            <th class="rb-num">Action</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in executions" :key="item.name">
            <td>
              <div class="rb-cell-primary">
                <a
                  class="rb-cell-title rb-cell-link"
                  :href="href(routePath({ page: 'execution', name: item.name }))"
                  @click="go(routePath({ page: 'execution', name: item.name }), $event)"
                >
                  {{ item.title }}
                </a>
                <span class="rb-cell-sub">
                  {{ item.runbookTitle || item.runbookRef }}
                  <template v-if="item.incidentRef"> · {{ item.incidentRef }}</template>
                  · {{ item.triggeredBy }}
                </span>
              </div>
            </td>
            <td>
              <span class="rb-pill" :class="statePillClass(item.state)">
                {{ executionStateLabel(item.state) }}
              </span>
            </td>
            <td>
              <span class="rb-pill rb-pill--neutral">{{ item.environment.toUpperCase() }}</span>
            </td>
            <td class="rb-num">{{ formatBpsPercent(item.progressBps) }}</td>
            <td class="rb-num">{{ formatDuration(item.durationSeconds) }}</td>
            <td class="rb-num"><span class="rb-muted rb-nowrap">{{ formatShortDate(item.startedAt) }}</span></td>
            <td class="rb-num">
              <div class="rb-row-actions">
                <a
                  class="k-btn k-btn--ghost rb-btn-xs"
                  :href="href(routePath({ page: 'execution', name: item.name }))"
                  @click="go(routePath({ page: 'execution', name: item.name }), $event)"
                >
                  <span>Open</span>
                  <ArrowRight :size="12" aria-hidden="true" />
                </a>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Automate Bottleneck Step -> Factory Draft Modal -->
    <AutomateStepModal
      :open="automateOpen"
      :api="api"
      :runbook="automateRunbook"
      :initial-step-id="automateStepId"
      :integrations="integrations"
      @close="automateOpen = false"
      @created="load"
    />
  </ResourcePage>
</template>
