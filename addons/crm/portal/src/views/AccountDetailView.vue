<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection, useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Calendar,
  Edit3,
  FileText,
  Headphones,
  HeartPulse,
  MessageSquare,
  Plus,
  Rocket,
  Save,
  Trash2,
  X,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  formatMoney,
  healthTone,
  newContact,
  readyStatus,
  ROLE_OPTIONS,
  roleLabel,
  roleTone,
  slugify,
  STAGE_LABELS,
  stageTone,
  TIER_OPTIONS,
  tierLabel,
  type Account,
  type AccountTier,
  type Activity,
  type Contact,
  type ContactRole,
  type CreatedDocRef,
  type Deal,
  type WorksuiteDocResult,
} from '../addon'
import { errorMessage, type CrmAPI, type LogActivityInput } from '../api'
import { type AssistantEvent, type CrmContext } from '../context'
import { computeHealthRiskBreakdown } from '../lib/healthRisk'
import { findDuplicateContactByEmail } from '../lib/salesInsights'
import {
  companionClient,
  matchBookingsForEmails,
  matchJourneysForRecord,
  matchTicketsForAccount,
  type HelpdeskTicket,
  type OnboardingJourney,
  type SchedulerBooking,
  type SchedulerEventType,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'
import ActivityTimeline from './ActivityTimeline.vue'
import BookCallModal from './BookCallModal.vue'
import DealCreateModal from './DealCreateModal.vue'
import DealStrategistDrawer from './DealStrategistDrawer.vue'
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

const account = ref<Account | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleting = ref(false)
const showCreateDeal = ref(false)
const drawerOpen = ref(false)
const docResult = ref<WorksuiteDocResult | null>(null)
const generatingQbr = ref(false)
const bookModalOpen = ref(false)

// Inline Inspector Editing
const editing = ref(false)
const savingEdit = ref(false)
const editTier = ref<AccountTier>('mid-market')
const editArrDollars = ref(0)
const editHealth = ref(80)
const editDomain = ref('')
const editIndustry = ref('')
const editOwner = ref('')
const editNotes = ref('')

// Quick-Add Contact modal
const showAddContact = ref(false)
const cName = ref('')
const cEmail = ref('')
const cTitle = ref('')
const cPhone = ref('')
const cRole = ref<ContactRole>('influencer')
const cSubmitting = ref(false)
const cError = ref('')

const activities = ref<Activity[]>([])
const actLoading = ref(false)
const actError = ref<string | null>(null)

// Connected Railgrid Apps
const schedulerAvailable = ref(false)
const eventTypes = ref<SchedulerEventType[]>([])
const bookings = ref<SchedulerBooking[]>([])
const helpdeskAvailable = ref(false)
const helpdeskTickets = ref<HelpdeskTicket[]>([])
const onboardingAvailable = ref(false)
const onboardingJourneys = ref<OnboardingJourney[]>([])

const roleOptions = ROLE_OPTIONS.map(o => ({ value: o.value, label: o.label }))
const tierOptions = TIER_OPTIONS.map(o => ({ value: o.value, label: o.label }))

const { items: allDeals } = useWatchedCollection<Deal>(() => ({ fetch: props.ctx.fetch, target: props.api.watchDeals() }))
const { items: allContacts } = useWatchedCollection<Contact>(() => ({ fetch: props.ctx.fetch, target: props.api.watchContacts() }))
const { items: allAccounts } = useWatchedCollection<Account>(() => ({ fetch: props.ctx.fetch, target: props.api.watchAccounts() }))

const linkedDeals = computed(() => allDeals.value.filter(d => d.spec?.accountRef === props.name))
const linkedContacts = computed(() => allContacts.value.filter(c => c.spec?.accountRef === props.name))
const contactEmails = computed(() => linkedContacts.value.map(c => c.spec?.email || '').filter(Boolean))

const matchedTickets = computed(() => matchTicketsForAccount(helpdeskTickets.value, account.value?.spec?.domain, contactEmails.value))
const matchedBookings = computed(() => matchBookingsForEmails(bookings.value, contactEmails.value))
const matchedJourneys = computed(() =>
  matchJourneysForRecord(onboardingJourneys.value, [account.value?.spec?.displayName || '', props.name], contactEmails.value),
)

const healthRisk = computed(() =>
  computeHealthRiskBreakdown({
    baseHealthScore: account.value?.spec?.healthScore,
    lastActivityAt: account.value?.status?.lastActivityAt || activities.value[0]?.occurredAt,
    deals: linkedDeals.value,
    helpdeskAvailable: helpdeskAvailable.value,
    tickets: matchedTickets.value,
  }),
)

function riskBadgeClass(level: 'healthy' | 'watch' | 'at-risk'): string {
  if (level === 'healthy') return 'k-badge--success'
  if (level === 'watch') return 'k-badge--warning'
  return 'k-badge--danger'
}

async function load() {
  loading.value = true
  try {
    account.value = await props.api.getAccount(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `Account "${props.name}" was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadActivities() {
  const uid = account.value?.metadata.uid
  if (!uid) return
  actLoading.value = true
  try {
    const res = await props.api.activities({ entityKind: 'Account', entityUID: uid, includeDeals: true, limit: 50 })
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
  const [etRes, bkRes, hdRes, jrRes] = await Promise.all([
    client.listEventTypes(),
    client.listBookings(100),
    client.listHelpdeskTickets(),
    client.listOnboardingJourneys(),
  ])
  schedulerAvailable.value = etRes.available || bkRes.available
  eventTypes.value = etRes.items
  bookings.value = bkRes.bookings
  helpdeskAvailable.value = hdRes.available
  helpdeskTickets.value = hdRes.items
  onboardingAvailable.value = jrRes.available
  onboardingJourneys.value = jrRes.items
}

void load()
void loadCompanions()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchAccounts(props.name)] }), load)
watch(() => [account.value?.metadata.uid, account.value?.status?.activityCount], () => void loadActivities(), { immediate: true })

const citedHere = computed(() => props.cited?.resource === 'accounts' && props.cited?.name === props.name)
watch(() => props.cited, ev => {
  if (ev?.resource === 'accounts' && ev.name === props.name) void load()
})

const status = computed(() => (account.value ? readyStatus(account.value) : ''))

const strategistPrompts = computed(() => {
  const label = account.value?.spec?.displayName || props.name
  return [
    `Prepare an executive QBR briefing for "${label}" summarizing health, ARR, open pipeline, and risks.`,
    `Which stakeholders are missing from the buying committee at "${label}"?`,
    `Suggest expansion plays based on "${label}"'s recent activity timeline.`,
  ]
})

function startEdit() {
  if (!account.value?.spec) return
  editTier.value = account.value.spec.tier || 'mid-market'
  editArrDollars.value = (account.value.spec.arrCents ?? 0) / 100
  editHealth.value = account.value.spec.healthScore ?? 80
  editDomain.value = account.value.spec.domain || ''
  editIndustry.value = account.value.spec.industry || ''
  editOwner.value = account.value.spec.owner || ''
  editNotes.value = account.value.spec.notes || ''
  editing.value = true
}

async function saveEdit() {
  if (!account.value) return
  savingEdit.value = true
  try {
    const updated: Account = {
      ...account.value,
      spec: {
        ...account.value.spec,
        tier: editTier.value,
        arrCents: Math.max(0, Math.round(editArrDollars.value * 100)),
        healthScore: Math.min(100, Math.max(0, Math.round(editHealth.value))),
        domain: editDomain.value.trim() || undefined,
        industry: editIndustry.value.trim() || undefined,
        owner: editOwner.value.trim() || undefined,
        notes: editNotes.value.trim() || undefined,
      },
    }
    account.value = await props.api.updateAccount(updated)
    editing.value = false
    toast('ok', 'Account profile updated.')
  } catch (e) {
    toast('error', `Update failed: ${errorMessage(e)}`)
  } finally {
    savingEdit.value = false
  }
}

async function generateQbr() {
  generatingQbr.value = true
  try {
    const res = await props.api.createAccountQbrDoc(props.name)
    docResult.value = res
    if (res.available) {
      toast('ok', 'Executive QBR doc published to Worksuite.')
      await Promise.all([load(), loadActivities()])
    }
  } catch (e) {
    toast('error', `QBR generation failed: ${errorMessage(e)}`)
  } finally {
    generatingQbr.value = false
  }
}

async function onSessionDocPublished(doc: CreatedDocRef, library: string) {
  try {
    await props.api.logAccountActivity(props.name, {
      activityType: 'note',
      subject: `Published Worksuite QBR Doc: ${doc.title}`,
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
    await props.api.logAccountActivity(props.name, {
      activityType: 'meeting',
      subject: `Call scheduled: ${eventTypeTitle}`,
      body: `Guest: ${booking.guestName} (${booking.guestEmail})\nStarts: ${booking.startsAt}\nScheduler ID: ${booking.id}`,
    })
    await Promise.all([load(), loadActivities(), loadCompanions()])
  } catch {
    await loadCompanions()
  }
}

async function logActivity(input: LogActivityInput) {
  await props.api.logAccountActivity(props.name, input)
  toast('ok', 'Activity logged.')
  await Promise.all([load(), loadActivities()])
}

const duplicateContact = computed(() => findDuplicateContactByEmail(allContacts.value, cEmail.value))

function openAddContact() {
  cName.value = ''
  cEmail.value = ''
  cTitle.value = ''
  cPhone.value = ''
  cRole.value = 'champion'
  cError.value = ''
  showAddContact.value = true
}

async function addContact() {
  cError.value = ''
  if (!cName.value.trim()) {
    cError.value = 'Full name is required.'
    return
  }
  cSubmitting.value = true
  try {
    const id = `${slugify(cName.value, 'contact')}-${Math.random().toString(36).slice(2, 6)}`
    await props.api.createContact(
      newContact(id, {
        accountRef: props.name,
        fullName: cName.value.trim(),
        email: cEmail.value.trim() || undefined,
        title: cTitle.value.trim() || undefined,
        phone: cPhone.value.trim() || undefined,
        role: cRole.value,
      }),
    )
    toast('ok', `Added contact ${cName.value.trim()}.`)
    showAddContact.value = false
  } catch (e) {
    cError.value = errorMessage(e)
  } finally {
    cSubmitting.value = false
  }
}

async function destroy() {
  const label = account.value?.spec?.displayName || props.name
  const ok = await confirmDialog({
    title: `Delete account "${label}"?`,
    message: 'The account and all activities attached directly to it will be deleted.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  deleting.value = true
  try {
    await props.api.deleteAccount(props.name, account.value?.metadata.uid)
    toast('info', `Deleted account ${label}.`)
    props.go('accounts', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('accounts') ?? ''" @back="go('accounts', $event)">Accounts</ResourceBackLink>
  <ResourcePage
    :title="account?.spec?.displayName || name"
    kind="Account"
    :loaded="loaded && !!account"
    :loading="loading"
    :error="error"
    :stale="!!account && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status>
      <StatusBadge :status="status" />
      <span v-if="account?.spec?.tier" class="k-badge crm-badge--accent">{{ tierLabel(account.spec.tier) }}</span>
      <span v-if="account?.spec?.healthScore !== undefined" class="k-badge" :class="`k-badge--${healthTone(account.spec.healthScore)}`">
        Health {{ account.spec.healthScore }}
      </span>
    </template>
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="generatingQbr || !account" @click="generateQbr">
        <FileText :size="14" aria-hidden="true" /> {{ generatingQbr ? 'Generating…' : 'Create QBR Doc → Worksuite' }}
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!account" @click="drawerOpen = !drawerOpen">
        <MessageSquare :size="14" aria-hidden="true" /> Strategist
      </button>
      <button class="k-btn k-btn--primary" type="button" :disabled="!account" @click="showCreateDeal = true">
        <Plus :size="14" aria-hidden="true" /> New deal
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !account" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div v-if="account" class="crm-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <!-- Attio-inspired Split-Pane Record Layout -->
      <div class="crm-record-layout">
        <main class="crm-stack">
          <ResourceSectionCard title="Activity timeline" description="Unified feed across this account and all of its deals.">
            <ActivityTimeline
              :activities="activities"
              :loading="actLoading"
              :error="actError"
              show-entity-badge
              placeholder="Log an account call, email, meeting, or note…"
              :submit-activity="logActivity"
            />
          </ResourceSectionCard>

          <ResourceSectionCard title="Deals" :description="`${linkedDeals.length} opportunities linked to this account.`">
            <p v-if="!linkedDeals.length" class="crm-muted">No deals linked yet.</p>
            <ul v-else class="crm-timeline">
              <li
                v-for="deal in linkedDeals"
                :key="deal.metadata.name"
                class="crm-timeline-item crm-timeline-item--clickable"
                @click="go(routePath({ page: 'deal-detail', name: deal.metadata.name }))"
              >
                <div class="crm-timeline-item__head">
                  <a
                    class="crm-inline-link"
                    :href="href(routePath({ page: 'deal-detail', name: deal.metadata.name }))"
                    @click.stop="go(routePath({ page: 'deal-detail', name: deal.metadata.name }), $event)"
                  >
                    {{ deal.spec?.displayName || deal.metadata.name }}
                  </a>
                  <span class="k-badge" :class="stageTone(deal.spec?.stage)">
                    {{ STAGE_LABELS[deal.spec?.stage ?? 'lead'] }}
                  </span>
                </div>
                <div class="crm-timeline-item__meta">
                  <div class="crm-timeline-item__meta-left crm-num">
                    <strong>{{ formatMoney(deal.spec?.amountCents ?? 0, deal.spec?.currency) }}</strong>
                    <span>·</span>
                    <span>{{ deal.spec?.probability ?? 0 }}% prob</span>
                    <span v-if="deal.spec?.expectedCloseDate">· Close {{ deal.spec.expectedCloseDate }}</span>
                  </div>
                </div>
              </li>
            </ul>
          </ResourceSectionCard>

          <ResourceSectionCard title="Contacts" :description="`${linkedContacts.length} stakeholders.`">
            <template #actions>
              <button class="k-btn k-btn--ghost" type="button" @click="openAddContact">
                <Plus :size="13" aria-hidden="true" /> Add contact
              </button>
            </template>

            <p v-if="!linkedContacts.length" class="crm-muted">No contacts linked yet.</p>
            <ul v-else class="crm-timeline">
              <li v-for="c in linkedContacts" :key="c.metadata.name" class="crm-timeline-item">
                <div class="crm-timeline-item__head">
                  <span class="crm-timeline-item__subject">{{ c.spec?.fullName || c.metadata.name }}</span>
                  <span class="k-badge" :class="roleTone(c.spec?.role)">{{ roleLabel(c.spec?.role) }}</span>
                </div>
                <div class="crm-timeline-item__meta">
                  <div class="crm-timeline-item__meta-left">
                    <span v-if="c.spec?.title">{{ c.spec.title }}</span>
                    <span v-if="c.spec?.email">· {{ c.spec.email }}</span>
                    <span v-if="c.spec?.phone">· {{ c.spec.phone }}</span>
                  </div>
                </div>
              </li>
            </ul>
          </ResourceSectionCard>

          <ConditionsPanel
            :conditions="account.status?.conditions ?? []"
            :generation="account.metadata.generation"
            :observed-generation="account.status?.observedGeneration"
            empty-text="Waiting for initial reconcile."
          />
        </main>

        <aside class="crm-inspector">
          <!-- Revenue Snapshot -->
          <section class="k-card crm-inspector-card">
            <div class="crm-inspector-kpis">
              <div>
                <div class="crm-mini-label">ARR</div>
                <div class="crm-mini-value">{{ formatMoney(account.spec?.arrCents ?? 0) }}</div>
              </div>
              <div>
                <div class="crm-mini-label">Open Pipe</div>
                <div class="crm-mini-value">{{ formatMoney(account.status?.openPipelineCents ?? 0) }}</div>
              </div>
              <div>
                <div class="crm-mini-label">Won Rev</div>
                <div class="crm-mini-value">{{ formatMoney(account.status?.wonRevenueCents ?? 0) }}</div>
              </div>
              <div>
                <div class="crm-mini-label">Contacts</div>
                <div class="crm-mini-value">{{ linkedContacts.length }}</div>
              </div>
            </div>
          </section>

          <!-- Transparent Health & Renewal Risk Breakdown -->
          <section class="k-card crm-inspector-card" aria-label="Health and renewal risk breakdown">
            <header class="crm-inspector-card__head">
              <h3 class="crm-inspector-card__title crm-icon-title">
                <HeartPulse :size="14" class="crm-accent-icon" aria-hidden="true" /> Health &amp; Renewal Risk
              </h3>
              <span class="k-badge crm-nowrap crm-num" :class="riskBadgeClass(healthRisk.level)">
                {{ healthRisk.overallScore }} · {{ healthRisk.levelLabel }}
              </span>
            </header>
            <div class="crm-risk-meter" aria-hidden="true">
              <div
                class="crm-risk-meter__fill"
                :class="`crm-risk-meter__fill--${healthRisk.level}`"
                :style="{ width: `${healthRisk.overallScore}%` }"
              />
            </div>
            <ul class="crm-risk-list">
              <li v-for="factor in healthRisk.factors" :key="factor.id" class="crm-risk-row">
                <span class="crm-risk-dot" :class="`crm-risk-dot--${factor.status}`" aria-hidden="true" />
                <div class="crm-risk-row__text">
                  <span class="crm-risk-row__label">{{ factor.label }}</span>
                  <span class="crm-risk-row__detail">{{ factor.detail }}</span>
                </div>
                <span
                  v-if="factor.impact !== 0"
                  class="crm-risk-impact crm-num"
                  :class="factor.impact > 0 ? 'crm-risk-impact--pos' : 'crm-risk-impact--neg'"
                >
                  {{ factor.impact > 0 ? `+${factor.impact}` : factor.impact }}
                </span>
              </li>
            </ul>
          </section>

          <!-- Inline-Editable Account Attributes -->
          <section class="k-card crm-inspector-card">
            <header class="crm-inspector-card__head">
              <h3 class="crm-inspector-card__title">Account profile</h3>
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
                  <span class="crm-field-label">Tier</span>
                  <FormSelect
                    :model-value="editTier"
                    :options="tierOptions"
                    aria-label="Tier"
                    @update:model-value="editTier = $event as AccountTier"
                  />
                </label>
                <label class="crm-field">
                  <span class="crm-field-label">Health (0–100)</span>
                  <input v-model.number="editHealth" class="k-input" type="number" min="0" max="100" />
                </label>
              </div>
              <div class="crm-field-grid">
                <label class="crm-field">
                  <span class="crm-field-label">ARR (USD)</span>
                  <input v-model.number="editArrDollars" class="k-input" type="number" min="0" step="1000" />
                </label>
                <label class="crm-field">
                  <span class="crm-field-label">Owner</span>
                  <input v-model="editOwner" class="k-input" type="text" />
                </label>
              </div>
              <div class="crm-field-grid">
                <label class="crm-field">
                  <span class="crm-field-label">Domain</span>
                  <input v-model="editDomain" class="k-input" type="text" />
                </label>
                <label class="crm-field">
                  <span class="crm-field-label">Industry</span>
                  <input v-model="editIndustry" class="k-input" type="text" />
                </label>
              </div>
              <label class="crm-field">
                <span class="crm-field-label">Notes</span>
                <textarea v-model="editNotes" class="k-input" rows="2" />
              </label>
            </form>

            <dl v-else class="crm-facts crm-facts--compact">
              <dt>Domain</dt><dd>{{ account.spec?.domain || '—' }}</dd>
              <dt>Industry</dt><dd>{{ account.spec?.industry || '—' }}</dd>
              <dt>Owner</dt><dd>{{ account.spec?.owner || '—' }}</dd>
              <dt>Tags</dt>
              <dd>
                <div v-if="account.spec?.tags?.length" class="crm-tag-list">
                  <span v-for="tag in account.spec.tags" :key="tag" class="k-badge k-badge--muted">{{ tag }}</span>
                </div>
                <span v-else>—</span>
              </dd>
              <dt>Notes</dt><dd>{{ account.spec?.notes || '—' }}</dd>
            </dl>
          </section>

          <!-- Connected Railgrid Apps -->
          <section class="k-card crm-inspector-card">
            <header class="crm-inspector-card__head">
              <h3 class="crm-inspector-card__title">Connected Railgrid Apps</h3>
            </header>

            <div class="crm-action-stack">
              <button class="k-btn k-btn--ghost crm-action-btn" type="button" :disabled="generatingQbr" @click="generateQbr">
                <FileText :size="14" aria-hidden="true" />
                <span>{{ generatingQbr ? 'Generating QBR…' : 'Create QBR Doc → Worksuite' }}</span>
              </button>
              <button
                class="k-btn k-btn--ghost crm-action-btn"
                type="button"
                :disabled="!schedulerAvailable || !eventTypes.length"
                @click="bookModalOpen = true"
              >
                <Calendar :size="14" aria-hidden="true" />
                <span>{{ schedulerAvailable ? 'Book Discovery / QBR Call' : 'Scheduler (optional — unbound)' }}</span>
              </button>
            </div>

            <!-- Live Helpdesk Support Tickets -->
            <div class="crm-app-subcard">
              <div class="crm-app-subcard__head">
                <span><Headphones :size="12" aria-hidden="true" /> Open Support Tickets</span>
                <span class="k-badge" :class="matchedTickets.some(t => t.status?.slaBreached) ? 'k-badge--danger' : 'k-badge--muted'">
                  {{ helpdeskAvailable ? matchedTickets.length : 'Off' }}
                </span>
              </div>
              <p v-if="!helpdeskAvailable" class="crm-muted">Helpdesk add-on not active in this workspace.</p>
              <p v-else-if="!matchedTickets.length" class="crm-muted">No support tickets match domain or contacts.</p>
              <ul v-else class="crm-mini-list">
                <li v-for="t in matchedTickets.slice(0, 4)" :key="t.metadata.name">
                  <span class="crm-mini-list__title">{{ t.spec?.subject || t.metadata.name }}</span>
                  <span class="k-badge" :class="t.status?.slaBreached ? 'k-badge--danger' : 'k-badge--muted'">
                    {{ t.status?.slaBreached ? 'SLA breach' : t.spec?.priority || 'normal' }}
                  </span>
                </li>
              </ul>
            </div>

            <!-- Live Scheduler Calls -->
            <div class="crm-app-subcard">
              <div class="crm-app-subcard__head">
                <span><Calendar :size="12" aria-hidden="true" /> Upcoming Calls</span>
                <span class="k-badge k-badge--muted">{{ schedulerAvailable ? matchedBookings.length : 'Off' }}</span>
              </div>
              <p v-if="!schedulerAvailable" class="crm-muted">Scheduler add-on not active in this workspace.</p>
              <p v-else-if="!matchedBookings.length" class="crm-muted">No upcoming calls matched contact emails.</p>
              <ul v-else class="crm-mini-list">
                <li v-for="bk in matchedBookings.slice(0, 4)" :key="bk.id">
                  <span class="crm-mini-list__title">{{ bk.guestName }}</span>
                  <span class="crm-muted crm-num">{{ bk.startsAt.slice(0, 16).replace('T', ' ') }}</span>
                </li>
              </ul>
            </div>

            <!-- Live Onboarding Journeys -->
            <div v-if="onboardingAvailable" class="crm-app-subcard">
              <div class="crm-app-subcard__head">
                <span><Rocket :size="12" aria-hidden="true" /> Customer Onboarding</span>
                <span class="k-badge k-badge--muted">{{ matchedJourneys.length }}</span>
              </div>
              <p v-if="!matchedJourneys.length" class="crm-muted">No active onboarding journeys linked.</p>
              <ul v-else class="crm-mini-list">
                <li v-for="j in matchedJourneys.slice(0, 3)" :key="j.metadata.name">
                  <span class="crm-mini-list__title">{{ j.spec?.subjectName || j.metadata.name }}</span>
                  <span class="k-badge k-badge--success">{{ Math.round((j.status?.progressBps ?? 0) / 100) }}%</span>
                </li>
              </ul>
            </div>
          </section>
        </aside>
      </div>
    </div>

    <DealCreateModal
      :open="showCreateDeal"
      :api="api"
      :accounts="allAccounts"
      :contacts="allContacts"
      :default-account-ref="name"
      @close="showCreateDeal = false"
      @created="load()"
    />

    <!-- Quick-Add Contact Modal with Live Duplicate Email Detection -->
    <div
      v-if="showAddContact"
      class="crm-modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-label="Add contact"
      @click.self="showAddContact = false"
    >
      <form class="crm-modal" @submit.prevent="addContact">
        <div class="crm-modal__header">
          <div>
            <h3 class="crm-modal__title">Add contact</h3>
            <p class="crm-muted">Linked to {{ account?.spec?.displayName || name }}.</p>
          </div>
          <button class="k-btn k-btn--text" type="button" aria-label="Close" @click="showAddContact = false">
            <X :size="16" aria-hidden="true" />
          </button>
        </div>

        <div class="crm-field-grid">
          <label class="crm-field">
            <span class="crm-field-label">Full name</span>
            <input v-model="cName" class="k-input" type="text" placeholder="Maya Patel" required />
          </label>
          <label class="crm-field">
            <span class="crm-field-label">Email</span>
            <input v-model="cEmail" class="k-input" type="email" placeholder="maya@company.io" />
          </label>
        </div>

        <InlineNotification
          v-if="duplicateContact"
          tone="warning"
          :message="`A contact with ${duplicateContact.email} already exists (${duplicateContact.fullName} · ${duplicateContact.accountLabel}).`"
        />

        <div class="crm-field-grid">
          <label class="crm-field">
            <span class="crm-field-label">Job title</span>
            <input v-model="cTitle" class="k-input" type="text" placeholder="VP of Engineering" />
          </label>
          <label class="crm-field">
            <span class="crm-field-label">Phone</span>
            <input v-model="cPhone" class="k-input" type="tel" placeholder="+1 415-555-0142" />
          </label>
        </div>

        <label class="crm-field">
          <span class="crm-field-label">Buying role</span>
          <FormSelect
            :model-value="cRole"
            :options="roleOptions"
            aria-label="Contact role"
            @update:model-value="cRole = $event as ContactRole"
          />
        </label>

        <InlineNotification v-if="cError" tone="error" :message="cError" />

        <div class="crm-modal__actions">
          <button class="k-btn k-btn--ghost" type="button" @click="showAddContact = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="cSubmitting">
            {{ cSubmitting ? 'Saving…' : 'Save contact' }}
          </button>
        </div>
      </form>
    </div>

    <WorksuiteDocModal :result="docResult" :ctx="ctx" @close="docResult = null" @published="onSessionDocPublished" />

    <BookCallModal
      :open="bookModalOpen"
      :ctx="ctx"
      :event-types="eventTypes"
      :default-guest-name="linkedContacts[0]?.spec?.fullName"
      :default-guest-email="linkedContacts[0]?.spec?.email"
      :subject-context="account?.spec?.displayName || name"
      @close="bookModalOpen = false"
      @booked="onCallBooked"
    />

    <DealStrategistDrawer
      :open="drawerOpen"
      :ctx="ctx"
      :title="`Account Strategist · ${account?.spec?.displayName || name}`"
      mode="crm-account"
      :prompts="strategistPrompts"
      @close="drawerOpen = false"
    />
  </ResourcePage>
</template>
