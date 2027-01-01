<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import Tabs, { type PortalTabItem } from '@portal/portalkit/Tabs.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection, useWatchRefresh } from '@portal/portalkit/useWatch'
import { Activity, AlertTriangle, BellOff, MessageSquare, Play, ShieldAlert } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  monitorTone,
  newDemoTelemetrySource,
  newSilenceRequest,
  type Monitor,
  type Overview,
  type QueryResult,
  type TelemetrySource,
} from '../addon'
import { errorMessage, type ObservabilityAPI } from '../api'
import { canAskAssistant, type ObservabilityContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: ObservabilityAPI
  ctx: ObservabilityContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items: sources } = useWatchedCollection<TelemetrySource>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.sourcesWatchTarget(),
}))

const overview = ref<Overview>({
  counts: { total: 0, alert: 0, warn: 0, ok: 0 },
  activeSilences: 0,
  firing: [],
})
const monitors = ref<Monitor[]>([])
const stateFilter = ref('all')
const serviceFilter = ref('')
const searchQuery = ref('')
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const creatingDemo = ref(false)

async function load() {
  loading.value = true
  try {
    const [ov, list] = await Promise.all([
      props.api.overview(),
      props.api.monitors({
        state: stateFilter.value === 'all' ? undefined : stateFilter.value,
        service: serviceFilter.value.trim() || undefined,
        q: searchQuery.value.trim() || undefined,
      }),
    ])
    overview.value = ov
    monitors.value = list.monitors
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.sourcesWatchTarget(), props.api.silencesWatchTarget()] }),
  load,
)
watch(stateFilter, () => void load())

const cards = computed<ResourceStatCard[]>(() => [
  { id: 'total', label: 'Monitors', value: overview.value.counts.total, icon: Activity, tone: 'default' },
  { id: 'firing', label: 'Firing', value: overview.value.counts.alert, icon: ShieldAlert, tone: overview.value.counts.alert > 0 ? 'danger' : 'success' },
  { id: 'warn', label: 'Warn', value: overview.value.counts.warn, icon: AlertTriangle, tone: overview.value.counts.warn > 0 ? 'warning' : 'default' },
  { id: 'silences', label: 'Active Silences', value: overview.value.activeSilences, icon: BellOff, tone: 'default' },
])

const tabs = computed<PortalTabItem[]>(() => [
  { id: 'all', label: 'All', count: overview.value.counts.total },
  { id: 'Alert', label: 'Firing', count: overview.value.counts.alert, countTone: overview.value.counts.alert > 0 ? 'attention' : 'default' },
  { id: 'Warn', label: 'Warn', count: overview.value.counts.warn },
  { id: 'OK', label: 'OK', count: overview.value.counts.ok },
])

