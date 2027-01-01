<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { createWatchedRefreshTimer } from '@portal/portalkit/watchRefresh'
import {
  AlertTriangle,
  CheckCircle2,
  ClipboardCheck,
  FileText,
  ShieldCheck,
  Sparkles,
  XCircle,
} from 'lucide-vue-next'
import { computed, onScopeDispose, reactive, ref, watch } from 'vue'
import {
  REMEDIATION_OPTIONS,
  SEVERITY_OPTIONS,
  formatBpsPercent,
  formatShortDate,
  labelCase,
  pluralize,
  riskTone,
  statusTone,
  type Assessment,
  type AssessmentResult,
  type IntegrationsResponse,
  type RemediationStatus,
  type ReviewDetailResponse,
  type RiskTier,
} from '../addon'
import { errorMessage, type VendorsAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import RiskMemoModal from '../components/RiskMemoModal.vue'
import TprmCopilotDrawer from '../components/TprmCopilotDrawer.vue'
import type { AssistantEvent, VendorsContext } from '../context'
import {
  emptyCompanions,
  fetchCompanionIntegrations,
  publishVendorsViewState,
  type CompanionIntegrations,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: VendorsAPI
  ctx: VendorsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()

const detail = ref<ReviewDetailResponse | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const companions = ref<CompanionIntegrations>(emptyCompanions())
const integrationsLoading = ref(false)
const copilotOpen = ref(false)
const memoModalOpen = ref(false)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const savingControl = ref<string | null>(null)

const drafts = reactive<Record<string, { severity: RiskTier; findingNote: string; remediationDue: string; remediationStatus: RemediationStatus }>>({})

const completeOpen = ref(false)
const completing = ref(false)
const completeErr = ref('')
const completeForm = reactive({
  status: 'approved' as 'approved' | 'conditional' | 'rejected',
  summary: '',
  conditionsNote: '',
  overrideReason: '',
})

const DECISION_OPTIONS = [
  { value: 'approved', label: 'Approved' },
  { value: 'conditional', label: 'Conditional approval' },
  { value: 'rejected', label: 'Rejected' },
] as const

function syncDrafts(rows: Assessment[]) {
  for (const row of rows) {
    drafts[row.controlCode] = {
      severity: row.severity,
      findingNote: row.findingNote,
      remediationDue: row.remediationDue,
      remediationStatus: row.remediationStatus === 'none' ? 'open' : row.remediationStatus,
    }
  }
}

async function loadIntegrations() {
  integrationsLoading.value = true
  try {
    const [integ, comp] = await Promise.all([
      props.api.integrations().catch(() => null),
      fetchCompanionIntegrations(props.ctx),
    ])
    integrations.value = integ
    companions.value = comp
  } finally {
    integrationsLoading.value = false
  }
}

async function load() {
  loading.value = true
  error.value = null
  try {
    const out = await props.api.reviewDetail(props.name)
    detail.value = out
    syncDrafts(out.assessments)
    loaded.value = true
    publishVendorsViewState(props.ctx, 'review-detail', { review: props.name })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

const timer = createWatchedRefreshTimer(
  () => {
    void load()
  },
  () => 30000,
  () => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }),
  { failed: () => Boolean(error.value) },
)
void load()
void loadIntegrations()
timer.schedule()
onScopeDispose(() => timer.stop())

watch(
  () => props.cited,
  cited => {
    if (cited?.resource === 'securityreviews' && cited.name === props.name) {
      void load()
    }
  },
)

const review = computed(() => detail.value?.review ?? null)
const summary = computed(() => detail.value?.summary ?? null)
const isCited = computed(() => props.cited?.resource === 'securityreviews' && props.cited.name === props.name)
const compliancePercentWidth = computed(() => {
  const bps = summary.value?.complianceBps ?? 0
  return Math.min(100, Math.max(0, Math.round(bps / 100)))
})

const backPath = computed(() => (review.value?.spec?.vendorRef ? `vendors/${encodeURIComponent(review.value.spec.vendorRef)}` : 'vendors'))
const backLabel = computed(() => detail.value?.vendor?.spec?.displayName || review.value?.spec?.vendorRef || 'Vendor registry')

async function setResult(row: Assessment, result: AssessmentResult) {
  savingControl.value = row.controlCode
  const d = drafts[row.controlCode]
  try {
    await props.api.recordAssessment(props.name, {
      controlCode: row.controlCode,
      result,
      severity: d?.severity ?? row.severity,
      findingNote: d?.findingNote ?? row.findingNote,
      remediationDue: d?.remediationDue ?? row.remediationDue,
      remediationStatus: result === 'fail' ? (d?.remediationStatus ?? 'open') : 'none',
    })
    toast('ok', `${row.controlCode} marked ${result.toUpperCase()}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    savingControl.value = null
  }
}

async function saveFindingDetails(row: Assessment) {
  const d = drafts[row.controlCode]
  if (!d) return
  savingControl.value = row.controlCode
  try {
    await props.api.recordAssessment(props.name, {
      controlCode: row.controlCode,
      result: row.result,
      severity: d.severity,
      findingNote: d.findingNote,
      remediationDue: d.remediationDue,
      remediationStatus: row.result === 'fail' ? d.remediationStatus : 'none',
    })
    toast('ok', `Saved ${row.controlCode} details.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    savingControl.value = null
  }
}

function openComplete() {
  completeErr.value = ''
  completeForm.status = (summary.value?.openCriticalFailedCount ?? 0) > 0 ? 'conditional' : 'approved'
  completeForm.summary = review.value?.spec?.summary ?? ''
  completeForm.conditionsNote = review.value?.spec?.conditionsNote ?? ''
  completeForm.overrideReason = ''
  completeOpen.value = true
}

async function submitComplete() {
  if (completing.value) return
  completing.value = true
  completeErr.value = ''
  try {
    await props.api.completeReview(props.name, {
      status: completeForm.status,
      summary: completeForm.summary.trim(),
      conditionsNote: completeForm.conditionsNote.trim(),
      overrideReason: completeForm.overrideReason.trim(),
    })
    completeOpen.value = false
    toast('ok', `Review finalized as ${labelCase(completeForm.status)}.`)
    await load()
  } catch (e) {
    completeErr.value = errorMessage(e)
  } finally {
    completing.value = false
  }
}
</script>

<template>
  <div style="display: flex; flex-direction: column; gap: 10px;">
    <ResourceBackLink :href="href(backPath) ?? '#'" @back="go(backPath, $event)">{{ backLabel }}</ResourceBackLink>
    <ResourcePage
      :title="review?.spec?.title || name"
      :subtitle="review ? `${labelCase(review.spec?.reviewType)} review · Target ${formatShortDate(review.spec?.targetDate)}` : name"
      kind="SecurityReview"
      :loaded="loaded"
      :loading="loading"
      :error="error"
      :retryable="true"
      @retry="load"
    >

    <template #actions>
      <div v-if="review" class="vn-header-actions">
        <button type="button" class="k-btn k-btn--ghost vn-btn-inline" @click="copilotOpen = true">
          <Sparkles :size="14" />
          <span>Copilot</span>
        </button>
        <button type="button" class="k-btn k-btn--ghost vn-btn-inline" @click="memoModalOpen = true">
          <FileText :size="14" />
          <span>Publish Risk Memo</span>
        </button>
        <button type="button" class="k-btn k-btn--primary vn-btn-inline" @click="openComplete">
          <ShieldCheck :size="14" />
          <span>Complete review</span>
        </button>
      </div>
    </template>

    <ConnectedAppsBar
      :integrations="integrations"
      :companions="companions"
      :loading="integrationsLoading"
      :show-copilot="false"
    />

    <InlineNotification
      v-if="isCited"
      tone="info"
      title="Opened from assistant"
      message="Showing the live assessment checklist and compliance summary."
      dismissible
      @dismiss="emit('dismiss-cited')"
    />

    <template v-if="detail && review && summary">
      <div class="vn-compliance-banner">
        <div class="vn-compliance-top">
          <div style="display: flex; align-items: center; gap: 10px; flex-wrap: wrap;">
            <StatusBadge :status="labelCase(review.spec?.status)" :tone="statusTone(review.spec?.status)" />
            <span class="vn-pill vn-pill--accent">
              <ClipboardCheck :size="12" />
              <span>{{ formatBpsPercent(summary.complianceBps) }} compliance</span>
            </span>
            <span class="vn-pill vn-pill--success">{{ summary.passedCount }} passed</span>
            <span class="vn-pill" :class="summary.failedCount > 0 ? 'vn-pill--danger' : 'vn-pill--muted'">
              {{ summary.failedCount }} failed
            </span>
            <span class="vn-pill vn-pill--muted">{{ summary.naCount }} N/A · {{ summary.pendingCount }} pending</span>
            <span v-if="summary.openCriticalFailedCount > 0" class="vn-pill vn-pill--danger">
              <AlertTriangle :size="12" />
              <span>{{ pluralize(summary.openCriticalFailedCount, 'critical finding') }} open</span>
            </span>
          </div>
          <span v-if="review.spec?.completedAt" class="vn-subtitle">
            Completed {{ formatShortDate(review.spec.completedAt) }}
          </span>
        </div>
        <div class="vn-bar-track" style="height: 10px;">
          <div
            class="vn-bar-fill"
            :class="summary.openCriticalFailedCount > 0 ? 'vn-bar-fill--danger' : compliancePercentWidth >= 80 ? 'vn-bar-fill--success' : 'vn-bar-fill--warning'"
            :style="{ width: `${compliancePercentWidth}%` }"
          />
        </div>
        <p v-if="review.spec?.summary || review.spec?.conditionsNote" class="vn-subtitle" style="white-space: normal;">
          <strong v-if="review.spec?.summary">Summary:</strong> {{ review.spec?.summary }}
          <template v-if="review.spec?.conditionsNote"> · <strong>Conditions:</strong> {{ review.spec.conditionsNote }}</template>
        </p>
      </div>

      <div class="vn-checklist">
        <div
          v-for="row in detail.assessments"
          :key="row.id"
          class="vn-control-card"
          :class="{ 'is-fail': row.result === 'fail' && row.remediationStatus === 'open' }"
        >
          <div class="vn-control-head">
            <div style="min-width: 0;">
              <div class="vn-control-meta">
                <span class="vn-control-code">{{ row.controlCode }}</span>
                <span class="vn-pill vn-pill--muted">{{ labelCase(row.domain) }}</span>
                <span class="vn-pill" :class="`vn-pill--${riskTone(row.severity)}`">{{ labelCase(row.severity) }}</span>
                <span
                  v-if="row.result === 'fail'"
                  class="vn-pill"
                  :class="`vn-pill--${statusTone(row.remediationStatus)}`"
                >
                  Remediation: {{ labelCase(row.remediationStatus) }}
                </span>
              </div>
              <p class="vn-control-q">{{ row.question }}</p>
            </div>

            <div class="vn-result-group">
              <button
                type="button"
                class="k-btn k-btn--sm vn-btn-inline"
                :class="row.result === 'pass' ? 'k-btn--primary' : 'k-btn--ghost'"
                :disabled="savingControl === row.controlCode"
                @click="setResult(row, 'pass')"
              >
                <CheckCircle2 :size="13" />
                <span>Pass</span>
              </button>
              <button
                type="button"
                class="k-btn k-btn--sm vn-btn-inline"
                :class="row.result === 'fail' ? 'k-btn--danger' : 'k-btn--ghost'"
                :disabled="savingControl === row.controlCode"
                @click="setResult(row, 'fail')"
              >
                <XCircle :size="13" />
                <span>Fail</span>
              </button>
              <button
                type="button"
                class="k-btn k-btn--sm"
                :class="row.result === 'na' ? 'k-btn--primary' : 'k-btn--ghost'"
                :disabled="savingControl === row.controlCode"
                @click="setResult(row, 'na')"
              >
                N/A
              </button>
            </div>
          </div>

          <div v-if="drafts[row.controlCode]" class="vn-finding-editor">
            <div class="vn-finding-row">
              <div class="vn-field">
                <span class="vn-field-label">Severity</span>
                <FormSelect v-model="drafts[row.controlCode].severity" :options="SEVERITY_OPTIONS" size="sm" aria-label="Severity" />
              </div>
              <div v-if="row.result === 'fail'" class="vn-field">
                <span class="vn-field-label">Remediation status</span>
                <FormSelect
                  v-model="drafts[row.controlCode].remediationStatus"
                  :options="REMEDIATION_OPTIONS"
                  size="sm"
                  aria-label="Remediation status"
                />
              </div>
              <div v-if="row.result === 'fail'" class="vn-field">
                <label class="vn-field-label" :for="`due-${row.controlCode}`">Remediation due</label>
                <input :id="`due-${row.controlCode}`" v-model="drafts[row.controlCode].remediationDue" class="k-input" type="date" />
              </div>
            </div>
            <div style="display: flex; gap: 8px; align-items: flex-end;">
              <div class="vn-field" style="flex: 1 1 auto;">
                <label class="vn-field-label" :for="`note-${row.controlCode}`">Evidence / finding note</label>
                <input
                  :id="`note-${row.controlCode}`"
                  v-model="drafts[row.controlCode].findingNote"
                  class="k-input"
                  placeholder="Record verification evidence or gap details…"
                />
              </div>
              <button
                type="button"
                class="k-btn k-btn--ghost k-btn--sm"
                style="white-space: nowrap; height: 34px;"
                :disabled="savingControl === row.controlCode"
                @click="saveFindingDetails(row)"
              >
                {{ savingControl === row.controlCode ? 'Saving…' : 'Save note' }}
              </button>
            </div>
          </div>
        </div>
      </div>
    </template>

    <RiskMemoModal
      v-model:open="memoModalOpen"
      :api="api"
      :ctx="ctx"
      :review-name="name"
      :review-title="review?.spec?.title || name"
    />

    <TprmCopilotDrawer
      v-model:open="copilotOpen"
      :ctx="ctx"
      :scope-label="review?.spec?.title || name"
      :context-hint="review && summary ? `SecurityReview ${review.metadata.name} (${review.spec?.status}), compliance ${formatBpsPercent(summary.complianceBps)}, ${summary.openCriticalFailedCount} open critical findings.` : ''"
    />

    <ModalDialog
      v-model:open="completeOpen"
      panel-class="vn-modal"
      title="Complete security review"
      description="Finalize the review decision. Approving with open critical findings requires an explicit override reason."
      size="md"
      :busy="completing"
    >
      <form class="vn-form-grid" @submit.prevent="submitComplete">
        <div
          v-if="(summary?.openCriticalFailedCount ?? 0) > 0 && completeForm.status === 'approved'"
          class="vn-form-span-2"
        >
          <InlineNotification
            tone="warning"
            title="Critical finding open"
            :message="`${pluralize(summary!.openCriticalFailedCount, 'unresolved critical finding')} will block approval unless you provide an override reason or choose Conditional.`"
          />
        </div>
        <div class="vn-field vn-form-span-2">
          <span class="vn-field-label">Decision</span>
          <FormSelect v-model="completeForm.status" :options="DECISION_OPTIONS" aria-label="Decision" />
        </div>
        <div class="vn-field vn-form-span-2">
          <label class="vn-field-label" for="cp-summary">Decision summary</label>
          <textarea id="cp-summary" v-model="completeForm.summary" class="k-input" rows="2" placeholder="Overall security posture conclusion…" />
        </div>
        <div class="vn-field vn-form-span-2">
          <label class="vn-field-label" for="cp-conditions">Conditions / remediation plan</label>
          <textarea id="cp-conditions" v-model="completeForm.conditionsNote" class="k-input" rows="2" placeholder="Required follow-ups before next renewal…" />
        </div>
        <div
          v-if="(summary?.openCriticalFailedCount ?? 0) > 0 && completeForm.status === 'approved'"
          class="vn-field vn-form-span-2"
        >
          <label class="vn-field-label" for="cp-override">Override reason (required)</label>
          <input
            id="cp-override"
            v-model="completeForm.overrideReason"
            class="k-input"
            placeholder="Risk acceptance approved by CISO until…"
          />
        </div>
        <p v-if="completeErr" class="vn-field-error vn-form-span-2">{{ completeErr }}</p>
        <div class="vn-modal-footer vn-form-span-2">
          <button type="button" class="k-btn k-btn--ghost" :disabled="completing" @click="completeOpen = false">Cancel</button>
          <button type="submit" class="k-btn k-btn--primary" :disabled="completing">
            {{ completing ? 'Finalizing…' : 'Finalize review' }}
          </button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
  </div>
</template>
