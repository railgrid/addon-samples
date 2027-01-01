<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertCircle,
  BarChart3,
  Check,
  Copy,
  Database,
  ExternalLink,
  Link2,
  MousePointerClick,
  Pin,
  Plus,
  Search,
  Sparkles,
  Zap,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import {
  isSafeHttpUrl,
  linkStatus,
  newShortLink,
  normalizeSlug,
  SLUG_PATTERN,
  type LinkCollection,
  type OverviewResponse,
  type ResolveResponse,
  type ShortLink,
} from '../addon'
import { EndpointError, errorMessage, type GoLinksAPI } from '../api'
import { canAskAssistant, type GoLinksContext } from '../context'
import { formatCount, parseTags, pluralize, truncateUrl } from '../format'
import { seedDemoWorkspace } from '../seed'

const props = defineProps<{
  api: GoLinksAPI
  ctx: GoLinksContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const links = ref<ShortLink[]>([])
const collections = ref<LinkCollection[]>([])
const overview = ref<OverviewResponse | null>(null)
const loading = ref(true)
const error = ref('')
const seeding = ref(false)
const busyLink = ref('')
const copiedKey = ref('')

// Filters
const searchQuery = ref('')
const collectionFilter = ref('')
const statusFilter = ref('all')

// Instant go/<slug> Omnibox
const omniboxInput = ref('')
const omniboxLoading = ref(false)
const omniboxResult = ref<ResolveResponse | null>(null)
const omniboxError = ref('')
const omniboxStatus = ref<number | null>(null)
let omniboxTimer: number | undefined

// New Short Link modal
const showCreateModal = ref(false)
const creating = ref(false)
const formSlug = ref('')
const formTargetURL = ref('')
const formTitle = ref('')
const formDescription = ref('')
const formCollection = ref('')
const formOwner = ref('')
const formTags = ref('')
const formExpiresAt = ref('')
const formPinned = ref(false)
const formError = ref('')

async function load(): Promise<void> {
  error.value = ''
  try {
    const [linkList, colList, ov] = await Promise.all([
      props.api.listLinks(),
      props.api.listCollections(),
      props.api.overview(),
    ])
    links.value = linkList
    collections.value = colList
    overview.value = ov
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchLinks(), props.api.watchCollections()] }), () => { void load() })

// Instant debounced lookup via /resolve
watch(omniboxInput, raw => {
  if (omniboxTimer) window.clearTimeout(omniboxTimer)
  const slug = normalizeSlug(raw)
  omniboxResult.value = null
  omniboxError.value = ''
  omniboxStatus.value = null
  if (!slug) {
    omniboxLoading.value = false
    return
  }
  omniboxLoading.value = true
  omniboxTimer = window.setTimeout(() => {
    void resolveNow(slug)
  }, 180)
})

async function resolveNow(rawSlug?: string): Promise<void> {
  const slug = normalizeSlug(rawSlug ?? omniboxInput.value)
  if (!slug) return
  omniboxLoading.value = true
  omniboxError.value = ''
  omniboxStatus.value = null
  try {
    omniboxResult.value = await props.api.resolve(slug)
  } catch (err) {
    omniboxResult.value = null
    omniboxStatus.value = err instanceof EndpointError ? err.status : null
    omniboxError.value = errorMessage(err)
  } finally {
    omniboxLoading.value = false
  }
}

function submitOmnibox(): void {
  if (omniboxTimer) window.clearTimeout(omniboxTimer)
  void resolveNow()
}

function copyText(key: string, value: string, label: string): void {
  void navigator.clipboard?.writeText(value).then(() => {
    copiedKey.value = key
    toast('info', `Copied ${label}.`)
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = ''
    }, 1500)
  })
}

async function visitLink(name: string, slug: string, targetURL: string, source: 'console' | 'redirect' = 'redirect'): Promise<void> {
  if (!isSafeHttpUrl(targetURL)) {
    toast('error', `Blocked unsafe destination URL for go/${slug}.`)
    return
  }
  busyLink.value = name
  try {
    const res = await props.api.recordClick(name, {
      source,
      referrer: window.location.hostname || 'console',
    })
    toast('info', `Recorded click on go/${slug} (${pluralize(res.clickCount, 'click')}).`)
    window.open(res.targetURL, '_blank', 'noopener,noreferrer')
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    busyLink.value = ''
  }
}

