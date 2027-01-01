<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Activity,
  AlertTriangle,
  Bot,
  CheckCircle2,
  Download,
  Gauge,
  Pause,
  Play,
  Plus,
  RefreshCw,
  Sparkles,
} from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  formatLatency,
  monitorTone,
  NAME_PATTERN,
  newAlertPolicy,
  newMaintenanceWindow,
  newMonitor,
  parseTags,
  sslBadgeTone,
  type AlertPolicy,
  type CheckStatus,
  type CheckType,
  type IntegrationsResponse,
  type MonitorSummary,
  type OverviewResponse,
} from '../addon'
import { errorMessage, type UptimeAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import SreCopilotDrawer from '../components/SreCopilotDrawer.vue'
import type { UptimeContext } from '../context'
import {
  buildCSV,
  correlateStatusIncidents,
  downloadTextFile,
  loadRunbooksDirectory,
  loadStatuspageDirectory,
  type RunbooksDirectory,
  type StatuspageDirectory,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: UptimeAPI
  ctx: UptimeContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const overview = ref<OverviewResponse | null>(null)
const policies = ref<AlertPolicy[]>([])
const integrations = ref<IntegrationsResponse | null>(null)
const statuspageDir = ref<StatuspageDirectory | null>(null)
const runbooksDir = ref<RunbooksDirectory | null>(null)
const integrationsLoading = ref(false)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const seeding = ref(false)
const busyMonitor = ref<string | null>(null)
const copilotOpen = ref(false)

const search = ref('')
const stateFilter = ref('all')
const typeFilter = ref('all')

const createOpen = ref(false)
const creating = ref(false)
const createError = ref<string | null>(null)
const formName = ref('')
const formDisplayName = ref('')
const formCheckType = ref<CheckType>('http')
const formTarget = ref('')
const formRegion = ref('us-east-1')
const formInterval = ref('60')
const formTimeout = ref('10')
const formPolicy = ref('')
const formTags = ref('')

const stateOptions = [
  { value: 'all', label: 'All states' },
  { value: 'up', label: 'Up' },
  { value: 'degraded', label: 'Degraded' },
  { value: 'down', label: 'Down' },
  { value: 'paused', label: 'Paused' },
  { value: 'unknown', label: 'Unknown' },
]

const typeOptions = [
  { value: 'all', label: 'All types' },
  { value: 'http', label: 'HTTP' },
  { value: 'tcp', label: 'TCP' },
  { value: 'dns', label: 'DNS' },
  { value: 'ssl', label: 'SSL' },
  { value: 'heartbeat', label: 'Heartbeat' },
]

const createTypeOptions = typeOptions.filter(o => o.value !== 'all')

const policyOptions = computed(() => [
  { value: '', label: 'Default thresholds' },
  ...policies.value.map(p => ({ value: p.metadata.name, label: p.spec?.displayName || p.metadata.name })),
])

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

async function load() {
  loading.value = true
  try {
    const [ov, pols] = await Promise.all([props.api.overview(), props.api.listPolicies()])
    overview.value = ov
    policies.value = pols
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
void loadIntegrations()
useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.watchMonitors(), props.api.watchPolicies(), props.api.watchWindows()] }),
  load,
)

const statCards = computed<ResourceStatCard[]>(() => {
  const ov = overview.value
  const p99Text = ov?.avgP99LatencyMs && ov.avgP99LatencyMs > 0 ? `p99 ${ov.avgP99LatencyMs} ms` : 'Across active monitors'
  return [
    {
      id: 'uptime-30d',
      label: 'Global Uptime 30d',
      value: ov?.avgUptime30d ?? '—',
      detail: `${ov?.monitorsTotal ?? 0} total monitors`,
      icon: Activity,
      tone: 'success',
      mono: true,
    },
    {
      id: 'monitors-up',
      label: 'Monitors Up',
      value: ov ? `${ov.monitorsUp}/${ov.monitorsTotal}` : '0/0',
      detail: ov ? `${ov.monitorsPaused} paused · ${ov.monitorsDegraded} degraded` : 'No checks yet',
      icon: CheckCircle2,
      tone: ov && ov.monitorsDown > 0 ? 'warning' : 'success',
      mono: true,
    },
    {
      id: 'avg-p95',
      label: 'Avg p95 Latency',
      value: ov && ov.avgP95LatencyMs > 0 ? `${ov.avgP95LatencyMs} ms` : '—',
      detail: p99Text,
      icon: Gauge,
      tone: 'default',
      mono: true,
    },
    {
      id: 'firing-alerts',
      label: 'Firing Alerts',
      value: ov?.firingAlerts ?? 0,
      detail: ov && ov.monitorsDown > 0 ? `${ov.monitorsDown} down` : 'All clear',
      icon: AlertTriangle,
      tone: ov && ov.firingAlerts > 0 ? 'danger' : 'default',
      mono: true,
    },
  ]
})

