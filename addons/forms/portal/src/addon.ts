// Domain types, resource refs, conditional logic evaluation, and demo seed
// definitions for the forms add-on console pages.
import type { KubeObject, KubeResourceRef } from '@portal/portalkit/kube'

export const GROUP = 'forms.samples.railgrid.ai'
export const VERSION = 'v1alpha1'

export const formsResource: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'forms' }

export const overviewEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'overview' }
export const submissionsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'submissions' }
export const analyticsEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'analytics' }
export const exportEndpoint: KubeResourceRef = { group: GROUP, version: VERSION, resource: 'export' }

export const BUILD_NAME = 'forms'

export function elementTag(script: Pick<Element, 'getAttribute'> | null | undefined): string {
  const tag = script?.getAttribute('data-railgrid-element')?.trim()
  return tag || `railgrid-addon-${BUILD_NAME}`
}

export type FormLifecycle = 'draft' | 'published' | 'closed'

export type FieldType = 'text' | 'textarea' | 'email' | 'number' | 'select' | 'boolean' | 'rating'

export const FIELD_TYPE_OPTIONS: ReadonlyArray<{ value: FieldType; label: string }> = [
  { value: 'text', label: 'Short text' },
  { value: 'textarea', label: 'Long text' },
  { value: 'email', label: 'Email' },
  { value: 'number', label: 'Number' },
  { value: 'select', label: 'Dropdown (select)' },
  { value: 'boolean', label: 'Yes / No (boolean)' },
  { value: 'rating', label: 'Rating (1–5)' },
]

export const FORM_STATUS_OPTIONS: ReadonlyArray<{ value: FormLifecycle; label: string }> = [
  { value: 'draft', label: 'Draft' },
  { value: 'published', label: 'Published' },
  { value: 'closed', label: 'Closed' },
]

export interface FormField {
  key: string
  label: string
  type: FieldType
  required?: boolean
  options?: string[]
  placeholder?: string
  showIfField?: string
  showIfEquals?: string
}

export interface FormSpec {
  title: string
  description?: string
  status?: FormLifecycle
  category?: string
  fields?: FormField[]
  allowAnonymous?: boolean
  confirmationMessage?: string
  tags?: string[]
}

export interface Condition {
  type: string
  status: string
  reason?: string
  message?: string
  lastTransitionTime?: string
}

export interface FormStatus {
  submissionCount?: number
  lastSubmissionAt?: string
  completionRate?: string
  observedGeneration?: number
  conditions?: Condition[]
}

export interface Form extends KubeObject {
  spec?: FormSpec
  status?: FormStatus
}

export interface FormSummary {
  name: string
  uid: string
  title: string
  description?: string
  status: FormLifecycle
  category?: string
  fieldCount: number
  allowAnonymous: boolean
  tags?: string[]
  submissionCount: number
  lastSubmissionAt?: string
  completionRate?: string
  creationTimestamp?: string
  conditionalFieldCount: number
}

export interface FormOverview {
  totalForms: number
  publishedForms: number
  draftForms: number
  closedForms: number
  totalSubmissions: number
  avgCompletionRate: string
  submissionsLast7d: number
  forms: FormSummary[]
}

export interface FormSubmission {
  id: string
  formUID: string
  formName: string
  submittedBy: string
  answers: Record<string, unknown>
  source: string
  durationSeconds: number
  submittedAt: string
}

export interface OptionCount {
  value: string
  count: number
  percent: number
}

export interface FieldAnalytics {
  key: string
  label: string
  type: FieldType
  required: boolean
  conditional: boolean
  visibleCount: number
  answeredCount: number
  responseRate: number
  options?: OptionCount[]
  average?: number
  min?: number
  max?: number
  samples?: string[]
}

export interface FormAnalytics {
  formName: string
  formUID: string
  title: string
  status: FormLifecycle
  totalSubmissions: number
  completionRate: string
  avgDurationSeconds: number
  lastSubmissionAt?: string
  fields: FieldAnalytics[]
}

export interface ExportPayload {
  filename: string
  csv: string
  count: number
}

export interface SubmitResponse {
  submission: FormSubmission
  confirmationMessage: string
  submissionCount: number
}

export function effectiveStatus(status?: string): FormLifecycle {
  if (status === 'published' || status === 'closed') return status
  return 'draft'
}

export function formBadgeTone(status?: string): 'success' | 'warning' | 'danger' | 'muted' {
  switch (effectiveStatus(status)) {
    case 'published':
      return 'success'
    case 'draft':
      return 'warning'
    case 'closed':
      return 'muted'
  }
}

export function statusLabel(status?: string): string {
  switch (effectiveStatus(status)) {
    case 'published':
      return 'Published'
    case 'closed':
      return 'Closed'
    default:
      return 'Draft'
  }
}

export function slugifyFormName(title: string): string {
  const slug = title
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
  return slug || 'new-form'
}

