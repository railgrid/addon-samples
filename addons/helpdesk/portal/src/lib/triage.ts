import type { InboxItem } from '../addon'

/**
 * Formats a ticket name into a compact X-axis tick label for the FRT/Resolution
 * trend chart so 7–14+ tickets stay legible at 1280px width without colliding.
 */
export function formatTrendTickLabel(ticketName: string, totalCount: number): string {
  const cleaned = ticketName.replace(/^tkt-/i, '').trim() || ticketName
  const maxLen = totalCount <= 4 ? 10 : totalCount <= 7 ? 7 : 5
  if (cleaned.length <= maxLen) return cleaned
  return `${cleaned.slice(0, Math.max(2, maxLen - 1))}…`
}

/**
 * Returns whether tick index `idx` should render a label for `totalCount` points
 * so dense series (>= 9 points) never overcrowd the X-axis.
 */
export function shouldShowTrendTick(idx: number, totalCount: number): boolean {
  if (totalCount <= 8) return true
  if (idx === 0 || idx === totalCount - 1) return true
  const step = Math.ceil(totalCount / 7)
  return idx % step === 0
}

/**
 * Returns linked engineering artifact identifiers that may still be open
 * when resolving a support ticket.
 */
export function linkedOpenIssues(
  item: Pick<InboxItem, 'factoryWorkItem' | 'plannerIssue'>,
): string[] {
  const out: string[] = []
  if (item.factoryWorkItem?.trim()) out.push(`Factory ${item.factoryWorkItem.trim()}`)
  if (item.plannerIssue?.trim()) out.push(`Planner ${item.plannerIssue.trim()}`)
  return out
}

/**
 * Summarizes which selected tickets carry linked engineering issues before
 * executing a single or bulk resolve transition.
 */
export function summarizeBulkResolveGuard(
  items: readonly Pick<InboxItem, 'name' | 'factoryWorkItem' | 'plannerIssue'>[],
): { total: number; ticketsWithLinks: number; links: string[] } {
  let ticketsWithLinks = 0
  const links: string[] = []
  for (const item of items) {
    const found = linkedOpenIssues(item)
    if (found.length > 0) {
      ticketsWithLinks++
      links.push(`${item.name} (${found.join(', ')})`)
    }
  }
  return { total: items.length, ticketsWithLinks, links }
}

/**
 * Returns other tickets submitted by the same requester email (case-insensitive),
 * excluding the currently viewed ticket. Open/pending tickets sort before
 * resolved/closed ones, ordered newest activity first.
 */
export function requesterTicketHistory(
  allItems: readonly InboxItem[],
  current: Pick<InboxItem, 'name' | 'requesterEmail'> | null | undefined,
  limit = 5,
): InboxItem[] {
  const email = (current?.requesterEmail ?? '').trim().toLowerCase()
  if (!email) return []
  const isOpen = (s: string) => s === 'open' || s === 'pending'
  return allItems
    .filter(item => item.name !== current!.name && (item.requesterEmail ?? '').trim().toLowerCase() === email)
    .sort((a, b) => {
      const aOpen = isOpen(a.status) ? 0 : 1
      const bOpen = isOpen(b.status) ? 0 : 1
      if (aOpen !== bOpen) return aOpen - bOpen
      const aTs = Date.parse(a.lastMessageAt || a.createdAt || '') || 0
      const bTs = Date.parse(b.lastMessageAt || b.createdAt || '') || 0
      if (aTs !== bTs) return bTs - aTs
      return a.name.localeCompare(b.name)
    })
    .slice(0, Math.max(1, limit))
}
