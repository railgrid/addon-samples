import { formatPValue, formatPct, formatSignedPct, type Experiment, type ExperimentResults } from '../addon'

const FORMULA_PREFIX = /^[\s]*[=+\-@\t\r]/

/**
 * Escapes a single CSV cell per RFC 4180 while defending against spreadsheet
 * formula injection (=, +, -, @, tab, CR — including after leading whitespace).
 */
export function escapeCSVCell(value: unknown): string {
  if (value === null || value === undefined) return ''
  let text = typeof value === 'number'
    ? (Number.isFinite(value) ? String(value) : '')
    : String(value)

  // Neutralize formula-triggering prefixes in spreadsheets (Excel, Google Sheets, Calc).
  // Pure finite negative numbers (e.g. -12.5) are safe numeric literals; any string
  // starting with =, +, -, @, \t, or \r (or negative non-number like -11.0% or -CMD)
  // is prefixed with a single quote.
  const isPureNumber = typeof value === 'number' && Number.isFinite(value)
  if (!isPureNumber && FORMULA_PREFIX.test(text)) {
    text = `'${text}`
  }

  if (/[",\r\n]/.test(text)) {
    return `"${text.replace(/"/g, '""')}"`
  }
  return text
}

function csvRow(cells: unknown[]): string {
  return cells.map(escapeCSVCell).join(',')
}

/**
 * Builds a formula-safe CSV export of experiment summary, primary & guardrail
 * pulse metrics, variant statistics, and segment breakdowns.
 */
export function buildExperimentResultsCSV(exp: Experiment | null, results: ExperimentResults): string {
  const lines: string[] = []
  const displayName = exp?.spec?.displayName || results.displayName || results.experimentName

  lines.push(csvRow(['Section', 'Name', 'Role/Key', 'Exposures', 'Conversions', 'Rate (%)', 'Rel. Lift (%)', '95% CI Lower (%)', '95% CI Upper (%)', 'p-value', 'Power (%)', 'Status']))

  // Experiment summary row
  lines.push(
    csvRow([
      'Summary',
      displayName,
      results.state,
      results.totalExposures,
      results.totalConversions,
      results.overallRatePct.toFixed(2),
      results.bestLiftPct,
      (results.bestCiLower ?? 0).toFixed(2),
      (results.bestCiUpper ?? 0).toFixed(2),
      results.pValue,
      Math.round((results.bestPower ?? 0) * 100),
      results.sampleRatioMismatch || results.srmWarning
        ? `SRM Alert (p=${formatPValue(results.srmPValue)})`
        : results.significant
          ? 'Significant'
          : 'Collecting',
    ]),
  )

  // Pulse metrics (primary + guardrails)
  for (const m of results.metricResults ?? []) {
    for (const vp of m.variants) {
      lines.push(
        csvRow([
          `Metric (${m.role})`,
          m.displayName || m.metricRef,
          vp.variantName,
          vp.exposures,
          vp.conversions,
          vp.treatRatePct.toFixed(2),
          formatSignedPct(vp.relativeLiftPct, 2),
          formatSignedPct(vp.ciLower, 2),
          formatSignedPct(vp.ciUpper, 2),
          formatPValue(vp.pValue),
          Math.round((vp.observedPower ?? 0) * 100),
          vp.outcome,
        ]),
      )
    }
  }

  // Variant stats
  for (const v of results.variants ?? []) {
    lines.push(
      csvRow([
        'Variant',
        v.name,
        v.isControl ? `${v.key} (control)` : v.key,
        v.exposures,
        v.conversions,
        v.conversionRatePct.toFixed(2),
        v.comparison ? formatSignedPct(v.comparison.relativeLiftPct, 2) : 'Baseline',
        v.comparison ? formatSignedPct(v.comparison.ciLower ?? v.comparison.relativeCiLowPct, 2) : '',
        v.comparison ? formatSignedPct(v.comparison.ciUpper ?? v.comparison.relativeCiHighPct, 2) : '',
        v.comparison ? formatPValue(v.comparison.pValue) : '',
        v.comparison ? Math.round((v.comparison.observedPower ?? 0) * 100) : '',
        v.isControl ? 'Baseline' : v.comparison?.significant ? 'Significant' : 'Inconclusive',
      ]),
    )
  }

  // Segments
  for (const seg of results.segments ?? []) {
    lines.push(
      csvRow([
        'Segment',
        seg.segment,
        'cohort',
        seg.totalExposures,
        '',
        '',
        seg.bestLiftPct,
        '',
        '',
        seg.pValue,
        '',
        seg.significant ? 'Significant' : 'Inconclusive',
      ]),
    )
  }

  return `${lines.join('\r\n')}\r\n`
}

/**
 * Compiles a crisp Statsig-style Markdown Experiment Readout directly on the
 * client for 1-click `.md` export or clipboard fallback.
 */
export function buildExperimentReadoutMarkdown(
  exp: Experiment | null,
  results: ExperimentResults,
  extraNotes?: string,
): string {
  const title = exp?.spec?.displayName || results.displayName || results.experimentName
  const srmActive = results.sampleRatioMismatch || results.srmWarning || (results.totalExposures >= 100 && results.srmPValue < 0.01)

  let verdict = 'KEEP RUNNING — COLLECTING SAMPLE'
  let reason = 'No statistically significant lift yet; continue running until target sample size and 80% power are reached.'
  if (srmActive) {
    verdict = 'HOLD — INVESTIGATE SAMPLE RATIO MISMATCH (SRM)'
    reason = `Traffic split deviated from configured weights (chi-square = ${results.srmChiSquared.toFixed(2)}, p = ${formatPValue(results.srmPValue)}).`
  } else {
    const hasGuardrailReg = (results.metricResults ?? []).some(
      m => m.role !== 'primary' && m.variants.some(vp => vp.outcome === 'regression'),
    )
    if (hasGuardrailReg) {
      verdict = 'ROLL BACK / HOLD — GUARDRAIL REGRESSION DETECTED'
      reason = 'A guardrail metric regressed significantly. Mitigate guardrail impact before launching.'
    } else if (results.significant && results.bestLiftValue > 0) {
      verdict = `SHIP TREATMENT (${results.bestVariantKey || 'treatment'})`
      reason = `Primary metric achieved ${results.bestLiftPct} relative lift (95% CI [${formatSignedPct(results.bestCiLower ?? 0, 1)}, ${formatSignedPct(results.bestCiUpper ?? 0, 1)}], p = ${results.pValue}) with no SRM or guardrail regressions.`
    } else if (results.significant && results.bestLiftValue < 0) {
      verdict = 'ROLL BACK — SIGNIFICANT NEGATIVE LIFT'
      reason = `Treatment underperformed control (${results.bestLiftPct}, p = ${results.pValue}). Retain control.`
    }
  }

  const lines: string[] = [
    `# Experiment Readout: ${title}`,
    '',
    `> **Recommendation: ${verdict}**`,
    `> ${reason}`,
    '',
    '## Summary',
    '',
    '| Field | Value |',
    '| --- | --- |',
    `| Experiment ID | \`${results.experimentName}\` |`,
    `| State | ${results.state} |`,
  ]
  if (exp?.spec?.owner) lines.push(`| Owner | ${exp.spec.owner} |`)
  lines.push(`| Primary Metric | \`${results.primaryMetricRef}\` |`)
  lines.push(`| Traffic Allocation | ${results.trafficAllocationPct}% |`)
  lines.push(`| Confidence Level | ${Math.round(results.confidenceLevel * 100)}% |`)
  lines.push(`| Exposures / Target | ${results.totalExposures} / ${results.targetSampleSize} |`)
  if (exp?.spec?.repositoryRef) lines.push(`| Linked Repository | \`${exp.spec.repositoryRef}\` |`)
  if (exp?.spec?.featureFlagKey) lines.push(`| Feature Flag Key | \`${exp.spec.featureFlagKey}\` |`)
  lines.push('')

  if (exp?.spec?.hypothesis) {
    lines.push('## Hypothesis', '', exp.spec.hypothesis, '')
  }

  lines.push(
    '## Data Quality & SRM Check',
    '',
    `- **Status:** ${srmActive ? 'SRM WARNING (p < 0.01)' : 'PASS'}`,
    `- **Chi-Squared:** \`${results.srmChiSquared.toFixed(3)}\` | **SRM p-value:** \`${formatPValue(results.srmPValue)}\``,
  )
  for (const v of results.variants ?? []) {
    lines.push(`- **${v.name} (\`${v.key}\`):** Expected ${v.expectedSharePct.toFixed(1)}% vs Observed ${v.observedSharePct.toFixed(1)}% (${v.exposures} exposures)`)
  }
  lines.push('')

  if ((results.metricResults ?? []).length > 0) {
    lines.push(
      '## Pulse Scoreboard (Primary & Guardrail Metrics)',
      '',
      '| Metric | Role | Variant | Control | Treatment | Rel. Lift | 95% CI | p-value | Power | Verdict |',
      '| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |',
    )
    for (const m of results.metricResults ?? []) {
      for (const vp of m.variants) {
        lines.push(
          `| ${m.displayName || m.metricRef} | ${m.role} | ${vp.variantName} | ${formatPct(vp.controlRatePct, 2)} | ${formatPct(vp.treatRatePct, 2)} | ${formatSignedPct(vp.relativeLiftPct, 1)} | [${formatSignedPct(vp.ciLower, 1)}, ${formatSignedPct(vp.ciUpper, 1)}] | ${formatPValue(vp.pValue)} | ${Math.round((vp.observedPower ?? 0) * 100)}% | ${vp.outcome.toUpperCase()} |`,
        )
      }
    }
    lines.push('')
  }

  if ((results.segments ?? []).length > 0) {
    lines.push(
      '## Segment Breakdown',
      '',
      '| Segment | Exposures | Best Rel. Lift | p-value | Significant |',
      '| --- | ---: | ---: | ---: | --- |',
    )
    for (const seg of results.segments ?? []) {
      lines.push(`| ${seg.segment} | ${seg.totalExposures} | ${seg.bestLiftPct} | ${seg.pValue} | ${seg.significant ? 'Yes' : 'No'} |`)
    }
    lines.push('')
  }

  const notes = (extraNotes || exp?.spec?.conclusionNotes || '').trim()
  if (notes) {
    lines.push('## Notes & Next Steps', '', notes, '')
  }

  return lines.join('\n')
}

export function downloadTextFile(filename: string, content: string, mimeType: string): void {
  const blob = new Blob([content], { type: mimeType })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
}
