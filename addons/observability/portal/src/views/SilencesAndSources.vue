<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import Tabs, { type PortalTabItem } from '@portal/portalkit/Tabs.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Check, Plus, Sparkles, X } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  newDemoTelemetrySource,
  silencePhase,
  silenceTone,
  sourceStatus,
  type SilenceRequest,
  type TelemetrySource,
} from '../addon'
import { errorMessage, type ObservabilityAPI } from '../api'
import type { ObservabilityContext } from '../context'
import { routePath } from '../routes'
import { askToDeleteSilence, askToDeleteSource, removeSilence, removeSource } from './remove'

const props = defineProps<{
  api: ObservabilityAPI
  ctx: ObservabilityContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items: silences, synced: silencesLoaded, error: silencesError } = useWatchedCollection<SilenceRequest>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.silencesWatchTarget(),
}))
const { items: sources, synced: sourcesLoaded, error: sourcesError } = useWatchedCollection<TelemetrySource>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.sourcesWatchTarget(),
}))

const silenceTab = ref('pending')
const actionError = ref('')
const busyName = ref('')
const creatingDemo = ref(false)
const rejectingName = ref('')
const rejectNote = ref('')

const pendingSilences = computed(() => silences.value.filter(s => silencePhase(s) === 'PendingApproval'))
const activeSilences = computed(() => silences.value.filter(s => silencePhase(s) === 'Active'))
const historySilences = computed(() => silences.value.filter(s => {
  const phase = silencePhase(s)
  return phase !== 'PendingApproval' && phase !== 'Active'
}))

const tabs = computed<PortalTabItem[]>(() => [
  { id: 'pending', label: 'Pending Approval', count: pendingSilences.value.length, countTone: pendingSilences.value.length > 0 ? 'attention' : 'default' },
  { id: 'active', label: 'Active', count: activeSilences.value.length },
  { id: 'history', label: 'History', count: historySilences.value.length },
])

const visibleSilences = computed(() => {
  const list = silenceTab.value === 'pending'
    ? pendingSilences.value
    : silenceTab.value === 'active'
      ? activeSilences.value
      : historySilences.value
  return list.map(sr => ({
    name: sr.metadata.name,
    uid: sr.metadata.uid,
    monitor: sr.spec?.monitorName || sr.spec?.monitorID || '',
    sourceRef: sr.spec?.sourceRef || '',
    duration: `${sr.spec?.durationMinutes ?? 30}m`,
    phase: silencePhase(sr),
    reason: sr.spec?.reason || '',
    expiresAt: sr.status?.expiresAt || '',
    actions: '',
  }))
})

