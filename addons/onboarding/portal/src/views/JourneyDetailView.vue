<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  Bot,
  Box,
  Building2,
  Calendar,
  CalendarPlus,
  Check,
  CheckCheck,
  ChevronDown,
  ChevronRight,
  Copy,
  Download,
  ExternalLink,
  FileText,
  GitPullRequest,
  Pause,
  Play,
  RotateCcw,
  ShieldAlert,
  SkipForward,
  Trash2,
  UserCheck,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  buildJourneyChecklistMarkdown,
  computeJourneyTimeline,
  formatBpsPercent,
  formatShortDate,
  healthLabel,
  healthTone,
  incompleteTasksInPhase,
  kindLabel,
  pluralize,
  slugify,
  stateLabel,
  stateTone,
  taskStatusLabel,
  type IntegrationsData,
  type JourneyDetailData,
  type JourneyState,
  type MaterializedTask,
  type OnboardingPhase,
  type PhaseGroup,
} from '../addon'
import { errorMessage, type OnboardingAPI } from '../api'
import OnboardingBuddyDrawer from '../components/OnboardingBuddyDrawer.vue'
import { publishOnboardingViewState, type OnboardingContext } from '../context'
import {
  bookSchedulerMeeting,
  fetchSchedulerSlots,
  formatCurrencyCents,
  matchCRMAccount,
  probeCRM,
  probeScheduler,
  publishWorksuiteDocWithUserSession,
  type CRMProbeResult,
  type SchedulerProbeResult,
  type SchedulerSlot,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: OnboardingAPI
  ctx: OnboardingContext
  name: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const detail = ref<JourneyDetailData | null>(null)
const integrations = ref<IntegrationsData | null>(null)
const crm = ref<CRMProbeResult>({ available: false, accounts: [], contacts: [], deals: [] })
const scheduler = ref<SchedulerProbeResult>({ available: false, eventTypes: [] })
const loading = ref(false)
const loaded = ref(false)
const error = ref<string | null>(null)
const activePhaseFilter = ref<'all' | OnboardingPhase>('all')
const collapsedPhases = ref<Record<string, boolean>>({})
const taskBusyKey = ref<string | null>(null)
const buddyOpen = ref(false)

// Inline quick-edit assignee/due date
const quickEditKey = ref<string | null>(null)
const quickEditEmail = ref('')
const quickEditDueDate = ref('')

// Welcome Doc action state
const docBusy = ref(false)
const docLibrary = ref('default')
const docPreviewModal = ref(false)
const docPreviewTitle = ref('')
const docPreviewMarkdown = ref('')
const docPreviewMessage = ref('')
const docSessionBusy = ref(false)
const docSessionError = ref('')
const phaseBulkBusy = ref<string | null>(null)

// Sandbox Provisioning action state
const sandboxTemplate = ref('')
const sandboxBusy = ref(false)

// Scheduler booking modal state
const scheduleModalOpen = ref(false)
const selectedEventType = ref('')
const scheduleSlots = ref<SchedulerSlot[]>([])
const scheduleSlotsLoading = ref(false)
const selectedSlotStart = ref('')
const scheduleNotes = ref('')
const scheduleBusy = ref(false)
const scheduleErr = ref('')

// Skip / Override modal state
const skipTarget = ref<MaterializedTask | null>(null)
const skipNote = ref('')
const skipOverrideReason = ref('')
const skipErr = ref('')
const skipBusy = ref(false)

// Reassign modal state
const reassignTarget = ref<MaterializedTask | null>(null)
const reassignEmail = ref('')
const reassignDueDate = ref('')
const reassignErr = ref('')
const reassignBusy = ref(false)

// Complete Journey override modal state
const completeModalOpen = ref(false)
const completeOverrideReason = ref('')
const completeErr = ref('')
const stateBusy = ref(false)

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    detail.value = await props.api.journeyDetail(props.name)
    loaded.value = true
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

async function loadIntegrations(): Promise<void> {
  const [integRes, crmRes, schedRes] = await Promise.allSettled([
    props.api.integrations(),
    probeCRM(props.ctx),
    probeScheduler(props.ctx),
  ])
  if (integRes.status === 'fulfilled') {
    integrations.value = integRes.value
    if (!sandboxTemplate.value && integRes.value.infrastructure.templates.length > 0) {
      sandboxTemplate.value = integRes.value.infrastructure.templates[0].name
    }
    if (integRes.value.worksuite.libraries.length > 0) {
      docLibrary.value = integRes.value.worksuite.libraries[0].name
    }
  }
  if (crmRes.status === 'fulfilled') crm.value = crmRes.value
  if (schedRes.status === 'fulfilled') {
    scheduler.value = schedRes.value
    if (!selectedEventType.value && schedRes.value.eventTypes.length > 0) {
      selectedEventType.value = schedRes.value.eventTypes[0].metadata.name
    }
  }
}

onMounted(() => {
  publishOnboardingViewState(props.ctx, 'journey-detail', { journey: props.name })
  void load()
  void loadIntegrations()
})

useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.watchJourneys(props.name)] }),
  () => {
    void load()
  },
)

const journeyHealth = computed(() => detail.value?.health ?? detail.value?.journey.status?.health ?? 'on_track')
const journeyTimeline = computed(() => {
  if (!detail.value) return null
  return computeJourneyTimeline(
    detail.value.journey.spec?.startDate,
    detail.value.journey.spec?.targetDate,
    detail.value.today,
    detail.value.journey.spec?.state,
  )
})
const welcomeDocRef = computed(() => detail.value?.journey.spec?.welcomeDocRef || detail.value?.journey.status?.welcomeDocRef || '')
const sandboxInstanceRef = computed(() => detail.value?.journey.spec?.sandboxInstanceRef || detail.value?.journey.status?.sandboxInstanceRef || '')

