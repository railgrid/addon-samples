import { describe, expect, it } from 'vitest'
import {
  connectionStatus,
  elementTag,
  formatCents,
  isWithinPolicyCap,
  newMockConnection,
  newRefundRequest,
  statusTone,
  type RefundRequest,
  type StripeConnection,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses the name from data-railgrid-element', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-stripe-1234' }))).toBe('railgrid-addon-stripe-1234')
  })
  it('falls back to the build name', () => {
    expect(elementTag(null)).toBe('railgrid-addon-stripe-ops')
    expect(elementTag(script({ 'data-railgrid-element': '  ' }))).toBe('railgrid-addon-stripe-ops')
  })
})

describe('connectionStatus & policy helpers', () => {
  const readyConn: StripeConnection = {
    metadata: { name: 'demo-stripe', generation: 1 },
    spec: { displayName: 'Demo', mode: 'mock', maxRefundCents: 50000 },
    status: { observedGeneration: 1, conditions: [{ type: 'Ready', status: 'True' }] },
  }

  it('computes Ready, Not Ready, Pending, and Deleting', () => {
    expect(connectionStatus(readyConn)).toBe('Ready')
    expect(connectionStatus({ ...readyConn, status: { observedGeneration: 1, conditions: [{ type: 'Ready', status: 'False' }] } })).toBe('Not Ready')
    expect(connectionStatus({ metadata: { name: 'x', generation: 2 } })).toBe('Pending')
    expect(connectionStatus({ metadata: { name: 'x', deletionTimestamp: '2026-12-28T00:00:00Z' } })).toBe('Deleting')
  })

  it('checks refund amounts against maxRefundCents', () => {
    const within: RefundRequest = { metadata: { name: 'r1' }, spec: { amountCents: 50000 } }
    const over: RefundRequest = { metadata: { name: 'r2' }, spec: { amountCents: 95000 } }
    expect(isWithinPolicyCap(within, readyConn)).toBe(true)
    expect(isWithinPolicyCap(over, readyConn)).toBe(false)
    expect(formatCents(7900, 'usd')).toBe('$79.00')
    expect(statusTone('Issued')).toBe('success')
    expect(statusTone('Over cap')).toBe('danger')
  })

  it('builds complete API objects', () => {
    expect(newMockConnection()).toEqual({
      apiVersion: 'stripeops.samples.railgrid.ai/v1alpha1',
      kind: 'StripeConnection',
      metadata: { name: 'demo-stripe' },
      spec: { displayName: 'Demo Stripe (Mock)', mode: 'mock', maxRefundCents: 50000 },
    })
    expect(
      newRefundRequest({
        name: 'rf-1',
        connectionRef: 'demo-stripe',
        chargeID: 'ch_mock_initech_001',
        customerEmail: 'initech@example.com',
        amountCents: 7900,
        reason: 'duplicate',
      }),
    ).toEqual({
      apiVersion: 'stripeops.samples.railgrid.ai/v1alpha1',
      kind: 'RefundRequest',
      metadata: { name: 'rf-1' },
      spec: {
        connectionRef: 'demo-stripe',
        chargeID: 'ch_mock_initech_001',
        customerEmail: 'initech@example.com',
        amountCents: 7900,
        reason: 'duplicate',
      },
    })
  })
})
