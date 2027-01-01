<script setup lang="ts">
import AddonLink from '@portal/portalkit/AddonLink.vue'
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { useToast } from '@portal/portalkit/toast'
import {
  AlertTriangle,
  ArrowLeft,
  ArrowRight,
  CheckCircle2,
  Clock,
  Code2,
  Copy,
  Database,
  Download,
  ExternalLink,
  FileText,
  GitBranch,
  GitPullRequest,
  Hash,
  Layers,
  Pause,
  Play,
  RefreshCw,
  Rocket,
  Send,
  ShieldAlert,
  SlidersHorizontal,
  Sparkles,
  Trash2,
  Trophy,
  Workflow,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  formatCount,
  formatPValue,
  formatPct,
  formatSignedPct,
  pluralize,
  stateLabel,
  type AssignmentResult,
  type CreateRolloutWorkItemResult,
  type Experiment,
  type ExperimentResults,
  type ExperimentSummary,
  type IntegrationsResponse,
  type MetricDefinition,
  type PublishReadoutResult,
  type SyncWarehouseResult,
  type VariantSpec,
} from '../addon'
import { errorMessage, type ExperimentsAPI } from '../api'
import AnalystDrawer from '../components/AnalystDrawer.vue'
import CumulativeTrendChart from '../components/CumulativeTrendChart.vue'
import ForestPlotChart from '../components/ForestPlotChart.vue'
import type { AssistantEvent, ExperimentsContext } from '../context'
import {
  conflictPeers,
  conflictsForExperiment,
  rebalanceWeightsEvenly,
  synthesizeShipDecision,
  validateRebalanceWeights,
  weightsChanged,
} from '../lib/analysis'
import { buildSDKSnippets, type SDKLanguage } from '../lib/sdkSnippets'
import {
  buildExperimentReadoutMarkdown,
  buildExperimentResultsCSV,
  downloadTextFile,
} from '../lib/export'
import { probeAllPlatformGroups, publishWorksuiteDocumentDirect } from '../lib/railgridIntegrations'

const props = defineProps<{
  api: ExperimentsAPI
  ctx: ExperimentsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const emit = defineEmits<{
  'dismiss-cited': []
}>()

const { toast } = useToast({ source: 'experiments' })
const loading = ref(true)
const error = ref('')
const exp = ref<Experiment | null>(null)
const results = ref<ExperimentResults | null>(null)
const metrics = ref<MetricDefinition[]>([])
const allExperiments = ref<ExperimentSummary[]>([])
const integrations = ref<IntegrationsResponse>({ order: [], integrations: {} })
const busyAction = ref(false)

type DetailTab = 'pulse' | 'sql' | 'debugger' | 'rollout'
const activeTab = ref<DetailTab>('pulse')
const drawerOpen = ref(false)

function publishCurrentViewState(): void {
  const payload = {
    mode: activeTab.value,
    location: {
      experiment: props.name,
      state: exp.value?.spec?.state ?? 'draft',
    },
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['experiments', 'analytics'] } : {}),
  }
  props.ctx.publishViewState?.(payload)
  const compat = props.ctx as unknown as { setViewState?: (v: unknown) => void }
  compat.setViewState?.({ mode: activeTab.value, skillTags: ['experiments', 'analytics'] })
}

watch([activeTab, () => exp.value?.spec?.state, () => props.name], () => {
  publishCurrentViewState()
})

onBeforeUnmount(() => {
  props.ctx.publishViewState?.(null)
})

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const [e, r, mList, integ, ov] = await Promise.all([
      props.api.getExperiment(props.name),
      props.api.results(props.name),
      props.api.listMetrics().catch(() => [] as MetricDefinition[]),
      props.api.integrations().catch(() => probeAllPlatformGroups(props.ctx)),
      props.api.overview().catch(() => null),
    ])
    exp.value = e
    results.value = r
    metrics.value = mList
    integrations.value = integ
    if (ov?.experiments) allExperiments.value = ov.experiments

    // Initialize Warehouse / Rollout pickers from live spec & platform resources.
    const primaryMD = mList.find(m => m.metadata.name === e.spec?.primaryMetricRef)
    if (!sqlModelRef.value) {
      sqlModelRef.value =
        primaryMD?.spec?.semanticModelRef ||
        integ.integrations['semantic-ai']?.items?.[0]?.name ||
        ''
    }
    if (!sqlDataset.value && primaryMD?.spec?.semanticDataset) sqlDataset.value = primaryMD.spec.semanticDataset
    if (!sqlMetric.value && primaryMD?.spec?.semanticMetric) sqlMetric.value = primaryMD.spec.semanticMetric
    if (!sqlTableRef.value) {
      sqlTableRef.value =
        primaryMD?.spec?.warehouseTableRef ||
        integ.integrations['data-warehouse']?.items?.[0]?.name ||
        ''
    }
    if (!sqlTemplate.value && primaryMD?.spec?.sqlTemplate) sqlTemplate.value = primaryMD.spec.sqlTemplate
    if (!selectedRepo.value) selectedRepo.value = e.spec?.repositoryRef || ''
    if (!selectedPipeline.value) {
      const pipes = integ.integrations['factory']?.items ?? []
      const matched = pipes.find(p => p.meta?.repositoryRef && p.meta.repositoryRef === e.spec?.repositoryRef)
      selectedPipeline.value = matched?.name || pipes[0]?.name || ''
    }
    if (!rolloutFlagKey.value) {
      rolloutFlagKey.value = e.spec?.featureFlagKey || `ff_${props.name.replace(/-/g, '_')}`
    }
    if (!eventMetricName.value) {
      eventMetricName.value = e.spec?.primaryMetricRef || ''
    }
    publishCurrentViewState()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

watch(
  () => props.cited,
  val => {
    if (val && val.name === props.name) void load()
  },
)

const state = computed(() => exp.value?.spec?.state ?? 'draft')
const variants = computed(() => results.value?.variants ?? [])
const controlVariant = computed(() => variants.value.find(v => v.isControl) ?? variants.value[0])
const srmAlertActive = computed(() => {
  const r = results.value
  if (!r) return false
  return r.sampleRatioMismatch || r.srmWarning || (r.totalExposures >= 100 && r.srmPValue < 0.01)
})

const sampleProgressPct = computed(() => {
  const r = results.value
  if (!r || !r.targetSampleSize || r.targetSampleSize <= 0) return 0
  return Math.min(100, Math.round((r.totalExposures / r.targetSampleSize) * 100))
})

const primaryMetricDirection = computed(
  () => metrics.value.find(m => m.metadata.name === exp.value?.spec?.primaryMetricRef)?.spec?.direction,
)

const shipDecision = computed(() =>
  synthesizeShipDecision(exp.value, results.value, primaryMetricDirection.value),
)

const experimentOverlaps = computed(() =>
  conflictsForExperiment(allExperiments.value, props.name),
)

// Platform integration accessors
const semanticInteg = computed(() => integrations.value.integrations['semantic-ai'])
const warehouseInteg = computed(() => integrations.value.integrations['data-warehouse'])
const worksuiteInteg = computed(() => integrations.value.integrations['worksuite'])
const codeInteg = computed(() => integrations.value.integrations['code'])
const factoryInteg = computed(() => integrations.value.integrations['factory'])
const agentsInteg = computed(() => integrations.value.integrations['agents'])

// Fallback MetricPulseResult when backend returns empty metricResults on legacy payloads
const pulseMetrics = computed(() => {
  if (results.value?.metricResults?.length) return results.value.metricResults
  if (!results.value) return []
  const primaryVariants = variants.value
    .filter(v => !v.isControl && v.comparison)
    .map(v => {
      const c = v.comparison!
      const outcome: 'win' | 'regression' | 'neutral' = c.significant
        ? c.relativeLiftPct >= 0
          ? 'win'
          : 'regression'
        : 'neutral'
      return {
        variantKey: v.key,
        variantName: v.name,
        exposures: v.exposures,
        conversions: v.conversions,
        controlRatePct: c.controlRatePct,
        treatRatePct: c.treatRatePct,
        relativeLiftPct: c.relativeLiftPct,
        absoluteLiftPct: c.absoluteLiftPct,
        ciLower: c.ciLower ?? c.relativeCiLowPct,
        ciUpper: c.ciUpper ?? c.relativeCiHighPct,
        zScore: c.zScore,
        pValue: c.pValue,
        observedPower: c.observedPower ?? 0,
        significant: c.significant,
        outcome,
      }
    })
  return [
    {
      metricRef: results.value.primaryMetricRef,
      displayName: results.value.primaryMetricRef,
      role: 'primary' as const,
      direction: 'higher_is_better' as const,
      unit: 'percent' as const,
      sourceType: 'native' as const,
      variants: primaryVariants,
    },
  ]
})

// Lifecycle actions
async function handleStart(): Promise<void> {
  busyAction.value = true
  try {
    await props.api.start(props.name)
    toast('ok', `Experiment ${props.name} is now running.`)
    await load()
  } catch (err) {
    toast('error', `Could not start: ${errorMessage(err)}`)
  } finally {
    busyAction.value = false
  }
}

async function handlePause(): Promise<void> {
  busyAction.value = true
  try {
    await props.api.pause(props.name)
    toast('ok', `Experiment ${props.name} is now paused.`)
    await load()
  } catch (err) {
    toast('error', `Could not pause: ${errorMessage(err)}`)
  } finally {
    busyAction.value = false
  }
}

