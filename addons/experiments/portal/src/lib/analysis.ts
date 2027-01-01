import {
  formatCount,
  formatPValue,
  formatSignedPct,
  pluralize,
  type Experiment,
  type ExperimentResults,
  type ExperimentSummary,
  type MetricDirection,
} from '../addon'

export type OverlapKind = 'featureFlagKey' | 'repositoryRef'

export interface OverlapParticipant {
  name: string
  displayName: string
  trafficAllocationPct: number
}

export interface OverlapConflict {
  id: string
  kind: OverlapKind
  value: string
  severity: 'high' | 'medium'
  experiments: OverlapParticipant[]
}

export interface OverlapDetectionResult {
  conflicts: OverlapConflict[]
  byExperiment: Record<string, OverlapConflict[]>
  affectedExperimentCount: number
}

/**
 * Detects mutual-exclusion / traffic overlap conflicts among currently
 * Running experiments that share the same featureFlagKey (high severity)
 * or repositoryRef (medium severity).
 */
export function detectExperimentOverlaps(experiments: readonly ExperimentSummary[]): OverlapDetectionResult {
  const running = experiments.filter(e => e.state === 'running')

  const flagGroups = new Map<string, { displayValue: string; items: Map<string, OverlapParticipant> }>()
  const repoGroups = new Map<string, { displayValue: string; items: Map<string, OverlapParticipant> }>()

  const addToGroup = (
    map: Map<string, { displayValue: string; items: Map<string, OverlapParticipant> }>,
    rawValue: string | undefined,
    exp: ExperimentSummary,
  ) => {
    const trimmed = (rawValue ?? '').trim()
    if (!trimmed) return
    const key = trimmed.toLowerCase()
    let entry = map.get(key)
    if (!entry) {
      entry = { displayValue: trimmed, items: new Map() }
      map.set(key, entry)
    }
    if (!entry.items.has(exp.name)) {
      entry.items.set(exp.name, {
        name: exp.name,
        displayName: exp.displayName || exp.name,
        trafficAllocationPct: exp.trafficAllocationPct || 100,
      })
    }
  }

  for (const exp of running) {
    addToGroup(flagGroups, exp.featureFlagKey, exp)
    addToGroup(repoGroups, exp.repositoryRef, exp)
  }

  const conflicts: OverlapConflict[] = []

  const collect = (
    map: Map<string, { displayValue: string; items: Map<string, OverlapParticipant> }>,
    kind: OverlapKind,
    severity: 'high' | 'medium',
  ) => {
    for (const [normKey, entry] of map.entries()) {
      if (entry.items.size < 2) continue
      const participants = [...entry.items.values()].sort((a, b) => a.name.localeCompare(b.name))
      conflicts.push({
        id: `${kind}:${normKey}`,
        kind,
        value: entry.displayValue,
        severity,
        experiments: participants,
      })
    }
  }

  collect(flagGroups, 'featureFlagKey', 'high')
  collect(repoGroups, 'repositoryRef', 'medium')

  conflicts.sort((a, b) => {
    if (a.severity !== b.severity) return a.severity === 'high' ? -1 : 1
    if (a.kind !== b.kind) return a.kind === 'featureFlagKey' ? -1 : 1
    return a.value.localeCompare(b.value)
  })

  const byExperiment: Record<string, OverlapConflict[]> = {}
  for (const conflict of conflicts) {
    for (const p of conflict.experiments) {
      if (!byExperiment[p.name]) byExperiment[p.name] = []
      byExperiment[p.name].push(conflict)
    }
  }

  return {
    conflicts,
    byExperiment,
    affectedExperimentCount: Object.keys(byExperiment).length,
  }
}

/**
 * Returns overlap conflicts involving a specific running experiment.
 */
export function conflictsForExperiment(
  experiments: readonly ExperimentSummary[],
  experimentName: string,
): OverlapConflict[] {
  if (!experimentName) return []
  return detectExperimentOverlaps(experiments).byExperiment[experimentName] ?? []
}

