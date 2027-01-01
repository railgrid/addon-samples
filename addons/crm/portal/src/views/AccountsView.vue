<script setup lang="ts">
import { confirmDialog } from '@portal/portalkit/confirm'
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Building2, DollarSign, Download, HeartPulse, Plus, Search, Trophy, X } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  formatMoney,
  healthTone,
  NAME_PATTERN,
  newAccount,
  slugify,
  TIER_OPTIONS,
  tierLabel,
  type Account,
  type AccountTier,
} from '../addon'
import { errorMessage, type CrmAPI } from '../api'
import type { CrmContext } from '../context'
import { downloadCsv } from '../lib/csv'
import { routePath } from '../routes'

const props = defineProps<{
  api: CrmAPI
  ctx: CrmContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const emit = defineEmits<{ 'open-quick-jump': [] }>()

const { items, synced, error } = useWatchedCollection<Account>(() => ({ fetch: props.ctx.fetch, target: props.api.watchAccounts() }))
const deleting = ref<Record<string, boolean>>({})
const deleteError = ref('')
const tierFilter = ref<'all' | AccountTier>('all')
const query = ref('')

const showCreate = ref(false)
const displayName = ref('')
const name = ref('')
const nameEdited = ref(false)
const domain = ref('')
const industry = ref('')
const tier = ref<AccountTier>('mid-market')
const arrDollars = ref(0)
const owner = ref('')
const healthScore = ref(80)
const notes = ref('')
const formError = ref('')
const submitting = ref(false)

const tierOptions = TIER_OPTIONS.map(o => ({ value: o.value, label: o.label }))
const tierFilterOptions: Array<{ value: 'all' | AccountTier; label: string }> = [
  { value: 'all', label: 'All Tiers' },
  { value: 'enterprise', label: 'Enterprise' },
  { value: 'mid-market', label: 'Mid-Market' },
  { value: 'smb', label: 'SMB' },
]

watch(displayName, val => {
  if (!nameEdited.value) name.value = slugify(val, 'account')
})

const kpiCards = computed<ResourceStatCard[]>(() => {
  const list = items.value
  const totalArr = list.reduce((acc, a) => acc + (a.spec?.arrCents ?? 0), 0)
  const openPipe = list.reduce((acc, a) => acc + (a.status?.openPipelineCents ?? 0), 0)
  const wonRev = list.reduce((acc, a) => acc + (a.status?.wonRevenueCents ?? 0), 0)
  const avgHealth = list.length
    ? Math.round(list.reduce((acc, a) => acc + (a.spec?.healthScore ?? 80), 0) / list.length)
    : 0
  return [
    { id: 'total-accounts', label: 'Accounts', value: list.length, detail: `${list.filter(a => a.spec?.tier === 'enterprise').length} enterprise`, icon: Building2 },
    { id: 'total-arr', label: 'Total ARR', value: formatMoney(totalArr), detail: 'Contracted recurring', icon: Trophy, tone: 'success' },
    { id: 'open-pipe', label: 'Open Pipeline', value: formatMoney(openPipe), detail: `${formatMoney(wonRev)} won`, icon: DollarSign },
    { id: 'avg-health', label: 'Avg Health', value: list.length ? `${avgHealth}/100` : '—', detail: 'Customer health score', icon: HeartPulse, tone: avgHealth >= 75 ? 'success' : avgHealth >= 50 ? 'warning' : 'danger' },
  ]
})

const columns = [
  { key: 'displayName', label: 'Account', primary: true },
  { key: 'tier', label: 'Tier' },
  { key: 'healthScore', label: 'Health' },
  { key: 'arrCents', label: 'ARR' },
  { key: 'openPipelineCents', label: 'Open Pipeline' },
  { key: 'wonRevenueCents', label: 'Won Revenue' },
  { key: 'owner', label: 'Owner' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() => {
  const q = query.value.trim().toLowerCase()
  return items.value
    .filter(a => {
      if (tierFilter.value !== 'all' && (a.spec?.tier || 'mid-market') !== tierFilter.value) return false
      if (!q) return true
      return (
        (a.spec?.displayName || a.metadata.name).toLowerCase().includes(q) ||
        (a.spec?.domain || '').toLowerCase().includes(q) ||
        (a.spec?.industry || '').toLowerCase().includes(q) ||
        (a.spec?.owner || '').toLowerCase().includes(q)
      )
    })
    .map(a => ({
      name: a.metadata.name,
      uid: a.metadata.uid,
      displayName: a.spec?.displayName || a.metadata.name,
      domain: a.spec?.domain || '',
      tier: a.spec?.tier || 'mid-market',
      healthScore: a.spec?.healthScore ?? 80,
      arrCents: a.spec?.arrCents ?? 0,
      openPipelineCents: a.status?.openPipelineCents ?? 0,
      wonRevenueCents: a.status?.wonRevenueCents ?? 0,
      owner: a.spec?.owner || '—',
    }))
})

const detailPath = (n: unknown) => routePath({ page: 'account-detail', name: String(n) })

function exportAccountsCsv() {
  downloadCsv(
    `crm-accounts-${new Date().toISOString().slice(0, 10)}.csv`,
    ['Name', 'Account', 'Domain', 'Tier', 'Health Score', 'ARR (USD)', 'Open Pipeline (USD)', 'Won Revenue (USD)', 'Owner'],
    rows.value.map(r => [
      r.name,
      r.displayName,
      r.domain,
      tierLabel(r.tier),
      r.healthScore,
      (r.arrCents / 100).toFixed(2),
      (r.openPipelineCents / 100).toFixed(2),
      (r.wonRevenueCents / 100).toFixed(2),
      r.owner === '—' ? '' : r.owner,
    ]),
  )
  toast('ok', `Exported ${rows.value.length} accounts to CSV.`)
}

function openCreate() {
  displayName.value = ''
  name.value = ''
  nameEdited.value = false
  domain.value = ''
  industry.value = ''
  tier.value = 'mid-market'
  arrDollars.value = 0
  owner.value = ''
  healthScore.value = 80
  notes.value = ''
  formError.value = ''
  showCreate.value = true
}

async function create() {
  formError.value = ''
  if (!displayName.value.trim()) {
    formError.value = 'Company name is required.'
    return
  }
  const objName = name.value.trim() || slugify(displayName.value, 'account')
  if (!NAME_PATTERN.test(objName)) {
    formError.value = 'Resource name must be a lowercase DNS label.'
    return
  }
  submitting.value = true
  try {
    await props.api.createAccount(
      newAccount(objName, {
        displayName: displayName.value.trim(),
        domain: domain.value.trim() || undefined,
        industry: industry.value.trim() || undefined,
        tier: tier.value,
        arrCents: Math.max(0, Math.round(arrDollars.value * 100)),
        owner: owner.value.trim() || undefined,
        healthScore: Math.min(100, Math.max(0, Math.round(healthScore.value))),
        notes: notes.value.trim() || undefined,
      }),
    )
    toast('ok', `Account "${displayName.value.trim()}" created.`)
    showCreate.value = false
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `An account named "${objName}" already exists.` : errorMessage(e)
  } finally {
    submitting.value = false
  }
}

async function remove(row: Record<string, unknown>) {
  const objName = String(row.name)
  const label = String(row.displayName || objName)
  const ok = await confirmDialog({
    title: `Delete account "${label}"?`,
    message: 'The account and all activities logged directly on it will be removed.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  deleteError.value = ''
  deleting.value = { ...deleting.value, [objName]: true }
  try {
    await props.api.deleteAccount(objName, row.uid ? String(row.uid) : undefined)
    toast('info', `Deleted account ${label}.`)
  } catch (e) {
    deleteError.value = `Could not delete ${label}: ${errorMessage(e)}`
  } finally {
    const next = { ...deleting.value }
    delete next[objName]
    deleting.value = next
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Accounts"
    subtitle="Customer and prospect organizations with live ARR, pipeline, won revenue, and health rollups."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!rows.length" @click="exportAccountsCsv">
        <Download :size="14" aria-hidden="true" /> Export CSV
      </button>
      <button class="k-btn k-btn--ghost crm-kbd-trigger" type="button" @click="emit('open-quick-jump')">
        <Search :size="13" aria-hidden="true" /> Quick jump <kbd class="crm-kbd">⌘K</kbd>
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openCreate">
        <Plus :size="14" aria-hidden="true" /> New account
      </button>
    </template>

    <div class="crm-sections">
      <ResourceStatCards :cards="kpiCards" aria-label="Account summary metrics" />

      <div class="crm-toolbar">
        <div class="crm-toolbar__left">
          <div class="crm-search-wrap">
            <Search class="crm-search-icon" :size="14" aria-hidden="true" />
            <input
              v-model="query"
              class="k-input crm-search-input"
              type="search"
              placeholder="Search accounts by name, domain, industry, or owner…"
              aria-label="Search accounts"
            />
          </div>
          <div class="crm-chip-row" role="group" aria-label="Filter by tier">
            <button
              v-for="opt in tierFilterOptions"
              :key="opt.value"
              type="button"
              class="k-btn crm-chip"
              :class="tierFilter === opt.value ? 'k-btn--primary' : 'k-btn--ghost'"
              @click="tierFilter = opt.value"
            >
              {{ opt.label }}
            </button>
          </div>
        </div>
      </div>

      <InlineNotification v-if="deleteError" tone="error" :message="deleteError" dismissible @dismiss="deleteError = ''" />

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="Accounts"
        row-key="name"
        :loaded="synced"
        empty-text="No accounts match your filters."
        @row-click="row => go(detailPath(row.name))"
      >
        <template #displayName="{ row }">
          <div>
            <a class="crm-inline-link" :href="href(detailPath(row.name))" @click.stop="go(detailPath(row.name), $event)">
              {{ row.displayName }}
            </a>
            <div v-if="row.domain" class="crm-muted">{{ row.domain }}</div>
          </div>
        </template>
        <template #tier="{ value }">
          <span class="k-badge" :class="value === 'enterprise' ? 'crm-badge--accent' : 'k-badge--muted'">
            {{ tierLabel(String(value)) }}
          </span>
        </template>
        <template #healthScore="{ value }">
          <div class="crm-health">
            <span class="crm-health__track" aria-hidden="true">
              <span
                class="crm-health__fill"
                :class="`crm-health__fill--${healthTone(Number(value))}`"
                :style="{ width: `${Math.min(100, Math.max(0, Number(value)))}%` }"
              />
            </span>
            <span class="k-badge crm-num" :class="`k-badge--${healthTone(Number(value))}`">{{ value }}</span>
          </div>
        </template>
        <template #arrCents="{ value }"><span class="crm-num">{{ formatMoney(Number(value)) }}</span></template>
        <template #openPipelineCents="{ value }"><span class="crm-num">{{ formatMoney(Number(value)) }}</span></template>
        <template #wonRevenueCents="{ value }"><span class="crm-num">{{ formatMoney(Number(value)) }}</span></template>
        <template #actions="{ row }">
          <div class="crm-row-actions">
            <ResourceTableDeleteButton
              :label="`Delete account ${String(row.displayName)}`"
              :busy-label="`Deleting ${String(row.displayName)}…`"
              :busy="!!deleting[String(row.name)]"
              :disabled="!!deleting[String(row.name)]"
              @click="remove(row)"
            />
          </div>
        </template>
      </ResourceTable>
    </div>

    <div v-if="showCreate" class="crm-modal-backdrop" role="dialog" aria-modal="true" aria-label="New account" @click.self="showCreate = false">
      <form class="crm-modal" @submit.prevent="create">
        <div class="crm-modal__header">
          <h3 class="crm-modal__title">New account</h3>
          <button class="k-btn k-btn--text" type="button" aria-label="Close" @click="showCreate = false">
            <X :size="16" aria-hidden="true" />
          </button>
        </div>
        <div class="crm-field-grid">
          <label class="crm-field">
            <span class="crm-field-label">Company name</span>
            <input v-model="displayName" class="k-input" type="text" placeholder="Acme Cloud Systems" required />
          </label>
          <label class="crm-field">
            <span class="crm-field-label">Resource name (ID)</span>
            <input v-model="name" class="k-input" type="text" placeholder="acme-cloud" @input="nameEdited = true" />
          </label>
        </div>
        <div class="crm-field-grid">
          <label class="crm-field">
            <span class="crm-field-label">Domain</span>
            <input v-model="domain" class="k-input" type="text" placeholder="acme.io" />
          </label>
          <label class="crm-field">
            <span class="crm-field-label">Industry</span>
            <input v-model="industry" class="k-input" type="text" placeholder="Cloud Infrastructure" />
          </label>
        </div>
        <div class="crm-field-grid">
          <label class="crm-field">
            <span class="crm-field-label">Tier</span>
            <FormSelect
              :model-value="tier"
              :options="tierOptions"
              aria-label="Tier"
              @update:model-value="tier = $event as AccountTier"
            />
          </label>
          <label class="crm-field">
            <span class="crm-field-label">ARR (USD)</span>
            <input v-model.number="arrDollars" class="k-input" type="number" min="0" step="1000" />
          </label>
        </div>
        <div class="crm-field-grid">
          <label class="crm-field">
            <span class="crm-field-label">Owner</span>
            <input v-model="owner" class="k-input" type="text" placeholder="Elena Vance" />
          </label>
          <label class="crm-field">
            <span class="crm-field-label">Health score (0–100)</span>
            <input v-model.number="healthScore" class="k-input" type="number" min="0" max="100" />
          </label>
        </div>
        <label class="crm-field">
          <span class="crm-field-label">Notes</span>
          <textarea v-model="notes" class="k-input" rows="2" placeholder="Strategic context, renewal timeline, key goals…" />
        </label>
        <InlineNotification v-if="formError" tone="error" :message="formError" />
        <div class="crm-modal__actions">
          <button class="k-btn k-btn--ghost" type="button" @click="showCreate = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
            {{ submitting ? 'Creating…' : 'Create account' }}
          </button>
        </div>
      </form>
    </div>
  </ResourcePage>
</template>
