<script setup lang="ts">
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertCircle,
  Archive,
  ArchiveRestore,
  ArrowLeft,
  Check,
  Copy,
  ExternalLink,
  MousePointerClick,
  Pin,
  PinOff,
  Trash2,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import { isSafeHttpUrl, linkStatus, type AnalyticsResponse, type ShortLink } from '../addon'
import { errorMessage, type GoLinksAPI } from '../api'
import BreakdownBars from '../components/BreakdownBars.vue'
import ClickTrendChart from '../components/ClickTrendChart.vue'
import type { AssistantEvent, GoLinksContext } from '../context'
import { formatCount, formatDateTime, formatRelativeTime, pluralize } from '../format'
import { askToDeleteLink, removeLink } from './remove'

const props = defineProps<{
  api: GoLinksAPI
  ctx: GoLinksContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()

const link = ref<ShortLink | null>(null)
const analytics = ref<AnalyticsResponse | null>(null)
const days = ref(14)
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const copied = ref(false)

async function load(): Promise<void> {
  error.value = ''
  try {
    const [obj, stats] = await Promise.all([
      props.api.getLink(props.name),
      props.api.analytics({ link: props.name, days: days.value }),
    ])
    link.value = obj
    analytics.value = stats
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)
watch(() => props.cited, ev => {
  if (ev?.resource === 'shortlinks' && ev.name === props.name) void load()
})
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchLinks(props.name)] }), () => { void load() })

const state = computed(() => (link.value ? linkStatus(link.value) : 'active'))
const slug = computed(() => link.value?.spec?.slug || props.name)

function copySlug(): void {
  void navigator.clipboard?.writeText(`go/${slug.value}`).then(() => {
    copied.value = true
    toast('info', `Copied go/${slug.value}.`)
    window.setTimeout(() => { copied.value = false }, 1500)
  })
}

async function testClick(): Promise<void> {
  if (!link.value) return
  busy.value = true
  try {
    const res = await props.api.recordClick(props.name, {
      source: 'console',
      referrer: window.location.hostname || 'console',
    })
    toast('info', `Recorded test click (${pluralize(res.clickCount, 'click')}).`)
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    busy.value = false
  }
}

function openTarget(): void {
  const url = link.value?.spec?.targetURL ?? ''
  if (!isSafeHttpUrl(url)) {
    toast('error', 'Target URL is not a safe http:// or https:// address.')
    return
  }
  window.open(url, '_blank', 'noopener,noreferrer')
}

async function toggleArchive(): Promise<void> {
  if (!link.value) return
  busy.value = true
  try {
    const res = await props.api.setArchived(props.name, !link.value.spec?.archived)
    toast('info', res.archived ? `Archived go/${res.slug}.` : `Restored go/${res.slug}.`)
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    busy.value = false
  }
}

async function togglePin(): Promise<void> {
  if (!link.value) return
  busy.value = true
  try {
    const res = await props.api.setPinned(props.name, !link.value.spec?.pinned)
    toast('info', res.pinned ? `Pinned go/${res.slug}.` : `Unpinned go/${res.slug}.`)
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    busy.value = false
  }
}

async function deleteCurrent(): Promise<void> {
  if (!link.value) return
  const ok = await askToDeleteLink(slug.value)
  if (!ok) return
  busy.value = true
  try {
    await removeLink(props.api, link.value.metadata.name, slug.value, link.value.metadata.uid)
    props.go('links', undefined, { replace: true })
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    busy.value = false
  }
}

function switchDays(next: number): void {
  days.value = next
  void load()
}
</script>

