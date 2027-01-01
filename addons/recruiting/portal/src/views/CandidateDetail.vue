<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  ArrowRight,
  Bot,
  CalendarPlus,
  Check,
  ClipboardPlus,
  Code2,
  Copy,
  Download,
  ExternalLink,
  FileText,
  GitPullRequest,
  RotateCcw,
  Star,
  Trash2,
  UserCheck,
  XCircle,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import {
  ACTIVE_STAGES,
  DEFAULT_RUBRIC_CRITERIA,
  computeConsensusLocal,
  consensusTone,
  formatScore,
  formatShortDate,
  isTerminalStage,
  nextLinearStage,
  pluralize,
  recommendationLabel,
  recommendationTone,
  slugify,
  sourceLabel,
  stageLabel,
  stageTone,
  type CandidateDetailData,
  type CandidateStage,
  type IntegrationsData,
  type Recommendation,
} from '../addon'
import { errorMessage, type RecruitingAPI } from '../api'
import RecruitingCopilotDrawer from '../components/RecruitingCopilotDrawer.vue'
import { publishRecruitingViewState, type AssistantEvent, type RecruitingContext } from '../context'
import {
  bookSchedulerInterview,
  fetchSchedulerSlots,
  probeOnboarding,
  probeScheduler,
  publishWorksuiteDocWithUserSession,
  startOnboardingJourney,
  type OnboardingProbeResult,
  type SchedulerProbeResult,
  type SchedulerSlot,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: RecruitingAPI
  ctx: RecruitingContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()

const detail = ref<CandidateDetailData | null>(null)
const integrations = ref<IntegrationsData | null>(null)
const scheduler = ref<SchedulerProbeResult>({ available: false, eventTypes: [] })
const onboarding = ref<OnboardingProbeResult>({ available: false, plans: [] })
const loaded = ref(false)
const loading = ref(false)
const busyAction = ref(false)
const error = ref<string | null>(null)
const copilotOpen = ref(false)

// Submit scorecard modal state
const showScorecardModal = ref(false)
const scStage = ref<CandidateStage>('interview')
const scInterviewerName = ref('')
const scInterviewerEmail = ref('')
const scRecommendation = ref<Recommendation>('yes')
const scOverallScore = ref(3)
const scCriteriaScores = ref<Record<string, number>>({})
const scStrengths = ref('')
const scConcerns = ref('')
const scSummary = ref('')
const scError = ref('')
const scBusy = ref(false)

// Reject / Reopen modal state
const showStageModal = ref(false)
const targetStage = ref<CandidateStage>('rejected')
const stageReason = ref('')
const stageOverride = ref('')
const stageReopen = ref(false)
const stageError = ref('')

// Worksuite Interview Packet modal state
const packetModalOpen = ref(false)
const packetBusy = ref(false)
const packetLibrary = ref('default')
const packetTitle = ref('')
const packetNotes = ref('')
const packetPreviewMarkdown = ref('')
const packetUnavailableReason = ref('')
const packetPublishedRef = ref('')
const packetSessionBusy = ref(false)
const packetSessionError = ref('')

// Scheduler Interview modal state
const scheduleModalOpen = ref(false)
const selectedEventType = ref('')
const scheduleDate = ref(new Date(Date.now() + 86400_000).toISOString().slice(0, 10))
const scheduleSlots = ref<SchedulerSlot[]>([])
const scheduleSlotsLoading = ref(false)
const selectedSlotStart = ref('')
const scheduleNotes = ref('')
const scheduleBusy = ref(false)
const scheduleErr = ref('')

// Onboarding Handoff modal state
const onboardingModalOpen = ref(false)
const selectedPlan = ref('')
const obStartDate = ref(new Date(Date.now() + 14 * 86400_000).toISOString().slice(0, 10))
const obManagerEmail = ref('')
const obDepartment = ref('')
const obNotes = ref('')
const obBusy = ref(false)
const obErr = ref('')

const stageOptions = [
  { value: 'applied', label: 'Applied' },
  { value: 'screen', label: 'Screen' },
  { value: 'interview', label: 'Interview' },
  { value: 'onsite', label: 'Onsite' },
  { value: 'offer', label: 'Offer' },
  { value: 'hired', label: 'Hired' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'withdrawn', label: 'Withdrawn' },
]

const recOptions = [
  { value: 'strong_yes', label: 'Strong Yes (4)' },
  { value: 'yes', label: 'Yes (3)' },
  { value: 'no', label: 'No (2)' },
  { value: 'strong_no', label: 'Strong No (1)' },
]

async function load() {
  loading.value = true
  try {
    detail.value = await props.api.candidateDetail(props.name)
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadIntegrations() {
  const [integRes, schedRes, obRes] = await Promise.allSettled([
    props.api.integrations(),
    probeScheduler(props.ctx),
    probeOnboarding(props.ctx),
  ])
  if (integRes.status === 'fulfilled') {
    integrations.value = integRes.value
    if (integRes.value.worksuite.libraries.length > 0) {
      packetLibrary.value = integRes.value.worksuite.libraries[0].name
    }
  }
  if (schedRes.status === 'fulfilled') {
    scheduler.value = schedRes.value
    if (!selectedEventType.value && schedRes.value.eventTypes.length > 0) {
      selectedEventType.value = schedRes.value.eventTypes[0].metadata.name
    }
  }
  if (obRes.status === 'fulfilled') {
    onboarding.value = obRes.value
    if (!selectedPlan.value && obRes.value.plans.length > 0) {
      selectedPlan.value = obRes.value.plans[0].metadata.name
    }
  }
}

onMounted(() => {
  publishRecruitingViewState(props.ctx, 'candidate-detail', { candidate: props.name })
  void load()
  void loadIntegrations()
})

useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets(props.name) }), load)

