<script setup lang="ts">
import { confirmDialog } from '@portal/portalkit/confirm'
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { useToast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Pencil, Plus, Trash2 } from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  CURRENCIES,
  NAME_PATTERN,
  formatMoney,
  newExpensePolicy,
  parseAmountToCents,
  pluralize,
  slugifyName,
  type ExpensePolicy,
  type IntegrationsResponse,
  type Overview,
  type SpendSummary,
} from '../addon'
import { errorMessage, type ExpensesAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import SpendCharts from '../components/SpendCharts.vue'
import type { ExpensesContext } from '../context'
import type { CompanionApproval, CompanionResult, CompanionVendor } from '../lib/railgridIntegrations'

const props = defineProps<{
  api: ExpensesAPI
  ctx: ExpensesContext
  focus?: string
  integrations: IntegrationsResponse | null
  approvals: CompanionResult<CompanionApproval> | null
  vendors: CompanionResult<CompanionVendor> | null
}>()

const { toast } = useToast({ source: 'expenses' })

const loading = ref(true)
const error = ref('')
const policies = ref<ExpensePolicy[]>([])
const overview = ref<Overview | null>(null)
const summary = ref<SpendSummary | null>(null)

// New / Edit policy modal
const modalOpen = ref(false)
const editingName = ref<string | null>(null)
const saving = ref(false)
const formError = ref('')

const formDisplayName = ref('')
const formName = ref('')
const formNameTouched = ref(false)
const formDescription = ref('')
const formCategories = ref('Travel, Meals, Software, Lodging, Transport')
const formMaxItem = ref('500.00')
const formAutoApprove = ref('150.00')
const formReceiptOver = ref('25.00')
const formMonthlyBudget = ref('5000.00')
const formCurrency = ref('USD')
const formApprovers = ref('')

const currencyOptions: FormSelectOption[] = CURRENCIES.map(c => ({ value: c, label: c }))

async function load(): Promise<void> {
  error.value = ''
  try {
    const [polList, ov, sum] = await Promise.all([
      props.api.listPolicies(),
      props.api.overview().catch(() => null),
      props.api.summary().catch(() => null),
    ])
    policies.value = polList.sort((a, b) => a.metadata.name.localeCompare(b.metadata.name))
    overview.value = ov
    summary.value = sum
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

onMounted(load)
useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.watchPolicies(), props.api.watchReports()] }),
  () => { void load() },
)

const budgetBars = computed(() => overview.value?.policyBudgets ?? [])

function barFillTone(pct: number): string {
  if (pct >= 90) return 'ex-bar-fill--danger'
  if (pct >= 70) return 'ex-bar-fill--warning'
  return 'ex-bar-fill--success'
}

function openCreate(): void {
  editingName.value = null
  formDisplayName.value = ''
  formName.value = ''
  formNameTouched.value = false
  formDescription.value = ''
  formCategories.value = 'Travel, Meals, Software, Lodging, Transport'
  formMaxItem.value = '500.00'
  formAutoApprove.value = '150.00'
  formReceiptOver.value = '25.00'
  formMonthlyBudget.value = '5000.00'
  formCurrency.value = 'USD'
  formApprovers.value = ''
  formError.value = ''
  modalOpen.value = true
}

function openEdit(policy: ExpensePolicy): void {
  editingName.value = policy.metadata.name
  formDisplayName.value = policy.spec?.displayName || policy.metadata.name
  formName.value = policy.metadata.name
  formNameTouched.value = true
  formDescription.value = policy.spec?.description || ''
  formCategories.value = (policy.spec?.categories ?? []).join(', ')
  formMaxItem.value = ((policy.spec?.maxItemAmountCents ?? 0) / 100).toFixed(2)
  formAutoApprove.value = ((policy.spec?.autoApproveUnderCents ?? 0) / 100).toFixed(2)
  formReceiptOver.value = ((policy.spec?.receiptRequiredOverCents ?? 0) / 100).toFixed(2)
  formMonthlyBudget.value = ((policy.spec?.monthlyBudgetCents ?? 0) / 100).toFixed(2)
  formCurrency.value = policy.spec?.currency || 'USD'
  formApprovers.value = (policy.spec?.approvers ?? []).join(', ')
  formError.value = ''
  modalOpen.value = true
}

