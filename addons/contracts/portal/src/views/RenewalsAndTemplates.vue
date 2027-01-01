<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { ArrowLeft, CalendarClock, Download, FileText, Pencil, Plus, RefreshCw, Scale, ShieldAlert, Trash2 } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  CATEGORIES,
  GROUP,
  VERSION,
  formatCents,
  formatCompactCurrency,
  pluralize,
  renewalLabel,
  renewalTone,
  slugifyName,
  type AgreementSummary,
  type ContractCategory,
  type ContractTemplate,
  type IntegrationsResponse,
  type RenewalsResponse,
} from '../addon'
import { errorMessage, type ContractsAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import LegalCopilotDrawer from '../components/LegalCopilotDrawer.vue'
import RenewalCalendarChart from '../components/RenewalCalendarChart.vue'
import type { ContractsContext } from '../context'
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
  highlightTemplate?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const loading = ref(true)
const loadError = ref('')
const renewals = ref<RenewalsResponse | null>(null)
const templates = ref<ContractTemplate[]>([])
const integrations = ref<IntegrationsResponse | null>(null)
const crm = ref<CRMDirectory | null>(null)
const invoicing = ref<InvoicingDirectory | null>(null)
const renewingName = ref('')
const horizon = ref('90')
const selectedBucket = ref('')
const copilotOpen = ref(false)

const horizonOptions: FormSelectOption[] = [
  { value: '30', label: 'Next 30 days' },
  { value: '90', label: 'Next 90 days' },
  { value: '180', label: 'Next 180 days' },
  { value: '365', label: 'Next 365 days' },
]

const categoryOptions: FormSelectOption[] = CATEGORIES.map(c => ({ value: c, label: c }))

const filteredRenewals = computed<AgreementSummary[]>(() => {
  const list = renewals.value?.renewals ?? []
  if (!selectedBucket.value) return list
  return list.filter(item => {
    if (selectedBucket.value === 'expired') {
      return item.renewalRisk === 'expired' || (item.daysUntilExpiry !== undefined && item.daysUntilExpiry < 0)
    }
    return (item.expiresAt ?? '').slice(0, 7) === selectedBucket.value && item.renewalRisk !== 'expired'
  })
})

// Template modal
const modalOpen = ref(false)
const saving = ref(false)
const saveError = ref('')
const editing = ref<ContractTemplate | null>(null)
const formDisplayName = ref('')
const formCategory = ref<ContractCategory>('MSA')
const formDefaultTermMonths = ref('12')
const formAutoRenew = ref(true)
const formRoles = ref('Customer, Legal')
const formTags = ref('')
const formBody = ref('')

function publishState(): void {
  props.ctx.publishViewState?.({
    mode: 'renewals-calendar',
    location: {
      withinDays: Number.parseInt(horizon.value, 10) || 90,
      acvAtRiskCents: renewals.value?.acvAtRiskCents ?? 0,
    },
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['contracts', 'legal'] } : {}),
  })
}

function openCreate(): void {
  editing.value = null
  saveError.value = ''
  formDisplayName.value = ''
  formCategory.value = 'MSA'
  formDefaultTermMonths.value = '12'
  formAutoRenew.value = true
  formRoles.value = 'Customer, Legal'
  formTags.value = ''
  formBody.value = '# Contract Template\n\nInsert standard terms here.'
  modalOpen.value = true
}

function openEdit(tpl: ContractTemplate): void {
  editing.value = tpl
  saveError.value = ''
  formDisplayName.value = tpl.spec?.displayName || tpl.metadata.name
  formCategory.value = tpl.spec?.category || 'MSA'
  formDefaultTermMonths.value = String(tpl.spec?.defaultTermMonths ?? 12)
  formAutoRenew.value = Boolean(tpl.spec?.autoRenewDefault)
  formRoles.value = (tpl.spec?.requiredRoles ?? []).join(', ')
  formTags.value = (tpl.spec?.tags ?? []).join(', ')
  formBody.value = tpl.spec?.bodyMarkdown || ''
  modalOpen.value = true
}

