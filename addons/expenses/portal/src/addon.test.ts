import { describe, expect, it } from 'vitest'
import {
  BUILD_NAME,
  GROUP,
  elementTag,
  formatMoney,
  newExpensePolicy,
  newExpenseReport,
  parseAmountToCents,
  pluralize,
  slugifyName,
  stateLabel,
  stateTone,
} from './addon'

describe('addon helpers', () => {
  it('uses the expected API group and custom element tag', () => {
    expect(GROUP).toBe('expenses.samples.railgrid.ai')
    expect(BUILD_NAME).toBe('expenses')
    expect(elementTag(null)).toBe('railgrid-addon-expenses')
    expect(elementTag({ getAttribute: () => 'custom-expenses-tag' })).toBe('custom-expenses-tag')
  })

  it('formats integer cents without floating point drift', () => {
    expect(formatMoney(0, 'USD')).toBe('$0.00')
    expect(formatMoney(5, 'USD')).toBe('$0.05')
    expect(formatMoney(123456, 'USD')).toBe('$1,234.56')
    expect(formatMoney(8950, 'EUR')).toBe('€89.50')
    expect(formatMoney(-420, 'GBP')).toBe('-£4.20')
  })

  it('parses decimal amounts to exact integer cents', () => {
    expect(parseAmountToCents('42.50')).toBe(4250)
    expect(parseAmountToCents('$1,234.5')).toBe(123450)
    expect(parseAmountToCents('100')).toBe(10000)
    expect(parseAmountToCents('0.01')).toBe(1)
    expect(parseAmountToCents('-5.00')).toBeNull()
    expect(parseAmountToCents('12.345')).toBeNull()
    expect(parseAmountToCents('abc')).toBeNull()
  })

  it('pluralizes counts accurately', () => {
    expect(pluralize(0, 'item')).toBe('0 items')
    expect(pluralize(1, 'item')).toBe('1 item')
    expect(pluralize(2, 'item')).toBe('2 items')
    expect(pluralize(1, 'policy', 'policies')).toBe('1 policy')
    expect(pluralize(3, 'policy', 'policies')).toBe('3 policies')
  })

  it('slugifies titles and maps workflow states', () => {
    expect(slugifyName('Q4 NYC Engineering Onsite!')).toBe('q4-nyc-engineering-onsite')
    expect(stateLabel('reimbursed')).toBe('Reimbursed')
    expect(stateTone('approved')).toBe('success')
    expect(stateTone('submitted')).toBe('warning')
    expect(stateTone('rejected')).toBe('danger')
    expect(stateTone('draft')).toBe('muted')
  })

  it('constructs valid CR payloads', () => {
    const p = newExpensePolicy('travel', { displayName: 'Travel', currency: 'eur' })
    expect(p.apiVersion).toBe('expenses.samples.railgrid.ai/v1alpha1')
    expect(p.kind).toBe('ExpensePolicy')
    expect(p.spec?.currency).toBe('EUR')

    const r = newExpenseReport('trip-1', { title: 'NYC Trip', employeeEmail: 'a@b.dev' })
    expect(r.apiVersion).toBe('expenses.samples.railgrid.ai/v1alpha1')
    expect(r.kind).toBe('ExpenseReport')
    expect(r.spec?.state).toBe('draft')
    expect(r.spec?.currency).toBe('USD')
  })
})
