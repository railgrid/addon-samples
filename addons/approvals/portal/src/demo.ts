import { makePolicyObject, makeRequestObject } from './addon'
import type { ApprovalsAPI } from './api'

export interface SeedResult {
  policiesCreated: number
  requestsCreated: number
  decisionsRecorded: number
}

function isoOffset(hoursFromNow: number): string {
  return new Date(Date.now() + hoursFromNow * 3600 * 1000).toISOString().replace(/\.\d{3}Z$/, 'Z')
}

async function ignoreAlreadyExists(fn: () => Promise<unknown>): Promise<boolean> {
  try {
    await fn()
    return true
  } catch (err) {
    const msg = err instanceof Error ? err.message.toLowerCase() : String(err).toLowerCase()
    if (msg.includes('already exists') || msg.includes('409')) {
      return false
    }
    throw err
  }
}

export async function seedDemoWorkspace(api: ApprovalsAPI): Promise<SeedResult> {
  let policiesCreated = 0
  let requestsCreated = 0
  let decisionsRecorded = 0

  const procurementPolicy = makePolicyObject('saas-procurement', {
    displayName: 'SaaS & Vendor Procurement',
    description: 'Three-stage review for new software vendors and annual contract renewals above $5,000.',
    category: 'purchase',
    minAmountCents: 500000,
    slaHours: 24,
    tags: ['procurement', 'finance', 'soc2'],
    stages: [
      { key: 'manager', label: 'Manager Review', approvers: ['maya.lin@acme.io', 'dev.patel@acme.io'], quorum: 1 },
      { key: 'security', label: 'Security Review', approvers: ['elena.rostova@acme.io', 'marcus.chen@acme.io', 'priya.nair@acme.io'], quorum: 2 },
      { key: 'finance', label: 'Finance Sign-Off', approvers: ['cfo@acme.io', 'finance-ops@acme.io'], quorum: 1 },
    ],
  })

  const accessPolicy = makePolicyObject('prod-access-security', {
    displayName: 'Production Access & Security',
    description: 'Fast-track dual-custody approval for elevated production access and firewall exceptions.',
    category: 'access',
    minAmountCents: 0,
    slaHours: 8,
    tags: ['security', 'rbac', 'sre'],
    stages: [
      { key: 'team-lead', label: 'Team Lead Review', approvers: ['maya.lin@acme.io', 'jordan.kim@acme.io'], quorum: 1 },
      { key: 'sre-security', label: 'SRE & Security', approvers: ['elena.rostova@acme.io', 'sre-lead@acme.io'], quorum: 2 },
    ],
  })

  if (await ignoreAlreadyExists(() => api.createPolicy(procurementPolicy))) policiesCreated++
  if (await ignoreAlreadyExists(() => api.createPolicy(accessPolicy))) policiesCreated++

  // 1. Pending in Stage 2/3 with 1/2 votes (due in 5h)
  const reqDatadog = makeRequestObject('datadog-enterprise-renewal', {
    title: 'Datadog Enterprise Observability Renewal',
    description: 'Annual renewal covering 420 production hosts, APM traces, and log retention for FY27.',
    category: 'purchase',
    policyRef: 'saas-procurement',
    requester: 'dev.patel@acme.io',
    team: 'Platform Infrastructure',
    amountCents: 4800000,
    currency: 'USD',
    priority: 'high',
    state: 'pending',
    currentStageIndex: 0,
    submittedAt: isoOffset(-19),
    dueAt: isoOffset(5),
    justification: 'Committed annual tier locks in 18% discount versus month-to-month overages.',
  })
  if (await ignoreAlreadyExists(() => api.createRequest(reqDatadog))) {
    requestsCreated++
    await api.approve('datadog-enterprise-renewal', {
      actor: 'maya.lin@acme.io',
      comment: 'Confirmed FY27 observability budget line item.',
    })
    decisionsRecorded++
    await api.approve('datadog-enterprise-renewal', {
      actor: 'elena.rostova@acme.io',
      comment: 'SOC 2 Type II report and DPA verified for 2027.',
    })
    decisionsRecorded++
  }

  // 2. Breached & escalated pending request
  const reqSnowflake = makeRequestObject('snowflake-warehouse-tier', {
    title: 'Snowflake XL Warehouse Capacity Upgrade',
    description: 'Upgrade analytics compute cluster to support real-time customer billing dashboards.',
    category: 'purchase',
    policyRef: 'saas-procurement',
    requester: 'hana.sato@acme.io',
    team: 'Data Engineering',
    amountCents: 12400000,
    currency: 'USD',
    priority: 'high',
    state: 'pending',
    currentStageIndex: 0,
    submittedAt: isoOffset(-30),
    dueAt: isoOffset(-6),
    justification: 'Current L cluster queues executive reporting jobs by 45+ minutes every morning.',
  })
  if (await ignoreAlreadyExists(() => api.createRequest(reqSnowflake))) {
    requestsCreated++
    await api.escalate('snowflake-warehouse-tier', {
      actor: 'hana.sato@acme.io',
      comment: 'SLA breached ahead of quarterly board reporting freeze.',
    })
    decisionsRecorded++
  }

  // 3. Approved end-to-end across all 3 stages
  const reqFigma = makeRequestObject('figma-design-seats', {
    title: 'Figma Organization Seat Expansion (15 Seats)',
    description: 'Add 15 full editor seats for incoming product designers and UX researchers.',
    category: 'purchase',
    policyRef: 'saas-procurement',
    requester: 'claire.dubois@acme.io',
    team: 'Product Design',
    amountCents: 1440000,
    currency: 'USD',
    priority: 'normal',
    state: 'pending',
    currentStageIndex: 0,
    submittedAt: isoOffset(-18),
    dueAt: isoOffset(6),
    justification: 'Supports Q1 product redesign hiring cohort.',
  })
  if (await ignoreAlreadyExists(() => api.createRequest(reqFigma))) {
    requestsCreated++
    await api.approve('figma-design-seats', { actor: 'maya.lin@acme.io', comment: 'Approved for design hiring plan.' })
    decisionsRecorded++
    await api.approve('figma-design-seats', { actor: 'elena.rostova@acme.io', comment: 'SSO/SCIM provisioning already enforced.' })
    decisionsRecorded++
    await api.approve('figma-design-seats', { actor: 'marcus.chen@acme.io', comment: 'No additional external sharing scopes required.' })
    decisionsRecorded++
    await api.approve('figma-design-seats', { actor: 'cfo@acme.io', comment: 'Within Q1 software OpEx allocation.' })
    decisionsRecorded++
  }

  // 4. Rejected with security rationale
  const reqVpn = makeRequestObject('legacy-vpn-bypass', {
    title: 'Direct Bastion SSH Bypass for Vendor Support',
    description: 'Temporary firewall exception bypassing SSO proxy for legacy vendor troubleshooting.',
    category: 'security',
    policyRef: 'prod-access-security',
    requester: 'alex.rivera@acme.io',
    team: 'Customer Operations',
    amountCents: 0,
    currency: 'USD',
    priority: 'high',
    state: 'pending',
    currentStageIndex: 0,
    submittedAt: isoOffset(-12),
    dueAt: isoOffset(-4),
    justification: 'Vendor requested direct SSH access to diagnose webhook latency.',
  })
  if (await ignoreAlreadyExists(() => api.createRequest(reqVpn))) {
    requestsCreated++
    await api.reject('legacy-vpn-bypass', {
      actor: 'elena.rostova@acme.io',
      comment: 'Direct SSH bypass violates zero-trust policy. Issue a time-boxed Teleport session instead.',
    })
    decisionsRecorded++
  }

  // 5. Pending Stage 2/2 dual-custody access (1/2 votes, due in 3h)
  const reqDb = makeRequestObject('prod-db-readonly-access', {
    title: 'Production Ledger Read-Only Access (72h)',
    description: 'Break-glass read-only role to verify invoice reconciliation migration.',
    category: 'access',
    policyRef: 'prod-access-security',
    requester: 'sam.okafor@acme.io',
    team: 'Billing Core',
    amountCents: 0,
    currency: 'USD',
    priority: 'normal',
    state: 'pending',
    currentStageIndex: 0,
    submittedAt: isoOffset(-5),
    dueAt: isoOffset(3),
    justification: 'Needed to validate backfilled tax ledger rows before closing December books.',
  })
  if (await ignoreAlreadyExists(() => api.createRequest(reqDb))) {
    requestsCreated++
    await api.approve('prod-db-readonly-access', {
      actor: 'jordan.kim@acme.io',
      comment: 'Scoped strictly to read-only replica with automatic 72h TTL.',
    })
    decisionsRecorded++
    await api.approve('prod-db-readonly-access', {
      actor: 'sre-lead@acme.io',
      comment: 'Audit logging verified on replica cluster.',
    })
    decisionsRecorded++
  }

  return { policiesCreated, requestsCreated, decisionsRecorded }
}
