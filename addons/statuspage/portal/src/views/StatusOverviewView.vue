<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Activity,
  AlertTriangle,
  CalendarClock,
  CheckCircle2,
  Cpu,
  Database,
  Eye,
  Layers,
  MessageSquare,
  Server,
  ShieldAlert,
  Sparkles,
  Wrench,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  componentStatusLabel,
  componentStatusTone,
  formatDuration,
  incidentImpactLabel,
  incidentImpactTone,
  incidentStatusLabel,
  incidentStatusTone,
  maintenanceStatusLabel,
  maintenanceStatusTone,
  type ComponentSummary,
  type IntegrationsResponse,
  type StatusSummary,
} from '../addon'
import { errorMessage, type StatuspageAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import UptimeStripSvg from '../components/UptimeStripSvg.vue'
import { canAskAssistant, type StatuspageContext } from '../context'
import {
  loadHelpdeskDirectory,
  loadRunbooksDirectory,
  type HelpdeskDirectory,
  type RunbooksDirectory,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: StatuspageAPI
  ctx: StatuspageContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const summary = ref<StatusSummary | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const helpdesk = ref<HelpdeskDirectory | null>(null)
const runbooks = ref<RunbooksDirectory | null>(null)
const publicPreview = ref(false)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const seeding = ref(false)
const seedProgress = ref('')

function syncViewState(): void {
  if (!props.ctx.publishViewState) return
  props.ctx.publishViewState({
    mode: publicPreview.value ? 'statuspage-public-preview' : 'statuspage-overview',
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['statuspage', 'incidents'] } : {}),
  })
}
watch(publicPreview, syncViewState, { immediate: true })
onBeforeUnmount(() => props.ctx.publishViewState?.(null))

async function loadIntegrations(): Promise<void> {
  const [integ, hd, rb] = await Promise.all([
    props.api.integrations().catch(() => null),
    loadHelpdeskDirectory(props.ctx),
    loadRunbooksDirectory(props.ctx),
  ])
  integrations.value = integ
  helpdesk.value = hd
  runbooks.value = rb
}

async function load(): Promise<void> {
  loading.value = true
  try {
    summary.value = await props.api.summary()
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
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }), () => {
  void load()
  void loadIntegrations()
})

async function seedDemo(): Promise<void> {
  if (seeding.value) return
  seeding.value = true
  seedProgress.value = 'Starting demo seed…'
  try {
    const res = await props.api.seedDemoWorkspace(msg => {
      seedProgress.value = msg
    })
    const total = res.componentsCreated + res.uptimeSamplesWritten + res.incidentsCreated + res.maintenancesCreated
    if (total === 0) {
      toast('info', 'Demo workspace is already seeded — no duplicate records created.')
    } else {
      toast(
        'ok',
        `Seeded ${res.componentsCreated} component(s), ${res.uptimeSamplesWritten} uptime day(s), ${res.incidentsCreated} incident(s), and ${res.maintenancesCreated} maintenance window(s).`,
      )
    }
    await load()
  } catch (e) {
    toast('error', `Seed failed: ${errorMessage(e)}`)
  } finally {
    seeding.value = false
    seedProgress.value = ''
  }
}

interface HealthMappingBadge {
  key: string
  kind: 'edge' | 'infra'
  label: string
  tone: 'success' | 'danger' | 'warning' | 'muted'
  stateText: string
}

function componentMappings(comp: ComponentSummary): HealthMappingBadge[] {
  const badges: HealthMappingBadge[] = []
  const edges = integrations.value?.edges
  const infra = integrations.value?.infrastructure

  if (comp.edgeCluster) {
    const found = edges?.clusters.find(c => c.name === comp.edgeCluster)
    badges.push({
      key: `k8s:${comp.edgeCluster}`,
      kind: 'edge',
      label: `Cluster: ${comp.edgeCluster}`,
      tone: found ? (found.connected ? 'success' : 'danger') : 'muted',
      stateText: found ? (found.connected ? 'Online' : 'Offline') : 'Unlinked',
    })
  }
  if (comp.edgeServer) {
    const found = edges?.servers.find(s => s.name === comp.edgeServer)
    badges.push({
      key: `srv:${comp.edgeServer}`,
      kind: 'edge',
      label: `Server: ${comp.edgeServer}`,
      tone: found ? (found.connected ? 'success' : 'danger') : 'muted',
      stateText: found ? (found.connected ? 'Online' : 'Offline') : 'Unlinked',
    })
  }
  if (comp.infraInstance) {
    const found = infra?.instances.find(i => i.name === comp.infraInstance)
    badges.push({
      key: `inf:${comp.infraInstance}`,
      kind: 'infra',
      label: `Instance: ${comp.infraInstance}`,
      tone: found ? (found.ready ? 'success' : found.phase?.toLowerCase() === 'failed' ? 'danger' : 'warning') : 'muted',
      stateText: found ? (found.ready ? 'Ready' : found.phase || 'Pending') : 'Unlinked',
    })
  }
  return badges
}