export function newFormObject(name: string, spec: FormSpec): Form {
  return {
    apiVersion: `${GROUP}/${VERSION}`,
    kind: 'Form',
    metadata: { name },
    spec: {
      ...spec,
      status: effectiveStatus(spec.status),
      fields: (spec.fields ?? []).map(f => ({
        ...f,
        options: f.type === 'select' ? (f.options ?? []).map(o => o.trim()).filter(Boolean) : undefined,
        showIfField: f.showIfField?.trim() || undefined,
        showIfEquals: f.showIfField?.trim() ? (f.showIfEquals ?? '').trim() : undefined,
      })),
    },
  }
}

export function stringifyAnswer(value: unknown): string {
  if (value === null || value === undefined) return ''
  if (typeof value === 'boolean') return value ? 'true' : 'false'
  return String(value).trim()
}

// isFieldVisible mirrors forms.IsFieldVisible on the server, including chained
// conditional display rules and cycle protection.
export function isFieldVisible(
  field: FormField,
  fields: readonly FormField[],
  answers: Record<string, unknown>,
): boolean {
  const byKey = new Map(fields.map(f => [f.key, f]))
  const visited = new Set<string>()
  let cur: FormField | undefined = field
  while (cur) {
    if (!cur.showIfField) return true
    if (visited.has(cur.key)) return false
    visited.add(cur.key)
    const val = answers[cur.showIfField]
    if (val === null || val === undefined || val === '') return false
    if (stringifyAnswer(val).toLowerCase() !== (cur.showIfEquals ?? '').trim().toLowerCase()) {
      return false
    }
    cur = byKey.get(cur.showIfField)
  }
  return true
}

export function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return '0s'
  const rounded = Math.round(seconds)
  if (rounded < 60) return `${rounded}s`
  const mins = Math.floor(rounded / 60)
  const rem = rounded % 60
  return rem ? `${mins}m ${rem}s` : `${mins}m`
}

export const NAME_PATTERN = /^[a-z0-9]([-a-z0-9]*[a-z0-9])?$/
export const FIELD_KEY_PATTERN = /^[a-zA-Z][a-zA-Z0-9_]{0,63}$/

export interface SeedSubmissionSpec {
  submittedBy: string
  source: string
  durationSeconds: number
  daysAgo: number
  answers: Record<string, unknown>
}

export interface SeedFormSpec {
  name: string
  spec: FormSpec
  submissions: SeedSubmissionSpec[]
}

