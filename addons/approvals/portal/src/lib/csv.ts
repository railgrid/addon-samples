import type { Decision, InboxItem } from '../addon'
import { formatCents } from '../addon'

const FORMULA_START = /^[=+\-@\t\r\n]/
const WHITESPACE_FORMULA_START = /^\s+[=+\-@\t\r\n]/

/** Neutralizes spreadsheet formula injection triggers before RFC 4180 quoting. */
export function sanitizeCsvCell(value: unknown): string {
  const s = value === null || value === undefined ? '' : String(value)
  if (!s) return ''
  if (FORMULA_START.test(s) || WHITESPACE_FORMULA_START.test(s)) {
    return `'${s}`
  }
  return s
}

/** Formats a single RFC 4180 CSV cell with formula-injection protection. */
export function escapeCsvCell(value: unknown): string {
  const s = sanitizeCsvCell(value)
  if (/[",\r\n]/.test(s)) {
    return `"${s.replace(/"/g, '""')}"`
  }
  return s
}

export function buildCsvDocument(headers: readonly string[], rows: ReadonlyArray<ReadonlyArray<unknown>>): string {
  const lines = [headers.map(escapeCsvCell).join(',')]
  for (const row of rows) {
    lines.push(row.map(escapeCsvCell).join(','))
  }
  return `${lines.join('\r\n')}\r\n`
}

export function buildInboxCsv(items: ReadonlyArray<InboxItem>): string {
  const headers = [
    'Name',
    'Title',
    'Category',
    'Policy',
    'Requester',
    'Team',
    'Amount',
    'Currency',
    'Priority',
    'State',
    'Stage',
    'Approvals',
    'Required',
    'SLA Breached',
    'Escalated',
    'Submitted At',
    'Due At',
    'Resolved At',
  ]
  const rows = items.map(item => [
    item.name,
    item.title,
    item.category,
    item.policyDisplayName || item.policyRef,
    item.requester,
    item.team ?? '',
    item.amountCents > 0 ? formatCents(item.amountCents, item.currency) : '0.00',
    item.currency,
    item.priority,
    item.state,
    item.stageLabel || item.stageKey || '',
    item.approvalsInStage,
    item.requiredInStage,
    item.slaBreached ? 'yes' : 'no',
    item.escalated ? 'yes' : 'no',
    item.submittedAt ?? '',
    item.dueAt ?? '',
    item.resolvedAt ?? '',
  ])
  return buildCsvDocument(headers, rows)
}

export function buildAuditCsv(decisions: ReadonlyArray<Decision>): string {
  const headers = [
    'ID',
    'Request',
    'Stage',
    'Actor',
    'Decision',
    'Comment',
    'Recorded At',
  ]
  const rows = decisions.map(d => [
    d.id,
    d.requestName,
    d.stageLabel || d.stageKey,
    d.actor,
    d.decision,
    d.comment,
    d.createdAt,
  ])
  return buildCsvDocument(headers, rows)
}

export function triggerTextDownload(filename: string, content: string, mimeType = 'text/plain;charset=utf-8'): void {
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
