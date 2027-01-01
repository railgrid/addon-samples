import { describe, expect, it } from 'vitest'
import {
  BUILD_NAME,
  GROUP,
  elementTag,
  formatCents,
  formatCompactCurrency,
  pluralize,
  renewalLabel,
  signerCountText,
  slugifyName,
  stateLabel,
  stateTone,
} from './addon'

describe('addon helpers', () => {
  it('exposes the contracts API group and default element tag', () => {
    expect(GROUP).toBe('contracts.samples.railgrid.ai')
    expect(BUILD_NAME).toBe('contracts')
    expect(elementTag(null)).toBe('railgrid-addon-contracts')
    expect(elementTag({ getAttribute: () => 'custom-contracts-el' })).toBe('custom-contracts-el')
  })

  it('formats cents, compact currencies, labels, tones, plurals, and slugs cleanly', () => {
    expect(formatCents(18500000, 'USD')).toBe('$185,000')
    expect(formatCents(125050, 'USD')).toBe('$1,250.50')
    expect(formatCompactCurrency(18500000, 'USD')).toBe('$185k')
    expect(formatCompactCurrency(9250000, 'USD')).toBe('$92.5k')
    expect(formatCompactCurrency(150000000, 'USD')).toBe('$1.5M')
    expect(stateLabel('partially_signed')).toBe('Partially signed')
    expect(stateTone('sent')).toBe('sky')
    expect(renewalLabel('urgent', 14)).toBe('Urgent (14d)')
    expect(renewalLabel('expired', -5)).toBe('Expired 5d ago')
    expect(pluralize(1, 'doc')).toBe('1 doc')
    expect(pluralize(3, 'doc')).toBe('3 docs')
    expect(signerCountText(1)).toBe('1 signer')
    expect(signerCountText(3)).toBe('3 signers')
    expect(slugifyName('Northstar Logistics MSA (2026)!')).toBe('northstar-logistics-msa-2026')
  })
})
