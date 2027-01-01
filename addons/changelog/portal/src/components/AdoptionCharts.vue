<script setup lang="ts">
import { computed } from 'vue'
import {
  EMOJI_META,
  formatDayLabel,
  type AreaSummary,
  type DailyPoint,
  type OverviewResponse,
} from '../addon'

const props = defineProps<{
  dailySeries: DailyPoint[]
  reactionTotals: Record<string, number>
  overview: OverviewResponse | null
  areas: AreaSummary[]
  loading?: boolean
}>()

// 14-day Trend Chart geometry with generous right padding so end ticks never clip.
const CHART_W = 720
const CHART_H = 196
const PAD_L = 36
const PAD_R = 28
const PAD_T = 16
const PAD_B = 28

const maxVal = computed(() => {
  const pts = props.dailySeries ?? []
  return Math.max(4, ...pts.map(p => Math.max(p.views, p.reactions)))
})

const chartPoints = computed(() => {
  const pts = props.dailySeries ?? []
  if (!pts.length) return []
  const plotW = CHART_W - PAD_L - PAD_R
  const plotH = CHART_H - PAD_T - PAD_B
  const step = pts.length > 1 ? plotW / (pts.length - 1) : plotW
  return pts.map((p, idx) => {
    const x = PAD_L + idx * step
    const yViews = PAD_T + plotH - (p.views / maxVal.value) * plotH
    const yReactions = PAD_T + plotH - (p.reactions / maxVal.value) * plotH
    return { ...p, x, yViews, yReactions, label: formatDayLabel(p.date) }
  })
})

const viewsLine = computed(() => chartPoints.value.map(p => `${p.x.toFixed(1)},${p.yViews.toFixed(1)}`).join(' '))
const viewsArea = computed(() => {
  const pts = chartPoints.value
  if (!pts.length) return ''
  const baseY = CHART_H - PAD_B
  return `${pts[0].x.toFixed(1)},${baseY} ${viewsLine.value} ${pts[pts.length - 1].x.toFixed(1)},${baseY}`
})
const reactionsLine = computed(() => chartPoints.value.map(p => `${p.x.toFixed(1)},${p.yReactions.toFixed(1)}`).join(' '))

// Category mix horizontal bars
const CATEGORY_META = [
  { key: 'new', label: 'New', color: 'var(--color-accent, #6b48e8)' },
  { key: 'improvement', label: 'Improvement', color: 'var(--addon-tint-sky, #0284c7)' },
  { key: 'fix', label: 'Fix', color: 'var(--color-success, #067246)' },
  { key: 'security', label: 'Security', color: 'var(--color-warning, #8f5500)' },
  { key: 'breaking', label: 'Breaking', color: 'var(--color-danger, #b22a32)' },
]

const categoryBars = computed(() => {
  const counts = props.overview?.categoryCounts ?? {}
  const max = Math.max(1, ...CATEGORY_META.map(c => counts[c.key] ?? 0))
  const total = CATEGORY_META.reduce((s, c) => s + (counts[c.key] ?? 0), 0)
  return CATEGORY_META.map(c => {
    const count = counts[c.key] ?? 0
    return {
      ...c,
      count,
      pct: total > 0 ? Math.round((count / total) * 100) : 0,
      widthPct: Math.round((count / max) * 100),
    }
  })
})

const reactionBars = computed(() => {
  const totals = props.reactionTotals ?? {}
  const max = Math.max(1, ...EMOJI_META.map(m => totals[m.key] ?? 0))
  return EMOJI_META.map(m => {
    const count = totals[m.key] ?? 0
    return {
      ...m,
      count,
      widthPct: Math.round((count / max) * 100),
    }
  })
})

const areaBars = computed(() => {
  const list = props.areas ?? []
  const maxSubs = Math.max(1, ...list.map(a => a.subscriberCount))
  return list.slice(0, 6).map(a => ({
    name: a.name,
    displayName: a.displayName || a.name,
    publishedCount: a.publishedCount,
    subscriberCount: a.subscriberCount,
    widthPct: Math.round((a.subscriberCount / maxSubs) * 100),
    colorToken: a.colorToken || 'accent',
  }))
})

function barColor(token: string): string {
  if (token === 'success') return 'var(--color-success, #067246)'
  if (token === 'warning') return 'var(--color-warning, #8f5500)'
  if (token === 'danger') return 'var(--color-danger, #b22a32)'
  if (token === 'info') return 'var(--addon-tint-sky, #0284c7)'
  return 'var(--color-accent, #6b48e8)'
}

function tickAnchor(idx: number, total: number): 'start' | 'middle' | 'end' {
  if (idx === 0) return 'start'
  if (idx === total - 1) return 'end'
  return 'middle'
}

function showTick(idx: number, total: number): boolean {
  if (idx === 0 || idx === total - 1) return true
  return idx % 2 === 0 && idx <= total - 3
}
</script>

