<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { ArrowUp, Building2, CheckCircle2, DollarSign, Download, FlaskConical, Layers, MessageSquare, Plus, Sparkles, TrendingUp, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref } from 'vue'
import {
  GROUP,
  STATUS_OPTIONS,
  VERSION,
  formatARR,
  slugify,
  statusBadgeLabel,
  type CategoryImpact,
  type FeedbackBoard,
  type IntegrationsResponse,
  type LeaderboardSort,
  type LeaderboardSummary,
  type RequestStatus,
  type RequestSummary,
  type Vote,
} from '../addon'
import { errorMessage, type FeedbackAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import ImpactCategoryChart from '../components/ImpactCategoryChart.vue'
import StrategistDrawer from '../components/StrategistDrawer.vue'
import type { FeedbackContext } from '../context'
import { seedDemoWorkspace } from '../demo'
import { buildLeaderboardCSV, downloadTextFile, type LeaderboardCSVEnrichment } from '../lib/export'
import {
  computeEnrichedVoteARR,
  emptyCompanions,
  fetchCompanionIntegrations,
  formatPriority,
  matchExperimentsToRequest,
  publishFeedbackViewState,
  type CompanionIntegrations,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: FeedbackAPI
  ctx: FeedbackContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const items = ref<RequestSummary[]>([])
const boards = ref<FeedbackBoard[]>([])
const allVotes = ref<Vote[]>([])
const integrations = ref<IntegrationsResponse | null>(null)
const companions = ref<CompanionIntegrations>(emptyCompanions())
const summary = ref<LeaderboardSummary>({ totalRequests: 0, totalVotes: 0, totalImpactCents: 0, shippedCount: 0 })
const boardFilter = ref('')
const statusFilter = ref('')
const categoryFilter = ref('')
const sortBy = ref<LeaderboardSort>('priority')
const search = ref('')
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const voting = ref<Record<string, boolean>>({})
const seeding = ref(false)
const drawerOpen = ref(false)

const createOpen = ref(false)
const creating = ref(false)
const formBoard = ref('')
const formTitle = ref('')
const formDesc = ref('')
const formCategory = ref('')
const formStatus = ref<RequestStatus>('under-review')
const formQuarter = ref('')
const formTags = ref('')
const formError = ref('')

const boardOptions = computed(() => [
  { value: '', label: 'All boards' },
  ...boards.value.map(b => ({ value: b.metadata.name, label: b.spec?.displayName || b.metadata.name })),
])
const createBoardOptions = computed(() =>
  boards.value.map(b => ({ value: b.metadata.name, label: b.spec?.displayName || b.metadata.name })),
)
const statusFilterOptions = [{ value: '', label: 'All statuses' }, ...STATUS_OPTIONS]
const sortOptions = [
  { value: 'priority', label: 'Priority Score' },
  { value: 'votes', label: 'Most Votes' },
  { value: 'impact', label: 'Highest ARR Impact' },
  { value: 'newest', label: 'Newest' },
]

const quickStatusChips: Array<{ value: string; label: string }> = [
  { value: '', label: 'All' },
  { value: 'under-review', label: 'Under Review' },
  { value: 'planned', label: 'Planned' },
  { value: 'in-progress', label: 'In Progress' },
  { value: 'shipped', label: 'Shipped' },
]

const votesByRequest = computed(() => {
  const map: Record<string, Vote[]> = {}
  for (const v of allVotes.value) {
    ;(map[v.requestName] ??= []).push(v)
  }
  return map
})

interface EnrichedItem {
  item: RequestSummary
  liveArrCents: number
  livePriority: string
  crmEnriched: boolean
  enterpriseCount: number
  enterpriseLabel: string
  linkedExperiments: number
}

const enrichmentMap = computed<Record<string, EnrichedItem>>(() => {
  const out: Record<string, EnrichedItem> = {}
  for (const item of items.value) {
    const reqVotes = votesByRequest.value[item.name] ?? []
    const crm = companions.value.crm.available
      ? computeEnrichedVoteARR(reqVotes, companions.value.crm.accounts, companions.value.crm.contacts)
      : { totalArrCents: item.impactARRCents, crmEnriched: false, enterpriseAccounts: [], matchesByVoter: {} }
    const liveArrCents = crm.crmEnriched ? crm.totalArrCents : item.impactARRCents
    const matchedExps = companions.value.experiments.available
      ? matchExperimentsToRequest(item, companions.value.experiments.items)
      : []
    out[item.name] = {
      item,
      liveArrCents,
      livePriority: crm.crmEnriched ? formatPriority(item.voteCount, liveArrCents) : item.priorityScore,
      crmEnriched: crm.crmEnriched,
      enterpriseCount: crm.enterpriseAccounts.length,
      enterpriseLabel: crm.enterpriseAccounts.map(a => a.displayName).slice(0, 2).join(', '),
      linkedExperiments: matchedExps.length,
    }
  }
  return out
})

const displayItems = computed<EnrichedItem[]>(() => {
  let list = items.value.map(i => enrichmentMap.value[i.name])
  if (categoryFilter.value) {
    list = list.filter(e => (e.item.category || 'general').toLowerCase() === categoryFilter.value)
  }
  if (sortBy.value === 'priority' && companions.value.crm.available) {
    list = [...list].sort((a, b) => Number(b.livePriority) - Number(a.livePriority) || a.item.name.localeCompare(b.item.name))
  } else if (sortBy.value === 'impact' && companions.value.crm.available) {
    list = [...list].sort((a, b) => b.liveArrCents - a.liveArrCents || a.item.name.localeCompare(b.item.name))
  }
  return list
})

const totalLiveImpactCents = computed(() => {
  if (!companions.value.crm.available) return summary.value.totalImpactCents
  const enrichedTotal = items.value.reduce((acc, i) => acc + (enrichmentMap.value[i.name]?.liveArrCents ?? i.impactARRCents), 0)
  return Math.max(summary.value.totalImpactCents, enrichedTotal)
})

const statusImpact = computed<CategoryImpact[]>(() => {
  if (summary.value.byStatus?.length) return summary.value.byStatus
  const map = new Map<string, CategoryImpact>()
  for (const e of displayItems.value) {
    const key = e.item.status
    const cur = map.get(key) ?? { key, requestCount: 0, voteCount: 0, impactARRCents: 0 }
    cur.requestCount++
    cur.voteCount += e.item.voteCount
    cur.impactARRCents += e.liveArrCents
    map.set(key, cur)
  }
  return [...map.values()]
})

const categoryImpact = computed<CategoryImpact[]>(() => {
  if (summary.value.byCategory?.length) return summary.value.byCategory
  const map = new Map<string, CategoryImpact>()
  for (const e of displayItems.value) {
    const key = (e.item.category || 'general').toLowerCase()
    const cur = map.get(key) ?? { key, requestCount: 0, voteCount: 0, impactARRCents: 0 }
    cur.requestCount++
    cur.voteCount += e.item.voteCount
    cur.impactARRCents += e.liveArrCents
    map.set(key, cur)
  }
  return [...map.values()].sort((a, b) => b.impactARRCents - a.impactARRCents)
})

const cards = computed<ResourceStatCard[]>(() => [
  { id: 'requests', label: 'Requests', value: summary.value.totalRequests, detail: `${boards.value.length} boards`, icon: Layers },
  { id: 'votes', label: 'Total Votes', value: summary.value.totalVotes, detail: 'Deduplicated per voter', icon: ArrowUp },
  {
    id: 'arr',
    label: 'ARR Impact',
    value: formatARR(totalLiveImpactCents.value),
    detail: companions.value.crm.available ? 'CRM-enriched demand' : 'Weighted customer demand',
    icon: DollarSign,
    tone: 'success',
  },
  { id: 'shipped', label: 'Shipped', value: summary.value.shippedCount, detail: 'Delivered ideas', icon: CheckCircle2, tone: 'success' },
])

const agentsAvailable = computed(() => !!integrations.value?.integrations?.agents?.available)

function syncViewState() {
  publishFeedbackViewState(props.ctx, 'leaderboard', {
    ...(boardFilter.value ? { board: boardFilter.value } : {}),
    ...(statusFilter.value ? { status: statusFilter.value } : {}),
  })
}

async function load() {
  loading.value = true
  try {
    const [lb, bList, vRes] = await Promise.all([
      props.api.leaderboard({
        board: boardFilter.value || undefined,
        status: statusFilter.value || undefined,
        sort: sortBy.value,
        q: search.value.trim() || undefined,
      }),
      props.api.listBoards(),
      props.api.votes({}).catch(() => ({ votes: [] as Vote[] })),
    ])
    items.value = lb.items
    summary.value = lb.summary
    boards.value = bList
    allVotes.value = vRes.votes
    if (!formBoard.value && bList.length > 0) formBoard.value = bList[0].metadata.name
    error.value = null
    syncViewState()
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadIntegrations() {
  const [plat, comp] = await Promise.all([
    props.api.integrations().catch(() => null),
    fetchCompanionIntegrations(props.ctx),
  ])
  integrations.value = plat
  companions.value = comp
}

void load()
void loadIntegrations()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchRequests(), props.api.watchBoards()] }), load)
onBeforeUnmount(() => props.ctx.publishViewState?.(null))

