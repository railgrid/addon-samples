<script setup lang="ts">
import AddonLink from '@portal/portalkit/AddonLink.vue'
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { useToast } from '@portal/portalkit/toast'
import {
  AlertTriangle,
  Bot,
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  Database,
  FileText,
  FlaskConical,
  GitBranch,
  Layers,
  Plus,
  RefreshCw,
  Rocket,
  ShieldAlert,
  Sparkles,
  Tag,
  Trash2,
  Workflow,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  GROUP,
  NAME_PATTERN,
  VERSION,
  formatCount,
  formatSignedPct,
  pluralize,
  stateLabel,
  type Experiment,
  type ExperimentSummary,
  type IntegrationsResponse,
  type MetricDefinition,
  type SampleSizeEstimate,
  type VariantSpec,
  type WorkspaceOverview,
} from '../addon'
import { errorMessage, type ExperimentsAPI } from '../api'
import PowerCalculator from '../components/PowerCalculator.vue'
import type { ExperimentsContext } from '../context'
import {
  detectExperimentOverlaps,
  shouldFocusSearchOnSlash,
  type OverlapConflict,
} from '../lib/analysis'
import { PLATFORM_SPECS, probeAllPlatformGroups, type PlatformAddonKey } from '../lib/railgridIntegrations'
import { seedDemoWorkspace } from '../seed'

const props = defineProps<{
  api: ExperimentsAPI
  ctx: ExperimentsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { toast } = useToast({ source: 'experiments' })
const loading = ref(true)
const seeding = ref(false)
const loadError = ref('')
const overview = ref<WorkspaceOverview>({
  runningExperiments: 0,
  concludedWinners: 0,
  totalExperiments: 0,
  totalExposures: 0,
  totalConversions: 0,
  significantResults: 0,
  srmAlerts: 0,
  metricCount: 0,
  experiments: [],
})
const metrics = ref<MetricDefinition[]>([])
const integrations = ref<IntegrationsResponse>({ order: PLATFORM_SPECS.map(s => s.key), integrations: {} })

// Filters & keyboard search shortcut
const search = ref('')
const searchInputRef = ref<HTMLInputElement | null>(null)
const statusChip = ref<'all' | 'running' | 'significant' | 'srm' | 'draft' | 'paused' | 'concluded'>('all')
const tagFilter = ref<string>('all')
const repoFilter = ref<string>('all')

const overlapSummary = computed(() => detectExperimentOverlaps(overview.value.experiments))

function conflictsOf(name: string): OverlapConflict[] {
  return overlapSummary.value.byExperiment[name] ?? []
}

function hasHighOverlap(name: string): boolean {
  return conflictsOf(name).some(c => c.severity === 'high')
}

function overlapTooltip(name: string): string {
  const list = conflictsOf(name)
  if (!list.length) return ''
  return list
    .map(c => {
      const peers = c.experiments
        .filter(e => e.name !== name)
        .map(e => e.displayName || e.name)
        .join(', ')
      const kindLabel = c.kind === 'featureFlagKey' ? 'feature flag' : 'repository'
      return `Shares ${kindLabel} "${c.value}" with running experiment(s): ${peers}`
    })
    .join(' · ')
}

function onGlobalKeydown(event: KeyboardEvent): void {
  if (createOpen.value) return
  const target = event.target as HTMLElement | null
  if (
    shouldFocusSearchOnSlash({
      key: event.key,
      ctrlKey: event.ctrlKey,
      metaKey: event.metaKey,
      altKey: event.altKey,
      targetTagName: target?.tagName,
      targetContentEditable: target?.isContentEditable,
    })
  ) {
    event.preventDefault()
    searchInputRef.value?.focus()
    searchInputRef.value?.select()
  }
}

function onSearchKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') {
    if (search.value) {
      search.value = ''
    } else {
      searchInputRef.value?.blur()
    }
  }
}

const statusChips = computed(() => [
  { key: 'all' as const, label: 'All', count: overview.value.experiments.length },
  { key: 'running' as const, label: 'Running', count: overview.value.runningExperiments },
  { key: 'significant' as const, label: 'Significant', count: overview.value.significantResults },
  { key: 'srm' as const, label: 'SRM Alerts', count: overview.value.srmAlerts },
  {
    key: 'concluded' as const,
    label: 'Concluded',
    count: overview.value.experiments.filter(e => e.state === 'concluded').length,
  },
  {
    key: 'paused' as const,
    label: 'Paused',
    count: overview.value.experiments.filter(e => e.state === 'paused').length,
  },
  {
    key: 'draft' as const,
    label: 'Draft',
    count: overview.value.experiments.filter(e => e.state === 'draft').length,
  },
])

const allTags = computed(() => {
  const s = new Set<string>()
  for (const e of overview.value.experiments) {
    for (const t of e.tags ?? []) s.add(t)
  }
  return [...s].sort()
})

