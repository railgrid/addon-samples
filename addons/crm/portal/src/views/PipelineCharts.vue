<script setup lang="ts">
import { BarChart3, Filter, Trophy } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { formatMoney, type DealCard, type ForecastMonth, type FunnelStage } from '../addon'
import { computeOwnerLeaderboard } from '../lib/salesInsights'

const props = defineProps<{
  forecast: ForecastMonth[]
  funnel: FunnelStage[]
  winRate: number
  deals?: DealCard[]
}>()

const leaderboard = computed(() => computeOwnerLeaderboard(props.deals ?? []))
const maxOwnerScore = computed(() => Math.max(1, ...leaderboard.value.map(r => r.scoreCents)))

const hoveredMonth = ref<ForecastMonth | null>(null)

const chartMonths = computed(() => props.forecast.slice(0, 6))
const maxMonthValue = computed(() => {
  const max = chartMonths.value.reduce((acc, m) => Math.max(acc, m.totalCents, m.wonCents, m.weightedCents), 0)
  return max > 0 ? max : 100_000_00
})

const barWidth = 54
const barGap = 32
const padLeft = 50
const padRight = 16
const padTop = 18
const padBottom = 38
const plotHeight = 148
const svgWidth = computed(() => Math.max(320, padLeft + padRight + chartMonths.value.length * (barWidth + barGap)))
const svgHeight = padTop + plotHeight + padBottom

function yFor(cents: number): number {
  const ratio = Math.min(1, Math.max(0, cents / maxMonthValue.value))
  return padTop + plotHeight - ratio * plotHeight
}

function hFor(cents: number): number {
  if (cents <= 0) return 0
  return Math.max(3, (cents / maxMonthValue.value) * plotHeight)
}

function xFor(idx: number): number {
  return padLeft + idx * (barWidth + barGap) + barGap / 2
}

function compactMoney(cents: number): string {
  const dollars = cents / 100
  if (dollars >= 1_000_000) return `$${(dollars / 1_000_000).toFixed(1)}M`
  if (dollars >= 1_000) return `$${Math.round(dollars / 1_000)}k`
  return `$${Math.round(dollars)}`
}

const yTicks = computed(() => [0, 0.5, 1].map(ratio => ({
  ratio,
  y: padTop + plotHeight - ratio * plotHeight,
  label: compactMoney(maxMonthValue.value * ratio),
})))

const maxFunnelCount = computed(() => Math.max(1, ...props.funnel.map(s => s.cumulativeCount)))

function funnelFillClass(stage: string): string {
  if (stage === 'closed-won') return 'crm-funnel__bar--won'
  if (stage === 'negotiation') return 'crm-funnel__bar--neg'
  if (stage === 'proposal') return 'crm-funnel__bar--prop'
  if (stage === 'qualified') return 'crm-funnel__bar--qual'
  return 'crm-funnel__bar--default'
}
</script>