export function buildDemoSeed(): SeedFormSpec[] {
  return [
    {
      name: 'customer-onboarding-survey',
      spec: {
        title: 'Customer Onboarding Survey',
        description: 'Capture team size, rollout goals, and setup feedback from newly onboarded workspaces.',
        status: 'published',
        category: 'Onboarding',
        allowAnonymous: false,
        confirmationMessage: 'Welcome aboard! Our solutions team will review your setup goals shortly.',
        tags: ['onboarding', 'customer-success'],
        fields: [
          { key: 'contact_email', label: 'Primary contact email', type: 'email', required: true, placeholder: 'alex@company.com' },
          { key: 'team_size', label: 'How many teammates will use Railgrid?', type: 'select', required: true, options: ['1–5', '6–20', '21–100', '100+'] },
          { key: 'migration_needed', label: 'Migrating existing workflows from legacy SaaS tools?', type: 'boolean', required: true },
          { key: 'legacy_tool', label: 'Which tool are you migrating from?', type: 'text', required: true, placeholder: 'Typeform, Jotform, Tally…', showIfField: 'migration_needed', showIfEquals: 'true' },
          { key: 'setup_rating', label: 'How smooth was initial workspace setup?', type: 'rating', required: true },
          { key: 'goals', label: 'What does success look like in your first 30 days?', type: 'textarea', required: false, placeholder: 'Share key workflows or milestones…' },
        ],
      },
      submissions: [
        { submittedBy: 'maya.patel@northstar.dev', source: 'console', durationSeconds: 64, daysAgo: 1, answers: { contact_email: 'maya.patel@northstar.dev', team_size: '21–100', migration_needed: true, legacy_tool: 'Typeform', setup_rating: 5, goals: 'Move all customer intake forms into self-hosted workspaces.' } },
        { submittedBy: 'devon.kim@acme.io', source: 'console', durationSeconds: 48, daysAgo: 2, answers: { contact_email: 'devon.kim@acme.io', team_size: '6–20', migration_needed: false, setup_rating: 4, goals: 'Standardize weekly engineering retrospectives.' } },
        { submittedBy: 'elena.rodriguez@kestrel.cloud', source: 'mcp', durationSeconds: 72, daysAgo: 3, answers: { contact_email: 'elena.rodriguez@kestrel.cloud', team_size: '100+', migration_needed: true, legacy_tool: 'Jotform', setup_rating: 5, goals: 'Eliminate external form SaaS contracts and keep data inside Postgres RLS.' } },
        { submittedBy: 'samir.nair@brightline.co', source: 'console', durationSeconds: 51, daysAgo: 5, answers: { contact_email: 'samir.nair@brightline.co', team_size: '1–5', migration_needed: false, setup_rating: 4, goals: 'Ship fast internal feedback loops.' } },
      ],
    },
    {
      name: 'security-intake-request',
      spec: {
        title: 'Security Intake Request',
        description: 'Triage new vendor reviews, data classification checks, and architecture assessments with zero third-party exposure.',
        status: 'published',
        category: 'Security',
        allowAnonymous: false,
        confirmationMessage: 'Security intake logged. Expect an initial review update within 1 business day.',
        tags: ['security', 'compliance', 'intake'],
        fields: [
          { key: 'requester_email', label: 'Requester email', type: 'email', required: true, placeholder: 'you@company.com' },
          { key: 'request_type', label: 'Review type', type: 'select', required: true, options: ['Vendor Review', 'Architecture Design', 'Data Export', 'Access Exception'] },
          { key: 'handles_pii', label: 'Does this request touch customer PII?', type: 'boolean', required: true },
          { key: 'data_residency', label: 'Required data residency region', type: 'select', required: true, options: ['US-East', 'EU-Central', 'UK-South', 'Global'], showIfField: 'handles_pii', showIfEquals: 'true' },
          { key: 'estimated_users', label: 'Estimated impacted users', type: 'number', required: false, placeholder: '50' },
          { key: 'summary', label: 'Scope & threat surface summary', type: 'textarea', required: true, placeholder: 'Describe APIs, permissions, and data flows…' },
        ],
      },
      submissions: [
        { submittedBy: 'jordan.hale@northstar.dev', source: 'console', durationSeconds: 112, daysAgo: 1, answers: { requester_email: 'jordan.hale@northstar.dev', request_type: 'Architecture Design', handles_pii: true, data_residency: 'EU-Central', estimated_users: 420, summary: 'Multi-region SSO federation with short-lived OIDC tokens.' } },
        { submittedBy: 'priya.shah@northstar.dev', source: 'console', durationSeconds: 88, daysAgo: 4, answers: { requester_email: 'priya.shah@northstar.dev', request_type: 'Vendor Review', handles_pii: false, estimated_users: 35, summary: 'Internal CI benchmark runner evaluating container build cache.' } },
        { submittedBy: 'marcus.chen@northstar.dev', source: 'mcp', durationSeconds: 95, daysAgo: 6, answers: { requester_email: 'marcus.chen@northstar.dev', request_type: 'Data Export', handles_pii: true, data_residency: 'US-East', estimated_users: 1200, summary: 'Encrypted nightly audit archive exported to internal S3 bucket.' } },
      ],
    },
    {
      name: 'product-nps-pulse',
      spec: {
        title: 'Product NPS Pulse',
        description: 'Lightweight recurring pulse tracking satisfaction, top feature requests, and follow-up needs for low scores.',
        status: 'published',
        category: 'Product',
        allowAnonymous: true,
        confirmationMessage: 'Thanks for sharing your feedback! Every score shapes our next sprint.',
        tags: ['nps', 'feedback', 'product'],
        fields: [
          { key: 'overall_rating', label: 'Overall product satisfaction (1–5)', type: 'rating', required: true },
          { key: 'favorite_area', label: 'Most valuable capability', type: 'select', required: true, options: ['Conditional Logic', 'Postgres RLS', 'Analytics & CSV', 'MCP Tools'] },
          { key: 'improvement_note', label: 'What should we improve first?', type: 'textarea', required: true, placeholder: 'Tell us what felt rough…', showIfField: 'overall_rating', showIfEquals: '2' },
          { key: 'would_recommend', label: 'Would you recommend this to another team?', type: 'boolean', required: true },
          { key: 'comment', label: 'Additional thoughts', type: 'textarea', required: false, placeholder: 'Optional note…' },
        ],
      },
      submissions: [
        { submittedBy: 'anonymous', source: 'console', durationSeconds: 26, daysAgo: 0, answers: { overall_rating: 5, favorite_area: 'Conditional Logic', would_recommend: true, comment: 'Instant branching rules with zero external SaaS setup.' } },
        { submittedBy: 'tessa.wu@acme.io', source: 'console', durationSeconds: 34, daysAgo: 1, answers: { overall_rating: 5, favorite_area: 'MCP Tools', would_recommend: true, comment: 'Agents can query form analytics right in chat.' } },
        { submittedBy: 'liam.grant@kestrel.cloud', source: 'console', durationSeconds: 41, daysAgo: 2, answers: { overall_rating: 4, favorite_area: 'Analytics & CSV', would_recommend: true, comment: 'Clean RFC-4180 export works directly in DuckDB and Sheets.' } },
        { submittedBy: 'nora.bell@brightline.co', source: 'console', durationSeconds: 58, daysAgo: 3, answers: { overall_rating: 2, favorite_area: 'Postgres RLS', improvement_note: 'Would love multi-page step progress indicator for long surveys.', would_recommend: false } },
        { submittedBy: 'owen.diaz@northstar.dev', source: 'mcp', durationSeconds: 29, daysAgo: 4, answers: { overall_rating: 4, favorite_area: 'Conditional Logic', would_recommend: true } },
      ],
    },
  ]
}
