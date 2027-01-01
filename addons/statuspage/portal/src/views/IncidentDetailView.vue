<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  BookOpen,
  Bot,
  CheckCircle2,
  Copy,
  Download,
  ExternalLink,
  Headphones,
  MessageSquareText,
  Send,
  TerminalSquare,
  Trash2,
  Wrench,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import {
  ANNOTATION_FACTORY_PIPELINE,
  ANNOTATION_FACTORY_WORKITEM,
  ANNOTATION_POSTMORTEM_DOC,
  ANNOTATION_POSTMORTEM_TITLE,
  INCIDENT_STATUS_OPTIONS,
  buildCustomerCommsTemplates,
  formatDuration,
  incidentImpactLabel,
  incidentImpactTone,
  incidentStatusLabel,
  incidentStatusTone,
  type IncidentStatus,
  type IncidentUpdate,
  type IntegrationsResponse,
  type StatusIncident,
} from '../addon'
import { envelopeResult, errorMessage, type StatuspageAPI } from '../api'
import IncidentCopilotDrawer from '../components/IncidentCopilotDrawer.vue'
import type { AssistantEvent, StatuspageContext } from '../context'
import { downloadMarkdown } from '../lib/export'
import {
  correlateHelpdeskTickets,
  correlateRunbooks,
  helpdeskTicketHref,
  loadHelpdeskDirectory,
  loadRunbooksDirectory,
  runbookHref,
  type HelpdeskDirectory,
  type RunbooksDirectory,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: StatuspageAPI
  ctx: StatuspageContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const emit = defineEmits<{ dismissCited: [] }>()

const incident = ref<StatusIncident | null>(null)
const updates = ref<IncidentUpdate[]>([])
const integrations = ref<IntegrationsResponse | null>(null)
const helpdesk = ref<HelpdeskDirectory | null>(null)
const runbooks = ref<RunbooksDirectory | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const updateStatus = ref<IncidentStatus>('investigating')
const updateMessage = ref('')
const posting = ref(false)

const resolveOpen = ref(false)
const resolveMessage = ref('')
const resolvePostmortem = ref('')
const resolving = ref(false)

const copilotOpen = ref(false)
const activeTemplatePhase = ref<IncidentStatus>('investigating')

// Worksuite postmortem modal
const pmOpen = ref(false)
const pmBusy = ref(false)
const pmUserBusy = ref(false)
const pmError = ref<string | null>(null)
const pmEditExpanded = ref(false)
const pmFallback = ref<{
  reason: string
  library: string
  document: string
  title: string
  markdown: string
  userError?: string
} | null>(null)
const pmForm = reactive({
  library: '',
  title: '',
  rootCause: '',
  mitigation: '',
  actionItems: '',
})

// Factory Draft follow-up modal
const wiOpen = ref(false)
const wiBusy = ref(false)
const wiError = ref<string | null>(null)
const wiEditExpanded = ref(false)
const wiFallback = ref<{
  schemaLag: boolean
  reason: string
  yaml: string
  json: string
} | null>(null)
const wiForm = reactive({
  pipelineRef: '',
  title: '',
  description: '',
  acceptanceCriteria: '',
})

function syncViewState(): void {
  if (!props.ctx.publishViewState) return
  props.ctx.publishViewState({
    mode: copilotOpen.value ? 'statuspage-incident-copilot' : 'statuspage-incident-detail',
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['statuspage', 'incidents'] } : {}),
  })
}
watch(copilotOpen, syncViewState, { immediate: true })
onBeforeUnmount(() => props.ctx.publishViewState?.(null))

async function loadIntegrations(): Promise<void> {
  const [integ, hd, rb] = await Promise.all([
    props.api.integrations().catch(() => null),
    loadHelpdeskDirectory(props.ctx),
    loadRunbooksDirectory(props.ctx),
  ])
  integrations.value = integ
  helpdesk.value = hd
  runbooks.value = rb
}

async function load(): Promise<void> {
  loading.value = true
  try {
    const inc = await props.api.getIncident(props.name)
    incident.value = inc
    const currentStatus = inc.spec?.status || 'investigating'
    updateStatus.value = currentStatus
    activeTemplatePhase.value = currentStatus
    const resp = await props.api.updates({ incidentUID: inc.metadata.uid, incident: inc.metadata.name })
    updates.value = resp.updates || []
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
void loadIntegrations()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }), load)

