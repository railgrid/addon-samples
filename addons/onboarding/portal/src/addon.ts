// What this add-on is, for its pages: the API they read and write, and the
// name its custom element is defined under.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'onboarding.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const onboardingPlans: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'onboardingplans' }
export const onboardingJourneys: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'onboardingjourneys' }

// Backend workspace endpoints (backend.go).
export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const journeyDetailEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'journey-detail' }
export const tasksEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'tasks' }
export const integrationsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'integrations' }
export const exportEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'export' }

export const BUILD_NAME = 'onboarding'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type OnboardingKind = 'employee' | 'customer' | 'contractor' | 'partner'
export type OnboardingPhase = 'pre_start' | 'day_1' | 'week_1' | 'day_30' | 'day_90'
export type JourneyState = 'planned' | 'active' | 'completed' | 'paused' | 'cancelled'
export type JourneyHealth = 'on_track' | 'at_risk' | 'blocked'
export type TaskStatus = 'pending' | 'in_progress' | 'completed' | 'skipped'
export type ActionHint = '' | 'worksuite_doc' | 'provision_sandbox' | 'code_pr' | 'schedule_kickoff' | 'crm_sync'

export const ACTION_HINTS: Array<{ value: ActionHint; label: string }> = [
  { value: '', label: 'No action hint' },
  { value: 'worksuite_doc', label: 'Worksuite Doc' },
  { value: 'provision_sandbox', label: 'Provision Sandbox' },
  { value: 'code_pr', label: 'Track First PR' },
  { value: 'schedule_kickoff', label: 'Schedule Kickoff' },
  { value: 'crm_sync', label: 'CRM Account Sync' },
]

export const HEALTH_OPTIONS: Array<{ value: JourneyHealth; label: string }> = [
  { value: 'on_track', label: 'On Track' },
  { value: 'at_risk', label: 'At Risk' },
  { value: 'blocked', label: 'Blocked' },
]

export const PHASES: Array<{ value: OnboardingPhase; label: string }> = [
  { value: 'pre_start', label: 'Pre-Start' },
  { value: 'day_1', label: 'Day 1' },
  { value: 'week_1', label: 'Week 1' },
  { value: 'day_30', label: 'Day 30' },
  { value: 'day_90', label: 'Day 90' },
]

export const KINDS: Array<{ value: OnboardingKind; label: string }> = [
  { value: 'employee', label: 'Employee' },
  { value: 'customer', label: 'Customer' },
  { value: 'contractor', label: 'Contractor' },
  { value: 'partner', label: 'Partner' },
]

export const JOURNEY_STATES: Array<{ value: JourneyState; label: string }> = [
  { value: 'planned', label: 'Planned' },
  { value: 'active', label: 'Active' },
  { value: 'completed', label: 'Completed' },
  { value: 'paused', label: 'Paused' },
  { value: 'cancelled', label: 'Cancelled' },
]

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface PlanTask {
  id: string
  title: string
  description?: string
  phase: OnboardingPhase
  ownerRole: string
  dayOffset: number
  required?: boolean
  linkUrl?: string
  actionHint?: ActionHint
}

export interface OnboardingPlan extends KubeObject {
  spec?: {
    displayName?: string
    slug?: string
    kind?: OnboardingKind
    department?: string
    ownerEmail?: string
    description?: string
    durationDays?: number
    active?: boolean
    tasks?: PlanTask[]
  }
  status?: {
    observedGeneration?: number
    taskCount?: number
    requiredCount?: number
    journeyCount?: number
    activeJourneyCount?: number
    avgCompletionBps?: number
    conditions?: Condition[]
  }
}