const collectionNames = computed(() => {
  const map = new Map<string, string>()
  for (const col of collections.value) {
    map.set(col.metadata.name, col.spec?.displayName || col.metadata.name)
  }
  return map
})

const collectionFilterOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'All collections' },
  { value: '__none__', label: 'Uncategorized' },
  ...collections.value.map(c => ({
    value: c.metadata.name,
    label: c.spec?.displayName || c.metadata.name,
  })),
])

const collectionModalOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'None (uncategorized)' },
  ...collections.value.map(c => ({
    value: c.metadata.name,
    label: c.spec?.displayName || c.metadata.name,
  })),
])

const statusFilterOptions: FormSelectOption[] = [
  { value: 'all', label: 'All statuses' },
  { value: 'active', label: 'Active' },
  { value: 'pinned', label: 'Pinned' },
  { value: 'archived', label: 'Archived' },
  { value: 'expired', label: 'Expired' },
]

const overviewStatsByName = computed(() => {
  const map = new Map<string, { clickCount: number; uniqueActors: number }>()
  for (const item of overview.value?.topLinks ?? []) {
    map.set(item.name, { clickCount: item.clickCount, uniqueActors: item.uniqueActors })
  }
  return map
})

function linkClicks(link: ShortLink): number {
  return link.status?.clickCount ?? overviewStatsByName.value.get(link.metadata.name)?.clickCount ?? 0
}

function linkActors(link: ShortLink): number {
  return link.status?.uniqueActors ?? overviewStatsByName.value.get(link.metadata.name)?.uniqueActors ?? 0
}

const filteredLinks = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return links.value
    .filter(link => {
      const state = linkStatus(link)
      if (statusFilter.value === 'active' && state !== 'active') return false
      if (statusFilter.value === 'archived' && state !== 'archived') return false
      if (statusFilter.value === 'expired' && state !== 'expired') return false
      if (statusFilter.value === 'pinned' && !link.spec?.pinned) return false
      if (collectionFilter.value === '__none__' && link.spec?.collectionRef) return false
      if (collectionFilter.value && collectionFilter.value !== '__none__' && link.spec?.collectionRef !== collectionFilter.value) {
        return false
      }
      if (!q) return true
      const hay = [
        link.metadata.name,
        link.spec?.slug,
        link.spec?.title,
        link.spec?.targetURL,
        link.spec?.description,
        link.spec?.owner,
        ...(link.spec?.tags ?? []),
      ]
        .filter(Boolean)
        .join(' ')
        .toLowerCase()
      return hay.includes(q)
    })
    .sort((a, b) => {
      const pinDiff = Number(Boolean(b.spec?.pinned)) - Number(Boolean(a.spec?.pinned))
      if (pinDiff !== 0) return pinDiff
      const clickDiff = linkClicks(b) - linkClicks(a)
      if (clickDiff !== 0) return clickDiff
      return (a.spec?.slug ?? a.metadata.name).localeCompare(b.spec?.slug ?? b.metadata.name)
    })
})

const pinnedLinks = computed(() => overview.value?.pinnedLinks ?? [])

function openCreateModal(prefillSlug = ''): void {
  formSlug.value = normalizeSlug(prefillSlug)
  formTargetURL.value = ''
  formTitle.value = ''
  formDescription.value = ''
  formCollection.value = ''
  formOwner.value = ''
  formTags.value = ''
  formExpiresAt.value = ''
  formPinned.value = false
  formError.value = ''
  showCreateModal.value = true
}

