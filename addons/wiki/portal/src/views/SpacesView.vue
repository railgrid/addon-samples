<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { useToast } from '@portal/portalkit/toast'
import { AlertCircle, ArrowLeft, FolderOpen, FolderPlus, Pencil, RefreshCw, Trash2 } from 'lucide-vue-next'
import { onMounted, ref, watch } from 'vue'
import {
  NAME_PATTERN,
  newSpace,
  parseTags,
  pluralize,
  slugify,
  visibilityTone,
  type DocPage,
  type Space,
  type Visibility,
} from '../addon'
import { errorMessage, type WikiAPI } from '../api'
import type { WikiContext } from '../context'
import { publishWikiViewState } from '../lib/railgridIntegrations'

const props = defineProps<{
  api: WikiAPI
  ctx: WikiContext
  selectedName?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { toast } = useToast({ source: 'wiki' })
const loading = ref(true)
const error = ref('')
const spaces = ref<Space[]>([])
const pages = ref<DocPage[]>([])

const modalOpen = ref(false)
const saving = ref(false)
const modalError = ref('')
const editingSpace = ref<Space | null>(null)

const formDisplayName = ref('')
const formName = ref('')
const formNameTouched = ref(false)
const formDescription = ref('')
const formOwner = ref('')
const formVisibility = ref<Visibility>('workspace')
const formTags = ref('')

const visibilityOptions = [
  { value: 'workspace', label: 'Workspace (all members)' },
  { value: 'public', label: 'Public (read-only shared)' },
  { value: 'restricted', label: 'Restricted (owners only)' },
]

async function refresh(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const [spaceList, pageList] = await Promise.all([props.api.listSpaces(), props.api.listPages()])
    spaces.value = spaceList.sort((a, b) =>
      (a.spec?.displayName || a.metadata.name).localeCompare(b.spec?.displayName || b.metadata.name),
    )
    pages.value = pageList
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  publishWikiViewState(props.ctx, 'spaces')
  void refresh()
})

watch(formDisplayName, val => {
  if (!editingSpace.value && !formNameTouched.value) {
    formName.value = slugify(val)
  }
})

function spaceStats(space: Space): { pages: number; published: number; views: number } {
  const mine = pages.value.filter(p => p.spec?.spaceRef === space.metadata.name)
  return {
    pages: space.status?.pageCount ?? mine.length,
    published: space.status?.publishedCount ?? mine.filter(p => p.spec?.state === 'published').length,
    views: space.status?.totalViews ?? mine.reduce((acc, p) => acc + (p.status?.viewCount ?? 0), 0),
  }
}

function openCreate(): void {
  editingSpace.value = null
  modalError.value = ''
  formDisplayName.value = ''
  formName.value = ''
  formNameTouched.value = false
  formDescription.value = ''
  formOwner.value = ''
  formVisibility.value = 'workspace'
  formTags.value = ''
  modalOpen.value = true
}

function openEdit(space: Space): void {
  editingSpace.value = space
  modalError.value = ''
  formDisplayName.value = space.spec?.displayName ?? ''
  formName.value = space.metadata.name
  formNameTouched.value = true
  formDescription.value = space.spec?.description ?? ''
  formOwner.value = space.spec?.owner ?? ''
  formVisibility.value = space.spec?.visibility ?? 'workspace'
  formTags.value = (space.spec?.tags ?? []).join(', ')
  modalOpen.value = true
}

