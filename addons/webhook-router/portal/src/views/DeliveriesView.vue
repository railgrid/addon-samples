<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Activity, AlertTriangle, CheckCircle2, ChevronDown, ChevronUp, MessageSquare, Plus, RotateCcw, Webhook } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { formatJSON, type DeliveryStats, type WebhookDelivery, type WebhookEndpoint } from '../addon'
import { errorMessage, type WebhookRouterAPI } from '../api'
import { canAskAssistant, type WebhookRouterContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: WebhookRouterAPI
  ctx: WebhookRouterContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const deliveries = ref<WebhookDelivery[]>([])
const endpoints = ref<WebhookEndpoint[]>([])
const stats = ref<DeliveryStats>({
  total: 0,
  verified: 0,
  rejected: 0,
  filtered: 0,
  replayed: 0,
  verificationRate: 0,
  bySource: {},
  byEventType: {},
})

const selectedEndpoint = ref('')
const eventTypeFilter = ref('')
const verifiedFilter = ref<'true' | 'false' | ''>('')
const expandedID = ref<string | null>(null)
const replayingID = ref<string | null>(null)

const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

async function load() {
  loading.value = true
  try {
    const [delivRes, statsRes, epList] = await Promise.all([
      props.api.deliveries({
        endpoint: selectedEndpoint.value || undefined,
        eventType: eventTypeFilter.value.trim() || undefined,
        verified: verifiedFilter.value,
        limit: 50,
      }),
      props.api.stats(),
      props.api.list(),
    ])
    deliveries.value = delivRes.deliveries ?? []
    stats.value = statsRes
    endpoints.value = epList
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchTarget()] }), load)

const endpointOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'All endpoints' },
  ...endpoints.value.map(ep => ({ value: ep.metadata.name, label: ep.metadata.name })),
])

const statusOptions: FormSelectOption[] = [
  { value: '', label: 'All statuses' },
  { value: 'true', label: 'Verified' },
  { value: 'false', label: 'Rejected' },
]

const cards = computed<ResourceStatCard[]>(() => [
  {
    id: 'total',
    label: 'Total',
    value: stats.value.total,
    detail: stats.value.total > 0 ? `${stats.value.verificationRate}% verified` : 'No deliveries yet',
    icon: Activity,
  },
  {
    id: 'verified',
    label: 'Verified',
    value: stats.value.verified,
    detail: stats.value.filtered > 0 ? `${stats.value.filtered} filtered` : 'Passed signature check',
    icon: CheckCircle2,
    tone: 'success',
  },
  {
    id: 'rejected',
    label: 'Rejected',
    value: stats.value.rejected,
    detail: 'Failed verification or disabled',
    icon: AlertTriangle,
    tone: stats.value.rejected > 0 ? 'danger' : 'default',
  },
  {
    id: 'replayed',
    label: 'Replayed',
    value: stats.value.replayed,
    detail: 'Manual & assistant replays',
    icon: RotateCcw,
  },
])

