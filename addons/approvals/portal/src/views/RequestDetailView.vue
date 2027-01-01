<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { useToast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  Ban,
  Bot,
  Check,
  CheckCircle2,
  Clock,
  Download,
  FileSignature,
  FileText,
  Flame,
  GitPullRequest,
  Receipt,
  Search,
  ShieldAlert,
  Trash2,
  Workflow,
  XCircle,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ANNOTATION_AUDIT_DOC,
  ANNOTATION_AUDIT_DOC_LIBRARY,
  ANNOTATION_FACTORY_PIPELINE,
  ANNOTATION_FACTORY_WORKITEM,
  formatCategory,
  formatCents,
  formatPriorityLabel,
  formatSLA,
  formatStateLabel,
  pluralize,
  priorityTone,
  stateTone,
  type ApprovalPolicy,
  type ApprovalRequest,
  type Decision,
  type IntegrationsResponse,
  type PolicyStage,
} from '../addon'
import { errorMessage, type ApprovalsAPI } from '../api'
import CreateFollowupModal from '../components/CreateFollowupModal.vue'
import GovernanceCopilotDrawer from '../components/GovernanceCopilotDrawer.vue'
import PublishAuditModal from '../components/PublishAuditModal.vue'
import type { ApprovalsContext, AssistantEvent } from '../context'
import { buildAuditCsv, triggerTextDownload } from '../lib/csv'
import {
  correlateRequestContext,
  probeCompanionDirectory,
  type CompanionDirectory,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: ApprovalsAPI
  ctx: ApprovalsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const { toast } = useToast({ scope: 'approvals' })
const request = ref<ApprovalRequest | null>(null)
const policy = ref<ApprovalPolicy | null>(null)
const decisions = ref<Decision[]>([])
const platformIntegrations = ref<IntegrationsResponse | null>(null)
const companionDir = ref<CompanionDirectory | null>(null)
const auditSearch = ref('')
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleting = ref(false)

const showPublishModal = ref(false)
const showFollowupModal = ref(false)
const showCopilot = ref(false)

type ModalAction = 'approve' | 'reject' | 'escalate' | 'cancel' | null
const activeAction = ref<ModalAction>(null)
const actionActor = ref('')
const actionComment = ref('')
const actionError = ref<string | null>(null)
const submittingAction = ref(false)

function publishViewState() {
  if (!props.ctx.viewStateSkillTags || typeof props.ctx.publishViewState !== 'function') return
  props.ctx.publishViewState({
    page: 'request-detail',
    mode: 'request-detail',
    request: props.name,
    skillTags: ['approvals', 'governance'],
  } as Parameters<NonNullable<ApprovalsContext['publishViewState']>>[0])
}

onMounted(() => publishViewState())
onBeforeUnmount(() => {
  if (typeof props.ctx.publishViewState === 'function') {
    props.ctx.publishViewState(null)
  }
})

async function loadIntegrations() {
  const [platform, companions] = await Promise.all([
    props.api.integrations().catch(() => null),
    probeCompanionDirectory(props.ctx).catch(() => null),
  ])
  platformIntegrations.value = platform
  companionDir.value = companions
}

async function loadAuditOnly() {
  try {
    const auditRes = await props.api.audit({
      request: props.name,
      q: auditSearch.value.trim() || undefined,
      limit: 200,
    })
    decisions.value = auditRes.decisions ?? []
  } catch (e) {
    toast('error', `Audit search failed: ${errorMessage(e)}`)
  }
}

async function load() {
  loading.value = true
  try {
    const req = await props.api.getRequest(props.name)
    request.value = req
    const [pol, auditRes] = await Promise.all([
      req.spec?.policyRef
        ? props.api.getPolicy(req.spec.policyRef).catch(() => null)
        : Promise.resolve(null),
      props.api.audit({
        request: props.name,
        q: auditSearch.value.trim() || undefined,
        limit: 200,
      }),
    ])
    policy.value = pol
    decisions.value = auditRes.decisions ?? []
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `ApprovalRequest "${props.name}" was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
void loadIntegrations()

useWatchRefresh(
  () => ({
    fetch: props.ctx.fetch,
    targets: [props.api.watchRequests(props.name)],
  }),
  load,
)

let auditTimer: ReturnType<typeof setTimeout> | null = null
watch(auditSearch, () => {
  if (auditTimer) clearTimeout(auditTimer)
  auditTimer = setTimeout(() => void loadAuditOnly(), 180)
})

const citedHere = computed(() => props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.name === props.name) void load()
})

const state = computed(() => request.value?.spec?.state ?? 'pending')
const isPending = computed(() => state.value === 'pending')
const sla = computed(() => formatSLA(state.value, request.value?.spec?.dueAt))

const publishedDoc = computed(() => request.value?.metadata.annotations?.[ANNOTATION_AUDIT_DOC] ?? '')
const publishedLibrary = computed(() => request.value?.metadata.annotations?.[ANNOTATION_AUDIT_DOC_LIBRARY] ?? 'default')
const followupWorkItem = computed(() => request.value?.metadata.annotations?.[ANNOTATION_FACTORY_WORKITEM] ?? '')
const followupPipeline = computed(() => request.value?.metadata.annotations?.[ANNOTATION_FACTORY_PIPELINE] ?? '')

const correlated = computed(() =>
  correlateRequestContext(request.value, companionDir.value, platformIntegrations.value?.code.pullRequests ?? []),
)
const hasCorrelated = computed(() =>
  correlated.value.expenses.length > 0 ||
  correlated.value.contracts.length > 0 ||
  correlated.value.vendors.length > 0 ||
  correlated.value.pullRequests.length > 0,
)

interface StepView {
  index: number
  stage: PolicyStage
  approvals: number
  required: number
  approvedBy: string[]
  rejected: boolean
  status: 'done' | 'active' | 'rejected' | 'pending'
}

const steps = computed<StepView[]>(() => {
  const stages = policy.value?.spec?.stages ?? []
  const currentIdx = request.value?.spec?.currentStageIndex ?? 0
  return stages.map((stage, idx) => {
    const seen = new Set<string>()
    const approvedBy: string[] = []
    let rejected = false
    for (const d of decisions.value) {
      if (d.stageKey !== stage.key) continue
      if (d.decision === 'rejected') rejected = true
      if (d.decision === 'approved') {
        const key = d.actor.trim().toLowerCase()
        if (key && !seen.has(key)) {
          seen.add(key)
          approvedBy.push(d.actor)
        }
      }
    }
    const required = Math.max(stage.quorum || 1, 1)
    let status: StepView['status'] = 'pending'
    if (rejected) {
      status = 'rejected'
    } else if (state.value === 'approved' || idx < currentIdx || approvedBy.length >= required) {
      status = 'done'
    } else if (isPending.value && idx === currentIdx) {
      status = 'active'
    }
    return { index: idx, stage, approvals: approvedBy.length, required, approvedBy, rejected, status }
  })
})

function openActionModal(action: Exclude<ModalAction, null>) {
  actionError.value = null
  actionComment.value = ''
  actionActor.value = props.ctx.user?.email || props.ctx.user?.displayName || ''
  activeAction.value = action
}

const actionModalTitle = computed(() => {
  switch (activeAction.value) {
    case 'approve': return 'Approve Current Stage'
    case 'reject': return 'Reject Request'
    case 'escalate': return 'Escalate Request'
    case 'cancel': return 'Cancel Request'
    default: return ''
  }
})

async function submitAction() {
  if (!activeAction.value) return
  actionError.value = null
  const comment = actionComment.value.trim()
  const actor = actionActor.value.trim() || undefined

  if (activeAction.value === 'reject' && !comment) {
    actionError.value = 'A rejection reason comment is required.'
    return
  }

  submittingAction.value = true
  try {
    if (activeAction.value === 'approve') {
      const res = await props.api.approve(props.name, { actor, comment })
      if (res.completed) toast('ok', 'Final quorum reached. Request approved.')
      else if (res.advanced) toast('ok', 'Stage quorum reached. Advanced to next stage.')
      else toast('ok', 'Approval vote recorded.')
    } else if (activeAction.value === 'reject') {
      await props.api.reject(props.name, { actor, comment })
      toast('info', 'Request rejected and recorded in audit trail.')
    } else if (activeAction.value === 'escalate') {
      await props.api.escalate(props.name, { actor, comment })
      toast('info', 'Request escalated to urgent priority.')
    } else if (activeAction.value === 'cancel') {
      await props.api.cancel(props.name, { actor, comment })
      toast('info', 'Request cancelled.')
    }
    activeAction.value = null
    await load()
  } catch (e) {
    actionError.value = errorMessage(e)
  } finally {
    submittingAction.value = false
  }
}

async function destroy() {
  const ok = await confirmDialog({
    title: `Delete ${props.name}?`,
    message: 'This permanently deletes the ApprovalRequest and removes its decision audit trail rows from PostgreSQL.',
    confirmLabel: 'Delete request',
    danger: true,
  })
  if (!ok) return
  deleting.value = true
  try {
    await props.api.deleteRequest(props.name, request.value?.metadata.uid)
    toast('ok', `Deleted ${props.name}.`)
    props.go('inbox', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}

function exportAuditCsv() {
  const csv = buildAuditCsv(decisions.value)
  triggerTextDownload(`${props.name}-audit-trail.csv`, csv, 'text/csv;charset=utf-8')
  toast('ok', `Exported ${pluralize(decisions.value.length, 'decision')} to CSV.`)
}

function onAuditPublished(docName: string) {
  toast('ok', `Published audit doc ${docName} to Worksuite.`)
  void load()
}

function onFollowupCreated(wiName: string) {
  toast('ok', `Created Draft WorkItem ${wiName} in Factory.`)
  void load()
}

function decisionPillClass(decision: string): string {
  switch (decision) {
    case 'approved': return 'ap-pill--success'
    case 'rejected': return 'ap-pill--danger'
    case 'escalated': return 'ap-pill--warning'
    default: return ''
  }
}

function policyHref(policyName: string): string | undefined {
  return props.href(routePath({ page: 'policies', focusName: policyName }))
}
</script>

<template>
  <ResourceBackLink :href="href('inbox') ?? ''" @back="go('inbox', $event)">Approvals Inbox</ResourceBackLink>
  <ResourcePage
    :title="request?.spec?.title || name"
    kind="ApprovalRequest"
    :loaded="loaded && !!request"
    :loading="loading"
    :error="error"
    :stale="!!request && !!error"
    retryable
    @retry="load"
  >
    <template v-if="request" #status>
      <StatusBadge :status="formatStateLabel(state)" :tone="stateTone(state)" />
    </template>
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!request" @click="showPublishModal = true">
        <FileText :size="14" aria-hidden="true" />
        Publish Audit
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!request" @click="showFollowupModal = true">
        <Workflow :size="14" aria-hidden="true" />
        Draft Follow-up
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!request" @click="showCopilot = true">
        <Bot :size="14" aria-hidden="true" />
        Copilot
      </button>
      <button
        class="k-btn k-btn--danger"
        type="button"
        aria-label="Delete request"
        :disabled="deleting || !request"
        @click="destroy"
      >
        <Trash2 :size="14" aria-hidden="true" />
      </button>
    </template>

    <div v-if="request" class="ap-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <!-- SLA Banner -->
      <div v-if="isPending && sla.breached" class="ap-notice ap-notice--danger">
        <AlertTriangle :size="15" aria-hidden="true" />
        <span><strong>SLA {{ sla.label }}.</strong> This request exceeded its policy deadline and requires immediate review.</span>
      </div>
      <div
        v-else-if="isPending && request.spec?.dueAt"
        class="ap-notice"
        :class="sla.tone === 'warning' ? 'ap-notice--warning' : ''"
      >
        <Clock :size="15" aria-hidden="true" />
        <span><strong>SLA {{ sla.label }}</strong> · Deadline <ResourceTimestamp :value="request.spec.dueAt" label="SLA deadline" /></span>
      </div>
      <div v-else-if="state === 'approved'" class="ap-notice ap-notice--success">
        <CheckCircle2 :size="15" aria-hidden="true" />
        <span><strong>Approved.</strong> All policy stages reached quorum.</span>
      </div>

      <!-- Connected artifacts bar when published/created -->
      <div v-if="publishedDoc || followupWorkItem" class="ap-artifact-strip">
        <span v-if="publishedDoc" class="ap-pill ap-pill--sky">
          <FileText :size="12" aria-hidden="true" />
          Worksuite Audit: <code>{{ publishedDoc }}</code> ({{ publishedLibrary }})
        </span>
        <span v-if="followupWorkItem" class="ap-pill ap-pill--accent">
          <Workflow :size="12" aria-hidden="true" />
          Factory Draft: <code>{{ followupWorkItem }}</code><template v-if="followupPipeline"> · {{ followupPipeline }}</template>
        </span>
      </div>

      <!-- Visual Multi-Stage Approval Chain Stepper -->
      <section class="ap-card">
        <div class="ap-card-header">
          <div class="ap-card-title-group">
            <h2 class="ap-card-title">Multi-Stage Approval Chain</h2>
            <p class="ap-card-desc">
              Policy:
              <a
                v-if="request.spec?.policyRef"
                class="ap-req-link"
                :href="policyHref(request.spec.policyRef)"
                @click.prevent="go(routePath({ page: 'policies', focusName: request.spec!.policyRef }))"
              >
                {{ policy?.spec?.displayName || request.spec.policyRef }}
              </a>
            </p>
          </div>
          <div class="ap-card-actions">
            <span class="ap-pill" :class="request.status?.escalated ? 'ap-pill--danger' : ''">
              {{ request.status?.escalated ? 'Escalated' : pluralize(steps.length, 'stage') }}
            </span>
          </div>
        </div>

        <div class="ap-card-body">
          <div v-if="steps.length === 0" class="ap-notice ap-notice--warning">
            <AlertTriangle :size="14" aria-hidden="true" />
            <span>Referenced policy "{{ request.spec?.policyRef }}" could not be loaded.</span>
          </div>
          <ol v-else class="ap-chain" aria-label="Approval stages">
            <li
              v-for="(step, idx) in steps"
              :key="step.stage.key"
              class="ap-chain-node"
              :class="`ap-chain-node--${step.status}`"
            >
              <div class="ap-chain-rail">
                <span class="ap-chain-dot" aria-hidden="true">
                  <Check v-if="step.status === 'done'" :size="13" />
                  <XCircle v-else-if="step.status === 'rejected'" :size="13" />
                  <span v-else>{{ idx + 1 }}</span>
                </span>
                <span v-if="idx < steps.length - 1" class="ap-chain-line" aria-hidden="true" />
              </div>

              <div class="ap-chain-card">
                <div class="ap-step-head">
                  <span class="ap-step-label">{{ step.stage.label }}</span>
                  <span
                    class="ap-pill"
                    :class="{
                      'ap-pill--success': step.status === 'done',
                      'ap-pill--accent': step.status === 'active',
                      'ap-pill--danger': step.status === 'rejected',
                    }"
                  >
                    {{ step.approvals }}/{{ step.required }}
                    {{ step.status === 'done' ? 'Done' : step.status === 'active' ? 'Active' : step.status === 'rejected' ? 'Rejected' : 'Pending' }}
                  </span>
                </div>
                <div class="ap-chain-progress" aria-hidden="true">
                  <div
                    class="ap-chain-progress__fill"
                    :style="{ width: `${Math.min(100, Math.round((step.approvals / step.required) * 100))}%` }"
                  />
                </div>
                <div class="ap-step-approvers">
                  <span
                    v-for="approver in step.stage.approvers"
                    :key="approver"
                    class="ap-pill"
                    :class="{ 'ap-pill--success': step.approvedBy.some(a => a.toLowerCase() === approver.toLowerCase()) }"
                  >
                    <Check v-if="step.approvedBy.some(a => a.toLowerCase() === approver.toLowerCase())" :size="10" aria-hidden="true" />
                    {{ approver }}
                  </span>
                </div>
              </div>
            </li>
          </ol>
        </div>

        <div v-if="isPending" class="ap-action-bar">
          <div class="ap-action-group">
            <button class="k-btn k-btn--primary" type="button" @click="openActionModal('approve')">
              <CheckCircle2 :size="14" aria-hidden="true" />
              Approve
            </button>
            <button class="k-btn k-btn--danger" type="button" @click="openActionModal('reject')">
              <XCircle :size="14" aria-hidden="true" />
              Reject
            </button>
            <button class="k-btn k-btn--ghost" type="button" @click="openActionModal('escalate')">
              <Flame :size="14" aria-hidden="true" />
              Escalate
            </button>
          </div>
          <button class="k-btn k-btn--text" type="button" @click="openActionModal('cancel')">
            <Ban :size="14" aria-hidden="true" />
            Cancel request
          </button>
        </div>
      </section>

      <!-- Metadata & Justification -->
      <div class="ap-detail-grid">
        <section class="ap-card">
          <div class="ap-card-header">
            <div class="ap-card-title-group">
              <h2 class="ap-card-title">Request Details</h2>
            </div>
            <span class="ap-pill ap-pill--accent">{{ formatCategory(request.spec?.category) }}</span>
          </div>
          <div class="ap-card-body">
            <dl class="ap-facts">
              <dt>Object Name</dt><dd><code>{{ request.metadata.name }}</code></dd>
              <dt>Requester</dt><dd>{{ request.spec?.requester || '—' }}</dd>
              <dt>Team</dt><dd>{{ request.spec?.team || '—' }}</dd>
              <dt>Amount</dt>
              <dd>{{ (request.spec?.amountCents ?? 0) > 0 ? formatCents(request.spec!.amountCents!, request.spec?.currency) : '—' }}</dd>
              <dt>Priority</dt>
              <dd>
                <span class="ap-pill" :class="request.spec?.priority === 'urgent' || request.spec?.priority === 'high' ? `ap-pill--${priorityTone(request.spec?.priority)}` : ''">
                  {{ formatPriorityLabel(request.spec?.priority) }}
                </span>
              </dd>
              <dt>Submitted</dt>
              <dd>
                <ResourceTimestamp v-if="request.spec?.submittedAt" :value="request.spec.submittedAt" label="Submitted" />
                <span v-else>—</span>
              </dd>
              <dt>Due</dt>
              <dd>
                <ResourceTimestamp v-if="request.spec?.dueAt" :value="request.spec.dueAt" label="Due" />
                <span v-else>—</span>
              </dd>
              <dt v-if="request.spec?.resolvedAt">Resolved</dt>
              <dd v-if="request.spec?.resolvedAt">
                <ResourceTimestamp :value="request.spec.resolvedAt" label="Resolved" />
              </dd>
            </dl>
          </div>
        </section>

        <section class="ap-card">
          <div class="ap-card-header">
            <div class="ap-card-title-group">
              <h2 class="ap-card-title">Description &amp; Justification</h2>
            </div>
          </div>
          <div class="ap-card-body ap-sections">
            <div v-if="request.spec?.description">
              <div class="ap-field-label">Description</div>
              <p class="ap-justification">{{ request.spec.description }}</p>
            </div>
            <div>
              <div class="ap-field-label">Justification</div>
              <p class="ap-justification">{{ request.spec?.justification || 'No justification provided.' }}</p>
            </div>
          </div>
        </section>
      </div>

      <!-- Correlated Cross-Addon Context -->
      <section v-if="hasCorrelated" class="ap-card">
        <div class="ap-card-header">
          <div class="ap-card-title-group">
            <h2 class="ap-card-title">Related Workspace Context</h2>
            <p class="ap-card-desc">Automatically correlated from Expenses, Contracts, Vendors, and Code.</p>
          </div>
        </div>
        <div class="ap-card-body ap-corr-grid">
          <div v-for="exp in correlated.expenses" :key="`exp-${exp.name}`" class="ap-corr-item">
            <div class="ap-corr-item__head">
              <span class="ap-pill ap-pill--sky"><Receipt :size="11" aria-hidden="true" /> Expense</span>
              <span class="ap-pill">{{ exp.state || 'draft' }}</span>
            </div>
            <div class="ap-corr-item__title">{{ exp.title }}</div>
            <div class="ap-corr-item__sub">
              {{ exp.employeeEmail || exp.name }}
              <template v-if="exp.totalCents"> · {{ formatCents(exp.totalCents, exp.currency) }}</template>
            </div>
          </div>

          <div v-for="ctr in correlated.contracts" :key="`ctr-${ctr.name}`" class="ap-corr-item">
            <div class="ap-corr-item__head">
              <span class="ap-pill ap-pill--accent"><FileSignature :size="11" aria-hidden="true" /> Contract</span>
              <span class="ap-pill">{{ ctr.state || 'active' }}</span>
            </div>
            <div class="ap-corr-item__title">{{ ctr.title }}</div>
            <div class="ap-corr-item__sub">{{ ctr.counterparty || ctr.name }}<template v-if="ctr.renewalRisk && ctr.renewalRisk !== 'none'"> · {{ ctr.renewalRisk }} renewal</template></div>
          </div>

          <div v-for="vnd in correlated.vendors" :key="`vnd-${vnd.name}`" class="ap-corr-item">
            <div class="ap-corr-item__head">
              <span class="ap-pill ap-pill--warning"><ShieldAlert :size="11" aria-hidden="true" /> Vendor</span>
              <span class="ap-pill">{{ vnd.riskTier || 'medium' }} risk</span>
            </div>
            <div class="ap-corr-item__title">{{ vnd.displayName }}</div>
            <div class="ap-corr-item__sub">
              {{ vnd.dpaSigned ? 'DPA signed' : 'No DPA' }} · {{ vnd.ssoEnabled ? 'SSO' : 'No SSO' }}
              <template v-if="vnd.annualSpendCents"> · {{ formatCents(vnd.annualSpendCents, 'USD') }}/yr</template>
            </div>
          </div>

          <div v-for="pr in correlated.pullRequests" :key="`pr-${pr.name}`" class="ap-corr-item">
            <div class="ap-corr-item__head">
              <span class="ap-pill"><GitPullRequest :size="11" aria-hidden="true" /> Pull Request</span>
              <span class="ap-pill">{{ pr.state || 'open' }}</span>
            </div>
            <div class="ap-corr-item__title">{{ pr.title || pr.name }}</div>
            <div class="ap-corr-item__sub">{{ pr.repositoryRef }}<template v-if="pr.author"> · {{ pr.author }}</template></div>
          </div>
        </div>
      </section>

      <!-- Immutable Decision Audit Trail -->
      <section class="ap-card">
        <div class="ap-card-header">
          <div class="ap-card-title-group">
            <h2 class="ap-card-title">Immutable Decision Audit Trail</h2>
            <p class="ap-card-desc">Stored in PostgreSQL with workspace-scoped forced row-level security.</p>
          </div>
          <div class="ap-card-actions">
            <span class="ap-pill">{{ pluralize(decisions.length, 'decision') }}</span>
            <button class="k-btn k-btn--ghost ap-btn-sm" type="button" :disabled="decisions.length === 0" @click="exportAuditCsv">
              <Download :size="12" aria-hidden="true" />
              CSV
            </button>
          </div>
        </div>

        <div class="ap-filter-bar">
          <div class="ap-search-wrap">
            <Search :size="14" class="ap-search-icon" aria-hidden="true" />
            <input
              v-model="auditSearch"
              class="k-input ap-search-input"
              type="search"
              placeholder="Filter decisions by actor, stage, or comment…"
              aria-label="Filter decision audit trail"
            />
          </div>
        </div>

        <div v-if="decisions.length === 0" class="ap-empty">
          <p class="ap-empty-desc">
            {{ auditSearch.trim() ? 'No decisions match that search.' : 'No decisions have been recorded yet for this request.' }}
          </p>
        </div>
        <div v-else class="ap-table-wrap">
          <table class="k-table">
            <colgroup>
              <col style="width: 22%;" />
              <col style="width: 14%;" />
              <col style="width: 18%;" />
              <col style="width: 30%;" />
              <col style="width: 16%;" />
            </colgroup>
            <thead>
              <tr>
                <th>Actor</th>
                <th>Decision</th>
                <th>Stage</th>
                <th>Comment</th>
                <th class="ap-num">Recorded</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="d in decisions" :key="d.id">
                <td>{{ d.actor }}</td>
                <td>
                  <span class="ap-pill" :class="decisionPillClass(d.decision)">
                    {{ d.decision }}
                  </span>
                </td>
                <td>{{ d.stageLabel || d.stageKey }}</td>
                <td class="ap-audit-comment">{{ d.comment || '—' }}</td>
                <td class="ap-num"><ResourceTimestamp :value="d.createdAt" label="Recorded" /></td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <ConditionsPanel
        :conditions="request.status?.conditions ?? []"
        :generation="request.metadata.generation"
        :observed-generation="request.status?.observedGeneration"
        empty-text="Waiting for initial reconciliation."
      />
    </div>

    <!-- Action Modal -->
    <ModalDialog
      :open="!!activeAction"
      size="sm"
      panel-class="ap-modal-scope"
      :title="actionModalTitle"
      @close="activeAction = null"
    >
      <form class="ap-modal-stack" @submit.prevent="submitAction">
        <div v-if="actionError" class="ap-notice ap-notice--danger">
          <AlertTriangle :size="14" aria-hidden="true" />
          <span>{{ actionError }}</span>
        </div>
        <div class="ap-field">
          <label class="ap-field-label" for="action-actor">Actor</label>
          <input id="action-actor" v-model="actionActor" class="k-input" placeholder="you@company.io" />
          <span class="ap-field-hint">Defaults to your authenticated identity when blank.</span>
        </div>
        <div class="ap-field">
          <label class="ap-field-label" for="action-comment">
            {{ activeAction === 'reject' ? 'Rejection Reason (required)' : 'Comment (optional)' }}
          </label>
          <textarea
            id="action-comment"
            v-model="actionComment"
            class="k-input"
            rows="3"
            :placeholder="activeAction === 'reject' ? 'Explain why this request is rejected…' : 'Add review context for the audit log…'"
            :required="activeAction === 'reject'"
          />
        </div>
      </form>
      <template #footer>
        <div class="ap-modal-footer-row">
          <button class="k-btn k-btn--ghost" type="button" @click="activeAction = null">Cancel</button>
          <button
            class="k-btn"
            :class="activeAction === 'reject' ? 'k-btn--danger' : 'k-btn--primary'"
            type="button"
            :disabled="submittingAction"
            @click="submitAction"
          >
            {{ submittingAction ? 'Submitting…' : actionModalTitle }}
          </button>
        </div>
      </template>
    </ModalDialog>

    <PublishAuditModal
      v-model:open="showPublishModal"
      :api="api"
      :ctx="ctx"
      :request="request"
      :libraries="platformIntegrations?.worksuite.libraries ?? []"
      @published="onAuditPublished"
    />

    <CreateFollowupModal
      v-model:open="showFollowupModal"
      :api="api"
      :request="request"
      :pipelines="platformIntegrations?.factory.pipelines ?? []"
      @created="onFollowupCreated"
    />

    <GovernanceCopilotDrawer
      :open="showCopilot"
      :ctx="ctx"
      :request="request"
      :agents-available="platformIntegrations?.agents.available"
      @close="showCopilot = false"
    />
  </ResourcePage>
</template>
