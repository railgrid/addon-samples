<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { GitPullRequest, Search } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  newReleaseNote,
  type IntegrationResource,
  type IntegrationsResponse,
  type ProductArea,
  type ReleaseNote,
} from '../addon'
import { draftReleaseFromPRs, inferCategoryFromPRTitle } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  integrations: IntegrationsResponse | null
  areas: ProductArea[]
  mode?: 'create' | 'append'
  saving?: boolean
  error?: string
}>()

const emit = defineEmits<{
  close: []
  create: [payload: ReleaseNote]
  append: [markdown: string, prNames: string[]]
}>()

const search = ref('')
const stateFilter = ref('all')
const version = ref('')
const productAreaRef = ref('')
const selectedNames = ref<string[]>([])
const showPreview = ref(false)

const codeIntegration = computed(() => props.integrations?.integrations?.code)
const allPRs = computed<IntegrationResource[]>(() => codeIntegration.value?.secondary ?? [])

const stateOptions = [
  { value: 'all', label: 'All PR states' },
  { value: 'merged', label: 'Merged' },
  { value: 'open', label: 'Open' },
  { value: 'closed', label: 'Closed' },
]

const areaOptions = computed(() => [
  { value: '', label: 'None (general)' },
  ...props.areas.map(a => ({ value: a.metadata.name, label: a.spec?.displayName || a.metadata.name })),
])

const filteredPRs = computed(() => {
  const q = search.value.trim().toLowerCase()
  return allPRs.value.filter(pr => {
    if (stateFilter.value !== 'all' && (pr.status || 'open').toLowerCase() !== stateFilter.value) return false
    if (!q) return true
    const hay = `${pr.name} ${pr.displayName || ''} ${pr.subtitle || ''} ${pr.meta?.repositoryRef || ''} ${pr.meta?.author || ''}`.toLowerCase()
    return hay.includes(q)
  })
})

const selectedPRs = computed(() => allPRs.value.filter(pr => selectedNames.value.includes(pr.name)))

const draftPreview = computed(() =>
  selectedPRs.value.length
    ? draftReleaseFromPRs(selectedPRs.value, { version: version.value })
    : null,
)

watch(() => props.open, open => {
  if (!open) return
  search.value = ''
  stateFilter.value = 'all'
  showPreview.value = false
  productAreaRef.value = props.areas[0]?.metadata.name ?? ''
  selectedNames.value = allPRs.value.filter(pr => (pr.status || '').toLowerCase() === 'merged').slice(0, 5).map(pr => pr.name)
})

function togglePR(name: string): void {
  if (selectedNames.value.includes(name)) {
    selectedNames.value = selectedNames.value.filter(n => n !== name)
  } else {
    selectedNames.value = [...selectedNames.value, name]
  }
}

function selectAllVisible(): void {
  const visible = filteredPRs.value.map(p => p.name)
  selectedNames.value = [...new Set([...selectedNames.value, ...visible])]
}

function clearSelection(): void {
  selectedNames.value = []
}

function prCategoryTone(title: string): string {
  const cat = inferCategoryFromPRTitle(title)
  if (cat === 'breaking') return 'cl-badge--danger'
  if (cat === 'security') return 'cl-badge--warning'
  if (cat === 'fix') return 'cl-badge--success'
  if (cat === 'new') return 'cl-badge--accent'
  return 'cl-badge--sky'
}

function submit(): void {
  if (!draftPreview.value) return
  if (props.mode === 'append') {
    emit('append', draftPreview.value.bodyMarkdown, selectedNames.value)
    return
  }
  const d = draftPreview.value
  const payload = newReleaseNote(d.name, {
    title: d.title,
    summary: d.summary,
    bodyMarkdown: d.bodyMarkdown,
    category: d.category,
    version: version.value.trim(),
    productAreaRef: productAreaRef.value,
    state: 'draft',
    audience: 'public',
    tags: d.tags,
  })
  emit('create', payload)
}
</script>

