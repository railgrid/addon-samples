<script setup lang="ts">
import CopyValue from '@portal/portalkit/CopyValue.vue'
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import DOMPurify from 'dompurify'
import { marked } from 'marked'
import {
  ArrowLeft,
  Ban,
  Building2,
  FileCheck2,
  GitBranch,
  PenTool,
  Receipt,
  RefreshCw,
  Scale,
  Search,
  Send,
  ShieldAlert,
  ShieldCheck,
  Trash2,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ANNOTATION_REDLINE_DOC,
  ANNOTATION_REDLINE_DOC_LIBRARY,
  ANNOTATION_REDLINE_DOC_TITLE,
  formatCents,
  pluralize,
  renewalLabel,
  renewalTone,
  shortHash,
  signerCountText,
  stateLabel,
  stateTone,
  type Agreement,
  type AuditResponse,
  type IntegrationsResponse,
  type SignerSpec,
} from '../addon'
import { errorMessage, type ContractsAPI } from '../api'
import ClauseSignatureStepper from '../components/ClauseSignatureStepper.vue'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import LegalCopilotDrawer from '../components/LegalCopilotDrawer.vue'
import PublishRedlineModal from '../components/PublishRedlineModal.vue'
import type { AssistantEvent, ContractsContext } from '../context'
import {
  extractContractClauses,
  matchAgreementCRM,
  matchAgreementCodePRs,
  matchAgreementInvoicing,
  probeCRMDirectory,
  probeInvoicingDirectory,
  type CRMDirectory,
  type InvoicingDirectory,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: ContractsAPI
  ctx: ContractsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()

const loading = ref(true)
const busyAction = ref('')
const loadError = ref('')
const agreement = ref<Agreement | null>(null)
const audit = ref<AuditResponse | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const crm = ref<CRMDirectory | null>(null)
const invoicing = ref<InvoicingDirectory | null>(null)
const auditSearch = ref('')
const contractBodyEl = ref<HTMLElement | null>(null)

const renderedBody = computed(() => {
  const md = agreement.value?.spec?.bodyMarkdown || '*No contract body recorded.*'
  const raw = marked.parse(md, { async: false, gfm: true })
  return DOMPurify.sanitize(typeof raw === 'string' ? raw : '')
})

const state = computed(() => agreement.value?.spec?.state || 'draft')
const signers = computed<SignerSpec[]>(() => agreement.value?.spec?.signers ?? [])
const signatures = computed(() => audit.value?.signatures ?? [])
const events = computed(() => audit.value?.events ?? [])
const chain = computed(() => audit.value?.chainVerification)

const signedEmails = computed(() => new Set(signatures.value.map(s => s.signerEmail.toLowerCase())))
const unsignedSigners = computed(() => signers.value.filter(s => !signedEmails.value.has(s.email.toLowerCase())))

const canSend = computed(() => state.value === 'draft')
const canSign = computed(() => (state.value === 'sent' || state.value === 'partially_signed') && unsignedSigners.value.length > 0)
const canRenew = computed(() => state.value === 'signed' || state.value === 'expired')
const canVoid = computed(() => state.value !== 'voided')

const redlineDoc = computed(() => agreement.value?.metadata.annotations?.[ANNOTATION_REDLINE_DOC] ?? '')
const redlineDocTitle = computed(() => agreement.value?.metadata.annotations?.[ANNOTATION_REDLINE_DOC_TITLE] ?? '')
const redlineDocLibrary = computed(() => agreement.value?.metadata.annotations?.[ANNOTATION_REDLINE_DOC_LIBRARY] ?? 'default')

const clauses = computed(() => extractContractClauses(agreement.value?.spec?.bodyMarkdown))

const crmMatch = computed(() =>
  agreement.value
    ? matchAgreementCRM(crm.value, {
        counterparty: agreement.value.spec?.counterparty,
        counterpartyEmail: agreement.value.spec?.counterpartyEmail,
        valueCents: agreement.value.spec?.valueCents,
      })
    : null,
)

const invoicingMatch = computed(() =>
  agreement.value
    ? matchAgreementInvoicing(invoicing.value, {
        counterparty: agreement.value.spec?.counterparty,
        counterpartyEmail: agreement.value.spec?.counterpartyEmail,
      })
    : null,
)

const codePRs = computed(() =>
  agreement.value
    ? matchAgreementCodePRs(integrations.value, {
        title: agreement.value.spec?.title,
        counterparty: agreement.value.spec?.counterparty,
        category: agreement.value.spec?.category,
        templateRef: agreement.value.spec?.templateRef,
      })
    : [],
)

// Modals & Drawers
const redlineOpen = ref(false)
const copilotOpen = ref(false)

// Sign modal
const signOpen = ref(false)
const selectedSignerEmail = ref('')
const signatureText = ref('')
const signRole = ref('')
const signError = ref('')

const signerSelectOptions = computed<FormSelectOption[]>(() =>
  unsignedSigners.value.map(s => ({
    value: s.email,
    label: `${s.name} (${s.role}) — ${s.email}`,
  })),
)

// Void modal
const voidOpen = ref(false)
const voidReason = ref('')
const voidError = ref('')

// Renew modal
const renewOpen = ref(false)
const renewMonths = ref('12')
const renewNoticeDays = ref('60')
const renewError = ref('')

function publishState(): void {
  props.ctx.publishViewState?.({
    mode: 'agreement-detail',
    location: {
      agreement: props.name,
      state: state.value,
      signedCount: signatures.value.length,
      signerCount: signers.value.length,
    },
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['contracts', 'legal'] } : {}),
  })
}

