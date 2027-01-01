<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection, useWatchRefresh } from '@portal/portalkit/useWatch'
import { MessageSquare, Plus } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { errorMessage, type OnCallAPI } from '../api'
import { incidentPhase, phaseTone, severityTone, type Incident, type IncidentSummary } from '../addon'
import { canAskAssistant, type OnCallContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: OnCallAPI
  ctx: OnCallContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items, synced, error } = useWatchedCollection<Incident>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchIncidents(),
}))

const summary = ref<IncidentSummary | null>(null)
const summaryError = ref<string | null>(null)

async function loadSummary() {
  try {
    summary.value = await props.api.summary()
    summaryError.value = null
  } catch (e) {
    summaryError.value = errorMessage(e)
  }
}
void loadSummary()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchIncidents()] }), loadSummary)

const phaseFilter = ref<'All' | 'Triggered' | 'Acknowledged' | 'Resolved'>('All')
const severityFilter = ref('all')

const severityOptions = [
  { value: 'all', label: 'All severities' },
  { value: 'sev1', label: 'SEV1' },
  { value: 'sev2', label: 'SEV2' },
  { value: 'sev3', label: 'SEV3' },
  { value: 'sev4', label: 'SEV4' },
]

const phases = ['All', 'Triggered', 'Acknowledged', 'Resolved'] as const

const actionError = ref('')
const busyName = ref('')
const pendingAction = ref<{ kind: 'escalate' | 'resolve'; name: string; title: string } | null>(null)
const escalateTarget = ref('')
const actionNote = ref('')
const postmortemDraft = ref('')
const actionSubmitting = ref(false)

const statCards = computed(() => {
  const s = summary.value
  return [
    { id: 'open', label: 'Open', value: String(s?.open ?? items.value.filter(i => incidentPhase(i) !== 'Resolved').length) },
    { id: 'triggered', label: 'Triggered', value: String(s?.byPhase?.Triggered ?? items.value.filter(i => incidentPhase(i) === 'Triggered').length) },
    { id: 'acknowledged', label: 'Acknowledged', value: String(s?.byPhase?.Acknowledged ?? items.value.filter(i => incidentPhase(i) === 'Acknowledged').length) },
    { id: 'sev1', label: 'SEV1', value: String(s?.bySeverity?.sev1 ?? items.value.filter(i => i.spec?.severity === 'sev1').length) },
  ]
})

const filtered = computed(() => {
  return items.value.filter(inc => {
    const phase = incidentPhase(inc)
    if (phaseFilter.value !== 'All' && phase !== phaseFilter.value) return false
    if (severityFilter.value !== 'all' && inc.spec?.severity !== severityFilter.value) return false
    return true
  })
})

