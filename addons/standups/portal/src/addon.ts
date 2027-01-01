import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'standups.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const standupTeams: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'standupteams' }
export const checkinPrompts: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'checkinprompts' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const teamDetailEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'team-detail' }
export const blockersEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'blockers' }
export const digestEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'digest' }
export const exportEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'export' }

export const BUILD_NAME = 'standups'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface TeamMember {
  name: string
  email: string
  role?: string
}

export interface StandupTeam extends KubeObject {
  spec?: {
    displayName?: string
    slug?: string
    timezone?: string
    scheduleDays?: number[]
    promptHour?: number
    members?: TeamMember[]
    leadEmail?: string
    active?: boolean
    notes?: string
  }
  status?: {
    memberCount?: number
    promptCount?: number
    openBlockerCount?: number
    entriesToday?: number
    participationBps7d?: number
    avgMoodScoreBps?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface PromptQuestion {
  id: string
  text: string
  required?: boolean
  kind?: 'text' | 'blocker' | 'mood'
}

export interface CheckinPrompt extends KubeObject {
  spec?: {
    teamRef?: string
    title?: string
    cadence?: 'daily' | 'weekly' | 'retro'
    questions?: PromptQuestion[]
    active?: boolean
  }
  status?: {
    entryCount?: number
    lastEntryDate?: string
    participationBps30d?: number
    observedGeneration?: number
    conditions?: Condition[]
  }
}

export interface StandupEntry {
  id: string
  teamUid: string
  teamName: string
  promptUid: string
  promptName: string
  entryDate: string
  authorName: string
  authorEmail: string
  yesterday: string
  today: string
  answers: Record<string, string>
  blockerText: string
  hasBlocker: boolean
  blockerStatus: 'none' | 'open' | 'escalated' | 'resolved'
  blockerOwner: string
  blockerEscalatedAt?: string
  blockerResolvedAt?: string
  blockerResolution: string
  mood: number
  submittedAt: string
  updatedAt: string
  ageHours?: number
  resolutionHours?: number
}

export interface TeamSummary {
  name: string
  uid: string
  displayName: string
  slug: string
  timezone: string
  scheduleDays: number[]
  promptHour: number
  leadEmail: string
  active: boolean
  memberCount: number
  promptCount: number
  entriesToday: number
  expectedToday: number
  openBlockerCount: number
  escalatedCount: number
  participationBps7d: number
  avgMoodScoreBps: number
  topStreakDays: number
  todayDate: string
}

export interface OverviewKPIs {
  activeTeams: number
  totalTeams: number
  totalMembers: number
  entriesToday: number
  expectedToday: number
  participationBps7d: number
  openBlockers: number
  escalatedBlockers: number
  activeBlockers: number
  resolvedBlockers: number
  avgMoodScoreBps: number
}

export interface OverviewResponse {
  date: string
  kpis: OverviewKPIs
  teams: TeamSummary[]
  todayFeed: StandupEntry[]
  activeBlockers: StandupEntry[]
}

export interface MemberMetrics {
  name: string
  email: string
  role: string
  submittedToday: boolean
  streakDays: number
  entries7d: number
  expectedDays7d: number
  participationBps7d: number
  entries30d: number
  expectedDays30d: number
  participationBps30d: number
  avgMoodScoreBps: number
  openBlockers: number
  lastEntryDate: string
}

export interface TeamMetrics {
  memberCount: number
  entriesToday: number
  expectedToday: number
  openBlockerCount: number
  escalatedCount: number
  participationBps7d: number
  avgMoodScoreBps: number
}

export interface TeamDetailResponse {
  team: StandupTeam
  prompts: CheckinPrompt[]
  selectedDate: string
  todayDate: string
  availableDates: string[]
  metrics: TeamMetrics
  entries: StandupEntry[]
  recentEntries: StandupEntry[]
  members: MemberMetrics[]
  activeBlockers: StandupEntry[]
}

export interface BlockerSummary {
  openCount: number
  escalatedCount: number
  resolvedCount: number
  items: StandupEntry[]
}

export interface DigestTeamSection {
  teamName: string
  displayName: string
  entryCount: number
  openBlockerCount: number
  avgMoodScoreBps: number
  participationBps: number
  entries: StandupEntry[]
  activeBlockers: StandupEntry[]
}

export interface DigestResponse {
  from: string
  to: string
  team: string
  entryCount: number
  openBlockerCount: number
  avgMoodScoreBps: number
  markdown: string
  teams: DigestTeamSection[]
}

export const WEEKDAYS = [
  { day: 1, short: 'Mon', label: 'Monday' },
  { day: 2, short: 'Tue', label: 'Tuesday' },
  { day: 3, short: 'Wed', label: 'Wednesday' },
  { day: 4, short: 'Thu', label: 'Thursday' },
  { day: 5, short: 'Fri', label: 'Friday' },
  { day: 6, short: 'Sat', label: 'Saturday' },
  { day: 7, short: 'Sun', label: 'Sunday' },
] as const

export const TIMEZONE_OPTIONS = [
  { value: 'UTC', label: 'UTC' },
  { value: 'America/Los_Angeles', label: 'America/Los_Angeles (PT)' },
  { value: 'America/Denver', label: 'America/Denver (MT)' },
  { value: 'America/Chicago', label: 'America/Chicago (CT)' },
  { value: 'America/New_York', label: 'America/New_York (ET)' },
  { value: 'Europe/London', label: 'Europe/London (GMT/BST)' },
  { value: 'Europe/Berlin', label: 'Europe/Berlin (CET/CEST)' },
  { value: 'Asia/Tokyo', label: 'Asia/Tokyo (JST)' },
  { value: 'Asia/Singapore', label: 'Asia/Singapore (SGT)' },
  { value: 'Australia/Sydney', label: 'Australia/Sydney (AEST)' },
] as const

export function pluralize(count: number, singular: string, plural?: string): string {
  const word = count === 1 ? singular : (plural ?? `${singular}s`)
  return `${count} ${word}`
}

export function formatBpsPercent(bps?: number): string {
  if (!bps || bps <= 0) return '0.0%'
  const tenths = Math.floor((bps + 5) / 10)
  return `${Math.floor(tenths / 10)}.${tenths % 10}%`
}

export function formatMoodScore(hundredths?: number): string {
  if (!hundredths || hundredths <= 0) return '—'
  const whole = Math.floor(hundredths / 100)
  const frac = String(hundredths % 100).padStart(2, '0')
  return `${whole}.${frac}`
}

export function moodLabel(mood: number): string {
  switch (mood) {
    case 5: return 'Thriving'
    case 4: return 'Good'
    case 3: return 'Steady'
    case 2: return 'Low'
    case 1: return 'Struggling'
    default: return 'Unknown'
  }
}

export function formatShortDate(value?: string): string {
  if (!value) return '—'
  const dateOnly = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value)
  if (dateOnly) {
    const dt = new Date(Date.UTC(Number(dateOnly[1]), Number(dateOnly[2]) - 1, Number(dateOnly[3])))
    return dt.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' })
  }
  const dt = new Date(value)
  if (Number.isNaN(dt.getTime())) return value
  return dt.toLocaleDateString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
}

export function formatAgeHours(hours?: number): string {
  if (!hours || hours <= 0) return '< 1h'
  if (hours < 24) return `${hours}h`
  const days = Math.floor(hours / 24)
  const rem = hours % 24
  return rem > 0 ? `${days}d ${rem}h` : `${days}d`
}

export function formatSchedule(days?: number[]): string {
  const list = (days?.length ? [...days] : [1, 2, 3, 4, 5]).sort((a, b) => a - b)
  if (list.join(',') === '1,2,3,4,5') return 'Mon–Fri'
  if (list.join(',') === '1,2,3,4,5,6,7') return 'Daily'
  return list.map(d => WEEKDAYS.find(w => w.day === d)?.short ?? String(d)).join(', ')
}

export function teamStatus(team: StandupTeam): 'Active' | 'Paused' | 'Deleting' {
  if (team.metadata.deletionTimestamp) return 'Deleting'
  return team.spec?.active === false ? 'Paused' : 'Active'
}

export function slugify(text: string): string {
  return text
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
}

export function parseMembersText(text: string): TeamMember[] {
  const seen = new Set<string>()
  const out: TeamMember[] = []
  for (const rawLine of text.split(/\n/)) {
    const line = rawLine.trim()
    if (!line) continue
    // Supports: "Name <email> (Role)" OR "Name, email, role" OR "email"
    const angleMatch = /^([^<]+)<([^>]+)>(?:\s*\(([^)]+)\))?$/.exec(line)
    let name = ''
    let email = ''
    let role = ''
    if (angleMatch) {
      name = angleMatch[1].trim()
      email = angleMatch[2].trim().toLowerCase()
      role = (angleMatch[3] ?? '').trim()
    } else if (line.includes(',')) {
      const parts = line.split(',').map(p => p.trim())
      if (parts.length >= 2 && parts[1].includes('@')) {
        name = parts[0]
        email = parts[1].toLowerCase()
        role = parts[2] ?? ''
      } else {
        email = parts[0].toLowerCase()
        name = parts[1] || email.split('@')[0]
        role = parts[2] ?? ''
      }
    } else {
      email = line.toLowerCase()
      name = email.split('@')[0]
    }
    if (!email || seen.has(email)) continue
    seen.add(email)
    out.push({ name: name || email, email, ...(role ? { role } : {}) })
  }
  return out
}

export function todayISODate(): string {
  const now = new Date()
  const y = now.getFullYear()
  const m = String(now.getMonth() + 1).padStart(2, '0')
  const d = String(now.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

export function offsetISODate(days: number): string {
  const now = new Date()
  now.setDate(now.getDate() + days)
  const y = now.getFullYear()
  const m = String(now.getMonth() + 1).padStart(2, '0')
  const d = String(now.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