const templateOptions = computed(() =>
  (integrations.value?.infrastructure.templates ?? []).map(t => ({
    value: t.name,
    label: t.displayName || t.name,
  })),
)

const libraryOptions = computed(() =>
  (integrations.value?.worksuite.libraries ?? [{ name: 'default', displayName: 'Default Library' }]).map(l => ({
    value: l.name,
    label: l.displayName || l.name,
  })),
)

const eventTypeOptions = computed(() =>
  scheduler.value.eventTypes.map(ev => ({
    value: ev.metadata.name,
    label: `${ev.spec?.title || ev.metadata.name} (${ev.spec?.durationMinutes ?? 30}m)`,
  })),
)

const matchedCRM = computed(() => {
  if (!detail.value) return null
  return matchCRMAccount(crm.value, {
    crmAccountRef: detail.value.journey.spec?.crmAccountRef,
    subjectName: detail.value.journey.spec?.subjectName,
    subjectEmail: detail.value.journey.spec?.subjectEmail,
  })
})

const matchedPRs = computed(() => {
  const prs = integrations.value?.code.pullRequests ?? []
  const repoRef = detail.value?.journey.spec?.repositoryRef ?? ''
  if (repoRef) {
    return prs.filter(p => p.repository === repoRef).slice(0, 4)
  }
  return prs.slice(0, 3)
})

const visiblePhases = computed(() => {
  const phases = detail.value?.phases ?? []
  if (activePhaseFilter.value === 'all') return phases
  return phases.filter(p => p.phase === activePhaseFilter.value)
})

function togglePhaseCollapse(phase: string): void {
  collapsedPhases.value = {
    ...collapsedPhases.value,
    [phase]: !collapsedPhases.value[phase],
  }
}

function selectStepperPhase(phase: OnboardingPhase): void {
  activePhaseFilter.value = activePhaseFilter.value === phase ? 'all' : phase
  collapsedPhases.value = { ...collapsedPhases.value, [phase]: false }
}

async function toggleTaskCheckbox(task: MaterializedTask): Promise<void> {
  const next = task.status === 'completed' ? 'pending' : 'completed'
  await setTaskStatus(task, next)
}

