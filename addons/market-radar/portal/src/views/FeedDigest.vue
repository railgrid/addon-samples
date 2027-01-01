<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { ExternalLink, Layers, MessageSquare, Plus, Radar, RefreshCw, Search, Tag } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  CATEGORY_OPTIONS,
  SINCE_DAY_OPTIONS,
  categoryLabel,
  isSafeHttpUrl,
  type MarketDigest,
  type RadarItem,
} from '../addon'
import { errorMessage, type MarketRadarAPI } from '../api'
import { canAskAssistant, type MarketRadarContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: MarketRadarAPI
  ctx: MarketRadarContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const digest = ref<MarketDigest | null>(null)
const items = ref<RadarItem[]>([])
const selectedCategory = ref('')
const selectedSource = ref('')
const sinceDays = ref('7')
const searchInput = ref('')
const appliedQuery = ref('')

const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

async function load() {
  loading.value = true
  const days = Number(sinceDays.value) || 7
  try {
    const [digestRes, itemsRes] = await Promise.all([
      props.api.digest(days),
      props.api.items({
        category: selectedCategory.value || undefined,
        source: selectedSource.value || undefined,
        q: appliedQuery.value || undefined,
        sinceDays: days,
      }),
    ])
    digest.value = digestRes
    items.value = itemsRes.items ?? []
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchTarget()] }), load)

function selectCategory(cat: string) {
  selectedCategory.value = cat
  void load()
}

function selectSource(name: string) {
  selectedSource.value = selectedSource.value === name ? '' : name
  void load()
}

function onSearchSubmit() {
  appliedQuery.value = searchInput.value.trim()
  void load()
}

function onWindowChange(value: string) {
  sinceDays.value = value
  void load()
}

function onSourceChange(value: string) {
  selectedSource.value = value
  void load()
}

const categoryCountMap = computed(() => {
  const map: Record<string, number> = {}
  for (const entry of digest.value?.byCategory ?? []) {
    map[entry.category] = entry.count
  }
  return map
})

const sourceOptions = computed(() => {
  const opts = [{ value: '', label: 'All sources' }]
  for (const entry of digest.value?.bySource ?? []) {
    opts.push({ value: entry.sourceName, label: `${entry.sourceName} (${entry.count})` })
  }
  return opts
})

const topCategory = computed(() => {
  const first = digest.value?.byCategory?.[0]
  return first ? categoryLabel(first.category) : '—'
})

const kpiCards = computed(() => {
  const total = digest.value?.totalItems ?? 0
  const activeSources = digest.value?.bySource?.length ?? 0
  const categories = digest.value?.byCategory?.length ?? 0
  const days = Number(sinceDays.value) || 7
  return [
    {
      id: 'total',
      label: `Items (${days}d)`,
      value: total,
      detail: 'Discovered across all sources',
      icon: Radar,
    },
    {
      id: 'sources',
      label: 'Active sources',
      value: activeSources,
      detail: 'Sources with recent updates',
      icon: Layers,
    },
    {
      id: 'top-category',
      label: 'Top category',
      value: topCategory.value,
      detail: digest.value?.byCategory?.[0] ? `${digest.value.byCategory[0].count} items` : 'No items yet',
      icon: Tag,
    },
    {
      id: 'categories',
      label: 'Categories covered',
      value: categories,
      detail: 'Of 4 tracked categories',
      icon: Search,
    },
  ]
})

const sourceDetailPath = (name: string) => routePath({ page: 'detail', name })
const showAsk = computed(() => canAskAssistant(props.ctx))