const concludeOpen = ref(false)
const winningVariant = ref('')
const conclusionNotes = ref('')

const winnerOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'No winner (keep control)' },
  ...variants.value.map(v => ({ value: v.key, label: `${v.name} (${v.key})` })),
])

function openConclude(): void {
  winningVariant.value = results.value?.bestVariantKey ?? ''
  conclusionNotes.value = ''
  concludeOpen.value = true
}

async function submitConclude(): Promise<void> {
  busyAction.value = true
  try {
    await props.api.conclude(props.name, {
      winningVariant: winningVariant.value || undefined,
      conclusionNotes: conclusionNotes.value.trim() || undefined,
    })
    concludeOpen.value = false
    toast('ok', `Saved conclusion for ${props.name}.`)
    await load()
  } catch (err) {
    toast('error', `Could not conclude: ${errorMessage(err)}`)
  } finally {
    busyAction.value = false
  }
}

async function handleDelete(): Promise<void> {
  const ok = await confirmDialog({
    title: `Delete ${props.name}?`,
    message: 'This removes the experiment and its raw events and daily rollups via finalizer cleanup.',
    confirmLabel: 'Delete experiment',
    danger: true,
  })
  if (!ok) return
  busyAction.value = true
  try {
    await props.api.deleteExperiment(props.name, exp.value?.metadata.uid)
    toast('ok', `Experiment ${props.name} was deleted.`)
    props.go('experiments')
  } catch (err) {
    toast('error', `Delete failed: ${errorMessage(err)}`)
  } finally {
    busyAction.value = false
  }
}

// --- Tab 2: Warehouse & Semantic SQL ---
const sqlModelRef = ref('')
const sqlDataset = ref('')
const sqlMetric = ref('')
const sqlTableRef = ref('')
const sqlTemplate = ref('')
const syncingSQL = ref(false)
const syncResult = ref<SyncWarehouseResult | null>(null)

const semanticModelOptions = computed<FormSelectOption[]>(() =>
  (semanticInteg.value?.items ?? []).map(m => ({
    value: m.name,
    label: m.displayName ? `${m.displayName} (${m.name})` : m.name,
  })),
)

const warehouseTableOptions = computed<FormSelectOption[]>(() =>
  (warehouseInteg.value?.items ?? []).map(t => ({
    value: t.name,
    label: t.subtitle ? `${t.displayName || t.name} · ${t.subtitle}` : t.displayName || t.name,
  })),
)

const livePreviewSQL = computed(() => {
  if (syncResult.value?.compiledSQL) return syncResult.value.compiledSQL
  if (syncResult.value?.previewSQL) return syncResult.value.previewSQL
  if (sqlTemplate.value.trim()) return sqlTemplate.value
  const tbl = sqlTableRef.value || 'analytics.experiment_events'
  const metric = exp.value?.spec?.primaryMetricRef || 'checkout-conversion'
  return `-- Experiment: ${props.name} | Metric: ${metric}
SELECT
  CAST(event_timestamp AS DATE) AS day,
  variant_key,
  COALESCE(segment, 'all') AS segment,
  COUNT(DISTINCT CASE WHEN event_type = 'exposure' THEN subject_id END) AS exposures,
  COUNT(DISTINCT CASE WHEN event_type = 'conversion' THEN subject_id END) AS conversions
FROM ${tbl}
WHERE experiment_name = '${props.name}'
GROUP BY 1, 2, 3
ORDER BY 1 ASC, 2 ASC
LIMIT 1000`
})

async function runWarehouseSync(dryRun = false): Promise<void> {
  syncingSQL.value = true
  try {
    const res = await props.api.syncWarehouseMetrics(props.name, {
      metricRef: exp.value?.spec?.primaryMetricRef,
      semanticModelRef: sqlModelRef.value || undefined,
      semanticDataset: sqlDataset.value || undefined,
      semanticMetric: sqlMetric.value || undefined,
      tableRef: sqlTableRef.value || undefined,
      sqlTemplate: sqlTemplate.value || undefined,
      dryRun,
    })
    syncResult.value = res
    if (res.results) results.value = res.results
    toast(res.available ? 'ok' : 'info', res.message)
  } catch (err) {
    toast('error', `Warehouse sync failed: ${errorMessage(err)}`)
  } finally {
    syncingSQL.value = false
  }
}

async function copySQL(): Promise<void> {
  try {
    await navigator.clipboard.writeText(livePreviewSQL.value)
    toast('ok', 'SQL copied to clipboard.')
  } catch {
    toast('error', 'Could not copy to clipboard.')
  }
}

// --- Tab 3: Assignment & Exposure Debugger ---
const testSubjectId = ref('user-42')
const assignResult = ref<AssignmentResult | null>(null)
const assignError = ref('')
const assigning = ref(false)

async function runAssign(): Promise<void> {
  const id = testSubjectId.value.trim()
  if (!id) return
  assigning.value = true
  assignError.value = ''
  try {
    assignResult.value = await props.api.assign(props.name, id)
  } catch (err) {
    assignError.value = errorMessage(err)
  } finally {
    assigning.value = false
  }
}

const eventSubjectId = ref('demo-subject-1')
const eventType = ref<'exposure' | 'conversion'>('exposure')
const eventVariantKey = ref('')
const eventMetricName = ref('')
const eventSegment = ref('web')
const eventValue = ref(1)
const recording = ref(false)

const eventTypeOptions: FormSelectOption[] = [
  { value: 'exposure', label: 'Exposure' },
  { value: 'conversion', label: 'Conversion' },
]

const variantSelectOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'Auto-assign (SHA-256)' },
  ...variants.value.map(v => ({ value: v.key, label: `${v.name} (${v.key})` })),
])

const eventMetricOptions = computed<FormSelectOption[]>(() => {
  const refs = new Set<string>()
  if (exp.value?.spec?.primaryMetricRef) refs.add(exp.value.spec.primaryMetricRef)
  for (const g of exp.value?.spec?.guardrailMetricRefs ?? []) refs.add(g)
  for (const s of exp.value?.spec?.secondaryMetricRefs ?? []) refs.add(s)
  return [...refs].map(r => ({ value: r, label: r }))
})

async function submitEvent(): Promise<void> {
  const subjectId = eventSubjectId.value.trim()
  if (!subjectId) return
  recording.value = true
  try {
    const res = await props.api.recordEvents(props.name, {
      subjectId,
      eventType: eventType.value,
      variantKey: eventVariantKey.value || undefined,
      metricName: eventMetricName.value || undefined,
      segment: eventSegment.value.trim() || undefined,
      value: Number(eventValue.value) || 1,
    })
    results.value = res.results
    toast('ok', `Recorded ${res.recorded} ${pluralize(res.recorded, 'event')} for ${props.name}.`)
  } catch (err) {
    toast('error', `Event rejected: ${errorMessage(err)}`)
  } finally {
    recording.value = false
  }
}

// --- Tab 4: Code & Rollout ---
const selectedRepo = ref('')
const savingRepo = ref(false)

const repoOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'Unlinked' },
  ...(codeInteg.value?.items ?? []).map(r => ({
    value: r.name,
    label: r.displayName && r.displayName !== r.name ? `${r.displayName} (${r.name})` : r.name,
  })),
])

const linkedRepoPRs = computed(() => {
  const allPRs = codeInteg.value?.secondary ?? []
  const repo = selectedRepo.value || exp.value?.spec?.repositoryRef
  if (!repo) return allPRs.slice(0, 6)
  return allPRs.filter(pr => pr.meta?.repositoryRef === repo)
})

async function saveLinkedRepo(): Promise<void> {
  if (!exp.value?.spec) return
  savingRepo.value = true
  try {
    const updated = await props.api.updateExperiment({
      ...exp.value,
      spec: {
        ...exp.value.spec,
        repositoryRef: selectedRepo.value || undefined,
        featureFlagKey: rolloutFlagKey.value.trim() || undefined,
      },
    })
    exp.value = updated
    toast('ok', 'Saved repository and feature flag linkage.')
  } catch (err) {
    toast('error', `Save failed: ${errorMessage(err)}`)
  } finally {
    savingRepo.value = false
  }
}

// Publish Readout -> Worksuite
const readoutTitle = ref('')
const readoutNotes = ref('')
const publishingReadout = ref(false)
const publishingDirect = ref(false)
const directPublishError = ref('')
const readoutResult = ref<PublishReadoutResult | null>(null)

async function handlePublishReadout(): Promise<void> {
  publishingReadout.value = true
  directPublishError.value = ''
  try {
    const res = await props.api.publishReadout(props.name, {
      title: readoutTitle.value.trim() || undefined,
      notes: readoutNotes.value.trim() || undefined,
    })
    readoutResult.value = res
    if (res.experiment) exp.value = res.experiment
    toast(res.available ? 'ok' : 'info', res.message)
  } catch (err) {
    toast('error', `Readout publish failed: ${errorMessage(err)}`)
  } finally {
    publishingReadout.value = false
  }
}

