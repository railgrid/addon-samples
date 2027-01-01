<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Activity,
  BellOff,
  BookOpen,
  Bot,
  Clock,
  Copy,
  Download,
  ExternalLink,
  FileText,
  Gauge,
  GitPullRequest,
  Pause,
  Play,
  Plus,
  ShieldAlert,
  Trash2,
} from 'lucide-vue-next'
import { computed, reactive, ref, watch } from 'vue'
import {
  AnnotationFactoryWorkItem,
  AnnotationSLADoc,
  AnnotationSLADocTitle,
  formatLatency,
  monitorTone,
  sslBadgeTone,
  type CheckRecord,
  type CheckStatus,
  type CreateRemediationWorkItemResult,
  type IntegrationsResponse,
  type PublishSLAReportResult,
  type UptimeMonitor,
} from '../addon'
import { errorMessage, type UptimeAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import SreCopilotDrawer from '../components/SreCopilotDrawer.vue'
import UptimeCharts from '../components/UptimeCharts.vue'
import type { AssistantEvent, UptimeContext } from '../context'
import {
  buildCSV,
  correlateRunbooks,
  correlateStatusIncidents,
  downloadTextFile,
  factoryWorkItemHref,
  loadRunbooksDirectory,
  loadStatuspageDirectory,
  publishWorksuiteDocumentWithSession,
  runbookHref,
  statuspageIncidentHref,
  worksuiteDocumentHref,
  type RunbooksDirectory,
  type StatuspageDirectory,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: UptimeAPI
  ctx: UptimeContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const monitor = ref<UptimeMonitor | null>(null)
const checks = ref<CheckRecord[]>([])
const checkSearch = ref('')
const integrations = ref<IntegrationsResponse | null>(null)
const statuspageDir = ref<StatuspageDirectory | null>(null)
const runbooksDir = ref<RunbooksDirectory | null>(null)
const integrationsLoading = ref(false)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const busy = ref(false)
const copilotOpen = ref(false)

// Record synthetic check modal
const recordOpen = ref(false)
const recording = ref(false)
const recordError = ref<string | null>(null)
const checkStatus = ref<CheckStatus>('up')
const checkCode = ref('200')
const checkLatency = ref('45')
const checkRegion = ref('us-east-1')
const checkSSL = ref('')
const checkMessage = ref('')

// Publish SLA Report -> Worksuite modal
const slaOpen = ref(false)
const slaBusy = ref(false)
const sessionPublishBusy = ref(false)
const sessionPublishError = ref<string | null>(null)
const slaResult = ref<PublishSLAReportResult | null>(null)
const slaForm = reactive({
  library: '',
  title: '',
  days: '30',
  notes: '',
})

// Create Remediation -> Factory Draft modal
const remOpen = ref(false)
const remBusy = ref(false)
const remResult = ref<CreateRemediationWorkItemResult | null>(null)
const manifestFormat = ref<'yaml' | 'json'>('yaml')
const remForm = reactive({
  pipelineRef: '',
  title: '',
  description: '',
  acceptanceCriteria: 'Identify root cause of latency/availability degradation\nAdd regression canary check and validate recovery',
})

const checkStatusOptions = [
  { value: 'up', label: 'Up' },
  { value: 'degraded', label: 'Degraded' },
  { value: 'down', label: 'Down' },
]

const windowOptions = [
  { value: '7', label: 'Last 7 days' },
  { value: '30', label: 'Last 30 days' },
  { value: '90', label: 'Last 90 days' },
]

const libraryOptions = computed(() => {
  const libs = integrations.value?.worksuite?.libraries ?? []
  return [
    { value: '', label: libs.length ? `${libs[0].name} (auto)` : 'default (virtual library)' },
    ...libs.map(l => ({ value: l.name, label: l.title ? `${l.title} (${l.name})` : l.name })),
  ]
})

const pipelineOptions = computed(() => {
  const pipes = integrations.value?.factory?.pipelines ?? []
  return pipes.map(p => ({ value: p.name, label: p.displayName ? `${p.displayName} (${p.name})` : p.name }))
})

async function loadIntegrations() {
  integrationsLoading.value = true
  try {
    const [ints, sp, rbs] = await Promise.all([
      props.api.integrations().catch(() => null),
      loadStatuspageDirectory(props.ctx),
      loadRunbooksDirectory(props.ctx),
    ])
    integrations.value = ints
    statuspageDir.value = sp
    runbooksDir.value = rbs
  } finally {
    integrationsLoading.value = false
  }
}

async function loadChecksOnly() {
  if (!monitor.value) return
  try {
    checks.value = await props.api.checks({
      monitorUID: monitor.value.metadata.uid,
      monitor: monitor.value.metadata.name,
      search: checkSearch.value.trim() || undefined,
      limit: 200,
    })
  } catch (e) {
    toast('error', errorMessage(e))
  }
}

async function load() {
  loading.value = true
  try {
    const mon = await props.api.getMonitor(props.name)
    monitor.value = mon
    checkRegion.value = mon.spec?.region || 'us-east-1'
    checks.value = await props.api.checks({
      monitorUID: mon.metadata.uid,
      monitor: mon.metadata.name,
      search: checkSearch.value.trim() || undefined,
      limit: 200,
    })
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `Monitor ${props.name} was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
void loadIntegrations()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchMonitors(props.name)] }), load)
watch(() => props.cited, event => { if (event?.name === props.name) void load() })

const citedHere = computed(() => props.cited?.name === props.name)
const state = computed(() => monitor.value?.status?.state ?? (monitor.value?.spec?.paused ? 'paused' : 'unknown'))

const p99FromChecks = computed(() => {
  const vals = checks.value.map(c => c.latencyMs).filter(v => v > 0).sort((a, b) => a - b)
  if (!vals.length) return 0
  const rank = Math.max(1, Math.min(vals.length, Math.ceil(0.99 * vals.length)))
  return vals[rank - 1]
})

const statCards = computed<ResourceStatCard[]>(() => {
  const st = monitor.value?.status
  return [
    { id: 'uptime-24h', label: '24h Uptime', value: st?.uptime24h || '—', icon: Activity, tone: 'success', mono: true },
    { id: 'uptime-30d', label: '30d Uptime', value: st?.uptime30d || '—', icon: Activity, tone: 'success', mono: true },
    { id: 'p50', label: 'p50 Latency', value: formatLatency(st?.p50LatencyMs), icon: Clock, tone: 'default', mono: true },
    {
      id: 'p95',
      label: 'p95 / p99 Latency',
      value: formatLatency(st?.p95LatencyMs),
      detail: p99FromChecks.value > 0 ? `p99 ${p99FromChecks.value} ms` : undefined,
      icon: Gauge,
      tone: 'default',
      mono: true,
    },
  ]
})

const linkedSLADoc = computed(() => monitor.value?.metadata.annotations?.[AnnotationSLADoc] || '')
const linkedSLADocTitle = computed(() => monitor.value?.metadata.annotations?.[AnnotationSLADocTitle] || linkedSLADoc.value)
const linkedWorkItem = computed(() => monitor.value?.metadata.annotations?.[AnnotationFactoryWorkItem] || '')

const correlatedIncidents = computed(() =>
  monitor.value ? correlateStatusIncidents(statuspageDir.value, monitor.value) : [],
)
const correlatedRunbooks = computed(() =>
  monitor.value ? correlateRunbooks(runbooksDir.value, monitor.value) : [],
)

function sslClass(days?: number): string {
  const tone = sslBadgeTone(days)
  if (tone === 'danger') return 'up-badge-danger'
  if (tone === 'warning') return 'up-badge-warn'
  if (tone === 'success') return 'up-badge-ok'
  return 'up-badge-muted'
}

const checkRows = computed(() => checks.value.map(c => ({ ...c }) as Record<string, unknown>))

const columns = [
  { key: 'checkedAt', label: 'Timestamp', primary: true },
  { key: 'status', label: 'Status' },
  { key: 'statusCode', label: 'Code' },
  { key: 'latencyMs', label: 'Latency' },
  { key: 'region', label: 'Region' },
  { key: 'errorMessage', label: 'Message' },
]

function exportChecksCSV() {
  const rows = checks.value.map(c => [
    c.checkedAt,
    c.monitorName,
    c.status,
    c.statusCode,
    c.latencyMs,
    c.region,
    c.sslDaysRemaining ?? '',
    c.errorMessage ?? '',
  ])
  const csv = buildCSV(
    ['checkedAt', 'monitorName', 'status', 'statusCode', 'latencyMs', 'region', 'sslDaysRemaining', 'errorMessage'],
    rows,
  )
  downloadTextFile(`uptime-checks-${props.name}-${new Date().toISOString().slice(0, 10)}.csv`, csv, 'text/csv;charset=utf-8')
  toast('ok', `Exported ${rows.length} check row(s) to CSV.`)
}

async function copyText(text: string, label: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast('ok', `${label} copied to clipboard.`)
  } catch {
    toast('info', `Select and copy the ${label.toLowerCase()} manually.`)
  }
}

function downloadMarkdown(filename: string, content: string) {
  downloadTextFile(filename, content, 'text/markdown;charset=utf-8')
  toast('ok', `Downloaded ${filename}.`)
}

async function togglePause() {
  if (!monitor.value) return
  busy.value = true
  try {
    if (monitor.value.spec?.paused) {
      await props.api.resumeMonitor(props.name)
      toast('ok', `Resumed ${props.name}.`)
    } else {
      await props.api.pauseMonitor(props.name)
      toast('info', `Paused ${props.name}.`)
    }
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busy.value = false
  }
}

async function acknowledge() {
  if (!monitor.value) return
  busy.value = true
  try {
    const next = !monitor.value.status?.acknowledged
    await props.api.acknowledgeMonitor(props.name, next)
    toast('info', next ? `Acknowledged ${props.name}.` : `Cleared acknowledgement on ${props.name}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busy.value = false
  }
}

function openRecordModal() {
  recordError.value = null
  checkStatus.value = 'up'
  checkCode.value = monitor.value?.spec?.checkType === 'http' ? '200' : '0'
  checkLatency.value = '48'
  checkSSL.value = monitor.value?.status?.sslDaysRemaining !== undefined ? String(monitor.value.status.sslDaysRemaining) : ''
  checkMessage.value = ''
  recordOpen.value = true
}

async function submitRecord() {
  recording.value = true
  recordError.value = null
  try {
    await props.api.recordCheck(props.name, {
      status: checkStatus.value,
      statusCode: Number(checkCode.value) || 0,
      latencyMs: Math.max(0, Number(checkLatency.value) || 0),
      region: checkRegion.value.trim() || undefined,
      sslDaysRemaining: checkSSL.value.trim() !== '' ? Number(checkSSL.value) : undefined,
      errorMessage: checkMessage.value.trim() || undefined,
    })
    recordOpen.value = false
    toast('ok', 'Recorded synthetic check.')
    await load()
  } catch (e) {
    recordError.value = errorMessage(e)
  } finally {
    recording.value = false
  }
}

function openSLAModal() {
  slaResult.value = null
  sessionPublishError.value = null
  slaForm.library = integrations.value?.worksuite?.libraries?.[0]?.name || ''
  slaForm.days = '30'
  slaForm.title = `SLA Report (30d): ${monitor.value?.spec?.displayName || props.name}`
  slaForm.notes = ''
  slaOpen.value = true
}

async function submitSLAReport() {
  slaBusy.value = true
  sessionPublishError.value = null
  try {
    const res = await props.api.publishSLAReport(props.name, {
      library: slaForm.library || undefined,
      title: slaForm.title.trim() || undefined,
      days: Number(slaForm.days) || 30,
      notes: slaForm.notes.trim() || undefined,
    })
    slaResult.value = res
    if (res.available) {
      toast('ok', `Published SLA report ${res.document} to Worksuite.`)
      await load()
    } else {
      toast('info', 'Worksuite service-account publish unavailable — use session fallback or copy Markdown.')
    }
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    slaBusy.value = false
  }
}

async function publishWithSession() {
  if (!slaResult.value?.previewMarkdown) return
  sessionPublishBusy.value = true
  sessionPublishError.value = null
  try {
    const doc = await publishWorksuiteDocumentWithSession(props.ctx, {
      library: slaResult.value.library || slaForm.library || 'default',
      name: slaResult.value.document,
      title: slaResult.value.title || slaForm.title.trim() || `SLA Report: ${props.name}`,
      markdown: slaResult.value.previewMarkdown,
    })
    slaResult.value = {
      ...slaResult.value,
      available: true,
      document: doc.document,
      title: doc.title,
      library: doc.library,
      reason: undefined,
    }
    toast('ok', `Published ${doc.document} to Worksuite with your session.`)
  } catch (e) {
    const msg = errorMessage(e)
    sessionPublishError.value = msg
    toast('error', `Session publish failed: ${msg}`)
  } finally {
    sessionPublishBusy.value = false
  }
}

function openRemediationModal() {
  remResult.value = null
  manifestFormat.value = 'yaml'
  remForm.pipelineRef = integrations.value?.factory?.pipelines?.[0]?.name || ''
  remForm.title = `[Reliability] Remediate ${monitor.value?.spec?.displayName || props.name} (${state.value})`
  remForm.description = ''
  remOpen.value = true
}

async function submitRemediation() {
  remBusy.value = true
  try {
    const criteria = remForm.acceptanceCriteria
      .split('\n')
      .map(s => s.trim())
      .filter(Boolean)
    const res = await props.api.createRemediationWorkItem(props.name, {
      pipelineRef: remForm.pipelineRef || undefined,
      title: remForm.title.trim() || undefined,
      description: remForm.description.trim() || undefined,
      acceptanceCriteria: criteria.length ? criteria : undefined,
    })
    remResult.value = res
    if (res.available) {
      toast('ok', `Created Draft Factory WorkItem ${res.workItem}.`)
      await load()
    } else if (res.schemaLag) {
      toast('info', 'Factory CRD rejected Draft state — copy the Draft manifest below.')
    } else {
      toast('info', 'Factory unavailable — copy the Draft manifest below.')
    }
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    remBusy.value = false
  }
}

async function destroy() {
  const ok = await confirmDialog({
    title: `Delete ${props.name}?`,
    message: 'This deletes the UptimeMonitor and removes all associated check history rows via its finalizer.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  busy.value = true
  try {
    await props.api.deleteMonitor(props.name, monitor.value?.metadata.uid)
    toast('ok', `Deleted ${props.name}.`)
    props.go('monitors', undefined, { replace: true })
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('monitors') ?? ''" @back="go('monitors', $event)">Monitors</ResourceBackLink>
  <ResourcePage
    :title="monitor?.spec?.displayName || name"
    kind="UptimeMonitor"
    :loaded="loaded && !!monitor"
    :loading="loading"
    :error="error"
    :stale="!!monitor && !!error"
    retryable
    @retry="load"
  >
    <template #status>
      <StatusBadge :status="state" :tone="monitorTone(state)" />
    </template>
    <template #actions>
      <button class="k-btn k-btn--primary" type="button" :disabled="!monitor" @click="openRecordModal">
        <Plus :size="14" aria-hidden="true" /> Record Check
      </button>
      <button class="k-btn k-btn--ghost" type="button" @click="copilotOpen = true">
        <Bot :size="14" aria-hidden="true" /> SRE Copilot
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="busy || !monitor" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> Delete
      </button>
    </template>

    <div class="up-sections">
      <div v-if="monitor" class="up-detail-toolbar" role="toolbar" aria-label="Monitor workflows">
        <button class="k-btn k-btn--ghost" type="button" @click="openSLAModal">
          <FileText :size="14" aria-hidden="true" /> Publish SLA Report
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="openRemediationModal">
          <GitPullRequest :size="14" aria-hidden="true" /> Create Remediation
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="togglePause">
          <Play v-if="monitor?.spec?.paused" :size="14" aria-hidden="true" />
          <Pause v-else :size="14" aria-hidden="true" />
          {{ monitor?.spec?.paused ? 'Resume' : 'Pause' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="acknowledge">
          <BellOff :size="14" aria-hidden="true" />
          {{ monitor?.status?.acknowledged ? 'Unacknowledge' : 'Acknowledge' }}
        </button>
      </div>

      <ConnectedAppsBar
        :integrations="integrations"
        :statuspage="statuspageDir"
        :runbooks="runbooksDir"
        :loading="integrationsLoading"
      />

      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's citation."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />

      <template v-if="monitor">
        <div v-if="linkedSLADoc || linkedWorkItem" class="up-links-strip">
          <a v-if="linkedSLADoc" class="up-linked-pill" :href="worksuiteDocumentHref(ctx, linkedSLADoc)">
            <FileText :size="12" aria-hidden="true" />
            SLA Report: <strong>{{ linkedSLADocTitle }}</strong>
            <ExternalLink :size="11" aria-hidden="true" />
          </a>
          <a v-if="linkedWorkItem" class="up-linked-pill" :href="factoryWorkItemHref(ctx, linkedWorkItem)">
            <GitPullRequest :size="12" aria-hidden="true" />
            Factory Draft: <strong>{{ linkedWorkItem }}</strong>
            <ExternalLink :size="11" aria-hidden="true" />
          </a>
        </div>

        <div class="up-kpi-strip">
          <ResourceStatCards :cards="statCards" aria-label="Monitor metrics" />
        </div>

        <UptimeCharts
          :checks="checks"
          :fallback-uptime-30d="monitor.status?.uptime30d"
          :p50-fallback="monitor.status?.p50LatencyMs"
          :p95-fallback="monitor.status?.p95LatencyMs"
          :p99-fallback="p99FromChecks"
        />

        <div class="up-detail-2col">
          <ResourceSectionCard title="Configuration" description="Monitor specification and latest check metadata.">
            <dl class="up-facts">
              <dt>Target</dt>
              <dd class="up-mono">{{ monitor.spec?.target }}</dd>
              <dt>Protocol</dt>
              <dd>{{ monitor.spec?.checkType?.toUpperCase() }}<span v-if="monitor.spec?.method"> ({{ monitor.spec.method }})</span></dd>
              <dt>Region</dt>
              <dd>{{ monitor.spec?.region || 'global' }}</dd>
              <dt>Alert Policy</dt>
              <dd>{{ monitor.spec?.alertPolicyRef || 'Default thresholds' }}</dd>
              <dt>SSL Expiry</dt>
              <dd>
                <span v-if="monitor.status?.sslDaysRemaining !== undefined" :class="sslClass(monitor.status.sslDaysRemaining)" class="up-num">
                  {{ monitor.status.sslDaysRemaining }} days remaining
                </span>
                <span v-else>—</span>
              </dd>
              <dt>Consecutive Failures</dt>
              <dd class="up-mono up-num">{{ monitor.status?.consecutiveFailures ?? 0 }}</dd>
              <dt>Tags</dt>
              <dd>
                <div v-if="monitor.spec?.tags?.length" class="up-tag-list">
                  <span v-for="t in monitor.spec.tags" :key="t" class="k-badge">{{ t }}</span>
                </div>
                <span v-else>—</span>
              </dd>
            </dl>
          </ResourceSectionCard>

          <div class="up-companion-stack">
            <ResourceSectionCard title="Correlated Statuspage Incidents" description="Cross-addon match via statuspage.samples.railgrid.ai.">
              <div v-if="!statuspageDir?.available" class="up-sub">
                Statuspage not bound in this workspace ({{ statuspageDir?.reason || 'optional' }}).
              </div>
              <div v-else-if="correlatedIncidents.length === 0" class="up-sub">
                No Statuspage incidents correlated with this monitor.
              </div>
              <ul v-else class="up-corr-list">
                <li v-for="inc in correlatedIncidents" :key="inc.name" class="up-corr-item">
                  <div class="up-corr-item__main">
                    <ShieldAlert :size="13" class="up-corr-icon--sky" aria-hidden="true" />
                    <a class="up-link" :href="statuspageIncidentHref(ctx, inc.name)">{{ inc.title }}</a>
                  </div>
                  <div class="up-corr-item__meta">
                    <span class="up-badge-sky">{{ inc.status }}</span>
                    <span class="up-sub">{{ inc.impact }}</span>
                  </div>
                </li>
              </ul>
            </ResourceSectionCard>

            <ResourceSectionCard title="Remediation Runbooks" description="Matching playbooks from runbooks.samples.railgrid.ai.">
              <div v-if="!runbooksDir?.available" class="up-sub">
                Runbooks not bound in this workspace ({{ runbooksDir?.reason || 'optional' }}).
              </div>
              <div v-else-if="correlatedRunbooks.length === 0" class="up-sub">
                No remediation runbooks match this monitor's name or tags.
              </div>
              <ul v-else class="up-corr-list">
                <li v-for="rb in correlatedRunbooks" :key="rb.name" class="up-corr-item">
                  <div class="up-corr-item__main">
                    <BookOpen :size="13" class="up-corr-icon--accent" aria-hidden="true" />
                    <a class="up-link" :href="runbookHref(ctx, rb.name)">{{ rb.title }}</a>
                  </div>
                  <div class="up-corr-item__meta">
                    <span class="up-badge-muted up-num">{{ rb.stepCount }} steps</span>
                    <span class="up-sub">{{ rb.severity }}</span>
                  </div>
                </li>
              </ul>
            </ResourceSectionCard>
          </div>
        </div>

        <ResourceSectionCard title="Check History" description="Stored in workspace-scoped Postgres table uptime_checks with escaped literal search.">
          <template #actions>
            <button class="k-btn k-btn--ghost" type="button" :disabled="checks.length === 0" @click="exportChecksCSV">
              <Download :size="13" aria-hidden="true" /> Export CSV
            </button>
          </template>
          <form class="up-filters" style="margin-bottom: 12px;" @submit.prevent="loadChecksOnly">
            <input
              v-model="checkSearch"
              class="k-input up-search"
              type="search"
              placeholder="Search check message, region, or status (literal match)…"
              aria-label="Search check history"
            />
            <button class="k-btn k-btn--ghost" type="submit">Search</button>
          </form>
          <ResourceTable
            :columns="columns"
            :rows="checkRows"
            variant="simple"
            row-key="id"
            aria-label="Check history"
            :loaded="loaded"
            :loading="loading"
            empty-text="No checks recorded yet."
          >
            <template #checkedAt="{ value }">
              <ResourceTimestamp :value="String(value)" label="Checked at" />
            </template>
            <template #status="{ value }">
              <StatusBadge :status="String(value)" :tone="monitorTone(String(value))" />
            </template>
            <template #statusCode="{ value }">
              <span class="up-mono up-num">{{ value || '—' }}</span>
            </template>
            <template #latencyMs="{ value }">
              <span class="up-mono up-num">{{ value }} ms</span>
            </template>
            <template #errorMessage="{ value }">
              <span>{{ value || '—' }}</span>
            </template>
          </ResourceTable>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="monitor.status?.conditions ?? []"
          :generation="monitor.metadata.generation"
          :observed-generation="monitor.status?.observedGeneration"
          empty-text="Waiting for controller reconciliation."
        />
      </template>
    </div>

    <SreCopilotDrawer
      :open="copilotOpen"
      :ctx="ctx"
      :monitor-name="name"
      :title="`SRE Copilot · ${monitor?.spec?.displayName || name}`"
      context-hint="Scoped to this monitor's telemetry & SLA"
      @close="copilotOpen = false"
    />

    <!-- Record Synthetic Check Modal -->
    <ModalDialog
      :open="recordOpen"
      title="Record Synthetic Check"
      description="Calls POST …/uptimemonitors/{name}/record-check and recomputes rolling status metrics."
      size="sm"
      panel-class="up-modal-panel"
      @close="recordOpen = false"
    >
      <form @submit.prevent="submitRecord">
        <div class="up-form-grid">
          <div class="up-field">
            <span class="up-field-label">Status</span>
            <FormSelect v-model="checkStatus" :options="checkStatusOptions" aria-label="Check status" />
          </div>
          <label class="up-field">
            <span class="up-field-label">Status Code</span>
            <input v-model="checkCode" class="k-input" type="number" min="0" max="599" />
          </label>
          <label class="up-field">
            <span class="up-field-label">Latency (ms)</span>
            <input v-model="checkLatency" class="k-input" type="number" min="0" max="120000" />
          </label>
          <label class="up-field">
            <span class="up-field-label">Region</span>
            <input v-model="checkRegion" class="k-input" type="text" placeholder="us-east-1" />
          </label>
          <label class="up-field up-form-full">
            <span class="up-field-label">SSL Days Remaining (optional)</span>
            <input v-model="checkSSL" class="k-input" type="number" min="0" placeholder="e.g. 60" />
          </label>
          <label class="up-field up-form-full">
            <span class="up-field-label">Error / Note (optional)</span>
            <input v-model="checkMessage" class="k-input" type="text" placeholder="Optional diagnostic message" />
          </label>
        </div>
        <p v-if="recordError" class="up-field-error" style="margin-top: 10px;">{{ recordError }}</p>
        <div class="up-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="recording" @click="recordOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="recording">
            {{ recording ? 'Recording…' : 'Record Check' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <!-- Publish SLA Report -> Worksuite Modal -->
    <ModalDialog
      :open="slaOpen"
      title="Publish SLA Report to Worksuite"
      description="Calls virtual documentlibraries/default/create-document directly with Markdown preview fallback."
      size="lg"
      panel-class="up-modal-panel up-modal-panel--wide"
      @close="slaOpen = false"
    >
      <template v-if="!slaResult">
        <form @submit.prevent="submitSLAReport">
          <div class="up-form-grid">
            <div class="up-field">
              <span class="up-field-label">Worksuite Library</span>
              <FormSelect v-model="slaForm.library" :options="libraryOptions" aria-label="Worksuite library" />
            </div>
            <div class="up-field">
              <span class="up-field-label">SLA Window</span>
              <FormSelect v-model="slaForm.days" :options="windowOptions" aria-label="SLA window" />
            </div>
            <label class="up-field up-form-full">
              <span class="up-field-label">Document Title</span>
              <input v-model="slaForm.title" class="k-input" type="text" required />
            </label>
            <label class="up-field up-form-full">
              <span class="up-field-label">Executive Notes (optional)</span>
              <textarea v-model="slaForm.notes" class="k-input" rows="3" placeholder="Highlights, incident context, SLA commitments…" />
            </label>
          </div>
          <div class="up-modal-actions">
            <button class="k-btn k-btn--ghost" type="button" :disabled="slaBusy" @click="slaOpen = false">Cancel</button>
            <button class="k-btn k-btn--primary" type="submit" :disabled="slaBusy">
              {{ slaBusy ? 'Publishing…' : 'Publish to Worksuite' }}
            </button>
          </div>
        </form>
      </template>

      <template v-else-if="slaResult.available">
        <div class="up-result-box up-result-box--ok">
          <p class="up-result-title">Published to Worksuite</p>
          <p class="up-result-meta">
            Document <code>{{ slaResult.document }}</code> in library <code>{{ slaResult.library }}</code>.
          </p>
        </div>
        <div class="up-modal-actions">
          <a v-if="slaResult.document" class="k-btn k-btn--primary" :href="worksuiteDocumentHref(ctx, slaResult.document)">
            Open in Worksuite <ExternalLink :size="13" aria-hidden="true" />
          </a>
          <button class="k-btn k-btn--ghost" type="button" @click="slaOpen = false">Done</button>
        </div>
      </template>

      <template v-else>
        <div class="up-result-box up-result-box--warn">
          <p class="up-result-title">Worksuite service-account unavailable</p>
          <p class="up-result-meta">{{ slaResult.reason || 'Publish directly with your signed-in session or export the Markdown.' }}</p>
        </div>
        <div v-if="sessionPublishError" class="up-result-box up-result-box--danger" role="alert">
          <p class="up-result-title">Session publish failed</p>
          <p class="up-result-meta">{{ sessionPublishError }}</p>
        </div>
        <pre v-if="slaResult.previewMarkdown" class="up-code-preview">{{ slaResult.previewMarkdown }}</pre>
        <div class="up-modal-actions up-modal-actions--single-row">
          <button
            class="k-btn k-btn--primary"
            type="button"
            :disabled="sessionPublishBusy"
            @click="publishWithSession"
          >
            {{ sessionPublishBusy ? 'Publishing…' : 'Publish with your session' }}
          </button>
          <button
            v-if="slaResult.previewMarkdown"
            class="k-btn k-btn--ghost"
            type="button"
            @click="copyText(slaResult.previewMarkdown!, 'SLA Markdown')"
          >
            <Copy :size="13" aria-hidden="true" /> Copy .md
          </button>
          <button
            v-if="slaResult.previewMarkdown"
            class="k-btn k-btn--ghost"
            type="button"
            @click="downloadMarkdown(`${slaResult.document || name}-sla.md`, slaResult.previewMarkdown!)"
          >
            <Download :size="13" aria-hidden="true" /> Download .md
          </button>
          <button class="k-btn k-btn--ghost" type="button" @click="slaOpen = false">Close</button>
        </div>
      </template>
    </ModalDialog>

    <!-- Create Remediation -> Factory Draft Modal -->
    <ModalDialog
      :open="remOpen"
      title="Create Remediation WorkItem (Draft)"
      description="Strictly creates Factory WorkItems in state Draft (never Active) for human review before execution."
      size="md"
      panel-class="up-modal-panel"
      @close="remOpen = false"
    >
      <template v-if="!remResult">
        <form @submit.prevent="submitRemediation">
          <div class="up-form-grid">
            <div class="up-field up-form-full">
              <span class="up-field-label">Factory Pipeline</span>
              <FormSelect
                v-if="pipelineOptions.length > 0"
                v-model="remForm.pipelineRef"
                :options="pipelineOptions"
                aria-label="Factory pipeline"
              />
              <input v-else v-model="remForm.pipelineRef" class="k-input" type="text" placeholder="default-pipeline (Factory unbound — will output Draft manifest)" />
            </div>
            <label class="up-field up-form-full">
              <span class="up-field-label">WorkItem Title</span>
              <input v-model="remForm.title" class="k-input" type="text" required />
            </label>
            <label class="up-field up-form-full">
              <span class="up-field-label">Scope / Description</span>
              <textarea v-model="remForm.description" class="k-input" rows="3" placeholder="Remediation context, affected region, latency targets…" />
            </label>
            <label class="up-field up-form-full">
              <span class="up-field-label">Acceptance Criteria (one per line)</span>
              <textarea v-model="remForm.acceptanceCriteria" class="k-input" rows="3" />
            </label>
          </div>
          <div class="up-modal-actions">
            <button class="k-btn k-btn--ghost" type="button" :disabled="remBusy" @click="remOpen = false">Cancel</button>
            <button class="k-btn k-btn--primary" type="submit" :disabled="remBusy">
              {{ remBusy ? 'Creating…' : 'Create Draft WorkItem' }}
            </button>
          </div>
        </form>
      </template>

      <template v-else-if="remResult.available">
        <div class="up-result-box up-result-box--ok">
          <p class="up-result-title">Created Draft WorkItem</p>
          <p class="up-result-meta">
            <code>{{ remResult.workItem }}</code> in pipeline <code>{{ remResult.pipeline }}</code> with <code>state: "Draft"</code>.
          </p>
        </div>
        <div class="up-modal-actions">
          <a v-if="remResult.workItem" class="k-btn k-btn--primary" :href="factoryWorkItemHref(ctx, remResult.workItem)">
            Open in Factory <ExternalLink :size="13" aria-hidden="true" />
          </a>
          <button class="k-btn k-btn--ghost" type="button" @click="remOpen = false">Done</button>
        </div>
      </template>

      <template v-else>
        <div class="up-result-box up-result-box--warn">
          <p class="up-result-title">
            {{ remResult.schemaLag ? 'Factory CRD Schema Lag (Draft enum unavailable)' : 'Factory unavailable — Draft manifest ready' }}
          </p>
          <p class="up-result-meta">{{ remResult.reason }}</p>
        </div>
        <div class="up-manifest-tabs">
          <button
            type="button"
            class="up-tab-btn"
            :class="{ 'up-tab-btn--active': manifestFormat === 'yaml' }"
            @click="manifestFormat = 'yaml'"
          >
            YAML (Draft)
          </button>
          <button
            type="button"
            class="up-tab-btn"
            :class="{ 'up-tab-btn--active': manifestFormat === 'json' }"
            @click="manifestFormat = 'json'"
          >
            JSON (Draft)
          </button>
        </div>
        <pre class="up-code-preview">{{ manifestFormat === 'yaml' ? remResult.manifestYAML : remResult.manifestJSON }}</pre>
        <div class="up-modal-actions">
          <button
            class="k-btn k-btn--primary"
            type="button"
            @click="copyText((manifestFormat === 'yaml' ? remResult.manifestYAML : remResult.manifestJSON) || '', `Draft ${manifestFormat.toUpperCase()} manifest`)"
          >
            <Copy :size="13" aria-hidden="true" /> Copy {{ manifestFormat.toUpperCase() }}
          </button>
          <button class="k-btn k-btn--ghost" type="button" @click="remOpen = false">Close</button>
        </div>
      </template>
    </ModalDialog>
  </ResourcePage>
</template>
