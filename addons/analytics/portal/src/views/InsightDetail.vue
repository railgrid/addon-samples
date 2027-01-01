<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { MessageSquare, RefreshCw, Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { deltaTone, insightStatus, type InsightSnapshot, type SavedInsight } from '../addon'
import { errorMessage, type AnalyticsAPI } from '../api'
import { canAskAssistant, type AnalyticsContext, type AssistantEvent } from '../context'
import { routePath } from '../routes'
import ResultChart from './ResultChart.vue'
import { askToDeleteInsight, removeInsight } from './remove'

const props = defineProps<{
  api: AnalyticsAPI
  ctx: AnalyticsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const insight = ref<SavedInsight | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const refreshing = ref(false)
const deleting = ref(false)

const snapshots = ref<InsightSnapshot[]>([])
const snapsLoaded = ref(false)
const snapsLoading = ref(false)
const snapsError = ref<string | null>(null)

async function load() {
  loading.value = true
  try {
    insight.value = await props.api.getInsight(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `SavedInsight "${props.name}" was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadSnapshots() {
  const uid = insight.value?.metadata.uid
  if (!uid) return
  snapsLoading.value = true
  try {
    const out = await props.api.snapshots(uid, 30)
    snapshots.value = out.snapshots ?? []
    snapsError.value = null
  } catch (e) {
    snapsError.value = errorMessage(e)
  } finally {
    snapsLoaded.value = true
    snapsLoading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchInsights(props.name)] }), load)
watch(() => [insight.value?.metadata.uid, insight.value?.status?.lastComputedAt], () => void loadSnapshots(), { immediate: true })

const latestPayload = computed(() => snapshots.value[0]?.payload ?? null)
const status = computed(() => (insight.value ? insightStatus(insight.value) : ''))

const columns = [
  { key: 'capturedAt', label: 'Captured', primary: true },
  { key: 'headlineValue', label: 'Headline' },
  { key: 'deltaPercent', label: 'Delta' },
  { key: 'id', label: 'Snapshot ID' },
]
const rows = computed(() =>
  snapshots.value.map(s => ({
    id: s.id,
    capturedAt: s.capturedAt,
    headlineValue: s.headlineValue,
    deltaPercent: s.deltaPercent,
  })),
)

const citedHere = computed(() => props.cited?.resource === 'savedinsights' && props.cited.name === props.name)
watch(() => props.cited, event => {
  if (event?.resource === 'savedinsights' && event.name === props.name) void load()
})

const showAsk = computed(() => canAskAssistant(props.ctx))
function ask() {
  props.ctx.askAssistant?.(`Analyze the SavedInsight "${props.name}" in this workspace and explain its latest value and trend.`)
}

async function refreshNow() {
  refreshing.value = true
  try {
    await props.api.refreshInsight(props.name)
    toast('ok', `Snapshot refreshed for ${props.name}.`)
    await load()
    await loadSnapshots()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    refreshing.value = false
  }
}

async function destroy() {
  if (!(await askToDeleteInsight(props.name))) return
  deleting.value = true
  try {
    await removeInsight(props.api, props.name, insight.value?.metadata.uid)
    props.go('sources', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('sources') ?? ''" @back="go('sources', $event)">Sources &amp; Insights</ResourceBackLink>
  <ResourcePage
    :title="name"
    kind="SavedInsight"
    :loaded="loaded && !!insight"
    :loading="loading"
    :error="error"
    :stale="!!insight && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status><StatusBadge :status="status" /></template>
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!insight" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--primary" type="button" :disabled="refreshing || !insight" @click="refreshNow">
        <RefreshCw :size="14" aria-hidden="true" /> {{ refreshing ? 'Refreshing…' : 'Refresh now' }}
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !insight" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="an-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <template v-if="insight">
        <ResourceSectionCard title="Definition" description="Query configuration and latest computed headline.">
          <dl class="an-facts">
            <dt>Source</dt>
            <dd>
              <a
                v-if="insight.spec?.sourceRef"
                class="k-btn k-btn--text"
                :href="href(routePath({ page: 'source-detail', name: insight.spec.sourceRef }))"
                @click="go(routePath({ page: 'source-detail', name: insight.spec.sourceRef }), $event)"
              >
                {{ insight.spec.sourceRef }}
              </a>
              <span v-else>—</span>
            </dd>
            <dt>Type</dt><dd><span class="k-badge">{{ insight.spec?.insightType || 'trend' }}</span></dd>
            <dt>Events</dt><dd>{{ (insight.spec?.events ?? []).join(', ') || '—' }}</dd>
            <dt>Window</dt><dd>{{ insight.spec?.rangeDays ?? 14 }} days</dd>
            <dt>Breakdown</dt><dd>{{ insight.spec?.breakdownBy || 'none' }}</dd>
            <dt>Feature flag</dt><dd>{{ insight.spec?.featureFlagKey || 'none' }}</dd>
            <dt>Headline</dt>
            <dd>
              <strong>{{ insight.status?.headlineValue || '—' }}</strong>
              <span
                v-if="insight.status?.deltaPercent"
                :class="`an-delta an-delta--${deltaTone(insight.status.deltaPercent)}`"
                style="margin-left: 8px"
              >
                {{ insight.status.deltaPercent }}
              </span>
            </dd>
          </dl>
          <ResultChart v-if="latestPayload" :result="latestPayload" />
        </ResourceSectionCard>

        <InlineNotification v-if="insight.status?.lastError" tone="error" :message="insight.status.lastError" />

        <ResourceSectionCard title="Snapshot history" description="Historical rows read from GET …/snapshots?insight=<uid>&limit=30.">
          <ResourceTable
            :columns="columns"
            :rows="rows"
            variant="simple"
            aria-label="Snapshot history"
            row-key="id"
            :loaded="snapsLoaded"
            :loading="snapsLoading"
            :error="snapsError"
            retryable
            empty-text="No snapshots recorded yet. Click Refresh now to compute one."
            @retry="loadSnapshots()"
          >
            <template #capturedAt="{ value }"><ResourceTimestamp :value="String(value)" label="Captured" /></template>
            <template #deltaPercent="{ value }">
              <span :class="`an-delta an-delta--${deltaTone(String(value))}`">{{ value }}</span>
            </template>
          </ResourceTable>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="insight.status?.conditions ?? []"
          :generation="insight.metadata.generation"
          :observed-generation="insight.status?.observedGeneration"
          empty-text="This SavedInsight has not been computed yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
