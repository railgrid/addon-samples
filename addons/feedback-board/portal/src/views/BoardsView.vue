<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Plus, Trash2 } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  GROUP,
  STATUS_OPTIONS,
  VERSION,
  formatARR,
  slugify,
  type FeedbackBoard,
  type RequestStatus,
} from '../addon'
import { errorMessage, type FeedbackAPI } from '../api'
import type { FeedbackContext } from '../context'

const props = defineProps<{
  api: FeedbackAPI
  ctx: FeedbackContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const boards = ref<FeedbackBoard[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const createOpen = ref(false)
const creating = ref(false)
const displayName = ref('')
const description = ref('')
const category = ref('')
const defaultStatus = ref<RequestStatus>('under-review')
const formError = ref('')

const columns = [
  { key: 'displayName', label: 'Board', primary: true },
  { key: 'category', label: 'Category' },
  { key: 'requests', label: 'Requests' },
  { key: 'votes', label: 'Votes' },
  { key: 'impact', label: 'ARR Impact' },
  { key: 'actions', label: '' },
]

const rows = computed(() =>
  boards.value.map(b => ({
    key: b.metadata.name,
    name: b.metadata.name,
    uid: b.metadata.uid,
    displayName: b.spec?.displayName || b.metadata.name,
    description: b.spec?.description || '',
    category: b.spec?.category || 'general',
    requests: b.status?.requestCount ?? 0,
    votes: b.status?.totalVotes ?? 0,
    impact: formatARR(b.status?.totalImpactCents ?? 0),
  })),
)

async function load() {
  loading.value = true
  try {
    boards.value = await props.api.listBoards()
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchBoards()] }), load)

function openCreate() {
  formError.value = ''
  displayName.value = ''
  description.value = ''
  category.value = ''
  defaultStatus.value = 'under-review'
  createOpen.value = true
}

async function submitCreate() {
  formError.value = ''
  const title = displayName.value.trim()
  if (!title) {
    formError.value = 'Display name is required.'
    return
  }
  const slug = slugify(title)
  if (!slug) {
    formError.value = 'Display name must contain at least one letter or digit.'
    return
  }
  creating.value = true
  try {
    await props.api.createBoard({
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'FeedbackBoard',
      metadata: { name: slug },
      spec: {
        displayName: title,
        slug,
        description: description.value.trim() || undefined,
        category: category.value.trim() || undefined,
        defaultStatus: defaultStatus.value,
      },
    })
    createOpen.value = false
    toast('ok', `Created board "${title}".`)
    await load()
  } catch (e) {
    formError.value = errorMessage(e)
  } finally {
    creating.value = false
  }
}

async function destroyBoard(name: string, label: string, uid?: string) {
  const ok = await confirmDialog({
    title: 'Delete feedback board?',
    message: `Delete board "${label}" (${name})? Existing requests remain until deleted individually.`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteBoard(name, uid)
    toast('info', `Deleted board "${label}".`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Feedback Boards"
    subtitle="Organize customer feedback into product areas with aggregated vote and ARR metrics."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button class="k-btn k-btn--primary" type="button" @click="openCreate">
        <Plus :size="14" aria-hidden="true" /> New Board
      </button>
    </template>

    <ResourceTable
      :columns="columns"
      :rows="rows"
      variant="simple"
      aria-label="Feedback boards"
      row-key="key"
      :loaded="loaded"
      :loading="loading"
      empty-text="No feedback boards yet. Create one or seed the demo workspace from Leaderboard."
    >
      <template #displayName="{ row }">
        <div style="display: flex; flex-direction: column; gap: 2px;">
          <strong style="font-size: 13px; color: var(--color-text-primary, #14152a);">{{ row.displayName }}</strong>
          <span v-if="row.description" style="font-size: 12px; color: var(--color-text-muted, #60637b);">{{ row.description }}</span>
        </div>
      </template>
      <template #category="{ value }">
        <span class="fb-chip">{{ value }}</span>
      </template>
      <template #requests="{ value }">
        <span class="fb-tabular">{{ value }}</span>
      </template>
      <template #votes="{ value }">
        <span class="fb-tabular">{{ value }}</span>
      </template>
      <template #impact="{ value }">
        <span class="fb-arr-value fb-tabular">{{ value }}</span>
      </template>
      <template #actions="{ row }">
        <button
          class="k-btn k-btn--danger"
          type="button"
          :aria-label="`Delete ${row.displayName}`"
          @click.stop="destroyBoard(String(row.name), String(row.displayName), row.uid ? String(row.uid) : undefined)"
        >
          <Trash2 :size="13" aria-hidden="true" /> Delete
        </button>
      </template>
    </ResourceTable>

    <ModalDialog
      v-model:open="createOpen"
      title="New Feedback Board"
      description="Create a product area to organize FeatureRequests."
      size="md"
      :busy="creating"
    >
      <form class="fb-modal-scope fb-stack" @submit.prevent="submitCreate">
        <div class="fb-field">
          <label class="fb-field-label" for="b-name">Display Name</label>
          <input id="b-name" v-model="displayName" class="k-input" placeholder="e.g., Enterprise Security" required />
        </div>
        <div class="fb-field">
          <label class="fb-field-label" for="b-desc">Description</label>
          <textarea id="b-desc" v-model="description" class="k-input" rows="3" placeholder="What feedback belongs on this board?" />
        </div>
        <div class="fb-form-grid">
          <div class="fb-field">
            <label class="fb-field-label" for="b-cat">Category</label>
            <input id="b-cat" v-model="category" class="k-input" placeholder="platform, api, ux…" />
          </div>
          <div class="fb-field">
            <label class="fb-field-label">Default Status</label>
            <FormSelect v-model="defaultStatus" :options="STATUS_OPTIONS" />
          </div>
        </div>
        <p v-if="formError" class="fb-field-error" style="margin: 0;">{{ formError }}</p>
        <div class="fb-row" style="justify-content: flex-end;">
          <button class="k-btn k-btn--ghost" type="button" :disabled="creating" @click="createOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="creating">{{ creating ? 'Creating…' : 'Create Board' }}</button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
