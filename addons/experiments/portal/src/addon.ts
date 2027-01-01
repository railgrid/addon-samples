import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'experiments.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const experimentsResource: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'experiments' }
export const metricsResource: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'metricdefinitions' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const resultsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'results' }
export const assignEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'assign' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }
export const sampleSizeEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'sample-size' }

export const BUILD_NAME = 'experiments'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type ExperimentState = 'draft' | 'running' | 'paused' | 'concluded'
export type MetricDirection = 'higher_is_better' | 'lower_is_better'
export type MetricUnit = 'percent' | 'count' | 'ms' | 'usd'
export type MetricSourceType = 'native' | 'semantic-ai' | 'data-warehouse'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface VariantSpec {
  key: string
  name: string
  weight: number
  isControl?: boolean
}

export interface Experiment extends KubeObject {
  spec?: {
    displayName: string
    hypothesis?: string
    owner?: string
    primaryMetricRef: string
    secondaryMetricRefs?: string[]
    guardrailMetricRefs?: string[]
    repositoryRef?: string
    featureFlagKey?: string
    linkedDocumentRef?: string
    linkedWorkItemRef?: string
    tags?: string[]
    state?: ExperimentState
    hashSalt?: string
    trafficAllocationPct?: number
    variants: VariantSpec[]
    targetSampleSize?: number
    confidenceLevel?: number
    startedAt?: string
    concludedAt?: string
    winningVariant?: string
    conclusionNotes?: string
  }
  status?: {
    totalExposures?: number
    totalConversions?: number
    bestLiftPct?: string
    pValue?: string
    significant?: boolean
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface MetricDefinition extends KubeObject {
  spec?: {
    displayName: string
    eventName: string
    description?: string
    direction?: MetricDirection
    unit?: MetricUnit
    minimumDetectableEffectPct?: number
    tags?: string[]
    sourceType?: MetricSourceType
    semanticModelRef?: string
    semanticDataset?: string
    semanticMetric?: string
    warehouseTableRef?: string
    sqlTemplate?: string
  }
  status?: {
    experimentCount?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface ExperimentSummary {
  name: string
  displayName: string
  hypothesis?: string
  state: ExperimentState
  owner: string
  primaryMetricRef: string
  guardrailCount?: number
  repositoryRef?: string
  featureFlagKey?: string
  linkedDocumentRef?: string
  linkedWorkItemRef?: string
  tags?: string[]
  trafficAllocationPct: number
  targetSampleSize?: number
  totalExposures: number
  totalConversions: number
  bestLiftPct: string
  bestLiftValue?: number
  bestCiLower?: number
  bestCiUpper?: number
  bestPower?: number
  pValue: string
  significant: boolean
  sampleRatioMismatch: boolean
  srmWarning?: boolean
  srmPValue?: number
  winningVariant?: string
}

export interface WorkspaceOverview {
  runningExperiments: number
  concludedWinners: number
  totalExperiments: number
  totalExposures: number
  totalConversions: number
  significantResults: number
  srmAlerts: number
  metricCount: number
  experiments: ExperimentSummary[]
}

export interface VariantComparison {
  controlExposures: number
  controlConversions: number
  treatExposures: number
  treatConversions: number
  controlRate: number
  treatRate: number
  controlRatePct: number
  treatRatePct: number
  absoluteLift: number
  absoluteLiftPct: number
  relativeLiftPct: number
  zScore: number
  pValue: number
  ciLow: number
  ciHigh: number
  ciLowPct: number
  ciHighPct: number
  relativeCiLowPct: number
  relativeCiHighPct: number
  ciLower?: number
  ciUpper?: number
  observedPower?: number
  confidenceLevel: number
  significant: boolean
  sampleRatioMismatch: boolean
  srmPValue: number
}

export interface VariantResult {
  key: string
  name: string
  weight: number
  expectedSharePct: number
  observedSharePct: number
  isControl: boolean
  exposures: number
  conversions: number
  valueSum: number
  conversionRate: number
  conversionRatePct: number
  comparison?: VariantComparison
  sampleRatioMismatch: boolean
}

export interface DailyPoint {
  day: string
  variantKey: string
  exposures: number
  conversions: number
  conversionRatePct: number
}

export interface CumulativePoint {
  day: string
  variantKey: string
  cumulativeExposures: number
  cumulativeConversions: number
  cumulativeRatePct: number
  relativeLiftPct: number
  pValue: number
  ciLower: number
  ciUpper: number
}

export interface SegmentVariantStat {
  key: string
  name: string
  isControl: boolean
  exposures: number
  conversions: number
  conversionRatePct: number
  relativeLiftPct: number
  ciLower: number
  ciUpper: number
  pValue: number
  significant: boolean
}

export interface SegmentResult {
  segment: string
  totalExposures: number
  bestLiftPct: string
  bestLiftValue: number
  pValue: string
  significant: boolean
  variants: SegmentVariantStat[]
}

export interface MetricVariantPulse {
  variantKey: string
  variantName: string
  exposures: number
  conversions: number
  controlRatePct: number
  treatRatePct: number
  relativeLiftPct: number
  absoluteLiftPct: number
  ciLower: number
  ciUpper: number
  zScore: number
  pValue: number
  observedPower: number
  significant: boolean
  outcome: 'win' | 'regression' | 'neutral'
}

export interface MetricPulseResult {
  metricRef: string
  displayName: string
  role: 'primary' | 'guardrail' | 'secondary'
  direction: MetricDirection
  unit: MetricUnit
  sourceType: MetricSourceType
  variants: MetricVariantPulse[]
}

export interface SampleSizeEstimate {
  baselineRate: number
  baselineRatePct: number
  targetRate: number
  targetRatePct: number
  mdeRelativePct: number
  mdeAbsolutePct: number
  confidenceLevel: number
  alpha: number
  power: number
  numVariants: number
  allocationPct: number
  dailyTraffic?: number
  requiredPerVariant: number
  totalRequired: number
  estimatedDays?: number
}

export interface ExperimentResults {
  experimentName: string
  displayName: string
  state: ExperimentState
  primaryMetricRef: string
  confidenceLevel: number
  trafficAllocationPct: number
  targetSampleSize: number
  totalExposures: number
  totalConversions: number
  overallRatePct: number
  bestVariantKey?: string
  bestLiftPct: string
  bestLiftValue: number
  bestCiLower?: number
  bestCiUpper?: number
  bestPower?: number
  pValue: string
  pValueFloat: number
  significant: boolean
  sampleRatioMismatch: boolean
  srmWarning?: boolean
  srmChiSquared: number
  srmPValue: number
  variants: VariantResult[]
  dailyTrend: DailyPoint[]
  cumulativeTrend?: CumulativePoint[]
  segments?: SegmentResult[]
  metricResults?: MetricPulseResult[]
  sampleSize?: SampleSizeEstimate
}

export interface AssignmentResult {
  experimentName: string
  subjectId: string
  allocationPct: number
  bucket: number
  inExperiment: boolean
  variantKey?: string
  variantName?: string
}

export interface EventInput {
  id?: string
  subjectId: string
  variantKey?: string
  eventType: 'exposure' | 'conversion'
  metricName?: string
  segment?: string
  value?: number
  occurredAt?: string
}

export interface IntegrationResource {
  name: string
  displayName?: string
  kind?: string
  subtitle?: string
  status?: string
  url?: string
  meta?: Record<string, string>
}

export interface IntegrationStatus {
  addon: string
  group: string
  available: boolean
  count: number
  secondaryCount?: number
  reason?: string
  items: IntegrationResource[]
  secondary?: IntegrationResource[]
}

export interface IntegrationsResponse {
  order: string[]
  integrations: Record<string, IntegrationStatus>
}

export interface SyncWarehouseInput {
  metricRef?: string
  semanticModelRef?: string
  semanticDataset?: string
  semanticMetric?: string
  tableRef?: string
  sqlTemplate?: string
  dryRun?: boolean
}

export interface SyncWarehouseResult {
  available: boolean
  semanticAvailable: boolean
  warehouseAvailable: boolean
  source: 'semantic-ai' | 'data-warehouse' | 'preview'
  metricRef: string
  semanticModelRef?: string
  tableRef?: string
  previewSQL: string
  compiledSQL?: string
  ingestedEvents: number
  rowCount: number
  message: string
  results?: ExperimentResults
}

export interface PublishReadoutInput {
  title?: string
  libraryName?: string
  notes?: string
}

export interface PublishReadoutResult {
  available: boolean
  documentRef?: string
  title: string
  library?: string
  markdown: string
  message: string
  experiment?: Experiment
}

export interface CreateRolloutWorkItemInput {
  pipelineRef?: string
  title?: string
  featureFlagKey?: string
  winningVariant?: string
  action?: 'rollout' | 'cleanup' | 'rollback'
  notes?: string
}

export interface CreateRolloutWorkItemResult {
  available: boolean
  created: boolean
  schemaLag?: boolean
  workItemRef?: string
  pipelineRef?: string
  state?: 'Draft'
  title?: string
  acceptanceCriteria?: string[]
  remediation?: string
  payloadYAML?: string
  payloadJSON?: string
  message: string
  experiment?: Experiment
}

export function pluralize(count: number, singular: string, plural?: string): string {
  return count === 1 ? singular : (plural ?? `${singular}s`)
}

export function formatCount(count: number): string {
  return new Intl.NumberFormat('en-US').format(count)
}

export function formatPct(pct: number, digits = 1): string {
  if (!Number.isFinite(pct)) return '0.0%'
  return `${pct.toFixed(digits)}%`
}

export function formatSignedPct(pct: number, digits = 1): string {
  if (!Number.isFinite(pct)) return '0.0%'
  return `${pct > 0 ? '+' : ''}${pct.toFixed(digits)}%`
}

export function formatPValue(p: number): string {
  if (!Number.isFinite(p)) return '1.0000'
  if (p < 0.0001) return '<0.0001'
  return p.toFixed(4)
}

export function stateLabel(state: string | undefined): string {
  switch (state) {
    case 'running':
      return 'Running'
    case 'paused':
      return 'Paused'
    case 'concluded':
      return 'Concluded'
    default:
      return 'Draft'
  }
}

export function directionLabel(direction: string | undefined): string {
  return direction === 'lower_is_better' ? 'Lower is better' : 'Higher is better'
}

export function sourceTypeLabel(source: string | undefined): string {
  switch (source) {
    case 'semantic-ai':
      return 'Semantic AI'
    case 'data-warehouse':
      return 'Data Warehouse'
    default:
      return 'Native SDK'
  }
}

// Inverse standard normal CDF (Acklam rational approximation) matching Go stats.go.
function normalQuantile(p: number): number {
  if (p <= 0) return -Infinity
  if (p >= 1) return Infinity
  if (p === 0.5) return 0
  const a1 = -3.969683028665376e1
  const a2 = 2.209460984245205e2
  const a3 = -2.759285104469687e2
  const a4 = 1.38357751867269e2
  const a5 = -3.066479806614716e1
  const a6 = 2.506628277459239
  const b1 = -5.447609879822406e1
  const b2 = 1.615858368580409e2
  const b3 = -1.556989798598866e2
  const b4 = 6.680131188771972e1
  const b5 = -1.328068155288572e1
  const c1 = -7.784894002430293e-3
  const c2 = -3.223964580411365e-1
  const c3 = -2.400758277161838
  const c4 = -2.549732539343734
  const c5 = 4.374664141464968
  const c6 = 2.938163982698783
  const d1 = 7.784695709041462e-3
  const d2 = 3.224671290700398e-1
  const d3 = 2.445134137142996
  const d4 = 3.754408661907416
  const pLow = 0.02425
  const pHigh = 1 - pLow
  if (p < pLow) {
    const q = Math.sqrt(-2 * Math.log(p))
    return (((((c1 * q + c2) * q + c3) * q + c4) * q + c5) * q + c6) / ((((d1 * q + d2) * q + d3) * q + d4) * q + 1)
  }
  if (p <= pHigh) {
    const q = p - 0.5
    const r = q * q
    return (((((a1 * r + a2) * r + a3) * r + a4) * r + a5) * r + a6) * q / (((((b1 * r + b2) * r + b3) * r + b4) * r + b5) * r + 1)
  }
  const q = Math.sqrt(-2 * Math.log(1 - p))
  return -(((((c1 * q + c2) * q + c3) * q + c4) * q + c5) * q + c6) / ((((d1 * q + d2) * q + d3) * q + d4) * q + 1)
}

export function estimateSampleSizeLocal(params: {
  baselineRatePct: number
  mdeRelativePct: number
  confidenceLevel: number
  power: number
  numVariants: number
  dailyTraffic?: number
  allocationPct?: number
}): SampleSizeEstimate {
  const p1 = Math.min(0.9999, Math.max(0.0001, params.baselineRatePct / 100))
  const mdeRel = Math.max(0.5, params.mdeRelativePct || 10)
  const conf = params.confidenceLevel > 0.5 && params.confidenceLevel < 0.9999 ? params.confidenceLevel : 0.95
  const power = params.power > 0.5 && params.power < 0.9999 ? params.power : 0.8
  const variants = Math.max(2, Math.round(params.numVariants || 2))
  const alloc = Math.min(100, Math.max(1, Math.round(params.allocationPct ?? 100)))
  const alpha = 1 - conf
  const p2 = Math.min(0.9999, p1 * (1 + mdeRel / 100))
  const diff = Math.max(1e-4, Math.abs(p2 - p1))
  const zAlpha = normalQuantile(1 - alpha / 2)
  const zBeta = normalQuantile(power)
  const pBar = (p1 + p2) / 2
  const num = zAlpha * Math.sqrt(2 * pBar * (1 - pBar)) + zBeta * Math.sqrt(p1 * (1 - p1) + p2 * (1 - p2))
  const requiredPerVariant = Math.max(1, Math.ceil((num * num) / (diff * diff)))
  const totalRequired = requiredPerVariant * variants
  const daily = params.dailyTraffic && params.dailyTraffic > 0 ? params.dailyTraffic : 0
  const eligibleDaily = daily * (alloc / 100)
  const estimatedDays = eligibleDaily > 0 ? Math.ceil(totalRequired / eligibleDaily) : undefined

  return {
    baselineRate: p1,
    baselineRatePct: p1 * 100,
    targetRate: p2,
    targetRatePct: p2 * 100,
    mdeRelativePct: mdeRel,
    mdeAbsolutePct: (p2 - p1) * 100,
    confidenceLevel: conf,
    alpha,
    power,
    numVariants: variants,
    allocationPct: alloc,
    dailyTraffic: daily || undefined,
    requiredPerVariant,
    totalRequired,
    estimatedDays,
  }
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
