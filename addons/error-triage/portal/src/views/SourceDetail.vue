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
import { errorMessage, type ErrorTriageAPI } from '../api'
import { sourceStatus, sourceStatusTone, type ErrorSource } from '../addon'
import type { AssistantEvent, ErrorTriageContext } from '../context'
import { askToDeleteSource, removeSource } from './remove'

const props = defineProps<{
  api: ErrorTriageAPI
  ctx: ErrorTriageContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const source = ref<ErrorSource | null>(null)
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
    error.value = isKubeNotFound(e) ? `There is no ErrorSource ${props.name} in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchSources(props.name)] }), load)

const citedHere = computed(() => props.cited?.resource === 'errorsources' && props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.resource === 'errorsources' && event.name === props.name) void load()
})

const status = computed(() => (source.value ? sourceStatus(source.value) : ''))

async function destroy() {
  if (!(await askToDeleteSource(props.name, source.value?.spec?.displayName))) return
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
    :title="source?.spec?.displayName || name"
    kind="ErrorSource"
    :loaded="loaded && !!source"
    :loading="loading"
    :error="error"
    :stale="!!source && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status>
      <StatusBadge :status="status" :tone="sourceStatusTone(status)" />
    </template>
    <template #actions>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !source" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="et-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply. Showing current source state."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <InlineNotification
        v-if="source?.status?.lastError"
        tone="error"
        :message="source.status.lastError"
      />

      <template v-if="source">
        <ResourceSectionCard title="Configuration" description="Provider settings and sync cadence.">
          <dl class="et-facts">
            <dt>Object name</dt>
            <dd class="et-mono">{{ source.metadata.name }}</dd>
            <dt>Provider</dt>
            <dd><span class="k-badge">{{ source.spec?.provider || 'mock' }}</span></dd>
            <dt>Organization</dt>
            <dd>{{ source.spec?.organization || '—' }}</dd>
            <dt>Project</dt>
            <dd>{{ source.spec?.project || '—' }}</dd>
            <dt>Base URL</dt>
            <dd class="et-mono">{{ source.spec?.baseURL || 'Default provider endpoint' }}</dd>
            <dt>Secret ref</dt>
            <dd class="et-mono">{{ source.spec?.secretRef ? `default/${source.spec.secretRef}` : '—' }}</dd>
            <dt>Poll interval</dt>
            <dd>{{ source.spec?.pollIntervalMinutes ?? 5 }} minutes</dd>
            <dt>Open issues</dt>
            <dd class="et-mono">{{ source.status?.openIssueCount ?? 0 }}</dd>
            <dt>Last synced</dt>
            <dd>
              <ResourceTimestamp v-if="source.status?.lastSyncedAt" :value="source.status.lastSyncedAt" label="Synced" />
              <span v-else>Never</span>
            </dd>
          </dl>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="source.status?.conditions ?? []"
          :generation="source.metadata.generation"
          :observed-generation="source.status?.observedGeneration"
          empty-text="The add-on has not reported on this ErrorSource yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
