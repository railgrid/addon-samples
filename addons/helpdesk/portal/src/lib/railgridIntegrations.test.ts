import { describe, expect, it } from 'vitest'
import type { IntegrationsResponse } from '../addon'
import { matchCRMCustomer, matchCodePRs, probeCRMDirectory, resetCRMCache } from './railgridIntegrations'

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

describe('railgridIntegrations', () => {
  it('gracefully handles absent addon-crm (404)', async () => {
    resetCRMCache()
    const crm = await probeCRMDirectory({
      cluster: 'ws-absent',
      fetch: async () => json({ message: 'not found' }, 404),
    })
    expect(crm.available).toBe(false)
    expect(matchCRMCustomer(crm, 'claire@northstar.dev').matched).toBe(false)
  })

  it('matches CRM contacts and accounts by email or domain and returns open deals', async () => {
    resetCRMCache()
    const crm = await probeCRMDirectory({
      cluster: 'ws-crm',
      fetch: async input => {
        const url = String(input)
        if (url.includes('/contacts')) {
          return json({
            items: [{
              metadata: { name: 'claire-vance' },
              spec: { fullName: 'Claire Vance', email: 'claire@northstar.dev', title: 'VP Eng', accountRef: 'northstar-labs' },
            }],
          })
        }
        if (url.includes('/accounts')) {
          return json({
            items: [{
              metadata: { name: 'northstar-labs' },
              spec: { displayName: 'Northstar Labs', domain: 'northstar.dev', tier: 'Enterprise', arr: 120000, owner: 'sam@acme.io', health: 'Healthy' },
            }],
          })
        }
        return json({
          items: [
            { metadata: { name: 'deal-exp' }, spec: { title: 'EU Expansion', accountRef: 'northstar-labs', stage: 'Proposal', amount: 45000 } },
            { metadata: { name: 'deal-won' }, spec: { title: 'Initial', accountRef: 'northstar-labs', stage: 'closed-won', amount: 120000 } },
          ],
        })
      },
    })
    expect(crm.available).toBe(true)
    const exact = matchCRMCustomer(crm, 'claire@northstar.dev')
    expect(exact.matched).toBe(true)
    expect(exact.account?.displayName).toBe('Northstar Labs')
    expect(exact.account?.arr).toBe(120000)
    expect(exact.openDeals.map(d => d.name)).toEqual(['deal-exp'])

    const domainOnly = matchCRMCustomer(crm, 'newperson@northstar.dev')
    expect(domainOnly.matched).toBe(true)
    expect(domainOnly.account?.name).toBe('northstar-labs')
  })

  it('maps live addon-crm CRD shapes (arrCents, healthScore, displayName, amountCents, openPipelineCents)', async () => {
    resetCRMCache()
    const crm = await probeCRMDirectory({
      cluster: 'ws-crm-live',
      fetch: async input => {
        const url = String(input)
        if (url.includes('/contacts')) {
          return json({
            items: [{
              metadata: { name: 'claire-vance' },
              spec: { displayName: 'Claire Vance', email: 'claire@northstar.dev', title: 'VP Eng', accountRef: 'northstar-labs' },
            }],
          })
        }
        if (url.includes('/accounts')) {
          return json({
            items: [
              {
                metadata: { name: 'northstar-labs' },
                spec: { displayName: 'Northstar Labs', domain: 'northstar.dev', tier: 'enterprise', arrCents: 18500000, healthScore: 84, owner: 'sam@acme.io' },
              },
              {
                metadata: { name: 'kestrel-cloud' },
                spec: { displayName: 'Kestrel Cloud', domain: 'kestrelcloud.com', tier: 'growth', healthScore: 62 },
                status: { openPipelineCents: 4200000 },
              },
            ],
          })
        }
        return json({
          items: [{
            metadata: { name: 'deal-eu-exp' },
            spec: { displayName: 'EU Region Expansion', accountRef: 'northstar-labs', stage: 'negotiation', amountCents: 6400000 },
          }],
        })
      },
    })
    const northstar = matchCRMCustomer(crm, 'claire@northstar.dev')
    expect(northstar.account?.arr).toBe(185000)
    expect(northstar.account?.health).toBe('84/100')
    expect(northstar.openDeals[0]?.title).toBe('EU Region Expansion')
    expect(northstar.openDeals[0]?.amount).toBe(64000)

    const kestrel = matchCRMCustomer(crm, 'ops@kestrelcloud.com')
    expect(kestrel.account?.arr).toBe(42000)
    expect(kestrel.account?.health).toBe('62/100')
  })

  it('matches Code PRs by ticket tags, name, or linked pipeline repo', () => {
    const ints: IntegrationsResponse = {
      factory: {
        available: true,
        pipelineCount: 1,
        workItemCount: 0,
        pipelines: [{ name: 'railgrid-e7uwh0', repositoryRef: 'railgrid', ready: true }],
        workItems: [],
      },
      planner: { available: false, boardCount: 0, issueCount: 0, boards: [], issues: [] },
      worksuite: { available: false, libraryCount: 0, documentCount: 0, libraries: [], documents: [] },
      code: {
        available: true,
        repositoryCount: 1,
        pullRequestCount: 2,
        repositories: [],
        pullRequests: [
          { name: 'pr-oidc', repositoryRef: 'railgrid', number: 412, title: 'Fix OIDC SameSite cookie loop', branch: 'fix/oidc-loop', phase: 'Open' },
          { name: 'pr-docs', repositoryRef: 'other', number: 12, title: 'Update readme', branch: 'docs', phase: 'Open' },
        ],
      },
      agents: { available: false, agentCount: 0, runCount: 0, agents: [] },
    }
    const matched = matchCodePRs(ints, {
      name: 'tkt-prod-oidc-loop',
      subject: 'OIDC login loop',
      tags: ['oidc', 'auth'],
      factoryPipeline: 'railgrid-e7uwh0',
    })
    expect(matched.map(p => p.name)).toEqual(['pr-oidc'])
  })
})
