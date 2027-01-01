<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { sourceStatus, type AnalyticsSource } from '../addon'
import { errorMessage, type AnalyticsAPI } from '../api'
import type { AnalyticsContext, AssistantEvent } from '../context'
import { askToDeleteSource, removeSource } from './remove'

const props = defineProps<{
  api: AnalyticsAPI
  ctx: AnalyticsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const source = ref<AnalyticsSource | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleting = ref(false)

async function load() {
  loading.value = true
  try {
    source.value = await props.api.getSource(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `AnalyticsSource "${props.name}" was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchSources(props.name)] }), load)

const status = computed(() => (source.value ? sourceStatus(source.value) : ''))
const citedHere = computed(() => props.cited?.resource === 'analyticssources' && props.cited.name === props.name)
watch(() => props.cited, event => {
  if (event?.resource === 'analyticssources' && event.name === props.name) void load()
})

async function destroy() {
  if (!(await askToDeleteSource(props.name))) return
  deleting.value = true
  try {
    await removeSource(props.api, props.name, source.value?.metadata.uid)
    props.go('sources', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('sources') ?? ''" @back="go('sources', $event)">Sources</ResourceBackLink>
  <ResourcePage
    :title="name"
    kind="AnalyticsSource"
    :loaded="loaded && !!source"
    :loading="loading"
    :error="error"
    :stale="!!source && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status><StatusBadge :status="status" /></template>
    <template #actions>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !source" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="an-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />
      <template v-if="source">
        <ResourceSectionCard title="Connection" description="Provider configuration and latest sync metrics.">
          <dl class="an-facts">
            <dt>Display name</dt><dd>{{ source.spec?.displayName || '—' }}</dd>
            <dt>Provider</dt><dd>{{ source.spec?.provider || 'mock' }}</dd>
            <dt>Project ID</dt><dd>{{ source.spec?.projectId || '—' }}</dd>
            <dt>Base URL</dt><dd>{{ source.spec?.baseUrl || 'default' }}</dd>
            <dt>Secret ref</dt><dd>{{ source.spec?.secretRef ? `default/${source.spec.secretRef}` : 'none' }}</dd>
            <dt>Poll interval</dt><dd>{{ source.spec?.pollIntervalMinutes ?? 30 }} minutes</dd>
            <dt>Tracked events</dt><dd>{{ source.status?.trackedEvents ?? 0 }}</dd>
            <dt>Last synced</dt>
            <dd>
              <ResourceTimestamp v-if="source.status?.lastSyncedAt" :value="source.status.lastSyncedAt" label="Last synced" />
              <span v-else>—</span>
            </dd>
          </dl>
        </ResourceSectionCard>

        <InlineNotification v-if="source.status?.lastError" tone="error" :message="source.status.lastError" />

        <ConditionsPanel
          :conditions="source.status?.conditions ?? []"
          :generation="source.metadata.generation"
          :observed-generation="source.status?.observedGeneration"
          empty-text="This AnalyticsSource has not been synced yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