async function submitCreateLink(): Promise<void> {
  formError.value = ''
  const slug = normalizeSlug(formSlug.value)
  if (!slug || !SLUG_PATTERN.test(slug) || slug.length > 64) {
    formError.value = 'Slug must start with a letter or digit and use only lowercase letters, digits, and hyphens (max 64 chars).'
    return
  }
  const duplicate = links.value.find(l => normalizeSlug(l.spec?.slug ?? '') === slug)
  if (duplicate) {
    formError.value = `go/${slug} already points to ${duplicate.spec?.targetURL ?? duplicate.metadata.name}.`
    return
  }
  if (!isSafeHttpUrl(formTargetURL.value)) {
    formError.value = 'Target URL must be a valid https:// or http:// URL (javascript:, data:, and file: are blocked).'
    return
  }
  creating.value = true
  try {
    const created = await props.api.createLink(
      newShortLink({
        slug,
        targetURL: formTargetURL.value,
        title: formTitle.value,
        description: formDescription.value,
        collectionRef: formCollection.value,
        owner: formOwner.value,
        tags: parseTags(formTags.value),
        expiresAt: formExpiresAt.value,
        pinned: formPinned.value,
      }),
    )
    showCreateModal.value = false
    toast('info', `Created go/${slug}.`)
    await load()
    props.go(`links/${encodeURIComponent(created.metadata.name)}`)
  } catch (err) {
    formError.value = errorMessage(err)
  } finally {
    creating.value = false
  }
}

async function runSeed(): Promise<void> {
  seeding.value = true
  try {
    const summary = await seedDemoWorkspace(props.api)
    toast(
      'info',
      `Seeded ${pluralize(summary.collectionsCreated, 'collection')}, ${pluralize(summary.linksCreated, 'link')}, and ${pluralize(summary.clicksRecorded, 'click')}.`,
    )
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    seeding.value = false
  }
}

function askAssistant(): void {
  props.ctx.askAssistant?.('Summarize our top go-links, recent click volume, and any broken or archived shortcuts.')
}

function statusPillClass(state: string): string {
  if (state === 'active') return 'gl-pill gl-pill--active'
  if (state === 'expired') return 'gl-pill gl-pill--expired'
  return 'gl-pill gl-pill--archived'
}
</script>

