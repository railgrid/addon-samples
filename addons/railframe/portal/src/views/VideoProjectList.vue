<script setup lang="ts">
// Collection view of VideoProjects in the workspace, kept live via Kubernetes watch.
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceStatCards from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Info, Plus } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { videoProjectStatus, type VideoProject } from '../addon'
import { errorMessage, type RailframeAPI } from '../api'
import { type RailframeContext } from '../context'
import { routePath } from '../routes'
import { askToDelete, removeVideoProject } from './remove'

const props = defineProps<{
  api: RailframeAPI
  ctx: RailframeContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items, synced, error } = useWatchedCollection<VideoProject>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchTarget(),
}))
const deleting = ref<Record<string, boolean>>({})
const deleteError = ref('')

const statCards = computed(() => {
  const total = items.value.length
  const ready = items.value.filter(vp => videoProjectStatus(vp) === 'Ready').length
  const totalComps = items.value.reduce((acc, vp) => acc + (vp.status?.compositions?.length ?? 0), 0)
  return [
    { id: 'projects', label: 'Video projects', value: String(total) },
    { id: 'ready', label: 'Ready', value: String(ready) },
    { id: 'compositions', label: 'Compositions', value: String(totalComps) },
  ]
})

const columns = [
  { key: 'name', label: 'Name', primary: true },
  { key: 'displayName', label: 'Display name' },
  { key: 'projectName', label: 'Apps project' },
  { key: 'compositionsCount', label: 'Compositions' },
  { key: 'status', label: 'Status' },
  { key: 'createdAt', label: 'Created' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() =>
  items.value.map(vp => ({
    name: vp.metadata.name,
    uid: vp.metadata.uid,
    displayName: vp.spec?.displayName || vp.metadata.name,
    projectName: vp.status?.projectName || vp.spec?.projectRef || '—',
    compositionsCount: vp.status?.compositions?.length ?? 0,
    status: deleting.value[vp.metadata.name] ? 'Deleting' : videoProjectStatus(vp),
    createdAt: vp.metadata.creationTimestamp ?? '',
    actions: '',
  })),
)

const studioPath = (name: unknown) => routePath({ page: 'studio', name: String(name) })
const detailPath = (name: unknown) => routePath({ page: 'detail', name: String(name) })

async function remove(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDelete(name, 'video project'))) return
  deleteError.value = ''
  deleting.value = { ...deleting.value, [name]: true }
  try {
    await removeVideoProject(props.api, name, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    deleteError.value = `Could not delete ${name}: ${errorMessage(e)}`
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
    title="Video projects"
    subtitle="Each VideoProject pairs a simple-webapp React project with a headless Playwright browser for deterministic motion-graphics rendering."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <a class="k-btn k-btn--primary" :href="href('new')" @click="go('new', $event)">
        <Plus :size="14" aria-hidden="true" /> New video project
      </a>
    </template>

    <div class="rf-sections">
      <ResourceStatCards v-if="synced" :cards="statCards" aria-label="Video project summary" />

      <InlineNotification
        v-if="deleteError"
        tone="error"
        :message="deleteError"
        dismissible
        @dismiss="deleteError = ''"
      />

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="Video projects"
        row-key="name"
        searchable
        search-placeholder="Search video projects…"
        :loaded="synced"
        empty-text="No video projects yet. Create one to build React/TSX motion graphics."
        :row-aria-label="(row) => `Open ${String(row.name)} in Studio`"
        @row-click="(row) => go(studioPath(row.name))"
      >
        <template #name="{ value }">
          <a
            class="k-btn k-btn--ghost k-table-resource-link"
            :href="href(studioPath(value))"
            @click.stop="go(studioPath(value), $event)"
          >
            {{ value }}
          </a>
        </template>
        <template #createdAt="{ value }">
          <ResourceTimestamp v-if="value" :value="String(value)" label="Created" />
          <span v-else>—</span>
        </template>
        <template #status="{ row }">
          <StatusBadge :status="String(row.status)" />
        </template>
        <template #actions="{ row }">
          <div class="rf-row-actions">
            <a
              class="k-btn k-btn--ghost rf-btn-compact rf-icon-only"
              :href="href(detailPath(row.name))"
              :aria-label="`Project details for ${String(row.name)}`"
              title="Project details"
              @click.stop="go(detailPath(row.name), $event)"
            >
              <Info :size="14" aria-hidden="true" />
            </a>
            <ResourceTableDeleteButton
              :label="`Delete video project ${String(row.name)}`"
              :busy-label="`Deleting video project ${String(row.name)}…`"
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