watch(
  () => props.cited,
  c => {
    if (c?.type === 'resource' && c.resource === 'statusincidents' && c.name === props.name) {
      void load()
    }
  },
)

const phases: ReadonlyArray<{ key: IncidentStatus; label: string }> = [
  { key: 'investigating', label: 'Investigating' },
  { key: 'identified', label: 'Identified' },
  { key: 'monitoring', label: 'Monitoring' },
  { key: 'resolved', label: 'Resolved' },
]

const currentPhaseIdx = computed(() => {
  const st = incident.value?.spec?.status || 'investigating'
  const idx = phases.findIndex(p => p.key === st)
  return idx >= 0 ? idx : 0
})

const isResolved = computed(() => incident.value?.spec?.status === 'resolved')
const showCited = computed(() => props.cited?.type === 'resource' && props.cited.resource === 'statusincidents' && props.cited.name === props.name)

const linkedPostmortemDoc = computed(() => incident.value?.metadata.annotations?.[ANNOTATION_POSTMORTEM_DOC] || '')
const linkedPostmortemTitle = computed(() => incident.value?.metadata.annotations?.[ANNOTATION_POSTMORTEM_TITLE] || '')
const linkedWorkItem = computed(() => incident.value?.metadata.annotations?.[ANNOTATION_FACTORY_WORKITEM] || '')
const linkedPipeline = computed(() => incident.value?.metadata.annotations?.[ANNOTATION_FACTORY_PIPELINE] || '')

const ticketSpike = computed(() =>
  incident.value ? correlateHelpdeskTickets(helpdesk.value, incident.value) : null,
)
const matchedRunbooks = computed(() =>
  incident.value ? correlateRunbooks(runbooks.value, incident.value) : [],
)

const commsTemplates = computed(() => {
  if (!incident.value) return []
  return buildCustomerCommsTemplates({
    title: incident.value.spec?.title || incident.value.metadata.name,
    affectedComponents: incident.value.spec?.affectedComponents ?? [],
    impact: incident.value.spec?.impact,
  })
})
const activeTemplate = computed(() =>
  commsTemplates.value.find(t => t.phase === activeTemplatePhase.value) ?? commsTemplates.value[0] ?? null,
)

const libraryOptions = computed<FormSelectOption[]>(() => {
  const libs = integrations.value?.worksuite?.libraries ?? []
  return [
    { value: '', label: libs.length ? `${libs[0].name} (auto)` : 'default (virtual library)' },
    ...libs.map(l => ({ value: l.name, label: l.title ? `${l.title} (${l.name})` : l.name })),
  ]
})

const pipelineOptions = computed<FormSelectOption[]>(() => {
  const pipes = integrations.value?.factory?.pipelines ?? []
  return pipes.map(p => ({
    value: p.name,
    label: p.displayName ? `${p.displayName} (${p.name})` : p.name,
  }))
})

async function copyText(text: string, label: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    toast('ok', `${label} copied to clipboard.`)
  } catch {
    toast('info', `Select and copy the ${label.toLowerCase()} manually.`)
  }
}

function useTemplate(phase: IncidentStatus, body: string): void {
  updateStatus.value = phase
  updateMessage.value = body
  toast('ok', 'Loaded template into update composer.')
}

async function postUpdate(): Promise<void> {
  const msg = updateMessage.value.trim()
  if (!msg) {
    toast('error', 'Enter an update message before posting.')
    return
  }
  posting.value = true
  try {
    await props.api.postIncidentUpdate(props.name, { status: updateStatus.value, message: msg })
    updateMessage.value = ''
    toast('ok', 'Timeline update posted.')
    await load()
  } catch (e) {
    toast('error', `Could not post update: ${errorMessage(e)}`)
  } finally {
    posting.value = false
  }
}

function openResolve(): void {
  resolveMessage.value = 'Issue has been mitigated and all affected systems are operating normally.'
  resolvePostmortem.value = incident.value?.spec?.postmortemSummary || ''
  resolveOpen.value = true
}

