import type { MaintenanceWindow, ServiceComponent, StatusIncident } from '../addon'

const FORMULA_TRIGGER = /^[=+\-@\t\r\n]/
const LEADING_WS_FORMULA = /^[\s]+[=+\-@\t\r\n]/

/**
 * Escapes a single CSV cell per RFC 4180 and neutralizes spreadsheet formula
 * injection by prefixing values beginning with =, +, -, @, tab, CR, LF (or
 * leading whitespace followed by any of those characters) with a single quote.
 */
export function csvEscape(value: unknown): string {
  if (value === null || value === undefined) return ''
  let text = String(value)
  if (text.length > 0 && (FORMULA_TRIGGER.test(text) || LEADING_WS_FORMULA.test(text))) {
    text = `'${text}`
  }
  if (/[",\r\n]/.test(text)) {
    return `"${text.replace(/"/g, '""')}"`
  }
  return text
}

export function buildCSV(headers: readonly string[], rows: readonly (readonly unknown[])[]): string {
  const lines = [headers.map(csvEscape).join(',')]
  for (const row of rows) {
    lines.push(row.map(csvEscape).join(','))
  }
  return `${lines.join('\r\n')}\r\n`
}

export function buildIncidentsCSV(incidents: readonly StatusIncident[]): string {
  const headers = [
    'Name',
    'Title',
    'Impact',
    'Status',
    'Affected Components',
    'Updates',
    'Duration (m)',
    'Started At',
    'Resolved At',
    'Postmortem Summary',
    'Postmortem Doc',
    'Factory WorkItem',
  ]
  const rows = incidents.map(inc => [
    inc.metadata.name,
    inc.spec?.title ?? inc.metadata.name,
    inc.spec?.impact ?? 'minor',
    inc.spec?.status ?? 'investigating',
    (inc.spec?.affectedComponents ?? []).join('; '),
    inc.status?.updateCount ?? 0,
    inc.status?.durationMinutes ?? 0,
    inc.spec?.startedAt ?? inc.metadata.creationTimestamp ?? '',
    inc.spec?.resolvedAt ?? '',
    inc.spec?.postmortemSummary ?? '',
    inc.metadata.annotations?.['statuspage.samples.railgrid.ai/postmortem-doc'] ?? '',
    inc.metadata.annotations?.['statuspage.samples.railgrid.ai/factory-workitem'] ?? '',
  ])
  return buildCSV(headers, rows)
}

export function buildComponentsCSV(components: readonly ServiceComponent[]): string {
  const headers = [
    'Name',
    'Display Name',
    'Group',
    'Status',
    'Uptime 30d',
    'Uptime 90d',
    'Active Incidents',
    'Edge Cluster',
    'Edge Server',
    'Infra Instance',
    'Description',
  ]
  const rows = components.map(comp => [
    comp.metadata.name,
    comp.spec?.displayName ?? comp.metadata.name,
    comp.spec?.group ?? 'Core Services',
    comp.spec?.status ?? 'operational',
    comp.status?.uptime30d ?? '100.000%',
    comp.status?.uptime90d ?? '100.000%',
    comp.status?.activeIncidents ?? 0,
    comp.metadata.annotations?.['statuspage.samples.railgrid.ai/edge-cluster'] ?? '',
    comp.metadata.annotations?.['statuspage.samples.railgrid.ai/edge-server'] ?? '',
    comp.metadata.annotations?.['statuspage.samples.railgrid.ai/infra-instance'] ?? '',
    comp.spec?.description ?? '',
  ])
  return buildCSV(headers, rows)
}

export function buildMaintenancesCSV(maintenances: readonly MaintenanceWindow[]): string {
  const headers = [
    'Name',
    'Title',
    'Status',
    'Scheduled Start',
    'Scheduled End',
    'Affected Components',
    'Description',
  ]
  const rows = maintenances.map(mw => [
    mw.metadata.name,
    mw.spec?.title ?? mw.metadata.name,
    mw.spec?.status ?? 'scheduled',
    mw.spec?.scheduledStart ?? '',
    mw.spec?.scheduledEnd ?? '',
    (mw.spec?.affectedComponents ?? []).join('; '),
    mw.spec?.description ?? '',
  ])
  return buildCSV(headers, rows)
}

export function downloadTextFile(filename: string, content: string, mimeType: string): void {
  const blob = new Blob([content], { type: mimeType })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.style.display = 'none'
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export function downloadCSV(filename: string, csv: string): void {
  downloadTextFile(filename, csv, 'text/csv;charset=utf-8')
}

export function downloadMarkdown(filename: string, markdown: string): void {
  downloadTextFile(filename, markdown, 'text/markdown;charset=utf-8')
}