async function handlePublishDirectSession(): Promise<void> {
  if (!readoutResult.value) return
  publishingDirect.value = true
  directPublishError.value = ''
  try {
    const res = await publishWorksuiteDocumentDirect(props.ctx, {
      title: readoutResult.value.title,
      markdown: readoutResult.value.markdown,
      libraryName: readoutResult.value.library || 'default',
    })
    if (!res.ok) {
      directPublishError.value = res.error || 'Could not publish directly with your session.'
      toast('error', directPublishError.value)
      return
    }
    const docRef = res.documentRef || ''
    readoutResult.value = {
      ...readoutResult.value,
      available: true,
      documentRef: docRef,
      message: `Published directly with your session to Worksuite document ${docRef}.`,
    }
    if (docRef && exp.value?.spec) {
      try {
        exp.value = await props.api.updateExperiment({
          ...exp.value,
          spec: { ...exp.value.spec, linkedDocumentRef: docRef },
        })
      } catch {
        // Best-effort link update; document is already created.
      }
    }
    toast('ok', `Published readout to Worksuite document ${docRef} using your session.`)
  } finally {
    publishingDirect.value = false
  }
}

async function copyText(text: string, label: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    toast('ok', `${label} copied to clipboard.`)
  } catch {
    toast('error', `Could not copy ${label.toLowerCase()} to clipboard.`)
  }
}

function exportReadoutMarkdown(): void {
  if (!results.value) return
  const md = readoutResult.value?.markdown || buildExperimentReadoutMarkdown(exp.value, results.value, readoutNotes.value)
  downloadTextFile(`${props.name}-readout.md`, md, 'text/markdown;charset=utf-8')
  toast('ok', `Exported ${props.name}-readout.md.`)
}

function exportResultsCSV(): void {
  if (!results.value) return
  const csv = buildExperimentResultsCSV(exp.value, results.value)
  downloadTextFile(`${props.name}-results.csv`, csv, 'text/csv;charset=utf-8')
  toast('ok', `Exported ${props.name}-results.csv.`)
}

const workItemPayloadMode = ref<'yaml' | 'json'>('yaml')

// SDK Integration Snippets (Code & Rollout tab)
const sdkLang = ref<SDKLanguage>('typescript')
const sdkSnippets = computed(() =>
  buildSDKSnippets({
    experimentName: props.name,
    cluster: props.ctx.cluster,
    featureFlagKey: rolloutFlagKey.value.trim() || exp.value?.spec?.featureFlagKey,
    primaryMetricRef: exp.value?.spec?.primaryMetricRef || results.value?.primaryMetricRef,
    variants: exp.value?.spec?.variants,
  }),
)

const sdkLangLabel = computed(() =>
  sdkLang.value === 'typescript' ? 'TypeScript' : sdkLang.value === 'go' ? 'Go' : 'curl',
)

// Traffic Split Rebalance modal
const rebalanceOpen = ref(false)
const rebalanceVariants = ref<VariantSpec[]>([])
const rebalanceSrmConfirmed = ref(false)
const savingRebalance = ref(false)
const rebalanceError = ref('')

const rebalanceOriginalVariants = computed<VariantSpec[]>(() => exp.value?.spec?.variants ?? [])
const rebalanceValidation = computed(() => validateRebalanceWeights(rebalanceVariants.value))
const rebalanceHasChanges = computed(() =>
  weightsChanged(rebalanceOriginalVariants.value, rebalanceVariants.value),
)
const needsRebalanceSrmConfirm = computed(
  () => state.value === 'running' || (results.value?.totalExposures ?? 0) > 0,
)

function openRebalance(): void {
  const source = exp.value?.spec?.variants?.length
    ? exp.value.spec.variants
    : variants.value.map(v => ({
        key: v.key,
        name: v.name,
        weight: Math.max(1, Math.round(v.expectedSharePct || v.weight || 50)),
        isControl: v.isControl,
      }))
  rebalanceVariants.value = source.map(v => ({ ...v }))
  rebalanceSrmConfirmed.value = false
  rebalanceError.value = ''
  rebalanceOpen.value = true
}

function onRebalanceSlider(index: number, nextVal: number): void {
  const clamped = Math.max(1, Math.min(99, Math.round(nextVal)))
  rebalanceVariants.value[index].weight = clamped
  if (rebalanceVariants.value.length === 2) {
    const other = index === 0 ? 1 : 0
    rebalanceVariants.value[other].weight = Math.max(1, 100 - clamped)
  }
}

function applyRebalanceEven(): void {
  rebalanceVariants.value = rebalanceWeightsEvenly(rebalanceVariants.value)
}

function originalWeightOf(key: string): number | undefined {
  return rebalanceOriginalVariants.value.find(v => v.key === key)?.weight
}

async function submitRebalance(): Promise<void> {
  if (!exp.value?.spec) return
  rebalanceError.value = ''
  const check = rebalanceValidation.value
  if (!check.valid) {
    rebalanceError.value = check.error || 'Variant weights must sum to 100%.'
    return
  }
  if (!rebalanceHasChanges.value) {
    rebalanceOpen.value = false
    return
  }
  if (needsRebalanceSrmConfirm.value && !rebalanceSrmConfirmed.value) {
    rebalanceError.value = 'Please confirm the SRM acknowledgment before changing weights.'
    return
  }
  savingRebalance.value = true
  try {
    const updated = await props.api.updateExperiment({
      ...exp.value,
      spec: {
        ...exp.value.spec,
        variants: rebalanceVariants.value.map(v => ({
          key: v.key,
          name: v.name,
          weight: Math.round(v.weight),
          isControl: Boolean(v.isControl),
        })),
      },
    })
    exp.value = updated
    rebalanceOpen.value = false
    toast('ok', 'Traffic split updated. Monitor SRM checks as new exposures arrive.')
    await load()
  } catch (err) {
    rebalanceError.value = errorMessage(err)
  } finally {
    savingRebalance.value = false
  }
}

// Create Rollout WorkItem -> Factory (ALWAYS Draft!)
const selectedPipeline = ref('')
const rolloutAction = ref<'rollout' | 'cleanup' | 'rollback'>('rollout')
const rolloutFlagKey = ref('')
const rolloutNotes = ref('')
const creatingWorkItem = ref(false)
const workItemResult = ref<CreateRolloutWorkItemResult | null>(null)

const pipelineOptions = computed<FormSelectOption[]>(() =>
  (factoryInteg.value?.items ?? []).map(p => ({
    value: p.name,
    label: p.displayName ? `${p.displayName} (${p.name})` : p.name,
  })),
)

const rolloutActionOptions: FormSelectOption[] = [
  { value: 'rollout', label: 'Roll out winning variant to 100%' },
  { value: 'cleanup', label: 'Clean up shipped feature flag' },
  { value: 'rollback', label: 'Roll back experiment & keep control' },
]

