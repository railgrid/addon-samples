<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Check, MessageSquare, Plus, ShieldAlert, X } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  effectiveMaxRefundCents,
  effectivePhase,
  formatCents,
  isWithinPolicyCap,
  reasonLabel,
  statusTone,
  type RefundPhase,
  type RefundRequest,
  type StripeConnection,
} from '../addon'
import { errorMessage, type StripeOpsAPI } from '../api'
import { canAskAssistant, type StripeOpsContext } from '../context'
import { routePath } from '../routes'
import { askToDeleteRefund, removeRefund } from './remove'

const props = defineProps<{
  api: StripeOpsAPI
  ctx: StripeOpsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items: refundItems, synced: refundsSynced, error: refundsError } = useWatchedCollection<RefundRequest>(
  () => ({ fetch: props.ctx.fetch, target: props.api.refunds.watchTarget() }),
)
const { items: connItems } = useWatchedCollection<StripeConnection>(
  () => ({ fetch: props.ctx.fetch, target: props.api.connections.watchTarget() }),
)

const connectionsByName = computed(() => {
  const map = new Map<string, StripeConnection>()
  for (const conn of connItems.value) map.set(conn.metadata.name, conn)
  return map
})

const phaseFilter = ref<'all' | RefundPhase>('all')
const busyAction = ref<Record<string, boolean>>({})
const actionError = ref('')

const pendingRefunds = computed(() =>
  refundItems.value.filter(r => !r.metadata.deletionTimestamp && effectivePhase(r) === 'PendingApproval'),
)
const issuedRefunds = computed(() => refundItems.value.filter(r => effectivePhase(r) === 'Issued'))
const closedOtherCount = computed(
  () => refundItems.value.filter(r => ['Rejected', 'Failed'].includes(effectivePhase(r))).length,
)

const filteredRefunds = computed(() => {
  if (phaseFilter.value === 'all') return refundItems.value
  return refundItems.value.filter(r => effectivePhase(r) === phaseFilter.value)
})

const columns = [
  { key: 'name', label: 'Request', primary: true },
  { key: 'customer', label: 'Customer' },
  { key: 'amount', label: 'Amount' },
  { key: 'policy', label: 'Policy Cap' },
  { key: 'phase', label: 'Phase' },
  { key: 'refundID', label: 'Stripe Refund' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() =>
  filteredRefunds.value.map(rr => {
    const conn = connectionsByName.value.get(rr.spec?.connectionRef ?? '')
    const cap = effectiveMaxRefundCents(conn)
    const within = isWithinPolicyCap(rr, conn)
    const phase = rr.metadata.deletionTimestamp ? 'Deleting' : effectivePhase(rr)
    return {
      name: rr.metadata.name,
      uid: rr.metadata.uid,
      customer: rr.spec?.customerEmail ?? '',
      amount: formatCents(rr.spec?.amountCents),
      policy: within ? `Within cap (≤ ${formatCents(cap)})` : `Over cap (> ${formatCents(cap)})`,
      policyStatus: within ? 'Within cap' : 'Over cap',
      phase,
      refundID: rr.status?.stripeRefundID ?? '—',
      actions: '',
    }
  }),
)

const detailPath = (name: unknown) => routePath({ page: 'refund-detail', name: String(name) })
const showAsk = computed(() => canAskAssistant(props.ctx))

function askAssistant() {
  props.ctx.askAssistant?.(
    `Summarize the Stripe refund queue in this workspace (${pendingRefunds.value.length} pending approval, ${issuedRefunds.value.length} issued). Highlight any duplicate charges or requests exceeding connection policy caps.`,
  )
}

async function approve(rr: RefundRequest) {
  const name = rr.metadata.name
  const conn = connectionsByName.value.get(rr.spec?.connectionRef ?? '')
  const cap = effectiveMaxRefundCents(conn)
  const confirmed = await confirmDialog({
    title: `Approve & issue ${formatCents(rr.spec?.amountCents)} refund?`,
    message: `Issue refund for ${rr.spec?.customerEmail} (${rr.spec?.chargeID}) via ${rr.spec?.connectionRef}. Policy cap: ${formatCents(cap)}.`,
    confirmLabel: 'Approve & Issue',
  })
  if (!confirmed) return
  actionError.value = ''
  busyAction.value = { ...busyAction.value, [name]: true }
  try {
    const res = await props.api.refunds.approveAndIssue(name, 'Approved from Refund Queue')
    toast('ok', `Issued refund ${res.stripeRefundID}.`)
  } catch (e) {
    actionError.value = `Could not approve ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...busyAction.value }
    delete next[name]
    busyAction.value = next
  }
}

async function reject(rr: RefundRequest) {
  const name = rr.metadata.name
  const confirmed = await confirmDialog({
    title: `Reject refund request "${name}"?`,
    message: `Mark ${formatCents(rr.spec?.amountCents)} refund for ${rr.spec?.customerEmail} as Rejected and record an audit event in Postgres.`,
    confirmLabel: 'Reject',
    danger: true,
  })
  if (!confirmed) return
  actionError.value = ''
  busyAction.value = { ...busyAction.value, [name]: true }
  try {
    await props.api.refunds.reject(name, 'Rejected from Refund Queue')
    toast('info', `Refund request ${name} rejected.`)
  } catch (e) {
    actionError.value = `Could not reject ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...busyAction.value }
    delete next[name]
    busyAction.value = next
  }
}

