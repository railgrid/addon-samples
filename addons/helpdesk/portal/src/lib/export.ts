import type { InboxItem, Metrics } from '../addon'

const FORMULA_PREFIX = /^[=+\-@\t\r]/

/**
 * Escapes a single CSV cell per RFC 4180 and neutralizes spreadsheet formula
 * injection by prefixing values starting with =, +, -, @, tab, or CR with `'`.
 */
export function csvEscape(value: unknown): string {
  if (value === null || value === undefined) return ''
  let text = String(value)
  if (text.length > 0 && FORMULA_PREFIX.test(text)) {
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

export function buildInboxCSV(items: readonly InboxItem[]): string {
  const headers = [
    'Name',
    'Subject',
    'Queue',
    'Status',
    'Priority',
    'Requester Name',
    'Requester Email',
    'Assignee',
    'SLA Breached',
    'First Response Due',
    'First Response At',
    'Resolution Due',
    'Resolved At',
    'Messages',
    'CSAT',
    'Tags',
    'Factory WorkItem',
    'Worksuite Doc',
    'Planner Issue',
    'Created At',
  ]
  const rows = items.map(t => [
    t.name,
    t.subject,
    t.queueRef,
    t.status,
    t.priority,
    t.requesterName ?? '',
    t.requesterEmail,
    t.assignee ?? '',
    t.slaBreached ? 'yes' : 'no',
    t.firstResponseDueAt ?? '',
    t.firstResponseAt ?? '',
    t.resolutionDueAt ?? '',
    t.resolvedAt ?? '',
    t.messageCount,
    t.csatRating ?? '',
    (t.tags ?? []).join('; '),
    t.factoryWorkItem ?? '',
    t.worksuiteDoc ?? '',
    t.plannerIssue ?? '',
    t.createdAt,
  ])
  return buildCSV(headers, rows)
}

export function buildMetricsCSV(metrics: Metrics): string {
  const headers = ['Section', 'Metric / Queue', 'Total', 'Open', 'Breached', 'Rate / Avg', 'Rated Count']
  const compliance = metrics.totalTickets > 0 ? Math.max(0, 100 - metrics.slaBreachRate).toFixed(1) : '100.0'
  const rows: unknown[][] = [
    ['Summary', 'Total Tickets', metrics.totalTickets, metrics.openTickets, metrics.breachedTickets, `${compliance}% compliant`, metrics.ratedTickets],
    ['Summary', 'Pending Tickets', metrics.pendingTickets, '', '', '', ''],
    ['Summary', 'Resolved Tickets', metrics.resolvedTickets, '', '', '', ''],
    ['Summary', 'Closed Tickets', metrics.closedTickets, '', '', '', ''],
    ['Summary', 'Avg First Response (s)', '', '', '', metrics.avgFirstResponseSeconds, ''],
    ['Summary', 'Avg Resolution (s)', '', '', '', metrics.avgResolutionSeconds, ''],
    ['Summary', 'Avg CSAT (1-5)', '', '', '', metrics.avgCSAT.toFixed(2), metrics.ratedTickets],
  ]
  for (const q of metrics.byQueue ?? []) {
    const qCompliance = q.totalCount > 0 ? Math.round(((q.totalCount - q.breachedCount) / q.totalCount) * 100) : 100
    rows.push([
      'Queue',
      q.displayName ? `${q.displayName} (${q.queueName})` : q.queueName,
      q.totalCount,
      q.openCount,
      q.breachedCount,
      `${qCompliance}% compliant / CSAT ${q.ratedCount > 0 ? q.avgCSAT.toFixed(2) : 'n/a'}`,
      q.ratedCount,
    ])
  }
  return buildCSV(headers, rows)
}

export function downloadCSV(filename: string, csv: string): void {
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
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

export interface DraftWorkItemPayload {
  apiVersion: 'factory.providers.railgrid.ai/v1alpha1'
  kind: 'WorkItem'
  metadata: {
    name: string
    annotations: Record<string, string>
  }
  spec: {
    pipelineRef: string
    title: string
    description: string
    state: 'Draft'
    acceptanceCriteria?: string[]
    source: {
      kind: 'helpdesk'
      issueKey: string
    }
  }
}

export function buildDraftWorkItemPayload(
  ticket: Pick<InboxItem, 'name' | 'subject' | 'description' | 'requesterEmail' | 'queueRef' | 'priority'>,
  opts: { pipelineRef?: string; title?: string; reproductionSteps?: string; acceptanceCriteria?: string[] },
): DraftWorkItemPayload {
  const pipeline = opts.pipelineRef?.trim() || 'railgrid-e7uwh0'
  const title = opts.title?.trim() || `[${ticket.name}] ${ticket.subject}`.slice(0, 180)
  const slug = `hd-wi-${ticket.name}`.toLowerCase().replace(/[^a-z0-9-]+/g, '-').slice(0, 56).replace(/-+$/, '')
  const lines = [
    `Escalated from Helpdesk Ticket \`${ticket.name}\` (${ticket.queueRef}, priority: ${ticket.priority}).`,
    `Requester: ${ticket.requesterEmail}`,
    '',
    opts.reproductionSteps?.trim() || ticket.description?.trim() || ticket.subject,
  ]
  return {
    apiVersion: 'factory.providers.railgrid.ai/v1alpha1',
    kind: 'WorkItem',
    metadata: {
      name: slug,
      annotations: {
        'helpdesk.samples.railgrid.ai/ticket': ticket.name,
      },
    },
    spec: {
      pipelineRef: pipeline,
      title,
      description: lines.join('\n'),
      // SAFETY: Always emit Draft — never Active.
      state: 'Draft',
      ...(opts.acceptanceCriteria?.length ? { acceptanceCriteria: opts.acceptanceCriteria } : {}),
      source: {
        kind: 'helpdesk',
        issueKey: ticket.name,
      },
    },
  }
}

export function draftWorkItemToYAML(payload: DraftWorkItemPayload): string {
  const indentBlock = (text: string, spaces: number) =>
    text.split('\n').map(line => `${' '.repeat(spaces)}${line}`).join('\n')
  const lines = [
    `apiVersion: ${payload.apiVersion}`,
    `kind: ${payload.kind}`,
    'metadata:',
    `  name: ${payload.metadata.name}`,
    '  annotations:',
    ...Object.entries(payload.metadata.annotations).map(([k, v]) => `    ${k}: ${JSON.stringify(v)}`),
    'spec:',
    `  pipelineRef: ${JSON.stringify(payload.spec.pipelineRef)}`,
    `  title: ${JSON.stringify(payload.spec.title)}`,
    '  state: "Draft"',
    '  description: |',
    indentBlock(payload.spec.description, 4),
  ]
  if (payload.spec.acceptanceCriteria?.length) {
    lines.push('  acceptanceCriteria:')
    for (const c of payload.spec.acceptanceCriteria) {
      lines.push(`    - ${JSON.stringify(c)}`)
    }
  }
  lines.push(
    '  source:',
    '    kind: "helpdesk"',
    `    issueKey: ${JSON.stringify(payload.spec.source.issueKey)}`,
  )
  return `${lines.join('\n')}\n`
}
