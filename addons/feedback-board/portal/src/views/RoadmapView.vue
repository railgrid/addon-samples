<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import Tabs, { type PortalTabItem } from '@portal/portalkit/Tabs.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { ArrowLeft, ArrowRight, ArrowUp, Plus, Trash2, TrendingUp } from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref } from 'vue'
import {
  CHANGELOG_CATEGORY_OPTIONS,
  GROUP,
  VERSION,
  formatARR,
  slugify,
  statusBadgeLabel,
  type ChangelogCategory,
  type RequestStatus,
  type RequestSummary,
  type RoadmapData,
} from '../addon'
import { errorMessage, type FeedbackAPI } from '../api'
import type { FeedbackContext } from '../context'
import { publishFeedbackViewState } from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: FeedbackAPI
  ctx: FeedbackContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const tab = ref<'kanban' | 'changelog'>('kanban')
const data = ref<RoadmapData>({ columns: { planned: [], inProgress: [], shipped: [] }, changelog: [] })
const loaded = ref(false)
const loading = ref(false)
const moving = ref<Record<string, boolean>>({})
const error = ref<string | null>(null)

const createOpen = ref(false)
const creating = ref(false)
const clTitle = ref('')
const clSummary = ref('')
const clCategory = ref<ChangelogCategory>('feature')
const clLinked = ref('')
const clError = ref('')

const tabs = computed<PortalTabItem[]>(() => [
  {
    id: 'kanban',
    label: 'Roadmap',
    count: data.value.columns.planned.length + data.value.columns.inProgress.length + data.value.columns.shipped.length,
  },
  { id: 'changelog', label: 'Changelog', count: data.value.changelog.length },
])

interface KanbanColumn {
  id: RequestStatus
  title: string
  items: RequestSummary[]
  chipClass: string
  totalARR: number
  prevStatus?: RequestStatus
  nextStatus?: RequestStatus
}

const columns = computed<KanbanColumn[]>(() => [
  {
    id: 'planned',
    title: 'Planned',
    items: data.value.columns.planned,
    chipClass: 'fb-chip fb-chip--warning',
    totalARR: data.value.columns.planned.reduce((acc, i) => acc + (i.impactARRCents || 0), 0),
    nextStatus: 'in-progress',
  },
  {
    id: 'in-progress',
    title: 'In Progress',
    items: data.value.columns.inProgress,
    chipClass: 'fb-chip fb-chip--accent',
    totalARR: data.value.columns.inProgress.reduce((acc, i) => acc + (i.impactARRCents || 0), 0),
    prevStatus: 'planned',
    nextStatus: 'shipped',
  },
  {
    id: 'shipped',
    title: 'Shipped',
    items: data.value.columns.shipped,
    chipClass: 'fb-chip fb-chip--success',
    totalARR: data.value.columns.shipped.reduce((acc, i) => acc + (i.impactARRCents || 0), 0),
    prevStatus: 'in-progress',
  },
])

async function load() {
  loading.value = true
  try {
    data.value = await props.api.roadmap()
    error.value = null
    publishFeedbackViewState(props.ctx, 'roadmap', { tab: tab.value })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchRequests(), props.api.watchChangelog()] }), load)
onBeforeUnmount(() => props.ctx.publishViewState?.(null))

function detailPath(name: string): string {
  return routePath({ page: 'detail', name })
}

