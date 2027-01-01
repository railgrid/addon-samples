<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  Ban,
  BookOpen,
  Bot,
  Boxes,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  Download,
  FileText,
  GitPullRequest,
  History,
  Layers,
  Play,
  RotateCcw,
  ShieldAlert,
  ShieldCheck,
  SkipForward,
  Terminal,
  User,
  Workflow,
  XCircle,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  ANNOTATION_AUDIT_DOC,
  ANNOTATION_AUDIT_DOC_TITLE,
  ANNOTATION_FACTORY_WORKITEM,
  ANNOTATION_TARGET_KIND,
  ANNOTATION_TARGET_NAME,
  executionStateLabel,
  formatBpsPercent,
  formatDuration,
  formatShortDate,
  pluralize,
  stepStatusLabel,
  targetKindLabel,
  type ExecutionDetailResponse,
  type ExecutionState,
  type IntegrationsResponse,
  type StepRun,
  type StepStatus,
} from '../addon'
import { errorMessage, triggerCSVDownload, type RunbooksAPI } from '../api'
import AutomateStepModal from '../components/AutomateStepModal.vue'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import IncidentCopilotDrawer from '../components/IncidentCopilotDrawer.vue'
import PublishAuditModal from '../components/PublishAuditModal.vue'
import type { AssistantEvent, RunbooksContext } from '../context'
import {
  buildDiagnosticCommands,
  buildTargetCatalog,
  correlateStatuspageIncidents,
  matchCodePullRequests,
  probeStatuspageDirectory,
  type CorrelatedTarget,
  type StatuspageDirectory,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: RunbooksAPI
  ctx: RunbooksContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

defineEmits<{ 'dismiss-cited': [] }>()

const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const detail = ref<ExecutionDetailResponse | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const statuspage = ref<StatuspageDirectory | null>(null)

const busyStepId = ref<string | null>(null)
const copiedKey = ref<string | null>(null)
const revealedRollbacks = ref<Record<string, boolean>>({})
const stepNotes = ref<Record<string, string>>({})
const selectedTargetOverride = ref<string>('')

// Live 1-second timer tick for active executions & in_progress steps
const nowMs = ref(Date.now())
let tickTimer: number | undefined

// Slide-over Incident Responder Copilot drawer
const copilotOpen = ref(false)

// Publish Post-Execution Audit Report -> Worksuite modal
const auditOpen = ref(false)

// Automate Step -> Factory Draft modal
const automateOpen = ref(false)
const automateStepId = ref<string | undefined>(undefined)

// Override reason modal for approval-gated skips or out-of-order execution
const overrideOpen = ref(false)
const overrideBusy = ref(false)
const overrideReason = ref('')
const overrideTarget = ref<{ step: StepRun; toStatus: Exclude<StepStatus, 'pending'> } | null>(null)

// Complete / Fail / Abort Execution modal
const completeOpen = ref(false)
const completeBusy = ref(false)
const completeForm = reactive({
  state: 'completed' as Exclude<ExecutionState, 'running'>,
  summary: '',
  abortReason: '',
})

const finalStateOptions: FormSelectOption[] = [
  { value: 'completed', label: 'Completed successfully' },
  { value: 'failed', label: 'Failed' },
  { value: 'aborted', label: 'Aborted' },
]

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const [res, integ, sp] = await Promise.all([
      props.api.executionDetail(props.name),
      props.api.integrations().catch(() => null),
      probeStatuspageDirectory(props.ctx).catch(() => null),
    ])
    detail.value = res
    if (integ) integrations.value = integ
    if (sp) statuspage.value = sp
    for (const s of res.steps) {
      if (stepNotes.value[s.stepId] === undefined) {
        stepNotes.value[s.stepId] = s.outputNote ?? ''
      }
      if (revealedRollbacks.value[s.stepId] === undefined && s.rollbackNote && (s.status === 'failed' || s.status === 'in_progress')) {
        revealedRollbacks.value[s.stepId] = true
      }
    }
    loaded.value = true
    publishState()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function publishState(): void {
  if (!props.ctx.publishViewState || !detail.value) return
  props.ctx.publishViewState({
    mode: 'execution',
    location: {
      execution: props.name,
      runbook: detail.value.execution.spec?.runbookRef ?? '',
      state: detail.value.execution.spec?.state ?? 'running',
      service: detail.value.runbook?.spec?.service ?? '',
    },
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['runbooks', 'sre', 'incidents', 'edges'] } : {}),
  })
}

