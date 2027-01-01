<script setup lang="ts">
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertCircle,
  FolderPlus,
  Link2,
  Pencil,
  Trash2,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  NAME_PATTERN,
  newLinkCollection,
  normalizeSlug,
  type AnalyticsResponse,
  type LinkCollection,
  type OverviewResponse,
} from '../addon'
import { errorMessage, type GoLinksAPI } from '../api'
import BreakdownBars from '../components/BreakdownBars.vue'
import ClickTrendChart from '../components/ClickTrendChart.vue'
import type { GoLinksContext } from '../context'
import { formatCount, formatRelativeTime, parseTags, pluralize } from '../format'
import { askToDeleteCollection, removeCollection } from './remove'

const props = defineProps<{
  api: GoLinksAPI
  ctx: GoLinksContext
  initialCollection?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const days = ref(14)
const overview = ref<OverviewResponse | null>(null)
const analytics = ref<AnalyticsResponse | null>(null)
const collections = ref<LinkCollection[]>([])
const loading = ref(true)
const error = ref('')

// Collection create/edit modal
const showModal = ref(false)
const editing = ref<LinkCollection | null>(null)
const saving = ref(false)
const colName = ref('')
const colDisplayName = ref('')
const colDescription = ref('')
const colOwner = ref('')
const colTags = ref('')
const colError = ref('')

async function load(): Promise<void> {
  error.value = ''
  try {
    const [ov, an, cols] = await Promise.all([
      props.api.overview(),
      props.api.analytics({ days: days.value }),
      props.api.listCollections(),
    ])
    overview.value = ov
    analytics.value = an
    collections.value = cols
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchCollections()] }), () => { void load() })

function switchDays(next: number): void {
  days.value = next
  void load()
}

const collectionSummaryByName = computed(() => {
  const map = new Map<string, { linkCount: number; activeCount: number; totalClicks: number }>()
  for (const s of overview.value?.collections ?? []) {
    map.set(s.name, { linkCount: s.linkCount, activeCount: s.activeCount, totalClicks: s.totalClicks })
  }
  return map
})

function openNewCollection(): void {
  editing.value = null
  colName.value = ''
  colDisplayName.value = ''
  colDescription.value = ''
  colOwner.value = ''
  colTags.value = ''
  colError.value = ''
  showModal.value = true
}

function openEditCollection(col: LinkCollection): void {
  editing.value = col
  colName.value = col.metadata.name
  colDisplayName.value = col.spec?.displayName || ''
  colDescription.value = col.spec?.description || ''
  colOwner.value = col.spec?.owner || ''
  colTags.value = (col.spec?.tags ?? []).join(', ')
  colError.value = ''
  showModal.value = true
}

