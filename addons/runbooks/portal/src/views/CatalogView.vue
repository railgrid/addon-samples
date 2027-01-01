<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Activity,
  AlertTriangle,
  ArrowDown,
  ArrowRight,
  ArrowUp,
  BookOpen,
  Boxes,
  CheckCircle2,
  Clock,
  Copy,
  Download,
  History,
  Layers,
  Play,
  Plus,
  Search,
  ShieldCheck,
  Sparkles,
  Trash2,
  Workflow,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  NAME_PATTERN,
  categoryLabel,
  formatBpsPercent,
  formatDuration,
  formatShortDate,
  newRunbookObject,
  pluralize,
  severityLabel,
  slugify,
  targetKindLabel,
  type Category,
  type Environment,
  type IntegrationsResponse,
  type OverviewResponse,
  type Runbook,
  type RunbookStep,
  type Severity,
  type TargetKind,
} from '../addon'
import { errorMessage, triggerCSVDownload, type RunbooksAPI } from '../api'
import AutomateStepModal from '../components/AutomateStepModal.vue'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import type { RunbooksContext } from '../context'
import { seedDemoData } from '../demoSeed'
import {
  buildTargetCatalog,
  correlateStatuspageIncidents,
  probeStatuspageDirectory,
  type CorrelatedTarget,
  type StatuspageDirectory,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: RunbooksAPI
  ctx: RunbooksContext
  focusRunbook?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const runbooks = ref<Runbook[]>([])
const overview = ref<OverviewResponse | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const statuspage = ref<StatuspageDirectory | null>(null)

const search = ref('')
const severityFilter = ref('all')
const targetDomainFilter = ref('all')
const statusFilter = ref('all')

const seeding = ref(false)
const exporting = ref(false)

const severityChips = [
  { value: 'all', label: 'All Severities' },
  { value: 'sev1', label: 'SEV-1' },
  { value: 'sev2', label: 'SEV-2' },
  { value: 'sev3', label: 'SEV-3' },
  { value: 'routine', label: 'Routine' },
]

const targetDomainChips = [
  { value: 'all', label: 'All Targets' },
  { value: 'incident', label: 'Edge / Incident' },
  { value: 'database', label: 'Database / Infra' },
  { value: 'deployment', label: 'Deployment' },
  { value: 'security', label: 'Security' },
  { value: 'maintenance', label: 'Maintenance' },
]

const statusOptions: FormSelectOption[] = [
  { value: 'all', label: 'All statuses' },
  { value: 'active', label: 'Active' },
  { value: 'draft', label: 'Draft' },
]

const createSeverityOptions: FormSelectOption[] = [
  { value: 'sev1', label: 'SEV-1' },
  { value: 'sev2', label: 'SEV-2' },
  { value: 'sev3', label: 'SEV-3' },
  { value: 'routine', label: 'Routine' },
]

const createCategoryOptions: FormSelectOption[] = [
  { value: 'incident', label: 'Incident' },
  { value: 'deployment', label: 'Deployment' },
  { value: 'database', label: 'Database' },
  { value: 'security', label: 'Security' },
  { value: 'maintenance', label: 'Maintenance' },
]

const envOptions: FormSelectOption[] = [
  { value: 'prod', label: 'Production' },
  { value: 'staging', label: 'Staging' },
  { value: 'dev', label: 'Development' },
]

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const [rbs, ov, integ, sp] = await Promise.all([
      props.api.listRunbooks(),
      props.api.overview(),
      props.api.integrations().catch(() => null),
      probeStatuspageDirectory(props.ctx).catch(() => null),
    ])
    runbooks.value = [...rbs].sort((a, b) => (a.spec?.title ?? a.metadata.name).localeCompare(b.spec?.title ?? b.metadata.name))
    overview.value = ov
    if (integ) integrations.value = integ
    if (sp) statuspage.value = sp
    loaded.value = true
    publishState()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function publishState(): void {
  if (!props.ctx.publishViewState) return
  props.ctx.publishViewState({
    mode: 'catalog',
    location: {
      runbooks: runbooks.value.length,
      activeExecutions: overview.value?.activeExecutions?.length ?? 0,
      severityFilter: severityFilter.value,
    },
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['runbooks', 'sre'] } : {}),
  })
}

onMounted(load)
onBeforeUnmount(() => props.ctx.publishViewState?.(null))
watch([severityFilter, targetDomainFilter, statusFilter], publishState)
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchRunbooks(), props.api.watchExecutions()] }), load)

const filteredRunbooks = computed(() => {
  const q = search.value.trim().toLowerCase()
  return runbooks.value.filter(rb => {
    const spec = rb.spec
    if (!spec) return false
    if (severityFilter.value !== 'all' && spec.severity !== severityFilter.value) return false
    if (targetDomainFilter.value !== 'all' && spec.category !== targetDomainFilter.value) return false
    if (statusFilter.value === 'active' && !spec.active) return false
    if (statusFilter.value === 'draft' && spec.active) return false
    if (!q) return true
    const hay = [rb.metadata.name, spec.title, spec.service, spec.owner, spec.description ?? '', ...(spec.tags ?? [])].join(' ').toLowerCase()
    return hay.includes(q)
  })
})