export interface OnboardingJourney extends KubeObject {
  spec?: {
    planRef?: string
    subjectName?: string
    subjectEmail?: string
    kind?: OnboardingKind
    department?: string
    managerEmail?: string
    buddyEmail?: string
    startDate?: string
    targetDate?: string
    state?: JourneyState
    notes?: string
    welcomeDocRef?: string
    sandboxInstanceRef?: string
    sandboxTemplateRef?: string
    repositoryRef?: string
    crmAccountRef?: string
  }
  status?: {
    observedGeneration?: number
    totalTasks?: number
    completedTasks?: number
    skippedTasks?: number
    pendingTasks?: number
    overdueTasks?: number
    requiredRemaining?: number
    progressBps?: number
    health?: JourneyHealth
    welcomeDocRef?: string
    sandboxInstanceRef?: string
    conditions?: Condition[]
  }
}

export interface MaterializedTask {
  id: string
  journeyUid: string
  journeyName: string
  planName: string
  sortOrder: number
  taskKey: string
  title: string
  description?: string
  phase: OnboardingPhase
  ownerRole: string
  assigneeEmail?: string
  dueDate: string
  required: boolean
  linkUrl?: string
  status: TaskStatus
  completedBy?: string
  completedAt?: string
  note?: string
  daysOverdue: number
  isOverdue: boolean
}

export interface JourneyMetrics {
  totalTasks: number
  completedTasks: number
  skippedTasks: number
  pendingTasks: number
  inProgressTasks: number
  overdueTasks: number
  requiredOverdue?: number
  dueWithin7Days: number
  requiredRemaining: number
  progressBps: number
  onTimeDoneCount: number
  doneCount: number
  onTimeBps: number
}

export interface JourneySummary {
  name: string
  planRef: string
  subjectName: string
  subjectEmail?: string
  kind: OnboardingKind
  department?: string
  managerEmail?: string
  buddyEmail?: string
  startDate: string
  targetDate?: string
  state: JourneyState
  health?: JourneyHealth
  totalTasks: number
  completedTasks: number
  skippedTasks: number
  pendingTasks: number
  overdueTasks: number
  requiredOverdue?: number
  dueWithin7Days: number
  requiredRemaining: number
  progressBps: number
  welcomeDocRef?: string
  sandboxInstanceRef?: string
  repositoryRef?: string
  crmAccountRef?: string
}

export interface CohortSummary {
  cohort: string
  label: string
  journeyCount: number
  completedCount: number
  avgProgressBps: number
  completionRateBps: number
}

export interface OverviewPhaseSummary {
  phase: OnboardingPhase
  label: string
  totalTasks: number
  completedTasks: number
  skippedTasks: number
  pendingTasks: number
  overdueTasks: number
  progressBps: number
}

export interface KindBreakdown {
  kind: OnboardingKind
  journeyCount: number
  activeCount: number
  completedCount: number
  avgProgressBps: number
}

export interface OverviewKPIs {
  totalJourneys: number
  activeJourneys: number
  completedJourneys: number
  completionRateBps: number
  cohortCompletionRateBps?: number
  onTrackCount?: number
  atRiskCount?: number
  blockedCount?: number
  onTimeBps: number
  overdueTasks: number
  dueWithin7Days: number
  activePlans: number
  totalPlans: number
  avgCompletionDays: number
}

export interface OverviewData {
  today: string
  kpis: OverviewKPIs
  kindBreakdown: KindBreakdown[]
  phaseBreakdown?: OverviewPhaseSummary[]
  cohortBreakdown?: CohortSummary[]
  activeJourneys: JourneySummary[]
  overdueRadar: MaterializedTask[]
}

export interface PhaseGroup {
  phase: OnboardingPhase
  label: string
  totalTasks: number
  completedTasks: number
  skippedTasks: number
  overdueTasks: number
  progressBps: number
  tasks: MaterializedTask[]
}

export interface JourneyDetailData {
  today: string
  journey: OnboardingJourney
  plan: OnboardingPlan | null
  metrics: JourneyMetrics
  health?: JourneyHealth
  phases: PhaseGroup[]
  tasks: MaterializedTask[]
}

