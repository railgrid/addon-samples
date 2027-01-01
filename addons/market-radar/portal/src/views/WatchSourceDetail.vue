<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { ExternalLink, MessageSquare, Pencil, RefreshCw, Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  categoryLabel,
  isSafeHttpUrl,
  sourceTypeLabel,
  watchSourceStatus,
  type RadarItem,
  type WatchSource,
} from '../addon'
import { errorMessage, type MarketRadarAPI } from '../api'
import { canAskAssistant, type AssistantEvent, type MarketRadarContext } from '../context'
import { routePath } from '../routes'
import { askToDelete, remove } from './remove'

const props = defineProps<{
  api: MarketRadarAPI
  ctx: MarketRadarContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const source = ref<WatchSource | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const polling = ref(false)
const deleting = ref(false)

const items = ref<RadarItem[]>([])
const itemsLoaded = ref(false)
const itemsLoading = ref(false)
const itemsError = ref<string | null>(null)

async function load() {
  loading.value = true
  try {
    source.value = await props.api.getSource(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `There is no WatchSource "${props.name}" in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadItems() {
  itemsLoading.value = true
  try {
    const res = await props.api.items({ source: props.name, sinceDays: 90 })
    items.value = res.items ?? []
    itemsError.value = null
  } catch (e) {
    itemsError.value = errorMessage(e)
  } finally {
    itemsLoaded.value = true
    itemsLoading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchTarget(props.name)] }), load)
watch(() => source.value?.status?.lastPolledAt, () => void loadItems(), { immediate: true })

const citedHere = computed(() => props.cited?.name === props.name)
watch(() => props.cited, event => { if (event?.name === props.name) void load() })

const status = computed(() => (source.value ? watchSourceStatus(source.value) : ''))
const editPath = computed(() => routePath({ page: 'edit', name: props.name }))
const showAsk = computed(() => canAskAssistant(props.ctx))

const itemColumns = [
  { key: 'title', label: 'Title', primary: true },
  { key: 'summary', label: 'Summary' },
  { key: 'publishedAt', label: 'Published' },
]
const itemRows = computed(() => items.value.map(i => ({ ...i, key: i.id })))

async function pollNow() {
  polling.value = true
  error.value = null
  try {
    const res = await props.api.pollNow(props.name)
    toast('ok', `Polled ${props.name}: ${res.newItems} new, ${res.totalItems} total.`)
    await Promise.all([load(), loadItems()])
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    polling.value = false
  }
}

function ask() {
  props.ctx.askAssistant?.(
    `Summarize the latest items collected by WatchSource "${props.name}" (${categoryLabel(source.value?.spec?.category)}) and note whether it has any polling errors.`,
  )
}

async function destroy() {
  if (!(await askToDelete(props.name))) return
  deleting.value = true
  try {
    await remove(props.api, props.name, source.value?.metadata.uid)
    props.go('sources', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('sources') ?? ''" @back="go('sources', $event)">Watch Sources</ResourceBackLink>
  <ResourcePage
    :title="source?.spec?.displayName || name"
    kind="WatchSource"
    :loaded="loaded && !!source"
    :loading="loading"
    :error="error"
    :stale="!!source && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status><StatusBadge :status="status" /></template>
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!source" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--primary" type="button" :disabled="polling || !source" @click="pollNow">
        <RefreshCw :size="14" aria-hidden="true" /> {{ polling ? 'Polling…' : 'Poll now' }}
      </button>
      <a class="k-btn k-btn--ghost" :href="href(editPath)" @click="go(editPath, $event)">
        <Pencil :size="14" aria-hidden="true" /> Edit
      </a>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !source" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="mr-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply. This is the WatchSource as it is now."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <InlineNotification v-if="source?.status?.lastError" tone="error" :message="source.status.lastError" />

      <template v-if="source">
        <ResourceSectionCard title="Configuration" description="WatchSource spec stored in kcp.">
          <dl class="mr-facts">
            <dt>Name</dt><dd class="mr-mono">{{ source.metadata.name }}</dd>
            <dt>Category</dt><dd><span class="k-badge">{{ categoryLabel(source.spec?.category) }}</span></dd>
            <dt>Type</dt><dd>{{ sourceTypeLabel(source.spec?.sourceType) }}</dd>
            <dt>URL</dt>
            <dd>
              <a v-if="isSafeHttpUrl(source.spec?.url)" :href="source.spec?.url" target="_blank" rel="noopener noreferrer">
                {{ source.spec?.url }}
                <ExternalLink :size="12" aria-hidden="true" style="margin-left: 4px;" />
              </a>
              <span v-else>{{ source.spec?.url || '— (mock source)' }}</span>
            </dd>
            <dt>Poll interval</dt><dd>{{ source.spec?.pollIntervalMinutes ?? 60 }} minutes</dd>
            <dt>Tags</dt>
            <dd>
              <div v-if="source.spec?.tags?.length" class="mr-tags">
                <span v-for="tag in source.spec.tags" :key="tag" class="k-badge">{{ tag }}</span>
              </div>
              <span v-else>—</span>
            </dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Poll status" description="Most recent reconciliation or manual poll outcome.">
          <dl class="mr-facts">
            <dt>Last polled</dt>
            <dd>
              <ResourceTimestamp v-if="source.status?.lastPolledAt" :value="source.status.lastPolledAt" label="Last polled" />
              <span v-else>Never</span>
            </dd>
            <dt>Stored items</dt><dd>{{ source.status?.lastItemCount ?? 0 }}</dd>
            <dt>Content hash</dt>
            <dd class="mr-mono">{{ source.status?.contentHash ? source.status.contentHash.slice(0, 16) + '…' : '—' }}</dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Discovered items" description="Items stored in Postgres for this WatchSource (last 90 days).">
          <ResourceTable
            :columns="itemColumns"
            :rows="itemRows"
            variant="simple"
            aria-label="Discovered items"
            row-key="key"
            :loaded="itemsLoaded"
            :loading="itemsLoading"
            :error="itemsError"
            retryable
            empty-text="No items collected yet. Click Poll now to fetch immediately."
            @retry="loadItems"
          >
            <template #title="{ row }">
              <a
                v-if="isSafeHttpUrl(String(row.url))"
                class="mr-feed-item__link"
                :href="String(row.url)"
                target="_blank"
                rel="noopener noreferrer"
              >
                {{ row.title }}
              </a>
              <span v-else>{{ row.title }}</span>
            </template>
            <template #publishedAt="{ value }">
              <ResourceTimestamp :value="String(value)" label="Published" />
            </template>
          </ResourceTable>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="source.status?.conditions ?? []"
          :generation="source.metadata.generation"
          :observed-generation="source.status?.observedGeneration"
          empty-text="This WatchSource has not been polled yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
