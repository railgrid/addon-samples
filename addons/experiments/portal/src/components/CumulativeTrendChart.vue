<script setup lang="ts">
import { computed, ref } from 'vue'
import { formatCount, formatPValue, formatPct, formatSignedPct, type CumulativePoint, type DailyPoint } from '../addon'

const props = defineProps<{
  cumulativeTrend: CumulativePoint[]
  dailyTrend: DailyPoint[]
  controlKey: string
  confidenceLevel: number
}>()

type ChartMode = 'cumulative' | 'pvalue' | 'daily'
const mode = ref<ChartMode>('cumulative')
const hoveredDay = ref<string | null>(null)

const palette = [
  'var(--color-text-muted, #60637b)',
  'var(--color-accent, #6b48e8)',
  'var(--color-success, #067246)',
  'var(--color-warning, #8f5500)',
  'var(--color-danger, #b22a32)',
]

const svgW = 960
const svgH = 220
const padLeft = 48
const padRight = 24
const padTop = 18
const padBottom = 28
const innerW = svgW - padLeft - padRight
const innerH = svgH - padTop - padBottom

const days = computed(() => {
  const s = new Set<string>()
  const src = mode.value === 'daily' ? props.dailyTrend : props.cumulativeTrend
  for (const pt of src) s.add(pt.day)
  return [...s].sort()
})

const variantKeys = computed(() => {
  const keys = new Set<string>()
  const src = mode.value === 'daily' ? props.dailyTrend : props.cumulativeTrend
  for (const pt of src) keys.add(pt.variantKey)
  const list = [...keys]
  if (mode.value === 'pvalue') {
    return list.filter(k => k !== props.controlKey)
  }
  // Keep control first for consistent muted-baseline color.
  return list.sort((a, b) => (a === props.controlKey ? -1 : b === props.controlKey ? 1 : a.localeCompare(b)))
})

const alpha = computed(() => 1 - (props.confidenceLevel || 0.95))

const maxY = computed(() => {
  if (mode.value === 'pvalue') return 1.0
  let max = 10
  if (mode.value === 'daily') {
    for (const pt of props.dailyTrend) {
      if (pt.conversionRatePct > max) max = pt.conversionRatePct
    }
  } else {
    for (const pt of props.cumulativeTrend) {
      if (pt.cumulativeRatePct > max) max = pt.cumulativeRatePct
    }
  }
  return Math.min(100, Math.ceil(max * 1.18))
})

const yTicks = computed(() => {
  if (mode.value === 'pvalue') return [0, 0.25, 0.5, 0.75, 1.0]
  const m = maxY.value
  return [0, m * 0.25, m * 0.5, m * 0.75, m]
})

function xForIndex(i: number): number {
  const n = days.value.length
  if (n <= 1) return padLeft + innerW / 2
  return padLeft + (i / (n - 1)) * innerW
}

function yForValue(v: number): number {
  const m = maxY.value || 1
  const clamped = Math.max(0, Math.min(m, v))
  return padTop + innerH - (clamped / m) * innerH
}

function colorForVariant(key: string, idx: number): string {
  if (mode.value !== 'pvalue' && key === props.controlKey) return palette[0]
  const offset = mode.value === 'pvalue' ? idx + 1 : idx
  return palette[offset % palette.length]
}

interface PlottedPoint {
  day: string
  x: number
  y: number
  value: number
  exposures: number
  conversions: number
  liftPct?: number
  pValue?: number
}

const series = computed(() => {
  const dayList = days.value
  if (!dayList.length) return []

  return variantKeys.value.map((key, idx) => {
    const color = colorForVariant(key, idx)
    const pts: PlottedPoint[] = []
    if (mode.value === 'daily') {
      const byDay = new Map(props.dailyTrend.filter(p => p.variantKey === key).map(p => [p.day, p]))
      dayList.forEach((d, i) => {
        const pt = byDay.get(d)
        if (!pt) return
        pts.push({
          day: d,
          x: xForIndex(i),
          y: yForValue(pt.conversionRatePct),
          value: pt.conversionRatePct,
          exposures: pt.exposures,
          conversions: pt.conversions,
        })
      })
    } else {
      const byDay = new Map(props.cumulativeTrend.filter(p => p.variantKey === key).map(p => [p.day, p]))
      dayList.forEach((d, i) => {
        const pt = byDay.get(d)
        if (!pt) return
        const val = mode.value === 'pvalue' ? pt.pValue : pt.cumulativeRatePct
        pts.push({
          day: d,
          x: xForIndex(i),
          y: yForValue(val),
          value: val,
          exposures: pt.cumulativeExposures,
          conversions: pt.cumulativeConversions,
          liftPct: pt.relativeLiftPct,
          pValue: pt.pValue,
        })
      })
    }
    return {
      key,
      color,
      dashed: mode.value !== 'pvalue' && key === props.controlKey,
      polyline: pts.map(p => `${p.x.toFixed(1)},${p.y.toFixed(1)}`).join(' '),
      points: pts,
    }
  })
})

