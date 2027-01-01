<script setup lang="ts">
import { computed, ref } from 'vue'
import { formatBpsPercent, pluralize, type CohortSummary, type OverviewPhaseSummary } from '../addon'

const props = defineProps<{
  cohorts: CohortSummary[]
  phases: OverviewPhaseSummary[]
}>()

const hoveredCohort = ref<string | null>(null)
const hoveredPhase = ref<string | null>(null)

const cohortBars = computed(() => {
  const items = props.cohorts
  const w = 440
  const padL = 36
  const padR = 16
  const padT = 18
  const padB = 34
  const plotW = w - padL - padR
  const plotH = 170 - padT - padB
  const count = Math.max(1, items.length)
  const slotW = plotW / count
  const barW = Math.min(28, Math.max(12, Math.floor((slotW - 14) / 2)))

  return items.map((c, idx) => {
    const cx = padL + slotW * idx + slotW / 2
    const avgPct = Math.max(0, Math.min(100, c.avgProgressBps / 100))
    const donePct = Math.max(0, Math.min(100, c.completionRateBps / 100))
    const avgH = Math.round((avgPct / 100) * plotH)
    const doneH = Math.round((donePct / 100) * plotH)
    return {
      ...c,
      cx,
      avgX: cx - barW - 2,
      doneX: cx + 2,
      barW,
      avgY: padT + plotH - avgH,
      avgH,
      doneY: padT + plotH - doneH,
      doneH,
      avgPct,
      donePct,
      baseY: padT + plotH,
    }
  })
})

const phaseBars = computed(() => {
  return props.phases.map(p => {
    const total = Math.max(0, p.totalTasks)
    const done = Math.min(total, p.completedTasks + p.skippedTasks)
    const overdue = Math.min(Math.max(0, total - done), p.overdueTasks)
    const remaining = Math.max(0, total - done - overdue)
    const donePct = total > 0 ? (done / total) * 100 : 0
    const overduePct = total > 0 ? (overdue / total) * 100 : 0
    const remainPct = total > 0 ? (remaining / total) * 100 : 0
    return {
      ...p,
      done,
      overdue,
      remaining,
      donePct,
      overduePct,
      remainPct,
    }
  })
})

const activeCohortInfo = computed(() => {
  if (!hoveredCohort.value) return null
  return props.cohorts.find(c => c.cohort === hoveredCohort.value) ?? null
})

const activePhaseInfo = computed(() => {
  if (!hoveredPhase.value) return null
  return props.phases.find(p => p.phase === hoveredPhase.value) ?? null
})
</script>

