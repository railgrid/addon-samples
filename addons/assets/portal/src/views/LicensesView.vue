<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  Boxes,
  DollarSign,
  KeyRound,
  Plus,
  ShieldAlert,
  Trash2,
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
  licenseAlertLabel,
  slugifyName,
  type AssetCategory,
  type AssetKind,
  type LicensesResponse,
} from '../addon'
import { errorMessage, type AssetsAPI } from '../api'
import type { AssetsContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: AssetsAPI
  ctx: AssetsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const data = ref<LicensesResponse | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const onlyAlerts = ref(false)

// Category modal
const catOpen = ref(false)
const catBusy = ref(false)
const catError = ref<string | null>(null)
const cName = ref('')
const cDisplayName = ref('')
const cKind = ref<AssetKind>('hardware')
const cDeprMonths = ref('36')
const cMaintDays = ref('365')
const cNotes = ref('')

async function load() {
  loading.value = true
  try {
    data.value = await props.api.licenses(onlyAlerts.value)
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

const summary = computed(() => data.value?.summary)
const licenses = computed(() => data.value?.licenses ?? [])
const renewals = computed(() => data.value?.upcomingRenewals ?? [])
const categories = computed(() => data.value?.categories ?? [])

const kindOptions = [
  { value: 'hardware', label: 'Hardware' },
  { value: 'saas_license', label: 'SaaS License' },
  { value: 'cloud_device', label: 'Cloud Device' },
  { value: 'peripheral', label: 'Peripheral' },
]

function toggleAlerts() {
  onlyAlerts.value = !onlyAlerts.value
  void load()
}

function openNewCategory() {
  catError.value = null
  cName.value = ''
  cDisplayName.value = ''
  cKind.value = 'hardware'
  cDeprMonths.value = '36'
  cMaintDays.value = '365'
  cNotes.value = ''
  catOpen.value = true
}

function onCatTitleBlur() {
  if (!cName.value) {
    cName.value = slugifyName(cDisplayName.value)
  }
}

async function submitCategory() {
  catError.value = null
  const name = (cName.value.trim() || slugifyName(cDisplayName.value)).toLowerCase()
  if (!NAME_PATTERN.test(name)) {
    catError.value = 'Category slug must be lowercase letters, digits, or hyphens.'
    return
  }
  if (!cDisplayName.value.trim()) {
    catError.value = 'Display name is required.'
    return
  }
  const depr = Math.max(0, Math.min(120, Number.parseInt(cDeprMonths.value, 10) || 0))
  const maint = Math.max(0, Math.min(1825, Number.parseInt(cMaintDays.value, 10) || 0))

  catBusy.value = true
  try {
    await props.api.createCategory({
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'AssetCategory',
      metadata: { name },
      spec: {
        displayName: cDisplayName.value.trim(),
        kind: cKind.value,
        depreciationMonths: depr,
        maintenanceIntervalDays: maint,
        notes: cNotes.value.trim() || undefined,
      },
    })
    catOpen.value = false
    toast('ok', `Created category ${cDisplayName.value.trim()}`)
    await load()
  } catch (e) {
    catError.value = errorMessage(e)
  } finally {
    catBusy.value = false
  }
}

async function removeCategory(cat: AssetCategory) {
  const label = cat.spec?.displayName || cat.metadata.name || 'category'
  const ok = await confirmDialog({
    title: 'Delete category',
    message: `Delete category "${label}"? Assets referencing it will keep their spec but stop depreciating under this schedule.`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.removeCategory(cat.metadata.name!, cat.metadata.uid)
    toast('ok', `Deleted ${label}`)
    await load()
  } catch (e) {
    toast('error', `Delete failed: ${errorMessage(e)}`)
  }
}

const detailPath = (name: string) => routePath({ page: 'detail', name })
const alertTone = (alert: string | undefined) => {
  if (alert === 'oversubscribed') return 'as-pill--danger'
  if (alert === 'near_full' || alert === 'underutilized') return 'as-pill--warning'
  if (alert === 'full') return 'as-pill--info'
  return 'as-pill--success'
}
const barTone = (alert: string | undefined) => {
  if (alert === 'oversubscribed') return 'is-danger'
  if (alert === 'near_full' || alert === 'underutilized') return 'is-warning'
  return 'is-success'
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Licenses & Warranties"
    subtitle="SaaS seat utilization, cost per seat, upcoming renewals, and depreciation categories."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <div class="as-header-actions">
        <button class="k-btn k-btn--ghost" type="button" @click="toggleAlerts">
          <AlertTriangle :size="14" aria-hidden="true" />
          {{ onlyAlerts ? 'Showing Alerts Only' : 'Filter Alerts' }}
        </button>
        <button class="k-btn k-btn--primary" type="button" @click="openNewCategory">
          <Plus :size="14" aria-hidden="true" /> New Category
        </button>
      </div>
    </template>

    <nav class="as-nav-tabs" aria-label="Assets sections">
      <a class="as-nav-tab" :href="href('assets')" @click="go('assets', $event)">
        <Boxes :size="14" aria-hidden="true" /> Inventory
      </a>
      <a class="as-nav-tab is-active" :href="href('licenses')" @click="go('licenses', $event)">
        <KeyRound :size="14" aria-hidden="true" /> Licenses &amp; Warranties
      </a>
    </nav>

    <div class="as-sections">
      <section v-if="summary" class="as-kpi-grid" aria-label="SaaS license summary">
        <div class="as-kpi-card">
          <div class="as-kpi-label"><KeyRound :size="13" aria-hidden="true" /> Active Pools</div>
          <div class="as-kpi-value">{{ summary.poolCount }}</div>
          <div class="as-kpi-sub">{{ summary.alertCount }} pool(s) need review</div>
        </div>
        <div class="as-kpi-card">
          <div class="as-kpi-label"><Users :size="13" aria-hidden="true" /> Seat Utilization</div>
          <div class="as-kpi-value">{{ formatBpsPct(summary.seatUtilizationBps) }}</div>
          <div class="as-kpi-sub">{{ summary.seatsUsed }} / {{ summary.totalSeats }} seats assigned</div>
        </div>
        <div class="as-kpi-card">
          <div class="as-kpi-label"><DollarSign :size="13" aria-hidden="true" /> Monthly SaaS Spend</div>
          <div class="as-kpi-value">{{ formatUSDWhole(summary.monthlySaaSCostCents) }}</div>
          <div class="as-kpi-sub">{{ formatUSDWhole(summary.annualSaaSRunRateCents) }} annual run-rate</div>
        </div>
        <div class="as-kpi-card">
          <div class="as-kpi-label"><ShieldAlert :size="13" aria-hidden="true" /> Renewals ≤30d</div>
          <div class="as-kpi-value">{{ summary.renewalsSoonCount }}</div>
          <div class="as-kpi-sub">Expired or expiring soon</div>
        </div>
      </section>

      <ResourceSectionCard title="SaaS Seat Utilization" description="Track effective cost per active seat and reclaim unused licenses before renewal.">
        <div v-if="loaded && licenses.length === 0" class="as-empty" style="padding: 24px;">
          <KeyRound :size="24" aria-hidden="true" />
          <p class="as-empty-desc">
            {{ onlyAlerts ? 'No SaaS license alerts right now — every pool is healthy.' : 'No active SaaS license pools yet. Add one from the Inventory page.' }}
          </p>
        </div>
        <div v-else class="as-table-wrap">
          <table class="k-table" aria-label="SaaS license pools">
            <colgroup>
              <col style="width: 24%;" />
              <col style="width: 20%;" />
              <col style="width: 12%;" />
              <col style="width: 11%;" />
              <col style="width: 11%;" />
              <col style="width: 11%;" />
              <col style="width: 96px;" />
            </colgroup>
            <thead>
              <tr>
                <th>License Pool</th>
                <th>Utilization</th>
                <th>Health</th>
                <th class="as-num">Monthly</th>
                <th class="as-num">Cost / Seat</th>
                <th class="as-num">Cost / Used</th>
                <th class="as-actions-col">Action</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="lic in licenses" :key="lic.name" class="as-clickable" @click="go(detailPath(lic.name))">
                <td>
                  <a class="as-cell-title" :href="href(detailPath(lic.name))" @click.stop="go(detailPath(lic.name), $event)">
                    {{ lic.displayName }}
                  </a>
                  <span class="as-cell-sub as-mono">{{ lic.vendor || lic.assetTag }} · Renewal {{ formatShortDate(lic.warrantyExpiresAt) }}</span>
                </td>
                <td>
                  <div class="as-bar-wrap">
                    <div class="as-bar-track">
                      <div class="as-bar-fill" :class="barTone(lic.licenseAlert)" :style="{ width: `${Math.min(100, Math.round(lic.seatUtilizationBps / 100))}%` }" />
                    </div>
                    <span class="as-bar-label">{{ lic.seatsUsed }}/{{ lic.totalSeats }}</span>
                  </div>
                </td>
                <td>
                  <span class="as-pill" :class="alertTone(lic.licenseAlert)">
                    {{ licenseAlertLabel(lic.licenseAlert) }}
                  </span>
                </td>
                <td class="as-num">{{ formatUSD(lic.monthlyCostCents) }}</td>
                <td class="as-num">{{ formatUSD(lic.costPerSeatCents) }}</td>
                <td class="as-num">{{ lic.seatsUsed > 0 ? formatUSD(lic.costPerUsedSeatCents) : '—' }}</td>
                <td class="as-actions-col">
                  <a class="k-btn k-btn--text as-nowrap" :href="href(detailPath(lic.name))" @click.stop="go(detailPath(lic.name), $event)">
                    Manage
                  </a>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard title="Warranty & Renewal Watch" description="Non-retired assets expired or coming due within the next 30 days.">
        <div v-if="renewals.length === 0" class="as-empty" style="padding: 20px;">
          <p class="as-empty-desc">All active warranties and renewals are outside the 30-day alert window.</p>
        </div>
        <div v-else class="as-table-wrap">
          <table class="k-table" aria-label="Upcoming warranties and renewals">
            <colgroup>
              <col style="width: 30%;" />
              <col style="width: 14%;" />
              <col style="width: 18%;" />
              <col style="width: 14%;" />
              <col style="width: 14%;" />
              <col style="width: 96px;" />
            </colgroup>
            <thead>
              <tr>
                <th>Asset</th>
                <th>Type</th>
                <th>Vendor</th>
                <th>Due Date</th>
                <th>Status</th>
                <th class="as-actions-col">Action</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="item in renewals" :key="item.name" class="as-clickable" @click="go(detailPath(item.name))">
                <td>
                  <a class="as-cell-title" :href="href(detailPath(item.name))" @click.stop="go(detailPath(item.name), $event)">{{ item.displayName }}</a>
                  <span class="as-cell-sub as-mono">{{ item.assetTag }}</span>
                </td>
                <td class="as-nowrap">{{ assetTypeLabel(item.assetType) }}</td>
                <td>{{ item.vendor || '—' }}</td>
                <td class="as-nowrap">{{ formatShortDate(item.warrantyExpiresAt) }}</td>
                <td>
                  <span class="as-pill" :class="item.warrantyExpired ? 'as-pill--danger' : 'as-pill--warning'">
                    {{ item.warrantyExpired ? `Expired ${-item.daysUntilWarranty}d ago` : `In ${item.daysUntilWarranty}d` }}
                  </span>
                </td>
                <td class="as-actions-col">
                  <a class="k-btn k-btn--text as-nowrap" :href="href(detailPath(item.name))" @click.stop="go(detailPath(item.name), $event)">
                    Open
                  </a>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard title="Asset Categories" description="Straight-line depreciation lives and maintenance audit intervals.">
        <div v-if="categories.length === 0" class="as-empty" style="padding: 20px;">
          <p class="as-empty-desc">No categories defined yet. Create categories to group assets and configure depreciation schedules.</p>
        </div>
        <div v-else class="as-cat-grid">
          <div v-for="cat in categories" :key="cat.metadata.name" class="as-cat-card">
            <div class="as-cat-head">
              <div>
                <h3 class="as-cat-title">{{ cat.spec?.displayName || cat.metadata.name }}</h3>
                <span class="as-cell-sub as-mono">{{ cat.metadata.name }} · {{ assetTypeLabel(cat.spec?.kind) }}</span>
              </div>
              <button class="k-btn k-btn--text" type="button" aria-label="Delete category" @click="removeCategory(cat)">
                <Trash2 :size="14" aria-hidden="true" />
              </button>
            </div>
            <div class="as-cat-meta">
              <span><strong>{{ cat.status?.assetCount ?? 0 }}</strong> assets</span>
              <span><strong>{{ cat.status?.assignedCount ?? 0 }}</strong> assigned</span>
              <span>Depr: <strong>{{ (cat.spec?.depreciationMonths ?? 0) > 0 ? `${cat.spec?.depreciationMonths} mo` : 'None' }}</strong></span>
              <span>Book: <strong>{{ formatUSDWhole(cat.status?.totalValueCents ?? 0) }}</strong></span>
              <span v-if="(cat.status?.monthlyCostCents ?? 0) > 0">SaaS: <strong>{{ formatUSDWhole(cat.status?.monthlyCostCents ?? 0) }}/mo</strong></span>
            </div>
            <p v-if="cat.spec?.notes" class="as-cell-sub" style="white-space: normal;">{{ cat.spec.notes }}</p>
          </div>
        </div>
      </ResourceSectionCard>
    </div>

    <ModalDialog
      :open="catOpen"
      title="New Asset Category"
      description="Define straight-line depreciation and maintenance intervals for a class of assets."
      panel-class="as-app"
      :busy="catBusy"
      @close="catOpen = false"
    >
      <form class="as-form" @submit.prevent="submitCategory">
        <InlineNotification v-if="catError" tone="error" :message="catError" />
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Display Name *</span>
            <input v-model="cDisplayName" class="k-input" placeholder="Engineering Laptops" required @blur="onCatTitleBlur" />
          </label>
          <label class="as-field">
            <span class="as-field-label">Slug Name</span>
            <input v-model="cName" class="k-input as-mono" placeholder="laptops" />
          </label>
        </div>
        <div class="as-form-row">
          <div class="as-field">
            <span class="as-field-label">Kind *</span>
            <FormSelect v-model="cKind" :options="kindOptions" aria-label="Category kind" />
          </div>
          <label class="as-field">
            <span class="as-field-label">Depreciation Months (0..120)</span>
            <input v-model="cDeprMonths" class="k-input" type="number" min="0" max="120" />
          </label>
        </div>
        <div class="as-form-row">
          <label class="as-field">
            <span class="as-field-label">Maintenance Interval Days</span>
            <input v-model="cMaintDays" class="k-input" type="number" min="0" max="1825" />
          </label>
          <label class="as-field">
            <span class="as-field-label">Notes</span>
            <input v-model="cNotes" class="k-input" placeholder="Optional policy guidance" />
          </label>
        </div>
        <div class="as-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="catBusy" @click="catOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="catBusy">{{ catBusy ? 'Creating...' : 'Create Category' }}</button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
