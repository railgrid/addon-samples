<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import Tabs, { type PortalTabItem } from '@portal/portalkit/Tabs.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Activity, AlertTriangle, CheckCircle2, Database, Flame, UserCheck, Users } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { type ErrorTriageAPI } from '../api'
import { effectiveLevel, effectivePhase, levelTone, phaseTone, type ErrorIssue, type ErrorSource } from '../addon'
import type { ErrorTriageContext } from '../context'
import { routePath } from '../routes'
import TriageActionModal, { type TriageActionKind } from './TriageActionModal.vue'

const props = defineProps<{
  api: ErrorTriageAPI
  ctx: ErrorTriageContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items: issues, synced, error } = useWatchedCollection<ErrorIssue>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchIssues(),
}))
const { items: sources } = useWatchedCollection<ErrorSource>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchSources(),
}))

const statusTab = ref<'open' | 'Unresolved' | 'Triaged' | 'Resolved' | 'Ignored' | 'all'>('open')
const severityFilter = ref('all')
const sourceFilter = ref('all')

const modalOpen = ref(false)
const modalAction = ref<TriageActionKind>('assign')
const modalIssue = ref<ErrorIssue | null>(null)

function openAction(action: TriageActionKind, issue: ErrorIssue) {
  modalAction.value = action
  modalIssue.value = issue
  modalOpen.value = true
}

function onActionDone(action: TriageActionKind) {
  const labels: Record<TriageActionKind, string> = {
    assign: 'Issue assigned.',
    resolve: 'Issue resolved.',
    ignore: 'Issue ignored.',
    reopen: 'Issue reopened.',
  }
  toast('ok', labels[action])
}

const phaseCounts = computed(() => {
  const counts = { open: 0, Unresolved: 0, Triaged: 0, Resolved: 0, Ignored: 0, all: issues.value.length }
  for (const iss of issues.value) {
    const phase = effectivePhase(iss)
    counts[phase] += 1
    if (phase === 'Unresolved' || phase === 'Triaged') counts.open += 1
  }
  return counts
})

const tabs = computed<PortalTabItem[]>(() => [
  { id: 'open', label: 'Open', count: phaseCounts.value.open },
  { id: 'Unresolved', label: 'Unresolved', count: phaseCounts.value.Unresolved },
  { id: 'Triaged', label: 'Triaged', count: phaseCounts.value.Triaged },
  { id: 'Resolved', label: 'Resolved', count: phaseCounts.value.Resolved },
  { id: 'Ignored', label: 'Ignored', count: phaseCounts.value.Ignored },
  { id: 'all', label: 'All', count: phaseCounts.value.all },
])

const severityOptions = [
  { value: 'all', label: 'All severities' },
  { value: 'fatal', label: 'Fatal' },
  { value: 'error', label: 'Error' },
  { value: 'warning', label: 'Warning' },
]

const sourceOptions = computed(() => {
  const names = new Set<string>()
  for (const s of sources.value) names.add(s.metadata.name)
  for (const iss of issues.value) if (iss.spec?.sourceRef) names.add(iss.spec.sourceRef)
  return [{ value: 'all', label: 'All sources' }, ...Array.from(names).sort().map(n => ({ value: n, label: n }))]
})

const openIssues = computed(() => issues.value.filter(i => {
  const p = effectivePhase(i)
  return p === 'Unresolved' || p === 'Triaged'
}))

const statCards = computed<ResourceStatCard[]>(() => {
  const fatalOpen = openIssues.value.filter(i => effectiveLevel(i) === 'fatal').length
  const totalEvents = openIssues.value.reduce((sum, i) => sum + (i.spec?.eventCount ?? 0), 0)
  const totalUsers = openIssues.value.reduce((sum, i) => sum + (i.spec?.userCount ?? 0), 0)
  return [
    {
      id: 'open',
      label: 'Open Errors',
      value: openIssues.value.length,
      detail: `${phaseCounts.value.Unresolved} unresolved · ${phaseCounts.value.Triaged} triaged`,
      icon: AlertTriangle,
      tone: openIssues.value.length > 0 ? 'warning' : 'success',
    },
    {
      id: 'fatal',
      label: 'Fatal Open',
      value: fatalOpen,
      detail: fatalOpen > 0 ? 'Immediate triage recommended' : 'No fatal issues open',
      icon: Flame,
      tone: fatalOpen > 0 ? 'danger' : 'success',
    },
    {
      id: 'events',
      label: 'Open Events',
      value: totalEvents.toLocaleString(),
      detail: 'Across active issues',
      icon: Activity,
      tone: 'default',
    },
    {
      id: 'users',
      label: 'Affected Users',
      value: totalUsers.toLocaleString(),
      detail: 'Impacted by open errors',
      icon: Users,
      tone: 'default',
    },
  ]
})

const filteredIssues = computed(() =>
  issues.value.filter(iss => {
    const phase = effectivePhase(iss)
    if (statusTab.value === 'open' && phase !== 'Unresolved' && phase !== 'Triaged') return false
    if (statusTab.value !== 'open' && statusTab.value !== 'all' && phase !== statusTab.value) return false
    if (severityFilter.value !== 'all' && effectiveLevel(iss) !== severityFilter.value) return false
    if (sourceFilter.value !== 'all' && iss.spec?.sourceRef !== sourceFilter.value) return false
    return true
  }),
)

