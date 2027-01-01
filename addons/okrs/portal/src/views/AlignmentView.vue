<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import { toast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  AlertTriangle,
  CalendarRange,
  ChevronsDownUp,
  ChevronsUpDown,
  ClipboardCheck,
  Database,
  Download,
  FileText,
  GitFork,
  Plus,
  RefreshCw,
  Sparkles,
  Target,
  TrendingUp,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  GROUP,
  VERSION,
  formatMetric,
  pluralize,
  slugify,
  type AlignmentData,
  type AlignmentNode,
  type Confidence,
  type ConfidenceDistribution,
  type IntegrationsResponse,
  type KeyResult,
  type KeyResultSummary,
  type MetricType,
  type Objective,
  type ObjectiveLevel,
  type OverviewData,
  type StatusDistribution,
  type WorksuiteDocResult,
} from '../addon'
import { errorMessage, type OKRsAPI } from '../api'
import AlignmentNodeCard from '../components/AlignmentNodeCard.vue'
import CheckinModal, { type CheckinTarget } from '../components/CheckinModal.vue'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import LiveSignalsStrip from '../components/LiveSignalsStrip.vue'
import OkrChartsPanel from '../components/OkrChartsPanel.vue'
import OkrCoachDrawer from '../components/OkrCoachDrawer.vue'
import WorksuiteQbrModal from '../components/WorksuiteQbrModal.vue'
import { publishOkrsViewState, type OKRsContext } from '../context'
import { downloadCsv } from '../lib/csv'
import {
  buildClientCycleQbrMarkdown,
  downloadMarkdownFile,
  fetchCompanionSignals,
  type CompanionSignals,
} from '../lib/railgridIntegrations'
import { seedDemoWorkspace } from '../seed'

