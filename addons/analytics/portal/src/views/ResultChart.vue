<script setup lang="ts">
import { computed } from 'vue'
import { deltaTone, type QueryResult } from '../addon'

const props = defineProps<{
  result: QueryResult
}>()

const trendBars = computed(() => {
  const series = props.result.series ?? []
  const byDate = new Map<string, number>()
  for (const pt of series) {
    byDate.set(pt.date, (byDate.get(pt.date) ?? 0) + pt.value)
  }
  const points = [...byDate.entries()].map(([date, value]) => ({ date, value }))
  const maxVal = Math.max(1, ...points.map(p => p.value))
  return points.map(p => ({ ...p, pct: Math.max(3, Math.round((p.value / maxVal) * 100)) }))
})

const deltaClass = computed(() => `an-delta an-delta--${deltaTone(props.result.deltaPercent)}`)

function cellStyle(pct: number): Record<string, string> {
  const alpha = Math.min(0.35, Math.max(0.03, (pct / 100) * 0.35))
  return { background: `rgba(107, 72, 232, ${alpha.toFixed(2)})` }
}
</script>

<template>
  <div class="an-result-box">
    <div class="an-result-header">
      <div class="an-result-headline">
        <strong>{{ result.headlineValue }}</strong>
        <span :class="deltaClass">{{ result.deltaPercent || '0.0%' }}</span>
      </div>
      <span class="an-field-hint">{{ result.headlineLabel }} · {{ result.provider }} · {{ result.rangeDays }}d</span>
    </div>

    <template v-if="result.insightType === 'trend' && trendBars.length">
      <div class="an-bars" role="img" :aria-label="`Trend chart for ${result.events.join(', ')}`">
        <div
          v-for="bar in trendBars"
          :key="bar.date"
          class="an-bar-wrap"
          :title="`${bar.date}: ${bar.value.toLocaleString()}`"
        >
          <div class="an-bar" :style="{ height: `${bar.pct}%` }" />
        </div>
      </div>
      <p class="an-field-hint" style="margin: 6px 0 0">
        {{ trendBars[0]?.date }} → {{ trendBars[trendBars.length - 1]?.date }}
        <span v-if="result.breakdownBy"> · broken down by {{ result.breakdownBy }}</span>
      </p>
    </template>

    <template v-else-if="result.insightType === 'funnel' && result.funnel?.length">
      <div class="an-funnel-list">
        <div v-for="(step, idx) in result.funnel" :key="`${step.event}-${idx}`" class="an-funnel-row">
          <span class="an-funnel-label">{{ idx + 1 }}. {{ step.event }}</span>
          <div class="an-funnel-track">
            <div class="an-funnel-fill" :style="{ width: `${Math.max(2, step.conversionPct)}%` }" />
          </div>
          <span class="an-funnel-stats">
            {{ step.count.toLocaleString() }} ({{ step.conversionPct.toFixed(1) }}%)
          </span>
        </div>
      </div>
    </template>

    <template v-else-if="result.insightType === 'retention' && result.retention?.length">
      <div style="overflow-x: auto">
        <table class="an-retention-table">
          <thead>
            <tr>
              <th style="text-align: left">Cohort</th>
              <th>Size</th>
              <th v-for="i in 6" :key="i">W{{ i - 1 }}</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in result.retention" :key="row.cohort">
              <td style="text-align: left">{{ row.cohort }}</td>
              <td>{{ row.size.toLocaleString() }}</td>
              <td
                v-for="i in 6"
                :key="i"
                class="an-retention-cell"
                :style="row.periods[i - 1] !== undefined ? cellStyle(row.periods[i - 1]) : undefined"
              >
                {{ row.periods[i - 1] !== undefined ? `${row.periods[i - 1].toFixed(1)}%` : '—' }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>

    <div v-if="result.flagVariants?.length" class="an-variant-grid">
      <div v-for="v in result.flagVariants" :key="v.variant" class="an-variant-card">
        <div class="an-kpi-card__top">
          <span class="an-kpi-card__label">{{ result.featureFlagKey }} · {{ v.variant }}</span>
          <span :class="`an-delta an-delta--${v.liftPct > 0 ? 'positive' : v.liftPct < 0 ? 'negative' : 'neutral'}`">
            {{ v.liftPct > 0 ? `+${v.liftPct.toFixed(1)}%` : `${v.liftPct.toFixed(1)}%` }}
          </span>
        </div>
        <strong style="font-size: 18px">{{ v.conversionPct.toFixed(1) }}%</strong>
        <div class="an-field-hint">{{ v.users.toLocaleString() }} users</div>
      </div>
    </div>
  </div>
</template>
