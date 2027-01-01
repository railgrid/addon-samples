<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  CheckCircle2,
  Eye,
  Lock,
  RefreshCw,
  Send,
  Star,
  Trash2,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import {
  formatSLACountdown,
  slaLabel,
  slaTone,
  ticketPriorityLabel,
  ticketPriorityTone,
  ticketStatusLabel,
  ticketStatusTone,
  type InboxItem,
  type IntegrationsResponse,
  type MessageVisibility,
  type ReplyMacro,
  type SupportQueue,
  type Ticket,
  type TicketMessage,
  type TicketPriority,
  type TicketStatus,
} from '../addon'
import { errorMessage, type HelpdeskAPI } from '../api'
import TicketIntegrationsPanel from '../components/TicketIntegrationsPanel.vue'
import type { AssistantEvent, HelpdeskContext } from '../context'
import { probeCRMDirectory, type CRMDirectory } from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: HelpdeskAPI
  ctx: HelpdeskContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()

const loaded = ref(false)
const loading = ref(false)
const refreshMode = ref<'foreground' | 'background'>('foreground')
const error = ref<string | null>(null)
const stale = ref(false)

const ticket = ref<Ticket | null>(null)
const thread = ref<TicketMessage[]>([])
const queues = ref<SupportQueue[]>([])
const macros = ref<ReplyMacro[]>([])
const integrations = ref<IntegrationsResponse | null>(null)
const crm = ref<CRMDirectory | null>(null)

const ticketSummary = computed<InboxItem | null>(() => {
  const t = ticket.value
  if (!t) return null
  const ann = t.metadata.annotations ?? {}
  return {
    name: t.metadata.name,
    uid: t.metadata.uid ?? '',
    queueRef: t.spec?.queueRef ?? '',
    subject: t.spec?.subject ?? t.metadata.name,
    description: t.spec?.description,
    requesterEmail: t.spec?.requesterEmail ?? '',
    requesterName: t.spec?.requesterName,
    priority: t.spec?.priority ?? 'normal',
    status: t.spec?.status ?? 'open',
    assignee: t.spec?.assignee,
    tags: t.spec?.tags,
    csatRating: t.spec?.csatRating,
    csatComment: t.spec?.csatComment,
    firstResponseAt: t.status?.firstResponseAt,
    resolvedAt: t.status?.resolvedAt,
    firstResponseDueAt: t.status?.firstResponseDueAt,
    resolutionDueAt: t.status?.resolutionDueAt,
    slaBreached: Boolean(t.status?.slaBreached),
    messageCount: t.status?.messageCount ?? thread.value.length,
    lastMessageAt: t.status?.lastMessageAt,
    createdAt: t.metadata.creationTimestamp ?? '',
    factoryWorkItem: ann['helpdesk.samples.railgrid.ai/factory-workitem'],
    factoryPipeline: ann['helpdesk.samples.railgrid.ai/factory-pipeline'],
    worksuiteDoc: ann['helpdesk.samples.railgrid.ai/kb-doc'],
    worksuiteDocTitle: ann['helpdesk.samples.railgrid.ai/kb-doc-title'],
    plannerIssue: ann['helpdesk.samples.railgrid.ai/planner-issue'],
    plannerBoard: ann['helpdesk.samples.railgrid.ai/planner-board'],
    plannerIssueURL: ann['helpdesk.samples.railgrid.ai/planner-issue-url'],
  }
})

// Composer state
const visibility = ref<MessageVisibility>('public')
const composerBody = ref('')
const selectedMacroRef = ref('')
const sending = ref(false)

// Sidebar control state
const assigneeInput = ref('')
const savingControl = ref(false)
const deleting = ref(false)

// CSAT state
const csatScore = ref(0)
const csatComment = ref('')
const ratingBusy = ref(false)

const isCited = computed(() =>
  props.cited?.type === 'resource' &&
  props.cited.resource === 'tickets' &&
  props.cited.name === props.name,
)

