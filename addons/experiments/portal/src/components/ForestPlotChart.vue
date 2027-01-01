<script setup lang="ts">
import { computed } from 'vue'
import { formatPValue, formatPct, formatSignedPct, type MetricPulseResult } from '../addon'

const props = defineProps<{
  metrics: MetricPulseResult[]
  confidenceLevel: number
}>()

interface ForestRow {
  id: string
  metricName: string
  metricRef: string
  role: 'primary' | 'guardrail' | 'secondary'
  direction: 'higher_is_better' | 'lower_is_better'
  variantKey: string
  variantName: string
  controlRatePct: number
  treatRatePct: number
  relativeLiftPct: number
  ciLower: number
  ciUpper: number
  pValue: number
  observedPower: number
  significant: boolean
  outcome: 'win' | 'regression' | 'neutral'
}

const rows = computed<ForestRow[]>(() => {
  const out: ForestRow[] = []
  for (const m of props.metrics) {
    for (const v of m.variants) {
      out.push({
        id: `${m.metricRef}:${v.variantKey}`,
        metricName: m.displayName || m.metricRef,
        metricRef: m.metricRef,
        role: m.role,
        direction: m.direction,
        variantKey: v.variantKey,
        variantName: v.variantName,
        controlRatePct: v.controlRatePct,
        treatRatePct: v.treatRatePct,
        relativeLiftPct: v.relativeLiftPct,
        ciLower: v.ciLower,
        ciUpper: v.ciUpper,
        pValue: v.pValue,
        observedPower: v.observedPower,
        significant: v.significant,
        outcome: v.outcome,
      })
    }
  }
  return out
})

// Symmetric domain around 0% so the vertical 0% baseline is always centered and legible.
const maxAbsPct = computed(() => {
  let bound = 15
  for (const r of rows.value) {
    bound = Math.max(
      bound,
      Math.abs(r.relativeLiftPct),
      Math.abs(r.ciLower),
      Math.abs(r.ciUpper),
    )
  }
  const padded = bound * 1.18
  if (padded <= 20) return 20
  if (padded <= 40) return 40
  if (padded <= 60) return 60
  if (padded <= 100) return 100
  return Math.ceil(padded / 25) * 25
})

const ticks = computed(() => {
  const m = maxAbsPct.value
  return [-m, -m / 2, 0, m / 2, m]
})

const svgW = 420
const padX = 24
const plotW = svgW - padX * 2

function xOf(pct: number): number {
  const m = maxAbsPct.value
  const clamped = Math.max(-m, Math.min(m, pct))
  return padX + ((clamped + m) / (2 * m)) * plotW
}

function outcomeColor(outcome: ForestRow['outcome']): string {
  if (outcome === 'win') return 'var(--color-success, #067246)'
  if (outcome === 'regression') return 'var(--color-danger, #b22a32)'
  return 'var(--color-text-muted, #60637b)'
}

function outcomeBadgeClass(outcome: ForestRow['outcome']): string {
  if (outcome === 'win') return 'xp-pill--success'
  if (outcome === 'regression') return 'xp-pill--danger'
  return ''
}

function outcomeLabel(outcome: ForestRow['outcome']): string {
  if (outcome === 'win') return 'Win'
  if (outcome === 'regression') return 'Regression'
  return 'Neutral'
}

const confPct = computed(() => Math.round((props.confidenceLevel || 0.95) * 100))
</script>