const issueByName = computed(() => {
  const map = new Map<string, ErrorIssue>()
  for (const iss of issues.value) map.set(iss.metadata.name, iss)
  return map
})

const columns = [
  { key: 'title', label: 'Issue', primary: true },
  { key: 'level', label: 'Severity' },
  { key: 'phase', label: 'Status' },
  { key: 'eventCount', label: 'Events' },
  { key: 'userCount', label: 'Users' },
  { key: 'assignee', label: 'Assignee' },
  { key: 'actions', label: '', ariaLabel: 'Triage actions' },
]

const rows = computed(() =>
  filteredIssues.value.map(iss => ({
    name: iss.metadata.name,
    title: iss.spec?.title ?? iss.metadata.name,
    culprit: iss.spec?.culprit ?? '',
    service: iss.spec?.service ?? '',
    sourceRef: iss.spec?.sourceRef ?? '',
    level: effectiveLevel(iss),
    phase: effectivePhase(iss),
    eventCount: iss.spec?.eventCount ?? 0,
    userCount: iss.spec?.userCount ?? 0,
    assignee: iss.status?.assignee || '—',
    actions: '',
  })),
)

const detailPath = (name: unknown) => routePath({ page: 'issue-detail', name: String(name) })
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Error Queue"
    subtitle="Production exceptions synchronized from mock, Sentry, and Rollbar sources."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <a class="k-btn k-btn--ghost" :href="href('sources')" @click="go('sources', $event)">
        <Database :size="14" aria-hidden="true" /> Manage sources
      </a>
    </template>

    <div class="et-sections">
      <ResourceStatCards :cards="statCards" aria-label="Error queue summary" />

      <InlineNotification
        v-if="synced && issues.length === 0"
        tone="info"
        message="No error issues yet. Open Sources to create a Demo Mock Source and seed sample production errors."
      />

      <div class="et-toolbar">
        <Tabs
          v-model="statusTab"
          :tabs="tabs"
          aria-label="Filter errors by status"
          mode="tablist"
          variant="secondary"
        />
        <div class="et-filters">
          <div class="et-filter-select">
            <FormSelect v-model="severityFilter" :options="severityOptions" aria-label="Filter by severity" size="sm" />
          </div>
          <div class="et-filter-select">
            <FormSelect v-model="sourceFilter" :options="sourceOptions" aria-label="Filter by source" size="sm" />
          </div>
        </div>
      </div>

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="Error issues"
        row-key="name"
        searchable
        search-placeholder="Search titles, services, culprits…"
        :loaded="synced"
        empty-text="No error issues match the current filters."
        :row-aria-label="(row) => `Open issue ${String(row.title)}`"
        @row-click="(row) => go(detailPath(row.name))"
      >
        <template #title="{ row }">
          <div class="et-issue-title">
            <a class="et-issue-headline" :href="href(detailPath(row.name))" @click.stop="go(detailPath(row.name), $event)">
              {{ row.title }}
            </a>
            <span class="et-issue-meta">
              {{ row.service || 'unknown-service' }}<span v-if="row.culprit"> · {{ row.culprit }}</span><span v-if="row.sourceRef"> · {{ row.sourceRef }}</span>
            </span>
          </div>
        </template>
        <template #level="{ row }">
          <StatusBadge :status="String(row.level)" :tone="levelTone(String(row.level))" />
        </template>
        <template #phase="{ row }">
          <StatusBadge :status="String(row.phase)" :tone="phaseTone(String(row.phase))" />
        </template>
        <template #eventCount="{ value }">
          <span class="et-mono">{{ Number(value).toLocaleString() }}</span>
        </template>
        <template #userCount="{ value }">
          <span class="et-mono">{{ Number(value).toLocaleString() }}</span>
        </template>
        <template #actions="{ row }">
          <div v-if="issueByName.get(String(row.name))" class="et-row-actions" @click.stop>
            <button
              class="k-btn k-btn--ghost"
              type="button"
              @click="openAction('assign', issueByName.get(String(row.name))!)"
            >
              <UserCheck :size="13" aria-hidden="true" /> Assign
            </button>
            <button
              v-if="row.phase !== 'Resolved'"
              class="k-btn k-btn--primary"
              type="button"
              @click="openAction('resolve', issueByName.get(String(row.name))!)"
            >
              <CheckCircle2 :size="13" aria-hidden="true" /> Resolve
            </button>
            <button
              v-if="row.phase !== 'Ignored'"
              class="k-btn k-btn--ghost"
              type="button"
              @click="openAction('ignore', issueByName.get(String(row.name))!)"
            >
              Ignore
            </button>
          </div>
        </template>
      </ResourceTable>
    </div>

    <TriageActionModal
      v-model:open="modalOpen"
      :action="modalAction"
      :issue="modalIssue"
      :api="api"
      @done="onActionDone"
    />
  </ResourcePage>
</template>