async function refresh(forceCompanions = false): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const days = Number.parseInt(horizon.value, 10) || 90
    const [ren, tpls, ints, crmDir, invDir] = await Promise.all([
      props.api.renewals(days),
      props.api.listTemplates(),
      props.api.integrations().catch(() => null),
      probeCRMDirectory(props.ctx, { force: forceCompanions }),
      probeInvoicingDirectory(props.ctx, { force: forceCompanions }),
    ])
    renewals.value = ren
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

function exportRenewalsCSV(): void {
  const rows = filteredRenewals.value
  if (rows.length === 0) {
    toast('info', 'No renewals in current window to export')
    return
  }
  const csv = buildAgreementsCSV(rows, crm.value, invoicing.value)
  const stamp = new Date().toISOString().slice(0, 10)
  downloadTextFile(csv, `contracts-renewals-${horizon.value}d-${stamp}.csv`, 'text/csv;charset=utf-8')
  toast('ok', `Exported ${rows.length} renewal records to CSV`)
}

async function quickRenew(item: AgreementSummary): Promise<void> {
  renewingName.value = item.name
  try {
    const res = await props.api.renew(item.name, { termMonths: 12 })
    toast('ok', `Renewed "${item.title}" until ${res.expiresAt}`)
    await refresh()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    renewingName.value = ''
  }
}

