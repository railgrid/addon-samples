import { GROUP, VERSION, type ChangelogEntry, type FeatureRequest, type FeedbackBoard } from './addon'
import type { FeedbackAPI } from './api'

const DEMO_BOARDS: FeedbackBoard[] = [
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FeedbackBoard',
    metadata: { name: 'core-platform' },
    spec: {
      displayName: 'Core Platform',
      slug: 'core-platform',
      description: 'Auth, permissions, audit trails, and workspace management.',
      category: 'platform',
      defaultStatus: 'under-review',
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FeedbackBoard',
    metadata: { name: 'developer-api' },
    spec: {
      displayName: 'Developer API',
      slug: 'developer-api',
      description: 'Webhooks, SDKs, rate limits, and GraphQL/REST ergonomics.',
      category: 'integrations',
      defaultStatus: 'under-review',
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FeedbackBoard',
    metadata: { name: 'analytics-ux' },
    spec: {
      displayName: 'Analytics & UX',
      slug: 'analytics-ux',
      description: 'Dashboards, saved views, exports, and keyboard workflows.',
      category: 'experience',
      defaultStatus: 'under-review',
    },
  },
]

const DEMO_REQUESTS: FeatureRequest[] = [
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FeatureRequest',
    metadata: { name: 'saml-scim-provisioning' },
    spec: {
      boardRef: 'core-platform',
      title: 'SAML SSO & SCIM directory provisioning',
      description: 'Automate user onboarding and deprovisioning directly from Okta and Entra ID with group-to-role mapping.',
      status: 'in-progress',
      category: 'security',
      targetQuarter: 'Q1 2027',
      authorName: 'Maya Chen',
      authorEmail: 'maya@northstar.io',
      tags: ['enterprise', 'sso', 'security'],
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FeatureRequest',
    metadata: { name: 'signed-webhook-retries' },
    spec: {
      boardRef: 'developer-api',
      title: 'Signed webhooks with exponential backoff & replay UI',
      description: 'HMAC-SHA256 webhook signatures, dead-letter queue visibility, and one-click replay from the console.',
      status: 'planned',
      category: 'api',
      targetQuarter: 'Q1 2027',
      authorName: 'Devon Patel',
      authorEmail: 'devon@acmecloud.dev',
      tags: ['webhooks', 'reliability'],
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FeatureRequest',
    metadata: { name: 'custom-role-policies' },
    spec: {
      boardRef: 'core-platform',
      title: 'Granular custom RBAC policies per workspace',
      description: 'Allow platform admins to define least-privilege roles across boards, billing views, and audit exports.',
      status: 'planned',
      category: 'security',
      targetQuarter: 'Q2 2027',
      authorName: 'Hannah Brooks',
      authorEmail: 'hannah@globex.io',
      tags: ['rbac', 'governance'],
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FeatureRequest',
    metadata: { name: 'scheduled-csv-exports' },
    spec: {
      boardRef: 'analytics-ux',
      title: 'Scheduled CSV & Parquet revenue impact exports',
      description: 'Send weekly snapshots of ARR-weighted demand directly to data warehouses or team S3 buckets.',
      status: 'under-review',
      category: 'analytics',
      targetQuarter: 'Q2 2027',
      authorName: 'Lucas Meyer',
      authorEmail: 'lucas@finlytics.co',
      tags: ['exports', 'analytics'],
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FeatureRequest',
    metadata: { name: 'bulk-triage-shortcuts' },
    spec: {
      boardRef: 'analytics-ux',
      title: 'Keyboard-first bulk triage & merge duplicates',
      description: 'Press j/k to navigate, m to merge duplicate requests while preserving deduplicated customer ARR votes.',
      status: 'in-progress',
      category: 'ux',
      targetQuarter: 'Q1 2027',
      authorName: 'Priya Nair',
      authorEmail: 'priya@fastship.dev',
      tags: ['ux', 'productivity'],
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FeatureRequest',
    metadata: { name: 'terraform-provider-v2' },
    spec: {
      boardRef: 'developer-api',
      title: 'Official Terraform provider for boards & policies',
      description: 'Manage FeedbackBoards, default statuses, and webhook subscriptions declaratively in GitOps.',
      status: 'under-review',
      category: 'api',
      targetQuarter: 'Q3 2027',
      authorName: 'Owen Park',
      authorEmail: 'owen@strataops.io',
      tags: ['terraform', 'gitops'],
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'FeatureRequest',
    metadata: { name: 'audit-log-streaming' },
    spec: {
      boardRef: 'core-platform',
      title: 'Immutable audit log streaming to SIEM',
      description: 'Stream every status transition, vote, and official team response to Splunk, Datadog, or OTLP collectors.',
      status: 'shipped',
      category: 'security',
      targetQuarter: 'Q4 2026',
      authorName: 'Sofia Alvarez',
      authorEmail: 'sofia@shieldsec.io',
      tags: ['compliance', 'siem'],
    },
  },
]

const DEMO_VOTES: Record<string, Array<{ voterId: string; voterEmail: string; accountName: string; arrCents: number }>> = {
  'saml-scim-provisioning': [
    { voterId: 'maya@northstar.io', voterEmail: 'maya@northstar.io', accountName: 'Northstar Systems', arrCents: 18000000 },
    { voterId: 'eli@harborhealth.org', voterEmail: 'eli@harborhealth.org', accountName: 'Harbor Health', arrCents: 24000000 },
    { voterId: 'nina@vectordata.io', voterEmail: 'nina@vectordata.io', accountName: 'VectorData', arrCents: 9500000 },
    { voterId: 'sam@kestrel.dev', voterEmail: 'sam@kestrel.dev', accountName: 'Kestrel Labs', arrCents: 6000000 },
  ],
  'signed-webhook-retries': [
    { voterId: 'devon@acmecloud.dev', voterEmail: 'devon@acmecloud.dev', accountName: 'Acme Cloud', arrCents: 12000000 },
    { voterId: 'rachel@meridian.io', voterEmail: 'rachel@meridian.io', accountName: 'Meridian Pay', arrCents: 15000000 },
    { voterId: 'tomas@orbitci.dev', voterEmail: 'tomas@orbitci.dev', accountName: 'Orbit CI', arrCents: 4500000 },
  ],
  'custom-role-policies': [
    { voterId: 'hannah@globex.io', voterEmail: 'hannah@globex.io', accountName: 'Globex Corp', arrCents: 20000000 },
    { voterId: 'alex@citadelbank.com', voterEmail: 'alex@citadelbank.com', accountName: 'Citadel Financial', arrCents: 31000000 },
  ],
  'scheduled-csv-exports': [
    { voterId: 'lucas@finlytics.co', voterEmail: 'lucas@finlytics.co', accountName: 'Finlytics', arrCents: 7200000 },
    { voterId: 'grace@metricwave.io', voterEmail: 'grace@metricwave.io', accountName: 'MetricWave', arrCents: 5400000 },
  ],
  'bulk-triage-shortcuts': [
    { voterId: 'priya@fastship.dev', voterEmail: 'priya@fastship.dev', accountName: 'FastShip', arrCents: 8400000 },
    { voterId: 'noah@relay.app', voterEmail: 'noah@relay.app', accountName: 'Relay HQ', arrCents: 4200000 },
    { voterId: 'chloe@pulse.io', voterEmail: 'chloe@pulse.io', accountName: 'Pulse Analytics', arrCents: 6100000 },
  ],
  'terraform-provider-v2': [
    { voterId: 'owen@strataops.io', voterEmail: 'owen@strataops.io', accountName: 'StrataOps', arrCents: 9800000 },
  ],
  'audit-log-streaming': [
    { voterId: 'sofia@shieldsec.io', voterEmail: 'sofia@shieldsec.io', accountName: 'ShieldSec', arrCents: 16500000 },
    { voterId: 'dan@vaultline.io', voterEmail: 'dan@vaultline.io', accountName: 'Vaultline', arrCents: 11200000 },
  ],
}

const DEMO_COMMENTS: Record<string, Array<{ author: string; isOfficial: boolean; body: string }>> = {
  'saml-scim-provisioning': [
    { author: 'Maya Chen (Northstar)', isOfficial: false, body: 'This is the single blocker for our annual SOC 2 rollout across 420 seats.' },
    { author: 'Product Team', isOfficial: true, body: 'In active development! Okta and Entra ID SCIM sync are targeting Q1 2027 beta.' },
  ],
  'signed-webhook-retries': [
    { author: 'Devon Patel (Acme Cloud)', isOfficial: false, body: 'Would love a manual replay button for individual failed events.' },
    { author: 'Platform Engineering', isOfficial: true, body: 'Included in our Q1 spec — both single-event and time-window replay are planned.' },
  ],
  'audit-log-streaming': [
    { author: 'Product Team', isOfficial: true, body: 'Shipped in v1.4! Configure your OTLP or Splunk sink in Workspace Settings.' },
  ],
}

const DEMO_CHANGELOG: ChangelogEntry[] = [
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ChangelogEntry',
    metadata: { name: 'release-audit-streaming' },
    spec: {
      title: 'Immutable Audit Log Streaming',
      summary: 'Stream real-time feedback transitions, votes, and official team updates directly to your SIEM collector with zero third-party SaaS keys.',
      category: 'feature',
      publishedAt: '2026-12-20T16:00:00Z',
      linkedRequests: ['audit-log-streaming'],
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ChangelogEntry',
    metadata: { name: 'release-arr-priority-scoring' },
    spec: {
      title: 'ARR-Weighted Priority Formula',
      summary: 'Leaderboard ranking now combines unique vote breadth with square-root ARR dampening so enterprise accounts inform priority without drowning out broad demand.',
      category: 'improvement',
      publishedAt: '2026-12-12T12:00:00Z',
      linkedRequests: ['scheduled-csv-exports'],
    },
  },
  {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'ChangelogEntry',
    metadata: { name: 'release-dedupe-fix' },
    spec: {
      title: 'Idempotent Upvote Deduplication',
      summary: 'Repeated vote submissions from the same account email now cleanly update ARR value in place under forced Postgres row-level security.',
      category: 'fix',
      publishedAt: '2026-12-03T09:30:00Z',
    },
  },
]

function isAlreadyExists(err: unknown): boolean {
  const msg = err instanceof Error ? err.message.toLowerCase() : String(err).toLowerCase()
  return msg.includes('already exists') || msg.includes('409')
}

export async function seedDemoWorkspace(api: FeedbackAPI): Promise<{ boards: number; requests: number; votes: number; comments: number; changelog: number }> {
  let boards = 0
  let requests = 0
  let votes = 0
  let comments = 0
  let changelog = 0

  for (const board of DEMO_BOARDS) {
    try {
      await api.createBoard(board)
      boards++
    } catch (e) {
      if (!isAlreadyExists(e)) throw e
    }
  }

  for (const req of DEMO_REQUESTS) {
    try {
      await api.createRequest(req)
      requests++
    } catch (e) {
      if (!isAlreadyExists(e)) throw e
    }
  }

  for (const [reqName, voteList] of Object.entries(DEMO_VOTES)) {
    for (const v of voteList) {
      await api.vote(reqName, v)
      votes++
    }
  }

  for (const [reqName, commentList] of Object.entries(DEMO_COMMENTS)) {
    const existing = await api.comments({ request: reqName }).catch(() => ({ comments: [] }))
    const existingBodies = new Set(existing.comments.map(c => c.body))
    for (const c of commentList) {
      if (existingBodies.has(c.body)) continue
      await api.comment(reqName, c)
      comments++
    }
  }

  for (const entry of DEMO_CHANGELOG) {
    try {
      await api.createChangelog(entry)
      changelog++
    } catch (e) {
      if (!isAlreadyExists(e)) throw e
    }
  }

  return { boards, requests, votes, comments, changelog }
}
