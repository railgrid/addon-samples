<script setup lang="ts">
import { computed } from 'vue'
import { formatMoney, pluralize, type CategorySpend, type ComplianceSummary } from '../addon'

const props = defineProps<{
  categories: CategorySpend[]
  compliance: ComplianceSummary | null | undefined
  currency?: string
}>()

const PALETTE = [
  'var(--color-accent, #6b48e8)',
  'var(--addon-tint-sky, #0284c7)',
  'var(--color-success, #067246)',
  'var(--color-warning, #8f5500)',
  'var(--color-danger, #b22a32)',
  'var(--color-text-secondary, #565975)',
]

const RADIUS = 54
const CIRCUMFERENCE = 2 * Math.PI * RADIUS

const totalSpendCents = computed(() =>
  props.categories.reduce((acc, c) => acc + c.totalCents, 0),
)

interface DonutSlice {
  category: string
  totalCents: number
  itemCount: number
  violationCount: number
  sharePct: number
  color: string
  dashLength: number
  dashOffset: number
}

const categorySlices = computed<DonutSlice[]>(() => {
  const total = totalSpendCents.value
  if (total <= 0) return []
  let offset = 0
  return props.categories.slice(0, 6).map((c, idx) => {
    const fraction = c.totalCents / total
    const sharePct = c.sharePct ?? Math.round(fraction * 100)
    const dashLength = Math.max(0, fraction * CIRCUMFERENCE)
    const slice: DonutSlice = {
      category: c.category,
      totalCents: c.totalCents,
      itemCount: c.itemCount,
      violationCount: c.violationCount ?? 0,
      sharePct,
      color: PALETTE[idx % PALETTE.length],
      dashLength,
      dashOffset: -offset,
    }
    offset += dashLength
    return slice
  })
})

const compliancePct = computed(() => {
  const c = props.compliance
  if (!c || c.totalItems === 0) return 100
  return Math.max(0, Math.min(100, c.compliancePct))
})

const complianceDash = computed(() => (compliancePct.value / 100) * CIRCUMFERENCE)
const complianceColor = computed(() => {
  if (compliancePct.value >= 90) return 'var(--color-success, #067246)'
  if (compliancePct.value >= 70) return 'var(--color-warning, #8f5500)'
  return 'var(--color-danger, #b22a32)'
})

const violationRows = computed(() => {
  const c = props.compliance
  const total = Math.max(1, c?.totalItems ?? 0)
  return [
    {
      label: 'Missing Receipt',
      count: c?.missingReceiptCount ?? 0,
      pct: Math.min(100, Math.round(((c?.missingReceiptCount ?? 0) / total) * 100)),
      tone: 'warning',
    },
    {
      label: 'Over Per-Item Cap',
      count: c?.overLimitCount ?? 0,
      pct: Math.min(100, Math.round(((c?.overLimitCount ?? 0) / total) * 100)),
      tone: 'danger',
    },
    {
      label: 'Disallowed Category',
      count: c?.disallowedCategoryCount ?? 0,
      pct: Math.min(100, Math.round(((c?.disallowedCategoryCount ?? 0) / total) * 100)),
      tone: 'sky',
    },
  ]
})
</script>