onMounted(() => {
  void load()
  tickTimer = window.setInterval(() => {
    nowMs.value = Date.now()
  }, 1000)
})

onBeforeUnmount(() => {
  if (tickTimer) window.clearInterval(tickTimer)
  props.ctx.publishViewState?.(null)
})

useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchExecutions(props.name)] }), load)

const execution = computed(() => detail.value?.execution)
const runbook = computed(() => detail.value?.runbook ?? null)
const steps = computed(() => detail.value?.steps ?? [])
const progress = computed(() => detail.value?.progress ?? {
  totalSteps: 0,
  completedSteps: 0,
  skippedSteps: 0,
  failedSteps: 0,
  pendingSteps: 0,
  inProgressSteps: 0,
  progressBps: 0,
})

const isTerminal = computed(() => {
  const state = execution.value?.spec?.state
  return state === 'completed' || state === 'failed' || state === 'aborted'
})

const liveElapsedSeconds = computed(() => {
  if (!detail.value) return 0
  if (isTerminal.value) return detail.value.elapsedSeconds
  const startedAt = execution.value?.spec?.startedAt
  if (!startedAt) return detail.value.elapsedSeconds
  const startMs = Date.parse(startedAt)
  if (Number.isNaN(startMs)) return detail.value.elapsedSeconds
  return Math.max(detail.value.elapsedSeconds, Math.floor((nowMs.value - startMs) / 1000))
})

function liveStepSeconds(step: StepRun): number {
  if (step.status !== 'in_progress' || !step.startedAt) return step.durationSeconds
  const startMs = Date.parse(step.startedAt)
  if (Number.isNaN(startMs)) return step.durationSeconds
  return Math.max(step.durationSeconds, Math.floor((nowMs.value - startMs) / 1000))
}

const pinnedTargetKind = computed(() => execution.value?.metadata.annotations?.[ANNOTATION_TARGET_KIND] ?? '')
const pinnedTargetName = computed(() => execution.value?.metadata.annotations?.[ANNOTATION_TARGET_NAME] ?? '')
const linkedAuditDoc = computed(() => execution.value?.metadata.annotations?.[ANNOTATION_AUDIT_DOC] ?? '')
const linkedAuditTitle = computed(() => execution.value?.metadata.annotations?.[ANNOTATION_AUDIT_DOC_TITLE] ?? '')
const linkedFactoryWorkItem = computed(() => runbook.value?.metadata.annotations?.[ANNOTATION_FACTORY_WORKITEM] ?? '')

const availableTargets = computed<CorrelatedTarget[]>(() =>
  buildTargetCatalog(integrations.value, {
    targetKind: pinnedTargetKind.value,
    targetName: pinnedTargetName.value,
    service: runbook.value?.spec?.service,
    category: runbook.value?.spec?.category,
    tags: runbook.value?.spec?.tags,
  }),
)

const targetOptions = computed<FormSelectOption[]>(() =>
  availableTargets.value.map(t => ({
    value: `${t.kind}:${t.name}`,
    label: `${t.name} (${targetKindLabel(t.kind)} · ${t.status})`,
  })),
)

watch(
  availableTargets,
  list => {
    if (!selectedTargetOverride.value && list.length > 0) {
      selectedTargetOverride.value = `${list[0].kind}:${list[0].name}`
    }
  },
  { immediate: true },
)

const activeTarget = computed<CorrelatedTarget | null>(() => {
  if (selectedTargetOverride.value) {
    const [kind, ...rest] = selectedTargetOverride.value.split(':')
    const name = rest.join(':')
    const match = availableTargets.value.find(t => t.kind === kind && t.name === name)
    if (match) return match
  }
  return availableTargets.value[0] ?? null
})

const diagnosticCommands = computed(() =>
  buildDiagnosticCommands(activeTarget.value, runbook.value?.spec?.service),
)

const correlatedIncidents = computed(() =>
  correlateStatuspageIncidents(statuspage.value, {
    service: runbook.value?.spec?.service,
    targetName: activeTarget.value?.name || pinnedTargetName.value,
    incidentRef: execution.value?.spec?.incidentRef,
    tags: runbook.value?.spec?.tags,
  }),
)

const correlatedPRs = computed(() =>
  matchCodePullRequests(integrations.value, {
    service: runbook.value?.spec?.service,
    runbookName: execution.value?.spec?.runbookRef,
    tags: runbook.value?.spec?.tags,
  }),
)