export interface IntegrationsData {
  infrastructure: {
    available: boolean
    reason?: string
    templateCount: number
    instanceCount: number
    templates: Array<{ name: string; displayName: string; description?: string; category?: string }>
    instances: Array<{ name: string; template?: string; status?: string; url?: string }>
  }
  code: {
    available: boolean
    reason?: string
    repositoryCount: number
    pullRequestCount: number
    repositories: Array<{ name: string; displayName: string; defaultBranch?: string; url?: string; status?: string }>
    pullRequests: Array<{ name: string; title: string; repository?: string; state?: string; author?: string; url?: string }>
  }
  worksuite: {
    available: boolean
    reason?: string
    documentCount: number
    libraryCount: number
    libraries: Array<{ name: string; displayName: string }>
    documents: Array<{ name: string; title: string }>
  }
  planner: {
    available: boolean
    reason?: string
    boardCount: number
    issueCount: number
    boards: Array<{ name: string; displayName: string }>
    issues: Array<{ name: string; title: string; status?: string; board?: string }>
  }
  agents: {
    available: boolean
    reason?: string
    agentCount: number
    agents: Array<{ name: string; displayName: string; description?: string; tags?: string[] }>
  }
}

export interface TasksResponse {
  today: string
  tasks: MaterializedTask[]
}

export function formatBpsPercent(bps: number | undefined): string {
  const safe = Math.max(0, Math.min(10000, Math.round(bps ?? 0)))
  const whole = Math.floor(safe / 100)
  const tenths = Math.floor((safe % 100) / 10)
  return tenths === 0 ? `${whole}%` : `${whole}.${tenths}%`
}

export function phaseLabel(phase: string | undefined): string {
  return PHASES.find(p => p.value === phase)?.label ?? (phase || 'Day 1').replace(/_/g, ' ')
}

export function kindLabel(kind: string | undefined): string {
  return KINDS.find(k => k.value === kind)?.label ?? 'Employee'
}

export function stateLabel(state: string | undefined): string {
  const s = (state || 'active').toLowerCase()
  return s.charAt(0).toUpperCase() + s.slice(1)
}

export function stateTone(state: string | undefined): 'success' | 'warning' | 'danger' | 'muted' {
  switch ((state || '').toLowerCase()) {
    case 'active':
    case 'completed':
      return 'success'
    case 'planned':
    case 'paused':
      return 'warning'
    case 'cancelled':
      return 'danger'
    default:
      return 'muted'
  }
}

export function healthLabel(health: string | undefined): string {
  switch (health) {
    case 'blocked':
      return 'Blocked'
    case 'at_risk':
      return 'At Risk'
    default:
      return 'On Track'
  }
}

export function healthTone(health: string | undefined): 'success' | 'warning' | 'danger' {
  switch (health) {
    case 'blocked':
      return 'danger'
    case 'at_risk':
      return 'warning'
    default:
      return 'success'
  }
}

export function formatDayOffset(offset: number | undefined): string {
  const n = Math.round(offset ?? 0)
  if (n === 0) return 'D0'
  return n > 0 ? `D+${n}` : `D${n}`
}

export function actionHintLabel(hint: string | undefined): string {
  return ACTION_HINTS.find(h => h.value === hint)?.label ?? ''
}

export function taskStatusLabel(status: string | undefined): string {
  switch (status) {
    case 'in_progress':
      return 'In Progress'
    case 'completed':
      return 'Completed'
    case 'skipped':
      return 'Skipped'
    default:
      return 'Pending'
  }
}

export function pluralize(count: number, singular: string, plural?: string): string {
  const word = count === 1 ? singular : (plural ?? `${singular}s`)
  return `${count} ${word}`
}

const MONTH_NAMES = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']

export function formatShortDate(value: string | undefined): string {
  if (!value) return '—'
  const datePart = value.slice(0, 10)
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(datePart)
  if (!match) return value
  const year = Number(match[1])
  const monthIdx = Number(match[2]) - 1
  const day = Number(match[3])
  if (monthIdx < 0 || monthIdx > 11 || day < 1 || day > 31) return value
  return `${MONTH_NAMES[monthIdx]} ${day}, ${year}`
}

