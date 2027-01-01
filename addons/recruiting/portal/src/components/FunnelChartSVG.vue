<script setup lang="ts">
import { computed } from 'vue'
import { formatBpsPercent, stageLabel, type FunnelStep } from '../addon'

const props = defineProps<{
  steps: FunnelStep[]
}>()

const VIEW_W = 540
const ROW_H = 30
const GAP = 8
const LABEL_W = 76
const BAR_MAX_W = 286
const RIGHT_X = LABEL_W + BAR_MAX_W + 14

const totalH = computed(() => Math.max(40, props.steps.length * (ROW_H + GAP) - GAP + 6))

const rows = computed(() =>
  props.steps.map((step, idx) => {
    const pct = Math.max(0, Math.min(100, step.conversionBps / 100))
    const barW = step.reachedCount > 0 ? Math.max(8, (pct / 100) * BAR_MAX_W) : 0
    const isSuccess = step.stage === 'offer' || step.stage === 'hired'
    return {
      ...step,
      y: idx * (ROW_H + GAP) + 2,
      barW,
      fill: isSuccess ? 'var(--color-success, #067246)' : 'var(--color-accent, #6b48e8)',
      fillOpacity: isSuccess ? 0.9 : Math.max(0.45, 1 - idx * 0.11),
      label: stageLabel(step.stage),
      convText: formatBpsPercent(step.conversionBps),
      stepText: idx === 0 ? 'entry' : `↘ ${formatBpsPercent(step.stepConversionBps)}`,
      avgDaysText: step.currentCount > 0 ? `${step.avgDaysInStage ?? 0}d avg` : '—',
    }
  }),
)
</script>

<template>
  <div class="rc-svg-chart-wrap">
    <svg
      class="rc-svg-chart"
      :viewBox="`0 0 ${VIEW_W} ${totalH}`"
      role="img"
      aria-label="Stage conversion funnel chart"
    >
      <g v-for="row in rows" :key="row.stage" :transform="`translate(0, ${row.y})`">
        <text
          x="0"
          :y="ROW_H / 2 + 4"
          class="rc-svg-label"
        >{{ row.label }}</text>

        <rect
          :x="LABEL_W"
          y="4"
          :width="BAR_MAX_W"
          :height="ROW_H - 8"
          rx="3"
          class="rc-svg-track"
        />

        <rect
          v-if="row.barW > 0"
          :x="LABEL_W"
          y="4"
          :width="row.barW"
          :height="ROW_H - 8"
          rx="3"
          :style="{ fill: row.fill, fillOpacity: row.fillOpacity }"
        >
          <title>{{ row.label }}: {{ row.reachedCount }} reached ({{ row.convText }}), {{ row.currentCount }} currently in stage, {{ row.avgDaysText }}</title>
        </rect>

        <text
          v-if="row.barW > 88"
          :x="LABEL_W + 8"
          :y="ROW_H / 2 + 4"
          class="rc-svg-bar-num"
        >{{ row.reachedCount }} · {{ row.convText }}</text>

        <text
          :x="RIGHT_X"
          :y="ROW_H / 2 + 4"
          class="rc-svg-metric"
        >{{ row.barW <= 88 ? `${row.reachedCount} · ${row.convText}` : row.stepText }}</text>

        <text
          :x="VIEW_W - 2"
          :y="ROW_H / 2 + 4"
          text-anchor="end"
          class="rc-svg-muted"
        >{{ row.avgDaysText }}</text>
      </g>
    </svg>
  </div>
</template>