const statePillClass = computed(() => {
  switch (execution.value?.spec?.state) {
    case 'completed':
      return 'rb-pill--success'
    case 'failed':
      return 'rb-pill--failed'
    case 'aborted':
      return 'rb-pill--warning'
    default:
      return 'rb-pill--running'
  }
})

const liveSLAVarianceSeconds = computed(() => {
  const est = detail.value?.estimatedMinutes ?? 0
  if (est <= 0) return 0
  return liveElapsedSeconds.value - est * 60
})

const slaLabel = computed(() => {
  if (!detail.value || detail.value.estimatedMinutes <= 0) return 'No SLA estimate'
  const variance = liveSLAVarianceSeconds.value
  if (variance <= 0) {
    return `${formatDuration(Math.abs(variance))} under ${detail.value.estimatedMinutes}m SLA`
  }
  return `${formatDuration(variance)} over ${detail.value.estimatedMinutes}m SLA`
})

function stepPillClass(status: string): string {
  switch (status) {
    case 'completed':
      return 'rb-pill--success'
    case 'in_progress':
      return 'rb-pill--running'
    case 'failed':
      return 'rb-pill--failed'
    case 'skipped':
      return 'rb-pill--warning'
    default:
      return 'rb-pill--neutral'
  }
}

function toggleRollback(stepId: string): void {
  revealedRollbacks.value[stepId] = !revealedRollbacks.value[stepId]
}

async function copyText(key: string, text: string, label: string): Promise<void> {
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
    copiedKey.value = key
    window.setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = null
    }, 1800)
    toast('ok', `Copied ${label}`)
  } catch {
    toast('error', 'Clipboard copy unavailable')
  }
}

async function transitionStep(step: StepRun, toStatus: Exclude<StepStatus, 'pending'>, reason?: string): Promise<void> {
  if (isTerminal.value || busyStepId.value) return
  busyStepId.value = step.stepId
  try {
    await props.api.updateStep(props.name, {
      stepId: step.stepId,
      status: toStatus,
      operator: props.ctx.user?.displayName || props.ctx.user?.email || undefined,
      outputNote: stepNotes.value[step.stepId]?.trim() || undefined,
      overrideReason: reason?.trim() || undefined,
    })
    toast('ok', `Step ${step.stepOrder} marked ${stepStatusLabel(toStatus).toLowerCase()}`)
    await load()
  } catch (err) {
    const msg = errorMessage(err)
    if (msg.toLowerCase().includes('overridereason') || msg.toLowerCase().includes('approval')) {
      overrideTarget.value = { step, toStatus }
      overrideReason.value = ''
      overrideOpen.value = true
    } else {
      toast('error', msg)
    }
  } finally {
    busyStepId.value = null
  }
}

async function submitOverride(): Promise<void> {
  if (!overrideTarget.value || !overrideReason.value.trim() || overrideBusy.value) return
  overrideBusy.value = true
  try {
    const { step, toStatus } = overrideTarget.value
    await props.api.updateStep(props.name, {
      stepId: step.stepId,
      status: toStatus,
      operator: props.ctx.user?.displayName || props.ctx.user?.email || undefined,
      outputNote: stepNotes.value[step.stepId]?.trim() || undefined,
      overrideReason: overrideReason.value.trim(),
    })
    overrideOpen.value = false
    overrideTarget.value = null
    toast('ok', `Step ${step.stepOrder} updated with approval override`)
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    overrideBusy.value = false
  }
}

function openCompleteModal(defaultState: Exclude<ExecutionState, 'running'>): void {
  completeForm.state = defaultState
  completeForm.summary = execution.value?.spec?.summary ?? ''
  completeForm.abortReason = execution.value?.spec?.abortReason ?? ''
  completeOpen.value = true
}

async function submitCompleteExecution(): Promise<void> {
  if (completeBusy.value) return
  completeBusy.value = true
  try {
    await props.api.completeExecution(props.name, {
      state: completeForm.state,
      summary: completeForm.summary.trim() || undefined,
      abortReason: completeForm.state === 'aborted' ? completeForm.abortReason.trim() || undefined : undefined,
    })
    completeOpen.value = false
    toast('ok', `Execution marked ${executionStateLabel(completeForm.state).toLowerCase()}`)
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    completeBusy.value = false
  }
}

function openAutomateForStep(stepId: string): void {
  if (!runbook.value) {
    toast('error', 'Parent runbook template not found')
    return
  }
  automateStepId.value = stepId
  automateOpen.value = true
}

