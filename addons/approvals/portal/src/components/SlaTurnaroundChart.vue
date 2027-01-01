<script setup lang="ts">
import { computed } from 'vue'
import { formatCategory, formatCents, type CategoryBreakdown, type SLABucket } from '../addon'

const props = defineProps<{
  buckets: SLABucket[]
  categories: CategoryBreakdown[]
  slaMetRatePct: number
  avgTurnaroundHours: number
  slaMetCount: number
  slaMissedCount: number
}>()

const bucketRows = computed(() =>
  props.buckets.length > 0
    ? props.buckets
    : [
        { label: '<4h', resolvedCount: 0, pendingCount: 0, breachedCount: 0 },
        { label: '4-12h', resolvedCount: 0, pendingCount: 0, breachedCount: 0 },
        { label: '12-24h', resolvedCount: 0, pendingCount: 0, breachedCount: 0 },
        { label: '24-48h', resolvedCount: 0, pendingCount: 0, breachedCount: 0 },
        { label: '>48h', resolvedCount: 0, pendingCount: 0, breachedCount: 0 },
      ],
)

const chartWidth = 440
const chartHeight = 166
const padLeft = 30
const padRight = 24
const padTop = 18
const padBottom = 30
const plotW = chartWidth - padLeft - padRight
const plotH = chartHeight - padTop - padBottom

const maxStack = computed(() => {
  let max = 2
  for (const b of bucketRows.value) {
    const sum = b.resolvedCount + b.pendingCount
    if (sum > max) max = sum
  }
  return Math.ceil(max)
})

const yTicks = computed(() => {
  const m = maxStack.value
  const mid = Math.round(m / 2)
  return [...new Set([0, mid, m])]
})

function yPos(val: number): number {
  return padTop + plotH - (val / Math.max(maxStack.value, 1)) * plotH
}

const bars = computed(() => {
  const n = bucketRows.value.length
  const slotW = plotW / Math.max(n, 1)
  const barW = Math.min(42, slotW * 0.56)
  return bucketRows.value.map((b, i) => {
    const cx = padLeft + i * slotW + slotW / 2
    const x = cx - barW / 2
    const onTrackPending = Math.max(b.pendingCount - b.breachedCount, 0)
    const resolvedH = (b.resolvedCount / Math.max(maxStack.value, 1)) * plotH
    const onTrackH = (onTrackPending / Math.max(maxStack.value, 1)) * plotH
    const breachedH = (b.breachedCount / Math.max(maxStack.value, 1)) * plotH

    const resolvedY = padTop + plotH - resolvedH
    const onTrackY = resolvedY - onTrackH
    const breachedY = onTrackY - breachedH
    const total = b.resolvedCount + b.pendingCount
    const anchor = i === n - 1 ? 'end' : i === 0 ? 'start' : 'middle'
    const labelX = i === n - 1 ? Math.min(cx + barW / 2, chartWidth - 6) : i === 0 ? Math.max(cx - barW / 2, padLeft) : cx

    return {
      ...b,
      cx,
      x,
      barW,
      resolvedY,
      resolvedH,
      onTrackY,
      onTrackH,
      breachedY,
      breachedH,
      total,
      anchor,
      labelX,
      tooltip: `${b.label}: ${b.resolvedCount} resolved, ${onTrackPending} on-track pending, ${b.breachedCount} breached`,
    }
  })
})

const activeCategories = computed(() =>
  props.categories.filter(c => c.count > 0 || c.approvedCents > 0),
)

const maxCatCount = computed(() => {
  let max = 1
  for (const c of activeCategories.value) {
    if (c.count > max) max = c.count
  }
  return max
})
</script>

