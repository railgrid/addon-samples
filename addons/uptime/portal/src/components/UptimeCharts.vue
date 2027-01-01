<script setup lang="ts">
import { computed } from 'vue'
import type { CheckRecord } from '../addon'

const props = defineProps<{
  checks: CheckRecord[]
  fallbackUptime30d?: string
  p50Fallback?: number
  p95Fallback?: number
  p99Fallback?: number
}>()

function percentile(values: number[], pct: number): number {
  if (!values.length) return 0
  const sorted = [...values].sort((a, b) => a - b)
  const rank = Math.max(1, Math.min(sorted.length, Math.ceil((pct / 100) * sorted.length)))
  return sorted[rank - 1]
}

interface DayBucket {
  date: string
  total: number
  up: number
  degraded: number
  down: number
  pct: number | null
}

// 90-day daily uptime strip (oldest -> newest).
const days90 = computed<DayBucket[]>(() => {
  const byDay = new Map<string, { total: number; up: number; degraded: number; down: number }>()
  for (const chk of props.checks) {
    const key = chk.checkedAt.slice(0, 10)
    const entry = byDay.get(key) ?? { total: 0, up: 0, degraded: 0, down: 0 }
    entry.total++
    if (chk.status === 'up') entry.up++
    else if (chk.status === 'degraded') entry.degraded++
    else entry.down++
    byDay.set(key, entry)
  }
  const now = new Date()
  const out: DayBucket[] = []
  for (let i = 89; i >= 0; i--) {
    const d = new Date(Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate() - i))
    const key = d.toISOString().slice(0, 10)
    const entry = byDay.get(key)
    if (!entry) {
      out.push({ date: key, total: 0, up: 0, degraded: 0, down: 0, pct: null })
    } else {
      const pct = ((entry.up + entry.degraded) / entry.total) * 100
      out.push({ date: key, ...entry, pct })
    }
  }
  return out
})

const uptime90Label = computed(() => {
  let total = 0
  let avail = 0
  for (const d of days90.value) {
    total += d.total
    avail += d.up + d.degraded
  }
  if (total === 0) return props.fallbackUptime30d || '—'
  return `${((avail / total) * 100).toFixed(2)}%`
})

function dayFill(bucket: DayBucket): string {
  if (bucket.total === 0) return 'var(--color-surface-overlay, #eaeaf2)'
  if (bucket.down > 0 && (bucket.pct ?? 100) < 95) return 'var(--color-danger, #b22a32)'
  if (bucket.down > 0 || bucket.degraded > 0) return 'var(--color-warning, #8f5500)'
  return 'var(--color-success, #067246)'
}

function dayTitle(bucket: DayBucket): string {
  if (bucket.total === 0) return `${bucket.date} · No checks recorded`
  return `${bucket.date} · ${(bucket.pct ?? 0).toFixed(2)}% (${bucket.up} up, ${bucket.degraded} degraded, ${bucket.down} down)`
}

// P50 / P95 / P99 Latency curve across up to 16 chronological buckets.
interface LatencyPoint {
  label: string
  p50: number
  p95: number
  p99: number
}

const latencySeries = computed<LatencyPoint[]>(() => {
  const ordered = [...props.checks].filter(c => c.latencyMs > 0).sort((a, b) => a.checkedAt.localeCompare(b.checkedAt))
  if (ordered.length === 0) return []
  const maxBuckets = Math.min(16, Math.max(4, Math.ceil(ordered.length / 2)))
  const size = Math.max(1, Math.ceil(ordered.length / maxBuckets))
  const out: LatencyPoint[] = []
  for (let i = 0; i < ordered.length; i += size) {
    const slice = ordered.slice(i, i + size)
    const vals = slice.map(s => s.latencyMs)
    out.push({
      label: slice[slice.length - 1].checkedAt.slice(5, 16).replace('T', ' '),
      p50: percentile(vals, 50),
      p95: percentile(vals, 95),
      p99: percentile(vals, 99),
    })
  }
  return out
})

const overallLatencies = computed(() => {
  const vals = props.checks.map(c => c.latencyMs).filter(v => v > 0)
  if (vals.length === 0) {
    return { p50: props.p50Fallback || 0, p95: props.p95Fallback || 0, p99: props.p99Fallback || 0 }
  }
  return {
    p50: percentile(vals, 50),
    p95: percentile(vals, 95),
    p99: percentile(vals, 99),
  }
})

const chartMax = computed(() => {
  const peak = Math.max(60, ...latencySeries.value.map(p => p.p99))
  return Math.ceil(peak / 20) * 20
})

