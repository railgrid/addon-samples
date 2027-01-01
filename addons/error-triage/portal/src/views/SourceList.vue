<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Plus, Sparkles } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { errorMessage, type ErrorTriageAPI } from '../api'
import { sourceStatus, sourceStatusTone, type ErrorSource } from '../addon'
import type { ErrorTriageContext } from '../context'
import { routePath } from '../routes'
import { askToDeleteSource, removeSource } from './remove'

const props = defineProps<{
  api: ErrorTriageAPI
  ctx: ErrorTriageContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items, synced, error } = useWatchedCollection<ErrorSource>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchSources(),
}))

const seeding = ref(false)
const actionError = ref('')
const deleting = ref<Record<string, boolean>>({})

const columns = [
  { key: 'name', label: 'Source', primary: true },
  { key: 'provider', label: 'Provider' },
  { key: 'openIssueCount', label: 'Open Issues' },
  { key: 'lastSyncedAt', label: 'Last Sync' },
  { key: 'status', label: 'Status' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() =>
  items.value.map(src => ({
    name: src.metadata.name,
    uid: src.metadata.uid,
    displayName: src.spec?.displayName || src.metadata.name,
    provider: src.spec?.provider || 'mock',
    openIssueCount: src.status?.openIssueCount ?? 0,
    lastSyncedAt: src.status?.lastSyncedAt || '',
    status: deleting.value[src.metadata.name] ? 'Deleting' : sourceStatus(src),
    actions: '',
  })),
)

const detail = (name: unknown) => routePath({ page: 'source-detail', name: String(name) })

async function seedDemo() {
  actionError.value = ''
  seeding.value = true
  try {
    const res = await props.api.seedDemoMockSource('demo-mock')
    toast('ok', res.seededCount > 0 ? `Demo mock source ready (${res.seededCount} errors seeded).` : 'Demo mock source already seeded.')
    props.go('issues')
  } catch (e) {
    actionError.value = `Could not create demo mock source: ${errorMessage(e)}`
  } finally {
    seeding.value = false
  }
}

async function remove(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDeleteSource(name, String(row.displayName)))) return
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
    title="Sources"
    subtitle="Configure mock, Sentry, or Rollbar error sources that sync into this workspace's Error Queue."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemo">
        <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? 'Seeding…' : 'Create Demo Mock Source + Seed Errors' }}
      </button>
      <a class="k-btn k-btn--primary" :href="href('sources/new')" @click="go('sources/new', $event)">
        <Plus :size="14" aria-hidden="true" /> New source
      </a>
    </template>

    <div class="et-sections">
      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="Error sources"
        row-key="name"
        searchable
        search-placeholder="Search sources…"
        :loaded="synced"
        empty-text="No error sources configured yet. Use Create Demo Mock Source + Seed Errors to try it immediately."
        :row-aria-label="(row) => `Open source ${String(row.displayName)}`"
        @row-click="(row) => go(detail(row.name))"
      >
        <template #name="{ row }">
          <div class="et-issue-title">
            <a class="et-issue-headline" :href="href(detail(row.name))" @click.stop="go(detail(row.name), $event)">
              {{ row.displayName }}
            </a>
            <span class="et-issue-meta et-mono">{{ row.name }}</span>
          </div>
        </template>
        <template #provider="{ value }">
          <span class="k-badge">{{ value }}</span>
        </template>
        <template #openIssueCount="{ value }">
          <span class="et-mono">{{ Number(value).toLocaleString() }}</span>
        </template>
        <template #lastSyncedAt="{ value }">
          <ResourceTimestamp v-if="value" :value="String(value)" label="Synced" />
          <span v-else class="et-issue-meta">Never</span>
        </template>
        <template #status="{ row }">
          <StatusBadge :status="String(row.status)" :tone="sourceStatusTone(String(row.status))" />
        </template>
        <template #actions="{ row }">
          <div class="et-row-actions" @click.stop>
            <ResourceTableDeleteButton
              :label="`Delete source ${String(row.name)}`"
              :busy-label="`Deleting source ${String(row.name)}…`"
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
