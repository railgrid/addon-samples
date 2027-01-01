<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Activity, AlertTriangle, CheckCircle2, ChevronDown, ChevronUp, MessageSquare, Play, RotateCcw, Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { endpointStatus, formatJSON, type WebhookDelivery, type WebhookEndpoint } from '../addon'
import { errorMessage, type WebhookRouterAPI } from '../api'
import { canAskAssistant, type AssistantEvent, type WebhookRouterContext } from '../context'
import { askToDelete, remove } from './remove'

const props = defineProps<{
  api: WebhookRouterAPI
  ctx: WebhookRouterContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const endpoint = ref<WebhookEndpoint | null>(null)
const deliveries = ref<WebhookDelivery[]>([])
const simulateEventType = ref('')
const expandedID = ref<string | null>(null)
const replayingID = ref<string | null>(null)
const simulating = ref(false)
const deleting = ref(false)

const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deliveriesLoaded = ref(false)
const deliveriesLoading = ref(false)
const deliveriesError = ref<string | null>(null)

async function load() {
  loading.value = true
  try {
    endpoint.value = await props.api.get(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `There is no WebhookEndpoint ${props.name} in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadDeliveries() {
  deliveriesLoading.value = true
  try {
    const res = await props.api.deliveries({ endpoint: props.name, limit: 50 })
    deliveries.value = res.deliveries ?? []
    deliveriesError.value = null
  } catch (e) {
    deliveriesError.value = errorMessage(e)
  } finally {
    deliveriesLoaded.value = true
    deliveriesLoading.value = false
  }
}

void load()
void loadDeliveries()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchTarget(props.name)] }), () => {
  void load()
  void loadDeliveries()
})

const citedHere = computed(() => props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.name === props.name) {
    void load()
    void loadDeliveries()
  }
})

const status = computed(() => (endpoint.value ? endpointStatus(endpoint.value) : ''))

const cards = computed<ResourceStatCard[]>(() => [
  { id: 'total', label: 'Total', value: endpoint.value?.status?.totalDeliveries ?? 0, icon: Activity },
  { id: 'verified', label: 'Verified', value: endpoint.value?.status?.verifiedDeliveries ?? 0, icon: CheckCircle2, tone: 'success' },
  {
    id: 'rejected',
    label: 'Rejected',
    value: endpoint.value?.status?.rejectedDeliveries ?? 0,
    icon: AlertTriangle,
    tone: (endpoint.value?.status?.rejectedDeliveries ?? 0) > 0 ? 'danger' : 'default',
  },
])

const columns = [
  { key: 'eventType', label: 'Event', primary: true },
  { key: 'status', label: 'Status' },
  { key: 'replayedCount', label: 'Replayed' },
  { key: 'receivedAt', label: 'Received' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() => deliveries.value.map(d => ({ ...d, key: d.id })))
const expandedDelivery = computed(() => deliveries.value.find(d => d.id === expandedID.value) ?? null)

function statusBadge(value: string): string {
  if (value === 'delivered') return 'Ready'
  if (value === 'filtered') return 'Pending'
  if (value === 'rejected') return 'Failed'
  return value
}

async function simulate() {
  simulating.value = true
  try {
    const res = await props.api.simulate(props.name, simulateEventType.value || undefined)
    toast('ok', `Simulated ${res.delivery.eventType} (${res.delivery.status}).`)
    expandedID.value = res.delivery.id
    await Promise.all([load(), loadDeliveries()])
  } catch (e) {
    toast('error', `Simulation failed: ${errorMessage(e)}`)
  } finally {
    simulating.value = false
  }
}

async function replay(delivery: WebhookDelivery) {
  replayingID.value = delivery.id
  try {
    const receipt = await props.api.replay(props.name, delivery.id)
    toast('ok', receipt.note || `Replayed ${delivery.id} (#${receipt.replayedCount}).`)
    await loadDeliveries()
  } catch (e) {
    toast('error', `Replay failed: ${errorMessage(e)}`)
  } finally {
    replayingID.value = null
  }
}

async function destroy() {
  if (!(await askToDelete(props.name))) return
  deleting.value = true
  try {
    await remove(props.api, props.name, endpoint.value?.metadata.uid)
    props.go('webhookendpoints', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}

const showAsk = computed(() => canAskAssistant(props.ctx))
function ask() {
  props.ctx.askAssistant?.(
    `Inspect WebhookEndpoint "${props.name}" in this workspace. Review recent deliveries, explain any rejected or filtered events, and recommend next steps.`,
  )
}
</script>

<template>
  <ResourceBackLink :href="href('webhookendpoints') ?? ''" @back="go('webhookendpoints', $event)">
    Endpoints
  </ResourceBackLink>

  <ResourcePage
    :title="endpoint?.spec?.displayName || name"
    kind="WebhookEndpoint"
    :loaded="loaded && !!endpoint"
    :loading="loading"
    :error="error"
    :stale="!!endpoint && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status>
      <StatusBadge :status="status" />
    </template>
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!endpoint" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--primary" type="button" :disabled="simulating || !endpoint" @click="simulate">
        <Play :size="14" aria-hidden="true" />
        {{ simulating ? 'Simulating…' : 'Simulate event' }}
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !endpoint" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" />
        {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="wr-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <template v-if="endpoint">
        <ResourceStatCards :cards="cards" aria-label="Endpoint delivery totals" />

        <ResourceSectionCard title="Configuration" description="Verification settings, event filter, and routing note.">
          <dl class="wr-facts">
            <dt>Object name</dt>
            <dd class="wr-mono">{{ endpoint.metadata.name }}</dd>
            <dt>Source</dt>
            <dd><span class="k-badge">{{ endpoint.spec?.source || 'custom' }}</span></dd>
            <dt>Algorithm</dt>
            <dd class="wr-mono">{{ endpoint.spec?.signatureAlgorithm || 'hmac-sha256' }}</dd>
            <dt>Signature header</dt>
            <dd class="wr-mono">{{ endpoint.spec?.signatureHeader || 'X-Signature-256' }}</dd>
            <dt>Secret ref</dt>
            <dd class="wr-mono">{{ endpoint.spec?.secretRef ? `default/${endpoint.spec.secretRef}` : '—' }}</dd>
            <dt>Event filter</dt>
            <dd>
              <div v-if="endpoint.spec?.eventFilter?.length" class="wr-pill-list">
                <span v-for="evt in endpoint.spec.eventFilter" :key="evt" class="k-badge wr-mono">{{ evt }}</span>
              </div>
              <span v-else>All events accepted</span>
            </dd>
            <dt>Target note</dt>
            <dd>{{ endpoint.spec?.targetNote || '—' }}</dd>
            <dt>Last delivery</dt>
            <dd>
              <ResourceTimestamp v-if="endpoint.status?.lastDeliveryAt" :value="endpoint.status.lastDeliveryAt" label="Last delivery" />
              <span v-else>—</span>
            </dd>
            <dt>Last error</dt>
            <dd>{{ endpoint.status?.lastError || '—' }}</dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Simulate delivery" description="Generate a realistic signed sample event to verify filters and payload inspection.">
          <form class="wr-simulate-bar" @submit.prevent="simulate">
            <input
              v-model="simulateEventType"
              class="k-input"
              placeholder="Optional event type override"
              autocomplete="off"
            />
            <button class="k-btn k-btn--primary" type="submit" :disabled="simulating">
              <Play :size="14" aria-hidden="true" />
              {{ simulating ? 'Sending…' : 'Send sample event' }}
            </button>
          </form>
        </ResourceSectionCard>

        <ResourceSectionCard title="Deliveries" description="Stored delivery history scoped to this endpoint.">
          <ResourceTable
            :columns="columns"
            :rows="rows"
            variant="simple"
            aria-label="Endpoint deliveries"
            row-key="key"
            :loaded="deliveriesLoaded"
            :loading="deliveriesLoading"
            :error="deliveriesError"
            retryable
            empty-text="No deliveries yet. Send a sample event above to test this endpoint."
            @retry="loadDeliveries"
            @row-click="(row) => (expandedID = expandedID === String(row.id) ? null : String(row.id))"
          >
            <template #eventType="{ value }">
              <span class="wr-mono">{{ value }}</span>
            </template>
            <template #status="{ value }">
              <StatusBadge :status="statusBadge(String(value))" />
            </template>
            <template #receivedAt="{ value }">
              <ResourceTimestamp :value="String(value)" label="Received" />
            </template>
            <template #actions="{ row }">
              <div class="wr-row-actions">
                <button
                  class="k-btn k-btn--ghost"
                  type="button"
                  @click.stop="expandedID = expandedID === String(row.id) ? null : String(row.id)"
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
                  Replay
                </button>
              </div>
            </template>
          </ResourceTable>

          <div v-if="expandedDelivery" class="wr-inspector" role="region" :aria-label="`Delivery ${expandedDelivery.id} inspector`">
            <div class="wr-inspector-head">
              <div class="wr-inspector-meta">
                <span class="wr-mono">{{ expandedDelivery.id }}</span>
                <span class="k-badge">{{ expandedDelivery.status }}</span>
                <span>Replayed {{ expandedDelivery.replayedCount }}×</span>
              </div>
              <button class="k-btn k-btn--ghost" type="button" @click="expandedID = null">Close</button>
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

        <ConditionsPanel
          :conditions="endpoint.status?.conditions ?? []"
          :generation="endpoint.metadata.generation"
          :observed-generation="endpoint.status?.observedGeneration"
          empty-text="The add-on has not reconciled this WebhookEndpoint yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
