<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { useToast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  ArrowUpRight,
  Bot,
  Clock,
  DollarSign,
  Download,
  Inbox,
  Loader2,
  Plus,
  Search,
  Sparkles,
  Timer,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  CATEGORY_OPTIONS,
  CURRENCY_OPTIONS,
  PRIORITY_OPTIONS,
  STATE_OPTIONS,
  formatCategory,
  formatCents,
  formatPriorityLabel,
  formatSLA,
  formatStateLabel,
  makeRequestObject,
  pluralize,
  priorityTone,
  slugifyName,
  stageProgressLabel,
  stateTone,
  type ApprovalCategory,
  type ApprovalPolicy,
  type ApprovalPriority,
  type InboxItem,
  type IntegrationsResponse,
  type Overview,
} from '../addon'
import { errorMessage, type ApprovalsAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import GovernanceCopilotDrawer from '../components/GovernanceCopilotDrawer.vue'
import SlaTurnaroundChart from '../components/SlaTurnaroundChart.vue'
import type { ApprovalsContext } from '../context'
import { seedDemoWorkspace } from '../demo'
import { buildInboxCsv, triggerTextDownload } from '../lib/csv'
import { probeCompanionDirectory, type CompanionDirectory } from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: ApprovalsAPI
  ctx: ApprovalsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const { toast } = useToast({ scope: 'approvals' })
const overview = ref<Overview | null>(null)
const items = ref<InboxItem[]>([])
const policies = ref<ApprovalPolicy[]>([])
const platformIntegrations = ref<IntegrationsResponse | null>(null)
const companionDir = ref<CompanionDirectory | null>(null)
const integrationsLoading = ref(false)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const search = ref('')
const stateFilter = ref('all')
const categoryFilter = ref('all')
const priorityFilter = ref('all')

const seeding = ref(false)
const showCopilot = ref(false)

const showNewModal = ref(false)
const creating = ref(false)
const createError = ref<string | null>(null)
const formTitle = ref('')
const formCategory = ref<string>('purchase')
const formPolicyRef = ref('')
const formRequester = ref('')
const formTeam = ref('')
const formAmountDollars = ref('')
const formCurrency = ref('USD')
const formPriority = ref<string>('normal')
const formDescription = ref('')
const formJustification = ref('')

const stateSelectOptions = [{ value: 'all', label: 'All states' }, ...STATE_OPTIONS]
const categorySelectOptions = [{ value: 'all', label: 'All categories' }, ...CATEGORY_OPTIONS]
const prioritySelectOptions = [{ value: 'all', label: 'All priorities' }, ...PRIORITY_OPTIONS]

const policySelectOptions = computed(() =>
  policies.value.map(p => ({
    value: p.metadata.name,
    label: p.spec?.displayName || p.metadata.name,
  })),
)

const hasActiveFilters = computed(
  () =>
    search.value.trim() !== '' ||
    stateFilter.value !== 'all' ||
    categoryFilter.value !== 'all' ||
    priorityFilter.value !== 'all',
)

function publishViewState() {
  if (!props.ctx.viewStateSkillTags || typeof props.ctx.publishViewState !== 'function') return
  props.ctx.publishViewState({
    page: 'inbox',
    mode: 'inbox',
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
  integrationsLoading.value = true
  try {
    const [platform, companions] = await Promise.all([
      props.api.integrations().catch(() => null),
      probeCompanionDirectory(props.ctx).catch(() => null),
    ])
    platformIntegrations.value = platform
    companionDir.value = companions
  } finally {
    integrationsLoading.value = false
  }
}

async function load() {
  loading.value = true
  try {
    const [ov, inboxRes, pols] = await Promise.all([
      props.api.overview(),
      props.api.inbox({
        state: stateFilter.value !== 'all' ? stateFilter.value : undefined,
        category: categoryFilter.value !== 'all' ? categoryFilter.value : undefined,
        priority: priorityFilter.value !== 'all' ? priorityFilter.value : undefined,
        q: search.value.trim() || undefined,
      }),
      props.api.listPolicies(),
    ])
    overview.value = ov
    items.value = inboxRes.items ?? []
    policies.value = pols
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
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
    targets: [props.api.watchRequests(), props.api.watchPolicies()],
  }),
  load,
)

let filterTimer: ReturnType<typeof setTimeout> | null = null
watch([search, stateFilter, categoryFilter, priorityFilter], () => {
  if (filterTimer) clearTimeout(filterTimer)
  filterTimer = setTimeout(() => {
    void load()
  }, 150)
})

function clearFilters() {
  search.value = ''
  stateFilter.value = 'all'
  categoryFilter.value = 'all'
  priorityFilter.value = 'all'
}

function exportCsv() {
  const csv = buildInboxCsv(items.value)
  triggerTextDownload(`approvals-queue-${new Date().toISOString().slice(0, 10)}.csv`, csv, 'text/csv;charset=utf-8')
  toast('ok', `Exported ${pluralize(items.value.length, 'request')} to CSV.`)
}

function openNewModal() {
  createError.value = null
  formTitle.value = ''
  formCategory.value = 'purchase'
  formPolicyRef.value = policies.value[0]?.metadata.name ?? ''
  formRequester.value = props.ctx.user?.email || props.ctx.user?.displayName || ''
  formTeam.value = ''
  formAmountDollars.value = ''
  formCurrency.value = 'USD'
  formPriority.value = 'normal'
  formDescription.value = ''
  formJustification.value = ''
  showNewModal.value = true
}

function parseDollarsToCents(raw: string): number {
  const cleaned = raw.replace(/[$,\s]/g, '')
  if (!cleaned) return 0
  if (!/^\d+(\.\d{1,2})?$/.test(cleaned)) {
    throw new Error('Enter a valid non-negative amount with up to 2 decimal places.')
  }
  const [whole, frac = ''] = cleaned.split('.')
  return Number(whole) * 100 + Number(frac.padEnd(2, '0'))
}

async function submitNewRequest() {
  createError.value = null
  const title = formTitle.value.trim()
  const requester = formRequester.value.trim()
  if (!title) {
    createError.value = 'Title is required.'
    return
  }
  if (!formPolicyRef.value) {
    createError.value = 'Select an approval policy first. Create one in Policies if none exist.'
    return
  }
  if (!requester) {
    createError.value = 'Requester email or name is required.'
    return
  }

  let amountCents = 0
  try {
    amountCents = formCurrency.value === 'JPY'
      ? Math.trunc(Number(formAmountDollars.value.replace(/[¥,\s]/g, '') || 0))
      : parseDollarsToCents(formAmountDollars.value)
  } catch (e) {
    createError.value = errorMessage(e)
    return
  }

  const selectedPolicy = policies.value.find(p => p.metadata.name === formPolicyRef.value)
  const slaHours = selectedPolicy?.spec?.slaHours ?? 24
  const now = new Date()
  const due = new Date(now.getTime() + slaHours * 3600 * 1000)
  const suffix = Math.random().toString(36).slice(2, 6)
  const baseSlug = slugifyName(title) || 'request'
  const objName = `${baseSlug.slice(0, 42)}-${suffix}`

  creating.value = true
  try {
    const req = makeRequestObject(objName, {
      title,
      description: formDescription.value.trim() || undefined,
      category: formCategory.value as ApprovalCategory,
      policyRef: formPolicyRef.value,
      requester,
      team: formTeam.value.trim() || undefined,
      amountCents,
      currency: formCurrency.value,
      priority: formPriority.value as ApprovalPriority,
      state: 'pending',
      currentStageIndex: 0,
      submittedAt: now.toISOString().replace(/\.\d{3}Z$/, 'Z'),
      dueAt: due.toISOString().replace(/\.\d{3}Z$/, 'Z'),
      justification: formJustification.value.trim() || undefined,
    })
    await props.api.createRequest(req)
    showNewModal.value = false
    toast('ok', `Created request ${objName}.`)
    await load()
    props.go(routePath({ page: 'request', name: objName }))
  } catch (e) {
    createError.value = errorMessage(e)
  } finally {
    creating.value = false
  }
}

async function seedDemo() {
  seeding.value = true
  try {
    const res = await seedDemoWorkspace(props.api)
    toast(
      'ok',
      `Seeded ${pluralize(res.policiesCreated, 'policy', 'policies')}, ${pluralize(res.requestsCreated, 'request')}, and ${pluralize(res.decisionsRecorded, 'decision')}.`,
    )
    await load()
  } catch (e) {
    toast('error', `Demo seed failed: ${errorMessage(e)}`)
  } finally {
    seeding.value = false
  }
}

function requestPath(name: string): string {
  return routePath({ page: 'request', name })
}

function slaInfo(item: InboxItem) {
  return formatSLA(item.state, item.dueAt)
}

const kpis = computed(() => {
  const ov = overview.value
  return {
    pending: ov?.pendingCount ?? 0,
    breached: ov?.breachedCount ?? 0,
    approvedValue: formatCents(ov?.approvedValueCents ?? 0, 'USD'),
    approvedCount: ov?.approvedCount ?? 0,
    avgTurnaround: ov ? `${ov.avgTurnaroundHours.toFixed(1)}h` : '0.0h',
    slaMetRate: ov?.slaMetRatePct ?? 100,
    slaMetCount: ov?.slaMetCount ?? 0,
    slaMissedCount: ov?.slaMissedCount ?? 0,
    escalatedCount: ov?.escalatedCount ?? 0,
    total: ov?.totalRequests ?? 0,
    policyCount: ov?.policies?.length || policies.value.length,
  }
})
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Approvals"
    subtitle="Multi-stage IT, access, security, legal, headcount, and purchase approval queue."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" @click="showCopilot = true">
        <Bot :size="14" aria-hidden="true" />
        Copilot
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="items.length === 0" @click="exportCsv">
        <Download :size="14" aria-hidden="true" />
        Export CSV
      </button>
      <button
        v-if="loaded && kpis.total === 0"
        class="k-btn k-btn--ghost"
        type="button"
        :disabled="seeding"
        @click="seedDemo"
      >
        <Loader2 v-if="seeding" :size="14" class="ap-spin" aria-hidden="true" />
        <Sparkles v-else :size="14" aria-hidden="true" />
        {{ seeding ? 'Seeding…' : 'Seed Demo' }}
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openNewModal">
        <Plus :size="14" aria-hidden="true" />
        New Request
      </button>
    </template>

    <div class="ap-sections">
      <ConnectedAppsBar
        :platform="platformIntegrations"
        :companions="companionDir"
        :loading="integrationsLoading"
      />

      <!-- Executive KPI strip -->
      <section class="ap-kpi-grid" aria-label="Approval metrics">
        <div class="ap-kpi-card">
          <div class="ap-kpi-head">
            <span class="k-eyebrow">Pending Queue</span>
            <Clock :size="15" class="ap-kpi-icon ap-kpi-icon--accent" aria-hidden="true" />
          </div>
          <div class="ap-kpi-value">{{ kpis.pending }}</div>
          <div class="ap-kpi-sub">{{ pluralize(kpis.total, 'total request') }} · {{ kpis.escalatedCount }} escalated</div>
        </div>

        <div class="ap-kpi-card">
          <div class="ap-kpi-head">
            <span class="k-eyebrow">SLA Breached</span>
            <AlertTriangle :size="15" class="ap-kpi-icon" :class="{ 'ap-kpi-icon--danger': kpis.breached > 0 }" aria-hidden="true" />
          </div>
          <div class="ap-kpi-value" :class="{ 'ap-kpi-value--danger': kpis.breached > 0 }">{{ kpis.breached }}</div>
          <div class="ap-kpi-sub">{{ kpis.slaMetRate }}% SLA met rate</div>
        </div>

        <div class="ap-kpi-card">
          <div class="ap-kpi-head">
            <span class="k-eyebrow">Approved Spend</span>
            <DollarSign :size="15" class="ap-kpi-icon ap-kpi-icon--success" aria-hidden="true" />
          </div>
          <div class="ap-kpi-value">{{ kpis.approvedValue }}</div>
          <div class="ap-kpi-sub">{{ pluralize(kpis.approvedCount, 'approved request') }}</div>
        </div>

        <div class="ap-kpi-card">
          <div class="ap-kpi-head">
            <span class="k-eyebrow">Avg Turnaround</span>
            <Timer :size="15" class="ap-kpi-icon" aria-hidden="true" />
          </div>
          <div class="ap-kpi-value">{{ kpis.avgTurnaround }}</div>
          <div class="ap-kpi-sub">{{ pluralize(kpis.policyCount, 'active policy', 'active policies') }}</div>
        </div>
      </section>

      <!-- SLA Turnaround SVG Chart + Category Volume -->
      <SlaTurnaroundChart
        v-if="overview && kpis.total > 0"
        :buckets="overview.slaBuckets ?? []"
        :categories="overview.categories ?? []"
        :sla-met-rate-pct="kpis.slaMetRate"
        :avg-turnaround-hours="overview.avgTurnaroundHours"
        :sla-met-count="kpis.slaMetCount"
        :sla-missed-count="kpis.slaMissedCount"
      />

      <!-- Inbox Table Card -->
      <section class="ap-card">
        <div class="ap-card-header">
          <div class="ap-card-title-group">
            <h2 class="ap-card-title">Approval Queue</h2>
            <p class="ap-card-desc">Sorted by SLA urgency: breached pending requests first.</p>
          </div>
          <div class="ap-card-actions">
            <span class="ap-pill">{{ pluralize(items.length, 'request') }}</span>
            <button v-if="hasActiveFilters" class="k-btn k-btn--text" type="button" @click="clearFilters">
              Clear filters
            </button>
          </div>
        </div>

        <div class="ap-filter-bar">
          <div class="ap-search-wrap">
            <Search :size="14" class="ap-search-icon" aria-hidden="true" />
            <input
              v-model="search"
              class="k-input ap-search-input"
              type="search"
              placeholder="Search title, requester, team, policy…"
              aria-label="Search approval requests"
            />
          </div>
          <div class="ap-filter-select">
            <FormSelect v-model="stateFilter" :options="stateSelectOptions" aria-label="Filter by state" compact size="sm" />
          </div>
          <div class="ap-filter-select">
            <FormSelect v-model="categoryFilter" :options="categorySelectOptions" aria-label="Filter by category" compact size="sm" />
          </div>
          <div class="ap-filter-select">
            <FormSelect v-model="priorityFilter" :options="prioritySelectOptions" aria-label="Filter by priority" compact size="sm" />
          </div>
        </div>

        <div v-if="loaded && items.length === 0" class="ap-empty">
          <div class="ap-empty-icon">
            <Inbox :size="22" aria-hidden="true" />
          </div>
          <h3 class="ap-empty-title">
            {{ hasActiveFilters ? 'No requests match your filters' : 'No approval requests yet' }}
          </h3>
          <p class="ap-empty-desc">
            {{
              hasActiveFilters
                ? 'Try clearing or widening your search and filter criteria.'
                : 'Seed a realistic workspace with multi-stage policies and 5 requests across pending, breached, approved, and rejected states.'
            }}
          </p>
          <div class="ap-empty-actions">
            <button v-if="hasActiveFilters" class="k-btn k-btn--ghost" type="button" @click="clearFilters">
              Clear filters
            </button>
            <template v-else>
              <button class="k-btn k-btn--primary" type="button" :disabled="seeding" @click="seedDemo">
                <Sparkles :size="14" aria-hidden="true" />
                {{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}
              </button>
              <button class="k-btn k-btn--ghost" type="button" @click="openNewModal">
                <Plus :size="14" aria-hidden="true" />
                New Request
              </button>
            </template>
          </div>
        </div>

        <div v-else class="ap-table-wrap">
          <table class="k-table">
            <colgroup>
              <col style="width: 31%;" />
              <col style="width: 9%;" />
              <col style="width: 10%;" />
              <col style="width: 17%;" />
              <col style="width: 12%;" />
              <col style="width: 7%;" />
              <col style="width: 8%;" />
              <col style="width: 84px;" />
            </colgroup>
            <thead>
              <tr>
                <th>Request</th>
                <th>Category</th>
                <th class="ap-num">Amount</th>
                <th>Stage Progress</th>
                <th>SLA</th>
                <th>Priority</th>
                <th>State</th>
                <th class="ap-num">Action</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="item in items"
                :key="item.name"
                class="ap-row-clickable"
                @click="go(requestPath(item.name))"
              >
                <td>
                  <div class="ap-req-cell">
                    <a
                      class="ap-req-link"
                      :href="href(requestPath(item.name))"
                      @click.stop="go(requestPath(item.name), $event)"
                    >
                      {{ item.title }}
                    </a>
                    <span class="ap-req-sub">
                      {{ item.requester }}<template v-if="item.team"> · {{ item.team }}</template>
                    </span>
                  </div>
                </td>
                <td>
                  <span class="ap-pill ap-pill--accent">{{ formatCategory(item.category) }}</span>
                </td>
                <td class="ap-num">
                  {{ item.amountCents > 0 ? formatCents(item.amountCents, item.currency) : '—' }}
                </td>
                <td>
                  <div class="ap-stage-cell">
                    <span class="ap-stage-main">{{ stageProgressLabel(item) }}</span>
                    <span class="ap-stage-sub">{{ item.stageLabel || item.policyDisplayName || item.policyRef }}</span>
                  </div>
                </td>
                <td>
                  <span class="ap-pill" :class="`ap-pill--${slaInfo(item).tone}`">
                    <AlertTriangle v-if="slaInfo(item).breached" :size="11" aria-hidden="true" />
                    {{ slaInfo(item).label }}
                  </span>
                </td>
                <td>
                  <span class="ap-pill" :class="item.priority === 'urgent' || item.priority === 'high' ? `ap-pill--${priorityTone(item.priority)}` : ''">
                    {{ formatPriorityLabel(item.priority) }}
                  </span>
                </td>
                <td>
                  <StatusBadge :status="formatStateLabel(item.state)" :tone="stateTone(item.state)" />
                </td>
                <td class="ap-num">
                  <a
                    class="k-btn k-btn--ghost ap-btn-sm"
                    :href="href(requestPath(item.name))"
                    @click.stop="go(requestPath(item.name), $event)"
                  >
                    Open
                    <ArrowUpRight :size="12" aria-hidden="true" />
                  </a>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>
    </div>

    <!-- New Request Modal -->
    <ModalDialog
      :open="showNewModal"
      size="md"
      panel-class="ap-modal-scope"
      title="New Approval Request"
      description="Submit a new multi-stage request governed by a workspace ApprovalPolicy."
      @close="showNewModal = false"
    >
      <form class="ap-modal-stack" @submit.prevent="submitNewRequest">
        <div v-if="createError" class="ap-notice ap-notice--danger">
          <AlertTriangle :size="14" aria-hidden="true" />
          <span>{{ createError }}</span>
        </div>

        <div v-if="policies.length === 0" class="ap-notice ap-notice--warning">
          <AlertTriangle :size="14" aria-hidden="true" />
          <span>No approval policies exist yet. Create a policy first or use Seed Demo Workspace.</span>
        </div>

        <div class="ap-form-grid">
          <div class="ap-field ap-field--full">
            <label class="ap-field-label" for="req-title">Title</label>
            <input id="req-title" v-model="formTitle" class="k-input" placeholder="e.g. GitHub Enterprise 50-seat renewal" required />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="req-policy">Approval Policy</label>
            <FormSelect id="req-policy" v-model="formPolicyRef" :options="policySelectOptions" placeholder="Select policy" />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="req-category">Category</label>
            <FormSelect id="req-category" v-model="formCategory" :options="CATEGORY_OPTIONS" />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="req-requester">Requester</label>
            <input id="req-requester" v-model="formRequester" class="k-input" placeholder="you@company.io" required />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="req-team">Team</label>
            <input id="req-team" v-model="formTeam" class="k-input" placeholder="e.g. Platform Engineering" />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="req-amount">Amount</label>
            <input id="req-amount" v-model="formAmountDollars" class="k-input" placeholder="0.00" inputmode="decimal" />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="req-currency">Currency</label>
            <FormSelect id="req-currency" v-model="formCurrency" :options="CURRENCY_OPTIONS" />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="req-priority">Priority</label>
            <FormSelect id="req-priority" v-model="formPriority" :options="PRIORITY_OPTIONS" />
          </div>

          <div class="ap-field ap-field--full">
            <label class="ap-field-label" for="req-desc">Description</label>
            <textarea id="req-desc" v-model="formDescription" class="k-input" rows="2" placeholder="Scope, vendor, or access details…" />
          </div>

          <div class="ap-field ap-field--full">
            <label class="ap-field-label" for="req-just">Business Justification</label>
            <textarea id="req-just" v-model="formJustification" class="k-input" rows="3" placeholder="Why this spend or access is needed now…" />
          </div>
        </div>
      </form>

      <template #footer>
        <div class="ap-modal-footer-row">
          <button class="k-btn k-btn--ghost" type="button" @click="showNewModal = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="button" :disabled="creating || policies.length === 0" @click="submitNewRequest">
            {{ creating ? 'Submitting…' : 'Submit Request' }}
          </button>
        </div>
      </template>
    </ModalDialog>

    <GovernanceCopilotDrawer
      :open="showCopilot"
      :ctx="ctx"
      :agents-available="platformIntegrations?.agents.available"
      @close="showCopilot = false"
    />
  </ResourcePage>
</template>