async function submitSpace(): Promise<void> {
  const displayName = formDisplayName.value.trim()
  const name = formName.value.trim()
  if (!displayName) {
    modalError.value = 'Display name is required.'
    return
  }
  if (!editingSpace.value && (!name || !NAME_PATTERN.test(name))) {
    modalError.value = 'Slug must use lowercase letters, digits, and single hyphens.'
    return
  }
  saving.value = true
  modalError.value = ''
  try {
    if (editingSpace.value) {
      await props.api.updateSpace({
        ...editingSpace.value,
        spec: {
          displayName,
          description: formDescription.value.trim(),
          owner: formOwner.value.trim(),
          visibility: formVisibility.value,
          tags: parseTags(formTags.value),
        },
      })
      toast('ok', `Updated space ${displayName}`)
    } else {
      await props.api.createSpace(
        newSpace({
          name,
          displayName,
          description: formDescription.value.trim(),
          owner: formOwner.value.trim(),
          visibility: formVisibility.value,
          tags: parseTags(formTags.value),
        }),
      )
      toast('ok', `Created space ${displayName}`)
    }
    modalOpen.value = false
    await refresh()
  } catch (err) {
    modalError.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}

async function removeSpace(space: Space): Promise<void> {
  const st = spaceStats(space)
  const ok = await confirmDialog({
    title: `Delete space "${space.spec?.displayName || space.metadata.name}"?`,
    message: st.pages
      ? `This space currently references ${pluralize(st.pages, 'page')}. Deleting the space does not delete those DocPages, but they will become unassigned.`
      : 'Remove this documentation space from the workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteSpace(space.metadata.name, space.metadata.uid)
    toast('ok', 'Space deleted')
    await refresh()
  } catch (err) {
    error.value = errorMessage(err)
  }
}
</script>

<template>
  <section class="wk-header">
    <div class="wk-header-left">
      <h1 class="wk-title">Spaces</h1>
      <p class="wk-subtitle">Organize documentation pages into team spaces with visibility controls.</p>
    </div>
    <div class="wk-actions">
      <a class="k-btn k-btn--ghost" :href="href('pages')" @click="go('pages', $event)">
        <ArrowLeft :size="14" aria-hidden="true" />
        Back to Pages
      </a>
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="refresh">
        <RefreshCw :size="14" aria-hidden="true" />
        Refresh
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openCreate">
        <FolderPlus :size="14" aria-hidden="true" />
        New Space
      </button>
    </div>
  </section>

  <div v-if="error" class="wk-notice wk-notice--danger" role="alert">
    <AlertCircle :size="14" aria-hidden="true" />
    <span>{{ error }}</span>
  </div>

  <section class="k-card">
    <div class="wk-card-header">
      <h2 class="wk-card-title">
        <FolderOpen :size="14" aria-hidden="true" />
        Spaces Library
      </h2>
      <span class="wk-muted">{{ pluralize(spaces.length, 'space') }}</span>
    </div>
    <div v-if="!loading && !spaces.length" class="wk-empty">
      <FolderOpen :size="26" aria-hidden="true" />
      <h3 class="wk-empty-title">No spaces yet</h3>
      <p class="wk-subtitle">Create a space to start organizing documentation pages.</p>
      <button class="k-btn k-btn--primary" type="button" @click="openCreate">
        <FolderPlus :size="14" aria-hidden="true" />
        Create Space
      </button>
    </div>
    <div v-else class="wk-table-wrap">
      <table class="k-table">
        <thead>
          <tr>
            <th>Space</th>
            <th>Owner</th>
            <th>Visibility</th>
            <th class="wk-num">Pages</th>
            <th class="wk-num">Published</th>
            <th class="wk-num">Views</th>
            <th class="wk-num">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr
            v-for="space in spaces"
            :key="space.metadata.name"
            :style="selectedName === space.metadata.name ? 'background: var(--color-accent-subtle, rgba(107, 72, 232, 0.1));' : undefined"
          >
            <td>
              <div class="wk-cell-title">
                <span class="wk-cell-title-row">
                  <strong style="font-size: 13px;">{{ space.spec?.displayName || space.metadata.name }}</strong>
                  <span class="wk-muted">({{ space.metadata.name }})</span>
                </span>
                <span v-if="space.spec?.description" class="wk-muted">{{ space.spec.description }}</span>
              </div>
            </td>
            <td class="wk-muted">{{ space.spec?.owner || '—' }}</td>
            <td>
              <StatusBadge :status="space.spec?.visibility || 'workspace'" :tone="visibilityTone(space.spec?.visibility)" />
            </td>
            <td class="wk-num">{{ spaceStats(space).pages }}</td>
            <td class="wk-num">{{ spaceStats(space).published }}</td>
            <td class="wk-num">{{ spaceStats(space).views }}</td>
            <td class="wk-num">
              <div class="wk-row-actions">
                <button class="k-btn k-btn--ghost" type="button" @click="openEdit(space)">
                  <Pencil :size="13" aria-hidden="true" />
                  Edit
                </button>
                <button class="k-btn k-btn--danger" type="button" @click="removeSpace(space)">
                  <Trash2 :size="13" aria-hidden="true" />
                  Delete
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <ModalDialog
    :open="modalOpen"
    :title="editingSpace ? 'Edit Space' : 'New Space'"
    :description="editingSpace ? 'Update space metadata and visibility.' : 'Create a space to group related DocPages.'"
    size="md"
    panel-class="wk-modal-panel"
    :busy="saving"
    @update:open="modalOpen = $event"
    @close="modalOpen = false"
  >
    <form class="wk-modal-form" @submit.prevent="submitSpace">
      <div v-if="modalError" class="wk-notice wk-notice--danger" role="alert">
        <AlertCircle :size="14" aria-hidden="true" />
        <span>{{ modalError }}</span>
      </div>
      <div class="wk-field-row">
        <label class="wk-field">
          <span class="wk-field-label">Display Name</span>
          <input v-model="formDisplayName" class="k-input wk-input-raised" placeholder="Engineering" required />
        </label>
        <label class="wk-field">
          <span class="wk-field-label">Slug (object name)</span>
          <input
            v-model="formName"
            class="k-input wk-input-raised"
            placeholder="engineering"
            :disabled="Boolean(editingSpace)"
            required
            @input="formNameTouched = true"
          />
        </label>
      </div>
      <label class="wk-field">
        <span class="wk-field-label">Description</span>
        <input v-model="formDescription" class="k-input wk-input-raised" placeholder="Architecture decisions and developer guides." />
      </label>
      <div class="wk-field-row">
        <label class="wk-field">
          <span class="wk-field-label">Owner</span>
          <input v-model="formOwner" class="k-input wk-input-raised" placeholder="Platform Team" />
        </label>
        <div class="wk-field">
          <span class="wk-field-label">Visibility</span>
          <FormSelect v-model="formVisibility" :options="visibilityOptions" />
        </div>
      </div>
      <label class="wk-field">
        <span class="wk-field-label">Tags (comma-separated)</span>
        <input v-model="formTags" class="k-input wk-input-raised" placeholder="architecture, backend, platform" />
      </label>
      <div class="wk-modal-footer">
        <button class="k-btn k-btn--ghost" type="button" :disabled="saving" @click="modalOpen = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="saving">
          {{ saving ? 'Saving…' : editingSpace ? 'Save Changes' : 'Create Space' }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