export function todayISO(): string {
  return new Date().toISOString().slice(0, 10)
}

export function shiftDateISO(dateStr: string, days: number): string {
  const base = /^\d{4}-\d{2}-\d{2}$/.test(dateStr) ? new Date(`${dateStr}T00:00:00Z`) : new Date()
  base.setUTCDate(base.getUTCDate() + days)
  return base.toISOString().slice(0, 10)
}

export function slugify(text: string): string {
  const s = text
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48)
  return s || 'item'
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/

export function incompleteTasksInPhase(phase: Pick<PhaseGroup, 'tasks'>): MaterializedTask[] {
  return (phase.tasks ?? []).filter(t => t.status !== 'completed' && t.status !== 'skipped')
}

export function buildDuplicatePlan(source: OnboardingPlan, existingNames: Iterable<string>): OnboardingPlan {
  const taken = new Set(Array.from(existingNames, n => n.toLowerCase()))
  const baseSlug = slugify(`${source.metadata.name}-copy`).slice(0, 42)
  let name = baseSlug
  let attempt = 2
  while (taken.has(name.toLowerCase())) {
    name = `${baseSlug.slice(0, 38)}-${attempt}`
    attempt++
  }
  const origDisplay = source.spec?.displayName?.trim() || source.metadata.name
  const tasks = (source.spec?.tasks ?? []).map(t => ({ ...t }))
  return {
    metadata: { name },
    spec: {
      displayName: `${origDisplay} (Copy)`,
      slug: name,
      kind: source.spec?.kind ?? 'employee',
      department: source.spec?.department,
      ownerEmail: source.spec?.ownerEmail,
      description: source.spec?.description,
      durationDays: source.spec?.durationDays ?? 30,
      active: source.spec?.active ?? true,
      tasks,
    },
  }
}

export function buildJourneyChecklistMarkdown(detail: JourneyDetailData): string {
  const j = detail.journey
  const subject = j.spec?.subjectName || j.metadata.name
  const lines: string[] = [
    `# 30-60-90 Day Plan: ${subject}`,
    '',
    `- **Journey:** \`${j.metadata.name}\``,
    `- **Track:** ${kindLabel(j.spec?.kind)}`,
    `- **Playbook:** \`${j.spec?.planRef || '—'}\``,
    `- **Start Date:** ${j.spec?.startDate || '—'}`,
    `- **Target Date:** ${j.spec?.targetDate || '—'}`,
    `- **Health:** ${healthLabel(detail.health ?? j.status?.health)}`,
    `- **Progress:** ${formatBpsPercent(detail.metrics.progressBps)} (${detail.metrics.completedTasks + detail.metrics.skippedTasks}/${detail.metrics.totalTasks})`,
  ]
  if (j.spec?.managerEmail) lines.push(`- **Manager / Owner:** ${j.spec.managerEmail}`)
  if (j.spec?.buddyEmail) lines.push(`- **Buddy / SE:** ${j.spec.buddyEmail}`)
  lines.push('')
  for (const phase of detail.phases) {
    if (phase.tasks.length === 0) continue
    lines.push(`## ${phase.label} (${phase.completedTasks + phase.skippedTasks}/${phase.totalTasks})`, '')
    for (const task of phase.tasks) {
      const box = task.status === 'completed' ? '[x]' : task.status === 'skipped' ? '[-]' : '[ ]'
      const req = task.required ? ' *(Required)*' : ''
      const due = task.dueDate ? ` — due ${task.dueDate}` : ''
      const owner = task.assigneeEmail ? `${task.ownerRole} (${task.assigneeEmail})` : task.ownerRole
      lines.push(`- ${box} **${task.title}**${req} · ${owner}${due}`)
    }
    lines.push('')
  }
  return lines.join('\n')
}

