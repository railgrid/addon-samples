import { GROUP, VERSION, offsetISODate, type CheckinPrompt, type StandupTeam } from './addon'
import type { StandupsAPI } from './api'

async function ensureTeam(api: StandupsAPI, team: StandupTeam): Promise<void> {
  try {
    await api.createTeam(team)
  } catch (e) {
    if (!String(e).toLowerCase().includes('already exists')) throw e
  }
}

async function ensurePrompt(api: StandupsAPI, prompt: CheckinPrompt): Promise<void> {
  try {
    await api.createPrompt(prompt)
  } catch (e) {
    if (!String(e).toLowerCase().includes('already exists')) throw e
  }
}

export async function seedDemoWorkspace(api: StandupsAPI): Promise<void> {
  const teams: StandupTeam[] = [
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'StandupTeam',
      metadata: { name: 'core-platform' },
      spec: {
        displayName: 'Core Platform',
        slug: 'core-platform',
        timezone: 'America/Los_Angeles',
        scheduleDays: [1, 2, 3, 4, 5],
        promptHour: 9,
        leadEmail: 'maya@acme.dev',
        active: true,
        notes: 'Keep updates under 3 bullets; escalate blockers older than 24h.',
        members: [
          { name: 'Maya Chen', email: 'maya@acme.dev', role: 'Staff Engineer' },
          { name: 'Liam Patel', email: 'liam@acme.dev', role: 'Backend Engineer' },
          { name: 'Sofia Morales', email: 'sofia@acme.dev', role: 'SRE Lead' },
          { name: 'Noah Brooks', email: 'noah@acme.dev', role: 'Distributed Systems' },
        ],
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'StandupTeam',
      metadata: { name: 'product-design' },
      spec: {
        displayName: 'Product & Design',
        slug: 'product-design',
        timezone: 'America/New_York',
        scheduleDays: [1, 2, 3, 4, 5],
        promptHour: 10,
        leadEmail: 'elena@acme.dev',
        active: true,
        notes: 'Share preview links for UI specs before Friday critique.',
        members: [
          { name: 'Elena Novak', email: 'elena@acme.dev', role: 'Design Lead' },
          { name: 'Marcus Kim', email: 'marcus@acme.dev', role: 'Frontend Engineer' },
          { name: 'Priya Nair', email: 'priya@acme.dev', role: 'Product Manager' },
        ],
      },
    },
  ]

  for (const t of teams) await ensureTeam(api, t)

  const prompts: CheckinPrompt[] = [
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'CheckinPrompt',
      metadata: { name: 'core-platform-daily' },
      spec: {
        teamRef: 'core-platform',
        title: 'Daily Async Check-in',
        cadence: 'daily',
        active: true,
        questions: [
          { id: 'yesterday', text: 'What did you finish yesterday?', required: true, kind: 'text' },
          { id: 'today', text: 'What is your top focus today?', required: true, kind: 'text' },
          { id: 'blockers', text: 'Any blockers slowing you down?', required: false, kind: 'blocker' },
          { id: 'mood', text: 'How is the sprint pace?', required: true, kind: 'mood' },
        ],
      },
    },
    {
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'CheckinPrompt',
      metadata: { name: 'product-design-daily' },
      spec: {
        teamRef: 'product-design',
        title: 'Design & Ship Log',
        cadence: 'daily',
        active: true,
        questions: [
          { id: 'yesterday', text: 'Completed yesterday', required: true, kind: 'text' },
          { id: 'today', text: 'Shipping today', required: true, kind: 'text' },
          { id: 'blockers', text: 'Open questions or blockers', required: false, kind: 'blocker' },
        ],
      },
    },
  ]

  for (const p of prompts) await ensurePrompt(api, p)

  const d0 = offsetISODate(0)
  const d1 = offsetISODate(-1)
  const d2 = offsetISODate(-2)

  // Core Platform check-ins
  await api.submitCheckin('core-platform', {
    promptName: 'core-platform-daily',
    entryDate: d2,
    authorName: 'Maya Chen',
    authorEmail: 'maya@acme.dev',
    yesterday: 'Reviewed RLS migration plan and tenant lock keys.',
    today: 'Finish advisory lock upsert tests with -race.',
    mood: 5,
  })
  await api.submitCheckin('core-platform', {
    promptName: 'core-platform-daily',
    entryDate: d1,
    authorName: 'Maya Chen',
    authorEmail: 'maya@acme.dev',
    yesterday: 'Merged advisory lock upsert tests.',
    today: 'Roll out p99 latency dashboard for multi-tenant queries.',
    mood: 4,
  })
  await api.submitCheckin('core-platform', {
    promptName: 'core-platform-daily',
    entryDate: d0,
    authorName: 'Maya Chen',
    authorEmail: 'maya@acme.dev',
    yesterday: 'Published multi-tenant query latency dashboard.',
    today: 'Pair with Sofia on zero-downtime Postgres minor upgrade.',
    mood: 5,
  })

  const sofiaEntry = await api.submitCheckin('core-platform', {
    promptName: 'core-platform-daily',
    entryDate: d0,
    authorName: 'Sofia Morales',
    authorEmail: 'sofia@acme.dev',
    yesterday: 'Rehearsed failover runbook on staging cluster.',
    today: 'Validate WAL archive retention policies.',
    blockerText: 'Waiting on wildcard TLS cert renewal approval for staging ingress.',
    mood: 3,
  })
  await api.escalateBlocker('core-platform', {
    entryId: sofiaEntry.entry.id,
    owner: 'security-lead@acme.dev',
  })

  await api.submitCheckin('core-platform', {
    promptName: 'core-platform-daily',
    entryDate: d0,
    authorName: 'Liam Patel',
    authorEmail: 'liam@acme.dev',
    yesterday: 'Implemented RFC 4180 CSV exporter with formula neutralization.',
    today: 'Add digest Markdown copy feedback and empty-state polish.',
    blockerText: 'Need sample prod timezone dataset from analytics team.',
    mood: 4,
  })

  // Product & Design check-ins
  await api.submitCheckin('product-design', {
    promptName: 'product-design-daily',
    entryDate: d1,
    authorName: 'Elena Novak',
    authorEmail: 'elena@acme.dev',
    yesterday: 'Audited dark-mode contrast ratios for blocker badges.',
    today: 'Finalize compact card layout for 1280px laptops.',
    mood: 5,
  })
  await api.submitCheckin('product-design', {
    promptName: 'product-design-daily',
    entryDate: d0,
    authorName: 'Elena Novak',
    authorEmail: 'elena@acme.dev',
    yesterday: 'Signed off on 1280px responsive grid.',
    today: 'Run usability session on weekly digest preview.',
    mood: 5,
  })
  await api.submitCheckin('product-design', {
    promptName: 'product-design-daily',
    entryDate: d0,
    authorName: 'Marcus Kim',
    authorEmail: 'marcus@acme.dev',
    yesterday: 'Built reusable MoodIcon Lucide component.',
    today: 'Wire streak badges and prompt cadence filters.',
    mood: 4,
  })
  const priyaRes = await api.submitCheckin('product-design', {
    promptName: 'product-design-daily',
    entryDate: d1,
    authorName: 'Priya Nair',
    authorEmail: 'priya@acme.dev',
    yesterday: 'Drafted Q1 async standup rollout guide.',
    today: 'Collect pilot feedback from engineering managers.',
    blockerText: 'Missing legal sign-off on CSV retention guidance.',
    mood: 3,
  })
  await api.resolveBlocker('product-design', {
    entryId: priyaRes.entry.id,
    resolution: 'Legal confirmed 180-day retention policy applies to exported CSVs.',
  })
}
