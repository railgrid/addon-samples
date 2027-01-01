<script setup lang="ts">
// Detail page for a single VideoProject: spec/status facts, discovered compositions,
// watched RenderJobs, recent storyboard/MP4 renders in Postgres, and conditions.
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
import {
  Clapperboard,
  Layers,
  RefreshCw,
  Sparkles,
  Trash2,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  formatBytes,
  formatDuration,
  newRenderJob,
  renderJobStatus,
  videoProjectStatus,
  type Render,
  type RenderJob,
  type VideoProject,
} from '../addon'
import { errorMessage, type RailframeAPI } from '../api'
import { type AssistantEvent, type RailframeContext } from '../context'
import { routePath } from '../routes'
import AuthImage from './AuthImage.vue'
import { askToDelete, removeVideoProject } from './remove'

const props = defineProps<{
  api: RailframeAPI
  ctx: RailframeContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const videoProject = ref<VideoProject | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const renderJobs = ref<RenderJob[]>([])
const jobsLoaded = ref(false)
const jobsLoading = ref(false)

const renders = ref<Render[]>([])
const rendersLoaded = ref(false)
const rendersLoading = ref(false)
const rendersError = ref<string | null>(null)

const seeding = ref(false)
const syncing = ref(false)
const togglingPreview = ref(false)
const queueingJob = ref(false)
const deleting = ref(false)
const actionError = ref('')

async function load() {
  loading.value = true
  try {
    videoProject.value = await props.api.get(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `There is no VideoProject "${props.name}" in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadJobs() {
  jobsLoading.value = true
  try {
    const all = await props.api.listRenderJobs()
    renderJobs.value = all.filter(j => j.spec?.videoProjectRef === props.name)
  } catch {
    // Non-fatal; primary page error is handled by load().
  } finally {
    jobsLoaded.value = true
    jobsLoading.value = false
  }
}

async function loadRenders() {
  rendersLoading.value = true
  try {
    const res = await props.api.listRenders(props.name, 10)
    renders.value = res.renders
    rendersError.value = null
  } catch (e) {
    rendersError.value = errorMessage(e)
  } finally {
    rendersLoaded.value = true
    rendersLoading.value = false
  }
}

void load()
void loadJobs()
void loadRenders()

useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchTarget(props.name)] }), load)
useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.watchRenderJobsTarget()] }),
  () => {
    void loadJobs()
    void loadRenders()
  },
)

watch(
  () => props.cited,
  event => {
    if (event?.name === props.name) {
      void load()
    }
  },
)

const status = computed(() => (videoProject.value ? videoProjectStatus(videoProject.value) : ''))
const citedHere = computed(() => props.cited?.name === props.name)

const compColumns = [
  { key: 'id', label: 'Composition ID', primary: true },
  { key: 'title', label: 'Title' },
  { key: 'dimensions', label: 'Size' },
  { key: 'fps', label: 'FPS' },
  { key: 'duration', label: 'Duration' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const compRows = computed(() =>
  (videoProject.value?.status?.compositions ?? []).map(c => ({
    id: c.id,
    title: c.title || c.id,
    dimensions: `${c.width}×${c.height}`,
    fps: `${c.fps}`,
    duration: `${formatDuration(c.durationInFrames, c.fps)} (${c.durationInFrames}f)`,
    actions: '',
  })),
)

const jobColumns = [
  { key: 'name', label: 'Job', primary: true },
  { key: 'composition', label: 'Composition' },
  { key: 'mode', label: 'Mode' },
  { key: 'progress', label: 'Frames' },
  { key: 'status', label: 'Status' },
  { key: 'createdAt', label: 'Created' },
]

const jobRows = computed(() =>
  renderJobs.value.map(j => ({
    name: j.metadata.name,
    composition: j.spec?.compositionId ?? '—',
    mode: j.spec?.mode ?? 'storyboard',
    progress: `${j.status?.framesCaptured ?? 0} / ${j.status?.totalFrames ?? j.spec?.keyframeCount ?? '—'}`,
    status: renderJobStatus(j),
    createdAt: j.metadata.creationTimestamp ?? '',
  })),
)

function openInStudio() {
  props.go(routePath({ page: 'studio', name: props.name }))
}

async function runSeed() {
  actionError.value = ''
  seeding.value = true
  try {
    const res = await props.api.seedScaffold(props.name, videoProject.value?.spec?.seedTemplate)
    toast('ok', `Seeded ${res.filesCount} files into ${res.projectName}.`)
    await load()
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    seeding.value = false
  }
}

async function runSync() {
  actionError.value = ''
  syncing.value = true
  try {
    const res = await props.api.syncCompositions(props.name)
    toast('ok', `Synced ${res.compositions.length} composition(s).`)
    await load()
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    syncing.value = false
  }
}

async function togglePreviewAccess() {
  if (!videoProject.value || togglingPreview.value) return
  const nextMode = videoProject.value.status?.previewPrivate ? 'public' : 'private'
  actionError.value = ''
  togglingPreview.value = true
  try {
    const res = await props.api.setPreviewAccess(props.name, nextMode)
    toast('ok', `Dev preview set to ${res.mode}.`)
    await load()
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    togglingPreview.value = false
  }
}

async function saveStoryboard(compositionId?: string) {
  const targetComp =
    compositionId ||
    videoProject.value?.spec?.defaultComposition ||
    videoProject.value?.status?.compositions?.[0]?.id
  if (!targetComp) {
    actionError.value = 'Sync compositions first so there is a composition to capture.'
    return
  }
  actionError.value = ''
  queueingJob.value = true
  try {
    const jobName = `${props.name}-${targetComp}-${Date.now().toString(36)}`
      .toLowerCase()
      .replace(/[^a-z0-9-]+/g, '-')
      .slice(0, 63)
      .replace(/-+$/, '')
    await props.api.createRenderJob(
      newRenderJob(jobName, {
        videoProjectRef: props.name,
        compositionId: targetComp,
        mode: 'storyboard',
        keyframeCount: 6,
      }),
    )
    toast('ok', `Queued storyboard RenderJob "${jobName}".`)
    await loadJobs()
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    queueingJob.value = false
  }
}

async function destroy() {
  if (!(await askToDelete(props.name, 'video project'))) return
  deleting.value = true
  try {
    await removeVideoProject(props.api, props.name, videoProject.value?.metadata.uid)
    props.go('videoprojects', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('videoprojects') ?? ''" @back="go('videoprojects')">
    Video projects
  </ResourceBackLink>
  <ResourcePage
    :title="videoProject?.spec?.displayName || name"
    kind="VideoProject"
    :loaded="loaded && !!videoProject"
    :loading="loading"
    :error="error"
    :stale="!!videoProject && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status>
      <StatusBadge :status="status" />
    </template>
    <template #actions>
      <button class="k-btn k-btn--primary" type="button" :disabled="!videoProject" @click="openInStudio">
        <Clapperboard :size="14" aria-hidden="true" /> Open in Studio
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!videoProject || seeding" @click="runSeed">
        <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? 'Seeding…' : 'Seed scaffold' }}
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!videoProject || syncing" @click="runSync">
        <RefreshCw :size="14" aria-hidden="true" /> {{ syncing ? 'Syncing…' : 'Sync compositions' }}
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !videoProject" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="rf-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply. This is the VideoProject as it stands now."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />
      <InlineNotification
        v-if="actionError"
        tone="error"
        :message="actionError"
        dismissible
        @dismiss="actionError = ''"
      />

      <template v-if="videoProject">
        <ResourceSectionCard title="Project runtime" description="Linked Railgrid apps project, Playwright browser instance, and live preview URL.">
          <dl class="rf-facts">
            <dt>Resource name</dt>
            <dd class="rf-mono">{{ videoProject.metadata.name }}</dd>
            <dt>Description</dt>
            <dd>{{ videoProject.spec?.description || '—' }}</dd>
            <dt>Seed template</dt>
            <dd>{{ videoProject.spec?.seedTemplate || 'marketing-demo' }}</dd>
            <dt>Apps project</dt>
            <dd class="rf-mono">{{ videoProject.status?.projectName || videoProject.spec?.projectRef || 'Provisioning…' }}</dd>
            <dt>Browser sandbox</dt>
            <dd class="rf-mono">{{ videoProject.status?.browserInstance || videoProject.spec?.browserInstanceRef || 'Provisioning…' }}</dd>
            <dt>Preview URL</dt>
            <dd class="rf-mono">
              <a
                v-if="videoProject.status?.previewURL"
                :href="videoProject.status.previewURL"
                target="_blank"
                rel="noopener noreferrer"
              >
                {{ videoProject.status.previewURL }}
              </a>
              <span v-else>—</span>
            </dd>
            <dt>Scaffold seeded</dt>
            <dd>{{ videoProject.status?.scaffoldSeeded ? 'Yes' : 'No' }}</dd>
            <dt>Live preview access</dt>
            <dd class="rf-chip-row">
              <span class="k-badge">{{ videoProject.status?.previewPrivate ? 'Private (cookie-gated)' : 'Public (embeddable)' }}</span>
              <button
                type="button"
                class="k-btn k-btn--ghost rf-btn-compact"
                :disabled="togglingPreview"
                @click="togglePreviewAccess"
              >
                {{
                  togglingPreview
                    ? 'Updating…'
                    : videoProject.status?.previewPrivate
                      ? 'Switch to public'
                      : 'Switch to private'
                }}
              </button>
            </dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Compositions" description="Discovered from window.__RAILFRAME__.getManifest() in the live React project.">
          <ResourceTable
            :columns="compColumns"
            :rows="compRows"
            variant="simple"
            aria-label="Compositions"
            row-key="id"
            :loaded="loaded"
            empty-text="No compositions synced yet. Seed scaffold and click Sync compositions."
          >
            <template #actions="{ row }">
              <div class="rf-row-actions">
                <button
                  type="button"
                  class="k-btn k-btn--ghost"
                  :disabled="queueingJob"
                  @click.stop="saveStoryboard(String(row.id))"
                >
                  <Layers :size="14" aria-hidden="true" /> Storyboard
                </button>
                <button type="button" class="k-btn k-btn--primary" @click.stop="openInStudio">
                  <Clapperboard :size="14" aria-hidden="true" /> Studio
                </button>
              </div>
            </template>
          </ResourceTable>
        </ResourceSectionCard>

        <ResourceSectionCard title="Render jobs" description="Declarative RenderJob objects reconciled into storyboard keyframes in Postgres.">
          <template #actions>
            <button
              type="button"
              class="k-btn k-btn--ghost"
              :disabled="queueingJob || compRows.length === 0"
              @click="saveStoryboard()"
            >
              <Layers :size="14" aria-hidden="true" /> {{ queueingJob ? 'Queueing…' : 'Save storyboard' }}
            </button>
          </template>
          <ResourceTable
            :columns="jobColumns"
            :rows="jobRows"
            variant="simple"
            aria-label="Render jobs"
            row-key="name"
            :loaded="jobsLoaded"
            :loading="jobsLoading"
            empty-text="No RenderJobs yet for this VideoProject."
          >
            <template #status="{ row }">
              <StatusBadge :status="String(row.status)" />
            </template>
            <template #createdAt="{ value }">
              <ResourceTimestamp v-if="value" :value="String(value)" label="Created" />
              <span v-else>—</span>
            </template>
          </ResourceTable>
        </ResourceSectionCard>

        <ResourceSectionCard title="Recent renders" description="MP4 exports and storyboard keyframe captures persisted in the add-on's Postgres database.">
          <InlineNotification v-if="rendersError" tone="error" :message="rendersError" />
          <p v-else-if="rendersLoaded && renders.length === 0" class="rf-field-hint">
            No renders saved yet. Export an MP4 from Studio or save a storyboard.
          </p>
          <div v-else class="rf-renders-list">
            <article v-for="r in renders" :key="r.id" class="rf-render-card">
              <div class="rf-render-header">
                <div class="rf-render-title">
                  <span class="rf-mono">{{ r.compositionId }}</span>
                  <span class="k-badge">{{ r.mode }}</span>
                  <span v-if="r.codec" class="k-badge">{{ r.codec }}</span>
                </div>
                <div class="rf-meta-line">
                  <span>{{ r.width }}×{{ r.height }} · {{ r.fps }} fps · {{ r.durationFrames }}f</span>
                  <span v-if="r.fileSizeBytes">{{ formatBytes(r.fileSizeBytes) }}</span>
                  <ResourceTimestamp :value="r.createdAt" label="Rendered" />
                </div>
              </div>
              <div v-if="r.keyframes?.length" class="rf-keyframes">
                <div v-for="kf in r.keyframes" :key="kf.id" class="rf-keyframe-card">
                  <div class="rf-keyframe-thumb">
                    <AuthImage :api="api" :thumbnail-id="kf.id" :alt="`Frame ${kf.frame}`" />
                  </div>
                  <div class="rf-keyframe-meta">
                    <span class="rf-mono">Frame {{ kf.frame }}</span>
                    <span>{{ kf.mediaType.replace('image/', '').toUpperCase() }}</span>
                  </div>
                </div>
              </div>
            </article>
          </div>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="videoProject.status?.conditions ?? []"
          :generation="videoProject.metadata.generation"
          :observed-generation="videoProject.status?.observedGeneration"
          empty-text="Railframe has not reconciled this VideoProject yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