function polyline(key: 'p50' | 'p95' | 'p99'): string {
  const pts = latencySeries.value
  if (pts.length === 0) return ''
  const w = 640
  const h = 112
  const padY = 10
  if (pts.length === 1) {
    const y = h - padY - Math.round((pts[0][key] / chartMax.value) * (h - padY * 2))
    return `16,${y} ${w - 16},${y}`
  }
  return pts
    .map((p, idx) => {
      const x = Math.round(16 + (idx / (pts.length - 1)) * (w - 32))
      const y = Math.round(h - padY - (p[key] / chartMax.value) * (h - padY * 2))
      return `${x},${y}`
    })
    .join(' ')
}

function areaPath(key: 'p95'): string {
  const pts = latencySeries.value
  if (pts.length < 2) return ''
  const line = polyline(key)
  return `M 16,102 L ${line.split(' ').join(' L ')} L 624,102 Z`
}
</script>

<template>
  <div class="up-charts-grid">
    <!-- 90-day Uptime Sparkline -->
    <div class="up-chart-card">
      <div class="up-chart-card__head">
        <div>
          <h3 class="up-chart-card__title">90-Day Uptime History</h3>
          <p class="up-chart-card__sub">Daily availability rollup from workspace checks</p>
        </div>
        <span class="up-chart-card__kpi up-num">{{ uptime90Label }}</span>
      </div>
      <svg
        class="up-sparkline-90"
        viewBox="0 0 720 44"
        preserveAspectRatio="none"
        role="img"
        aria-label="90-day uptime sparkline"
      >
        <rect
          v-for="(bucket, idx) in days90"
          :key="bucket.date"
          :x="idx * 8 + 1"
          y="4"
          width="6"
          height="36"
          rx="1.5"
          :fill="dayFill(bucket)"
        >
          <title>{{ dayTitle(bucket) }}</title>
        </rect>
      </svg>
      <div class="up-chart-meta">
        <span>90 days ago</span>
        <span class="up-legend-inline">
          <span><i class="up-dot up-dot--ok" /> Up</span>
          <span><i class="up-dot up-dot--warn" /> Partial</span>
          <span><i class="up-dot up-dot--danger" /> Outage</span>
          <span><i class="up-dot up-dot--muted" /> No data</span>
        </span>
        <span>Today</span>
      </div>
    </div>

    <!-- P50 / P95 / P99 Latency Multi-Line Sparkline -->
    <div class="up-chart-card">
      <div class="up-chart-card__head">
        <div>
          <h3 class="up-chart-card__title">Latency Percentiles (P50 / P95 / P99)</h3>
          <p class="up-chart-card__sub">Chronological response time trend (ms)</p>
        </div>
        <div class="up-percentile-pills up-num">
          <span class="up-pct-pill up-pct-pill--p50">P50 {{ overallLatencies.p50 || '—' }}<template v-if="overallLatencies.p50">ms</template></span>
          <span class="up-pct-pill up-pct-pill--p95">P95 {{ overallLatencies.p95 || '—' }}<template v-if="overallLatencies.p95">ms</template></span>
          <span class="up-pct-pill up-pct-pill--p99">P99 {{ overallLatencies.p99 || '—' }}<template v-if="overallLatencies.p99">ms</template></span>
        </div>
      </div>

      <div v-if="latencySeries.length === 0" class="up-chart-empty">
        Record synthetic checks with positive latency to plot P50/P95/P99 curves.
      </div>
      <template v-else>
        <svg
          class="up-latency-svg"
          viewBox="0 0 640 112"
          preserveAspectRatio="none"
          role="img"
          aria-label="P50, P95, and P99 latency trend chart"
        >
          <line x1="16" y1="102" x2="624" y2="102" stroke="var(--color-border-subtle, #e7e6f1)" stroke-width="1" />
          <line x1="16" y1="56" x2="624" y2="56" stroke="var(--color-border-subtle, #e7e6f1)" stroke-dasharray="4 4" stroke-width="1" />
          <line x1="16" y1="10" x2="624" y2="10" stroke="var(--color-border-subtle, #e7e6f1)" stroke-dasharray="2 4" stroke-width="1" />
          <path v-if="areaPath('p95')" :d="areaPath('p95')" fill="var(--color-accent-subtle, rgba(107, 72, 232, 0.1))" />
          <polyline
            fill="none"
            stroke="var(--color-warning, #8f5500)"
            stroke-width="1.75"
            stroke-dasharray="4 3"
            stroke-linejoin="round"
            :points="polyline('p99')"
          />
          <polyline
            fill="none"
            stroke="var(--color-accent, #6b48e8)"
            stroke-width="2"
            stroke-linejoin="round"
            :points="polyline('p95')"
          />
          <polyline
            fill="none"
            stroke="var(--color-success, #067246)"
            stroke-width="2"
            stroke-linejoin="round"
            :points="polyline('p50')"
          />
        </svg>
        <div class="up-chart-meta up-num">
          <span>{{ latencySeries[0]?.label }}</span>
          <span>Peak P99: {{ chartMax }} ms</span>
          <span>{{ latencySeries[latencySeries.length - 1]?.label }}</span>
        </div>
      </template>
    </div>
  </div>
</template>
