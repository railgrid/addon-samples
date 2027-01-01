<script setup lang="ts">
import { computed, ref } from 'vue'
import { build90DayStrip, type DailyUptime, type UptimeBarSlot } from '../addon'

const props = withDefaults(
  defineProps<{
    componentName: string
    samples: readonly DailyUptime[]
    uptime30d: string
    uptime90d: string
    days?: number
  }>(),
  { days: 90 },
)

const slots = computed(() => build90DayStrip(props.samples, props.days))
const activeIndex = ref<number | null>(null)
const activeSlot = computed<UptimeBarSlot | null>(() =>
  activeIndex.value === null ? null : slots.value[activeIndex.value] ?? null,
)

const svgWidth = 540
const svgHeight = 28
const gap = 1.6
const barWidth = computed(() => (svgWidth - gap * (slots.value.length - 1)) / slots.value.length)

function barX(idx: number): number {
  return idx * (barWidth.value + gap)
}

function tooltipLeftPct(idx: number): number {
  const pct = ((idx + 0.5) / slots.value.length) * 100
  return Math.max(12, Math.min(88, pct))
}

function formatCaption(slot: UptimeBarSlot): string {
  if (slot.uptimePct === null) return `${slot.day} · No sample`
  const parts = [`${slot.day} · ${slot.uptimePct.toFixed(3)}%`]
  if (slot.downtimeMinutes > 0) parts.push(`${slot.downtimeMinutes}m down`)
  if (slot.incidentsCount > 0) parts.push(`${slot.incidentsCount} inc`)
  return parts.join(' · ')
}
</script>

<template>
  <div class="sp-strip-wrap">
    <div class="sp-strip-svg-shell" @mouseleave="activeIndex = null">
      <div
        v-if="activeSlot && activeIndex !== null"
        class="sp-strip-tooltip"
        :style="{ left: `${tooltipLeftPct(activeIndex)}%` }"
        role="tooltip"
      >
        <span class="sp-strip-tooltip__dot" :class="`sp-strip-tooltip__dot--${activeSlot.tone}`" aria-hidden="true" />
        <span class="sp-num">{{ formatCaption(activeSlot) }}</span>
      </div>
      <svg
        class="sp-strip-svg"
        :viewBox="`0 0 ${svgWidth} ${svgHeight}`"
        preserveAspectRatio="none"
        role="img"
        :aria-label="`${days}-day uptime strip for ${componentName}, ${uptime90d} average`"
      >
        <rect
          v-for="(slot, idx) in slots"
          :key="slot.day"
          :x="barX(idx)"
          :y="activeIndex === idx ? 0 : 2"
          :width="Math.max(1.5, barWidth)"
          :height="activeIndex === idx ? svgHeight : svgHeight - 4"
          rx="1.5"
          ry="1.5"
          class="sp-svg-bar"
          :class="[`sp-svg-bar--${slot.tone}`, { 'sp-svg-bar--active': activeIndex === idx }]"
          @mouseenter="activeIndex = idx"
          @focus="activeIndex = idx"
          @blur="activeIndex = null"
        >
          <title>{{ formatCaption(slot) }}</title>
        </rect>
      </svg>
    </div>
    <div class="sp-strip-legend">
      <span>{{ days }} days ago</span>
      <span class="sp-strip-hover sp-num">
        {{ activeSlot ? formatCaption(activeSlot) : `${uptime30d} (30d) · ${uptime90d} (90d)` }}
      </span>
      <span>Today</span>
    </div>
  </div>
</template>