<template>
  <section class="gl-header">
    <div>
      <div class="gl-title-row">
        <h1 class="gl-title">Go Links</h1>
        <span class="gl-pill gl-pill--accent">Zero External Keys</span>
      </div>
      <p class="gl-subtitle">
        Memorable <span class="gl-mono">go/&lt;slug&gt;</span> shortcuts, instant resolution, collections, and click analytics in Postgres.
      </p>
    </div>
    <div class="gl-header-actions">
      <button
        v-if="canAskAssistant(ctx)"
        class="k-btn k-btn--ghost"
        type="button"
        @click="askAssistant"
      >
        <Sparkles :size="14" />
        Ask assistant
      </button>
      <a
        class="k-btn k-btn--ghost"
        :href="href('analytics')"
        @click="go('analytics', $event)"
      >
        <BarChart3 :size="14" />
        Analytics
      </a>
      <button
        class="k-btn k-btn--ghost"
        type="button"
        :disabled="seeding"
        @click="runSeed"
      >
        <Database :size="14" />
        {{ seeding ? 'Seeding…' : 'Seed demo' }}
      </button>
      <button
        class="k-btn k-btn--primary"
        type="button"
        @click="openCreateModal()"
      >
        <Plus :size="14" />
        New short link
      </button>
    </div>
  </section>

  <!-- Instant go/ Slug Omnibox -->
  <section class="gl-omnibox" aria-label="Instant go-link resolver">
    <div class="gl-omnibox-head">
      <span class="gl-omnibox-label">
        <Zap :size="14" />
        Instant Slug Resolver
      </span>
      <span class="gl-muted" style="font-size: 12px">
        Type any slug to resolve via <span class="gl-mono">/resolve</span> with safety verification.
      </span>
    </div>
    <form class="gl-omnibox-form" @submit.prevent="submitOmnibox">
      <div class="gl-omnibox-input-wrap">
        <span class="gl-omnibox-prefix">go/</span>
        <input
          v-model="omniboxInput"
          class="gl-omnibox-input"
          type="text"
          placeholder="handbook, runbook, metrics…"
          autocomplete="off"
          aria-label="Resolve go-link slug"
        />
      </div>
      <button class="k-btn k-btn--primary" type="submit" :disabled="omniboxLoading || !omniboxInput.trim()">
        {{ omniboxLoading ? 'Looking up…' : 'Resolve' }}
      </button>
    </form>

    <div v-if="omniboxResult" class="gl-omnibox-result">
      <div class="gl-omnibox-meta">
        <div class="gl-title-row">
          <span class="gl-slug">go/{{ omniboxResult.slug }}</span>
          <strong style="font-size: 13px">{{ omniboxResult.title || omniboxResult.slug }}</strong>
          <span class="gl-pill gl-pill--active">Safe HTTPS/HTTP</span>
          <span class="gl-muted" style="font-size: 12px">{{ pluralize(omniboxResult.clickCount, 'click') }}</span>
        </div>
        <span class="gl-omnibox-url" :title="omniboxResult.targetURL">{{ omniboxResult.targetURL }}</span>
      </div>
      <div class="gl-row-actions">
        <button
          class="k-btn k-btn--ghost"
          type="button"
          @click="copyText('omni', `go/${omniboxResult.slug}`, `go/${omniboxResult.slug}`)"
        >
          <Check v-if="copiedKey === 'omni'" :size="14" />
          <Copy v-else :size="14" />
          Copy
        </button>
        <a
          class="k-btn k-btn--ghost"
          :href="href(`links/${encodeURIComponent(omniboxResult.name)}`)"
          @click="go(`links/${encodeURIComponent(omniboxResult.name)}`, $event)"
        >
          Details
        </a>
        <button
          class="k-btn k-btn--primary"
          type="button"
          :disabled="busyLink === omniboxResult.name"
          @click="visitLink(omniboxResult.name, omniboxResult.slug, omniboxResult.targetURL, 'redirect')"
        >
          <ExternalLink :size="14" />
          Open
        </button>
      </div>
    </div>

    <div v-else-if="omniboxError" class="gl-omnibox-result">
      <div class="gl-notice" :class="omniboxStatus === 410 ? 'gl-notice--warning' : 'gl-notice--danger'">
        <AlertCircle :size="14" />
        <span>{{ omniboxError }}</span>
      </div>
      <button
        v-if="omniboxStatus === 404 && omniboxInput.trim()"
        class="k-btn k-btn--ghost"
        type="button"
        @click="openCreateModal(omniboxInput)"
      >
        <Plus :size="14" />
        Create go/{{ normalizeSlug(omniboxInput) }}
      </button>
    </div>
  </section>

  <div v-if="error" class="gl-notice gl-notice--danger">
    <AlertCircle :size="14" />
    <span>{{ error }}</span>
  </div>

  <!-- 4 KPI Cards -->
  <section class="gl-kpi-grid" aria-label="Workspace link metrics">
    <div class="gl-kpi-card">
      <span class="k-eyebrow">Active Links</span>
      <span class="gl-kpi-value">{{ formatCount(overview?.activeLinks ?? 0) }}</span>
      <span class="gl-kpi-hint">{{ pluralize(overview?.totalLinks ?? links.length, 'total link') }}</span>
    </div>
    <div class="gl-kpi-card">
      <span class="k-eyebrow">Clicks (7d)</span>
      <span class="gl-kpi-value">{{ formatCount(overview?.clicksLast7d ?? 0) }}</span>
      <span class="gl-kpi-hint">Last 7 calendar days</span>
    </div>
    <div class="gl-kpi-card">
      <span class="k-eyebrow">Total Clicks</span>
      <span class="gl-kpi-value">{{ formatCount(overview?.totalClicks ?? 0) }}</span>
      <span class="gl-kpi-hint">All-time recorded clicks</span>
    </div>
    <div class="gl-kpi-card">
      <span class="k-eyebrow">Unique Actors</span>
      <span class="gl-kpi-value">{{ formatCount(overview?.uniqueActors ?? 0) }}</span>
      <span class="gl-kpi-hint">{{ pluralize(collections.length, 'collection') }}</span>
    </div>
  </section>

  <!-- Pinned Shortcuts Strip -->
  <section v-if="pinnedLinks.length" class="gl-pinned-strip">
    <div class="gl-title-row">
      <span class="k-eyebrow" style="display: inline-flex; align-items: center; gap: 5px">
        <Pin :size="12" />
        Pinned Shortcuts
      </span>
    </div>
    <div class="gl-pinned-grid">
      <a
        v-for="item in pinnedLinks"
        :key="item.name"
        class="gl-pinned-card"
        :href="href(`links/${encodeURIComponent(item.name)}`)"
        @click="go(`links/${encodeURIComponent(item.name)}`, $event)"
      >
        <div class="gl-pinned-top">
          <span class="gl-slug">go/{{ item.slug }}</span>
          <span class="gl-muted" style="font-size: 11px">{{ pluralize(item.clickCount, 'click') }}</span>
        </div>
        <strong style="font-size: 13px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap">
          {{ item.title || item.slug }}
        </strong>
        <span class="gl-muted" style="font-size: 11px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap">
          {{ truncateUrl(item.targetURL, 34) }}
        </span>
      </a>
    </div>
  </section>

  <!-- Filters Toolbar -->
  <section class="gl-toolbar">
    <div class="gl-search-wrap">
      <Search class="gl-search-icon" :size="14" />
      <input
        v-model="searchQuery"
        class="k-input gl-search-input"
        type="search"
        placeholder="Search slug, title, target URL, tag…"
        aria-label="Filter short links"
      />
    </div>
    <div class="gl-filter-select">
      <FormSelect
        v-model="collectionFilter"
        :options="collectionFilterOptions"
        aria-label="Filter by collection"
        size="sm"
      />
    </div>
    <div class="gl-filter-select">
      <FormSelect
        v-model="statusFilter"
        :options="statusFilterOptions"
        aria-label="Filter by status"
        size="sm"
      />
    </div>
    <span class="gl-muted" style="font-size: 12px; margin-left: auto">
      Showing {{ pluralize(filteredLinks.length, 'link') }}
    </span>
  </section>

  <!-- Full-width Compact Links Table -->
  <section class="gl-table-wrap">
    <div v-if="loading" class="gl-empty">
      <p class="gl-empty-text">Loading go-links…</p>
    </div>
    <div v-else-if="!links.length" class="gl-empty">
      <Link2 :size="24" class="gl-muted" />
      <h2 class="gl-empty-title">No go-links yet</h2>
      <p class="gl-empty-text">
        Create your first memorable <span class="gl-mono">go/&lt;slug&gt;</span> shortcut or seed a demo workspace with 3 collections and 6 links.
      </p>
      <div class="gl-header-actions">
        <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="runSeed">
          <Database :size="14" />
          {{ seeding ? 'Seeding…' : 'Seed demo workspace' }}
        </button>
        <button class="k-btn k-btn--primary" type="button" @click="openCreateModal()">
          <Plus :size="14" />
          New short link
        </button>
      </div>
    </div>
    <div v-else-if="!filteredLinks.length" class="gl-empty">
      <h2 class="gl-empty-title">No matching links</h2>
      <p class="gl-empty-text">Try adjusting your search query or filters.</p>
    </div>
    <table v-else class="k-table">
      <thead>
        <tr>
          <th>Shortcut</th>
          <th>Target URL</th>
          <th>Collection</th>
          <th class="gl-num">Clicks</th>
          <th class="gl-num">Actors</th>
          <th>Status</th>
          <th class="gl-num">Actions</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="link in filteredLinks" :key="link.metadata.name">
          <td>
            <div style="display: flex; align-items: center; gap: 6px">
              <a
                class="gl-slug"
                :href="href(`links/${encodeURIComponent(link.metadata.name)}`)"
                @click="go(`links/${encodeURIComponent(link.metadata.name)}`, $event)"
              >
                go/{{ link.spec?.slug || link.metadata.name }}
              </a>
              <Pin v-if="link.spec?.pinned" :size="12" style="color: var(--color-accent, #6b48e8)" title="Pinned shortcut" />
            </div>
            <div v-if="link.spec?.title" class="gl-link-title">{{ link.spec.title }}</div>
          </td>
          <td>
            <div class="gl-target-cell" :title="link.spec?.targetURL">
              {{ truncateUrl(link.spec?.targetURL || '', 44) }}
            </div>
          </td>
          <td>
            <span v-if="link.spec?.collectionRef" class="k-badge">
              {{ collectionNames.get(link.spec.collectionRef) || link.spec.collectionRef }}
            </span>
            <span v-else class="gl-muted">—</span>
          </td>
          <td class="gl-num">{{ formatCount(linkClicks(link)) }}</td>
          <td class="gl-num">{{ formatCount(linkActors(link)) }}</td>
          <td>
            <span :class="statusPillClass(linkStatus(link))">
              {{ linkStatus(link) }}
            </span>
          </td>
          <td class="gl-num">
            <div class="gl-row-actions">
              <button
                class="k-btn k-btn--text"
                type="button"
                title="Copy go-link"
                @click="copyText(link.metadata.name, `go/${link.spec?.slug || link.metadata.name}`, `go/${link.spec?.slug || link.metadata.name}`)"
              >
                <Check v-if="copiedKey === link.metadata.name" :size="14" />
                <Copy v-else :size="14" />
              </button>
              <button
                class="k-btn k-btn--ghost"
                type="button"
                :disabled="linkStatus(link) !== 'active' || busyLink === link.metadata.name"
                @click="visitLink(link.metadata.name, link.spec?.slug || link.metadata.name, link.spec?.targetURL || '', 'redirect')"
              >
                <MousePointerClick :size="13" />
                Visit
              </button>
              <a
                class="k-btn k-btn--ghost"
                :href="href(`links/${encodeURIComponent(link.metadata.name)}`)"
                @click="go(`links/${encodeURIComponent(link.metadata.name)}`, $event)"
              >
                Open
              </a>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
  </section>

  <!-- Create Short Link Modal -->
  <ModalDialog
    :open="showCreateModal"
    title="New Short Link"
    description="Create a memorable go/<slug> shortcut pointing to a validated http:// or https:// destination."
    :busy="creating"
    @close="showCreateModal = false"
  >
    <form id="gl-create-link-form" class="gl-form" @submit.prevent="submitCreateLink">
      <div class="gl-form-row">
        <label class="gl-field">
          <span class="gl-field-label">Slug *</span>
          <input
            v-model="formSlug"
            class="k-input gl-mono"
            type="text"
            placeholder="handbook"
            required
          />
          <span class="gl-field-hint">Lowercase letters, digits, hyphens.</span>
        </label>
        <label class="gl-field">
          <span class="gl-field-label">Collection</span>
          <FormSelect
            v-model="formCollection"
            :options="collectionModalOptions"
            placeholder="Select collection"
          />
        </label>
      </div>
      <label class="gl-field">
        <span class="gl-field-label">Target URL *</span>
        <input
          v-model="formTargetURL"
          class="k-input"
          type="url"
          placeholder="https://docs.example.com/handbook"
          required
        />
      </label>
      <label class="gl-field">
        <span class="gl-field-label">Title</span>
        <input
          v-model="formTitle"
          class="k-input"
          type="text"
          placeholder="Engineering Handbook"
        />
      </label>
      <label class="gl-field">
        <span class="gl-field-label">Description</span>
        <textarea
          v-model="formDescription"
          class="k-input"
          rows="2"
          placeholder="When should teammates use this shortcut?"
        />
      </label>
      <div class="gl-form-row">
        <label class="gl-field">
          <span class="gl-field-label">Owner</span>
          <input
            v-model="formOwner"
            class="k-input"
            type="text"
            placeholder="platform-eng"
          />
        </label>
        <label class="gl-field">
          <span class="gl-field-label">Expires At (optional)</span>
          <input
            v-model="formExpiresAt"
            class="k-input"
            type="text"
            placeholder="2027-06-30 or RFC 3339"
          />
        </label>
      </div>
      <label class="gl-field">
        <span class="gl-field-label">Tags</span>
        <input
          v-model="formTags"
          class="k-input"
          type="text"
          placeholder="runbook, sre, onboarding"
        />
      </label>
      <label class="gl-check">
        <input v-model="formPinned" type="checkbox" />
        <span>Pin to workspace shortcuts strip</span>
      </label>
      <div v-if="formError" class="gl-notice gl-notice--danger">
        <AlertCircle :size="14" />
        <span>{{ formError }}</span>
      </div>
    </form>
    <template #footer>
      <button class="k-btn k-btn--ghost" type="button" :disabled="creating" @click="showCreateModal = false">
        Cancel
      </button>
      <button class="k-btn k-btn--primary" type="submit" form="gl-create-link-form" :disabled="creating">
        {{ creating ? 'Creating…' : 'Create link' }}
      </button>
    </template>
  </ModalDialog>
</template>