async function confirmResolve(): Promise<void> {
  resolving.value = true
  try {
    await props.api.resolveIncident(props.name, {
      message: resolveMessage.value.trim(),
      postmortemSummary: resolvePostmortem.value.trim(),
    })
    resolveOpen.value = false
    toast('ok', 'Incident resolved and postmortem saved.')
    await load()
  } catch (e) {
    toast('error', `Could not resolve incident: ${errorMessage(e)}`)
  } finally {
    resolving.value = false
  }
}

function openPostmortemModal(): void {
  pmError.value = null
  pmFallback.value = null
  pmEditExpanded.value = false
  pmForm.library = ''
  pmForm.title = `Postmortem: ${incident.value?.spec?.title || props.name}`
  pmForm.rootCause = incident.value?.spec?.postmortemSummary || ''
  pmForm.mitigation = ''
  pmForm.actionItems = 'Add synthetic canary or regression test\nUpdate alert threshold and linked mitigation runbook\nTrack engineering fix via Draft Factory WorkItem'
  pmOpen.value = true
}

async function submitPostmortem(): Promise<void> {
  pmError.value = null
  pmFallback.value = null
  pmBusy.value = true
  try {
    const res = await props.api.publishPostmortem(props.name, {
      library: pmForm.library || undefined,
      title: pmForm.title.trim() || undefined,
      rootCause: pmForm.rootCause.trim() || undefined,
      mitigation: pmForm.mitigation.trim() || undefined,
      actionItems: pmForm.actionItems.trim() || undefined,
    })
    if (!res.available) {
      pmFallback.value = {
        reason: res.reason || 'Worksuite is unavailable via the add-on service account.',
        library: res.library || 'default',
        document: res.document || `pm-${props.name}`,
        title: res.title || pmForm.title.trim(),
        markdown: res.previewMarkdown || '',
      }
      return
    }
    pmOpen.value = false
    toast('ok', `Published postmortem "${res.title}" to Worksuite.`)
    await load()
  } catch (e) {
    pmError.value = errorMessage(e)
  } finally {
    pmBusy.value = false
  }
}

async function publishPostmortemWithSession(): Promise<void> {
  const fb = pmFallback.value
  if (!fb || pmUserBusy.value) return
  fb.userError = undefined
  pmUserBusy.value = true
  try {
    const lib = encodeURIComponent(fb.library || 'default')
    const url = `/clusters/${encodeURIComponent(props.ctx.cluster)}/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/${lib}/create-document`
    const res = await props.ctx.fetch(url, {
      method: 'POST',
      credentials: 'same-origin',
      headers: { Accept: 'application/json', 'Content-Type': 'application/json' },
      body: JSON.stringify({
        input: {
          name: fb.document,
          title: fb.title,
          markdown: fb.markdown,
        },
      }),
    })
    const result = await envelopeResult<{ document?: { name?: string } }>(res)
    pmOpen.value = false
    toast('ok', `Published postmortem ${result?.document?.name || fb.document} with your session.`)
    await load()
  } catch (e) {
    fb.userError = `Session publish failed: ${errorMessage(e)}. Copy or download the Markdown below.`
  } finally {
    pmUserBusy.value = false
  }
}

function openWorkItemModal(): void {
  wiError.value = null
  wiFallback.value = null
  wiEditExpanded.value = false
  wiForm.pipelineRef = integrations.value?.factory?.pipelines?.[0]?.name ?? ''
  wiForm.title = `[Remediation] ${incident.value?.spec?.title || props.name}`.slice(0, 180)
  wiForm.description = incident.value?.spec?.postmortemSummary || `Prevent recurrence of incident ${props.name}.`
  wiForm.acceptanceCriteria = 'Fix root cause and add regression test\nVerify monitoring alerts and runbook steps'
  wiOpen.value = true
}