const kpiCards = computed<ResourceStatCard[]>(() => {
  const k = summary.value?.kpis
  if (!k) return []
  return [
    {
      id: 'components',
      label: 'Operational Components',
      value: `${k.operationalComponents}/${k.totalComponents}`,
      detail: k.degradedComponents || k.outageComponents
        ? `${k.degradedComponents} degraded · ${k.outageComponents} outage`
        : 'All monitored services healthy',
      icon: Layers,
      tone: k.outageComponents > 0 ? 'danger' : k.degradedComponents > 0 ? 'warning' : 'success',
    },
    {
      id: 'uptime',
      label: '90-Day Uptime',
      value: k.uptime90d || '100.000%',
      detail: `30-day average: ${k.uptime30d || '100.000%'}`,
      icon: Activity,
      tone: 'success',
      mono: true,
    },
    {
      id: 'incidents',
      label: 'Active Incidents',
      value: k.activeIncidents,
      detail: `${k.resolvedIncidents} resolved total`,
      icon: AlertTriangle,
      tone: k.activeIncidents > 0 ? 'danger' : 'default',
    },
    {
      id: 'maintenance',
      label: 'Upcoming Maintenance',
      value: k.upcomingMaintenances + k.activeMaintenances,
      detail: k.activeMaintenances > 0 ? `${k.activeMaintenances} currently in progress` : 'No active windows',
      icon: CalendarClock,
      tone: k.activeMaintenances > 0 ? 'warning' : 'default',
    },
  ]
})

const bannerIcon = computed(() => {
  switch (summary.value?.overallStatus) {
    case 'major_outage':
    case 'partial_outage':
      return ShieldAlert
    case 'degraded':
      return AlertTriangle
    case 'maintenance':
      return Wrench
    default:
      return CheckCircle2
  }
})

const isEmpty = computed(() => loaded.value && !error.value && (summary.value?.kpis.totalComponents ?? 0) === 0)
const showAsk = computed(() => canAskAssistant(props.ctx) && !publicPreview.value)

function ask(): void {
  props.ctx.askAssistant?.('Summarize our current workspace status, any active incidents, degraded components, live Edge/Infra health, and upcoming maintenance windows.')
}
</script>

