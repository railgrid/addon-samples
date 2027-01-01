// Idempotent demo workspace seeder: creates 4 accounts, 6 contacts, 6 deals
// spanning every pipeline stage, and rich activity timelines.
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { newAccount, newContact, newDeal, type Account, type Contact, type Deal } from './addon'
import type { CrmAPI, LogActivityInput } from './api'

export interface SeedResult {
  accountsCreated: number
  contactsCreated: number
  dealsCreated: number
  activitiesCreated: number
}

const DEMO_ACCOUNTS: Account[] = [
  newAccount('acme-cloud', {
    displayName: 'Acme Cloud Systems',
    domain: 'acmecloud.io',
    industry: 'Cloud Infrastructure',
    tier: 'enterprise',
    arrCents: 240_000_00,
    owner: 'Elena Vance',
    healthScore: 91,
    tags: ['enterprise', 'multi-region', 'renewal-q2'],
    notes: 'Strategic platform customer expanding Kubernetes governance across 14 clusters.',
  }),
  newAccount('meridian-health', {
    displayName: 'Meridian HealthTech',
    domain: 'meridianhealth.org',
    industry: 'Healthcare',
    tier: 'enterprise',
    arrCents: 185_000_00,
    owner: 'Marcus Chen',
    healthScore: 76,
    tags: ['hipaa', 'regulated'],
    notes: 'Requires SOC 2 Type II and BAA review before expanding beyond staging.',
  }),
  newAccount('northstar-logistics', {
    displayName: 'Northstar Logistics',
    domain: 'northstarfreight.com',
    industry: 'Supply Chain',
    tier: 'mid-market',
    arrCents: 72_000_00,
    owner: 'Elena Vance',
    healthScore: 62,
    tags: ['mid-market', 'pilot'],
    notes: 'Evaluating automated dispatch APIs ahead of peak Q4 freight volume.',
  }),
  newAccount('cobalt-robotics', {
    displayName: 'Cobalt Robotics',
    domain: 'cobaltrobotics.ai',
    industry: 'Autonomous Systems',
    tier: 'smb',
    arrCents: 38_000_00,
    owner: 'Priya Nair',
    healthScore: 88,
    tags: ['fast-mover', 'inbound'],
    notes: 'High-velocity robotics engineering team adopting native workspace isolation.',
  }),
]

const DEMO_CONTACTS: Contact[] = [
  newContact('maya-patel', {
    accountRef: 'acme-cloud',
    fullName: 'Maya Patel',
    email: 'maya.patel@acmecloud.io',
    title: 'VP of Platform Engineering',
    phone: '+1 415-555-0142',
    role: 'champion',
    notes: 'Primary internal advocate; led the initial production rollout.',
  }),
  newContact('david-kim', {
    accountRef: 'acme-cloud',
    fullName: 'David Kim',
    email: 'dkim@acmecloud.io',
    title: 'CFO',
    phone: '+1 415-555-0198',
    role: 'decision-maker',
    notes: 'Final commercial sign-off for multi-year enterprise deals.',
  }),
  newContact('sarah-lindqvist', {
    accountRef: 'meridian-health',
    fullName: 'Dr. Sarah Lindqvist',
    email: 's.lindqvist@meridianhealth.org',
    title: 'Chief Information Security Officer',
    phone: '+1 617-555-0164',
    role: 'blocker',
    notes: 'Owns HIPAA compliance checklist; prefers written architecture diagrams.',
  }),
  newContact('omar-farooq', {
    accountRef: 'meridian-health',
    fullName: 'Omar Farooq',
    email: 'omar.farooq@meridianhealth.org',
    title: 'Director of Cloud Ops',
    phone: '+1 617-555-0119',
    role: 'champion',
    notes: 'Sponsoring internal security review and executive demo.',
  }),
  newContact('hannah-brooks', {
    accountRef: 'northstar-logistics',
    fullName: 'Hannah Brooks',
    email: 'hbrooks@northstarfreight.com',
    title: 'Head of Developer Experience',
    phone: '+1 312-555-0177',
    role: 'decision-maker',
    notes: 'Prioritizing deployment lead time reduction across regional hubs.',
  }),
  newContact('liam-oconnor', {
    accountRef: 'cobalt-robotics',
    fullName: 'Liam O\'Connor',
    email: 'liam@cobaltrobotics.ai',
    title: 'Staff Infrastructure Engineer',
    phone: '+1 650-555-0133',
    role: 'user',
    notes: 'Running the sandbox evaluation with fleet telemetry pipelines.',
  }),
]

function datePlusDays(days: number): string {
  const d = new Date()
  d.setUTCDate(d.getUTCDate() + days)
  return d.toISOString().slice(0, 10)
}

