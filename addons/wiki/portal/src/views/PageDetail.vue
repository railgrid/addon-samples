<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { useToast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  Archive,
  ArrowLeft,
  BookCheck,
  Clock,
  Columns2,
  Copy,
  Download,
  Eye,
  FileText,
  GitCompare,
  Globe,
  History,
  Link2,
  ListTree,
  Pencil,
  Pin,
  PinOff,
  RotateCcw,
  Save,
  Sparkles,
  Trash2,
  UploadCloud,
  X,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import {
  estimateReadingMinutes,
  extractLinks,
  pageStateLabel,
  pageStateTone,
  pluralize,
  type DocPage,
  type Revision,
  type RevisionDiff,
  type Space,
} from '../addon'
import { errorMessage, type WikiAPI } from '../api'
import KnowledgeCopilotDrawer from '../components/KnowledgeCopilotDrawer.vue'
import WorksuiteExportModal from '../components/WorksuiteExportModal.vue'
import type { AssistantEvent, WikiContext } from '../context'
import {
  buildPageMarkdownExport,
  copyTextToClipboard,
  correlateRunbooksForPage,
  downloadTextFile,
  probeRunbooksDirectory,
  publishWikiViewState,
  type RunbooksDirectory,
} from '../lib/railgridIntegrations'
import { extractHeadings, renderWikiMarkdown } from '../markdown'

const props = defineProps<{
  api: WikiAPI
  ctx: WikiContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()

const { toast } = useToast({ source: 'wiki' })
const loading = ref(true)
const error = ref('')
const busy = ref(false)

const page = ref<DocPage | null>(null)
const allPages = ref<DocPage[]>([])
const spaces = ref<Space[]>([])
const revisions = ref<Revision[]>([])
const viewCount = ref(0)
const runbooksDir = ref<RunbooksDirectory | null>(null)

const activeTab = ref<'article' | 'history'>('article')
const editing = ref(false)
const splitPreview = ref(true)
const exportOpen = ref(false)
const copilotOpen = ref(false)

const editTitle = ref('')
const editSummary = ref('')
const editBody = ref('')
const changeNote = ref('')

const compareA = ref('')
const compareB = ref('')
const diffBusy = ref(false)
const diffError = ref('')
const diff = ref<RevisionDiff | null>(null)

async function loadPage(recordVisit = false): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const [p, list, spaceList, revResp] = await Promise.all([
      props.api.getPage(props.name),
      props.api.listPages().catch(() => []),
      props.api.listSpaces().catch(() => []),
      props.api.revisions(props.name, { limit: 100 }).catch(() => ({ page: props.name, pageUID: '', revisions: [] })),
    ])
    page.value = p
    allPages.value = list
    spaces.value = spaceList
    revisions.value = revResp.revisions
    viewCount.value = p.status?.viewCount ?? 0

    publishWikiViewState(props.ctx, 'detail', { pageName: p.metadata.name, spaceRef: p.spec?.spaceRef })

    if (revResp.revisions.length >= 2) {
      compareB.value = String(revResp.revisions[0].version)
      compareA.value = String(revResp.revisions[1].version)
    } else if (revResp.revisions.length === 1) {
      compareB.value = String(revResp.revisions[0].version)
      compareA.value = String(revResp.revisions[0].version)
    }

    if (recordVisit) {
      props.api
        .recordView(props.name, 'console')
        .then(res => {
          viewCount.value = res.viewCount
        })
        .catch(() => {
          // View tracking is non-blocking.
        })
    }
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }

  probeRunbooksDirectory(props.ctx)
    .then(rb => {
      runbooksDir.value = rb
    })
    .catch(() => {
      runbooksDir.value = null
    })
}

onMounted(() => {
  void loadPage(true)
})

watch(
  () => props.cited,
  c => {
    if (c && c.type === 'resource' && c.resource === 'docpages' && c.name === props.name) {
      void loadPage(false)
    }
  },
)