<template>
  <ResourcePage
    variant="collection"
    :title="publicPreview ? 'System Status' : 'Status Overview'"
    :subtitle="publicPreview
      ? 'Customer-facing preview of service availability, 90-day uptime history, and scheduled maintenance.'
      : 'Real-time operational health, 90-day daily uptime strips, live Edge & Infra correlation, and active incidents.'"
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button
        class="k-btn k-btn--ghost"
        :class="{ 'sp-btn-toggle-active': publicPreview }"
        type="button"
        :aria-pressed="publicPreview"
        @click="publicPreview = !publicPreview"
      >
        <Eye :size="14" aria-hidden="true" />
        {{ publicPreview ? 'Exit Preview' : 'Public Preview' }}
      </button>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask Assistant
      </button>
      <button v-if="!publicPreview" class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemo">
        <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? (seedProgress || 'Seeding…') : 'Seed Demo' }}
      </button>
      <a
        v-if="!publicPreview"
        class="k-btn k-btn--primary"
        :href="href(routePath({ page: 'incidents' }))"
        @click="go(routePath({ page: 'incidents' }), $event)"
      >
        Manage Incidents
      </a>
    </template>

    <div class="sp-stack" :class="{ 'sp-public-preview': publicPreview }">
      <div
        v-if="publicPreview"
        class="sp-preview-notice"
        role="status"
      >
        <Eye :size="14" aria-hidden="true" />
        <span>Showing customer-facing <strong>Public Status Preview</strong> — internal mappings and operator controls are hidden.</span>
      </div>

      <ConnectedAppsBar
        v-if="!publicPreview"
        :integrations="integrations"
        :helpdesk="helpdesk"
        :runbooks="runbooks"
      />

      <!-- Overall System Health Hero Banner -->
      <section
        v-if="summary"
        class="sp-hero"
        :class="`sp-hero--${summary.overallStatus}`"
        role="status"
        aria-label="Overall system health"
      >
        <div class="sp-hero__lead">
          <span class="sp-hero__icon" aria-hidden="true">
            <component :is="bannerIcon" :size="22" :stroke-width="1.9" />
          </span>
          <div class="sp-hero__copy">
            <div class="sp-hero__title-row">
              <span class="sp-pulse-dot" :class="`sp-pulse-dot--${summary.overallStatus}`" aria-hidden="true" />
              <h2 class="sp-hero__title">{{ summary.overallLabel }}</h2>
            </div>
            <p class="sp-hero__sub">
              <span class="sp-num">{{ summary.kpis.operationalComponents }}/{{ summary.kpis.totalComponents }}</span> operational
              · <span class="sp-num">{{ summary.kpis.activeIncidents }}</span> active incident{{ summary.kpis.activeIncidents === 1 ? '' : 's' }}
              · <span class="sp-num">{{ summary.kpis.upcomingMaintenances + summary.kpis.activeMaintenances }}</span> maintenance window{{ (summary.kpis.upcomingMaintenances + summary.kpis.activeMaintenances) === 1 ? '' : 's' }}
            </p>
          </div>
        </div>
        <div class="sp-hero__right">
          <div class="sp-hero__uptime">
            <span class="sp-hero__uptime-val sp-num">{{ summary.kpis.uptime90d || '100.000%' }}</span>
            <span class="sp-hero__uptime-lbl">90-day uptime</span>
          </div>
          <span class="sp-hero__meta">
            Updated <ResourceTimestamp :value="summary.generatedAt" label="Updated" />
          </span>
        </div>
      </section>

      <ResourceStatCards
        v-if="kpiCards.length && !publicPreview"
        :cards="kpiCards"
        aria-label="Status KPI summary"
      />

      <ResourceSectionCard
        v-if="isEmpty"
        title="No components configured yet"
        description="Populate a realistic demo status page with 6 grouped components, 90 days of uptime history, 2 incidents with timelines, and 2 scheduled maintenance windows — or add components manually."
      >
        <div class="sp-inline-actions">
          <button class="k-btn k-btn--primary" type="button" :disabled="seeding" @click="seedDemo">
            <Database :size="14" aria-hidden="true" /> {{ seeding ? (seedProgress || 'Seeding…') : 'Seed Demo Workspace' }}
          </button>
          <a class="k-btn k-btn--ghost" :href="href(routePath({ page: 'components' }))" @click="go(routePath({ page: 'components' }), $event)">
            Configure Components
          </a>
        </div>
      </ResourceSectionCard>

      <template v-if="summary && summary.groups.length > 0">
        <ResourceSectionCard
          title="Service Components"
          description="90-day daily uptime strips from Postgres history. Hover or focus any bar to inspect daily availability."
        >
          <template v-if="!publicPreview" #actions>
            <a class="k-btn k-btn--ghost" :href="href(routePath({ page: 'components' }))" @click="go(routePath({ page: 'components' }), $event)">
              Edit &amp; Map Components
            </a>
          </template>
          <div class="sp-groups">
            <div v-for="group in summary.groups" :key="group.name" class="sp-group">
              <div class="sp-group__header">
                <h3 class="sp-group__title">{{ group.name }}</h3>
                <StatusBadge :status="componentStatusLabel(group.status)" :tone="componentStatusTone(group.status)" />
              </div>

              <div v-for="comp in group.components" :key="comp.uid || comp.name" class="sp-component-row">
                <div class="sp-component-row__top">
                  <div class="sp-component-row__name">
                    <div>
                      <div class="sp-component-row__title-row">
                        <span class="sp-component-row__title">{{ comp.displayName }}</span>
                        <template v-if="!publicPreview">
                          <span
                            v-for="badge in componentMappings(comp)"
                            :key="badge.key"
                            class="sp-mapping-badge"
                            :class="`sp-mapping-badge--${badge.tone}`"
                            :title="`${badge.label} (${badge.stateText})`"
                          >
                            <component :is="badge.kind === 'edge' ? Server : Cpu" :size="11" :stroke-width="2" aria-hidden="true" />
                            <span>{{ badge.label }} · {{ badge.stateText }}</span>
                          </span>
                        </template>
                      </div>
                      <p v-if="comp.description" class="sp-component-row__desc">{{ comp.description }}</p>
                    </div>
                  </div>
                  <div class="sp-component-row__right">
                    <span v-if="comp.activeIncidents > 0" class="k-badge k-badge--danger sp-num">
                      {{ comp.activeIncidents }} active
                    </span>
                    <span class="sp-uptime-pill sp-num">{{ comp.uptime90d }}</span>
                    <StatusBadge :status="componentStatusLabel(comp.status)" :tone="componentStatusTone(comp.status)" />
                  </div>
                </div>

                <UptimeStripSvg
                  :component-name="comp.displayName"
                  :samples="comp.dailyUptime"
                  :uptime30d="comp.uptime30d"
                  :uptime90d="comp.uptime90d"
                  :days="90"
                />
              </div>
            </div>
          </div>
        </ResourceSectionCard>

        <div class="sp-grid-2">
          <ResourceSectionCard title="Active Incidents" description="Unresolved operational events affecting workspace services.">
            <template v-if="!publicPreview" #actions>
              <a class="k-btn k-btn--text" :href="href(routePath({ page: 'incidents' }))" @click="go(routePath({ page: 'incidents' }), $event)">
                View all
              </a>
            </template>
            <div v-if="summary.activeIncidents.length" class="sp-event-list">
              <a
                v-for="inc in summary.activeIncidents"
                :key="inc.uid || inc.name"
                class="sp-event-item sp-event-item--clickable"
                :href="href(routePath({ page: 'incident-detail', name: inc.name }))"
                @click="go(routePath({ page: 'incident-detail', name: inc.name }), $event)"
              >
                <div class="sp-event-item__top">
                  <span class="sp-event-item__title">{{ inc.title }}</span>
                  <div class="sp-event-item__badges">
                    <StatusBadge :status="incidentImpactLabel(inc.impact)" :tone="incidentImpactTone(inc.impact)" />
                    <StatusBadge :status="incidentStatusLabel(inc.status)" :tone="incidentStatusTone(inc.status)" />
                  </div>
                </div>
                <div class="sp-event-item__meta">
                  <span class="sp-num">{{ inc.updateCount }} update(s)</span>
                  <span class="sp-num">Duration: {{ formatDuration(inc.durationMinutes) }}</span>
                  <span v-if="inc.affectedComponents.length">{{ inc.affectedComponents.join(', ') }}</span>
                </div>
              </a>
            </div>
            <InlineNotification v-else tone="info" message="No active incidents right now." />
          </ResourceSectionCard>

          <ResourceSectionCard title="Upcoming Maintenance" description="Scheduled and in-progress planned maintenance windows.">
            <template v-if="!publicPreview" #actions>
              <a class="k-btn k-btn--text" :href="href(routePath({ page: 'components' }))" @click="go(routePath({ page: 'components' }), $event)">
                Manage
              </a>
            </template>
            <div v-if="summary.upcomingMaintenances.length" class="sp-event-list">
              <a
                v-for="mw in summary.upcomingMaintenances"
                :key="mw.uid || mw.name"
                class="sp-event-item sp-event-item--clickable"
                :href="href(routePath({ page: 'components', focusMaintenance: mw.name }))"
                @click="go(routePath({ page: 'components', focusMaintenance: mw.name }), $event)"
              >
                <div class="sp-event-item__top">
                  <span class="sp-event-item__title">{{ mw.title }}</span>
                  <StatusBadge :status="maintenanceStatusLabel(mw.status)" :tone="maintenanceStatusTone(mw.status)" />
                </div>
                <p v-if="mw.description" class="sp-component-row__desc">{{ mw.description }}</p>
                <div class="sp-event-item__meta">
                  <span>Starts <ResourceTimestamp :value="mw.scheduledStart" label="Starts" /></span>
                  <span>Ends <ResourceTimestamp :value="mw.scheduledEnd" label="Ends" /></span>
                </div>
              </a>
            </div>
            <InlineNotification v-else tone="info" message="No upcoming maintenance windows scheduled." />
          </ResourceSectionCard>
        </div>

        <ResourceSectionCard
          v-if="summary.recentIncidents.length"
          title="Recent Resolved Incidents"
          description="Latest completed incidents and postmortem links."
        >
          <div class="sp-event-list">
            <a
              v-for="inc in summary.recentIncidents.slice(0, 5)"
              :key="inc.uid || inc.name"
              class="sp-event-item sp-event-item--clickable"
              :href="href(routePath({ page: 'incident-detail', name: inc.name }))"
              @click="go(routePath({ page: 'incident-detail', name: inc.name }), $event)"
            >
              <div class="sp-event-item__top">
                <span class="sp-event-item__title">{{ inc.title }}</span>
                <div class="sp-event-item__badges">
                  <span v-if="!publicPreview && inc.postmortemDoc" class="sp-tag-badge sp-tag-badge--sky">Postmortem</span>
                  <span v-if="!publicPreview && inc.factoryWorkItem" class="sp-tag-badge">Draft Fix</span>
                  <StatusBadge :status="incidentStatusLabel(inc.status)" :tone="incidentStatusTone(inc.status)" />
                </div>
              </div>
              <div class="sp-event-item__meta">
                <span v-if="inc.resolvedAt">Resolved <ResourceTimestamp :value="inc.resolvedAt" label="Resolved" /></span>
                <span class="sp-num">Duration: {{ formatDuration(inc.durationMinutes) }}</span>
                <span v-if="inc.affectedComponents.length">{{ inc.affectedComponents.join(', ') }}</span>
              </div>
            </a>
          </div>
        </ResourceSectionCard>
      </template>
    </div>
  </ResourcePage>
</template>
