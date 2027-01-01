<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import {
  CalendarClock,
  Download,
  FileCheck2,
  FileSignature,
  Plus,
  RefreshCw,
  Scale,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  CATEGORIES,
  GROUP,
  STATES,
  VERSION,
  formatCents,
  formatCompactCurrency,
  renewalLabel,
  renewalTone,
  signerCountText,
  slugifyName,
  stateLabel,
  stateTone,
  type Agreement,
  type AgreementSummary,
  type ContractCategory,
  type ContractTemplate,
  type IntegrationsResponse,
  type OverviewResponse,
} from '../addon'
import { errorMessage, type ContractsAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import LegalCopilotDrawer from '../components/LegalCopilotDrawer.vue'
import RenewalCalendarChart from '../components/RenewalCalendarChart.vue'
import type { ContractsContext } from '../context'
import { DEMO_TEMPLATES, buildDemoAgreements } from '../demoData'
import {
  buildAgreementsCSV,
  downloadTextFile,
  matchAgreementCRM,
  matchAgreementInvoicing,
  probeCRMDirectory,
  probeInvoicingDirectory,
  type CRMDirectory,
  type InvoicingDirectory,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: ContractsAPI
  ctx: ContractsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const loading = ref(true)
const seeding = ref(false)
const loadError = ref('')
const overview = ref<OverviewResponse | null>(null)
const templates = ref<ContractTemplate[]>([])
const integrations = ref<IntegrationsResponse | null>(null)
const crm = ref<CRMDirectory | null>(null)
const invoicing = ref<InvoicingDirectory | null>(null)

const search = ref('')
const stateFilter = ref('all')
const categoryFilter = ref('all')
const selectedBucket = ref('')
const copilotOpen = ref(false)

const stateOptions: FormSelectOption[] = [
  { value: 'all', label: 'All states' },
  ...STATES.map(s => ({ value: s, label: stateLabel(s) })),
]

const categoryOptions: FormSelectOption[] = [
  { value: 'all', label: 'All categories' },
  ...CATEGORIES.map(c => ({ value: c, label: c })),
]

const formCategoryOptions: FormSelectOption[] = CATEGORIES.map(c => ({ value: c, label: c }))

const templateOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'No template (blank)' },
  ...templates.value.map(t => ({
    value: t.metadata.name,
    label: `${t.spec?.displayName || t.metadata.name} (${t.spec?.category || 'MSA'})`,
  })),
])

function matchesBucket(item: AgreementSummary, bucketKey: string): boolean {
  if (!bucketKey) return true
  if (item.state === 'draft' || item.state === 'voided') return false
  if (bucketKey === 'expired') {
    return item.renewalRisk === 'expired' || (item.daysUntilExpiry !== undefined && item.daysUntilExpiry < 0)
  }
  const exp = (item.expiresAt ?? '').slice(0, 7)
  return exp === bucketKey && item.renewalRisk !== 'expired'
}

const filtered = computed<AgreementSummary[]>(() => {
  const list = overview.value?.agreements ?? []
  const q = search.value.trim().toLowerCase()
  return list.filter(item => {
    if (stateFilter.value !== 'all' && item.state !== stateFilter.value) return false
    if (categoryFilter.value !== 'all' && item.category !== categoryFilter.value) return false
    if (!matchesBucket(item, selectedBucket.value)) return false
    if (!q) return true
    return (
      item.title.toLowerCase().includes(q) ||
      item.counterparty.toLowerCase().includes(q) ||
      item.name.toLowerCase().includes(q) ||
      (item.owner ?? '').toLowerCase().includes(q)
    )
  })
})

const crmMatchedSummary = computed(() => {
  if (!crm.value?.available) return null
  const list = overview.value?.agreements ?? []
  let matchedCount = 0
  let totalARRCents = 0
  const seenAccounts = new Set<string>()
  for (const ag of list) {
    const m = matchAgreementCRM(crm.value, ag)
    if (m) {
      matchedCount++
      if (!seenAccounts.has(m.account.name)) {
        seenAccounts.add(m.account.name)
        totalARRCents += m.account.arrCents
      }
    }
  }
  return { matchedCount, totalARRCents }
})