export interface OwnerBottleneck {
  owner: string
  overdueCount: number
  requiredOverdueCount: number
  maxDaysOverdue: number
  journeyNames: string[]
}

export function computeOwnerBottlenecks(tasks: readonly MaterializedTask[], limit = 5): OwnerBottleneck[] {
  const map = new Map<string, { owner: string; overdueCount: number; requiredOverdueCount: number; maxDaysOverdue: number; journeys: Set<string> }>()
  for (const t of tasks) {
    if (!t.isOverdue || t.status === 'completed' || t.status === 'skipped') continue
    const owner = (t.assigneeEmail || t.ownerRole || 'Unassigned').trim()
    let entry = map.get(owner)
    if (!entry) {
      entry = { owner, overdueCount: 0, requiredOverdueCount: 0, maxDaysOverdue: 0, journeys: new Set() }
      map.set(owner, entry)
    }
    entry.overdueCount++
    if (t.required) entry.requiredOverdueCount++
    if (t.daysOverdue > entry.maxDaysOverdue) entry.maxDaysOverdue = t.daysOverdue
    if (t.journeyName) entry.journeys.add(t.journeyName)
  }
  return Array.from(map.values())
    .map(e => ({
      owner: e.owner,
      overdueCount: e.overdueCount,
      requiredOverdueCount: e.requiredOverdueCount,
      maxDaysOverdue: e.maxDaysOverdue,
      journeyNames: Array.from(e.journeys).sort(),
    }))
    .sort((a, b) => {
      if (b.requiredOverdueCount !== a.requiredOverdueCount) return b.requiredOverdueCount - a.requiredOverdueCount
      if (b.overdueCount !== a.overdueCount) return b.overdueCount - a.overdueCount
      if (b.maxDaysOverdue !== a.maxDaysOverdue) return b.maxDaysOverdue - a.maxDaysOverdue
      return a.owner.localeCompare(b.owner)
    })
    .slice(0, Math.max(1, limit))
}

export interface JourneyTimeline {
  startDate: string
  targetDate: string
  today: string
  totalDays: number
  elapsedDays: number
  remainingDays: number
  elapsedPct: number
  day30Pct: number | null
  phase: 'upcoming' | 'in_progress' | 'past_target' | 'completed'
  label: string
}

function parseUTCDateMs(dateStr: string | undefined): number | null {
  if (!dateStr) return null
  const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(dateStr)
  if (!m) return null
  const ms = Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
  return Number.isNaN(ms) ? null : ms
}

export function computeJourneyTimeline(
  startDate: string | undefined,
  targetDate: string | undefined,
  today: string | undefined,
  state?: string,
): JourneyTimeline | null {
  const startMs = parseUTCDateMs(startDate)
  const targetMs = parseUTCDateMs(targetDate)
  const todayMs = parseUTCDateMs(today) ?? Date.now()
  if (startMs === null || targetMs === null || targetMs <= startMs) return null

  const dayMs = 86_400_000
  const totalDays = Math.max(1, Math.round((targetMs - startMs) / dayMs))
  const elapsedDays = Math.round((todayMs - startMs) / dayMs)
  const remainingDays = Math.round((targetMs - todayMs) / dayMs)
  const elapsedPct = Math.max(0, Math.min(100, Math.round((elapsedDays / totalDays) * 100)))
  const day30Pct = totalDays > 30 ? Math.round((30 / totalDays) * 100) : null

  let phase: JourneyTimeline['phase']
  let label: string
  if ((state || '').toLowerCase() === 'completed') {
    phase = 'completed'
    label = `Completed · ${totalDays}d plan`
  } else if (elapsedDays < 0) {
    phase = 'upcoming'
    label = `Starts in ${pluralize(Math.abs(elapsedDays), 'day')}`
  } else if (remainingDays < 0) {
    phase = 'past_target'
    label = `${pluralize(Math.abs(remainingDays), 'day')} past target`
  } else if (remainingDays === 0) {
    phase = 'in_progress'
    label = 'Target date is today'
  } else {
    phase = 'in_progress'
    label = `Day ${elapsedDays} of ${totalDays} · ${pluralize(remainingDays, 'day')} remaining`
  }

  return {
    startDate: startDate!.slice(0, 10),
    targetDate: targetDate!.slice(0, 10),
    today: (today || todayISO()).slice(0, 10),
    totalDays,
    elapsedDays,
    remainingDays,
    elapsedPct,
    day30Pct,
    phase,
    label,
  }
}