<template>
  <div class="xp-forest" role="region" aria-label="Confidence interval forest plot">
    <div v-if="!rows.length" class="xp-empty">
      <p class="xp-subtitle">Record exposures and conversions to visualize 95% confidence interval forest plots.</p>
    </div>
    <template v-else>
      <div class="xp-forest-head">
        <div class="xp-forest-col-label">Metric / Arm</div>
        <div class="xp-forest-col-plot">
          <svg :viewBox="`0 0 ${svgW} 24`" class="xp-forest-axis-svg" aria-hidden="true">
            <line :x1="padX" y1="20" :x2="svgW - padX" y2="20" stroke="var(--color-border-default, #dfdeeb)" stroke-width="1" />
            <g v-for="t in ticks" :key="t">
              <line :x1="xOf(t)" y1="16" :x2="xOf(t)" y2="22" stroke="var(--color-border-default, #dfdeeb)" stroke-width="1" />
              <text
                :x="xOf(t)"
                y="12"
                text-anchor="middle"
                font-size="10"
                :font-weight="t === 0 ? '600' : '400'"
                :fill="t === 0 ? 'var(--color-text-primary, #14152a)' : 'var(--color-text-muted, #60637b)'"
              >
                {{ t === 0 ? '0%' : `${t > 0 ? '+' : ''}${Math.round(t)}%` }}
              </text>
            </g>
          </svg>
        </div>
        <div class="xp-forest-col-num">Rel. Lift</div>
        <div class="xp-forest-col-num">{{ confPct }}% CI</div>
        <div class="xp-forest-col-num">p-value</div>
        <div class="xp-forest-col-status">Verdict</div>
      </div>

      <div v-for="row in rows" :key="row.id" class="xp-forest-row">
        <div class="xp-forest-metric">
          <div class="xp-forest-metric-top">
            <strong class="xp-forest-name">{{ row.metricName }}</strong>
            <span class="xp-pill" :class="row.role === 'primary' ? 'xp-pill--running' : ''">
              {{ row.role === 'primary' ? 'Primary' : 'Guardrail' }}
            </span>
          </div>
          <div class="xp-meta-code">
            {{ row.variantName }} · {{ formatPct(row.controlRatePct, 2) }} → {{ formatPct(row.treatRatePct, 2) }}
          </div>
        </div>

        <div class="xp-forest-col-plot">
          <svg
            :viewBox="`0 0 ${svgW} 34`"
            class="xp-forest-row-svg"
            role="img"
            :aria-label="`${row.metricName} ${row.variantName}: ${formatSignedPct(row.relativeLiftPct, 1)}, ${confPct}% CI ${formatSignedPct(row.ciLower, 1)} to ${formatSignedPct(row.ciUpper, 1)}`"
          >
            <!-- Subtle vertical gridlines & 0% baseline -->
            <line
              v-for="t in ticks"
              :key="t"
              :x1="xOf(t)"
              y1="0"
              :x2="xOf(t)"
              y2="34"
              :stroke="t === 0 ? 'var(--color-text-secondary, #565975)' : 'var(--color-border-subtle, #e7e6f1)'"
              :stroke-width="t === 0 ? 1.25 : 1"
              :stroke-dasharray="t === 0 ? '3 2' : undefined"
            />
            <!-- CI whisker band -->
            <rect
              :x="Math.min(xOf(row.ciLower), xOf(row.ciUpper))"
              y="13"
              :width="Math.max(4, Math.abs(xOf(row.ciUpper) - xOf(row.ciLower)))"
              height="8"
              rx="2"
              :fill="outcomeColor(row.outcome)"
              fill-opacity="0.18"
            />
            <!-- CI whisker line -->
            <line
              :x1="xOf(row.ciLower)"
              y1="17"
              :x2="xOf(row.ciUpper)"
              y2="17"
              :stroke="outcomeColor(row.outcome)"
              stroke-width="2"
              stroke-linecap="round"
            />
            <!-- Left & right CI end caps -->
            <line :x1="xOf(row.ciLower)" y1="12" :x2="xOf(row.ciLower)" y2="22" :stroke="outcomeColor(row.outcome)" stroke-width="1.75" />
            <line :x1="xOf(row.ciUpper)" y1="12" :x2="xOf(row.ciUpper)" y2="22" :stroke="outcomeColor(row.outcome)" stroke-width="1.75" />
            <!-- Point estimate marker -->
            <circle
              :cx="xOf(row.relativeLiftPct)"
              cy="17"
              r="4.5"
              :fill="outcomeColor(row.outcome)"
              stroke="var(--color-surface-raised, #ffffff)"
              stroke-width="1.5"
            >
              <title>{{ row.metricName }} ({{ row.variantName }}): {{ formatSignedPct(row.relativeLiftPct, 2) }} [{{ formatSignedPct(row.ciLower, 1) }}, {{ formatSignedPct(row.ciUpper, 1) }}] · p={{ formatPValue(row.pValue) }}</title>
            </circle>
          </svg>
        </div>

        <div class="xp-forest-col-num xp-tabular" :class="`xp-tone--${row.outcome}`">
          <strong>{{ formatSignedPct(row.relativeLiftPct, 1) }}</strong>
        </div>

        <div class="xp-forest-col-num xp-tabular xp-meta-code">
          [{{ formatSignedPct(row.ciLower, 1) }}, {{ formatSignedPct(row.ciUpper, 1) }}]
        </div>

        <div class="xp-forest-col-num xp-tabular">
          {{ formatPValue(row.pValue) }}
        </div>

        <div class="xp-forest-col-status">
          <span class="xp-pill" :class="outcomeBadgeClass(row.outcome)">{{ outcomeLabel(row.outcome) }}</span>
        </div>
      </div>
    </template>
  </div>
</template>
