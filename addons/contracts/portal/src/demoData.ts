import { GROUP, VERSION, type Agreement, type ContractTemplate } from './addon'

function daysFromToday(offsetDays: number): string {
  const d = new Date()
  d.setUTCDate(d.getUTCDate() + offsetDays)
  return d.toISOString().slice(0, 10)
}

export interface DemoAgreementPlan {
  agreement: Agreement
  sendAfterCreate: boolean
  signatures: Array<{
    signerName: string
    signerEmail: string
    signerRole: string
    signatureText: string
    ipHint: string
  }>
}

export const DEMO_TEMPLATES: ContractTemplate[] = [
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ContractTemplate',
    metadata: { name: 'enterprise-msa' },
    spec: {
      displayName: 'Enterprise Master Services Agreement',
      category: 'MSA',
      defaultTermMonths: 12,
      autoRenewDefault: true,
      requiredRoles: ['Customer', 'Legal'],
      tags: ['enterprise', 'standard', 'revenue'],
      bodyMarkdown: `# Master Services Agreement

This Master Services Agreement ("**Agreement**") is entered into between **Railgrid Customer** ("Provider") and **{{counterparty}}** ("Customer").

## 1. Scope of Services
Provider will deliver cloud software, support, and uptime commitments described in applicable Order Forms.

## 2. Fees & Payment Terms
Annual subscription fees are invoiced Net 30 in the agreed currency. Late balances accrue 1.0% monthly interest after a 15-day grace period.

## 3. Term & Renewal
Unless either party provides written notice prior to the renewal notice window, this Agreement renews for successive 12-month periods.

## 4. Security & Confidentiality
Both parties agree to safeguard confidential information using industry-standard administrative and cryptographic controls.`,
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ContractTemplate',
    metadata: { name: 'mutual-nda' },
    spec: {
      displayName: 'Mutual Non-Disclosure Agreement',
      category: 'NDA',
      defaultTermMonths: 24,
      autoRenewDefault: false,
      requiredRoles: ['Counterparty', 'Legal'],
      tags: ['confidentiality', 'pre-sales'],
      bodyMarkdown: `# Mutual Non-Disclosure Agreement

This Mutual Non-Disclosure Agreement ("**NDA**") protects confidential technical, commercial, and security disclosures between the parties.

## 1. Confidential Information
Includes non-public source code, pricing, architecture diagrams, customer lists, and roadmap plans marked or reasonably understood as confidential.

## 2. Standard of Care
Each Receiving Party shall protect Disclosing Party's Confidential Information with at least the same degree of care used for its own sensitive material.

## 3. Survival
Confidentiality obligations survive for three (3) years following expiration or termination of this NDA.`,
    },
  },
]

