<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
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
  FileCheck2,
  Pencil,
  Receipt,
  ShieldAlert,
  Sparkles,
  Trash2,
} from 'lucide-vue-next'
import { computed, onScopeDispose, reactive, ref, watch } from 'vue'
import {
  REMEDIATION_OPTIONS,
  REVIEW_TYPE_OPTIONS,
  formatBpsPercent,
  formatCurrencyCents,
  formatShortDate,
  labelCase,
  pluralize,
  riskTone,
  statusTone,
  type Assessment,
  type IntegrationsResponse,
  type ReviewType,
  type VendorDetailResponse,
} from '../addon'
import { errorMessage, type VendorsAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import TprmCopilotDrawer from '../components/TprmCopilotDrawer.vue'
import type { AssistantEvent, VendorsContext } from '../context'
import {
  emptyCompanions,
  fetchCompanionIntegrations,
  matchContractsToVendor,
  matchExpensesToVendor,
  publishVendorsViewState,
  type CompanionIntegrations,
} from '../lib/railgridIntegrations'
import VendorFormModal from './VendorFormModal.vue'

const props = defineProps<{
  api: VendorsAPI
  ctx: VendorsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()

const detail = ref<VendorDetailResponse | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const companions = ref<CompanionIntegrations>(emptyCompanions())
const integrationsLoading = ref(false)
const copilotOpen = ref(false)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const editOpen = ref(false)
const reviewModalOpen = ref(false)
const startingReview = ref(false)
const reviewErr = ref('')
const updatingFindingId = ref<string | null>(null)

const reviewForm = reactive({
  title: '',
  reviewType: 'annual' as ReviewType,
  reviewerEmail: '',
  targetDate: '',
})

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
    detail.value = await props.api.vendorDetail(props.name)
    loaded.value = true
    publishVendorsViewState(props.ctx, 'vendor-detail', { vendor: props.name })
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
    if (cited?.resource === 'vendors' && cited.name === props.name) {
      void load()
    }
  },
)

const vendor = computed(() => detail.value?.vendor ?? null)
const title = computed(() => vendor.value?.spec?.displayName || props.name)
const isCited = computed(() => props.cited?.resource === 'vendors' && props.cited.name === props.name)
const matchedContracts = computed(() =>
  vendor.value && companions.value.contracts.available
    ? matchContractsToVendor(vendor.value, companions.value.contracts.items)
    : [],
)
const matchedExpenses = computed(() =>
  vendor.value && companions.value.expenses.available
    ? matchExpensesToVendor(vendor.value, companions.value.expenses.items)
    : [],
)

function openStartReview() {
  reviewErr.value = ''
  const target = new Date(Date.now() + 14 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10)
  reviewForm.title = `${title.value} security review`
  reviewForm.reviewType = 'annual'
  reviewForm.reviewerEmail = ''
  reviewForm.targetDate = target
  reviewModalOpen.value = true
}

async function submitStartReview() {
  if (startingReview.value) return
  startingReview.value = true
  reviewErr.value = ''
  try {
    const out = await props.api.startReview(props.name, {
      title: reviewForm.title.trim(),
      reviewType: reviewForm.reviewType,
      reviewerEmail: reviewForm.reviewerEmail.trim(),
      targetDate: reviewForm.targetDate.trim(),
    })
    reviewModalOpen.value = false
    toast('ok', `Started review ${out.review.metadata.name} with ${pluralize(out.assessments.length, 'control')}.`)
    props.go(`reviews/${encodeURIComponent(out.review.metadata.name)}`)
  } catch (e) {
    reviewErr.value = errorMessage(e)
  } finally {
    startingReview.value = false
  }
}

