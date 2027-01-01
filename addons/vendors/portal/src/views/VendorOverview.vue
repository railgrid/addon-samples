<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import { toast } from '@portal/portalkit/toast'
import { createWatchedRefreshTimer } from '@portal/portalkit/watchRefresh'
import {
  AlertTriangle,
  BarChart3,
  Building2,
  CalendarClock,
  DollarSign,
  Download,
  Plus,
  Search,
  ShieldAlert,
  Sparkles,
} from 'lucide-vue-next'
import { computed, onScopeDispose, ref } from 'vue'
import {
  CATEGORY_OPTIONS,
  RISK_TIER_OPTIONS,
  STATUS_OPTIONS,
  formatCurrencyCents,
  formatShortDate,
  labelCase,
  newVendorObject,
  pluralize,
  riskTone,
  type IntegrationsResponse,
  type OverviewResponse,
  type Vendor,
  type VendorOverviewRow,
} from '../addon'
import { errorMessage, type VendorsAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import TprmCopilotDrawer from '../components/TprmCopilotDrawer.vue'
import type { VendorsContext } from '../context'
import {
  emptyCompanions,
  fetchCompanionIntegrations,
  matchContractsToVendor,
  publishVendorsViewState,
  type CompanionIntegrations,
} from '../lib/railgridIntegrations'
import VendorFormModal from './VendorFormModal.vue'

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
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const seeding = ref(false)
const exporting = ref(false)
const createOpen = ref(false)

const search = ref('')
const filterCategory = ref('')
const filterTier = ref('')
const filterStatus = ref('')

const categoryFilterOptions = [{ value: '', label: 'All categories' }, ...CATEGORY_OPTIONS]
const tierFilterOptions = [{ value: '', label: 'All risk tiers' }, ...RISK_TIER_OPTIONS]
const statusFilterOptions = [{ value: '', label: 'All statuses' }, ...STATUS_OPTIONS]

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
    publishVendorsViewState(props.ctx, 'registry')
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

function matchedContractsCount(vendor: Vendor): number {
  if (!companions.value.contracts.available) return 0
  return matchContractsToVendor(vendor, companions.value.contracts.items).length
}

const filteredVendors = computed<VendorOverviewRow[]>(() => {
  const rows = data.value?.vendors ?? []
  const q = search.value.trim().toLowerCase()
  return rows.filter(row => {
    const v = row.vendor
    if (filterCategory.value && v.spec?.category !== filterCategory.value) return false
    if (filterTier.value && row.computedTier !== filterTier.value && v.spec?.riskTier !== filterTier.value) return false
    if (filterStatus.value && v.spec?.status !== filterStatus.value) return false
    if (q) {
      const hay = [v.metadata.name, v.spec?.displayName, v.spec?.domain, v.spec?.department, v.spec?.ownerEmail]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

function dateInDays(days: number): string {
  const d = new Date(Date.now() + days * 24 * 60 * 60 * 1000)
  return d.toISOString().slice(0, 10)
}

async function seedDemo() {
  if (seeding.value) return
  seeding.value = true
  try {
    const existing = new Set((data.value?.vendors ?? []).map(r => r.vendor.metadata.name))
    const demoSpecs = [
      {
        name: 'snowflake-cloud',
        displayName: 'Snowflake',
        domain: 'snowflake.com',
        category: 'data' as const,
        department: 'Data Platform',
        ownerEmail: 'data-eng@acme.example',
        status: 'active' as const,
        riskTier: 'critical' as const,
        dataClassification: 'restricted' as const,
        annualSpendCents: 18400000,
        contractStartDate: dateInDays(-320),
        renewalDate: dateInDays(28),
        autoRenew: true,
        soc2ExpiresAt: dateInDays(19),
        dpaSigned: true,
        dpaExpiresAt: dateInDays(210),
        ssoEnabled: true,
        subprocessor: true,
        notes: 'Primary analytics warehouse processing customer telemetry and billing records.',
      },
      {
        name: 'okta-identity',
        displayName: 'Okta Workforce',
        domain: 'okta.com',
        category: 'security' as const,
        department: 'Security',
        ownerEmail: 'iam@acme.example',
        status: 'active' as const,
        riskTier: 'high' as const,
        dataClassification: 'confidential' as const,
        annualSpendCents: 9600000,
        contractStartDate: dateInDays(-200),
        renewalDate: dateInDays(165),
        autoRenew: true,
        soc2ExpiresAt: dateInDays(260),
        dpaSigned: true,
        dpaExpiresAt: dateInDays(300),
        ssoEnabled: true,
        subprocessor: false,
        notes: 'Enterprise IdP for SAML/OIDC SSO and SCIM lifecycle.',
      },
      {
        name: 'acme-billing-sync',
        displayName: 'LedgerPulse',
        domain: 'ledgerpulse.io',
        category: 'finance' as const,
        department: 'Finance',
        ownerEmail: 'finops@acme.example',
        status: 'under_review' as const,
        riskTier: 'high' as const,
        dataClassification: 'restricted' as const,
        annualSpendCents: 4200000,
        contractStartDate: dateInDays(-100),
        renewalDate: dateInDays(265),
        autoRenew: false,
        soc2ExpiresAt: dateInDays(-12),
        dpaSigned: false,
        dpaExpiresAt: '',
        ssoEnabled: false,
        subprocessor: true,
        notes: 'Pending SOC 2 renewal report and signed DPA before expanding seat count.',
      },
      {
        name: 'linear-app',
        displayName: 'Linear',
        domain: 'linear.app',
        category: 'devtools' as const,
        department: 'Engineering',
        ownerEmail: 'eng-ops@acme.example',
        status: 'active' as const,
        riskTier: 'medium' as const,
        dataClassification: 'internal' as const,
        annualSpendCents: 2880000,
        contractStartDate: dateInDays(-140),
        renewalDate: dateInDays(225),
        autoRenew: true,
        soc2ExpiresAt: dateInDays(180),
        dpaSigned: true,
        dpaExpiresAt: dateInDays(180),
        ssoEnabled: true,
        subprocessor: false,
        notes: 'Issue tracking and engineering roadmap workflows.',
      },
      {
        name: 'aws-us-east',
        displayName: 'Amazon Web Services',
        domain: 'aws.amazon.com',
        category: 'infrastructure' as const,
        department: 'Platform',
        ownerEmail: 'infra@acme.example',
        status: 'active' as const,
        riskTier: 'critical' as const,
        dataClassification: 'restricted' as const,
        annualSpendCents: 42000000,
        contractStartDate: dateInDays(-300),
        renewalDate: dateInDays(41),
        autoRenew: false,
        soc2ExpiresAt: dateInDays(145),
        dpaSigned: true,
        dpaExpiresAt: dateInDays(34),
        ssoEnabled: true,
        subprocessor: true,
        notes: 'Core cloud infrastructure under Enterprise Discount Program.',
      },
    ]

    let created = 0
    for (const { name, ...spec } of demoSpecs) {
      if (existing.has(name)) continue
      await props.api.createVendor(newVendorObject(name, spec))
      created++
    }

    if (!existing.has('acme-billing-sync')) {
      const started = await props.api.startReview('acme-billing-sync', {
        title: 'LedgerPulse annual compliance review',
        reviewType: 'annual',
        reviewerEmail: 'security@acme.example',
        targetDate: dateInDays(14),
      })
      await props.api.recordAssessment(started.review.metadata.name, {
        controlCode: 'ACC-01',
        result: 'fail',
        severity: 'high',
        findingNote: 'SAML SSO requires enterprise add-on upgrade.',
        remediationDue: dateInDays(30),
        remediationStatus: 'open',
      })
      await props.api.recordAssessment(started.review.metadata.name, {
        controlCode: 'ENC-01',
        result: 'fail',
        severity: 'critical',
        findingNote: 'Customer key rotation policy not yet documented.',
        remediationDue: dateInDays(10),
        remediationStatus: 'open',
      })
      await props.api.recordAssessment(started.review.metadata.name, {
        controlCode: 'CMP-01',
        result: 'pass',
        findingNote: 'Bridge letter provided while Type II audit completes.',
      })
    }

    toast('ok', created > 0 ? `Seeded ${pluralize(created, 'demo vendor')} and a sample review.` : 'Demo vendors already exist.')
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    seeding.value = false
  }
}

async function handleExport() {
  if (exporting.value) return
  exporting.value = true
  try {
    const csv = await props.api.exportCsv()
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'vendors-export.csv'
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
    toast('ok', 'Exported vendors CSV.')
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    exporting.value = false
  }
}

function onSaved(vendor: Vendor) {
  toast('ok', `Saved ${vendor.spec?.displayName || vendor.metadata.name}.`)
  void load()
}

function daysLabel(days: number): string {
  if (days < 0) return `${Math.abs(days)}d overdue`
  if (days === 0) return 'Due today'
  return `In ${days}d`
}
</script>

<template>
  <ResourcePage
    title="Vendor registry"
    subtitle="SaaS spend, renewal watchlist, SOC 2 & DPA posture, and security review risk scoring."
    kind="Vendors"
    variant="collection"
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :retryable="true"
    @retry="load"
  >
    <template #actions>
      <div class="vn-header-actions">
        <button
          v-if="!data || data.vendors.length === 0"
          type="button"
          class="k-btn k-btn--ghost vn-btn-inline"
          :disabled="seeding"
          @click="seedDemo"
        >
          <Sparkles :size="14" />
          <span>{{ seeding ? 'Seeding…' : 'Seed demo' }}</span>
        </button>
        <button type="button" class="k-btn k-btn--ghost vn-btn-inline" :disabled="exporting" @click="handleExport">
          <Download :size="14" />
          <span>Export CSV</span>
        </button>
        <button type="button" class="k-btn k-btn--primary vn-btn-inline" @click="createOpen = true">
          <Plus :size="14" />
          <span>New vendor</span>
        </button>
      </div>
    </template>

    <ConnectedAppsBar
      :integrations="integrations"
      :companions="companions"
      :loading="integrationsLoading"
      @open-copilot="copilotOpen = true"
    />

    <div class="vn-subnav">
      <a class="is-active" :href="href('vendors')" @click="go('vendors', $event)">
        <Building2 :size="14" />
        <span>Registry</span>
      </a>
      <a :href="href('spend')" @click="go('spend', $event)">
        <BarChart3 :size="14" />
        <span>Spend &amp; Analytics</span>
      </a>
    </div>

    <div v-if="data" class="vn-kpi-grid">
      <div class="vn-kpi-card">
        <div class="vn-kpi-head">
          <span class="vn-kpi-label">Total vendors</span>
          <Building2 :size="15" class="vn-kpi-icon vn-kpi-icon--accent" />
        </div>
        <div class="vn-kpi-value">{{ data.kpis.totalVendors }}</div>
        <div class="vn-kpi-sub">{{ pluralize(data.kpis.reviewCount, 'security review') }}</div>
      </div>

      <div class="vn-kpi-card">
        <div class="vn-kpi-head">
          <span class="vn-kpi-label">Annual spend</span>
          <DollarSign :size="15" class="vn-kpi-icon vn-kpi-icon--accent" />
        </div>
        <div class="vn-kpi-value">{{ formatCurrencyCents(data.kpis.totalAnnualSpendCents) }}</div>
        <div class="vn-kpi-sub">{{ formatCurrencyCents(data.kpis.totalMonthlySpendCents) }} / mo avg</div>
      </div>

      <div class="vn-kpi-card">
        <div class="vn-kpi-head">
          <span class="vn-kpi-label">Critical / High risk</span>
          <ShieldAlert :size="15" class="vn-kpi-icon vn-kpi-icon--danger" />
        </div>
        <div class="vn-kpi-value">{{ data.kpis.criticalRiskCount + data.kpis.highRiskCount }}</div>
        <div class="vn-kpi-sub">{{ data.kpis.criticalRiskCount }} critical · avg score {{ data.kpis.averageRiskScore }}</div>
      </div>

      <div class="vn-kpi-card">
        <div class="vn-kpi-head">
          <span class="vn-kpi-label">Compliance ≤ 45d</span>
          <CalendarClock :size="15" class="vn-kpi-icon vn-kpi-icon--warning" />
        </div>
        <div class="vn-kpi-value">{{ data.kpis.expiringComplianceCount + data.kpis.expiredComplianceCount }}</div>
        <div class="vn-kpi-sub">{{ data.kpis.expiredComplianceCount }} expired · {{ data.kpis.expiringComplianceCount }} expiring</div>
      </div>

      <div class="vn-kpi-card">
        <div class="vn-kpi-head">
          <span class="vn-kpi-label">Open findings</span>
          <AlertTriangle :size="15" class="vn-kpi-icon vn-kpi-icon--danger" />
        </div>
        <div class="vn-kpi-value">{{ data.kpis.openFindingsCount }}</div>
        <div class="vn-kpi-sub">{{ data.kpis.openCriticalFindingsCount }} critical unresolved</div>
      </div>
    </div>

    <div v-if="data && data.watchlist.length > 0" class="k-card">
      <div class="vn-card-head">
        <h2 class="vn-card-title">
          <CalendarClock :size="15" />
          <span>Compliance &amp; renewal watchlist</span>
        </h2>
        <span class="vn-pill vn-pill--warning">{{ pluralize(data.watchlist.length, 'alert') }}</span>
      </div>
      <div class="vn-watchlist-grid">
        <a
          v-for="item in data.watchlist.slice(0, 8)"
          :key="`${item.vendorName}:${item.kind}:${item.date}`"
          class="vn-watch-item"
          :href="href(`vendors/${encodeURIComponent(item.vendorName)}`)"
          @click="go(`vendors/${encodeURIComponent(item.vendorName)}`, $event)"
        >
          <div class="vn-watch-top">
            <span class="vn-watch-name">{{ item.displayName || item.vendorName }}</span>
            <span class="vn-pill" :class="item.expired ? 'vn-pill--danger' : 'vn-pill--warning'">
              {{ item.kind.toUpperCase() }}
            </span>
          </div>
          <div class="vn-watch-meta">
            <span>{{ formatShortDate(item.date) }}</span>
            <span>{{ daysLabel(item.daysLeft) }}</span>
          </div>
        </a>
      </div>
    </div>

    <div class="k-card">
      <div class="vn-toolbar">
        <div class="vn-search-wrap">
          <Search :size="14" class="vn-search-icon" />
          <input v-model="search" class="k-input vn-search-input" placeholder="Search vendors, domains, departments…" />
        </div>
        <div class="vn-filter-select">
          <FormSelect v-model="filterCategory" :options="categoryFilterOptions" size="sm" aria-label="Filter category" />
        </div>
        <div class="vn-filter-select">
          <FormSelect v-model="filterTier" :options="tierFilterOptions" size="sm" aria-label="Filter risk tier" />
        </div>
        <div class="vn-filter-select">
          <FormSelect v-model="filterStatus" :options="statusFilterOptions" size="sm" aria-label="Filter status" />
        </div>
      </div>

      <div v-if="filteredVendors.length > 0" class="vn-table-wrap">
        <table class="k-table">
          <colgroup>
            <col style="width: 26%;" />
            <col style="width: 11%;" />
            <col style="width: 14%;" />
            <col style="width: 16%;" />
            <col style="width: 12%;" />
            <col style="width: 13%;" />
            <col style="width: 72px;" />
          </colgroup>
          <thead>
            <tr>
              <th>Vendor</th>
              <th>Category</th>
              <th>Risk score</th>
              <th>SOC 2 / DPA</th>
              <th class="vn-num">Annual spend</th>
              <th>Renewal</th>
              <th class="vn-actions">Action</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="row in filteredVendors" :key="row.vendor.metadata.name">
              <td>
                <a
                  class="vn-primary-link"
                  :href="href(`vendors/${encodeURIComponent(row.vendor.metadata.name)}`)"
                  @click="go(`vendors/${encodeURIComponent(row.vendor.metadata.name)}`, $event)"
                >
                  {{ row.vendor.spec?.displayName || row.vendor.metadata.name }}
                </a>
                <span class="vn-subtitle">
                  {{ row.vendor.spec?.domain || row.vendor.metadata.name }}
                  <template v-if="row.vendor.spec?.department"> · {{ row.vendor.spec.department }}</template>
                  <template v-if="matchedContractsCount(row.vendor) > 0">
                    · <span class="vn-inline-sky">{{ pluralize(matchedContractsCount(row.vendor), 'contract') }}</span>
                  </template>
                </span>
              </td>
              <td>
                <span class="vn-pill vn-pill--muted">{{ labelCase(row.vendor.spec?.category) }}</span>
              </td>
              <td>
                <div class="vn-score-cell">
                  <span class="vn-score-num">{{ row.riskScore }}</span>
                  <div class="vn-bar-track">
                    <div
                      class="vn-bar-fill"
                      :class="`vn-bar-fill--${riskTone(row.riskScore)}`"
                      :style="{ width: `${Math.min(100, Math.max(0, row.riskScore))}%` }"
                    />
                  </div>
                </div>
              </td>
              <td>
                <div class="vn-cell-badges">
                  <span
                    class="vn-pill"
                    :class="row.expiry.soc2Expired ? 'vn-pill--danger' : row.expiry.soc2ExpiringSoon ? 'vn-pill--warning' : row.expiry.soc2Missing ? 'vn-pill--muted' : 'vn-pill--success'"
                  >
                    {{ row.expiry.soc2Expired ? 'SOC2 Exp' : row.expiry.soc2ExpiringSoon ? 'SOC2 Soon' : row.expiry.soc2Missing ? 'No SOC2' : 'SOC2 OK' }}
                  </span>
                  <span
                    class="vn-pill"
                    :class="row.vendor.spec?.dpaSigned ? (row.expiry.dpaExpired ? 'vn-pill--danger' : 'vn-pill--success') : 'vn-pill--warning'"
                  >
                    {{ row.vendor.spec?.dpaSigned ? (row.expiry.dpaExpired ? 'DPA Exp' : 'DPA') : 'No DPA' }}
                  </span>
                </div>
              </td>
              <td class="vn-num">{{ formatCurrencyCents(row.vendor.spec?.annualSpendCents) }}</td>
              <td class="vn-subtitle">{{ formatShortDate(row.vendor.spec?.renewalDate) }}</td>
              <td class="vn-actions">
                <a
                  class="k-btn k-btn--ghost k-btn--sm"
                  :href="href(`vendors/${encodeURIComponent(row.vendor.metadata.name)}`)"
                  @click="go(`vendors/${encodeURIComponent(row.vendor.metadata.name)}`, $event)"
                >
                  Open
                </a>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <div v-else class="vn-empty">
        <Building2 :size="28" class="vn-kpi-icon" />
        <h3 class="vn-empty-title">No vendors match your view</h3>
        <p class="vn-empty-desc">
          Add a SaaS vendor manually or load realistic demo vendors with an active security review to explore risk scoring and spend rollups.
        </p>
        <div class="vn-header-actions">
          <button type="button" class="k-btn k-btn--ghost vn-btn-inline" :disabled="seeding" @click="seedDemo">
            <Sparkles :size="14" />
            <span>Seed demo</span>
          </button>
          <button type="button" class="k-btn k-btn--primary vn-btn-inline" @click="createOpen = true">
            <Plus :size="14" />
            <span>New vendor</span>
          </button>
        </div>
      </div>
    </div>

    <VendorFormModal v-model:open="createOpen" :api="api" @saved="onSaved" />
    <TprmCopilotDrawer
      v-model:open="copilotOpen"
      :ctx="ctx"
      scope-label="Registry"
      :context-hint="data ? `${data.kpis.totalVendors} vendors, annual spend ${formatCurrencyCents(data.kpis.totalAnnualSpendCents)}, ${data.kpis.openFindingsCount} open findings, ${data.watchlist.length} watchlist items.` : ''"
    />
  </ResourcePage>
</template>