<template>
  <div class="cl-charts-grid">
    <section class="cl-card cl-charts-span">
      <div class="cl-card__header">
        <div class="cl-card__title-wrap">
          <h2 class="cl-card__title">14-Day Views &amp; Reactions Trend</h2>
        </div>
        <div class="cl-chart-legend">
          <span><span class="cl-legend-dot" style="background: var(--color-accent, #6b48e8);"></span>Views</span>
          <span><span class="cl-legend-dot" style="background: var(--color-success, #067246);"></span>Reactions</span>
        </div>
      </div>

      <div v-if="loading" class="cl-summary">Loading trend data…</div>
      <div v-else class="cl-chart-wrap">
        <svg :viewBox="`0 0 ${CHART_W} ${CHART_H}`" class="cl-chart-svg" role="img" aria-label="14-day views and reactions trend chart">
          <line
            v-for="tick in [0, 0.5, 1]"
            :key="tick"
            :x1="PAD_L"
            :x2="CHART_W - PAD_R"
            :y1="PAD_T + (CHART_H - PAD_T - PAD_B) * tick"
            :y2="PAD_T + (CHART_H - PAD_T - PAD_B) * tick"
            stroke="var(--color-border-subtle, #e7e6f1)"
            stroke-width="1"
          />
          <text
            v-for="tick in [0, 0.5, 1]"
            :key="`t-${tick}`"
            :x="PAD_L - 8"
            :y="PAD_T + (CHART_H - PAD_T - PAD_B) * tick + 4"
            text-anchor="end"
            font-size="10"
            fill="var(--color-text-muted, #60637b)"
          >
            {{ Math.round(maxVal * (1 - tick)) }}
          </text>

          <polygon v-if="viewsArea" :points="viewsArea" fill="var(--color-accent-subtle, rgba(107, 72, 232, 0.1))" />
          <polyline v-if="viewsLine" :points="viewsLine" fill="none" stroke="var(--color-accent, #6b48e8)" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />
          <polyline v-if="reactionsLine" :points="reactionsLine" fill="none" stroke="var(--color-success, #067246)" stroke-width="2" stroke-linejoin="round" stroke-linecap="round" />

          <circle
            v-for="pt in chartPoints"
            :key="`v-${pt.date}`"
            :cx="pt.x"
            :cy="pt.yViews"
            r="3"
            fill="var(--color-accent, #6b48e8)"
          >
            <title>{{ pt.date }}: {{ pt.views }} views, {{ pt.reactions }} reactions</title>
          </circle>
          <text
            v-for="(pt, idx) in chartPoints"
            :key="`x-${pt.date}`"
            v-show="showTick(idx, chartPoints.length)"
            :x="pt.x"
            :y="CHART_H - 8"
            :text-anchor="tickAnchor(idx, chartPoints.length)"
            font-size="10"
            fill="var(--color-text-muted, #60637b)"
          >
            {{ pt.label }}
          </text>
        </svg>
      </div>
    </section>

    <section class="cl-card">
      <div class="cl-card__header">
        <div class="cl-card__title-wrap">
          <h2 class="cl-card__title">Release Category Mix</h2>
        </div>
      </div>
      <div class="cl-bar-list">
        <div v-for="bar in categoryBars" :key="bar.key" class="cl-bar-item">
          <div class="cl-bar-label-row">
            <span class="cl-bar-name">{{ bar.label }}</span>
            <span class="cl-bar-metric cl-tabular">{{ bar.count }} ({{ bar.pct }}%)</span>
          </div>
          <div class="cl-bar-track">
            <div class="cl-bar-fill" :style="{ width: `${bar.widthPct}%`, background: bar.color }" />
          </div>
        </div>
      </div>
    </section>

    <section class="cl-card">
      <div class="cl-card__header">
        <div class="cl-card__title-wrap">
          <h2 class="cl-card__title">Reader Sentiment Breakdown</h2>
        </div>
      </div>
      <div class="cl-bar-list">
        <div v-for="rx in reactionBars" :key="rx.key" class="cl-bar-item">
          <div class="cl-bar-label-row">
            <span class="cl-bar-name">{{ rx.label }}</span>
            <span class="cl-bar-metric cl-tabular">{{ rx.count }}</span>
          </div>
          <div class="cl-bar-track">
            <div class="cl-bar-fill" :style="{ width: `${rx.widthPct}%`, background: 'var(--color-accent, #6b48e8)' }" />
          </div>
        </div>
      </div>
    </section>

    <section class="cl-card cl-charts-span">
      <div class="cl-card__header">
        <div class="cl-card__title-wrap">
          <h2 class="cl-card__title">Subscriber Adoption by Product Area</h2>
        </div>
      </div>
      <div v-if="!areaBars.length" class="cl-summary">No product areas configured yet.</div>
      <div v-else class="cl-adoption-grid">
        <div v-for="a in areaBars" :key="a.name" class="cl-bar-item">
          <div class="cl-bar-label-row">
            <span class="cl-bar-name">{{ a.displayName }}</span>
            <span class="cl-bar-metric cl-tabular">{{ a.subscriberCount }} subs · {{ a.publishedCount }} live</span>
          </div>
          <div class="cl-bar-track">
            <div class="cl-bar-fill" :style="{ width: `${a.widthPct}%`, background: barColor(a.colorToken) }" />
          </div>
        </div>
      </div>
    </section>
  </div>
</template>