const codeRepos = computed(() => integrations.value.integrations['code']?.items ?? [])

const repoFilterOptions = computed<FormSelectOption[]>(() => {
  const names = new Set<string>()
  for (const e of overview.value.experiments) {
    if (e.repositoryRef) names.add(e.repositoryRef)
  }
  for (const r of codeRepos.value) names.add(r.name)
  return [
    { value: 'all', label: 'All repositories' },
    ...[...names].sort().map(n => ({ value: n, label: n })),
  ]
})

const metricOptions = computed<FormSelectOption[]>(() =>
  metrics.value.map(m => ({
    value: m.metadata.name,
    label: m.spec?.displayName ? `${m.spec.displayName} (${m.metadata.name})` : m.metadata.name,
  })),
)

const repoPickerOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'None (standalone experiment)' },
  ...codeRepos.value.map(r => ({
    value: r.name,
    label: r.displayName && r.displayName !== r.name ? `${r.displayName} (${r.name})` : r.name,
  })),
])

const filtered = computed<ExperimentSummary[]>(() => {
  const q = search.value.trim().toLowerCase()
  return overview.value.experiments.filter(item => {
    if (statusChip.value === 'significant' && !item.significant) return false
    if (statusChip.value === 'srm' && !(item.sampleRatioMismatch || item.srmWarning)) return false
    if (
      (statusChip.value === 'running' ||
        statusChip.value === 'draft' ||
        statusChip.value === 'paused' ||
        statusChip.value === 'concluded') &&
      item.state !== statusChip.value
    ) {
      return false
    }
    if (tagFilter.value !== 'all' && !(item.tags ?? []).includes(tagFilter.value)) return false
    if (repoFilter.value !== 'all' && item.repositoryRef !== repoFilter.value) return false
    if (!q) return true
    return (
      item.name.toLowerCase().includes(q) ||
      item.displayName.toLowerCase().includes(q) ||
      item.primaryMetricRef.toLowerCase().includes(q) ||
      item.owner.toLowerCase().includes(q) ||
      (item.repositoryRef ?? '').toLowerCase().includes(q) ||
      (item.featureFlagKey ?? '').toLowerCase().includes(q)
    )
  })
})

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [ov, mList, integ] = await Promise.all([
      props.api.overview(),
      props.api.listMetrics(),
      props.api.integrations().catch(() => probeAllPlatformGroups(props.ctx)),
    ])
    overview.value = ov
    metrics.value = mList
    integrations.value = integ
  } catch (err) {
    loadError.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

async function handleSeed(): Promise<void> {
  seeding.value = true
  try {
    await seedDemoWorkspace(props.api)
    toast('ok', 'Demo workspace seeded with metrics, guardrails, and segmented experiment events.')
    await load()
  } catch (err) {
    toast('error', `Seeding failed: ${errorMessage(err)}`)
  } finally {
    seeding.value = false
  }
}

function integrationPillMeta(key: PlatformAddonKey): string {
  const st = integrations.value.integrations[key]
  if (!st?.available) return 'Connect'
  if (key === 'code') return `${st.count} ${pluralize(st.count, 'repo')}`
  if (key === 'worksuite') return `${st.count} ${pluralize(st.count, 'doc')}`
  if (key === 'factory') return `${st.count} ${pluralize(st.count, 'pipeline')}`
  if (key === 'agents') return `${st.count} ${pluralize(st.count, 'agent')}`
  if (key === 'semantic-ai') return `${st.count} ${pluralize(st.count, 'model')}`
  if (key === 'data-warehouse') return `${st.count} ${pluralize(st.count, 'table')}`
  return `${st.count}`
}

function platformIcon(key: PlatformAddonKey) {
  switch (key) {
    case 'code':
      return GitBranch
    case 'worksuite':
      return FileText
    case 'factory':
      return Workflow
    case 'agents':
      return Bot
    case 'semantic-ai':
      return Layers
    case 'data-warehouse':
      return Database
  }
}

// Inline mini CI whisker helper for table rows (-50% to +50% clamped scale)
function miniX(pct: number): number {
  const clamped = Math.max(-50, Math.min(50, pct))
  return 6 + ((clamped + 50) / 100) * 68
}

function miniToneColor(item: ExperimentSummary): string {
  if (!item.significant) return 'var(--color-text-muted, #60637b)'
  return (item.bestLiftValue ?? 0) >= 0 ? 'var(--color-success, #067246)' : 'var(--color-danger, #b22a32)'
}

function sampleProgressPct(item: ExperimentSummary): number {
  if (!item.targetSampleSize || item.targetSampleSize <= 0) return 0
  return Math.min(100, Math.round((item.totalExposures / item.targetSampleSize) * 100))
}

// Multi-step Create Experiment modal state
const createOpen = ref(false)
const createStep = ref<1 | 2 | 3>(1)
const creating = ref(false)
const createError = ref('')

const formName = ref('')
const formDisplayName = ref('')
const formHypothesis = ref('')
const formOwner = ref('')
const formRepo = ref('')
const formFlagKey = ref('')
const formTags = ref('')
const formMetric = ref('')
const formGuardrails = ref<string[]>([])
const formAllocation = ref(100)
const formTargetSample = ref(2000)
const formConfidence = ref('0.95')
const formVariants = ref<VariantSpec[]>([
  { key: 'control', name: 'Control', weight: 50, isControl: true },
  { key: 'treatment', name: 'Treatment', weight: 50, isControl: false },
])

const confidenceOptions: FormSelectOption[] = [
  { value: '0.90', label: '90% (α = 0.10)' },
  { value: '0.95', label: '95% (α = 0.05)' },
  { value: '0.99', label: '99% (α = 0.01)' },
]

const totalVariantWeight = computed(() =>
  formVariants.value.reduce((acc, v) => acc + (Number(v.weight) || 0), 0),
)

const availableGuardrailMetrics = computed(() =>
  metrics.value.filter(m => m.metadata.name !== formMetric.value),
)

function openCreate(): void {
  createError.value = ''
  createStep.value = 1
  formName.value = ''
  formDisplayName.value = ''
  formHypothesis.value = ''
  formOwner.value = ''
  formRepo.value = ''
  formFlagKey.value = ''
  formTags.value = ''
  formMetric.value = metrics.value[0]?.metadata.name ?? ''
  formGuardrails.value = []
  formAllocation.value = 100
  formTargetSample.value = 2000
  formConfidence.value = '0.95'
  formVariants.value = [
    { key: 'control', name: 'Control', weight: 50, isControl: true },
    { key: 'treatment', name: 'Treatment', weight: 50, isControl: false },
  ]
  createOpen.value = true
}

function toggleGuardrail(name: string): void {
  const idx = formGuardrails.value.indexOf(name)
  if (idx >= 0) formGuardrails.value.splice(idx, 1)
  else formGuardrails.value.push(name)
}

function rebalanceEqual(): void {
  const n = formVariants.value.length
  if (n === 0) return
  const base = Math.floor(100 / n)
  let rem = 100 - base * n
  formVariants.value.forEach(v => {
    v.weight = base + (rem > 0 ? 1 : 0)
    if (rem > 0) rem--
  })
}

function onSliderWeight(index: number, nextVal: number): void {
  const val = Math.max(1, Math.min(99, Math.round(nextVal)))
  formVariants.value[index].weight = val
  if (formVariants.value.length === 2) {
    const other = index === 0 ? 1 : 0
    formVariants.value[other].weight = Math.max(1, 100 - val)
  }
}

function addVariant(): void {
  const n = formVariants.value.length
  formVariants.value.push({ key: `variant-${n}`, name: `Variant ${n}`, weight: 25, isControl: false })
  rebalanceEqual()
}

function removeVariant(index: number): void {
  if (formVariants.value.length <= 2) return
  const wasControl = formVariants.value[index].isControl
  formVariants.value.splice(index, 1)
  if (wasControl && formVariants.value.length > 0) {
    formVariants.value[0].isControl = true
  }
  rebalanceEqual()
}

function setControl(index: number): void {
  formVariants.value.forEach((v, i) => {
    v.isControl = i === index
  })
}

function applyCalculatorTarget(est: SampleSizeEstimate): void {
  formTargetSample.value = est.totalRequired
  toast('ok', `Target sample size updated to ${formatCount(est.totalRequired)} exposures.`)
}

function validateStep(step: 1 | 2 | 3): boolean {
  createError.value = ''
  if (step === 1) {
    if (!NAME_PATTERN.test(formName.value.trim())) {
      createError.value = 'Object name must be lowercase letters, numbers, or hyphens.'
      return false
    }
    if (!formDisplayName.value.trim()) {
      createError.value = 'Display name is required.'
      return false
    }
  }
  if (step === 2) {
    if (!formMetric.value.trim()) {
      createError.value = 'Select or enter a primary metric.'
      return false
    }
  }
  if (step === 3) {
    if (totalVariantWeight.value !== 100) {
      createError.value = `Variant traffic split must sum to 100% (currently ${totalVariantWeight.value}%).`
      return false
    }
  }
  return true
}

function nextStep(): void {
  if (!validateStep(createStep.value)) return
  if (createStep.value < 3) createStep.value = (createStep.value + 1) as 1 | 2 | 3
}

async function submitCreate(): Promise<void> {
  if (!validateStep(1) || !validateStep(2) || !validateStep(3)) return
  const name = formName.value.trim()
  const tags = formTags.value.split(',').map(t => t.trim()).filter(Boolean)
  const exp: Experiment = {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Experiment',
    metadata: { name },
    spec: {
      displayName: formDisplayName.value.trim(),
      hypothesis: formHypothesis.value.trim() || undefined,
      owner: formOwner.value.trim() || undefined,
      primaryMetricRef: formMetric.value.trim(),
      guardrailMetricRefs: formGuardrails.value.length ? [...formGuardrails.value] : undefined,
      repositoryRef: formRepo.value.trim() || undefined,
      featureFlagKey: formFlagKey.value.trim() || undefined,
      tags: tags.length ? tags : undefined,
      state: 'draft',
      hashSalt: `${name}-salt`,
      trafficAllocationPct: Math.min(100, Math.max(1, Number(formAllocation.value) || 100)),
      targetSampleSize: Math.max(0, Number(formTargetSample.value) || 0),
      confidenceLevel: Number(formConfidence.value) || 0.95,
      variants: formVariants.value.map(v => ({
        key: v.key.trim(),
        name: v.name.trim(),
        weight: Math.max(1, Number(v.weight) || 1),
        isControl: !!v.isControl,
      })),
    },
  }
  creating.value = true
  try {
    await props.api.createExperiment(exp)
    createOpen.value = false
    toast('ok', `Experiment ${name} created in draft state.`)
    props.go(`experiments/${encodeURIComponent(name)}`)
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    creating.value = false
  }
}

function stateBadgeClass(state: string): string {
  if (state === 'running') return 'xp-pill--running'
  if (state === 'concluded') return 'xp-pill--success'
  if (state === 'paused') return 'xp-pill--warning'
  return ''
}

function liftClass(lift: string, significant: boolean): string {
  if (!significant) return ''
  return lift.startsWith('+') ? 'xp-pill--success' : 'xp-pill--danger'
}

onMounted(() => {
  window.addEventListener('keydown', onGlobalKeydown)
  void load()
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeydown)
})
</script>