const renderedHtml = computed(() => renderWikiMarkdown(page.value?.spec?.bodyMarkdown))
const livePreviewHtml = computed(() => renderWikiMarkdown(editBody.value))
const headings = computed(() => extractHeadings(editing.value ? editBody.value : page.value?.spec?.bodyMarkdown))
const readingMinutes = computed(() => estimateReadingMinutes(page.value?.spec?.bodyMarkdown))
const currentVersion = computed(() => revisions.value[0]?.version ?? page.value?.status?.currentVersion ?? 0)

const spaceLabel = computed(() => {
  const refName = page.value?.spec?.spaceRef
  if (!refName) return '—'
  return spaces.value.find(s => s.metadata.name === refName)?.spec?.displayName || refName
})

const outgoingLinks = computed(() => extractLinks(page.value?.spec?.bodyMarkdown))

const backlinks = computed(() => {
  const me = props.name.toLowerCase()
  return allPages.value.filter(other => {
    if (other.metadata.name === props.name) return false
    return extractLinks(other.spec?.bodyMarkdown).some(l => l.toLowerCase() === me)
  })
})

const relatedRunbooks = computed(() => correlateRunbooksForPage(page.value, runbooksDir.value?.runbooks ?? []))

const versionOptions = computed(() =>
  revisions.value.map(r => ({
    value: String(r.version),
    label: `v${r.version} — ${r.changeNote || 'Edit'} (${r.editor || 'unknown'})`,
  })),
)

