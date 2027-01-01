import type { RequestSummary } from '../addon'

const FORMULA_PREFIX = /^[\s]*[=+\-@\t\r\n]/

/**
 * Escapes a single CSV cell per RFC 4180 while defending against spreadsheet
 * formula injection (=, +, -, @, \t, \r, \n — including after leading whitespace).
 */
export function escapeCSVCell(value: unknown): string {
  if (value === null || value === undefined) return ''
  let text = typeof value === 'number'
    ? (Number.isFinite(value) ? String(value) : '')
    : String(value)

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

export interface LeaderboardCSVEnrichment {
  liveScore?: string
  liveArrCents?: number
  enterpriseCount?: number
  linkedExperiments?: number
}

export function buildLeaderboardCSV(
  items: RequestSummary[],
  enrichment?: Record<string, LeaderboardCSVEnrichment>,
): string {
  const lines: string[] = [
    csvRow([
      'Name',
      'Title',
      'Board',
      'Status',
      'Category',
      'Target Quarter',
      'Votes',
      'Comments',
      'ARR Impact (USD)',
      'Priority Score',
      'Enterprise Voters',
      'Linked Experiments',
      'Tags',
      'Author',
      'Created At',
    ]),
  ]

  for (const item of items) {
    const extra = enrichment?.[item.name]
    const arrCents = extra?.liveArrCents ?? item.impactARRCents
    lines.push(
      csvRow([
        item.name,
        item.title,
        item.boardRef,
        item.status,
        item.category || 'general',
        item.targetQuarter || '',
        item.voteCount,
        item.commentCount,
        Math.round((arrCents || 0) / 100),
        extra?.liveScore ?? item.priorityScore,
        extra?.enterpriseCount ?? 0,
        extra?.linkedExperiments ?? 0,
        (item.tags ?? []).join('; '),
        item.authorName || item.authorEmail || '',
        item.createdAt || '',
      ]),
    )
  }

  return `${lines.join('\r\n')}\r\n`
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