export function buildWeeklyLaunchDigestMarkdown(overview: OverviewData): string {
  const k = overview.kpis
  const onTrack = k.onTrackCount ?? 0
  const atRisk = k.atRiskCount ?? 0
  const blocked = k.blockedCount ?? 0
  const bottlenecks = computeOwnerBottlenecks(overview.overdueRadar ?? [], 5)
  const needsAttention = overview.activeJourneys.filter(j => j.health === 'blocked' || j.health === 'at_risk')
  const healthy = overview.activeJourneys.filter(j => j.health !== 'blocked' && j.health !== 'at_risk' && j.state !== 'completed')

  const lines: string[] = [
    `# Weekly Onboarding Launch Digest — ${overview.today}`,
    '',
    '## Executive Snapshot',
    '',
    '| Metric | Value |',
    '| --- | --- |',
    `| Active Journeys | ${k.activeJourneys} |`,
    `| Completed Journeys | ${k.completedJourneys} |`,
    `| Avg Task Completion | ${formatBpsPercent(k.completionRateBps)} |`,
    `| Cohort Completion | ${formatBpsPercent(k.cohortCompletionRateBps)} |`,
    `| Health Breakdown | ${onTrack} On Track · ${atRisk} At Risk · ${blocked} Blocked |`,
    `| Overdue Tasks | ${k.overdueTasks} |`,
    `| Due in 7 Days | ${k.dueWithin7Days} |`,
    '',
  ]

  if (needsAttention.length > 0) {
    lines.push('## Blocked & At-Risk Launches', '', '| Subject | Track | Health | Progress | Overdue |', '| --- | --- | --- | --- | --- |')
    for (const j of needsAttention) {
      lines.push(`| ${j.subjectName} | ${kindLabel(j.kind)} | ${healthLabel(j.health)} | ${formatBpsPercent(j.progressBps)} | ${j.overdueTasks} |`)
    }
    lines.push('')
  }

  if (bottlenecks.length > 0) {
    lines.push('## Top Owner Bottlenecks', '', '| Owner | Overdue | Required Overdue | Max Days Late | Journeys |', '| --- | --- | --- | --- | --- |')
    for (const b of bottlenecks) {
      lines.push(`| ${b.owner} | ${b.overdueCount} | ${b.requiredOverdueCount} | ${b.maxDaysOverdue}d | ${b.journeyNames.join(', ')} |`)
    }
    lines.push('')
  }

  if (healthy.length > 0) {
    lines.push('## On-Track Active Launches', '')
    for (const j of healthy) {
      lines.push(`- **${j.subjectName}** (${kindLabel(j.kind)}) — ${formatBpsPercent(j.progressBps)} complete`)
    }
    lines.push('')
  }

  if ((overview.phaseBreakdown ?? []).length > 0) {
    lines.push('## Phase Progress', '', '| Phase | Done / Total | Progress | Overdue |', '| --- | --- | --- | --- |')
    for (const p of overview.phaseBreakdown ?? []) {
      lines.push(`| ${p.label} | ${p.completedTasks + p.skippedTasks}/${p.totalTasks} | ${formatBpsPercent(p.progressBps)} | ${p.overdueTasks} |`)
    }
    lines.push('')
  }

  lines.push('---', '_Generated by Railgrid Onboarding._')
  return lines.join('\n')
}

