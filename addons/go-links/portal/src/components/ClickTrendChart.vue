<script setup lang="ts">
import { computed } from 'vue'
import type { DailyBucket } from '../addon'
import { formatShortDate, pluralize } from '../format'

const props = withDefaults(
  defineProps<{
    series: DailyBucket[]
    height?: number
  }>(),
  { height: 180 },
)

const width = 640
const padTop = 16
const padBottom = 10
const padSide = 8

const maxClicks = computed(() => Math.max(1, ...props.series.map(d => d.clicks)))
const totalClicks = computed(() => props.series.reduce((sum, d) => sum + d.clicks, 0))

const chartHeight = computed(() => Math.max(80, props.height - padTop - padBottom))

const bars = computed(() => {
  const count = props.series.length || 1
  const usableW = width - padSide * 2
  const slotW = usableW / count
  const barW = Math.max(4, Math.min(28, slotW * 0.62))
  return props.series.map((bucket, idx) => {
    const ratio = bucket.clicks / maxClicks.value
    const barH = bucket.clicks > 0 ? Math.max(4, ratio * chartHeight.value) : 2
    const x = padSide + idx * slotW + (slotW - barW) / 2
    const y = padTop + chartHeight.value - barH
    return {
      ...bucket,
      x,
      y,
      w: barW,
      h: barH,
      cx: x + barW / 2,
      label: `${formatShortDate(bucket.date)}: ${pluralize(bucket.clicks, 'click')}, ${pluralize(bucket.uniqueActors, 'unique actor')}`,
    }
  })
})

const areaPath = computed(() => {
  if (bars.value.length < 2) return ''
  const baseline = padTop + chartHeight.value
  const pts = bars.value.map(b => `${b.cx.toFixed(1)},${b.y.toFixed(1)}`)
  return `M ${bars.value[0].cx.toFixed(1)},${baseline} L ${pts.join(' L ')} L ${bars.value[bars.value.length - 1].cx.toFixed(1)},${baseline} Z`
})

const linePath = computed(() => {
  if (bars.value.length < 2) return ''
  return bars.value.map((b, i) => `${i === 0 ? 'M' : 'L'} ${b.cx.toFixed(1)},${b.y.toFixed(1)}`).join(' ')
})

const firstLabel = computed(() => (props.series.length ? formatShortDate(props.series[0].date) : ''))
const midLabel = computed(() =>
  props.series.length > 2 ? formatShortDate(props.series[Math.floor(props.series.length / 2)].date) : '',
)
const lastLabel = computed(() => (props.series.length ? formatShortDate(props.series[props.series.length - 1].date) : ''))
</script>

<template>
  <div v-if="!series.length" class="gl-muted" style="font-size: 13px; padding: 12px 0">
    No daily click data recorded yet.
  </div>
  <div v-else style="display: flex; flex-direction: column; gap: 6px">
    <svg
      class="gl-chart"
      :viewBox="`0 0 ${width} ${height}`"
      preserveAspectRatio="none"
      role="img"
      :aria-label="`Daily click trend showing ${pluralize(totalClicks, 'click')} across ${pluralize(series.length, 'day')}`"
    >
      <line
        :x1="padSide"
        :x2="width - padSide"
        :y1="padTop + chartHeight / 2"
        :y2="padTop + chartHeight / 2"
        stroke="var(--color-border-subtle, #e7e6f1)"
        stroke-dasharray="3 3"
      />
      <line
        :x1="padSide"
        :x2="width - padSide"
        :y1="padTop + chartHeight"
        :y2="padTop + chartHeight"
        stroke="var(--color-border-default, #dfdeeb)"
      />
      <path
        v-if="areaPath"
        :d="areaPath"
        fill="var(--color-accent-subtle, rgba(107, 72, 232, 0.1))"
      />
      <path
        v-if="linePath"
        :d="linePath"
        fill="none"
        stroke="var(--color-accent, #6b48e8)"
        stroke-width="1.5"
        stroke-opacity="0.45"
      />
      <rect
        v-for="bar in bars"
        :key="bar.date"
        :x="bar.x"
        :y="bar.y"
        :width="bar.w"
        :height="bar.h"
        rx="2"
        :fill="bar.clicks > 0 ? 'var(--color-accent, #6b48e8)' : 'var(--color-surface-overlay, #eaeaf2)'"
      >
        <title>{{ bar.label }}</title>
      </rect>
    </svg>
    <div class="gl-chart-labels">
      <span>{{ firstLabel }}</span>
      <span v-if="midLabel">{{ midLabel }}</span>
      <span>{{ lastLabel }}</span>
    </div>
  </div>
</template>
