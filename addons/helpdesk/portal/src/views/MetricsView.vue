<script setup lang="ts">
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  CheckCircle2,
  Clock,
  Download,
  Inbox,
  RefreshCw,
  Sparkles,
  Star,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  formatDuration,
  type InboxItem,
  type Metrics,
} from '../addon'
import { errorMessage, type HelpdeskAPI } from '../api'
import type { HelpdeskContext } from '../context'
import { seedDemoWorkspace } from '../demo'
import { buildMetricsCSV, downloadCSV } from '../lib/export'
import { formatTrendTickLabel, shouldShowTrendTick } from '../lib/triage'
import { routePath } from '../routes'

const props = defineProps<{
  api: HelpdeskAPI
  ctx: HelpdeskContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const loaded = ref(false)
const loading = ref(false)
const refreshMode = ref<'foreground' | 'background'>('foreground')
const error = ref<string | null>(null)
const stale = ref(false)
const seeding = ref(false)

const metrics = ref<Metrics | null>(null)
const tickets = ref<InboxItem[]>([])

const compliancePct = computed(() => {
  const m = metrics.value
  if (!m || m.totalTickets === 0) return 100
  return Math.max(0, Math.min(100, Math.round((100 - m.slaBreachRate) * 10) / 10))
})

const statCards = computed<ResourceStatCard[]>(() => {
  const m = metrics.value
  const total = m?.totalTickets ?? 0
  const open = m?.openTickets ?? 0
  const pending = m?.pendingTickets ?? 0
  const avgFRT = formatDuration(m?.avgFirstResponseSeconds)
  const avgCSAT = m && m.ratedTickets > 0 ? `${m.avgCSAT.toFixed(1)} / 5` : '—'

  return [
    {
      id: 'total',
      label: 'Total Tickets',
      value: total,
      detail: `${open} open · ${pending} pending`,
      icon: Inbox,
    },
    {
      id: 'sla-compliance',
      label: 'SLA Compliance',
      value: `${compliancePct.value.toFixed(1)}%`,
      detail: `${m?.breachedTickets ?? 0} breached of ${total}`,
      icon: CheckCircle2,
      tone: compliancePct.value >= 90 ? 'success' : compliancePct.value >= 75 ? 'warning' : 'danger',
    },
    {
      id: 'first-response',
      label: 'Avg First Response',
      value: avgFRT,
      detail: `Resolution ${formatDuration(m?.avgResolutionSeconds)}`,
      icon: Clock,
      mono: true,
    },
    {
      id: 'csat',
      label: 'Average CSAT',
      value: avgCSAT,
      detail: m?.ratedTickets ? `${m.ratedTickets} rated tickets` : 'No ratings yet',
      icon: Star,
      tone: m && m.ratedTickets > 0 && m.avgCSAT >= 4 ? 'success' : 'default',
    },
  ]
})

// 1. SLA Compliance Gauge SVG math (semi-circle r=78, cx=120, cy=108)
const gaugeRadius = 78
const gaugeCircumference = Math.PI * gaugeRadius
const gaugeOffset = computed(() => gaugeCircumference * (1 - compliancePct.value / 100))
const gaugeColor = computed(() => {
  if (compliancePct.value >= 90) return 'var(--color-success, #067246)'
  if (compliancePct.value >= 75) return 'var(--color-warning, #8f5500)'
  return 'var(--color-danger, #b22a32)'
})

// 2. Ticket Volume by Status & Priority Bar Chart SVG
const statusBars = computed(() => {
  const m = metrics.value
  return [
    { label: 'Open', count: m?.openTickets ?? 0, color: 'var(--color-warning, #8f5500)' },
    { label: 'Pending', count: m?.pendingTickets ?? 0, color: 'var(--color-accent, #6b48e8)' },
    { label: 'Resolved', count: m?.resolvedTickets ?? 0, color: 'var(--color-success, #067246)' },
    { label: 'Closed', count: m?.closedTickets ?? 0, color: 'var(--color-text-muted, #60637b)' },
  ]
})

const priorityBars = computed(() => {
  const counts = metrics.value?.byPriority ?? {}
  return [
    { label: 'Urgent', count: counts.urgent ?? 0, color: 'var(--color-danger, #b22a32)' },
    { label: 'High', count: counts.high ?? 0, color: 'var(--color-warning, #8f5500)' },
    { label: 'Normal', count: counts.normal ?? 0, color: 'var(--color-accent, #6b48e8)' },
    { label: 'Low', count: counts.low ?? 0, color: 'var(--color-success, #067246)' },
  ]
})

const maxVolume = computed(() => {
  const all = [...statusBars.value, ...priorityBars.value].map(b => b.count)
  return Math.max(1, ...all)
})

function barH(count: number, maxPx = 112): number {
  if (count <= 0) return 2
  return Math.max(6, Math.round((count / maxVolume.value) * maxPx))
}

// 3. First-Response & Resolution Time Trend SVG (derived from actual ticket timestamps)
interface LatencyPoint {
  name: string
  label: string
  frtMin: number | null
  resMin: number | null
}

const latencySeries = computed<LatencyPoint[]>(() => {
  const sorted = [...tickets.value]
    .filter(t => t.createdAt && (t.firstResponseAt || t.resolvedAt))
    .sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt))
    .slice(-14)

  const total = sorted.length
  return sorted.map(t => {
    const start = Date.parse(t.createdAt)
    const frtMin = t.firstResponseAt ? Math.max(1, Math.round((Date.parse(t.firstResponseAt) - start) / 60000)) : null
    const resMin = t.resolvedAt ? Math.max(1, Math.round((Date.parse(t.resolvedAt) - start) / 60000)) : null
    return {
      name: t.name,
      label: formatTrendTickLabel(t.name, total),
      frtMin,
      resMin,
    }
  })
})

