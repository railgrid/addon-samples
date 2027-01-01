<script setup lang="ts">
// Cert Watch overview: KPI tiles, status filter tabs, days-remaining badges,
// Check now action, and 1-click Add Demo Endpoints for deterministic mock mode.
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import Tabs, { type PortalTabItem } from '@portal/portalkit/Tabs.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { AlertTriangle, Plus, RefreshCw, ShieldAlert, ShieldCheck, Sparkles } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { errorMessage, type CertWatchAPI } from '../api'
import {
  DEMO_ENDPOINTS,
  daysBadgeClass,
  daysRemainingLabel,
  effectiveProbeMode,
  endpointHealth,
  formatEndpointAddress,
  formatShortDate,
  healthTone,
  newWatchedEndpoint,
  type WatchedEndpoint,
} from '../addon'
import type { CertWatchContext } from '../context'
import { routePath } from '../routes'
import { askToDelete, remove as removeEndpoint } from './remove'

const props = defineProps<{
  api: CertWatchAPI
  ctx: CertWatchContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items, synced, error } = useWatchedCollection<WatchedEndpoint>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchTarget(),
}))

const statusFilter = ref<'all' | 'Healthy' | 'Warning' | 'Critical' | 'Unreachable'>('all')
const checking = ref<Record<string, boolean>>({})
const deleting = ref<Record<string, boolean>>({})
const seeding = ref(false)
const actionError = ref('')
const actionSuccess = ref('')

const counts = computed(() => {
  const tally = { total: 0, healthy: 0, warning: 0, critical: 0, unreachable: 0 }
  for (const ep of items.value) {
    tally.total += 1
    const health = endpointHealth(ep)
    if (health === 'Healthy') tally.healthy += 1
    else if (health === 'Warning') tally.warning += 1
    else if (health === 'Critical') tally.critical += 1
    else if (health === 'Unreachable') tally.unreachable += 1
  }
  return tally
})

const kpiCards = computed<ResourceStatCard[]>(() => [
  {
    id: 'total',
    label: 'Total',
    value: counts.value.total,
    detail: counts.value.unreachable > 0 ? `${counts.value.unreachable} unreachable` : 'Watched endpoints',
    icon: ShieldCheck,
    tone: 'default',
  },
  {
    id: 'healthy',
    label: 'Healthy',
    value: counts.value.healthy,
    detail: 'Above warning threshold',
    icon: ShieldCheck,
    tone: 'success',
  },
  {
    id: 'warning',
    label: 'Warning',
    value: counts.value.warning,
    detail: 'Approaching expiry',
    icon: AlertTriangle,
    tone: counts.value.warning > 0 ? 'warning' : 'default',
  },
  {
    id: 'critical',
    label: 'Critical',
    value: counts.value.critical,
    detail: counts.value.critical > 0 ? 'Renew immediately' : 'No critical certs',
    icon: ShieldAlert,
    tone: counts.value.critical > 0 ? 'danger' : 'default',
  },
])

const filterTabs = computed<PortalTabItem[]>(() => [
  { id: 'all', label: 'All', count: counts.value.total },
  { id: 'Healthy', label: 'Healthy', count: counts.value.healthy },
  { id: 'Warning', label: 'Warning', count: counts.value.warning, countTone: counts.value.warning > 0 ? 'attention' : 'default' },
  { id: 'Critical', label: 'Critical', count: counts.value.critical, countTone: counts.value.critical > 0 ? 'attention' : 'default' },
  { id: 'Unreachable', label: 'Unreachable', count: counts.value.unreachable, countTone: counts.value.unreachable > 0 ? 'attention' : 'default' },
])

const filteredItems = computed(() => {
  if (statusFilter.value === 'all') return items.value
  return items.value.filter(ep => endpointHealth(ep) === statusFilter.value)
})

