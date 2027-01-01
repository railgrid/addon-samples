import { describe, expect, it } from 'vitest'
import {
  elementTag,
  formatCents,
  formatSLA,
  makePolicyObject,
  makeRequestObject,
  parseApprovers,
  pluralize,
  slugifyName,
  stageProgressLabel,
} from './addon'

describe('elementTag', () => {
  const script = (attrs: Record<string, string>) => ({ getAttribute: (name: string) => attrs[name] ?? null })
  it('uses data-railgrid-element or falls back to railgrid-addon-approvals', () => {
    expect(elementTag(script({ 'data-railgrid-element': 'railgrid-addon-custom-1234' }))).toBe('railgrid-addon-custom-1234')
    expect(elementTag(null)).toBe('railgrid-addon-approvals')
  })
})

describe('helpers', () => {
  it('pluralizes counts accurately', () => {
    expect(pluralize(0, 'vote')).toBe('0 votes')
    expect(pluralize(1, 'vote')).toBe('1 vote')
    expect(pluralize(2, 'vote')).toBe('2 votes')
    expect(pluralize(1, 'policy', 'policies')).toBe('1 policy')
    expect(pluralize(3, 'policy', 'policies')).toBe('3 policies')
  })

  it('formats integer cents without float errors', () => {
    expect(formatCents(0, 'USD')).toBe('$0.00')
    expect(formatCents(4800000, 'USD')).toBe('$48,000.00')
    expect(formatCents(1999, 'EUR')).toBe('€19.99')
    expect(formatCents(15000, 'JPY')).toBe('¥15,000')
    expect(formatCents(1250, 'CAD')).toBe('12.50 CAD')
    expect(formatCents(-2599, 'USD')).toBe('-$25.99')
  })

  it('formats stage progress labels cleanly', () => {
    expect(stageProgressLabel({ state: 'pending', currentStageIndex: 1, stageCount: 3, approvalsInStage: 1, requiredInStage: 2 }))
      .toBe('Stage 2/3 · 1/2 votes')
    expect(stageProgressLabel({ state: 'pending', currentStageIndex: 0, stageCount: 2, approvalsInStage: 0, requiredInStage: 1 }))
      .toBe('Stage 1/2 · 0/1 vote')
    expect(stageProgressLabel({ state: 'approved', currentStageIndex: 2, stageCount: 3, approvalsInStage: 1, requiredInStage: 1 }))
      .toBe('Completed (3 stages)')
    expect(stageProgressLabel({ state: 'rejected', currentStageIndex: 1, stageCount: 3, approvalsInStage: 0, requiredInStage: 2 }))
      .toBe('Stopped at stage 2/3')
  })

  it('formats SLA countdown and breached state', () => {
    const now = Date.parse('2026-12-29T12:00:00Z')
    expect(formatSLA('pending', '2026-12-29T06:00:00Z', now)).toEqual({
      label: 'Breached (6h)',
      breached: true,
      tone: 'danger',
    })
    expect(formatSLA('pending', '2026-12-29T16:00:00Z', now)).toEqual({
      label: 'Due in 4h',
      breached: false,
      tone: 'warning',
    })
    expect(formatSLA('approved', '2026-12-29T06:00:00Z', now)).toEqual({
      label: 'Met',
      breached: false,
      tone: 'success',
    })
  })

  it('parses approvers and builds valid CRD envelopes', () => {
    expect(parseApprovers('alice@co.io, bob@co.io\nalice@co.io,, sec@co.io ')).toEqual([
      'alice@co.io',
      'bob@co.io',
      'sec@co.io',
    ])
    expect(slugifyName('SaaS & Vendor Procurement!')).toBe('saas-vendor-procurement')

    const pol = makePolicyObject('saas-procurement', {
      displayName: 'SaaS Procurement',
      category: 'purchase',
      slaHours: 24,
      stages: [{ key: 'mgr', label: 'Manager', approvers: ['alice@co.io'], quorum: 1 }],
    })
    expect(pol.apiVersion).toBe('approvals.samples.railgrid.ai/v1alpha1')
    expect(pol.kind).toBe('ApprovalPolicy')

    const req = makeRequestObject('datadog-renewal', {
      title: 'Datadog Renewal',
      category: 'purchase',
      policyRef: 'saas-procurement',
      requester: 'dev@co.io',
    })
    expect(req.apiVersion).toBe('approvals.samples.railgrid.ai/v1alpha1')
    expect(req.kind).toBe('ApprovalRequest')
    expect(req.spec?.currency).toBe('USD')
    expect(req.spec?.state).toBe('pending')
  })
})
