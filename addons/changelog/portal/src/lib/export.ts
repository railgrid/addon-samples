import type { EngagementResponse, FeedEntry, ReleaseNote } from '../addon'

const FORMULA_PREFIX = /^[\s]*[=+\-@\t\r\n]/

/**
 * Escapes a single CSV cell per RFC 4180 while defending against spreadsheet
 * formula injection (=, +, -, @, \t, \r, \n — including after leading whitespace).
 */
export function escapeCSVCell(value: unknown): string {
  if (value === null || value === undefined) return ''
  const isPureNumber = typeof value === 'number' && Number.isFinite(value)
  let text = typeof value === 'number'
    ? (isPureNumber ? String(value) : '')
    : String(value)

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

export function buildReleasesCSV(entries: FeedEntry[]): string {
  const lines: string[] = [
    csvRow([
      'Name',
      'Version',
      'Title',
      'Category',
      'State',
      'Product Area',
      'Audience',
      'Author',
      'Pinned',
      'Published At',
      'Views',
      'Reactions',
      'Engagement Rate (%)',
      'Tags',
      'Summary',
    ]),
  ]

  for (const e of entries) {
    const rate = e.viewCount > 0 && e.reactionCount > 0
      ? Math.round((e.reactionCount / e.viewCount) * 1000) / 10
      : 0
    lines.push(
      csvRow([
        e.name,
        e.version,
        e.title,
        e.category,
        e.state,
        e.areaDisplayName || e.productAreaRef,
        e.audience,
        e.author,
        e.pinned ? 'yes' : 'no',
        e.publishedAt,
        e.viewCount,
        e.reactionCount,
        rate,
        (e.tags ?? []).join('; '),
        e.summary,
      ]),
    )
  }

  return `${lines.join('\r\n')}\r\n`
}

export function buildEngagementCSV(data: EngagementResponse): string {
  const lines: string[] = [
    csvRow(['Section', 'Key / Release', 'Version', 'State', 'Views', 'Reactions', 'Engagement Rate (%)']),
  ]

  for (const pt of data.dailySeries ?? []) {
    const rate = pt.views > 0 && pt.reactions > 0 ? Math.round((pt.reactions / pt.views) * 1000) / 10 : 0
    lines.push(csvRow(['daily', pt.date, '', '', pt.views, pt.reactions, rate]))
  }

  for (const r of data.topReleases ?? []) {
    lines.push(csvRow(['top-release', r.title || r.releaseName, r.version, r.state, r.viewCount, r.reactionCount, r.engagementRate]))
  }

  return `${lines.join('\r\n')}\r\n`
}

export function buildReleaseMarkdown(
  rn: ReleaseNote,
  meta: { areaName?: string; viewCount?: number; reactionCount?: number } = {},
): string {
  const lines: string[] = []
  const version = rn.spec?.version ? `${rn.spec.version} — ` : ''
  lines.push(`# ${version}${rn.spec?.title || rn.metadata.name}`)
  lines.push('')
  lines.push(
    `> Category: \`${rn.spec?.category || 'new'}\` | State: \`${rn.spec?.state || 'draft'}\` | Audience: \`${rn.spec?.audience || 'public'}\` | Area: \`${meta.areaName || rn.spec?.productAreaRef || 'General'}\``,
  )
  lines.push('')
  if (rn.spec?.summary) {
    lines.push(rn.spec.summary)
    lines.push('')
  }
  if (rn.spec?.bodyMarkdown) {
    lines.push(rn.spec.bodyMarkdown.trim())
    lines.push('')
  }
  if (meta.viewCount !== undefined || meta.reactionCount !== undefined) {
    lines.push(`---`)
    lines.push(`Views: ${meta.viewCount ?? 0} | Reactions: ${meta.reactionCount ?? 0}`)
    lines.push('')
  }
  return lines.join('\n')
}

export function buildDigestMarkdown(entries: FeedEntry[], heading = 'Product Changelog Digest'): string {
  const lines: string[] = [`# ${heading}`, '']
  if (!entries.length) {
    lines.push('_No release notes in this digest._')
    return lines.join('\n') + '\n'
  }
  for (const e of entries) {
    const ver = e.version ? `${e.version} — ` : ''
    lines.push(`## ${ver}${e.title}`)
    lines.push(`*${e.publishedAt.slice(0, 10)} · ${e.category} · ${e.areaDisplayName || 'General'} · ${e.viewCount} views · ${e.reactionCount} reactions*`)
    lines.push('')
    if (e.summary) {
      lines.push(e.summary)
      lines.push('')
    }
    if (e.bodyMarkdown) {
      lines.push(e.bodyMarkdown.trim())
      lines.push('')
    }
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