export interface PlaybookExportPayload {
  schemaVersion: 1
  name: string
  spec: {
    displayName: string
    kind: OnboardingKind
    department?: string
    ownerEmail?: string
    description?: string
    durationDays: number
    active: boolean
    tasks: PlanTask[]
  }
}

export function exportPlaybookJSON(plan: OnboardingPlan): string {
  const payload: PlaybookExportPayload = {
    schemaVersion: 1,
    name: plan.metadata.name,
    spec: {
      displayName: plan.spec?.displayName || plan.metadata.name,
      kind: plan.spec?.kind ?? 'employee',
      ...(plan.spec?.department ? { department: plan.spec.department } : {}),
      ...(plan.spec?.ownerEmail ? { ownerEmail: plan.spec.ownerEmail } : {}),
      ...(plan.spec?.description ? { description: plan.spec.description } : {}),
      durationDays: plan.spec?.durationDays ?? 30,
      active: plan.spec?.active ?? true,
      tasks: (plan.spec?.tasks ?? []).map(t => ({
        id: t.id,
        title: t.title,
        ...(t.description ? { description: t.description } : {}),
        phase: t.phase,
        ownerRole: t.ownerRole,
        dayOffset: t.dayOffset,
        required: !!t.required,
        ...(t.linkUrl ? { linkUrl: t.linkUrl } : {}),
        ...(t.actionHint ? { actionHint: t.actionHint } : {}),
      })),
    },
  }
  return JSON.stringify(payload, null, 2)
}

export type PlaybookImportValidation =
  | { ok: true; plan: OnboardingPlan }
  | { ok: false; errors: string[] }

const VALID_KIND_SET = new Set<string>(KINDS.map(k => k.value))
const VALID_PHASE_SET = new Set<string>(PHASES.map(p => p.value))
const VALID_HINT_SET = new Set<string>(ACTION_HINTS.map(h => h.value))

function isSafeHttpURL(raw: string): boolean {
  try {
    const parsed = new URL(raw)
    return (parsed.protocol === 'http:' || parsed.protocol === 'https:') && !!parsed.hostname
  } catch {
    return false
  }
}

