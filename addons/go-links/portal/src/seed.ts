import { newLinkCollection, newShortLink } from './addon'
import type { GoLinksAPI } from './api'

interface DemoClickPlan {
  linkName: string
  actor: string
  referrer: string
  source: 'console' | 'mcp' | 'api' | 'redirect'
  userAgentGroup: 'desktop' | 'mobile' | 'cli' | 'bot' | 'unknown'
}

const DEMO_COLLECTIONS = [
  {
    name: 'engineering',
    displayName: 'Engineering',
    description: 'Runbooks, architecture docs, dashboards, and repository shortcuts.',
    owner: 'platform-eng',
    icon: 'terminal',
    tags: ['eng', 'platform'],
  },
  {
    name: 'product',
    displayName: 'Product & Design',
    description: 'Roadmaps, design system specs, and customer research hubs.',
    owner: 'product-ops',
    icon: 'sparkles',
    tags: ['product', 'design'],
  },
  {
    name: 'operations',
    displayName: 'Operations',
    description: 'Company handbook, pager schedules, and incident response links.',
    owner: 'sre-team',
    icon: 'shield',
    tags: ['ops', 'handbook'],
  },
]

const DEMO_LINKS = [
  {
    slug: 'handbook',
    title: 'Company Handbook',
    targetURL: 'https://handbook.example.com/getting-started',
    description: 'Onboarding checklist, engineering principles, and workspace policies.',
    collectionRef: 'operations',
    owner: 'people-ops',
    tags: ['onboarding', 'policy'],
    pinned: true,
  },
  {
    slug: 'runbook',
    title: 'On-Call Runbook',
    targetURL: 'https://docs.example.com/sre/on-call-runbook',
    description: 'Escalation paths, triage checklists, and pager handoff guide.',
    collectionRef: 'operations',
    owner: 'sre-team',
    tags: ['sre', 'runbook'],
    pinned: true,
  },
  {
    slug: 'roadmap',
    title: '2027 Product Roadmap',
    targetURL: 'https://linear.app/example/roadmap/2027',
    description: 'Quarterly milestones and committed platform deliverables.',
    collectionRef: 'product',
    owner: 'product-ops',
    tags: ['planning', 'q1'],
    pinned: true,
  },
  {
    slug: 'design-sys',
    title: 'Violet Circuit Design System',
    targetURL: 'https://design.example.com/violet-circuit',
    description: 'Tokens, spacing scales, accessibility specs, and component guidelines.',
    collectionRef: 'product',
    owner: 'design-systems',
    tags: ['ui', 'tokens'],
    pinned: false,
  },
  {
    slug: 'metrics',
    title: 'Production Service Metrics',
    targetURL: 'https://grafana.example.com/d/prod-overview',
    description: 'Golden signals dashboard for latency, errors, and saturation.',
    collectionRef: 'engineering',
    owner: 'platform-eng',
    tags: ['observability', 'grafana'],
    pinned: true,
  },
  {
    slug: 'incidents',
    title: 'Incident Postmortems',
    targetURL: 'https://github.com/example/postmortems',
    description: 'Archive of blameless postmortems and follow-up action items.',
    collectionRef: 'engineering',
    owner: 'sre-team',
    tags: ['incidents', 'rca'],
    pinned: false,
  },
]

const ACTORS = ['alice@example.com', 'bob@example.com', 'carol@example.com', 'dave@example.com', 'maya@example.com', 'sam@example.com']
const REFERRERS = ['slack.com', 'github.com', 'docs.internal', 'linear.app', '']
const SOURCES: Array<'console' | 'mcp' | 'api' | 'redirect'> = ['console', 'redirect', 'mcp', 'api']
const UA_GROUPS: Array<'desktop' | 'mobile' | 'cli'> = ['desktop', 'desktop', 'mobile', 'cli']

export interface SeedSummary {
  collectionsCreated: number
  linksCreated: number
  clicksRecorded: number
}

export async function seedDemoWorkspace(api: GoLinksAPI): Promise<SeedSummary> {
  const existingCollections = await api.listCollections()
  const existingColNames = new Set(existingCollections.map(c => c.metadata.name))
  let collectionsCreated = 0

  for (const col of DEMO_COLLECTIONS) {
    if (existingColNames.has(col.name)) continue
    await api.createCollection(newLinkCollection(col))
    collectionsCreated++
  }

  const existingLinks = await api.listLinks()
  const existingLinkNames = new Set(existingLinks.map(l => l.metadata.name))
  let linksCreated = 0

  for (const link of DEMO_LINKS) {
    if (existingLinkNames.has(link.slug)) continue
    await api.createLink(newShortLink(link))
    linksCreated++
  }

  const plan: DemoClickPlan[] = []
  DEMO_LINKS.forEach((link, linkIdx) => {
    const count = 8 - linkIdx
    for (let i = 0; i < count; i++) {
      plan.push({
        linkName: link.slug,
        actor: ACTORS[(linkIdx * 3 + i) % ACTORS.length],
        referrer: REFERRERS[(linkIdx + i) % REFERRERS.length],
        source: SOURCES[(linkIdx + i * 2) % SOURCES.length],
        userAgentGroup: UA_GROUPS[(linkIdx + i) % UA_GROUPS.length],
      })
    }
  })

  let clicksRecorded = 0
  for (const item of plan) {
    try {
      await api.recordClick(item.linkName, {
        actor: item.actor,
        referrer: item.referrer,
        source: item.source,
        userAgentGroup: item.userAgentGroup,
      })
      clicksRecorded++
    } catch {
      // Skip if an existing link is archived or expired.
    }
  }

  return { collectionsCreated, linksCreated, clicksRecorded }
}