watch(() => props.cited, ev => {
  if (ev?.type === 'resource' && ev.resource === 'candidates' && ev.name === props.name) {
    void load()
  }
})

const candidate = computed(() => detail.value?.candidate ?? null)
const job = computed(() => detail.value?.job ?? null)
const rubricCriteria = computed(() => detail.value?.rubricCriteria?.length ? detail.value.rubricCriteria : DEFAULT_RUBRIC_CRITERIA)
const scorecards = computed(() => detail.value?.scorecards ?? [])
const criteriaAverages = computed(() => detail.value?.criteriaAverages ?? [])
const recBreakdown = computed(() => detail.value?.recommendationBreakdown ?? { strongYes: 0, yes: 0, no: 0, strongNo: 0 })
const consensus = computed(() => detail.value?.consensus ?? computeConsensusLocal(scorecards.value))

const currentRank = computed(() => ACTIVE_STAGES.indexOf(candidate.value?.stage ?? 'applied'))
const nextStage = computed(() => candidate.value ? nextLinearStage(candidate.value.stage) : null)
const terminal = computed(() => isTerminalStage(candidate.value?.stage))
const isOfferOrHired = computed(() => candidate.value?.stage === 'offer' || candidate.value?.stage === 'hired')

const libraryOptions = computed(() =>
  (integrations.value?.worksuite.libraries?.length
    ? integrations.value.worksuite.libraries
    : [{ name: 'default', displayName: 'Default Library' }]
  ).map(l => ({ value: l.name, label: l.displayName || l.name })),
)

const eventTypeOptions = computed(() =>
  scheduler.value.eventTypes.map(ev => ({
    value: ev.metadata.name,
    label: `${ev.spec?.title || ev.metadata.name} (${ev.spec?.durationMinutes ?? 30}m)`,
  })),
)

const onboardingPlanOptions = computed(() =>
  onboarding.value.plans.map(p => ({
    value: p.metadata.name,
    label: p.spec?.displayName || p.metadata.name,
  })),
)

const linkedPullRequests = computed(() => {
  const prs = integrations.value?.code.pullRequests ?? []
  const repoRef = candidate.value?.repositoryRef ?? ''
  const prRef = candidate.value?.pullRequestRef ?? ''
  if (prRef) {
    const exact = prs.filter(p => p.name === prRef)
    if (exact.length) return exact
  }
  if (repoRef) return prs.filter(p => p.repository === repoRef).slice(0, 4)
  return prs.slice(0, 3)
})

const linkedRepos = computed(() => {
  const repos = integrations.value?.code.repositories ?? []
  const repoRef = candidate.value?.repositoryRef ?? ''
  if (repoRef) {
    const exact = repos.filter(r => r.name === repoRef)
    if (exact.length) return exact
  }
  return repos.slice(0, 3)
})

function openScorecardModal() {
  scStage.value = candidate.value?.stage && !isTerminalStage(candidate.value.stage) ? candidate.value.stage : 'onsite'
  scInterviewerName.value = ''
  scInterviewerEmail.value = ''
  scRecommendation.value = 'yes'
  scOverallScore.value = 3
  const map: Record<string, number> = {}
  for (const c of rubricCriteria.value) map[c] = 3
  scCriteriaScores.value = map
  scStrengths.value = ''
  scConcerns.value = ''
  scSummary.value = ''
  scError.value = ''
  showScorecardModal.value = true
}

function openStageModal(stage: CandidateStage, reopen = false) {
  targetStage.value = stage
  stageReopen.value = reopen
  stageReason.value = ''
  stageOverride.value = ''
  stageError.value = ''
  showStageModal.value = true
}

async function quickAdvance(stage: CandidateStage) {
  if (!candidate.value || stage === candidate.value.stage) return
  if (terminal.value) {
    openStageModal(stage, true)
    return
  }
  busyAction.value = true
  try {
    await props.api.advanceStage(props.name, { stage })
    toast('ok', `Moved ${candidate.value.fullName} to ${stageLabel(stage)}`)
    await load()
  } catch (e) {
    const msg = errorMessage(e)
    if (msg.toLowerCase().includes('headcount') || msg.toLowerCase().includes('terminal')) {
      openStageModal(stage, msg.toLowerCase().includes('terminal'))
      stageError.value = msg
    } else {
      toast('error', msg)
    }
  } finally {
    busyAction.value = false
  }
}

async function submitStageChange() {
  stageError.value = ''
  busyAction.value = true
  try {
    await props.api.advanceStage(props.name, {
      stage: targetStage.value,
      rejectionReason: (targetStage.value === 'rejected' || targetStage.value === 'withdrawn') ? stageReason.value.trim() || undefined : undefined,
      reopen: stageReopen.value || undefined,
      overrideReason: stageOverride.value.trim() || undefined,
    })
    toast('ok', `Updated stage to ${stageLabel(targetStage.value)}`)
    showStageModal.value = false
    await load()
  } catch (e) {
    stageError.value = errorMessage(e)
  } finally {
    busyAction.value = false
  }
}

async function submitScorecard() {
  scError.value = ''
  if (!scInterviewerName.value.trim()) {
    scError.value = 'Reviewer name is required.'
    return
  }
  if (!scInterviewerEmail.value.trim() || !scInterviewerEmail.value.includes('@')) {
    scError.value = 'A valid reviewer email is required.'
    return
  }
  scBusy.value = true
  try {
    await props.api.submitScorecard(props.name, {
      stage: scStage.value,
      interviewerName: scInterviewerName.value.trim(),
      interviewerEmail: scInterviewerEmail.value.trim(),
      recommendation: scRecommendation.value,
      overallScore: scOverallScore.value,
      criteriaScores: { ...scCriteriaScores.value },
      strengths: scStrengths.value.trim() || undefined,
      concerns: scConcerns.value.trim() || undefined,
      summary: scSummary.value.trim() || undefined,
    })
    toast('ok', 'Submitted interview scorecard')
    showScorecardModal.value = false
    await load()
  } catch (e) {
    scError.value = errorMessage(e)
  } finally {
    scBusy.value = false
  }
}

