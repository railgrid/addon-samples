<script setup lang="ts">
import { CalendarClock, X } from 'lucide-vue-next'
import { computed } from 'vue'
import { formatCents, formatCompactCurrency, pluralize, type RenewalBucket } from '../addon'

const props = withDefaults(defineProps<{
  buckets: RenewalBucket[]
  acvAtRiskCents?: number
  autoRenewCount?: number
  manualRenewCount?: number
  selectedKey?: string
  interactive?: boolean
  title?: string
}>(), {
  acvAtRiskCents: 0,
  autoRenewCount: 0,
  manualRenewCount: 0,
  selectedKey: '',
  interactive: true,
  title: 'Renewal Calendar & ACV at Risk',
})

const emit = defineEmits<{
  'select-bucket': [key: string]
}>()

const chartWidth = 640
const chartHeight = 188
const padLeft = 18
const padRight = 18
const padTop = 30
const padBottom = 36
const plotWidth = chartWidth - padLeft - padRight
const plotHeight = chartHeight - padTop - padBottom

const maxValue = computed(() => {
  const vals = props.buckets.map(b => b.valueCents)
  const m = Math.max(0, ...vals)
  return m > 0 ? m : 100
})

const hasAnyData = computed(() => props.buckets.some(b => b.count > 0))

const bars = computed(() => {
  const list = props.buckets
  if (!list.length) return []
  const slotWidth = plotWidth / list.length
  const barWidth = Math.min(54, Math.max(24, slotWidth - 20))
  return list.map((b, idx) => {
    const ratio = b.valueCents > 0 ? b.valueCents / maxValue.value : 0
    const rawH = b.count > 0 ? Math.max(10, Math.round(ratio * plotHeight)) : 3
    const x = Math.round(padLeft + idx * slotWidth + (slotWidth - barWidth) / 2)
    const y = padTop + plotHeight - rawH
    const cx = Math.round(x + barWidth / 2)
    const active = props.selectedKey === b.key
    return {
      ...b,
      x,
      y,
      cx,
      width: barWidth,
      height: rawH,
      active,
      valueLabel: b.valueCents > 0 ? formatCompactCurrency(b.valueCents, 'USD') : b.count > 0 ? '$0' : '',
      toneClass:
        b.count === 0
          ? 'is-empty'
          : b.risk === 'expired' || b.risk === 'urgent'
            ? 'is-danger'
            : b.risk === 'upcoming'
              ? 'is-warning'
              : 'is-sky',
    }
  })
})

const selectedBucket = computed(() => props.buckets.find(b => b.key === props.selectedKey) ?? null)

function toggleBucket(key: string): void {
  if (!props.interactive) return
  emit('select-bucket', props.selectedKey === key ? '' : key)
}
</script>

<template>
  <section class="ct-card ct-chart-card" aria-label="Renewal Calendar and ACV at Risk">
    <div class="ct-card-header">
      <div class="ct-title-row">
        <CalendarClock :size="15" class="ct-icon-accent" aria-hidden="true" />
        <h2 class="ct-card-title">{{ title }}</h2>
        <span class="ct-pill ct-pill--warning ct-tabular">
          ACV at Risk (&le;90d): {{ formatCents(acvAtRiskCents, 'USD') }}
        </span>
      </div>
      <div class="ct-chart-legend">
        <span class="ct-legend-item">
          <span class="ct-legend-swatch ct-legend-swatch--danger" aria-hidden="true" />
          Overdue / &le;30d
        </span>
        <span class="ct-legend-item">
          <span class="ct-legend-swatch ct-legend-swatch--warning" aria-hidden="true" />
          31–90d
        </span>
        <span class="ct-legend-item">
          <span class="ct-legend-swatch ct-legend-swatch--sky" aria-hidden="true" />
          Scheduled
        </span>
        <span class="ct-legend-sep ct-tabular">
          Auto-renew: <strong>{{ autoRenewCount }}</strong> &middot; Manual: <strong>{{ manualRenewCount }}</strong>
        </span>
      </div>
    </div>

    <div v-if="selectedBucket" class="ct-chart-filter-bar">
      <span class="ct-tabular">
        Filtering window <strong>{{ selectedBucket.label }}</strong>:
        {{ pluralize(selectedBucket.count, 'agreement') }} &middot; {{ formatCents(selectedBucket.valueCents, 'USD') }}
        ({{ selectedBucket.autoRenewCount }} auto-renew)
      </span>
      <button type="button" class="k-btn k-btn--ghost ct-btn-xs" @click="emit('select-bucket', '')">
        <X :size="12" aria-hidden="true" />
        Clear window
      </button>
    </div>

    <div class="ct-chart-wrap">
      <svg
        class="ct-renewal-svg"
        :viewBox="`0 0 ${chartWidth} ${chartHeight}`"
        role="img"
        :aria-label="`Renewal ACV distribution across ${buckets.length} time windows`"
      >
        <!-- Subtle horizontal reference rules -->
        <line
          v-for="frac in [0, 0.5, 1]"
          :key="frac"
          class="ct-chart-gridline"
          :x1="padLeft"
          :x2="chartWidth - padRight"
          :y1="padTop + Math.round(plotHeight * frac)"
          :y2="padTop + Math.round(plotHeight * frac)"
        />

        <!-- Bars -->
        <g
          v-for="bar in bars"
          :key="bar.key"
          class="ct-chart-bar-group"
          :class="[bar.toneClass, { 'is-active': bar.active, 'is-interactive': interactive && bar.count > 0 }]"
          :tabindex="interactive && bar.count > 0 ? 0 : -1"
          :role="interactive && bar.count > 0 ? 'button' : undefined"
          :aria-pressed="interactive && bar.count > 0 ? bar.active : undefined"
          :aria-label="`${bar.label}: ${pluralize(bar.count, 'agreement')}, ${formatCents(bar.valueCents, 'USD')}`"
          @click="bar.count > 0 && toggleBucket(bar.key)"
          @keydown.enter.prevent="bar.count > 0 && toggleBucket(bar.key)"
          @keydown.space.prevent="bar.count > 0 && toggleBucket(bar.key)"
        >
          <title>{{ bar.label }} — {{ pluralize(bar.count, 'agreement') }} ({{ formatCents(bar.valueCents, 'USD') }}, {{ bar.autoRenewCount }} auto-renew)</title>
          <rect
            v-if="bar.active"
            class="ct-chart-bar-halo"
            :x="bar.x - 4"
            :y="padTop - 6"
            :width="bar.width + 8"
            :height="plotHeight + 12"
            rx="4"
          />
          <rect
            class="ct-chart-bar"
            :x="bar.x"
            :y="bar.y"
            :width="bar.width"
            :height="bar.height"
            rx="3"
          />
          <text
            v-if="bar.valueLabel"
            class="ct-chart-value"
            :x="bar.cx"
            :y="Math.max(14, bar.y - 7)"
            text-anchor="middle"
          >
            {{ bar.valueLabel }}
          </text>
          <text
            class="ct-chart-label"
            :x="bar.cx"
            :y="chartHeight - 16"
            text-anchor="middle"
          >
            {{ bar.label }}
          </text>
          <text
            class="ct-chart-count"
            :x="bar.cx"
            :y="chartHeight - 3"
            text-anchor="middle"
          >
            {{ bar.count > 0 ? pluralize(bar.count, 'agr', 'agrs') : '—' }}
          </text>
        </g>
      </svg>
    </div>

    <div v-if="!hasAnyData" class="ct-subtitle" style="margin: 0">
      No active agreements have expirations within the next 6 months.
    </div>
  </section>
</template>