export function buildDemoAgreements(): DemoAgreementPlan[] {
  return [
    {
      agreement: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Agreement',
        metadata: { name: 'northstar-msa-2026' },
        spec: {
          title: 'Northstar Logistics Enterprise MSA',
          templateRef: 'enterprise-msa',
          counterparty: 'Northstar Logistics Inc.',
          counterpartyEmail: 'elena.vance@northstar.example',
          owner: 'maya.patel@company.example',
          category: 'MSA',
          valueCents: 18500000,
          currency: 'USD',
          state: 'draft',
          effectiveDate: daysFromToday(-180),
          expiresAt: daysFromToday(185),
          autoRenew: true,
          renewalNoticeDays: 60,
          signers: [
            { name: 'Elena Vance', email: 'elena.vance@northstar.example', role: 'Customer' },
            { name: 'Marcus Reed', email: 'marcus.reed@company.example', role: 'Legal' },
          ],
          bodyMarkdown: `# Enterprise Master Services Agreement — Northstar Logistics

**Annual Contract Value:** $185,000.00 USD
**Effective Date:** ${daysFromToday(-180)} | **Renewal Notice:** 60 days

## Key Terms
- **Platform Tier:** Enterprise Dedicated Cluster (99.95% SLA)
- **Seats:** 250 active operators across 4 regions
- **Data Residency:** US-East & EU-Central
- **Support:** 24/7 P1 response within 15 minutes

By signing below, both signatories attest to full authority to bind their respective organizations.`,
        },
      },
      sendAfterCreate: true,
      signatures: [
        {
          signerName: 'Elena Vance',
          signerEmail: 'elena.vance@northstar.example',
          signerRole: 'Customer',
          signatureText: 'Elena Vance',
          ipHint: '198.51.100.42',
        },
        {
          signerName: 'Marcus Reed',
          signerEmail: 'marcus.reed@company.example',
          signerRole: 'Legal',
          signatureText: 'Marcus Reed, GC',
          ipHint: '203.0.113.18',
        },
      ],
    },
    {
      agreement: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Agreement',
        metadata: { name: 'cobalt-cloud-dpa' },
        spec: {
          title: 'Cobalt Cloud Data Processing Addendum',
          templateRef: 'enterprise-msa',
          counterparty: 'Cobalt Cloud Systems',
          counterpartyEmail: 'dpo@cobaltcloud.example',
          owner: 'liam.chen@company.example',
          category: 'DPA',
          valueCents: 6400000,
          currency: 'USD',
          state: 'draft',
          effectiveDate: daysFromToday(-345),
          expiresAt: daysFromToday(20),
          autoRenew: true,
          renewalNoticeDays: 30,
          signers: [
            { name: 'Priya Nair', email: 'dpo@cobaltcloud.example', role: 'Customer' },
            { name: 'Marcus Reed', email: 'marcus.reed@company.example', role: 'Legal' },
          ],
          bodyMarkdown: `# Data Processing Addendum — Cobalt Cloud Systems

This DPA supplements the Master Services Agreement and establishes GDPR Standard Contractual Clauses (SCCs) for EU/EEA personal data processing.

- **Sub-processors:** Listed at security.cobaltcloud.example
- **Breach Notification:** Within 48 hours of confirmed incident
- **Audit Rights:** Annual SOC 2 Type II report delivery upon request`,
        },
      },
      sendAfterCreate: true,
      signatures: [
        {
          signerName: 'Priya Nair',
          signerEmail: 'dpo@cobaltcloud.example',
          signerRole: 'Customer',
          signatureText: 'Priya Nair',
          ipHint: '198.51.100.91',
        },
        {
          signerName: 'Marcus Reed',
          signerEmail: 'marcus.reed@company.example',
          signerRole: 'Legal',
          signatureText: 'Marcus Reed',
          ipHint: '203.0.113.18',
        },
      ],
    },
    {
      agreement: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Agreement',
        metadata: { name: 'helios-robotics-sow' },
        spec: {
          title: 'Helios Robotics Implementation SOW',
          templateRef: 'enterprise-msa',
          counterparty: 'Helios Robotics Ltd.',
          counterpartyEmail: 'ops@heliosrobotics.example',
          owner: 'maya.patel@company.example',
          category: 'SOW',
          valueCents: 9250000,
          currency: 'USD',
          state: 'draft',
          effectiveDate: daysFromToday(-5),
          expiresAt: daysFromToday(65),
          autoRenew: false,
          renewalNoticeDays: 30,
          signers: [
            { name: 'Jonas Berg', email: 'ops@heliosrobotics.example', role: 'Customer' },
            { name: 'Marcus Reed', email: 'marcus.reed@company.example', role: 'Legal' },
          ],
          bodyMarkdown: `# Statement of Work — Helios Robotics

## Deliverables
1. Production Kubernetes & GitOps migration across 3 factory sites
2. SSO/SCIM onboarding and RBAC policy hardening
3. Runbook handoff and operator enablement workshop

**Fixed Fee:** $92,500.00 USD (50% upon signing, 50% upon acceptance).`,
        },
      },
      sendAfterCreate: true,
      signatures: [
        {
          signerName: 'Jonas Berg',
          signerEmail: 'ops@heliosrobotics.example',
          signerRole: 'Customer',
          signatureText: 'Jonas Berg',
          ipHint: '192.0.2.77',
        },
      ],
    },
    {
      agreement: {
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Agreement',
        metadata: { name: 'veridian-bio-nda' },
        spec: {
          title: 'Veridian Bio Mutual NDA',
          templateRef: 'mutual-nda',
          counterparty: 'Veridian Biosciences',
          counterpartyEmail: 'legal@veridianbio.example',
          owner: 'liam.chen@company.example',
          category: 'NDA',
          valueCents: 0,
          currency: 'USD',
          state: 'draft',
          effectiveDate: daysFromToday(0),
          expiresAt: daysFromToday(365),
          autoRenew: false,
          renewalNoticeDays: 30,
          signers: [
            { name: 'Sora Takahashi', email: 'legal@veridianbio.example', role: 'Counterparty' },
            { name: 'Marcus Reed', email: 'marcus.reed@company.example', role: 'Legal' },
          ],
          bodyMarkdown: `# Mutual Non-Disclosure Agreement — Veridian Biosciences

Standard two-way confidentiality agreement covering technical evaluation, SOC 2 artifacts, and commercial pricing discussions.`,
        },
      },
      sendAfterCreate: true,
      signatures: [],
    },
  ]
}