// ===== Worksuite Interview Packet =====
function openPacketModal() {
  if (!candidate.value) return
  const roleTitle = job.value?.title || candidate.value.jobRef
  packetTitle.value = `Interview Packet: ${candidate.value.fullName} — ${roleTitle}`
  packetNotes.value = ''
  packetPreviewMarkdown.value = ''
  packetUnavailableReason.value = ''
  packetPublishedRef.value = ''
  packetSessionError.value = ''
  packetModalOpen.value = true
}

async function publishPacket() {
  packetBusy.value = true
  packetSessionError.value = ''
  packetUnavailableReason.value = ''
  try {
    const res = await props.api.publishPacket(props.name, {
      libraryName: packetLibrary.value || 'default',
      title: packetTitle.value.trim() || undefined,
      customNotes: packetNotes.value.trim() || undefined,
    })
    packetPreviewMarkdown.value = res.previewMarkdown || ''
    if (res.available && res.documentRef) {
      packetPublishedRef.value = res.documentRef
      toast('ok', `Published interview packet (${res.documentRef}) to Worksuite`)
      await load()
    } else {
      packetUnavailableReason.value = res.reason || 'Worksuite add-on is not accessible from the backend service account.'
    }
  } catch (e) {
    packetSessionError.value = errorMessage(e)
  } finally {
    packetBusy.value = false
  }
}

async function publishPacketWithSession() {
  if (!packetPreviewMarkdown.value) return
  packetSessionBusy.value = true
  packetSessionError.value = ''
  const docName = `interview-${slugify(props.name).slice(0, 38)}-${Math.random().toString(16).slice(2, 6)}`
  const res = await publishWorksuiteDocWithUserSession(props.ctx, {
    name: docName,
    title: packetTitle.value.trim() || `Interview Packet: ${candidate.value?.fullName || props.name}`,
    markdown: packetPreviewMarkdown.value,
    libraryName: packetLibrary.value || 'default',
  })
  packetSessionBusy.value = false
  if (res.ok) {
    packetPublishedRef.value = res.documentRef || docName
    packetUnavailableReason.value = ''
    try {
      await props.api.patchCandidateSpec(props.name, { interviewPacketDocRef: packetPublishedRef.value })
    } catch {
      // Non-fatal: doc already created in Worksuite.
    }
    toast('ok', `Published interview packet (${packetPublishedRef.value}) with your session`)
    await load()
  } else {
    packetSessionError.value = `Could not publish with your session (${res.message || `HTTP ${res.status}`}). Copy or download the Markdown below.`
  }
}

async function copyMarkdown() {
  try {
    await navigator.clipboard.writeText(packetPreviewMarkdown.value)
    toast('ok', 'Copied Markdown to clipboard')
  } catch {
    toast('error', 'Clipboard unavailable — download the .md file instead')
  }
}

