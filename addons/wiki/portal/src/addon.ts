import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'wiki.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const spaces: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'spaces' }
export const docpages: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'docpages' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const searchEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'search' }
export const revisionsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'revisions' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }

export const BUILD_NAME = 'wiki'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type Visibility = 'workspace' | 'public' | 'restricted'
export type PageState = 'draft' | 'published' | 'archived'
export type ViewSource = 'console' | 'search' | 'mcp'

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface Space extends KubeObject {
  spec?: {
    displayName?: string
    description?: string
    owner?: string
    visibility?: Visibility
    tags?: string[]
  }
  status?: {
    pageCount?: number
    publishedCount?: number
    totalViews?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface DocPage extends KubeObject {
  spec?: {
    title?: string
    spaceRef?: string
    parentPageRef?: string
    summary?: string
    bodyMarkdown?: string
    author?: string
    state?: PageState
    tags?: string[]
    pinned?: boolean
    lastPublishedAt?: string
  }
  status?: {
    revisionCount?: number
    currentVersion?: number
    viewCount?: number
    lastEditedBy?: string
    lastEditedAt?: string
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface Revision {
  id: string
  pageUID: string
  pageName: string
  spaceRef: string
  version: number
  title: string
  bodyMarkdown: string
  summary: string
  changeNote: string
  editor: string
  createdAt: string
}

export interface SearchHit {
  pageUID: string
  pageName: string
  spaceRef: string
  version: number
  title: string
  summary: string
  snippet: string
  editor: string
  rank: number
  createdAt: string
  readingMinutes: number
}

export interface DiffLine {
  kind: 'equal' | 'added' | 'removed'
  text: string
}

export interface RevisionDiff {
  fromVersion: number
  toVersion: number
  added: number
  removed: number
  unchanged: number
  truncated?: boolean
  lines: DiffLine[]
}

export interface SpaceSummary {
  name: string
  displayName: string
  description?: string
  owner?: string
  visibility?: Visibility
  tags?: string[]
  pageCount: number
  publishedCount: number
  totalViews: number
}

export interface PinnedPageSummary {
  name: string
  title: string
  spaceRef: string
  summary?: string
  state: PageState
  viewCount: number
  currentVersion: number
  readingMinutes: number
}

export interface OverviewResponse {
  totalPages: number
  publishedPages: number
  draftPages: number
  archivedPages: number
  totalSpaces: number
  totalRevisions: number
  totalViews: number
  spaces: SpaceSummary[]
  recentEdits: Revision[]
  pinnedPages: PinnedPageSummary[]
}

export interface RevisionsResponse {
  page: string
  pageUID: string
  revisions: Revision[]
  diff?: RevisionDiff
}

export interface PageStats {
  revisionCount: number
  currentVersion: number
  viewCount: number
  lastEditedBy?: string
  lastEditedAt?: string
}

export interface IntegrationResource {
  name: string
  displayName?: string
  kind?: string
  subtitle?: string
  status?: string
  url?: string
  meta?: Record<string, string>
}

export interface IntegrationStatus {
  addon: string
  group: string
  available: boolean
  count: number
  secondaryCount?: number
  reason?: string
  items: IntegrationResource[]
  secondary?: IntegrationResource[]
}

export interface IntegrationsResponse {
  order: string[]
  integrations: Record<string, IntegrationStatus>
}

export interface WorksuiteExportInput {
  title?: string
  libraryName?: string
  notes?: string
}

export interface CreatedDocRef {
  name: string
  title: string
  uid?: string
}

export interface WorksuiteExportResult {
  available: boolean
  created: boolean
  library: string
  slug: string
  title: string
  document?: CreatedDocRef
  previewMarkdown: string
  reason?: string
  message: string
}

export interface TreeNode {
  page: DocPage
  children: TreeNode[]
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function pluralize(count: number, singular: string, plural?: string): string {
  return count === 1 ? `1 ${singular}` : `${count} ${plural ?? `${singular}s`}`
}

export function slugify(text: string): string {
  return text
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
    .replace(/-+$/g, '')
}

export function parseTags(text: string): string[] {
  return [...new Set(text.split(/[\n,]/).map(t => t.trim()).filter(Boolean))].slice(0, 20)
}

export function estimateReadingMinutes(markdown: string | undefined): number {
  const trimmed = (markdown ?? '').trim()
  if (!trimmed) return 0
  const words = trimmed.split(/\s+/).filter(Boolean).length
  if (words === 0) return 0
  return Math.max(1, Math.ceil(words / 200))
}

const WIKI_LINK_RE = /\[\[([^\]|]+)(?:\|[^\]]+)?\]\]/g

export function extractLinks(markdown: string | undefined): string[] {
  const text = markdown ?? ''
  const seen = new Set<string>()
  const out: string[] = []
  let match: RegExpExecArray | null
  WIKI_LINK_RE.lastIndex = 0
  while ((match = WIKI_LINK_RE.exec(text)) !== null) {
    const target = match[1].trim()
    if (!target) continue
    const key = target.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    out.push(target)
  }
  return out
}

export function buildPageTree(pages: DocPage[]): TreeNode[] {
  const byName = new Map<string, TreeNode>()
  for (const page of pages) {
    const name = page.metadata.name
    if (!name || byName.has(name)) continue
    byName.set(name, { page, children: [] })
  }

  const inCycle = new Set<string>()
  for (const [name] of byName) {
    const visited = new Set<string>()
    let curr: string | undefined = name
    while (curr) {
      if (visited.has(curr)) {
        let loop: string | undefined = curr
        while (loop && !inCycle.has(loop)) {
          inCycle.add(loop)
          loop = byName.get(loop)?.page.spec?.parentPageRef?.trim() || undefined
        }
        break
      }
      visited.add(curr)
      const parent: string | undefined = byName.get(curr)?.page.spec?.parentPageRef?.trim()
      if (!parent || !byName.has(parent) || parent === curr) break
      curr = parent
    }
  }

  const roots: TreeNode[] = []
  for (const [name, node] of byName) {
    const parent = node.page.spec?.parentPageRef?.trim()
    if (!parent || parent === name || !byName.has(parent) || (inCycle.has(name) && inCycle.has(parent))) {
      roots.push(node)
    } else {
      byName.get(parent)!.children.push(node)
    }
  }

  const sortNodes = (list: TreeNode[]) => {
    list.sort((a, b) => {
      const pinDiff = Number(Boolean(b.page.spec?.pinned)) - Number(Boolean(a.page.spec?.pinned))
      if (pinDiff !== 0) return pinDiff
      return (a.page.spec?.title || a.page.metadata.name).localeCompare(b.page.spec?.title || b.page.metadata.name)
    })
    for (const item of list) sortNodes(item.children)
  }
  sortNodes(roots)
  return roots
}

export function pageStateLabel(page: DocPage): string {
  if (page.metadata.deletionTimestamp) return 'Deleting'
  switch (page.spec?.state) {
    case 'published':
      return 'Published'
    case 'archived':
      return 'Archived'
    default:
      return 'Draft'
  }
}

export function pageStateTone(page: DocPage): 'success' | 'warning' | 'danger' | 'muted' {
  if (page.metadata.deletionTimestamp) return 'danger'
  switch (page.spec?.state) {
    case 'published':
      return 'success'
    case 'archived':
      return 'muted'
    default:
      return 'warning'
  }
}

export function visibilityTone(visibility?: Visibility): 'success' | 'warning' | 'muted' {
  if (visibility === 'public') return 'success'
  if (visibility === 'restricted') return 'warning'
  return 'muted'
}

export function newSpace(input: {
  name: string
  displayName: string
  description?: string
  owner?: string
  visibility?: Visibility
  tags?: string[]
}): Space {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Space',
    metadata: { name: input.name },
    spec: {
      displayName: input.displayName,
      description: input.description ?? '',
      owner: input.owner ?? '',
      visibility: input.visibility ?? 'workspace',
      tags: input.tags ?? [],
    },
  }
}

export function newDocPage(input: {
  name: string
  title: string
  spaceRef: string
  parentPageRef?: string
  summary?: string
  bodyMarkdown?: string
  author?: string
  state?: PageState
  tags?: string[]
  pinned?: boolean
}): DocPage {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'DocPage',
    metadata: { name: input.name },
    spec: {
      title: input.title,
      spaceRef: input.spaceRef,
      parentPageRef: input.parentPageRef || undefined,
      summary: input.summary ?? '',
      bodyMarkdown: input.bodyMarkdown ?? '',
      author: input.author ?? '',
      state: input.state ?? 'draft',
      tags: input.tags ?? [],
      pinned: Boolean(input.pinned),
    },
  }
}

export interface DemoPageSeed {
  page: DocPage
  followUpRevisions?: Array<{ title?: string; summary?: string; bodyMarkdown: string; changeNote: string }>
  publish?: boolean
  views?: number
}

export function buildDemoSeed(): { spaces: Space[]; pages: DemoPageSeed[] } {
  const demoSpaces: Space[] = [
    newSpace({
      name: 'engineering',
      displayName: 'Engineering',
      description: 'Architecture decisions, service ownership, and developer guides.',
      owner: 'Platform Team',
      visibility: 'workspace',
      tags: ['architecture', 'backend', 'platform'],
    }),
    newSpace({
      name: 'operations',
      displayName: 'Operations',
      description: 'Runbooks, incident checklists, and deployment playbooks.',
      owner: 'SRE',
      visibility: 'workspace',
      tags: ['sre', 'runbooks', 'playbooks'],
    }),
    newSpace({
      name: 'handbook',
      displayName: 'Company Handbook',
      description: 'Onboarding guides, remote working norms, and team rituals.',
      owner: 'People Ops',
      visibility: 'public',
      tags: ['onboarding', 'culture', 'guides'],
    }),
  ]

  const demoPages: DemoPageSeed[] = [
    {
      page: newDocPage({
        name: 'architecture-overview',
        title: 'Platform Architecture Overview',
        spaceRef: 'engineering',
        summary: 'High-level map of Railgrid workspaces, PostgreSQL storage, and API contracts.',
        bodyMarkdown: `# Platform Architecture Overview

Welcome to the core engineering reference. Our platform pairs declarative workspace objects with workspace-scoped PostgreSQL storage for high-volume queries and immutable history.

## Core Principles

- **Zero external SaaS keys** — every workflow runs self-contained inside the cluster.
- **Workspace isolation** — row-level security enforces strict tenant boundaries on every query.
- **Immutable history** — edits append new versions instead of overwriting prior records.

## Related Reading

- Review [[postgres-replication-guide]] for database failover topology.
- Follow [[incident-response-runbook]] during severity-1 escalations.
- New teammates should start with [[engineering-onboarding]].`,
        author: 'alice@example.org',
        state: 'published',
        tags: ['architecture', 'core'],
        pinned: true,
      }),
      followUpRevisions: [
        {
          changeNote: 'Added zero-keys principle and cross-space wiki links',
          bodyMarkdown: `# Platform Architecture Overview

Welcome to the core engineering reference. Our platform pairs declarative workspace objects with workspace-scoped PostgreSQL storage for high-volume queries, **tsvector** full-text search, and immutable revision history.

## Core Principles

- **Zero external SaaS keys** — every workflow runs self-contained inside the cluster.
- **Workspace isolation** — forced PostgreSQL RLS enforces strict tenant boundaries on every query.
- **Immutable history** — edits append new versions instead of overwriting prior records.

## Key Components

| Component | Responsibility |
| --- | --- |
| Control plane | Stores Space and DocPage objects |
| PostgreSQL | Holds \`wiki_revisions\` and \`wiki_page_views\` |
| Console UI | Light-first reader, editor, and revision diff viewer |

## Related Reading

- Review [[postgres-replication-guide]] for database failover topology.
- Follow [[incident-response-runbook]] during severity-1 escalations.
- New teammates should start with [[engineering-onboarding]].`,
        },
      ],
      publish: true,
      views: 4,
    },
    {
      page: newDocPage({
        name: 'postgres-replication-guide',
        title: 'PostgreSQL Replication & HA Guide',
        spaceRef: 'engineering',
        parentPageRef: 'architecture-overview',
        summary: 'Streaming replication, WAL archiving, and forced RLS operational notes.',
        bodyMarkdown: `# PostgreSQL Replication & HA Guide

This guide covers synchronous and asynchronous streaming replication for production databases powering our internal knowledge base.

## Replication Checklist

1. Verify primary WAL sender slots remain active.
2. Monitor replica lag below 500ms during peak write traffic.
3. Confirm \`relrowsecurity\` and \`relforcerowsecurity\` are enabled on all workspace tables.

## Failover Drill

Promote the standby replica only after fencing the old primary. Cross-check [[incident-response-runbook]] before declaring recovery complete.`,
        author: 'bob@example.org',
        state: 'published',
        tags: ['postgres', 'ha', 'database'],
      }),
      publish: true,
      views: 3,
    },
    {
      page: newDocPage({
        name: 'api-design-standards',
        title: 'API Design Standards',
        spaceRef: 'engineering',
        parentPageRef: 'architecture-overview',
        summary: 'Conventions for resource naming, POST verb envelopes, and error codes.',
        bodyMarkdown: `# API Design Standards

All workspace APIs follow consistent KRM conventions and predictable JSON response envelopes.

## Verb Envelope

Mutating verbs accept \`POST\` only and wrap inputs inside:

\`\`\`json
{
  "input": {
    "title": "Updated Title",
    "changeNote": "Clarify SLA targets"
  }
}
\`\`\`

## Read Endpoints

Read-only queries use \`GET\`, enforce caller authorization via SubjectAccessReview, and return \`{"result": ...}\`.

See [[architecture-overview]] for the full request lifecycle.`,
        author: 'carol@example.org',
        state: 'draft',
        tags: ['api', 'standards'],
      }),
      views: 2,
    },
    {
      page: newDocPage({
        name: 'incident-response-runbook',
        title: 'Incident Response Runbook',
        spaceRef: 'operations',
        summary: 'Step-by-step triage, communications, and postmortem checklist for SEV-1/SEV-2 events.',
        bodyMarkdown: `# Incident Response Runbook

Use this playbook when customer-facing availability or latency crosses SLA thresholds.

## First 10 Minutes

1. Acknowledge the alert and assign an Incident Commander.
2. Open a dedicated incident channel and link affected services.
3. Post the first status update within 15 minutes.

## Mitigation & Verification

- Check database health using [[postgres-replication-guide]].
- Roll back the latest release if error budgets burn faster than 10x baseline.
- Record all timeline events for the follow-up postmortem in [[release-checklist]].`,
        author: 'dave@example.org',
        state: 'published',
        tags: ['sre', 'incident', 'sev1'],
        pinned: true,
      }),
      followUpRevisions: [
        {
          changeNote: 'Tightened first status update target to 10 minutes',
          bodyMarkdown: `# Incident Response Runbook

Use this playbook when customer-facing availability or latency crosses SLA thresholds.

## First 10 Minutes

1. Acknowledge the alert and assign an Incident Commander.
2. Open a dedicated incident channel and link affected services.
3. Post the first status update within **10 minutes**.
4. Confirm read/write latency against the [[postgres-replication-guide]] dashboard.

## Mitigation & Verification

- Check database health using [[postgres-replication-guide]].
- Roll back the latest release if error budgets burn faster than 10x baseline.
- Record all timeline events for the follow-up postmortem in [[release-checklist]].`,
        },
      ],
      publish: true,
      views: 5,
    },
    {
      page: newDocPage({
        name: 'release-checklist',
        title: 'Production Release Checklist',
        spaceRef: 'operations',
        parentPageRef: 'incident-response-runbook',
        summary: 'Pre-flight verification steps before shipping a new release to production.',
        bodyMarkdown: `# Production Release Checklist

Run through each check before promoting a release digest:

- [ ] All Go unit and race-detector tests pass against PostgreSQL.
- [ ] Portal typecheck, Vitest suite, and Vite production bundle pass.
- [ ] Schema migrations are strictly additive once shipped.
- [ ] On-call engineer reviewed [[incident-response-runbook]].`,
        author: 'eve@example.org',
        state: 'published',
        tags: ['release', 'deployment'],
      }),
      publish: true,
      views: 2,
    },
    {
      page: newDocPage({
        name: 'engineering-onboarding',
        title: 'Engineering Onboarding Guide',
        spaceRef: 'handbook',
        summary: 'Your first week checklist: architecture reading, local setup, and first PR.',
        bodyMarkdown: `# Engineering Onboarding Guide

Welcome to the team! Here is how to get productive during your first week.

## Day 1 — Orientation

- Read [[architecture-overview]] to understand workspace boundaries.
- Browse the Operations space and skim [[incident-response-runbook]].

## Day 2-3 — Local Setup

1. Clone the repository and run the test suite.
2. Explore our wiki search bar to find team conventions like [[api-design-standards]].
3. Ship your first small documentation edit or bug fix.`,
        author: 'people@example.org',
        state: 'published',
        tags: ['onboarding', 'handbook'],
        pinned: true,
      }),
      publish: true,
      views: 3,
    },
  ]

  return { spaces: demoSpaces, pages: demoPages }
}