async function removeRow(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDeleteRefund(name))) return
  actionError.value = ''
  busyAction.value = { ...busyAction.value, [name]: true }
  try {
    await removeRefund(props.api, name, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    actionError.value = `Could not delete ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...busyAction.value }
    delete next[name]
    busyAction.value = next
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Refund Queue"
    subtitle="Human-approved Stripe refunds with connection policy caps and Postgres audit timelines. Agents can draft requests via MCP but cannot issue refunds."
    :loaded="refundsSynced"
    :error="refundsError || null"
    :stale="refundsSynced && !!refundsError"
  >
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="askAssistant">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <a class="k-btn k-btn--ghost" :href="href('connections')" @click="go('connections', $event)">
        Connections &amp; Lookup
      </a>
      <a class="k-btn k-btn--primary" :href="href('refunds/new')" @click="go('refunds/new', $event)">
        <Plus :size="14" aria-hidden="true" /> New refund request
      </a>
    </template>

    <div class="so-sections">
      <div class="so-kpi-grid">
        <div class="so-kpi-card">
          <span class="k-eyebrow">Pending approval</span>
          <span class="k-kpi">{{ pendingRefunds.length }}</span>
          <span class="so-kpi-sub">Awaiting human review</span>
        </div>
        <div class="so-kpi-card">
          <span class="k-eyebrow">Issued</span>
          <span class="k-kpi">{{ issuedRefunds.length }}</span>
          <span class="so-kpi-sub">Completed refunds</span>
        </div>
        <div class="so-kpi-card">
          <span class="k-eyebrow">Rejected / Failed</span>
          <span class="k-kpi">{{ closedOtherCount }}</span>
          <span class="so-kpi-sub">Closed without issuing</span>
        </div>
        <div class="so-kpi-card">
          <span class="k-eyebrow">Connections</span>
          <span class="k-kpi">{{ connItems.length }}</span>
          <span class="so-kpi-sub">Mock or live Stripe</span>
        </div>
      </div>

      <InlineNotification
        v-if="actionError"
        tone="error"
        :message="actionError"
        dismissible
        @dismiss="actionError = ''"
      />

      <ResourceSectionCard
        v-if="pendingRefunds.length > 0"
        title="Pending approvals"
        description="Review each refund against its connection's maxRefundCents policy cap before approving or rejecting."
      >
        <div class="so-pending-grid">
          <article v-for="rr in pendingRefunds" :key="rr.metadata.name" class="so-approval-card">
            <div class="so-approval-card__head">
              <div>
                <h3 class="so-approval-card__title">
                  <a class="k-btn k-btn--text" :href="href(detailPath(rr.metadata.name))" @click="go(detailPath(rr.metadata.name), $event)">
                    {{ rr.metadata.name }}
                  </a>
                </h3>
                <div class="so-approval-card__meta">
                  <span>{{ rr.spec?.customerEmail }}</span>
                  <span class="so-mono">{{ rr.spec?.chargeID }}</span>
                </div>
              </div>
              <StatusBadge
                :status="isWithinPolicyCap(rr, connectionsByName.get(rr.spec?.connectionRef ?? '')) ? 'Within cap' : 'Over cap'"
                :tone="isWithinPolicyCap(rr, connectionsByName.get(rr.spec?.connectionRef ?? '')) ? 'success' : 'danger'"
              />
            </div>

            <div class="so-approval-card__amount">
              {{ formatCents(rr.spec?.amountCents) }}
            </div>

            <div class="so-approval-card__meta">
              <span class="k-badge">{{ reasonLabel(rr.spec?.reason) }}</span>
              <span>Connection: <strong>{{ rr.spec?.connectionRef }}</strong></span>
              <span
                class="so-policy-note"
                :class="{ 'so-policy-note--over': !isWithinPolicyCap(rr, connectionsByName.get(rr.spec?.connectionRef ?? '')) }"
              >
                <ShieldAlert v-if="!isWithinPolicyCap(rr, connectionsByName.get(rr.spec?.connectionRef ?? ''))" :size="12" aria-hidden="true" />
                Cap: {{ formatCents(effectiveMaxRefundCents(connectionsByName.get(rr.spec?.connectionRef ?? ''))) }}
              </span>
            </div>

            <p v-if="rr.spec?.notes" class="so-approval-card__notes">{{ rr.spec.notes }}</p>

            <div class="so-approval-card__actions">
              <div class="so-btn-group">
                <button
                  class="k-btn k-btn--primary"
                  type="button"
                  :disabled="!!busyAction[rr.metadata.name] || !isWithinPolicyCap(rr, connectionsByName.get(rr.spec?.connectionRef ?? ''))"
                  @click="approve(rr)"
                >
                  <Check :size="14" aria-hidden="true" />
                  Approve &amp; Issue
                </button>
                <button
                  class="k-btn k-btn--danger"
                  type="button"
                  :disabled="!!busyAction[rr.metadata.name]"
                  @click="reject(rr)"
                >
                  <X :size="14" aria-hidden="true" />
                  Reject
                </button>
              </div>
              <a class="k-btn k-btn--ghost" :href="href(detailPath(rr.metadata.name))" @click="go(detailPath(rr.metadata.name), $event)">
                Details &amp; Audit
              </a>
            </div>
          </article>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard title="All refund requests" description="Filter by lifecycle phase or open a row to inspect its Postgres audit timeline.">
        <template #actions>
          <div class="so-chip-row" role="group" aria-label="Filter by phase">
            <button
              v-for="opt in [
                { id: 'all', label: 'All' },
                { id: 'PendingApproval', label: 'Pending' },
                { id: 'Issued', label: 'Issued' },
                { id: 'Rejected', label: 'Rejected' },
                { id: 'Failed', label: 'Failed' },
              ] as const"
              :key="opt.id"
              type="button"
              class="so-chip"
              :class="{ 'so-chip--active': phaseFilter === opt.id }"
              @click="phaseFilter = opt.id"
            >
              {{ opt.label }}
            </button>
          </div>
        </template>

        <ResourceTable
          :columns="columns"
          :rows="rows"
          aria-label="Refund requests"
          row-key="name"
          searchable
          search-placeholder="Search refund requests…"
          :loaded="refundsSynced"
          empty-text="No refund requests yet. Create a demo connection, look up a customer charge, or draft one manually."
          :row-aria-label="(row) => `Open refund request ${String(row.name)}`"
          @row-click="(row) => go(detailPath(row.name))"
        >
          <template #name="{ value }">
            <a class="k-btn k-btn--ghost k-table-resource-link" :href="href(detailPath(value))" @click.stop="go(detailPath(value), $event)">
              {{ value }}
            </a>
          </template>
          <template #policy="{ row }">
            <StatusBadge :status="String(row.policyStatus)" :tone="statusTone(String(row.policyStatus))" />
          </template>
          <template #phase="{ row }">
            <StatusBadge :status="String(row.phase)" :tone="statusTone(String(row.phase))" />
          </template>
          <template #refundID="{ value }">
            <span class="so-mono">{{ value }}</span>
          </template>
          <template #actions="{ row }">
            <div class="so-row-actions">
              <ResourceTableDeleteButton
                :label="`Delete refund request ${String(row.name)}`"
                :busy-label="`Deleting refund request ${String(row.name)}…`"
                :busy="!!busyAction[String(row.name)]"
                :disabled="!!busyAction[String(row.name)]"
                @click="removeRow(row)"
              />
            </div>
          </template>
        </ResourceTable>
      </ResourceSectionCard>
    </div>
  </ResourcePage>
</template>