async function submitWorkItem(): Promise<void> {
  wiError.value = null
  wiFallback.value = null
  wiBusy.value = true
  const criteria = wiForm.acceptanceCriteria.split('\n').map(s => s.trim()).filter(Boolean)
  try {
    const res = await props.api.createFollowupWorkItem(props.name, {
      pipelineRef: wiForm.pipelineRef || undefined,
      title: wiForm.title.trim() || undefined,
      description: wiForm.description.trim() || undefined,
      acceptanceCriteria: criteria.length ? criteria : undefined,
    })
    if (!res.available) {
      wiFallback.value = {
        schemaLag: Boolean(res.schemaLag),
        reason: res.reason || 'Factory is unavailable in this workspace.',
        yaml: res.manifestYAML || '',
        json: res.manifestJSON || '',
      }
      return
    }
    wiOpen.value = false
    toast('ok', `Created Draft Factory WorkItem ${res.workItem}.`)
    await load()
  } catch (e) {
    wiError.value = errorMessage(e)
  } finally {
    wiBusy.value = false
  }
}

async function remove(): Promise<void> {
  const ok = await confirmDialog({
    title: 'Delete Incident',
    message: `Delete "${incident.value?.spec?.title || props.name}" and all associated timeline updates from Postgres?`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.removeIncident(props.name, incident.value?.metadata.uid)
    toast('ok', 'Incident deleted.')
    props.go(routePath({ page: 'incidents' }))
  } catch (e) {
    toast('error', `Delete failed: ${errorMessage(e)}`)
  }
}
</script>

<template>
  <div class="sp-stack sp-stack--compact">
    <ResourceBackLink
      label="Back to Incidents"
      :href="href(routePath({ page: 'incidents' })) || '#'"
      @back="go(routePath({ page: 'incidents' }), $event)"
    />
    <ResourcePage
      variant="default"
      :title="incident?.spec?.title || name"
      :subtitle="`Incident ID: ${name}`"
      :loaded="loaded"
      :loading="loading"
      :error="error"
      :stale="loaded && !!error"
      retryable
      @retry="load"
    >
      <template #actions>
      <button v-if="incident" class="k-btn k-btn--ghost" type="button" @click="copilotOpen = true">
        <Bot :size="14" aria-hidden="true" /> Comms Copilot
      </button>
      <button v-if="incident" class="k-btn k-btn--ghost" type="button" @click="openPostmortemModal">
        <BookOpen :size="14" aria-hidden="true" /> Postmortem → Worksuite
      </button>
      <button v-if="incident" class="k-btn k-btn--ghost" type="button" @click="openWorkItemModal">
        <Wrench :size="14" aria-hidden="true" /> Remediation (Draft)
      </button>
      <button v-if="incident && !isResolved" class="k-btn k-btn--primary" type="button" @click="openResolve">
        <CheckCircle2 :size="14" aria-hidden="true" /> Resolve
      </button>
      <button v-if="incident" class="k-btn k-btn--danger" type="button" aria-label="Delete incident" @click="remove">
        <Trash2 :size="14" aria-hidden="true" />
      </button>
    </template>

    <div v-if="incident" class="sp-stack">
      <InlineNotification
        v-if="showCited"
        tone="info"
        message="Opened from assistant citation."
        dismissible
        @dismiss="emit('dismissCited')"
      />

      <!-- Incident Progression Stepper -->
      <div class="sp-stepper" role="list" aria-label="Incident lifecycle progression">
        <div
          v-for="(step, idx) in phases"
          :key="step.key"
          class="sp-step"
          :class="{
            'sp-step--done': idx < currentPhaseIdx || (isResolved && idx === currentPhaseIdx),
            'sp-step--current': idx === currentPhaseIdx && !isResolved,
          }"
          role="listitem"
        >
          <span class="sp-step__index sp-num">{{ idx + 1 }}</span>
          <span class="sp-step__label">{{ step.label }}</span>
        </div>
      </div>

      <div class="sp-detail-grid">
        <div class="sp-stack">
          <ResourceSectionCard title="Incident Summary">
            <dl class="sp-facts">
              <dt>Status</dt>
              <dd><StatusBadge :status="incidentStatusLabel(incident.spec?.status)" :tone="incidentStatusTone(incident.spec?.status)" /></dd>
              <dt>Impact</dt>
              <dd><StatusBadge :status="incidentImpactLabel(incident.spec?.impact)" :tone="incidentImpactTone(incident.spec?.impact)" /></dd>
              <dt>Affected Components</dt>
              <dd>{{ incident.spec?.affectedComponents?.length ? incident.spec.affectedComponents.join(', ') : 'None listed' }}</dd>
              <dt>Started At</dt>
              <dd>
                <ResourceTimestamp v-if="incident.spec?.startedAt || incident.metadata.creationTimestamp" :value="incident.spec?.startedAt || incident.metadata.creationTimestamp || ''" label="Started" />
                <span v-else>—</span>
              </dd>
              <dt>Resolved At</dt>
              <dd>
                <ResourceTimestamp v-if="incident.spec?.resolvedAt" :value="incident.spec.resolvedAt" label="Resolved" />
                <span v-else>Unresolved</span>
              </dd>
              <dt>Duration</dt>
              <dd class="sp-num">{{ formatDuration(incident.status?.durationMinutes) }}</dd>
              <dt>Timeline Updates</dt>
              <dd class="sp-num">{{ updates.length }}</dd>
              <template v-if="linkedPostmortemDoc">
                <dt>Worksuite Postmortem</dt>
                <dd><span class="sp-tag-badge sp-tag-badge--sky">{{ linkedPostmortemTitle || linkedPostmortemDoc }}</span></dd>
              </template>
              <template v-if="linkedWorkItem">
                <dt>Factory Remediation</dt>
                <dd><span class="sp-tag-badge">{{ linkedWorkItem }} · Draft<template v-if="linkedPipeline"> ({{ linkedPipeline }})</template></span></dd>
              </template>
            </dl>
          </ResourceSectionCard>

          <ResourceSectionCard v-if="incident.spec?.postmortemSummary" title="Postmortem Summary">
            <div class="sp-postmortem">{{ incident.spec.postmortemSummary }}</div>
          </ResourceSectionCard>

          <!-- Customer Comms Templates -->
          <ResourceSectionCard
            title="Customer Comms Templates"
            description="Pre-drafted blame-free status updates tailored to this incident's scope."
          >
            <div class="sp-stack sp-stack--compact">
              <div class="sp-chip-row" role="tablist" aria-label="Comms template phase">
                <button
                  v-for="tpl in commsTemplates"
                  :key="tpl.phase"
                  type="button"
                  class="sp-chip"
                  :class="{ 'sp-chip--active': activeTemplatePhase === tpl.phase }"
                  @click="activeTemplatePhase = tpl.phase"
                >
                  {{ tpl.label }}
                </button>
              </div>
              <div v-if="activeTemplate" class="sp-template-box">
                <p class="sp-template-box__body">{{ activeTemplate.body }}</p>
                <div class="sp-inline-actions">
                  <button
                    type="button"
                    class="k-btn k-btn--ghost"
                    @click="copyText(activeTemplate.body, `${activeTemplate.label} template`)"
                  >
                    <Copy :size="13" aria-hidden="true" /> Copy Update
                  </button>
                  <button
                    type="button"
                    class="k-btn k-btn--ghost"
                    @click="useTemplate(activeTemplate.phase, activeTemplate.body)"
                  >
                    <MessageSquareText :size="13" aria-hidden="true" /> Use in Composer
                  </button>
                </div>
              </div>
            </div>
          </ResourceSectionCard>

          <ResourceSectionCard title="Post Timeline Update" description="Append a new status update to the chronological incident log.">
            <form class="sp-form" @submit.prevent="postUpdate">
              <div class="sp-form-row">
                <div class="sp-field">
                  <label class="sp-field-label">Transition Status</label>
                  <FormSelect v-model="updateStatus" :options="INCIDENT_STATUS_OPTIONS" aria-label="Next incident status" />
                </div>
              </div>
              <div class="sp-field">
                <label class="sp-field-label" for="upd-msg">Update Message</label>
                <textarea
                  id="upd-msg"
                  v-model="updateMessage"
                  class="k-input"
                  rows="3"
                  placeholder="Share root cause findings, mitigation progress, or next update ETA…"
                />
              </div>
              <div class="sp-inline-actions" style="justify-content: flex-end">
                <button class="k-btn k-btn--primary" type="submit" :disabled="posting">
                  <Send :size="14" aria-hidden="true" /> {{ posting ? 'Posting…' : 'Post Update' }}
                </button>
              </div>
            </form>
          </ResourceSectionCard>

          <ResourceSectionCard title="Chronological Timeline" description="All updates persisted in Postgres (oldest first).">
            <div v-if="updates.length" class="sp-timeline">
              <div v-for="entry in updates" :key="entry.id" class="sp-timeline__entry">
                <span class="sp-timeline__dot" aria-hidden="true" />
                <div class="sp-timeline__head">
                  <StatusBadge :status="incidentStatusLabel(entry.status)" :tone="incidentStatusTone(entry.status)" />
                  <span class="sp-timeline__author">{{ entry.author }}</span>
                  <span class="sp-timeline__time sp-num"><ResourceTimestamp :value="entry.createdAt" label="Posted" /></span>
                </div>
                <p class="sp-timeline__body">{{ entry.message }}</p>
              </div>
            </div>
            <p v-else class="sp-empty">No timeline updates have been posted yet.</p>
          </ResourceSectionCard>
        </div>

        <!-- Side rail: Correlated Helpdesk Spike + Mitigation Runbooks -->
        <div class="sp-stack">
          <ResourceSectionCard title="Helpdesk Ticket Spike" description="Correlated customer support volume from addon-helpdesk.">
            <template v-if="ticketSpike && ticketSpike.available">
              <div class="sp-spike-stats">
                <div class="sp-spike-stat">
                  <span class="sp-spike-stat__val sp-num">{{ ticketSpike.matchedCount }}</span>
                  <span class="sp-spike-stat__lbl">Matched</span>
                </div>
                <div class="sp-spike-stat">
                  <span class="sp-spike-stat__val sp-num">{{ ticketSpike.openCount }}</span>
                  <span class="sp-spike-stat__lbl">Open</span>
                </div>
                <div class="sp-spike-stat" :class="{ 'sp-spike-stat--danger': ticketSpike.urgentCount > 0 }">
                  <span class="sp-spike-stat__val sp-num">{{ ticketSpike.urgentCount }}</span>
                  <span class="sp-spike-stat__lbl">Urgent</span>
                </div>
                <div class="sp-spike-stat" :class="{ 'sp-spike-stat--danger': ticketSpike.breachedCount > 0 }">
                  <span class="sp-spike-stat__val sp-num">{{ ticketSpike.breachedCount }}</span>
                  <span class="sp-spike-stat__lbl">SLA Breach</span>
                </div>
              </div>
              <div v-if="ticketSpike.isSpike" class="sp-spike-alert">
                <AlertTriangle :size="14" aria-hidden="true" />
                <span>Support spike detected — post a proactive customer update.</span>
              </div>
              <div v-if="ticketSpike.tickets.length" class="sp-event-list" style="margin-top: 10px">
                <a
                  v-for="tk in ticketSpike.tickets.slice(0, 5)"
                  :key="tk.name"
                  class="sp-event-item sp-event-item--clickable sp-event-item--compact"
                  :href="helpdeskTicketHref(ctx, tk.name)"
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <div class="sp-event-item__top">
                    <span class="sp-event-item__title sp-truncate">{{ tk.subject }}</span>
                    <ExternalLink :size="12" aria-hidden="true" />
                  </div>
                  <div class="sp-event-item__meta">
                    <span class="sp-tag-badge" :class="{ 'sp-tag-badge--danger': tk.priority === 'urgent' }">{{ tk.priority }}</span>
                    <span>{{ tk.status }}</span>
                    <span v-if="tk.slaBreached" class="sp-tag-badge sp-tag-badge--danger">SLA Breached</span>
                  </div>
                </a>
              </div>
              <p v-else class="sp-empty" style="padding: 8px 0 0">No correlated support tickets matched this incident.</p>
            </template>
            <div v-else class="sp-muted-box">
              <Headphones :size="15" aria-hidden="true" />
              <span>Connect <code>addon-helpdesk</code> to detect correlated customer ticket spikes during incidents.</span>
            </div>
          </ResourceSectionCard>

          <ResourceSectionCard title="Mitigation Runbooks" description="Matching operational procedures from addon-runbooks.">
            <template v-if="runbooks?.available">
              <div v-if="matchedRunbooks.length" class="sp-event-list">
                <a
                  v-for="rb in matchedRunbooks"
                  :key="rb.name"
                  class="sp-event-item sp-event-item--clickable sp-event-item--compact"
                  :href="runbookHref(ctx, rb.name)"
                  target="_blank"
                  rel="noopener noreferrer"
                >
                  <div class="sp-event-item__top">
                    <span class="sp-event-item__title sp-truncate">{{ rb.title }}</span>
                    <ExternalLink :size="12" aria-hidden="true" />
                  </div>
                  <div class="sp-event-item__meta">
                    <span class="sp-tag-badge sp-tag-badge--sky">{{ rb.severity }}</span>
                    <span v-if="rb.service">{{ rb.service }}</span>
                    <span class="sp-num">{{ rb.stepCount }} steps</span>
                    <span v-if="rb.executionCount > 0" class="sp-num">{{ (rb.successRateBps / 100).toFixed(0) }}% pass</span>
                  </div>
                </a>
              </div>
              <p v-else class="sp-empty" style="padding: 4px 0">No runbooks matched this incident's affected components.</p>
            </template>
            <div v-else class="sp-muted-box">
              <TerminalSquare :size="15" aria-hidden="true" />
              <span>Connect <code>addon-runbooks</code> for 1-click access to mitigation runbooks.</span>
            </div>
          </ResourceSectionCard>
        </div>
      </div>
    </div>

    <!-- Resolve Incident Modal -->
    <ModalDialog
      v-model:open="resolveOpen"
      title="Resolve Incident"
      description="Mark this incident resolved, append a closing update, and optionally record a postmortem summary."
      :busy="resolving"
    >
      <form class="sp-form sp-modal-scope" @submit.prevent="confirmResolve">
        <div class="sp-field">
          <label class="sp-field-label" for="res-msg">Resolution Message</label>
          <textarea id="res-msg" v-model="resolveMessage" class="k-input" rows="2" />
        </div>
        <div class="sp-field">
          <label class="sp-field-label" for="res-pm">Postmortem Summary (optional)</label>
          <textarea id="res-pm" v-model="resolvePostmortem" class="k-input" rows="4" placeholder="Root cause, mitigation steps, and preventive follow-up…" />
        </div>
        <div class="sp-inline-actions" style="justify-content: flex-end">
          <button class="k-btn k-btn--ghost" type="button" :disabled="resolving" @click="resolveOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="resolving">
            {{ resolving ? 'Resolving…' : 'Mark Resolved' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <!-- Publish Postmortem → Worksuite Modal -->
    <ModalDialog
      v-model:open="pmOpen"
      title="Publish Blameless Postmortem"
      description="Generates a structured Markdown postmortem Document in Worksuite with the full Postgres timeline."
      size="lg"
      :busy="pmBusy || pmUserBusy"
    >
      <div class="sp-form sp-modal-scope">
        <template v-if="!pmFallback || pmEditExpanded">
          <div class="sp-field">
            <label class="sp-field-label">Document Library</label>
            <FormSelect v-model="pmForm.library" :options="libraryOptions" aria-label="Worksuite Document Library" />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="pm-title">Title</label>
            <input id="pm-title" v-model="pmForm.title" class="k-input" />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="pm-rc">Root Cause</label>
            <textarea id="pm-rc" v-model="pmForm.rootCause" class="k-input" rows="2" placeholder="Triggering condition and contributing factors…" />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="pm-mit">Mitigation &amp; Recovery</label>
            <textarea id="pm-mit" v-model="pmForm.mitigation" class="k-input" rows="2" placeholder="How service stability was restored…" />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="pm-ai">Preventive Action Items (one per line)</label>
            <textarea id="pm-ai" v-model="pmForm.actionItems" class="k-input" rows="2" />
          </div>
        </template>
        <p v-if="pmError" class="sp-field-error" role="alert">{{ pmError }}</p>

        <div v-if="pmFallback" class="sp-remediation-box">
          <div class="sp-remediation-box__head">
            <strong>Worksuite unavailable via add-on</strong>
            <div class="sp-inline-actions">
              <button type="button" class="k-btn k-btn--text" @click="pmEditExpanded = !pmEditExpanded">
                {{ pmEditExpanded ? 'Hide inputs' : 'Edit inputs' }}
              </button>
              <button type="button" class="k-btn k-btn--primary" :disabled="pmUserBusy" @click="publishPostmortemWithSession">
                <Send :size="12" aria-hidden="true" />
                {{ pmUserBusy ? 'Publishing…' : 'Publish with your session' }}
              </button>
              <button type="button" class="k-btn k-btn--ghost" @click="copyText(pmFallback.markdown, 'Markdown')">
                <Copy :size="12" aria-hidden="true" /> Copy Markdown
              </button>
              <button type="button" class="k-btn k-btn--ghost" @click="downloadMarkdown(`${pmFallback.document}.md`, pmFallback.markdown)">
                <Download :size="12" aria-hidden="true" /> Download .md
              </button>
            </div>
          </div>
          <p class="sp-component-row__desc" style="margin: 0">{{ pmFallback.reason }}</p>
          <p v-if="pmFallback.userError" class="sp-field-error" role="alert">{{ pmFallback.userError }}</p>
          <textarea readonly class="k-input sp-code-preview" rows="8" :value="pmFallback.markdown" aria-label="Postmortem Markdown preview" />
        </div>

        <div class="sp-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="pmBusy || pmUserBusy" @click="pmOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="button" :disabled="pmBusy || pmUserBusy" @click="submitPostmortem">
            {{ pmBusy ? 'Publishing…' : 'Publish to Worksuite' }}
          </button>
        </div>
      </div>
    </ModalDialog>

    <!-- Create Follow-up Remediation → Factory Draft Modal -->
    <ModalDialog
      v-model:open="wiOpen"
      title="Create Remediation WorkItem (Draft)"
      description="Strictly creates a Draft Factory WorkItem (never Active) for engineering review."
      size="lg"
      :busy="wiBusy"
    >
      <div class="sp-form sp-modal-scope">
        <template v-if="!wiFallback || wiEditExpanded">
          <div class="sp-field">
            <label class="sp-field-label">Target Pipeline</label>
            <FormSelect
              v-model="wiForm.pipelineRef"
              :options="pipelineOptions"
              aria-label="Target Factory Pipeline"
              placeholder="Auto-select first pipeline"
              :disabled="pipelineOptions.length === 0"
            />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="wi-title">Title</label>
            <input id="wi-title" v-model="wiForm.title" class="k-input" />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="wi-desc">Remediation Scope</label>
            <textarea id="wi-desc" v-model="wiForm.description" class="k-input" rows="2" />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="wi-ac">Acceptance Criteria (one per line)</label>
            <textarea id="wi-ac" v-model="wiForm.acceptanceCriteria" class="k-input" rows="2" />
          </div>
        </template>
        <p v-if="wiError" class="sp-field-error" role="alert">{{ wiError }}</p>

        <div v-if="wiFallback" class="sp-remediation-box">
          <div class="sp-remediation-box__head">
            <strong>{{ wiFallback.schemaLag ? 'Factory CRD rejected Draft state' : 'Factory unavailable — Draft manifest ready' }}</strong>
            <div class="sp-inline-actions">
              <button type="button" class="k-btn k-btn--text" @click="wiEditExpanded = !wiEditExpanded">
                {{ wiEditExpanded ? 'Hide inputs' : 'Edit inputs' }}
              </button>
              <button type="button" class="k-btn k-btn--ghost" @click="copyText(wiFallback.yaml, 'Draft YAML')">
                <Copy :size="12" aria-hidden="true" /> Copy YAML
              </button>
              <button type="button" class="k-btn k-btn--ghost" @click="copyText(wiFallback.json, 'Draft JSON')">
                <Copy :size="12" aria-hidden="true" /> Copy JSON
              </button>
            </div>
          </div>
          <p class="sp-component-row__desc" style="margin: 0">{{ wiFallback.reason }}</p>
          <pre class="sp-code-preview">{{ wiFallback.yaml }}</pre>
        </div>

        <div class="sp-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="wiBusy" @click="wiOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="button" :disabled="wiBusy" @click="submitWorkItem">
            {{ wiBusy ? 'Creating Draft…' : 'Create Draft WorkItem' }}
          </button>
        </div>
      </div>
    </ModalDialog>

    <!-- Slide-over Incident Comms Copilot Drawer -->
    <IncidentCopilotDrawer
      v-if="incident"
      :open="copilotOpen"
      :ctx="ctx"
      :incident="incident"
      :integrations="integrations"
      @close="copilotOpen = false"
    />
    </ResourcePage>
  </div>
</template>