const angleTickLabels = computed(() => latencySeries.value.length >= 5)

const maxLatencyMin = computed(() => {
  const vals = latencySeries.value.flatMap(p => [p.frtMin ?? 0, p.resMin ?? 0])
  return Math.max(15, ...vals)
})

function latencyX(idx: number): number {
  const n = latencySeries.value.length
  if (n <= 1) return 210
  return 46 + (idx / (n - 1)) * 324
}

function latencyY(minutes: number): number {
  return 152 - (minutes / maxLatencyMin.value) * 124
}

const frtPoints = computed(() =>
  latencySeries.value
    .map((p, i) => (p.frtMin !== null ? { x: latencyX(i), y: latencyY(p.frtMin), v: p.frtMin } : null))
    .filter((p): p is { x: number; y: number; v: number } => p !== null),
)

const resPoints = computed(() =>
  latencySeries.value
    .map((p, i) => (p.resMin !== null ? { x: latencyX(i), y: latencyY(p.resMin), v: p.resMin } : null))
    .filter((p): p is { x: number; y: number; v: number } => p !== null),
)

const frtPolyline = computed(() =>
  frtPoints.value.map(p => `${p.x},${p.y}`).join(' '),
)

const resPolyline = computed(() =>
  resPoints.value.map(p => `${p.x},${p.y}`).join(' '),
)

const frtAreaPath = computed(() => {
  const pts = frtPoints.value
  if (pts.length < 2) return ''
  const top = pts.map(p => `${p.x},${p.y}`).join(' L ')
  return `M ${top} L ${pts[pts.length - 1].x},152 L ${pts[0].x},152 Z`
})

// 4. CSAT Distribution SVG (5 stars → 1 star)
const csatDistribution = computed(() => {
  const counts = new Map<number, number>([[5, 0], [4, 0], [3, 0], [2, 0], [1, 0]])
  for (const t of tickets.value) {
    if (t.csatRating && t.csatRating >= 1 && t.csatRating <= 5) {
      counts.set(t.csatRating, (counts.get(t.csatRating) ?? 0) + 1)
    }
  }
  const totalRated = Math.max(0, [...counts.values()].reduce((a, b) => a + b, 0))
  return [5, 4, 3, 2, 1].map(stars => {
    const count = counts.get(stars) ?? 0
    const pct = totalRated > 0 ? Math.round((count / totalRated) * 100) : 0
    const color =
      stars >= 4
        ? 'var(--color-success, #067246)'
        : stars === 3
          ? 'var(--color-warning, #8f5500)'
          : 'var(--color-danger, #b22a32)'
    return { stars, count, pct, color }
  })
})

