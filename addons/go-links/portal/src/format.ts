export function pluralize(count: number, singular: string, plural?: string): string {
  const word = count === 1 ? singular : (plural ?? `${singular}s`)
  return `${count.toLocaleString()} ${word}`
}

export function formatCount(count: number): string {
  if (count >= 1_000_000) return `${(count / 1_000_000).toFixed(1).replace(/\.0$/, '')}M`
  if (count >= 10_000) return `${(count / 1_000).toFixed(1).replace(/\.0$/, '')}k`
  return count.toLocaleString()
}

export function truncateUrl(raw: string, maxLen = 46): string {
  const clean = raw.replace(/^https?:\/\//i, '').replace(/\/$/, '')
  if (clean.length <= maxLen) return clean
  return `${clean.slice(0, maxLen - 1)}…`
}

export function formatDateTime(iso?: string): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  })
}

export function formatShortDate(dateStr: string): string {
  const parts = dateStr.split('-')
  if (parts.length !== 3) return dateStr
  const monthNames = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
  const m = Number(parts[1]) - 1
  const d = Number(parts[2])
  if (m < 0 || m > 11 || Number.isNaN(d)) return dateStr
  return `${monthNames[m]} ${d}`
}

export function formatRelativeTime(iso?: string, now: number = Date.now()): string {
  if (!iso) return 'Never'
  const ts = Date.parse(iso)
  if (Number.isNaN(ts)) return '—'
  const diffSec = Math.round((now - ts) / 1000)
  if (diffSec < 45) return 'Just now'
  const diffMin = Math.round(diffSec / 60)
  if (diffMin < 60) return `${diffMin}m ago`
  const diffHr = Math.round(diffMin / 60)
  if (diffHr < 24) return `${diffHr}h ago`
  const diffDay = Math.round(diffHr / 24)
  if (diffDay < 30) return `${diffDay}d ago`
  return formatShortDate(iso.slice(0, 10))
}

export function parseTags(raw: string): string[] {
  return [...new Set(raw.split(',').map(t => t.trim().toLowerCase()).filter(Boolean))].slice(0, 20)
}
