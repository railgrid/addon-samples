<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection, useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  Calendar,
  Check,
  Edit3,
  FileText,
  Headphones,
  MessageSquare,
  Rocket,
  Save,
  Trash2,
  X,
  XCircle,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  formatMoney,
  isRottenDeal,
  OPEN_PROGRESSION_STAGES,
  readyStatus,
  STAGE_LABELS,
  stageTone,
  type Account,
  type Activity,
  type Contact,
  type CreatedDocRef,
  type Deal,
  type DealStage,
  type WorksuiteDocResult,
} from '../addon'
import { errorMessage, type AdvanceStageInput, type CrmAPI, type LogActivityInput } from '../api'
import { type AssistantEvent, type CrmContext } from '../context'
import {
  companionClient,
  matchBookingsForEmails,
  matchJourneysForRecord,
  matchTicketsForAccount,
  type HelpdeskTicket,
  type OnboardingJourney,
  type OnboardingPlan,
  type SchedulerBooking,
  type SchedulerEventType,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'
import ActivityTimeline from './ActivityTimeline.vue'
import BookCallModal from './BookCallModal.vue'
import DealStrategistDrawer from './DealStrategistDrawer.vue'
import HandoffOnboardingModal from './HandoffOnboardingModal.vue'
import StageTransitionModal from './StageTransitionModal.vue'
import WorksuiteDocModal from './WorksuiteDocModal.vue'

const props = defineProps<{
  api: CrmAPI
  ctx: CrmContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': []; 'open-quick-jump': [] }>()

const deal = ref<Deal | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleting = ref(false)

const activities = ref<Activity[]>([])
const actLoading = ref(false)
const actError = ref<string | null>(null)

const modalOpen = ref(false)
const modalStage = ref<DealStage>('qualified')
const drawerOpen = ref(false)
const docResult = ref<WorksuiteDocResult | null>(null)
const generatingBrief = ref(false)
const bookModalOpen = ref(false)
const handoffModalOpen = ref(false)

// Inline Inspector Editing
const editing = ref(false)
const savingEdit = ref(false)
const editAmountDollars = ref(0)
const editProbability = ref(0)
const editCloseDate = ref('')
const editOwner = ref('')
const editNextStep = ref('')

// Connected Railgrid Apps state
const schedulerAvailable = ref(false)
const eventTypes = ref<SchedulerEventType[]>([])
const bookings = ref<SchedulerBooking[]>([])
const onboardingAvailable = ref(false)
const onboardingPlans = ref<OnboardingPlan[]>([])
const onboardingJourneys = ref<OnboardingJourney[]>([])
const helpdeskAvailable = ref(false)
const helpdeskTickets = ref<HelpdeskTicket[]>([])

const { items: accounts } = useWatchedCollection<Account>(() => ({ fetch: props.ctx.fetch, target: props.api.watchAccounts() }))
const { items: contacts } = useWatchedCollection<Contact>(() => ({ fetch: props.ctx.fetch, target: props.api.watchContacts() }))

const linkedAccount = computed(() => accounts.value.find(a => a.metadata.name === deal.value?.spec?.accountRef))
const accountContacts = computed(() => contacts.value.filter(c => c.spec?.accountRef === deal.value?.spec?.accountRef))
const primaryContact = computed(() => contacts.value.find(c => c.metadata.name === deal.value?.spec?.primaryContactRef) || accountContacts.value[0])
const contactEmails = computed(() => accountContacts.value.map(c => c.spec?.email || '').filter(Boolean))

const matchedBookings = computed(() => matchBookingsForEmails(bookings.value, contactEmails.value))
const matchedTickets = computed(() => matchTicketsForAccount(helpdeskTickets.value, linkedAccount.value?.spec?.domain, contactEmails.value))
const matchedJourneys = computed(() =>
  matchJourneysForRecord(
    onboardingJourneys.value,
    [deal.value?.spec?.displayName || '', linkedAccount.value?.spec?.displayName || '', props.name],
    contactEmails.value,
  ),
)

async function load() {
  loading.value = true
  try {
    deal.value = await props.api.getDeal(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `Deal "${props.name}" was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadActivities() {
  const uid = deal.value?.metadata.uid
  if (!uid) return
  actLoading.value = true
  try {
    const res = await props.api.activities({ entityKind: 'Deal', entityUID: uid, limit: 50 })
    activities.value = res.activities
    actError.value = null
  } catch (e) {
    actError.value = errorMessage(e)
  } finally {
    actLoading.value = false
  }
}

async function loadCompanions() {
  const client = companionClient(props.ctx)
  const [etRes, bkRes, planRes, jrRes, hdRes] = await Promise.all([
    client.listEventTypes(),
    client.listBookings(100),
    client.listOnboardingPlans(),
    client.listOnboardingJourneys(),
    client.listHelpdeskTickets(),
  ])
  schedulerAvailable.value = etRes.available || bkRes.available
  eventTypes.value = etRes.items
  bookings.value = bkRes.bookings
  onboardingAvailable.value = planRes.available || jrRes.available
  onboardingPlans.value = planRes.items
  onboardingJourneys.value = jrRes.items
  helpdeskAvailable.value = hdRes.available
  helpdeskTickets.value = hdRes.items
}

void load()
void loadCompanions()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchDeals(props.name)] }), load)
watch(() => [deal.value?.metadata.uid, deal.value?.status?.activityCount], () => void loadActivities(), { immediate: true })

const currentStage = computed<DealStage>(() => deal.value?.spec?.stage ?? 'lead')
const currentStepIdx = computed(() => OPEN_PROGRESSION_STAGES.indexOf(currentStage.value))
const canHandoffOnboarding = computed(() =>
  ['proposal', 'negotiation', 'closed-won'].includes(currentStage.value),
)
const isRotten = computed(() =>
  isRottenDeal({ stage: currentStage.value, daysInStage: deal.value?.status?.daysInStage ?? 0 }),
)

const amountCents = computed(() => deal.value?.spec?.amountCents ?? 0)
const probPct = computed(() => deal.value?.spec?.probability ?? 0)
const weightedCents = computed(() => Math.round((amountCents.value * probPct.value) / 100))

const citedHere = computed(() => props.cited?.resource === 'deals' && props.cited?.name === props.name)
watch(() => props.cited, ev => {
  if (ev?.resource === 'deals' && ev.name === props.name) void load()
})

const status = computed(() => (deal.value ? readyStatus(deal.value) : ''))

const strategistPrompts = computed(() => {
  const title = deal.value?.spec?.displayName || props.name
  return [
    `Assess risks and blockers for "${title}" in stage ${STAGE_LABELS[currentStage.value]}.`,
    `Draft a concise executive follow-up email proposing next steps for "${title}".`,
    `Build a closing plan checklist with timeline milestones for "${title}".`,
  ]
})

function startEdit() {
  if (!deal.value?.spec) return
  editAmountDollars.value = (deal.value.spec.amountCents ?? 0) / 100
  editProbability.value = deal.value.spec.probability ?? 0
  editCloseDate.value = deal.value.spec.expectedCloseDate || ''
  editOwner.value = deal.value.spec.owner || ''
  editNextStep.value = deal.value.spec.nextStep || ''
  editing.value = true
}

async function saveEdit() {
  if (!deal.value) return
  savingEdit.value = true
  try {
    const next: Deal = {
      ...deal.value,
      spec: {
        ...deal.value.spec,
        amountCents: Math.max(0, Math.round(editAmountDollars.value * 100)),
        probability: Math.min(100, Math.max(0, Math.round(editProbability.value))),
        expectedCloseDate: editCloseDate.value || undefined,
        owner: editOwner.value.trim() || undefined,
        nextStep: editNextStep.value.trim() || undefined,
      },
    }
    deal.value = await props.api.updateDeal(next)
    editing.value = false
    toast('ok', 'Deal attributes updated.')
  } catch (e) {
    toast('error', `Update failed: ${errorMessage(e)}`)
  } finally {
    savingEdit.value = false
  }
}

async function generateBrief() {
  generatingBrief.value = true
  try {
    const res = await props.api.createDealBrief(props.name)
    docResult.value = res
    if (res.available) {
      toast('ok', 'Deal Brief published to Worksuite.')
      await Promise.all([load(), loadActivities()])
    }
  } catch (e) {
    toast('error', `Brief generation failed: ${errorMessage(e)}`)
  } finally {
    generatingBrief.value = false
  }
}

async function onSessionDocPublished(doc: CreatedDocRef, library: string) {
  try {
    await props.api.logDealActivity(props.name, {
      activityType: 'note',
      subject: `Published Worksuite Deal Brief: ${doc.title}`,
      body: `Document \`${doc.name}\` published via user session in library \`${library}\`.`,
    })
    await Promise.all([load(), loadActivities()])
  } catch {
    // Non-fatal if activity log fails after Worksuite write succeeded.
  }
}

async function onCallBooked(booking: SchedulerBooking, eventTypeTitle: string) {
  toast('ok', `Booked "${eventTypeTitle}" for ${booking.guestName}.`)
  try {
    await props.api.logDealActivity(props.name, {
      activityType: 'meeting',
      subject: `Discovery call scheduled: ${eventTypeTitle}`,
      body: `Guest: ${booking.guestName} (${booking.guestEmail})\nStarts: ${booking.startsAt}\nScheduler ID: ${booking.id}`,
    })
    await Promise.all([load(), loadActivities(), loadCompanions()])
  } catch {
    await loadCompanions()
  }
}

async function onOnboardingStarted(journey: OnboardingJourney, planName: string) {
  toast('ok', `Started onboarding journey "${journey.metadata.name}".`)
  try {
    await props.api.logDealActivity(props.name, {
      activityType: 'note',
      subject: `Handed off to Customer Onboarding (${planName})`,
      body: `Journey: ${journey.metadata.name}\nCustomer: ${journey.spec?.subjectName || ''}`,
    })
    await Promise.all([load(), loadActivities(), loadCompanions()])
  } catch {
    await loadCompanions()
  }
}

function openStageModal(target: DealStage) {
  if (target === currentStage.value) return
  modalStage.value = target
  modalOpen.value = true
}

async function submitTransition(input: AdvanceStageInput) {
  await props.api.advanceDealStage(props.name, input)
  toast('ok', `Moved deal to ${STAGE_LABELS[input.stage]}.`)
  await Promise.all([load(), loadActivities()])
}

async function logActivity(input: LogActivityInput) {
  await props.api.logDealActivity(props.name, input)
  toast('ok', 'Activity logged.')
  await Promise.all([load(), loadActivities()])
}

function stepClass(stage: DealStage, idx: number): string {
  if (stage === currentStage.value) {
    return stage === 'closed-won' ? 'crm-step crm-step--won' : 'crm-step crm-step--current'
  }
  if (currentStepIdx.value > idx && currentStage.value !== 'closed-lost') {
    return 'crm-step crm-step--done'
  }
  return 'crm-step'
}

async function destroy() {
  const label = deal.value?.spec?.displayName || props.name
  const ok = await confirmDialog({
    title: `Delete deal "${label}"?`,
    message: 'The deal and its activity timeline will be removed from this workspace.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  deleting.value = true
  try {
    await props.api.deleteDeal(props.name, deal.value?.metadata.uid)
    toast('info', `Deleted deal ${label}.`)
    props.go('pipeline', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('pipeline') ?? ''" @back="go('pipeline', $event)">Pipeline</ResourceBackLink>
  <ResourcePage
    :title="deal?.spec?.displayName || name"
    kind="Deal"
    :loaded="loaded && !!deal"
    :loading="loading"
    :error="error"
    :stale="!!deal && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status>
      <StatusBadge :status="status" />
      <span class="k-badge" :class="stageTone(currentStage)">{{ STAGE_LABELS[currentStage] }}</span>
      <span v-if="isRotten" class="k-badge k-badge--warning">
        <AlertTriangle :size="11" aria-hidden="true" /> {{ deal?.status?.daysInStage ?? 0 }}d · Stale
      </span>
    </template>
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="generatingBrief || !deal" @click="generateBrief">
        <FileText :size="14" aria-hidden="true" /> {{ generatingBrief ? 'Generating…' : 'Deal Brief → Worksuite' }}
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!deal" @click="drawerOpen = !drawerOpen">
        <MessageSquare :size="14" aria-hidden="true" /> Deal Strategist
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !deal" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div v-if="deal" class="crm-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <ResourceSectionCard title="Stage progression" description="Click any stage to transition this opportunity and record an audit event.">
        <div class="crm-stepper-wrap">
          <div class="crm-stepper" role="group" aria-label="Pipeline stages">
            <button
              v-for="(stage, idx) in OPEN_PROGRESSION_STAGES"
              :key="stage"
              type="button"
              :class="stepClass(stage, idx)"
              :disabled="stage === currentStage"
              @click="openStageModal(stage)"
            >
              <Check v-if="currentStepIdx > idx && currentStage !== 'closed-lost'" :size="13" aria-hidden="true" />
              {{ STAGE_LABELS[stage] }}
            </button>
          </div>
          <button
            v-if="currentStage !== 'closed-lost'"
            type="button"
            class="k-btn k-btn--danger"
            @click="openStageModal('closed-lost')"
          >
            <XCircle :size="14" aria-hidden="true" /> Mark lost
          </button>
        </div>
      </ResourceSectionCard>

      <!-- Attio-inspired Split-Pane Record Layout: Main Timeline | Right Inspector Sidebar -->
      <div class="crm-record-layout">
        <main class="crm-stack">
          <ResourceSectionCard title="Activity timeline" :description="`${activities.length} logged events.`">
            <ActivityTimeline
              :activities="activities"
              :loading="actLoading"
              :error="actError"
              placeholder="Log a call, email, meeting, or note on this deal…"
              :submit-activity="logActivity"
            />
          </ResourceSectionCard>

          <ConditionsPanel
            :conditions="deal.status?.conditions ?? []"
            :generation="deal.metadata.generation"
            :observed-generation="deal.status?.observedGeneration"
            empty-text="Waiting for initial reconcile."
          />
        </main>

        <aside class="crm-inspector">
          <!-- Value Summary Strip -->
          <section class="k-card crm-inspector-card">
            <div class="crm-inspector-kpis">
              <div>
                <div class="crm-mini-label">Amount</div>
                <div class="crm-mini-value">{{ formatMoney(amountCents, deal.spec?.currency) }}</div>
              </div>
              <div>
                <div class="crm-mini-label">Weighted</div>
                <div class="crm-mini-value">{{ formatMoney(weightedCents, deal.spec?.currency) }}</div>
              </div>
              <div>
                <div class="crm-mini-label">Prob.</div>
                <div class="crm-mini-value">{{ probPct }}%</div>
              </div>
              <div>
                <div class="crm-mini-label">In Stage</div>
                <div class="crm-mini-value">{{ deal.status?.daysInStage ?? 0 }}d</div>
              </div>
            </div>
          </section>

          <!-- Inline-Editable Attributes -->
          <section class="k-card crm-inspector-card">
            <header class="crm-inspector-card__head">
              <h3 class="crm-inspector-card__title">Record attributes</h3>
              <button v-if="!editing" class="k-btn k-btn--text" type="button" @click="startEdit">
                <Edit3 :size="13" aria-hidden="true" /> Edit
              </button>
              <div v-else class="crm-inline-btns">
                <button class="k-btn k-btn--text" type="button" @click="editing = false">
                  <X :size="13" aria-hidden="true" />
                </button>
                <button class="k-btn k-btn--primary" type="button" :disabled="savingEdit" @click="saveEdit">
                  <Save :size="13" aria-hidden="true" /> {{ savingEdit ? 'Saving…' : 'Save' }}
                </button>
              </div>
            </header>

            <form v-if="editing" class="crm-stack" style="gap: 10px" @submit.prevent="saveEdit">
              <div class="crm-field-grid">
                <label class="crm-field">
                  <span class="crm-field-label">Amount (USD)</span>
                  <input v-model.number="editAmountDollars" class="k-input" type="number" min="0" step="100" />
                </label>
                <label class="crm-field">
                  <span class="crm-field-label">Probability (%)</span>
                  <input v-model.number="editProbability" class="k-input" type="number" min="0" max="100" />
                </label>
              </div>
              <div class="crm-field-grid">
                <label class="crm-field">
                  <span class="crm-field-label">Expected close</span>
                  <input v-model="editCloseDate" class="k-input" type="date" />
                </label>
                <label class="crm-field">
                  <span class="crm-field-label">Owner</span>
                  <input v-model="editOwner" class="k-input" type="text" />
                </label>
              </div>
              <label class="crm-field">
                <span class="crm-field-label">Next step</span>
                <textarea v-model="editNextStep" class="k-input" rows="2" />
              </label>
            </form>

            <dl v-else class="crm-facts crm-facts--compact">
              <dt>Account</dt>
              <dd>
                <a
                  v-if="deal.spec?.accountRef"
                  class="crm-inline-link"
                  :href="href(routePath({ page: 'account-detail', name: deal.spec.accountRef }))"
                  @click="go(routePath({ page: 'account-detail', name: deal.spec.accountRef }), $event)"
                >
                  {{ linkedAccount?.spec?.displayName || deal.spec.accountRef }}
                </a>
                <span v-else>—</span>
              </dd>
              <dt>Primary contact</dt>
              <dd>
                <span v-if="primaryContact">
                  {{ primaryContact.spec?.fullName }}
                  <span v-if="primaryContact.spec?.email" class="crm-muted"> · {{ primaryContact.spec.email }}</span>
                </span>
                <span v-else>{{ deal.spec?.primaryContactRef || '—' }}</span>
              </dd>
              <dt>Owner</dt><dd>{{ deal.spec?.owner || '—' }}</dd>
              <dt>Expected close</dt><dd class="crm-num">{{ deal.spec?.expectedCloseDate || '—' }}</dd>
              <dt>Next step</dt><dd>{{ deal.spec?.nextStep || '—' }}</dd>
              <template v-if="deal.spec?.lossReason">
                <dt>Loss reason</dt><dd>{{ deal.spec.lossReason }}</dd>
              </template>
            </dl>
          </section>

          <!-- Connected Railgrid Actions -->
          <section class="k-card crm-inspector-card">
            <header class="crm-inspector-card__head">
              <h3 class="crm-inspector-card__title">Connected Railgrid Apps</h3>
            </header>

            <div class="crm-action-stack">
              <button class="k-btn k-btn--ghost crm-action-btn" type="button" :disabled="generatingBrief" @click="generateBrief">
                <FileText :size="14" aria-hidden="true" />
                <span>{{ generatingBrief ? 'Generating Deal Brief…' : 'Generate Deal Brief → Worksuite' }}</span>
              </button>

              <button
                class="k-btn k-btn--ghost crm-action-btn"
                type="button"
                :disabled="!schedulerAvailable || !eventTypes.length"
                @click="bookModalOpen = true"
              >
                <Calendar :size="14" aria-hidden="true" />
                <span>{{ schedulerAvailable ? 'Book Discovery Call' : 'Scheduler (optional — unbound)' }}</span>
              </button>

              <button
                v-if="canHandoffOnboarding"
                class="k-btn crm-action-btn"
                :class="currentStage === 'closed-won' ? 'k-btn--primary' : 'k-btn--ghost'"
                type="button"
                :disabled="!onboardingAvailable || !onboardingPlans.length"
                @click="handoffModalOpen = true"
              >
                <Rocket :size="14" aria-hidden="true" />
                <span>{{ onboardingAvailable ? 'Hand Off to Customer Onboarding' : 'Onboarding (optional — unbound)' }}</span>
              </button>
            </div>

            <!-- Live Scheduler Calls -->
            <div v-if="schedulerAvailable" class="crm-app-subcard">
              <div class="crm-app-subcard__head">
                <span><Calendar :size="12" aria-hidden="true" /> Upcoming Calls</span>
                <span class="k-badge k-badge--muted">{{ matchedBookings.length }}</span>
              </div>
              <p v-if="!matchedBookings.length" class="crm-muted">No upcoming calls matched contact emails.</p>
              <ul v-else class="crm-mini-list">
                <li v-for="bk in matchedBookings.slice(0, 3)" :key="bk.id">
                  <span class="crm-mini-list__title"><strong>{{ bk.guestName }}</strong></span>
                  <span class="crm-muted crm-num">{{ bk.startsAt.slice(0, 16).replace('T', ' ') }}</span>
                </li>
              </ul>
            </div>

            <!-- Live Onboarding Journeys -->
            <div v-if="onboardingAvailable" class="crm-app-subcard">
              <div class="crm-app-subcard__head">
                <span><Rocket :size="12" aria-hidden="true" /> Onboarding Journeys</span>
                <span class="k-badge k-badge--muted">{{ matchedJourneys.length }}</span>
              </div>
              <p v-if="!matchedJourneys.length" class="crm-muted">No active onboarding journey yet.</p>
              <ul v-else class="crm-mini-list">
                <li v-for="j in matchedJourneys.slice(0, 3)" :key="j.metadata.name">
                  <span class="crm-mini-list__title"><strong>{{ j.spec?.subjectName || j.metadata.name }}</strong></span>
                  <span class="k-badge k-badge--success crm-nowrap">{{ Math.round((j.status?.progressBps ?? 0) / 100) }}%</span>
                </li>
              </ul>
            </div>

            <!-- Live Helpdesk Tickets -->
            <div v-if="helpdeskAvailable" class="crm-app-subcard">
              <div class="crm-app-subcard__head">
                <span><Headphones :size="12" aria-hidden="true" /> Support Tickets</span>
                <span class="k-badge crm-nowrap" :class="matchedTickets.some(t => t.status?.slaBreached) ? 'k-badge--danger' : 'k-badge--muted'">
                  {{ matchedTickets.length }}
                </span>
              </div>
              <p v-if="!matchedTickets.length" class="crm-muted">No matching open tickets for this account.</p>
              <ul v-else class="crm-mini-list">
                <li v-for="t in matchedTickets.slice(0, 3)" :key="t.metadata.name">
                  <span class="crm-mini-list__title"><strong>{{ t.spec?.subject || t.metadata.name }}</strong></span>
                  <span class="k-badge crm-nowrap" :class="t.status?.slaBreached ? 'k-badge--danger' : 'k-badge--muted'">
                    {{ t.status?.slaBreached ? 'SLA breach' : t.spec?.status || 'open' }}
                  </span>
                </li>
              </ul>
            </div>
          </section>
        </aside>
      </div>
    </div>

    <StageTransitionModal
      v-if="deal"
      :open="modalOpen"
      :deal-name="name"
      :deal-title="deal.spec?.displayName || name"
      :current-stage="currentStage"
      :initial-target-stage="modalStage"
      :on-submit-transition="submitTransition"
      @close="modalOpen = false"
    />

    <WorksuiteDocModal :result="docResult" :ctx="ctx" @close="docResult = null" @published="onSessionDocPublished" />

    <BookCallModal
      :open="bookModalOpen"
      :ctx="ctx"
      :event-types="eventTypes"
      :default-guest-name="primaryContact?.spec?.fullName"
      :default-guest-email="primaryContact?.spec?.email"
      :subject-context="deal?.spec?.displayName || name"
      @close="bookModalOpen = false"
      @booked="onCallBooked"
    />

    <HandoffOnboardingModal
      v-if="deal"
      :open="handoffModalOpen"
      :ctx="ctx"
      :plans="onboardingPlans"
      :default-subject-name="linkedAccount?.spec?.displayName || deal.spec?.accountRef || deal.spec?.displayName || name"
      :default-subject-email="primaryContact?.spec?.email"
      :deal-title="deal.spec?.displayName || name"
      :deal-ref="name"
      @close="handoffModalOpen = false"
      @started="onOnboardingStarted"
    />

    <DealStrategistDrawer
      :open="drawerOpen"
      :ctx="ctx"
      :title="`Deal Strategist · ${deal?.spec?.displayName || name}`"
      mode="crm-deal"
      :prompts="strategistPrompts"
      @close="drawerOpen = false"
    />
  </ResourcePage>
</template>