<template>
  <ModalDialog
    :open="open"
    :title="mode === 'append' ? 'Append from Code Pull Requests' : 'Draft Release Note from Code PRs'"
    description="Select pull requests from code.railgrid.ai to generate categorized changelog notes automatically."
    size="lg"
    panel-class="cl-modal-panel"
    :busy="saving"
    @close="emit('close')"
  >
    <div class="cl-modal-body">
      <InlineNotification v-if="error" tone="error" :message="error" />

      <template v-if="!codeIntegration?.available">
        <InlineNotification
          tone="warning"
          :message="codeIntegration?.reason ? `Code add-on unavailable (${codeIntegration.reason}).` : 'The Railgrid Code add-on is not bound in this workspace.'"
        />
        <p class="cl-modal-hint">
          Bind <code>code.railgrid.ai</code> in this workspace to list live repositories and pull requests for one-click release note drafting.
        </p>
      </template>

      <template v-else>
        <div class="cl-pr-toolbar">
          <div class="cl-search">
            <Search class="cl-search__icon" :size="14" aria-hidden="true" />
            <input v-model="search" class="k-input" type="search" placeholder="Filter PR title, branch, repo…" />
          </div>
          <div style="min-width: 140px;">
            <FormSelect v-model="stateFilter" :options="stateOptions" />
          </div>
          <button type="button" class="k-btn k-btn--ghost" @click="showPreview = !showPreview">
            {{ showPreview ? 'Pick PRs' : `Preview (${selectedPRs.length})` }}
          </button>
        </div>

        <div v-if="mode !== 'append'" class="cl-pr-meta-grid">
          <div class="cl-field">
            <label class="cl-field-label" for="cl-pr-version">Target version</label>
            <input id="cl-pr-version" v-model="version" class="k-input" type="text" placeholder="v2.7.0" />
          </div>
          <div class="cl-field">
            <label class="cl-field-label">Product area</label>
            <FormSelect v-model="productAreaRef" :options="areaOptions" />
          </div>
        </div>

        <div v-if="showPreview && draftPreview" class="cl-stack-sm">
          <div class="cl-meta-row">
            <strong>{{ draftPreview.title }}</strong>
            <span class="cl-badge cl-badge--accent">{{ draftPreview.category }}</span>
            <span v-for="tag in draftPreview.tags" :key="tag" class="cl-badge">{{ tag }}</span>
          </div>
          <pre class="cl-code-box">{{ draftPreview.bodyMarkdown }}</pre>
        </div>

        <div v-else class="cl-pr-list-wrap">
          <div class="cl-pr-list-head">
            <span class="cl-kpi-hint">{{ selectedPRs.length }} selected · {{ filteredPRs.length }} shown</span>
            <div class="cl-row-sm">
              <button type="button" class="k-btn k-btn--text" @click="selectAllVisible">Select visible</button>
              <button type="button" class="k-btn k-btn--text" @click="clearSelection">Clear</button>
            </div>
          </div>
          <div v-if="!filteredPRs.length" class="cl-pr-empty">
            No pull requests match the current filter.
          </div>
          <label
            v-for="pr in filteredPRs"
            :key="pr.name"
            class="cl-pr-row"
            :class="{ 'cl-pr-row--selected': selectedNames.includes(pr.name) }"
          >
            <input
              type="checkbox"
              :checked="selectedNames.includes(pr.name)"
              @change="togglePR(pr.name)"
            />
            <GitPullRequest :size="14" class="cl-icon-accent" aria-hidden="true" />
            <span class="cl-pr-main">
              <span class="cl-pr-title">{{ pr.displayName || pr.name }}</span>
              <span class="cl-pr-sub">
                <span v-if="pr.meta?.repositoryRef">{{ pr.meta.repositoryRef }}</span>
                <span v-if="pr.meta?.number && pr.meta.number !== '0'">#{{ pr.meta.number }}</span>
                <span v-if="pr.subtitle">{{ pr.subtitle }}</span>
              </span>
            </span>
            <span class="cl-badge" :class="prCategoryTone(pr.displayName || pr.name)">
              {{ inferCategoryFromPRTitle(pr.displayName || pr.name) }}
            </span>
            <span class="cl-badge" :class="(pr.status || '').toLowerCase() === 'merged' ? 'cl-badge--success' : ''">
              {{ pr.status || 'open' }}
            </span>
          </label>
        </div>
      </template>

      <div class="cl-modal-footer-bar">
        <button type="button" class="k-btn k-btn--ghost" @click="emit('close')">Cancel</button>
        <button
          v-if="codeIntegration?.available"
          type="button"
          class="k-btn k-btn--primary"
          :disabled="!selectedPRs.length || saving"
          @click="submit"
        >
          {{ saving ? 'Saving…' : mode === 'append' ? `Append ${selectedPRs.length} PR${selectedPRs.length === 1 ? '' : 's'}` : `Create Draft (${selectedPRs.length} PR${selectedPRs.length === 1 ? '' : 's'})` }}
        </button>
      </div>
    </div>
  </ModalDialog>
</template>