const invoicingAlertCount = computed(() => {
  if (!invoicing.value?.available) return 0
  return invoicing.value.invoices.filter(inv => inv.overdue && inv.balanceDueCents > 0).length
})

const createOpen = ref(false)
const creating = ref(false)
const createError = ref('')
const formTitle = ref('')
const formTemplate = ref('')
const formCounterparty = ref('')
const formCounterpartyEmail = ref('')
const formOwner = ref('')
const formCategory = ref<ContractCategory>('MSA')
const formValueDollars = ref('25000')
const formCurrency = ref('USD')
const formExpiresAt = ref(defaultExpiry(365))
const formAutoRenew = ref(true)
const formBody = ref('')
const formSignersText = ref('Jane Doe <jane@counterparty.example> [Customer]\nAlex Counsel <legal@company.example> [Legal]')

function defaultExpiry(days: number): string {
  const d = new Date()
  d.setUTCDate(d.getUTCDate() + days)
  return d.toISOString().slice(0, 10)
}

function applyTemplateSelection(tmplName: string): void {
  formTemplate.value = tmplName
  const t = templates.value.find(item => item.metadata.name === tmplName)
  if (!t) return
  if (t.spec?.category) formCategory.value = t.spec.category
  if (t.spec?.bodyMarkdown) formBody.value = t.spec.bodyMarkdown
  if (t.spec?.autoRenewDefault !== undefined) formAutoRenew.value = t.spec.autoRenewDefault
}

function parseSigners(text: string): Array<{ name: string; email: string; role: string }> {
  const out: Array<{ name: string; email: string; role: string }> = []
  for (const line of text.split('\n')) {
    const trimmed = line.trim()
    if (!trimmed) continue
    const match = trimmed.match(/^(.+?)\s*<([^>]+)>\s*(?:\[([^\]]+)\])?$/)
    if (match) {
      out.push({
        name: match[1].trim(),
        email: match[2].trim().toLowerCase(),
        role: (match[3] || 'Signer').trim(),
      })
    } else if (trimmed.includes('@')) {
      const email = trimmed.toLowerCase()
      out.push({ name: email.split('@')[0], email, role: 'Signer' })
    }
  }
  return out
}

function publishState(): void {
  props.ctx.publishViewState?.({
    mode: 'agreements-portfolio',
    location: {
      stateFilter: stateFilter.value,
      categoryFilter: categoryFilter.value,
      totalAgreements: overview.value?.totalAgreements ?? 0,
      acvAtRiskCents: overview.value?.acvAtRiskCents ?? 0,
    },
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['contracts', 'legal'] } : {}),
  })
}

async function refresh(forceCompanions = false): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [ov, tpls, ints, crmDir, invDir] = await Promise.all([
      props.api.overview(),
      props.api.listTemplates(),
      props.api.integrations().catch(() => null),
      probeCRMDirectory(props.ctx, { force: forceCompanions }),
      probeInvoicingDirectory(props.ctx, { force: forceCompanions }),
    ])
    overview.value = ov
    templates.value = tpls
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

function exportCSV(): void {
  const rows = filtered.value
  if (rows.length === 0) {
    toast('info', 'No agreements to export')
    return
  }
  const csv = buildAgreementsCSV(rows, crm.value, invoicing.value)
  const stamp = new Date().toISOString().slice(0, 10)
  downloadTextFile(csv, `contracts-portfolio-${stamp}.csv`, 'text/csv;charset=utf-8')
  toast('ok', `Exported ${rows.length} ${rows.length === 1 ? 'agreement' : 'agreements'} to CSV`)
}

