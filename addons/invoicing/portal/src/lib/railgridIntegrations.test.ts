import { beforeEach, describe, expect, it } from 'vitest'
import {
  csvEscapeCell,
  formatArrDollars,
  matchCustomerAgreements,
  matchCustomerToCRM,
  probeCRM,
  probeContracts,
  publishWorksuiteDocWithUserSession,
  resetIntegrationCache,
} from './railgridIntegrations'

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

describe('railgridIntegrations CRM & Contracts matching', () => {
  beforeEach(() => resetIntegrationCache())

  it('matches customer accounts to live CRM Accounts and ARR (arrCents / 100)', async () => {
    const fetch = async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.endsWith('/crm.samples.railgrid.ai/v1alpha1/accounts')) {
        return json({
          items: [
            {
              metadata: { name: 'northwind' },
              spec: { displayName: 'Northwind Industrial', domain: 'northwind-supply.example', tier: 'enterprise', arrCents: 18500000, healthScore: 92 },
            },
          ],
        })
      }
      if (url.endsWith('/contacts')) return json({ items: [{ metadata: { name: 'c1' }, spec: { accountRef: 'northwind', fullName: 'Jane Doe', email: 'ap@northwind-supply.example' } }] })
      if (url.endsWith('/deals')) return json({ items: [{ metadata: { name: 'd1' }, spec: { accountRef: 'northwind', title: 'Renewal', stage: 'negotiation', amountCents: 5000000 } }] })
      return json({ items: [] })
    }
    const crm = await probeCRM({ fetch, cluster: 'ws1' })
    expect(crm.available).toBe(true)
    const match = matchCustomerToCRM(crm, {
      name: 'northwind-supply',
      displayName: 'Northwind Industrial Supply',
      billingEmail: 'ap@northwind-supply.example',
    })
    expect(match).not.toBeNull()
    expect(match?.arrDollars).toBe(185000)
    expect(formatArrDollars(match?.account.spec?.arrCents)).toBe('$185k')
    expect(match?.openPipelineCents).toBe(5000000)
    expect(match?.contacts).toHaveLength(1)
  })

  it('matches active agreements from Contracts addon and ignores drafts/voided', async () => {
    const fetch = async () => json({
      items: [
        { metadata: { name: 'msa-1' }, spec: { title: 'Master Services Agreement', counterparty: 'Blue Harbor Foods Co.', category: 'MSA', state: 'signed', valueCents: 9600000 } },
        { metadata: { name: 'draft-1' }, spec: { title: 'Draft Addendum', counterparty: 'Blue Harbor Foods Co.', category: 'SOW', state: 'draft', valueCents: 1200000 } },
      ],
    })
    const contracts = await probeContracts({ fetch, cluster: 'ws1' })
    expect(contracts.available).toBe(true)
    const matches = matchCustomerAgreements(contracts, { displayName: 'Blue Harbor Foods Co.', billingEmail: 'invoices@blueharbor.example' })
    expect(matches).toHaveLength(1)
    expect(matches[0].metadata.name).toBe('msa-1')
  })

  it('degrades 404/403 cleanly to available=false', async () => {
    const crm = await probeCRM({ fetch: async () => json({ message: 'not found' }, 404), cluster: 'ws-absent' })
    expect(crm.available).toBe(false)
    const contracts = await probeContracts({ fetch: async () => json({ message: 'forbidden' }, 403), cluster: 'ws-absent' })
    expect(contracts.available).toBe(false)
  })

  it('publishes Worksuite doc via user session fallback and handles 403', async () => {
    const okRes = await publishWorksuiteDocWithUserSession(
      {
        cluster: 'ws1',
        fetch: async (url, init) => {
          expect(String(url)).toContain('/documentlibraries/default/create-document')
          const body = JSON.parse(String(init?.body))
          expect(body.input.title).toBe('Statement')
          return json({ result: { document: { name: 'stmt-doc-1' } } })
        },
      },
      { title: 'Statement', markdown: '# Statement' },
    )
    expect(okRes).toEqual({ ok: true, status: 200, documentRef: 'stmt-doc-1' })

    const deniedRes = await publishWorksuiteDocWithUserSession(
      {
        cluster: 'ws1',
        fetch: async () => json({ error: { message: 'forbidden' } }, 403),
      },
      { title: 'Statement', markdown: '# Statement' },
    )
    expect(deniedRes.ok).toBe(false)
    expect(deniedRes.status).toBe(403)
    expect(deniedRes.message).toBe('forbidden')
  })
})

describe('csvEscapeCell formula injection protection', () => {
  it('prefixes formula chars and leading whitespace formulas with a single quote', () => {
    expect(csvEscapeCell('=SUM(A1:A2)')).toBe("'=SUM(A1:A2)")
    expect(csvEscapeCell('+1+1')).toBe("'+1+1")
    expect(csvEscapeCell('-10')).toBe("'-10")
    expect(csvEscapeCell('@CMD')).toBe("'@CMD")
    expect(csvEscapeCell('\t=1')).toBe("'\t=1")
    expect(csvEscapeCell('  =1')).toBe("'  =1")
    expect(csvEscapeCell('Acme, "Inc."')).toBe('"Acme, ""Inc."""')
    expect(csvEscapeCell(42)).toBe('42')
  })
})