export function parseAndValidatePlaybookImport(raw: string, existingNames: Iterable<string> = []): PlaybookImportValidation {
  let data: unknown
  try {
    data = JSON.parse(raw)
  } catch {
    return { ok: false, errors: ['Invalid JSON syntax.'] }
  }
  if (!data || typeof data !== 'object' || Array.isArray(data)) {
    return { ok: false, errors: ['Root JSON value must be an object.'] }
  }
  const root = data as Record<string, unknown>
  const specObj = (root.spec && typeof root.spec === 'object' && !Array.isArray(root.spec) ? root.spec : root) as Record<string, unknown>
  const errors: string[] = []

  const displayName = typeof specObj.displayName === 'string' ? specObj.displayName.trim() : ''
  if (!displayName) errors.push('spec.displayName is required.')
  if (displayName.length > 128) errors.push('spec.displayName must be 128 characters or fewer.')

  const kindRaw = typeof specObj.kind === 'string' && specObj.kind.trim() ? specObj.kind.trim() : 'employee'
  if (!VALID_KIND_SET.has(kindRaw)) {
    errors.push(`Invalid kind "${kindRaw}"; must be employee, customer, contractor, or partner.`)
  }

  let durationDays = 30
  if (specObj.durationDays !== undefined) {
    if (typeof specObj.durationDays !== 'number' || !Number.isFinite(specObj.durationDays) || specObj.durationDays < 1 || specObj.durationDays > 365) {
      errors.push('spec.durationDays must be a number between 1 and 365.')
    } else {
      durationDays = Math.round(specObj.durationDays)
    }
  }

  const rawTasks = specObj.tasks
  const tasks: PlanTask[] = []
  const seenIDs = new Set<string>()
  if (!Array.isArray(rawTasks) || rawTasks.length === 0) {
    errors.push('spec.tasks must be a non-empty array.')
  } else if (rawTasks.length > 100) {
    errors.push('spec.tasks cannot exceed 100 items.')
  } else {
    rawTasks.forEach((entry, idx) => {
      if (!entry || typeof entry !== 'object' || Array.isArray(entry)) {
        errors.push(`Task ${idx + 1} must be an object.`)
        return
      }
      const t = entry as Record<string, unknown>
      const title = typeof t.title === 'string' ? t.title.trim() : ''
      if (!title) errors.push(`Task ${idx + 1} is missing a title.`)
      const phase = typeof t.phase === 'string' && t.phase.trim() ? t.phase.trim() : 'day_1'
      if (!VALID_PHASE_SET.has(phase)) errors.push(`Task ${idx + 1} has invalid phase "${phase}".`)
      const ownerRole = typeof t.ownerRole === 'string' && t.ownerRole.trim() ? t.ownerRole.trim() : 'Manager'

      let dayOffset = 0
      if (t.dayOffset !== undefined) {
        if (typeof t.dayOffset !== 'number' || !Number.isFinite(t.dayOffset) || t.dayOffset < -14 || t.dayOffset > 180) {
          errors.push(`Task ${idx + 1} dayOffset must be between -14 and 180.`)
        } else {
          dayOffset = Math.round(t.dayOffset)
        }
      }

      const linkUrl = typeof t.linkUrl === 'string' ? t.linkUrl.trim() : ''
      if (linkUrl && !isSafeHttpURL(linkUrl)) {
        errors.push(`Task ${idx + 1} linkUrl must use http:// or https://.`)
      }

      const actionHint = typeof t.actionHint === 'string' ? t.actionHint.trim() : ''
      if (actionHint && !VALID_HINT_SET.has(actionHint)) {
        errors.push(`Task ${idx + 1} has invalid actionHint "${actionHint}".`)
      }

      const rawId = typeof t.id === 'string' && t.id.trim() ? t.id.trim() : title
      const baseId = slugify(rawId).replace(/[^a-z0-9_-]/g, '-').slice(0, 48) || `task-${idx + 1}`
      const id = seenIDs.has(baseId) ? `${baseId.slice(0, 42)}-${idx + 1}` : baseId
      seenIDs.add(id)

      tasks.push({
        id,
        title,
        ...(typeof t.description === 'string' && t.description.trim() ? { description: t.description.trim() } : {}),
        phase: phase as OnboardingPhase,
        ownerRole,
        dayOffset,
        required: !!t.required,
        ...(linkUrl ? { linkUrl } : {}),
        ...(actionHint ? { actionHint: actionHint as ActionHint } : {}),
      })
    })
  }

  if (errors.length > 0) return { ok: false, errors }

  const taken = new Set(Array.from(existingNames, n => n.toLowerCase()))
  const preferredName = typeof root.name === 'string' && root.name.trim() ? root.name.trim() : displayName
  const baseSlug = slugify(preferredName).slice(0, 42)
  let name = baseSlug
  let attempt = 2
  while (taken.has(name.toLowerCase())) {
    name = `${baseSlug.slice(0, 38)}-${attempt}`
    attempt++
  }

  return {
    ok: true,
    plan: {
      metadata: { name },
      spec: {
        displayName,
        slug: name,
        kind: kindRaw as OnboardingKind,
        ...(typeof specObj.department === 'string' && specObj.department.trim() ? { department: specObj.department.trim() } : {}),
        ...(typeof specObj.ownerEmail === 'string' && specObj.ownerEmail.trim() ? { ownerEmail: specObj.ownerEmail.trim() } : {}),
        ...(typeof specObj.description === 'string' && specObj.description.trim() ? { description: specObj.description.trim() } : {}),
        durationDays,
        active: specObj.active === undefined ? true : !!specObj.active,
        tasks,
      },
    },
  }
}