const columns = [
  { key: 'name', label: 'Monitor', primary: true },
  { key: 'state', label: 'State' },
  { key: 'service', label: 'Service' },
  { key: 'sourceName', label: 'Source' },
  { key: 'message', label: 'Message' },
  { key: 'updatedAt', label: 'Updated' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() => monitors.value.map(m => ({ ...m, key: m.id })))

const sourceOptions = computed(() => sources.value.map(s => ({
  value: s.metadata.name,
  label: `${s.spec?.displayName || s.metadata.name} (${s.spec?.provider || 'mock'})`,
})))

const querySource = ref('')
const queryKind = ref<'metrics' | 'logs'>('metrics')
const queryRange = ref('60')
const queryText = ref('sum(rate(http_requests_total{status=~"5.."}[5m]))')
const queryRunning = ref(false)
const queryError = ref('')
const queryResult = ref<QueryResult | null>(null)

watch(sources, list => {
  if (!querySource.value && list.length > 0) {
    querySource.value = list[0].metadata.name
  }
}, { immediate: true })

const kindOptions = [
  { value: 'metrics', label: 'Metrics' },
  { value: 'logs', label: 'Logs' },
]

const rangeOptions = [
  { value: '15', label: '15 min' },
  { value: '60', label: '1 hour' },
  { value: '360', label: '6 hours' },
  { value: '1440', label: '24 hours' },
]

async function runQuery() {
  queryError.value = ''
  if (!querySource.value) {
    queryError.value = 'Add a TelemetrySource first to run queries.'
    return
  }
  if (!queryText.value.trim()) {
    queryError.value = 'Enter a metric or log query.'
    return
  }
  queryRunning.value = true
  try {
    queryResult.value = await props.api.querySource(querySource.value, {
      kind: queryKind.value,
      query: queryText.value.trim(),
      rangeMinutes: Number(queryRange.value) || 60,
    })
  } catch (e) {
    queryError.value = errorMessage(e)
    queryResult.value = null
  } finally {
    queryRunning.value = false
  }
}

const logColumns = [
  { key: 'timestamp', label: 'Time' },
  { key: 'level', label: 'Level' },
  { key: 'service', label: 'Service' },
  { key: 'message', label: 'Message', primary: true },
]

const metricColumns = [
  { key: 'metric', label: 'Metric', primary: true },
  { key: 'labelsText', label: 'Labels' },
  { key: 'samples', label: 'Points' },
  { key: 'latest', label: 'Latest' },
]

const metricRows = computed(() => (queryResult.value?.series ?? []).map((s, idx) => {
  const last = s.points[s.points.length - 1]
  const labelsText = Object.entries(s.labels ?? {}).map(([k, v]) => `${k}=${v}`).join(', ') || '—'
  return {
    key: `${s.metric}-${idx}`,
    metric: s.metric,
    labelsText,
    samples: s.points.length,
    latest: last ? String(last.value) : '—',
  }
}))

async function draftSilence(row: Record<string, unknown>) {
  const monitorID = String(row.monitorID ?? '')
  const sourceRef = String(row.sourceName ?? '')
  const monitorName = String(row.name ?? '')
  const slug = monitorID.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-|-$/g, '').slice(0, 32) || 'monitor'
  const name = `silence-${slug}-${Math.floor(Date.now() / 1000)}`
  try {
    await props.api.createSilence(newSilenceRequest({
      name,
      sourceRef,
      monitorID,
      monitorName,
      durationMinutes: 30,
      reason: `Investigating alert: ${monitorName}`,
      requester: 'console',
    }))
    toast('ok', `Drafted PendingApproval silence ${name}.`)
    props.go(routePath({ page: 'silences' }))
  } catch (e) {
    toast('error', `Could not draft silence: ${errorMessage(e)}`)
  }
}

async function addDemoSource() {
  creatingDemo.value = true
  try {
    const name = sources.value.some(s => s.metadata.name === 'demo-telemetry')
      ? `demo-telemetry-${Math.floor(Date.now() / 1000) % 10000}`
      : 'demo-telemetry'
    await props.api.createSource(newDemoTelemetrySource(name))
    toast('ok', `Created demo telemetry source ${name}.`)
    await load()
  } catch (e) {
    toast('error', `Could not create demo source: ${errorMessage(e)}`)
  } finally {
    creatingDemo.value = false
  }
}