async function updateFindingStatus(finding: Assessment, nextStatus: string) {
  if (nextStatus !== 'open' && nextStatus !== 'mitigated' && nextStatus !== 'accepted') return
  updatingFindingId.value = finding.id
  try {
    await props.api.updateRemediation(finding.reviewName, {
      controlCode: finding.controlCode,
      remediationStatus: nextStatus,
    })
    toast('ok', `Marked ${finding.controlCode} as ${nextStatus}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    updatingFindingId.value = null
  }
}

async function removeVendor() {
  if (!vendor.value) return
  const ok = await confirmDialog({
    title: `Delete ${title.value}?`,
    message: 'This deletes the vendor object and cleans up its derived assessment records.',
    confirmLabel: 'Delete vendor',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteVendor(vendor.value.metadata.name, vendor.value.metadata.uid)
    toast('ok', `Deleted ${title.value}.`)
    props.go('vendors', undefined, { replace: true })
  } catch (e) {
    toast('error', errorMessage(e))
  }
}
</script>

<template>
  <div style="display: flex; flex-direction: column; gap: 10px;">
    <ResourceBackLink :href="href('vendors') ?? '#'" @back="go('vendors', $event)">Vendor registry</ResourceBackLink>
    <ResourcePage
      :title="title"
      :subtitle="vendor?.spec?.domain ? `${vendor.spec.domain} · ${labelCase(vendor.spec.category)}` : name"
      kind="Vendor"
      :loaded="loaded"
      :loading="loading"
      :error="error"
      :retryable="true"
      @retry="load"
    >

    <template #actions>
      <div v-if="vendor" class="vn-header-actions">
        <button type="button" class="k-btn k-btn--ghost vn-btn-inline" @click="copilotOpen = true">
          <Sparkles :size="14" />
          <span>Copilot</span>
        </button>
        <button type="button" class="k-btn k-btn--ghost vn-btn-inline" @click="editOpen = true">
          <Pencil :size="14" />
          <span>Edit</span>
        </button>
        <button type="button" class="k-btn k-btn--primary vn-btn-inline" @click="openStartReview">
          <ClipboardCheck :size="14" />
          <span>Start review</span>
        </button>
        <button type="button" class="k-btn k-btn--danger vn-btn-inline" @click="removeVendor">
          <Trash2 :size="14" />
          <span>Delete</span>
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
      message="Showing the latest risk breakdown, compliance flags, and reviews for this vendor."
      dismissible
      @dismiss="emit('dismiss-cited')"
    />

    <template v-if="detail && vendor">
      <div class="vn-posture-chips">
        <StatusBadge :status="labelCase(vendor.spec?.status)" :tone="statusTone(vendor.spec?.status)" />
        <span class="vn-pill" :class="`vn-pill--${riskTone(detail.riskBreakdown.tier)}`">
          Computed risk: {{ labelCase(detail.riskBreakdown.tier) }} ({{ detail.riskBreakdown.total }}/100)
        </span>
        <span
          class="vn-pill"
          :class="detail.expiry.soc2Expired ? 'vn-pill--danger' : detail.expiry.soc2ExpiringSoon ? 'vn-pill--warning' : detail.expiry.soc2Missing ? 'vn-pill--muted' : 'vn-pill--success'"
        >
          SOC 2: {{ detail.expiry.soc2Missing ? 'Missing' : formatShortDate(vendor.spec?.soc2ExpiresAt) }}
        </span>
        <span
          class="vn-pill"
          :class="vendor.spec?.dpaSigned ? (detail.expiry.dpaExpired ? 'vn-pill--danger' : 'vn-pill--success') : 'vn-pill--warning'"
        >
          DPA: {{ vendor.spec?.dpaSigned ? (vendor.spec?.dpaExpiresAt ? formatShortDate(vendor.spec.dpaExpiresAt) : 'Signed') : 'Missing' }}
        </span>
        <span class="vn-pill" :class="vendor.spec?.ssoEnabled ? 'vn-pill--success' : 'vn-pill--warning'">
          SSO: {{ vendor.spec?.ssoEnabled ? 'Enforced' : 'Not enforced' }}
        </span>
        <span v-if="vendor.spec?.subprocessor" class="vn-pill vn-pill--accent">Subprocessor</span>
      </div>

      <div class="vn-detail-grid">
        <div class="k-card">
          <div class="vn-card-head">
            <h2 class="vn-card-title">Contract &amp; vendor metadata</h2>
            <span class="vn-pill vn-pill--muted">{{ labelCase(vendor.spec?.dataClassification) }} data</span>
          </div>
          <div style="padding: 16px;">
            <dl class="vn-facts">
              <dt>Annual spend</dt>
              <dd><strong>{{ formatCurrencyCents(vendor.spec?.annualSpendCents) }}</strong></dd>
              <dt>Monthly avg</dt>
              <dd>{{ formatCurrencyCents(Math.trunc((vendor.spec?.annualSpendCents ?? 0) / 12)) }}</dd>
              <dt>Department</dt>
              <dd>{{ vendor.spec?.department || '—' }}</dd>
              <dt>Business owner</dt>
              <dd>{{ vendor.spec?.ownerEmail || '—' }}</dd>
              <dt>Contract start</dt>
              <dd>{{ formatShortDate(vendor.spec?.contractStartDate) }}</dd>
              <dt>Renewal date</dt>
              <dd>
                {{ formatShortDate(vendor.spec?.renewalDate) }}
                <span v-if="vendor.spec?.autoRenew" class="vn-pill vn-pill--muted" style="margin-left: 6px;">Auto-renew</span>
              </dd>
              <dt>Inherent tier</dt>
              <dd>{{ labelCase(vendor.spec?.riskTier) }}</dd>
              <dt>Notes</dt>
              <dd>{{ vendor.spec?.notes || '—' }}</dd>
            </dl>
          </div>
        </div>

        <div class="k-card">
          <div class="vn-card-head">
            <h2 class="vn-card-title">
              <ShieldAlert :size="15" />
              <span>Risk score breakdown</span>
            </h2>
            <span class="vn-pill" :class="`vn-pill--${riskTone(detail.riskBreakdown.tier)}`">
              {{ labelCase(detail.riskBreakdown.tier) }}
            </span>
          </div>
          <div style="padding: 16px; display: flex; flex-direction: column; gap: 14px;">
            <div class="vn-big-score">
              <span class="vn-big-score-val">{{ detail.riskBreakdown.total }}</span>
              <span class="vn-big-score-max">/ 100</span>
            </div>
            <div class="vn-bar-track" style="height: 10px;">
              <div
                class="vn-bar-fill"
                :class="`vn-bar-fill--${riskTone(detail.riskBreakdown.total)}`"
                :style="{ width: `${Math.min(100, Math.max(0, detail.riskBreakdown.total))}%` }"
              />
            </div>

            <div v-if="detail.riskBreakdown.factors.length > 0" class="vn-factor-list">
              <div v-for="f in detail.riskBreakdown.factors" :key="f.key" class="vn-factor-row">
                <div>
                  <div class="vn-factor-title">{{ f.label }}</div>
                  <div class="vn-factor-detail">{{ f.detail }}</div>
                </div>
                <span class="vn-pill" :class="`vn-pill--${riskTone(f.severity)}`">+{{ f.points }}</span>
              </div>
            </div>
            <div v-else class="vn-empty" style="padding: 12px 0;">
              <CheckCircle2 :size="20" style="color: var(--color-success, #16794f);" />
              <span class="vn-empty-desc">No risk factors detected. SOC 2, DPA, SSO, and findings are clear.</span>
            </div>
          </div>
        </div>
      </div>

      <div class="k-card">
        <div class="vn-card-head">
          <h2 class="vn-card-title">
            <ClipboardCheck :size="15" />
            <span>Security reviews</span>
          </h2>
          <button type="button" class="k-btn k-btn--ghost k-btn--sm vn-btn-inline" @click="openStartReview">
            Start review
          </button>
        </div>
        <div v-if="detail.reviews.length > 0" class="vn-table-wrap">
          <table class="k-table">
            <colgroup>
              <col style="width: 34%;" />
              <col style="width: 14%;" />
              <col style="width: 14%;" />
              <col style="width: 14%;" />
              <col style="width: 12%;" />
              <col style="width: 96px;" />
            </colgroup>
            <thead>
              <tr>
                <th>Review</th>
                <th>Type</th>
                <th>Status</th>
                <th class="vn-num">Compliance</th>
                <th class="vn-num">Open findings</th>
                <th class="vn-actions">Action</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="row in detail.reviews" :key="row.review.metadata.name">
                <td>
                  <a
                    class="vn-primary-link"
                    :href="href(`reviews/${encodeURIComponent(row.review.metadata.name)}`)"
                    @click="go(`reviews/${encodeURIComponent(row.review.metadata.name)}`, $event)"
                  >
                    {{ row.review.spec?.title || row.review.metadata.name }}
                  </a>
                  <span class="vn-subtitle">
                    {{ row.review.spec?.reviewerEmail || 'Unassigned' }} · Target {{ formatShortDate(row.review.spec?.targetDate) }}
                  </span>
                </td>
                <td><span class="vn-pill vn-pill--muted">{{ labelCase(row.review.spec?.reviewType) }}</span></td>
                <td><StatusBadge :status="labelCase(row.review.spec?.status)" :tone="statusTone(row.review.spec?.status)" /></td>
                <td class="vn-num">{{ formatBpsPercent(row.summary.complianceBps) }}</td>
                <td class="vn-num">{{ row.summary.openFindingsCount }}</td>
                <td class="vn-actions">
                  <a
                    class="k-btn k-btn--ghost k-btn--sm"
                    :href="href(`reviews/${encodeURIComponent(row.review.metadata.name)}`)"
                    @click="go(`reviews/${encodeURIComponent(row.review.metadata.name)}`, $event)"
                  >
                    Open
                  </a>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="vn-empty">
          <span class="vn-empty-desc">No security reviews yet. Start a review to seed the 8-control checklist.</span>
        </div>
      </div>

      <div class="k-card">
        <div class="vn-card-head">
          <h2 class="vn-card-title">
            <AlertTriangle :size="15" />
            <span>Open findings</span>
          </h2>
          <span class="vn-pill" :class="detail.openFindings.length > 0 ? 'vn-pill--danger' : 'vn-pill--success'">
            {{ pluralize(detail.openFindings.length, 'open finding') }}
          </span>
        </div>
        <div v-if="detail.openFindings.length > 0" class="vn-table-wrap">
          <table class="k-table">
            <colgroup>
              <col style="width: 34%;" />
              <col style="width: 14%;" />
              <col style="width: 14%;" />
              <col style="width: 16%;" />
              <col style="width: 160px;" />
            </colgroup>
            <thead>
              <tr>
                <th>Control &amp; note</th>
                <th>Severity</th>
                <th>Due</th>
                <th>Review</th>
                <th class="vn-actions">Remediation</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="f in detail.openFindings" :key="f.id">
                <td>
                  <div class="vn-primary-link" style="text-decoration: none;">{{ f.controlCode }} · {{ labelCase(f.domain) }}</div>
                  <span class="vn-subtitle">{{ f.findingNote || f.question }}</span>
                </td>
                <td><span class="vn-pill" :class="`vn-pill--${riskTone(f.severity)}`">{{ labelCase(f.severity) }}</span></td>
                <td class="vn-subtitle">{{ formatShortDate(f.remediationDue) }}</td>
                <td>
                  <a
                    class="vn-primary-link"
                    :href="href(`reviews/${encodeURIComponent(f.reviewName)}`)"
                    @click="go(`reviews/${encodeURIComponent(f.reviewName)}`, $event)"
                  >
                    {{ f.reviewName }}
                  </a>
                </td>
                <td class="vn-actions">
                  <FormSelect
                    :model-value="f.remediationStatus"
                    :options="REMEDIATION_OPTIONS"
                    size="sm"
                    :disabled="updatingFindingId === f.id"
                    aria-label="Remediation status"
                    @update:model-value="updateFindingStatus(f, $event)"
                  />
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-else class="vn-empty">
          <span class="vn-empty-desc">No unresolved findings for this vendor.</span>
        </div>
      </div>

      <div v-if="matchedContracts.length > 0 || matchedExpenses.length > 0" class="vn-detail-grid">
        <div v-if="matchedContracts.length > 0" class="k-card">
          <div class="vn-card-head">
            <h2 class="vn-card-title">
              <FileCheck2 :size="15" />
              <span>Linked contracts</span>
            </h2>
            <span class="vn-pill vn-pill--sky">{{ pluralize(matchedContracts.length, 'agreement') }}</span>
          </div>
          <div class="vn-companion-list">
            <div v-for="agr in matchedContracts" :key="agr.name" class="vn-companion-row">
              <div style="min-width: 0;">
                <div class="vn-factor-title">{{ agr.title }}</div>
                <div class="vn-factor-detail">
                  {{ agr.counterparty }} · {{ agr.category }}
                  <template v-if="agr.expiresAt"> · Expires {{ formatShortDate(agr.expiresAt) }}</template>
                </div>
              </div>
              <div class="vn-companion-right">
                <span class="vn-bar-amount">{{ formatCurrencyCents(agr.valueCents) }}</span>
                <span class="vn-pill" :class="agr.chainValid ? 'vn-pill--success' : 'vn-pill--warning'">
                  {{ labelCase(agr.state) }}
                </span>
              </div>
            </div>
          </div>
        </div>

        <div v-if="matchedExpenses.length > 0" class="k-card">
          <div class="vn-card-head">
            <h2 class="vn-card-title">
              <Receipt :size="15" />
              <span>Related expense reports</span>
            </h2>
            <span class="vn-pill vn-pill--sky">{{ pluralize(matchedExpenses.length, 'report') }}</span>
          </div>
          <div class="vn-companion-list">
            <div v-for="rep in matchedExpenses" :key="rep.name" class="vn-companion-row">
              <div style="min-width: 0;">
                <div class="vn-factor-title">{{ rep.title }}</div>
                <div class="vn-factor-detail">
                  {{ rep.employeeEmail }}
                  <template v-if="rep.department"> · {{ rep.department }}</template>
                </div>
              </div>
              <div class="vn-companion-right">
                <span class="vn-bar-amount">{{ formatCurrencyCents(rep.totalCents) }}</span>
                <span class="vn-pill" :class="rep.policyViolationCount > 0 ? 'vn-pill--danger' : 'vn-pill--success'">
                  {{ rep.policyViolationCount > 0 ? pluralize(rep.policyViolationCount, 'violation') : labelCase(rep.state) }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>

      <ConditionsPanel v-if="(vendor.status?.conditions ?? []).length > 0" :conditions="vendor.status?.conditions ?? []" />
    </template>

    <VendorFormModal v-model:open="editOpen" :api="api" :existing="vendor" @saved="load" />
    <TprmCopilotDrawer
      v-model:open="copilotOpen"
      :ctx="ctx"
      :scope-label="title"
      :context-hint="detail && vendor ? `Vendor ${title} (${vendor.metadata.name}), risk score ${detail.riskBreakdown.total}/100 (${detail.riskBreakdown.tier}), annual spend ${formatCurrencyCents(vendor.spec?.annualSpendCents)}, ${detail.openFindings.length} open findings.` : ''"
    />

    <ModalDialog
      v-model:open="reviewModalOpen"
      panel-class="vn-modal"
      title="Start security review"
      description="Creates a new SecurityReview and seeds the 8 core SOC 2, DPA, SSO, and DR controls."
      size="md"
      :busy="startingReview"
    >
      <form class="vn-form-grid" @submit.prevent="submitStartReview">
        <div class="vn-field vn-form-span-2">
          <label class="vn-field-label" for="rv-title">Review title</label>
          <input id="rv-title" v-model="reviewForm.title" class="k-input" required />
        </div>
        <div class="vn-field">
          <span class="vn-field-label">Review type</span>
          <FormSelect v-model="reviewForm.reviewType" :options="REVIEW_TYPE_OPTIONS" aria-label="Review type" />
        </div>
        <div class="vn-field">
          <label class="vn-field-label" for="rv-target">Target date</label>
          <input id="rv-target" v-model="reviewForm.targetDate" class="k-input" type="date" />
        </div>
        <div class="vn-field vn-form-span-2">
          <label class="vn-field-label" for="rv-email">Reviewer email</label>
          <input id="rv-email" v-model="reviewForm.reviewerEmail" class="k-input" type="email" placeholder="security@company.com" />
        </div>
        <p v-if="reviewErr" class="vn-field-error vn-form-span-2">{{ reviewErr }}</p>
        <div class="vn-modal-footer vn-form-span-2">
          <button type="button" class="k-btn k-btn--ghost" :disabled="startingReview" @click="reviewModalOpen = false">Cancel</button>
          <button type="submit" class="k-btn k-btn--primary" :disabled="startingReview">
            {{ startingReview ? 'Starting…' : 'Start review' }}
          </button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
  </div>
</template>
