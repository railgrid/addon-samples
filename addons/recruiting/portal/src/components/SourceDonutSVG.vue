<script setup lang="ts">
import { computed } from 'vue'
import { formatBpsPercent, sourceLabel, type SourceCount } from '../addon'

const props = defineProps<{
  sources: SourceCount[]
}>()

const PALETTE = [
  'var(--color-accent, #6b48e8)',
  'var(--color-success, #067246)',
  'var(--addon-tint-sky, #0284c7)',
  'var(--color-warning, #8f5500)',
  'var(--color-text-muted, #60637b)',
]

const total = computed(() => props.sources.reduce((s, x) => s + x.count, 0))

const RADIUS = 42
const STROKE = 14
const CIRC = 2 * Math.PI * RADIUS

const segments = computed(() => {
  if (total.value <= 0) return []
  let offset = 0
  return props.sources.map((src, idx) => {
    const frac = src.count / total.value
    const len = frac * CIRC
    const seg = {
      ...src,
      label: sourceLabel(src.source),
      color: PALETTE[idx % PALETTE.length],
      dasharray: `${Math.max(2, len - 2)} ${CIRC}`,
      dashoffset: -offset,
      pct: formatBpsPercent(src.shareBps),
    }
    offset += len
    return seg
  })
})
</script>

<template>
  <div v-if="sources.length" class="rc-donut-layout">
    <svg viewBox="0 0 112 112" class="rc-donut-svg" role="img" aria-label="Candidate source breakdown donut chart">
      <circle cx="56" cy="56" :r="RADIUS" fill="none" class="rc-donut-track" :stroke-width="STROKE" />
      <circle
        v-for="seg in segments"
        :key="seg.source"
        cx="56"
        cy="56"
        :r="RADIUS"
        fill="none"
        :stroke="seg.color"
        :stroke-width="STROKE"
        :stroke-dasharray="seg.dasharray"
        :stroke-dashoffset="seg.dashoffset"
        transform="rotate(-90 56 56)"
      >
        <title>{{ seg.label }}: {{ seg.count }} ({{ seg.pct }})</title>
      </circle>
      <text x="56" y="54" text-anchor="middle" class="rc-donut-total">{{ total }}</text>
      <text x="56" y="69" text-anchor="middle" class="rc-donut-sub">candidates</text>
    </svg>

    <ul class="rc-donut-legend">
      <li v-for="seg in segments" :key="seg.source" class="rc-donut-legend-row">
        <span class="rc-donut-swatch" :style="{ background: seg.color }" />
        <span class="rc-donut-name">{{ seg.label }}</span>
        <span class="rc-donut-val">{{ seg.count }} · {{ seg.pct }}</span>
      </li>
    </ul>
  </div>
  <p v-else class="rc-cell-sub">No candidates tracked yet.</p>
</template>