async function submitCreate(): Promise<void> {
  createError.value = ''
  const title = formTitle.value.trim()
  const counterparty = formCounterparty.value.trim()
  if (!title || !counterparty) {
    createError.value = 'Title and counterparty are required.'
    return
  }
  const dollars = Number.parseFloat(formValueDollars.value || '0')
  const valueCents = Number.isFinite(dollars) && dollars >= 0 ? Math.round(dollars * 100) : 0
  const signers = parseSigners(formSignersText.value)
  const name = slugifyName(title)

  const ag: Agreement = {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Agreement',
    metadata: { name },
    spec: {
      title,
      templateRef: formTemplate.value || undefined,
      counterparty,
      counterpartyEmail: formCounterpartyEmail.value.trim() || undefined,
      owner: formOwner.value.trim() || undefined,
      category: formCategory.value,
      valueCents,
      currency: formCurrency.value.trim().toUpperCase() || 'USD',
      state: 'draft',
      effectiveDate: new Date().toISOString().slice(0, 10),
      expiresAt: formExpiresAt.value.trim() || undefined,
      autoRenew: formAutoRenew.value,
      renewalNoticeDays: 60,
      signers,
      bodyMarkdown: formBody.value.trim() || `# ${title}\n\nAgreement between Provider and ${counterparty}.`,
    },
  }

  creating.value = true
  try {
    await props.api.createAgreement(ag)
    toast('ok', `Created agreement "${title}"`)
    createOpen.value = false
    formTitle.value = ''
    formCounterparty.value = ''
    formCounterpartyEmail.value = ''
    await refresh()
    props.go(`agreements/${encodeURIComponent(name)}`)
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    creating.value = false
  }
}

async function seedDemo(): Promise<void> {
  seeding.value = true
  loadError.value = ''
  try {
    for (const tpl of DEMO_TEMPLATES) {
      try {
        await props.api.createTemplate(tpl)
      } catch (err) {
        if (!errorMessage(err).toLowerCase().includes('already exists')) throw err
      }
    }
    for (const plan of buildDemoAgreements()) {
      const name = plan.agreement.metadata.name
      let exists = false
      try {
        await props.api.createAgreement(plan.agreement)
      } catch (err) {
        if (errorMessage(err).toLowerCase().includes('already exists')) {
          exists = true
        } else {
          throw err
        }
      }
      if (!exists && plan.sendAfterCreate) {
        await props.api.send(name, { note: 'Seeded demo workspace' })
        for (const sig of plan.signatures) {
          await props.api.sign(name, sig)
        }
      }
    }
    toast('ok', 'Seeded 2 templates and 4 agreements with verified SHA-256 chains')
    await refresh(true)
  } catch (err) {
    loadError.value = errorMessage(err)
    toast('error', `Seed failed: ${errorMessage(err)}`)
  } finally {
    seeding.value = false
  }
}

function rowCRM(item: AgreementSummary) {
  return matchAgreementCRM(crm.value, item)
}

function rowInvoicing(item: AgreementSummary) {
  return matchAgreementInvoicing(invoicing.value, item)
}

watch([stateFilter, categoryFilter, selectedBucket], publishState)
onMounted(() => {
  publishState()
  void refresh()
})
onBeforeUnmount(() => props.ctx.publishViewState?.(null))
</script>