const silenceColumns = [
  { key: 'name', label: 'Request', primary: true },
  { key: 'monitor', label: 'Monitor' },
  { key: 'sourceRef', label: 'Source' },
  { key: 'duration', label: 'Duration' },
  { key: 'phase', label: 'Phase' },
  { key: 'expiresAt', label: 'Expires' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const sourceColumns = [
  { key: 'name', label: 'Name', primary: true },
  { key: 'provider', label: 'Provider' },
  { key: 'monitorCount', label: 'Monitors' },
  { key: 'firingCount', label: 'Firing' },
  { key: 'lastSyncedAt', label: 'Last Synced' },
  { key: 'status', label: 'Status' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const sourceRows = computed(() => sources.value.map(src => ({
  name: src.metadata.name,
  uid: src.metadata.uid,
  provider: src.spec?.provider || 'mock',
  monitorCount: src.status?.monitorCount ?? 0,
  firingCount: src.status?.firingCount ?? 0,
  lastSyncedAt: src.status?.lastSyncedAt || '',
  status: sourceStatus(src),
  actions: '',
})))

async function addDemoSource() {
  creatingDemo.value = true
  actionError.value = ''
  try {
    const name = sources.value.some(s => s.metadata.name === 'demo-telemetry')
      ? `demo-telemetry-${Math.floor(Date.now() / 1000) % 10000}`
      : 'demo-telemetry'
    await props.api.createSource(newDemoTelemetrySource(name))
    toast('ok', `Added demo telemetry source ${name}.`)
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    creatingDemo.value = false
  }
}

async function approve(name: string) {
  busyName.value = name
  actionError.value = ''
  try {
    await props.api.approveSilence(name, 'Approved in console.')
    toast('ok', `Silence ${name} approved.`)
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    busyName.value = ''
  }
}

function startReject(name: string) {
  rejectingName.value = name
  rejectNote.value = ''
}

async function submitReject() {
  if (!rejectingName.value || !rejectNote.value.trim()) {
    actionError.value = 'Enter a reason before rejecting a silence request.'
    return
  }
  busyName.value = rejectingName.value
  actionError.value = ''
  try {
    await props.api.rejectSilence(rejectingName.value, rejectNote.value.trim())
    toast('info', `Silence ${rejectingName.value} rejected.`)
    rejectingName.value = ''
    rejectNote.value = ''
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    busyName.value = ''
  }
}

async function revoke(name: string) {
  busyName.value = name
  actionError.value = ''
  try {
    await props.api.revokeSilence(name, 'Revoked in console.')
    toast('info', `Silence ${name} revoked.`)
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    busyName.value = ''
  }
}

async function deleteSilenceRow(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDeleteSilence(name))) return
  try {
    await removeSilence(props.api, name, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    actionError.value = errorMessage(e)
  }
}

async function deleteSourceRow(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDeleteSource(name))) return
  try {
    await removeSource(props.api, name, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    actionError.value = errorMessage(e)
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Silences & Sources"
    subtitle="Approve, reject, or revoke silence requests drafted by operators or assistants, and manage TelemetrySources."
    :loaded="silencesLoaded && sourcesLoaded"
    :error="silencesError || sourcesError || null"
    :stale="(silencesLoaded || sourcesLoaded) && !!(silencesError || sourcesError)"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="creatingDemo" @click="addDemoSource">
        <Sparkles :size="14" aria-hidden="true" /> {{ creatingDemo ? 'Adding…' : 'Add Demo Telemetry Source' }}
      </button>
      <a class="k-btn k-btn--primary" :href="href('sources/new')" @click="go('sources/new', $event)">
        <Plus :size="14" aria-hidden="true" /> New source
      </a>
    </template>

    <div class="obs-sections">
      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <ResourceSectionCard title="Silence Approval Queue" description="Assistants can only draft PendingApproval requests; humans control activation.">
        <div class="obs-toolbar">
          <Tabs v-model="silenceTab" :tabs="tabs" variant="secondary" mode="tablist" aria-label="Silence phases" />
        </div>

        <ResourceTable
          :columns="silenceColumns"
          :rows="visibleSilences"
          variant="simple"
          aria-label="Silence requests"
          row-key="name"
          :loaded="silencesLoaded"
          empty-text="No silence requests in this view."
          @row-click="(row) => go(routePath({ page: 'silence-detail', name: String(row.name) }))"
        >
          <template #name="{ value }">
            <a
              class="k-btn k-btn--text"
              :href="href(routePath({ page: 'silence-detail', name: String(value) }))"
              @click.stop="go(routePath({ page: 'silence-detail', name: String(value) }), $event)"
            >
              {{ value }}
            </a>
          </template>
          <template #phase="{ value }">
            <StatusBadge :status="String(value)" :tone="silenceTone(String(value) as any)" />
          </template>
          <template #expiresAt="{ value }">
            <ResourceTimestamp v-if="value" :value="String(value)" label="Expires" />
            <span v-else>—</span>
          </template>
          <template #actions="{ row }">
            <div class="obs-row-actions">
              <template v-if="String(row.phase) === 'PendingApproval'">
                <button
                  class="k-btn k-btn--primary"
                  type="button"
                  :disabled="busyName === String(row.name)"
                  @click.stop="approve(String(row.name))"
                >
                  <Check :size="13" aria-hidden="true" /> Approve
                </button>
                <button
                  class="k-btn k-btn--danger"
                  type="button"
                  :disabled="busyName === String(row.name)"
                  @click.stop="startReject(String(row.name))"
                >
                  <X :size="13" aria-hidden="true" /> Reject
                </button>
              </template>
              <button
                v-else-if="String(row.phase) === 'Active'"
                class="k-btn k-btn--danger"
                type="button"
                :disabled="busyName === String(row.name)"
                @click.stop="revoke(String(row.name))"
              >
                Revoke
              </button>
              <ResourceTableDeleteButton
                :label="`Delete silence ${String(row.name)}`"
                @click="deleteSilenceRow(row)"
              />
            </div>
          </template>
        </ResourceTable>

        <form v-if="rejectingName" class="obs-note-box" @submit.prevent="submitReject">
          <label class="obs-field-label" for="obs-reject-note">Rejection note for {{ rejectingName }}</label>
          <input
            id="obs-reject-note"
            v-model="rejectNote"
            class="k-input"
            placeholder="Explain why this silence request is rejected"
            required
          />
          <div class="obs-action-bar">
            <button class="k-btn k-btn--danger" type="submit" :disabled="busyName === rejectingName">Confirm reject</button>
            <button class="k-btn k-btn--ghost" type="button" @click="rejectingName = ''">Cancel</button>
          </div>
        </form>
      </ResourceSectionCard>

      <ResourceSectionCard title="Telemetry Sources" description="Each source polls monitors into workspace-scoped Postgres on its configured interval.">
        <ResourceTable
          :columns="sourceColumns"
          :rows="sourceRows"
          variant="simple"
          aria-label="Telemetry sources"
          row-key="name"
          :loaded="sourcesLoaded"
          empty-text="No telemetry sources yet. Click Add Demo Telemetry Source to get started."
          @row-click="(row) => go(routePath({ page: 'source-detail', name: String(row.name) }))"
        >
          <template #name="{ value }">
            <a
              class="k-btn k-btn--text"
              :href="href(routePath({ page: 'source-detail', name: String(value) }))"
              @click.stop="go(routePath({ page: 'source-detail', name: String(value) }), $event)"
            >
              {{ value }}
            </a>
          </template>
          <template #lastSyncedAt="{ value }">
            <ResourceTimestamp v-if="value" :value="String(value)" label="Synced" />
            <span v-else>—</span>
          </template>
          <template #status="{ value }">
            <StatusBadge :status="String(value)" />
          </template>
          <template #actions="{ row }">
            <div class="obs-row-actions">
              <ResourceTableDeleteButton
                :label="`Delete telemetry source ${String(row.name)}`"
                @click="deleteSourceRow(row)"
              />
            </div>
          </template>
        </ResourceTable>
      </ResourceSectionCard>
    </div>
  </ResourcePage>
</template>