async function handleExportSteps(): Promise<void> {
  try {
    const csv = await props.api.exportCSV({ kind: 'execution', name: props.name })
    triggerCSVDownload(csv, `${props.name}-steps.csv`)
    toast('ok', 'Exported execution steps CSV')
  } catch (err) {
    toast('error', errorMessage(err))
  }
}
</script>

<template>
  <ResourcePage
    :title="execution?.spec?.title ?? name"
    :subtitle="`Live SRE Execution Console · ${execution?.spec?.runbookRef ?? ''}`"
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :retryable="true"
    @retry="load"
  >
    <template #actions>
      <div class="rb-header-actions">
        <button type="button" class="k-btn k-btn--ghost" @click="copilotOpen = true">
          <Bot :size="14" aria-hidden="true" />
          <span>Responder Copilot</span>
        </button>
        <button type="button" class="k-btn k-btn--ghost" @click="auditOpen = true">
          <FileText :size="14" aria-hidden="true" />
          <span>Audit Report</span>
        </button>
        <template v-if="!isTerminal && execution">
          <button type="button" class="k-btn k-btn--danger" @click="openCompleteModal('aborted')">
            <Ban :size="14" aria-hidden="true" />
            <span>Abort</span>
          </button>
          <button type="button" class="k-btn k-btn--primary" @click="openCompleteModal('completed')">
            <CheckCircle2 :size="14" aria-hidden="true" />
            <span>Complete</span>
          </button>
        </template>
      </div>
    </template>

    <div class="rb-exec-subbar">
      <ResourceBackLink :href="href('runbooks') ?? '#'" @back="go('runbooks', $event)">Back to Runbooks</ResourceBackLink>
      <div class="rb-header-actions">
        <nav class="rb-nav-pills" aria-label="Runbooks navigation">
          <a class="rb-nav-pill" :href="href('runbooks')" @click="go('runbooks', $event)">
            <BookOpen :size="14" aria-hidden="true" />
            <span>Catalog</span>
          </a>
          <a class="rb-nav-pill" :href="href('history')" @click="go('history', $event)">
            <History :size="14" aria-hidden="true" />
            <span>History</span>
          </a>
        </nav>
        <button type="button" class="k-btn k-btn--ghost rb-btn-xs" @click="handleExportSteps">
          <Download :size="13" aria-hidden="true" />
          <span>Export Steps</span>
        </button>
      </div>
    </div>

    <!-- Connected Platform Apps Strip -->
    <ConnectedAppsBar :integrations="integrations" :statuspage="statuspage" :loading="loading" />

    <!-- Correlated Statuspage Incident Banner -->
    <section
      v-if="correlatedIncidents.length > 0"
      class="rb-incident-banner"
      aria-label="Correlated Statuspage incident"
    >
      <div class="rb-incident-banner__head">
        <div class="rb-incident-banner__title">
          <AlertTriangle :size="15" aria-hidden="true" />
          <span>Correlated Statuspage Incident</span>
        </div>
        <span class="rb-pill rb-pill--sev1">{{ correlatedIncidents[0].impact.toUpperCase() }}</span>
      </div>
      <div class="rb-incident-banner__list">
        <div v-for="inc in correlatedIncidents.slice(0, 2)" :key="inc.name" class="rb-incident-row">
          <div class="rb-incident-row__info">
            <strong class="rb-incident-row__title">{{ inc.title }}</strong>
            <span class="rb-pill rb-pill--warning">{{ inc.status }}</span>
            <span v-if="inc.affectedComponents.length" class="rb-muted">
              Components: {{ inc.affectedComponents.join(', ') }}
            </span>
            <span v-if="inc.updateCount" class="rb-muted rb-tabular">· {{ pluralize(inc.updateCount, 'update') }}</span>
          </div>
          <button type="button" class="k-btn k-btn--ghost rb-btn-xs" @click="copilotOpen = true">
            <Bot :size="12" aria-hidden="true" />
            <span>Ask Copilot</span>
          </button>
        </div>
      </div>
    </section>

    <!-- Live Execution Hero + Telemetry Bar -->
    <div v-if="execution && detail" class="rb-exec-hero">
      <div class="rb-exec-hero-top">
        <div class="rb-exec-meta-row">
          <span class="rb-pill" :class="statePillClass">{{ executionStateLabel(execution.spec?.state ?? 'running') }}</span>
          <span class="rb-pill rb-pill--neutral">{{ (execution.spec?.environment ?? 'prod').toUpperCase() }}</span>
          <span v-if="execution.spec?.incidentRef" class="rb-pill rb-pill--sev2">{{ execution.spec.incidentRef }}</span>
          <span v-if="runbook?.spec?.service" class="rb-pill rb-pill--sky">{{ runbook.spec.service }}</span>
          <span class="rb-exec-meta-item">
            <User :size="13" aria-hidden="true" />
            <span>{{ execution.spec?.triggeredBy }}</span>
          </span>
          <span class="rb-exec-meta-item">
            <Clock :size="13" aria-hidden="true" />
            <span>Started {{ formatShortDate(execution.spec?.startedAt) }}</span>
          </span>
        </div>

        <div class="rb-timer-cluster">
          <div class="rb-live-clock" :class="{ 'is-running': !isTerminal }">
            <span class="rb-live-clock__dot" aria-hidden="true" />
            <span class="rb-live-clock__val rb-tabular">{{ formatDuration(liveElapsedSeconds) }}</span>
          </div>
          <span class="rb-pill" :class="liveSLAVarianceSeconds > 0 ? 'rb-pill--warning' : 'rb-pill--success'">
            {{ slaLabel }}
          </span>
        </div>
      </div>

      <div>
        <div class="rb-bar-top" style="margin-bottom: 6px">
          <span class="rb-bar-label">
            Progress: {{ progress.completedSteps + progress.skippedSteps + progress.failedSteps }} of {{ pluralize(progress.totalSteps, 'step') }} resolved
          </span>
          <span class="rb-bar-meta rb-tabular">
            {{ formatBpsPercent(progress.progressBps) }} · {{ progress.completedSteps }} done · {{ progress.inProgressSteps }} active · {{ progress.failedSteps }} failed · {{ progress.skippedSteps }} skipped
          </span>
        </div>
        <div class="rb-progress-track" style="height: 8px">
          <div
            class="rb-progress-fill"
            :class="{
              'is-completed': execution.spec?.state === 'completed',
              'is-failed': execution.spec?.state === 'failed' || execution.spec?.state === 'aborted',
            }"
            :style="{ width: `${Math.min(100, Math.round(progress.progressBps / 100))}%` }"
          />
        </div>
      </div>

      <div v-if="linkedAuditDoc || linkedFactoryWorkItem" class="rb-exec-meta-row">
        <span v-if="linkedAuditDoc" class="rb-pill rb-pill--success">
          <FileText :size="11" aria-hidden="true" />
          <span>Worksuite Audit: {{ linkedAuditTitle || linkedAuditDoc }}</span>
        </span>
        <span v-if="linkedFactoryWorkItem" class="rb-pill rb-pill--sky">
          <Workflow :size="11" aria-hidden="true" />
          <span>Factory Draft: {{ linkedFactoryWorkItem }}</span>
        </span>
      </div>

      <p v-if="execution.spec?.summary" class="rb-step-desc">
        <strong>Summary:</strong> {{ execution.spec.summary }}
      </p>
      <p v-if="execution.spec?.abortReason" class="rb-inline-error" role="alert">
        Abort reason: {{ execution.spec.abortReason }}
      </p>
    </div>

    <!-- Target Edge / Infrastructure Resource Context Card + Copyable Diagnostic Commands -->
    <section v-if="detail" class="rb-context-grid" aria-label="Target Edge and Infrastructure context">
      <div class="rb-context-card">
        <div class="rb-context-card__head">
          <div class="rb-context-card__title">
            <Boxes v-if="activeTarget?.kind !== 'instance'" :size="15" class="rb-kpi-icon" aria-hidden="true" />
            <Layers v-else :size="15" class="rb-kpi-icon" aria-hidden="true" />
            <span>Target Edge / Infrastructure Context</span>
          </div>
          <span
            v-if="activeTarget"
            class="rb-pill"
            :class="activeTarget.healthy ? 'rb-pill--success' : 'rb-pill--warning'"
          >
            {{ activeTarget.status }}
          </span>
          <span v-else class="rb-pill rb-pill--neutral">No target bound</span>
        </div>

        <div v-if="targetOptions.length > 0" class="rb-context-picker">
          <FormSelect
            v-model="selectedTargetOverride"
            :options="targetOptions"
            aria-label="Select target Edge or Infrastructure resource"
            size="sm"
          />
        </div>

        <div v-if="activeTarget" class="rb-target-kv">
          <div class="rb-target-kv__item">
            <span class="rb-target-kv__label">Resource</span>
            <span class="rb-target-kv__val rb-mono">{{ activeTarget.name }}</span>
          </div>
          <div class="rb-target-kv__item">
            <span class="rb-target-kv__label">Kind</span>
            <span class="rb-target-kv__val">{{ targetKindLabel(activeTarget.kind) }}</span>
          </div>
          <div v-if="activeTarget.hostname || activeTarget.template" class="rb-target-kv__item">
            <span class="rb-target-kv__label">{{ activeTarget.template ? 'Template' : 'Hostname' }}</span>
            <span class="rb-target-kv__val rb-mono">{{ activeTarget.template || activeTarget.hostname }}</span>
          </div>
          <div v-if="activeTarget.agentVersion || activeTarget.url" class="rb-target-kv__item">
            <span class="rb-target-kv__label">{{ activeTarget.agentVersion ? 'Agent' : 'Endpoint' }}</span>
            <span class="rb-target-kv__val rb-mono rb-truncate">{{ activeTarget.agentVersion || activeTarget.url }}</span>
          </div>
        </div>
        <p v-else class="rb-muted" style="margin: 0; font-size: 12.5px">
          Bind <code>edges.railgrid.ai</code> or <code>infrastructure.railgrid.ai</code> to attach live cluster, server, or provisioned instance telemetry. Generic diagnostic commands remain available on the right.
        </p>

        <!-- Correlated Code PRs -->
        <div v-if="correlatedPRs.length > 0" class="rb-prs-strip">
          <div class="rb-prs-strip__label">
            <GitPullRequest :size="12" aria-hidden="true" />
            <span>Recent Code PRs</span>
          </div>
          <div class="rb-prs-list">
            <span v-for="pr in correlatedPRs.slice(0, 2)" :key="pr.name" class="rb-pr-chip">
              <strong v-if="pr.number">#{{ pr.number }}</strong>
              <span class="rb-truncate">{{ pr.title || pr.name }}</span>
              <span class="rb-pill rb-pill--neutral">{{ pr.merged ? 'Merged' : (pr.phase || 'Open') }}</span>
            </span>
          </div>
        </div>
      </div>

      <div class="rb-context-card">
        <div class="rb-context-card__head">
          <div class="rb-context-card__title">
            <Terminal :size="15" class="rb-kpi-icon" aria-hidden="true" />
            <span>Quick Diagnostic Commands</span>
          </div>
          <span class="rb-muted" style="font-size: 11.5px">Read-only probes</span>
        </div>
        <div class="rb-diag-list">
          <div v-for="cmd in diagnosticCommands" :key="cmd.id" class="rb-diag-item">
            <div class="rb-diag-item__top">
              <span class="rb-diag-item__label">{{ cmd.label }}</span>
              <button
                type="button"
                class="k-btn k-btn--ghost rb-btn-xs"
                @click="copyText(`diag:${cmd.id}`, cmd.command, cmd.label)"
              >
                <Check v-if="copiedKey === `diag:${cmd.id}`" :size="11" aria-hidden="true" />
                <Copy v-else :size="11" aria-hidden="true" />
                <span>{{ copiedKey === `diag:${cmd.id}` ? 'Copied' : 'Copy' }}</span>
              </button>
            </div>
            <pre class="rb-diag-code">{{ cmd.command }}</pre>
          </div>
        </div>
      </div>
    </section>

    <!-- Visual Step-by-Step Progress Timeline -->
    <section class="rb-timeline" aria-label="Execution step timeline">
      <div
        v-for="(step, idx) in steps"
        :key="step.id"
        class="rb-timeline-row"
        :class="`is-${step.status}`"
      >
        <div class="rb-timeline-rail" aria-hidden="true">
          <span class="rb-timeline-node" :class="`is-${step.status}`">
            <Check v-if="step.status === 'completed'" :size="13" />
            <XCircle v-else-if="step.status === 'failed'" :size="13" />
            <SkipForward v-else-if="step.status === 'skipped'" :size="12" />
            <span v-else class="rb-tabular">{{ step.stepOrder }}</span>
          </span>
          <span v-if="idx < steps.length - 1" class="rb-timeline-line" :class="{ 'is-done': step.status === 'completed' || step.status === 'skipped' }" />
        </div>

        <article class="rb-step-card" :class="`is-${step.status}`">
          <div class="rb-step-header">
            <div class="rb-step-title-group">
              <span class="rb-step-title">{{ step.title }}</span>
              <span class="rb-pill" :class="stepPillClass(step.status)">{{ stepStatusLabel(step.status) }}</span>
              <span v-if="step.requiresApproval" class="rb-pill rb-pill--warning">
                <ShieldCheck :size="11" aria-hidden="true" />
                <span>Approval gate</span>
              </span>
              <span v-if="step.ownerRole" class="rb-pill rb-pill--neutral">{{ step.ownerRole }}</span>
            </div>

            <div class="rb-step-timing rb-tabular">
              <span
                class="rb-step-timer"
                :class="{ 'is-active': step.status === 'in_progress' }"
              >
                <Clock :size="12" aria-hidden="true" />
                <template v-if="liveStepSeconds(step) > 0">
                  {{ formatDuration(liveStepSeconds(step)) }} / {{ step.expectedMinutes }}m
                </template>
                <template v-else>{{ step.expectedMinutes }}m est.</template>
              </span>
            </div>
          </div>

          <p v-if="step.description" class="rb-step-desc">{{ step.description }}</p>

          <div v-if="step.command" class="rb-command-box">
            <pre class="rb-command-code">{{ step.command }}</pre>
            <button
              type="button"
              class="rb-icon-btn"
              title="Copy command"
              aria-label="Copy command"
              @click="copyText(`step:${step.stepId}`, step.command, 'command snippet')"
            >
              <Check v-if="copiedKey === `step:${step.stepId}`" :size="14" aria-hidden="true" />
              <Copy v-else :size="14" aria-hidden="true" />
            </button>
          </div>

          <div v-if="step.rollbackNote && revealedRollbacks[step.stepId]" class="rb-rollback-box">
            <ShieldAlert :size="14" class="rb-rollback-icon" aria-hidden="true" />
            <div>
              <strong>Rollback Guard:</strong> {{ step.rollbackNote }}
            </div>
          </div>

          <div v-if="step.overrideReason" class="rb-pill rb-pill--warning" style="align-self: flex-start">
            Approval override: {{ step.overrideReason }}
          </div>

          <div v-if="!isTerminal && step.status !== 'completed' && step.status !== 'skipped'" class="rb-field">
            <input
              v-model="stepNotes[step.stepId]"
              type="text"
              class="k-input"
              placeholder="Capture execution output, observed metrics, or handoff notes…"
              :aria-label="`Notes for step ${step.stepOrder}`"
            />
          </div>
          <p v-else-if="step.outputNote" class="rb-step-desc">
            <strong>Operator Note:</strong> {{ step.outputNote }}
          </p>

          <div class="rb-step-actions">
            <div class="rb-exec-meta-row">
              <span v-if="step.operator" class="rb-muted">Operator: {{ step.operator }}</span>
              <span v-if="step.finishedAt" class="rb-muted">Finished {{ formatShortDate(step.finishedAt) }}</span>
              <span v-else-if="step.startedAt" class="rb-muted">Started {{ formatShortDate(step.startedAt) }}</span>
              <button
                v-if="step.rollbackNote"
                type="button"
                class="k-btn k-btn--text rb-btn-xs"
                @click="toggleRollback(step.stepId)"
              >
                <RotateCcw :size="12" aria-hidden="true" />
                <span>{{ revealedRollbacks[step.stepId] ? 'Hide rollback guard' : 'Show rollback guard' }}</span>
              </button>
              <button
                v-if="runbook"
                type="button"
                class="k-btn k-btn--text rb-btn-xs"
                @click="openAutomateForStep(step.stepId)"
              >
                <Workflow :size="12" aria-hidden="true" />
                <span>Automate → Factory Draft</span>
              </button>
            </div>

            <div v-if="!isTerminal && step.status !== 'completed' && step.status !== 'skipped'" class="rb-step-controls">
              <button
                v-if="step.status === 'pending' || step.status === 'failed'"
                type="button"
                class="k-btn k-btn--ghost rb-btn-xs"
                :disabled="busyStepId === step.stepId"
                @click="transitionStep(step, 'in_progress')"
              >
                <Play :size="12" aria-hidden="true" />
                <span>{{ step.status === 'failed' ? 'Retry' : 'Start' }}</span>
              </button>
              <button
                type="button"
                class="k-btn k-btn--primary rb-btn-xs"
                :disabled="busyStepId === step.stepId"
                @click="transitionStep(step, 'completed')"
              >
                <CheckCircle2 :size="12" aria-hidden="true" />
                <span>Complete</span>
              </button>
              <button
                type="button"
                class="k-btn k-btn--ghost rb-btn-xs"
                :disabled="busyStepId === step.stepId"
                @click="transitionStep(step, 'skipped')"
              >
                <SkipForward :size="12" aria-hidden="true" />
                <span>Skip</span>
              </button>
              <button
                v-if="step.status !== 'failed'"
                type="button"
                class="k-btn k-btn--danger rb-btn-xs"
                :disabled="busyStepId === step.stepId"
                @click="transitionStep(step, 'failed')"
              >
                <XCircle :size="12" aria-hidden="true" />
                <span>Fail</span>
              </button>
            </div>
          </div>
        </article>
      </div>
    </section>

    <!-- Slide-Over Incident Responder Copilot (<AgentThread>) -->
    <IncidentCopilotDrawer
      :open="copilotOpen"
      :ctx="ctx"
      :integrations="integrations"
      :detail="detail"
      :active-target="activeTarget"
      :correlated-incidents="correlatedIncidents"
      @close="copilotOpen = false"
    />

    <!-- Publish Audit Report -> Worksuite Modal -->
    <PublishAuditModal
      :open="auditOpen"
      :api="api"
      :ctx="ctx"
      :detail="detail"
      :integrations="integrations"
      @close="auditOpen = false"
      @published="load"
    />

    <!-- Automate Step -> Factory Draft Modal -->
    <AutomateStepModal
      :open="automateOpen"
      :api="api"
      :runbook="runbook"
      :initial-step-id="automateStepId"
      :target-kind="activeTarget?.kind"
      :target-name="activeTarget?.name"
      :integrations="integrations"
      @close="automateOpen = false"
      @created="load"
    />

    <!-- Override Reason Modal -->
    <ModalDialog
      :open="overrideOpen"
      :teleport-to="false"
      size="sm"
      title="Approval Override Required"
      description="This action skips an approval gate or proceeds past an unfinished approval step. Record why."
      :busy="overrideBusy"
      @close="overrideOpen = false"
    >
      <div class="rb-field">
        <label class="rb-field-label" for="rb-override-reason">Override reason</label>
        <textarea
          id="rb-override-reason"
          v-model="overrideReason"
          class="k-input rb-textarea"
          placeholder="e.g. Verbal sign-off from VP Engineering during SEV-1 bridge"
        />
      </div>
      <template #footer>
        <div class="rb-modal-footer">
          <button type="button" class="k-btn k-btn--ghost" :disabled="overrideBusy" @click="overrideOpen = false">Cancel</button>
          <button
            type="button"
            class="k-btn k-btn--primary"
            :disabled="overrideBusy || !overrideReason.trim()"
            @click="submitOverride"
          >
            <AlertTriangle :size="13" aria-hidden="true" />
            <span>{{ overrideBusy ? 'Saving…' : 'Confirm Override' }}</span>
          </button>
        </div>
      </template>
    </ModalDialog>

    <!-- Complete / Abort Modal -->
    <ModalDialog
      :open="completeOpen"
      :teleport-to="false"
      size="sm"
      title="Finalize Execution"
      description="Mark this runbook execution terminal and record handoff notes."
      :busy="completeBusy"
      @close="completeOpen = false"
    >
      <div class="rb-detail-drawer">
        <div class="rb-field">
          <label class="rb-field-label">Final state</label>
          <FormSelect v-model="completeForm.state" :options="finalStateOptions" aria-label="Final state" />
        </div>
        <div v-if="completeForm.state === 'aborted'" class="rb-field">
          <label class="rb-field-label" for="rb-abort-reason">Abort reason</label>
          <input id="rb-abort-reason" v-model="completeForm.abortReason" type="text" class="k-input" placeholder="Why was this run aborted?" />
        </div>
        <div class="rb-field">
          <label class="rb-field-label" for="rb-exec-summary">Summary</label>
          <textarea
            id="rb-exec-summary"
            v-model="completeForm.summary"
            class="k-input rb-textarea"
            placeholder="Outcome, customer impact, and follow-up actions."
          />
        </div>
      </div>
      <template #footer>
        <div class="rb-modal-footer">
          <button type="button" class="k-btn k-btn--ghost" :disabled="completeBusy" @click="completeOpen = false">Cancel</button>
          <button
            type="button"
            class="k-btn"
            :class="completeForm.state === 'completed' ? 'k-btn--primary' : 'k-btn--danger'"
            :disabled="completeBusy"
            @click="submitCompleteExecution"
          >
            <span>{{ completeBusy ? 'Saving…' : 'Finalize Execution' }}</span>
          </button>
        </div>
      </template>
    </ModalDialog>
  </ResourcePage>
</template>
