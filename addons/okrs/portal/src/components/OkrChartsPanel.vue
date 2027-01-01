<script setup lang="ts">
import { BarChart3, TrendingUp } from 'lucide-vue-next'
import { computed } from 'vue'
import type { ConfidenceDistribution, PacePoint, StatusDistribution } from '../addon'

const props = defineProps<{
  trajectory: PacePoint[]
  confidence: ConfidenceDistribution
  status: StatusDistribution
  elapsedPct: number
  actualPct: number
}>()

const chartW = 460
const chartH = 164
const padL = 36
const padR = 16
const padT = 14
const padB = 28
const plotW = chartW - padL - padR
const plotH = chartH - padT - padB

const yTicks = [0, 25, 50, 75, 100]

function yPos(pct: number): number {
  const clamped = Math.max(0, Math.min(100, pct))
  return Number((padT + plotH - (clamped / 100) * plotH).toFixed(1))
}

function xPos(idx: number, total: number): number {
  if (total <= 1) return padL + plotW / 2
  return Number((padL + (idx / (total - 1)) * plotW).toFixed(1))
}

const pacePoints = computed(() => {
  const pts = props.trajectory.length
    ? props.trajectory
    : [
        { label: 'Start', date: '', elapsedPct: 0, expectedPct: 0, actualPct: 0 },
        { label: 'Now', date: '', elapsedPct: props.elapsedPct, expectedPct: props.elapsedPct, actualPct: props.actualPct },
        { label: 'Target', date: '', elapsedPct: 100, expectedPct: 100, actualPct: props.actualPct },
      ]
  return pts.map((p, i) => ({
    ...p,
    x: xPos(i, pts.length),
    yExpected: yPos(p.expectedPct),
    yActual: yPos(p.actualPct),
  }))
})

const expectedPolyline = computed(() => pacePoints.value.map(p => `${p.x},${p.yExpected}`).join(' '))
const actualPolyline = computed(() => pacePoints.value.map(p => `${p.x},${p.yActual}`).join(' '))
const actualArea = computed(() => {
  if (!pacePoints.value.length) return ''
  const first = pacePoints.value[0]
  const last = pacePoints.value[pacePoints.value.length - 1]
  return `${first.x},${padT + plotH} ${actualPolyline.value} ${last.x},${padT + plotH}`
})

const paceDelta = computed(() => props.actualPct - props.elapsedPct)

const confTotal = computed(() => Math.max(1, props.confidence.total))
const confRows = computed(() => [
  {
    key: 'high',
    label: 'High',
    count: props.confidence.high,
    pct: Math.round((props.confidence.high / confTotal.value) * 100),
    fill: 'var(--color-success, #067246)',
  },
  {
    key: 'medium',
    label: 'Medium',
    count: props.confidence.medium,
    pct: Math.round((props.confidence.medium / confTotal.value) * 100),
    fill: 'var(--color-warning, #8f5500)',
  },
  {
    key: 'low',
    label: 'Low',
    count: props.confidence.low,
    pct: Math.round((props.confidence.low / confTotal.value) * 100),
    fill: 'var(--color-danger, #b22a32)',
  },
])

const statusTotal = computed(() => Math.max(1, props.status.total))
const statusSegs = computed(() => [
  { key: 'completed', label: 'Completed', count: props.status.completed, pct: (props.status.completed / statusTotal.value) * 100, fill: 'var(--color-success, #067246)' },
  { key: 'on_track', label: 'On track', count: props.status.on_track, pct: (props.status.on_track / statusTotal.value) * 100, fill: 'var(--color-accent, #6b48e8)' },
  { key: 'at_risk', label: 'At risk', count: props.status.at_risk, pct: (props.status.at_risk / statusTotal.value) * 100, fill: 'var(--color-warning, #8f5500)' },
  { key: 'behind', label: 'Behind', count: props.status.behind, pct: (props.status.behind / statusTotal.value) * 100, fill: 'var(--color-danger, #b22a32)' },
])
</script>