function openSignModal(): void {
  signError.value = ''
  const first = unsignedSigners.value[0]
  selectedSignerEmail.value = first?.email ?? ''
  signRole.value = first?.role ?? 'Signer'
  signatureText.value = first?.name ?? ''
  signOpen.value = true
}

function onSignerSelect(email: string): void {
  selectedSignerEmail.value = email
  const found = unsignedSigners.value.find(s => s.email === email)
  if (found) {
    signRole.value = found.role
    signatureText.value = found.name
  }
}

function scrollToBody(): void {
  contractBodyEl.value?.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

async function refresh(forceCompanions = false): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [ag, au, ints, crmDir, invDir] = await Promise.all([
      props.api.getAgreement(props.name),
      props.api.audit(props.name, auditSearch.value.trim() || undefined),
      props.api.integrations().catch(() => null),
      probeCRMDirectory(props.ctx, { force: forceCompanions }),
      probeInvoicingDirectory(props.ctx, { force: forceCompanions }),
    ])
    agreement.value = ag
    audit.value = au
    integrations.value = ints
    crm.value = crmDir
    invoicing.value = invDir
    publishState()
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

async function runAuditSearch(): Promise<void> {
  try {
    audit.value = await props.api.audit(props.name, auditSearch.value.trim() || undefined)
  } catch (err) {
    toast('error', errorMessage(err))
  }
}

async function runSend(): Promise<void> {
  busyAction.value = 'send'
  try {
    await props.api.send(props.name)
    toast('ok', 'Agreement sent and document SHA-256 frozen')
    await refresh()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    busyAction.value = ''
  }
}

async function runVerify(): Promise<void> {
  busyAction.value = 'verify'
  try {
    const res = await props.api.verifyChain(props.name)
    if (res.valid) {
      toast('ok', `Hash chain verified (${res.count} signatures)`)
    } else {
      toast('error', `Chain integrity FAILED at index ${res.brokenAtIndex}: ${res.brokenReason}`)
    }
    await refresh()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    busyAction.value = ''
  }
}

async function submitSign(): Promise<void> {
  signError.value = ''
  const signer = unsignedSigners.value.find(s => s.email === selectedSignerEmail.value)
  if (!signer || !signatureText.value.trim()) {
    signError.value = 'Choose a signer and enter the typed signature.'
    return
  }
  busyAction.value = 'sign'
  try {
    const res = await props.api.sign(props.name, {
      signerName: signer.name,
      signerEmail: signer.email,
      signerRole: signRole.value.trim() || signer.role,
      signatureText: signatureText.value.trim(),
    })
    toast('ok', `Recorded signature for ${signer.name} (${res.signedCount}/${res.signerCount})`)
    signOpen.value = false
    await refresh()
  } catch (err) {
    signError.value = errorMessage(err)
  } finally {
    busyAction.value = ''
  }
}

async function submitVoid(): Promise<void> {
  voidError.value = ''
  if (!voidReason.value.trim()) {
    voidError.value = 'A void reason is required.'
    return
  }
  busyAction.value = 'void'
  try {
    await props.api.voidAgreement(props.name, { reason: voidReason.value.trim() })
    toast('ok', 'Agreement voided')
    voidOpen.value = false
    voidReason.value = ''
    await refresh()
  } catch (err) {
    voidError.value = errorMessage(err)
  } finally {
    busyAction.value = ''
  }
}

async function submitRenew(): Promise<void> {
  renewError.value = ''
  const termMonths = Number.parseInt(renewMonths.value, 10)
  const notice = Number.parseInt(renewNoticeDays.value, 10)
  if (!Number.isFinite(termMonths) || termMonths < 1 || termMonths > 120) {
    renewError.value = 'Term must be between 1 and 120 months.'
    return
  }
  busyAction.value = 'renew'
  try {
    const res = await props.api.renew(props.name, {
      termMonths,
      renewalNoticeDays: Number.isFinite(notice) ? notice : undefined,
    })
    toast('ok', `Renewed until ${res.expiresAt}`)
    renewOpen.value = false
    await refresh()
  } catch (err) {
    renewError.value = errorMessage(err)
  } finally {
    busyAction.value = ''
  }
}

async function confirmDelete(): Promise<void> {
  const ok = await confirmDialog({
    title: 'Delete Agreement',
    message: `Delete "${agreement.value?.spec?.title || props.name}" and purge its PostgreSQL signature chain and audit log?`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  busyAction.value = 'delete'
  try {
    await props.api.deleteAgreement(props.name, agreement.value?.metadata.uid)
    toast('ok', 'Agreement deleted')
    props.go('agreements', undefined, { replace: true })
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    busyAction.value = ''
  }
}

function formatDateTime(iso: string | undefined): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toISOString().replace('T', ' ').slice(0, 19) + ' UTC'
}

watch(state, publishState)
onMounted(() => {
  publishState()
  void refresh()
})
onBeforeUnmount(() => props.ctx.publishViewState?.(null))
</script>

<template>
  <div class="ct-col">
    <a class="ct-notice ct-back-link" :href="href('agreements')" @click="go('agreements', $event)">
      <ArrowLeft :size="14" aria-hidden="true" /> Back to Agreements
    </a>

    <div v-if="cited" class="ct-banner ct-banner--sky">
      <span>Opened from assistant citation: <strong>{{ cited.name }}</strong></span>
      <button class="k-btn k-btn--ghost ct-btn-xs" type="button" @click="emit('dismiss-cited')">Dismiss</button>
    </div>

    <div v-if="loadError" class="ct-banner ct-banner--danger" role="alert">
      <span class="ct-notice"><ShieldAlert :size="14" aria-hidden="true" /> {{ loadError }}</span>
      <button class="k-btn k-btn--ghost" type="button" @click="refresh(true)">Retry</button>
    </div>

    <div v-else-if="loading && !agreement" class="ct-card">Loading agreement…</div>

    <template v-else-if="agreement">
      <div class="ct-header">
        <div>
          <div class="ct-title-row">
            <h1 class="k-resource-page__title" style="margin: 0">{{ agreement.spec?.title || name }}</h1>
            <span class="ct-pill" :class="`ct-pill--${stateTone(state)}`">{{ stateLabel(state) }}</span>
            <span
              v-if="agreement.status?.renewalRisk && agreement.status.renewalRisk !== 'none'"
              class="ct-pill ct-tabular"
              :class="`ct-pill--${renewalTone(agreement.status.renewalRisk)}`"
            >
              {{ renewalLabel(agreement.status.renewalRisk, agreement.status.daysUntilExpiry) }}
            </span>
          </div>
          <p class="ct-subtitle ct-tabular">
            {{ agreement.spec?.counterparty }} &middot; {{ agreement.spec?.category || 'MSA' }} &middot;
            {{ formatCents(agreement.spec?.valueCents, agreement.spec?.currency) }}
          </p>
        </div>
        <div class="ct-header-actions">
          <button class="k-btn k-btn--ghost" type="button" @click="copilotOpen = true">
            <Scale :size="14" aria-hidden="true" />
            Legal Copilot
          </button>
          <button class="k-btn k-btn--ghost" type="button" :disabled="Boolean(busyAction)" @click="redlineOpen = true">
            <FileCheck2 :size="14" aria-hidden="true" />
            Publish Redline &rarr; Worksuite
          </button>
          <button class="k-btn k-btn--ghost" type="button" :disabled="Boolean(busyAction)" @click="runVerify">
            <ShieldCheck :size="14" aria-hidden="true" />
            {{ busyAction === 'verify' ? 'Verifying…' : 'Verify Chain' }}
          </button>
          <button v-if="canSend" class="k-btn k-btn--primary" type="button" :disabled="Boolean(busyAction)" @click="runSend">
            <Send :size="14" aria-hidden="true" />
            Send for Signature
          </button>
          <button v-if="canSign" class="k-btn k-btn--primary" type="button" :disabled="Boolean(busyAction)" @click="openSignModal">
            <PenTool :size="14" aria-hidden="true" />
            Sign Agreement
          </button>
          <button v-if="canRenew" class="k-btn k-btn--ghost" type="button" :disabled="Boolean(busyAction)" @click="renewOpen = true">
            <RefreshCw :size="14" aria-hidden="true" />
            Renew
          </button>
          <button v-if="canVoid" class="k-btn k-btn--danger" type="button" :disabled="Boolean(busyAction)" @click="voidOpen = true">
            <Ban :size="14" aria-hidden="true" />
            Void
          </button>
          <button class="k-btn k-btn--ghost" type="button" :disabled="Boolean(busyAction)" @click="confirmDelete">
            <Trash2 :size="14" aria-hidden="true" />
            Delete
          </button>
        </div>
      </div>

      <ConnectedAppsBar :integrations="integrations" :crm="crm" :invoicing="invoicing" :loading="loading" />

      <div v-if="redlineDoc" class="ct-banner ct-banner--sky">
        <span class="ct-notice">
          <FileCheck2 :size="14" aria-hidden="true" />
          Worksuite Redline published:
          <strong>{{ redlineDocTitle || redlineDoc }}</strong>
          <code class="ct-mono">({{ redlineDocLibrary }}/{{ redlineDoc }})</code>
        </span>
        <button class="k-btn k-btn--ghost ct-btn-xs" type="button" @click="redlineOpen = true">
          Publish Revision
        </button>
      </div>

      <!-- Clause & Signature Stepper -->
      <ClauseSignatureStepper
        :state="state"
        :signers="signers"
        :signed-emails="signedEmails"
        :document-s-h-a256="agreement.spec?.documentSHA256"
        :redline-doc="redlineDoc"
        :chain-valid="chain?.valid !== false"
        :clauses="clauses"
        @jump-body="scrollToBody"
        @open-redline="redlineOpen = true"
      />

      <div class="ct-detail-grid">
        <div class="ct-col">
          <!-- SHA-256 Signature Chain -->
          <section class="ct-card">
            <div class="ct-card-header">
              <h2 class="ct-card-title">SHA-256 Signature Chain</h2>
              <span v-if="chain?.valid !== false" class="ct-pill ct-pill--success ct-tabular">
                <ShieldCheck :size="12" aria-hidden="true" /> Verified ({{ signatures.length }}/{{ signers.length }})
              </span>
              <span v-else class="ct-pill ct-pill--danger ct-tabular">
                <ShieldAlert :size="12" aria-hidden="true" /> Integrity Failed (index {{ chain.brokenAtIndex }})
              </span>
            </div>

            <div v-if="chain && !chain.valid" class="ct-banner ct-banner--danger">
              <span class="ct-notice"><ShieldAlert :size="14" aria-hidden="true" /> {{ chain.brokenReason }}</span>
            </div>

            <div class="ct-tinted-box">
              <dl class="ct-facts">
                <dt>Document SHA-256</dt>
                <dd class="ct-mono">
                  <CopyValue v-if="agreement.spec?.documentSHA256" :value="agreement.spec.documentSHA256" label="Document SHA-256" />
                  <span v-else>—</span>
                </dd>
                <dt>Chain Head</dt>
                <dd class="ct-mono">
                  <CopyValue v-if="chain?.headHash" :value="chain.headHash" label="Chain head hash" />
                  <span v-else>GENESIS</span>
                </dd>
              </dl>
            </div>

            <div v-if="signatures.length === 0" class="ct-subtitle">
              No signatures recorded yet. Chain head rests at <code class="ct-mono">GENESIS</code>.
            </div>
            <div v-else class="ct-chain-list">
              <template v-for="(sig, idx) in signatures" :key="sig.id">
                <div v-if="idx > 0" class="ct-chain-link-arrow">&darr; chained via prevHash</div>
                <div
                  class="ct-chain-node"
                  :class="chain && !chain.valid && idx >= chain.brokenAtIndex ? 'ct-chain-node--broken' : ''"
                >
                  <div class="ct-chain-top">
                    <div>
                      <strong>{{ sig.signerName }}</strong>
                      <span class="ct-pill" style="margin-left: 6px">{{ sig.signerRole }}</span>
                    </div>
                    <span class="ct-sig-script">{{ sig.signatureText }}</span>
                  </div>
                  <div class="ct-subtitle ct-tabular" style="margin: 0; font-size: 11px">
                    {{ sig.signerEmail }} &middot; {{ formatDateTime(sig.signedAt) }}
                    <span v-if="sig.ipHint"> &middot; {{ sig.ipHint }}</span>
                  </div>
                  <div class="ct-chain-hashes">
                    <span>prev: {{ shortHash(sig.prevHash, 12) }}</span>
                    <span>&rarr;</span>
                    <span>hash: {{ shortHash(sig.entryHash, 16) }}</span>
                  </div>
                </div>
              </template>
            </div>
          </section>

          <!-- Rendered Contract Body -->
          <section ref="contractBodyEl" class="ct-card">
            <div class="ct-card-header">
              <h2 class="ct-card-title">Contract Body</h2>
              <button class="k-btn k-btn--ghost ct-btn-xs" type="button" @click="redlineOpen = true">
                <FileCheck2 :size="12" aria-hidden="true" />
                Export Redline Summary
              </button>
            </div>
            <!-- eslint-disable-next-line vue/no-v-html -->
            <div class="ct-doc-body" v-html="renderedBody" />
          </section>
        </div>

        <div class="ct-col">
          <!-- Linked CRM Account & Deals Card -->
          <section class="ct-card">
            <div class="ct-card-header">
              <div class="ct-title-row">
                <Building2 :size="15" class="ct-icon-accent" aria-hidden="true" />
                <h2 class="ct-card-title">Linked CRM Account &amp; Deals</h2>
              </div>
              <span v-if="crmMatch" class="ct-pill ct-pill--sky">{{ crmMatch.account.tier }}</span>
              <span v-else-if="crm?.available" class="ct-pill">Unmatched</span>
              <span v-else class="ct-pill">Off</span>
            </div>

            <template v-if="crmMatch">
              <div class="ct-commercial-grid">
                <div class="ct-commercial-stat">
                  <span class="ct-kpi-label">CRM Live ARR</span>
                  <strong class="ct-commercial-val ct-tabular">
                    {{ formatCents(crmMatch.account.arrCents, 'USD') }}
                  </strong>
                  <span class="ct-cell-sub">{{ crmMatch.account.displayName }}</span>
                </div>
                <div class="ct-commercial-stat">
                  <span class="ct-kpi-label">Open Pipeline</span>
                  <strong class="ct-commercial-val ct-tabular">
                    {{ formatCents(crmMatch.openPipelineCents, 'USD') }}
                  </strong>
                  <span class="ct-cell-sub ct-tabular">
                    Health {{ crmMatch.account.healthScore ?? '—' }}/100
                  </span>
                </div>
              </div>

              <dl class="ct-facts">
                <dt>Account</dt>
                <dd>{{ crmMatch.account.displayName }} <span class="ct-mono ct-cell-sub">({{ crmMatch.account.name }})</span></dd>
                <dt>Contract vs ARR</dt>
                <dd class="ct-tabular">
                  <span v-if="crmMatch.varianceCents === 0" class="ct-pill ct-pill--success">Exact match</span>
                  <span v-else class="ct-pill ct-pill--warning">
                    {{ crmMatch.varianceCents > 0 ? '+' : '' }}{{ formatCents(crmMatch.varianceCents, agreement.spec?.currency) }}
                  </span>
                </dd>
                <dt v-if="crmMatch.account.owner">CRM Owner</dt>
                <dd v-if="crmMatch.account.owner">{{ crmMatch.account.owner }}</dd>
              </dl>

              <div v-if="crmMatch.deals.length > 0" class="ct-linked-list">
                <div v-for="deal in crmMatch.deals" :key="deal.name" class="ct-linked-row">
                  <div class="ct-linked-row__main">
                    <strong>{{ deal.displayName }}</strong>
                    <span class="ct-cell-sub ct-tabular">
                      {{ deal.expectedCloseDate ? `Close ${deal.expectedCloseDate}` : deal.name }}
                      <template v-if="deal.probability !== undefined"> &middot; {{ deal.probability }}%</template>
                    </span>
                  </div>
                  <div class="ct-linked-row__end">
                    <span class="ct-tabular ct-linked-amount">{{ formatCents(deal.amountCents, deal.currency) }}</span>
                    <span class="ct-pill" :class="deal.stage === 'closed-won' ? 'ct-pill--success' : deal.stage === 'negotiation' ? 'ct-pill--warning' : 'ct-pill--sky'">
                      {{ deal.stage }}
                    </span>
                  </div>
                </div>
              </div>
              <p v-else class="ct-subtitle" style="margin: 0">No open CRM deals linked to this account yet.</p>
            </template>

            <p v-else-if="crm?.available" class="ct-subtitle" style="margin: 0">
              CRM is connected ({{ crm.accounts.length }} accounts), but no account matches "{{ agreement.spec?.counterparty }}".
            </p>
            <p v-else class="ct-subtitle" style="margin: 0">
              {{ crm?.reason || 'Bind crm.samples.railgrid.ai in this workspace to correlate agreements against live CRM Account ARR and Deals.' }}
            </p>
          </section>

          <!-- Linked Invoicing & AR Status Card -->
          <section class="ct-card">
            <div class="ct-card-header">
              <div class="ct-title-row">
                <Receipt :size="15" class="ct-icon-accent" aria-hidden="true" />
                <h2 class="ct-card-title">Invoicing &amp; AR Status</h2>
              </div>
              <span
                v-if="invoicingMatch"
                class="ct-pill"
                :class="invoicingMatch.arStatus === 'overdue' ? 'ct-pill--danger' : invoicingMatch.arStatus === 'open' ? 'ct-pill--warning' : 'ct-pill--success'"
              >
                {{ invoicingMatch.arStatus === 'overdue' ? `Overdue (${invoicingMatch.overdueCount})` : invoicingMatch.arStatus }}
              </span>
              <span v-else-if="invoicing?.available" class="ct-pill">Unmatched</span>
              <span v-else class="ct-pill">Off</span>
            </div>

            <template v-if="invoicingMatch">
              <div class="ct-commercial-grid">
                <div class="ct-commercial-stat">
                  <span class="ct-kpi-label">Open AR Balance</span>
                  <strong
                    class="ct-commercial-val ct-tabular"
                    :class="invoicingMatch.overdueCount > 0 ? 'ct-text-danger' : ''"
                  >
                    {{ formatCents(invoicingMatch.openBalanceCents, invoicingMatch.customer.currency) }}
                  </strong>
                  <span class="ct-cell-sub ct-tabular">Net {{ invoicingMatch.customer.paymentTermsDays }}d terms</span>
                </div>
                <div class="ct-commercial-stat">
                  <span class="ct-kpi-label">Total Collected</span>
                  <strong class="ct-commercial-val ct-tabular">
                    {{ formatCents(invoicingMatch.totalPaidCents, invoicingMatch.customer.currency) }}
                  </strong>
                  <span class="ct-cell-sub ct-tabular">{{ pluralize(invoicingMatch.invoices.length, 'invoice') }}</span>
                </div>
              </div>

              <div v-if="invoicingMatch.invoices.length > 0" class="ct-linked-list">
                <div v-for="inv in invoicingMatch.invoices.slice(0, 4)" :key="inv.name" class="ct-linked-row">
                  <div class="ct-linked-row__main">
                    <strong class="ct-mono">{{ inv.invoiceNumber }}</strong>
                    <span class="ct-cell-sub ct-tabular">
                      Due {{ inv.dueAt || '—' }}
                      <template v-if="inv.overdue && inv.daysPastDue > 0"> &middot; {{ inv.daysPastDue }}d past due</template>
                    </span>
                  </div>
                  <div class="ct-linked-row__end">
                    <span class="ct-tabular ct-linked-amount">{{ formatCents(inv.totalCents, inv.currency) }}</span>
                    <span
                      class="ct-pill"
                      :class="inv.overdue ? 'ct-pill--danger' : inv.state === 'paid' ? 'ct-pill--success' : 'ct-pill--warning'"
                    >
                      {{ inv.overdue ? 'Overdue' : inv.state }}
                    </span>
                  </div>
                </div>
              </div>
            </template>

            <p v-else-if="invoicing?.available" class="ct-subtitle" style="margin: 0">
              Invoicing is connected ({{ invoicing.customers.length }} customers), but none match "{{ agreement.spec?.counterparty }}".
            </p>
            <p v-else class="ct-subtitle" style="margin: 0">
              {{ invoicing?.reason || 'Bind invoicing.samples.railgrid.ai to surface open balances and overdue invoices before renewal.' }}
            </p>
          </section>

          <!-- Code PRs (shown when Code add-on is connected) -->
          <section v-if="integrations?.code.available && codePRs.length > 0" class="ct-card">
            <div class="ct-card-header">
              <div class="ct-title-row">
                <GitBranch :size="15" class="ct-icon-accent" aria-hidden="true" />
                <h2 class="ct-card-title">Legal &amp; Policy Repo PRs</h2>
              </div>
              <span class="ct-pill ct-pill--sky ct-tabular">{{ pluralize(codePRs.length, 'PR') }}</span>
            </div>
            <div class="ct-linked-list">
              <div v-for="pr in codePRs" :key="pr.name" class="ct-linked-row">
                <div class="ct-linked-row__main">
                  <strong>{{ pr.title || pr.name }}</strong>
                  <span class="ct-cell-sub ct-mono">{{ pr.repositoryRef || 'repo' }}<template v-if="pr.number"> #{{ pr.number }}</template></span>
                </div>
                <span class="ct-pill" :class="pr.merged ? 'ct-pill--success' : 'ct-pill--sky'">
                  {{ pr.merged ? 'Merged' : pr.phase || 'Open' }}
                </span>
              </div>
            </div>
          </section>

          <!-- Agreement Metadata -->
          <section class="ct-card">
            <h2 class="ct-card-title">Agreement Metadata</h2>
            <dl class="ct-facts">
              <dt>Resource</dt>
              <dd class="ct-mono">{{ agreement.metadata.name }}</dd>
              <dt>Counterparty</dt>
              <dd>{{ agreement.spec?.counterparty }}</dd>
              <dt>Owner</dt>
              <dd>{{ agreement.spec?.owner || '—' }}</dd>
              <dt>Template</dt>
              <dd>{{ agreement.spec?.templateRef || '—' }}</dd>
              <dt>Effective</dt>
              <dd class="ct-tabular">{{ agreement.spec?.effectiveDate || '—' }}</dd>
              <dt>Expires</dt>
              <dd class="ct-tabular">{{ agreement.spec?.expiresAt || '—' }}</dd>
              <dt>Auto-Renew</dt>
              <dd class="ct-tabular">{{ agreement.spec?.autoRenew ? `Yes (${agreement.spec?.renewalNoticeDays ?? 60}d notice)` : 'No' }}</dd>
              <dt>Required</dt>
              <dd>{{ signerCountText(signers.length) }}</dd>
            </dl>
          </section>

          <section class="ct-card">
            <h2 class="ct-card-title">Signers ({{ signedEmails.size }}/{{ signers.length }})</h2>
            <div v-if="signers.length === 0" class="ct-subtitle">No required signers configured.</div>
            <div v-else class="ct-chain-list">
              <div v-for="s in signers" :key="s.email" class="ct-chain-node ct-chain-node--row">
                <div>
                  <strong style="font-size: 13px">{{ s.name }}</strong>
                  <span class="ct-cell-sub">{{ s.role }} &middot; {{ s.email }}</span>
                </div>
                <span v-if="signedEmails.has(s.email.toLowerCase())" class="ct-pill ct-pill--success">Signed</span>
                <span v-else class="ct-pill ct-pill--warning">Pending</span>
              </div>
            </div>
          </section>

          <!-- Immutable Event Log -->
          <section class="ct-card">
            <div class="ct-card-header">
              <h2 class="ct-card-title">Immutable Audit Log</h2>
              <form class="ct-audit-search" @submit.prevent="runAuditSearch">
                <input
                  v-model="auditSearch"
                  class="k-input ct-audit-input"
                  type="search"
                  placeholder="Filter events…"
                  aria-label="Filter audit events"
                />
                <button class="k-btn k-btn--ghost ct-btn-xs" type="submit" aria-label="Search audit events">
                  <Search :size="12" aria-hidden="true" />
                </button>
              </form>
            </div>
            <div v-if="events.length === 0" class="ct-subtitle">No audit events recorded yet.</div>
            <ul v-else class="ct-timeline">
              <li v-for="ev in events" :key="ev.id">
                <div class="ct-timeline-head">
                  <span class="ct-pill" :class="ev.eventType === 'redline_published' ? 'ct-pill--sky' : ev.eventType === 'signed' ? 'ct-pill--success' : ''">
                    {{ ev.eventType }}
                  </span>
                  <span class="ct-timeline-ts ct-tabular">
                    {{ formatDateTime(ev.createdAt) }}
                  </span>
                </div>
                <div class="ct-timeline-detail">{{ ev.detail }}</div>
                <div class="ct-cell-sub">Actor: {{ ev.actor }}</div>
              </li>
            </ul>
          </section>
        </div>
      </div>
    </template>

    <!-- Sign Agreement Modal -->
    <ModalDialog
      :open="signOpen"
      panel-class="ct-modal-panel"
      title="Sign Agreement"
      description="Append a cryptographically chained SHA-256 signature to this agreement."
      size="md"
      :busy="busyAction === 'sign'"
      @close="signOpen = false"
    >
      <form class="ct-col" style="gap: 12px" @submit.prevent="submitSign">
        <div class="ct-field">
          <label class="ct-field-label">Authorized Signer</label>
          <FormSelect :model-value="selectedSignerEmail" :options="signerSelectOptions" @update:model-value="onSignerSelect" />
        </div>
        <div class="ct-field">
          <label class="ct-field-label" for="ct-sign-role">Role</label>
          <input id="ct-sign-role" v-model="signRole" class="k-input" required />
        </div>
        <div class="ct-field ct-tinted-box">
          <label class="ct-field-label" for="ct-sign-text">Typed Legal Signature</label>
          <input id="ct-sign-text" v-model="signatureText" class="k-input ct-sig-script" placeholder="Type full legal name" required />
        </div>
        <p v-if="signError" class="ct-inline-error" role="alert">{{ signError }}</p>
        <div class="ct-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" @click="signOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="busyAction === 'sign'">
            {{ busyAction === 'sign' ? 'Signing…' : 'Append Signed Hash' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <!-- Void Modal -->
    <ModalDialog
      :open="voidOpen"
      panel-class="ct-modal-panel"
      title="Void Agreement"
      description="Provide a required reason for voiding this agreement. This action is logged permanently."
      size="sm"
      :busy="busyAction === 'void'"
      @close="voidOpen = false"
    >
      <form class="ct-col" style="gap: 12px" @submit.prevent="submitVoid">
        <div class="ct-field">
          <label class="ct-field-label" for="ct-void-reason">Reason</label>
          <textarea id="ct-void-reason" v-model="voidReason" class="k-input" rows="3" placeholder="Superseded by revised Order Form" required />
        </div>
        <p v-if="voidError" class="ct-inline-error" role="alert">{{ voidError }}</p>
        <div class="ct-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" @click="voidOpen = false">Cancel</button>
          <button class="k-btn k-btn--danger-solid" type="submit" :disabled="busyAction === 'void'">Void Agreement</button>
        </div>
      </form>
    </ModalDialog>

    <!-- Renew Modal -->
    <ModalDialog
      :open="renewOpen"
      panel-class="ct-modal-panel"
      title="Renew Agreement"
      description="Extend the expiration date and optionally update the notice window."
      size="sm"
      :busy="busyAction === 'renew'"
      @close="renewOpen = false"
    >
      <form class="ct-col" style="gap: 12px" @submit.prevent="submitRenew">
        <div class="ct-field">
          <label class="ct-field-label" for="ct-renew-months">Extension Term (months)</label>
          <input id="ct-renew-months" v-model="renewMonths" class="k-input" type="number" min="1" max="120" required />
        </div>
        <div class="ct-field">
          <label class="ct-field-label" for="ct-renew-notice">Renewal Notice Days</label>
          <input id="ct-renew-notice" v-model="renewNoticeDays" class="k-input" type="number" min="0" max="365" />
        </div>
        <p v-if="renewError" class="ct-inline-error" role="alert">{{ renewError }}</p>
        <div class="ct-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" @click="renewOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="busyAction === 'renew'">Confirm Renewal</button>
        </div>
      </form>
    </ModalDialog>

    <!-- Publish Redline -> Worksuite Modal -->
    <PublishRedlineModal
      :open="redlineOpen"
      :api="api"
      :ctx="ctx"
      :agreement="agreement"
      :integrations="integrations"
      :crm-match="crmMatch"
      :invoicing-match="invoicingMatch"
      @close="redlineOpen = false"
      @published="refresh(false)"
    />

    <!-- Slide-Over Legal / Deal-Desk Copilot -->
    <LegalCopilotDrawer
      :open="copilotOpen"
      :ctx="ctx"
      :integrations="integrations"
      :agreement="agreement"
      :crm-match="crmMatch"
      :invoicing-match="invoicingMatch"
      @close="copilotOpen = false"
    />
  </div>
</template>
