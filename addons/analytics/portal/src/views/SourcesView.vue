<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Plus } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { insightStatus, sourceStatus, type AnalyticsSource, type SavedInsight } from '../addon'
import { errorMessage, type AnalyticsAPI } from '../api'
import type { AnalyticsContext } from '../context'
import { routePath } from '../routes'
import { askToDeleteInsight, askToDeleteSource, removeInsight, removeSource } from './remove'

const props = defineProps<{
  api: AnalyticsAPI
  ctx: AnalyticsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items: sources, synced: sourcesSynced, error: sourcesError } = useWatchedCollection<AnalyticsSource>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchSources(),
}))
const { items: insights, synced: insightsSynced, error: insightsError } = useWatchedCollection<SavedInsight>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchInsights(),
}))

const deletingSource = ref<Record<string, boolean>>({})
const deletingInsight = ref<Record<string, boolean>>({})
const actionError = ref('')

const sourceColumns = [
  { key: 'name', label: 'Name', primary: true },
  { key: 'provider', label: 'Provider' },
  { key: 'trackedEvents', label: 'Events' },
  { key: 'lastSyncedAt', label: 'Last Synced' },
  { key: 'status', label: 'Status' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]
const sourceRows = computed(() =>
  sources.value.map(s => ({
    name: s.metadata.name,
    uid: s.metadata.uid,
    provider: s.spec?.provider ?? 'mock',
    trackedEvents: s.status?.trackedEvents ?? 0,
    lastSyncedAt: s.status?.lastSyncedAt ?? '',
    status: deletingSource.value[s.metadata.name] ? 'Deleting' : sourceStatus(s),
    actions: '',
  })),
)

const insightColumns = [
  { key: 'name', label: 'Insight', primary: true },
  { key: 'source', label: 'Source' },
  { key: 'type', label: 'Type' },
  { key: 'headline', label: 'Headline' },
  { key: 'delta', label: 'Delta' },
  { key: 'status', label: 'Status' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]
const insightRows = computed(() =>
  insights.value.map(i => ({
    name: i.metadata.name,
    uid: i.metadata.uid,
    source: i.spec?.sourceRef ?? '',
    type: i.spec?.insightType ?? 'trend',
    headline: i.status?.headlineValue || '—',
    delta: i.status?.deltaPercent || '—',
    status: deletingInsight.value[i.metadata.name] ? 'Deleting' : insightStatus(i),
    actions: '',
  })),
)

const sourceDetail = (name: unknown) => routePath({ page: 'source-detail', name: String(name) })
const insightDetail = (name: unknown) => routePath({ page: 'insight-detail', name: String(name) })

async function deleteSourceRow(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDeleteSource(name))) return
  actionError.value = ''
  deletingSource.value = { ...deletingSource.value, [name]: true }
  try {
    await removeSource(props.api, name, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    actionError.value = `Could not delete source ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...deletingSource.value }
    delete next[name]
    deletingSource.value = next
  }
}

async function deleteInsightRow(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDeleteInsight(name))) return
  actionError.value = ''
  deletingInsight.value = { ...deletingInsight.value, [name]: true }
  try {
    await removeInsight(props.api, name, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    actionError.value = `Could not delete insight ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...deletingInsight.value }
    delete next[name]
    deletingInsight.value = next
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Sources"
    subtitle="Manage AnalyticsSource connections (mock, PostHog, Mixpanel) and SavedInsight definitions."
    :loaded="sourcesSynced && insightsSynced"
    :error="sourcesError || insightsError || null"
    :stale="(sourcesSynced && !!sourcesError) || (insightsSynced && !!insightsError)"
  >
    <template #actions>
      <a class="k-btn k-btn--ghost" :href="href('insights/new')" @click="go('insights/new', $event)">
        <Plus :size="14" aria-hidden="true" /> New insight
      </a>
      <a class="k-btn k-btn--primary" :href="href('sources/new')" @click="go('sources/new', $event)">
        <Plus :size="14" aria-hidden="true" /> New source
      </a>
    </template>

    <div class="an-sections">
      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <ResourceSectionCard title="Analytics Sources" description="Workspace connections to product analytics providers.">
        <ResourceTable
          :columns="sourceColumns"
          :rows="sourceRows"
          aria-label="Analytics sources"
          row-key="name"
          searchable
          search-placeholder="Search sources…"
          :loaded="sourcesSynced"
          empty-text="No analytics sources yet."
          @row-click="(row) => go(sourceDetail(row.name))"
        >
          <template #name="{ value }">
            <a class="k-btn k-btn--ghost k-table-resource-link" :href="href(sourceDetail(value))" @click.stop="go(sourceDetail(value), $event)">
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
            <div class="an-row-actions">
              <ResourceTableDeleteButton
                :label="`Delete source ${String(row.name)}`"
                :busy-label="`Deleting source ${String(row.name)}…`"
                :busy="!!deletingSource[String(row.name)]"
                :disabled="!!deletingSource[String(row.name)]"
                @click="deleteSourceRow(row)"
              />
            </div>
          </template>
        </ResourceTable>
      </ResourceSectionCard>

      <ResourceSectionCard title="Saved Insights" description="Recurring queries snapshotted into Postgres. Click an insight to view snapshot history.">
        <ResourceTable
          :columns="insightColumns"
          :rows="insightRows"
          aria-label="Saved insights"
          row-key="name"
          searchable
          search-placeholder="Search insights…"
          :loaded="insightsSynced"
          empty-text="No saved insights yet."
          @row-click="(row) => go(insightDetail(row.name))"
        >
          <template #name="{ value }">
            <a class="k-btn k-btn--ghost k-table-resource-link" :href="href(insightDetail(value))" @click.stop="go(insightDetail(value), $event)">
              {{ value }}
            </a>
          </template>
          <template #status="{ row }">
            <StatusBadge :status="String(row.status)" />
          </template>
          <template #actions="{ row }">
            <div class="an-row-actions">
              <ResourceTableDeleteButton
                :label="`Delete insight ${String(row.name)}`"
                :busy-label="`Deleting insight ${String(row.name)}…`"
                :busy="!!deletingInsight[String(row.name)]"
                :disabled="!!deletingInsight[String(row.name)]"
                @click="deleteInsightRow(row)"
              />
            </div>
          </template>
        </ResourceTable>
      </ResourceSectionCard>
    </div>
  </ResourcePage>
</template>