<template>
  <section class="ok-charts-grid" aria-label="OKR pacing and confidence analytics">
    <!-- Cycle Pace vs Actual Progress -->
    <div class="ok-card">
      <div class="ok-card-header">
        <h2 class="ok-card-title">
          <TrendingUp :size="15" aria-hidden="true" />
          Cycle Pace vs Actual Progress
        </h2>
        <span :class="['ok-badge ok-tabular', paceDelta >= -5 ? 'ok-badge--success' : paceDelta >= -20 ? 'ok-badge--warning' : 'ok-badge--danger']">
          {{ paceDelta >= 0 ? `+${paceDelta}` : paceDelta }} pts vs pace
        </span>
      </div>
      <div class="ok-card-body">
        <div class="ok-chart-legend">
          <span class="ok-legend-item">
            <span class="ok-legend-swatch ok-legend-swatch--accent" />
            Actual ({{ actualPct }}%)
          </span>
          <span class="ok-legend-item">
            <span class="ok-legend-swatch ok-legend-swatch--dashed" />
            Expected pace ({{ elapsedPct }}%)
          </span>
        </div>
        <svg
          class="ok-analytics-svg"
          :viewBox="`0 0 ${chartW} ${chartH}`"
          role="img"
          aria-label="Cycle pace versus actual progress line chart"
        >
          <g v-for="t in yTicks" :key="t">
            <line
              :x1="padL"
              :y1="yPos(t)"
              :x2="chartW - padR"
              :y2="yPos(t)"
              stroke="var(--color-border-subtle, #e7e6f1)"
              :stroke-dasharray="t === 0 ? '' : '3 3'"
            />
            <text
              :x="padL - 8"
              :y="yPos(t) + 3.5"
              text-anchor="end"
              class="ok-svg-label ok-tabular"
            >
              {{ t }}%
            </text>
          </g>
          <polygon :points="actualArea" fill="var(--color-accent-subtle, rgba(107, 72, 232, 0.12))" />
          <polyline
            :points="expectedPolyline"
            fill="none"
            stroke="var(--color-text-muted, #60637b)"
            stroke-width="1.5"
            stroke-dasharray="5 4"
          />
          <polyline
            :points="actualPolyline"
            fill="none"
            stroke="var(--color-accent, #6b48e8)"
            stroke-width="2.25"
            stroke-linejoin="round"
            stroke-linecap="round"
          />
          <g v-for="(pt, idx) in pacePoints" :key="idx">
            <circle
              :cx="pt.x"
              :cy="pt.yActual"
              r="3.2"
              fill="var(--color-surface-raised, #ffffff)"
              stroke="var(--color-accent, #6b48e8)"
              stroke-width="2"
            >
              <title>{{ pt.label }}: {{ pt.actualPct }}% actual vs {{ pt.expectedPct }}% expected</title>
            </circle>
            <text
              :x="pt.x"
              :y="chartH - 8"
              text-anchor="middle"
              class="ok-svg-label"
            >
              {{ pt.label }}
            </text>
          </g>
        </svg>
      </div>
    </div>

    <!-- Confidence & Status Distribution -->
    <div class="ok-card">
      <div class="ok-card-header">
        <h2 class="ok-card-title">
          <BarChart3 :size="15" aria-hidden="true" />
          Confidence Distribution
        </h2>
        <span class="ok-badge ok-tabular">{{ confidence.total }} KRs</span>
      </div>
      <div class="ok-card-body ok-dist-body">
        <div class="ok-dist-bars">
          <div v-for="row in confRows" :key="row.key" class="ok-dist-row">
            <div class="ok-dist-meta">
              <span class="ok-dist-label">{{ row.label }} confidence</span>
              <span class="ok-dist-num ok-tabular">{{ row.count }} ({{ row.pct }}%)</span>
            </div>
            <svg class="ok-dist-svg" viewBox="0 0 280 12" role="img" :aria-label="`${row.label} confidence: ${row.count} key results`">
              <rect x="0" y="0" width="280" height="12" rx="3" fill="var(--color-surface-overlay, #eaeaf2)" />
              <rect
                x="0"
                y="0"
                :width="Math.max(0, Math.min(280, (row.pct / 100) * 280))"
                height="12"
                rx="3"
                :fill="row.fill"
              />
            </svg>
          </div>
        </div>

        <div class="ok-status-mix">
          <div class="ok-dist-meta" style="margin-bottom: 6px;">
            <span class="ok-dist-label">Pace Status Mix</span>
            <span class="ok-dist-num ok-tabular">{{ status.total }} total</span>
          </div>
          <div class="ok-stacked-bar" role="img" aria-label="Key Result status distribution stacked bar">
            <div
              v-for="seg in statusSegs"
              :key="seg.key"
              v-show="seg.count > 0"
              class="ok-stacked-seg"
              :style="{ width: `${seg.pct}%`, background: seg.fill }"
              :title="`${seg.label}: ${seg.count}`"
            />
          </div>
          <div class="ok-stacked-legend">
            <span v-for="seg in statusSegs" :key="seg.key" class="ok-legend-item ok-tabular">
              <span class="ok-legend-dot" :style="{ background: seg.fill }" />
              {{ seg.label }}: {{ seg.count }}
            </span>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