/**
 * Returns the peer experiments participating in a conflict excluding selfName.
 */
export function conflictPeers(conflict: OverlapConflict, selfName: string): OverlapParticipant[] {
  return conflict.experiments.filter(p => p.name !== selfName)
}

export type ShipDecisionCode =
  | 'hold_srm'
  | 'hold_guardrail'
  | 'ship_treatment'
  | 'rollback_regression'
  | 'keep_collecting'

export interface DecisionEvidenceItem {
  label: string
  value: string
  tone: 'success' | 'warning' | 'danger' | 'neutral'
}

export interface ShipDecision {
  code: ShipDecisionCode
  tone: 'danger' | 'warning' | 'success' | 'info'
  headline: string
  summary: string
  nextAction: string
  actionTab?: 'rollout' | 'debugger'
  actionLabel?: string
  evidence: DecisionEvidenceItem[]
}

/**
 * Synthesizes a Statsig-style ship/hold/rollback recommendation from SRM checks,
 * primary metric significance & optimization direction, guardrail regressions,
 * and target sample progress.
 */
export function synthesizeShipDecision(
  exp: Experiment | null,
  results: ExperimentResults | null,
  primaryDirectionOverride?: MetricDirection,
): ShipDecision {
  if (!results) {
    return {
      code: 'keep_collecting',
      tone: 'info',
      headline: 'Keep Collecting',
      summary: 'Awaiting experiment telemetry to evaluate lift, SRM health, and guardrail safety.',
      nextAction: 'Start the experiment and stream exposure & conversion events.',
      evidence: [],
    }
  }

  const srmActive =
    results.sampleRatioMismatch ||
    Boolean(results.srmWarning) ||
    (results.totalExposures >= 100 && results.srmPValue < 0.01)

  const metricResults = results.metricResults ?? []
  const primaryPulse = metricResults.find(m => m.role === 'primary')
  const direction: MetricDirection =
    primaryDirectionOverride ?? primaryPulse?.direction ?? 'higher_is_better'

  const guardrails = metricResults.filter(m => m.role !== 'primary')
  const regressedGuardrails: Array<{ metricName: string; liftPct: number; pValue: number }> = []
  for (const g of guardrails) {
    for (const v of g.variants) {
      if (v.outcome === 'regression') {
        regressedGuardrails.push({
          metricName: g.displayName || g.metricRef,
          liftPct: v.relativeLiftPct,
          pValue: v.pValue,
        })
      }
    }
  }

  // Evaluate primary win vs regression respecting metric optimization direction.
  let primaryWin = false
  let primaryRegression = false
  let winningArmKey = exp?.spec?.winningVariant || results.bestVariantKey || 'treatment'

  if (primaryPulse && primaryPulse.variants.length > 0) {
    const winArm = primaryPulse.variants.find(v => v.outcome === 'win')
    const regArm = primaryPulse.variants.find(v => v.outcome === 'regression')
    if (winArm) {
      primaryWin = true
      winningArmKey = winArm.variantKey
    } else if (regArm) {
      primaryRegression = true
    }
  } else if (results.significant && results.bestLiftValue !== 0) {
    const isDesiredDir =
      direction === 'lower_is_better' ? results.bestLiftValue < 0 : results.bestLiftValue > 0
    if (isDesiredDir) primaryWin = true
    else primaryRegression = true
  }

  const samplePct =
    results.targetSampleSize > 0
      ? Math.min(100, Math.round((results.totalExposures / results.targetSampleSize) * 100))
      : null

  const powerPct = Math.round((results.bestPower ?? 0) * 100)
  const ciText = `[${formatSignedPct(results.bestCiLower ?? 0, 1)}, ${formatSignedPct(results.bestCiUpper ?? 0, 1)}]`

  const evidence: DecisionEvidenceItem[] = [
    {
      label: 'Primary',
      value: `${results.bestLiftPct} (p=${results.pValue})`,
      tone: srmActive ? 'neutral' : primaryWin ? 'success' : primaryRegression ? 'danger' : 'neutral',
    },
    {
      label: 'SRM',
      value: srmActive ? `Alert (p=${formatPValue(results.srmPValue)})` : `Balanced (p=${formatPValue(results.srmPValue)})`,
      tone: srmActive ? 'warning' : 'success',
    },
    {
      label: 'Guardrails',
      value:
        regressedGuardrails.length > 0
          ? `${regressedGuardrails.length} regressed`
          : guardrails.length > 0
            ? `${guardrails.length} clean`
            : 'None configured',
      tone: regressedGuardrails.length > 0 ? 'danger' : guardrails.length > 0 ? 'success' : 'neutral',
    },
    {
      label: 'Sample',
      value:
        samplePct !== null
          ? `${samplePct}% (${formatCount(results.totalExposures)}/${formatCount(results.targetSampleSize)})`
          : `${formatCount(results.totalExposures)} exposures`,
      tone: samplePct !== null && samplePct >= 100 ? 'success' : 'neutral',
    },
  ]

  // 1. SRM invalidates inference regardless of observed lift.
  if (srmActive) {
    return {
      code: 'hold_srm',
      tone: 'warning',
      headline: 'Hold — SRM Detected',
      summary: `Sample Ratio Mismatch detected (χ² = ${results.srmChiSquared.toFixed(2)}, p = ${formatPValue(results.srmPValue)}). Observed variant traffic diverges from configured weights, so lift estimates cannot be trusted.`,
      nextAction: 'Audit SHA-256 bucketing, exposure triggers, and bot/client filtering before shipping.',
      actionTab: 'debugger',
      actionLabel: 'Inspect Bucketing',
      evidence,
    }
  }

  // 2. Guardrail regressions block rollout even when the primary metric wins.
  if (regressedGuardrails.length > 0) {
    const names = [...new Set(regressedGuardrails.map(g => g.metricName))].join(', ')
    const first = regressedGuardrails[0]
    return {
      code: 'hold_guardrail',
      tone: 'danger',
      headline: 'Hold — Guardrail Regressed',
      summary: `Guardrail ${pluralize(regressedGuardrails.length, 'metric')} regressed significantly (${names}: ${formatSignedPct(first.liftPct, 1)}, p = ${formatPValue(first.pValue)}). Mitigate guardrail impact before launching.`,
      nextAction: 'Investigate guardrail drivers with Experiment Analyst or queue a rollback/fix task.',
      actionTab: 'rollout',
      actionLabel: 'Code & Rollout',
      evidence,
    }
  }

  // 3. Statistically significant positive outcome on primary metric with healthy SRM & guardrails.
  if (primaryWin) {
    return {
      code: 'ship_treatment',
      tone: 'success',
      headline: 'Ship Treatment',
      summary: `Variant "${winningArmKey}" achieved a statistically significant ${results.bestLiftPct} relative lift (95% CI ${ciText}, p = ${results.pValue}, power ${powerPct}%) with balanced traffic and zero guardrail regressions.`,
      nextAction: 'Publish a Worksuite readout and queue a safe Draft Factory rollout WorkItem.',
      actionTab: 'rollout',
      actionLabel: 'Rollout & Readout',
      evidence,
    }
  }

  // 4. Statistically significant regression on primary metric.
  if (primaryRegression) {
    return {
      code: 'rollback_regression',
      tone: 'danger',
      headline: 'Rollback — Regression',
      summary: `Treatment significantly regressed the primary metric (${results.bestLiftPct}, 95% CI ${ciText}, p = ${results.pValue}). Retain the control experience.`,
      nextAction: 'Pause or conclude the experiment with control and archive the feature flag.',
      actionTab: 'rollout',
      actionLabel: 'Queue Rollback',
      evidence,
    }
  }

  // 5. Still collecting evidence.
  if (results.totalExposures === 0) {
    return {
      code: 'keep_collecting',
      tone: 'info',
      headline: 'Keep Collecting',
      summary: 'No exposures recorded yet. Start traffic ramp or test event ingestion in the Assignment Debugger.',
      nextAction: 'Verify SDK exposure tracking or sync warehouse metric SQL.',
      actionTab: 'debugger',
      actionLabel: 'Open Debugger',
      evidence,
    }
  }

  const remaining = Math.max(0, (results.targetSampleSize || 0) - results.totalExposures)
  const sampleNote =
    remaining > 0
      ? `${formatCount(remaining)} ${pluralize(remaining, 'exposure')} remaining to reach the ${formatCount(results.targetSampleSize)} target.`
      : `Target sample reached with inconclusive lift (p = ${results.pValue}, power ${powerPct}%).`

  return {
    code: 'keep_collecting',
    tone: 'info',
    headline: 'Keep Collecting',
    summary: `No statistically significant difference yet (${results.bestLiftPct}, 95% CI ${ciText}, p = ${results.pValue}). ${sampleNote}`,
    nextAction:
      remaining > 0
        ? 'Continue running until target sample size and ≥80% statistical power are reached.'
        : 'Review segment breakdowns or conclude with control if lift is below MDE.',
    evidence,
  }
}