const xAxisLabels = computed(() => {
  const list = days.value
  if (list.length <= 5) {
    return list.map((day, idx) => ({ day, x: xForIndex(idx) }))
  }
  const step = Math.ceil((list.length - 1) / 4)
  const out: Array<{ day: string; x: number }> = []
  for (let i = 0; i < list.length; i += step) {
    out.push({ day: list[i], x: xForIndex(i) })
  }
  const lastIdx = list.length - 1
  if (out[out.length - 1]?.day !== list[lastIdx]) {
    out.push({ day: list[lastIdx], x: xForIndex(lastIdx) })
  }
  return out
})

const hoveredIndex = computed(() => (hoveredDay.value ? days.value.indexOf(hoveredDay.value) : -1))
const hoveredSummary = computed(() => {
  if (!hoveredDay.value) return []
  return series.value
    .map(s => {
      const pt = s.points.find(p => p.day === hoveredDay.value)
      return pt ? { key: s.key, color: s.color, ...pt } : null
    })
    .filter((v): v is NonNullable<typeof v> => v !== null)
})
</script>

<template>
  <div class="xp-trend">
    <div class="xp-card-header">
      <div>
        <h2 class="xp-card-title">Sequential &amp; Conversion Trend</h2>
        <p class="xp-card-desc">
          {{
            mode === 'cumulative'
              ? 'Cumulative conversion rate stabilization across Control vs Treatment arms.'
              : mode === 'pvalue'
                ? `Sequential two-sided p-value convergence against α = ${alpha.toFixed(2)} significance threshold.`
                : 'Daily conversion rate per variant from workspace rollups.'
          }}
        </p>
      </div>
      <div class="xp-actions">
        <div class="xp-seg-group" role="tablist" aria-label="Trend chart mode">
          <button
            type="button"
            role="tab"
            class="xp-seg-btn"
            :class="{ 'is-active': mode === 'cumulative' }"
            :aria-selected="mode === 'cumulative'"
            @click="mode = 'cumulative'"
          >
            Cumulative Rate
          </button>
          <button
            type="button"
            role="tab"
            class="xp-seg-btn"
            :class="{ 'is-active': mode === 'pvalue' }"
            :aria-selected="mode === 'pvalue'"
            @click="mode = 'pvalue'"
          >
            Sequential p-value
          </button>
          <button
            type="button"
            role="tab"
            class="xp-seg-btn"
            :class="{ 'is-active': mode === 'daily' }"
            :aria-selected="mode === 'daily'"
            @click="mode = 'daily'"
          >
            Daily Rate
          </button>
        </div>
      </div>
    </div>

    <div class="xp-legend">
      <span v-for="s in series" :key="s.key" class="xp-legend-item">
        <span class="xp-legend-dot" :style="{ background: s.color }" />
        <span>{{ s.key }}{{ s.key === controlKey ? ' (control)' : '' }}</span>
      </span>
      <span v-if="mode === 'pvalue'" class="xp-legend-item">
        <span class="xp-legend-dash" />
        <span>α = {{ alpha.toFixed(2) }} significance threshold</span>
      </span>
    </div>

    <div v-if="!series.length || !days.length" class="xp-empty">
      <p class="xp-subtitle">No rollup series yet. Record exposures and conversions to populate sequential trends.</p>
    </div>

    <div v-else class="xp-trend-stage" @mouseleave="hoveredDay = null">
      <svg
        :viewBox="`0 0 ${svgW} ${svgH}`"
        class="xp-chart-svg"
        role="img"
        :aria-label="
          mode === 'pvalue'
            ? `Sequential p-value convergence across ${days.length} days for ${series.length} treatment arm(s) against alpha ${alpha.toFixed(2)}`
            : `${mode === 'daily' ? 'Daily' : 'Cumulative'} conversion rate trend across ${days.length} days for ${series.length} variants`
        "
      >
        <!-- Horizontal gridlines & Y ticks -->
        <g v-for="t in yTicks" :key="t">
          <line
            :x1="padLeft"
            :y1="yForValue(t)"
            :x2="svgW - padRight"
            :y2="yForValue(t)"
            stroke="var(--color-border-subtle, #e7e6f1)"
            stroke-width="1"
          />
          <text
            :x="padLeft - 8"
            :y="yForValue(t) + 3"
            text-anchor="end"
            font-size="10"
            fill="var(--color-text-muted, #60637b)"
          >
            {{ mode === 'pvalue' ? t.toFixed(2) : `${Math.round(t)}%` }}
          </text>
        </g>

        <!-- Alpha threshold line in p-value mode -->
        <line
          v-if="mode === 'pvalue'"
          :x1="padLeft"
          :y1="yForValue(alpha)"
          :x2="svgW - padRight"
          :y2="yForValue(alpha)"
          stroke="var(--color-success, #067246)"
          stroke-width="1.4"
          stroke-dasharray="5 3"
        />

        <!-- Hover vertical guide -->
        <line
          v-if="hoveredIndex >= 0"
          :x1="xForIndex(hoveredIndex)"
          :y1="padTop"
          :x2="xForIndex(hoveredIndex)"
          :y2="padTop + innerH"
          stroke="var(--color-border-default, #dfdeeb)"
          stroke-width="1.25"
        />

        <!-- Series lines & points -->
        <g v-for="s in series" :key="s.key">
          <polyline
            fill="none"
            :stroke="s.color"
            stroke-width="2.2"
            stroke-linejoin="round"
            stroke-linecap="round"
            :stroke-dasharray="s.dashed ? '5 3' : undefined"
            :points="s.polyline"
          />
          <circle
            v-for="pt in s.points"
            :key="`${s.key}-${pt.day}`"
            :cx="pt.x"
            :cy="pt.y"
            :r="hoveredDay === pt.day ? 5 : 3.2"
            :fill="s.color"
            stroke="var(--color-surface-raised, #ffffff)"
            stroke-width="1.5"
          />
        </g>

        <!-- X-axis date ticks -->
        <text
          v-for="lbl in xAxisLabels"
          :key="lbl.day"
          :x="lbl.x"
          :y="svgH - 6"
          text-anchor="middle"
          font-size="10"
          fill="var(--color-text-muted, #60637b)"
        >
          {{ lbl.day.slice(5) }}
        </text>

        <!-- Invisible hover hit columns per day -->
        <rect
          v-for="(d, idx) in days"
          :key="`hit-${d}`"
          :x="days.length === 1 ? padLeft : Math.max(padLeft, xForIndex(idx) - innerW / Math.max(2, days.length * 2))"
          :y="padTop"
          :width="days.length === 1 ? innerW : innerW / Math.max(1, days.length - 1)"
          :height="innerH"
          fill="transparent"
          style="cursor: crosshair;"
          @mouseenter="hoveredDay = d"
        />
      </svg>

      <!-- Interactive Hover Tooltip Bar -->
      <div v-if="hoveredDay && hoveredSummary.length" class="xp-trend-tooltip">
        <span class="xp-meta-code"><strong>{{ hoveredDay }}</strong></span>
        <span v-for="item in hoveredSummary" :key="item.key" class="xp-trend-tooltip-item xp-tabular">
          <span class="xp-legend-dot" :style="{ background: item.color }" />
          <strong>{{ item.key }}:</strong>
          <template v-if="mode === 'pvalue'">
            p = {{ formatPValue(item.value) }}
            <span v-if="item.liftPct !== undefined">({{ formatSignedPct(item.liftPct, 1) }})</span>
          </template>
          <template v-else>
            {{ formatPct(item.value, 2) }} ({{ formatCount(item.conversions) }}/{{ formatCount(item.exposures) }})
          </template>
        </span>
      </div>
    </div>
  </div>
</template>
