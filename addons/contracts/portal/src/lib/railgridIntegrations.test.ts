import { beforeEach, describe, expect, it } from 'vitest'
import type { AgreementSummary, IntegrationsResponse } from '../addon'
import {
  buildAgreementsCSV,
  escapeCSVCell,
  extractContractClauses,
  matchAgreementCRM,
  matchAgreementCodePRs,
  matchAgreementInvoicing,
  probeCRMDirectory,
  probeInvoicingDirectory,
  resetCompanionCaches,
} from './railgridIntegrations'

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

describe('railgridIntegrations', () => {
  beforeEach(() => {
    resetCompanionCaches()
  })

  it('probes companion CRM (crm.samples.railgrid.ai) and matches live ARR via spec.arrCents / 100', async () => {
    const fetch = async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/crm.samples.railgrid.ai/v1alpha1/accounts')) {
        return json({
          items: [
            {
              metadata: { name: 'northstar-logistics' },
              spec: {
                displayName: 'Northstar Logistics',
                domain: 'northstar.example',
                industry: 'Supply Chain',
                tier: 'enterprise',
                arrCents: 18500000,
                owner: 'maya.patel@company.example',
                healthScore: 91,
              },
              status: { dealCount: 2, openPipelineCents: 4500000, wonRevenueCents: 18500000 },
            },
          ],
        })
      }
      return json({
        items: [
          {
            metadata: { name: 'northstar-expansion-2026' },
            spec: {
              accountRef: 'northstar-logistics',
              displayName: 'Northstar Q4 Multi-Region Expansion',
              amountCents: 4500000,
              currency: 'USD',
              stage: 'negotiation',
              probability: 80,
              expectedCloseDate: '2027-01-31',
            },
          },
        ],
      })
    }

    const crm = await probeCRMDirectory({ fetch, cluster: 'ws-rev' })
    expect(crm.available).toBe(true)
    expect(crm.accounts).toHaveLength(1)
    expect(crm.accounts[0].arrDollars).toBe(185000)

    const match = matchAgreementCRM(crm, {
      counterparty: 'Northstar Logistics Inc.',
      counterpartyEmail: 'elena.vance@northstar.example',
      valueCents: 18500000,
    })
    expect(match).not.toBeNull()
    expect(match?.account.displayName).toBe('Northstar Logistics')
    expect(match?.liveARRDollars).toBe(185000)
    expect(match?.deals).toHaveLength(1)
    expect(match?.openPipelineCents).toBe(4500000)
    expect(match?.varianceCents).toBe(0)
  })

  it('probes companion Invoicing (invoicing.samples.railgrid.ai) and surfaces AR status', async () => {
    const fetch = async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/invoicing.samples.railgrid.ai/v1alpha1/customeraccounts')) {
        return json({
          items: [
            {
              metadata: { name: 'cust-cobalt' },
              spec: {
                displayName: 'Cobalt Cloud Systems',
                billingEmail: 'ap@cobaltcloud.example',
                paymentTermsDays: 30,
                currency: 'USD',
              },
              status: { invoiceCount: 2, openBalanceCents: 1600000, totalPaidCents: 4800000, overdueCount: 1 },
            },
          ],
        })
      }
      return json({
        items: [
          {
            metadata: { name: 'inv-2026-019' },
            spec: {
              invoiceNumber: 'INV-2026-019',
              customerRef: 'cust-cobalt',
              currency: 'USD',
              state: 'issued',
              issuedAt: '2026-11-01',
              dueAt: '2026-12-01',
            },
            status: { totalCents: 1600000, paidCents: 0, balanceDueCents: 1600000, overdue: true, daysPastDue: 28 },
          },
          {
            metadata: { name: 'inv-2026-004' },
            spec: {
              invoiceNumber: 'INV-2026-004',
              customerRef: 'cust-cobalt',
              currency: 'USD',
              state: 'paid',
              issuedAt: '2026-06-01',
              dueAt: '2026-07-01',
            },
            status: { totalCents: 4800000, paidCents: 4800000, balanceDueCents: 0, overdue: false, daysPastDue: 0 },
          },
        ],
      })
    }

    const inv = await probeInvoicingDirectory({ fetch, cluster: 'ws-fin' })
    expect(inv.available).toBe(true)
    const match = matchAgreementInvoicing(inv, {
      counterparty: 'Cobalt Cloud Systems',
      counterpartyEmail: 'dpo@cobaltcloud.example',
    })
    expect(match?.arStatus).toBe('overdue')
    expect(match?.overdueCount).toBe(1)
    expect(match?.openBalanceCents).toBe(1600000)
    expect(match?.totalPaidCents).toBe(4800000)
  })

  it('degrades CRM and Invoicing probes gracefully on 404/403', async () => {
    const fetch404 = async () => json({ message: 'not found' }, 404)
    const fetch403 = async () => json({ message: 'forbidden' }, 403)
    const crm = await probeCRMDirectory({ fetch: fetch404, cluster: 'ws-absent' })
    const inv = await probeInvoicingDirectory({ fetch: fetch403, cluster: 'ws-absent' })
    expect(crm.available).toBe(false)
    expect(inv.available).toBe(false)
    expect(inv.reason).toContain('not permitted')
  })

  it('matches relevant Code PRs and extracts structured contract clauses', () => {
    const integrations: IntegrationsResponse = {
      worksuite: { available: true, libraryCount: 1, documentCount: 2, libraries: [], documents: [] },
      code: {
        available: true,
        repositoryCount: 1,
        pullRequestCount: 2,
        repositories: [{ name: 'legal-clauses', owner: 'acme', repoName: 'legal-clauses' }],
        pullRequests: [
          { name: 'pr-1', title: 'Update GDPR DPA sub-processor annex', branch: 'feat/dpa', repositoryRef: 'legal-clauses', number: 12, phase: 'Open' },
          { name: 'pr-2', title: 'Bump linter config', branch: 'chore/lint', repositoryRef: 'legal-clauses', number: 13, phase: 'Open' },
        ],
      },
      agents: { available: false, agentCount: 0, runCount: 0, agents: [] },
    }
    const matched = matchAgreementCodePRs(integrations, {
      title: 'Cobalt Cloud DPA',
      counterparty: 'Cobalt Cloud Systems',
      category: 'DPA',
    })
    expect(matched[0].number).toBe(12)

    const clauses = extractContractClauses(`# MSA
## 1. Fees & Payment Terms
Net 30 invoicing.
## 2. Term & Renewal
Auto-renews 12 months.
## 3. Limitation of Liability
Capped at 12 months fees.
## 4. Security & Confidentiality
SOC 2 Type II controls.`)
    expect(clauses).toHaveLength(4)
    expect(clauses.map(c => c.riskArea)).toEqual(['payment', 'renewal', 'liability', 'security'])
  })

  it('escapes formula injection characters and RFC 4180 delimiters cleanly in CSV', () => {
    expect(escapeCSVCell('=CMD()')).toBe("'=CMD()")
    expect(escapeCSVCell('+1+1')).toBe("'+1+1")
    expect(escapeCSVCell('-2+3')).toBe("'-2+3")
    expect(escapeCSVCell('@SUM(A1)')).toBe("'@SUM(A1)")
    expect(escapeCSVCell('\tcmd')).toBe("'\tcmd")
    expect(escapeCSVCell('\rcmd')).toBe('"\'\rcmd"')
    expect(escapeCSVCell('\n=1+1')).toBe('"\'\n=1+1"')
    expect(escapeCSVCell(' \tfoo')).toBe("' \tfoo")
    expect(escapeCSVCell(' \nbar')).toBe('"\' \nbar"')
    expect(escapeCSVCell('   =HYPERLINK("x")')).toBe('"\'   =HYPERLINK(""x"")"')
    expect(escapeCSVCell('plain, "quoted"')).toBe('"plain, ""quoted"""')
    expect(escapeCSVCell(-5)).toBe('-5')
    expect(escapeCSVCell(Number.NaN)).toBe('')

    const rows: AgreementSummary[] = [
      {
        name: 'agr-1',
        uid: 'u1',
        title: '=HYPERLINK("evil")',
        counterparty: 'Acme, Inc.',
        category: 'MSA',
        valueCents: 12000000,
        currency: 'USD',
        state: 'signed',
        autoRenew: true,
        renewalNoticeDays: 60,
        signerCount: 2,
        signedCount: 2,
        chainValid: true,
        chainHeadHash: 'abc123',
        renewalRisk: 'upcoming',
        daysUntilExpiry: 45,
      },
    ]
    const csv = buildAgreementsCSV(rows)
    expect(csv).toContain('"\'=HYPERLINK(""evil"")"')
    expect(csv).toContain('"Acme, Inc."')
    expect(csv.endsWith('\r\n')).toBe(true)
  })
})
