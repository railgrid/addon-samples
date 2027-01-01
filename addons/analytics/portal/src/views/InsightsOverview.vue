<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection, useWatchRefresh } from '@portal/portalkit/useWatch'
import { MessageSquare, Play, Plus, Sparkles } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  deltaTone,
  newAnalyticsSource,
  newSavedInsight,
  parseEvents,
  type AnalyticsSource,
  type InsightSnapshot,
  type InsightType,
  type QueryResult,
  type SavedInsight,
} from '../addon'
import { errorMessage, type AnalyticsAPI } from '../api'
import { canAskAssistant, type AnalyticsContext } from '../context'
import { routePath } from '../routes'
import ResultChart from './ResultChart.vue'

const props = defineProps<{
  api: AnalyticsAPI
  ctx: AnalyticsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items: sources } = useWatchedCollection<AnalyticsSource>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchSources(),
}))
const { items: insightsList } = useWatchedCollection<SavedInsight>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchInsights(),
}))

const summary = ref<InsightSnapshot[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const seeding = ref(false)

async function loadSummary() {
  loading.value = true
  try {
    const out = await props.api.summary()
    summary.value = out.insights ?? []
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void loadSummary()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchInsights()] }), loadSummary)

const cards = computed(() => {
  if (summary.value.length > 0) {
    return summary.value.map(s => ({
      name: s.insightName,
      type: s.insightType,
      headline: s.headlineValue || '—',
      delta: s.deltaPercent || '0.0%',
      capturedAt: s.capturedAt,
    }))
  }
  return insightsList.value.map(i => ({
    name: i.metadata.name,
    type: i.spec?.insightType ?? 'trend',
    headline: i.status?.headlineValue || '—',
    delta: i.status?.deltaPercent || '0.0%',
    capturedAt: i.status?.lastComputedAt,
  }))
})

// Query Builder state
const selectedSource = ref('')
const insightType = ref<InsightType>('trend')
const eventsText = ref('page_view')
const rangeDays = ref(14)
const breakdownBy = ref('')
const featureFlagKey = ref('')
const running = ref(false)
const queryError = ref('')
const queryResult = ref<QueryResult | null>(null)

watch(
  sources,
  list => {
    if (!selectedSource.value && list.length > 0) {
      selectedSource.value = list[0].metadata.name
    }
  },
  { immediate: true },
)

const sourceOptions = computed(() => sources.value.map(s => ({ value: s.metadata.name, label: `${s.spec?.displayName || s.metadata.name} (${s.spec?.provider || 'mock'})` })))
const typeOptions = [
  { value: 'trend', label: 'Trend' },
  { value: 'funnel', label: 'Funnel' },
  { value: 'retention', label: 'Retention' },
]

watch(insightType, t => {
  if (t === 'funnel' && eventsText.value === 'page_view') {
    eventsText.value = 'signed_up, connected_source, created_insight'
  } else if (t === 'retention' && eventsText.value === 'page_view') {
    eventsText.value = 'signed_up, dashboard_viewed'
  }
})

async function runBuilder() {
  queryError.value = ''
  if (!selectedSource.value) {
    queryError.value = 'Select an AnalyticsSource first (or add demo data).'
    return
  }
  const events = parseEvents(eventsText.value)
  if (events.length === 0) {
    queryError.value = 'Enter at least one event name.'
    return
  }
  running.value = true
  try {
    queryResult.value = await props.api.runQuery(selectedSource.value, {
      insightType: insightType.value,
      events,
      rangeDays: rangeDays.value || 14,
      breakdownBy: breakdownBy.value.trim() || undefined,
      featureFlagKey: featureFlagKey.value.trim() || undefined,
    })
  } catch (e) {
    queryError.value = errorMessage(e)
  } finally {
    running.value = false
  }
}

async function addDemo() {
  seeding.value = true
  error.value = null
  const ignoreExists = (e: unknown) => {
    if (!isKubeAlreadyExists(e)) throw e
  }
  try {
    await props.api
      .createSource(
        newAnalyticsSource('demo-saas', {
          displayName: 'Demo SaaS (Mock)',
          provider: 'mock',
          projectId: 'acme-saas',
          pollIntervalMinutes: 30,
        }),
      )
      .catch(ignoreExists)

    const demoInsights = [
      newSavedInsight('dau-trend', {
        sourceRef: 'demo-saas',
        displayName: 'Daily Active Users',
        insightType: 'trend',
        events: ['active_user'],
        rangeDays: 14,
        breakdownBy: 'platform',
      }),
      newSavedInsight('onboarding-funnel', {
        sourceRef: 'demo-saas',
        displayName: 'Onboarding Funnel',
        insightType: 'funnel',
        events: ['signed_up', 'connected_source', 'created_insight'],
        rangeDays: 30,
        featureFlagKey: 'guided-onboarding-v2',
      }),
      newSavedInsight('weekly-retention', {
        sourceRef: 'demo-saas',
        displayName: 'Weekly Retention',
        insightType: 'retention',
        events: ['signed_up', 'dashboard_viewed'],
        rangeDays: 42,
      }),
    ]
    for (const insight of demoInsights) {
      await props.api.createInsight(insight).catch(ignoreExists)
    }
    selectedSource.value = 'demo-saas'
    toast('ok', 'Demo source and insights added. Snapshots will populate momentarily.')
    void loadSummary()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    seeding.value = false
  }
}