const statusOptions: FormSelectOption[] = [
  { value: 'open', label: 'Open' },
  { value: 'pending', label: 'Pending' },
  { value: 'resolved', label: 'Resolved' },
  { value: 'closed', label: 'Closed' },
]

const priorityOptions: FormSelectOption[] = [
  { value: 'low', label: 'Low' },
  { value: 'normal', label: 'Normal' },
  { value: 'high', label: 'High' },
  { value: 'urgent', label: 'Urgent' },
]

const queueOptions = computed<FormSelectOption[]>(() =>
  queues.value.map(q => ({
    value: q.metadata.name,
    label: q.spec?.displayName ? `${q.spec.displayName} (${q.metadata.name})` : q.metadata.name,
  })),
)

const macroOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'Insert reply macro…' },
  ...macros.value.map(m => ({
    value: m.metadata.name,
    label: m.spec?.title ? `${m.spec.title}${m.spec.setStatus ? ` → ${ticketStatusLabel(m.spec.setStatus)}` : ''}` : m.metadata.name,
  })),
])

const selectedMacro = computed(() =>
  macros.value.find(m => m.metadata.name === selectedMacroRef.value) ?? null,
)

let loadSeq = 0
async function load(background = false): Promise<void> {
  const seq = ++loadSeq
  refreshMode.value = background && loaded.value ? 'background' : 'foreground'
  loading.value = true
  if (!background) error.value = null
  try {
    const [tkt, msgs, qList, mList] = await Promise.all([
      props.api.getTicket(props.name),
      props.api.messages(props.name),
      props.api.listQueues(),
      props.api.listMacros(),
    ])
    if (seq !== loadSeq) return
    ticket.value = tkt
    thread.value = msgs.items ?? []
    queues.value = [...qList].sort((a, b) => a.metadata.name.localeCompare(b.metadata.name))
    macros.value = [...mList].sort((a, b) => a.metadata.name.localeCompare(b.metadata.name))
    if (!background) {
      assigneeInput.value = tkt.spec?.assignee ?? ''
      csatScore.value = tkt.spec?.csatRating ?? 0
      csatComment.value = tkt.spec?.csatComment ?? ''
    }
    error.value = null
    stale.value = false
    loaded.value = true
  } catch (err) {
    if (seq !== loadSeq) return
    error.value = errorMessage(err)
    stale.value = loaded.value
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

onMounted(() => {
  void load()
  void Promise.allSettled([
    props.api.integrations(),
    probeCRMDirectory(props.ctx),
  ]).then(([iRes, cRes]) => {
    if (iRes.status === 'fulfilled') integrations.value = iRes.value
    if (cRes.status === 'fulfilled') crm.value = cRes.value
  })
})

useWatchRefresh(
  () => ({
    fetch: props.ctx.fetch,
    targets: [props.api.watchTickets(props.name), props.api.watchQueues(), props.api.watchMacros()],
  }),
  () => { void load(true) },
)

watch(selectedMacroRef, refName => {
  if (!refName) return
  const macro = macros.value.find(m => m.metadata.name === refName)
  if (!macro?.spec?.body) return
  composerBody.value = composerBody.value.trim()
    ? `${composerBody.value.trim()}\n\n${macro.spec.body}`
    : macro.spec.body
})

async function sendReply(): Promise<void> {
  const body = composerBody.value.trim()
  if (!body || sending.value) return
  sending.value = true
  try {
    const macro = selectedMacro.value
    await props.api.reply(props.name, {
      body,
      visibility: visibility.value,
      ...(macro ? { macroRef: macro.metadata.name } : {}),
    })

    if (macro && visibility.value === 'public') {
      if (macro.spec?.setStatus && macro.spec.setStatus !== ticket.value?.spec?.status) {
        await props.api.transition(props.name, macro.spec.setStatus)
      }
      if (macro.spec?.tags?.length) {
        const mergedTags = [...new Set([...(ticket.value?.spec?.tags ?? []), ...macro.spec.tags])]
        await props.api.patchTicket(props.name, { spec: { tags: mergedTags } })
      }
    }

    composerBody.value = ''
    selectedMacroRef.value = ''
    toast('ok', visibility.value === 'internal' ? 'Internal note added' : 'Public reply sent')
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    sending.value = false
  }
}

async function handleStatusChange(nextStatus: string): Promise<void> {
  const target = nextStatus as TicketStatus
  if (!target || target === ticket.value?.spec?.status || savingControl.value) return
  savingControl.value = true
  try {
    await props.api.transition(props.name, target)
    toast('ok', `Status changed to ${ticketStatusLabel(target)}`)
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    savingControl.value = false
  }
}

async function handleQueueChange(queueRef: string): Promise<void> {
  if (!queueRef || queueRef === ticket.value?.spec?.queueRef || savingControl.value) return
  savingControl.value = true
  try {
    await props.api.patchTicket(props.name, { spec: { queueRef } })
    toast('ok', `Moved to queue ${queueRef}`)
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    savingControl.value = false
  }
}

async function handlePriorityChange(nextPriority: string): Promise<void> {
  const priority = nextPriority as TicketPriority
  if (!priority || priority === ticket.value?.spec?.priority || savingControl.value) return
  savingControl.value = true
  try {
    await props.api.patchTicket(props.name, { spec: { priority } })
    toast('ok', `Priority set to ${ticketPriorityLabel(priority)}`)
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    savingControl.value = false
  }
}

async function saveAssignee(): Promise<void> {
  if (savingControl.value) return
  savingControl.value = true
  try {
    const nextAssignee = assigneeInput.value.trim()
    await props.api.assign(props.name, nextAssignee)
    toast('ok', nextAssignee ? `Assigned to ${nextAssignee}` : 'Ticket unassigned')
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    savingControl.value = false
  }
}

async function submitCSAT(): Promise<void> {
  if (csatScore.value < 1 || csatScore.value > 5 || ratingBusy.value) return
  ratingBusy.value = true
  try {
    await props.api.rate(props.name, csatScore.value, csatComment.value.trim() || undefined)
    toast('ok', `Saved CSAT rating (${csatScore.value}/5)`)
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    ratingBusy.value = false
  }
}

async function handleDelete(): Promise<void> {
  if (deleting.value) return
  const ok = await confirmDialog({
    title: 'Delete Ticket',
    message: `Delete ticket "${ticket.value?.spec?.subject || props.name}" and its conversation history?`,
    confirmLabel: 'Delete Ticket',
    danger: true,
    verificationText: props.name,
    verificationLabel: 'Type the ticket resource name to confirm',
    irreversibleMessage: 'This permanently removes the ticket and its message thread.',
  })
  if (!ok) return
  deleting.value = true
  try {
    await props.api.deleteTicket(props.name, ticket.value?.metadata.uid)
    toast('ok', `Ticket ${props.name} deleted`)
    props.go(routePath({ page: 'inbox' }), undefined, { replace: true })
  } catch (err) {
    toast('error', errorMessage(err))
    deleting.value = false
  }
}
</script>

<template>
  <ResourcePage
    :title="ticket?.spec?.subject || name"
    kind="Ticket"
    :subtitle="`Resource ${name}`"
    :loaded="loaded"
    :loading="loading"
    :refresh-mode="refreshMode"
    :error="error"
    :stale="stale"
    :retryable="true"
    @retry="load()"
  >
    <template #meta>
      <span class="hd-mono">{{ name }}</span>
    </template>

    <template #status>
      <div v-if="ticket?.spec" class="hd-row">
        <StatusBadge
          :status="ticketStatusLabel(ticket.spec.status)"
          :tone="ticketStatusTone(ticket.spec.status)"
        />
        <StatusBadge
          :status="ticketPriorityLabel(ticket.spec.priority)"
          :tone="ticketPriorityTone(ticket.spec.priority)"
        />
        <StatusBadge
          :status="slaLabel(ticket.status?.slaBreached, ticket.spec.status)"
          :tone="slaTone(ticket.status?.slaBreached, ticket.spec.status)"
        />
      </div>
    </template>

    <template #actions>
      <ResourceBackLink
        :href="href(routePath({ page: 'inbox' })) || '#'"
        @back="go(routePath({ page: 'inbox' }), $event)"
      >
        Back to Inbox
      </ResourceBackLink>
      <button
        type="button"
        class="k-btn k-btn--ghost"
        :disabled="loading"
        @click="load(true)"
      >
        <RefreshCw :size="14" :stroke-width="1.75" aria-hidden="true" />
        Refresh
      </button>
      <button
        type="button"
        class="k-btn k-btn--danger"
        :disabled="deleting"
        @click="handleDelete"
      >
        <Trash2 :size="14" :stroke-width="1.75" aria-hidden="true" />
        {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <template #body>
      <div class="hd-stack">
        <InlineNotification
          v-if="isCited"
          tone="info"
          title="Highlighted by assistant"
          message="Your workspace assistant referenced this ticket."
          dismissible
          @dismiss="emit('dismiss-cited')"
        />

        <div v-if="ticket" class="hd-detail-grid">
          <!-- Left: Description, Thread, Composer -->
          <div class="hd-stack">
            <ResourceSectionCard title="Customer Request">
              <p v-if="ticket.spec?.description" class="hd-description">
                {{ ticket.spec.description }}
              </p>
              <p v-else class="hd-muted">No initial description provided.</p>
              <div v-if="ticket.spec?.tags?.length" class="hd-tags" style="margin-top: 12px;">
                <span v-for="tag in ticket.spec.tags" :key="tag" class="hd-tag">{{ tag }}</span>
              </div>
            </ResourceSectionCard>

            <ResourceSectionCard
              title="Conversation Thread"
              :description="`${thread.length} message${thread.length === 1 ? '' : 's'} recorded`"
            >
              <div v-if="thread.length === 0" class="hd-empty">
                <p class="hd-empty__title">No replies yet</p>
                <p class="hd-empty__body">
                  Send a public reply to the customer or record an internal agent note below.
                </p>
              </div>
              <div v-else class="hd-thread">
                <article
                  v-for="msg in thread"
                  :key="msg.id"
                  class="hd-message"
                  :class="msg.visibility === 'internal' ? 'hd-message--internal' : 'hd-message--public'"
                >
                  <header class="hd-message__head">
                    <div class="hd-message__author">
                      <span>{{ msg.author }}</span>
                      <span
                        class="hd-visibility-pill"
                        :class="msg.visibility === 'internal' ? 'hd-visibility-pill--internal' : 'hd-visibility-pill--public'"
                      >
                        <Lock v-if="msg.visibility === 'internal'" :size="11" :stroke-width="2" aria-hidden="true" />
                        <Eye v-else :size="11" :stroke-width="2" aria-hidden="true" />
                        {{ msg.visibility === 'internal' ? 'Internal Note' : 'Public Reply' }}
                      </span>
                      <span v-if="msg.macroRef" class="hd-tag">
                        macro: {{ msg.macroRef }}
                      </span>
                    </div>
                    <ResourceTimestamp :value="msg.createdAt" label="Message sent" />
                  </header>
                  <p class="hd-message__body">{{ msg.body }}</p>
                </article>
              </div>
            </ResourceSectionCard>

            <ResourceSectionCard title="Reply Composer">
              <div
                class="hd-composer"
                :class="{ 'hd-composer--internal': visibility === 'internal' }"
              >
                <div class="hd-row hd-row--between">
                  <div class="hd-segmented" role="group" aria-label="Reply visibility">
                    <button
                      type="button"
                      class="hd-segmented__btn"
                      :class="{ 'is-active': visibility === 'public' }"
                      @click="visibility = 'public'"
                    >
                      <Eye :size="13" :stroke-width="1.75" aria-hidden="true" />
                      Public Reply
                    </button>
                    <button
                      type="button"
                      class="hd-segmented__btn"
                      :class="{ 'is-active is-active-internal': visibility === 'internal' }"
                      @click="visibility = 'internal'"
                    >
                      <Lock :size="13" :stroke-width="1.75" aria-hidden="true" />
                      Internal Note
                    </button>
                  </div>

                  <div style="min-width: 240px;">
                    <FormSelect
                      v-model="selectedMacroRef"
                      :options="macroOptions"
                      aria-label="Insert reply macro"
                      placeholder="Insert reply macro…"
                      size="sm"
                    />
                  </div>
                </div>

                <p v-if="selectedMacro && visibility === 'public'" class="hd-muted">
                  Applying macro <strong>{{ selectedMacro.spec?.title }}</strong>
                  <template v-if="selectedMacro.spec?.setStatus">
                    · transitions to {{ ticketStatusLabel(selectedMacro.spec.setStatus) }}
                  </template>
                  <template v-if="selectedMacro.spec?.tags?.length">
                    · adds tags {{ selectedMacro.spec.tags.join(', ') }}
                  </template>
                </p>

                <textarea
                  v-model="composerBody"
                  class="k-input hd-textarea"
                  :placeholder="
                    visibility === 'internal'
                      ? 'Write an internal note visible only to support agents…'
                      : 'Write a public reply to the customer…'
                  "
                  aria-label="Message body"
                />

                <div class="hd-row hd-row--between">
                  <span class="hd-muted">
                    {{
                      visibility === 'internal'
                        ? 'Hidden from the requester; does not affect first-response SLA.'
                        : 'Visible to the requester; counts toward first-response SLA.'
                    }}
                  </span>
                  <button
                    type="button"
                    class="k-btn k-btn--primary"
                    :disabled="sending || !composerBody.trim()"
                    @click="sendReply"
                  >
                    <Send :size="14" :stroke-width="1.75" aria-hidden="true" />
                    {{
                      sending
                        ? 'Sending…'
                        : visibility === 'internal'
                          ? 'Add Internal Note'
                          : 'Send Public Reply'
                    }}
                  </button>
                </div>
              </div>
            </ResourceSectionCard>
          </div>

          <!-- Right: Controls, SLA Facts, CSAT -->
          <div class="hd-stack">
            <ResourceSectionCard title="Triage & Routing">
              <div class="hd-stack">
                <div class="hd-field">
                  <span class="hd-field-label">Status</span>
                  <FormSelect
                    :model-value="ticket.spec?.status ?? 'open'"
                    :options="statusOptions"
                    aria-label="Ticket status"
                    :disabled="savingControl"
                    @update:model-value="handleStatusChange"
                  />
                  <div class="hd-row" style="margin-top: 4px;">
                    <button
                      v-if="ticket.spec?.status !== 'resolved'"
                      type="button"
                      class="k-btn k-btn--ghost"
                      :disabled="savingControl"
                      @click="handleStatusChange('resolved')"
                    >
                      <CheckCircle2 :size="13" :stroke-width="1.75" aria-hidden="true" />
                      Mark Resolved
                    </button>
                    <button
                      v-if="ticket.spec?.status === 'resolved' || ticket.spec?.status === 'closed'"
                      type="button"
                      class="k-btn k-btn--ghost"
                      :disabled="savingControl"
                      @click="handleStatusChange('open')"
                    >
                      Reopen
                    </button>
                  </div>
                </div>

                <div class="hd-field">
                  <span class="hd-field-label">Support Queue</span>
                  <FormSelect
                    :model-value="ticket.spec?.queueRef ?? ''"
                    :options="queueOptions"
                    aria-label="Support Queue"
                    :disabled="savingControl || queueOptions.length === 0"
                    @update:model-value="handleQueueChange"
                  />
                </div>

                <div class="hd-field">
                  <span class="hd-field-label">Priority</span>
                  <FormSelect
                    :model-value="ticket.spec?.priority ?? 'normal'"
                    :options="priorityOptions"
                    aria-label="Priority"
                    :disabled="savingControl"
                    @update:model-value="handlePriorityChange"
                  />
                </div>

                <div class="hd-field">
                  <span class="hd-field-label">Assignee</span>
                  <div class="hd-row">
                    <input
                      v-model="assigneeInput"
                      type="text"
                      class="k-input"
                      style="flex: 1; min-width: 0;"
                      placeholder="agent@company.io"
                      aria-label="Assignee"
                    >
                    <button
                      type="button"
                      class="k-btn k-btn--ghost"
                      :disabled="savingControl"
                      @click="saveAssignee"
                    >
                      Save
                    </button>
                  </div>
                </div>
              </div>
            </ResourceSectionCard>

            <ResourceSectionCard title="SLA & Requester">
              <dl class="hd-facts">
                <dt>Requester</dt>
                <dd>
                  <div>{{ ticket.spec?.requesterName || ticket.spec?.requesterEmail }}</div>
                  <div v-if="ticket.spec?.requesterName" class="hd-muted">
                    {{ ticket.spec.requesterEmail }}
                  </div>
                </dd>

                <dt>First Response</dt>
                <dd>
                  <template v-if="ticket.status?.firstResponseAt">
                    Responded <ResourceTimestamp :value="ticket.status.firstResponseAt" label="First response" />
                  </template>
                  <template v-else-if="ticket.status?.firstResponseDueAt">
                    {{ formatSLACountdown(ticket.status.firstResponseDueAt) }}
                  </template>
                  <template v-else>—</template>
                </dd>

                <dt>Resolution Target</dt>
                <dd>
                  <template v-if="ticket.status?.resolvedAt">
                    Resolved <ResourceTimestamp :value="ticket.status.resolvedAt" label="Resolved at" />
                  </template>
                  <template v-else-if="ticket.status?.resolutionDueAt">
                    {{ formatSLACountdown(ticket.status.resolutionDueAt) }}
                  </template>
                  <template v-else>—</template>
                </dd>

                <dt>Created</dt>
                <dd>
                  <ResourceTimestamp :value="ticket.metadata.creationTimestamp" label="Created" />
                </dd>

                <dt>Last Activity</dt>
                <dd>
                  <ResourceTimestamp :value="ticket.status?.lastMessageAt" label="Last message" />
                </dd>
              </dl>
            </ResourceSectionCard>

            <ResourceSectionCard title="CSAT Rating" description="Record customer satisfaction (1–5 stars).">
              <div class="hd-stack">
                <div class="hd-csat-stars" role="group" aria-label="CSAT rating 1 to 5">
                  <button
                    v-for="score in [1, 2, 3, 4, 5]"
                    :key="score"
                    type="button"
                    class="hd-star-btn"
                    :class="{ 'is-selected': csatScore >= score }"
                    :aria-label="`Rate ${score} out of 5`"
                    :aria-pressed="csatScore === score"
                    @click="csatScore = score"
                  >
                    <Star :size="15" :stroke-width="1.75" aria-hidden="true" />
                  </button>
                  <span v-if="csatScore > 0" class="hd-muted" style="margin-left: 6px;">
                    {{ csatScore }} / 5
                  </span>
                </div>
                <input
                  v-model="csatComment"
                  type="text"
                  class="k-input"
                  placeholder="Optional customer feedback…"
                  aria-label="CSAT comment"
                >
                <button
                  type="button"
                  class="k-btn k-btn--ghost"
                  :disabled="ratingBusy || csatScore < 1"
                  @click="submitCSAT"
                >
                  {{ ratingBusy ? 'Saving…' : 'Save Rating' }}
                </button>
              </div>
            </ResourceSectionCard>

            <TicketIntegrationsPanel
              v-if="ticketSummary"
              :api="api"
              :ctx="ctx"
              :ticket="ticketSummary"
              :integrations="integrations"
              :crm="crm"
              @updated="load(true)"
              @refresh="load(true)"
            />
          </div>
        </div>
      </div>
    </template>
  </ResourcePage>
</template>
