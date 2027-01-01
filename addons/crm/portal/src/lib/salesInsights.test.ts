import { describe, expect, it } from 'vitest'
import type { Contact, DealCard } from '../addon'
import { computeOwnerLeaderboard, findDuplicateContactByEmail } from './salesInsights'

function makeDeal(overrides: Partial<DealCard>): DealCard {
  return {
    name: 'deal',
    uid: 'u',
    displayName: 'Deal',
    accountRef: 'acct',
    amountCents: 100_000_00,
    currency: 'USD',
    stage: 'proposal',
    probability: 50,
    weightedCents: 50_000_00,
    daysInStage: 4,
    activityCount: 1,
    ...overrides,
  }
}

describe('computeOwnerLeaderboard', () => {
  it('aggregates open, weighted, won ARR, deal count, and win rate per owner sorted by impact', () => {
    const deals: DealCard[] = [
      makeDeal({ name: 'd1', owner: 'Elena Vance', stage: 'closed-won', amountCents: 240_000_00, weightedCents: 240_000_00, probability: 100 }),
      makeDeal({ name: 'd2', owner: 'Elena Vance', stage: 'negotiation', amountCents: 185_000_00, weightedCents: 138_750_00, probability: 75 }),
      makeDeal({ name: 'd3', owner: 'Marcus Chen', stage: 'proposal', amountCents: 140_000_00, weightedCents: 77_000_00, probability: 55 }),
      makeDeal({ name: 'd4', owner: 'Marcus Chen', stage: 'closed-lost', amountCents: 45_000_00, weightedCents: 0, probability: 0 }),
      makeDeal({ name: 'd5', owner: '', stage: 'lead', amountCents: 20_000_00, weightedCents: 2_000_00, probability: 10 }),
    ]

    const board = computeOwnerLeaderboard(deals)
    expect(board.map(r => r.owner)).toEqual(['Elena Vance', 'Marcus Chen', 'Unassigned'])

    expect(board[0].dealCount).toBe(2)
    expect(board[0].openCents).toBe(185_000_00)
    expect(board[0].weightedCents).toBe(138_750_00)
    expect(board[0].wonCents).toBe(240_000_00)
    expect(board[0].winRate).toBe(100)

    expect(board[1].dealCount).toBe(2)
    expect(board[1].openCents).toBe(140_000_00)
    expect(board[1].weightedCents).toBe(77_000_00)
    expect(board[1].wonCents).toBe(0)
    expect(board[1].winRate).toBe(0)

    expect(board[2].dealCount).toBe(1)
    expect(board[2].openCount).toBe(1)
  })

  it('returns empty array when no deals exist', () => {
    expect(computeOwnerLeaderboard([])).toEqual([])
  })
})

describe('findDuplicateContactByEmail', () => {
  const contacts: Contact[] = [
    {
      metadata: { name: 'maya-patel' },
      spec: { accountRef: 'acme-cloud', fullName: 'Maya Patel', email: 'Maya.Patel@AcmeCloud.io' },
      status: { accountDisplayName: 'Acme Cloud Systems' },
    },
  ]

  it('detects case-insensitive trimmed duplicate emails', () => {
    const match = findDuplicateContactByEmail(contacts, '  maya.patel@acmecloud.io ')
    expect(match).toEqual({
      name: 'maya-patel',
      fullName: 'Maya Patel',
      email: 'Maya.Patel@AcmeCloud.io',
      accountRef: 'acme-cloud',
      accountLabel: 'Acme Cloud Systems',
    })
  })

  it('returns null for unique, blank, or non-email values', () => {
    expect(findDuplicateContactByEmail(contacts, 'other@acmecloud.io')).toBeNull()
    expect(findDuplicateContactByEmail(contacts, '   ')).toBeNull()
    expect(findDuplicateContactByEmail(contacts, 'not-an-email')).toBeNull()
  })
})