async function setTaskStatus(task: MaterializedTask, status: 'pending' | 'in_progress' | 'completed'): Promise<void> {
  taskBusyKey.value = task.taskKey
  try {
    await props.api.updateTask(props.name, { taskKey: task.taskKey, status })
    toast('ok', `Marked "${task.title}" as ${taskStatusLabel(status)}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    taskBusyKey.value = null
  }
}

function startQuickEdit(task: MaterializedTask): void {
  if (quickEditKey.value === task.taskKey) {
    quickEditKey.value = null
    return
  }
  quickEditKey.value = task.taskKey
  quickEditEmail.value = task.assigneeEmail ?? ''
  quickEditDueDate.value = task.dueDate
}

async function saveQuickEdit(task: MaterializedTask): Promise<void> {
  if (!quickEditEmail.value.trim() && !quickEditDueDate.value.trim()) return
  taskBusyKey.value = task.taskKey
  try {
    await props.api.reassignTask(props.name, {
      taskKey: task.taskKey,
      assigneeEmail: quickEditEmail.value.trim() || undefined,
      dueDate: quickEditDueDate.value.trim() || undefined,
    })
    toast('ok', `Updated "${task.title}".`)
    quickEditKey.value = null
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    taskBusyKey.value = null
  }
}

async function handleGenerateWelcomeDoc(): Promise<void> {
  if (!detail.value) return
  docBusy.value = true
  docSessionError.value = ''
  try {
    const res = await props.api.generateWelcomeDoc(props.name, {
      libraryName: docLibrary.value || 'default',
      title: `30-60-90 Day Plan: ${detail.value.journey.spec?.subjectName ?? props.name}`,
    })
    if (!res.available) {
      docPreviewTitle.value = res.title || '30-60-90 Day Plan Preview'
      docPreviewMarkdown.value = res.previewMarkdown || buildJourneyChecklistMarkdown(detail.value)
      docPreviewMessage.value = res.message || 'Worksuite is not connected via the add-on service account in this workspace.'
      docPreviewModal.value = true
      return
    }
    toast('ok', `Created Worksuite doc "${res.documentRef}".`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    docBusy.value = false
  }
}

async function handlePublishWithUserSession(): Promise<void> {
  if (!detail.value || !docPreviewMarkdown.value) return
  docSessionBusy.value = true
  docSessionError.value = ''
  const docName = `welcome-${slugify(props.name).slice(0, 38)}-${Math.random().toString(36).slice(2, 6)}`
  const res = await publishWorksuiteDocWithUserSession(props.ctx, {
    name: docName,
    title: docPreviewTitle.value || `30-60-90 Day Plan: ${detail.value.journey.spec?.subjectName ?? props.name}`,
    markdown: docPreviewMarkdown.value,
    libraryName: docLibrary.value || 'default',
  })
  docSessionBusy.value = false
  if (!res.ok) {
    docSessionError.value = `Your session could not create a Worksuite document (${res.message || `HTTP ${res.status}`}). Copy or download the Markdown below instead.`
    return
  }
  toast('ok', `Published Worksuite doc "${res.documentRef || docName}" with your session.`)
  docPreviewModal.value = false
  await load()
}

async function copyMarkdownText(text: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    toast('ok', 'Copied checklist Markdown to clipboard.')
  } catch {
    toast('error', 'Clipboard access was blocked; use Download .md instead.')
  }
}

function downloadMarkdownText(filename: string, text: string): void {
  const blob = new Blob([text], { type: 'text/markdown;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
  toast('ok', `Downloaded ${filename}.`)
}

function handleDownloadChecklistMarkdown(): void {
  if (!detail.value) return
  downloadMarkdownText(`${props.name}-checklist.md`, buildJourneyChecklistMarkdown(detail.value))
}

async function markPhaseComplete(phase: PhaseGroup): Promise<void> {
  const openTasks = incompleteTasksInPhase(phase)
  if (openTasks.length === 0) return
  phaseBulkBusy.value = phase.phase
  let completed = 0
  try {
    for (const task of openTasks) {
      await props.api.updateTask(props.name, { taskKey: task.taskKey, status: 'completed' })
      completed++
    }
    toast('ok', `Completed ${pluralize(completed, 'task')} in ${phase.label}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
    if (completed > 0) await load()
  } finally {
    phaseBulkBusy.value = null
  }
}

async function handleProvisionSandbox(): Promise<void> {
  if (!sandboxTemplate.value) {
    toast('error', 'Choose an Infrastructure template first.')
    return
  }
  const ok = await confirmDialog({
    title: 'Provision dev sandbox?',
    message: `Create a new Infrastructure Instance from template "${sandboxTemplate.value}" for ${detail.value?.journey.spec?.subjectName ?? props.name}.`,
    confirmLabel: 'Provision Sandbox',
  })
  if (!ok) return
  sandboxBusy.value = true
  try {
    const res = await props.api.provisionSandbox(props.name, {
      template: sandboxTemplate.value,
    })
    if (!res.available) {
      toast('error', res.message || 'Infrastructure add-on is not connected.')
      return
    }
    toast('ok', `Provisioned sandbox "${res.instanceRef}".`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    sandboxBusy.value = false
  }
}

async function openScheduleModal(): Promise<void> {
  scheduleErr.value = ''
  scheduleNotes.value = `Onboarding kickoff for ${detail.value?.journey.spec?.subjectName ?? props.name}`
  scheduleModalOpen.value = true
  await loadSlotsForSelected()
}

async function loadSlotsForSelected(): Promise<void> {
  if (!selectedEventType.value) return
  scheduleSlotsLoading.value = true
  scheduleErr.value = ''
  scheduleSlots.value = []
  selectedSlotStart.value = ''
  try {
    const today = detail.value?.today || new Date().toISOString().slice(0, 10)
    const slots = await fetchSchedulerSlots(props.ctx, selectedEventType.value, today, 10, Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC')
    scheduleSlots.value = slots.slice(0, 12)
    if (scheduleSlots.value.length > 0) selectedSlotStart.value = scheduleSlots.value[0].startsAt
  } catch (e) {
    scheduleErr.value = errorMessage(e)
  } finally {
    scheduleSlotsLoading.value = false
  }
}

async function confirmScheduleBooking(): Promise<void> {
  if (!detail.value || !selectedEventType.value || !selectedSlotStart.value) {
    scheduleErr.value = 'Select an event type and available time slot.'
    return
  }
  const guestName = detail.value.journey.spec?.subjectName || props.name
  const guestEmail = detail.value.journey.spec?.subjectEmail || 'onboarding@acme.dev'
  scheduleBusy.value = true
  scheduleErr.value = ''
  try {
    await bookSchedulerMeeting(props.ctx, selectedEventType.value, {
      startsAt: selectedSlotStart.value,
      guestName,
      guestEmail,
      guestTimezone: Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
      notes: scheduleNotes.value.trim() || undefined,
    })
    toast('ok', `Booked kickoff meeting for ${guestName}.`)
    scheduleModalOpen.value = false
  } catch (e) {
    scheduleErr.value = errorMessage(e)
  } finally {
    scheduleBusy.value = false
  }
}

function formatSlotTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(undefined, { weekday: 'short', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })
}

function openSkipModal(task: MaterializedTask): void {
  skipTarget.value = task
  skipNote.value = ''
  skipOverrideReason.value = ''
  skipErr.value = ''
}

async function confirmSkip(): Promise<void> {
  const task = skipTarget.value
  if (!task) return
  if (task.required && !skipOverrideReason.value.trim()) {
    skipErr.value = 'This task is required. Provide an override reason to skip it.'
    return
  }
  skipBusy.value = true
  skipErr.value = ''
  try {
    await props.api.updateTask(props.name, {
      taskKey: task.taskKey,
      status: 'skipped',
      note: skipNote.value.trim() || undefined,
      overrideReason: skipOverrideReason.value.trim() || undefined,
    })
    toast('ok', `Skipped "${task.title}".`)
    skipTarget.value = null
    await load()
  } catch (e) {
    skipErr.value = errorMessage(e)
  } finally {
    skipBusy.value = false
  }
}

function openReassignModal(task: MaterializedTask): void {
  reassignTarget.value = task
  reassignEmail.value = task.assigneeEmail ?? ''
  reassignDueDate.value = task.dueDate
  reassignErr.value = ''
}

async function confirmReassign(): Promise<void> {
  const task = reassignTarget.value
  if (!task) return
  if (!reassignEmail.value.trim() && !reassignDueDate.value.trim()) {
    reassignErr.value = 'Enter an assignee email or due date.'
    return
  }
  reassignBusy.value = true
  reassignErr.value = ''
  try {
    await props.api.reassignTask(props.name, {
      taskKey: task.taskKey,
      assigneeEmail: reassignEmail.value.trim() || undefined,
      dueDate: reassignDueDate.value.trim() || undefined,
    })
    toast('ok', `Updated assignment for "${task.title}".`)
    reassignTarget.value = null
    await load()
  } catch (e) {
    reassignErr.value = errorMessage(e)
  } finally {
    reassignBusy.value = false
  }
}

async function transitionState(next: JourneyState): Promise<void> {
  if (!detail.value) return
  if (next === 'completed' && detail.value.metrics.requiredRemaining > 0) {
    completeOverrideReason.value = ''
    completeErr.value = ''
    completeModalOpen.value = true
    return
  }
  stateBusy.value = true
  try {
    await props.api.setJourneyState(props.name, { state: next })
    toast('ok', `Journey moved to ${stateLabel(next)}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    stateBusy.value = false
  }
}

async function confirmCompleteOverride(): Promise<void> {
  if (!completeOverrideReason.value.trim()) {
    completeErr.value = 'An override reason is required while required tasks remain open.'
    return
  }
  stateBusy.value = true
  completeErr.value = ''
  try {
    await props.api.setJourneyState(props.name, {
      state: 'completed',
      overrideReason: completeOverrideReason.value.trim(),
    })
    toast('ok', 'Journey marked completed with override.')
    completeModalOpen.value = false
    await load()
  } catch (e) {
    completeErr.value = errorMessage(e)
  } finally {
    stateBusy.value = false
  }
}

async function deleteJourney(): Promise<void> {
  if (!detail.value) return
  const ok = await confirmDialog({
    title: 'Delete journey?',
    message: `This removes ${detail.value.journey.spec?.subjectName ?? props.name} and deletes all materialized tasks.`,
    confirmLabel: 'Delete journey',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteJourney(props.name, detail.value.journey.metadata.uid)
    toast('ok', `Deleted journey ${props.name}.`)
    props.go('journeys')
  } catch (e) {
    toast('error', errorMessage(e))
  }
}
</script>

<template>
  <ResourcePage
    :title="detail?.journey.spec?.subjectName ?? name"
    :subtitle="detail ? `${kindLabel(detail.journey.spec?.kind)} · ${detail.journey.spec?.planRef ?? ''}` : ''"
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :retryable="true"
    @retry="load"
  >
    <template #back>
      <ResourceBackLink :href="href('journeys') ?? '#'" @back="e => go('journeys', e)">
        Back to Journeys
      </ResourceBackLink>
    </template>

    <template #actions>
      <template v-if="detail">
        <button
          type="button"
          class="k-btn k-btn--ghost"
          :class="{ 'ob-btn-active': buddyOpen }"
          @click="buddyOpen = !buddyOpen"
        >
          <Bot :size="14" />
          <span>{{ buddyOpen ? 'Hide Buddy' : 'Onboarding Buddy' }}</span>
        </button>
        <button
          v-if="detail.journey.spec?.state !== 'paused' && detail.journey.spec?.state !== 'completed'"
          type="button"
          class="k-btn k-btn--ghost"
          :disabled="stateBusy"
          @click="transitionState('paused')"
        >
          <Pause :size="14" />
          <span>Pause</span>
        </button>
        <button
          v-if="detail.journey.spec?.state === 'paused' || detail.journey.spec?.state === 'planned'"
          type="button"
          class="k-btn k-btn--ghost"
          :disabled="stateBusy"
          @click="transitionState('active')"
        >
          <Play :size="14" />
          <span>Resume</span>
        </button>
        <button
          v-if="detail.journey.spec?.state !== 'completed'"
          type="button"
          class="k-btn k-btn--primary"
          :disabled="stateBusy"
          @click="transitionState('completed')"
        >
          <Check :size="14" />
          <span>Mark Complete</span>
        </button>
        <button type="button" class="k-btn k-btn--danger" @click="deleteJourney">
          <Trash2 :size="14" />
          <span>Delete</span>
        </button>
      </template>
    </template>

    <div v-if="detail" class="ob-detail-layout">
      <div class="ob-stack">
        <!-- Summary Facts -->
        <ResourceSectionCard title="Journey Overview">
          <dl class="ob-facts">
            <div>
              <dt>Health</dt>
              <dd><StatusBadge :status="healthLabel(journeyHealth)" :tone="healthTone(journeyHealth)" /></dd>
            </div>
            <div>
              <dt>State</dt>
              <dd><StatusBadge :status="stateLabel(detail.journey.spec?.state)" :tone="stateTone(detail.journey.spec?.state)" /></dd>
            </div>
            <div>
              <dt>Progress</dt>
              <dd class="ob-tabular">{{ formatBpsPercent(detail.metrics.progressBps) }} ({{ detail.metrics.completedTasks + detail.metrics.skippedTasks }}/{{ detail.metrics.totalTasks }})</dd>
            </div>
            <div>
              <dt>Required / Overdue</dt>
              <dd class="ob-tabular">{{ detail.metrics.requiredRemaining }} open · {{ detail.metrics.overdueTasks }} late</dd>
            </div>
            <div>
              <dt>Start Date</dt>
              <dd class="ob-tabular">{{ formatShortDate(detail.journey.spec?.startDate) }}</dd>
            </div>
            <div>
              <dt>Target Date</dt>
              <dd class="ob-tabular">{{ formatShortDate(detail.journey.spec?.targetDate) }}</dd>
            </div>
            <div>
              <dt>Manager / Owner</dt>
              <dd>{{ detail.journey.spec?.managerEmail || '—' }}</dd>
            </div>
            <div>
              <dt>Buddy / SE</dt>
              <dd>{{ detail.journey.spec?.buddyEmail || '—' }}</dd>
            </div>
          </dl>
          <!-- Visual Timeline Bar with Today Marker -->
          <div v-if="journeyTimeline" class="ob-timeline" :class="`ob-timeline--${journeyTimeline.phase}`" role="region" aria-label="Journey timeline progress">
            <div class="ob-timeline-head">
              <span class="ob-timeline-title">Timeline</span>
              <span class="ob-timeline-status ob-tabular">{{ journeyTimeline.label }}</span>
            </div>
            <div class="ob-timeline-track">
              <div class="ob-timeline-fill" :style="{ width: `${journeyTimeline.phase === 'completed' ? 100 : journeyTimeline.elapsedPct}%` }" />
              <div
                v-if="journeyTimeline.day30Pct !== null"
                class="ob-timeline-tick"
                :style="{ left: `${journeyTimeline.day30Pct}%` }"
                title="Day 30 milestone"
              >
                <span class="ob-timeline-tick-label ob-tabular">Day 30</span>
              </div>
              <div
                v-if="journeyTimeline.phase !== 'completed'"
                class="ob-timeline-today"
                :style="{ left: `${journeyTimeline.elapsedPct}%` }"
                :title="`Today (${formatShortDate(journeyTimeline.today)})`"
              >
                <span class="ob-timeline-today-label">Today</span>
              </div>
            </div>
            <div class="ob-timeline-ends ob-tabular">
              <span>Start {{ formatShortDate(journeyTimeline.startDate) }}</span>
              <span>Target {{ formatShortDate(journeyTimeline.targetDate) }}</span>
            </div>
          </div>

          <p v-if="detail.journey.spec?.notes" class="ob-task-note" style="margin-top: 12px">{{ detail.journey.spec.notes }}</p>
        </ResourceSectionCard>

        <!-- Railgrid Platform Action Cards -->
        <section class="ob-actions-grid" aria-label="Railgrid platform actions">
          <!-- Worksuite Welcome Doc -->
          <article class="k-card ob-action-card">
            <div class="ob-action-head">
              <FileText :size="15" />
              <strong>30-60-90 Day Plan</strong>
              <span class="ob-tag">Worksuite</span>
            </div>
            <p class="ob-action-desc">
              <template v-if="welcomeDocRef">
                Linked document: <code>{{ welcomeDocRef }}</code>
              </template>
              <template v-else>
                Generate a personalized Welcome Packet with phase milestones and contacts.
              </template>
            </p>
            <div v-if="integrations?.worksuite.available && libraryOptions.length > 1" style="margin-top: 4px">
              <FormSelect v-model="docLibrary" :options="libraryOptions" aria-label="Worksuite library" />
            </div>
            <div class="ob-action-foot" style="gap: 6px; flex-wrap: wrap">
              <button type="button" class="k-btn k-btn--primary" :disabled="docBusy" @click="handleGenerateWelcomeDoc">
                <FileText :size="13" />
                <span>{{ docBusy ? 'Generating…' : welcomeDocRef ? 'Regenerate Plan' : 'Generate Plan' }}</span>
              </button>
              <button type="button" class="k-btn k-btn--ghost" @click="handleDownloadChecklistMarkdown">
                <Download :size="13" />
                <span>.md</span>
              </button>
            </div>
          </article>

          <!-- Infrastructure Dev Sandbox -->
          <article class="k-card ob-action-card">
            <div class="ob-action-head">
              <Box :size="15" />
              <strong>Dev Sandbox</strong>
              <span class="ob-tag">Infrastructure</span>
            </div>
            <p class="ob-action-desc">
              <template v-if="sandboxInstanceRef">
                Provisioned instance: <code>{{ sandboxInstanceRef }}</code>
              </template>
              <template v-else-if="integrations?.infrastructure.available">
                Explicitly provision a sandbox from a catalog template (never automatic).
              </template>
              <template v-else>
                Bind Infrastructure to provision developer sandboxes on click.
              </template>
            </p>
            <div v-if="integrations?.infrastructure.available && templateOptions.length > 0" style="margin-top: 4px">
              <FormSelect v-model="sandboxTemplate" :options="templateOptions" aria-label="Sandbox template" />
            </div>
            <div class="ob-action-foot">
              <button
                type="button"
                class="k-btn k-btn--ghost"
                :disabled="sandboxBusy || !integrations?.infrastructure.available || !sandboxTemplate"
                @click="handleProvisionSandbox"
              >
                <Box :size="13" />
                <span>{{ sandboxBusy ? 'Provisioning…' : 'Provision Sandbox' }}</span>
              </button>
            </div>
          </article>

          <!-- Code First PR Tracker -->
          <article class="k-card ob-action-card">
            <div class="ob-action-head">
              <GitPullRequest :size="15" />
              <strong>First PR Tracker</strong>
              <span class="ob-tag">Code</span>
            </div>
            <p v-if="!integrations?.code.available" class="ob-action-desc">
              Bind Code to track starter repositories and pull requests.
            </p>
            <template v-else>
              <p class="ob-action-desc ob-tabular">
                {{ pluralize(integrations.code.repositoryCount, 'repo') }} · {{ pluralize(integrations.code.pullRequestCount, 'PR') }}
                <template v-if="detail.journey.spec?.repositoryRef"> · Tracking <code>{{ detail.journey.spec.repositoryRef }}</code></template>
              </p>
              <ul v-if="matchedPRs.length > 0" class="ob-mini-list">
                <li v-for="pr in matchedPRs" :key="pr.name">
                  <span class="ob-mini-list-title">{{ pr.title }}</span>
                  <span class="ob-tag">{{ pr.state }}</span>
                </li>
              </ul>
            </template>
          </article>

          <!-- Scheduler Kickoff -->
          <article class="k-card ob-action-card">
            <div class="ob-action-head">
              <CalendarPlus :size="15" />
              <strong>Kickoff Check-in</strong>
              <span class="ob-tag">Scheduler</span>
            </div>
            <p class="ob-action-desc">
              <template v-if="scheduler.available && scheduler.eventTypes.length > 0">
                Book a live kickoff or Day-30 check-in using {{ pluralize(scheduler.eventTypes.length, 'event type') }}.
              </template>
              <template v-else>
                Install Scheduler add-on to book kickoff meetings directly from here.
              </template>
            </p>
            <div class="ob-action-foot">
              <button
                type="button"
                class="k-btn k-btn--ghost"
                :disabled="!scheduler.available || scheduler.eventTypes.length === 0"
                @click="openScheduleModal"
              >
                <CalendarPlus :size="13" />
                <span>Book Kickoff</span>
              </button>
            </div>
          </article>

          <!-- Linked CRM Account Card (customer journeys or matched accounts) -->
          <article v-if="matchedCRM" class="k-card ob-action-card ob-action-card--crm">
            <div class="ob-action-head">
              <Building2 :size="15" />
              <strong>{{ matchedCRM.account.spec?.displayName || matchedCRM.account.metadata.name }}</strong>
              <span class="ob-tag ob-tag--required">CRM</span>
            </div>
            <div class="ob-crm-metrics ob-tabular">
              <span>ARR {{ formatCurrencyCents(matchedCRM.account.spec?.arrCents) }}</span>
              <span>·</span>
              <span>Pipeline {{ formatCurrencyCents(matchedCRM.totalOpenDealCents) }}</span>
              <template v-if="matchedCRM.account.spec?.tier">
                <span>·</span>
                <span>{{ matchedCRM.account.spec.tier }}</span>
              </template>
            </div>
            <ul v-if="matchedCRM.contacts.length > 0" class="ob-mini-list">
              <li v-for="c in matchedCRM.contacts.slice(0, 3)" :key="c.metadata.name">
                <span class="ob-mini-list-title">{{ c.spec?.fullName || c.spec?.email || c.metadata.name }}</span>
                <span class="ob-tag">{{ c.spec?.role || 'contact' }}</span>
              </li>
            </ul>
          </article>
        </section>

        <!-- Phase Milestone Stepper Timeline -->
        <section class="ob-stepper" aria-label="Onboarding phase milestone stepper">
          <button
            v-for="(phase, idx) in detail.phases"
            :key="phase.phase"
            type="button"
            class="ob-step"
            :class="{
              'ob-step--active': activePhaseFilter === phase.phase,
              'ob-step--done': phase.totalTasks > 0 && phase.progressBps === 10000,
              'ob-step--overdue': phase.overdueTasks > 0,
            }"
            @click="selectStepperPhase(phase.phase)"
          >
            <div class="ob-step-top">
              <span class="ob-step-node ob-tabular">
                <Check v-if="phase.totalTasks > 0 && phase.progressBps === 10000" :size="11" />
                <template v-else>{{ idx + 1 }}</template>
              </span>
              <span class="ob-step-label">{{ phase.label }}</span>
              <span class="ob-step-count ob-tabular">{{ phase.completedTasks + phase.skippedTasks }}/{{ phase.totalTasks }}</span>
            </div>
            <div class="ob-progress-track">
              <div
                class="ob-progress-fill"
                :class="{
                  'ob-progress-fill--success': phase.totalTasks > 0 && phase.progressBps === 10000,
                  'ob-progress-fill--danger': phase.overdueTasks > 0,
                }"
                :style="{ width: `${Math.round(phase.progressBps / 100)}%` }"
              />
            </div>
            <span v-if="phase.overdueTasks > 0" class="ob-cell-sub ob-tabular" style="color: var(--color-danger, #b22a32)">
              {{ pluralize(phase.overdueTasks, 'overdue') }}
            </span>
            <span v-else class="ob-cell-sub ob-tabular">{{ formatBpsPercent(phase.progressBps) }}</span>
          </button>
        </section>

        <!-- Grouped Phase Checklists -->
        <div v-for="phase in visiblePhases" :key="phase.phase" class="ob-phase-group">
          <div class="ob-phase-header-row">
            <button type="button" class="ob-phase-header" @click="togglePhaseCollapse(phase.phase)">
              <div class="ob-phase-header-left">
                <ChevronRight v-if="collapsedPhases[phase.phase]" :size="15" />
                <ChevronDown v-else :size="15" />
                <strong>{{ phase.label }}</strong>
                <span class="ob-cell-sub ob-tabular">{{ pluralize(phase.totalTasks, 'task') }}</span>
              </div>
              <div class="ob-phase-header-right">
                <span v-if="phase.overdueTasks > 0" class="ob-tag ob-tag--overdue ob-tabular">{{ pluralize(phase.overdueTasks, 'overdue') }}</span>
                <span class="ob-tag ob-tabular">{{ formatBpsPercent(phase.progressBps) }}</span>
              </div>
            </button>
            <button
              v-if="incompleteTasksInPhase(phase).length > 0"
              type="button"
              class="k-btn k-btn--ghost ob-phase-bulk-btn"
              :disabled="phaseBulkBusy === phase.phase"
              @click.stop="markPhaseComplete(phase)"
            >
              <CheckCheck :size="13" />
              <span>{{ phaseBulkBusy === phase.phase ? 'Completing…' : 'Mark phase complete' }}</span>
            </button>
          </div>

          <template v-if="!collapsedPhases[phase.phase]">
            <p v-if="phase.tasks.length === 0" class="ob-cell-sub" style="padding: 4px 14px">
              No tasks scheduled for {{ phase.label }}.
            </p>
            <article
              v-for="task in phase.tasks"
              :key="task.id"
              class="ob-task-card"
              :class="{
                'ob-task-card--done': task.status === 'completed' || task.status === 'skipped',
                'ob-task-card--overdue': task.isOverdue,
              }"
            >
              <button
                type="button"
                class="ob-task-check"
                :class="{ 'ob-task-check--done': task.status === 'completed' }"
                :disabled="taskBusyKey === task.taskKey"
                :aria-label="task.status === 'completed' ? `Reopen ${task.title}` : `Complete ${task.title}`"
                @click="toggleTaskCheckbox(task)"
              >
                <Check v-if="task.status === 'completed'" :size="12" />
              </button>

              <div class="ob-task-main">
                <div class="ob-task-title-row">
                  <span class="ob-task-title" :class="{ 'ob-task-title--done': task.status === 'completed' || task.status === 'skipped' }">
                    {{ task.title }}
                  </span>
                  <span v-if="task.required" class="ob-tag ob-tag--required">Required</span>
                  <StatusBadge
                    :status="taskStatusLabel(task.status)"
                    :tone="task.status === 'completed' ? 'success' : task.status === 'skipped' ? 'muted' : task.isOverdue ? 'danger' : task.status === 'in_progress' ? 'warning' : 'muted'"
                  />
                  <span v-if="task.isOverdue" class="ob-tag ob-tag--overdue ob-tabular">
                    <AlertTriangle :size="11" />
                    <span>{{ pluralize(task.daysOverdue, 'day') }} overdue</span>
                  </span>
                </div>
                <p v-if="task.description" class="ob-task-desc">{{ task.description }}</p>
                <div class="ob-task-meta">
                  <button type="button" class="ob-meta-btn" title="Quick-edit assignee or due date" @click="startQuickEdit(task)">
                    <UserCheck :size="12" />
                    <span>{{ task.ownerRole }}<template v-if="task.assigneeEmail"> ({{ task.assigneeEmail }})</template></span>
                  </button>
                  <button type="button" class="ob-meta-btn ob-tabular" title="Quick-edit due date" @click="startQuickEdit(task)">
                    <Calendar :size="12" />
                    <span>Due {{ formatShortDate(task.dueDate) }}</span>
                  </button>
                  <a v-if="task.linkUrl" class="ob-link" :href="task.linkUrl" target="_blank" rel="noopener noreferrer">
                    <ExternalLink :size="12" />
                    <span>Guide</span>
                  </a>
                </div>

                <!-- Inline Assignee & Due Date Quick-Edit -->
                <div v-if="quickEditKey === task.taskKey" class="ob-quick-edit">
                  <input v-model="quickEditEmail" class="k-input" type="email" placeholder="Assignee email" />
                  <input v-model="quickEditDueDate" class="k-input" type="date" />
                  <button type="button" class="k-btn k-btn--primary" :disabled="taskBusyKey === task.taskKey" @click="saveQuickEdit(task)">Save</button>
                  <button type="button" class="k-btn k-btn--ghost" @click="quickEditKey = null">Cancel</button>
                </div>

                <p v-if="task.note" class="ob-task-note">{{ task.note }}</p>
              </div>

              <div class="ob-task-actions">
                <button
                  v-if="task.status === 'pending'"
                  type="button"
                  class="k-btn k-btn--ghost"
                  :disabled="taskBusyKey === task.taskKey"
                  @click="setTaskStatus(task, 'in_progress')"
                >
                  <span>Start</span>
                </button>
                <button
                  v-if="task.status === 'completed' || task.status === 'skipped'"
                  type="button"
                  class="k-btn k-btn--ghost"
                  :disabled="taskBusyKey === task.taskKey"
                  @click="setTaskStatus(task, 'pending')"
                >
                  <RotateCcw :size="13" />
                  <span>Reopen</span>
                </button>
                <button
                  v-if="task.status !== 'skipped' && task.status !== 'completed'"
                  type="button"
                  class="k-btn k-btn--ghost"
                  :disabled="taskBusyKey === task.taskKey"
                  @click="openSkipModal(task)"
                >
                  <SkipForward :size="13" />
                  <span>Skip</span>
                </button>
                <button type="button" class="k-btn k-btn--text" @click="openReassignModal(task)">
                  Reassign
                </button>
              </div>
            </article>
          </template>
        </div>
      </div>

      <!-- Collapsible Onboarding Buddy Agent Drawer -->
      <OnboardingBuddyDrawer
        v-if="buddyOpen"
        :ctx="ctx"
        :open="buddyOpen"
        :journey-name="name"
        :subject-name="detail.journey.spec?.subjectName ?? name"
        :kind="detail.journey.spec?.kind ?? 'employee'"
        :health="journeyHealth"
        :overdue-count="detail.metrics.overdueTasks"
        @close="buddyOpen = false"
      />
    </div>

    <!-- Worksuite Offline Preview Modal -->
    <ModalDialog
      :open="docPreviewModal"
      :title="docPreviewTitle"
      :description="docPreviewMessage"
      size="lg"
      @close="docPreviewModal = false"
    >
      <div class="ob-modal-form">
        <p v-if="docSessionError" class="ob-field-error">{{ docSessionError }}</p>
        <pre class="ob-preview-markdown">{{ docPreviewMarkdown }}</pre>
        <div class="ob-modal-actions" style="flex-wrap: wrap; gap: 6px">
          <button type="button" class="k-btn k-btn--ghost" @click="copyMarkdownText(docPreviewMarkdown)">
            <Copy :size="13" />
            <span>Copy</span>
          </button>
          <button
            type="button"
            class="k-btn k-btn--ghost"
            @click="downloadMarkdownText(`${name}-30-60-90-plan.md`, docPreviewMarkdown)"
          >
            <Download :size="13" />
            <span>Download .md</span>
          </button>
          <button
            type="button"
            class="k-btn k-btn--primary"
            :disabled="docSessionBusy"
            @click="handlePublishWithUserSession"
          >
            <FileText :size="13" />
            <span>{{ docSessionBusy ? 'Publishing…' : 'Publish with session' }}</span>
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="docPreviewModal = false">Close</button>
        </div>
      </div>
    </ModalDialog>

    <!-- Book Kickoff Modal (Scheduler Integration) -->
    <ModalDialog
      :open="scheduleModalOpen"
      title="Book Onboarding Kickoff"
      description="Pick an event type and live available slot from Scheduler."
      size="md"
      :busy="scheduleBusy"
      @close="scheduleModalOpen = false"
    >
      <form class="ob-modal-form" @submit.prevent="confirmScheduleBooking">
        <label class="ob-field">
          <span class="ob-field-label">Event type</span>
          <FormSelect
            v-model="selectedEventType"
            :options="eventTypeOptions"
            aria-label="Scheduler event type"
            @update:model-value="loadSlotsForSelected"
          />
        </label>
        <div class="ob-field">
          <span class="ob-field-label">Available slots</span>
          <p v-if="scheduleSlotsLoading" class="ob-cell-sub">Loading available slots…</p>
          <p v-else-if="scheduleSlots.length === 0" class="ob-cell-sub">No open slots in the next 10 days.</p>
          <div v-else class="ob-slot-grid">
            <button
              v-for="slot in scheduleSlots"
              :key="slot.startsAt"
              type="button"
              class="ob-slot-pill"
              :class="{ 'ob-slot-pill--active': selectedSlotStart === slot.startsAt }"
              @click="selectedSlotStart = slot.startsAt"
            >
              {{ formatSlotTime(slot.startsAt) }}
            </button>
          </div>
        </div>
        <label class="ob-field">
          <span class="ob-field-label">Notes</span>
          <textarea v-model="scheduleNotes" class="k-input" rows="2" />
        </label>
        <p v-if="scheduleErr" class="ob-field-error">{{ scheduleErr }}</p>
        <div class="ob-modal-actions">
          <button type="button" class="k-btn k-btn--ghost" :disabled="scheduleBusy" @click="scheduleModalOpen = false">Cancel</button>
          <button type="submit" class="k-btn k-btn--primary" :disabled="scheduleBusy || !selectedSlotStart">
            {{ scheduleBusy ? 'Booking…' : 'Confirm Booking' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <!-- Skip / Required Override Modal -->
    <ModalDialog
      :open="!!skipTarget"
      :title="skipTarget?.required ? 'Override Required Task' : 'Skip Task'"
      :description="skipTarget ? skipTarget.title : ''"
      size="sm"
      :busy="skipBusy"
      @close="skipTarget = null"
    >
      <form class="ob-modal-form" @submit.prevent="confirmSkip">
        <div v-if="skipTarget?.required" class="ob-task-note" style="display: flex; gap: 8px; align-items: center; color: var(--color-danger, #b22a32)">
          <ShieldAlert :size="16" />
          <span>This task is marked required. An explicit override reason is recorded for audit.</span>
        </div>
        <label v-if="skipTarget?.required" class="ob-field">
          <span class="ob-field-label">Override reason (required)</span>
          <input v-model="skipOverrideReason" class="k-input" type="text" placeholder="e.g., Approved waiver by IT security" required />
        </label>
        <label class="ob-field">
          <span class="ob-field-label">Note</span>
          <textarea v-model="skipNote" class="k-input" rows="2" placeholder="Optional context" />
        </label>
        <p v-if="skipErr" class="ob-field-error">{{ skipErr }}</p>
        <div class="ob-modal-actions">
          <button type="button" class="k-btn k-btn--ghost" :disabled="skipBusy" @click="skipTarget = null">Cancel</button>
          <button type="submit" class="k-btn k-btn--danger" :disabled="skipBusy">
            {{ skipBusy ? 'Skipping…' : 'Confirm skip' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <!-- Reassign Modal -->
    <ModalDialog
      :open="!!reassignTarget"
      title="Reassign Task"
      :description="reassignTarget ? reassignTarget.title : ''"
      size="sm"
      :busy="reassignBusy"
      @close="reassignTarget = null"
    >
      <form class="ob-modal-form" @submit.prevent="confirmReassign">
        <label class="ob-field">
          <span class="ob-field-label">Assignee email</span>
          <input v-model="reassignEmail" class="k-input" type="email" placeholder="owner@acme.dev" />
        </label>
        <label class="ob-field">
          <span class="ob-field-label">Due date (UTC)</span>
          <input v-model="reassignDueDate" class="k-input" type="date" />
        </label>
        <p v-if="reassignErr" class="ob-field-error">{{ reassignErr }}</p>
        <div class="ob-modal-actions">
          <button type="button" class="k-btn k-btn--ghost" :disabled="reassignBusy" @click="reassignTarget = null">Cancel</button>
          <button type="submit" class="k-btn k-btn--primary" :disabled="reassignBusy">
            {{ reassignBusy ? 'Saving…' : 'Save changes' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <!-- Complete Journey Override Modal -->
    <ModalDialog
      :open="completeModalOpen"
      title="Complete Journey with Open Required Tasks"
      :description="detail ? `${pluralize(detail.metrics.requiredRemaining, 'required task')} still open.` : ''"
      size="sm"
      :busy="stateBusy"
      @close="completeModalOpen = false"
    >
      <form class="ob-modal-form" @submit.prevent="confirmCompleteOverride">
        <label class="ob-field">
          <span class="ob-field-label">Override reason (required)</span>
          <textarea v-model="completeOverrideReason" class="k-input" rows="3" placeholder="Explain why this journey can be closed early." required />
        </label>
        <p v-if="completeErr" class="ob-field-error">{{ completeErr }}</p>
        <div class="ob-modal-actions">
          <button type="button" class="k-btn k-btn--ghost" :disabled="stateBusy" @click="completeModalOpen = false">Cancel</button>
          <button type="submit" class="k-btn k-btn--primary" :disabled="stateBusy">
            {{ stateBusy ? 'Completing…' : 'Complete with override' }}
          </button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