const columns = [
  { key: 'eventType', label: 'Event', primary: true },
  { key: 'endpointName', label: 'Endpoint' },
  { key: 'source', label: 'Source' },
  { key: 'status', label: 'Status' },
  { key: 'replayedCount', label: 'Replayed' },
  { key: 'receivedAt', label: 'Received' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() =>
  deliveries.value.map(d => ({
    ...d,
    key: d.id,
  })),
)

const expandedDelivery = computed(() => deliveries.value.find(d => d.id === expandedID.value) ?? null)

function toggleInspect(id: string) {
  expandedID.value = expandedID.value === id ? null : id
}

function statusBadge(status: string): string {
  switch (status) {
    case 'delivered':
      return 'Ready'
    case 'filtered':
      return 'Pending'
    case 'rejected':
      return 'Failed'
    default:
      return status
  }
}

async function replay(delivery: WebhookDelivery) {
  replayingID.value = delivery.id
  try {
    const receipt = await props.api.replay(delivery.endpointName, delivery.id)
    toast('ok', receipt.note || `Replayed ${delivery.id} (#${receipt.replayedCount}).`)
    await load()
  } catch (e) {
    toast('error', `Replay failed: ${errorMessage(e)}`)
  } finally {
    replayingID.value = null
  }
}

function clearFilters() {
  selectedEndpoint.value = ''
  eventTypeFilter.value = ''
  verifiedFilter.value = ''
  void load()
}

const endpointDetail = (name: unknown) => routePath({ page: 'detail', name: String(name) })
const showAsk = computed(() => canAskAssistant(props.ctx))

function ask() {
  props.ctx.askAssistant?.(
    'Summarize recent webhook deliveries in this workspace. Highlight any rejected or failed signature deliveries, explain likely causes, and suggest which deliveries should be replayed.',
  )
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Deliveries"
    subtitle="Verified, filtered, and rejected webhook deliveries stored in Postgres across every WebhookEndpoint in this workspace."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <a class="k-btn k-btn--ghost" :href="href('webhookendpoints')" @click="go('webhookendpoints', $event)">
        <Webhook :size="14" aria-hidden="true" /> Endpoints
      </a>
      <a class="k-btn k-btn--primary" :href="href('new')" @click="go('new', $event)">
        <Plus :size="14" aria-hidden="true" /> New endpoint
      </a>
    </template>

    <div class="wr-sections">
      <ResourceStatCards :cards="cards" aria-label="Delivery summary" />

      <ResourceSectionCard title="Recent deliveries" description="Filter by endpoint, event type, or verification status. Click a row to inspect headers and formatted JSON payload.">
        <form class="wr-filters" @submit.prevent="load">
          <div class="wr-field">
            <label class="wr-field-label" for="wr-filter-endpoint">Endpoint</label>
            <FormSelect
              id="wr-filter-endpoint"
              v-model="selectedEndpoint"
              :options="endpointOptions"
              aria-label="Filter by endpoint"
              @update:model-value="load"
            />
          </div>
          <div class="wr-field">
            <label class="wr-field-label" for="wr-filter-event">Event type</label>
            <input
              id="wr-filter-event"
              v-model="eventTypeFilter"
              class="k-input"
              placeholder="e.g. invoice.paid"
              autocomplete="off"
              @change="load"
            />
          </div>
          <div class="wr-field">
            <label class="wr-field-label" for="wr-filter-status">Status</label>
            <FormSelect
              id="wr-filter-status"
              v-model="verifiedFilter"
              :options="statusOptions"
              aria-label="Filter by verification status"
              @update:model-value="load"
            />
          </div>
          <div class="wr-simulate-bar">
            <button class="k-btn k-btn--ghost" type="submit">Apply</button>
            <button
              v-if="selectedEndpoint || eventTypeFilter || verifiedFilter"
              class="k-btn k-btn--text"
              type="button"
              @click="clearFilters"
            >
              Clear
            </button>
          </div>
        </form>

        <InlineNotification
          v-if="loaded && !error && deliveries.length === 0"
          tone="info"
          message="No deliveries match the current filters. Create a demo endpoint and simulate an event from Endpoints to populate this log."
        />

        <ResourceTable
          :columns="columns"
          :rows="rows"
          variant="simple"
          aria-label="Webhook deliveries"
          row-key="key"
          :loaded="loaded"
          :loading="loading"
          empty-text="No webhook deliveries recorded yet."
          @row-click="(row) => toggleInspect(String(row.id))"
        >
          <template #eventType="{ row }">
            <span class="wr-mono">{{ row.eventType }}</span>
          </template>
          <template #endpointName="{ value }">
            <a
              class="k-btn k-btn--text k-table-resource-link"
              :href="href(endpointDetail(value))"
              @click.stop="go(endpointDetail(value), $event)"
            >
              {{ value }}
            </a>
          </template>
          <template #source="{ value }">
            <span class="k-badge">{{ value }}</span>
          </template>
          <template #status="{ row }">
            <StatusBadge :status="statusBadge(String(row.status))" />
          </template>
          <template #replayedCount="{ value }">
            <span>{{ value }}</span>
          </template>
          <template #receivedAt="{ value }">
            <ResourceTimestamp :value="String(value)" label="Received" />
          </template>
          <template #actions="{ row }">
            <div class="wr-row-actions">
              <button
                class="k-btn k-btn--ghost"
                type="button"
                @click.stop="toggleInspect(String(row.id))"
              >
                <ChevronUp v-if="expandedID === String(row.id)" :size="14" aria-hidden="true" />
                <ChevronDown v-else :size="14" aria-hidden="true" />
                {{ expandedID === String(row.id) ? 'Hide' : 'Payload' }}
              </button>
              <button
                class="k-btn k-btn--ghost"
                type="button"
                :disabled="replayingID === String(row.id)"
                @click.stop="replay(row as unknown as WebhookDelivery)"
              >
                <RotateCcw :size="14" aria-hidden="true" />
                {{ replayingID === String(row.id) ? 'Replaying…' : 'Replay' }}
              </button>
            </div>
          </template>
        </ResourceTable>

        <div v-if="expandedDelivery" class="wr-inspector" role="region" :aria-label="`Delivery ${expandedDelivery.id} inspector`">
          <div class="wr-inspector-head">
            <div class="wr-inspector-meta">
              <span class="wr-mono">{{ expandedDelivery.id }}</span>
              <span class="k-badge">{{ expandedDelivery.status }}</span>
              <span>{{ expandedDelivery.verified ? 'Signature verified' : 'Not verified' }}</span>
              <span>Replayed {{ expandedDelivery.replayedCount }}×</span>
            </div>
            <div class="wr-row-actions">
              <button
                class="k-btn k-btn--primary"
                type="button"
                :disabled="replayingID === expandedDelivery.id"
                @click="replay(expandedDelivery)"
              >
                <RotateCcw :size="14" aria-hidden="true" />
                {{ replayingID === expandedDelivery.id ? 'Replaying…' : 'Replay delivery' }}
              </button>
              <button class="k-btn k-btn--ghost" type="button" @click="expandedID = null">Close</button>
            </div>
          </div>

          <InlineNotification
            v-if="expandedDelivery.errorMessage"
            tone="warning"
            :message="expandedDelivery.errorMessage"
          />

          <div class="wr-inspector-grid">
            <div class="wr-field">
              <span class="wr-field-label">Headers (sanitized)</span>
              <pre class="wr-json-pre">{{ formatJSON(expandedDelivery.headersJson) }}</pre>
            </div>
            <div class="wr-field">
              <span class="wr-field-label">Payload JSON</span>
              <pre class="wr-json-pre">{{ formatJSON(expandedDelivery.payloadJson) }}</pre>
            </div>
          </div>
        </div>
      </ResourceSectionCard>
    </div>
  </ResourcePage>
</template>