function ask() {
  const days = Number(sinceDays.value) || 7
  props.ctx.askAssistant?.(
    `Summarize the market radar digest from the last ${days} days in this workspace. Highlight the most important competitor, release, ecosystem, and industry signals.`,
  )
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Feed & Digest"
    subtitle="Cross-source market intelligence aggregated across your workspace's WatchSources."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="load">
        <RefreshCw :size="14" aria-hidden="true" /> Refresh
      </button>
      <a class="k-btn k-btn--primary" :href="href('sources')" @click="go('sources', $event)">
        <Plus :size="14" aria-hidden="true" /> Manage sources
      </a>
    </template>

    <div class="mr-sections">
      <ResourceStatCards :cards="kpiCards" aria-label="Market radar digest KPIs" />

      <InlineNotification
        v-if="loaded && !error && (digest?.totalItems ?? 0) === 0"
        tone="info"
        message="No radar items found in this time window yet. Open Watch Sources and click Add Demo Sources for instant mock updates."
      />

      <ResourceSectionCard title="Source breakdown" description="Click a source tile to filter the feed below." v-if="(digest?.bySource?.length ?? 0) > 0">
        <div class="mr-digest-sources">
          <button
            v-for="src in digest?.bySource ?? []"
            :key="src.sourceName"
            type="button"
            class="mr-source-tile"
            @click="selectSource(src.sourceName)"
          >
            <span>{{ src.sourceName }}</span>
            <span class="k-badge">{{ src.count }}</span>
          </button>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard title="Cross-source feed" description="Filter by category, source, keyword, or lookback window.">
        <div class="mr-toolbar">
          <form class="mr-search" @submit.prevent="onSearchSubmit">
            <input
              v-model="searchInput"
              class="k-input"
              type="search"
              placeholder="Search titles, summaries, or sources…"
              aria-label="Search radar items"
            />
            <button class="k-btn k-btn--ghost" type="submit">
              <Search :size="14" aria-hidden="true" /> Search
            </button>
          </form>
          <div class="mr-select">
            <FormSelect
              :model-value="selectedSource"
              :options="sourceOptions"
              aria-label="Filter by source"
              size="sm"
              @update:model-value="onSourceChange"
            />
          </div>
          <div class="mr-select">
            <FormSelect
              :model-value="sinceDays"
              :options="SINCE_DAY_OPTIONS"
              aria-label="Lookback window"
              size="sm"
              @update:model-value="onWindowChange"
            />
          </div>
        </div>

        <div class="mr-chip-row" role="group" aria-label="Filter by category">
          <button
            type="button"
            class="mr-chip"
            :class="{ 'is-active': selectedCategory === '' }"
            @click="selectCategory('')"
          >
            All
            <span class="mr-chip__count">{{ digest?.totalItems ?? 0 }}</span>
          </button>
          <button
            v-for="opt in CATEGORY_OPTIONS"
            :key="opt.value"
            type="button"
            class="mr-chip"
            :class="{ 'is-active': selectedCategory === opt.value }"
            @click="selectCategory(opt.value)"
          >
            {{ opt.label }}
            <span class="mr-chip__count">{{ categoryCountMap[opt.value] ?? 0 }}</span>
          </button>
        </div>

        <div v-if="loaded && items.length === 0" class="mr-empty-feed" style="margin-top: 12px;">
          No items match your current filters.
        </div>

        <ul v-else class="mr-feed-list" style="margin-top: 12px;">
          <li v-for="item in items" :key="item.id" class="mr-feed-item">
            <div class="mr-feed-item__meta">
              <span class="k-badge">{{ categoryLabel(item.category) }}</span>
              <a
                class="k-btn k-btn--text"
                :href="href(sourceDetailPath(item.sourceName))"
                @click="go(sourceDetailPath(item.sourceName), $event)"
              >
                {{ item.sourceName }}
              </a>
              <ResourceTimestamp :value="item.publishedAt" label="Published" />
            </div>
            <h3 class="mr-feed-item__title">
              <a
                v-if="isSafeHttpUrl(item.url)"
                class="mr-feed-item__link"
                :href="item.url"
                target="_blank"
                rel="noopener noreferrer"
              >
                {{ item.title }}
                <ExternalLink :size="12" aria-hidden="true" style="margin-left: 4px; vertical-align: middle;" />
              </a>
              <span v-else>{{ item.title }}</span>
            </h3>
            <p class="mr-feed-item__summary">{{ item.summary }}</p>
          </li>
        </ul>
      </ResourceSectionCard>
    </div>
  </ResourcePage>
</template>
