import { describe, expect, it } from 'vitest'
import {
  elementTag,
  formatBps,
  formatCents,
  newCustomerAccount,
  newInvoice,
  parseMoneyToCents,
  parsePercentToBps,
  pluralize,
  slugifyName,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses console attribute when present or falls back to invoicing build name', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-invoicing-1234' }))).toBe('railgrid-addon-invoicing-1234')
    expect(elementTag(null)).toBe('railgrid-addon-invoicing')
  })
})

describe('exact integer-cents helpers', () => {
  it('formats cents without floating-point drift', () => {
    expect(formatCents(0)).toBe('$0.00')
    expect(formatCents(5)).toBe('$0.05')
    expect(formatCents(123456)).toBe('$1,234.56')
    expect(formatCents(-9950, 'EUR')).toBe('-€99.50')
    expect(formatCents(50000, 'JPY')).toBe('500.00 JPY')
  })

  it('parses decimal currency strings strictly to integer cents', () => {
    expect(parseMoneyToCents('125')).toBe(12500)
    expect(parseMoneyToCents('125.5')).toBe(12550)
    expect(parseMoneyToCents('$1,234.56')).toBe(123456)
    expect(parseMoneyToCents('0.01')).toBe(1)
    expect(parseMoneyToCents('12.345')).toBeNull()
    expect(parseMoneyToCents('-5.00')).toBeNull()
    expect(parseMoneyToCents('abc')).toBeNull()
  })

  it('parses and formats basis points', () => {
    expect(formatBps(825)).toBe('8.25%')
    expect(formatBps(0)).toBe('0.00%')
    expect(parsePercentToBps('8.25')).toBe(825)
    expect(parsePercentToBps('10')).toBe(1000)
    expect(parsePercentToBps('101')).toBeNull()
  })
})

describe('object builders and text helpers', () => {
  it('pluralizes and slugifies cleanly', () => {
    expect(pluralize(1, 'invoice')).toBe('1 invoice')
    expect(pluralize(3, 'invoice')).toBe('3 invoices')
    expect(slugifyName('INV-2026-0042!')).toBe('inv-2026-0042')
  })

  it('builds CustomerAccount and Invoice manifests', () => {
    const acct = newCustomerAccount({ displayName: 'Acme Corp', paymentTermsDays: 15, currency: 'usd' })
    expect(acct.apiVersion).toBe('invoicing.samples.railgrid.ai/v1alpha1')
    expect(acct.kind).toBe('CustomerAccount')
    expect(acct.metadata.name).toBe('acme-corp')
    expect(acct.spec?.currency).toBe('USD')

    const inv = newInvoice({ invoiceNumber: 'INV-2026-0001', customerRef: 'acme-corp', taxRateBps: 825 })
    expect(inv.kind).toBe('Invoice')
    expect(inv.metadata.name).toBe('inv-2026-0001')
    expect(inv.spec?.state).toBe('draft')
  })
})
