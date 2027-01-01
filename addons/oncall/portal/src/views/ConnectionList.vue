<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Plus, Sparkles } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { errorMessage, type OnCallAPI } from '../api'
import {
  connectionStatus,
  demoConnection,
  demoIncidents,
  NAME_PATTERN,
  newConnection,
  parseServiceIDs,
  type OnCallConnection,
  type ProviderType,
} from '../addon'
import type { OnCallContext } from '../context'
import { routePath } from '../routes'
import { askToDeleteConnection, removeConnection } from './remove'

const props = defineProps<{
  api: OnCallAPI
  ctx: OnCallContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items, synced, error } = useWatchedCollection<OnCallConnection>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchConnections(),
}))

const showCreate = ref(false)
const name = ref('')
const displayName = ref('')
const provider = ref<ProviderType>('mock')
const secretRef = ref('')
const serviceIDs = ref('')
const pollIntervalMinutes = ref(5)
const formError = ref('')
const submitting = ref(false)

const actionError = ref('')
const busyDemo = ref(false)
const busySeed = ref(false)
const deleting = ref<Record<string, boolean>>({})

const providerOptions = [
  { value: 'mock', label: 'Mock (deterministic sample data)' },
  { value: 'pagerduty', label: 'PagerDuty REST API v2' },
  { value: 'grafana-oncall', label: 'Grafana OnCall' },
]