function downloadMarkdown() {
  const blob = new Blob([packetPreviewMarkdown.value], { type: 'text/markdown;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${props.name}-interview-packet.md`
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
  toast('ok', 'Downloaded interview packet Markdown')
}

// ===== Scheduler Interview Booking =====
async function loadSlots() {
  if (!selectedEventType.value || !scheduleDate.value) return
  scheduleSlotsLoading.value = true
  scheduleErr.value = ''
  selectedSlotStart.value = ''
  try {
    const slots = await fetchSchedulerSlots(props.ctx, selectedEventType.value, scheduleDate.value, 5, 'UTC')
    scheduleSlots.value = slots.slice(0, 12)
    if (scheduleSlots.value.length > 0) {
      selectedSlotStart.value = scheduleSlots.value[0].startsAt
    }
  } catch (e) {
    scheduleErr.value = errorMessage(e)
    scheduleSlots.value = []
  } finally {
    scheduleSlotsLoading.value = false
  }
}

function openScheduleModal() {
  if (!candidate.value) return
  scheduleNotes.value = `${stageLabel(candidate.value.stage)} interview for ${job.value?.title || candidate.value.jobRef}`
  scheduleErr.value = ''
  scheduleModalOpen.value = true
  void loadSlots()
}

function formatSlot(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toISOString().replace('T', ' ').slice(0, 16) + ' UTC'
}

async function confirmSchedule() {
  if (!candidate.value || !selectedEventType.value || !selectedSlotStart.value) {
    scheduleErr.value = 'Select an interview type and time slot.'
    return
  }
  scheduleBusy.value = true
  scheduleErr.value = ''
  try {
    const result = await bookSchedulerInterview(props.ctx, selectedEventType.value, {
      startsAt: selectedSlotStart.value,
      guestName: candidate.value.fullName,
      guestEmail: candidate.value.email,
      guestTimezone: 'UTC',
      notes: scheduleNotes.value.trim() || undefined,
    })
    const bookingRef = result.booking?.id || result.id || `${selectedEventType.value}@${selectedSlotStart.value.slice(0, 16)}`
    try {
      await props.api.patchCandidateSpec(props.name, { scheduledBookingRef: bookingRef })
    } catch {
      // Non-fatal: booking already created in Scheduler.
    }
    toast('ok', `Scheduled interview (${formatSlot(selectedSlotStart.value)})`)
    scheduleModalOpen.value = false
    await load()
  } catch (e) {
    scheduleErr.value = errorMessage(e)
  } finally {
    scheduleBusy.value = false
  }
}

// ===== Employee Onboarding Handoff =====
function openOnboardingModal() {
  if (!candidate.value) return
  obDepartment.value = job.value?.department || ''
  obManagerEmail.value = job.value?.hiringManager?.includes('@') ? job.value.hiringManager : ''
  obNotes.value = `Hired for ${job.value?.title || candidate.value.jobRef} via addon-recruiting.`
  obErr.value = ''
  onboardingModalOpen.value = true
}

async function confirmOnboardingHandoff() {
  if (!candidate.value || !selectedPlan.value) {
    obErr.value = 'Select an employee onboarding plan.'
    return
  }
  if (!obStartDate.value) {
    obErr.value = 'Start date is required.'
    return
  }
  obBusy.value = true
  obErr.value = ''
  const journeySlug = slugify(`${candidate.value.name}-onboarding`).slice(0, 56)
  try {
    const res = await startOnboardingJourney(props.ctx, selectedPlan.value, {
      name: journeySlug,
      subjectName: candidate.value.fullName,
      subjectEmail: candidate.value.email,
      kind: 'employee',
      department: obDepartment.value.trim() || undefined,
      managerEmail: obManagerEmail.value.trim() || undefined,
      startDate: obStartDate.value,
      notes: obNotes.value.trim() || undefined,
      repositoryRef: candidate.value.repositoryRef || undefined,
    })
    const journeyRef = res.journey?.metadata?.name || res.name || journeySlug
    try {
      await props.api.patchCandidateSpec(props.name, { onboardingJourneyRef: journeyRef })
    } catch {
      // Non-fatal: journey already started in Onboarding.
    }
    toast('ok', `Started employee onboarding journey "${journeyRef}"`)
    onboardingModalOpen.value = false
    await load()
  } catch (e) {
    obErr.value = errorMessage(e)
  } finally {
    obBusy.value = false
  }
}

async function removeCandidate() {
  if (!candidate.value) return
  const ok = await confirmDialog({
    title: `Delete ${candidate.value.fullName}?`,
    message: 'This deletes the candidate record and permanently removes all associated interview scorecards from Postgres.',
    confirmLabel: 'Delete candidate',
    danger: true,
  })
  if (!ok) return
  busyAction.value = true
  try {
    await props.api.deleteCandidate(candidate.value.name, candidate.value.uid)
    toast('ok', `Deleted ${candidate.value.fullName}`)
    props.go('pipeline', undefined, { replace: true })
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busyAction.value = false
  }
}
</script>

<template>
  <div class="rc-detail-wrap">
    <ResourceBackLink class="rc-back-link" :href="href('pipeline') || '#'" @back="go('pipeline', $event)">Back to pipeline</ResourceBackLink>
    <ResourcePage
      variant="default"
      :title="candidate?.fullName || name"
      :subtitle="candidate ? `${job?.title || candidate.jobRef}${candidate.currentCompany ? ` · ${candidate.currentCompany}` : ''}` : 'Loading candidate profile...'"
      :loaded="loaded"
      :loading="loading"
      :error="error"
      retryable
      @retry="load"
    >
      <template #actions>
        <div v-if="candidate" class="rc-action-group rc-action-group--compact">
          <button
            v-if="nextStage && !terminal"
            class="k-btn k-btn--ghost"
            type="button"
            :disabled="busyAction"
            @click="quickAdvance(nextStage)"
          >
            <ArrowRight :size="14" aria-hidden="true" /> Advance to {{ stageLabel(nextStage) }}
          </button>
          <button
            v-else-if="terminal"
            class="k-btn k-btn--ghost"
            type="button"
            :disabled="busyAction"
            @click="openStageModal('interview', true)"
          >
            <RotateCcw :size="14" aria-hidden="true" /> Reopen
          </button>
          <button class="k-btn k-btn--ghost" type="button" @click="copilotOpen = true">
            <Bot :size="14" aria-hidden="true" /> Copilot
          </button>
          <button class="k-btn k-btn--primary" type="button" @click="openScorecardModal">
            <ClipboardPlus :size="14" aria-hidden="true" /> Submit Scorecard
          </button>
        </div>
      </template>

    <div v-if="candidate" class="rc-stack">
      <InlineNotification
        v-if="cited && cited.type === 'resource' && cited.name === name"
        tone="info"
        message="Opened from assistant citation — data refreshed."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <ResourceSectionCard
        title="Pipeline Stage & Hiring Consensus"
        :description="terminal && candidate.rejectionReason ? `Reason: ${candidate.rejectionReason}` : `In ${stageLabel(candidate.stage)} for ${pluralize(candidate.daysInStage, 'day')} (${pluralize(candidate.daysInPipeline, 'day')} total).`"
      >
        <div class="rc-header-pill-row" style="margin-bottom: 12px;">
          <StatusBadge :tone="stageTone(candidate.stage)" :status="stageLabel(candidate.stage)" class="rc-badge-nowrap" />
          <StatusBadge :tone="consensusTone(consensus.verdict)" :status="`Consensus: ${consensus.label}`" class="rc-badge-nowrap" />
          <span class="rc-score-pill">
            <Star v-if="candidate.scorecardCount > 0" :size="13" class="rc-score-star" aria-hidden="true" />
            {{ candidate.scorecardCount > 0 ? `${formatScore(candidate.avgScoreHundredths)} / 4.00 avg (${pluralize(candidate.scorecardCount, 'scorecard')})` : 'No scorecards yet' }}
          </span>
          <span v-if="candidate.scheduledBookingRef" class="rc-chip" title="Latest Scheduler booking">
            Interview booked: {{ candidate.scheduledBookingRef }}
          </span>
          <span v-if="candidate.interviewPacketDocRef" class="rc-chip" title="Published Worksuite document">
            Packet: {{ candidate.interviewPacketDocRef }}
          </span>
          <span v-if="candidate.onboardingJourneyRef" class="rc-chip" title="Started employee onboarding journey">
            Onboarding: {{ candidate.onboardingJourneyRef }}
          </span>
        </div>

        <div class="rc-workflow-bar" role="toolbar" aria-label="Candidate workflow actions">
          <div class="rc-action-group">
            <button
              v-if="scheduler.available"
              class="k-btn k-btn--ghost"
              type="button"
              @click="openScheduleModal"
            >
              <CalendarPlus :size="14" aria-hidden="true" /> Schedule Interview
            </button>
            <button
              v-if="isOfferOrHired && onboarding.available"
              class="k-btn k-btn--ghost"
              type="button"
              @click="openOnboardingModal"
            >
              <UserCheck :size="14" aria-hidden="true" /> Hand Off to Onboarding
            </button>
            <button class="k-btn k-btn--ghost" type="button" @click="openPacketModal">
              <FileText :size="14" aria-hidden="true" /> Publish Packet
            </button>
          </div>
          <div class="rc-action-group">
            <button
              v-if="!terminal"
              class="k-btn k-btn--ghost"
              type="button"
              :disabled="busyAction"
              @click="openStageModal('rejected', false)"
            >
              <XCircle :size="14" aria-hidden="true" /> Reject
            </button>
            <button class="k-btn k-btn--danger" type="button" :disabled="busyAction" @click="removeCandidate">
              <Trash2 :size="14" aria-hidden="true" /> Delete
            </button>
          </div>
        </div>

        <div class="rc-stepper" role="list" aria-label="Hiring stages">
          <button
            v-for="(stage, idx) in ACTIVE_STAGES"
            :key="stage"
            class="rc-step"
            :class="{
              'is-hired': candidate.stage === 'hired' && stage === 'hired',
              'is-current': candidate.stage === stage && stage !== 'hired',
              'is-done': currentRank > idx,
            }"
            type="button"
            :disabled="busyAction || candidate.stage === stage"
            @click="quickAdvance(stage)"
          >
            <Check v-if="currentRank > idx || (candidate.stage === 'hired' && stage === 'hired')" :size="13" aria-hidden="true" />
            <span>{{ stageLabel(stage) }}</span>
          </button>
        </div>
      </ResourceSectionCard>

      <div class="rc-detail-grid">
        <div class="rc-stack">
          <ResourceSectionCard title="Candidate Profile">
            <dl class="rc-facts">
              <dt>Email</dt>
              <dd>{{ candidate.email }}</dd>
              <dt>Opening</dt>
              <dd>
                <a
                  v-if="job"
                  class="rc-cell-link"
                  :href="href(routePath({ page: 'jobs', name: job.name }))"
                  @click="go(routePath({ page: 'jobs', name: job.name }), $event)"
                >
                  {{ job.title }} {{ job.code ? `(${job.code})` : '' }}
                </a>
                <span v-else>{{ candidate.jobRef }}</span>
              </dd>
              <dt>Source</dt>
              <dd>{{ sourceLabel(candidate.source) }}<span v-if="candidate.referrer"> (via {{ candidate.referrer }})</span></dd>
              <dt>Company</dt>
              <dd>{{ candidate.currentCompany || '—' }}</dd>
              <dt>Location</dt>
              <dd>{{ candidate.location || '—' }}</dd>
              <dt>Applied</dt>
              <dd>{{ formatShortDate(candidate.appliedAt) }}</dd>
              <dt>Stage entered</dt>
              <dd>{{ formatShortDate(candidate.stageEnteredAt) }}</dd>
              <dt v-if="candidate.portfolioUrl">Portfolio</dt>
              <dd v-if="candidate.portfolioUrl">
                <a :href="candidate.portfolioUrl" target="_blank" rel="noopener noreferrer" class="rc-cell-link" style="display: inline-flex; align-items: center; gap: 4px;">
                  Link <ExternalLink :size="12" aria-hidden="true" />
                </a>
              </dd>
              <dt v-if="candidate.notes">Notes</dt>
              <dd v-if="candidate.notes" style="white-space: pre-wrap;">{{ candidate.notes }}</dd>
            </dl>
          </ResourceSectionCard>

          <ResourceSectionCard title="Structured Scorecard Rating Breakdown" description="Visual rubric averages (1–4 scale) and committee consensus.">
            <div class="rc-rec-grid" style="margin-bottom: 14px;">
              <div class="rc-rec-box">
                <div class="rc-rec-num rc-rec-num--success">{{ recBreakdown.strongYes }}</div>
                <div class="rc-rec-label">Strong Hire</div>
              </div>
              <div class="rc-rec-box">
                <div class="rc-rec-num rc-rec-num--accent">{{ recBreakdown.yes }}</div>
                <div class="rc-rec-label">Hire</div>
              </div>
              <div class="rc-rec-box">
                <div class="rc-rec-num rc-rec-num--warning">{{ recBreakdown.no }}</div>
                <div class="rc-rec-label">No</div>
              </div>
              <div class="rc-rec-box">
                <div class="rc-rec-num rc-rec-num--danger">{{ recBreakdown.strongNo }}</div>
                <div class="rc-rec-label">Strong No</div>
              </div>
            </div>

            <div class="rc-bar-list">
              <div v-for="avg in criteriaAverages" :key="avg.criterion" class="rc-bar-row">
                <span class="rc-bar-label" :title="avg.criterion">{{ avg.criterion }}</span>
                <div class="rc-bar-track">
                  <div
                    class="rc-bar-fill"
                    :class="{
                      'rc-bar-fill--success': avg.avgScoreHundredths >= 350,
                      'rc-bar-fill--warning': avg.avgScoreHundredths >= 250 && avg.avgScoreHundredths < 300,
                      'rc-bar-fill--danger': avg.avgScoreHundredths > 0 && avg.avgScoreHundredths < 250,
                    }"
                    :style="{ width: `${avg.count > 0 ? Math.min(100, (avg.avgScoreHundredths / 400) * 100) : 0}%` }"
                  />
                </div>
                <span class="rc-bar-metric">{{ avg.count > 0 ? `${formatScore(avg.avgScoreHundredths)} / 4` : 'No scores' }}</span>
              </div>
            </div>
          </ResourceSectionCard>

          <ResourceSectionCard
            title="Linked Engineering & Take-Home Work"
            :description="integrations?.code.available ? 'Repositories and pull requests from Railgrid Code.' : 'Connect the optional Code add-on to review take-home repos & PRs inline.'"
          >
            <div v-if="integrations?.code.available && (linkedRepos.length || linkedPullRequests.length)" class="rc-link-list">
              <div v-for="pr in linkedPullRequests" :key="pr.name" class="rc-link-row">
                <GitPullRequest :size="14" class="rc-link-icon" aria-hidden="true" />
                <div class="rc-cell-primary">
                  <span class="rc-cell-link">{{ pr.title }}</span>
                  <span class="rc-cell-sub">{{ [pr.repository, pr.state, pr.author].filter(Boolean).join(' · ') }}</span>
                </div>
                <a v-if="pr.url" :href="pr.url" target="_blank" rel="noopener noreferrer" class="k-btn k-btn--text">
                  Open <ExternalLink :size="12" aria-hidden="true" />
                </a>
              </div>
              <div v-for="repo in linkedRepos" :key="repo.name" class="rc-link-row">
                <Code2 :size="14" class="rc-link-icon" aria-hidden="true" />
                <div class="rc-cell-primary">
                  <span class="rc-cell-link">{{ repo.displayName }}</span>
                  <span class="rc-cell-sub">{{ [repo.defaultBranch, repo.status].filter(Boolean).join(' · ') }}</span>
                </div>
                <a v-if="repo.url" :href="repo.url" target="_blank" rel="noopener noreferrer" class="k-btn k-btn--text">
                  Repo <ExternalLink :size="12" aria-hidden="true" />
                </a>
              </div>
            </div>
            <p v-else class="rc-cell-sub">
              {{ integrations?.code.available ? 'No linked repositories or pull requests found in this workspace.' : 'Code integration is not bound in this workspace.' }}
            </p>
          </ResourceSectionCard>
        </div>

        <ResourceSectionCard
          :title="`Interview Scorecards (${scorecards.length})`"
          description="Duplicate submissions from the same reviewer at the same stage are rejected under advisory lock."
        >
          <div v-if="scorecards.length" class="rc-scorecard-list">
            <article v-for="sc in scorecards" :key="sc.id" class="rc-scorecard">
              <div class="rc-scorecard-head">
                <div class="rc-scorecard-author">
                  <span class="rc-scorecard-name">{{ sc.interviewerName }}</span>
                  <span class="rc-scorecard-meta">{{ sc.interviewerEmail }} · {{ stageLabel(sc.stage) }} · {{ formatShortDate(sc.submittedAt) }}</span>
                </div>
                <div class="rc-scorecard-badges">
                  <StatusBadge :tone="recommendationTone(sc.recommendation)" :status="recommendationLabel(sc.recommendation)" class="rc-badge-nowrap" />
                  <span class="rc-score-pill">
                    <Star :size="12" class="rc-score-star" aria-hidden="true" /> {{ sc.overallScore }} / 4
                  </span>
                </div>
              </div>

              <div v-if="Object.keys(sc.criteriaScores).length" class="rc-chips">
                <span v-for="(val, key) in sc.criteriaScores" :key="key" class="rc-chip">
                  {{ key }}: {{ val }}/4
                </span>
              </div>

              <p v-if="sc.summary" class="rc-scorecard-section"><strong>Summary:</strong> {{ sc.summary }}</p>
              <p v-if="sc.strengths" class="rc-scorecard-section"><strong>Strengths:</strong> {{ sc.strengths }}</p>
              <p v-if="sc.concerns" class="rc-scorecard-section"><strong>Concerns:</strong> {{ sc.concerns }}</p>
            </article>
          </div>
          <InlineNotification
            v-else
            tone="info"
            message="No interview scorecards submitted yet. Use Submit Scorecard to capture structured 1–4 rubric feedback."
          />
        </ResourceSectionCard>
      </div>
    </div>

    <!-- Submit Scorecard Modal -->
    <ModalDialog
      :open="showScorecardModal"
      panel-class="rc-modal-scope"
      title="Submit interview scorecard"
      description="Each reviewer may submit one scorecard per candidate per stage."
      size="lg"
      :busy="scBusy"
      @close="showScorecardModal = false"
    >
      <form id="rc-scorecard-form" class="rc-form-grid" @submit.prevent="submitScorecard">
        <div class="rc-field">
          <label class="rc-field-label" for="rc-sc-name">Reviewer name *</label>
          <input id="rc-sc-name" v-model="scInterviewerName" class="k-input" placeholder="Alex Kim" required />
        </div>
        <div class="rc-field">
          <label class="rc-field-label" for="rc-sc-email">Reviewer email *</label>
          <input id="rc-sc-email" v-model="scInterviewerEmail" class="k-input" type="email" placeholder="alex.kim@company.io" required />
        </div>
        <div class="rc-field">
          <label class="rc-field-label" for="rc-sc-stage">Interview stage</label>
          <FormSelect id="rc-sc-stage" v-model="scStage" :options="stageOptions" />
        </div>
        <div class="rc-field">
          <label class="rc-field-label" for="rc-sc-rec">Recommendation</label>
          <FormSelect id="rc-sc-rec" v-model="scRecommendation" :options="recOptions" />
        </div>

        <div class="rc-field rc-form-full">
          <span class="rc-field-label">Overall score (1–4)</span>
          <div class="rc-score-buttons" role="group" aria-label="Overall score">
            <button
              v-for="n in [1, 2, 3, 4]"
              :key="n"
              class="rc-score-btn"
              :class="{ 'is-selected': scOverallScore === n }"
              type="button"
              @click="scOverallScore = n"
            >{{ n }}</button>
          </div>
        </div>

        <div class="rc-field rc-form-full">
          <span class="rc-field-label">Rubric criteria (1–4)</span>
          <div class="rc-rubric-picker">
            <div v-for="crit in rubricCriteria" :key="crit" class="rc-rubric-row">
              <span class="rc-rubric-label">{{ crit }}</span>
              <div class="rc-score-buttons" role="group" :aria-label="crit">
                <button
                  v-for="n in [1, 2, 3, 4]"
                  :key="n"
                  class="rc-score-btn"
                  :class="{ 'is-selected': (scCriteriaScores[crit] ?? 3) === n }"
                  type="button"
                  @click="scCriteriaScores[crit] = n"
                >{{ n }}</button>
              </div>
            </div>
          </div>
        </div>

        <div class="rc-field rc-form-full">
          <label class="rc-field-label" for="rc-sc-summary">Executive summary</label>
          <textarea id="rc-sc-summary" v-model="scSummary" class="k-input" rows="2" placeholder="Concise hire / no-hire rationale." />
        </div>
        <div class="rc-field">
          <label class="rc-field-label" for="rc-sc-strengths">Strengths</label>
          <textarea id="rc-sc-strengths" v-model="scStrengths" class="k-input" rows="2" placeholder="Key positive signals observed." />
        </div>
        <div class="rc-field">
          <label class="rc-field-label" for="rc-sc-concerns">Concerns</label>
          <textarea id="rc-sc-concerns" v-model="scConcerns" class="k-input" rows="2" placeholder="Risks or follow-up areas." />
        </div>

        <p v-if="scError" class="rc-field-error rc-form-full">{{ scError }}</p>
      </form>

      <template #footer>
        <button class="k-btn k-btn--ghost" type="button" :disabled="scBusy" @click="showScorecardModal = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" form="rc-scorecard-form" :disabled="scBusy">
          {{ scBusy ? 'Submitting...' : 'Submit scorecard' }}
        </button>
      </template>
    </ModalDialog>

    <!-- Stage Transition Modal -->
    <ModalDialog
      :open="showStageModal"
      panel-class="rc-modal-scope"
      :title="stageReopen ? 'Reopen candidate' : `Move to ${stageLabel(targetStage)}`"
      size="sm"
      :busy="busyAction"
      @close="showStageModal = false"
    >
      <form id="rc-stage-form" class="rc-form-grid" @submit.prevent="submitStageChange">
        <div class="rc-field rc-form-full">
          <label class="rc-field-label" for="rc-st-target">Target stage</label>
          <FormSelect id="rc-st-target" v-model="targetStage" :options="stageOptions" />
        </div>
        <div v-if="targetStage === 'rejected' || targetStage === 'withdrawn'" class="rc-field rc-form-full">
          <label class="rc-field-label" for="rc-st-reason">Reason</label>
          <textarea id="rc-st-reason" v-model="stageReason" class="k-input" rows="2" placeholder="Optional context for analytics and audit trail." />
        </div>
        <div v-if="targetStage === 'hired'" class="rc-field rc-form-full">
          <label class="rc-field-label" for="rc-st-override">Headcount override reason (if req full)</label>
          <input id="rc-st-override" v-model="stageOverride" class="k-input" placeholder="e.g. VP approved backfill" />
        </div>
        <p v-if="stageError" class="rc-field-error rc-form-full">{{ stageError }}</p>
      </form>

      <template #footer>
        <button class="k-btn k-btn--ghost" type="button" :disabled="busyAction" @click="showStageModal = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" form="rc-stage-form" :disabled="busyAction">
          {{ busyAction ? 'Updating...' : 'Confirm transition' }}
        </button>
      </template>
    </ModalDialog>

    <!-- Worksuite Interview Packet Modal (with user session fallback + copy/download) -->
    <ModalDialog
      :open="packetModalOpen"
      panel-class="rc-modal-scope"
      title="Publish Interview Packet & Offer Brief"
      description="Create a structured Worksuite Document with stage history, rubric averages, consensus verdict, and all scorecards."
      size="lg"
      :busy="packetBusy || packetSessionBusy"
      @close="packetModalOpen = false"
    >
      <div class="rc-stack">
        <div class="rc-form-grid">
          <div class="rc-field rc-form-full">
            <label class="rc-field-label" for="rc-pk-title">Document title</label>
            <input id="rc-pk-title" v-model="packetTitle" class="k-input" />
          </div>
          <div class="rc-field">
            <label class="rc-field-label" for="rc-pk-lib">Worksuite library</label>
            <FormSelect id="rc-pk-lib" v-model="packetLibrary" :options="libraryOptions" />
          </div>
          <div class="rc-field rc-form-full">
            <label class="rc-field-label" for="rc-pk-notes">Committee / offer notes (optional)</label>
            <textarea id="rc-pk-notes" v-model="packetNotes" class="k-input" rows="2" placeholder="Comp alignment, target start date, or debrief notes." />
          </div>
        </div>

        <InlineNotification
          v-if="packetPublishedRef"
          tone="success"
          :message="`Published to Worksuite as document '${packetPublishedRef}'.`"
        />
        <InlineNotification
          v-else-if="packetUnavailableReason"
          tone="warning"
          :message="`${packetUnavailableReason} You can publish directly with your signed-in session, or copy/download the Markdown preview below.`"
        />
        <p v-if="packetSessionError" class="rc-field-error">{{ packetSessionError }}</p>

        <div v-if="packetPreviewMarkdown" class="rc-field">
          <span class="rc-field-label">Markdown preview</span>
          <pre class="rc-md-preview">{{ packetPreviewMarkdown }}</pre>
        </div>
      </div>

      <template #footer>
        <button class="k-btn k-btn--ghost" type="button" @click="packetModalOpen = false">Close</button>
        <template v-if="packetPreviewMarkdown">
          <button class="k-btn k-btn--ghost" type="button" @click="copyMarkdown">
            <Copy :size="13" aria-hidden="true" /> Copy Markdown
          </button>
          <button class="k-btn k-btn--ghost" type="button" @click="downloadMarkdown">
            <Download :size="13" aria-hidden="true" /> Download .md
          </button>
        </template>
        <button
          v-if="packetUnavailableReason && packetPreviewMarkdown && !packetPublishedRef"
          class="k-btn k-btn--primary"
          type="button"
          :disabled="packetSessionBusy"
          @click="publishPacketWithSession"
        >
          {{ packetSessionBusy ? 'Publishing...' : 'Publish with your session' }}
        </button>
        <button
          v-else-if="!packetPublishedRef"
          class="k-btn k-btn--primary"
          type="button"
          :disabled="packetBusy"
          @click="publishPacket"
        >
          {{ packetBusy ? 'Generating...' : 'Publish to Worksuite' }}
        </button>
      </template>
    </ModalDialog>

    <!-- Scheduler Interview Booking Modal -->
    <ModalDialog
      :open="scheduleModalOpen"
      panel-class="rc-modal-scope"
      title="Schedule Interview"
      description="Pick a live Scheduler event type and open time slot to book with this candidate."
      size="md"
      :busy="scheduleBusy"
      @close="scheduleModalOpen = false"
    >
      <div class="rc-form-grid">
        <div class="rc-field rc-form-full">
          <label class="rc-field-label" for="rc-sch-type">Event type</label>
          <FormSelect id="rc-sch-type" v-model="selectedEventType" :options="eventTypeOptions" @update:model-value="loadSlots" />
        </div>
        <div class="rc-field rc-form-full">
          <label class="rc-field-label" for="rc-sch-date">Search from date (UTC)</label>
          <input id="rc-sch-date" v-model="scheduleDate" class="k-input" type="date" @change="loadSlots" />
        </div>
        <div class="rc-field rc-form-full">
          <span class="rc-field-label">Available slots</span>
          <p v-if="scheduleSlotsLoading" class="rc-cell-sub">Loading available slots…</p>
          <div v-else-if="scheduleSlots.length" class="rc-slot-grid">
            <button
              v-for="slot in scheduleSlots"
              :key="slot.startsAt"
              type="button"
              class="rc-slot-btn"
              :class="{ 'is-selected': selectedSlotStart === slot.startsAt }"
              @click="selectedSlotStart = slot.startsAt"
            >{{ formatSlot(slot.startsAt) }}</button>
          </div>
          <p v-else class="rc-cell-sub">No open slots in the next 5 days. Pick another date or event type.</p>
        </div>
        <div class="rc-field rc-form-full">
          <label class="rc-field-label" for="rc-sch-notes">Invite notes</label>
          <textarea id="rc-sch-notes" v-model="scheduleNotes" class="k-input" rows="2" />
        </div>
        <p v-if="scheduleErr" class="rc-field-error rc-form-full">{{ scheduleErr }}</p>
      </div>

      <template #footer>
        <button class="k-btn k-btn--ghost" type="button" :disabled="scheduleBusy" @click="scheduleModalOpen = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="button" :disabled="scheduleBusy || !selectedSlotStart" @click="confirmSchedule">
          {{ scheduleBusy ? 'Booking...' : 'Confirm Interview' }}
        </button>
      </template>
    </ModalDialog>

    <!-- Onboarding Handoff Modal -->
    <ModalDialog
      :open="onboardingModalOpen"
      panel-class="rc-modal-scope"
      title="Hand Off to Employee Onboarding"
      description="Start a live addon-onboarding journey using this candidate's profile and role metadata."
      size="md"
      :busy="obBusy"
      @close="onboardingModalOpen = false"
    >
      <div class="rc-form-grid">
        <div class="rc-field rc-form-full">
          <label class="rc-field-label" for="rc-ob-plan">Employee onboarding plan</label>
          <FormSelect id="rc-ob-plan" v-model="selectedPlan" :options="onboardingPlanOptions" />
        </div>
        <div class="rc-field">
          <label class="rc-field-label" for="rc-ob-start">Start date</label>
          <input id="rc-ob-start" v-model="obStartDate" class="k-input" type="date" />
        </div>
        <div class="rc-field">
          <label class="rc-field-label" for="rc-ob-dept">Department</label>
          <input id="rc-ob-dept" v-model="obDepartment" class="k-input" />
        </div>
        <div class="rc-field rc-form-full">
          <label class="rc-field-label" for="rc-ob-mgr">Manager email (optional)</label>
          <input id="rc-ob-mgr" v-model="obManagerEmail" class="k-input" type="email" placeholder="maya.lin@company.io" />
        </div>
        <div class="rc-field rc-form-full">
          <label class="rc-field-label" for="rc-ob-notes">Handoff notes</label>
          <textarea id="rc-ob-notes" v-model="obNotes" class="k-input" rows="2" />
        </div>
        <p v-if="obErr" class="rc-field-error rc-form-full">{{ obErr }}</p>
      </div>

      <template #footer>
        <button class="k-btn k-btn--ghost" type="button" :disabled="obBusy" @click="onboardingModalOpen = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="button" :disabled="obBusy || !selectedPlan" @click="confirmOnboardingHandoff">
          {{ obBusy ? 'Starting...' : 'Start Onboarding Journey' }}
        </button>
      </template>
    </ModalDialog>

    <RecruitingCopilotDrawer
      :ctx="ctx"
      :open="copilotOpen"
      :candidate-name="candidate?.name"
      :candidate-full-name="candidate?.fullName"
      :job-title="job?.title || candidate?.jobRef"
      :stage="candidate ? stageLabel(candidate.stage) : undefined"
      :consensus-label="consensus.label"
      @close="copilotOpen = false"
    />
  </ResourcePage>
  </div>
</template>
