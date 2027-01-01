<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { CheckCircle2, MessageSquare, RotateCcw, Trash2, UserCheck } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { errorMessage, type ErrorTriageAPI } from '../api'
import {
  actionTone,
  effectiveLevel,
  effectivePhase,
  levelTone,
  phaseTone,
  type ErrorIssue,
  type TriageLogEntry,
} from '../addon'
import { canAskAssistant, type AssistantEvent, type ErrorTriageContext } from '../context'
import { routePath } from '../routes'
import TriageActionModal, { type TriageActionKind } from './TriageActionModal.vue'
import { askToDeleteIssue, removeIssue } from './remove'

const props = defineProps<{
  api: ErrorTriageAPI
  ctx: ErrorTriageContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const issue = ref<ErrorIssue | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleting = ref(false)

const logEntries = ref<TriageLogEntry[]>([])
const logLoaded = ref(false)
const logLoading = ref(false)
const logError = ref<string | null>(null)

const modalOpen = ref(false)
const modalAction = ref<TriageActionKind>('assign')

async function load() {
  loading.value = true
  try {
    issue.value = await props.api.getIssue(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `There is no ErrorIssue ${props.name} in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadLog() {
  logLoading.value = true
  try {
    const res = await props.api.triageLog(props.name, 100)
    logEntries.value = res?.entries ?? []
    logError.value = null
  } catch (e) {
    logError.value = errorMessage(e)
  } finally {
    logLoaded.value = true
    logLoading.value = false
  }
}

void load()
void loadLog()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchIssues(props.name)] }), () => {
  void load()
})

const level = computed(() => (issue.value ? effectiveLevel(issue.value) : ''))
const phase = computed(() => (issue.value ? effectivePhase(issue.value) : ''))

function openAction(action: TriageActionKind) {
  modalAction.value = action
  modalOpen.value = true
}

async function onActionDone(action: TriageActionKind) {
  const messages: Record<TriageActionKind, string> = {
    assign: 'Issue assigned.',
    resolve: 'Issue resolved.',
    ignore: 'Issue ignored.',
    reopen: 'Issue reopened.',
  }
  toast('ok', messages[action])
  await Promise.all([load(), loadLog()])
}

const citedHere = computed(() => props.cited?.resource === 'errorissues' && props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.resource === 'errorissues' && event.name === props.name) {
    void load()
    void loadLog()
  }
})

const showAsk = computed(() => canAskAssistant(props.ctx))
function ask() {
  if (!issue.value) return
  const spec = issue.value.spec
  const status = issue.value.status
  props.ctx.askAssistant?.(
    `Investigate production error "${spec?.title || props.name}" (ErrorIssue: ${props.name}, service: ${spec?.service || 'unknown'}, level: ${level.value}, phase: ${phase.value}, events: ${spec?.eventCount ?? 0}, users: ${spec?.userCount ?? 0}).${spec?.culprit ? ` Culprit: ${spec.culprit}.` : ''}${status?.triageNote ? ` Latest note: ${status.triageNote}.` : ''} Summarize the likely root cause from its stack trace and triage log, and suggest next steps.`,
  )
}

async function destroy() {
  if (!(await askToDeleteIssue(props.name, issue.value?.spec?.title))) return
  deleting.value = true
  try {
    await removeIssue(props.api, props.name, issue.value?.metadata.uid)
    props.go('issues', undefined, { replace: true })
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}

const logColumns = [
  { key: 'action', label: 'Action' },
  { key: 'actor', label: 'Actor' },
  { key: 'detail', label: 'Detail', primary: true },
  { key: 'createdAt', label: 'When' },
]

const logRows = computed(() =>
  logEntries.value.map(entry => ({
    id: entry.id,
    action: entry.action,
    actor: entry.actor,
    detail: entry.detail,
    createdAt: entry.createdAt,
  })),
)

const sourceHref = computed(() =>
  issue.value?.spec?.sourceRef ? props.href(routePath({ page: 'source-detail', name: issue.value.spec.sourceRef })) : undefined,
)
</script>

<template>
  <ResourceBackLink :href="href('issues') ?? ''" @back="go('issues', $event)">Error Queue</ResourceBackLink>
  <ResourcePage
    :title="issue?.spec?.title || name"
    kind="ErrorIssue"
    :loaded="loaded && !!issue"
    :loading="loading"
    :error="error"
    :stale="!!issue && !!error"
    retryable
    @retry="load"
  >
    <template v-if="issue" #status>
      <div class="et-badge-group">
        <StatusBadge :status="level" :tone="levelTone(level)" />
        <StatusBadge :status="phase" :tone="phaseTone(phase)" />
      </div>
    </template>

    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!issue" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!issue" @click="openAction('assign')">
        <UserCheck :size="14" aria-hidden="true" /> Assign
      </button>
      <button
        v-if="phase !== 'Resolved'"
        class="k-btn k-btn--primary"
        type="button"
        :disabled="!issue"
        @click="openAction('resolve')"
      >
        <CheckCircle2 :size="14" aria-hidden="true" /> Resolve
      </button>
      <button
        v-if="phase !== 'Ignored'"
        class="k-btn k-btn--ghost"
        type="button"
        :disabled="!issue"
        @click="openAction('ignore')"
      >
        Ignore
      </button>
      <button
        v-if="phase === 'Resolved' || phase === 'Ignored'"
        class="k-btn k-btn--ghost"
        type="button"
        :disabled="!issue"
        @click="openAction('reopen')"
      >
        <RotateCcw :size="14" aria-hidden="true" /> Reopen
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !issue" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="et-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply. Showing current issue state."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <template v-if="issue">
        <ResourceSectionCard title="Overview" description="Synchronized metadata and triage ownership.">
          <dl class="et-facts">
            <dt>Service</dt>
            <dd>{{ issue.spec?.service || '—' }}</dd>
            <dt>Culprit</dt>
            <dd class="et-mono">{{ issue.spec?.culprit || '—' }}</dd>
            <dt>Source</dt>
            <dd>
              <a
                v-if="issue.spec?.sourceRef"
                class="et-link"
                :href="sourceHref"
                @click="go(routePath({ page: 'source-detail', name: issue.spec.sourceRef }), $event)"
              >
                {{ issue.spec.sourceRef }}
              </a>
              <span v-else>—</span>
            </dd>
            <dt>External ID</dt>
            <dd class="et-mono">{{ issue.spec?.externalID || '—' }}</dd>
            <dt>Events / Users</dt>
            <dd class="et-mono">{{ (issue.spec?.eventCount ?? 0).toLocaleString() }} events · {{ (issue.spec?.userCount ?? 0).toLocaleString() }} users</dd>
            <dt>First seen</dt>
            <dd><ResourceTimestamp v-if="issue.spec?.firstSeen" :value="issue.spec.firstSeen" label="First seen" /><span v-else>—</span></dd>
            <dt>Last seen</dt>
            <dd><ResourceTimestamp v-if="issue.spec?.lastSeen" :value="issue.spec.lastSeen" label="Last seen" /><span v-else>—</span></dd>
            <dt>Assignee</dt>
            <dd>{{ issue.status?.assignee || 'Unassigned' }}</dd>
            <dt v-if="issue.status?.resolvedBy">Resolved by</dt>
            <dd v-if="issue.status?.resolvedBy">
              {{ issue.status.resolvedBy }}
              <span v-if="issue.status.resolvedAt"> · <ResourceTimestamp :value="issue.status.resolvedAt" label="Resolved" /></span>
            </dd>
            <dt v-if="issue.status?.linkedPR">Linked PR</dt>
            <dd v-if="issue.status?.linkedPR" class="et-mono">{{ issue.status.linkedPR }}</dd>
            <dt v-if="issue.spec?.repositoryRef">Repository</dt>
            <dd v-if="issue.spec?.repositoryRef" class="et-mono">{{ issue.spec.repositoryRef }}</dd>
            <dt v-if="issue.status?.triageNote">Latest note</dt>
            <dd v-if="issue.status?.triageNote">{{ issue.status.triageNote }}</dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Stack Trace" description="Normalized stack trace excerpt reported by the source provider.">
          <pre class="et-stack">{{ issue.spec?.stackSummary || 'No stack trace summary available for this issue.' }}</pre>
        </ResourceSectionCard>

        <ResourceSectionCard title="Triage Log" description="Immutable audit trail stored in workspace-scoped Postgres.">
          <ResourceTable
            :columns="logColumns"
            :rows="logRows"
            variant="simple"
            aria-label="Triage log"
            row-key="id"
            :loaded="logLoaded"
            :loading="logLoading"
            :error="logError"
            retryable
            empty-text="No triage actions recorded yet."
            @retry="loadLog"
          >
            <template #action="{ value }">
              <StatusBadge :status="String(value)" :tone="actionTone(String(value))" />
            </template>
            <template #createdAt="{ value }">
              <ResourceTimestamp :value="String(value)" label="Recorded" />
            </template>
          </ResourceTable>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="issue.status?.conditions ?? []"
          :generation="issue.metadata.generation"
          :observed-generation="issue.status?.observedGeneration"
          empty-text="The add-on has not reported on this ErrorIssue yet."
        />
      </template>
    </div>

    <TriageActionModal
      v-model:open="modalOpen"
      :action="modalAction"
      :issue="issue"
      :api="api"
      @done="onActionDone"
    />
  </ResourcePage>
</template>