async function handleCreateWorkItem(): Promise<void> {
  creatingWorkItem.value = true
  try {
    const res = await props.api.createRolloutWorkItem(props.name, {
      pipelineRef: selectedPipeline.value || undefined,
      featureFlagKey: rolloutFlagKey.value.trim() || undefined,
      winningVariant: exp.value?.spec?.winningVariant || results.value?.bestVariantKey || undefined,
      action: rolloutAction.value,
      notes: rolloutNotes.value.trim() || undefined,
    })
    workItemResult.value = res
    if (res.experiment) exp.value = res.experiment
    toast(res.created ? 'ok' : 'info', res.message)
  } catch (err) {
    toast('error', `Could not create WorkItem: ${errorMessage(err)}`)
  } finally {
    creatingWorkItem.value = false
  }
}

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="xp-detail-shell">
    <div class="xp-detail-main">
      <!-- Top Header -->
      <section class="xp-header">
        <div class="xp-header-title">
          <div>
            <a :href="href('experiments')" class="k-btn k-btn--text" @click="go('experiments', $event)">
              <ArrowLeft :size="14" />
              Back to experiments
            </a>
          </div>
          <div class="xp-title-row">
            <h1 class="xp-title">{{ exp?.spec?.displayName || name }}</h1>
            <span class="xp-pill" :class="state === 'running' ? 'xp-pill--running' : state === 'concluded' ? 'xp-pill--success' : state === 'paused' ? 'xp-pill--warning' : ''">
              {{ stateLabel(state) }}
            </span>
            <span v-if="exp?.spec?.featureFlagKey" class="xp-inline-tag xp-meta-code">
              {{ exp.spec.featureFlagKey }}
            </span>
          </div>
          <p class="xp-subtitle">
            <span class="xp-meta-code">{{ name }}</span>
            <span v-if="exp?.spec?.owner"> · {{ exp.spec.owner }}</span>
            <span v-if="exp?.spec?.hypothesis"> — {{ exp.spec.hypothesis }}</span>
          </p>
        </div>

        <div class="xp-actions">
          <button
            v-if="results"
            type="button"
            class="k-btn k-btn--ghost"
            title="Download Statsig-style Markdown readout"
            @click="exportReadoutMarkdown"
          >
            <Download :size="14" />
            Export MD
          </button>
          <button
            v-if="results"
            type="button"
            class="k-btn k-btn--ghost"
            title="Download formula-safe CSV results"
            @click="exportResultsCSV"
          >
            <Download :size="14" />
            Export CSV
          </button>
          <button
            type="button"
            class="k-btn"
            :class="drawerOpen ? 'k-btn--primary' : 'k-btn--ghost'"
            @click="drawerOpen = !drawerOpen"
          >
            <Sparkles :size="14" />
            Analyst
          </button>
          <button type="button" class="k-btn k-btn--ghost" :disabled="loading" @click="load">
            <RefreshCw :size="14" />
            Refresh
          </button>
          <button
            v-if="state === 'draft' || state === 'paused'"
            type="button"
            class="k-btn k-btn--primary"
            :disabled="busyAction"
            @click="handleStart"
          >
            <Play :size="14" />
            {{ state === 'paused' ? 'Resume' : 'Start' }}
          </button>
          <button
            v-if="state === 'running'"
            type="button"
            class="k-btn k-btn--ghost"
            :disabled="busyAction"
            @click="handlePause"
          >
            <Pause :size="14" />
            Pause
          </button>
          <button
            v-if="state === 'running' || state === 'paused'"
            type="button"
            class="k-btn k-btn--ghost"
            :disabled="busyAction"
            @click="openConclude"
          >
            <Trophy :size="14" />
            Conclude
          </button>
          <button type="button" class="k-btn k-btn--danger" :disabled="busyAction" @click="handleDelete">
            <Trash2 :size="14" />
            Delete
          </button>
        </div>
      </section>

      <div v-if="cited && cited.name === name" class="xp-notice xp-notice--success">
        <CheckCircle2 :size="15" />
        <span>Highlighted from assistant reference.</span>
        <button type="button" class="k-btn k-btn--text" @click="emit('dismiss-cited')">Dismiss</button>
      </div>

      <div v-if="error" class="xp-notice xp-notice--danger" role="alert">
        <AlertTriangle :size="15" />
        <span>{{ error }}</span>
      </div>

      <!-- Mutual-Exclusion / Overlap Conflict Banner -->
      <section
        v-if="experimentOverlaps.length"
        class="xp-overlap-callout"
        role="alert"
        aria-label="Experiment overlap conflicts"
      >
        <div class="xp-overlap-head">
          <div class="xp-drawer-title-group">
            <AlertTriangle :size="16" />
            <strong>
              Overlap Alert: another running experiment shares
              {{ experimentOverlaps.some(c => c.kind === 'featureFlagKey') ? 'this feature flag' : 'this repository' }}
            </strong>
          </div>
          <span class="xp-pill xp-pill--warning">Mutual exclusion</span>
        </div>
        <ul class="xp-overlap-list">
          <li v-for="conflict in experimentOverlaps" :key="conflict.id" class="xp-overlap-item">
            <span class="xp-overlap-label">
              <strong>{{ conflict.kind === 'featureFlagKey' ? 'Feature flag' : 'Repository' }}</strong>
              <code class="xp-meta-code">{{ conflict.value }}</code> also targeted by:
            </span>
            <span class="xp-overlap-peers">
              <a
                v-for="peer in conflictPeers(conflict, name)"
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

      <!-- SRM Warning Banner (shown on non-pulse tabs; Pulse renders integrated Hold — SRM Detected decision banner) -->
      <div v-if="results && srmAlertActive && activeTab !== 'pulse'" class="xp-notice xp-notice--warning" role="alert">
        <ShieldAlert :size="16" />
        <span>
          <strong>Sample Ratio Mismatch (SRM) Warning:</strong>
          observed traffic split deviates from configured weights (χ² = <span class="xp-tabular">{{ results.srmChiSquared.toFixed(2) }}</span>,
          p = <span class="xp-tabular">{{ formatPValue(results.srmPValue) }}</span>). Verify bucketing integrity and event telemetry before making a ship decision.
        </span>
      </div>

      <!-- Sub-Navigation Tabs -->
      <div class="xp-subtabs" role="tablist" aria-label="Experiment detail views">
        <button
          id="xp-tab-pulse"
          type="button"
          role="tab"
          class="xp-subtab"
          :class="{ 'is-active': activeTab === 'pulse' }"
          :aria-selected="activeTab === 'pulse'"
          aria-controls="xp-panel-pulse"
          @click="activeTab = 'pulse'"
        >
          Results &amp; Pulse
        </button>
        <button
          id="xp-tab-sql"
          type="button"
          role="tab"
          class="xp-subtab"
          :class="{ 'is-active': activeTab === 'sql' }"
          :aria-selected="activeTab === 'sql'"
          aria-controls="xp-panel-sql"
          @click="activeTab = 'sql'"
        >
          Warehouse &amp; Semantic SQL
        </button>
        <button
          id="xp-tab-debugger"
          type="button"
          role="tab"
          class="xp-subtab"
          :class="{ 'is-active': activeTab === 'debugger' }"
          :aria-selected="activeTab === 'debugger'"
          aria-controls="xp-panel-debugger"
          @click="activeTab = 'debugger'"
        >
          Assignment &amp; Exposure Debugger
        </button>
        <button
          id="xp-tab-rollout"
          type="button"
          role="tab"
          class="xp-subtab"
          :class="{ 'is-active': activeTab === 'rollout' }"
          :aria-selected="activeTab === 'rollout'"
          aria-controls="xp-panel-rollout"
          @click="activeTab = 'rollout'"
        >
          Code &amp; Rollout
        </button>
      </div>

      <!-- TAB 1: Results & Pulse -->
      <template v-if="activeTab === 'pulse' && results">
        <!-- Synthesized Ship Decision Callout -->
        <section
          id="xp-panel-pulse"
          class="xp-decision-card"
          :class="`xp-decision-card--${shipDecision.tone}`"
          :role="shipDecision.tone === 'warning' || shipDecision.tone === 'danger' ? 'alert' : 'status'"
          aria-label="Synthesized experiment decision"
        >
          <div class="xp-decision-head">
            <div class="xp-decision-title-wrap">
              <Rocket v-if="shipDecision.code === 'ship_treatment'" :size="18" class="xp-decision-icon" />
              <ShieldAlert v-else-if="shipDecision.code === 'hold_srm'" :size="18" class="xp-decision-icon" />
              <AlertTriangle v-else-if="shipDecision.code === 'hold_guardrail' || shipDecision.code === 'rollback_regression'" :size="18" class="xp-decision-icon" />
              <Clock v-else :size="18" class="xp-decision-icon" />
              <div>
                <h2 class="xp-decision-headline">{{ shipDecision.headline }}</h2>
                <p class="xp-decision-summary">{{ shipDecision.summary }}</p>
                <p class="xp-decision-next">{{ shipDecision.nextAction }}</p>
              </div>
            </div>
            <button
              v-if="shipDecision.actionTab && shipDecision.actionLabel"
              type="button"
              class="k-btn xp-nowrap-btn"
              :class="shipDecision.code === 'ship_treatment' ? 'k-btn--primary' : 'k-btn--ghost'"
              @click="activeTab = shipDecision.actionTab!"
            >
              {{ shipDecision.actionLabel }}
              <ArrowRight :size="13" />
            </button>
          </div>
          <div v-if="shipDecision.evidence.length" class="xp-decision-evidence">
            <span
              v-for="ev in shipDecision.evidence"
              :key="ev.label"
              class="xp-pill xp-tabular"
              :class="ev.tone === 'success' ? 'xp-pill--success' : ev.tone === 'warning' ? 'xp-pill--warning' : ev.tone === 'danger' ? 'xp-pill--danger' : ''"
            >
              <strong>{{ ev.label }}:</strong> {{ ev.value }}
            </span>
          </div>
        </section>

        <!-- Pulse Scoreboard Summary Strip -->
        <section class="xp-kpi-grid" aria-label="Experiment pulse KPIs">
          <div class="xp-kpi-card">
            <span class="xp-kpi-label">Best Relative Lift</span>
            <span
              class="xp-kpi-value xp-tabular"
              :class="results.significant ? (results.bestLiftValue >= 0 ? 'xp-kpi-value--success' : 'xp-kpi-value--danger') : ''"
            >
              {{ results.bestLiftPct }}
            </span>
            <span class="xp-kpi-meta xp-tabular">
              95% CI [{{ formatSignedPct(results.bestCiLower ?? 0, 1) }}, {{ formatSignedPct(results.bestCiUpper ?? 0, 1) }}]
            </span>
          </div>
          <div class="xp-kpi-card">
            <span class="xp-kpi-label">Two-Sided p-value</span>
            <span class="xp-kpi-value xp-tabular">{{ results.pValue }}</span>
            <span class="xp-kpi-meta xp-tabular">
              α = {{ (1 - results.confidenceLevel).toFixed(2) }} · Power {{ Math.round((results.bestPower ?? 0) * 100) }}%
            </span>
          </div>
          <div class="xp-kpi-card">
            <span class="xp-kpi-label">Sample Collected</span>
            <span class="xp-kpi-value xp-tabular">{{ formatCount(results.totalExposures) }}</span>
            <div v-if="results.targetSampleSize > 0" class="xp-target-progress" :title="`${sampleProgressPct}% of ${formatCount(results.targetSampleSize)} target`">
              <div
                class="xp-target-progress-fill"
                :class="{ 'is-complete': sampleProgressPct >= 100 }"
                :style="{ width: `${sampleProgressPct}%` }"
              />
            </div>
            <span class="xp-kpi-meta xp-tabular">
              <template v-if="results.targetSampleSize > 0">
                {{ sampleProgressPct }}% of {{ formatCount(results.targetSampleSize) }} target
                <span v-if="results.totalExposures < results.targetSampleSize">
                  · {{ formatCount(results.targetSampleSize - results.totalExposures) }} remaining
                </span>
              </template>
              <template v-else>
                {{ formatCount(results.totalConversions) }} conversions ({{ formatPct(results.overallRatePct, 1) }})
              </template>
            </span>
          </div>
          <div class="xp-kpi-card">
            <span class="xp-kpi-label">SRM Health Check</span>
            <span class="xp-kpi-value xp-tabular" :class="srmAlertActive ? 'xp-kpi-value--warning' : 'xp-kpi-value--success'">
              {{ srmAlertActive ? 'Alert' : 'Balanced' }}
            </span>
            <span class="xp-kpi-meta xp-tabular">
              p = {{ formatPValue(results.srmPValue) }} · χ² = {{ results.srmChiSquared.toFixed(2) }}
            </span>
          </div>
        </section>

        <!-- Primary & Guardrail Pulse Metric Cards -->
        <section v-if="pulseMetrics.length" class="xp-pulse-grid" aria-label="Primary and guardrail metric cards">
          <div v-for="m in pulseMetrics" :key="m.metricRef" class="xp-pulse-card">
            <div class="xp-card-header">
              <div>
                <h3 class="xp-card-title">{{ m.displayName }}</h3>
                <span class="xp-meta-code">{{ m.metricRef }} · {{ m.direction === 'lower_is_better' ? 'lower is better' : 'higher is better' }}</span>
              </div>
              <span class="xp-pill" :class="m.role === 'primary' ? 'xp-pill--running' : ''">
                {{ m.role === 'primary' ? 'Primary' : 'Guardrail' }}
              </span>
            </div>
            <div v-for="vp in m.variants" :key="vp.variantKey" class="xp-pulse-arm-row">
              <div>
                <strong>{{ vp.variantName }}</strong>
                <div class="xp-help xp-tabular">
                  {{ formatPct(vp.controlRatePct, 2) }} → {{ formatPct(vp.treatRatePct, 2) }}
                </div>
              </div>
              <div class="xp-pulse-arm-stats">
                <span
                  class="xp-pill xp-tabular"
                  :class="vp.outcome === 'win' ? 'xp-pill--success' : vp.outcome === 'regression' ? 'xp-pill--danger' : ''"
                >
                  {{ formatSignedPct(vp.relativeLiftPct, 1) }}
                </span>
                <span class="xp-help xp-tabular">p = {{ formatPValue(vp.pValue) }}</span>
              </div>
            </div>
          </div>
        </section>

        <!-- SVG Forest Plot Confidence Interval Chart -->
        <section class="xp-card">
          <div class="xp-card-header">
            <div>
              <h2 class="xp-card-title">Pulse Forest Plot — Relative Lift &amp; {{ Math.round(results.confidenceLevel * 100) }}% Confidence Intervals</h2>
              <p class="xp-card-desc">Unpooled Wald relative CI whiskers anchored on the 0% control baseline across primary and guardrail metrics.</p>
            </div>
            <span class="xp-pill" :class="results.significant ? 'xp-pill--success' : ''">
              {{ results.significant ? `Best lift ${results.bestLiftPct} (p = ${results.pValue})` : `Collecting (p = ${results.pValue})` }}
            </span>
          </div>
          <ForestPlotChart :metrics="pulseMetrics" :confidence-level="results.confidenceLevel" />
        </section>

        <!-- Cumulative Conversion & P-Value Trend Chart -->
        <section class="xp-card">
          <CumulativeTrendChart
            :cumulative-trend="results.cumulativeTrend ?? []"
            :daily-trend="results.dailyTrend ?? []"
            :control-key="controlVariant?.key ?? 'control'"
            :confidence-level="results.confidenceLevel"
          />
        </section>

        <!-- Detailed Variant Table -->
        <section class="xp-card">
          <div class="xp-card-header">
            <div>
              <h2 class="xp-card-title">Variant Statistics</h2>
              <p class="xp-card-desc">Expected vs observed traffic share, conversion rate, relative lift, 95% CI, z-score, and achieved statistical power.</p>
            </div>
            <div class="xp-actions">
              <div v-if="exp?.spec?.winningVariant" class="xp-pill xp-pill--success">
                <Trophy :size="12" />
                Winner: {{ exp.spec.winningVariant }}
              </div>
              <button
                v-if="variants.length >= 2 && state !== 'concluded'"
                type="button"
                class="k-btn k-btn--ghost xp-nowrap-btn"
                @click="openRebalance"
              >
                <SlidersHorizontal :size="13" />
                Rebalance Split
              </button>
            </div>
          </div>

          <div class="xp-table-wrap">
            <table class="k-table">
              <thead>
                <tr>
                  <th>Variant</th>
                  <th class="xp-num">Split (Exp / Obs)</th>
                  <th class="xp-num">Exposures</th>
                  <th class="xp-num">Conversions</th>
                  <th class="xp-num">Conv. Rate</th>
                  <th class="xp-num">Rel. Lift</th>
                  <th class="xp-num">95% CI (Rel.)</th>
                  <th class="xp-num">Power</th>
                  <th class="xp-num">p-value</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="v in variants" :key="v.key">
                  <td>
                    <strong>{{ v.name }}</strong>
                    <div class="xp-meta-code">{{ v.key }}{{ v.isControl ? ' (control)' : '' }}</div>
                  </td>
                  <td class="xp-num">{{ v.expectedSharePct.toFixed(1) }}% / {{ v.observedSharePct.toFixed(1) }}%</td>
                  <td class="xp-num">{{ formatCount(v.exposures) }}</td>
                  <td class="xp-num">{{ formatCount(v.conversions) }}</td>
                  <td class="xp-num">{{ formatPct(v.conversionRatePct, 2) }}</td>
                  <td class="xp-num">
                    <span v-if="v.isControl" class="xp-pill">Baseline</span>
                    <span
                      v-else-if="v.comparison"
                      class="xp-pill"
                      :class="v.comparison.significant ? (v.comparison.relativeLiftPct >= 0 ? 'xp-pill--success' : 'xp-pill--danger') : ''"
                    >
                      {{ formatSignedPct(v.comparison.relativeLiftPct, 1) }}
                    </span>
                  </td>
                  <td class="xp-num xp-meta-code">
                    <span v-if="v.comparison">
                      [{{ formatSignedPct(v.comparison.ciLower ?? v.comparison.relativeCiLowPct, 1) }},
                      {{ formatSignedPct(v.comparison.ciUpper ?? v.comparison.relativeCiHighPct, 1) }}]
                    </span>
                    <span v-else>—</span>
                  </td>
                  <td class="xp-num">
                    {{ v.comparison ? `${Math.round((v.comparison.observedPower ?? 0) * 100)}%` : '—' }}
                  </td>
                  <td class="xp-num">{{ v.comparison ? formatPValue(v.comparison.pValue) : '—' }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <!-- Segment / Dimension Breakdown -->
        <section v-if="results.segments && results.segments.length" class="xp-card">
          <div class="xp-card-header">
            <div>
              <h2 class="xp-card-title">Segment Breakdown</h2>
              <p class="xp-card-desc">Cohort-level conversion lift and significance across tracked dimensions.</p>
            </div>
          </div>
          <div class="xp-table-wrap">
            <table class="k-table">
              <thead>
                <tr>
                  <th>Segment</th>
                  <th class="xp-num">Exposures</th>
                  <th class="xp-num">Best Rel. Lift</th>
                  <th class="xp-num">p-value</th>
                  <th>Significance</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="seg in results.segments" :key="seg.segment">
                  <td><strong class="xp-meta-code">{{ seg.segment }}</strong></td>
                  <td class="xp-num">{{ formatCount(seg.totalExposures) }}</td>
                  <td class="xp-num">
                    <span class="xp-pill" :class="seg.significant ? (seg.bestLiftValue >= 0 ? 'xp-pill--success' : 'xp-pill--danger') : ''">
                      {{ seg.bestLiftPct }}
                    </span>
                  </td>
                  <td class="xp-num">{{ seg.pValue }}</td>
                  <td>
                    <span class="xp-pill" :class="seg.significant ? 'xp-pill--success' : ''">
                      {{ seg.significant ? 'Significant' : 'Inconclusive' }}
                    </span>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>
      </template>

      <!-- TAB 2: Warehouse & Semantic SQL -->
      <template v-else-if="activeTab === 'sql'">
        <section class="xp-split-grid">
          <div class="xp-card">
            <div class="xp-card-header">
              <div class="xp-drawer-title-group">
                <Layers :size="15" class="xp-accent-icon" />
                <h2 class="xp-card-title">Semantic AI Metric Binding</h2>
              </div>
              <span class="xp-pill" :class="semanticInteg?.available ? 'xp-pill--success' : ''">
                {{ semanticInteg?.available ? `Connected (${semanticInteg.count})` : 'Not bound' }}
              </span>
            </div>

            <template v-if="semanticInteg?.available">
              <div class="xp-form-stack">
                <div class="xp-field">
                  <label class="xp-label">SemanticModel</label>
                  <FormSelect v-if="semanticModelOptions.length" v-model="sqlModelRef" :options="semanticModelOptions" placeholder="Select SemanticModel" />
                  <input v-else v-model="sqlModelRef" class="k-input" placeholder="growth-semantic-model" />
                </div>
                <div class="xp-field-row">
                  <div class="xp-field">
                    <label class="xp-label" for="sql-ds">Dataset</label>
                    <input id="sql-ds" v-model="sqlDataset" class="k-input" placeholder="workspace_funnel" />
                  </div>
                  <div class="xp-field">
                    <label class="xp-label" for="sql-met">Semantic metric</label>
                    <input id="sql-met" v-model="sqlMetric" class="k-input" placeholder="conversion_rate" />
                  </div>
                </div>
              </div>
            </template>

            <div v-else class="xp-well">
              <p class="xp-card-desc">
                <strong>Semantic AI</strong> is not currently bound in this workspace. Bind <code>semantic-ai</code> to compile governed Ossie metric SQL directly via <code>semanticmodels/generate-sql</code>.
              </p>
              <div>
                <AddonLink :ctx="ctx" addon="semantic-ai" path="models" class="k-btn k-btn--ghost">
                  <ExternalLink :size="13" />
                  Open Semantic AI catalog
                </AddonLink>
              </div>
            </div>
          </div>

          <div class="xp-card">
            <div class="xp-card-header">
              <div class="xp-drawer-title-group">
                <Database :size="15" class="xp-accent-icon" />
                <h2 class="xp-card-title">Data Warehouse Table Execution</h2>
              </div>
              <span class="xp-pill" :class="warehouseInteg?.available ? 'xp-pill--success' : ''">
                {{ warehouseInteg?.available ? `Connected (${warehouseInteg.count} tables)` : 'Not bound' }}
              </span>
            </div>

            <template v-if="warehouseInteg?.available">
              <div class="xp-form-stack">
                <div class="xp-field">
                  <label class="xp-label">Imported Warehouse Table</label>
                  <FormSelect v-if="warehouseTableOptions.length" v-model="sqlTableRef" :options="warehouseTableOptions" placeholder="Select Table" />
                  <input v-else v-model="sqlTableRef" class="k-input" placeholder="experiment_events_tbl" />
                </div>
                <div class="xp-field">
                  <label class="xp-label" for="sql-tpl">Custom SQL template (optional)</label>
                  <textarea id="sql-tpl" v-model="sqlTemplate" class="k-input xp-code-area" rows="3" placeholder="SELECT ... WHERE experiment_name = {{experiment_name}}" />
                </div>
              </div>
            </template>

            <div v-else class="xp-well">
              <p class="xp-card-desc">
                <strong>Data Warehouse</strong> is not currently bound in this workspace. Bind <code>data-warehouse</code> to run read-only <code>tables/execute-sql</code> syncs into experiment rollups.
              </p>
              <div>
                <AddonLink :ctx="ctx" addon="data-warehouse" path="tables" class="k-btn k-btn--ghost">
                  <ExternalLink :size="13" />
                  Open Data Warehouse catalog
                </AddonLink>
              </div>
            </div>
          </div>
        </section>

        <section class="xp-card">
          <div class="xp-card-header">
            <div>
              <h2 class="xp-card-title">Generated Warehouse Metric SQL</h2>
              <p class="xp-card-desc">
                Preview or execute metric sync via <code>POST experiments/{{ name }}/sync-warehouse-metrics</code>.
              </p>
            </div>
            <div class="xp-actions">
              <button type="button" class="k-btn k-btn--ghost" @click="copySQL">
                <Copy :size="13" />
                Copy SQL
              </button>
              <button type="button" class="k-btn k-btn--ghost" :disabled="syncingSQL" @click="runWarehouseSync(true)">
                Preview SQL
              </button>
              <button type="button" class="k-btn k-btn--primary" :disabled="syncingSQL" @click="runWarehouseSync(false)">
                <RefreshCw :size="13" />
                {{ syncingSQL ? 'Syncing…' : 'Sync Warehouse Metrics' }}
              </button>
            </div>
          </div>

          <pre class="xp-sql-block"><code>{{ livePreviewSQL }}</code></pre>

          <div
            v-if="syncResult"
            class="xp-notice"
            :class="syncResult.available ? 'xp-notice--success' : 'xp-notice--warning'"
          >
            <CheckCircle2 v-if="syncResult.available" :size="15" />
            <AlertTriangle v-else :size="15" />
            <span>
              <strong>{{ syncResult.available ? 'Sync Complete:' : 'Preview Mode (Optional Add-ons Unbound):' }}</strong>
              {{ syncResult.message }}
              <span v-if="syncResult.ingestedEvents > 0" class="xp-tabular">
                ({{ formatCount(syncResult.ingestedEvents) }} events ingested from {{ formatCount(syncResult.rowCount) }} rows)
              </span>
            </span>
          </div>
        </section>
      </template>

      <!-- TAB 3: Assignment & Exposure Debugger -->
      <template v-else-if="activeTab === 'debugger'">
        <section class="xp-split-grid">
          <div class="xp-card">
            <div class="xp-card-header">
              <div>
                <h2 class="xp-card-title">SHA-256 Deterministic Bucketing Tester</h2>
                <p class="xp-card-desc">Inspect exact basis points (0–9999) and variant assignment via <code>GET /assign</code>.</p>
              </div>
              <Hash :size="16" class="xp-muted-icon" />
            </div>
            <form class="xp-toolbar" @submit.prevent="runAssign">
              <input v-model="testSubjectId" class="k-input" style="flex: 1;" placeholder="Enter subjectId (e.g. user-42)" />
              <button type="submit" class="k-btn k-btn--primary" :disabled="assigning">
                {{ assigning ? 'Hashing…' : 'Test Bucketing' }}
              </button>
            </form>
            <p v-if="assignError" class="xp-error">{{ assignError }}</p>
            <div v-if="assignResult" class="xp-well">
              <div class="xp-card-header">
                <span class="xp-meta-code"><strong>{{ assignResult.subjectId }}</strong></span>
                <span class="xp-pill" :class="assignResult.inExperiment ? 'xp-pill--success' : 'xp-pill--warning'">
                  {{ assignResult.inExperiment ? `Assigned: ${assignResult.variantKey}` : 'Excluded by allocation' }}
                </span>
              </div>
              <div class="xp-bps-meter" aria-hidden="true">
                <div class="xp-bps-alloc" :style="{ width: `${assignResult.allocationPct}%` }" />
                <div class="xp-bps-pin" :style="{ left: `${(assignResult.bucket / 10000) * 100}%` }" />
              </div>
              <div class="xp-help xp-tabular">
                Bucket <strong>{{ assignResult.bucket }}</strong> / 9,999 bps · Eligible threshold: <strong>{{ assignResult.allocationPct * 100 }}</strong> bps ({{ assignResult.allocationPct }}%)
                <span v-if="assignResult.variantName"> · Variant: <strong>{{ assignResult.variantName }}</strong></span>
              </div>
            </div>
          </div>

          <div class="xp-card">
            <div class="xp-card-header">
              <div>
                <h2 class="xp-card-title">Record Exposure / Conversion</h2>
                <p class="xp-card-desc">Ingest a real event atomically into Postgres events, segments, and daily rollups.</p>
              </div>
              <Send :size="16" class="xp-muted-icon" />
            </div>
            <form class="xp-form-stack" @submit.prevent="submitEvent">
              <div class="xp-field-row">
                <div class="xp-field">
                  <label class="xp-label" for="evt-subj">Subject ID</label>
                  <input id="evt-subj" v-model="eventSubjectId" class="k-input" required />
                </div>
                <div class="xp-field">
                  <label class="xp-label">Event type</label>
                  <FormSelect v-model="eventType" :options="eventTypeOptions" />
                </div>
              </div>
              <div class="xp-field-row">
                <div class="xp-field">
                  <label class="xp-label">Variant</label>
                  <FormSelect v-model="eventVariantKey" :options="variantSelectOptions" />
                </div>
                <div class="xp-field">
                  <label class="xp-label">Metric</label>
                  <FormSelect v-if="eventMetricOptions.length" v-model="eventMetricName" :options="eventMetricOptions" />
                  <input v-else v-model="eventMetricName" class="k-input" />
                </div>
              </div>
              <div class="xp-field-row">
                <div class="xp-field">
                  <label class="xp-label" for="evt-seg">Segment / Dimension</label>
                  <input id="evt-seg" v-model="eventSegment" class="k-input" placeholder="web, mobile, enterprise" />
                </div>
                <div class="xp-field">
                  <label class="xp-label" for="evt-val">Value</label>
                  <input id="evt-val" v-model.number="eventValue" type="number" step="any" class="k-input xp-tabular" />
                </div>
              </div>
              <div class="xp-row-actions">
                <button type="submit" class="k-btn k-btn--primary" :disabled="recording">
                  {{ recording ? 'Recording…' : 'Record Event' }}
                </button>
              </div>
            </form>
          </div>
        </section>
      </template>

      <!-- TAB 4: Code & Rollout -->
      <template v-else-if="activeTab === 'rollout'">
        <!-- Code Repository & Open PRs -->
        <section class="xp-card">
          <div class="xp-card-header">
            <div class="xp-drawer-title-group">
              <GitBranch :size="15" class="xp-accent-icon" />
              <div>
                <h2 class="xp-card-title">Code Repository &amp; Open Pull Requests</h2>
                <p class="xp-card-desc">Link the repository and feature flag controlled by this experiment.</p>
              </div>
            </div>
            <span class="xp-pill" :class="codeInteg?.available ? 'xp-pill--success' : ''">
              {{ codeInteg?.available ? `Code connected (${codeInteg.count} repos)` : 'Code not bound' }}
            </span>
          </div>

          <div class="xp-field-row">
            <div class="xp-field">
              <label class="xp-label">Linked Repository</label>
              <FormSelect v-if="codeInteg?.available" v-model="selectedRepo" :options="repoOptions" />
              <input v-else v-model="selectedRepo" class="k-input" placeholder="repository-name" />
            </div>
            <div class="xp-field">
              <label class="xp-label" for="ro-flag">Feature Flag Key</label>
              <input id="ro-flag" v-model="rolloutFlagKey" class="k-input xp-meta-code" placeholder="ff_one_click_checkout" />
            </div>
          </div>

          <div class="xp-row-actions">
            <AddonLink
              v-if="selectedRepo && codeInteg?.available"
              :ctx="ctx"
              addon="code"
              :path="`repositories/${encodeURIComponent(selectedRepo)}`"
              class="k-btn k-btn--ghost"
            >
              <ExternalLink :size="13" />
              Open in Code
            </AddonLink>
            <button type="button" class="k-btn k-btn--primary" :disabled="savingRepo" @click="saveLinkedRepo">
              {{ savingRepo ? 'Saving…' : 'Save Linkage' }}
            </button>
          </div>

          <div v-if="linkedRepoPRs.length" class="xp-well">
            <h3 class="xp-card-title" style="margin-bottom: 6px;">Related Pull Requests ({{ linkedRepoPRs.length }})</h3>
            <div v-for="pr in linkedRepoPRs" :key="pr.name" class="xp-pr-row">
              <div class="xp-drawer-title-group">
                <GitPullRequest :size="14" class="xp-accent-icon" />
                <div>
                  <strong>{{ pr.displayName || pr.name }}</strong>
                  <div class="xp-meta-code">
                    {{ pr.meta?.repositoryRef }} · {{ pr.subtitle || 'branch' }}
                    <span v-if="pr.meta?.number && pr.meta.number !== '0'"> · #{{ pr.meta.number }}</span>
                  </div>
                </div>
              </div>
              <span class="xp-pill" :class="pr.status === 'open' ? 'xp-pill--running' : 'xp-pill--success'">
                {{ pr.status || 'open' }}
              </span>
            </div>
          </div>
        </section>

        <!-- SDK Integration Snippets -->
        <section class="xp-card" aria-label="SDK Integration Snippets">
          <div class="xp-card-header">
            <div class="xp-drawer-title-group">
              <Code2 :size="15" class="xp-accent-icon" />
              <div>
                <h2 class="xp-card-title">SDK Integration Snippets</h2>
                <p class="xp-card-desc">
                  Copy-ready evaluation &amp; telemetry code for
                  <code class="xp-meta-code">{{ rolloutFlagKey || exp?.spec?.featureFlagKey || name }}</code>
                  using live <code>assign</code> and <code>record-event</code> paths (uses <code>ctx.fetch</code> / <code>$RAILGRID_TOKEN</code>; never embeds credentials).
                </p>
              </div>
            </div>
            <div class="xp-actions">
              <div class="xp-seg-group" role="tablist" aria-label="SDK language">
                <button
                  type="button"
                  role="tab"
                  class="xp-seg-btn"
                  :class="{ 'is-active': sdkLang === 'typescript' }"
                  :aria-selected="sdkLang === 'typescript'"
                  @click="sdkLang = 'typescript'"
                >
                  TypeScript
                </button>
                <button
                  type="button"
                  role="tab"
                  class="xp-seg-btn"
                  :class="{ 'is-active': sdkLang === 'go' }"
                  :aria-selected="sdkLang === 'go'"
                  @click="sdkLang = 'go'"
                >
                  Go
                </button>
                <button
                  type="button"
                  role="tab"
                  class="xp-seg-btn"
                  :class="{ 'is-active': sdkLang === 'curl' }"
                  :aria-selected="sdkLang === 'curl'"
                  @click="sdkLang = 'curl'"
                >
                  curl
                </button>
              </div>
              <button
                type="button"
                class="k-btn k-btn--ghost xp-nowrap-btn"
                @click="copyText(sdkSnippets[sdkLang], `${sdkLangLabel} SDK snippet`)"
              >
                <Copy :size="13" />
                Copy {{ sdkLangLabel }}
              </button>
            </div>
          </div>

          <pre class="xp-sql-block" style="max-height: 360px;"><code>{{ sdkSnippets[sdkLang] }}</code></pre>
        </section>

        <!-- Worksuite Readout + Factory Draft Rollout WorkItem -->
        <section class="xp-split-grid">
          <div class="xp-card">
            <div class="xp-card-header">
              <div class="xp-drawer-title-group">
                <FileText :size="15" class="xp-accent-icon" />
                <div>
                  <h2 class="xp-card-title">Publish Readout → Worksuite Doc</h2>
                  <p class="xp-card-desc">Compile a Statsig-style Markdown readout and save it into Worksuite Documents.</p>
                </div>
              </div>
              <span class="xp-pill" :class="worksuiteInteg?.available ? 'xp-pill--success' : ''">
                {{ worksuiteInteg?.available ? 'Connected' : 'Not bound' }}
              </span>
            </div>

            <div v-if="exp?.spec?.linkedDocumentRef" class="xp-notice xp-notice--success">
              <FileText :size="14" />
              <span>Linked Worksuite Document: <strong class="xp-meta-code">{{ exp.spec.linkedDocumentRef }}</strong></span>
              <AddonLink
                :ctx="ctx"
                addon="worksuite"
                :path="`documents/documents/${encodeURIComponent(exp.spec.linkedDocumentRef)}`"
                class="k-btn k-btn--text"
              >
                Open Doc
              </AddonLink>
            </div>

            <div class="xp-form-stack">
              <div class="xp-field">
                <label class="xp-label" for="ro-doc-title">Document title (optional)</label>
                <input id="ro-doc-title" v-model="readoutTitle" class="k-input" :placeholder="`Experiment Readout: ${exp?.spec?.displayName || name}`" />
              </div>
              <div class="xp-field">
                <label class="xp-label" for="ro-doc-notes">Executive notes (optional)</label>
                <textarea id="ro-doc-notes" v-model="readoutNotes" class="k-input" rows="2" placeholder="Highlight rollout timing, caveat, or follow-up experiment." />
              </div>
              <div class="xp-row-actions">
                <button type="button" class="k-btn k-btn--primary" :disabled="publishingReadout" @click="handlePublishReadout">
                  <FileText :size="14" />
                  {{ publishingReadout ? 'Publishing…' : 'Publish Readout → Worksuite Doc' }}
                </button>
              </div>
            </div>

            <div v-if="readoutResult" class="xp-well">
              <div class="xp-card-header">
                <strong>{{ readoutResult.title }}</strong>
                <span class="xp-pill" :class="readoutResult.available ? 'xp-pill--success' : 'xp-pill--warning'">
                  {{ readoutResult.available ? `Saved: ${readoutResult.documentRef}` : 'Markdown Preview' }}
                </span>
              </div>
              <div v-if="!readoutResult.available" class="xp-actions">
                <button
                  type="button"
                  class="k-btn k-btn--primary"
                  :disabled="publishingDirect"
                  @click="handlePublishDirectSession"
                >
                  <FileText :size="13" />
                  {{ publishingDirect ? 'Publishing…' : 'Publish with your session' }}
                </button>
                <button type="button" class="k-btn k-btn--ghost" @click="copyText(readoutResult.markdown, 'Readout Markdown')">
                  <Copy :size="13" />
                  Copy Markdown
                </button>
                <button type="button" class="k-btn k-btn--ghost" @click="exportReadoutMarkdown">
                  <Download :size="13" />
                  Download .md
                </button>
              </div>
              <p v-if="directPublishError" class="xp-error">
                {{ directPublishError }} Copy or download the compiled Markdown below.
              </p>
              <pre class="xp-sql-block" style="max-height: 360px;"><code>{{ readoutResult.markdown }}</code></pre>
            </div>
          </div>

          <div class="xp-card">
            <div class="xp-card-header">
              <div class="xp-drawer-title-group">
                <Workflow :size="15" class="xp-accent-icon" />
                <div>
                  <h2 class="xp-card-title">Create Rollout WorkItem → Factory</h2>
                  <p class="xp-card-desc">Queues a safe <strong>Draft</strong> Factory WorkItem with rollout/cleanup instructions &amp; acceptance criteria.</p>
                </div>
              </div>
              <span class="xp-pill" :class="factoryInteg?.available ? 'xp-pill--success' : ''">
                {{ factoryInteg?.available ? `${factoryInteg.count} ${pluralize(factoryInteg.count, 'pipeline')}` : 'Not bound' }}
              </span>
            </div>

            <div v-if="exp?.spec?.linkedWorkItemRef" class="xp-notice xp-notice--success">
              <Workflow :size="14" />
              <span>Linked WorkItem: <strong class="xp-meta-code">{{ exp.spec.linkedWorkItemRef }}</strong> (Draft)</span>
              <AddonLink
                :ctx="ctx"
                addon="factory"
                :path="`work/${encodeURIComponent(exp.spec.linkedWorkItemRef)}`"
                class="k-btn k-btn--text"
              >
                Open in Factory
              </AddonLink>
            </div>

            <div class="xp-form-stack">
              <div class="xp-field">
                <label class="xp-label">Factory Pipeline</label>
                <FormSelect v-if="pipelineOptions.length" v-model="selectedPipeline" :options="pipelineOptions" placeholder="Select Pipeline" />
                <input v-else v-model="selectedPipeline" class="k-input" placeholder="pipeline-name" />
              </div>
              <div class="xp-field">
                <label class="xp-label">Rollout action</label>
                <FormSelect v-model="rolloutAction" :options="rolloutActionOptions" />
              </div>
              <div class="xp-field">
                <label class="xp-label" for="ro-wi-notes">Implementation notes (optional)</label>
                <textarea id="ro-wi-notes" v-model="rolloutNotes" class="k-input" rows="2" placeholder="Remove control modal components and clean up feature flag checks." />
              </div>
              <div class="xp-row-actions">
                <span class="xp-pill">State: Draft (safe)</span>
                <button type="button" class="k-btn k-btn--primary" :disabled="creatingWorkItem" @click="handleCreateWorkItem">
                  <Workflow :size="14" />
                  {{ creatingWorkItem ? 'Creating…' : 'Create Rollout WorkItem → Factory' }}
                </button>
              </div>
            </div>

            <div v-if="workItemResult" class="xp-form-stack">
              <div class="xp-notice" :class="workItemResult.created ? 'xp-notice--success' : 'xp-notice--warning'">
                <CheckCircle2 v-if="workItemResult.created" :size="15" />
                <AlertTriangle v-else :size="15" />
                <span>{{ workItemResult.message }}</span>
              </div>

              <div v-if="workItemResult.schemaLag || (!workItemResult.created && workItemResult.payloadYAML)" class="xp-well">
                <p v-if="workItemResult.remediation" class="xp-card-desc">
                  {{ workItemResult.remediation }}
                </p>
                <div class="xp-card-header">
                  <div class="xp-seg-group" role="tablist" aria-label="Draft WorkItem payload format">
                    <button
                      type="button"
                      role="tab"
                      class="xp-seg-btn"
                      :class="{ 'is-active': workItemPayloadMode === 'yaml' }"
                      :aria-selected="workItemPayloadMode === 'yaml'"
                      @click="workItemPayloadMode = 'yaml'"
                    >
                      YAML (Draft)
                    </button>
                    <button
                      type="button"
                      role="tab"
                      class="xp-seg-btn"
                      :class="{ 'is-active': workItemPayloadMode === 'json' }"
                      :aria-selected="workItemPayloadMode === 'json'"
                      @click="workItemPayloadMode = 'json'"
                    >
                      JSON (Draft)
                    </button>
                  </div>
                  <button
                    type="button"
                    class="k-btn k-btn--ghost"
                    @click="copyText(workItemPayloadMode === 'yaml' ? (workItemResult.payloadYAML || '') : (workItemResult.payloadJSON || ''), workItemPayloadMode === 'yaml' ? 'Draft YAML' : 'Draft JSON')"
                  >
                    <Copy :size="13" />
                    Copy {{ workItemPayloadMode.toUpperCase() }}
                  </button>
                </div>
                <pre class="xp-sql-block" style="max-height: 420px;"><code>{{ workItemPayloadMode === 'yaml' ? workItemResult.payloadYAML : workItemResult.payloadJSON }}</code></pre>
              </div>
            </div>
          </div>
        </section>
      </template>
    </div>

    <!-- Collapsible Experiment Analyst Slide-Over Drawer -->
    <div v-if="drawerOpen" class="xp-drawer-backdrop" @click="drawerOpen = false" />
    <AnalystDrawer
      v-if="drawerOpen"
      :ctx="ctx"
      :experiment="exp"
      :results="results"
      :agents-available="!!agentsInteg?.available"
      @close="drawerOpen = false"
    />
  </div>

  <ModalDialog v-model:open="concludeOpen" title="Conclude Experiment" description="Record the final decision and lock this experiment." size="sm">
    <div class="xp-app xp-modal-body">
    <form class="xp-form-stack" @submit.prevent="submitConclude">
      <div class="xp-field">
        <label class="xp-label">Winning variant</label>
        <FormSelect v-model="winningVariant" :options="winnerOptions" />
      </div>
      <div class="xp-field">
        <label class="xp-label" for="conc-notes">Conclusion notes</label>
        <textarea id="conc-notes" v-model="conclusionNotes" class="k-input" rows="3" placeholder="Shipped globally after confirming lift and guardrails." />
      </div>
      <div class="xp-row-actions">
        <button type="button" class="k-btn k-btn--ghost" @click="concludeOpen = false">Cancel</button>
        <button type="submit" class="k-btn k-btn--primary" :disabled="busyAction">
          {{ busyAction ? 'Saving…' : 'Conclude Experiment' }}
        </button>
      </div>
    </form>
    </div>
  </ModalDialog>

  <ModalDialog
    v-model:open="rebalanceOpen"
    title="Rebalance Traffic Split"
    description="Adjust relative traffic weights across experiment arms (must sum to 100%)."
    size="md"
  >
    <div class="xp-app xp-modal-body">
      <form class="xp-form-stack" @submit.prevent="submitRebalance">
        <!-- Explicit Amber SRM Warning Banner -->
        <div class="xp-notice xp-notice--warning" role="alert">
          <ShieldAlert :size="16" />
          <span>
            <strong>SRM Warning — Mid-Experiment Weight Change:</strong>
            Chi-square Sample Ratio Mismatch checks compare <em>cumulative</em> historical exposures against the latest configured weights. Changing splits after exposures have been recorded will likely trigger an SRM alert and introduce Simpson's paradox bias if conversion rates vary over time.
          </span>
        </div>

        <!-- Visual Split Preview Bar -->
        <div class="xp-split-bar" aria-label="Traffic split preview">
          <div
            v-for="(v, idx) in rebalanceVariants"
            :key="v.key"
            class="xp-split-seg"
            :class="v.isControl ? 'is-control' : `is-arm-${idx % 3}`"
            :style="{ width: `${Math.max(1, Number(v.weight) || 0)}%` }"
            :title="`${v.name}: ${v.weight}%`"
          />
        </div>

        <!-- Per-variant Sliders & Integer Inputs -->
        <div class="xp-form-stack">
          <div v-for="(v, idx) in rebalanceVariants" :key="v.key" class="xp-rebalance-row">
            <div class="xp-rebalance-label">
              <strong>{{ v.name }}</strong>
              <span class="xp-meta-code">
                {{ v.key }}{{ v.isControl ? ' (control)' : '' }}
                <template v-if="originalWeightOf(v.key) !== undefined && originalWeightOf(v.key) !== v.weight">
                  · {{ originalWeightOf(v.key) }}% → {{ v.weight }}%
                </template>
              </span>
            </div>
            <input
              type="range"
              class="xp-range"
              min="1"
              :max="rebalanceVariants.length === 2 ? 99 : 100"
              step="1"
              :value="v.weight"
              :aria-label="`${v.name} traffic weight slider`"
              @input="onRebalanceSlider(idx, Number(($event.target as HTMLInputElement).value))"
            />
            <div class="xp-rebalance-num">
              <input
                v-model.number="v.weight"
                type="number"
                min="1"
                max="100"
                step="1"
                class="k-input xp-tabular"
                :aria-label="`${v.name} traffic weight percent`"
              />
              <span class="xp-help">%</span>
            </div>
          </div>
        </div>

        <div class="xp-card-header">
          <button type="button" class="k-btn k-btn--ghost" @click="applyRebalanceEven">
            Equal split
          </button>
          <span
            class="xp-pill xp-tabular"
            :class="rebalanceValidation.valid ? 'xp-pill--success' : 'xp-pill--danger'"
          >
            Total: {{ rebalanceValidation.total }}%
          </span>
        </div>

        <p v-if="!rebalanceValidation.valid && rebalanceValidation.error" class="xp-error" role="alert">
          {{ rebalanceValidation.error }}
        </p>

        <label v-if="needsRebalanceSrmConfirm" class="xp-confirm-check" for="rebalance-srm-confirm">
          <input
            id="rebalance-srm-confirm"
            v-model="rebalanceSrmConfirmed"
            type="checkbox"
          />
          <span>
            I understand that rebalancing weights on an active experiment can trigger SRM alerts and affect cumulative lift estimates.
          </span>
        </label>

        <p v-if="rebalanceError" class="xp-error" role="alert">{{ rebalanceError }}</p>

        <div class="xp-row-actions">
          <button type="button" class="k-btn k-btn--ghost" @click="rebalanceOpen = false">Cancel</button>
          <button
            type="submit"
            class="k-btn k-btn--primary"
            :disabled="
              savingRebalance ||
              !rebalanceValidation.valid ||
              !rebalanceHasChanges ||
              (needsRebalanceSrmConfirm && !rebalanceSrmConfirmed)
            "
          >
            {{ savingRebalance ? 'Saving…' : 'Save Traffic Split' }}
          </button>
        </div>
      </form>
    </div>
  </ModalDialog>
</template>
