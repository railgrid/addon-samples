<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Play, Plus, Sparkles } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { endpointStatus, newWebhookEndpoint, type WebhookEndpoint } from '../addon'
import { errorMessage, type WebhookRouterAPI } from '../api'
import type { WebhookRouterContext } from '../context'
import { routePath } from '../routes'
import { askToDelete, remove as removeEndpoint } from './remove'

const props = defineProps<{
  api: WebhookRouterAPI
  ctx: WebhookRouterContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items, synced, error } = useWatchedCollection<WebhookEndpoint>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchTarget(),
}))

const deleting = ref<Record<string, boolean>>({})
const simulating = ref<Record<string, boolean>>({})
const creatingDemo = ref(false)
const actionError = ref('')

const columns = [
  { key: 'name', label: 'Name', primary: true },
  { key: 'source', label: 'Source' },
  { key: 'algorithm', label: 'Verification' },
  { key: 'totals', label: 'Deliveries' },
  { key: 'lastDeliveryAt', label: 'Last delivery' },
  { key: 'status', label: 'Status' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() =>
  items.value.map(ep => ({
    name: ep.metadata.name,
    uid: ep.metadata.uid,
    source: ep.spec?.source ?? 'custom',
    algorithm: ep.spec?.signatureAlgorithm ?? 'hmac-sha256',
    totals: `${ep.status?.totalDeliveries ?? 0} (${ep.status?.verifiedDeliveries ?? 0} ok / ${ep.status?.rejectedDeliveries ?? 0} rej)`,
    lastDeliveryAt: ep.status?.lastDeliveryAt ?? '',
    status: deleting.value[ep.metadata.name] ? 'Deleting' : endpointStatus(ep),
    actions: '',
  })),
)

const detail = (name: unknown) => routePath({ page: 'detail', name: String(name) })

async function createDemoAndSimulate() {
  creatingDemo.value = true
  actionError.value = ''
  const suffix = Math.random().toString(36).slice(2, 6)
  const name = `demo-stripe-${suffix}`
  try {
    await props.api.create(
      newWebhookEndpoint({
        name,
        displayName: 'Stripe Billing (Demo)',
        source: 'stripe',
        signatureHeader: 'X-Signature-256',
        signatureAlgorithm: 'none',
        eventFilter: ['invoice.*', 'charge.failed'],
        targetNote: 'Route verified Stripe billing events to the finance review workflow.',
        enabled: true,
      }),
    )
    const sim = await props.api.simulate(name, 'invoice.paid')
    toast('ok', `Created ${name} and simulated ${sim.delivery.eventType} (${sim.delivery.id}).`)
    props.go(detail(name))
  } catch (e) {
    actionError.value = `Could not create demo endpoint: ${errorMessage(e)}`
  } finally {
    creatingDemo.value = false
  }
}

async function simulate(name: string) {
  simulating.value = { ...simulating.value, [name]: true }
  actionError.value = ''
  try {
    const res = await props.api.simulate(name)
    toast('ok', `Simulated ${res.delivery.eventType} on ${name} (${res.delivery.status}).`)
  } catch (e) {
    actionError.value = `Could not simulate delivery on ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...simulating.value }
    delete next[name]
    simulating.value = next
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
    title="Endpoints"
    subtitle="Manage inbound WebhookEndpoint definitions, signature algorithms, event filters, and routing notes."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <button
        class="k-btn k-btn--ghost"
        type="button"
        :disabled="creatingDemo"
        @click="createDemoAndSimulate"
      >
        <Sparkles :size="14" aria-hidden="true" />
        {{ creatingDemo ? 'Creating demo…' : 'Create Demo Endpoint + Simulate Event' }}
      </button>
      <a class="k-btn k-btn--primary" :href="href('new')" @click="go('new', $event)">
        <Plus :size="14" aria-hidden="true" /> New endpoint
      </a>
    </template>

    <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

    <ResourceTable
      :columns="columns"
      :rows="rows"
      aria-label="WebhookEndpoints"
      row-key="name"
      searchable
      search-placeholder="Search endpoints…"
      :loaded="synced"
      empty-text="No WebhookEndpoints yet. Click Create Demo Endpoint + Simulate Event to get started instantly."
      :row-aria-label="(row) => `Open endpoint ${String(row.name)}`"
      @row-click="(row) => go(detail(row.name))"
    >
      <template #name="{ value }">
        <a
          class="k-btn k-btn--text k-table-resource-link"
          :href="href(detail(value))"
          @click.stop="go(detail(value), $event)"
        >
          {{ value }}
        </a>
      </template>
      <template #source="{ value }">
        <span class="k-badge">{{ value }}</span>
      </template>
      <template #algorithm="{ value }">
        <span class="wr-mono">{{ value }}</span>
      </template>
      <template #lastDeliveryAt="{ value }">
        <ResourceTimestamp v-if="value" :value="String(value)" label="Last delivery" />
        <span v-else>—</span>
      </template>
      <template #status="{ row }">
        <StatusBadge :status="String(row.status)" />
      </template>
      <template #actions="{ row }">
        <div class="wr-row-actions">
          <button
            class="k-btn k-btn--ghost"
            type="button"
            :disabled="!!simulating[String(row.name)]"
            @click.stop="simulate(String(row.name))"
          >
            <Play :size="14" aria-hidden="true" />
            {{ simulating[String(row.name)] ? 'Sending…' : 'Simulate' }}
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
  </ResourcePage>
</template>
