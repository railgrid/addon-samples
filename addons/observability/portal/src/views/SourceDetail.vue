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
import { sourceStatus, type TelemetrySource } from '../addon'
import { errorMessage, type ObservabilityAPI } from '../api'
import type { AssistantEvent, ObservabilityContext } from '../context'
import { askToDeleteSource, removeSource } from './remove'

const props = defineProps<{
  api: ObservabilityAPI
  ctx: ObservabilityContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const source = ref<TelemetrySource | null>(null)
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
    error.value = isKubeNotFound(e) ? `TelemetrySource ${props.name} was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.sourcesWatchTarget(props.name)] }), load)

const status = computed(() => (source.value ? sourceStatus(source.value) : ''))
const citedHere = computed(() => props.cited?.resource === 'telemetrysources' && props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.resource === 'telemetrysources' && event?.name === props.name) void load()
})

async function destroy() {
  if (!(await askToDeleteSource(props.name))) return
  deleting.value = true
  try {
    await removeSource(props.api, props.name, source.value?.metadata.uid)
    props.go('silences', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('silences') ?? ''" @back="go('silences', $event)">Silences &amp; Sources</ResourceBackLink>
  <ResourcePage
    :title="name"
    kind="TelemetrySource"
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

    <div class="obs-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />
      <template v-if="source">
        <ResourceSectionCard title="Configuration" description="Provider settings and sync cadence.">
          <dl class="obs-facts">
            <dt>Display name</dt><dd>{{ source.spec?.displayName || '—' }}</dd>
            <dt>Provider</dt><dd>{{ source.spec?.provider || 'mock' }}</dd>
            <dt>Base URL</dt><dd>{{ source.spec?.baseURL || '—' }}</dd>
            <dt>Secret ref</dt><dd>{{ source.spec?.secretRef || '—' }}</dd>
            <dt>Poll interval</dt><dd>{{ source.spec?.pollIntervalMinutes ?? 5 }} min</dd>
          </dl>
        </ResourceSectionCard>
        <ResourceSectionCard title="Sync Status" description="Latest monitor counts persisted in Postgres.">
          <dl class="obs-facts">
            <dt>Monitors synced</dt><dd>{{ source.status?.monitorCount ?? 0 }}</dd>
            <dt>Firing alerts</dt><dd>{{ source.status?.firingCount ?? 0 }}</dd>
            <dt>Last synced</dt>
            <dd>
              <ResourceTimestamp v-if="source.status?.lastSyncedAt" :value="source.status.lastSyncedAt" label="Synced" />
              <span v-else>—</span>
            </dd>
            <dt>Last error</dt><dd>{{ source.status?.lastError || 'None' }}</dd>
          </dl>
        </ResourceSectionCard>
        <ConditionsPanel
          :conditions="source.status?.conditions ?? []"
          :generation="source.metadata.generation"
          :observed-generation="source.status?.observedGeneration"
          empty-text="No conditions reported yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
