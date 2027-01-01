<script setup lang="ts">
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import { createWatchedRefreshTimer } from '@portal/portalkit/watchRefresh'
import {
  BarChart3,
  Building2,
  CalendarClock,
  CheckCircle2,
  DollarSign,
  ShieldAlert,
  ShieldCheck,
} from 'lucide-vue-next'
import { computed, onScopeDispose, ref } from 'vue'
import {
  formatBpsPercent,
  formatCurrencyCents,
  formatShortDate,
  labelCase,
  pluralize,
  riskTone,
  type IntegrationsResponse,
  type OverviewResponse,
} from '../addon'
import { errorMessage, type VendorsAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import TprmCopilotDrawer from '../components/TprmCopilotDrawer.vue'
import type { VendorsContext } from '../context'
import {
  emptyCompanions,
  fetchCompanionIntegrations,
  publishVendorsViewState,
  type CompanionIntegrations,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: VendorsAPI
  ctx: VendorsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const data = ref<OverviewResponse | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const companions = ref<CompanionIntegrations>(emptyCompanions())
const integrationsLoading = ref(false)
const copilotOpen = ref(false)
const hoveredCat = ref<string | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const CATEGORY_COLORS = [
  'var(--color-accent, #6b48e8)',
  'var(--addon-tint-sky, #0284c7)',
  'var(--color-success, #067246)',
  'var(--color-warning, #c2820a)',
  'var(--color-danger, #b22a32)',
  'var(--color-text-secondary, #565975)',
  'var(--color-text-muted, #7d8199)',
]

async function loadIntegrations() {
  integrationsLoading.value = true
  try {
    const [integ, comp] = await Promise.all([
      props.api.integrations().catch(() => null),
      fetchCompanionIntegrations(props.ctx),
    ])
    integrations.value = integ
    companions.value = comp
  } finally {
    integrationsLoading.value = false
  }
}

async function load() {
  loading.value = true
  error.value = null
  try {
    data.value = await props.api.overview()
    loaded.value = true
    publishVendorsViewState(props.ctx, 'spend-analytics')
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

const timer = createWatchedRefreshTimer(
  () => {
    void load()
  },
  () => 30000,
  () => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }),
  { failed: () => Boolean(error.value) },
)
void load()
void loadIntegrations()
timer.schedule()
onScopeDispose(() => timer.stop())

// SVG Donut chart slices for Spend by Category
const DONUT_RADIUS = 56
const DONUT_CIRC = 2 * Math.PI * DONUT_RADIUS

interface DonutSlice {
  key: string
  vendorCount: number
  annualSpendCents: number
  shareBps: number
  color: string
  dashArray: string
  dashOffset: number
}

const categorySlices = computed<DonutSlice[]>(() => {
  const buckets = data.value?.spend.byCategory ?? []
  const total = data.value?.spend.totalAnnualSpendCents ?? 0
  if (!buckets.length || total <= 0) return []
  let offset = 0
  return buckets.map((b, idx) => {
    const frac = b.annualSpendCents / total
    const segLen = Math.max(0, frac * DONUT_CIRC)
    const slice: DonutSlice = {
      key: b.key,
      vendorCount: b.vendorCount,
      annualSpendCents: b.annualSpendCents,
      shareBps: b.shareBps,
      color: CATEGORY_COLORS[idx % CATEGORY_COLORS.length],
      dashArray: `${Math.max(0, segLen - 1.5)} ${DONUT_CIRC}`,
      dashOffset: -offset,
    }
    offset += segLen
    return slice
  })
})

const activeDonutLabel = computed(() => {
  if (!data.value) return { title: 'Total', value: '$0', sub: '' }
  if (hoveredCat.value) {
    const found = categorySlices.value.find(s => s.key === hoveredCat.value)
    if (found) {
      return {
        title: labelCase(found.key),
        value: formatCurrencyCents(found.annualSpendCents),
        sub: formatBpsPercent(found.shareBps),
      }
    }
  }
  return {
    title: 'Annual spend',
    value: formatCurrencyCents(data.value.spend.totalAnnualSpendCents),
    sub: pluralize(data.value.spend.byCategory.length, 'category', 'categories'),
  }
})

// SVG Horizontal Bar Chart data for Spend by Risk Tier
const tierBars = computed(() => {
  const buckets = data.value?.spend.byRiskTier ?? []
  const maxVal = Math.max(1, ...buckets.map(b => b.annualSpendCents))
  const rowH = 38
  return {
    height: Math.max(84, buckets.length * rowH + 16),
    items: buckets.map((b, i) => ({
      ...b,
      y: 8 + i * rowH,
      barWidthPct: Math.max(2, Math.round((b.annualSpendCents / maxVal) * 100)),
      barPx: Math.max(6, Math.round((b.annualSpendCents / maxVal) * 260)),
      tone: riskTone(b.key),
    })),
  }
})

function tierFill(tone: string): string {
  switch (tone) {
    case 'danger':
      return 'var(--color-danger, #b22a32)'
    case 'warning':
      return 'var(--color-warning, #c2820a)'
    case 'success':
      return 'var(--color-success, #067246)'
    default:
      return 'var(--addon-tint-sky, #0284c7)'
  }
}

// Renewal Radar SVG Timeline (-20d .. +45d) with collision-free lane packing
const radarLayout = computed(() => {
  const items = [...(data.value?.watchlist ?? [])]
    .sort((a, b) => a.daysLeft - b.daysLeft)
    .slice(0, 10)
  const minD = -20
  const maxD = 45
  const span = maxD - minD
  const left = 40
  const right = 680
  const w = right - left
  const lanes: Array<Array<{ x1: number; x2: number }>> = []
  const points = items.map(item => {
    const clamped = Math.max(minD, Math.min(maxD, item.daysLeft))
    const x = left + ((clamped - minD) / span) * w
    const rawName = (item.displayName || item.vendorName).replace(/^Amazon Web Services$/i, 'AWS')
    const shortName = rawName.length > 16 ? `${rawName.slice(0, 15)}…` : rawName
    const label = `${shortName} · ${item.kind.toUpperCase()}`
    const estW = Math.max(88, label.length * 6.4 + 18)
    const alignEnd = x + estW > right
    const x1 = alignEnd ? x - estW : x - 8
    const x2 = alignEnd ? x + 8 : x + estW

    let laneIdx = 0
    while (laneIdx < lanes.length) {
      const collides = lanes[laneIdx].some(seg => !(x2 + 12 < seg.x1 || x1 - 12 > seg.x2))
      if (!collides) break
      laneIdx++
    }
    if (!lanes[laneIdx]) lanes[laneIdx] = []
    lanes[laneIdx].push({ x1, x2 })
    return { ...item, x, y: 26 + laneIdx * 26, label, alignEnd }
  })
  const laneCount = Math.max(2, lanes.length)
  const axisY = 26 + laneCount * 26 + 6
  return { points, axisY, height: axisY + 24 }
})

const radarTodayX = 40 + ((0 - -20) / 65) * 640

// Compliance posture fallback when older API omits compliancePosture
const posture = computed(() => {
  if (data.value?.compliancePosture) return data.value.compliancePosture
  const rows = data.value?.vendors ?? []
  let soc2Valid = 0
  let soc2ExpiringSoon = 0
  let soc2Expired = 0
  let soc2Missing = 0
  let dpaSigned = 0
  let dpaExpired = 0
  let dpaMissing = 0
  let ssoEnabled = 0
  let ssoMissing = 0
  let subprocessors = 0
  let totalActive = 0
  for (const r of rows) {
    if (r.vendor.spec?.status === 'deprecated') continue
    totalActive++
    if (r.expiry.soc2Expired) soc2Expired++
    else if (r.expiry.soc2ExpiringSoon) soc2ExpiringSoon++
    else if (r.expiry.soc2Missing) soc2Missing++
    else soc2Valid++
    if (r.vendor.spec?.dpaSigned) {
      dpaSigned++
      if (r.expiry.dpaExpired) dpaExpired++
    } else {
      dpaMissing++
    }
    if (r.vendor.spec?.ssoEnabled) ssoEnabled++
    else ssoMissing++
    if (r.vendor.spec?.subprocessor) subprocessors++
  }
  return {
    totalActive,
    soc2Valid,
    soc2ExpiringSoon,
    soc2Expired,
    soc2Missing,
    dpaSigned,
    dpaExpired,
    dpaMissing,
    ssoEnabled,
    ssoMissing,
    subprocessors,
  }
})

function pct(num: number, den: number): number {
  if (den <= 0) return 0
  return Math.round((num / den) * 100)
}

function barWidth(shareBps: number): string {
  return `${Math.min(100, Math.max(2, Math.round(shareBps / 100)))}%`
}
</script>

<template>
  <ResourcePage
    title="Spend & compliance analytics"
    subtitle="Exact annual and monthly SaaS spend rollups, category/risk SVG charts, renewal radar, and SOC 2 / DPA compliance posture."
    kind="Vendors"
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :retryable="true"
    @retry="load"
  >
    <ConnectedAppsBar
      :integrations="integrations"
      :companions="companions"
      :loading="integrationsLoading"
      @open-copilot="copilotOpen = true"
    />

    <div class="vn-subnav">
      <a :href="href('vendors')" @click="go('vendors', $event)">
        <Building2 :size="14" />
        <span>Registry</span>
      </a>
      <a class="is-active" :href="href('spend')" @click="go('spend', $event)">
        <BarChart3 :size="14" />
        <span>Spend &amp; Analytics</span>
      </a>
    </div>

    <template v-if="data">
      <div class="vn-kpi-grid vn-kpi-grid--4">
        <div class="vn-kpi-card">
          <div class="vn-kpi-head">
            <span class="vn-kpi-label">Active annual spend</span>
            <DollarSign :size="15" class="vn-kpi-icon vn-kpi-icon--accent" />
          </div>
          <div class="vn-kpi-value">{{ formatCurrencyCents(data.spend.totalAnnualSpendCents) }}</div>
          <div class="vn-kpi-sub">Deprecated vendors excluded</div>
        </div>
        <div class="vn-kpi-card">
          <div class="vn-kpi-head">
            <span class="vn-kpi-label">Monthly run rate</span>
            <DollarSign :size="15" class="vn-kpi-icon" />
          </div>
          <div class="vn-kpi-value">{{ formatCurrencyCents(data.spend.totalMonthlySpendCents) }}</div>
          <div class="vn-kpi-sub">Exact integer cents ÷ 12</div>
        </div>
        <div class="vn-kpi-card">
          <div class="vn-kpi-head">
            <span class="vn-kpi-label">Average risk score</span>
            <ShieldAlert :size="15" class="vn-kpi-icon vn-kpi-icon--warning" />
          </div>
          <div class="vn-kpi-value">{{ data.kpis.averageRiskScore }}</div>
          <div class="vn-kpi-sub">{{ data.kpis.criticalRiskCount }} critical · {{ data.kpis.highRiskCount }} high</div>
        </div>
        <div class="vn-kpi-card">
          <div class="vn-kpi-head">
            <span class="vn-kpi-label">Upcoming expirations</span>
            <CalendarClock :size="15" class="vn-kpi-icon vn-kpi-icon--danger" />
          </div>
          <div class="vn-kpi-value">{{ data.watchlist.length }}</div>
          <div class="vn-kpi-sub">SOC 2, DPA &amp; renewals ≤ 45d</div>
        </div>
      </div>

      <!-- Spend-by-Category Donut & Risk-Tier SVG Charts -->
      <div class="vn-detail-grid">
        <div class="k-card">
          <div class="vn-card-head">
            <h2 class="vn-card-title">Spend by category</h2>
            <span class="vn-pill vn-pill--muted">{{ pluralize(data.spend.byCategory.length, 'category', 'categories') }}</span>
          </div>
          <div class="vn-chart-panel">
            <div v-if="categorySlices.length > 0" class="vn-donut-layout">
              <svg
                class="vn-donut-svg"
                viewBox="0 0 148 148"
                width="148"
                height="148"
                role="img"
                aria-label="Spend by category donut chart"
              >
                <circle
                  cx="74"
                  cy="74"
                  :r="DONUT_RADIUS"
                  fill="none"
                  stroke="var(--color-surface-overlay, #eaeaf2)"
                  stroke-width="18"
                />
                <circle
                  v-for="slice in categorySlices"
                  :key="slice.key"
                  cx="74"
                  cy="74"
                  :r="DONUT_RADIUS"
                  fill="none"
                  :stroke="slice.color"
                  :stroke-width="hoveredCat === slice.key ? 22 : 18"
                  :stroke-dasharray="slice.dashArray"
                  :stroke-dashoffset="slice.dashOffset"
                  transform="rotate(-90 74 74)"
                  class="vn-donut-slice"
                  @mouseenter="hoveredCat = slice.key"
                  @mouseleave="hoveredCat = null"
                />
                <text x="74" y="67" text-anchor="middle" class="vn-donut-center-label">{{ activeDonutLabel.title }}</text>
                <text x="74" y="83" text-anchor="middle" class="vn-donut-center-val">{{ activeDonutLabel.value }}</text>
                <text x="74" y="96" text-anchor="middle" class="vn-donut-center-sub">{{ activeDonutLabel.sub }}</text>
              </svg>

              <div class="vn-donut-legend">
                <div
                  v-for="slice in categorySlices"
                  :key="slice.key"
                  class="vn-legend-row"
                  :class="{ 'is-active': hoveredCat === slice.key }"
                  @mouseenter="hoveredCat = slice.key"
                  @mouseleave="hoveredCat = null"
                >
                  <span class="vn-legend-swatch" :style="{ background: slice.color }" />
                  <span class="vn-legend-name">{{ labelCase(slice.key) }}</span>
                  <span class="vn-legend-count">{{ slice.vendorCount }}</span>
                  <span class="vn-legend-val">{{ formatCurrencyCents(slice.annualSpendCents) }}</span>
                  <span class="vn-legend-pct">{{ formatBpsPercent(slice.shareBps) }}</span>
                </div>
              </div>
            </div>
            <p v-else class="vn-subtitle">No active vendor spend recorded.</p>
          </div>
        </div>

        <div class="k-card">
          <div class="vn-card-head">
            <h2 class="vn-card-title">Spend by risk tier</h2>
            <span class="vn-pill vn-pill--muted">{{ pluralize(data.spend.byRiskTier.length, 'tier') }}</span>
          </div>
          <div class="vn-chart-panel">
            <svg
              v-if="tierBars.items.length > 0"
              class="vn-risk-svg"
              :viewBox="`0 0 460 ${tierBars.height}`"
              role="img"
              aria-label="Spend by risk tier bar chart"
            >
              <g v-for="item in tierBars.items" :key="item.key" :transform="`translate(0, ${item.y})`">
                <text x="0" y="17" class="vn-svg-label">{{ labelCase(item.key) }}</text>
                <text x="76" y="17" class="vn-svg-muted">{{ item.vendorCount }}v</text>
                <rect
                  x="104"
                  y="6"
                  width="260"
                  height="14"
                  rx="4"
                  fill="var(--color-surface-overlay, #eaeaf2)"
                />
                <rect
                  x="104"
                  y="6"
                  :width="item.barPx"
                  height="14"
                  rx="4"
                  :fill="tierFill(item.tone)"
                />
                <text x="456" y="17" text-anchor="end" class="vn-svg-val">{{ formatCurrencyCents(item.annualSpendCents) }}</text>
              </g>
            </svg>
            <p v-else class="vn-subtitle">No active vendor spend recorded.</p>
          </div>
        </div>
      </div>

      <!-- SOC 2 / DPA / SSO Compliance Checklist Matrix -->
      <div class="k-card">
        <div class="vn-card-head">
          <h2 class="vn-card-title">
            <ShieldCheck :size="15" />
            <span>SOC 2 / DPA / SSO compliance checklist</span>
          </h2>
          <span class="vn-pill vn-pill--accent">{{ pluralize(posture.totalActive, 'active vendor') }}</span>
        </div>
        <div class="vn-posture-grid">
          <div class="vn-posture-card">
            <div class="vn-posture-card-head">
              <span class="vn-posture-card-title">SOC 2 Type II Attestation</span>
              <span class="vn-pill" :class="posture.soc2Expired > 0 ? 'vn-pill--danger' : posture.soc2ExpiringSoon > 0 ? 'vn-pill--warning' : 'vn-pill--success'">
                {{ pct(posture.soc2Valid, posture.totalActive) }}% current
              </span>
            </div>
            <div class="vn-bar-track">
              <div class="vn-bar-fill vn-bar-fill--success" :style="{ width: `${pct(posture.soc2Valid, posture.totalActive)}%` }" />
            </div>
            <div class="vn-posture-stats">
              <span><strong>{{ posture.soc2Valid }}</strong> valid</span>
              <span><strong>{{ posture.soc2ExpiringSoon }}</strong> ≤ 45d</span>
              <span><strong>{{ posture.soc2Expired }}</strong> expired</span>
              <span><strong>{{ posture.soc2Missing }}</strong> missing</span>
            </div>
          </div>

          <div class="vn-posture-card">
            <div class="vn-posture-card-head">
              <span class="vn-posture-card-title">Signed DPA Coverage</span>
              <span class="vn-pill" :class="posture.dpaMissing > 0 || posture.dpaExpired > 0 ? 'vn-pill--warning' : 'vn-pill--success'">
                {{ pct(posture.dpaSigned, posture.totalActive) }}% signed
              </span>
            </div>
            <div class="vn-bar-track">
              <div class="vn-bar-fill vn-bar-fill--sky" :style="{ width: `${pct(posture.dpaSigned, posture.totalActive)}%` }" />
            </div>
            <div class="vn-posture-stats">
              <span><strong>{{ posture.dpaSigned }}</strong> signed</span>
              <span><strong>{{ posture.dpaExpired }}</strong> expired</span>
              <span><strong>{{ posture.dpaMissing }}</strong> missing</span>
              <span><strong>{{ posture.subprocessors }}</strong> subprocessors</span>
            </div>
          </div>

          <div class="vn-posture-card">
            <div class="vn-posture-card-head">
              <span class="vn-posture-card-title">SSO / SAML Enforcement</span>
              <span class="vn-pill" :class="posture.ssoMissing > 0 ? 'vn-pill--warning' : 'vn-pill--success'">
                {{ pct(posture.ssoEnabled, posture.totalActive) }}% enforced
              </span>
            </div>
            <div class="vn-bar-track">
              <div class="vn-bar-fill vn-bar-fill--accent" :style="{ width: `${pct(posture.ssoEnabled, posture.totalActive)}%` }" />
            </div>
            <div class="vn-posture-stats">
              <span class="vn-inline-ok"><CheckCircle2 :size="12" /> <strong>{{ posture.ssoEnabled }}</strong> SSO on</span>
              <span><strong>{{ posture.ssoMissing }}</strong> SSO missing</span>
            </div>
          </div>
        </div>
      </div>

      <!-- Renewal Radar SVG Timeline -->
      <div class="k-card">
        <div class="vn-card-head">
          <h2 class="vn-card-title">
            <CalendarClock :size="15" />
            <span>Renewal &amp; compliance radar</span>
          </h2>
          <span class="vn-pill" :class="data.watchlist.length > 0 ? 'vn-pill--warning' : 'vn-pill--success'">
            {{ pluralize(data.watchlist.length, 'milestone') }}
          </span>
        </div>

        <div v-if="radarLayout.points.length > 0" class="vn-chart-panel vn-radar-wrap">
          <svg
            class="vn-radar-svg"
            :viewBox="`0 0 720 ${radarLayout.height}`"
            role="img"
            aria-label="Renewal and compliance milestone timeline"
          >
            <line x1="40" :y1="radarLayout.axisY" x2="680" :y2="radarLayout.axisY" stroke="var(--color-border-default, #dfdeeb)" stroke-width="1" />
            <line
              :x1="radarTodayX"
              y1="10"
              :x2="radarTodayX"
              :y2="radarLayout.axisY"
              stroke="var(--color-danger, #b22a32)"
              stroke-width="1.5"
              stroke-dasharray="4 3"
            />
            <text :x="radarTodayX" :y="radarLayout.axisY + 16" text-anchor="middle" class="vn-svg-danger">Today</text>
            <text x="40" :y="radarLayout.axisY + 16" text-anchor="start" class="vn-svg-muted">-20d</text>
            <text x="385" :y="radarLayout.axisY + 16" text-anchor="middle" class="vn-svg-muted">+15d</text>
            <text x="532" :y="radarLayout.axisY + 16" text-anchor="middle" class="vn-svg-muted">+30d</text>
            <text x="680" :y="radarLayout.axisY + 16" text-anchor="end" class="vn-svg-muted">+45d</text>

            <g
              v-for="pt in radarLayout.points"
              :key="`${pt.vendorName}:${pt.kind}:${pt.date}`"
              class="vn-radar-point"
              @click="go(`vendors/${encodeURIComponent(pt.vendorName)}`)"
            >
              <line :x1="pt.x" :y1="pt.y" :x2="pt.x" :y2="radarLayout.axisY" stroke="var(--color-border-subtle, #e7e6f1)" stroke-width="1" />
              <circle
                :cx="pt.x"
                :cy="pt.y"
                r="5.5"
                :fill="pt.expired ? 'var(--color-danger, #b22a32)' : pt.kind === 'renewal' ? 'var(--color-accent, #6b48e8)' : 'var(--color-warning, #c2820a)'"
              />
              <text
                :x="pt.alignEnd ? pt.x - 10 : pt.x + 10"
                :y="pt.y + 4"
                :text-anchor="pt.alignEnd ? 'end' : 'start'"
                class="vn-svg-label-sm"
              >
                {{ pt.label }}
              </text>
            </g>
          </svg>
        </div>

        <div v-if="data.watchlist.length > 0" class="vn-table-wrap">
          <table class="k-table">
            <colgroup>
              <col style="width: 30%;" />
              <col style="width: 15%;" />
              <col style="width: 16%;" />
              <col style="width: 15%;" />
              <col style="width: 14%;" />
              <col style="width: 96px;" />
            </colgroup>
            <thead>
              <tr>
                <th>Vendor</th>
                <th>Type</th>
                <th>Date</th>
                <th>Urgency</th>
                <th>Risk tier</th>
                <th class="vn-actions">Action</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="item in data.watchlist" :key="`${item.vendorName}:${item.kind}:${item.date}`">
                <td>
                  <a
                    class="vn-primary-link"
                    :href="href(`vendors/${encodeURIComponent(item.vendorName)}`)"
                    @click="go(`vendors/${encodeURIComponent(item.vendorName)}`, $event)"
                  >
                    {{ item.displayName || item.vendorName }}
                  </a>
                  <span v-if="item.autoRenew" class="vn-subtitle">Auto-renew enabled</span>
                </td>
                <td><span class="vn-pill vn-pill--muted">{{ item.kind.toUpperCase() }}</span></td>
                <td class="vn-subtitle">{{ formatShortDate(item.date) }}</td>
                <td>
                  <span class="vn-pill" :class="item.expired ? 'vn-pill--danger' : 'vn-pill--warning'">
                    {{ item.expired ? `${Math.abs(item.daysLeft)}d overdue` : item.daysLeft === 0 ? 'Today' : `${item.daysLeft}d left` }}
                  </span>
                </td>
                <td><span class="vn-pill" :class="`vn-pill--${riskTone(item.riskTier)}`">{{ labelCase(item.riskTier) }}</span></td>
                <td class="vn-actions">
                  <a
                    class="k-btn k-btn--ghost k-btn--sm"
                    :href="href(`vendors/${encodeURIComponent(item.vendorName)}`)"
                    @click="go(`vendors/${encodeURIComponent(item.vendorName)}`, $event)"
                  >
                    Open
                  </a>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="vn-empty">
          <span class="vn-empty-desc">All SOC 2 reports, DPAs, and contract renewals are clear beyond 45 days.</span>
        </div>
      </div>

      <!-- Spend by Department -->
      <div class="k-card">
        <div class="vn-card-head">
          <h2 class="vn-card-title">Spend by department</h2>
          <span class="vn-pill vn-pill--muted">{{ pluralize(data.spend.byDepartment.length, 'department') }}</span>
        </div>
        <div class="vn-chart-panel">
          <div v-if="data.spend.byDepartment.length > 0" class="vn-bar-list">
            <div v-for="bucket in data.spend.byDepartment" :key="bucket.key" class="vn-bar-row">
              <div class="vn-bar-meta">
                <span class="vn-bar-label">
                  {{ bucket.key }}
                  <span class="vn-bar-sub">({{ pluralize(bucket.vendorCount, 'vendor') }})</span>
                </span>
                <span class="vn-bar-amount">
                  {{ formatCurrencyCents(bucket.annualSpendCents) }}
                  <span class="vn-bar-sub">{{ formatBpsPercent(bucket.shareBps) }}</span>
                </span>
              </div>
              <div class="vn-bar-track">
                <div class="vn-bar-fill vn-bar-fill--accent" :style="{ width: barWidth(bucket.shareBps) }" />
              </div>
            </div>
          </div>
          <p v-else class="vn-subtitle">No active vendor spend recorded.</p>
        </div>
      </div>
    </template>

    <TprmCopilotDrawer
      v-model:open="copilotOpen"
      :ctx="ctx"
      scope-label="Analytics"
      :context-hint="data ? `Annual spend ${formatCurrencyCents(data.spend.totalAnnualSpendCents)}, ${data.spend.byCategory.length} categories, ${data.watchlist.length} upcoming expirations.` : ''"
    />
  </ResourcePage>
</template>
