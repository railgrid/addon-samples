import { describe, expect, it } from 'vitest'
import {
  elementTag,
  formatMoney,
  healthTone,
  newAccount,
  newContact,
  newDeal,
  nextStage,
  readyStatus,
  slugify,
  type Deal,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses console-provided element tag or falls back to crm', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-crm-abc123' }))).toBe('railgrid-addon-crm-abc123')
    expect(elementTag(null)).toBe('railgrid-addon-crm')
  })
})

describe('CRM helpers', () => {
  it('formats money cleanly', () => {
    expect(formatMoney(185_000_00)).toBe('$185,000')
    expect(formatMoney(125050)).toBe('$1,250.50')
  })

  it('computes health tones', () => {
    expect(healthTone(90)).toBe('success')
    expect(healthTone(60)).toBe('warning')
    expect(healthTone(35)).toBe('danger')
  })

  it('computes next pipeline stage', () => {
    expect(nextStage('lead')).toBe('qualified')
    expect(nextStage('qualified')).toBe('proposal')
    expect(nextStage('negotiation')).toBe('closed-won')
    expect(nextStage('closed-won')).toBeNull()
    expect(nextStage('closed-lost')).toBeNull()
  })

  it('slugifies titles safely', () => {
    expect(slugify('Acme Cloud Systems, Inc.')).toBe('acme-cloud-systems-inc')
    expect(slugify('   ', 'deal')).toBe('deal')
  })

  it('computes readyStatus accurately', () => {
    const deal = (gen: number, obs: number, ready?: string): Deal => ({
      metadata: { name: 'd1', generation: gen },
      status: { observedGeneration: obs, conditions: ready ? [{ type: 'Ready', status: ready }] : [] },
    })
    expect(readyStatus(deal(2, 2, 'True'))).toBe('Ready')
    expect(readyStatus(deal(3, 2, 'True'))).toBe('Pending')
    expect(readyStatus(deal(1, 1, 'False'))).toBe('Failed')
  })

  it('builds valid CRM KRM objects', () => {
    expect(newAccount('acme', { displayName: 'Acme', tier: 'enterprise' }).apiVersion).toBe('crm.samples.railgrid.ai/v1alpha1')
    expect(newContact('maya', { accountRef: 'acme', fullName: 'Maya Patel' }).kind).toBe('Contact')
    expect(newDeal('d1', { accountRef: 'acme', displayName: 'Core', amountCents: 1000, stage: 'lead' }).kind).toBe('Deal')
  })
})