async function saveCollection(): Promise<void> {
  colError.value = ''
  const name = editing.value ? editing.value.metadata.name : normalizeSlug(colName.value || colDisplayName.value)
  if (!name || !NAME_PATTERN.test(name)) {
    colError.value = 'Collection name must be lowercase letters, digits, and hyphens (e.g. engineering).'
    return
  }
  if (!colDisplayName.value.trim()) {
    colError.value = 'Display name is required.'
    return
  }
  saving.value = true
  try {
    if (editing.value) {
      await props.api.updateCollection({
        ...editing.value,
        spec: {
          ...editing.value.spec,
          displayName: colDisplayName.value.trim(),
          description: colDescription.value.trim() || undefined,
          owner: colOwner.value.trim() || undefined,
          tags: parseTags(colTags.value),
        },
      })
      toast('info', `Updated collection "${colDisplayName.value.trim()}".`)
    } else {
      await props.api.createCollection(
        newLinkCollection({
          name,
          displayName: colDisplayName.value.trim(),
          description: colDescription.value,
          owner: colOwner.value,
          tags: parseTags(colTags.value),
        }),
      )
      toast('info', `Created collection "${colDisplayName.value.trim()}".`)
    }
    showModal.value = false
    await load()
  } catch (err) {
    colError.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}

async function deleteCol(col: LinkCollection): Promise<void> {
  const label = col.spec?.displayName || col.metadata.name
  const ok = await askToDeleteCollection(label)
  if (!ok) return
  try {
    await removeCollection(props.api, col.metadata.name, label, col.metadata.uid)
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  }
}
</script>

<template>
  <section class="gl-header">
    <div>
      <h1 class="gl-title">Analytics & Collections</h1>
      <p class="gl-subtitle">
        Workspace click trends, top performing shortcuts, referrer attribution, and link collections.
      </p>
    </div>
    <div class="gl-header-actions">
      <div class="gl-range-toggle">
        <button
          class="k-btn"
          :class="days === 14 ? 'k-btn--primary' : 'k-btn--ghost'"
          type="button"
          @click="switchDays(14)"
        >
          14d
        </button>
        <button
          class="k-btn"
          :class="days === 30 ? 'k-btn--primary' : 'k-btn--ghost'"
          type="button"
          @click="switchDays(30)"
        >
          30d
        </button>
      </div>
      <a class="k-btn k-btn--ghost" :href="href('links')" @click="go('links', $event)">
        <Link2 :size="14" />
        All links
      </a>
      <button class="k-btn k-btn--primary" type="button" @click="openNewCollection">
        <FolderPlus :size="14" />
        New collection
      </button>
    </div>
  </section>

  <div v-if="error" class="gl-notice gl-notice--danger">
    <AlertCircle :size="14" />
    <span>{{ error }}</span>
  </div>

  <!-- 4 KPI Cards -->
  <section class="gl-kpi-grid">
    <div class="gl-kpi-card">
      <span class="k-eyebrow">Clicks ({{ days }}d)</span>
      <span class="gl-kpi-value">{{ formatCount(analytics?.totalClicks ?? 0) }}</span>
      <span class="gl-kpi-hint">Within selected range</span>
    </div>
    <div class="gl-kpi-card">
      <span class="k-eyebrow">Unique Actors</span>
      <span class="gl-kpi-value">{{ formatCount(analytics?.uniqueActors ?? 0) }}</span>
      <span class="gl-kpi-hint">Last {{ pluralize(days, 'day') }}</span>
    </div>
    <div class="gl-kpi-card">
      <span class="k-eyebrow">Active Links</span>
      <span class="gl-kpi-value">{{ formatCount(overview?.activeLinks ?? 0) }}</span>
      <span class="gl-kpi-hint">{{ pluralize(overview?.archivedLinks ?? 0, 'archived link') }}</span>
    </div>
    <div class="gl-kpi-card">
      <span class="k-eyebrow">Collections</span>
      <span class="gl-kpi-value">{{ formatCount(collections.length) }}</span>
      <span class="gl-kpi-hint">{{ pluralize(overview?.totalClicks ?? 0, 'lifetime click') }}</span>
    </div>
  </section>

  <div v-if="loading" class="gl-card">
    <p class="gl-muted" style="margin: 0">Loading analytics…</p>
  </div>

  <template v-else>
    <!-- Daily Click Trend Chart -->
    <section class="gl-card">
      <div class="gl-card-head">
        <h2 class="gl-card-title">{{ days }}-Day Daily Click Trend</h2>
        <span class="gl-muted" style="font-size: 12px">{{ pluralize(analytics?.totalClicks ?? 0, 'click') }}</span>
      </div>
      <ClickTrendChart :series="analytics?.dailySeries ?? []" :height="200" />
    </section>

    <!-- Top Links Leaderboard -->
    <section class="gl-table-wrap">
      <div style="padding: 14px 16px; border-bottom: 1px solid var(--color-border-subtle, #e7e6f1)">
        <h2 class="gl-card-title">Top Links Leaderboard ({{ days }}d)</h2>
      </div>
      <div v-if="!analytics?.topLinks?.length" class="gl-empty">
        <p class="gl-empty-text">No clicks recorded in this window yet.</p>
      </div>
      <table v-else class="k-table">
        <thead>
          <tr>
            <th>Shortcut</th>
            <th class="gl-num">Clicks</th>
            <th class="gl-num">Unique Actors</th>
            <th class="gl-num">Last Clicked</th>
            <th class="gl-num">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in analytics.topLinks" :key="item.linkUID">
            <td>
              <a
                class="gl-slug"
                :href="href(`links/${encodeURIComponent(item.linkName)}`)"
                @click="go(`links/${encodeURIComponent(item.linkName)}`, $event)"
              >
                go/{{ item.slug }}
              </a>
            </td>
            <td class="gl-num">{{ formatCount(item.clicks) }}</td>
            <td class="gl-num">{{ formatCount(item.uniqueActors) }}</td>
            <td class="gl-num gl-muted">{{ formatRelativeTime(item.lastClickedAt) }}</td>
            <td class="gl-num">
              <a
                class="k-btn k-btn--ghost"
                :href="href(`links/${encodeURIComponent(item.linkName)}`)"
                @click="go(`links/${encodeURIComponent(item.linkName)}`, $event)"
              >
                Inspect
              </a>
            </td>
          </tr>
        </tbody>
      </table>
    </section>

    <!-- Referrers & Sources -->
    <section class="gl-two-col">
      <div class="gl-card">
        <h2 class="gl-card-title">Top Referrers</h2>
        <BreakdownBars :items="analytics?.referrers ?? []" empty-text="No referrer data yet." />
      </div>
      <div class="gl-card">
        <h2 class="gl-card-title">Traffic Sources</h2>
        <BreakdownBars :items="analytics?.sources ?? []" empty-text="No source data yet." />
      </div>
    </section>

    <!-- Collections Library -->
    <section style="display: flex; flex-direction: column; gap: 12px">
      <div class="gl-card-head">
        <h2 class="gl-card-title">Collections Library</h2>
        <span class="gl-muted" style="font-size: 12px">{{ pluralize(collections.length, 'collection') }}</span>
      </div>
      <div v-if="!collections.length" class="gl-card gl-empty">
        <h3 class="gl-empty-title">No collections yet</h3>
        <p class="gl-empty-text">Group related go-links by team, workflow, or product area.</p>
        <button class="k-btn k-btn--primary" type="button" @click="openNewCollection">
          <FolderPlus :size="14" />
          New collection
        </button>
      </div>
      <div v-else class="gl-collections-grid">
        <article
          v-for="col in collections"
          :key="col.metadata.name"
          class="gl-collection-card"
          :class="{ 'gl-collection-card--selected': initialCollection === col.metadata.name }"
        >
          <div class="gl-card-head">
            <strong style="font-size: 14px">{{ col.spec?.displayName || col.metadata.name }}</strong>
            <div class="gl-row-actions">
              <button class="k-btn k-btn--text" type="button" title="Edit collection" @click="openEditCollection(col)">
                <Pencil :size="14" />
              </button>
              <button class="k-btn k-btn--text" type="button" title="Delete collection" @click="deleteCol(col)">
                <Trash2 :size="14" />
              </button>
            </div>
          </div>
          <p v-if="col.spec?.description" class="gl-subtitle" style="margin: 0; font-size: 12px">
            {{ col.spec.description }}
          </p>
          <div class="gl-collection-stats">
            <span>{{ pluralize(collectionSummaryByName.get(col.metadata.name)?.linkCount ?? col.status?.linkCount ?? 0, 'link') }}</span>
            <span>{{ pluralize(collectionSummaryByName.get(col.metadata.name)?.activeCount ?? col.status?.activeCount ?? 0, 'active', 'active') }}</span>
            <span>{{ pluralize(collectionSummaryByName.get(col.metadata.name)?.totalClicks ?? col.status?.totalClicks ?? 0, 'click') }}</span>
          </div>
          <div v-if="col.spec?.tags?.length" style="display: flex; gap: 4px; flex-wrap: wrap">
            <span v-for="tag in col.spec.tags" :key="tag" class="k-badge">{{ tag }}</span>
          </div>
        </article>
      </div>
    </section>
  </template>

  <!-- Create/Edit Collection Modal -->
  <ModalDialog
    :open="showModal"
    :title="editing ? `Edit ${editing.spec?.displayName || editing.metadata.name}` : 'New Collection'"
    description="Organize short links into shared workspace collections."
    :busy="saving"
    @close="showModal = false"
  >
    <form id="gl-collection-form" class="gl-form" @submit.prevent="saveCollection">
      <label class="gl-field">
        <span class="gl-field-label">Display Name *</span>
        <input v-model="colDisplayName" class="k-input" type="text" placeholder="Engineering" required />
      </label>
      <label v-if="!editing" class="gl-field">
        <span class="gl-field-label">Collection ID</span>
        <input v-model="colName" class="k-input gl-mono" type="text" placeholder="engineering" />
        <span class="gl-field-hint">Optional; derived from display name if omitted.</span>
      </label>
      <label class="gl-field">
        <span class="gl-field-label">Description</span>
        <textarea v-model="colDescription" class="k-input" rows="2" placeholder="Runbooks, dashboards, and repository links." />
      </label>
      <div class="gl-form-row">
        <label class="gl-field">
          <span class="gl-field-label">Owner</span>
          <input v-model="colOwner" class="k-input" type="text" placeholder="platform-eng" />
        </label>
        <label class="gl-field">
          <span class="gl-field-label">Tags</span>
          <input v-model="colTags" class="k-input" type="text" placeholder="eng, platform" />
        </label>
      </div>
      <div v-if="colError" class="gl-notice gl-notice--danger">
        <AlertCircle :size="14" />
        <span>{{ colError }}</span>
      </div>
    </form>
    <template #footer>
      <button class="k-btn k-btn--ghost" type="button" :disabled="saving" @click="showModal = false">
        Cancel
      </button>
      <button class="k-btn k-btn--primary" type="submit" form="gl-collection-form" :disabled="saving">
        {{ saving ? 'Saving…' : editing ? 'Save changes' : 'Create collection' }}
      </button>
    </template>
  </ModalDialog>
</template>