<template>
  <section class="ob-charts-grid" aria-label="Onboarding cohort and phase analytics">
    <!-- Cohort Completion Rate SVG Chart -->
    <div class="k-card ob-chart-card">
      <div class="ob-chart-head">
        <div>
          <h3 class="ob-chart-title">Cohort Completion Rate</h3>
          <p class="ob-chart-sub">Avg progress vs completed journeys by start month</p>
        </div>
        <div class="ob-chart-legend">
          <span class="ob-legend-item">
            <span class="ob-legend-swatch ob-legend-swatch--accent" />
            <span>Avg Progress</span>
          </span>
          <span class="ob-legend-item">
            <span class="ob-legend-swatch ob-legend-swatch--success" />
            <span>Completed</span>
          </span>
        </div>
      </div>

      <div v-if="cohorts.length === 0" class="ob-chart-empty">
        Start journeys to track monthly cohort completion trends.
      </div>
      <div v-else class="ob-svg-wrap">
        <svg viewBox="0 0 440 170" class="ob-svg" role="img" aria-label="Cohort completion rate bar chart">
          <!-- Horizontal gridlines -->
          <g class="ob-svg-grid">
            <line x1="36" y1="18" x2="424" y2="18" />
            <line x1="36" y1="47.5" x2="424" y2="47.5" />
            <line x1="36" y1="77" x2="424" y2="77" />
            <line x1="36" y1="106.5" x2="424" y2="106.5" />
            <line x1="36" y1="136" x2="424" y2="136" />
          </g>
          <g class="ob-svg-axis">
            <text x="30" y="21" text-anchor="end">100%</text>
            <text x="30" y="80" text-anchor="end">50%</text>
            <text x="30" y="139" text-anchor="end">0%</text>
          </g>

          <!-- Target 80% reference line -->
          <line x1="36" y1="41.6" x2="424" y2="41.6" class="ob-svg-target" />

          <!-- Bars -->
          <g
            v-for="bar in cohortBars"
            :key="bar.cohort"
            class="ob-svg-bar-group"
            @mouseenter="hoveredCohort = bar.cohort"
            @mouseleave="hoveredCohort = null"
          >
            <rect
              :x="bar.avgX"
              :y="Math.min(bar.baseY - 2, bar.avgY)"
              :width="bar.barW"
              :height="Math.max(2, bar.avgH)"
              rx="2"
              class="ob-bar-accent"
              :opacity="hoveredCohort && hoveredCohort !== bar.cohort ? 0.45 : 1"
            />
            <rect
              :x="bar.doneX"
              :y="Math.min(bar.baseY - 2, bar.doneY)"
              :width="bar.barW"
              :height="Math.max(2, bar.doneH)"
              rx="2"
              class="ob-bar-success"
              :opacity="hoveredCohort && hoveredCohort !== bar.cohort ? 0.45 : 1"
            />
            <text :x="bar.cx" y="155" text-anchor="middle" class="ob-svg-label">{{ bar.label }}</text>
          </g>
        </svg>

        <div class="ob-chart-foot">
          <template v-if="activeCohortInfo">
            <strong>{{ activeCohortInfo.label }}</strong> ·
            {{ pluralize(activeCohortInfo.journeyCount, 'journey') }} ·
            Avg {{ formatBpsPercent(activeCohortInfo.avgProgressBps) }} ·
            Completed {{ formatBpsPercent(activeCohortInfo.completionRateBps) }}
          </template>
          <template v-else>
            Dashed line marks 80% cohort target · Hover bars for details
          </template>
        </div>
      </div>
    </div>

    <!-- Phase Progress Breakdown SVG Chart -->
    <div class="k-card ob-chart-card">
      <div class="ob-chart-head">
        <div>
          <h3 class="ob-chart-title">Phase Progress Breakdown</h3>
          <p class="ob-chart-sub">Task completion across every onboarding milestone</p>
        </div>
        <div class="ob-chart-legend">
          <span class="ob-legend-item">
            <span class="ob-legend-swatch ob-legend-swatch--success" />
            <span>Done</span>
          </span>
          <span class="ob-legend-item">
            <span class="ob-legend-swatch ob-legend-swatch--danger" />
            <span>Overdue</span>
          </span>
          <span class="ob-legend-item">
            <span class="ob-legend-swatch ob-legend-swatch--muted" />
            <span>Pending</span>
          </span>
        </div>
      </div>

      <div v-if="phases.every(p => p.totalTasks === 0)" class="ob-chart-empty">
        No checklist tasks materialized yet.
      </div>
      <div v-else class="ob-phase-bars">
        <div
          v-for="row in phaseBars"
          :key="row.phase"
          class="ob-phase-bar-row"
          @mouseenter="hoveredPhase = row.phase"
          @mouseleave="hoveredPhase = null"
        >
          <div class="ob-phase-bar-meta">
            <span class="ob-phase-bar-label">{{ row.label }}</span>
            <span class="ob-phase-bar-stats ob-tabular">
              {{ row.done }}/{{ row.totalTasks }} · {{ formatBpsPercent(row.progressBps) }}
            </span>
          </div>
          <svg viewBox="0 0 320 12" class="ob-phase-svg" preserveAspectRatio="none" role="img" :aria-label="`${row.label} progress`">
            <rect x="0" y="0" width="320" height="12" rx="3" class="ob-phase-track" />
            <rect
              v-if="row.donePct > 0"
              x="0"
              y="0"
              :width="(row.donePct / 100) * 320"
              height="12"
              rx="3"
              class="ob-bar-success"
            />
            <rect
              v-if="row.overduePct > 0"
              :x="(row.donePct / 100) * 320"
              y="0"
              :width="(row.overduePct / 100) * 320"
              height="12"
              class="ob-bar-danger"
            />
          </svg>
        </div>
        <div class="ob-chart-foot">
          <template v-if="activePhaseInfo">
            <strong>{{ activePhaseInfo.label }}</strong> ·
            {{ pluralize(activePhaseInfo.completedTasks + activePhaseInfo.skippedTasks, 'done') }} ·
            {{ pluralize(activePhaseInfo.overdueTasks, 'overdue') }} ·
            {{ pluralize(activePhaseInfo.pendingTasks, 'pending') }}
          </template>
          <template v-else>
            Across {{ pluralize(phases.reduce((s, p) => s + p.totalTasks, 0), 'total task') }}
          </template>
        </div>
      </div>
    </div>
  </section>
</template>