async function submitTemplate(): Promise<void> {
  saveError.value = ''
  const displayName = formDisplayName.value.trim()
  if (!displayName) {
    saveError.value = 'Display name is required.'
    return
  }
  const term = Number.parseInt(formDefaultTermMonths.value, 10)
  const requiredRoles = formRoles.value.split(',').map(s => s.trim()).filter(Boolean)
  const tags = formTags.value.split(',').map(s => s.trim()).filter(Boolean)

  saving.value = true
  try {
    if (editing.value) {
      const updated: ContractTemplate = {
        ...editing.value,
        spec: {
          ...editing.value.spec,
          displayName,
          category: formCategory.value,
          defaultTermMonths: Number.isFinite(term) && term >= 1 ? term : 12,
          autoRenewDefault: formAutoRenew.value,
          requiredRoles,
          tags,
          bodyMarkdown: formBody.value,
        },
      }
      await props.api.updateTemplate(updated)
      toast('ok', `Updated template "${displayName}"`)
    } else {
      const name = slugifyName(displayName)
      const created: ContractTemplate = {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'ContractTemplate',
        metadata: { name },
        spec: {
          displayName,
          category: formCategory.value,
          defaultTermMonths: Number.isFinite(term) && term >= 1 ? term : 12,
          autoRenewDefault: formAutoRenew.value,
          requiredRoles,
          tags,
          bodyMarkdown: formBody.value,
        },
      }
      await props.api.createTemplate(created)
      toast('ok', `Created template "${displayName}"`)
    }
    modalOpen.value = false
    await refresh()
  } catch (err) {
    saveError.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}

async function deleteTpl(tpl: ContractTemplate): Promise<void> {
  const ok = await confirmDialog({
    title: 'Delete Template',
    message: `Delete template "${tpl.spec?.displayName || tpl.metadata.name}"? Existing agreements referencing it are preserved.`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteTemplate(tpl.metadata.name, tpl.metadata.uid)
    toast('ok', 'Template deleted')
    await refresh()
  } catch (err) {
    toast('error', errorMessage(err))
  }
}

function rowCRM(item: AgreementSummary) {
  return matchAgreementCRM(crm.value, item)
}

function rowInvoicing(item: AgreementSummary) {
  return matchAgreementInvoicing(invoicing.value, item)
}

watch(horizon, () => {
  selectedBucket.value = ''
  void refresh()
})
onMounted(() => {
  publishState()
  void refresh()
})
onBeforeUnmount(() => props.ctx.publishViewState?.(null))
</script>

<template>
  <div class="ct-col">
    <div>
      <a class="ct-notice ct-back-link" :href="href('agreements')" @click="go('agreements', $event)">
        <ArrowLeft :size="14" aria-hidden="true" /> Back to Agreements
      </a>
      <div class="ct-header">
        <div>
          <h1 class="k-resource-page__title" style="margin: 0">Renewals &amp; Templates</h1>
          <p class="ct-subtitle">Renewal risk calendar, ACV-at-risk breakdown, and reusable contract blueprints.</p>
        </div>
        <div class="ct-header-actions">
          <div class="ct-filter-select">
            <FormSelect v-model="horizon" :options="horizonOptions" aria-label="Renewal horizon" />
          </div>
          <button class="k-btn k-btn--ghost" type="button" :disabled="filteredRenewals.length === 0" @click="exportRenewalsCSV">
            <Download :size="14" aria-hidden="true" />
            Export CSV
          </button>
          <button class="k-btn k-btn--ghost" type="button" @click="copilotOpen = true">
            <Scale :size="14" aria-hidden="true" />
            Legal Copilot
          </button>
          <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="refresh(true)">
            <RefreshCw :size="14" aria-hidden="true" />
            Refresh
          </button>
          <button class="k-btn k-btn--primary" type="button" @click="openCreate">
            <Plus :size="14" aria-hidden="true" />
            New Template
          </button>
        </div>
      </div>
    </div>

    <ConnectedAppsBar :integrations="integrations" :crm="crm" :invoicing="invoicing" :loading="loading" />

    <div v-if="loadError" class="ct-banner ct-banner--danger" role="alert">
      <span class="ct-notice"><ShieldAlert :size="14" aria-hidden="true" /> {{ loadError }}</span>
      <button class="k-btn k-btn--ghost" type="button" @click="refresh(true)">Retry</button>
    </div>

    <!-- ACV-at-Risk Strip -->
    <div class="ct-kpi-grid">
      <div class="ct-kpi-card">
        <span class="ct-kpi-label">Total ACV at Risk (&le;90d)</span>
        <span class="ct-kpi-value ct-tabular">{{ formatCents(renewals?.acvAtRiskCents, 'USD') }}</span>
        <span class="ct-kpi-meta ct-tabular">
          {{ renewals?.autoRenewCount ?? 0 }} auto-renew &middot; {{ renewals?.manualRenewCount ?? 0 }} manual
        </span>
      </div>
      <div class="ct-kpi-card">
        <span class="ct-kpi-label">Overdue Exposure</span>
        <span class="ct-kpi-value ct-tabular" :class="(renewals?.expiredCount ?? 0) > 0 ? 'ct-text-danger' : ''">
          {{ formatCents(renewals?.expiredValueCents, 'USD') }}
        </span>
        <span class="ct-kpi-meta ct-tabular">{{ renewals?.expiredCount ?? 0 }} expired</span>
      </div>
      <div class="ct-kpi-card">
        <span class="ct-kpi-label">Urgent (&le; 30d)</span>
        <span class="ct-kpi-value ct-tabular" :class="(renewals?.urgentCount ?? 0) > 0 ? 'ct-text-danger' : ''">
          {{ formatCents(renewals?.urgentValueCents, 'USD') }}
        </span>
        <span class="ct-kpi-meta ct-tabular">{{ pluralize(renewals?.urgentCount ?? 0, 'agreement') }}</span>
      </div>
      <div class="ct-kpi-card">
        <span class="ct-kpi-label">Upcoming (31–90d)</span>
        <span class="ct-kpi-value ct-tabular">{{ formatCents(renewals?.upcomingValueCents, 'USD') }}</span>
        <span class="ct-kpi-meta ct-tabular">{{ pluralize(renewals?.upcomingCount ?? 0, 'agreement') }}</span>
      </div>
    </div>

    <RenewalCalendarChart
      v-if="renewals?.renewalCalendar?.length"
      :buckets="renewals.renewalCalendar"
      :acv-at-risk-cents="renewals.acvAtRiskCents ?? 0"
      :auto-renew-count="renewals.autoRenewCount ?? 0"
      :manual-renew-count="renewals.manualRenewCount ?? 0"
      :selected-key="selectedBucket"
      @select-bucket="selectedBucket = $event"
    />

    <!-- Renewal Risk Table -->
    <section class="ct-card">
      <div class="ct-card-header">
        <div class="ct-title-row">
          <CalendarClock :size="16" class="ct-icon-accent" aria-hidden="true" />
          <h2 class="ct-card-title">Renewal Risk Schedule (&le; {{ renewals?.withinDays ?? horizon }} days)</h2>
        </div>
        <div class="ct-header-actions">
          <span class="ct-pill ct-pill--danger ct-tabular">Expired: {{ renewals?.expiredCount ?? 0 }}</span>
          <span class="ct-pill ct-pill--danger ct-tabular">Urgent &le; 30d: {{ renewals?.urgentCount ?? 0 }}</span>
          <span class="ct-pill ct-pill--warning ct-tabular">Upcoming: {{ renewals?.upcomingCount ?? 0 }}</span>
        </div>
      </div>

      <div class="ct-table-wrap">
        <div v-if="loading && !renewals" class="ct-empty">Loading renewals…</div>
        <div v-else-if="filteredRenewals.length === 0" class="ct-empty">
          No agreements are expiring within this window.
        </div>
        <table v-else class="k-table">
          <thead>
            <tr>
              <th>Agreement</th>
              <th>Counterparty</th>
              <th class="ct-num">Value</th>
              <th>Expires</th>
              <th>Auto-Renew</th>
              <th>Risk</th>
              <th class="ct-num">Action</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="item in filteredRenewals" :key="item.name">
              <td class="ct-wrap">
                <a class="ct-link" :href="href(`agreements/${encodeURIComponent(item.name)}`)" @click="go(`agreements/${encodeURIComponent(item.name)}`, $event)">
                  {{ item.title }}
                </a>
                <span class="ct-cell-sub">{{ item.category }}</span>
              </td>
              <td class="ct-wrap">
                <span>{{ item.counterparty }}</span>
                <div v-if="rowCRM(item) || rowInvoicing(item)" class="ct-cell-meta-row">
                  <span v-if="rowCRM(item)" class="ct-pill ct-pill--sky ct-tabular">
                    ARR {{ formatCompactCurrency(rowCRM(item)!.account.arrCents, 'USD') }}
                  </span>
                  <span
                    v-if="rowInvoicing(item)"
                    class="ct-pill"
                    :class="rowInvoicing(item)!.arStatus === 'overdue' ? 'ct-pill--danger' : 'ct-pill--success'"
                  >
                    AR: {{ rowInvoicing(item)!.arStatus }}
                  </span>
                </div>
              </td>
              <td class="ct-num ct-tabular">{{ formatCents(item.valueCents, item.currency) }}</td>
              <td class="ct-tabular">{{ item.expiresAt || '—' }}</td>
              <td>{{ item.autoRenew ? `Yes (${item.renewalNoticeDays}d)` : 'Manual' }}</td>
              <td>
                <span class="ct-pill ct-tabular" :class="`ct-pill--${renewalTone(item.renewalRisk)}`">
                  {{ renewalLabel(item.renewalRisk, item.daysUntilExpiry) }}
                </span>
              </td>
              <td class="ct-num">
                <button
                  v-if="item.state === 'signed' || item.state === 'expired'"
                  class="k-btn k-btn--primary ct-btn-xs"
                  type="button"
                  :disabled="renewingName === item.name"
                  @click="quickRenew(item)"
                >
                  {{ renewingName === item.name ? 'Renewing…' : 'Renew 12m' }}
                </button>
                <a
                  v-else
                  class="k-btn k-btn--ghost ct-btn-xs"
                  :href="href(`agreements/${encodeURIComponent(item.name)}`)"
                  @click="go(`agreements/${encodeURIComponent(item.name)}`, $event)"
                >
                  Review
                </a>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <!-- Templates Library -->
    <section class="ct-card">
      <div class="ct-card-header">
        <div class="ct-title-row">
          <FileText :size="16" class="ct-icon-accent" aria-hidden="true" />
          <h2 class="ct-card-title">Templates Library ({{ templates.length }})</h2>
        </div>
        <button class="k-btn k-btn--ghost" type="button" @click="openCreate">
          <Plus :size="14" aria-hidden="true" />
          New Template
        </button>
      </div>

      <div v-if="templates.length === 0" class="ct-empty">
        No templates yet. Create a reusable MSA, NDA, SOW, or DPA blueprint.
      </div>
      <div v-else class="ct-template-grid">
        <article
          v-for="tpl in templates"
          :key="tpl.metadata.name"
          class="ct-card"
          :class="{ 'ct-card--highlight': highlightTemplate === tpl.metadata.name }"
        >
          <div class="ct-template-card-head">
            <div class="ct-template-card-head__main">
              <h3 class="ct-card-title">{{ tpl.spec?.displayName || tpl.metadata.name }}</h3>
              <span class="ct-cell-sub ct-mono">{{ tpl.metadata.name }}</span>
            </div>
            <span class="ct-pill ct-pill--sky">{{ tpl.spec?.category || 'MSA' }}</span>
          </div>

          <dl class="ct-facts">
            <dt>Default Term</dt>
            <dd class="ct-tabular">{{ tpl.spec?.defaultTermMonths ?? 12 }} months</dd>
            <dt>Auto-Renew</dt>
            <dd>{{ tpl.spec?.autoRenewDefault ? 'Yes' : 'No' }}</dd>
            <dt>Roles</dt>
            <dd>{{ (tpl.spec?.requiredRoles ?? []).join(', ') || '—' }}</dd>
            <dt>Usage</dt>
            <dd class="ct-tabular">{{ tpl.status?.agreementCount ?? 0 }} total ({{ tpl.status?.activeCount ?? 0 }} active)</dd>
          </dl>

          <div v-if="(tpl.spec?.tags ?? []).length" class="ct-tags">
            <span v-for="tag in tpl.spec?.tags" :key="tag" class="ct-pill">{{ tag }}</span>
          </div>

          <div class="ct-modal-footer" style="margin-top: auto">
            <button class="k-btn k-btn--ghost ct-btn-xs" type="button" @click="openEdit(tpl)">
              <Pencil :size="13" aria-hidden="true" />
              Edit
            </button>
            <button class="k-btn k-btn--danger ct-btn-xs" type="button" @click="deleteTpl(tpl)">
              <Trash2 :size="13" aria-hidden="true" />
              Delete
            </button>
          </div>
        </article>
      </div>
    </section>

    <ModalDialog
      :open="modalOpen"
      panel-class="ct-modal-panel"
      :title="editing ? 'Edit Template' : 'New Template'"
      description="Define a reusable contract template with default term, auto-renew policy, and required signer roles."
      size="lg"
      :busy="saving"
      @close="modalOpen = false"
    >
      <form class="ct-form-grid" @submit.prevent="submitTemplate">
        <div class="ct-field ct-form-full">
          <label class="ct-field-label" for="ct-tpl-name">Display Name</label>
          <input id="ct-tpl-name" v-model="formDisplayName" class="k-input" placeholder="Standard Vendor DPA" required />
        </div>
        <div class="ct-field">
          <label class="ct-field-label">Category</label>
          <FormSelect v-model="formCategory" :options="categoryOptions" />
        </div>
        <div class="ct-field">
          <label class="ct-field-label" for="ct-tpl-term">Default Term (months)</label>
          <input id="ct-tpl-term" v-model="formDefaultTermMonths" class="k-input" type="number" min="1" max="120" />
        </div>
        <div class="ct-field">
          <label class="ct-field-label" for="ct-tpl-roles">Required Roles (comma-separated)</label>
          <input id="ct-tpl-roles" v-model="formRoles" class="k-input" placeholder="Customer, Legal" />
        </div>
        <div class="ct-field">
          <label class="ct-field-label" for="ct-tpl-tags">Tags (comma-separated)</label>
          <input id="ct-tpl-tags" v-model="formTags" class="k-input" placeholder="standard, enterprise" />
        </div>
        <div class="ct-field ct-form-full">
          <label class="ct-notice" style="cursor: pointer">
            <input v-model="formAutoRenew" type="checkbox" />
            Default new agreements to auto-renew
          </label>
        </div>
        <div class="ct-field ct-form-full">
          <label class="ct-field-label" for="ct-tpl-body">Template Body (Markdown)</label>
          <textarea id="ct-tpl-body" v-model="formBody" class="k-input ct-mono" rows="8" />
        </div>
        <p v-if="saveError" class="ct-form-full ct-inline-error" role="alert">{{ saveError }}</p>
        <div class="ct-form-full ct-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" :disabled="saving" @click="modalOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="saving">{{ saving ? 'Saving…' : 'Save Template' }}</button>
        </div>
      </form>
    </ModalDialog>

    <LegalCopilotDrawer
      :open="copilotOpen"
      :ctx="ctx"
      :integrations="integrations"
      @close="copilotOpen = false"
    />
  </div>
</template>