<template>
  <div class="crm-analytics-stack">
    <div class="crm-charts-grid">
    <section class="k-card crm-chart-card" aria-label="Revenue forecast by close month">
      <header class="crm-chart-card__head">
        <div>
          <h3 class="crm-chart-card__title">
            <BarChart3 :size="14" aria-hidden="true" /> Revenue Forecast by Close Month
          </h3>
          <p class="crm-chart-card__sub">Unweighted open pipeline vs. weighted forecast and closed-won.</p>
        </div>
        <div class="crm-legend">
          <span class="crm-legend__item"><span class="crm-legend__swatch crm-legend__swatch--open" /> Open</span>
          <span class="crm-legend__item"><span class="crm-legend__swatch crm-legend__swatch--weighted" /> Weighted</span>
          <span class="crm-legend__item"><span class="crm-legend__swatch crm-legend__swatch--won" /> Won</span>
        </div>
      </header>

      <div v-if="!chartMonths.length" class="crm-chart-empty">Add expected close dates to deals to populate the monthly forecast.</div>
      <div v-else class="crm-svg-wrap">
        <svg :viewBox="`0 0 ${svgWidth} ${svgHeight}`" preserveAspectRatio="xMinYMid meet" class="crm-svg" role="img" aria-label="Monthly revenue forecast chart">
          <g v-for="tick in yTicks" :key="tick.ratio">
            <line
              :x1="padLeft"
              :x2="svgWidth - padRight"
              :y1="tick.y"
              :y2="tick.y"
              class="crm-chart-gridline"
            />
            <text :x="padLeft - 8" :y="tick.y + 4" text-anchor="end" class="crm-chart-axis">{{ tick.label }}</text>
          </g>

          <g
            v-for="(m, idx) in chartMonths"
            :key="m.month"
            class="crm-bar-group"
            @mouseenter="hoveredMonth = m"
            @mouseleave="hoveredMonth = null"
          >
            <rect
              :x="xFor(idx) - 6"
              :y="padTop - 4"
              :width="barWidth + 12"
              :height="plotHeight + 10"
              rx="4"
              class="crm-bar-hover-bg"
              :class="{ 'is-active': hoveredMonth?.month === m.month }"
            />
            <!-- Unweighted open pipeline -->
            <rect
              v-if="m.totalCents > 0"
              :x="xFor(idx)"
              :y="yFor(m.totalCents)"
              :width="22"
              :height="hFor(m.totalCents)"
              rx="3"
              class="crm-bar--open"
            />
            <!-- Weighted forecast overlay -->
            <rect
              v-if="m.weightedCents > 0"
              :x="xFor(idx) + 2"
              :y="yFor(m.weightedCents)"
              :width="18"
              :height="hFor(m.weightedCents)"
              rx="2"
              class="crm-bar--weighted"
            />
            <!-- Won revenue -->
            <rect
              v-if="m.wonCents > 0"
              :x="xFor(idx) + 27"
              :y="yFor(m.wonCents)"
              :width="22"
              :height="hFor(m.wonCents)"
              rx="3"
              class="crm-bar--won"
            />
            <text
              :x="xFor(idx) + barWidth / 2"
              :y="padTop + plotHeight + 18"
              text-anchor="middle"
              class="crm-chart-axis"
              :class="{ 'crm-chart-axis--current': m.isCurrentMonth }"
            >
              {{ m.month === 'unscheduled' ? 'No date' : m.label.split(' ')[0] }}
            </text>
            <text
              :x="xFor(idx) + barWidth / 2"
              :y="padTop + plotHeight + 31"
              text-anchor="middle"
              class="crm-chart-subaxis"
            >
              {{ m.dealCount }} {{ m.dealCount === 1 ? 'deal' : 'deals' }}
            </text>
          </g>
        </svg>

        <div class="crm-chart-tooltip-row" aria-live="polite">
          <template v-if="hoveredMonth">
            <strong>{{ hoveredMonth.label }}</strong>
            <span>Open {{ formatMoney(hoveredMonth.totalCents) }}</span>
            <span>Weighted {{ formatMoney(hoveredMonth.weightedCents) }}</span>
            <span v-if="hoveredMonth.wonCents > 0">Won {{ formatMoney(hoveredMonth.wonCents) }}</span>
          </template>
          <span v-else class="crm-muted">Hover a month to inspect open, weighted, and closed-won totals.</span>
        </div>
      </div>
    </section>

    <section class="k-card crm-chart-card" aria-label="Stage conversion funnel">
      <header class="crm-chart-card__head">
        <div>
          <h3 class="crm-chart-card__title">
            <Filter :size="14" aria-hidden="true" /> Stage Conversion Funnel
          </h3>
          <p class="crm-chart-card__sub">Cumulative deal progression and step-to-step conversion.</p>
        </div>
        <span class="k-badge" :class="winRate >= 50 ? 'k-badge--success' : 'k-badge--warning'">
          {{ winRate.toFixed(1) }}% win rate
        </span>
      </header>

      <div v-if="!funnel.length" class="crm-chart-empty">No pipeline deals yet.</div>
      <div v-else class="crm-funnel">
        <div v-for="(step, idx) in funnel" :key="step.stage" class="crm-funnel__row">
          <div class="crm-funnel__label-col">
            <span class="crm-funnel__label">{{ step.label }}</span>
            <span class="crm-funnel__count">{{ step.cumulativeCount }}</span>
          </div>
          <div class="crm-funnel__track" role="img" :aria-label="`${step.label}: ${step.cumulativeCount} cumulative deals`">
            <div
              class="crm-funnel__bar"
              :class="funnelFillClass(step.stage)"
              :style="{ width: `${Math.max(step.cumulativeCount > 0 ? 6 : 0, (step.cumulativeCount / maxFunnelCount) * 100)}%` }"
            />
          </div>
          <div class="crm-funnel__meta">
            <span class="crm-funnel__conv">
              {{ idx === 0 ? '100%' : `${step.conversionRate.toFixed(0)}%` }}
            </span>
            <span class="crm-funnel__val">{{ formatMoney(step.totalCents) }}</span>
          </div>
        </div>
      </div>
    </section>
  </div>

  <section v-if="leaderboard.length" class="k-card crm-chart-card" aria-label="Sales owner leaderboard">
    <header class="crm-chart-card__head">
      <div>
        <h3 class="crm-chart-card__title">
          <Trophy :size="14" aria-hidden="true" /> Sales Owner Leaderboard
        </h3>
        <p class="crm-chart-card__sub">Ranked by weighted forecast plus closed-won revenue across the pipeline.</p>
      </div>
      <span class="k-badge k-badge--muted crm-num">{{ leaderboard.length }} {{ leaderboard.length === 1 ? 'owner' : 'owners' }}</span>
    </header>

    <div class="crm-lb-wrap">
      <table class="crm-lb-table" aria-label="Owner performance metrics">
        <thead>
          <tr>
            <th>Owner</th>
            <th class="crm-lb-num">Deals</th>
            <th class="crm-lb-num">Open Pipeline</th>
            <th class="crm-lb-num">Weighted</th>
            <th class="crm-lb-num">Won ARR</th>
            <th class="crm-lb-num">Win Rate</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="(row, idx) in leaderboard" :key="row.owner">
            <td>
              <div class="crm-lb-owner">
                <span class="crm-lb-rank crm-num">{{ idx + 1 }}</span>
                <span class="crm-lb-name">{{ row.owner }}</span>
              </div>
              <div class="crm-lb-track" aria-hidden="true">
                <div
                  class="crm-lb-fill"
                  :style="{ width: `${Math.max(row.scoreCents > 0 ? 4 : 0, (row.scoreCents / maxOwnerScore) * 100)}%` }"
                />
              </div>
            </td>
            <td class="crm-lb-num">{{ row.dealCount }}</td>
            <td class="crm-lb-num">{{ formatMoney(row.openCents) }}</td>
            <td class="crm-lb-num">{{ formatMoney(row.weightedCents) }}</td>
            <td class="crm-lb-num crm-lb-won">{{ formatMoney(row.wonCents) }}</td>
            <td class="crm-lb-num">
              <span class="k-badge" :class="row.wonCount + row.lostCount === 0 ? 'k-badge--muted' : row.winRate >= 50 ? 'k-badge--success' : 'k-badge--warning'">
                {{ row.wonCount + row.lostCount === 0 ? '—' : `${row.winRate.toFixed(0)}%` }}
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
  </div>
</template>
