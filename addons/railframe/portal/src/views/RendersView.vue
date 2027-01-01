<script setup lang="ts">
// Persisted MP4 & Storyboard render history queried from the add-on's Postgres
// backend (GET/DELETE .../renders and authenticated thumbnail blobs).
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceStatCards from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Clapperboard, RefreshCw, Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { formatBytes, formatDuration, type Render, type VideoProject } from '../addon'
import { errorMessage, type RailframeAPI } from '../api'
import type { RailframeContext } from '../context'
import { routePath } from '../routes'
import AuthImage from './AuthImage.vue'
import { askToDelete, removeRender } from './remove'

const props = defineProps<{
  api: RailframeAPI
  ctx: RailframeContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items: projects } = useWatchedCollection<VideoProject>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchTarget(),
}))

const filterProject = ref('')
const renders = ref<Render[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleting = ref<Record<string, boolean>>({})

async function load() {
  loading.value = true
  try {
    const res = await props.api.listRenders(filterProject.value || undefined, 50)
    renders.value = res.renders
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

watch(filterProject, () => void load(), { immediate: true })

const projectOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'All video projects' },
  ...projects.value.map(p => ({
    value: p.metadata.name,
    label: p.spec?.displayName ? `${p.spec.displayName} (${p.metadata.name})` : p.metadata.name,
  })),
])

const statCards = computed(() => {
  const total = renders.value.length
  const mp4s = renders.value.filter(r => r.mode === 'mp4-client').length
  const storyboards = renders.value.filter(r => r.mode === 'storyboard').length
  const totalBytes = renders.value.reduce((acc, r) => acc + (r.fileSizeBytes ?? 0), 0)
  return [
    { id: 'total', label: 'Saved renders', value: String(total) },
    { id: 'mp4', label: 'MP4 exports', value: String(mp4s) },
    { id: 'storyboards', label: 'Storyboards', value: String(storyboards) },
    { id: 'bytes', label: 'Encoded output', value: totalBytes > 0 ? formatBytes(totalBytes) : '—' },
  ]
})

async function handleDelete(r: Render) {
  if (!(await askToDelete(`${r.videoProject} / ${r.compositionId}`, 'render'))) return
  deleting.value = { ...deleting.value, [r.id]: true }
  try {
    await removeRender(props.api, r.id)
    renders.value = renders.value.filter(item => item.id !== r.id)
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    const next = { ...deleting.value }
    delete next[r.id]
    deleting.value = next
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Renders"
    subtitle="History of MP4 exports and storyboard keyframe captures persisted in the add-on's Postgres database."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="load">
        <RefreshCw :size="14" aria-hidden="true" /> Refresh
      </button>
    </template>

    <div class="rf-sections">
      <ResourceStatCards v-if="loaded" :cards="statCards" aria-label="Render history summary" />

      <div class="rf-toolbar">
        <div class="rf-selector">
          <span class="rf-field-label">Filter by video project</span>
          <FormSelect
            v-model="filterProject"
            :options="projectOptions"
            aria-label="Filter by video project"
          />
        </div>
      </div>

      <InlineNotification
        v-if="loaded && !error && renders.length === 0"
        tone="info"
        message="No renders recorded yet. Export an MP4 or save a storyboard from Studio."
      />

      <div v-else class="rf-renders-list">
        <article v-for="r in renders" :key="r.id" class="rf-render-card">
          <div class="rf-render-header">
            <div class="rf-render-title">
              <a
                class="k-btn k-btn--ghost k-table-resource-link"
                :href="href(routePath({ page: 'detail', name: r.videoProject }))"
                @click="go(routePath({ page: 'detail', name: r.videoProject }), $event)"
              >
                {{ r.videoProject }}
              </a>
              <span class="rf-mono">{{ r.compositionId }}</span>
              <span class="k-badge">{{ r.mode }}</span>
              <span v-if="r.codec" class="k-badge">{{ r.codec }}</span>
            </div>
            <div class="rf-chip-row">
              <button
                type="button"
                class="k-btn k-btn--ghost"
                @click="go(routePath({ page: 'studio', name: r.videoProject }))"
              >
                <Clapperboard :size="14" aria-hidden="true" /> Open Studio
              </button>
              <button
                type="button"
                class="k-btn k-btn--danger"
                :disabled="!!deleting[r.id]"
                @click="handleDelete(r)"
              >
                <Trash2 :size="14" aria-hidden="true" />
                {{ deleting[r.id] ? 'Deleting…' : 'Delete' }}
              </button>
            </div>
          </div>

          <div class="rf-meta-line">
            <span>{{ r.width }}×{{ r.height }} @ {{ r.fps }} fps</span>
            <span>{{ formatDuration(r.durationFrames, r.fps) }} ({{ r.durationFrames }} frames)</span>
            <span v-if="r.fileSizeBytes">{{ formatBytes(r.fileSizeBytes) }}</span>
            <span v-if="r.createdBy">by {{ r.createdBy }}</span>
            <ResourceTimestamp :value="r.createdAt" label="Created" />
          </div>

          <div v-if="r.keyframes?.length" class="rf-keyframes">
            <div v-for="kf in r.keyframes" :key="kf.id" class="rf-keyframe-card">
              <div class="rf-keyframe-thumb">
                <AuthImage :api="api" :thumbnail-id="kf.id" :alt="`${r.compositionId} frame ${kf.frame}`" />
              </div>
              <div class="rf-keyframe-meta">
                <span class="rf-mono">Frame {{ kf.frame }}</span>
                <span>{{ kf.mediaType.replace('image/', '').toUpperCase() }}</span>
              </div>
            </div>
          </div>
        </article>
      </div>
    </div>
  </ResourcePage>
</template>