const columns = [
  { key: 'name', label: 'Name', primary: true },
  { key: 'displayName', label: 'Display Name' },
  { key: 'provider', label: 'Provider' },
  { key: 'incidentCount', label: 'Incidents' },
  { key: 'lastSyncedAt', label: 'Last Synced' },
  { key: 'status', label: 'Status' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() =>
  items.value.map(conn => ({
    name: conn.metadata.name,
    uid: conn.metadata.uid,
    displayName: conn.spec?.displayName || '—',
    provider: conn.spec?.provider || 'mock',
    incidentCount: conn.status?.incidentCount ?? 0,
    lastSyncedAt: conn.status?.lastSyncedAt ?? '',
    status: deleting.value[conn.metadata.name] ? 'Deleting' : connectionStatus(conn),
    actions: '',
  })),
)

const detail = (n: unknown) => routePath({ page: 'connection-detail', name: String(n) })

async function createDemoMock() {
  actionError.value = ''
  busyDemo.value = true
  try {
    await props.api.createConnection(demoConnection())
    toast('info', 'Created demo-mock connection.')
  } catch (e) {
    if (isKubeAlreadyExists(e)) {
      toast('info', 'Connection demo-mock already exists.')
    } else {
      actionError.value = errorMessage(e)
    }
  } finally {
    busyDemo.value = false
  }
}

async function seedDemoIncidents() {
  actionError.value = ''
  busySeed.value = true
  try {
    const connName = items.value.find(c => (c.spec?.provider ?? 'mock') === 'mock')?.metadata.name || 'demo-mock'
    if (!items.value.some(c => c.metadata.name === connName)) {
      try {
        await props.api.createConnection(demoConnection())
      } catch (e) {
        if (!isKubeAlreadyExists(e)) throw e
      }
    }
    let created = 0
    for (const inc of demoIncidents(connName)) {
      try {
        await props.api.createIncident(inc)
        created += 1
      } catch (e) {
        if (!isKubeAlreadyExists(e)) throw e
      }
    }
    toast('info', created > 0 ? `Seeded ${created} demo incidents.` : 'Demo incidents already exist.')
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    busySeed.value = false
  }
}

async function submitCreate() {
  formError.value = ''
  if (!NAME_PATTERN.test(name.value) || name.value.length > 63) {
    formError.value = 'Name must use lowercase letters, digits, and dashes.'
    return
  }
  if (provider.value !== 'mock' && !secretRef.value.trim()) {
    formError.value = `Secret name is required for provider ${provider.value}.`
    return
  }
  if (!(pollIntervalMinutes.value >= 1 && pollIntervalMinutes.value <= 1440)) {
    formError.value = 'Poll interval must be between 1 and 1440 minutes.'
    return
  }
  submitting.value = true
  try {
    await props.api.createConnection(
      newConnection({
        name: name.value,
        displayName: displayName.value,
        provider: provider.value,
        secretRef: secretRef.value,
        serviceIDs: parseServiceIDs(serviceIDs.value),
        pollIntervalMinutes: pollIntervalMinutes.value,
      }),
    )
    toast('info', `Connection ${name.value} created.`)
    showCreate.value = false
    name.value = ''
    displayName.value = ''
    secretRef.value = ''
    serviceIDs.value = ''
    pollIntervalMinutes.value = 5
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `Connection ${name.value} already exists.` : errorMessage(e)
  } finally {
    submitting.value = false
  }
}

async function remove(row: Record<string, unknown>) {
  const connName = String(row.name)
  if (!(await askToDeleteConnection(connName))) return
  actionError.value = ''
  deleting.value = { ...deleting.value, [connName]: true }
  try {
    await removeConnection(props.api, connName, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    const next = { ...deleting.value }
    delete next[connName]
    deleting.value = next
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Connections"
    subtitle="Configure mock, PagerDuty, or Grafana OnCall providers for this workspace."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="busyDemo" @click="createDemoMock">
        <Sparkles :size="14" aria-hidden="true" /> {{ busyDemo ? 'Creating…' : 'Create Demo Mock Connection' }}
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="busySeed" @click="seedDemoIncidents">
        {{ busySeed ? 'Seeding…' : 'Seed Demo Incidents' }}
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="showCreate = !showCreate">
        <Plus :size="14" aria-hidden="true" /> {{ showCreate ? 'Close form' : 'New connection' }}
      </button>
    </template>

    <div class="oc-sections">
      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <ResourceSectionCard
        v-if="showCreate"
        title="New provider connection"
        description="External providers read credentials from default/<secretRef> labeled railgrid.ai/owner=oncall (key: token or apiKey)."
      >
        <form class="k-create-fields" novalidate @submit.prevent="submitCreate">
          <div class="oc-form-grid">
            <label class="oc-field" for="conn-name">
              <span class="oc-field-label">Object name</span>
              <input id="conn-name" v-model="name" class="k-input" placeholder="pagerduty-prod" required />
            </label>
            <label class="oc-field" for="conn-display">
              <span class="oc-field-label">Display name (optional)</span>
              <input id="conn-display" v-model="displayName" class="k-input" placeholder="Production PagerDuty" />
            </label>
          </div>
          <div class="oc-form-grid">
            <div class="oc-field">
              <span class="oc-field-label">Provider</span>
              <FormSelect v-model="provider" :options="providerOptions" aria-label="Provider" />
            </div>
            <label class="oc-field" for="conn-secret">
              <span class="oc-field-label">{{ provider === 'mock' ? 'Secret name (optional for mock)' : 'Secret name (default namespace)' }}</span>
              <input id="conn-secret" v-model="secretRef" class="k-input" placeholder="oncall-pagerduty-token" />
            </label>
          </div>
          <div class="oc-form-grid">
            <label class="oc-field" for="conn-services">
              <span class="oc-field-label">Service IDs (optional, comma-separated)</span>
              <input id="conn-services" v-model="serviceIDs" class="k-input" placeholder="checkout-api, orders-db" />
            </label>
            <label class="oc-field" for="conn-poll">
              <span class="oc-field-label">Poll interval (minutes)</span>
              <input id="conn-poll" v-model.number="pollIntervalMinutes" class="k-input" type="number" min="1" max="1440" />
            </label>
          </div>
          <InlineNotification v-if="formError" tone="error" :message="formError" />
          <div class="oc-action-panel__footer">
            <button class="k-btn k-btn--ghost" type="button" @click="showCreate = false">Cancel</button>
            <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
              {{ submitting ? 'Creating…' : 'Create connection' }}
            </button>
          </div>
        </form>
      </ResourceSectionCard>

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="On-call connections"
        row-key="name"
        searchable
        search-placeholder="Search connections…"
        :loaded="synced"
        empty-text="No connections configured yet. Click Create Demo Mock Connection to get started."
        :row-aria-label="(row) => `Open connection ${String(row.name)}`"
        @row-click="(row) => go(detail(row.name))"
      >
        <template #name="{ value }">
          <a class="k-btn k-btn--ghost k-table-resource-link" :href="href(detail(value))" @click.stop="go(detail(value), $event)">
            {{ value }}
          </a>
        </template>
        <template #lastSyncedAt="{ value }">
          <ResourceTimestamp v-if="value" :value="String(value)" label="Last synced" />
          <span v-else>—</span>
        </template>
        <template #status="{ row }">
          <StatusBadge :status="String(row.status)" />
        </template>
        <template #actions="{ row }">
          <div class="oc-row-actions" @click.stop>
            <ResourceTableDeleteButton
              :label="`Delete connection ${String(row.name)}`"
              :busy-label="`Deleting connection ${String(row.name)}…`"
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