function jumpToHeading(id: string): void {
  const el = document.getElementById(id)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

function handleArticleClick(event: MouseEvent): void {
  const target = (event.target as HTMLElement | null)?.closest('a[data-wiki-link]') as HTMLAnchorElement | null
  if (!target) return
  const linkName = target.getAttribute('data-wiki-link')
  if (!linkName) return
  event.preventDefault()
  props.go(`pages/${encodeURIComponent(linkName)}`)
}

function startEdit(): void {
  if (!page.value) return
  editTitle.value = page.value.spec?.title ?? ''
  editSummary.value = page.value.spec?.summary ?? ''
  editBody.value = page.value.spec?.bodyMarkdown ?? ''
  changeNote.value = ''
  activeTab.value = 'article'
  editing.value = true
  publishWikiViewState(props.ctx, 'edit', { pageName: page.value.metadata.name, spaceRef: page.value.spec?.spaceRef })
}

function cancelEdit(): void {
  editing.value = false
  if (page.value) {
    publishWikiViewState(props.ctx, 'detail', { pageName: page.value.metadata.name, spaceRef: page.value.spec?.spaceRef })
  }
}

async function saveRevision(): Promise<void> {
  if (!page.value) return
  busy.value = true
  error.value = ''
  try {
    const res = await props.api.saveRevision(props.name, {
      title: editTitle.value.trim() || page.value.spec?.title,
      summary: editSummary.value.trim(),
      bodyMarkdown: editBody.value,
      changeNote: changeNote.value.trim() || 'Updated page content',
    })
    page.value = res.page
    editing.value = false
    toast('ok', `Saved immutable version v${res.revision.version}.`)
    await loadRevisionsOnly()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function copyMarkdown(): Promise<void> {
  if (!page.value) return
  const ok = await copyTextToClipboard(buildPageMarkdownExport(page.value))
  toast(ok ? 'ok' : 'error', ok ? 'Copied Markdown to clipboard.' : 'Clipboard copy failed.')
}

function downloadMarkdown(): void {
  if (!page.value) return
  const filename = `${page.value.metadata.name}.md`
  downloadTextFile(filename, buildPageMarkdownExport(page.value), 'text/markdown;charset=utf-8')
  toast('ok', `Downloaded ${filename}`)
}

async function loadRevisionsOnly(): Promise<void> {
  const revResp = await props.api.revisions(props.name, { limit: 100 })
  revisions.value = revResp.revisions
  if (revResp.revisions.length >= 2) {
    compareB.value = String(revResp.revisions[0].version)
    compareA.value = String(revResp.revisions[1].version)
  } else if (revResp.revisions.length === 1) {
    compareB.value = String(revResp.revisions[0].version)
    compareA.value = String(revResp.revisions[0].version)
  }
}

async function loadDiff(): Promise<void> {
  const vA = Number(compareA.value)
  const vB = Number(compareB.value)
  if (!vA || !vB) return
  diffBusy.value = true
  diffError.value = ''
  try {
    const res = await props.api.revisions(props.name, { versionA: vA, versionB: vB, limit: 100 })
    revisions.value = res.revisions
    diff.value = res.diff ?? null
  } catch (err) {
    diffError.value = errorMessage(err)
  } finally {
    diffBusy.value = false
  }
}

async function restoreVersion(version: number): Promise<void> {
  const ok = await confirmDialog({
    title: `Restore v${version}?`,
    message: `Creates a NEW immutable revision copying the title, summary, and body of v${version}. Earlier history is preserved.`,
    confirmLabel: `Restore v${version}`,
  })
  if (!ok) return
  busy.value = true
  error.value = ''
  try {
    const res = await props.api.revertRevision(props.name, version)
    page.value = res.page
    toast('ok', `Created v${res.revision.version} from v${version}.`)
    await loadRevisionsOnly()
    if (activeTab.value === 'history' && revisions.value.length >= 2) {
      void loadDiff()
    }
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function publish(): Promise<void> {
  busy.value = true
  error.value = ''
  try {
    const res = await props.api.publishPage(props.name)
    page.value = res.page
    toast('ok', `${res.page.spec?.title || props.name} is now published.`)
    await loadRevisionsOnly()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function toggleArchive(): Promise<void> {
  if (!page.value) return
  const nextArchived = page.value.spec?.state !== 'archived'
  busy.value = true
  error.value = ''
  try {
    const res = await props.api.archivePage(props.name, nextArchived)
    page.value = res.page
    toast('ok', `${nextArchived ? 'Archived' : 'Restored to draft'}: ${res.page.spec?.title || props.name}`)
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function togglePin(): Promise<void> {
  if (!page.value) return
  busy.value = true
  error.value = ''
  try {
    const nextPinned = !page.value.spec?.pinned
    const updated = await props.api.updatePage({
      ...page.value,
      spec: { ...page.value.spec, pinned: nextPinned },
    })
    page.value = updated
    toast('ok', nextPinned ? 'Page pinned' : 'Page unpinned')
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function deletePage(): Promise<void> {
  if (!page.value) return
  const ok = await confirmDialog({
    title: 'Delete page?',
    message: `Permanently delete "${page.value.spec?.title || props.name}" along with its revisions and view history.`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  busy.value = true
  try {
    await props.api.deletePage(props.name, page.value.metadata.uid)
    toast('ok', 'Page deleted')
    props.go('pages', undefined)
  } catch (err) {
    error.value = errorMessage(err)
    busy.value = false
  }
}

function openHistoryTab(): void {
  activeTab.value = 'history'
  if (revisions.value.length >= 2 && !diff.value) {
    void loadDiff()
  }
}

function formatDateTime(iso: string | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}
</script>

<template>
  <nav class="wk-breadcrumb" aria-label="Breadcrumb">
    <a :href="href('pages')" @click="go('pages', $event)">
      <span class="wk-meta-item">
        <ArrowLeft :size="12" aria-hidden="true" />
        Pages
      </span>
    </a>
    <span aria-hidden="true">/</span>
    <span v-if="page?.spec?.spaceRef">{{ spaceLabel }}</span>
    <span v-if="page?.spec?.spaceRef" aria-hidden="true">/</span>
    <span>{{ page?.spec?.title || name }}</span>
  </nav>

  <div v-if="cited && cited.name === name" class="wk-notice wk-notice--accent">
    <FileText :size="14" aria-hidden="true" />
    <span>Opened from the Workspace Assistant citation.</span>
    <button class="k-btn k-btn--text" type="button" aria-label="Dismiss citation notice" @click="emit('dismiss-cited')">
      <X :size="12" aria-hidden="true" />
    </button>
  </div>

  <div v-if="error" class="wk-notice wk-notice--danger" role="alert">
    <AlertCircle :size="14" aria-hidden="true" />
    <span>{{ error }}</span>
  </div>

  <div v-if="loading" class="k-card">
    <div class="wk-card-body wk-muted">Loading page…</div>
  </div>

  <template v-else-if="page">
    <section class="wk-header">
      <div class="wk-header-left">
        <h1 class="wk-title">{{ page.spec?.title || page.metadata.name }}</h1>
        <p v-if="page.spec?.summary" class="wk-subtitle">{{ page.spec.summary }}</p>
        <div class="wk-meta-strip" style="margin-top: 4px;">
          <StatusBadge :status="pageStateLabel(page)" :tone="pageStateTone(page)" />
          <span class="k-badge wk-tabular">v{{ currentVersion }}</span>
          <span class="wk-meta-item wk-tabular">
            <Clock :size="12" aria-hidden="true" />
            {{ readingMinutes }} min read
          </span>
          <span class="wk-meta-item wk-tabular">
            <Eye :size="12" aria-hidden="true" />
            {{ pluralize(viewCount, 'view') }}
          </span>
          <span class="wk-meta-item wk-tabular">
            <History :size="12" aria-hidden="true" />
            {{ pluralize(revisions.length, 'revision') }}
          </span>
        </div>
      </div>
      <div class="wk-actions">
        <button v-if="!editing" class="k-btn k-btn--primary" type="button" :disabled="busy" @click="startEdit">
          <Pencil :size="14" aria-hidden="true" />
          Edit
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="exportOpen = true">
          <UploadCloud :size="14" aria-hidden="true" />
          Export to Worksuite
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="copilotOpen = true">
          <Sparkles :size="14" aria-hidden="true" />
          Copilot
        </button>
        <button class="k-btn k-btn--ghost" type="button" title="Copy Markdown" aria-label="Copy Markdown" @click="copyMarkdown">
          <Copy :size="14" aria-hidden="true" />
        </button>
        <button class="k-btn k-btn--ghost" type="button" title="Download .md" aria-label="Download Markdown" @click="downloadMarkdown">
          <Download :size="14" aria-hidden="true" />
        </button>
        <button
          v-if="page.spec?.state !== 'published'"
          class="k-btn k-btn--ghost"
          type="button"
          :disabled="busy"
          @click="publish"
        >
          <Globe :size="14" aria-hidden="true" />
          Publish
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="togglePin">
          <PinOff v-if="page.spec?.pinned" :size="14" aria-hidden="true" />
          <Pin v-else :size="14" aria-hidden="true" />
          {{ page.spec?.pinned ? 'Unpin' : 'Pin' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="toggleArchive">
          <Archive :size="14" aria-hidden="true" />
          {{ page.spec?.state === 'archived' ? 'Unarchive' : 'Archive' }}
        </button>
        <button class="k-btn k-btn--danger" type="button" :disabled="busy" aria-label="Delete page" @click="deletePage">
          <Trash2 :size="14" aria-hidden="true" />
          Delete
        </button>
      </div>
    </section>

    <div class="wk-tabs" role="tablist">
      <button
        class="wk-tab"
        :class="{ 'wk-tab--active': activeTab === 'article' }"
        type="button"
        @click="activeTab = 'article'"
      >
        <FileText :size="14" aria-hidden="true" />
        Article
      </button>
      <button
        class="wk-tab"
        :class="{ 'wk-tab--active': activeTab === 'history' }"
        type="button"
        @click="openHistoryTab"
      >
        <History :size="14" aria-hidden="true" />
        History
        <span class="k-badge wk-tabular">{{ revisions.length }}</span>
      </button>
    </div>

    <div class="wk-detail-layout">
      <main class="wk-main-col">
        <!-- Article / Inline Markdown Editor -->
        <template v-if="activeTab === 'article'">
          <section v-if="editing" class="wk-editor-wrap" aria-label="Edit page revision">
            <div class="wk-field-row">
              <label class="wk-field">
                <span class="wk-field-label">Title</span>
                <input v-model="editTitle" class="k-input wk-input-raised" />
              </label>
              <label class="wk-field">
                <span class="wk-field-label">Summary</span>
                <input v-model="editSummary" class="k-input wk-input-raised" placeholder="Concise summary for search results" />
              </label>
            </div>
            <div class="wk-editor-grid" :class="{ 'wk-editor-grid--split': splitPreview }">
              <label class="wk-field">
                <span class="wk-field-label">Markdown</span>
                <textarea v-model="editBody" class="k-input wk-input-raised wk-editor-textarea" />
              </label>
              <div v-if="splitPreview" class="wk-field">
                <span class="wk-field-label">Live Preview</span>
                <div class="wk-preview-pane wk-article" v-html="livePreviewHtml" />
              </div>
            </div>
            <div class="wk-editor-footer">
              <input
                v-model="changeNote"
                class="k-input wk-input-raised"
                style="flex: 1; min-width: 220px;"
                placeholder="Change note (e.g. Updated rollback procedure)"
                aria-label="Revision change note"
              />
              <button class="k-btn k-btn--ghost" type="button" @click="splitPreview = !splitPreview">
                <Columns2 :size="14" aria-hidden="true" />
                {{ splitPreview ? 'Hide Preview' : 'Split Preview' }}
              </button>
              <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="cancelEdit">
                Cancel
              </button>
              <button class="k-btn k-btn--primary" type="button" :disabled="busy" @click="saveRevision">
                <Save :size="14" aria-hidden="true" />
                {{ busy ? 'Saving…' : 'Save Revision' }}
              </button>
            </div>
          </section>

          <article v-else class="k-card">
            <div class="wk-card-body">
              <div
                v-if="page.spec?.bodyMarkdown?.trim()"
                class="wk-article"
                @click="handleArticleClick"
                v-html="renderedHtml"
              />
              <div v-else class="wk-empty">
                <FileText :size="24" aria-hidden="true" />
                <p class="wk-subtitle">This page has no content yet.</p>
                <button class="k-btn k-btn--primary" type="button" @click="startEdit">
                  <Pencil :size="14" aria-hidden="true" />
                  Start Writing
                </button>
              </div>
            </div>
          </article>
        </template>

        <!-- Revisions History & Diff -->
        <template v-else>
          <section v-if="revisions.length >= 2" class="k-card">
            <div class="wk-card-header">
              <h2 class="wk-card-title">
                <GitCompare :size="14" aria-hidden="true" />
                Compare Revisions
              </h2>
              <span v-if="diff" class="wk-muted wk-tabular">
                +{{ diff.added }} added · -{{ diff.removed }} removed · {{ diff.unchanged }} unchanged
              </span>
            </div>
            <div class="wk-card-body" style="display: flex; flex-direction: column; gap: 12px;">
              <div class="wk-diff-controls">
                <div class="wk-field wk-diff-select">
                  <span class="wk-field-label">From (Base)</span>
                  <FormSelect v-model="compareA" :options="versionOptions" />
                </div>
                <div class="wk-field wk-diff-select">
                  <span class="wk-field-label">To (Target)</span>
                  <FormSelect v-model="compareB" :options="versionOptions" />
                </div>
                <button class="k-btn k-btn--primary" type="button" :disabled="diffBusy" @click="loadDiff">
                  <GitCompare :size="14" aria-hidden="true" />
                  {{ diffBusy ? 'Comparing…' : 'Compare' }}
                </button>
              </div>

              <div v-if="diffError" class="wk-notice wk-notice--danger" role="alert">
                <AlertCircle :size="14" aria-hidden="true" />
                <span>{{ diffError }}</span>
              </div>

              <div v-if="diff" class="wk-diff-box" aria-label="Revision line diff">
                <div
                  v-for="(line, idx) in diff.lines"
                  :key="idx"
                  class="wk-diff-line"
                  :class="`wk-diff-line--${line.kind}`"
                >
                  <span aria-hidden="true">{{ line.kind === 'added' ? '+' : line.kind === 'removed' ? '-' : ' ' }}</span>
                  <span>{{ line.text || ' ' }}</span>
                </div>
              </div>
            </div>
          </section>

          <section class="k-card">
            <div class="wk-card-header">
              <h2 class="wk-card-title">
                <History :size="14" aria-hidden="true" />
                Immutable Revision History
              </h2>
              <span class="wk-muted">{{ pluralize(revisions.length, 'version') }}</span>
            </div>
            <div class="wk-table-wrap">
              <table class="k-table">
                <thead>
                  <tr>
                    <th class="wk-num">Ver</th>
                    <th>Change Note</th>
                    <th>Editor</th>
                    <th>Created</th>
                    <th class="wk-num">Action</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-if="!revisions.length">
                    <td colspan="5" class="wk-muted" style="text-align: center; padding: 20px;">
                      No revisions recorded yet.
                    </td>
                  </tr>
                  <tr v-for="(rev, idx) in revisions" :key="rev.id">
                    <td class="wk-num">
                      <span class="k-badge wk-tabular">v{{ rev.version }}</span>
                    </td>
                    <td>{{ rev.changeNote || '—' }}</td>
                    <td class="wk-muted">{{ rev.editor || 'unknown' }}</td>
                    <td class="wk-muted">{{ formatDateTime(rev.createdAt) }}</td>
                    <td class="wk-num">
                      <span v-if="idx === 0" class="k-badge k-badge--success">Latest</span>
                      <button
                        v-else
                        class="k-btn k-btn--ghost"
                        type="button"
                        :disabled="busy"
                        @click="restoreVersion(rev.version)"
                      >
                        <RotateCcw :size="13" aria-hidden="true" />
                        Restore
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </section>
        </template>
      </main>

      <!-- Metadata, TOC, Runbooks & Links Sidebar -->
      <aside class="wk-main-col" aria-label="Page context sidebar">
        <section v-if="activeTab === 'article' && headings.length" class="k-card">
          <div class="wk-card-header">
            <h2 class="wk-card-title">
              <ListTree :size="14" aria-hidden="true" />
              Table of Contents
            </h2>
          </div>
          <div class="wk-card-body wk-card-body--compact">
            <ul class="wk-toc-list">
              <li
                v-for="h in headings"
                :key="h.id"
                :style="{ paddingLeft: `${Math.max(0, h.level - 1) * 10}px` }"
              >
                <button type="button" class="wk-toc-btn" @click="jumpToHeading(h.id)">
                  {{ h.text }}
                </button>
              </li>
            </ul>
          </div>
        </section>

        <section class="k-card">
          <div class="wk-card-header">
            <h2 class="wk-card-title">Details</h2>
          </div>
          <div class="wk-card-body">
            <dl class="wk-facts">
              <dt>Space</dt>
              <dd>
                <a
                  v-if="page.spec?.spaceRef"
                  class="wk-link"
                  :href="href(`spaces/${encodeURIComponent(page.spec.spaceRef)}`)"
                  @click="go(`spaces/${encodeURIComponent(page.spec.spaceRef)}`, $event)"
                >
                  {{ spaceLabel }}
                </a>
                <span v-else>—</span>
              </dd>
              <dt>Parent</dt>
              <dd>
                <a
                  v-if="page.spec?.parentPageRef"
                  class="wk-link"
                  :href="href(`pages/${encodeURIComponent(page.spec.parentPageRef)}`)"
                  @click="go(`pages/${encodeURIComponent(page.spec.parentPageRef)}`, $event)"
                >
                  {{ page.spec.parentPageRef }}
                </a>
                <span v-else class="wk-muted">Top-level</span>
              </dd>
              <dt>Author</dt>
              <dd>{{ page.spec?.author || '—' }}</dd>
              <dt>Last Editor</dt>
              <dd>{{ page.status?.lastEditedBy || '—' }}</dd>
              <dt>Last Edited</dt>
              <dd>{{ formatDateTime(page.status?.lastEditedAt) }}</dd>
              <dt>Published</dt>
              <dd>{{ formatDateTime(page.spec?.lastPublishedAt) }}</dd>
            </dl>
            <div v-if="page.spec?.tags?.length" style="margin-top: 12px;">
              <div class="wk-field-label" style="margin-bottom: 6px;">Tags</div>
              <div class="wk-tag-list">
                <span v-for="tag in page.spec.tags" :key="tag" class="k-badge">{{ tag }}</span>
              </div>
            </div>
          </div>
        </section>

        <section v-if="runbooksDir?.available" class="k-card">
          <div class="wk-card-header">
            <h2 class="wk-card-title">
              <BookCheck :size="14" aria-hidden="true" />
              Correlated Runbooks
            </h2>
            <span class="wk-sky-badge">{{ relatedRunbooks.length }}</span>
          </div>
          <div class="wk-card-body wk-card-body--compact">
            <ul v-if="relatedRunbooks.length" class="wk-link-list">
              <li v-for="rb in relatedRunbooks" :key="rb.name" class="wk-rb-card">
                <div class="wk-rb-card-top">
                  <strong class="wk-rb-mini-title">{{ rb.title }}</strong>
                  <span v-if="rb.severity" class="wk-sky-badge">{{ rb.severity }}</span>
                </div>
                <span class="wk-muted">{{ rb.service || 'general' }} · {{ pluralize(rb.stepCount, 'step') }}</span>
              </li>
            </ul>
            <p v-else class="wk-muted" style="margin: 0;">No operational runbooks match this page.</p>
          </div>
        </section>

        <section v-if="outgoingLinks.length" class="k-card">
          <div class="wk-card-header">
            <h2 class="wk-card-title">
              <Link2 :size="14" aria-hidden="true" />
              Linked Pages
            </h2>
          </div>
          <div class="wk-card-body wk-card-body--compact">
            <ul class="wk-link-list">
              <li v-for="target in outgoingLinks" :key="target">
                <a
                  class="wk-tree-link"
                  :href="href(`pages/${encodeURIComponent(target)}`)"
                  @click="go(`pages/${encodeURIComponent(target)}`, $event)"
                >
                  <FileText :size="12" aria-hidden="true" />
                  <span class="wk-tree-link-text">{{ target }}</span>
                </a>
              </li>
            </ul>
          </div>
        </section>

        <section v-if="backlinks.length" class="k-card">
          <div class="wk-card-header">
            <h2 class="wk-card-title">
              <Link2 :size="14" aria-hidden="true" />
              Backlinks
            </h2>
            <span class="wk-muted">{{ backlinks.length }}</span>
          </div>
          <div class="wk-card-body wk-card-body--compact">
            <ul class="wk-link-list">
              <li v-for="b in backlinks" :key="b.metadata.name">
                <a
                  class="wk-tree-link"
                  :href="href(`pages/${encodeURIComponent(b.metadata.name)}`)"
                  @click="go(`pages/${encodeURIComponent(b.metadata.name)}`, $event)"
                >
                  <FileText :size="12" aria-hidden="true" />
                  <span class="wk-tree-link-text">{{ b.spec?.title || b.metadata.name }}</span>
                </a>
              </li>
            </ul>
          </div>
        </section>
      </aside>
    </div>
  </template>

  <WorksuiteExportModal
    :open="exportOpen"
    :page="page"
    :api="api"
    :ctx="ctx"
    @update:open="exportOpen = $event"
    @close="exportOpen = false"
  />

  <KnowledgeCopilotDrawer
    :open="copilotOpen"
    :ctx="ctx"
    :active-page="page"
    @close="copilotOpen = false"
  />
</template>