const props = defineProps<{
  api: OKRsAPI
  ctx: OKRsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const loading = ref(true)
const loaded = ref(false)
const err = ref('')
const overview = ref<OverviewData | null>(null)
const alignment = ref<AlignmentData | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const signals = ref<CompanionSignals | null>(null)
const selectedCycle = ref('')
const seeding = ref(false)
const statusFilter = ref<'all' | 'on_track' | 'at_risk' | 'behind'>('all')
const forceExpanded = ref<boolean | null>(null)
const expandKey = ref(0)

// Drawers & Modals
const coachOpen = ref(false)
const qbrOpen = ref(false)
const qbrBusy = ref(false)
const qbrResult = ref<WorksuiteDocResult | null>(null)

// Check-in modal state
const checkinOpen = ref(false)
const checkinTarget = ref<CheckinTarget | null>(null)

// New Objective modal state
const objModalOpen = ref(false)
const objBusy = ref(false)
const objErr = ref('')
const objTitle = ref('')
const objDescription = ref('')
const objLevel = ref<ObjectiveLevel>('team')
const objTeam = ref('')
const objOwner = ref('')
const objParentRef = ref('')
const objCycleRef = ref('')

// New Key Result modal state
const krModalOpen = ref(false)
const krBusy = ref(false)
const krErr = ref('')
const krTitle = ref('')
const krObjectiveRef = ref('')
const krCycleRef = ref('')
const krOwner = ref('')
const krMetricType = ref<MetricType>('number')
const krStart = ref('0')
const krTarget = ref('100')
const krCurrent = ref('0')
const krWeight = ref('1')
const krConfidence = ref<Confidence>('medium')
const krNotes = ref('')

const levelOptions = [
  { value: 'company', label: 'Company' },
  { value: 'department', label: 'Department' },
  { value: 'team', label: 'Team' },
]

const metricOptions = [
  { value: 'number', label: 'Number' },
  { value: 'percent', label: 'Percent (%)' },
  { value: 'currency_cents', label: 'Currency (cents)' },
  { value: 'boolean', label: 'Boolean (0/1)' },
]

const confidenceOptions = [
  { value: 'high', label: 'High' },
  { value: 'medium', label: 'Medium' },
  { value: 'low', label: 'Low' },
]

const coachPrompts = [
  'Which Objectives or KRs are most at risk this cycle?',
  'Draft an executive QBR summary tying CRM and Helpdesk signals to our OKRs.',
  'Suggest sharper measurable Key Results for our Product team.',
  'Check which KRs need a weekly check-in right now.',
]

const cycleOptions = computed(() =>
  (alignment.value?.cycles ?? overview.value?.cycles ?? []).map(c => ({
    value: c.name,
    label: `${c.displayName} (${c.state})`,
  })),
)

const activeCycleBrief = computed(() =>
  (alignment.value?.cycles ?? []).find(c => c.name === selectedCycle.value) ?? overview.value?.activeCycle ?? undefined,
)

const flatObjectives = computed(() => {
  const out: Array<{ name: string; title: string; cycleRef: string }> = []
  const walk = (nodes: AlignmentNode[]) => {
    for (const n of nodes) {
      out.push({ name: n.name, title: n.title, cycleRef: n.cycleRef })
      if (n.children.length) walk(n.children)
    }
  }
  walk(alignment.value?.tree ?? [])
  return out
})

const parentObjectiveOptions = computed(() => [
  { value: '', label: 'None (top-level objective)' },
  ...flatObjectives.value.map(o => ({ value: o.name, label: o.title })),
])

const krObjectiveOptions = computed(() =>
  flatObjectives.value.map(o => ({ value: o.name, label: o.title })),
)

const hasData = computed(() => (overview.value?.cycles.length ?? 0) > 0 || (alignment.value?.tree.length ?? 0) > 0)

function collectKRs(nodes: AlignmentNode[]): KeyResultSummary[] {
  const out: KeyResultSummary[] = []
  const walk = (list: AlignmentNode[]) => {
    for (const n of list) {
      out.push(...n.keyResults)
      if (n.children.length) walk(n.children)
    }
  }
  walk(nodes)
  return out
}

const confidenceDist = computed<ConfidenceDistribution>(() => {
  const server = alignment.value?.confidenceDistribution ?? overview.value?.confidenceDistribution
  if (server && server.total > 0) return server
  const all = collectKRs(alignment.value?.tree ?? [])
  const d: ConfidenceDistribution = { high: 0, medium: 0, low: 0, total: all.length }
  for (const kr of all) {
    if (kr.confidence === 'high') d.high++
    else if (kr.confidence === 'low') d.low++
    else d.medium++
  }
  return d
})

const statusDist = computed<StatusDistribution>(() => {
  const server = alignment.value?.statusDistribution ?? overview.value?.statusDistribution
  if (server && server.total > 0) return server
  const all = collectKRs(alignment.value?.tree ?? [])
  const d: StatusDistribution = { on_track: 0, at_risk: 0, behind: 0, completed: 0, total: all.length }
  for (const kr of all) {
    if (kr.status === 'completed') d.completed++
    else if (kr.status === 'at_risk') d.at_risk++
    else if (kr.status === 'behind') d.behind++
    else d.on_track++
  }
  return d
})

const paceTrajectory = computed(() => alignment.value?.paceTrajectory ?? overview.value?.paceTrajectory ?? [])

const filteredTree = computed<AlignmentNode[]>(() => {
  const tree = alignment.value?.tree ?? []
  if (statusFilter.value === 'all') return tree
  const target = statusFilter.value
  const filterNodes = (nodes: AlignmentNode[]): AlignmentNode[] => {
    const out: AlignmentNode[] = []
    for (const n of nodes) {
      const childMatches = filterNodes(n.children)
      const selfMatches = n.state === target || n.keyResults.some(kr => kr.status === target)
      if (selfMatches || childMatches.length > 0) {
        out.push({ ...n, children: childMatches })
      }
    }
    return out
  }
  return filterNodes(tree)
})

function setExpandAll(val: boolean): void {
  expandKey.value++
  forceExpanded.value = val
}

async function load(cycle?: string): Promise<void> {
  loading.value = true
  err.value = ''
  try {
    const [ov, al, intRes, sigRes] = await Promise.all([
      props.api.overview(),
      props.api.alignment(cycle ?? (selectedCycle.value || undefined)),
      props.api.integrations().catch(() => null),
      fetchCompanionSignals(props.ctx).catch(() => null),
    ])
    overview.value = ov
    alignment.value = al
    selectedCycle.value = al.cycle
    integrations.value = intRes
    signals.value = sigRes
    loaded.value = true
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

async function selectCycle(name: string): Promise<void> {
  selectedCycle.value = name
  await load(name)
}

function exportCsv(): void {
  const tree = alignment.value?.tree ?? []
  const headers = ['Cycle', 'Level', 'Team', 'Objective', 'Objective State', 'Objective Progress %', 'Key Result', 'Owner', 'Metric Type', 'Start', 'Current', 'Target', 'KR Progress %', 'KR Status', 'Confidence', 'Weight']
  const rows: (string | number)[][] = []
  const walk = (nodes: AlignmentNode[]) => {
    for (const n of nodes) {
      if (n.keyResults.length === 0) {
        rows.push([n.cycleRef, n.level, n.team || 'Unassigned', n.title, n.state, n.progressPct, '', n.owner || '', '', '', '', '', '', '', n.confidence, ''])
      } else {
        for (const kr of n.keyResults) {
          rows.push([
            n.cycleRef,
            n.level,
            n.team || 'Unassigned',
            n.title,
            n.state,
            n.progressPct,
            kr.title,
            kr.owner || '',
            kr.metricType,
            formatMetric(kr.metricType, kr.startValue),
            formatMetric(kr.metricType, kr.currentValue),
            formatMetric(kr.metricType, kr.targetValue),
            kr.progressPct,
            kr.status,
            kr.confidence,
            kr.weight,
          ])
        }
      }
      if (n.children.length) walk(n.children)
    }
  }
  walk(tree)
  downloadCsv(`okrs-${selectedCycle.value || 'alignment'}.csv`, headers, rows)
  toast('ok', 'Exported formula-safe OKR CSV.')
}

function exportMarkdownQbr(): void {
  const md = buildClientCycleQbrMarkdown(activeCycleBrief.value, alignment.value?.tree ?? [], signals.value)
  downloadMarkdownFile(`okr-qbr-${selectedCycle.value || 'cycle'}.md`, md)
  toast('ok', 'Downloaded Markdown QBR readout.')
}

async function publishCycleQbr(): Promise<void> {
  const cycleName = selectedCycle.value || activeCycleBrief.value?.name
  if (!cycleName) return
  qbrBusy.value = true
  try {
    qbrResult.value = await props.api.publishCycleQbr(cycleName)
    qbrOpen.value = true
  } catch (e) {
    // Fall back cleanly to preview modal if backend endpoint is unavailable.
    const md = buildClientCycleQbrMarkdown(activeCycleBrief.value, alignment.value?.tree ?? [], signals.value)
    qbrResult.value = {
      available: false,
      library: 'default',
      title: `QBR OKR Readout — ${activeCycleBrief.value?.displayName || cycleName}`,
      markdown: md,
      previewMarkdown: md,
      reason: errorMessage(e),
    }
    qbrOpen.value = true
  } finally {
    qbrBusy.value = false
  }
}

async function handleSeed(): Promise<void> {
  seeding.value = true
  err.value = ''
  try {
    await seedDemoWorkspace(props.api)
    toast('ok', 'Seeded Q1 2027 demo OKRs and check-ins.')
    await load('q1-2027')
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    seeding.value = false
  }
}

function openNewObjective(): void {
  objTitle.value = ''
  objDescription.value = ''
  objLevel.value = 'team'
  objTeam.value = ''
  objOwner.value = ''
  objParentRef.value = ''
  objCycleRef.value = selectedCycle.value || (cycleOptions.value[0]?.value ?? '')
  objErr.value = ''
  objModalOpen.value = true
}

async function submitObjective(): Promise<void> {
  if (!objTitle.value.trim()) {
    objErr.value = 'Title is required.'
    return
  }
  if (!objCycleRef.value) {
    objErr.value = 'Create a cycle first on the Cycles page.'
    return
  }
  objBusy.value = true
  objErr.value = ''
  try {
    const name = `obj-${slugify(objTitle.value)}-${Date.now().toString(36).slice(-4)}`
    const obj: Objective = {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'Objective',
      metadata: { name },
      spec: {
        title: objTitle.value.trim(),
        description: objDescription.value.trim() || undefined,
        cycleRef: objCycleRef.value,
        parentObjectiveRef: objParentRef.value || undefined,
        owner: objOwner.value.trim() || undefined,
        team: objTeam.value.trim() || undefined,
        level: objLevel.value,
        state: 'on_track',
      },
    }
    await props.api.createObjective(obj)
    objModalOpen.value = false
    toast('ok', 'Objective created.')
    await load(objCycleRef.value)
  } catch (e) {
    objErr.value = errorMessage(e)
  } finally {
    objBusy.value = false
  }
}

function openNewKR(objective?: AlignmentNode): void {
  krTitle.value = ''
  krObjectiveRef.value = objective?.name || (krObjectiveOptions.value[0]?.value ?? '')
  krCycleRef.value = objective?.cycleRef || selectedCycle.value || (cycleOptions.value[0]?.value ?? '')
  krOwner.value = objective?.owner || ''
  krMetricType.value = 'number'
  krStart.value = '0'
  krTarget.value = '100'
  krCurrent.value = '0'
  krWeight.value = '1'
  krConfidence.value = 'medium'
  krNotes.value = ''
  krErr.value = ''
  krModalOpen.value = true
}

async function submitKR(): Promise<void> {
  if (!krTitle.value.trim()) {
    krErr.value = 'Title is required.'
    return
  }
  if (!krObjectiveRef.value) {
    krErr.value = 'Select a parent objective.'
    return
  }
  krBusy.value = true
  krErr.value = ''
  try {
    const parent = flatObjectives.value.find(o => o.name === krObjectiveRef.value)
    const cycleRef = parent?.cycleRef || krCycleRef.value || selectedCycle.value
    const name = `kr-${slugify(krTitle.value)}-${Date.now().toString(36).slice(-4)}`
    const kr: KeyResult = {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'KeyResult',
      metadata: { name },
      spec: {
        title: krTitle.value.trim(),
        objectiveRef: krObjectiveRef.value,
        cycleRef,
        owner: krOwner.value.trim() || undefined,
        metricType: krMetricType.value,
        startValue: Math.trunc(Number(krStart.value) || 0),
        targetValue: Math.trunc(Number(krTarget.value) || 0),
        currentValue: Math.trunc(Number(krCurrent.value) || 0),
        weight: Math.max(1, Math.min(100, Math.trunc(Number(krWeight.value) || 1))),
        confidence: krConfidence.value,
        notes: krNotes.value.trim() || undefined,
      },
    }
    await props.api.createKeyResult(kr)
    krModalOpen.value = false
    toast('ok', 'Key Result created.')
    await load(cycleRef)
  } catch (e) {
    krErr.value = errorMessage(e)
  } finally {
    krBusy.value = false
  }
}

function openCheckin(kr: KeyResultSummary): void {
  checkinTarget.value = {
    name: kr.name,
    title: kr.title,
    metricType: kr.metricType,
    startValue: kr.startValue,
    targetValue: kr.targetValue,
    currentValue: kr.currentValue,
    confidence: kr.confidence,
  }
  checkinOpen.value = true
}

async function onCheckinSaved(): Promise<void> {
  toast('ok', 'Check-in recorded.')
  await load()
}

onMounted(() => {
  publishOkrsViewState(props.ctx, 'alignment')
  void load()
})
</script>

<template>
  <ResourcePage
    title="OKR Alignment"
    subtitle="Align company, department, and team objectives with live Railgrid signals, weighted rollups, and QBR readouts."
    :loaded="loaded"
    :loading="loading"
    :error="err || null"
    :retryable="true"
    @retry="load()"
  >
    <template #actions>
      <div class="ok-header-actions">
        <button class="k-btn k-btn--ghost" type="button" @click="coachOpen = true">
          <Sparkles :size="14" aria-hidden="true" />
          OKR Coach
        </button>
        <button
          v-if="hasData"
          class="k-btn k-btn--ghost"
          type="button"
          :disabled="qbrBusy"
          @click="publishCycleQbr"
        >
          <FileText :size="14" aria-hidden="true" />
          {{ qbrBusy ? 'Generating…' : 'Publish QBR' }}
        </button>
        <a class="k-btn k-btn--ghost" :href="href('cycles')" @click="go('cycles', $event)">
          <CalendarRange :size="14" aria-hidden="true" />
          Cycles
        </a>
        <button class="k-btn k-btn--primary" type="button" :disabled="!cycleOptions.length" @click="openNewObjective">
          <Plus :size="14" aria-hidden="true" />
          New Objective
        </button>
      </div>
    </template>

    <div v-if="overview && alignment && hasData" class="ok-stack">
      <!-- Connected Apps Status Bar -->
      <ConnectedAppsBar :integrations="integrations" :signals="signals" />

      <!-- Cycle Selector + Utility Exports Toolbar -->
      <div class="ok-toolbar">
        <div class="ok-pill-bar">
          <button
            v-for="cycle in alignment.cycles"
            :key="cycle.name"
            type="button"
            :class="['ok-pill', selectedCycle === cycle.name ? 'ok-pill--active' : '']"
            @click="selectCycle(cycle.name)"
          >
            <CalendarRange :size="13" aria-hidden="true" />
            <span>{{ cycle.displayName }}</span>
            <span class="ok-badge ok-badge--compact">{{ cycle.state }}</span>
          </button>
        </div>
        <div class="ok-inline-actions">
          <button class="k-btn k-btn--ghost" type="button" @click="exportCsv">
            <Download :size="13" aria-hidden="true" />
            Export CSV
          </button>
          <button class="k-btn k-btn--ghost" type="button" @click="exportMarkdownQbr">
            <FileText :size="13" aria-hidden="true" />
            Export .md
          </button>
          <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="load()">
            <RefreshCw :size="13" aria-hidden="true" />
            Refresh
          </button>
        </div>
      </div>

      <!-- 4 Executive KPI Cards -->
      <div class="ok-kpi-grid">
        <div class="ok-kpi-card">
          <div class="ok-kpi-top">
            <span class="k-eyebrow">Cycle Progress</span>
            <TrendingUp :size="15" class="ok-kpi-icon" aria-hidden="true" />
          </div>
          <div class="ok-kpi-value ok-kpi-value--success ok-tabular">{{ activeCycleBrief?.avgProgressPct ?? overview.activeCycleProgressPct }}%</div>
          <div class="ok-kpi-sub ok-tabular">
            {{ activeCycleBrief?.displayName || 'No active cycle' }} · {{ alignment.elapsedPct }}% elapsed
          </div>
        </div>

        <div class="ok-kpi-card">
          <div class="ok-kpi-top">
            <span class="k-eyebrow">Active Objectives</span>
            <Target :size="15" class="ok-kpi-icon" aria-hidden="true" />
          </div>
          <div class="ok-kpi-value ok-tabular">{{ alignment.summary.objectiveCount }}</div>
          <div class="ok-kpi-sub ok-tabular">
            {{ alignment.summary.keyResultCount }} {{ pluralize(alignment.summary.keyResultCount, 'key result') }} tracked
          </div>
        </div>

        <div class="ok-kpi-card">
          <div class="ok-kpi-top">
            <span class="k-eyebrow">At Risk / Behind</span>
            <AlertTriangle :size="15" class="ok-kpi-icon" aria-hidden="true" />
          </div>
          <div :class="['ok-kpi-value ok-tabular', overview.atRiskCount > 0 ? 'ok-kpi-value--warning' : '']">
            {{ overview.atRiskCount }}
          </div>
          <div class="ok-kpi-sub">
            {{ overview.atRiskCount === 0 ? 'All objectives on pace' : 'Needs check-in attention' }}
          </div>
        </div>

        <div class="ok-kpi-card">
          <div class="ok-kpi-top">
            <span class="k-eyebrow">Check-ins (7d)</span>
            <ClipboardCheck :size="15" class="ok-kpi-icon" aria-hidden="true" />
          </div>
          <div class="ok-kpi-value ok-tabular">{{ overview.checkinsLast7d }}</div>
          <div class="ok-kpi-sub">Immutable history in Postgres</div>
        </div>
      </div>

      <!-- Live Railgrid Signal Cards -->
      <LiveSignalsStrip :signals="signals" :integrations="integrations" />

      <!-- Pace Trajectory & Confidence Distribution SVG Charts -->
      <OkrChartsPanel
        :trajectory="paceTrajectory"
        :confidence="confidenceDist"
        :status="statusDist"
        :elapsed-pct="alignment.elapsedPct"
        :actual-pct="activeCycleBrief?.avgProgressPct ?? overview.activeCycleProgressPct"
      />

      <!-- Team Breakdown Strip -->
      <div v-if="overview.teamBreakdown.length" class="ok-team-grid">
        <div v-for="t in overview.teamBreakdown" :key="t.team" class="ok-team-card">
          <div class="ok-team-top">
            <span class="ok-team-name">{{ t.team }}</span>
            <span class="ok-badge ok-tabular">{{ t.avgProgressPct }}%</span>
          </div>
          <div class="ok-progress-track">
            <div class="ok-progress-fill" :style="{ width: `${t.avgProgressPct}%` }" />
          </div>
          <div class="ok-kpi-sub ok-tabular">
            {{ t.objectiveCount }} {{ pluralize(t.objectiveCount, 'objective') }} ·
            {{ t.keyResultCount }} {{ pluralize(t.keyResultCount, 'KR') }}
          </div>
        </div>
      </div>

      <!-- Hierarchical Alignment Tree -->
      <div class="ok-card">
        <div class="ok-card-header ok-card-header--wrap">
          <h2 class="ok-card-title">
            <GitFork :size="15" aria-hidden="true" />
            Alignment Tree
            <span class="ok-badge ok-tabular">
              {{ alignment.summary.objectiveCount }} obj · {{ alignment.summary.keyResultCount }} KR
            </span>
          </h2>
          <div class="ok-inline-actions ok-wrap">
            <button
              v-for="opt in [
                { id: 'all', label: 'All' },
                { id: 'on_track', label: 'On Track' },
                { id: 'at_risk', label: 'At Risk' },
                { id: 'behind', label: 'Behind' },
              ]"
              :key="opt.id"
              type="button"
              :class="['ok-pill', statusFilter === opt.id ? 'ok-pill--active' : '']"
              @click="statusFilter = opt.id as typeof statusFilter"
            >
              {{ opt.label }}
            </button>
            <button class="k-btn k-btn--ghost" type="button" title="Expand all" @click="setExpandAll(true)">
              <ChevronsUpDown :size="13" aria-hidden="true" />
            </button>
            <button class="k-btn k-btn--ghost" type="button" title="Collapse all" @click="setExpandAll(false)">
              <ChevronsDownUp :size="13" aria-hidden="true" />
            </button>
            <button class="k-btn k-btn--ghost" type="button" @click="openNewKR()">
              <Plus :size="13" aria-hidden="true" />
              New KR
            </button>
          </div>
        </div>
        <div class="ok-card-body">
          <div v-if="filteredTree.length === 0" class="ok-notice">
            <Target :size="14" aria-hidden="true" />
            <span>No objectives match the current filter in this cycle.</span>
          </div>
          <div v-else class="ok-tree">
            <AlignmentNodeCard
              v-for="root in filteredTree"
              :key="`${root.name}-${expandKey}`"
              :node="root"
              :elapsed-pct="alignment.elapsedPct"
              :signals="signals"
              :force-expanded="forceExpanded"
              :href="href"
              :go="go"
              @checkin="openCheckin"
              @add-kr="openNewKR"
            />
          </div>
        </div>
      </div>
    </div>

    <!-- Empty workspace CTA with 1-click seed -->
    <div v-else-if="loaded && !hasData" class="ok-empty">
      <Target :size="36" class="ok-empty-icon" aria-hidden="true" />
      <h2 class="ok-empty-title">No OKR cycles in this workspace yet</h2>
      <p class="ok-empty-desc">
        Launch Q1 2027 with aligned Company, Engineering, Product, and Sales objectives,
        8 measurable Key Results (including a decreasing latency target), and real check-in history.
      </p>
      <div class="ok-empty-actions">
        <button class="k-btn k-btn--primary" type="button" :disabled="seeding" @click="handleSeed">
          <Database :size="14" aria-hidden="true" />
          {{ seeding ? 'Seeding workspace…' : 'Seed Demo Workspace' }}
        </button>
        <a class="k-btn k-btn--ghost" :href="href('cycles')" @click="go('cycles', $event)">
          <CalendarRange :size="14" aria-hidden="true" />
          Create Cycle Manually
        </a>
      </div>
    </div>

    <!-- New Objective Modal -->
    <ModalDialog :open="objModalOpen" title="New Objective" size="md" :busy="objBusy" @close="objModalOpen = false">
      <form class="ok-modal-scope ok-form" @submit.prevent="submitObjective">
        <div v-if="objErr" class="ok-notice ok-notice--danger" role="alert">
          <AlertCircle :size="14" aria-hidden="true" />
          <span>{{ objErr }}</span>
        </div>

        <div class="ok-field">
          <label for="obj-title">Title</label>
          <input id="obj-title" v-model="objTitle" class="k-input" placeholder="e.g., Achieve sub-100ms API reliability" required />
        </div>

        <div class="ok-form-row">
          <div class="ok-field">
            <label for="obj-cycle">Cycle</label>
            <FormSelect id="obj-cycle" v-model="objCycleRef" :options="cycleOptions" placeholder="Select cycle" />
          </div>
          <div class="ok-field">
            <label for="obj-level">Level</label>
            <FormSelect id="obj-level" v-model="objLevel" :options="levelOptions" />
          </div>
        </div>

        <div class="ok-field">
          <label for="obj-parent">Parent Objective (optional alignment)</label>
          <FormSelect id="obj-parent" v-model="objParentRef" :options="parentObjectiveOptions" />
        </div>

        <div class="ok-form-row">
          <div class="ok-field">
            <label for="obj-team">Team</label>
            <input id="obj-team" v-model="objTeam" class="k-input" placeholder="Engineering" />
          </div>
          <div class="ok-field">
            <label for="obj-owner">Owner</label>
            <input id="obj-owner" v-model="objOwner" class="k-input" placeholder="owner@company.io" />
          </div>
        </div>

        <div class="ok-field">
          <label for="obj-desc">Description</label>
          <textarea id="obj-desc" v-model="objDescription" class="k-input" placeholder="Why does this objective matter this cycle?" />
        </div>

        <div class="ok-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="objBusy" @click="objModalOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="objBusy">
            {{ objBusy ? 'Creating…' : 'Create Objective' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <!-- New Key Result Modal -->
    <ModalDialog :open="krModalOpen" title="New Key Result" size="md" :busy="krBusy" @close="krModalOpen = false">
      <form class="ok-modal-scope ok-form" @submit.prevent="submitKR">
        <div v-if="krErr" class="ok-notice ok-notice--danger" role="alert">
          <AlertCircle :size="14" aria-hidden="true" />
          <span>{{ krErr }}</span>
        </div>

        <div class="ok-field">
          <label for="kr-title">Title</label>
          <input id="kr-title" v-model="krTitle" class="k-input" placeholder="e.g., Reduce p99 latency from 450ms to 95ms" required />
        </div>

        <div class="ok-form-row">
          <div class="ok-field">
            <label for="kr-obj">Parent Objective</label>
            <FormSelect id="kr-obj" v-model="krObjectiveRef" :options="krObjectiveOptions" placeholder="Select objective" />
          </div>
          <div class="ok-field">
            <label for="kr-metric">Metric Type</label>
            <FormSelect id="kr-metric" v-model="krMetricType" :options="metricOptions" />
          </div>
        </div>

        <div class="ok-form-row-3">
          <div class="ok-field">
            <label for="kr-start">Start Value</label>
            <input id="kr-start" v-model="krStart" class="k-input ok-tabular" type="number" step="1" required />
          </div>
          <div class="ok-field">
            <label for="kr-current">Current Value</label>
            <input id="kr-current" v-model="krCurrent" class="k-input ok-tabular" type="number" step="1" required />
          </div>
          <div class="ok-field">
            <label for="kr-target">Target Value</label>
            <input id="kr-target" v-model="krTarget" class="k-input ok-tabular" type="number" step="1" required />
          </div>
        </div>

        <div class="ok-form-row-3">
          <div class="ok-field">
            <label for="kr-weight">Weight (1–100)</label>
            <input id="kr-weight" v-model="krWeight" class="k-input ok-tabular" type="number" min="1" max="100" step="1" />
          </div>
          <div class="ok-field">
            <label for="kr-conf">Confidence</label>
            <FormSelect id="kr-conf" v-model="krConfidence" :options="confidenceOptions" />
          </div>
          <div class="ok-field">
            <label for="kr-owner">Owner</label>
            <input id="kr-owner" v-model="krOwner" class="k-input" placeholder="owner@company.io" />
          </div>
        </div>

        <div class="ok-field">
          <label for="kr-notes">Measurement Notes</label>
          <textarea id="kr-notes" v-model="krNotes" class="k-input" placeholder="Optional data source or calculation note" />
        </div>

        <div class="ok-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="krBusy" @click="krModalOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="krBusy">
            {{ krBusy ? 'Creating…' : 'Create Key Result' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <CheckinModal
      :open="checkinOpen"
      :target="checkinTarget"
      :api="api"
      @close="checkinOpen = false"
      @saved="onCheckinSaved"
    />

    <WorksuiteQbrModal
      :open="qbrOpen"
      :result="qbrResult"
      :ctx="ctx"
      @close="qbrOpen = false"
    />

    <OkrCoachDrawer
      :open="coachOpen"
      :ctx="ctx"
      title="OKR Coach Copilot"
      mode="alignment"
      :prompts="coachPrompts"
      @close="coachOpen = false"
    />
  </ResourcePage>
</template>