const columns = [
  { key: 'name', label: 'Endpoint', primary: true },
  { key: 'address', label: 'Address' },
  { key: 'health', label: 'Health' },
  { key: 'days', label: 'Days Remaining' },
  { key: 'mode', label: 'Mode' },
  { key: 'lastChecked', label: 'Last Checked' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() => filteredItems.value.map(ep => {
  const health = deleting.value[ep.metadata.name] ? 'Deleting' : endpointHealth(ep)
  return {
    name: ep.metadata.name,
    displayName: ep.spec?.displayName || ep.metadata.name,
    uid: ep.metadata.uid,
    address: formatEndpointAddress(ep),
    health,
    tone: healthTone(health),
    days: daysRemainingLabel(ep),
    daysClass: daysBadgeClass(ep),
    mode: effectiveProbeMode(ep),
    lastChecked: formatShortDate(ep.status?.lastCheckedAt),
    actions: '',
  }
}))

const detail = (name: unknown) => routePath({ page: 'detail', name: String(name) })

function onFilterSelect(id: string) {
  if (id === 'all' || id === 'Healthy' || id === 'Warning' || id === 'Critical' || id === 'Unreachable') {
    statusFilter.value = id
  }
}

async function checkNow(name: string) {
  actionError.value = ''
  actionSuccess.value = ''
  checking.value = { ...checking.value, [name]: true }
  try {
    const response = await props.api.checkNow(name)
    actionSuccess.value = `${name}: ${response.result.health} (${response.result.daysRemaining}d remaining)`
    toast('info', `Checked ${name}: ${response.result.health}`)
  } catch (e) {
    actionError.value = `Could not check ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...checking.value }
    delete next[name]
    checking.value = next
  }
}

async function addDemoEndpoints() {
  seeding.value = true
  actionError.value = ''
  actionSuccess.value = ''
  let createdCount = 0
  try {
    for (const demo of DEMO_ENDPOINTS) {
      try {
        await props.api.create(newWatchedEndpoint(demo.name, demo.spec))
        createdCount += 1
      } catch (e) {
        if (!isKubeAlreadyExists(e)) throw e
      }
      try {
        await props.api.checkNow(demo.name)
      } catch {
        // Reconciler will also probe shortly after creation.
      }
    }
    actionSuccess.value = createdCount > 0
      ? `Added ${createdCount} demo endpoint${createdCount === 1 ? '' : 's'} in mock mode.`
      : 'Demo endpoints already exist and have been refreshed.'
    toast('info', actionSuccess.value)
  } catch (e) {
    actionError.value = `Could not add demo endpoints: ${errorMessage(e)}`
  } finally {
    seeding.value = false
  }
}

async function remove(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDelete(name))) return
  actionError.value = ''
  deleting.value = { ...deleting.value, [name]: true }
  try {
    await removeEndpoint(props.api, name, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    actionError.value = `Could not delete ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...deleting.value }
    delete next[name]
    deleting.value = next
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Cert Watch"
    subtitle="Monitor TLS certificate expiration, chain validity, DNS resolution, and HTTP status across your endpoints."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="addDemoEndpoints">
        <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? 'Adding…' : 'Add Demo Endpoints' }}
      </button>
      <a class="k-btn k-btn--primary" :href="href('new')" @click="go('new', $event)">
        <Plus :size="14" aria-hidden="true" /> New endpoint
      </a>
    </template>

    <div class="cw-sections">
      <ResourceStatCards :cards="kpiCards" aria-label="Certificate health summary" />

      <div class="cw-filter-bar">
        <Tabs
          :tabs="filterTabs"
          :model-value="statusFilter"
          mode="tablist"
          variant="secondary"
          aria-label="Filter endpoints by health"
          @update:model-value="onFilterSelect"
        />
      </div>

      <InlineNotification
        v-if="actionSuccess"
        tone="success"
        :message="actionSuccess"
        dismissible
        @dismiss="actionSuccess = ''"
      />
      <InlineNotification
        v-if="actionError"
        tone="error"
        :message="actionError"
        dismissible
        @dismiss="actionError = ''"
      />

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="Watched endpoints"
        row-key="name"
        searchable
        search-placeholder="Search endpoints…"
        :loaded="synced"
        empty-text="No endpoints match this filter. Create one or click Add Demo Endpoints to try mock mode."
        :row-aria-label="(row) => `Open endpoint ${String(row.name)}`"
        @row-click="(row) => go(detail(row.name))"
      >
        <template #name="{ row }">
          <a
            class="k-btn k-btn--ghost k-table-resource-link"
            :href="href(detail(row.name))"
            @click.stop="go(detail(row.name), $event)"
          >
            {{ row.name }}
          </a>
        </template>
        <template #address="{ value }">
          <span class="cw-mono">{{ value }}</span>
        </template>
        <template #health="{ row }">
          <StatusBadge
            :status="String(row.health)"
            :tone="row.tone as 'success' | 'warning' | 'danger' | 'muted'"
          />
        </template>
        <template #days="{ row }">
          <span :class="String(row.daysClass)">{{ row.days }}</span>
        </template>
        <template #mode="{ value }">
          <span class="k-badge k-badge--muted">{{ value }}</span>
        </template>
        <template #actions="{ row }">
          <div class="cw-row-actions">
            <button
              class="k-btn k-btn--ghost"
              type="button"
              :disabled="!!checking[String(row.name)]"
              @click.stop="checkNow(String(row.name))"
            >
              <RefreshCw :size="13" aria-hidden="true" />
              {{ checking[String(row.name)] ? 'Checking…' : 'Check now' }}
            </button>
            <ResourceTableDeleteButton
              :label="`Delete endpoint ${String(row.name)}`"
              :busy-label="`Deleting endpoint ${String(row.name)}…`"
              :busy="!!deleting[String(row.name)]"
              :disabled="!!deleting[String(row.name)]"
              @click="remove(row)"
            />
          </div>
        </template>
      </ResourceTable>
    </div>
  </ResourcePage>
</template>