let loadSeq = 0
async function load(background = false): Promise<void> {
  const seq = ++loadSeq
  refreshMode.value = background && loaded.value ? 'background' : 'foreground'
  loading.value = true
  if (!background) error.value = null
  try {
    const [mRes, iRes] = await Promise.all([
      props.api.metrics(),
      props.api.inbox({ limit: 200 }),
    ])
    if (seq !== loadSeq) return
    metrics.value = mRes
    tickets.value = iRes.items ?? []
    error.value = null
    stale.value = false
    loaded.value = true
  } catch (err) {
    if (seq !== loadSeq) return
    error.value = errorMessage(err)
    stale.value = loaded.value
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

async function handleSeedDemo(): Promise<void> {
  seeding.value = true
  try {
    const res = await seedDemoWorkspace(props.api)
    await load(true)
    toast('ok', res.ticketsCreated ? `Seeded ${res.ticketsCreated} sample tickets` : 'Demo workspace already seeded')
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    seeding.value = false
  }
}

function exportMetricsCSV(): void {
  if (!metrics.value) return
  downloadCSV(`helpdesk-metrics-${props.ctx.cluster || 'workspace'}.csv`, buildMetricsCSV(metrics.value))
  toast('ok', 'Exported metrics summary CSV')
}

function queueCompliance(total: number, breached: number): number {
  if (total <= 0) return 100
  return Math.max(0, Math.round(((total - breached) / total) * 100))
}

onMounted(() => {
  void load()
})

useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: props.api.watchAll() }),
  () => { void load(true) },
)
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Helpdesk Metrics"
    kind="Analytics"
    subtitle="SLA compliance, status & priority volume, response latency trends, and CSAT distribution."
    :loaded="loaded"
    :loading="loading"
    :refresh-mode="refreshMode"
    :error="error"
    :stale="stale"
    :retryable="true"
    @retry="load()"
  >
    <template #actions>
      <button type="button" class="k-btn k-btn--ghost" :disabled="!metrics" @click="exportMetricsCSV">
        <Download :size="14" :stroke-width="1.75" aria-hidden="true" />
        Export CSV
      </button>
      <button type="button" class="k-btn k-btn--ghost" :disabled="loading" @click="load(true)">
        <RefreshCw :size="14" :stroke-width="1.75" aria-hidden="true" />
        Refresh
      </button>
      <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="handleSeedDemo">
        <Sparkles :size="14" :stroke-width="1.75" aria-hidden="true" />
        {{ seeding ? 'Seeding…' : 'Seed Demo' }}
      </button>
    </template>

    <template #subnav>
      <nav class="hd-subnav" aria-label="Helpdesk sections">
        <a class="hd-subnav__link" :href="href(routePath({ page: 'inbox' }))" @click="go(routePath({ page: 'inbox' }), $event)">Inbox</a>
        <a class="hd-subnav__link" :href="href(routePath({ page: 'queues' }))" @click="go(routePath({ page: 'queues' }), $event)">Queues</a>
        <a class="hd-subnav__link" :href="href(routePath({ page: 'macros' }))" @click="go(routePath({ page: 'macros' }), $event)">Macros</a>
        <a class="hd-subnav__link is-active" :href="href(routePath({ page: 'metrics' }))" @click="go(routePath({ page: 'metrics' }), $event)">Metrics</a>
      </nav>
    </template>

    <template #summary>
      <ResourceStatCards :cards="statCards" aria-label="Helpdesk KPIs" />
    </template>

    <template #body>
      <div class="hd-stack hd-stack--lg">
        <!-- 2x2 SVG Charts Grid -->
        <div class="hd-charts-grid">
          <!-- Chart 1: SLA Compliance Gauge SVG -->
          <article class="hd-chart-card">
            <div class="hd-chart-card__head">
              <h3 class="hd-chart-card__title">SLA Compliance Gauge</h3>
              <span class="hd-muted hd-num">Target 95.0%</span>
            </div>

            <svg class="hd-chart-svg" style="max-height: 176px; margin: auto;" viewBox="0 0 240 132" role="img" :aria-label="`SLA compliance ${compliancePct}%`">
              <path
                d="M 42 108 A 78 78 0 0 1 198 108"
                fill="none"
                stroke="var(--color-surface-overlay, #eaeaf2)"
                stroke-width="16"
                stroke-linecap="round"
              />
              <path
                d="M 42 108 A 78 78 0 0 1 198 108"
                fill="none"
                :stroke="gaugeColor"
                stroke-width="16"
                stroke-linecap="round"
                :stroke-dasharray="gaugeCircumference"
                :stroke-dashoffset="gaugeOffset"
              />
              <text
                x="120"
                y="92"
                text-anchor="middle"
                font-size="28"
                font-weight="700"
                fill="var(--color-text-primary, #14152a)"
              >
                {{ compliancePct.toFixed(1) }}%
              </text>
              <text
                x="120"
                y="112"
                text-anchor="middle"
                font-size="11"
                fill="var(--color-text-muted, #60637b)"
              >
                {{ (metrics?.totalTickets ?? 0) - (metrics?.breachedTickets ?? 0) }} on track · {{ metrics?.breachedTickets ?? 0 }} breached
              </text>
            </svg>

            <div class="hd-legend">
              <span class="hd-legend__item">
                <span class="hd-legend__swatch" style="background: var(--color-success, #067246);" />
                Healthy (&ge;90%)
              </span>
              <span class="hd-legend__item">
                <span class="hd-legend__swatch" style="background: var(--color-warning, #8f5500);" />
                Watch (75–89%)
              </span>
              <span class="hd-legend__item">
                <span class="hd-legend__swatch" style="background: var(--color-danger, #b22a32);" />
                Critical (&lt;75%)
              </span>
            </div>
          </article>

          <!-- Chart 2: Ticket Volume by Status & Priority Bar Chart SVG -->
          <article class="hd-chart-card">
            <div class="hd-chart-card__head">
              <h3 class="hd-chart-card__title">Volume by Status &amp; Priority</h3>
              <span class="hd-muted hd-num">{{ metrics?.totalTickets ?? 0 }} tickets</span>
            </div>

            <svg class="hd-chart-svg" viewBox="0 0 468 176" role="img" aria-label="Ticket volume by status and priority">
              <!-- Baseline -->
              <line x1="12" y1="142" x2="456" y2="142" stroke="var(--color-border-subtle, #e7e6f1)" stroke-width="1" />
              <line x1="234" y1="18" x2="234" y2="160" stroke="var(--color-border-subtle, #e7e6f1)" stroke-dasharray="3 3" stroke-width="1" />

              <text x="122" y="16" text-anchor="middle" font-size="10.5" font-weight="600" fill="var(--color-text-muted, #60637b)">STATUS</text>
              <text x="346" y="16" text-anchor="middle" font-size="10.5" font-weight="600" fill="var(--color-text-muted, #60637b)">PRIORITY</text>

              <!-- Status bars -->
              <g v-for="(bar, idx) in statusBars" :key="bar.label">
                <rect
                  :x="26 + idx * 52"
                  :y="142 - barH(bar.count)"
                  width="30"
                  :height="barH(bar.count)"
                  rx="3"
                  :fill="bar.color"
                />
                <text
                  :x="41 + idx * 52"
                  :y="136 - barH(bar.count)"
                  text-anchor="middle"
                  font-size="11"
                  font-weight="600"
                  fill="var(--color-text-primary, #14152a)"
                >{{ bar.count }}</text>
                <text
                  :x="41 + idx * 52"
                  y="158"
                  text-anchor="middle"
                  font-size="10"
                  fill="var(--color-text-secondary, #565975)"
                >{{ bar.label }}</text>
              </g>

              <!-- Priority bars -->
              <g v-for="(bar, idx) in priorityBars" :key="bar.label">
                <rect
                  :x="256 + idx * 52"
                  :y="142 - barH(bar.count)"
                  width="30"
                  :height="barH(bar.count)"
                  rx="3"
                  :fill="bar.color"
                />
                <text
                  :x="271 + idx * 52"
                  :y="136 - barH(bar.count)"
                  text-anchor="middle"
                  font-size="11"
                  font-weight="600"
                  fill="var(--color-text-primary, #14152a)"
                >{{ bar.count }}</text>
                <text
                  :x="271 + idx * 52"
                  y="158"
                  text-anchor="middle"
                  font-size="10"
                  fill="var(--color-text-secondary, #565975)"
                >{{ bar.label }}</text>
              </g>
            </svg>
          </article>

          <!-- Chart 3: First-Response & Resolution Time Trend SVG -->
          <article class="hd-chart-card">
            <div class="hd-chart-card__head">
              <h3 class="hd-chart-card__title">First-Response &amp; Resolution Trend</h3>
              <span class="hd-muted hd-num">minutes (recent tickets)</span>
            </div>

            <div v-if="latencySeries.length < 2" class="hd-empty" style="padding: 36px 16px;">
              <p class="hd-empty__title">Not enough timestamped replies yet</p>
              <p class="hd-empty__body">
                Reply to or resolve at least two tickets to plot response and resolution latency trends.
              </p>
            </div>
            <svg v-else class="hd-chart-svg" viewBox="0 0 420 198" role="img" aria-label="First response and resolution time trend">
              <!-- Gridlines -->
              <line x1="42" y1="28" x2="398" y2="28" stroke="var(--color-border-subtle, #e7e6f1)" stroke-width="1" />
              <line x1="42" y1="90" x2="398" y2="90" stroke="var(--color-border-subtle, #e7e6f1)" stroke-dasharray="3 3" stroke-width="1" />
              <line x1="42" y1="152" x2="398" y2="152" stroke="var(--color-border-subtle, #e7e6f1)" stroke-width="1" />

              <text x="36" y="32" text-anchor="end" font-size="10" fill="var(--color-text-muted, #60637b)">{{ maxLatencyMin }}m</text>
              <text x="36" y="94" text-anchor="end" font-size="10" fill="var(--color-text-muted, #60637b)">{{ Math.round(maxLatencyMin / 2) }}m</text>
              <text x="36" y="155" text-anchor="end" font-size="10" fill="var(--color-text-muted, #60637b)">0m</text>

              <!-- FRT Area -->
              <path
                v-if="frtAreaPath"
                :d="frtAreaPath"
                fill="var(--color-accent-subtle, rgba(107, 72, 232, 0.1))"
              />
              <!-- Resolution Line (only resolved tickets) -->
              <polyline
                v-if="resPoints.length >= 2"
                :points="resPolyline"
                fill="none"
                stroke="var(--color-success, #067246)"
                stroke-width="2"
                stroke-linejoin="round"
                stroke-linecap="round"
              />
              <!-- FRT Line (only replied tickets) -->
              <polyline
                v-if="frtPoints.length >= 2"
                :points="frtPolyline"
                fill="none"
                stroke="var(--color-accent, #6b48e8)"
                stroke-width="2.2"
                stroke-linejoin="round"
                stroke-linecap="round"
              />
              <!-- Dots -->
              <circle
                v-for="(pt, idx) in resPoints"
                :key="`res-${idx}`"
                :cx="pt.x"
                :cy="pt.y"
                r="3.2"
                fill="var(--color-success, #067246)"
              />
              <circle
                v-for="(pt, idx) in frtPoints"
                :key="`frt-${idx}`"
                :cx="pt.x"
                :cy="pt.y"
                r="3.5"
                fill="var(--color-accent, #6b48e8)"
              />
              <!-- X labels (auto-shortened, thinned, and gently angled for 5+ tickets) -->
              <template v-for="(pt, idx) in latencySeries" :key="`lbl-${pt.name}-${idx}`">
                <text
                  v-if="shouldShowTrendTick(idx, latencySeries.length)"
                  :x="latencyX(idx)"
                  :y="angleTickLabels ? 168 : 170"
                  :text-anchor="angleTickLabels ? 'end' : 'middle'"
                  :transform="angleTickLabels ? `rotate(-24 ${latencyX(idx)} 168)` : undefined"
                  font-size="9.5"
                  fill="var(--color-text-muted, #60637b)"
                >
                  <title>{{ pt.name }}</title>
                  {{ pt.label }}
                </text>
              </template>
            </svg>

            <div class="hd-legend">
              <span class="hd-legend__item">
                <span class="hd-legend__swatch" style="background: var(--color-accent, #6b48e8);" />
                First Response ({{ formatDuration(metrics?.avgFirstResponseSeconds) }} avg)
              </span>
              <span class="hd-legend__item">
                <span class="hd-legend__swatch" style="background: var(--color-success, #067246);" />
                Resolution ({{ formatDuration(metrics?.avgResolutionSeconds) }} avg)
              </span>
            </div>
          </article>

          <!-- Chart 4: CSAT Distribution SVG -->
          <article class="hd-chart-card">
            <div class="hd-chart-card__head">
              <h3 class="hd-chart-card__title">CSAT Distribution</h3>
              <span class="hd-muted hd-num">
                {{ metrics?.ratedTickets ?? 0 }} ratings · {{ metrics?.ratedTickets ? `${metrics.avgCSAT.toFixed(2)} avg` : 'no data' }}
              </span>
            </div>

            <svg class="hd-chart-svg" viewBox="0 0 420 176" role="img" aria-label="CSAT rating distribution from 5 stars to 1 star">
              <g v-for="(row, idx) in csatDistribution" :key="row.stars">
                <text
                  x="16"
                  :y="28 + idx * 30"
                  font-size="12"
                  font-weight="600"
                  fill="var(--color-text-primary, #14152a)"
                >{{ row.stars }}★</text>
                <rect
                  x="48"
                  :y="15 + idx * 30"
                  width="290"
                  height="16"
                  rx="3"
                  fill="var(--color-surface-overlay, #eaeaf2)"
                />
                <rect
                  x="48"
                  :y="15 + idx * 30"
                  :width="Math.max(row.count > 0 ? 6 : 0, Math.round((row.pct / 100) * 290))"
                  height="16"
                  rx="3"
                  :fill="row.color"
                />
                <text
                  x="348"
                  :y="28 + idx * 30"
                  font-size="11.5"
                  font-weight="600"
                  fill="var(--color-text-secondary, #565975)"
                >{{ row.count }} ({{ row.pct }}%)</text>
              </g>
            </svg>
          </article>
        </div>

        <!-- Per-Queue Breakdown Table -->
        <ResourceSectionCard
          title="Per-Queue SLA &amp; CSAT Performance"
          description="Backlog, SLA compliance rate, and average satisfaction score per SupportQueue."
        >
          <div v-if="!metrics?.byQueue?.length" class="hd-empty">
            <p class="hd-empty__title">No queue metrics yet</p>
            <p class="hd-empty__body">
              Create queues and tickets, or seed the demo workspace to inspect per-queue SLA trends.
            </p>
            <button type="button" class="k-btn k-btn--primary" :disabled="seeding" @click="handleSeedDemo">
              <Sparkles :size="14" aria-hidden="true" />
              Seed Demo Workspace
            </button>
          </div>
          <div v-else class="hd-table-wrap">
            <table class="hd-table">
              <thead>
                <tr>
                  <th>Queue</th>
                  <th>Total</th>
                  <th>Open</th>
                  <th>SLA Compliance</th>
                  <th>Breached</th>
                  <th>Avg CSAT</th>
                </tr>
              </thead>
              <tbody>
                <tr
                  v-for="row in metrics.byQueue"
                  :key="row.queueName"
                  class="is-clickable"
                  @click="go(routePath({ page: 'queues', name: row.queueName }))"
                >
                  <td>
                    <div style="font-weight: 600;">{{ row.displayName || row.queueName }}</div>
                    <div class="hd-mono hd-muted">{{ row.queueName }}</div>
                  </td>
                  <td>{{ row.totalCount }}</td>
                  <td>{{ row.openCount }}</td>
                  <td>
                    <div class="hd-inline-meter">
                      <div class="hd-inline-meter__track">
                        <div
                          class="hd-inline-meter__fill"
                          :style="{
                            width: `${queueCompliance(row.totalCount, row.breachedCount)}%`,
                            background: queueCompliance(row.totalCount, row.breachedCount) >= 90
                              ? 'var(--color-success, #067246)'
                              : queueCompliance(row.totalCount, row.breachedCount) >= 75
                                ? 'var(--color-warning, #8f5500)'
                                : 'var(--color-danger, #b22a32)',
                          }"
                        />
                      </div>
                      <span class="hd-num" style="font-weight: 600;">
                        {{ queueCompliance(row.totalCount, row.breachedCount) }}%
                      </span>
                    </div>
                  </td>
                  <td>
                    <StatusBadge
                      :status="String(row.breachedCount)"
                      :tone="row.breachedCount > 0 ? 'danger' : 'success'"
                    />
                  </td>
                  <td>{{ row.ratedCount > 0 ? `${row.avgCSAT.toFixed(1)} / 5 (${row.ratedCount})` : '—' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </ResourceSectionCard>
      </div>
    </template>
  </ResourcePage>
</template>