<template>
  <div>
    <a class="gl-back-link" :href="href('links')" @click="go('links', $event)">
      <ArrowLeft :size="14" />
      Back to all links
    </a>
  </div>

  <div v-if="cited?.resource === 'shortlinks' && cited.name === name" class="gl-notice gl-notice--success">
    <span>Highlighted from assistant reference.</span>
    <button class="k-btn k-btn--text" type="button" @click="emit('dismiss-cited')">Dismiss</button>
  </div>

  <div v-if="error" class="gl-notice gl-notice--danger">
    <AlertCircle :size="14" />
    <span>{{ error }}</span>
  </div>

  <div v-if="loading" class="gl-card">
    <p class="gl-muted" style="margin: 0">Loading link details…</p>
  </div>

  <template v-else-if="link">
    <section class="gl-header">
      <div style="min-width: 0; flex: 1">
        <div class="gl-title-row">
          <button class="gl-slug gl-slug--lg" type="button" style="cursor: pointer" @click="copySlug">
            go/{{ slug }}
            <Check v-if="copied" :size="14" />
            <Copy v-else :size="14" />
          </button>
          <span
            class="gl-pill"
            :class="state === 'active' ? 'gl-pill--active' : state === 'expired' ? 'gl-pill--expired' : 'gl-pill--archived'"
          >
            {{ state }}
          </span>
          <span v-if="link.spec?.pinned" class="gl-pill gl-pill--accent">Pinned</span>
        </div>
        <h1 class="gl-title" style="margin-top: 8px">{{ link.spec?.title || `go/${slug}` }}</h1>
        <p class="gl-subtitle" style="word-break: break-all">{{ link.spec?.targetURL }}</p>
      </div>
      <div class="gl-header-actions">
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="openTarget">
          <ExternalLink :size="14" />
          Open URL
        </button>
        <button class="k-btn k-btn--primary" type="button" :disabled="busy || state !== 'active'" @click="testClick">
          <MousePointerClick :size="14" />
          Test click
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="togglePin">
          <PinOff v-if="link.spec?.pinned" :size="14" />
          <Pin v-else :size="14" />
          {{ link.spec?.pinned ? 'Unpin' : 'Pin' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="toggleArchive">
          <ArchiveRestore v-if="link.spec?.archived" :size="14" />
          <Archive v-else :size="14" />
          {{ link.spec?.archived ? 'Restore' : 'Archive' }}
        </button>
        <button class="k-btn k-btn--danger" type="button" :disabled="busy" @click="deleteCurrent">
          <Trash2 :size="14" />
          Delete
        </button>
      </div>
    </section>

    <!-- 3 KPI Cards -->
    <section class="gl-kpi-grid gl-kpi-grid--3">
      <div class="gl-kpi-card">
        <span class="k-eyebrow">Total Clicks</span>
        <span class="gl-kpi-value">{{ formatCount(analytics?.totalClicks ?? link.status?.clickCount ?? 0) }}</span>
        <span class="gl-kpi-hint">Last {{ pluralize(days, 'day') }}</span>
      </div>
      <div class="gl-kpi-card">
        <span class="k-eyebrow">Unique Actors</span>
        <span class="gl-kpi-value">{{ formatCount(analytics?.uniqueActors ?? link.status?.uniqueActors ?? 0) }}</span>
        <span class="gl-kpi-hint">Distinct callers</span>
      </div>
      <div class="gl-kpi-card">
        <span class="k-eyebrow">Last Clicked</span>
        <span class="gl-kpi-value" style="font-size: 20px">
          {{ formatRelativeTime(analytics?.recentClicks?.[0]?.clickedAt || link.status?.lastClickedAt) }}
        </span>
        <span class="gl-kpi-hint">{{ formatDateTime(analytics?.recentClicks?.[0]?.clickedAt || link.status?.lastClickedAt) }}</span>
      </div>
    </section>

    <!-- Daily Click Trend Chart -->
    <section class="gl-card">
      <div class="gl-card-head">
        <h2 class="gl-card-title">{{ days }}-Day Daily Click Trend</h2>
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
      </div>
      <ClickTrendChart :series="analytics?.dailySeries ?? []" />
    </section>

    <!-- Referrer & Source Breakdowns -->
    <section class="gl-two-col">
      <div class="gl-card">
        <h2 class="gl-card-title">Top Referrers</h2>
        <BreakdownBars :items="analytics?.referrers ?? []" empty-text="No referrer data recorded yet." />
      </div>
      <div class="gl-card">
        <h2 class="gl-card-title">Traffic Sources</h2>
        <BreakdownBars :items="analytics?.sources ?? []" empty-text="No source data recorded yet." />
      </div>
    </section>

    <!-- Metadata Details -->
    <section class="gl-card">
      <h2 class="gl-card-title">Link Metadata</h2>
      <dl class="gl-facts">
        <dt>Object Name</dt>
        <dd class="gl-mono">{{ link.metadata.name }}</dd>
        <dt>Description</dt>
        <dd>{{ link.spec?.description || '—' }}</dd>
        <dt>Collection</dt>
        <dd>
          <a
            v-if="link.spec?.collectionRef"
            class="k-badge"
            style="text-decoration: none"
            :href="href(`analytics?collection=${encodeURIComponent(link.spec.collectionRef)}`)"
            @click="go(`analytics?collection=${encodeURIComponent(link.spec.collectionRef)}`, $event)"
          >
            {{ link.spec.collectionRef }}
          </a>
          <span v-else class="gl-muted">Uncategorized</span>
        </dd>
        <dt>Owner</dt>
        <dd>{{ link.spec?.owner || '—' }}</dd>
        <dt>Expires At</dt>
        <dd>{{ link.spec?.expiresAt || 'Never' }}</dd>
        <dt>Tags</dt>
        <dd>
          <span v-if="!link.spec?.tags?.length" class="gl-muted">—</span>
          <span v-else style="display: inline-flex; gap: 4px; flex-wrap: wrap">
            <span v-for="tag in link.spec.tags" :key="tag" class="k-badge">{{ tag }}</span>
          </span>
        </dd>
      </dl>
    </section>

    <!-- Recent Clicks Log -->
    <section class="gl-table-wrap">
      <div style="padding: 14px 16px; border-bottom: 1px solid var(--color-border-subtle, #e7e6f1)">
        <h2 class="gl-card-title">Recent Clicks</h2>
      </div>
      <div v-if="!analytics?.recentClicks?.length" class="gl-empty">
        <p class="gl-empty-text">No clicks recorded for go/{{ slug }} yet. Use Test click above to verify tracking.</p>
      </div>
      <table v-else class="k-table">
        <thead>
          <tr>
            <th>Time</th>
            <th>Actor</th>
            <th>Referrer</th>
            <th>Source</th>
            <th>Device Group</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="click in analytics.recentClicks" :key="click.id">
            <td>{{ formatDateTime(click.clickedAt) }}</td>
            <td>{{ click.actor || 'anonymous' }}</td>
            <td>{{ click.referrer || 'Direct' }}</td>
            <td><span class="k-badge">{{ click.source }}</span></td>
            <td class="gl-muted">{{ click.userAgentGroup }}</td>
          </tr>
        </tbody>
      </table>
    </section>
  </template>
</template>
