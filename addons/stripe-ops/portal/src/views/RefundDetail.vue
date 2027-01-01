<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Check, MessageSquare, ShieldAlert, Trash2, X } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  auditEventLabel,
  auditEventTone,
  effectiveMaxRefundCents,
  effectivePhase,
  formatCents,
  isWithinPolicyCap,
  reasonLabel,
  statusTone,
  type RefundAuditEvent,
  type RefundRequest,
  type StripeConnection,
} from '../addon'
import { errorMessage, type StripeOpsAPI } from '../api'
import { canAskAssistant, type AssistantEvent, type StripeOpsContext } from '../context'
import { askToDeleteRefund, removeRefund } from './remove'

const props = defineProps<{
  api: StripeOpsAPI
  ctx: StripeOpsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const rr = ref<RefundRequest | null>(null)
const conn = ref<StripeConnection | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const events = ref<RefundAuditEvent[]>([])
const eventsLoading = ref(false)
const eventsError = ref('')

const reviewNote = ref('')
const actionError = ref('')
const acting = ref(false)
const deleting = ref(false)

async function load() {
  loading.value = true
  try {
    const fetched = await props.api.refunds.get(props.name)
    rr.value = fetched
    error.value = null
    if (fetched.spec?.connectionRef) {
      try {
        conn.value = await props.api.connections.get(fetched.spec.connectionRef)
      } catch {
        conn.value = null
      }
    }
  } catch (e) {
    error.value = isKubeNotFound(e) ? `There is no RefundRequest ${props.name} in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadAuditEvents() {
  eventsLoading.value = true
  try {
    events.value = await props.api.refunds.auditEvents(props.name)
    eventsError.value = ''
  } catch (e) {
    eventsError.value = errorMessage(e)
  } finally {
    eventsLoading.value = false
  }
}

void load()
void loadAuditEvents()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.refunds.watchTarget(props.name)] }), () => {
  void load()
  void loadAuditEvents()
})

const phase = computed(() => (rr.value ? effectivePhase(rr.value) : ''))
const isPending = computed(() => phase.value === 'PendingApproval')
const maxCap = computed(() => effectiveMaxRefundCents(conn.value ?? undefined))
const withinCap = computed(() => (rr.value ? isWithinPolicyCap(rr.value, conn.value ?? undefined) : true))
const showAsk = computed(() => canAskAssistant(props.ctx))
const citedHere = computed(() => props.cited?.resource === 'refundrequests' && props.cited?.name === props.name)

watch(() => props.cited, event => {
  if (event?.resource === 'refundrequests' && event?.name === props.name) {
    void load()
    void loadAuditEvents()
  }
})

function askAssistant() {
  props.ctx.askAssistant?.(
    `Look up customer billing history for "${rr.value?.spec?.customerEmail}" on connection "${rr.value?.spec?.connectionRef}" and assess refund request "${props.name}" (${formatCents(rr.value?.spec?.amountCents)}, reason: ${rr.value?.spec?.reason}). Should a human approve or reject it?`,
  )
}

async function approve() {
  actionError.value = ''
  acting.value = true
  try {
    const res = await props.api.refunds.approveAndIssue(props.name, reviewNote.value.trim())
    reviewNote.value = ''
    toast('ok', `Issued refund ${res.stripeRefundID}.`)
    await Promise.all([load(), loadAuditEvents()])
  } catch (e) {
    actionError.value = errorMessage(e)
    await loadAuditEvents()
  } finally {
    acting.value = false
  }
}

async function reject() {
  actionError.value = ''
  acting.value = true
  try {
    await props.api.refunds.reject(props.name, reviewNote.value.trim() || 'Rejected by reviewer')
    reviewNote.value = ''
    toast('info', `Refund request ${props.name} rejected.`)
    await Promise.all([load(), loadAuditEvents()])
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    acting.value = false
  }
}

async function destroy() {
  if (!(await askToDeleteRefund(props.name))) return
  deleting.value = true
  try {
    await removeRefund(props.api, props.name, rr.value?.metadata.uid)
    props.go('refunds', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('refunds') ?? ''" @back="go('refunds', $event)">Refund Queue</ResourceBackLink>
  <ResourcePage
    :title="name"
    kind="RefundRequest"
    :loaded="loaded && !!rr"
    :loading="loading"
    :error="error"
    :stale="!!rr && !!error"
    retryable
    @retry="load"
  >
    <template v-if="phase" #status>
      <StatusBadge :status="phase" :tone="statusTone(phase)" />
    </template>
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!rr" @click="askAssistant">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !rr" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="so-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <template v-if="rr">
        <ResourceSectionCard title="Refund summary" description="Desired state stored in kcp and validated against the referenced StripeConnection policy cap.">
          <dl class="so-facts">
            <dt>Customer</dt>
            <dd>{{ rr.spec?.customerEmail }}</dd>
            <dt>Charge ID</dt>
            <dd class="so-mono">{{ rr.spec?.chargeID }}</dd>
            <dt>Amount</dt>
            <dd>
              <strong>{{ formatCents(rr.spec?.amountCents) }}</strong>
              ({{ rr.spec?.amountCents }} cents)
            </dd>
            <dt>Policy cap</dt>
            <dd>
              <StatusBadge :status="withinCap ? 'Within cap' : 'Over cap'" :tone="withinCap ? 'success' : 'danger'" />
              <span class="so-policy-note" style="margin-left: 8px;">Max {{ formatCents(maxCap) }} on {{ rr.spec?.connectionRef }}</span>
            </dd>
            <dt>Reason</dt>
            <dd>{{ reasonLabel(rr.spec?.reason) }}</dd>
            <dt>Notes</dt>
            <dd>{{ rr.spec?.notes || '—' }}</dd>
            <dt>Stripe Refund ID</dt>
            <dd class="so-mono">{{ rr.status?.stripeRefundID || '—' }}</dd>
            <dt>Reviewed by</dt>
            <dd>{{ rr.status?.reviewedBy || '—' }}</dd>
            <dt>Reviewed at</dt>
            <dd>
              <ResourceTimestamp v-if="rr.status?.reviewedAt" :value="rr.status.reviewedAt" label="Reviewed" />
              <span v-else>—</span>
            </dd>
            <dt>Last note / error</dt>
            <dd>{{ rr.status?.lastError || '—' }}</dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard
          v-if="isPending"
          title="Human review"
          description="Approving issues the refund via Stripe (or mock fixtures) and writes an immutable Postgres audit event."
        >
          <div class="so-inline-form">
            <InlineNotification
              v-if="!withinCap"
              tone="error"
              :message="`Amount (${formatCents(rr.spec?.amountCents)}) exceeds ${rr.spec?.connectionRef}'s policy cap of ${formatCents(maxCap)}. Approve & Issue will be rejected by policy.`"
            />
            <label class="so-field" for="review-note">
              <span class="so-field-label">Reviewer note</span>
              <textarea
                id="review-note"
                v-model="reviewNote"
                class="k-input"
                rows="2"
                maxlength="500"
                placeholder="Verified duplicate charge with customer support ticket…"
              />
            </label>
            <InlineNotification v-if="actionError" tone="error" :message="actionError" />
            <div class="so-btn-group">
              <button class="k-btn k-btn--primary" type="button" :disabled="acting" @click="approve">
                <Check :size="14" aria-hidden="true" />
                {{ acting ? 'Working…' : 'Approve & Issue' }}
              </button>
              <button class="k-btn k-btn--danger" type="button" :disabled="acting" @click="reject">
                <X :size="14" aria-hidden="true" />
                Reject
              </button>
              <span v-if="!withinCap" class="so-policy-note so-policy-note--over">
                <ShieldAlert :size="12" aria-hidden="true" /> Policy cap enforced server-side
              </span>
            </div>
          </div>
        </ResourceSectionCard>

        <ResourceSectionCard
          :title="`Audit timeline (${events.length})`"
          description="Workspace-scoped Postgres rows from refund_audit_events, cleaned up via finalizer on delete."
        >
          <template #actions>
            <button class="k-btn k-btn--ghost" type="button" :disabled="eventsLoading" @click="loadAuditEvents">
              {{ eventsLoading ? 'Refreshing…' : 'Refresh' }}
            </button>
          </template>

          <InlineNotification v-if="eventsError" tone="error" :message="eventsError" />
          <p v-else-if="events.length === 0 && !eventsLoading" class="so-field-hint">
            No audit events recorded yet. Events are written when reconciled, policy-blocked, approved, or rejected.
          </p>
          <ol v-else class="so-timeline">
            <li v-for="evt in events" :key="evt.id" class="so-timeline-item">
              <div class="so-timeline-head">
                <div class="so-btn-group">
                  <StatusBadge :status="auditEventLabel(evt.eventType)" :tone="auditEventTone(evt.eventType)" />
                  <span class="so-timeline-meta">by <strong>{{ evt.actor }}</strong></span>
                </div>
                <span class="so-timeline-meta">
                  <ResourceTimestamp :value="evt.createdAt" label="Recorded" />
                </span>
              </div>
              <p class="so-timeline-detail">{{ evt.detail }}</p>
            </li>
          </ol>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="rr.status?.conditions ?? []"
          :generation="rr.metadata.generation"
          :observed-generation="rr.status?.observedGeneration"
          empty-text="The add-on has not reconciled this RefundRequest yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
