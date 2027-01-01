<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeAlreadyExists, isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { errorMessage, type OnCallAPI } from '../api'
import { connectionStatus, demoIncidents, type OnCallConnection } from '../addon'
import type { AssistantEvent, OnCallContext } from '../context'
import { askToDeleteConnection, removeConnection } from './remove'

const props = defineProps<{
  api: OnCallAPI
  ctx: OnCallContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const conn = ref<OnCallConnection | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleting = ref(false)
const seeding = ref(false)

async function load() {
  loading.value = true
  try {
    conn.value = await props.api.getConnection(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `Connection ${props.name} was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchConnections(props.name)] }), load)

const citedHere = computed(() => props.cited?.resource === 'oncallconnections' && props.cited?.name === props.name)
watch(() => props.cited, ev => {
  if (ev?.resource === 'oncallconnections' && ev.name === props.name) void load()
})

const status = computed(() => (conn.value ? connectionStatus(conn.value) : ''))

async function seedDemo() {
  seeding.value = true
  try {
    let created = 0
    for (const inc of demoIncidents(props.name)) {
      try {
        await props.api.createIncident(inc)
        created += 1
      } catch (e) {
        if (!isKubeAlreadyExists(e)) throw e
      }
    }
    toast('info', created > 0 ? `Seeded ${created} demo incidents.` : 'Demo incidents already exist.')
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    seeding.value = false
  }
}

async function destroy() {
  if (!(await askToDeleteConnection(props.name))) return
  deleting.value = true
  try {
    await removeConnection(props.api, props.name, conn.value?.metadata.uid)
    props.go('connections', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('connections') ?? ''" @back="go('connections', $event)">Connections</ResourceBackLink>
  <ResourcePage
    :title="conn?.spec?.displayName || name"
    kind="OnCallConnection"
    :loaded="loaded && !!conn"
    :loading="loading"
    :error="error"
    :stale="!!conn && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status><StatusBadge :status="status" /></template>
    <template #actions>
      <button v-if="conn && (conn.spec?.provider ?? 'mock') === 'mock'" class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemo">
        {{ seeding ? 'Seeding…' : 'Seed Demo Incidents' }}
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !conn" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="oc-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />
      <template v-if="conn">
        <ResourceSectionCard title="Connection details" description="Provider settings and latest validation/sync status.">
          <dl class="oc-facts">
            <dt>Object name</dt><dd>{{ conn.metadata.name }}</dd>
            <dt>Provider</dt><dd>{{ conn.spec?.provider || 'mock' }}</dd>
            <dt>Secret ref</dt><dd>{{ conn.spec?.secretRef ? `default/${conn.spec.secretRef}` : '—' }}</dd>
            <dt>Service IDs</dt><dd>{{ conn.spec?.serviceIDs?.join(', ') || 'All services' }}</dd>
            <dt>Poll interval</dt><dd>{{ conn.spec?.pollIntervalMinutes ?? 5 }} min</dd>
            <dt>Active incidents reported</dt><dd>{{ conn.status?.incidentCount ?? 0 }}</dd>
            <dt>Last synced</dt>
            <dd>
              <ResourceTimestamp v-if="conn.status?.lastSyncedAt" :value="conn.status.lastSyncedAt" label="Last synced" />
              <span v-else>—</span>
            </dd>
            <dt>Last error</dt><dd>{{ conn.status?.lastError || '—' }}</dd>
          </dl>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="conn.status?.conditions ?? []"
          :generation="conn.metadata.generation"
          :observed-generation="conn.status?.observedGeneration"
          empty-text="Waiting for controller validation."
        />
      </template>
    </div>
  </ResourcePage>
</template>