function onDisplayNameInput(): void {
  if (!editingName.value && !formNameTouched.value) {
    formName.value = slugifyName(formDisplayName.value)
  }
}

async function savePolicy(): Promise<void> {
  formError.value = ''
  const displayName = formDisplayName.value.trim()
  const name = (editingName.value ?? formName.value).trim()
  if (!displayName) {
    formError.value = 'Display name is required.'
    return
  }
  if (!editingName.value && !NAME_PATTERN.test(name)) {
    formError.value = 'Resource name must be a lowercase DNS label.'
    return
  }
  const maxItem = parseAmountToCents(formMaxItem.value || '0')
  const autoApprove = parseAmountToCents(formAutoApprove.value || '0')
  const receiptOver = parseAmountToCents(formReceiptOver.value || '0')
  const budget = parseAmountToCents(formMonthlyBudget.value || '0')
  if (maxItem === null || autoApprove === null || receiptOver === null || budget === null) {
    formError.value = 'Monetary thresholds must be valid non-negative numbers (up to 2 decimal places).'
    return
  }
  const categories = [...new Set(formCategories.value.split(/[,\n]/).map(s => s.trim()).filter(Boolean))]
  const approvers = [...new Set(formApprovers.value.split(/[,\n]/).map(s => s.trim()).filter(Boolean))]

  const spec: NonNullable<ExpensePolicy['spec']> = {
    displayName,
    description: formDescription.value.trim(),
    categories,
    maxItemAmountCents: maxItem,
    autoApproveUnderCents: autoApprove,
    receiptRequiredOverCents: receiptOver,
    monthlyBudgetCents: budget,
    currency: formCurrency.value,
    approvers,
  }

  saving.value = true
  try {
    if (editingName.value) {
      await props.api.updatePolicy(editingName.value, spec)
      toast('ok', `Policy updated: ${displayName}`)
    } else {
      await props.api.createPolicy(newExpensePolicy(name, spec))
      toast('ok', `Policy created: ${displayName}`)
    }
    modalOpen.value = false
    await load()
  } catch (err) {
    formError.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}

async function removePolicy(policy: ExpensePolicy): Promise<void> {
  const ok = await confirmDialog({
    title: 'Delete expense policy?',
    message: `Delete "${policy.spec?.displayName || policy.metadata.name}"? Existing reports keep their historical line items.`,
    confirmLabel: 'Delete Policy',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deletePolicy(policy.metadata.name, policy.metadata.uid)
    toast('ok', `Policy deleted: ${policy.metadata.name}`)
    await load()
  } catch (err) {
    error.value = errorMessage(err)
  }
}
</script>

<template>
  <header class="ex-header">
    <div class="ex-header__title-group">
      <h1 class="ex-title">Policies &amp; Spend Analytics</h1>
      <p class="ex-subtitle">Manage spending rules, receipt requirements, auto-approval thresholds, and monthly budgets.</p>
    </div>
    <div class="ex-actions">
      <button type="button" class="k-btn k-btn--primary" @click="openCreate">
        <Plus :size="15" aria-hidden="true" />
        New Policy
      </button>
    </div>
  </header>

  <ConnectedAppsBar
    :ctx="ctx"
    :integrations="integrations"
    :approvals="approvals"
    :vendors="vendors"
  />

  <div v-if="error" class="ex-error" role="alert">{{ error }}</div>

  <div v-if="loading" class="ex-card ex-empty">
    <p class="ex-subtitle">Loading policies and spend analytics…</p>
  </div>

  <template v-else>
    <SpendCharts
      :categories="summary?.byCategory ?? overview?.monthlyByCategory ?? []"
      :compliance="summary?.compliance ?? overview?.compliance"
    />

    <section class="ex-card ex-card--padded">
      <h2 class="ex-card__title" style="margin-bottom: 14px">Monthly Budget Utilization</h2>
      <div v-if="budgetBars.length === 0" class="ex-muted">No policies configured yet.</div>
      <div v-else class="ex-bar-list">
        <div v-for="b in budgetBars" :key="b.name" class="ex-bar-row">
          <div class="ex-bar-meta">
            <strong>{{ b.displayName || b.name }}</strong>
            <span class="ex-muted">
              {{ formatMoney(b.approvedSpendCents, b.currency) }} /
              {{ formatMoney(b.monthlyBudgetCents, b.currency) }}
              ({{ b.budgetUtilizationPct }}%)
            </span>
          </div>
          <div class="ex-bar-track" role="progressbar" :aria-valuenow="b.budgetUtilizationPct" aria-valuemin="0" aria-valuemax="100">
            <div
              class="ex-bar-fill"
              :class="barFillTone(b.budgetUtilizationPct)"
              :style="{ width: `${Math.min(100, Math.max(0, b.budgetUtilizationPct))}%` }"
            />
          </div>
          <div class="ex-muted">
            {{ pluralize(b.reportCount, 'report') }} · {{ b.pendingCount }} pending approval
          </div>
        </div>
      </div>
    </section>

    <section class="ex-card">
      <div class="ex-card__header">
        <h2 class="ex-card__title">Department Spend Breakdown</h2>
      </div>
      <div v-if="!summary || summary.byDepartment.length === 0" class="ex-empty">
        <p class="ex-subtitle">No department spend recorded yet.</p>
      </div>
      <div v-else class="ex-table-wrap">
        <table class="k-table">
          <thead>
            <tr>
              <th>Department</th>
              <th class="ex-num">Reports</th>
              <th class="ex-num">Approved Spend</th>
              <th class="ex-num">Total Spend</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="d in summary.byDepartment" :key="d.department">
              <td><strong>{{ d.department }}</strong></td>
              <td class="ex-num">{{ pluralize(d.reportCount, 'report') }}</td>
              <td class="ex-num">{{ formatMoney(d.approvedSpendCents) }}</td>
              <td class="ex-num"><strong>{{ formatMoney(d.totalCents) }}</strong></td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="ex-card">
      <div class="ex-card__header">
        <h2 class="ex-card__title">Configured Policies</h2>
        <span class="ex-muted">{{ pluralize(policies.length, 'policy', 'policies') }}</span>
      </div>
      <div v-if="policies.length === 0" class="ex-empty">
        <p class="ex-empty__title">No expense policies yet</p>
        <p class="ex-subtitle">Create a policy to enforce category limits, receipts, and auto-approval thresholds.</p>
        <button type="button" class="k-btn k-btn--primary" @click="openCreate">
          <Plus :size="15" aria-hidden="true" />
          New Policy
        </button>
      </div>
      <div v-else class="ex-table-wrap">
        <table class="k-table">
          <thead>
            <tr>
              <th>Policy</th>
              <th>Allowed Categories</th>
              <th class="ex-num">Max Item</th>
              <th class="ex-num">Auto-Approve</th>
              <th class="ex-num">Receipt Over</th>
              <th class="ex-num">Actions</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="p in policies"
              :key="p.metadata.uid || p.metadata.name"
              :style="focus === p.metadata.name ? { background: 'var(--color-accent-subtle, rgba(107,72,232,0.1))' } : undefined"
            >
              <td>
                <strong>{{ p.spec?.displayName || p.metadata.name }}</strong>
                <div class="ex-muted">{{ p.spec?.description || p.metadata.name }}</div>
              </td>
              <td>
                <div class="ex-policy-tags">
                  <span v-for="cat in (p.spec?.categories ?? [])" :key="cat" class="ex-tag">{{ cat }}</span>
                  <span v-if="!(p.spec?.categories ?? []).length" class="ex-muted">Any category</span>
                </div>
              </td>
              <td class="ex-num">
                {{ (p.spec?.maxItemAmountCents ?? 0) > 0 ? formatMoney(p.spec?.maxItemAmountCents, p.spec?.currency) : '—' }}
              </td>
              <td class="ex-num">
                {{ (p.spec?.autoApproveUnderCents ?? 0) > 0 ? formatMoney(p.spec?.autoApproveUnderCents, p.spec?.currency) : 'Off' }}
              </td>
              <td class="ex-num">
                {{ (p.spec?.receiptRequiredOverCents ?? 0) > 0 ? formatMoney(p.spec?.receiptRequiredOverCents, p.spec?.currency) : 'Off' }}
              </td>
              <td class="ex-num" style="white-space: nowrap">
                <button type="button" class="k-btn k-btn--ghost" @click="openEdit(p)">
                  <Pencil :size="13" aria-hidden="true" />
                  Edit
                </button>
                <button
                  type="button"
                  class="k-btn k-btn--text"
                  style="margin-left: 6px"
                  :aria-label="`Delete policy ${p.spec?.displayName || p.metadata.name}`"
                  @click="removePolicy(p)"
                >
                  <Trash2 :size="13" aria-hidden="true" />
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </template>

  <ModalDialog
    :open="modalOpen"
    panel-class="ex-modal-panel"
    :title="editingName ? 'Edit Expense Policy' : 'New Expense Policy'"
    description="Set spending caps, receipt requirements, auto-approval thresholds, and monthly budget ceilings."
    size="md"
    :busy="saving"
    @update:open="modalOpen = $event"
    @close="modalOpen = false"
  >
    <div class="ex-modal-body">
      <div v-if="formError" class="ex-error" role="alert">{{ formError }}</div>
      <form class="ex-form-grid" @submit.prevent="savePolicy">
        <label class="ex-field">
          <span class="ex-label">Display Name</span>
          <input
            v-model="formDisplayName"
            type="text"
            class="k-input"
            placeholder="Standard Travel & Meals"
            required
            @input="onDisplayNameInput"
          />
        </label>
        <label class="ex-field">
          <span class="ex-label">Resource Name</span>
          <input
            v-model="formName"
            type="text"
            class="k-input"
            placeholder="standard-travel"
            :disabled="!!editingName"
            required
            @input="formNameTouched = true"
          />
        </label>
        <label class="ex-field ex-field--full">
          <span class="ex-label">Description</span>
          <input v-model="formDescription" type="text" class="k-input" placeholder="Who and what this policy governs" />
        </label>
        <label class="ex-field ex-field--full">
          <span class="ex-label">Allowed Categories (comma-separated)</span>
          <input v-model="formCategories" type="text" class="k-input" placeholder="Travel, Meals, Software" />
        </label>
        <label class="ex-field">
          <span class="ex-label">Max Item Amount</span>
          <input v-model="formMaxItem" type="text" class="k-input" placeholder="500.00" />
        </label>
        <label class="ex-field">
          <span class="ex-label">Auto-Approve Under</span>
          <input v-model="formAutoApprove" type="text" class="k-input" placeholder="150.00" />
        </label>
        <label class="ex-field">
          <span class="ex-label">Receipt Required Over</span>
          <input v-model="formReceiptOver" type="text" class="k-input" placeholder="25.00" />
        </label>
        <label class="ex-field">
          <span class="ex-label">Monthly Budget</span>
          <input v-model="formMonthlyBudget" type="text" class="k-input" placeholder="5000.00" />
        </label>
        <div class="ex-field">
          <span class="ex-label">Currency</span>
          <FormSelect v-model="formCurrency" :options="currencyOptions" aria-label="Policy currency" />
        </div>
        <label class="ex-field">
          <span class="ex-label">Approvers (comma-separated)</span>
          <input v-model="formApprovers" type="text" class="k-input" placeholder="finance@company.com" />
        </label>
      </form>
    </div>
    <template #footer>
      <button type="button" class="k-btn k-btn--ghost" :disabled="saving" @click="modalOpen = false">
        Cancel
      </button>
      <button type="button" class="k-btn k-btn--primary" :disabled="saving" @click="savePolicy">
        {{ saving ? 'Saving…' : (editingName ? 'Save Changes' : 'Create Policy') }}
      </button>
    </template>
  </ModalDialog>
</template>