<template>
  <div class="ap-analytics-grid">
    <section class="ap-card">
      <div class="ap-card-header">
        <div class="ap-card-title-group">
          <h2 class="ap-card-title">SLA Turnaround Distribution</h2>
          <p class="ap-card-desc">Resolved duration &amp; active queue age across SLA windows.</p>
        </div>
        <div class="ap-card-actions">
          <span
            class="ap-pill"
            :class="slaMetRatePct >= 80 ? 'ap-pill--success' : slaMetRatePct >= 50 ? 'ap-pill--warning' : 'ap-pill--danger'"
          >
            {{ slaMetRatePct }}% SLA Met
          </span>
        </div>
      </div>

      <div class="ap-card-body">
        <div class="ap-chart-legend">
          <span class="ap-chart-legend__item">
            <span class="ap-chart-dot ap-chart-dot--success" aria-hidden="true" />
            Resolved ({{ slaMetCount }})
          </span>
          <span class="ap-chart-legend__item">
            <span class="ap-chart-dot ap-chart-dot--sky" aria-hidden="true" />
            On-track pending
          </span>
          <span class="ap-chart-legend__item">
            <span class="ap-chart-dot ap-chart-dot--danger" aria-hidden="true" />
            Breached ({{ slaMissedCount }})
          </span>
          <span class="ap-chart-legend__meta">Avg {{ avgTurnaroundHours.toFixed(1) }}h</span>
        </div>

        <svg
          class="ap-svg-chart"
          :viewBox="`0 0 ${chartWidth} ${chartHeight}`"
          role="img"
          :aria-label="`SLA turnaround distribution chart. ${slaMetRatePct}% SLA met rate, average ${avgTurnaroundHours.toFixed(1)} hours.`"
        >
          <title>SLA Turnaround Distribution</title>
          <g v-for="tick in yTicks" :key="tick">
            <line
              :x1="padLeft"
              :x2="chartWidth - padRight"
              :y1="yPos(tick)"
              :y2="yPos(tick)"
              class="ap-svg-grid"
            />
            <text
              :x="padLeft - 6"
              :y="yPos(tick) + 3.5"
              text-anchor="end"
              class="ap-svg-axis"
            >
              {{ tick }}
            </text>
          </g>

          <g v-for="bar in bars" :key="bar.label">
            <title>{{ bar.tooltip }}</title>
            <rect
              v-if="bar.resolvedH > 0"
              :x="bar.x"
              :y="bar.resolvedY"
              :width="bar.barW"
              :height="bar.resolvedH"
              rx="2"
              class="ap-svg-bar--success"
            />
            <rect
              v-if="bar.onTrackH > 0"
              :x="bar.x"
              :y="bar.onTrackY"
              :width="bar.barW"
              :height="bar.onTrackH"
              rx="2"
              class="ap-svg-bar--sky"
            />
            <rect
              v-if="bar.breachedH > 0"
              :x="bar.x"
              :y="bar.breachedY"
              :width="bar.barW"
              :height="bar.breachedH"
              rx="2"
              class="ap-svg-bar--danger"
            />
            <text
              v-if="bar.total > 0"
              :x="bar.cx"
              :y="Math.max(bar.breachedY - 5, 11)"
              text-anchor="middle"
              class="ap-svg-val"
            >
              {{ bar.total }}
            </text>
            <text
              :x="bar.labelX"
              :y="chartHeight - 10"
              :text-anchor="bar.anchor"
              class="ap-svg-axis"
            >
              {{ bar.label }}
            </text>
          </g>
        </svg>
      </div>
    </section>

    <section class="ap-card">
      <div class="ap-card-header">
        <div class="ap-card-title-group">
          <h2 class="ap-card-title">Category Volume &amp; Spend</h2>
          <p class="ap-card-desc">Approved value and turnaround pace by request category.</p>
        </div>
      </div>

      <div class="ap-card-body ap-cat-list">
        <p v-if="activeCategories.length === 0" class="ap-muted" style="margin: 0; font-size: 13px;">
          Category breakdowns appear once requests exist in this workspace.
        </p>
        <div v-for="cat in activeCategories" :key="cat.category" class="ap-cat-row">
          <div class="ap-cat-row__top">
            <span class="ap-cat-row__name">{{ formatCategory(cat.category) }}</span>
            <span class="ap-cat-row__stats">
              <strong>{{ cat.count }}</strong> req<template v-if="cat.pendingCount > 0"> · {{ cat.pendingCount }} pending</template>
              <template v-if="cat.approvedCents > 0"> · {{ formatCents(cat.approvedCents, 'USD') }}</template>
            </span>
          </div>
          <div class="ap-cat-track" aria-hidden="true">
            <div
              class="ap-cat-fill"
              :style="{ width: `${Math.max(6, Math.round((cat.count / maxCatCount) * 100))}%` }"
            />
          </div>
          <div v-if="cat.avgHours > 0 || cat.avgSLAHours > 0" class="ap-cat-row__sub">
            <span>{{ cat.avgHours > 0 ? `Avg ${cat.avgHours.toFixed(1)}h` : 'No resolved yet' }}</span>
            <span v-if="cat.avgSLAHours > 0">Target {{ cat.avgSLAHours.toFixed(0) }}h SLA</span>
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