const DEMO_DEALS: Deal[] = [
  newDeal('acme-global-expansion', {
    accountRef: 'acme-cloud',
    primaryContactRef: 'maya-patel',
    displayName: 'Acme Global Multi-Region Expansion',
    amountCents: 185_000_00,
    currency: 'USD',
    stage: 'negotiation',
    probability: 80,
    expectedCloseDate: datePlusDays(12),
    owner: 'Elena Vance',
    nextStep: 'Finalize redlines on DPA and multi-year volume discount with David Kim.',
  }),
  newDeal('meridian-hipaa-rollout', {
    accountRef: 'meridian-health',
    primaryContactRef: 'omar-farooq',
    displayName: 'Meridian HIPAA Production Rollout',
    amountCents: 140_000_00,
    currency: 'USD',
    stage: 'proposal',
    probability: 55,
    expectedCloseDate: datePlusDays(28),
    owner: 'Marcus Chen',
    nextStep: 'Walk CISO through audit-logging controls and RBAC isolation report.',
  }),
  newDeal('northstar-edge-pilot', {
    accountRef: 'northstar-logistics',
    primaryContactRef: 'hannah-brooks',
    displayName: 'Northstar Edge Warehouse Pilot',
    amountCents: 64_000_00,
    currency: 'USD',
    stage: 'qualified',
    probability: 30,
    expectedCloseDate: datePlusDays(42),
    owner: 'Elena Vance',
    nextStep: 'Complete 30-day latency benchmark in Chicago distribution center.',
  }),
  newDeal('cobalt-fleet-starter', {
    accountRef: 'cobalt-robotics',
    primaryContactRef: 'liam-oconnor',
    displayName: 'Cobalt Fleet Observability Pack',
    amountCents: 28_000_00,
    currency: 'USD',
    stage: 'lead',
    probability: 15,
    expectedCloseDate: datePlusDays(60),
    owner: 'Priya Nair',
    nextStep: 'Schedule technical discovery with robotics platform lead.',
  }),
  newDeal('acme-enterprise-core', {
    accountRef: 'acme-cloud',
    primaryContactRef: 'david-kim',
    displayName: 'Acme Enterprise Core License',
    amountCents: 240_000_00,
    currency: 'USD',
    stage: 'closed-won',
    probability: 100,
    expectedCloseDate: datePlusDays(-18),
    owner: 'Elena Vance',
    nextStep: 'Handoff to customer success for Q1 executive business review.',
  }),
  newDeal('northstar-legacy-migration', {
    accountRef: 'northstar-logistics',
    primaryContactRef: 'hannah-brooks',
    displayName: 'Northstar Legacy ERP Bridge',
    amountCents: 45_000_00,
    currency: 'USD',
    stage: 'closed-lost',
    probability: 0,
    expectedCloseDate: datePlusDays(-10),
    owner: 'Marcus Chen',
    nextStep: 'Re-engage in H2 after ERP consolidation.',
    lossReason: 'Deferred internally pending ERP platform upgrade.',
  }),
]

const ACCOUNT_ACTIVITIES: Array<{ account: string; input: LogActivityInput }> = [
  {
    account: 'acme-cloud',
    input: {
      activityType: 'meeting',
      subject: 'Executive QBR & 2027 roadmap alignment',
      body: 'Reviewed 99.98% uptime milestone and mapped Q2 EMEA expansion timeline.',
    },
  },
  {
    account: 'meridian-health',
    input: {
      activityType: 'email',
      subject: 'Shared SOC 2 Type II packet & architecture brief',
      body: 'Delivered encryption-at-rest and workspace RLS documentation to Dr. Lindqvist.',
    },
  },
  {
    account: 'northstar-logistics',
    input: {
      activityType: 'call',
      subject: 'Check-in with Hannah on Q4 freight freeze',
      body: 'Confirmed pilot window opens early next month for the Midwest hub.',
    },
  },
]

const DEAL_ACTIVITIES: Array<{ deal: string; input: LogActivityInput }> = [
  {
    deal: 'acme-global-expansion',
    input: {
      activityType: 'call',
      subject: 'Commercial pricing & redlines review',
      body: 'Finance aligned on 2-year annual prepay with 12% expansion tier discount.',
    },
  },
  {
    deal: 'acme-global-expansion',
    input: {
      activityType: 'note',
      subject: 'Legal fast-track approved',
      body: 'Only indemnity cap wording remains open; expecting signature next week.',
    },
  },
  {
    deal: 'meridian-hipaa-rollout',
    input: {
      activityType: 'meeting',
      subject: 'Security architecture walkthrough',
      body: 'Demonstrated per-workspace database isolation and RBAC enforcement.',
    },
  },
  {
    deal: 'northstar-edge-pilot',
    input: {
      activityType: 'email',
      subject: 'Pilot success criteria & benchmark checklist',
      body: 'Sent target p99 sync latency and zero-downtime failover criteria.',
    },
  },
  {
    deal: 'acme-enterprise-core',
    input: {
      activityType: 'note',
      subject: 'Signed order form received',
      body: 'Counter-signed MSA and 12-month order form archived. Kickoff scheduled.',
    },
  },
]

export async function seedDemoWorkspace(api: CrmAPI): Promise<SeedResult> {
  const result: SeedResult = {
    accountsCreated: 0,
    contactsCreated: 0,
    dealsCreated: 0,
    activitiesCreated: 0,
  }
  const createdAccounts = new Set<string>()
  const createdDeals = new Set<string>()

  for (const acct of DEMO_ACCOUNTS) {
    try {
      await api.createAccount(acct)
      createdAccounts.add(acct.metadata.name)
      result.accountsCreated += 1
    } catch (e) {
      if (!isKubeAlreadyExists(e)) throw e
    }
  }

  for (const contact of DEMO_CONTACTS) {
    try {
      await api.createContact(contact)
      result.contactsCreated += 1
    } catch (e) {
      if (!isKubeAlreadyExists(e)) throw e
    }
  }

  for (const deal of DEMO_DEALS) {
    try {
      await api.createDeal(deal)
      createdDeals.add(deal.metadata.name)
      result.dealsCreated += 1
    } catch (e) {
      if (!isKubeAlreadyExists(e)) throw e
    }
  }

  // Only log demo activities for freshly created records so re-running is idempotent.
  for (const item of ACCOUNT_ACTIVITIES) {
    if (!createdAccounts.has(item.account)) continue
    await api.logAccountActivity(item.account, item.input)
    result.activitiesCreated += 1
  }
  for (const item of DEAL_ACTIVITIES) {
    if (!createdDeals.has(item.deal)) continue
    await api.logDealActivity(item.deal, item.input)
    result.activitiesCreated += 1
  }

  return result
}