const showAsk = computed(() => canAskAssistant(props.ctx))
function ask() {
  props.ctx.askAssistant?.('Which monitors are firing in this workspace right now? Query metrics or logs to investigate the root cause and draft a silence request only if appropriate.')
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Observability"
    subtitle="Synced monitors across workspace TelemetrySources, live metrics/log query explorer, and approval-gated silence workflows."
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
      <a class="k-btn k-btn--primary" :href="href('silences')" @click="go('silences', $event)">
        Silences &amp; Sources
      </a>
    </template>

    <div class="obs-sections">
      <ResourceStatCards :cards="cards" aria-label="Observability summary" />

      <InlineNotification
        v-if="loaded && sources.length === 0"
        tone="info"
        message="No TelemetrySources configured yet. Add a demo source to populate realistic alerts and test queries."
      />
      <div v-if="loaded && sources.length === 0" class="obs-action-bar">
        <button class="k-btn k-btn--primary" type="button" :disabled="creatingDemo" @click="addDemoSource">
          {{ creatingDemo ? 'Adding…' : 'Add Demo Telemetry Source' }}
        </button>
      </div>

      <ResourceSectionCard title="Monitors &amp; Firing Alerts" description="Derived monitor state synced into Postgres from every TelemetrySource.">
        <div class="obs-toolbar">
          <Tabs v-model="stateFilter" :tabs="tabs" variant="secondary" mode="tablist" aria-label="Filter monitors by state" />
          <form class="obs-filters" @submit.prevent="load">
            <input
              v-model="serviceFilter"
              class="k-input"
              placeholder="Service filter"
              aria-label="Filter by service"
              @change="load"
            />
            <input
              v-model="searchQuery"
              class="k-input obs-search-input"
              placeholder="Search monitor, message, query…"
              aria-label="Search monitors"
              @change="load"
            />
            <button class="k-btn k-btn--ghost" type="submit">Apply</button>
          </form>
        </div>

        <ResourceTable
          :columns="columns"
          :rows="rows"
          variant="simple"
          aria-label="Monitors"
          row-key="key"
          :loaded="loaded"
          :loading="loading"
          empty-text="No monitors match the current filter."
        >
          <template #state="{ value }">
            <StatusBadge :status="String(value)" :tone="monitorTone(String(value))" />
          </template>
          <template #sourceName="{ value }">
            <a
              class="k-btn k-btn--text"
              :href="href(routePath({ page: 'source-detail', name: String(value) }))"
              @click.stop="go(routePath({ page: 'source-detail', name: String(value) }), $event)"
            >
              {{ value }}
            </a>
          </template>
          <template #updatedAt="{ value }">
            <ResourceTimestamp :value="String(value)" label="Updated" />
          </template>
          <template #actions="{ row }">
            <div class="obs-row-actions">
              <button
                v-if="String(row.state) !== 'OK'"
                class="k-btn k-btn--ghost"
                type="button"
                @click.stop="draftSilence(row)"
              >
                <BellOff :size="13" aria-hidden="true" /> Draft silence
              </button>
            </div>
          </template>
        </ResourceTable>
      </ResourceSectionCard>

      <ResourceSectionCard title="Query Explorer" description="Execute read-only metrics or logs queries via the telemetrysources/query verb.">
        <form class="obs-query-grid" @submit.prevent="runQuery">
          <div class="obs-field">
            <label class="obs-field-label" for="obs-q-source">Source</label>
            <FormSelect
              id="obs-q-source"
              v-model="querySource"
              :options="sourceOptions"
              placeholder="Select source"
              :disabled="sourceOptions.length === 0"
            />
          </div>
          <div class="obs-field">
            <label class="obs-field-label" for="obs-q-kind">Kind</label>
            <FormSelect id="obs-q-kind" v-model="queryKind" :options="kindOptions" />
          </div>
          <div class="obs-field">
            <label class="obs-field-label" for="obs-q-range">Range</label>
            <FormSelect id="obs-q-range" v-model="queryRange" :options="rangeOptions" />
          </div>
          <div class="obs-field">
            <label class="obs-field-label" for="obs-q-expr">Query</label>
            <input
              id="obs-q-expr"
              v-model="queryText"
              class="k-input obs-mono"
              placeholder="PromQL, Datadog metric, or log search filter"
            />
          </div>
          <button class="k-btn k-btn--primary" type="submit" :disabled="queryRunning || sourceOptions.length === 0">
            <Play :size="14" aria-hidden="true" /> {{ queryRunning ? 'Running…' : 'Run query' }}
          </button>
        </form>

        <InlineNotification v-if="queryError" tone="error" :message="queryError" />

        <template v-if="queryResult">
          <div class="obs-query-summary">{{ queryResult.summary }}</div>
          <ResourceTable
            v-if="queryResult.kind === 'metrics'"
            :columns="metricColumns"
            :rows="metricRows"
            variant="simple"
            aria-label="Metric series results"
            row-key="key"
            :loaded="true"
            empty-text="No series returned."
          />
          <ResourceTable
            v-else
            :columns="logColumns"
            :rows="(queryResult.logs ?? []).map((l, i) => ({ ...l, key: `${l.timestamp}-${i}` }))"
            variant="simple"
            aria-label="Log query results"
            row-key="key"
            :loaded="true"
            empty-text="No log entries returned."
          >
            <template #timestamp="{ value }">
              <ResourceTimestamp :value="String(value)" label="Time" />
            </template>
            <template #level="{ value }">
              <StatusBadge :status="String(value)" :tone="String(value) === 'ERROR' ? 'danger' : String(value) === 'WARN' ? 'warning' : 'muted'" />
            </template>
          </ResourceTable>
        </template>
      </ResourceSectionCard>
    </div>
  </ResourcePage>
</template>