const filteredMonitors = computed<MonitorSummary[]>(() => {
  const items = overview.value?.monitors ?? []
  const q = search.value.trim().toLowerCase()
  return items.filter(m => {
    if (stateFilter.value !== 'all' && m.state !== stateFilter.value) return false
    if (typeFilter.value !== 'all' && m.checkType !== typeFilter.value) return false
    if (q) {
      const hay = `${m.name} ${m.displayName} ${m.target} ${m.region} ${(m.tags ?? []).join(' ')}`.toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

const monitorRows = computed(() => filteredMonitors.value.map(m => ({ ...m }) as Record<string, unknown>))
function asMonitor(row: Record<string, unknown>): MonitorSummary {
  return row as unknown as MonitorSummary
}

const columns = [
  { key: 'displayName', label: 'Monitor', primary: true },
  { key: 'state', label: 'State' },
  { key: 'recentChecks', label: 'Last 30 checks' },
  { key: 'uptime30d', label: '30d Uptime' },
  { key: 'p95LatencyMs', label: 'p95 / p99' },
  { key: 'sslDaysRemaining', label: 'SSL' },
  { key: 'actions', label: '' },
]

function barClass(status?: CheckStatus): string {
  if (status === 'up') return 'up-bar up-bar--up'
  if (status === 'degraded') return 'up-bar up-bar--degraded'
  if (status === 'down') return 'up-bar up-bar--down'
  return 'up-bar'
}

function paddedBars(bars: CheckStatus[]): Array<CheckStatus | undefined> {
  const count = 30
  if (bars.length >= count) return bars.slice(bars.length - count)
  return [...Array<undefined>(count - bars.length), ...bars]
}

function sslClass(days?: number): string {
  const tone = sslBadgeTone(days)
  if (tone === 'danger') return 'up-badge-danger'
  if (tone === 'warning') return 'up-badge-warn'
  if (tone === 'success') return 'up-badge-ok'
  return 'up-badge-muted'
}

function incidentMatchCount(m: MonitorSummary): number {
  return correlateStatusIncidents(statuspageDir.value, m).filter(i => i.status !== 'resolved').length
}

function exportCSV() {
  const rows = filteredMonitors.value.map(m => [
    m.name,
    m.displayName,
    m.checkType,
    m.target,
    m.region,
    m.state,
    m.uptime24h,
    m.uptime30d,
    m.p50LatencyMs,
    m.p95LatencyMs,
    m.p99LatencyMs ?? '',
    m.sslDaysRemaining ?? '',
    m.consecutiveFailures,
    (m.tags ?? []).join('; '),
  ])
  const csv = buildCSV(
    ['name', 'displayName', 'checkType', 'target', 'region', 'state', 'uptime24h', 'uptime30d', 'p50Ms', 'p95Ms', 'p99Ms', 'sslDaysRemaining', 'consecutiveFailures', 'tags'],
    rows,
  )
  downloadTextFile(`uptime-monitors-${new Date().toISOString().slice(0, 10)}.csv`, csv, 'text/csv;charset=utf-8')
  toast('ok', `Exported ${rows.length} monitor(s) to CSV.`)
}

async function togglePause(m: MonitorSummary) {
  busyMonitor.value = m.name
  try {
    if (m.paused) {
      await props.api.resumeMonitor(m.name)
      toast('ok', `Resumed ${m.displayName || m.name}.`)
    } else {
      await props.api.pauseMonitor(m.name)
      toast('info', `Paused ${m.displayName || m.name}.`)
    }
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busyMonitor.value = null
  }
}

function openCreateModal() {
  createError.value = null
  formName.value = ''
  formDisplayName.value = ''
  formCheckType.value = 'http'
  formTarget.value = ''
  formRegion.value = 'us-east-1'
  formInterval.value = '60'
  formTimeout.value = '10'
  formPolicy.value = policies.value[0]?.metadata.name ?? ''
  formTags.value = ''
  createOpen.value = true
}

async function submitCreate() {
  const name = formName.value.trim()
  if (!NAME_PATTERN.test(name)) {
    createError.value = 'Name must be lowercase alphanumeric with hyphens (DNS label).'
    return
  }
  if (!formDisplayName.value.trim() || !formTarget.value.trim()) {
    createError.value = 'Display name and target are required.'
    return
  }
  creating.value = true
  createError.value = null
  try {
    const mon = newMonitor({
      name,
      displayName: formDisplayName.value,
      checkType: formCheckType.value,
      target: formTarget.value,
      region: formRegion.value,
      intervalSeconds: Number(formInterval.value) || 60,
      timeoutSeconds: Number(formTimeout.value) || 10,
      alertPolicyRef: formPolicy.value || undefined,
      tags: parseTags(formTags.value),
    })
    await props.api.createMonitor(mon)
    createOpen.value = false
    toast('ok', `Created monitor ${name}.`)
    await load()
  } catch (e) {
    createError.value = errorMessage(e)
  } finally {
    creating.value = false
  }
}

function isAlreadyExists(err: unknown): boolean {
  const msg = errorMessage(err).toLowerCase()
  return msg.includes('already exists') || msg.includes('alreadyexists')
}

async function seedDemoWorkspace() {
  seeding.value = true
  try {
    const demoPolicies = [
      newAlertPolicy({
        name: 'tier1-critical',
        displayName: 'Tier-1 Critical SLA',
        failureThreshold: 2,
        recoveryThreshold: 2,
        latencyBudgetMs: 250,
        severity: 'critical',
        escalationNote: 'Page primary platform on-call and inspect ingress metrics.',
      }),
      newAlertPolicy({
        name: 'standard-warning',
        displayName: 'Standard Warning',
        failureThreshold: 3,
        recoveryThreshold: 1,
        latencyBudgetMs: 500,
        severity: 'warning',
        escalationNote: 'Review during business hours.',
      }),
    ]
    for (const p of demoPolicies) {
      try {
        await props.api.createPolicy(p)
      } catch (e) {
        if (!isAlreadyExists(e)) throw e
      }
    }

    const now = Date.now()
    const mw = newMaintenanceWindow({
      name: 'weekend-postgres-upgrade',
      displayName: 'Weekend Postgres Minor Upgrade',
      description: 'Planned rolling restart window for analytics replica.',
      monitorRefs: ['analytics-replica-tcp'],
      startsAt: new Date(now + 2 * 24 * 3600 * 1000).toISOString().replace(/\.\d{3}Z$/, 'Z'),
      endsAt: new Date(now + 2 * 24 * 3600 * 1000 + 2 * 3600 * 1000).toISOString().replace(/\.\d{3}Z$/, 'Z'),
      status: 'scheduled',
    })
    try {
      await props.api.createWindow(mw)
    } catch (e) {
      if (!isAlreadyExists(e)) throw e
    }

    const demoMonitors = [
      {
        spec: newMonitor({
          name: 'api-gateway-http',
          displayName: 'API Gateway',
          checkType: 'http',
          target: 'https://api.example.com/healthz',
          region: 'us-east-1',
          alertPolicyRef: 'tier1-critical',
          tags: ['prod', 'edge', 'api'],
        }),
        pattern: 'healthy' as const,
        baseLatency: 48,
        sslDays: 74,
      },
      {
        spec: newMonitor({
          name: 'checkout-http',
          displayName: 'Checkout Service',
          checkType: 'http',
          target: 'https://checkout.example.com/ready',
          region: 'eu-central-1',
          alertPolicyRef: 'tier1-critical',
          tags: ['prod', 'payments', 'checkout'],
        }),
        pattern: 'degraded' as const,
        baseLatency: 280,
        sslDays: 19,
      },
      {
        spec: newMonitor({
          name: 'analytics-replica-tcp',
          displayName: 'Analytics Postgres TCP',
          checkType: 'tcp',
          target: 'db-replica.internal:5432',
          region: 'us-west-2',
          alertPolicyRef: 'standard-warning',
          tags: ['data', 'postgres'],
        }),
        pattern: 'healthy' as const,
        baseLatency: 19,
        sslDays: undefined,
      },
      {
        spec: newMonitor({
          name: 'public-dns-apex',
          displayName: 'Apex DNS Resolution',
          checkType: 'dns',
          target: 'example.com',
          region: 'global',
          alertPolicyRef: 'tier1-critical',
          tags: ['dns', 'edge'],
        }),
        pattern: 'healthy' as const,
        baseLatency: 14,
        sslDays: undefined,
      },
      {
        spec: newMonitor({
          name: 'edge-tls-cert',
          displayName: 'Edge TLS Certificate',
          checkType: 'ssl',
          target: 'edge.example.com:443',
          region: 'us-east-1',
          alertPolicyRef: 'tier1-critical',
          tags: ['security', 'tls'],
        }),
        pattern: 'expiring' as const,
        baseLatency: 62,
        sslDays: 6,
      },
      {
        spec: newMonitor({
          name: 'nightly-billing-cron',
          displayName: 'Nightly Billing Heartbeat',
          checkType: 'heartbeat',
          target: 'hb_nightly_billing_v2',
          region: 'us-east-1',
          alertPolicyRef: 'tier1-critical',
          tags: ['cron', 'billing'],
        }),
        pattern: 'down' as const,
        baseLatency: 0,
        sslDays: undefined,
      },
    ]

    let createdChecks = 0
    for (const item of demoMonitors) {
      let created = false
      try {
        await props.api.createMonitor(item.spec)
        created = true
      } catch (e) {
        if (!isAlreadyExists(e)) throw e
      }
      const existing = created ? [] : await props.api.checks({ monitor: item.spec.metadata.name, limit: 1 })
      if (existing.length > 0) continue

      for (let i = 11; i >= 0; i--) {
        const checkedAt = new Date(now - i * 5 * 60 * 1000).toISOString().replace(/\.\d{3}Z$/, 'Z')
        let status: CheckStatus = 'up'
        let code = item.spec.spec?.checkType === 'http' ? 200 : 0
        let latency = item.baseLatency + ((i * 7) % 23)
        let errorMessage = ''

        if (item.pattern === 'degraded' && i < 3) {
          status = 'degraded'
          latency = 340 + i * 25
          errorMessage = 'Elevated upstream latency above 250ms budget'
        } else if (item.pattern === 'down' && i < 2) {
          status = 'down'
          code = 0
          latency = 0
          errorMessage = 'Missed expected heartbeat window'
        } else if (item.pattern === 'expiring' && i === 0) {
          status = 'degraded'
          errorMessage = 'Certificate expires within 7 days'
        }
        await props.api.recordCheck(item.spec.metadata.name, {
          status,
          statusCode: code,
          latencyMs: latency,
          region: item.spec.spec?.region,
          sslDaysRemaining: item.sslDays,
          errorMessage: errorMessage || undefined,
          checkedAt,
        })
        createdChecks++
      }
    }

    toast('ok', createdChecks > 0 ? `Seeded demo workspace (${createdChecks} check runs).` : 'Demo workspace already seeded.')
    await load()
  } catch (e) {
    toast('error', `Demo seed failed: ${errorMessage(e)}`)
  } finally {
    seeding.value = false
  }
}
</script>

<template>
  <ResourcePage
    title="Uptime Monitors"
    subtitle="Synthetic probes, heartbeats, SLA percentiles, and alert status — zero external SaaS keys."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="!!overview && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="() => { load(); loadIntegrations() }">
        <RefreshCw :size="14" aria-hidden="true" /> Refresh
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="filteredMonitors.length === 0" @click="exportCSV">
        <Download :size="14" aria-hidden="true" /> Export CSV
      </button>
      <button class="k-btn k-btn--ghost" type="button" @click="copilotOpen = true">
        <Bot :size="14" aria-hidden="true" /> SRE Copilot
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemoWorkspace">
        <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? 'Seeding…' : 'Seed Demo' }}
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openCreateModal">
        <Plus :size="14" aria-hidden="true" /> New Monitor
      </button>
    </template>

    <div class="up-sections">
      <ConnectedAppsBar
        :integrations="integrations"
        :statuspage="statuspageDir"
        :runbooks="runbooksDir"
        :loading="integrationsLoading"
      />

      <div class="up-kpi-strip">
        <ResourceStatCards :cards="statCards" aria-label="Uptime KPIs" />
      </div>

      <div v-if="loaded && (overview?.monitorsTotal ?? 0) === 0" class="up-empty-state">
        <h2 class="up-empty-title">No monitors configured yet</h2>
        <p class="up-empty-desc">
          Create your first HTTP, TCP, DNS, SSL, or Heartbeat monitor, or seed a complete demo workspace with 6 monitors, 2 alert policies, 1 maintenance window, and check history.
        </p>
        <div class="up-empty-actions">
          <button class="k-btn k-btn--primary" type="button" @click="openCreateModal">
            <Plus :size="14" aria-hidden="true" /> New Monitor
          </button>
          <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemoWorkspace">
            <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}
          </button>
        </div>
      </div>

      <ResourceSectionCard
        v-else
        title="Monitors"
        description="Rolling availability bars show the 30 most recent probe or heartbeat results."
      >
        <div class="up-filters" style="margin-bottom: 12px;">
          <input
            v-model="search"
            class="k-input up-search"
            type="search"
            placeholder="Filter by name, target, region, or tag…"
            aria-label="Filter monitors"
          />
          <div class="up-select">
            <FormSelect v-model="stateFilter" :options="stateOptions" aria-label="Filter by state" />
          </div>
          <div class="up-select">
            <FormSelect v-model="typeFilter" :options="typeOptions" aria-label="Filter by check type" />
          </div>
        </div>

        <ResourceTable
          :columns="columns"
          :rows="monitorRows"
          variant="simple"
          row-key="name"
          aria-label="Uptime monitors"
          :loaded="loaded"
          :loading="loading"
          empty-text="No monitors match your filters."
        >
          <template #displayName="{ row }">
            <div class="up-mon-title-row">
              <a
                class="up-link"
                :href="href(`monitors/${encodeURIComponent(asMonitor(row).name)}`)"
                @click="go(`monitors/${encodeURIComponent(asMonitor(row).name)}`, $event)"
              >
                {{ asMonitor(row).displayName || asMonitor(row).name }}
              </a>
              <span v-if="incidentMatchCount(asMonitor(row)) > 0" class="up-badge-sky up-num">
                {{ incidentMatchCount(asMonitor(row)) }} {{ incidentMatchCount(asMonitor(row)) === 1 ? 'incident' : 'incidents' }}
              </span>
            </div>
            <span class="up-sub">{{ asMonitor(row).checkType.toUpperCase() }} · {{ asMonitor(row).target }} · {{ asMonitor(row).region || 'global' }}</span>
          </template>
          <template #state="{ row }">
            <StatusBadge :status="asMonitor(row).state" :tone="monitorTone(asMonitor(row).state)" />
            <span v-if="asMonitor(row).inMaintenance" class="up-sub">Maintenance</span>
            <span v-else-if="asMonitor(row).acknowledged" class="up-sub">Acknowledged</span>
          </template>
          <template #recentChecks="{ row }">
            <div class="up-bar-strip" :aria-label="`${asMonitor(row).recentChecks.length} recent checks`">
              <span
                v-for="(st, idx) in paddedBars(asMonitor(row).recentChecks)"
                :key="idx"
                :class="barClass(st)"
                :title="st ? `Check: ${st}` : 'No check'"
              />
            </div>
          </template>
          <template #uptime30d="{ row }">
            <span class="up-mono up-num up-nowrap">{{ asMonitor(row).uptime30d || '—' }}</span>
          </template>
          <template #p95LatencyMs="{ row }">
            <span class="up-mono up-num up-nowrap">{{ formatLatency(asMonitor(row).p95LatencyMs) }}</span>
            <span v-if="asMonitor(row).p99LatencyMs" class="up-sub up-mono up-num up-nowrap">p99 {{ asMonitor(row).p99LatencyMs }} ms</span>
          </template>
          <template #sslDaysRemaining="{ row }">
            <span v-if="asMonitor(row).sslDaysRemaining !== undefined && asMonitor(row).sslDaysRemaining !== null" :class="sslClass(asMonitor(row).sslDaysRemaining)" class="up-num">
              {{ asMonitor(row).sslDaysRemaining }}d
            </span>
            <span v-else class="up-sub">—</span>
          </template>
          <template #actions="{ row }">
            <div class="up-row-actions">
              <button
                class="k-btn k-btn--ghost"
                type="button"
                :disabled="busyMonitor === asMonitor(row).name"
                @click="togglePause(asMonitor(row))"
              >
                <Play v-if="asMonitor(row).paused" :size="13" aria-hidden="true" />
                <Pause v-else :size="13" aria-hidden="true" />
                {{ asMonitor(row).paused ? 'Resume' : 'Pause' }}
              </button>
            </div>
          </template>
        </ResourceTable>
      </ResourceSectionCard>
    </div>

    <SreCopilotDrawer
      :open="copilotOpen"
      :ctx="ctx"
      title="SRE Copilot"
      context-hint="Workspace uptime, latency & SLA assistant"
      @close="copilotOpen = false"
    />

    <ModalDialog
      :open="createOpen"
      title="New Uptime Monitor"
      description="Create a cluster-scoped HTTP, TCP, DNS, SSL, or Heartbeat monitor in this workspace."
      size="md"
      panel-class="up-modal-panel"
      @close="createOpen = false"
    >
      <form @submit.prevent="submitCreate">
        <div class="up-form-grid">
          <label class="up-field">
            <span class="up-field-label">Resource Name</span>
            <input v-model="formName" class="k-input" type="text" placeholder="api-gateway-http" required />
          </label>
          <label class="up-field">
            <span class="up-field-label">Display Name</span>
            <input v-model="formDisplayName" class="k-input" type="text" placeholder="API Gateway" required />
          </label>
          <div class="up-field">
            <span class="up-field-label">Check Type</span>
            <FormSelect v-model="formCheckType" :options="createTypeOptions" aria-label="Check type" />
          </div>
          <label class="up-field">
            <span class="up-field-label">Region</span>
            <input v-model="formRegion" class="k-input" type="text" placeholder="us-east-1" />
          </label>
          <label class="up-field up-form-full">
            <span class="up-field-label">Target (URL, host:port, domain, or heartbeat key)</span>
            <input v-model="formTarget" class="k-input" type="text" placeholder="https://api.example.com/healthz" required />
          </label>
          <label class="up-field">
            <span class="up-field-label">Interval (seconds)</span>
            <input v-model="formInterval" class="k-input" type="number" min="10" max="86400" />
          </label>
          <label class="up-field">
            <span class="up-field-label">Timeout (seconds)</span>
            <input v-model="formTimeout" class="k-input" type="number" min="1" max="120" />
          </label>
          <div class="up-field">
            <span class="up-field-label">Alert Policy</span>
            <FormSelect v-model="formPolicy" :options="policyOptions" aria-label="Alert policy" />
          </div>
          <label class="up-field">
            <span class="up-field-label">Tags (comma-separated)</span>
            <input v-model="formTags" class="k-input" type="text" placeholder="prod, edge" />
          </label>
        </div>
        <p v-if="createError" class="up-field-error" style="margin-top: 10px;">{{ createError }}</p>
        <div class="up-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="creating" @click="createOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="creating">
            {{ creating ? 'Creating…' : 'Create Monitor' }}
          </button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