const kpis = computed(() => overview.value?.kpis ?? {
  totalRunbooks: runbooks.value.length,
  activeRunbooks: runbooks.value.filter(r => r.spec?.active).length,
  runningExecutions: 0,
  executions30d: 0,
  succeeded30d: 0,
  failed30d: 0,
  successRateBps: 0,
  avgDurationSeconds: 0,
  avgDurationMinutes: 0,
})

const activeExecutions = computed(() => overview.value?.activeExecutions ?? [])

const activeStatuspageIncidents = computed(() => {
  if (!statuspage.value?.available) return []
  return statuspage.value.incidents.filter(inc => inc.status.toLowerCase() !== 'resolved')
})

function findRunbookForIncident(incTitle: string, affectedComponents: string[]): Runbook | null {
  const hay = `${incTitle} ${affectedComponents.join(' ')}`.toLowerCase()
  for (const rb of runbooks.value) {
    const svc = (rb.spec?.service ?? '').toLowerCase()
    if (svc && hay.includes(svc)) return rb
    const svcToken = svc.split('-')[0]
    if (svcToken && svcToken.length >= 3 && hay.includes(svcToken)) return rb
  }
  return runbooks.value.find(r => r.spec?.active) ?? runbooks.value[0] ?? null
}

function correlatedIncidentsCount(rb: Runbook): number {
  return correlateStatuspageIncidents(statuspage.value, {
    service: rb.spec?.service,
    tags: rb.spec?.tags,
  }).length
}

// Focused runbook preview modal
const previewRunbook = ref<Runbook | null>(null)
watch(
  [() => props.focusRunbook, runbooks],
  ([name, list]) => {
    if (!name) return
    const found = list.find(r => r.metadata.name === name)
    if (found) previewRunbook.value = found
  },
  { immediate: true },
)

// Automate Step -> Factory Draft modal
const automateOpen = ref(false)
const automateRunbook = ref<Runbook | null>(null)
const automateStepId = ref<string | undefined>(undefined)

function openAutomateModal(rb: Runbook, stepId?: string): void {
  automateRunbook.value = rb
  automateStepId.value = stepId
  automateOpen.value = true
}

// Start Execution modal with live Edge / Infrastructure target picker
const startOpen = ref(false)
const startBusy = ref(false)
const startTarget = ref<Runbook | null>(null)
const startForm = reactive({
  title: '',
  incidentRef: '',
  environment: 'prod' as Environment,
  triggeredBy: '',
  selectedTargetKey: '',
})

const startTargets = computed<CorrelatedTarget[]>(() => {
  if (!startTarget.value) return []
  return buildTargetCatalog(integrations.value, {
    service: startTarget.value.spec?.service,
    category: startTarget.value.spec?.category,
    tags: startTarget.value.spec?.tags,
  })
})

const targetPickerOptions = computed<FormSelectOption[]>(() => {
  const opts: FormSelectOption[] = [{ value: '', label: 'None (runbook service default)' }]
  for (const t of startTargets.value) {
    opts.push({
      value: `${t.kind}:${t.name}`,
      label: `${t.name} · ${targetKindLabel(t.kind)} (${t.status})`,
    })
  }
  return opts
})

const selectedStartTarget = computed<CorrelatedTarget | null>(() => {
  if (!startForm.selectedTargetKey) return null
  const [kind, ...rest] = startForm.selectedTargetKey.split(':')
  const name = rest.join(':')
  return startTargets.value.find(t => t.kind === kind && t.name === name) ?? null
})

function openStartModal(rb: Runbook, prefillIncidentRef?: string): void {
  startTarget.value = rb
  startForm.title = rb.spec?.title ?? rb.metadata.name
  startForm.incidentRef = prefillIncidentRef ?? ''
  startForm.environment = 'prod'
  startForm.triggeredBy = props.ctx.user?.displayName || props.ctx.user?.email || ''
  const ranked = buildTargetCatalog(integrations.value, {
    service: rb.spec?.service,
    category: rb.spec?.category,
    tags: rb.spec?.tags,
  })
  startForm.selectedTargetKey = ranked.length > 0 && ranked[0].score >= 4 ? `${ranked[0].kind}:${ranked[0].name}` : ''
  startOpen.value = true
}

async function submitStartExecution(): Promise<void> {
  if (!startTarget.value || startBusy.value) return
  startBusy.value = true
  try {
    let targetKind: TargetKind | undefined
    let targetName: string | undefined
    let targetLabel: string | undefined
    if (selectedStartTarget.value) {
      targetKind = selectedStartTarget.value.kind
      targetName = selectedStartTarget.value.name
      targetLabel = selectedStartTarget.value.subtitle
    }
    const out = await props.api.startExecution(startTarget.value.metadata.name, {
      title: startForm.title.trim() || undefined,
      incidentRef: startForm.incidentRef.trim() || undefined,
      environment: startForm.environment,
      triggeredBy: startForm.triggeredBy.trim() || undefined,
      targetKind,
      targetName,
      targetLabel,
    })
    startOpen.value = false
    toast('ok', `Started execution ${out.execution.metadata.name}`)
    props.go(routePath({ page: 'execution', name: out.execution.metadata.name }))
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    startBusy.value = false
  }
}

// Create Runbook modal with dynamic steps editor
interface DraftStep extends RunbookStep {
  uid: string
}