async function moveItem(item: RequestSummary, target: RequestStatus) {
  moving.value = { ...moving.value, [item.name]: true }
  try {
    await props.api.transition(item.name, { status: target })
    toast('ok', `Moved "${item.title}" to ${statusBadgeLabel(target)}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    moving.value = { ...moving.value, [item.name]: false }
  }
}

function openCreateChangelog() {
  clError.value = ''
  clTitle.value = ''
  clSummary.value = ''
  clCategory.value = 'feature'
  clLinked.value = ''
  createOpen.value = true
}

async function submitChangelog() {
  clError.value = ''
  const title = clTitle.value.trim()
  if (!title) {
    clError.value = 'Title is required.'
    return
  }
  const name = slugify(title)
  if (!name) {
    clError.value = 'Title must contain at least one letter or digit.'
    return
  }
  creating.value = true
  try {
    const linkedRequests = clLinked.value.split(',').map(s => s.trim()).filter(Boolean)
    await props.api.createChangelog({
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'ChangelogEntry',
      metadata: { name },
      spec: {
        title,
        summary: clSummary.value.trim() || undefined,
        category: clCategory.value,
        publishedAt: new Date().toISOString().replace(/\.\d{3}Z$/, 'Z'),
        linkedRequests: linkedRequests.length ? linkedRequests : undefined,
      },
    })
    createOpen.value = false
    toast('ok', `Published changelog entry "${title}".`)
    tab.value = 'changelog'
    await load()
  } catch (e) {
    clError.value = errorMessage(e)
  } finally {
    creating.value = false
  }
}

async function removeChangelog(name: string, title: string) {
  const ok = await confirmDialog({
    title: 'Delete changelog entry?',
    message: `Delete "${title}" (${name}) from this workspace?`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteChangelog(name)
    toast('info', `Deleted changelog entry "${title}".`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  }
}

function categoryChipClass(category: string): string {
  if (category === 'feature') return 'fb-chip fb-chip--accent'
  if (category === 'improvement') return 'fb-chip fb-chip--success'
  return 'fb-chip fb-chip--warning'
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Roadmap & Changelog"
    subtitle="Track delivery stages from Planned to Shipped with ARR totals and release announcements."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button class="k-btn k-btn--primary" type="button" @click="openCreateChangelog">
        <Plus :size="14" aria-hidden="true" /> New Changelog Entry
      </button>
    </template>

    <div class="fb-stack">
      <Tabs :tabs="tabs" :active="tab" aria-label="Roadmap views" @select="id => { tab = id as 'kanban' | 'changelog'; publishFeedbackViewState(ctx, 'roadmap', { tab }) }" />

      <div v-if="tab === 'kanban'" class="fb-kanban">
        <section v-for="col in columns" :key="col.id" class="fb-kanban-col">
          <div class="fb-kanban-head">
            <div class="fb-row" style="gap: 6px; min-width: 0;">
              <h2 class="fb-kanban-title">{{ col.title }}</h2>
              <span :class="col.chipClass" class="fb-tabular">{{ col.items.length }}</span>
            </div>
            <span class="fb-kanban-arr fb-tabular">{{ formatARR(col.totalARR) }}</span>
          </div>

          <p v-if="col.items.length === 0" class="fb-kanban-empty">No requests in {{ col.title.toLowerCase() }}.</p>

          <article v-for="item in col.items" :key="item.name" class="fb-kanban-card">
            <a
              class="fb-kanban-card-title"
              :href="href(detailPath(item.name))"
              @click="go(detailPath(item.name), $event)"
            >
              {{ item.title }}
            </a>
            <div class="fb-meta fb-tabular">
              <span class="fb-row" style="gap: 3px;">
                <ArrowUp :size="11" aria-hidden="true" /> {{ item.voteCount }}
              </span>
              <span class="fb-arr-value">{{ formatARR(item.impactARRCents) }}</span>
              <span class="fb-score-mini" title="Priority score">
                <TrendingUp :size="10" aria-hidden="true" /> {{ item.priorityScore }}
              </span>
            </div>
            <div class="fb-kanban-card-foot">
              <div class="fb-row" style="gap: 4px; min-width: 0;">
                <span v-if="item.targetQuarter" class="fb-chip fb-tabular">{{ item.targetQuarter }}</span>
                <span v-else class="fb-chip">{{ item.boardRef }}</span>
              </div>
              <div class="fb-row" style="gap: 4px;">
                <button
                  v-if="col.prevStatus"
                  type="button"
                  class="fb-move-btn"
                  :disabled="!!moving[item.name]"
                  :aria-label="`Move ${item.title} back to ${statusBadgeLabel(col.prevStatus)}`"
                  :title="`Move to ${statusBadgeLabel(col.prevStatus)}`"
                  @click="moveItem(item, col.prevStatus)"
                >
                  <ArrowLeft :size="11" aria-hidden="true" />
                </button>
                <button
                  v-if="col.nextStatus"
                  type="button"
                  class="fb-move-btn"
                  :disabled="!!moving[item.name]"
                  :aria-label="`Move ${item.title} forward to ${statusBadgeLabel(col.nextStatus)}`"
                  :title="`Move to ${statusBadgeLabel(col.nextStatus)}`"
                  @click="moveItem(item, col.nextStatus)"
                >
                  <ArrowRight :size="11" aria-hidden="true" />
                </button>
              </div>
            </div>
          </article>
        </section>
      </div>

      <div v-else class="fb-changelog-list">
        <div v-if="data.changelog.length === 0" class="fb-empty">
          <p style="margin: 0 0 12px;">No changelog entries published yet.</p>
          <button class="k-btn k-btn--primary" type="button" @click="openCreateChangelog">
            <Plus :size="14" aria-hidden="true" /> Publish First Entry
          </button>
        </div>
        <article v-for="entry in data.changelog" :key="entry.name" class="fb-changelog-item">
          <div class="fb-row" style="justify-content: space-between;">
            <div class="fb-row">
              <span :class="categoryChipClass(entry.category)">{{ entry.category }}</span>
              <strong style="font-size: 15px; color: var(--color-text-primary, #14152a);">{{ entry.title }}</strong>
            </div>
            <div class="fb-row">
              <ResourceTimestamp v-if="entry.publishedAt" :value="entry.publishedAt" label="Published" />
              <button class="k-btn k-btn--danger" type="button" :aria-label="`Delete ${entry.title}`" @click="removeChangelog(entry.name, entry.title)">
                <Trash2 :size="13" aria-hidden="true" />
              </button>
            </div>
          </div>
          <p v-if="entry.summary" style="margin: 0; font-size: 13px; color: var(--color-text-secondary, #454866);">{{ entry.summary }}</p>
          <div v-if="entry.linkedRequests?.length" class="fb-row">
            <a
              v-for="reqName in entry.linkedRequests"
              :key="reqName"
              class="fb-chip fb-chip--accent"
              :href="href(detailPath(reqName))"
              @click="go(detailPath(reqName), $event)"
              style="text-decoration: none;"
            >
              {{ reqName }}
            </a>
          </div>
        </article>
      </div>
    </div>

    <ModalDialog
      v-model:open="createOpen"
      title="New Changelog Entry"
      description="Announce a shipped feature, improvement, or bug fix."
      size="md"
      :busy="creating"
    >
      <form class="fb-modal-scope fb-stack" @submit.prevent="submitChangelog">
        <div class="fb-field">
          <label class="fb-field-label" for="cl-title">Headline</label>
          <input id="cl-title" v-model="clTitle" class="k-input" placeholder="e.g., Audit Log Streaming to SIEM" required />
        </div>
        <div class="fb-field">
          <label class="fb-field-label">Category</label>
          <FormSelect v-model="clCategory" :options="CHANGELOG_CATEGORY_OPTIONS" />
        </div>
        <div class="fb-field">
          <label class="fb-field-label" for="cl-summary">Summary</label>
          <textarea id="cl-summary" v-model="clSummary" class="k-input" rows="4" placeholder="Describe what shipped and how customers use it…" />
        </div>
        <div class="fb-field">
          <label class="fb-field-label" for="cl-linked">Linked Request Names (comma-separated)</label>
          <input id="cl-linked" v-model="clLinked" class="k-input" placeholder="saml-scim-provisioning, audit-log-streaming" />
        </div>
        <p v-if="clError" class="fb-field-error" style="margin: 0;">{{ clError }}</p>
        <div class="fb-row" style="justify-content: flex-end;">
          <button class="k-btn k-btn--ghost" type="button" :disabled="creating" @click="createOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="creating">{{ creating ? 'Publishing…' : 'Publish Entry' }}</button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
