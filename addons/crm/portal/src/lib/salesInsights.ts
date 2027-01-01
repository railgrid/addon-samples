import type { Contact, DealCard } from '../addon'

export interface OwnerLeaderboardRow {
  owner: string
  dealCount: number
  openCount: number
  wonCount: number
  lostCount: number
  openCents: number
  weightedCents: number
  wonCents: number
  winRate: number
  scoreCents: number
}

export function computeOwnerLeaderboard(deals: readonly DealCard[]): OwnerLeaderboardRow[] {
  const map = new Map<string, OwnerLeaderboardRow>()

  for (const deal of deals) {
    const owner = (deal.owner || '').trim() || 'Unassigned'
    let row = map.get(owner)
    if (!row) {
      row = {
        owner,
        dealCount: 0,
        openCount: 0,
        wonCount: 0,
        lostCount: 0,
        openCents: 0,
        weightedCents: 0,
        wonCents: 0,
        winRate: 0,
        scoreCents: 0,
      }
      map.set(owner, row)
    }
    row.dealCount += 1
    if (deal.stage === 'closed-won') {
      row.wonCount += 1
      row.wonCents += deal.amountCents
    } else if (deal.stage === 'closed-lost') {
      row.lostCount += 1
    } else {
      row.openCount += 1
      row.openCents += deal.amountCents
      row.weightedCents += deal.weightedCents
    }
  }

  const rows = Array.from(map.values())
  for (const row of rows) {
    const closed = row.wonCount + row.lostCount
    row.winRate = closed > 0 ? Math.round((row.wonCount / closed) * 1000) / 10 : 0
    row.scoreCents = row.weightedCents + row.wonCents
  }

  rows.sort((a, b) => {
    if (b.scoreCents !== a.scoreCents) return b.scoreCents - a.scoreCents
    if (b.openCents !== a.openCents) return b.openCents - a.openCents
    return a.owner.localeCompare(b.owner)
  })
  return rows
}

export interface DuplicateContactMatch {
  name: string
  fullName: string
  email: string
  accountRef: string
  accountLabel: string
}

export function findDuplicateContactByEmail(
  contacts: readonly Contact[],
  email: string | undefined,
): DuplicateContactMatch | null {
  const target = (email || '').trim().toLowerCase()
  if (!target || !target.includes('@')) return null
  for (const c of contacts) {
    const existing = (c.spec?.email || '').trim().toLowerCase()
    if (existing && existing === target) {
      return {
        name: c.metadata.name,
        fullName: c.spec?.fullName || c.metadata.name,
        email: c.spec?.email || target,
        accountRef: c.spec?.accountRef || '',
        accountLabel: c.status?.accountDisplayName || c.spec?.accountRef || 'another account',
      }
    }
  }
  return null
}
