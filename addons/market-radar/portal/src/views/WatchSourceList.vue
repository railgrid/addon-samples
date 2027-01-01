<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import ResourceTableEditButton from '@portal/portalkit/ResourceTableEditButton.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Plus, RefreshCw, Sparkles } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  DEMO_SOURCES,
  categoryLabel,
  sourceTypeLabel,
  watchSourceStatus,
  type WatchSource,
} from '../addon'
import { errorMessage, type MarketRadarAPI } from '../api'
import type { MarketRadarContext } from '../context'
import { routePath } from '../routes'
import { askToDelete, remove as removeSource } from './remove'

const props = defineProps<{
  api: MarketRadarAPI
  ctx: MarketRadarContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items, synced, error } = useWatchedCollection<WatchSource>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchTarget(),
}))

const polling = ref<Record<string, boolean>>({})
const deleting = ref<Record<string, boolean>>({})
const addingDemo = ref(false)
const actionError = ref('')

const columns = [
  { key: 'name', label: 'Source', primary: true },
  { key: 'category', label: 'Category' },
  { key: 'sourceType', label: 'Type' },
  { key: 'interval', label: 'Interval' },
  { key: 'items', label: 'Items' },
  { key: 'lastPolledAt', label: 'Last polled' },
  { key: 'status', label: 'Status' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() =>
  items.value.map(src => ({
    name: src.metadata.name,
    uid: src.metadata.uid,
    displayName: src.spec?.displayName || src.metadata.name,
    category: categoryLabel(src.spec?.category),
    sourceType: sourceTypeLabel(src.spec?.sourceType),
    interval: `${src.spec?.pollIntervalMinutes ?? 60}m`,
    items: src.status?.lastItemCount ?? 0,
    lastPolledAt: src.status?.lastPolledAt ?? '',
    lastError: src.status?.lastError ?? '',
    status: deleting.value[src.metadata.name] ? 'Deleting' : watchSourceStatus(src),
    actions: '',
  })),
)

const detailPath = (name: unknown) => routePath({ page: 'detail', name: String(name) })
const editPath = (name: unknown) => routePath({ page: 'edit', name: String(name) })

async function addDemoSources() {
  addingDemo.value = true
  actionError.value = ''
  let created = 0
  let skipped = 0
  try {
    for (const demo of DEMO_SOURCES) {
      try {
        await props.api.createSource(demo)
        created += 1
      } catch (e) {
        if (isKubeAlreadyExists(e)) {
          skipped += 1
        } else {
          throw e
        }
      }
    }
    if (created > 0) {
      toast('ok', `Added ${created} demo source${created === 1 ? '' : 's'}${skipped ? ` (${skipped} already existed)` : ''}.`)
    } else {
      toast('info', 'All demo sources already exist in this workspace.')
    }
  } catch (e) {
    actionError.value = `Could not add demo sources: ${errorMessage(e)}`
  } finally {
    addingDemo.value = false
  }
}

async function pollNow(row: Record<string, unknown>) {
  const name = String(row.name)
  actionError.value = ''
  polling.value = { ...polling.value, [name]: true }
  try {
    const res = await props.api.pollNow(name)
    toast('ok', `Polled ${name}: ${res.newItems} new, ${res.totalItems} total.`)
  } catch (e) {
    actionError.value = `Failed to poll ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...polling.value }
    delete next[name]
    polling.value = next
  }
}

async function remove(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDelete(name))) return
  actionError.value = ''
  deleting.value = { ...deleting.value, [name]: true }
  try {
    await removeSource(props.api, name, row.uid ? String(row.uid) : undefined)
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
    title="Watch Sources"
    subtitle="Configure RSS/Atom feeds, webpage diff monitors, or deterministic mock demo sources."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="addingDemo" @click="addDemoSources">
        <Sparkles :size="14" aria-hidden="true" /> {{ addingDemo ? 'Adding…' : 'Add Demo Sources' }}
      </button>
      <a class="k-btn k-btn--primary" :href="href('new')" @click="go('new', $event)">
        <Plus :size="14" aria-hidden="true" /> New watch source
      </a>
    </template>

    <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

    <ResourceTable
      :columns="columns"
      :rows="rows"
      aria-label="Watch Sources"
      row-key="name"
      searchable
      search-placeholder="Search watch sources…"
      :loaded="synced"
      empty-text="No watch sources configured yet. Click Add Demo Sources or create a source."
      :row-aria-label="(row) => `Open watch source ${String(row.name)}`"
      @row-click="(row) => go(detailPath(row.name))"
    >
      <template #name="{ row }">
        <div>
          <a class="k-btn k-btn--ghost k-table-resource-link" :href="href(detailPath(row.name))" @click.stop="go(detailPath(row.name), $event)">
            {{ row.displayName }}
          </a>
          <div v-if="row.lastError" class="mr-error-text">{{ row.lastError }}</div>
        </div>
      </template>
      <template #category="{ value }">
        <span class="k-badge">{{ value }}</span>
      </template>
      <template #lastPolledAt="{ value }">
        <ResourceTimestamp v-if="value" :value="String(value)" label="Last polled" />
        <span v-else>Never</span>
      </template>
      <template #status="{ row }">
        <StatusBadge :status="String(row.status)" />
      </template>
      <template #actions="{ row }">
        <div class="mr-row-actions">
          <button
            class="k-btn k-btn--ghost"
            type="button"
            :disabled="!!polling[String(row.name)]"
            @click.stop="pollNow(row)"
          >
            <RefreshCw :size="13" aria-hidden="true" /> {{ polling[String(row.name)] ? 'Polling…' : 'Poll now' }}
          </button>
          <ResourceTableEditButton
            :label="`Edit watch source ${String(row.name)}`"
            @click="go(editPath(row.name))"
          />
          <ResourceTableDeleteButton
            :label="`Delete watch source ${String(row.name)}`"
            :busy-label="`Deleting watch source ${String(row.name)}…`"
            :busy="!!deleting[String(row.name)]"
            :disabled="!!deleting[String(row.name)]"
            @click="remove(row)"
          />
        </div>
      </template>
    </ResourceTable>
  </ResourcePage>
</template>