function setStatusChip(val: string) {
  statusFilter.value = val
  void load()
}

function setCategoryFilter(val: string) {
  categoryFilter.value = val
}

async function upvote(item: RequestSummary) {
  voting.value = { ...voting.value, [item.name]: true }
  try {
    const res = await props.api.vote(item.name, {})
    toast('ok', `Upvoted "${item.title}" (priority ${res.score}).`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    voting.value = { ...voting.value, [item.name]: false }
  }
}

function exportCSV() {
  const extra: Record<string, LeaderboardCSVEnrichment> = {}
  for (const e of displayItems.value) {
    extra[e.item.name] = {
      liveScore: e.livePriority,
      liveArrCents: e.liveArrCents,
      enterpriseCount: e.enterpriseCount,
      linkedExperiments: e.linkedExperiments,
    }
  }
  const csv = buildLeaderboardCSV(displayItems.value.map(e => e.item), extra)
  downloadTextFile('feedback-leaderboard.csv', csv, 'text/csv;charset=utf-8')
  toast('ok', `Exported ${displayItems.value.length} feature requests to CSV.`)
}

async function seedDemo() {
  seeding.value = true
  try {
    const out = await seedDemoWorkspace(props.api)
    toast('ok', `Seeded ${out.boards} boards, ${out.requests} requests, ${out.votes} votes, ${out.comments} comments, and ${out.changelog} changelog entries.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    seeding.value = false
  }
}

function openCreate() {
  formError.value = ''
  formTitle.value = ''
  formDesc.value = ''
  formCategory.value = ''
  formStatus.value = 'under-review'
  formQuarter.value = ''
  formTags.value = ''
  if (!formBoard.value && boards.value.length > 0) formBoard.value = boards.value[0].metadata.name
  createOpen.value = true
}

async function submitCreate() {
  formError.value = ''
  const title = formTitle.value.trim()
  if (!formBoard.value) {
    formError.value = 'Create or select a FeedbackBoard first.'
    return
  }
  if (!title) {
    formError.value = 'Title is required.'
    return
  }
  const name = slugify(title)
  if (!name) {
    formError.value = 'Title must contain at least one letter or digit.'
    return
  }
  creating.value = true
  try {
    const tags = formTags.value.split(',').map(t => t.trim()).filter(Boolean)
    await props.api.createRequest({
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'FeatureRequest',
      metadata: { name },
      spec: {
        boardRef: formBoard.value,
        title,
        description: formDesc.value.trim() || undefined,
        category: formCategory.value.trim() || undefined,
        status: formStatus.value,
        targetQuarter: formQuarter.value.trim() || undefined,
        tags: tags.length ? tags : undefined,
      },
    })
    createOpen.value = false
    toast('ok', `Created feature request "${title}".`)
    await load()
  } catch (e) {
    formError.value = errorMessage(e)
  } finally {
    creating.value = false
  }
}

function statusChipClass(status: RequestStatus): string {
  if (status === 'shipped') return 'fb-chip fb-chip--success'
  if (status === 'in-progress') return 'fb-chip fb-chip--accent'
  if (status === 'planned') return 'fb-chip fb-chip--warning'
  return 'fb-chip'
}

const detailPath = (name: string) => routePath({ page: 'detail', name })
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Feedback Leaderboard"
    subtitle="ARR-weighted prioritization enriched with live CRM tiers, Experiments, and Railgrid delivery workflows."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="displayItems.length === 0" @click="exportCSV">
        <Download :size="14" aria-hidden="true" /> Export CSV
      </button>
      <button class="k-btn k-btn--ghost" type="button" @click="drawerOpen = true">
        <Sparkles :size="14" aria-hidden="true" /> Product Strategist
      </button>
      <button v-if="loaded && items.length === 0" class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemo">
        <Layers :size="14" aria-hidden="true" /> {{ seeding ? 'Seeding…' : 'Seed Demo' }}
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openCreate">
        <Plus :size="14" aria-hidden="true" /> New Request
      </button>
    </template>

    <div class="fb-stack">
      <ConnectedAppsBar :integrations="integrations" :companions="companions" />

      <ResourceStatCards :cards="cards" class="fb-tabular" aria-label="Feedback board metrics" />

      <ImpactCategoryChart
        v-if="loaded && items.length > 0"
        :by-status="statusImpact"
        :by-category="categoryImpact"
        :active-status="statusFilter"
        :active-category="categoryFilter"
        @select-status="setStatusChip"
        @select-category="setCategoryFilter"
      />

      <div class="k-card fb-toolbar-card">
        <div class="fb-filter-chips" role="tablist" aria-label="Status quick filters">
          <button
            v-for="chip in quickStatusChips"
            :key="chip.value || 'all'"
            type="button"
            class="fb-filter-chip"
            :class="{ 'fb-filter-chip--active': statusFilter === chip.value }"
            @click="setStatusChip(chip.value)"
          >
            {{ chip.label }}
          </button>
          <button
            v-if="categoryFilter"
            type="button"
            class="fb-filter-chip fb-filter-chip--active"
            @click="categoryFilter = ''"
          >
            category: {{ categoryFilter }}
            <X :size="11" aria-hidden="true" />
          </button>
        </div>

        <div class="fb-filters">
          <div class="fb-field">
            <label class="fb-field-label" for="fb-search">Search</label>
            <input
              id="fb-search"
              v-model="search"
              class="k-input"
              placeholder="Title, description, category, or tag…"
              @input="load"
            />
          </div>
          <div class="fb-field">
            <label class="fb-field-label">Board</label>
            <FormSelect v-model="boardFilter" :options="boardOptions" aria-label="Filter by board" @update:model-value="load" />
          </div>
          <div class="fb-field">
            <label class="fb-field-label">Status</label>
            <FormSelect v-model="statusFilter" :options="statusFilterOptions" aria-label="Filter by status" @update:model-value="load" />
          </div>
          <div class="fb-field">
            <label class="fb-field-label">Sort</label>
            <FormSelect
              :model-value="sortBy"
              :options="sortOptions"
              aria-label="Sort requests"
              @update:model-value="v => { sortBy = v as LeaderboardSort; load() }"
            />
          </div>
        </div>
      </div>

      <InlineNotification
        v-if="loaded && boards.length === 0 && items.length === 0"
        tone="info"
        message="This workspace has no boards or requests yet. Click Seed Demo to populate 3 boards, 7 ARR-weighted requests, comments, and changelog entries."
      />

      <div v-if="loaded && displayItems.length === 0" class="fb-empty">
        <p style="margin: 0 0 12px;">No feature requests match the current filters.</p>
        <div class="fb-row" style="justify-content: center;">
          <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemo">
            <Sparkles :size="14" aria-hidden="true" /> Seed Demo
          </button>
          <button class="k-btn k-btn--primary" type="button" @click="openCreate">
            <Plus :size="14" aria-hidden="true" /> New Request
          </button>
        </div>
      </div>

      <div v-else class="fb-request-list">
        <article v-for="entry in displayItems" :key="entry.item.name" class="fb-request-row">
          <button
            class="fb-vote-btn fb-tabular"
            type="button"
            :disabled="!!voting[entry.item.name]"
            :aria-label="`Upvote ${entry.item.title}`"
            @click="upvote(entry.item)"
          >
            <ArrowUp :size="15" aria-hidden="true" />
            <span>{{ entry.item.voteCount }}</span>
          </button>

          <div class="fb-request-main">
            <a
              class="fb-request-title"
              :href="href(detailPath(entry.item.name))"
              @click="go(detailPath(entry.item.name), $event)"
            >
              {{ entry.item.title }}
            </a>
            <p v-if="entry.item.description" class="fb-request-desc">{{ entry.item.description }}</p>
            <div class="fb-meta">
              <span :class="statusChipClass(entry.item.status)">{{ statusBadgeLabel(entry.item.status) }}</span>
              <span class="fb-chip">{{ entry.item.boardRef }}</span>
              <span v-if="entry.item.targetQuarter" class="fb-chip fb-tabular">{{ entry.item.targetQuarter }}</span>
              <span
                v-if="entry.enterpriseCount > 0"
                class="fb-chip fb-chip--enterprise"
                :title="`Enterprise CRM voters: ${entry.enterpriseLabel}`"
              >
                <Building2 :size="11" aria-hidden="true" />
                {{ entry.enterpriseCount }} Enterprise
              </span>
              <span
                v-if="entry.linkedExperiments > 0"
                class="fb-chip fb-chip--sky"
                :title="`${entry.linkedExperiments} linked A/B experiment(s)`"
              >
                <FlaskConical :size="11" aria-hidden="true" />
                {{ entry.linkedExperiments }} Exp
              </span>
              <span v-for="tag in (entry.item.tags ?? []).slice(0, 2)" :key="tag" class="fb-chip">#{{ tag }}</span>
              <span class="fb-row fb-tabular" style="gap: 4px;">
                <MessageSquare :size="12" aria-hidden="true" /> {{ entry.item.commentCount }}
              </span>
            </div>
          </div>

          <div class="fb-score-box fb-tabular">
            <span class="fb-score-value" title="ARR-Weighted Priority: votes * 10 + sqrt(ARR / 1000) * 5">
              <TrendingUp :size="12" aria-hidden="true" /> {{ entry.livePriority }}
            </span>
            <span class="fb-arr-value">
              {{ formatARR(entry.liveArrCents) }} ARR
            </span>
            <span v-if="entry.crmEnriched" class="fb-score-source">CRM Live</span>
          </div>
        </article>
      </div>
    </div>

    <StrategistDrawer
      v-if="drawerOpen"
      :ctx="ctx"
      :agents-available="agentsAvailable"
      context-summary="Analyzing live ARR-weighted feedback leaderboard"
      @close="drawerOpen = false"
    />

    <ModalDialog
      v-model:open="createOpen"
      title="New Feature Request"
      description="Capture a new customer or internal idea on a FeedbackBoard."
      size="md"
      :busy="creating"
    >
      <form class="fb-modal-scope fb-stack" @submit.prevent="submitCreate">
        <div class="fb-field">
          <label class="fb-field-label">Board</label>
          <FormSelect v-model="formBoard" :options="createBoardOptions" placeholder="Select a board" />
          <span v-if="createBoardOptions.length === 0" class="fb-field-error">No FeedbackBoards exist yet. Seed demo data or create one under Boards.</span>
        </div>
        <div class="fb-field">
          <label class="fb-field-label" for="req-title">Title</label>
          <input id="req-title" v-model="formTitle" class="k-input" placeholder="e.g., Native Slack approval workflows" required />
        </div>
        <div class="fb-field">
          <label class="fb-field-label" for="req-desc">Description</label>
          <textarea id="req-desc" v-model="formDesc" class="k-input" rows="4" placeholder="Problem statement, customer impact, and proposed scope…" />
        </div>
        <div class="fb-form-grid">
          <div class="fb-field">
            <label class="fb-field-label">Status</label>
            <FormSelect v-model="formStatus" :options="STATUS_OPTIONS" />
          </div>
          <div class="fb-field">
            <label class="fb-field-label" for="req-quarter">Target Quarter</label>
            <input id="req-quarter" v-model="formQuarter" class="k-input" placeholder="Q2 2027" />
          </div>
          <div class="fb-field">
            <label class="fb-field-label" for="req-category">Category</label>
            <input id="req-category" v-model="formCategory" class="k-input" placeholder="security, api, ux…" />
          </div>
          <div class="fb-field">
            <label class="fb-field-label" for="req-tags">Tags (comma-separated)</label>
            <input id="req-tags" v-model="formTags" class="k-input" placeholder="enterprise, webhooks" />
          </div>
        </div>
        <p v-if="formError" class="fb-field-error" style="margin: 0;">{{ formError }}</p>
        <div class="fb-row" style="justify-content: flex-end;">
          <button class="k-btn k-btn--ghost" type="button" :disabled="creating" @click="createOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="creating">{{ creating ? 'Creating…' : 'Create Request' }}</button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
