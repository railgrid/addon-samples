import { describe, expect, it, vi } from 'vitest'
import {
  computeEnrichedVoteARR,
  fetchCompanionIntegrations,
  matchCodePRsToRequest,
  matchExperimentsToRequest,
  matchVoterToCRM,
  publishWorksuiteDocDirect,
} from './railgridIntegrations'

const accounts = [
  { name: 'acme-corp', displayName: 'Acme Corp', domain: 'acme.dev', tier: 'enterprise', arrCents: 24000000 },
  { name: 'globex', displayName: 'Globex Systems', domain: 'globex.io', tier: 'mid-market', arrCents: 6000000 },
]
const contacts = [{ name: 'c1', accountRef: 'acme-corp', fullName: 'Devon Patel', email: 'devon@acme.dev' }]

describe('CRM & Experiment matching', () => {
  it('matches voters by contact email, domain, and normalized account name', () => {
    expect(matchVoterToCRM({ voterId: 'v1', voterEmail: 'devon@acme.dev' }, accounts, contacts)?.matchedBy).toBe('contact-email')
    expect(matchVoterToCRM({ voterId: 'v2', voterEmail: 'ops@globex.io' }, accounts, contacts)?.account.name).toBe('globex')
    expect(matchVoterToCRM({ voterId: 'v3', accountName: 'Acme Inc' }, accounts, contacts)?.account.tier).toBe('enterprise')
  })

  it('computes live CRM-enriched ARR without dropping unmatched votes', () => {
    const res = computeEnrichedVoteARR(
      [
        { requestUID: 'u1', requestName: 'r1', voterId: 'devon@acme.dev', voterEmail: 'devon@acme.dev', arrCents: 5000000, createdAt: '' },
        { requestUID: 'u1', requestName: 'r1', voterId: 'solo@tiny.co', voterEmail: 'solo@tiny.co', arrCents: 1000000, createdAt: '' },
      ],
      accounts,
      contacts,
    )
    expect(res.crmEnriched).toBe(true)
    expect(res.totalArrCents).toBe(25000000)
    expect(res.enterpriseAccounts).toHaveLength(1)
  })

  it('matches experiments and code PRs by slug and tags', () => {
    const exps = matchExperimentsToRequest(
      { name: 'saml-scim-provisioning', tags: ['sso'] },
      [
        { name: 'exp-sso-onboarding', displayName: 'SSO Onboarding Lift', state: 'running', tags: ['sso'], significant: true, bestLiftPct: '+12.4%' },
        { name: 'exp-pricing-banner', displayName: 'Pricing Banner', state: 'draft', tags: ['billing'], significant: false },
      ],
    )
    expect(exps.map(e => e.name)).toEqual(['exp-sso-onboarding'])

    const prs = matchCodePRsToRequest(
      { name: 'saml-scim-provisioning' },
      {
        order: ['code'],
        integrations: {
          code: {
            addon: 'code',
            group: 'code.railgrid.ai',
            available: true,
            count: 1,
            items: [],
            secondary: [
              { name: 'pr-1', displayName: 'Add SAML metadata parser', subtitle: 'feat/saml-sso', status: 'open' },
              { name: 'pr-2', displayName: 'Fix footer typo', subtitle: 'chore/typo', status: 'merged' },
            ],
          },
        },
      },
    )
    expect(prs.map(p => p.name)).toEqual(['pr-1'])
  })

  it('degrades companion fetches cleanly on 403/404 and handles session publish', async () => {
    const mockFetch = vi.fn().mockImplementation(async (url: string) => {
      if (url.includes('crm.samples.railgrid.ai')) return new Response('', { status: 404 })
      if (url.includes('experiments.samples.railgrid.ai')) return new Response('', { status: 403 })
      if (url.includes('create-document')) {
        return new Response(JSON.stringify({ result: { document: { name: 'prd-1', title: 'PRD: Test' } } }), { status: 200 })
      }
      return new Response('', { status: 404 })
    })
    const companions = await fetchCompanionIntegrations({ fetch: mockFetch, cluster: 'ws-test' })
    expect(companions.crm.available).toBe(false)
    expect(companions.experiments.available).toBe(false)

    const pub = await publishWorksuiteDocDirect({ fetch: mockFetch, cluster: 'ws-test' }, 'default', {
      name: 'prd-1',
      title: 'PRD: Test',
      markdown: '# Test',
    })
    expect(pub.ok).toBe(true)
    expect(pub.docName).toBe('prd-1')
    expect(mockFetch).toHaveBeenCalledWith(
      '/clusters/ws-test/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document',
      expect.objectContaining({ method: 'POST' }),
    )
  })
})
