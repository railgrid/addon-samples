import { shiftDateISO, todayISO, type OnboardingPlan } from './addon'
import type { OnboardingAPI } from './api'

export async function seedDemoOnboardingData(api: OnboardingAPI): Promise<void> {
  const existingPlans = await api.listPlans()
  const planNames = new Set(existingPlans.map(p => p.metadata.name))

  const plansToCreate: OnboardingPlan[] = [
    {
      metadata: { name: 'eng-new-hire' },
      spec: {
        displayName: 'Engineering New Hire',
        slug: 'eng-new-hire',
        kind: 'employee',
        department: 'Engineering',
        ownerEmail: 'people-ops@acme.dev',
        description: '90-day onboarding playbook covering hardware setup, repo access, buddy pairing, first production deploy, and growth checkpoint.',
        durationDays: 90,
        active: true,
        tasks: [
          {
            id: 'provision-laptop',
            title: 'Ship laptop and hardware security key',
            description: 'Confirm shipping address and enroll device in MDM before day one.',
            phase: 'pre_start',
            ownerRole: 'IT',
            dayOffset: -5,
            required: true,
          },
          {
            id: 'sign-handbook',
            title: 'Acknowledge security and employee handbook',
            description: 'Review acceptable use, incident response, and remote work policy.',
            phase: 'day_1',
            ownerRole: 'New Hire',
            dayOffset: 0,
            required: true,
            linkUrl: 'https://handbook.example.dev/security',
          },
          {
            id: 'dev-env',
            title: 'Verify local dev environment and SSO access',
            description: 'Clone core services, run unit tests, and verify staging login.',
            phase: 'day_1',
            ownerRole: 'Buddy',
            dayOffset: 1,
            required: true,
          },
          {
            id: 'buddy-coffee',
            title: 'Schedule buddy intro and architecture tour',
            description: 'Walk through service ownership, PR guidelines, and escalation paths.',
            phase: 'week_1',
            ownerRole: 'Buddy',
            dayOffset: 3,
            required: false,
          },
          {
            id: 'first-pr',
            title: 'Ship first production pull request',
            description: 'Pick a labeled starter ticket, open a PR, and verify in staging.',
            phase: 'week_1',
            ownerRole: 'New Hire',
            dayOffset: 7,
            required: true,
          },
          {
            id: 'shadow-oncall',
            title: 'Shadow one on-call triage handoff',
            description: 'Observe alert routing, runbooks, and post-incident review norms.',
            phase: 'day_30',
            ownerRole: 'Manager',
            dayOffset: 24,
            required: true,
          },
          {
            id: 'growth-review',
            title: 'Complete 90-day impact and growth checkpoint',
            description: 'Align on quarterly goals, ownership scope, and feedback.',
            phase: 'day_90',
            ownerRole: 'Manager',
            dayOffset: 90,
            required: false,
          },
        ],
      },
    },
    {
      metadata: { name: 'enterprise-customer-launch' },
      spec: {
        displayName: 'Enterprise Customer Launch',
        slug: 'enterprise-customer-launch',
        kind: 'customer',
        department: 'Customer Success',
        ownerEmail: 'cs-ops@acme.dev',
        description: '30-day technical launch checklist for enterprise workspaces including SSO federation, RBAC review, data migration, and executive sign-off.',
        durationDays: 30,
        active: true,
        tasks: [
          {
            id: 'kickoff-deck',
            title: 'Send launch timeline and stakeholder matrix',
            description: 'Share milestones, escalation contacts, and shared channel links.',
            phase: 'pre_start',
            ownerRole: 'Manager',
            dayOffset: -2,
            required: true,
          },
          {
            id: 'kickoff-call',
            title: 'Run technical kickoff workshop',
            description: 'Confirm architecture requirements, compliance scope, and success metrics.',
            phase: 'day_1',
            ownerRole: 'Manager',
            dayOffset: 0,
            required: true,
          },
          {
            id: 'configure-sso',
            title: 'Configure SAML SSO and group provisioning',
            description: 'Exchange IdP metadata and validate test login for admin group.',
            phase: 'week_1',
            ownerRole: 'Customer',
            dayOffset: 4,
            required: true,
          },
          {
            id: 'admin-training',
            title: 'Deliver workspace admin training session',
            description: 'Cover RBAC policies, audit exports, and playbook templates.',
            phase: 'week_1',
            ownerRole: 'Buddy',
            dayOffset: 7,
            required: true,
          },
          {
            id: 'go-live-review',
            title: 'Complete 30-day adoption and QBR handoff',
            description: 'Review active usage, open tickets, and quarterly expansion goals.',
            phase: 'day_30',
            ownerRole: 'Manager',
            dayOffset: 30,
            required: false,
          },
        ],
      },
    },
  ]

  for (const plan of plansToCreate) {
    if (!planNames.has(plan.metadata.name)) {
      await api.createPlan(plan)
    }
  }

  const existingJourneys = await api.listJourneys()
  const journeyNames = new Set(existingJourneys.map(j => j.metadata.name))
  const today = todayISO()

  if (!journeyNames.has('maya-patel-eng')) {
    await api.startJourney('eng-new-hire', {
      name: 'maya-patel-eng',
      subjectName: 'Maya Patel',
      subjectEmail: 'maya.patel@acme.dev',
      kind: 'employee',
      department: 'Platform Engineering',
      managerEmail: 'elena.chen@acme.dev',
      buddyEmail: 'devon.brooks@acme.dev',
      startDate: shiftDateISO(today, -10),
      state: 'active',
      notes: 'Staff backend engineer joining the runtime team.',
    })
    await api.updateTask('maya-patel-eng', { taskKey: 'provision-laptop', status: 'completed', note: 'Delivered via FedEx two days early.' })
    await api.updateTask('maya-patel-eng', { taskKey: 'sign-handbook', status: 'completed' })
    await api.updateTask('maya-patel-eng', { taskKey: 'dev-env', status: 'completed', note: 'Local cluster and SSO verified.' })
    await api.updateTask('maya-patel-eng', { taskKey: 'buddy-coffee', status: 'completed' })
  }

  if (!journeyNames.has('northstar-logistics')) {
    await api.startJourney('enterprise-customer-launch', {
      name: 'northstar-logistics',
      subjectName: 'Northstar Logistics',
      subjectEmail: 'platform@northstar.example',
      kind: 'customer',
      department: 'Enterprise',
      managerEmail: 'jordan.kim@acme.dev',
      buddyEmail: 'priya.nair@acme.dev',
      startDate: shiftDateISO(today, -9),
      state: 'active',
      notes: 'Migrating 450 seats from legacy onboarding spreadsheet.',
    })
    await api.updateTask('northstar-logistics', { taskKey: 'kickoff-deck', status: 'completed' })
    await api.updateTask('northstar-logistics', { taskKey: 'kickoff-call', status: 'completed', note: 'Security team joined kickoff.' })
    await api.updateTask('northstar-logistics', { taskKey: 'configure-sso', status: 'in_progress', note: 'Waiting on Okta certificate rotation.' })
  }

  if (!journeyNames.has('liam-oconnor-contractor')) {
    await api.startJourney('eng-new-hire', {
      name: 'liam-oconnor-contractor',
      subjectName: 'Liam OConnor',
      subjectEmail: 'liam@studio-north.example',
      kind: 'contractor',
      department: 'Design Systems',
      managerEmail: 'elena.chen@acme.dev',
      buddyEmail: 'sofia.diaz@acme.dev',
      startDate: shiftDateISO(today, 3),
      state: 'planned',
      notes: '6-month design systems specialist engagement.',
    })
  }
}