/**
 * Guard determining whether pressing '/' should focus a view's search input
 * without hijacking typing inside form fields or modifier shortcuts.
 */
export function shouldFocusSearchOnSlash(event: {
  key: string
  ctrlKey?: boolean
  metaKey?: boolean
  altKey?: boolean
  targetTagName?: string
  targetContentEditable?: boolean
}): boolean {
  if (event.key !== '/') return false
  if (event.ctrlKey || event.metaKey || event.altKey) return false
  if (event.targetContentEditable) return false
  const tag = (event.targetTagName ?? '').toUpperCase()
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return false
  return true
}

export interface RebalanceValidationResult {
  valid: boolean
  total: number
  error?: string
}

/**
 * Validates traffic-split rebalance weights before patching Experiment spec.variants.
 * Requires >= 2 variants, finite positive whole integers (matching CRD minimum: 1),
 * and an exact total of 100%.
 */
export function validateRebalanceWeights(
  variants: readonly { key: string; name?: string; weight: number }[],
): RebalanceValidationResult {
  if (variants.length < 2) {
    return { valid: false, total: 0, error: 'At least two variants are required.' }
  }
  let total = 0
  for (const v of variants) {
    const w = v.weight
    if (typeof w !== 'number' || !Number.isFinite(w) || !Number.isInteger(w)) {
      return {
        valid: false,
        total,
        error: `Weight for "${v.name || v.key}" must be a whole number.`,
      }
    }
    if (w < 0) {
      return {
        valid: false,
        total,
        error: `Weight for "${v.name || v.key}" cannot be negative.`,
      }
    }
    if (w < 1) {
      return {
        valid: false,
        total,
        error: `Weight for "${v.name || v.key}" must be at least 1% (Kubernetes CRD requires positive weights).`,
      }
    }
    total += w
  }
  if (total !== 100) {
    return {
      valid: false,
      total,
      error: `Variant weights must sum to exactly 100% (currently ${total}%).`,
    }
  }
  return { valid: true, total }
}

/**
 * Distributes 100% traffic evenly across variants using positive whole integers.
 */
export function rebalanceWeightsEvenly<T extends { weight: number }>(variants: readonly T[]): T[] {
  const n = variants.length
  if (n === 0) return []
  const base = Math.floor(100 / n)
  let rem = 100 - base * n
  return variants.map(v => {
    const extra = rem > 0 ? 1 : 0
    if (rem > 0) rem--
    return { ...v, weight: base + extra }
  })
}

/**
 * Returns true when at least one variant's weight differs from the original spec.
 */
export function weightsChanged(
  before: readonly { key: string; weight: number }[],
  after: readonly { key: string; weight: number }[],
): boolean {
  if (before.length !== after.length) return true
  const prev = new Map(before.map(v => [v.key, v.weight]))
  return after.some(v => prev.get(v.key) !== v.weight)
}