const createOpen = ref(false)
const createBusy = ref(false)
const createError = ref<string | null>(null)
const createForm = reactive({
  name: '',
  title: '',
  service: '',
  owner: '',
  severity: 'sev2' as Severity,
  category: 'incident' as Category,
  estimatedMinutes: 20,
  description: '',
  tags: '',
  active: true,
})
const draftSteps = ref<DraftStep[]>([])

function makeDraftStep(index: number): DraftStep {
  return {
    uid: `st-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`,
    id: `step-${index}`,
    title: '',
    description: '',
    command: '',
    ownerRole: 'SRE',
    expectedMinutes: 5,
    requiresApproval: false,
    rollbackNote: '',
  }
}

function openCreateModal(): void {
  createForm.name = ''
  createForm.title = ''
  createForm.service = ''
  createForm.owner = props.ctx.user?.displayName || props.ctx.user?.email || 'platform-sre'
  createForm.severity = 'sev2'
  createForm.category = 'incident'
  createForm.estimatedMinutes = 20
  createForm.description = ''
  createForm.tags = ''
  createForm.active = true
  createError.value = null
  draftSteps.value = [makeDraftStep(1), makeDraftStep(2)]
  createOpen.value = true
}

function addStep(): void {
  draftSteps.value.push(makeDraftStep(draftSteps.value.length + 1))
}

function removeStep(idx: number): void {
  if (draftSteps.value.length <= 1) return
  draftSteps.value.splice(idx, 1)
}

function moveStep(idx: number, delta: number): void {
  const next = idx + delta
  if (next < 0 || next >= draftSteps.value.length) return
  const arr = [...draftSteps.value]
  const [item] = arr.splice(idx, 1)
  arr.splice(next, 0, item)
  draftSteps.value = arr
}

async function submitCreateRunbook(): Promise<void> {
  createError.value = null
  const title = createForm.title.trim()
  const name = (createForm.name.trim() || slugify(title)).toLowerCase()
  if (!title) {
    createError.value = 'Runbook title is required.'
    return
  }
  if (!NAME_PATTERN.test(name)) {
    createError.value = 'Object name must be a lowercase DNS label (letters, digits, hyphens).'
    return
  }
  if (!createForm.service.trim() || !createForm.owner.trim()) {
    createError.value = 'Service and owner are required.'
    return
  }
  const cleanSteps = draftSteps.value.filter(s => s.title.trim().length > 0)
  if (cleanSteps.length === 0) {
    createError.value = 'Add at least one step with a title.'
    return
  }

  createBusy.value = true
  try {
    const tags = createForm.tags.split(',').map(t => t.trim()).filter(Boolean)
    const obj = newRunbookObject({
      name,
      title,
      service: createForm.service.trim(),
      owner: createForm.owner.trim(),
      severity: createForm.severity,
      category: createForm.category,
      description: createForm.description.trim(),
      estimatedMinutes: Number(createForm.estimatedMinutes) || 20,
      tags,
      steps: cleanSteps.map((s, idx) => ({
        id: s.id.trim() || slugify(s.title) || `step-${idx + 1}`,
        title: s.title.trim(),
        description: s.description?.trim(),
        command: s.command?.trim(),
        ownerRole: s.ownerRole?.trim(),
        expectedMinutes: Number(s.expectedMinutes) || 5,
        requiresApproval: !!s.requiresApproval,
        rollbackNote: s.rollbackNote?.trim(),
      })),
      active: createForm.active,
    })
    await props.api.createRunbook(obj)
    createOpen.value = false
    toast('ok', `Created runbook ${title}`)
    await load()
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    createBusy.value = false
  }
}

async function handleClone(rb: Runbook): Promise<void> {
  try {
    const out = await props.api.cloneRunbook(rb.metadata.name, {})
    toast('ok', `Cloned draft runbook ${out.runbook.spec?.title ?? out.runbook.metadata.name}`)
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  }
}