<template>
  <section class="ex-charts-grid" aria-label="Spend and policy compliance analytics">
    <article class="ex-card ex-card--padded ex-chart-card">
      <div class="ex-chart-card__head">
        <div>
          <h2 class="ex-card__title">Spend by Category</h2>
          <p class="ex-muted">Ledger distribution across active expense categories</p>
        </div>
        <span class="ex-chart-total">{{ formatMoney(totalSpendCents, currency || 'USD') }}</span>
      </div>

      <div v-if="categorySlices.length === 0" class="ex-chart-empty">
        <p class="ex-subtitle">No spend recorded yet — add line items or seed the demo workspace.</p>
      </div>

      <div v-else class="ex-donut-layout">
        <svg
          class="ex-donut-svg"
          viewBox="0 0 140 140"
          role="img"
          :aria-label="`Spend by category donut totaling ${formatMoney(totalSpendCents, currency || 'USD')}`"
        >
          <circle
            cx="70"
            cy="70"
            :r="RADIUS"
            fill="none"
            stroke="var(--color-surface-overlay, #eaeaf2)"
            stroke-width="16"
          />
          <circle
            v-for="slice in categorySlices"
            :key="slice.category"
            cx="70"
            cy="70"
            :r="RADIUS"
            fill="none"
            :stroke="slice.color"
            stroke-width="16"
            :stroke-dasharray="`${slice.dashLength} ${CIRCUMFERENCE}`"
            :stroke-dashoffset="slice.dashOffset"
            transform="rotate(-90 70 70)"
          />
          <text
            x="70"
            y="66"
            text-anchor="middle"
            class="ex-donut-center-value"
          >
            {{ categorySlices.length }}
          </text>
          <text
            x="70"
            y="82"
            text-anchor="middle"
            class="ex-donut-center-label"
          >
            {{ categorySlices.length === 1 ? 'category' : 'categories' }}
          </text>
        </svg>

        <ul class="ex-donut-legend">
          <li v-for="slice in categorySlices" :key="slice.category" class="ex-legend-row">
            <span class="ex-legend-swatch" :style="{ background: slice.color }" aria-hidden="true" />
            <div class="ex-legend-name">
              <span>{{ slice.category }}</span>
              <span v-if="slice.violationCount > 0" class="ex-legend-flag">
                {{ slice.violationCount }} flag{{ slice.violationCount === 1 ? '' : 's' }}
              </span>
            </div>
            <span class="ex-legend-pct">{{ slice.sharePct }}%</span>
            <span class="ex-legend-val">{{ formatMoney(slice.totalCents, currency || 'USD') }}</span>
          </li>
        </ul>
      </div>
    </article>

    <article class="ex-card ex-card--padded ex-chart-card">
      <div class="ex-chart-card__head">
        <div>
          <h2 class="ex-card__title">Policy Compliance</h2>
          <p class="ex-muted">
            {{ pluralize(compliance?.compliantItems ?? 0, 'item') }} compliant of
            {{ pluralize(compliance?.totalItems ?? 0, 'item') }}
          </p>
        </div>
        <span
          class="ex-tag"
          :class="compliancePct >= 90 ? 'ex-tag--success' : compliancePct >= 70 ? 'ex-tag--warning' : 'ex-tag--danger'"
        >
          {{ compliancePct }}% pass
        </span>
      </div>

      <div class="ex-donut-layout">
        <svg
          class="ex-donut-svg"
          viewBox="0 0 140 140"
          role="img"
          :aria-label="`Policy compliance rate ${compliancePct} percent`"
        >
          <circle
            cx="70"
            cy="70"
            :r="RADIUS"
            fill="none"
            stroke="var(--color-surface-overlay, #eaeaf2)"
            stroke-width="16"
          />
          <circle
            cx="70"
            cy="70"
            :r="RADIUS"
            fill="none"
            :stroke="complianceColor"
            stroke-width="16"
            stroke-linecap="butt"
            :stroke-dasharray="`${complianceDash} ${CIRCUMFERENCE}`"
            transform="rotate(-90 70 70)"
          />
          <text
            x="70"
            y="66"
            text-anchor="middle"
            class="ex-donut-center-value"
          >
            {{ compliancePct }}%
          </text>
          <text
            x="70"
            y="82"
            text-anchor="middle"
            class="ex-donut-center-label"
          >
            compliant
          </text>
        </svg>

        <div class="ex-compliance-bars">
          <div v-for="row in violationRows" :key="row.label" class="ex-bar-row">
            <div class="ex-bar-meta">
              <span class="ex-compliance-label">{{ row.label }}</span>
              <span class="ex-compliance-count">{{ row.count }}</span>
            </div>
            <div class="ex-bar-track" role="progressbar" :aria-valuenow="row.pct" aria-valuemin="0" aria-valuemax="100">
              <div
                class="ex-bar-fill"
                :class="`ex-bar-fill--${row.tone}`"
                :style="{ width: `${row.count > 0 ? Math.max(8, row.pct) : 0}%` }"
              />
            </div>
          </div>
          <p class="ex-muted" style="margin: 2px 0 0">
            {{
              (compliance?.violatingItems ?? 0) === 0
                ? 'All recorded expenses meet policy rules.'
                : `${pluralize(compliance?.violatingItems ?? 0, 'item')} require reviewer attention.`
            }}
          </p>
        </div>
      </div>
    </article>
  </section>
</template>
