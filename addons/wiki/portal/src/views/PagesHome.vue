<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { useToast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  BookCheck,
  BookOpen,
  ChevronDown,
  ChevronRight,
  Clock,
  Copy,
  Download,
  ExternalLink,
  Eye,
  FilePlus2,
  FileText,
  FolderOpen,
  History,
  Link2,
  ListTree,
  Pencil,
  Pin,
  RefreshCw,
  Save,
  Search,
  Sparkles,
  Table2,
  UploadCloud,
  X,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  buildDemoSeed,
  buildPageTree,
  estimateReadingMinutes,
  extractLinks,
  NAME_PATTERN,
  newDocPage,
  pageStateLabel,
  pageStateTone,
  pluralize,
  slugify,
  type DocPage,
  type IntegrationsResponse,
  type OverviewResponse,
  type PageState,
  type SearchHit,
  type Space,
} from '../addon'
import { errorMessage, type WikiAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import KnowledgeCopilotDrawer from '../components/KnowledgeCopilotDrawer.vue'
import WorksuiteExportModal from '../components/WorksuiteExportModal.vue'
import type { WikiContext } from '../context'
import {
  buildPageMarkdownExport,
  buildPagesCsv,
  copyTextToClipboard,
  correlateRunbooksForPage,
  downloadTextFile,
  probeRunbooksDirectory,
  publishWikiViewState,
  type RunbooksDirectory,
} from '../lib/railgridIntegrations'
import { extractHeadings, renderWikiMarkdown, sanitizeSnippet } from '../markdown'
import PageTreeBranch from './PageTreeBranch.vue'

const props = defineProps<{
  api: WikiAPI
  ctx: WikiContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { toast } = useToast({ source: 'wiki' })
const loading = ref(true)
const seeding = ref(false)
const loadError = ref('')
const pages = ref<DocPage[]>([])
const spaces = ref<Space[]>([])
const overview = ref<OverviewResponse | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const integrationsLoading = ref(true)
const runbooksDir = ref<RunbooksDirectory | null>(null)

const selectedSpace = ref('')
const collapsedSpaces = ref<Record<string, boolean>>({})
const viewMode = ref<'workbench' | 'directory'>('workbench')
const activePageName = ref('')
const inlineEditing = ref(false)
const editTitle = ref('')
const editSummary = ref('')
const editBody = ref('')
const editNote = ref('')
const editBusy = ref(false)
const editError = ref('')

const copilotOpen = ref(false)
const exportOpen = ref(false)

const searchQuery = ref('')
const searchBusy = ref(false)
const searchError = ref('')
const searchHits = ref<SearchHit[] | null>(null)
let searchTimer: ReturnType<typeof setTimeout> | null = null

const createOpen = ref(false)
const creating = ref(false)
const createError = ref('')
const formTitle = ref('')
const formName = ref('')
const formNameTouched = ref(false)
const formSpace = ref('')
const formParent = ref('')
const formSummary = ref('')
const formState = ref<PageState>('draft')
const formBody = ref('')
const formPinned = ref(false)

async function refresh(): Promise<void> {
  loading.value = true
  integrationsLoading.value = true
  loadError.value = ''
  try {
    const [spaceList, pageList, ov] = await Promise.all([
      props.api.listSpaces(),
      props.api.listPages(),
      props.api.overview().catch(() => null),
    ])
    spaces.value = spaceList.sort((a, b) =>
      (a.spec?.displayName || a.metadata.name).localeCompare(b.spec?.displayName || b.metadata.name),
    )
    pages.value = pageList.sort((a, b) => {
      const pinDiff = Number(Boolean(b.spec?.pinned)) - Number(Boolean(a.spec?.pinned))
      if (pinDiff !== 0) return pinDiff
      return (a.spec?.title || a.metadata.name).localeCompare(b.spec?.title || b.metadata.name)
    })
    overview.value = ov

    if (!activePageName.value || !pages.value.some(p => p.metadata.name === activePageName.value)) {
      activePageName.value = pages.value.find(p => p.spec?.pinned)?.metadata.name ?? pages.value[0]?.metadata.name ?? ''
    }
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    loading.value = false
  }

  // Probe optional integrations & companion runbooks asynchronously so primary content stays instant.
  Promise.all([
    props.api.integrations().catch(() => null),
    probeRunbooksDirectory(props.ctx, { force: true }).catch(() => null),
  ])
    .then(([integ, rb]) => {
      integrations.value = integ
      runbooksDir.value = rb
    })
    .finally(() => {
      integrationsLoading.value = false
    })
}

onMounted(() => {
  publishWikiViewState(props.ctx, 'pages')
  void refresh()
})

onBeforeUnmount(() => {
  if (searchTimer) clearTimeout(searchTimer)
})

const spaceMap = computed(() => {
  const m = new Map<string, Space>()
  for (const s of spaces.value) m.set(s.metadata.name, s)
  return m
})

const filteredPages = computed(() => {
  if (!selectedSpace.value) return pages.value
  return pages.value.filter(p => p.spec?.spaceRef === selectedSpace.value)
})

const activePage = computed<DocPage | null>(() => {
  if (!activePageName.value) return filteredPages.value[0] ?? null
  return pages.value.find(p => p.metadata.name === activePageName.value) ?? filteredPages.value[0] ?? null
})

watch(activePage, p => {
  if (p) {
    publishWikiViewState(props.ctx, inlineEditing.value ? 'edit' : 'pages', {
      pageName: p.metadata.name,
      spaceRef: p.spec?.spaceRef,
    })
  }
})

const activeMarkdown = computed(() => (inlineEditing.value ? editBody.value : activePage.value?.spec?.bodyMarkdown ?? ''))
const renderedActiveHtml = computed(() => renderWikiMarkdown(activeMarkdown.value))
const activeHeadings = computed(() => extractHeadings(activeMarkdown.value))
const activeOutgoingLinks = computed(() => extractLinks(activePage.value?.spec?.bodyMarkdown))
const activeBacklinks = computed(() => {
  const cur = activePage.value?.metadata.name
  if (!cur) return []
  const me = cur.toLowerCase()
  return pages.value.filter(other => {
    if (other.metadata.name === cur) return false
    return extractLinks(other.spec?.bodyMarkdown).some(l => l.toLowerCase() === me)
  })
})
const activeRunbooks = computed(() => correlateRunbooksForPage(activePage.value, runbooksDir.value?.runbooks ?? []))

const publishedCount = computed(() => overview.value?.publishedPages ?? pages.value.filter(p => p.spec?.state === 'published').length)
const revisionCount = computed(() => overview.value?.totalRevisions ?? pages.value.reduce((acc, p) => acc + (p.status?.revisionCount ?? 0), 0))
const totalViews = computed(() => overview.value?.totalViews ?? pages.value.reduce((acc, p) => acc + (p.status?.viewCount ?? 0), 0))

const spaceGroups = computed(() => {
  const groups: Array<{ name: string; label: string; count: number; tree: ReturnType<typeof buildPageTree> }> = []
  const bySpace = new Map<string, DocPage[]>()
  for (const p of pages.value) {
    const refKey = p.spec?.spaceRef || 'unassigned'
    const bucket = bySpace.get(refKey) ?? []
    bucket.push(p)
    bySpace.set(refKey, bucket)
  }
  const seen = new Set<string>()
  for (const s of spaces.value) {
    if (selectedSpace.value && s.metadata.name !== selectedSpace.value) continue
    seen.add(s.metadata.name)
    const items = bySpace.get(s.metadata.name) ?? []
    groups.push({
      name: s.metadata.name,
      label: s.spec?.displayName || s.metadata.name,
      count: items.length,
      tree: buildPageTree(items),
    })
  }
  for (const [key, items] of bySpace) {
    if (seen.has(key)) continue
    if (selectedSpace.value && key !== selectedSpace.value) continue
    groups.push({
      name: key,
      label: key,
      count: items.length,
      tree: buildPageTree(items),
    })
  }
  return groups
})

const spaceSelectOptions = computed(() =>
  spaces.value.map(s => ({
    value: s.metadata.name,
    label: s.spec?.displayName ? `${s.spec.displayName} (${s.metadata.name})` : s.metadata.name,
  })),
)

const parentSelectOptions = computed(() => [
  { value: '', label: 'None (top-level page)' },
  ...pages.value
    .filter(p => !formSpace.value || p.spec?.spaceRef === formSpace.value)
    .map(p => ({ value: p.metadata.name, label: `${p.spec?.title || p.metadata.name} (${p.metadata.name})` })),
])

const stateOptions = [
  { value: 'draft', label: 'Draft' },
  { value: 'published', label: 'Published' },
  { value: 'archived', label: 'Archived' },
]

function toggleSpaceCollapse(name: string): void {
  collapsedSpaces.value = { ...collapsedSpaces.value, [name]: !collapsedSpaces.value[name] }
}

function selectPage(name: string): void {
  inlineEditing.value = false
  editError.value = ''
  activePageName.value = name
  viewMode.value = 'workbench'
}

function startInlineEdit(): void {
  const p = activePage.value
  if (!p) return
  editTitle.value = p.spec?.title ?? ''
  editSummary.value = p.spec?.summary ?? ''
  editBody.value = p.spec?.bodyMarkdown ?? ''
  editNote.value = ''
  editError.value = ''
  inlineEditing.value = true
  publishWikiViewState(props.ctx, 'edit', { pageName: p.metadata.name, spaceRef: p.spec?.spaceRef })
}

function cancelInlineEdit(): void {
  inlineEditing.value = false
  editError.value = ''
  if (activePage.value) {
    publishWikiViewState(props.ctx, 'pages', { pageName: activePage.value.metadata.name, spaceRef: activePage.value.spec?.spaceRef })
  }
}

async function saveInlineRevision(): Promise<void> {
  const p = activePage.value
  if (!p) return
  editBusy.value = true
  editError.value = ''
  try {
    const res = await props.api.saveRevision(p.metadata.name, {
      title: editTitle.value.trim() || p.spec?.title,
      summary: editSummary.value.trim(),
      bodyMarkdown: editBody.value,
      changeNote: editNote.value.trim() || 'Updated via live workbench',
    })
    const idx = pages.value.findIndex(item => item.metadata.name === p.metadata.name)
    if (idx !== -1) pages.value[idx] = res.page
    inlineEditing.value = false
    toast('ok', `Saved immutable version v${res.revision.version}.`)
  } catch (err) {
    editError.value = errorMessage(err)
  } finally {
    editBusy.value = false
  }
}

function handlePreviewClick(event: MouseEvent): void {
  const target = (event.target as HTMLElement | null)?.closest('a[data-wiki-link]') as HTMLAnchorElement | null
  if (!target) return
  const linkName = target.getAttribute('data-wiki-link')
  if (!linkName) return
  event.preventDefault()
  if (pages.value.some(p => p.metadata.name === linkName)) {
    selectPage(linkName)
  } else {
    props.go(`pages/${encodeURIComponent(linkName)}`)
  }
}

function jumpToHeading(id: string): void {
  const el = document.getElementById(id)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

function exportCsv(): void {
  const csv = buildPagesCsv(filteredPages.value, spaces.value)
  const suffix = selectedSpace.value ? `-${selectedSpace.value}` : ''
  downloadTextFile(`wiki-pages${suffix}.csv`, csv, 'text/csv;charset=utf-8')
  toast('ok', `Exported ${pluralize(filteredPages.value.length, 'page')} to CSV.`)
}

async function copyActiveMarkdown(): Promise<void> {
  if (!activePage.value) return
  const ok = await copyTextToClipboard(buildPageMarkdownExport(activePage.value))
  toast(ok ? 'ok' : 'error', ok ? 'Copied Markdown to clipboard.' : 'Clipboard copy failed.')
}

function downloadActiveMarkdown(): void {
  if (!activePage.value) return
  const filename = `${activePage.value.metadata.name}.md`
  downloadTextFile(filename, buildPageMarkdownExport(activePage.value), 'text/markdown;charset=utf-8')
  toast('ok', `Downloaded ${filename}`)
}

function spaceLabel(name: string | undefined): string {
  if (!name) return '—'
  return spaceMap.value.get(name)?.spec?.displayName || name
}

function countPagesInSpace(name: string): number {
  return pages.value.filter(p => p.spec?.spaceRef === name).length
}

function formatDate(iso: string | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })
}

async function runSearch(): Promise<void> {
  const q = searchQuery.value.trim()
  if (!q) {
    searchHits.value = null
    searchError.value = ''
    searchBusy.value = false
    return
  }
  searchBusy.value = true
  searchError.value = ''
  try {
    const res = await props.api.search({ q, space: selectedSpace.value || undefined, limit: 25 })
    searchHits.value = res.hits
  } catch (err) {
    searchError.value = errorMessage(err)
  } finally {
    searchBusy.value = false
  }
}

watch([searchQuery, selectedSpace], () => {
  if (searchTimer) clearTimeout(searchTimer)
  if (!searchQuery.value.trim()) {
    searchHits.value = null
    searchError.value = ''
    return
  }
  searchTimer = setTimeout(() => {
    void runSearch()
  }, 200)
})

function clearSearch(): void {
  searchQuery.value = ''
  searchHits.value = null
  searchError.value = ''
}

function openCreateModal(): void {
  createError.value = ''
  formTitle.value = ''
  formName.value = ''
  formNameTouched.value = false
  formSpace.value = selectedSpace.value || spaces.value[0]?.metadata.name || ''
  formParent.value = ''
  formSummary.value = ''
  formState.value = 'draft'
  formBody.value = ''
  formPinned.value = false
  createOpen.value = true
}

watch(formTitle, title => {
  if (!formNameTouched.value) formName.value = slugify(title)
})

async function submitCreate(): Promise<void> {
  const title = formTitle.value.trim()
  const name = formName.value.trim()
  const spaceRef = formSpace.value.trim()
  if (!title) {
    createError.value = 'Title is required.'
    return
  }
  if (!name || !NAME_PATTERN.test(name)) {
    createError.value = 'Slug must use lowercase letters, digits, and single hyphens.'
    return
  }
  if (!spaceRef) {
    createError.value = 'Select or create a space first.'
    return
  }
  creating.value = true
  createError.value = ''
  try {
    const created = await props.api.createPage(
      newDocPage({
        name,
        title,
        spaceRef,
        parentPageRef: formParent.value || undefined,
        summary: formSummary.value.trim(),
        bodyMarkdown: formBody.value,
        state: formState.value,
        pinned: formPinned.value,
      }),
    )
    if (formBody.value.trim()) {
      await props.api.saveRevision(created.metadata.name, {
        title,
        summary: formSummary.value.trim(),
        bodyMarkdown: formBody.value,
        changeNote: 'Initial revision',
      })
    }
    createOpen.value = false
    toast('ok', `Created ${title}`)
    props.go(`pages/${encodeURIComponent(created.metadata.name)}`)
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    creating.value = false
  }
}

async function seedDemo(): Promise<void> {
  seeding.value = true
  loadError.value = ''
  try {
    const demo = buildDemoSeed()
    const existingSpaces = new Set(spaces.value.map(s => s.metadata.name))
    const existingPages = new Set(pages.value.map(p => p.metadata.name))

    for (const s of demo.spaces) {
      if (!existingSpaces.has(s.metadata.name)) {
        await props.api.createSpace(s)
      }
    }
    for (const entry of demo.pages) {
      const pageName = entry.page.metadata.name
      if (existingPages.has(pageName)) continue
      await props.api.createPage(entry.page)
      await props.api.saveRevision(pageName, {
        title: entry.page.spec?.title,
        summary: entry.page.spec?.summary,
        bodyMarkdown: entry.page.spec?.bodyMarkdown ?? '',
        changeNote: 'Initial seeded version',
      })
      for (const rev of entry.followUpRevisions ?? []) {
        await props.api.saveRevision(pageName, {
          title: rev.title ?? entry.page.spec?.title,
          summary: rev.summary ?? entry.page.spec?.summary,
          bodyMarkdown: rev.bodyMarkdown,
          changeNote: rev.changeNote,
        })
      }
      if (entry.publish) {
        await props.api.publishPage(pageName)
      }
      const views = entry.views ?? 1
      for (let i = 0; i < views; i++) {
        await props.api.recordView(pageName, i === 0 ? 'search' : 'console')
      }
    }
    toast('ok', `Seeded ${pluralize(demo.spaces.length, 'space')} and ${pluralize(demo.pages.length, 'page')}.`)
    await refresh()
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    seeding.value = false
  }
}
</script>

<template>
  <section class="wk-header">
    <div class="wk-header-left">
      <h1 class="wk-title">Wiki</h1>
      <p class="wk-subtitle">Searchable team knowledge base with live Markdown preview, TOC, backlinks, and immutable revisions.</p>
    </div>
    <div class="wk-actions">
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="refresh">
        <RefreshCw :size="14" aria-hidden="true" />
        Refresh
      </button>
      <a class="k-btn k-btn--ghost" :href="href('spaces')" @click="go('spaces', $event)">
        <FolderOpen :size="14" aria-hidden="true" />
        Spaces
      </a>
      <button v-if="filteredPages.length" class="k-btn k-btn--ghost" type="button" @click="exportCsv">
        <Download :size="14" aria-hidden="true" />
        CSV
      </button>
      <button class="k-btn k-btn--ghost" type="button" @click="copilotOpen = true">
        <Sparkles :size="14" aria-hidden="true" />
        Copilot
      </button>
      <button v-if="!pages.length" class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemo">
        <Sparkles :size="14" aria-hidden="true" />
        {{ seeding ? 'Seeding…' : 'Seed Demo' }}
      </button>
      <button class="k-btn k-btn--primary" type="button" :disabled="!spaces.length" @click="openCreateModal">
        <FilePlus2 :size="14" aria-hidden="true" />
        New Page
      </button>
    </div>
  </section>

  <!-- Connected Platform & Companion Apps Bar -->
  <ConnectedAppsBar
    :integrations="integrations"
    :runbooks="runbooksDir"
    :loading="integrationsLoading"
    @open-copilot="copilotOpen = true"
  />

  <div v-if="loadError" class="wk-notice wk-notice--danger" role="alert">
    <AlertCircle :size="14" aria-hidden="true" />
    <span>{{ loadError }}</span>
  </div>

  <!-- Instant Full-Text Search Bar -->
  <section class="wk-search-card" aria-label="Full-text wiki search">
    <div class="wk-search-row">
      <div class="wk-search-input-wrap">
        <Search :size="15" class="wk-search-icon" aria-hidden="true" />
        <input
          v-model="searchQuery"
          type="search"
          class="k-input wk-input-raised wk-search-input"
          placeholder="Search titles, summaries, and Markdown bodies (PostgreSQL full-text)…"
          aria-label="Search wiki pages"
          @keydown.enter.prevent="runSearch"
        />
        <button
          v-if="searchQuery"
          class="wk-search-clear"
          type="button"
          aria-label="Clear search"
          @click="clearSearch"
        >
          <X :size="14" aria-hidden="true" />
        </button>
      </div>
      <button class="k-btn k-btn--primary" type="button" :disabled="searchBusy || !searchQuery.trim()" @click="runSearch">
        {{ searchBusy ? 'Searching…' : 'Search' }}
      </button>
    </div>

    <div v-if="searchError" class="wk-notice wk-notice--danger" role="alert">
      <AlertCircle :size="14" aria-hidden="true" />
      <span>{{ searchError }}</span>
    </div>

    <div v-if="searchHits !== null" class="wk-search-results">
      <div class="wk-muted">
        {{ pluralize(searchHits.length, 'result') }} for "{{ searchQuery.trim() }}"
        <span v-if="selectedSpace"> in {{ spaceLabel(selectedSpace) }}</span>
      </div>
      <div v-if="!searchHits.length" class="wk-notice">
        <Search :size="14" aria-hidden="true" />
        <span>No pages matched your query. Try fewer or broader keywords.</span>
      </div>
      <a
        v-for="hit in searchHits"
        :key="hit.pageUID"
        class="wk-search-hit"
        :href="href(`pages/${encodeURIComponent(hit.pageName)}`)"
        @click="go(`pages/${encodeURIComponent(hit.pageName)}`, $event)"
      >
        <div class="wk-search-hit-top">
          <span class="wk-search-hit-title">{{ hit.title || hit.pageName }}</span>
          <span class="wk-muted">
            {{ spaceLabel(hit.spaceRef) }} · v{{ hit.version }} · {{ hit.readingMinutes }} min read
          </span>
        </div>
        <p class="wk-search-snippet" v-html="sanitizeSnippet(hit.snippet)" />
      </a>
    </div>
  </section>

  <!-- 4 KPI Cards -->
  <section class="wk-kpi-grid" aria-label="Wiki metrics">
    <div class="wk-kpi-card">
      <div class="wk-kpi-head">
        <span class="k-eyebrow">Published Pages</span>
        <BookOpen :size="14" aria-hidden="true" />
      </div>
      <span class="k-kpi wk-tabular">{{ publishedCount }}</span>
      <span class="wk-kpi-sub">{{ pluralize(pages.length, 'total page') }}</span>
    </div>
    <div class="wk-kpi-card">
      <div class="wk-kpi-head">
        <span class="k-eyebrow">Spaces</span>
        <FolderOpen :size="14" aria-hidden="true" />
      </div>
      <span class="k-kpi wk-tabular">{{ spaces.length }}</span>
      <span class="wk-kpi-sub">Knowledge sections</span>
    </div>
    <div class="wk-kpi-card">
      <div class="wk-kpi-head">
        <span class="k-eyebrow">Revisions</span>
        <History :size="14" aria-hidden="true" />
      </div>
      <span class="k-kpi wk-tabular">{{ revisionCount }}</span>
      <span class="wk-kpi-sub">Immutable snapshots</span>
    </div>
    <div class="wk-kpi-card">
      <div class="wk-kpi-head">
        <span class="k-eyebrow">Views</span>
        <Eye :size="14" aria-hidden="true" />
      </div>
      <span class="k-kpi wk-tabular">{{ totalViews }}</span>
      <span class="wk-kpi-sub">Console, search &amp; MCP</span>
    </div>
  </section>

  <!-- Space Filter Pills + View Switcher -->
  <div v-if="spaces.length" class="wk-toolbar-row">
    <div class="wk-pill-row" role="tablist" aria-label="Filter by space">
      <button
        class="wk-pill"
        :class="{ 'wk-pill--active': selectedSpace === '' }"
        type="button"
        @click="selectedSpace = ''"
      >
        All spaces
        <span class="wk-pill-count">{{ pages.length }}</span>
      </button>
      <button
        v-for="s in spaces"
        :key="s.metadata.name"
        class="wk-pill"
        :class="{ 'wk-pill--active': selectedSpace === s.metadata.name }"
        type="button"
        @click="selectedSpace = s.metadata.name"
      >
        {{ s.spec?.displayName || s.metadata.name }}
        <span class="wk-pill-count">{{ countPagesInSpace(s.metadata.name) }}</span>
      </button>
    </div>

    <div class="wk-view-switch" role="group" aria-label="Workspace view mode">
      <button
        type="button"
        class="wk-view-btn"
        :class="{ 'wk-view-btn--active': viewMode === 'workbench' }"
        @click="viewMode = 'workbench'"
      >
        <BookOpen :size="13" aria-hidden="true" />
        Reader
      </button>
      <button
        type="button"
        class="wk-view-btn"
        :class="{ 'wk-view-btn--active': viewMode === 'directory' }"
        @click="viewMode = 'directory'"
      >
        <Table2 :size="13" aria-hidden="true" />
        Directory
      </button>
    </div>
  </div>

  <!-- Empty state -->
  <div v-if="!loading && !spaces.length && !pages.length" class="k-card">
    <div class="wk-empty">
      <BookOpen :size="28" aria-hidden="true" />
      <h2 class="wk-empty-title">Your workspace wiki is empty</h2>
      <p class="wk-subtitle">Seed 3 spaces and 6 sample docs with multi-version history, or create your first space.</p>
      <div class="wk-actions">
        <button class="k-btn k-btn--primary" type="button" :disabled="seeding" @click="seedDemo">
          <Sparkles :size="14" aria-hidden="true" />
          {{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}
        </button>
        <a class="k-btn k-btn--ghost" :href="href('spaces')" @click="go('spaces', $event)">
          <FolderOpen :size="14" aria-hidden="true" />
          Manage Spaces
        </a>
      </div>
    </div>
  </div>

  <!-- Crisp 2-Pane Space Tree + Live Markdown Preview/Editor with TOC & Backlinks -->
  <div v-else class="wk-two-pane">
    <aside class="k-card wk-tree-rail" aria-label="Space page tree">
      <div class="wk-card-header">
        <h2 class="wk-card-title">
          <FolderOpen :size="14" aria-hidden="true" />
          Space Tree
        </h2>
        <button class="k-btn k-btn--text" type="button" :disabled="!spaces.length" @click="openCreateModal">
          <FilePlus2 :size="13" aria-hidden="true" />
          Add
        </button>
      </div>
      <div class="wk-card-body wk-card-body--compact">
        <div v-if="!spaceGroups.length" class="wk-muted">No spaces yet.</div>
        <div v-for="group in spaceGroups" :key="group.name" class="wk-tree-space">
          <button
            class="wk-tree-space-btn"
            type="button"
            @click="toggleSpaceCollapse(group.name)"
          >
            <span class="wk-tree-space-label">
              <ChevronRight v-if="collapsedSpaces[group.name]" :size="12" aria-hidden="true" />
              <ChevronDown v-else :size="12" aria-hidden="true" />
              {{ group.label }}
            </span>
            <span class="wk-pill-count">{{ group.count }}</span>
          </button>
          <template v-if="!collapsedSpaces[group.name]">
            <PageTreeBranch
              v-if="group.tree.length"
              :nodes="group.tree"
              :active-name="viewMode === 'workbench' ? activePage?.metadata.name : undefined"
              :href="href"
              :go="go"
              @select="selectPage"
            />
            <div v-else class="wk-muted" style="padding: 4px 8px;">No pages yet</div>
          </template>
        </div>
      </div>
    </aside>

    <!-- RIGHT PANE: Workbench (Live Reader/Editor + TOC & Backlinks) -->
    <div v-if="viewMode === 'workbench'" class="wk-main-col">
      <section v-if="activePage" class="k-card wk-workbench-card">
        <div class="wk-card-header wk-workbench-header">
          <div class="wk-workbench-title-block">
            <div class="wk-workbench-eyebrow">
              <span class="k-badge">{{ spaceLabel(activePage.spec?.spaceRef) }}</span>
              <StatusBadge :status="pageStateLabel(activePage)" :tone="pageStateTone(activePage)" />
              <span class="k-badge wk-tabular">v{{ activePage.status?.currentVersion || 0 }}</span>
              <span class="wk-muted wk-tabular">{{ estimateReadingMinutes(activeMarkdown) }}m read</span>
            </div>
            <h2 class="wk-workbench-title">
              <Pin v-if="activePage.spec?.pinned" :size="14" aria-hidden="true" />
              {{ activePage.spec?.title || activePage.metadata.name }}
            </h2>
          </div>
          <div class="wk-workbench-actions">
            <button
              v-if="!inlineEditing"
              class="k-btn k-btn--primary"
              type="button"
              @click="startInlineEdit"
            >
              <Pencil :size="13" aria-hidden="true" />
              Edit
            </button>
            <button
              class="k-btn k-btn--ghost"
              type="button"
              @click="exportOpen = true"
            >
              <UploadCloud :size="13" aria-hidden="true" />
              Worksuite
            </button>
            <button
              class="k-btn k-btn--ghost"
              type="button"
              title="Copy Markdown"
              aria-label="Copy Markdown"
              @click="copyActiveMarkdown"
            >
              <Copy :size="13" aria-hidden="true" />
            </button>
            <button
              class="k-btn k-btn--ghost"
              type="button"
              title="Download Markdown"
              aria-label="Download Markdown"
              @click="downloadActiveMarkdown"
            >
              <Download :size="13" aria-hidden="true" />
            </button>
            <a
              class="k-btn k-btn--ghost"
              :href="href(`pages/${encodeURIComponent(activePage.metadata.name)}`)"
              @click="go(`pages/${encodeURIComponent(activePage.metadata.name)}`, $event)"
            >
              <ExternalLink :size="13" aria-hidden="true" />
              Full Page
            </a>
          </div>
        </div>

        <div class="wk-workbench-body">
          <div class="wk-workbench-doc">
            <div v-if="editError" class="wk-notice wk-notice--danger" role="alert">
              <AlertCircle :size="14" aria-hidden="true" />
              <span>{{ editError }}</span>
            </div>

            <template v-if="inlineEditing">
              <div class="wk-editor-wrap">
                <div class="wk-field-row">
                  <label class="wk-field">
                    <span class="wk-field-label">Title</span>
                    <input v-model="editTitle" class="k-input wk-input-raised" />
                  </label>
                  <label class="wk-field">
                    <span class="wk-field-label">Summary</span>
                    <input v-model="editSummary" class="k-input wk-input-raised" />
                  </label>
                </div>
                <div class="wk-editor-grid wk-editor-grid--split">
                  <label class="wk-field">
                    <span class="wk-field-label">Markdown</span>
                    <textarea v-model="editBody" class="k-input wk-input-raised wk-editor-textarea wk-editor-textarea--compact" />
                  </label>
                  <div class="wk-field">
                    <span class="wk-field-label">Live Preview</span>
                    <div class="wk-preview-pane wk-preview-pane--compact wk-article" v-html="renderedActiveHtml" />
                  </div>
                </div>
                <div class="wk-editor-footer">
                  <input
                    v-model="editNote"
                    class="k-input wk-input-raised"
                    style="flex: 1; min-width: 160px;"
                    placeholder="Change note for new revision"
                    aria-label="Revision change note"
                  />
                  <button class="k-btn k-btn--ghost" type="button" :disabled="editBusy" @click="cancelInlineEdit">
                    Cancel
                  </button>
                  <button class="k-btn k-btn--primary" type="button" :disabled="editBusy" @click="saveInlineRevision">
                    <Save :size="13" aria-hidden="true" />
                    {{ editBusy ? 'Saving…' : 'Save Revision' }}
                  </button>
                </div>
              </div>
            </template>

            <template v-else>
              <p v-if="activePage.spec?.summary" class="wk-doc-lead">{{ activePage.spec.summary }}</p>
              <div
                v-if="activePage.spec?.bodyMarkdown?.trim()"
                class="wk-article"
                @click="handlePreviewClick"
                v-html="renderedActiveHtml"
              />
              <div v-else class="wk-empty">
                <FileText :size="22" aria-hidden="true" />
                <p class="wk-subtitle">This page has no content yet.</p>
                <button class="k-btn k-btn--primary" type="button" @click="startInlineEdit">
                  <Pencil :size="13" aria-hidden="true" />
                  Start Writing
                </button>
              </div>
            </template>
          </div>

          <!-- Compact Context Strip: TOC, Backlinks, Outgoing Links, Correlated Runbooks -->
          <div class="wk-workbench-context">
            <div v-if="activeHeadings.length" class="wk-ctx-block">
              <div class="wk-ctx-heading">
                <ListTree :size="12" aria-hidden="true" />
                On this page
              </div>
              <ul class="wk-toc-list">
                <li
                  v-for="h in activeHeadings"
                  :key="h.id"
                  :style="{ paddingLeft: `${Math.max(0, h.level - 1) * 10}px` }"
                >
                  <button type="button" class="wk-toc-btn" @click="jumpToHeading(h.id)">
                    {{ h.text }}
                  </button>
                </li>
              </ul>
            </div>

            <div class="wk-ctx-block">
              <div class="wk-ctx-heading">
                <Link2 :size="12" aria-hidden="true" />
                Backlinks ({{ activeBacklinks.length }})
              </div>
              <ul v-if="activeBacklinks.length" class="wk-link-list">
                <li v-for="b in activeBacklinks" :key="b.metadata.name">
                  <button type="button" class="wk-toc-btn" @click="selectPage(b.metadata.name)">
                    {{ b.spec?.title || b.metadata.name }}
                  </button>
                </li>
              </ul>
              <span v-else class="wk-muted">No incoming links yet.</span>
            </div>

            <div v-if="activeOutgoingLinks.length" class="wk-ctx-block">
              <div class="wk-ctx-heading">
                <Link2 :size="12" aria-hidden="true" />
                Links ({{ activeOutgoingLinks.length }})
              </div>
              <ul class="wk-link-list">
                <li v-for="target in activeOutgoingLinks" :key="target">
                  <button
                    type="button"
                    class="wk-toc-btn"
                    @click="pages.some(p => p.metadata.name === target) ? selectPage(target) : go(`pages/${encodeURIComponent(target)}`)"
                  >
                    {{ target }}
                  </button>
                </li>
              </ul>
            </div>

            <div v-if="runbooksDir?.available" class="wk-ctx-block">
              <div class="wk-ctx-heading">
                <BookCheck :size="12" aria-hidden="true" />
                Related Runbooks
              </div>
              <ul v-if="activeRunbooks.length" class="wk-link-list">
                <li v-for="rb in activeRunbooks" :key="rb.name" class="wk-rb-mini">
                  <span class="wk-rb-mini-title">{{ rb.title }}</span>
                  <span v-if="rb.severity" class="wk-sky-badge">{{ rb.severity }}</span>
                </li>
              </ul>
              <span v-else class="wk-muted">No matching runbooks.</span>
            </div>
          </div>
        </div>
      </section>

      <div v-else class="k-card">
        <div class="wk-empty">
          <FileText :size="24" aria-hidden="true" />
          <p class="wk-subtitle">Select a page from the Space Tree or create a new page.</p>
        </div>
      </div>

      <!-- Recent Edits -->
      <section v-if="overview?.recentEdits?.length" class="k-card">
        <div class="wk-card-header">
          <h2 class="wk-card-title">
            <Clock :size="14" aria-hidden="true" />
            Recent Edits
          </h2>
          <span class="wk-muted">{{ pluralize(overview.recentEdits.length, 'revision') }}</span>
        </div>
        <div class="wk-recent-list">
          <a
            v-for="rev in overview.recentEdits.slice(0, 6)"
            :key="rev.id"
            class="wk-recent-item"
            :href="href(`pages/${encodeURIComponent(rev.pageName)}`)"
            @click="go(`pages/${encodeURIComponent(rev.pageName)}`, $event)"
          >
            <div class="wk-recent-main">
              <span class="wk-recent-title">{{ rev.title || rev.pageName }}</span>
              <span class="wk-recent-meta">
                {{ rev.changeNote || 'Updated page' }} · {{ rev.editor || 'unknown' }}
              </span>
            </div>
            <div class="wk-actions">
              <span class="k-badge wk-tabular">v{{ rev.version }}</span>
              <span class="wk-muted">{{ formatDate(rev.createdAt) }}</span>
            </div>
          </a>
        </div>
      </section>
    </div>

    <!-- RIGHT PANE: Full Directory Table -->
    <div v-else class="wk-main-col">
      <section class="k-card">
        <div class="wk-card-header">
          <h2 class="wk-card-title">
            <FileText :size="14" aria-hidden="true" />
            Page Directory
          </h2>
          <span class="wk-muted">{{ pluralize(filteredPages.length, 'page') }}</span>
        </div>
        <div class="wk-table-wrap">
          <table class="k-table">
            <thead>
              <tr>
                <th>Page</th>
                <th>Space</th>
                <th>State</th>
                <th class="wk-num">Ver</th>
                <th class="wk-num">Read</th>
                <th class="wk-num">Views</th>
                <th>Updated</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!filteredPages.length">
                <td colspan="7" class="wk-muted" style="text-align: center; padding: 20px;">
                  No pages in this view.
                </td>
              </tr>
              <tr v-for="p in filteredPages" :key="p.metadata.name">
                <td>
                  <div class="wk-cell-title">
                    <span class="wk-cell-title-row">
                      <Pin v-if="p.spec?.pinned" :size="12" aria-hidden="true" />
                      <a
                        class="wk-link"
                        :href="href(`pages/${encodeURIComponent(p.metadata.name)}`)"
                        @click="go(`pages/${encodeURIComponent(p.metadata.name)}`, $event)"
                      >
                        {{ p.spec?.title || p.metadata.name }}
                      </a>
                    </span>
                    <span v-if="p.spec?.summary" class="wk-muted">{{ p.spec.summary }}</span>
                  </div>
                </td>
                <td>
                  <span class="k-badge">{{ spaceLabel(p.spec?.spaceRef) }}</span>
                </td>
                <td>
                  <StatusBadge :status="pageStateLabel(p)" :tone="pageStateTone(p)" />
                </td>
                <td class="wk-num">v{{ p.status?.currentVersion || 0 }}</td>
                <td class="wk-num">{{ estimateReadingMinutes(p.spec?.bodyMarkdown) }}m</td>
                <td class="wk-num">{{ p.status?.viewCount ?? 0 }}</td>
                <td class="wk-muted wk-date">{{ formatDate(p.status?.lastEditedAt || p.metadata.creationTimestamp) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>
  </div>

  <!-- New Page Modal -->
  <ModalDialog
    :open="createOpen"
    title="New Page"
    description="Create a Markdown documentation page inside a space."
    size="lg"
    panel-class="wk-modal-panel"
    :busy="creating"
    @update:open="createOpen = $event"
    @close="createOpen = false"
  >
    <form class="wk-modal-form" @submit.prevent="submitCreate">
      <div v-if="createError" class="wk-notice wk-notice--danger" role="alert">
        <AlertCircle :size="14" aria-hidden="true" />
        <span>{{ createError }}</span>
      </div>
      <div class="wk-field-row">
        <label class="wk-field">
          <span class="wk-field-label">Title</span>
          <input v-model="formTitle" class="k-input wk-input-raised" placeholder="Service Architecture Guide" required />
        </label>
        <label class="wk-field">
          <span class="wk-field-label">Slug (object name)</span>
          <input
            v-model="formName"
            class="k-input wk-input-raised"
            placeholder="service-architecture-guide"
            required
            @input="formNameTouched = true"
          />
        </label>
      </div>
      <div class="wk-field-row">
        <div class="wk-field">
          <span class="wk-field-label">Space</span>
          <FormSelect v-model="formSpace" :options="spaceSelectOptions" placeholder="Select a space" />
        </div>
        <div class="wk-field">
          <span class="wk-field-label">Parent Page</span>
          <FormSelect v-model="formParent" :options="parentSelectOptions" placeholder="None (top-level page)" />
        </div>
      </div>
      <div class="wk-field-row">
        <label class="wk-field">
          <span class="wk-field-label">Summary</span>
          <input v-model="formSummary" class="k-input wk-input-raised" placeholder="Short description for search results" />
        </label>
        <div class="wk-field">
          <span class="wk-field-label">Initial State</span>
          <FormSelect v-model="formState" :options="stateOptions" />
        </div>
      </div>
      <label class="wk-field">
        <span class="wk-field-label">Markdown Content</span>
        <textarea
          v-model="formBody"
          class="k-input wk-input-raised"
          rows="8"
          placeholder="# Heading&#10;&#10;Use [[other-page]] to link related docs."
        />
      </label>
      <label class="wk-meta-item" style="cursor: pointer;">
        <input v-model="formPinned" type="checkbox" />
        <span class="wk-field-label">Pin to workspace overview</span>
      </label>
      <div class="wk-modal-footer">
        <button class="k-btn k-btn--ghost" type="button" :disabled="creating" @click="createOpen = false">
          Cancel
        </button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="creating">
          {{ creating ? 'Creating…' : 'Create Page' }}
        </button>
      </div>
    </form>
  </ModalDialog>

  <WorksuiteExportModal
    :open="exportOpen"
    :page="activePage"
    :api="api"
    :ctx="ctx"
    @update:open="exportOpen = $event"
    @close="exportOpen = false"
  />

  <KnowledgeCopilotDrawer
    :open="copilotOpen"
    :ctx="ctx"
    :active-page="activePage"
    @close="copilotOpen = false"
  />
</template>