const columns = [
  { key: 'title', label: 'Incident', primary: true },
  { key: 'severity', label: 'Severity' },
  { key: 'phase', label: 'Phase' },
  { key: 'service', label: 'Service' },
  { key: 'affectedEdge', label: 'Edge' },
  { key: 'connectionRef', label: 'Connection' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() =>
  filtered.value.map(inc => ({
    name: inc.metadata.name,
    title: inc.spec?.title ?? inc.metadata.name,
    severity: inc.spec?.severity ?? 'sev3',
    phase: incidentPhase(inc),
    service: inc.spec?.service ?? '—',
    affectedEdge: inc.spec?.affectedEdge ?? '—',
    connectionRef: inc.spec?.connectionRef ?? '—',
    actions: '',
  })),
)

const detail = (name: unknown) => routePath({ page: 'incident-detail', name: String(name) })

async function quickAck(row: Record<string, unknown>) {
  const name = String(row.name)
  actionError.value = ''
  busyName.value = name
  try {
    await props.api.ackIncident(name)
    toast('info', `Acknowledged ${name}.`)
    void loadSummary()
  } catch (e) {
    actionError.value = `Could not acknowledge ${name}: ${errorMessage(e)}`
  } finally {
    busyName.value = ''
  }
}

function openEscalate(row: Record<string, unknown>) {
  actionError.value = ''
  escalateTarget.value = ''
  actionNote.value = ''
  pendingAction.value = { kind: 'escalate', name: String(row.name), title: String(row.title) }
}

function openResolve(row: Record<string, unknown>) {
  actionError.value = ''
  actionNote.value = ''
  postmortemDraft.value = ''
  pendingAction.value = { kind: 'resolve', name: String(row.name), title: String(row.title) }
}

async function submitPendingAction() {
  if (!pendingAction.value) return
  const { kind, name } = pendingAction.value
  actionError.value = ''
  if (kind === 'escalate' && !escalateTarget.value.trim()) {
    actionError.value = 'Escalation target is required.'
    return
  }
  if (kind === 'resolve' && !actionNote.value.trim()) {
    actionError.value = 'Resolution note is required.'
    return
  }
  actionSubmitting.value = true
  try {
    if (kind === 'escalate') {
      await props.api.escalateIncident(name, escalateTarget.value, actionNote.value)
      toast('info', `Escalated ${name} to ${escalateTarget.value.trim()}.`)
    } else {
      await props.api.resolveIncident(name, actionNote.value, postmortemDraft.value)
      toast('info', `Resolved ${name}.`)
    }
    pendingAction.value = null
    void loadSummary()
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    actionSubmitting.value = false
  }
}

const showAsk = computed(() => canAskAssistant(props.ctx))
function ask() {
  props.ctx.askAssistant?.('List the open on-call incidents in this workspace, prioritize SEV1/SEV2 items, and summarize recent timeline activity.')
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Incidents"
    subtitle="Track active and resolved incidents across this workspace, with timeline events stored in Postgres."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <a class="k-btn k-btn--ghost" :href="href('connections')" @click="go('connections', $event)">
        Connections
      </a>
      <a class="k-btn k-btn--primary" :href="href('incidents/new')" @click="go('incidents/new', $event)">
        <Plus :size="14" aria-hidden="true" /> New incident
      </a>
    </template>

    <div class="oc-sections">
      <ResourceStatCards :cards="statCards" aria-label="Incident summary" />

      <InlineNotification v-if="summaryError" tone="warning" :message="`Summary endpoint unavailable: ${summaryError}`" />
      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <form v-if="pendingAction" class="oc-action-panel" @submit.prevent="submitPendingAction">
        <h3 class="oc-action-panel__title">
          {{ pendingAction.kind === 'escalate' ? `Escalate ${pendingAction.name}` : `Resolve ${pendingAction.name}` }}
        </h3>
        <p class="oc-field-hint">{{ pendingAction.title }}</p>
        <label v-if="pendingAction.kind === 'escalate'" class="oc-field" for="inc-esc-target">
          <span class="oc-field-label">Escalation target</span>
          <input id="inc-esc-target" v-model="escalateTarget" class="k-input" placeholder="e.g. sre-lead or database-oncall" required />
        </label>
        <label class="oc-field" for="inc-action-note">
          <span class="oc-field-label">{{ pendingAction.kind === 'escalate' ? 'Note (optional)' : 'Resolution note' }}</span>
          <textarea id="inc-action-note" v-model="actionNote" class="k-input" rows="2" :placeholder="pendingAction.kind === 'escalate' ? 'Context for the responder…' : 'How was the incident mitigated?'" />
        </label>
        <label v-if="pendingAction.kind === 'resolve'" class="oc-field" for="inc-pm-draft">
          <span class="oc-field-label">Postmortem draft (optional)</span>
          <textarea id="inc-pm-draft" v-model="postmortemDraft" class="k-input" rows="3" placeholder="Optional markdown summary of root cause and follow-ups…" />
        </label>
        <div class="oc-action-panel__footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="actionSubmitting" @click="pendingAction = null">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="actionSubmitting">
            {{ actionSubmitting ? 'Saving…' : pendingAction.kind === 'escalate' ? 'Confirm escalate' : 'Confirm resolve' }}
          </button>
        </div>
      </form>

      <ResourceSectionCard title="Workspace incidents" description="Filter by lifecycle phase or severity.">
        <div class="oc-toolbar">
          <div class="oc-tabs" role="tablist" aria-label="Filter incidents by phase">
            <button
              v-for="p in phases"
              :key="p"
              type="button"
              role="tab"
              :aria-selected="phaseFilter === p"
              class="oc-tab"
              :class="{ 'oc-tab--active': phaseFilter === p }"
              @click="phaseFilter = p"
            >
              {{ p }}
            </button>
          </div>
          <div class="oc-filter-select">
            <FormSelect v-model="severityFilter" :options="severityOptions" aria-label="Filter by severity" compact />
          </div>
        </div>

        <ResourceTable
          :columns="columns"
          :rows="rows"
          aria-label="Incidents"
          row-key="name"
          searchable
          search-placeholder="Search incidents…"
          :loaded="synced"
          empty-text="No incidents match the current filter. Create one or seed demo incidents from Connections."
          :row-aria-label="(row) => `Open incident ${String(row.title)}`"
          @row-click="(row) => go(detail(row.name))"
        >
          <template #title="{ row }">
            <a class="k-btn k-btn--ghost k-table-resource-link" :href="href(detail(row.name))" @click.stop="go(detail(row.name), $event)">
              {{ row.title }}
            </a>
          </template>
          <template #severity="{ value }">
            <StatusBadge class="oc-sev-badge" :status="String(value).toUpperCase()" :tone="severityTone(String(value))" />
          </template>
          <template #phase="{ value }">
            <StatusBadge :status="String(value)" :tone="phaseTone(String(value))" />
          </template>
          <template #actions="{ row }">
            <div class="oc-row-actions" @click.stop>
              <button
                v-if="row.phase === 'Triggered'"
                class="k-btn k-btn--ghost"
                type="button"
                :disabled="busyName === String(row.name)"
                @click="quickAck(row)"
              >
                Ack
              </button>
              <button
                v-if="row.phase !== 'Resolved'"
                class="k-btn k-btn--ghost"
                type="button"
                @click="openEscalate(row)"
              >
                Escalate
              </button>
              <button
                v-if="row.phase !== 'Resolved'"
                class="k-btn k-btn--primary"
                type="button"
                @click="openResolve(row)"
              >
                Resolve
              </button>
            </div>
          </template>
        </ResourceTable>
      </ResourceSectionCard>
    </div>
  </ResourcePage>
</template>