<template>
  <div class="ct-header">
    <div>
      <div class="ct-title-row">
        <h1 class="k-resource-page__title" style="margin: 0">Contracts</h1>
        <span class="ct-pill ct-pill--sky">SHA-256 Tamper-Evident</span>
      </div>
      <p class="ct-subtitle">Commercial CLM, chained e-signatures, renewal ACV-at-risk tracking, and Worksuite redlines.</p>
    </div>
    <div class="ct-header-actions">
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="refresh(true)">
        <RefreshCw :size="14" aria-hidden="true" />
        Refresh
      </button>
      <a class="k-btn k-btn--ghost" :href="href('renewals')" @click="go('renewals', $event)">
        <CalendarClock :size="14" aria-hidden="true" />
        Renewals &amp; Templates
      </a>
      <button class="k-btn k-btn--ghost" type="button" :disabled="filtered.length === 0" @click="exportCSV">
        <Download :size="14" aria-hidden="true" />
        Export CSV
      </button>
      <button class="k-btn k-btn--ghost" type="button" @click="copilotOpen = true">
        <Scale :size="14" aria-hidden="true" />
        Legal Copilot
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemo">
        <Sparkles :size="14" aria-hidden="true" />
        {{ seeding ? 'Seeding…' : 'Seed Demo' }}
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="createOpen = true">
        <Plus :size="14" aria-hidden="true" />
        New Agreement
      </button>
    </div>
  </div>

  <ConnectedAppsBar :integrations="integrations" :crm="crm" :invoicing="invoicing" :loading="loading" />

  <div v-if="loadError" class="ct-banner ct-banner--danger" role="alert">
    <span class="ct-notice"><ShieldAlert :size="14" aria-hidden="true" /> {{ loadError }}</span>
    <button class="k-btn k-btn--ghost" type="button" @click="refresh(true)">Retry</button>
  </div>

  <div class="ct-kpi-grid">
    <div class="ct-kpi-card">
      <span class="ct-kpi-label">Executed Value</span>
      <span class="ct-kpi-value ct-tabular">{{ formatCents(overview?.totalActiveValueCents, 'USD') }}</span>
      <span class="ct-kpi-meta ct-tabular">
        {{ overview?.executedCount ?? 0 }} signed {{ (overview?.executedCount ?? 0) === 1 ? 'agreement' : 'agreements' }}
        <template v-if="crmMatchedSummary && crmMatchedSummary.matchedCount > 0">
          &middot; CRM ARR {{ formatCompactCurrency(crmMatchedSummary.totalARRCents, 'USD') }}
        </template>
      </span>
    </div>
    <div class="ct-kpi-card">
      <span class="ct-kpi-label">Awaiting Signature</span>
      <span class="ct-kpi-value ct-tabular">{{ overview?.awaitingSignature ?? 0 }}</span>
      <span class="ct-kpi-meta ct-tabular">{{ formatCents(overview?.pipelineValueCents, 'USD') }} in signature pipeline</span>
    </div>
    <div class="ct-kpi-card">
      <span class="ct-kpi-label">ACV at Risk (&le; 90d)</span>
      <span
        class="ct-kpi-value ct-tabular"
        :class="(overview?.acvAtRiskCents ?? 0) > 0 ? 'ct-kpi-value--warning' : ''"
      >
        {{ formatCents(overview?.acvAtRiskCents, 'USD') }}
      </span>
      <span class="ct-kpi-meta ct-tabular">
        {{ overview?.expiringSoonCount ?? 0 }} expiring &middot; {{ overview?.expiredCount ?? 0 }} expired
      </span>
    </div>
    <div class="ct-kpi-card">
      <span class="ct-kpi-label">Chain Integrity</span>
      <span class="ct-kpi-value ct-tabular">
        {{ overview?.chainVerifiedCount ?? 0 }}/{{ overview?.totalAgreements ?? 0 }}
      </span>
      <span v-if="(overview?.chainBrokenCount ?? 0) > 0" class="ct-notice ct-text-danger">
        <ShieldAlert :size="13" aria-hidden="true" /> {{ overview?.chainBrokenCount }} tampered
      </span>
      <span v-else class="ct-notice ct-text-success">
        <ShieldCheck :size="13" aria-hidden="true" /> All chains verified
        <template v-if="invoicingAlertCount > 0">
          &middot; <span class="ct-text-danger ct-tabular">{{ invoicingAlertCount }} AR overdue</span>
        </template>
      </span>
    </div>
  </div>

  <RenewalCalendarChart
    v-if="overview?.renewalCalendar?.length"
    :buckets="overview.renewalCalendar"
    :acv-at-risk-cents="overview.acvAtRiskCents ?? 0"
    :auto-renew-count="overview.autoRenewCount ?? 0"
    :manual-renew-count="overview.manualRenewCount ?? 0"
    :selected-key="selectedBucket"
    @select-bucket="selectedBucket = $event"
  />

  <div class="ct-toolbar">
    <div class="ct-filters">
      <input
        v-model="search"
        class="k-input ct-search"
        type="search"
        placeholder="Search title, counterparty, owner…"
        aria-label="Search agreements"
      />
      <div class="ct-filter-select">
        <FormSelect v-model="stateFilter" :options="stateOptions" aria-label="Filter by state" />
      </div>
      <div class="ct-filter-select">
        <FormSelect v-model="categoryFilter" :options="categoryOptions" aria-label="Filter by category" />
      </div>
    </div>
    <span class="ct-subtitle ct-tabular" style="margin: 0">
      {{ filtered.length }} of {{ overview?.totalAgreements ?? 0 }} shown
    </span>
  </div>

  <div class="ct-table-wrap">
    <div v-if="loading && !overview" class="ct-empty">Loading agreements…</div>
    <div v-else-if="filtered.length === 0" class="ct-empty">
      <FileSignature :size="28" aria-hidden="true" />
      <p style="margin: 0">
        {{ (overview?.totalAgreements ?? 0) === 0 ? 'No contracts in this workspace yet.' : 'No agreements match your filters.' }}
      </p>
      <div v-if="(overview?.totalAgreements ?? 0) === 0" class="ct-header-actions">
        <button class="k-btn k-btn--primary" type="button" :disabled="seeding" @click="seedDemo">
          <Sparkles :size="14" aria-hidden="true" />
          {{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="createOpen = true">New Agreement</button>
      </div>
    </div>
    <table v-else class="k-table">
      <thead>
        <tr>
          <th>Agreement</th>
          <th>Counterparty</th>
          <th class="ct-num">Value</th>
          <th>Signatures</th>
          <th>Renewal</th>
          <th>Chain</th>
          <th>State</th>
          <th class="ct-num">Action</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="item in filtered" :key="item.name">
          <td class="ct-wrap">
            <a class="ct-link" :href="href(`agreements/${encodeURIComponent(item.name)}`)" @click="go(`agreements/${encodeURIComponent(item.name)}`, $event)">
              {{ item.title }}
            </a>
            <div class="ct-cell-meta-row">
              <span class="ct-cell-sub">{{ item.category }} &middot; {{ item.name }}</span>
              <span v-if="item.redlineDoc" class="ct-pill ct-pill--sky" :title="`Worksuite doc: ${item.redlineDoc}`">
                <FileCheck2 :size="11" aria-hidden="true" /> Worksuite
              </span>
            </div>
          </td>
          <td class="ct-wrap">
            <span>{{ item.counterparty }}</span>
            <span v-if="item.owner" class="ct-cell-sub">{{ item.owner }}</span>
            <div v-if="rowCRM(item) || rowInvoicing(item)" class="ct-cell-meta-row">
              <span v-if="rowCRM(item)" class="ct-pill ct-pill--sky ct-tabular">
                CRM ARR {{ formatCompactCurrency(rowCRM(item)!.account.arrCents, 'USD') }}
              </span>
              <span
                v-if="rowInvoicing(item)"
                class="ct-pill ct-tabular"
                :class="rowInvoicing(item)!.arStatus === 'overdue' ? 'ct-pill--danger' : rowInvoicing(item)!.arStatus === 'open' ? 'ct-pill--warning' : 'ct-pill--success'"
              >
                AR: {{ rowInvoicing(item)!.arStatus === 'overdue' ? `Overdue (${rowInvoicing(item)!.overdueCount})` : rowInvoicing(item)!.arStatus }}
              </span>
            </div>
          </td>
          <td class="ct-num ct-tabular">{{ formatCents(item.valueCents, item.currency) }}</td>
          <td>
            <span class="ct-pill ct-tabular" :class="item.signerCount > 0 && item.signedCount >= item.signerCount ? 'ct-pill--success' : ''">
              {{ item.signedCount }}/{{ item.signerCount }}
            </span>
            <span class="ct-cell-sub">{{ signerCountText(item.signerCount) }}</span>
          </td>
          <td>
            <span v-if="item.renewalRisk !== 'none'" class="ct-pill ct-tabular" :class="`ct-pill--${renewalTone(item.renewalRisk)}`">
              {{ renewalLabel(item.renewalRisk, item.daysUntilExpiry) }}
            </span>
            <span v-else class="ct-cell-sub ct-tabular">{{ item.expiresAt || '—' }}</span>
          </td>
          <td>
            <span v-if="item.chainValid" class="ct-pill ct-pill--success">
              <ShieldCheck :size="12" aria-hidden="true" /> Verified
            </span>
            <span v-else class="ct-pill ct-pill--danger">
              <ShieldAlert :size="12" aria-hidden="true" /> Broken
            </span>
          </td>
          <td>
            <span class="ct-pill" :class="`ct-pill--${stateTone(item.state)}`">{{ stateLabel(item.state) }}</span>
          </td>
          <td class="ct-num">
            <a
              class="k-btn k-btn--ghost ct-btn-xs"
              :href="href(`agreements/${encodeURIComponent(item.name)}`)"
              @click="go(`agreements/${encodeURIComponent(item.name)}`, $event)"
            >
              Open
            </a>
          </td>
        </tr>
      </tbody>
    </table>
  </div>

  <ModalDialog
    :open="createOpen"
    panel-class="ct-modal-panel"
    title="New Agreement"
    description="Create a draft contract with required signers and renewal terms."
    size="lg"
    :busy="creating"
    @close="createOpen = false"
  >
    <form class="ct-form-grid" @submit.prevent="submitCreate">
      <div class="ct-field ct-form-full">
        <label class="ct-field-label" for="ct-new-title">Title</label>
        <input id="ct-new-title" v-model="formTitle" class="k-input" placeholder="Acme Corp Enterprise MSA" required />
      </div>
      <div class="ct-field">
        <label class="ct-field-label">Template</label>
        <FormSelect :model-value="formTemplate" :options="templateOptions" @update:model-value="applyTemplateSelection" />
      </div>
      <div class="ct-field">
        <label class="ct-field-label">Category</label>
        <FormSelect v-model="formCategory" :options="formCategoryOptions" />
      </div>
      <div class="ct-field">
        <label class="ct-field-label" for="ct-new-cp">Counterparty</label>
        <input id="ct-new-cp" v-model="formCounterparty" class="k-input" placeholder="Acme Corp" required />
      </div>
      <div class="ct-field">
        <label class="ct-field-label" for="ct-new-cp-email">Counterparty Email</label>
        <input id="ct-new-cp-email" v-model="formCounterpartyEmail" class="k-input" type="email" placeholder="legal@acme.example" />
      </div>
      <div class="ct-field">
        <label class="ct-field-label" for="ct-new-owner">Internal Owner</label>
        <input id="ct-new-owner" v-model="formOwner" class="k-input" placeholder="owner@company.example" />
      </div>
      <div class="ct-field">
        <label class="ct-field-label" for="ct-new-value">Contract Value ({{ formCurrency }})</label>
        <input id="ct-new-value" v-model="formValueDollars" class="k-input" type="number" min="0" step="0.01" />
      </div>
      <div class="ct-field">
        <label class="ct-field-label" for="ct-new-expiry">Expires At</label>
        <input id="ct-new-expiry" v-model="formExpiresAt" class="k-input" type="date" />
      </div>
      <div class="ct-field" style="justify-content: center">
        <label class="ct-notice" style="cursor: pointer">
          <input v-model="formAutoRenew" type="checkbox" />
          Auto-renew at term end
        </label>
      </div>
      <div class="ct-field ct-form-full">
        <label class="ct-field-label" for="ct-new-signers">Signers (one per line: Name &lt;email&gt; [Role])</label>
        <textarea id="ct-new-signers" v-model="formSignersText" class="k-input ct-mono" rows="3" />
      </div>
      <div class="ct-field ct-form-full">
        <label class="ct-field-label" for="ct-new-body">Contract Body (Markdown)</label>
        <textarea id="ct-new-body" v-model="formBody" class="k-input ct-mono" rows="6" placeholder="# Agreement Terms..." />
      </div>
      <p v-if="createError" class="ct-form-full ct-inline-error" role="alert">{{ createError }}</p>
      <div class="ct-form-full ct-modal-footer">
        <button class="k-btn k-btn--ghost" type="button" :disabled="creating" @click="createOpen = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="creating">{{ creating ? 'Creating…' : 'Create Draft' }}</button>
      </div>
    </form>
  </ModalDialog>

  <LegalCopilotDrawer
    :open="copilotOpen"
    :ctx="ctx"
    :integrations="integrations"
    :overview="overview"
    @close="copilotOpen = false"
  />
</template>