<template>
  <section class="xp-header">
    <div class="xp-header-title">
      <h1 class="xp-title">Experiments</h1>
      <p class="xp-subtitle">
        Controlled experimentation with SHA-256 bucketing, 95% confidence interval forest plots, SRM diagnostics, and Railgrid platform workflows.
      </p>
    </div>
    <div class="xp-actions">
      <button type="button" class="k-btn k-btn--ghost" :disabled="loading" @click="load">
        <RefreshCw :size="14" />
        Refresh
      </button>
      <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="handleSeed">
        <Sparkles :size="14" />
        {{ seeding ? 'Seeding…' : 'Seed Demo' }}
      </button>
      <button type="button" class="k-btn k-btn--primary" @click="openCreate">
        <Plus :size="14" />
        New Experiment
      </button>
    </div>
  </section>

  <!-- Executive Scoreboard KPI Strip -->
  <section class="xp-kpi-grid" aria-label="Experiment Scoreboard">
    <div class="xp-kpi-card">
      <span class="xp-kpi-label">Running</span>
      <span class="xp-kpi-value xp-tabular">{{ formatCount(overview.runningExperiments) }}</span>
      <span class="xp-kpi-meta xp-tabular">
        {{ formatCount(overview.totalExposures) }} exposures across {{ formatCount(overview.totalExperiments) }} {{ pluralize(overview.totalExperiments, 'test') }}
      </span>
    </div>
    <div class="xp-kpi-card">
      <span class="xp-kpi-label">Significant Wins</span>
      <span class="xp-kpi-value xp-kpi-value--success xp-tabular">{{ formatCount(overview.significantResults) }}</span>
      <span class="xp-kpi-meta xp-tabular">
        {{ formatCount(overview.totalConversions) }} {{ pluralize(overview.totalConversions, 'conversion') }} observed
      </span>
    </div>
    <div class="xp-kpi-card">
      <span class="xp-kpi-label">SRM Alerts</span>
      <span class="xp-kpi-value xp-tabular" :class="{ 'xp-kpi-value--warning': overview.srmAlerts > 0 }">
        {{ formatCount(overview.srmAlerts) }}
      </span>
      <span class="xp-kpi-meta">
        {{ overview.srmAlerts > 0 ? 'Investigate traffic parity (p < 0.01)' : 'All splits passing chi-square check' }}
      </span>
    </div>
    <div class="xp-kpi-card">
      <span class="xp-kpi-label">Shipped</span>
      <span class="xp-kpi-value xp-kpi-value--accent xp-tabular">{{ formatCount(overview.concludedWinners) }}</span>
      <span class="xp-kpi-meta xp-tabular">
        {{ formatCount(overview.metricCount) }} {{ pluralize(overview.metricCount, 'metric') }} in catalog
      </span>
    </div>
  </section>

  <!-- Railgrid Integrations Status Bar -->
  <section class="xp-integrations-bar" aria-label="Railgrid platform integrations">
    <span class="xp-integrations-label">Railgrid Platform</span>
    <div class="xp-integrations-pills">
      <AddonLink
        v-for="spec in PLATFORM_SPECS"
        :key="spec.key"
        :ctx="ctx"
        :addon="spec.key"
        :path="spec.defaultPath"
        class="xp-integ-pill"
        :class="integrations.integrations[spec.key]?.available ? 'is-connected' : 'is-absent'"
        :title="integrations.integrations[spec.key]?.available ? `${spec.label} connected: ${spec.description}` : `${spec.label} not bound — ${spec.description}`"
      >
        <span class="xp-integ-dot" />
        <component :is="platformIcon(spec.key)" :size="13" />
        <span class="xp-integ-name">{{ spec.label }}</span>
        <span class="xp-integ-meta xp-tabular">{{ integrationPillMeta(spec.key) }}</span>
      </AddonLink>
    </div>
  </section>

  <div v-if="loadError" class="xp-notice xp-notice--danger" role="alert">
    <AlertTriangle :size="15" />
    <span>Failed to load experiments: {{ loadError }}</span>
  </div>

  <!-- Mutual-Exclusion / Overlap Conflict Callout -->
  <section
    v-if="overlapSummary.conflicts.length"
    class="xp-overlap-callout"
    role="alert"
    aria-label="Running experiment overlap conflicts"
  >
    <div class="xp-overlap-head">
      <div class="xp-drawer-title-group">
        <AlertTriangle :size="16" />
        <strong>
          Mutual-Exclusion Warning: {{ overlapSummary.conflicts.length }}
          {{ pluralize(overlapSummary.conflicts.length, 'overlap') }} detected across
          {{ overlapSummary.affectedExperimentCount }} running
          {{ pluralize(overlapSummary.affectedExperimentCount, 'experiment') }}
        </strong>
      </div>
      <span class="xp-pill xp-pill--warning">
        {{ overlapSummary.conflicts.some(c => c.severity === 'high') ? 'Flag collision' : 'Shared repo traffic' }}
      </span>
    </div>
    <ul class="xp-overlap-list">
      <li v-for="conflict in overlapSummary.conflicts" :key="conflict.id" class="xp-overlap-item">
        <span class="xp-overlap-label">
          <strong>{{ conflict.kind === 'featureFlagKey' ? 'Feature flag' : 'Repository' }}</strong>
          <code class="xp-meta-code">{{ conflict.value }}</code>:
        </span>
        <span class="xp-overlap-peers">
          <a
            v-for="peer in conflict.experiments"
            :key="peer.name"
            :href="href(`experiments/${encodeURIComponent(peer.name)}`)"
            class="xp-overlap-peer"
            @click="go(`experiments/${encodeURIComponent(peer.name)}`, $event)"
          >
            {{ peer.displayName }}
            <span class="xp-tabular">({{ peer.trafficAllocationPct }}%)</span>
          </a>
        </span>
      </li>
    </ul>
  </section>

  <section class="xp-card">
    <div class="xp-toolbar">
      <div class="xp-search-wrap">
        <input
          ref="searchInputRef"
          v-model="search"
          type="search"
          class="k-input xp-search"
          placeholder="Search experiments, metrics, owners, repos, flags…"
          aria-label="Search experiments (press / to focus)"
          @keydown="onSearchKeydown"
        />
        <kbd v-if="!search" class="xp-kbd" aria-hidden="true">/</kbd>
      </div>
      <div class="xp-filter">
        <FormSelect v-model="repoFilter" :options="repoFilterOptions" aria-label="Filter by repository" />
      </div>
    </div>

    <!-- Filter Chips: Status + Tags -->
    <div class="xp-chip-bar" role="group" aria-label="Filter experiments">
      <button
        v-for="chip in statusChips"
        :key="chip.key"
        type="button"
        class="xp-filter-chip"
        :class="{ 'is-active': statusChip === chip.key, 'is-warning': chip.key === 'srm' && chip.count > 0 }"
        :aria-pressed="statusChip === chip.key"
        @click="statusChip = chip.key"
      >
        <span>{{ chip.label }}</span>
        <span class="xp-chip-count xp-tabular">{{ chip.count }}</span>
      </button>

      <template v-if="allTags.length">
        <span class="xp-chip-sep" aria-hidden="true" />
        <button
          type="button"
          class="xp-filter-chip"
          :class="{ 'is-active': tagFilter === 'all' }"
          :aria-pressed="tagFilter === 'all'"
          @click="tagFilter = 'all'"
        >
          <Tag :size="11" />
          All tags
        </button>
        <button
          v-for="tag in allTags"
          :key="tag"
          type="button"
          class="xp-filter-chip"
          :class="{ 'is-active': tagFilter === tag }"
          :aria-pressed="tagFilter === tag"
          @click="tagFilter = tagFilter === tag ? 'all' : tag"
        >
          #{{ tag }}
        </button>
      </template>
    </div>

    <div v-if="loading && !overview.experiments.length" class="xp-empty">
      <p class="xp-subtitle">Loading workspace experiments…</p>
    </div>

    <div v-else-if="!filtered.length" class="xp-empty">
      <FlaskConical :size="26" />
      <h2 class="xp-empty-title">
        {{ overview.experiments.length ? 'No matching experiments' : 'No experiments yet' }}
      </h2>
      <p class="xp-subtitle">
        {{
          overview.experiments.length
            ? 'Clear or adjust your status, tag, or repository filters.'
            : 'Create an experiment or seed a realistic demo workspace in one click.'
        }}
      </p>
      <button
        v-if="!overview.experiments.length"
        type="button"
        class="k-btn k-btn--primary"
        :disabled="seeding"
        @click="handleSeed"
      >
        <Sparkles :size="14" />
        {{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}
      </button>
    </div>

    <div v-else class="xp-table-wrap">
      <table class="k-table">
        <thead>
          <tr>
            <th>Experiment</th>
            <th>Metric</th>
            <th>State</th>
            <th class="xp-num">Sample</th>
            <th>Lift &amp; 95% CI</th>
            <th class="xp-num">p-value</th>
            <th>Status</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="item in filtered" :key="item.name">
            <td>
              <div class="xp-name-cell">
                <div class="xp-name-top">
                  <a
                    :href="href(`experiments/${encodeURIComponent(item.name)}`)"
                    class="xp-link"
                    @click="go(`experiments/${encodeURIComponent(item.name)}`, $event)"
                  >
                    {{ item.displayName || item.name }}
                  </a>
                  <span v-if="item.repositoryRef" class="xp-inline-tag">
                    <GitBranch :size="10" />
                    {{ item.repositoryRef }}
                  </span>
                  <span
                    v-if="conflictsOf(item.name).length"
                    class="xp-pill xp-pill--warning"
                    :title="overlapTooltip(item.name)"
                  >
                    <AlertTriangle :size="10" />
                    {{ hasHighOverlap(item.name) ? 'Flag conflict' : 'Repo overlap' }}
                  </span>
                </div>
                <div class="xp-name-sub">
                  <span class="xp-meta-code">{{ item.name }}{{ item.owner ? ` · ${item.owner}` : '' }}</span>
                  <span v-for="t in (item.tags ?? []).slice(0, 3)" :key="t" class="xp-mini-tag">#{{ t }}</span>
                </div>
              </div>
            </td>
            <td>
              <div class="xp-name-cell">
                <span class="xp-meta-code">{{ item.primaryMetricRef }}</span>
                <span v-if="(item.guardrailCount ?? 0) > 0" class="xp-help">
                  +{{ item.guardrailCount }} {{ pluralize(item.guardrailCount ?? 0, 'guardrail') }}
                </span>
              </div>
            </td>
            <td>
              <span class="xp-pill" :class="stateBadgeClass(item.state)">{{ stateLabel(item.state) }}</span>
            </td>
            <td class="xp-num">
              <div class="xp-sample-cell">
                <span class="xp-tabular">{{ formatCount(item.totalExposures) }}</span>
                <div v-if="item.targetSampleSize" class="xp-mini-progress" :title="`${sampleProgressPct(item)}% of ${formatCount(item.targetSampleSize)} target`">
                  <div class="xp-mini-progress-fill" :style="{ width: `${sampleProgressPct(item)}%` }" />
                </div>
              </div>
            </td>
            <td>
              <div class="xp-lift-cell">
                <span class="xp-pill xp-tabular" :class="liftClass(item.bestLiftPct, item.significant)">
                  {{ item.bestLiftPct }}
                </span>
                <svg
                  v-if="item.totalExposures > 0"
                  viewBox="0 0 80 18"
                  class="xp-mini-whisker"
                  role="img"
                  :aria-label="`Relative lift ${item.bestLiftPct}, 95% CI ${formatSignedPct(item.bestCiLower ?? 0, 1)} to ${formatSignedPct(item.bestCiUpper ?? 0, 1)}`"
                >
                  <line x1="40" y1="2" x2="40" y2="16" stroke="var(--color-border-default, #dfdeeb)" stroke-width="1" stroke-dasharray="2 2" />
                  <line
                    :x1="miniX(item.bestCiLower ?? 0)"
                    y1="9"
                    :x2="miniX(item.bestCiUpper ?? 0)"
                    y2="9"
                    :stroke="miniToneColor(item)"
                    stroke-width="1.8"
                    stroke-linecap="round"
                  />
                  <circle
                    :cx="miniX(item.bestLiftValue ?? 0)"
                    cy="9"
                    r="2.8"
                    :fill="miniToneColor(item)"
                  >
                    <title>95% CI: [{{ formatSignedPct(item.bestCiLower ?? 0, 1) }}, {{ formatSignedPct(item.bestCiUpper ?? 0, 1) }}]</title>
                  </circle>
                </svg>
              </div>
            </td>
            <td class="xp-num xp-tabular">{{ item.pValue }}</td>
            <td>
              <span v-if="item.sampleRatioMismatch || item.srmWarning" class="xp-pill xp-pill--warning">
                <ShieldAlert :size="12" />
                SRM Alert
              </span>
              <span v-else-if="item.state === 'concluded' && item.winningVariant" class="xp-pill xp-pill--success">
                <Rocket :size="12" />
                Shipped
              </span>
              <span v-else-if="item.significant && (item.bestLiftValue ?? 0) >= 0" class="xp-pill xp-pill--success">
                <CheckCircle2 :size="12" />
                Win
              </span>
              <span v-else-if="item.significant && (item.bestLiftValue ?? 0) < 0" class="xp-pill xp-pill--danger">
                Regression
              </span>
              <span v-else class="xp-pill">Collecting</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <!-- Multi-Step Create Experiment Modal -->
  <ModalDialog
    v-model:open="createOpen"
    title="New Experiment"
    description="Design hypothesis, guardrails, traffic split, and target sample size."
    size="lg"
  >
    <div class="xp-app xp-modal-body">
    <div class="xp-stepper" role="tablist" aria-label="Creation steps">
      <button type="button" class="xp-step-btn" :class="{ 'is-active': createStep === 1, 'is-done': createStep > 1 }" @click="createStep = 1">
        <span class="xp-step-num">1</span>
        Hypothesis &amp; Code
      </button>
      <button type="button" class="xp-step-btn" :class="{ 'is-active': createStep === 2, 'is-done': createStep > 2 }" @click="validateStep(1) && (createStep = 2)">
        <span class="xp-step-num">2</span>
        Metrics &amp; Guardrails
      </button>
      <button type="button" class="xp-step-btn" :class="{ 'is-active': createStep === 3 }" @click="validateStep(1) && validateStep(2) && (createStep = 3)">
        <span class="xp-step-num">3</span>
        Traffic Split &amp; Power
      </button>
    </div>

    <form class="xp-form-stack" @submit.prevent="submitCreate">
      <!-- Step 1: Hypothesis & Code Link -->
      <template v-if="createStep === 1">
        <div class="xp-field-row">
          <div class="xp-field">
            <label class="xp-label" for="exp-name">Experiment ID (DNS slug)</label>
            <input id="exp-name" v-model="formName" class="k-input" placeholder="checkout-cta-copy" required />
          </div>
          <div class="xp-field">
            <label class="xp-label" for="exp-display">Display name</label>
            <input id="exp-display" v-model="formDisplayName" class="k-input" placeholder="Checkout CTA Copy" required />
          </div>
        </div>

        <div class="xp-field">
          <label class="xp-label" for="exp-hyp">Hypothesis</label>
          <textarea
            id="exp-hyp"
            v-model="formHypothesis"
            class="k-input"
            rows="2"
            placeholder="Replacing the multi-step checkout modal with an inline drawer lifts completion rate by ≥10%."
          />
        </div>

        <div class="xp-field-row">
          <div class="xp-field">
            <label class="xp-label">Linked Code Repository</label>
            <FormSelect v-if="codeRepos.length" v-model="formRepo" :options="repoPickerOptions" />
            <input v-else v-model="formRepo" class="k-input" placeholder="e.g. storefront-web (optional)" />
          </div>
          <div class="xp-field">
            <label class="xp-label" for="exp-flag">Feature flag key</label>
            <input id="exp-flag" v-model="formFlagKey" class="k-input xp-meta-code" placeholder="ff_checkout_inline_drawer" />
          </div>
        </div>

        <div class="xp-field-row">
          <div class="xp-field">
            <label class="xp-label" for="exp-owner">Owner / Team</label>
            <input id="exp-owner" v-model="formOwner" class="k-input" placeholder="growth-payments" />
          </div>
          <div class="xp-field">
            <label class="xp-label" for="exp-tags">Tags (comma-separated)</label>
            <input id="exp-tags" v-model="formTags" class="k-input" placeholder="checkout, revenue, q4" />
          </div>
        </div>
      </template>

      <!-- Step 2: Metrics & Guardrails -->
      <template v-else-if="createStep === 2">
        <div class="xp-field">
          <label class="xp-label">Primary decision metric</label>
          <FormSelect v-if="metricOptions.length" v-model="formMetric" :options="metricOptions" placeholder="Select primary metric" />
          <input v-else v-model="formMetric" class="k-input" placeholder="checkout-conversion" required />
          <span class="xp-help">Determines primary lift, forest plot headline, and ship/rollback recommendation.</span>
        </div>

        <div class="xp-well">
          <div class="xp-card-header">
            <div>
              <h3 class="xp-card-title">Guardrail metrics ({{ formGuardrails.length }} selected)</h3>
              <p class="xp-card-desc">Monitored automatically for regressions (latency, errors, churn) in the Pulse Scoreboard.</p>
            </div>
          </div>
          <div v-if="!availableGuardrailMetrics.length" class="xp-help">
            Define additional metrics on the Metrics tab to select guardrails.
          </div>
          <div v-else class="xp-chip-bar">
            <button
              v-for="m in availableGuardrailMetrics"
              :key="m.metadata.name"
              type="button"
              class="xp-filter-chip"
              :class="{ 'is-active': formGuardrails.includes(m.metadata.name) }"
              @click="toggleGuardrail(m.metadata.name)"
            >
              <span>{{ m.spec?.displayName || m.metadata.name }}</span>
              <span class="xp-meta-code">{{ m.spec?.direction === 'lower_is_better' ? '↓' : '↑' }}</span>
            </button>
          </div>
        </div>
      </template>

      <!-- Step 3: Traffic Split Sliders + Power Estimator -->
      <template v-else>
        <div class="xp-well">
          <div class="xp-card-header">
            <div>
              <h3 class="xp-card-title">Traffic Split Sliders</h3>
              <p class="xp-card-desc">
                Weights must total 100% — current total:
                <strong class="xp-tabular" :class="totalVariantWeight === 100 ? 'xp-tone--win' : 'xp-tone--regression'">
                  {{ totalVariantWeight }}%
                </strong>
              </p>
            </div>
            <div class="xp-actions">
              <button type="button" class="k-btn k-btn--ghost" @click="rebalanceEqual">Split evenly</button>
              <button type="button" class="k-btn k-btn--ghost" @click="addVariant">
                <Plus :size="13" />
                Add arm
              </button>
            </div>
          </div>

          <div class="xp-split-bar" aria-hidden="true">
            <div
              v-for="(v, idx) in formVariants"
              :key="`bar-${idx}`"
              class="xp-split-seg"
              :class="v.isControl ? 'is-control' : `is-arm-${idx % 3}`"
              :style="{ width: `${totalVariantWeight > 0 ? (v.weight / totalVariantWeight) * 100 : 0}%` }"
            />
          </div>

          <div v-for="(v, idx) in formVariants" :key="idx" class="xp-variant-slider-row">
            <input v-model="v.key" class="k-input xp-raised-input" placeholder="key" aria-label="Variant key" required />
            <input v-model="v.name" class="k-input xp-raised-input" placeholder="Display name" aria-label="Variant name" required />
            <div class="xp-slider-wrap">
              <input
                type="range"
                min="1"
                max="99"
                :value="v.weight"
                class="xp-range"
                :aria-label="`${v.name} traffic percentage`"
                @input="onSliderWeight(idx, Number(($event.target as HTMLInputElement).value))"
              />
              <span class="xp-tabular xp-slider-val">{{ v.weight }}%</span>
            </div>
            <button
              type="button"
              class="k-btn"
              :class="v.isControl ? 'k-btn--primary' : 'k-btn--ghost'"
              @click="setControl(idx)"
            >
              {{ v.isControl ? 'Control' : 'Control?' }}
            </button>
            <button
              type="button"
              class="k-btn k-btn--danger"
              :disabled="formVariants.length <= 2"
              aria-label="Remove variant"
              @click="removeVariant(idx)"
            >
              <Trash2 :size="13" />
            </button>
          </div>
        </div>

        <div class="xp-field-row">
          <div class="xp-field">
            <label class="xp-label" for="exp-alloc">Traffic allocation: <strong class="xp-tabular">{{ formAllocation }}%</strong></label>
            <input id="exp-alloc" v-model.number="formAllocation" type="range" min="5" max="100" step="5" class="xp-range" />
          </div>
          <div class="xp-field">
            <label class="xp-label" for="exp-target">Target sample size (exposures)</label>
            <input id="exp-target" v-model.number="formTargetSample" type="number" min="0" step="100" class="k-input xp-tabular" />
          </div>
        </div>

        <div class="xp-field">
          <label class="xp-label">Confidence level</label>
          <FormSelect v-model="formConfidence" :options="confidenceOptions" />
        </div>

        <div class="xp-well">
          <PowerCalculator
            compact
            :initial-variants="formVariants.length"
            :initial-allocation-pct="formAllocation"
            :initial-confidence="Number(formConfidence) || 0.95"
            @apply="applyCalculatorTarget"
          />
        </div>
      </template>

      <p v-if="createError" class="xp-error">{{ createError }}</p>

      <div class="xp-modal-footer">
        <button
          v-if="createStep > 1"
          type="button"
          class="k-btn k-btn--ghost"
          @click="createStep = (createStep - 1) as 1 | 2 | 3"
        >
          <ChevronLeft :size="14" />
          Back
        </button>
        <div v-else />
        <div class="xp-actions">
          <button type="button" class="k-btn k-btn--ghost" @click="createOpen = false">Cancel</button>
          <button v-if="createStep < 3" type="button" class="k-btn k-btn--primary" @click="nextStep">
            Next
            <ChevronRight :size="14" />
          </button>
          <button v-else type="submit" class="k-btn k-btn--primary" :disabled="creating">
            {{ creating ? 'Creating…' : 'Create Experiment' }}
          </button>
        </div>
      </div>
    </form>
    </div>
  </ModalDialog>
</template>