const showAsk = computed(() => canAskAssistant(props.ctx))
function ask() {
  props.ctx.askAssistant?.('Summarize the latest saved analytics insights in this workspace, highlighting the biggest positive and negative deltas.')
}

const detailPath = (name: string) => routePath({ page: 'insight-detail', name })
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Insights"
    subtitle="KPI snapshots across saved product analytics insights and an interactive query builder."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="loadSummary"
  >
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="addDemo">
        <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? 'Adding demo…' : 'Add Demo Source & Insights' }}
      </button>
      <a class="k-btn k-btn--primary" :href="href('insights/new')" @click="go('insights/new', $event)">
        <Plus :size="14" aria-hidden="true" /> New insight
      </a>
    </template>

    <div class="an-sections">
      <div v-if="cards.length" class="an-kpi-grid" aria-label="KPI snapshots">
        <button
          v-for="card in cards"
          :key="card.name"
          type="button"
          class="an-kpi-card"
          @click="go(detailPath(card.name))"
        >
          <div class="an-kpi-card__top">
            <span class="an-kpi-card__label">{{ card.name }}</span>
            <span :class="`an-delta an-delta--${deltaTone(card.delta)}`">{{ card.delta }}</span>
          </div>
          <strong class="an-kpi-card__value">{{ card.headline }}</strong>
          <div class="an-kpi-card__meta">
            <span class="k-badge">{{ card.type }}</span>
            <ResourceTimestamp v-if="card.capturedAt" :value="card.capturedAt" label="Captured" />
            <span v-else>Computing…</span>
          </div>
        </button>
      </div>
      <InlineNotification
        v-else-if="loaded && !error"
        tone="info"
        message="No saved insights yet. Click Add Demo Source & Insights to seed a mock SaaS source with trends, a funnel, and retention cohorts."
      />

      <ResourceSectionCard title="Query Builder" description="Run ad-hoc trend, funnel, or retention queries via analyticssources/run-query.">
        <form @submit.prevent="runBuilder">
          <div class="an-builder-grid">
            <div class="an-field">
              <label class="an-field-label" for="qb-source">Analytics Source</label>
              <FormSelect
                id="qb-source"
                v-model="selectedSource"
                :options="sourceOptions"
                placeholder="Select a source…"
                :disabled="sourceOptions.length === 0"
              />
              <span v-if="sourceOptions.length === 0" class="an-field-hint">No sources configured yet.</span>
            </div>

            <div class="an-field">
              <label class="an-field-label" for="qb-type">Insight Type</label>
              <FormSelect id="qb-type" v-model="insightType" :options="typeOptions" />
            </div>

            <div class="an-field">
              <label class="an-field-label" for="qb-range">Lookback (days)</label>
              <input id="qb-range" v-model.number="rangeDays" class="k-input" type="number" min="1" max="365" />
            </div>

            <div class="an-field">
              <label class="an-field-label" for="qb-breakdown">Breakdown property (optional)</label>
              <input id="qb-breakdown" v-model="breakdownBy" class="k-input" placeholder="platform, plan, source" autocomplete="off" />
            </div>

            <div class="an-field">
              <label class="an-field-label" for="qb-flag">Feature flag key (optional)</label>
              <input id="qb-flag" v-model="featureFlagKey" class="k-input" placeholder="guided-onboarding-v2" autocomplete="off" />
            </div>
          </div>

          <div class="an-field" style="margin-top: 12px">
            <label class="an-field-label" for="qb-events">Events (comma-separated)</label>
            <input
              id="qb-events"
              v-model="eventsText"
              class="k-input"
              placeholder="signed_up, connected_source, created_insight"
              autocomplete="off"
            />
          </div>

          <div class="an-builder-actions">
            <button class="k-btn k-btn--primary" type="submit" :disabled="running || sourceOptions.length === 0">
              <Play :size="14" aria-hidden="true" /> {{ running ? 'Running…' : 'Run query' }}
            </button>
          </div>
          <InlineNotification v-if="queryError" tone="error" :message="queryError" style="margin-top: 12px" />
        </form>

        <ResultChart v-if="queryResult" :result="queryResult" />
      </ResourceSectionCard>
    </div>
  </ResourcePage>
</template>
