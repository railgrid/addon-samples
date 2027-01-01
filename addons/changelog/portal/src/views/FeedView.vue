<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import { useToast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  Download,
  Eye,
  FileText,
  FlaskConical,
  GitPullRequest,
  MessageSquareHeart,
  Pin,
  Plus,
  Rss,
  Search,
  Sparkles,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import {
  CATEGORY_OPTIONS,
  audienceLabel,
  categoryLabel,
  formatShortDate,
  pluralize,
  renderMarkdown,
  stateLabel,
  type FeedEntry,
  type FeedGroup,
  type IntegrationsResponse,
  type OverviewResponse,
  type ProductArea,
  type ReactionEmoji,
  type ReleaseNote,
} from '../addon'
import { errorMessage, type ChangelogAPI } from '../api'
import CodePRPickerModal from '../components/CodePRPickerModal.vue'
import ReactionBar from '../components/ReactionBar.vue'
import ReleaseNoteModal from '../components/ReleaseNoteModal.vue'
import { buildDigestMarkdown, buildReleasesCSV, downloadTextFile } from '../lib/export'
import {
  matchExperimentsToRelease,
  matchFeedbackToRelease,
  matchPRsToRelease,
  type CompanionIntegrations,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: ChangelogAPI
  integrations: IntegrationsResponse | null
  companions: CompanionIntegrations
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const emit = defineEmits<{
  openCopilot: [subject?: { name?: string; title?: string; summary?: string }]
}>()

const { toast } = useToast()
const loading = ref(true)
const error = ref('')
const overview = ref<OverviewResponse | null>(null)
const items = ref<FeedEntry[]>([])
const groups = ref<FeedGroup[]>([])
const areas = ref<ProductArea[]>([])

const searchQuery = ref('')
const categoryFilter = ref('all')
const areaFilter = ref('all')
const stateFilter = ref('all')

const seeding = ref(false)
const modalOpen = ref(false)
const modalSaving = ref(false)
const modalError = ref('')
const prModalOpen = ref(false)
const prModalSaving = ref(false)
const prModalError = ref('')
const busyReaction = ref<Record<string, ReactionEmoji | null>>({})
const expanded = ref<Record<string, boolean>>({})

const categoryFilterOptions = computed(() => [
  { value: 'all', label: 'All categories' },
  ...CATEGORY_OPTIONS,
])

const areaFilterOptions = computed(() => [
  { value: 'all', label: 'All product areas' },
  ...areas.value.map(a => ({ value: a.metadata.name, label: a.spec?.displayName || a.metadata.name })),
])

const stateFilterOptions = [
  { value: 'all', label: 'All states' },
  { value: 'published', label: 'Published' },
  { value: 'draft', label: 'Draft' },
  { value: 'archived', label: 'Archived' },
]

const entryMap = computed(() => {
  const m = new Map<string, FeedEntry>()
  for (const it of items.value) m.set(it.name, it)
  return m
})

const hasAnyReleases = computed(() => (overview.value?.totalReleases ?? items.value.length) > 0)

function categoryBadgeClass(cat: string): string {
  switch (cat) {
    case 'new':
      return 'cl-badge--accent'
    case 'improvement':
      return 'cl-badge--sky'
    case 'fix':
      return 'cl-badge--success'
    case 'security':
      return 'cl-badge--warning'
    case 'breaking':
      return 'cl-badge--danger'
    default:
      return ''
  }
}

function areaBadgeClass(token: string): string {
  if (token === 'info') return 'cl-badge--sky'
  return token ? `cl-badge--${token}` : 'cl-badge--accent'
}

function correlatedCounts(entry: FeedEntry) {
  const rel = { name: entry.name, title: entry.title, tags: entry.tags }
  return {
    feedback: matchFeedbackToRelease(rel, props.companions.feedback.items).length,
    experiments: matchExperimentsToRelease(rel, props.companions.experiments.items).length,
    prs: matchPRsToRelease(rel, props.integrations).length,
  }
}

async function loadAll() {
  loading.value = true
  error.value = ''
  try {
    const [ov, fd, areaList] = await Promise.all([
      props.api.overview(),
      props.api.feed({
        state: stateFilter.value,
        category: categoryFilter.value === 'all' ? undefined : categoryFilter.value,
        area: areaFilter.value === 'all' ? undefined : areaFilter.value,
        q: searchQuery.value.trim() || undefined,
      }),
      props.api.listAreas(),
    ])
    overview.value = ov
    items.value = fd.items ?? []
    groups.value = fd.groups ?? []
    areas.value = areaList
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

async function onReact(entry: FeedEntry, emoji: ReactionEmoji) {
  busyReaction.value = { ...busyReaction.value, [entry.name]: emoji }
  try {
    const res = await props.api.react(entry.name, emoji, 'toggle')
    const idx = items.value.findIndex(i => i.name === entry.name)
    if (idx !== -1) {
      items.value[idx] = {
        ...items.value[idx],
        reactionCount: res.reactionCount,
        reactions: res.reactions,
      }
    }
    overview.value = await props.api.overview()
  } catch (err) {
    toast('error', `Could not update reaction: ${errorMessage(err)}`)
  } finally {
    busyReaction.value = { ...busyReaction.value, [entry.name]: null }
  }
}

async function onSeedDemo() {
  seeding.value = true
  try {
    const res = await props.api.seedDemo()
    toast('ok', `Demo workspace seeded: ${pluralize(res.areasCreated, 'product area')} and ${pluralize(res.releasesCreated, 'release note')} created.`)
    await loadAll()
  } catch (err) {
    toast('error', `Demo seed failed: ${errorMessage(err)}`)
  } finally {
    seeding.value = false
  }
}

async function onSaveRelease(payload: ReleaseNote) {
  modalSaving.value = true
  modalError.value = ''
  try {
    await props.api.createRelease(payload)
    modalOpen.value = false
    toast('ok', `Release note created: ${payload.spec?.title || payload.metadata.name}`)
    await loadAll()
  } catch (err) {
    modalError.value = errorMessage(err)
  } finally {
    modalSaving.value = false
  }
}

async function onCreateFromPRs(payload: ReleaseNote) {
  prModalSaving.value = true
  prModalError.value = ''
  try {
    const created = await props.api.createRelease(payload)
    prModalOpen.value = false
    toast('ok', `Draft release created from PRs: ${created.spec?.title || created.metadata.name}`)
    await loadAll()
  } catch (err) {
    prModalError.value = errorMessage(err)
  } finally {
    prModalSaving.value = false
  }
}

function exportCSV() {
  downloadTextFile('changelog-releases.csv', buildReleasesCSV(items.value), 'text/csv;charset=utf-8')
  toast('ok', `Exported ${pluralize(items.value.length, 'release note')} to CSV.`)
}

function exportDigest() {
  downloadTextFile('changelog-digest.md', buildDigestMarkdown(items.value), 'text/markdown;charset=utf-8')
  toast('ok', 'Exported Markdown changelog digest.')
}

async function copyFeedUrl(format: 'rss' | 'atom') {
  const path = props.api.feedUrl(format, {
    area: areaFilter.value === 'all' ? undefined : areaFilter.value,
    category: categoryFilter.value === 'all' ? undefined : categoryFilter.value,
  })
  const full = typeof window !== 'undefined' ? `${window.location.origin}${path}` : path
  try {
    await navigator.clipboard.writeText(full)
    toast('ok', `${format.toUpperCase()} feed URL copied`)
  } catch {
    toast('info', `${format.toUpperCase()} feed path: ${path}`)
  }
}

let searchTimer: ReturnType<typeof setTimeout> | null = null
watch(searchQuery, () => {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    void loadAll()
  }, 200)
})
watch([categoryFilter, areaFilter, stateFilter], () => {
  void loadAll()
})

onMounted(() => {
  void loadAll()
})
</script>

<template>
  <div class="cl-feed-view">
    <header class="cl-page-header">
      <div>
        <h1 class="cl-page-header__title">Release Notes Feed</h1>
        <p class="cl-page-header__subtitle">
          Chronological product announcements, PR-to-release drafting, reactions, and RSS/Atom syndication.
        </p>
      </div>
      <div class="cl-header-actions">
        <button type="button" class="k-btn k-btn--ghost" @click="copyFeedUrl('rss')">
          <Rss :size="14" aria-hidden="true" />
          <span>RSS</span>
        </button>
        <button type="button" class="k-btn k-btn--ghost" @click="copyFeedUrl('atom')">
          <Rss :size="14" aria-hidden="true" />
          <span>Atom</span>
        </button>
        <button type="button" class="k-btn k-btn--ghost" :disabled="!items.length" @click="exportCSV">
          <Download :size="14" aria-hidden="true" />
          <span>CSV</span>
        </button>
        <button type="button" class="k-btn k-btn--ghost" :disabled="!items.length" @click="exportDigest">
          <FileText :size="14" aria-hidden="true" />
          <span>Digest .md</span>
        </button>
        <button v-if="!hasAnyReleases" type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="onSeedDemo">
          <Sparkles :size="14" aria-hidden="true" />
          <span>{{ seeding ? 'Seeding…' : 'Seed Demo' }}</span>
        </button>
        <button type="button" class="k-btn k-btn--ghost" @click="prModalOpen = true">
          <GitPullRequest :size="14" aria-hidden="true" />
          <span>Draft from PRs</span>
        </button>
        <button type="button" class="k-btn k-btn--primary" @click="modalOpen = true">
          <Plus :size="14" aria-hidden="true" />
          <span>New Release</span>
        </button>
      </div>
    </header>

    <section class="cl-kpi-grid" aria-label="Changelog metrics">
      <div class="cl-kpi-card">
        <span class="k-eyebrow">Published</span>
        <span class="cl-kpi-value">{{ overview?.publishedReleases ?? 0 }}</span>
        <span class="cl-kpi-hint">{{ pluralize(overview?.draftReleases ?? 0, 'draft') }} waiting</span>
      </div>
      <div class="cl-kpi-card">
        <span class="k-eyebrow">Views</span>
        <span class="cl-kpi-value">{{ overview?.totalViews ?? 0 }}</span>
        <span class="cl-kpi-hint">Across all releases</span>
      </div>
      <div class="cl-kpi-card">
        <span class="k-eyebrow">Reactions</span>
        <span class="cl-kpi-value">{{ overview?.totalReactions ?? 0 }}</span>
        <span class="cl-kpi-hint">{{ overview?.engagementRate ?? 0 }}% engagement rate</span>
      </div>
      <div class="cl-kpi-card">
        <span class="k-eyebrow">Subscribers</span>
        <span class="cl-kpi-value">{{ overview?.activeSubscribers ?? 0 }}</span>
        <span class="cl-kpi-hint">{{ pluralize(overview?.areas?.length ?? 0, 'product area') }}</span>
      </div>
    </section>

    <div class="cl-toolbar">
      <div class="cl-search">
        <Search class="cl-search__icon" :size="14" aria-hidden="true" />
        <input v-model="searchQuery" class="k-input" type="search" placeholder="Search releases, versions, tags…" />
      </div>
      <div class="cl-filter-select">
        <FormSelect v-model="categoryFilter" :options="categoryFilterOptions" />
      </div>
      <div class="cl-filter-select">
        <FormSelect v-model="areaFilter" :options="areaFilterOptions" />
      </div>
      <div class="cl-filter-select">
        <FormSelect v-model="stateFilter" :options="stateFilterOptions" />
      </div>
    </div>

    <div v-if="error" class="cl-notice cl-notice--error cl-notice--full">
      <AlertCircle :size="15" aria-hidden="true" />
      <span>{{ error }}</span>
    </div>

    <div v-if="loading" class="cl-empty">
      <p class="cl-empty__text">Loading release notes…</p>
    </div>

    <div v-else-if="!items.length" class="cl-empty">
      <h2 class="cl-empty__title">No release notes match yet</h2>
      <p class="cl-empty__text">
        Create your first release note, draft one directly from Code pull requests, or click Seed Demo to populate realistic announcements.
      </p>
      <div class="cl-header-actions">
        <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="onSeedDemo">
          <Sparkles :size="14" aria-hidden="true" />
          <span>Seed Demo Workspace</span>
        </button>
        <button type="button" class="k-btn k-btn--ghost" @click="prModalOpen = true">
          <GitPullRequest :size="14" aria-hidden="true" />
          <span>Draft from PRs</span>
        </button>
        <button type="button" class="k-btn k-btn--primary" @click="modalOpen = true">
          <Plus :size="14" aria-hidden="true" />
          <span>New Release Note</span>
        </button>
      </div>
    </div>

    <div v-else class="cl-stack-lg">
      <section v-for="group in groups" :key="group.month" class="cl-feed-group">
        <h2 class="cl-month-heading">{{ group.label }}</h2>

        <article
          v-for="name in group.names"
          :key="name"
          class="cl-card"
          :class="{ 'cl-card--pinned': entryMap.get(name)?.pinned }"
        >
          <template v-if="entryMap.get(name)">
            <div class="cl-card__header">
              <div class="cl-card__title-wrap">
                <span v-if="entryMap.get(name)!.version" class="cl-version">{{ entryMap.get(name)!.version }}</span>
                <h3 class="cl-card__title">
                  <a
                    :href="href(routePath({ page: 'release', name }))"
                    class="cl-card__title-link"
                    @click="go(routePath({ page: 'release', name }), $event)"
                  >
                    {{ entryMap.get(name)!.title }}
                  </a>
                </h3>
              </div>
              <div class="cl-card__actions">
                <span v-if="entryMap.get(name)!.pinned" class="cl-badge cl-badge--accent">
                  <Pin :size="11" aria-hidden="true" />
                  <span>Pinned</span>
                </span>
                <span class="cl-badge" :class="categoryBadgeClass(entryMap.get(name)!.category)">
                  {{ categoryLabel(entryMap.get(name)!.category) }}
                </span>
                <span v-if="entryMap.get(name)!.state !== 'published'" class="cl-badge">
                  {{ stateLabel(entryMap.get(name)!.state) }}
                </span>
              </div>
            </div>

            <div class="cl-meta-row">
              <span>{{ formatShortDate(entryMap.get(name)!.publishedAt) }}</span>
              <span v-if="entryMap.get(name)!.areaDisplayName" class="cl-badge" :class="areaBadgeClass(entryMap.get(name)!.areaColorToken)">
                {{ entryMap.get(name)!.areaDisplayName }}
              </span>
              <span v-if="entryMap.get(name)!.audience !== 'public'" class="cl-badge">
                {{ audienceLabel(entryMap.get(name)!.audience) }}
              </span>
              <span v-if="entryMap.get(name)!.author">by {{ entryMap.get(name)!.author }}</span>

              <span v-if="correlatedCounts(entryMap.get(name)!).prs > 0" class="cl-badge cl-badge--sky">
                <GitPullRequest :size="11" aria-hidden="true" />
                <span>{{ pluralize(correlatedCounts(entryMap.get(name)!).prs, 'PR') }}</span>
              </span>
              <span v-if="correlatedCounts(entryMap.get(name)!).feedback > 0" class="cl-badge cl-badge--accent">
                <MessageSquareHeart :size="11" aria-hidden="true" />
                <span>{{ pluralize(correlatedCounts(entryMap.get(name)!).feedback, 'request') }}</span>
              </span>
              <span v-if="correlatedCounts(entryMap.get(name)!).experiments > 0" class="cl-badge cl-badge--success">
                <FlaskConical :size="11" aria-hidden="true" />
                <span>{{ pluralize(correlatedCounts(entryMap.get(name)!).experiments, 'test') }}</span>
              </span>
            </div>

            <p v-if="entryMap.get(name)!.summary" class="cl-summary">{{ entryMap.get(name)!.summary }}</p>

            <div
              v-if="entryMap.get(name)!.bodyMarkdown && (expanded[name] || entryMap.get(name)!.bodyMarkdown.length <= 420)"
              class="cl-prose"
              v-html="renderMarkdown(entryMap.get(name)!.bodyMarkdown)"
            ></div>
            <div v-else-if="entryMap.get(name)!.bodyMarkdown">
              <button
                type="button"
                class="k-btn k-btn--text"
                @click="expanded = { ...expanded, [name]: true }"
              >
                Read full notes
              </button>
            </div>

            <div class="cl-card__footer">
              <ReactionBar
                :reactions="entryMap.get(name)!.reactions"
                :busy-emoji="busyReaction[name] ?? null"
                @toggle="emoji => onReact(entryMap.get(name)!, emoji)"
              />
              <div class="cl-card__actions">
                <span class="cl-stat-inline">
                  <Eye :size="13" aria-hidden="true" />
                  <span>{{ pluralize(entryMap.get(name)!.viewCount, 'view') }}</span>
                </span>
                <button
                  type="button"
                  class="k-btn k-btn--ghost"
                  @click="emit('openCopilot', { name, title: entryMap.get(name)!.title, summary: entryMap.get(name)!.summary })"
                >
                  <Sparkles :size="13" aria-hidden="true" />
                  <span>Ask AI</span>
                </button>
                <a
                  :href="href(routePath({ page: 'release', name }))"
                  class="k-btn k-btn--ghost"
                  @click="go(routePath({ page: 'release', name }), $event)"
                >
                  Open
                </a>
              </div>
            </div>
          </template>
        </article>
      </section>
    </div>

    <ReleaseNoteModal
      :open="modalOpen"
      :areas="areas"
      :saving="modalSaving"
      :error="modalError"
      @close="modalOpen = false"
      @save="onSaveRelease"
    />

    <CodePRPickerModal
      :open="prModalOpen"
      :integrations="integrations"
      :areas="areas"
      mode="create"
      :saving="prModalSaving"
      :error="prModalError"
      @close="prModalOpen = false"
      @create="onCreateFromPRs"
    />
  </div>
</template>
