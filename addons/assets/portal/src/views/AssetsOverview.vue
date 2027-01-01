<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  ArrowRight,
  Boxes,
  DollarSign,
  Download,
  KeyRound,
  Laptop,
  MessageSquare,
  Plus,
  Search,
  ShieldAlert,
  Sparkles,
  Users,
} from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  GROUP,
  NAME_PATTERN,
  VERSION,
  assetTypeLabel,
  formatBpsPct,
  formatShortDate,
  formatUSD,
  formatUSDWhole,
  parseDollarsToCents,
  slugifyName,
  stateLabel,
  stateTone,
  type AssetCategory,
  type AssetKind,
  type AssetState,
  type AssetSummary,
  type OverviewResponse,
} from '../addon'
import { errorMessage, type AssetsAPI } from '../api'
import { canAskAssistant, type AssetsContext } from '../context'
import { seedDemoWorkspace } from '../demoData'
import { routePath } from '../routes'

const props = defineProps<{
  api: AssetsAPI
  ctx: AssetsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const data = ref<OverviewResponse | null>(null)
const categories = ref<AssetCategory[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const search = ref('')
const stateFilter = ref('')
const typeFilter = ref('')

const seeding = ref(false)
const exporting = ref(false)

// New Asset Modal state
const createOpen = ref(false)
const creating = ref(false)
const createError = ref<string | null>(null)
const fName = ref('')
const fTag = ref('')
const fDisplayName = ref('')
const fType = ref<AssetKind>('hardware')
const fCategory = ref('')
const fVendor = ref('')
const fSerial = ref('')
const fLocation = ref('')
const fPurchaseDate = ref(new Date().toISOString().slice(0, 10))
const fWarranty = ref('')
const fPurchasePrice = ref('')
const fMonthlyCost = ref('')
const fTotalSeats = ref('1')
const fNotes = ref('')

async function load() {
  loading.value = true
  try {
    const [ov, cats] = await Promise.all([props.api.overview(), props.api.listCategories()])
    data.value = ov
    categories.value = cats
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }), load)

const stateOptions = [
  { value: '', label: 'All states' },
  { value: 'in_stock', label: 'In Stock' },
  { value: 'assigned', label: 'Assigned' },
  { value: 'maintenance', label: 'Maintenance' },
  { value: 'retired', label: 'Retired' },
]

const typeOptions = [
  { value: '', label: 'All types' },
  { value: 'hardware', label: 'Hardware' },
  { value: 'saas_license', label: 'SaaS License' },
  { value: 'cloud_device', label: 'Cloud Device' },
  { value: 'peripheral', label: 'Peripheral' },
]

const assetTypeSelectOptions = typeOptions.filter(o => o.value !== '')
const categorySelectOptions = computed(() => [
  { value: '', label: 'No category' },
  ...categories.value.map(c => ({ value: c.metadata.name ?? '', label: c.spec?.displayName || c.metadata.name || '' })),
])

const filteredAssets = computed<AssetSummary[]>(() => {
  const list = data.value?.assets ?? []
  const q = search.value.trim().toLowerCase()
  return list.filter(a => {
    if (stateFilter.value && a.state !== stateFilter.value) return false
    if (typeFilter.value && a.assetType !== typeFilter.value) return false
    if (!q) return true
    return [a.name, a.assetTag, a.displayName, a.vendor, a.serialNumber, a.assignedTo, a.location, a.categoryName]
      .join(' ')
      .toLowerCase()
      .includes(q)
  })
})

const kpis = computed(() => data.value?.kpis)
const attention = computed(() => data.value?.attention ?? [])

const showAsk = computed(() => canAskAssistant(props.ctx))
function ask() {
  props.ctx.askAssistant?.('Summarize our hardware & SaaS asset inventory, upcoming warranties or renewals, and any underutilized SaaS license seats.')
}

async function handleSeed() {
  seeding.value = true
  try {
    const res = await seedDemoWorkspace(props.api)
    toast('ok', `Seeded ${res.categoriesCreated} categories, ${res.assetsCreated} assets, ${res.checkoutsCreated} assignments.`)
    await load()
  } catch (e) {
    toast('error', `Seed failed: ${errorMessage(e)}`)
  } finally {
    seeding.value = false
  }
}

async function handleExport() {
  exporting.value = true
  try {
    const csv = await props.api.exportCSV()
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'assets-inventory.csv'
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
    toast('ok', 'Exported assets-inventory.csv')
  } catch (e) {
    toast('error', `Export failed: ${errorMessage(e)}`)
  } finally {
    exporting.value = false
  }
}

function openCreate() {
  createError.value = null
  fName.value = ''
  fTag.value = `AST-${new Date().getUTCFullYear()}-${String((data.value?.assets.length ?? 0) + 1).padStart(4, '0')}`
  fDisplayName.value = ''
  fType.value = 'hardware'
  fCategory.value = ''
  fVendor.value = ''
  fSerial.value = ''
  fLocation.value = ''
  fPurchaseDate.value = new Date().toISOString().slice(0, 10)
  fWarranty.value = ''
  fPurchasePrice.value = ''
  fMonthlyCost.value = ''
  fTotalSeats.value = '1'
  fNotes.value = ''
  createOpen.value = true
}

function onDisplayNameInput() {
  if (!fName.value) {
    fName.value = slugifyName(fDisplayName.value)
  }
}

async function submitCreate() {
  createError.value = null
  const name = (fName.value.trim() || slugifyName(fDisplayName.value)).toLowerCase()
  if (!NAME_PATTERN.test(name)) {
    createError.value = 'Object name must be lowercase letters, digits, or hyphens.'
    return
  }
  if (!fDisplayName.value.trim()) {
    createError.value = 'Display name is required.'
    return
  }
  if (!fTag.value.trim()) {
    createError.value = 'Asset tag is required.'
    return
  }
  const purchaseCents = parseDollarsToCents(fPurchasePrice.value)
  if (purchaseCents < 0) {
    createError.value = 'Purchase price must be a valid dollar amount (e.g. 2499.00).'
    return
  }
  const monthlyCents = parseDollarsToCents(fMonthlyCost.value)
  if (monthlyCents < 0) {
    createError.value = 'Monthly cost must be a valid dollar amount.'
    return
  }
  const seats = Math.max(1, Number.parseInt(fTotalSeats.value, 10) || 1)

  creating.value = true
  try {
    await props.api.createAsset({
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'Asset',
      metadata: { name },
      spec: {
        assetTag: fTag.value.trim(),
        displayName: fDisplayName.value.trim(),
        categoryRef: fCategory.value || undefined,
        assetType: fType.value,
        state: 'in_stock' as AssetState,
        vendor: fVendor.value.trim() || undefined,
        serialNumber: fSerial.value.trim() || undefined,
        location: fLocation.value.trim() || undefined,
        purchaseDate: fPurchaseDate.value.trim() || undefined,
        warrantyExpiresAt: fWarranty.value.trim() || undefined,
        purchasePriceCents: purchaseCents,
        monthlyCostCents: monthlyCents,
        totalSeats: seats,
        notes: fNotes.value.trim() || undefined,
      },
    })
    createOpen.value = false
    toast('ok', `Created asset ${fTag.value.trim()}`)
    await load()
  } catch (e) {
    createError.value = errorMessage(e)
  } finally {
    creating.value = false
  }
}

const detailPath = (name: string) => routePath({ page: 'detail', name })
const barTone = (a: AssetSummary) => {
  if (a.licenseAlert === 'oversubscribed') return 'is-danger'
  if (a.licenseAlert === 'near_full' || a.licenseAlert === 'underutilized') return 'is-warning'
  return 'is-success'
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Assets"
    subtitle="Hardware inventory, SaaS license pools, straight-line depreciation, and warranty tracking."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <div class="as-header-actions">
        <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="ask">
          <MessageSquare :size="14" aria-hidden="true" /> Ask AI
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="exporting || !data?.assets.length" @click="handleExport">
          <Download :size="14" aria-hidden="true" /> Export CSV
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="handleSeed">
          <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? 'Seeding...' : 'Seed Demo' }}
        </button>
        <button class="k-btn k-btn--primary" type="button" @click="openCreate">
          <Plus :size="14" aria-hidden="true" /> New Asset
        </button>
      </div>
    </template>

    <nav class="as-nav-tabs" aria-label="Assets sections">
      <a class="as-nav-tab is-active" :href="href('assets')" @click="go('assets', $event)">
        <Boxes :size="14" aria-hidden="true" /> Inventory
      </a>
      <a class="as-nav-tab" :href="href('licenses')" @click="go('licenses', $event)">
        <KeyRound :size="14" aria-hidden="true" /> Licenses &amp; Warranties
      </a>
    </nav>

    <div class="as-sections">
      <section v-if="kpis" class="as-kpi-grid" aria-label="Inventory summary">
        <div class="as-kpi-card">
          <div class="as-kpi-label"><Laptop :size="13" aria-hidden="true" /> Total Assets</div>
          <div class="as-kpi-value">{{ kpis.totalAssets }}</div>
          <div class="as-kpi-sub">{{ kpis.assignedCount }} assigned · {{ kpis.inStockCount }} in stock</div>
        </div>
        <div class="as-kpi-card">
          <div class="as-kpi-label"><DollarSign :size="13" aria-hidden="true" /> Book Value</div>
          <div class="as-kpi-value">{{ formatUSDWhole(kpis.totalBookValueCents) }}</div>
          <div class="as-kpi-sub">Acquisition {{ formatUSDWhole(kpis.totalPurchaseCents) }}</div>
        </div>
        <div class="as-kpi-card">
          <div class="as-kpi-label"><KeyRound :size="13" aria-hidden="true" /> SaaS Run-Rate</div>
          <div class="as-kpi-value">{{ formatUSDWhole(kpis.monthlySaaSCostCents) }}<span style="font-size: 13px; font-weight: 500; color: var(--color-text-muted)">/mo</span></div>
          <div class="as-kpi-sub">{{ formatUSDWhole(kpis.annualSaaSRunRateCents) }} / year</div>
        </div>
        <div class="as-kpi-card">
          <div class="as-kpi-label"><Users :size="13" aria-hidden="true" /> Seat Utilization</div>
          <div class="as-kpi-value">{{ formatBpsPct(kpis.seatUtilizationBps) }}</div>
          <div class="as-kpi-sub">{{ kpis.seatsUsed }} / {{ kpis.totalSeats }} active seats</div>
        </div>
        <div class="as-kpi-card">
          <div class="as-kpi-label"><ShieldAlert :size="13" aria-hidden="true" /> Warranty Watch</div>
          <div class="as-kpi-value">{{ kpis.warrantiesExpiringSoon + kpis.warrantiesExpired }}</div>
          <div class="as-kpi-sub">{{ kpis.warrantiesExpired }} expired · {{ kpis.warrantiesExpiringSoon }} due ≤30d</div>
        </div>
      </section>

      <ResourceSectionCard
        v-if="attention.length > 0"
        title="Needs attention"
        :description="`${attention.length} warranty, renewal, or license utilization alert(s) across active assets.`"
      >
        <div class="as-attention-list">
          <div v-for="(item, idx) in attention.slice(0, 6)" :key="`${item.asset}-${idx}`" class="as-attention-row">
            <div class="as-attention-meta">
              <span class="as-pill" :class="`as-pill--${item.severity}`">
                <AlertTriangle :size="11" aria-hidden="true" />
                {{ item.kind.replace(/_/g, ' ') }}
              </span>
              <span class="as-attention-text"><strong>{{ item.title }}</strong> — {{ item.message }}</span>
            </div>
            <a class="k-btn k-btn--text as-nowrap" :href="href(detailPath(item.asset))" @click="go(detailPath(item.asset), $event)">
              Inspect <ArrowRight :size="13" aria-hidden="true" />
            </a>
          </div>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard title="Asset Ledger" description="Search and filter all hardware, SaaS license pools, cloud devices, and peripherals.">
        <div class="as-toolbar">
          <div class="as-search-wrap">
            <Search :size="14" class="as-search-icon" aria-hidden="true" />
            <input
              v-model="search"
              class="k-input as-search-input"
              type="search"
              placeholder="Search tag, name, vendor, serial, assignee..."
              aria-label="Search assets"
            />
          </div>
          <div class="as-filter-select">
            <FormSelect v-model="stateFilter" :options="stateOptions" aria-label="Filter by state" compact />
          </div>
          <div class="as-filter-select">
            <FormSelect v-model="typeFilter" :options="typeOptions" aria-label="Filter by type" compact />
          </div>
        </div>

        <div v-if="loaded && filteredAssets.length === 0" class="as-empty">
          <Boxes :size="28" aria-hidden="true" />
          <p class="as-empty-title">No assets match your view</p>
          <p class="as-empty-desc">
            {{ (data?.assets.length ?? 0) === 0
              ? 'Create your first hardware item or SaaS license pool, or seed realistic demo data to explore checkouts and depreciation.'
              : 'Try clearing the search query or state/type filters.' }}
          </p>
          <div class="as-header-actions" v-if="(data?.assets.length ?? 0) === 0">
            <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="handleSeed">
              <Sparkles :size="14" aria-hidden="true" /> Seed Demo Workspace
            </button>
            <button class="k-btn k-btn--primary" type="button" @click="openCreate">
              <Plus :size="14" aria-hidden="true" /> New Asset
            </button>
          </div>
        </div>

        <div v-else class="as-table-wrap">
          <table class="k-table" aria-label="Asset inventory ledger">
            <colgroup>
              <col style="width: 24%;" />
              <col style="width: 11%;" />
              <col style="width: 11%;" />
              <col style="width: 16%;" />
              <col style="width: 11%;" />
              <col style="width: 10%;" />
              <col style="width: 96px;" />
            </colgroup>
            <thead>
              <tr>
                <th>Asset</th>
                <th>Type</th>
                <th>State</th>
                <th>Assignee / Seats</th>
                <th>Warranty</th>
                <th class="as-num">Value / Mo</th>
                <th class="as-actions-col">Action</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="asset in filteredAssets"
                :key="asset.name"
                class="as-clickable"
                @click="go(detailPath(asset.name))"
              >
                <td>
                  <a class="as-cell-title" :href="href(detailPath(asset.name))" @click.stop="go(detailPath(asset.name), $event)">
                    {{ asset.displayName }}
                  </a>
                  <span class="as-cell-sub as-mono">{{ asset.assetTag }} · {{ asset.vendor || asset.categoryName || asset.name }}</span>
                </td>
                <td class="as-nowrap">{{ assetTypeLabel(asset.assetType) }}</td>
                <td>
                  <span class="as-pill" :class="`as-pill--${stateTone(asset.state)}`">
                    {{ stateLabel(asset.state) }}
                  </span>
                </td>
                <td>
                  <template v-if="asset.assetType === 'saas_license'">
                    <div class="as-bar-wrap">
                      <div class="as-bar-track">
                        <div
                          class="as-bar-fill"
                          :class="barTone(asset)"
                          :style="{ width: `${Math.min(100, Math.round(asset.seatUtilizationBps / 100))}%` }"
                        />
                      </div>
                      <span class="as-bar-label">{{ asset.seatsUsed }}/{{ asset.totalSeats }}</span>
                    </div>
                  </template>
                  <template v-else>
                    <span class="as-cell-title" style="font-weight: 400;">{{ asset.assignedTo || 'Unassigned' }}</span>
                    <span class="as-cell-sub">{{ asset.location || '—' }}</span>
                  </template>
                </td>
                <td class="as-nowrap">
                  <template v-if="asset.hasWarrantyDate">
                    <span
                      class="as-pill"
                      :class="asset.warrantyExpired ? 'as-pill--danger' : asset.warrantyExpiringSoon ? 'as-pill--warning' : 'as-pill--neutral'"
                    >
                      {{ formatShortDate(asset.warrantyExpiresAt) }}
                    </span>
                  </template>
                  <span v-else class="as-cell-sub">—</span>
                </td>
                <td class="as-num">
                  <template v-if="asset.monthlyCostCents > 0">
                    <div>{{ formatUSD(asset.monthlyCostCents) }}</div>
                    <span class="as-cell-sub">/month</span>
                  </template>
                  <template v-else>
                    <div>{{ formatUSDWhole(asset.bookValueCents) }}</div>
                    <span class="as-cell-sub">book value</span>
                  </template>
                </td>
                <td class="as-actions-col">
                  <a class="k-btn k-btn--text as-nowrap" :href="href(detailPath(asset.name))" @click.stop="go(detailPath(asset.name), $event)">
                    Open
                  </a>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>
    </div>

    <ModalDialog
      :open="createOpen"
      title="New Asset"
      description="Register hardware, SaaS license seats, cloud devices, or peripherals."
      size="lg"
      panel-class="as-app"
      :busy="creating"
      @close="createOpen = false"
    >
      <form class="as-form" @submit.prevent="submitCreate">
        <InlineNotification v-if="createError" tone="error" :message="createError" />
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Display Name *</span>
            <input v-model="fDisplayName" class="k-input" placeholder='MacBook Pro 16" M4 Max' required @blur="onDisplayNameInput" />
          </label>
          <label class="as-field">
            <span class="as-field-label">Asset Tag *</span>
            <input v-model="fTag" class="k-input as-mono" placeholder="AST-2026-0042" required />
          </label>
        </div>
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Resource Name (URL slug)</span>
            <input v-model="fName" class="k-input as-mono" placeholder="macbook-pro-16-m4" />
          </label>
          <div class="as-field">
            <span class="as-field-label">Type *</span>
            <FormSelect v-model="fType" :options="assetTypeSelectOptions" aria-label="Asset type" />
          </div>
        </div>
        <div class="as-form-row">
          <div class="as-field">
            <span class="as-field-label">Category</span>
            <FormSelect v-model="fCategory" :options="categorySelectOptions" aria-label="Asset category" />
          </div>
          <label class="as-field">
            <span class="as-field-label">Vendor</span>
            <input v-model="fVendor" class="k-input" placeholder="Apple / GitHub / Figma" />
          </label>
        </div>
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Serial / Contract ID</span>
            <input v-model="fSerial" class="k-input as-mono" placeholder="C02YM4X9Q1" />
          </label>
          <label class="as-field">
            <span class="as-field-label">Location / Scope</span>
            <input v-model="fLocation" class="k-input" placeholder="SF HQ · Floor 4 / Global SSO" />
          </label>
        </div>
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Purchase Date</span>
            <input v-model="fPurchaseDate" class="k-input" type="date" />
          </label>
          <label class="as-field">
            <span class="as-field-label">Warranty / Renewal Date</span>
            <input v-model="fWarranty" class="k-input" type="date" />
          </label>
        </div>
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Purchase Price (USD)</span>
            <input v-model="fPurchasePrice" class="k-input" inputmode="decimal" placeholder="2499.00" />
          </label>
          <label class="as-field">
            <span class="as-field-label">Monthly SaaS / Lease Cost (USD)</span>
            <input v-model="fMonthlyCost" class="k-input" inputmode="decimal" placeholder="0.00" />
          </label>
        </div>
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Total Seats (1 for hardware)</span>
            <input v-model="fTotalSeats" class="k-input" type="number" min="1" max="100000" />
          </label>
          <label class="as-field">
            <span class="as-field-label">Notes</span>
            <input v-model="fNotes" class="k-input" placeholder="Optional spec or renewal terms" />
          </label>
        </div>
        <div class="as-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="creating" @click="createOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="creating">
            {{ creating ? 'Creating...' : 'Create Asset' }}
          </button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