async function handleDelete(rb: Runbook): Promise<void> {
  const ok = await confirmDialog({
    title: `Delete ${rb.spec?.title ?? rb.metadata.name}?`,
    message: 'This deletes the runbook template. Completed execution logs remain in history until removed.',
    confirmLabel: 'Delete runbook',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteRunbook(rb.metadata.name, rb.metadata.uid)
    toast('ok', `Deleted ${rb.metadata.name}`)
    if (previewRunbook.value?.metadata.name === rb.metadata.name) previewRunbook.value = null
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  }
}

async function handleSeedDemo(): Promise<void> {
  if (seeding.value) return
  seeding.value = true
  try {
    const res = await seedDemoData(props.api)
    toast('ok', `Seeded ${pluralize(res.runbooksCreated, 'runbook')} and ${pluralize(res.executionsCreated, 'execution')}`)
    await load()
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    seeding.value = false
  }
}

async function handleExportCSV(): Promise<void> {
  if (exporting.value) return
  exporting.value = true
  try {
    const csv = await props.api.exportCSV({ kind: 'history' })
    triggerCSVDownload(csv, 'runbook-executions.csv')
    toast('ok', 'Exported runbook execution history CSV')
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    exporting.value = false
  }
}

function severityPillClass(severity: string | undefined): string {
  switch (severity) {
    case 'sev1':
      return 'rb-pill--sev1'
    case 'sev2':
      return 'rb-pill--sev2'
    case 'sev3':
      return 'rb-pill--sev3'
    default:
      return 'rb-pill--routine'
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Runbooks"
    subtitle="Operational execution engine across Railgrid Edges & Infrastructure with approval guards, audit reports, and Draft Factory automation."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :retryable="true"
    @retry="load"
  >
    <template #actions>
      <div class="rb-header-actions">
        <nav class="rb-nav-pills" aria-label="Runbooks navigation">
          <a class="rb-nav-pill is-active" :href="href('runbooks')" @click="go('runbooks', $event)">
            <BookOpen :size="14" aria-hidden="true" />
            <span>Catalog</span>
          </a>
          <a class="rb-nav-pill" :href="href('history')" @click="go('history', $event)">
            <History :size="14" aria-hidden="true" />
            <span>History</span>
          </a>
        </nav>
        <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="handleSeedDemo">
          <Sparkles :size="14" aria-hidden="true" />
          <span>{{ seeding ? 'Seeding…' : 'Seed Demo' }}</span>
        </button>
        <button type="button" class="k-btn k-btn--ghost" :disabled="exporting" @click="handleExportCSV">
          <Download :size="14" aria-hidden="true" />
          <span>Export CSV</span>
        </button>
        <button type="button" class="k-btn k-btn--primary" @click="openCreateModal">
          <Plus :size="14" aria-hidden="true" />
          <span>New Runbook</span>
        </button>
      </div>
    </template>

    <!-- Connected Railgrid Platform Apps Bar (6 optional platform add-ons + companion Statuspage) -->
    <ConnectedAppsBar :integrations="integrations" :statuspage="statuspage" :loading="loading" />

    <!-- Companion Statuspage Active Incident Alert -->
    <section
      v-if="activeStatuspageIncidents.length > 0"
      class="rb-incident-banner"
      aria-label="Correlated Statuspage active incidents"
    >
      <div class="rb-incident-banner__head">
        <div class="rb-incident-banner__title">
          <AlertTriangle :size="15" aria-hidden="true" />
          <span>{{ pluralize(activeStatuspageIncidents.length, 'active Statuspage incident') }} detected</span>
        </div>
        <span class="rb-pill rb-pill--sev1">Live Statuspage</span>
      </div>
      <div class="rb-incident-banner__list">
        <div v-for="inc in activeStatuspageIncidents.slice(0, 2)" :key="inc.name" class="rb-incident-row">
          <div class="rb-incident-row__info">
            <span class="rb-pill" :class="inc.impact === 'critical' ? 'rb-pill--sev1' : 'rb-pill--sev2'">
              {{ inc.impact.toUpperCase() }}
            </span>
            <strong class="rb-incident-row__title">{{ inc.title }}</strong>
            <span class="rb-muted rb-nowrap">{{ inc.status }}</span>
            <span v-if="inc.affectedComponents.length" class="rb-muted rb-truncate">
              · {{ inc.affectedComponents.join(', ') }}
            </span>
          </div>
          <button
            v-if="findRunbookForIncident(inc.title, inc.affectedComponents)"
            type="button"
            class="k-btn k-btn--primary rb-btn-xs"
            @click="openStartModal(findRunbookForIncident(inc.title, inc.affectedComponents)!, inc.name.toUpperCase())"
          >
            <Play :size="11" aria-hidden="true" />
            <span>Launch Runbook</span>
          </button>
        </div>
      </div>
    </section>

    <!-- KPI Cards -->
    <div class="rb-kpi-grid">
      <div class="rb-kpi-card">
        <div class="rb-kpi-top">
          <span class="rb-kpi-label">Active Runbooks</span>
          <BookOpen :size="15" class="rb-kpi-icon" aria-hidden="true" />
        </div>
        <div class="rb-kpi-value">{{ kpis.activeRunbooks }}</div>
        <div class="rb-kpi-sub">{{ pluralize(kpis.totalRunbooks, 'template') }} total</div>
      </div>
      <div class="rb-kpi-card">
        <div class="rb-kpi-top">
          <span class="rb-kpi-label">Running Now</span>
          <Activity :size="15" class="rb-kpi-icon" aria-hidden="true" />
        </div>
        <div class="rb-kpi-value">{{ kpis.runningExecutions }}</div>
        <div class="rb-kpi-sub">{{ pluralize(kpis.executions30d, 'run') }} in last 30d</div>
      </div>
      <div class="rb-kpi-card">
        <div class="rb-kpi-top">
          <span class="rb-kpi-label">30d Success Rate</span>
          <CheckCircle2 :size="15" class="rb-kpi-icon" aria-hidden="true" />
        </div>
        <div class="rb-kpi-value">{{ formatBpsPercent(kpis.successRateBps) }}</div>
        <div class="rb-kpi-sub">{{ kpis.succeeded30d }} passed · {{ kpis.failed30d }} failed</div>
      </div>
      <div class="rb-kpi-card">
        <div class="rb-kpi-top">
          <span class="rb-kpi-label">Avg MTTR</span>
          <Clock :size="15" class="rb-kpi-icon" aria-hidden="true" />
        </div>
        <div class="rb-kpi-value">{{ formatDuration(kpis.avgDurationSeconds) }}</div>
        <div class="rb-kpi-sub">
          <template v-if="integrations?.edges.available || integrations?.infrastructure.available">
            {{ (integrations?.edges.connectedCount ?? 0) }} edges · {{ (integrations?.infrastructure.readyCount ?? 0) }} infra ready
          </template>
          <template v-else>Across terminal runs</template>
        </div>
      </div>
    </div>

    <!-- Active Executions Banner -->
    <section v-if="activeExecutions.length > 0" class="rb-active-banner" aria-label="Active executions">
      <div class="rb-active-header">
        <div class="rb-active-title">
          <Activity :size="15" class="rb-kpi-icon" aria-hidden="true" />
          <span>{{ pluralize(activeExecutions.length, 'active execution') }} in progress</span>
        </div>
        <a class="rb-nav-pill" :href="href('history')" @click="go('history', $event)">
          <span>View all</span>
          <ArrowRight :size="13" aria-hidden="true" />
        </a>
      </div>
      <div class="rb-active-list">
        <a
          v-for="exec in activeExecutions"
          :key="exec.name"
          class="rb-active-item"
          :href="href(routePath({ page: 'execution', name: exec.name }))"
          @click="go(routePath({ page: 'execution', name: exec.name }), $event)"
        >
          <div class="rb-active-item-top">
            <span class="rb-active-item-name">{{ exec.title }}</span>
            <span class="rb-pill rb-pill--running">{{ formatBpsPercent(exec.progressBps) }}</span>
          </div>
          <div class="rb-progress-track">
            <div class="rb-progress-fill" :style="{ width: `${Math.min(100, Math.round(exec.progressBps / 100))}%` }" />
          </div>
          <div class="rb-active-meta">
            <span>{{ exec.environment.toUpperCase() }}</span>
            <span v-if="exec.incidentRef">{{ exec.incidentRef }}</span>
            <span class="rb-tabular">{{ exec.completedSteps + exec.skippedSteps + exec.failedSteps }}/{{ exec.totalSteps }} steps</span>
            <span class="rb-tabular">{{ formatDuration(exec.durationSeconds) }} elapsed</span>
          </div>
        </a>
      </div>
    </section>

    <!-- Severity & Target Domain Filter Chips + Search -->
    <div class="rb-filter-stack">
      <div class="rb-chip-bar" role="group" aria-label="Filter by severity and target domain">
        <div class="rb-chip-group">
          <button
            v-for="chip in severityChips"
            :key="chip.value"
            type="button"
            class="rb-filter-chip"
            :class="{ 'is-active': severityFilter === chip.value }"
            @click="severityFilter = chip.value"
          >
            {{ chip.label }}
          </button>
        </div>
        <div class="rb-chip-divider" aria-hidden="true" />
        <div class="rb-chip-group">
          <button
            v-for="chip in targetDomainChips"
            :key="chip.value"
            type="button"
            class="rb-filter-chip"
            :class="{ 'is-active': targetDomainFilter === chip.value }"
            @click="targetDomainFilter = chip.value"
          >
            {{ chip.label }}
          </button>
        </div>
      </div>

      <div class="rb-toolbar">
        <div class="rb-filters">
          <div class="rb-search-wrap">
            <Search :size="14" class="rb-search-icon" aria-hidden="true" />
            <input
              v-model="search"
              type="search"
              class="k-input rb-search-input"
              placeholder="Search runbooks, service, owner, tags…"
              aria-label="Search runbooks"
            />
          </div>
          <div class="rb-select-wrap">
            <FormSelect v-model="statusFilter" :options="statusOptions" aria-label="Filter by status" size="sm" />
          </div>
        </div>
        <span class="rb-muted rb-nowrap rb-tabular">{{ pluralize(filteredRunbooks.length, 'runbook') }}</span>
      </div>
    </div>

    <!-- Runbook Catalog Table -->
    <div class="rb-table-card">
      <div v-if="filteredRunbooks.length === 0" class="rb-empty">
        <BookOpen :size="28" aria-hidden="true" />
        <div>No runbooks match the current filter.</div>
        <div class="rb-header-actions">
          <button type="button" class="k-btn k-btn--ghost" @click="handleSeedDemo">
            <Sparkles :size="14" aria-hidden="true" />
            <span>Seed Demo</span>
          </button>
          <button type="button" class="k-btn k-btn--primary" @click="openCreateModal">
            <Plus :size="14" aria-hidden="true" />
            <span>New Runbook</span>
          </button>
        </div>
      </div>
      <table v-else class="k-table">
        <colgroup>
          <col />
          <col style="width: 82px" />
          <col style="width: 102px" />
          <col style="width: 58px" />
          <col style="width: 78px" />
          <col style="width: 132px" />
          <col style="width: 162px" />
        </colgroup>
        <thead>
          <tr>
            <th>Runbook</th>
            <th>Severity</th>
            <th>Category</th>
            <th class="rb-num">Steps</th>
            <th class="rb-num">Success</th>
            <th class="rb-num">Last Run</th>
            <th class="rb-num">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="rb in filteredRunbooks" :key="rb.metadata.name">
            <td>
              <div class="rb-cell-primary">
                <div class="rb-cell-title-row">
                  <a
                    href="#"
                    class="rb-cell-title rb-cell-link"
                    @click.prevent="previewRunbook = rb"
                  >
                    {{ rb.spec?.title ?? rb.metadata.name }}
                  </a>
                  <span v-if="correlatedIncidentsCount(rb) > 0" class="rb-pill rb-pill--sev1">
                    {{ correlatedIncidentsCount(rb) }} incident
                  </span>
                </div>
                <span class="rb-cell-sub">
                  {{ rb.spec?.service }} · {{ rb.spec?.owner }} · v{{ rb.spec?.version ?? 1 }}
                  <template v-if="!rb.spec?.active"> · Draft</template>
                </span>
              </div>
            </td>
            <td>
              <span class="rb-pill" :class="severityPillClass(rb.spec?.severity)">
                {{ severityLabel(rb.spec?.severity) }}
              </span>
            </td>
            <td>
              <span class="rb-pill rb-pill--neutral">{{ categoryLabel(rb.spec?.category) }}</span>
            </td>
            <td class="rb-num">{{ rb.spec?.steps?.length ?? rb.status?.stepCount ?? 0 }}</td>
            <td class="rb-num">
              <template v-if="(rb.status?.executionCount ?? 0) > 0">
                {{ formatBpsPercent(rb.status?.successRateBps) }}
              </template>
              <span v-else class="rb-muted">—</span>
            </td>
            <td class="rb-num">
              <span class="rb-muted rb-nowrap">{{ formatShortDate(rb.status?.lastExecutedAt) }}</span>
            </td>
            <td class="rb-num">
              <div class="rb-row-actions">
                <button
                  type="button"
                  class="k-btn k-btn--primary rb-btn-xs"
                  title="Start execution"
                  @click="openStartModal(rb)"
                >
                  <Play :size="12" aria-hidden="true" />
                  <span>Run</span>
                </button>
                <button
                  type="button"
                  class="rb-icon-btn rb-icon-btn--accent"
                  title="Automate step as Draft Factory WorkItem"
                  aria-label="Automate step in Factory"
                  @click="openAutomateModal(rb)"
                >
                  <Workflow :size="14" aria-hidden="true" />
                </button>
                <button
                  type="button"
                  class="rb-icon-btn rb-icon-btn--accent"
                  title="Clone as draft"
                  aria-label="Clone runbook"
                  @click="handleClone(rb)"
                >
                  <Copy :size="14" aria-hidden="true" />
                </button>
                <button
                  type="button"
                  class="rb-icon-btn rb-icon-btn--danger"
                  title="Delete runbook"
                  aria-label="Delete runbook"
                  @click="handleDelete(rb)"
                >
                  <Trash2 :size="14" aria-hidden="true" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Quick-Launch Execution Modal with Live Edge / Infrastructure Target Picker -->
    <ModalDialog
      :open="startOpen"
      :teleport-to="false"
      size="sm"
      title="Launch Runbook Execution"
      :description="startTarget?.spec?.title ?? ''"
      :busy="startBusy"
      @close="startOpen = false"
    >
      <div class="rb-form-grid">
        <div class="rb-field rb-field--full">
          <label class="rb-field-label" for="rb-exec-title">Execution title</label>
          <input id="rb-exec-title" v-model="startForm.title" type="text" class="k-input" placeholder="e.g. Payments DB failover" />
        </div>
        <div class="rb-field">
          <label class="rb-field-label" for="rb-exec-incident">Incident ref (optional)</label>
          <input id="rb-exec-incident" v-model="startForm.incidentRef" type="text" class="k-input" placeholder="INC-2026-104" />
        </div>
        <div class="rb-field">
          <label class="rb-field-label">Environment</label>
          <FormSelect v-model="startForm.environment" :options="envOptions" aria-label="Environment" />
        </div>
        <div class="rb-field rb-field--full">
          <label class="rb-field-label">Target Edge / Infrastructure Resource</label>
          <FormSelect
            v-model="startForm.selectedTargetKey"
            :options="targetPickerOptions"
            aria-label="Target Edge or Infrastructure Resource"
          />
          <div v-if="selectedStartTarget" class="rb-target-preview">
            <Boxes v-if="selectedStartTarget.kind !== 'instance'" :size="13" aria-hidden="true" />
            <Layers v-else :size="13" aria-hidden="true" />
            <span>{{ selectedStartTarget.subtitle }}</span>
            <span class="rb-pill" :class="selectedStartTarget.healthy ? 'rb-pill--success' : 'rb-pill--warning'">
              {{ selectedStartTarget.status }}
            </span>
          </div>
          <span v-else-if="!integrations?.edges.available && !integrations?.infrastructure.available" class="rb-muted" style="font-size: 11.5px">
            Bind Edges or Infrastructure to attach live cluster, host, or instance targets.
          </span>
        </div>
        <div class="rb-field rb-field--full">
          <label class="rb-field-label" for="rb-exec-by">Triggered by</label>
          <input id="rb-exec-by" v-model="startForm.triggeredBy" type="text" class="k-input" placeholder="operator name" />
        </div>
      </div>
      <template #footer>
        <div class="rb-modal-footer">
          <button type="button" class="k-btn k-btn--ghost" :disabled="startBusy" @click="startOpen = false">Cancel</button>
          <button type="button" class="k-btn k-btn--primary" :disabled="startBusy" @click="submitStartExecution">
            <Play :size="13" aria-hidden="true" />
            <span>{{ startBusy ? 'Launching…' : 'Start Execution' }}</span>
          </button>
        </div>
      </template>
    </ModalDialog>

    <!-- Runbook Preview Modal -->
    <ModalDialog
      :open="!!previewRunbook"
      :teleport-to="false"
      size="lg"
      :title="previewRunbook?.spec?.title ?? previewRunbook?.metadata.name ?? ''"
      :description="`${previewRunbook?.spec?.service ?? ''} · ${previewRunbook?.spec?.owner ?? ''} · Est. ${previewRunbook?.spec?.estimatedMinutes ?? 0}m`"
      @close="previewRunbook = null"
    >
      <div v-if="previewRunbook" class="rb-detail-drawer">
        <div class="rb-exec-meta-row">
          <span class="rb-pill" :class="severityPillClass(previewRunbook.spec?.severity)">
            {{ severityLabel(previewRunbook.spec?.severity) }}
          </span>
          <span class="rb-pill rb-pill--neutral">{{ categoryLabel(previewRunbook.spec?.category) }}</span>
          <span class="rb-pill" :class="previewRunbook.spec?.active ? 'rb-pill--success' : 'rb-pill--neutral'">
            {{ previewRunbook.spec?.active ? 'Active' : 'Draft' }}
          </span>
          <span class="rb-muted rb-tabular">{{ pluralize(previewRunbook.spec?.steps?.length ?? 0, 'step') }}</span>
          <span class="rb-muted rb-tabular">{{ pluralize(previewRunbook.status?.executionCount ?? 0, 'execution') }}</span>
        </div>
        <p v-if="previewRunbook.spec?.description" class="rb-step-desc">{{ previewRunbook.spec.description }}</p>
        <div v-if="previewRunbook.spec?.tags?.length" class="rb-tags">
          <span v-for="tag in previewRunbook.spec.tags" :key="tag" class="rb-pill rb-pill--neutral">{{ tag }}</span>
        </div>
        <div class="rb-step-list">
          <div v-for="(step, idx) in previewRunbook.spec?.steps ?? []" :key="step.id" class="rb-step-card">
            <div class="rb-step-header">
              <div class="rb-step-title-group">
                <span class="rb-step-index">{{ idx + 1 }}</span>
                <span class="rb-step-title">{{ step.title }}</span>
                <span v-if="step.ownerRole" class="rb-pill rb-pill--neutral">{{ step.ownerRole }}</span>
                <span v-if="step.requiresApproval" class="rb-pill rb-pill--warning">
                  <ShieldCheck :size="11" aria-hidden="true" />
                  <span>Approval gate</span>
                </span>
                <span class="rb-muted rb-tabular">{{ step.expectedMinutes ?? 5 }}m</span>
              </div>
              <button
                type="button"
                class="k-btn k-btn--ghost rb-btn-xs"
                @click="() => { const rb = previewRunbook!; previewRunbook = null; openAutomateModal(rb, step.id) }"
              >
                <Workflow :size="11" aria-hidden="true" />
                <span>Automate</span>
              </button>
            </div>
            <p v-if="step.description" class="rb-step-desc">{{ step.description }}</p>
            <div v-if="step.command" class="rb-command-box">
              <pre class="rb-command-code">{{ step.command }}</pre>
            </div>
          </div>
        </div>
      </div>
      <template #footer>
        <div class="rb-modal-footer">
          <button type="button" class="k-btn k-btn--ghost" @click="previewRunbook = null">Close</button>
          <button
            v-if="previewRunbook"
            type="button"
            class="k-btn k-btn--ghost"
            @click="handleClone(previewRunbook)"
          >
            <Copy :size="13" aria-hidden="true" />
            <span>Clone Draft</span>
          </button>
          <button
            v-if="previewRunbook"
            type="button"
            class="k-btn k-btn--primary"
            @click="() => { const target = previewRunbook!; previewRunbook = null; openStartModal(target) }"
          >
            <Play :size="13" aria-hidden="true" />
            <span>Start Execution</span>
          </button>
        </div>
      </template>
    </ModalDialog>

    <!-- Automate Step -> Factory Draft Modal -->
    <AutomateStepModal
      :open="automateOpen"
      :api="api"
      :runbook="automateRunbook"
      :initial-step-id="automateStepId"
      :integrations="integrations"
      @close="automateOpen = false"
      @created="load"
    />

    <!-- New Runbook Modal with Dynamic Steps Editor -->
    <ModalDialog
      :open="createOpen"
      :teleport-to="false"
      size="lg"
      title="New Runbook"
      description="Define metadata and ordered execution steps, command snippets, approval gates, and rollback notes."
      :busy="createBusy"
      @close="createOpen = false"
    >
      <div class="rb-detail-drawer">
        <p v-if="createError" class="rb-inline-error" role="alert">
          {{ createError }}
        </p>
        <div class="rb-form-grid">
          <div class="rb-field">
            <label class="rb-field-label" for="rb-new-title">Title</label>
            <input id="rb-new-title" v-model="createForm.title" type="text" class="k-input" placeholder="Redis Cluster Eviction Recovery" />
          </div>
          <div class="rb-field">
            <label class="rb-field-label" for="rb-new-name">Resource name (optional)</label>
            <input id="rb-new-name" v-model="createForm.name" type="text" class="k-input" placeholder="auto-generated from title" />
          </div>
          <div class="rb-field">
            <label class="rb-field-label" for="rb-new-service">Service</label>
            <input id="rb-new-service" v-model="createForm.service" type="text" class="k-input" placeholder="payments-api" />
          </div>
          <div class="rb-field">
            <label class="rb-field-label" for="rb-new-owner">Owner team</label>
            <input id="rb-new-owner" v-model="createForm.owner" type="text" class="k-input" placeholder="platform-sre" />
          </div>
          <div class="rb-field">
            <label class="rb-field-label">Severity</label>
            <FormSelect v-model="createForm.severity" :options="createSeverityOptions" aria-label="Severity" />
          </div>
          <div class="rb-field">
            <label class="rb-field-label">Category</label>
            <FormSelect v-model="createForm.category" :options="createCategoryOptions" aria-label="Category" />
          </div>
          <div class="rb-field">
            <label class="rb-field-label" for="rb-new-est">Estimated minutes</label>
            <input id="rb-new-est" v-model.number="createForm.estimatedMinutes" type="number" min="1" max="1440" class="k-input" />
          </div>
          <div class="rb-field">
            <label class="rb-field-label" for="rb-new-tags">Tags (comma-separated)</label>
            <input id="rb-new-tags" v-model="createForm.tags" type="text" class="k-input" placeholder="postgres, failover, tier-0" />
          </div>
          <div class="rb-field rb-field--full">
            <label class="rb-field-label" for="rb-new-desc">Description</label>
            <textarea id="rb-new-desc" v-model="createForm.description" class="k-input rb-textarea" placeholder="Scope, prerequisites, and expected outcome." />
          </div>
          <div class="rb-field rb-field--full">
            <label class="rb-checkbox-row">
              <input v-model="createForm.active" type="checkbox" />
              <span>Mark runbook active and ready for live executions</span>
            </label>
          </div>
        </div>

        <div class="rb-active-header">
          <strong style="font-size: 13px">Ordered Steps ({{ draftSteps.length }})</strong>
          <button type="button" class="k-btn k-btn--ghost rb-btn-xs" @click="addStep">
            <Plus :size="13" aria-hidden="true" />
            <span>Add Step</span>
          </button>
        </div>

        <div class="rb-step-list">
          <div v-for="(step, idx) in draftSteps" :key="step.uid" class="rb-editor-step">
            <div class="rb-editor-step-head">
              <div class="rb-step-title-group">
                <span class="rb-step-index">{{ idx + 1 }}</span>
                <strong style="font-size: 12.5px">Step {{ idx + 1 }}</strong>
              </div>
              <div class="rb-row-actions">
                <button type="button" class="rb-icon-btn" :disabled="idx === 0" title="Move up" aria-label="Move step up" @click="moveStep(idx, -1)">
                  <ArrowUp :size="13" aria-hidden="true" />
                </button>
                <button type="button" class="rb-icon-btn" :disabled="idx === draftSteps.length - 1" title="Move down" aria-label="Move step down" @click="moveStep(idx, 1)">
                  <ArrowDown :size="13" aria-hidden="true" />
                </button>
                <button type="button" class="rb-icon-btn rb-icon-btn--danger" :disabled="draftSteps.length <= 1" title="Remove step" aria-label="Remove step" @click="removeStep(idx)">
                  <Trash2 :size="13" aria-hidden="true" />
                </button>
              </div>
            </div>
            <div class="rb-form-grid">
              <div class="rb-field">
                <label class="rb-field-label">Step title</label>
                <input v-model="step.title" type="text" class="k-input" placeholder="Verify standby replication lag" />
              </div>
              <div class="rb-field">
                <label class="rb-field-label">Step ID</label>
                <input v-model="step.id" type="text" class="k-input" placeholder="step-1" />
              </div>
              <div class="rb-field">
                <label class="rb-field-label">Owner role</label>
                <input v-model="step.ownerRole" type="text" class="k-input" placeholder="SRE / IC / DBA" />
              </div>
              <div class="rb-field">
                <label class="rb-field-label">Expected minutes</label>
                <input v-model.number="step.expectedMinutes" type="number" min="1" max="480" class="k-input" />
              </div>
              <div class="rb-field rb-field--full">
                <label class="rb-field-label">Operator instructions</label>
                <input v-model="step.description" type="text" class="k-input" placeholder="What to verify before advancing…" />
              </div>
              <div class="rb-field rb-field--full">
                <label class="rb-field-label">Command snippet (optional)</label>
                <input v-model="step.command" type="text" class="k-input" placeholder="kubectl rollout status deploy/payments -n prod" />
              </div>
              <div class="rb-field rb-field--full">
                <label class="rb-field-label">Rollback note (optional)</label>
                <input v-model="step.rollbackNote" type="text" class="k-input" placeholder="How to undo this step safely…" />
              </div>
              <div class="rb-field rb-field--full">
                <label class="rb-checkbox-row">
                  <input v-model="step.requiresApproval" type="checkbox" />
                  <span>Require approval gate before skipping or proceeding past this step</span>
                </label>
              </div>
            </div>
          </div>
        </div>
      </div>

      <template #footer>
        <div class="rb-modal-footer">
          <button type="button" class="k-btn k-btn--ghost" :disabled="createBusy" @click="createOpen = false">Cancel</button>
          <button type="button" class="k-btn k-btn--primary" :disabled="createBusy" @click="submitCreateRunbook">
            <Plus :size="13" aria-hidden="true" />
            <span>{{ createBusy ? 'Creating…' : 'Create Runbook' }}</span>
          </button>
        </div>
      </template>
    </ModalDialog>
  </ResourcePage>
</template>
