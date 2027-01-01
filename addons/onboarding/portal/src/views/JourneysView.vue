<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  BookOpen,
  Box,
  CheckCircle2,
  ClipboardList,
  Copy,
  Download,
  FileText,
  Newspaper,
  Plus,
  Search,
  Sparkles,
  Users,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  buildWeeklyLaunchDigestMarkdown,
  computeOwnerBottlenecks,
  formatBpsPercent,
  formatShortDate,
  healthLabel,
  healthTone,
  JOURNEY_STATES,
  kindLabel,
  KINDS,
  pluralize,
  stateLabel,
  stateTone,
  type IntegrationsData,
  type JourneyHealth,
  type OnboardingKind,
  type OnboardingPlan,
  type OverviewData,
} from '../addon'
import { errorMessage, type OnboardingAPI } from '../api'
import OnboardingCharts from '../components/OnboardingCharts.vue'
import { publishOnboardingViewState, type OnboardingContext } from '../context'
import { seedDemoOnboardingData } from '../demoData'
import {
  probeCRM,
  probeScheduler,
  type CRMProbeResult,
  type SchedulerProbeResult,
} from '../lib/railgridIntegrations'
import StartJourneyModal from './StartJourneyModal.vue'

const props = defineProps<{
  api: OnboardingAPI
  ctx: OnboardingContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const overview = ref<OverviewData | null>(null)
const plans = ref<OnboardingPlan[]>([])
const integrations = ref<IntegrationsData | null>(null)
const crm = ref<CRMProbeResult>({ available: false, accounts: [], contacts: [], deals: [] })
const scheduler = ref<SchedulerProbeResult>({ available: false, eventTypes: [] })
const loading = ref(false)
const loaded = ref(false)
const error = ref<string | null>(null)
const seeding = ref(false)
const exporting = ref(false)
const startModalOpen = ref(false)
const digestModalOpen = ref(false)

const digestMarkdown = computed(() => (overview.value ? buildWeeklyLaunchDigestMarkdown(overview.value) : ''))

async function handleCopyDigest(): Promise<void> {
  try {
    await navigator.clipboard.writeText(digestMarkdown.value)
    toast('ok', 'Copied Weekly Launch Digest to clipboard.')
  } catch {
    toast('error', 'Clipboard access was blocked; use Download .md instead.')
  }
}

function handleDownloadDigest(): void {
  const blob = new Blob([digestMarkdown.value], { type: 'text/markdown;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `onboarding-weekly-digest-${overview.value?.today ?? 'today'}.md`
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
  toast('ok', 'Downloaded Weekly Launch Digest.')
}

const search = ref('')
const kindFilter = ref<'all' | OnboardingKind>('all')
const healthFilter = ref<'all' | JourneyHealth>('all')
const stateFilter = ref('all')

const stateOptions = computed(() => [
  { value: 'all', label: 'All states' },
  ...JOURNEY_STATES.map(s => ({ value: s.value, label: s.label })),
])

const trackChips: Array<{ value: 'all' | OnboardingKind; label: string }> = [
  { value: 'all', label: 'All' },
  ...KINDS.map(k => ({ value: k.value, label: k.label })),
]

const healthChips: Array<{ value: 'all' | JourneyHealth; label: string }> = [
  { value: 'all', label: 'All Health' },
  { value: 'on_track', label: 'On Track' },
  { value: 'at_risk', label: 'At Risk' },
  { value: 'blocked', label: 'Blocked' },
]

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const [ov, pl] = await Promise.all([props.api.overview(), props.api.listPlans()])
    overview.value = ov
    plans.value = pl
    loaded.value = true
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

async function loadIntegrations(): Promise<void> {
  const [integRes, crmRes, schedRes] = await Promise.allSettled([
    props.api.integrations(),
    probeCRM(props.ctx),
    probeScheduler(props.ctx),
  ])
  if (integRes.status === 'fulfilled') integrations.value = integRes.value
  if (crmRes.status === 'fulfilled') crm.value = crmRes.value
  if (schedRes.status === 'fulfilled') scheduler.value = schedRes.value
}

onMounted(() => {
  publishOnboardingViewState(props.ctx, 'journeys-overview')
  void load()
  void loadIntegrations()
})

useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.watchJourneys(), props.api.watchPlans()] }),
  () => {
    void load()
  },
)

const integrationPills = computed(() => {
  const i = integrations.value
  return [
    { key: 'infrastructure', label: 'Infrastructure', available: i?.infrastructure.available ?? false, count: i?.infrastructure.templateCount ?? 0 },
    { key: 'code', label: 'Code', available: i?.code.available ?? false, count: i?.code.repositoryCount ?? 0 },
    { key: 'worksuite', label: 'Worksuite', available: i?.worksuite.available ?? false, count: i?.worksuite.documentCount ?? 0 },
    { key: 'planner', label: 'Planner', available: i?.planner.available ?? false, count: i?.planner.boardCount ?? 0 },
    { key: 'agents', label: 'Agents', available: i?.agents.available ?? false, count: i?.agents.agentCount ?? 0 },
    { key: 'crm', label: 'CRM', available: crm.value.available, count: crm.value.accounts.length },
    { key: 'scheduler', label: 'Scheduler', available: scheduler.value.available, count: scheduler.value.eventTypes.length },
  ]
})

const statCards = computed<ResourceStatCard[]>(() => {
  const k = overview.value?.kpis
  const onTrack = k?.onTrackCount ?? 0
  const atRisk = k?.atRiskCount ?? 0
  const blocked = k?.blockedCount ?? 0
  const total = Math.max(0, k?.totalJourneys ?? 0)
  const onTrackPct = total > 0 ? Math.round((onTrack / total) * 100) : 100
  return [
    {
      id: 'active',
      label: 'Active Journeys',
      value: k?.activeJourneys ?? 0,
      detail: `${k?.completedJourneys ?? 0} completed · ${pluralize(k?.activePlans ?? 0, 'playbook')}`,
      icon: Users,
      tone: 'default',
    },
    {
      id: 'completion',
      label: 'Avg Completion',
      value: formatBpsPercent(k?.completionRateBps),
      detail: `Cohort ${formatBpsPercent(k?.cohortCompletionRateBps)} · On-time ${formatBpsPercent(k?.onTimeBps)}`,
      icon: CheckCircle2,
      tone: (k?.completionRateBps ?? 0) >= 7500 ? 'success' : 'default',
    },
    {
      id: 'overdue',
      label: 'Overdue Tasks',
      value: k?.overdueTasks ?? 0,
      detail: (k?.dueWithin7Days ?? 0) > 0 ? `${k?.dueWithin7Days} due in 7 days` : 'All on schedule',
      icon: AlertTriangle,
      tone: (k?.overdueTasks ?? 0) > 0 ? 'danger' : 'success',
    },
    {
      id: 'health',
      label: 'On-Track Health',
      value: `${onTrackPct}%`,
      detail: `${onTrack} on track · ${atRisk} at risk · ${blocked} blocked`,
      icon: Activity,
      tone: blocked > 0 ? 'danger' : atRisk > 0 ? 'warning' : 'success',
    },
  ]
})

const ownerBottlenecks = computed(() => computeOwnerBottlenecks(overview.value?.overdueRadar ?? [], 5))
const maxBottleneckCount = computed(() => Math.max(1, ...ownerBottlenecks.value.map(b => b.overdueCount)))

const filteredJourneys = computed(() => {
  const list = overview.value?.activeJourneys ?? []
  const q = search.value.trim().toLowerCase()
  return list.filter(j => {
    if (kindFilter.value !== 'all' && j.kind !== kindFilter.value) return false
    const jHealth = j.health ?? 'on_track'
    if (healthFilter.value !== 'all' && jHealth !== healthFilter.value) return false
    if (stateFilter.value !== 'all' && j.state !== stateFilter.value) return false
    if (!q) return true
    return (
      j.subjectName.toLowerCase().includes(q) ||
      j.name.toLowerCase().includes(q) ||
      (j.department ?? '').toLowerCase().includes(q) ||
      (j.subjectEmail ?? '').toLowerCase().includes(q) ||
      j.planRef.toLowerCase().includes(q)
    )
  })
})

async function handleSeedDemo(): Promise<void> {
  seeding.value = true
  try {
    await seedDemoOnboardingData(props.api)
    toast('ok', 'Seeded demo playbooks and journeys.')
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    seeding.value = false
  }
}

async function handleExportCSV(): Promise<void> {
  exporting.value = true
  try {
    const csv = await props.api.exportCSV()
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `onboarding-export-${overview.value?.today ?? 'today'}.csv`
    document.body.appendChild(link)
    link.click()
    link.remove()
    URL.revokeObjectURL(url)
    toast('ok', 'Exported CSV report.')
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    exporting.value = false
  }
}

function onJourneyStarted(journeyName: string): void {
  toast('ok', `Started journey ${journeyName}.`)
  props.go(`journeys/${encodeURIComponent(journeyName)}`)
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Onboarding Command Center"
    subtitle="Track employee, customer, contractor, and partner cohorts from pre-boarding through day 90."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :retryable="true"
    @retry="load"
  >
    <template #actions>
      <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="handleSeedDemo">
        <Sparkles :size="15" />
        <span>{{ seeding ? 'Seeding…' : 'Seed Demo' }}</span>
      </button>
      <button type="button" class="k-btn k-btn--ghost" :disabled="!overview" @click="digestModalOpen = true">
        <Newspaper :size="15" />
        <span>Weekly Digest</span>
      </button>
      <button type="button" class="k-btn k-btn--ghost" :disabled="exporting" @click="handleExportCSV">
        <Download :size="15" />
        <span>{{ exporting ? 'Exporting…' : 'Export CSV' }}</span>
      </button>
      <button type="button" class="k-btn k-btn--primary" :disabled="plans.length === 0" @click="startModalOpen = true">
        <Plus :size="15" />
        <span>Start Journey</span>
      </button>
    </template>

    <div class="ob-stack">
      <nav class="ob-nav-tabs" aria-label="Onboarding sections">
        <a class="ob-nav-tab ob-nav-tab--active" :href="href('journeys')" @click="go('journeys', $event)">
          <Users :size="14" />
          <span>Journeys</span>
        </a>
        <a class="ob-nav-tab" :href="href('plans')" @click="go('plans', $event)">
          <BookOpen :size="14" />
          <span>Playbooks</span>
        </a>
        <a class="ob-nav-tab" :href="href('tasks')" @click="go('tasks', $event)">
          <ClipboardList :size="14" />
          <span>Task Queue</span>
        </a>
      </nav>

      <!-- Live Railgrid Integrations Status Bar -->
      <div v-if="integrations" class="ob-integrations-bar" aria-label="Connected Railgrid integrations">
        <span class="ob-integrations-label">Connected apps</span>
        <div class="ob-integrations-pills">
          <span
            v-for="pill in integrationPills"
            :key="pill.key"
            class="ob-int-pill"
            :class="{ 'ob-int-pill--on': pill.available }"
          >
            <span class="ob-int-dot" :class="{ 'ob-int-dot--on': pill.available }" />
            <span>{{ pill.label }}</span>
            <span v-if="pill.available" class="ob-int-count ob-tabular">{{ pill.count }}</span>
          </span>
        </div>
      </div>

      <ResourceStatCards :cards="statCards" aria-label="Onboarding summary metrics" />

      <!-- Cohort Completion & Phase Progress SVG Charts -->
      <OnboardingCharts
        v-if="overview && overview.kpis.totalJourneys > 0"
        :cohorts="overview.cohortBreakdown ?? []"
        :phases="overview.phaseBreakdown ?? []"
      />

      <!-- Overdue Radar & Owner Bottleneck Digest -->
      <div v-if="overview && overview.overdueRadar.length > 0" class="ob-risk-grid">
        <section class="ob-radar" aria-label="Overdue tasks radar">
          <div class="ob-radar-head">
            <div class="ob-radar-title">
              <AlertTriangle :size="15" />
              <span>Overdue Radar — {{ pluralize(overview.kpis.overdueTasks, 'task') }} past due</span>
            </div>
            <a class="k-btn k-btn--text" :href="href('tasks')" @click="go('tasks', $event)">
              <span>Open task queue</span>
              <ArrowRight :size="14" />
            </a>
          </div>
          <div class="ob-radar-list">
            <div v-for="task in overview.overdueRadar.slice(0, 4)" :key="task.id" class="ob-radar-item">
              <div class="ob-radar-meta">
                <div class="ob-radar-item-title">{{ task.title }}</div>
                <div class="ob-radar-item-sub">
                  {{ task.journeyName }} · {{ task.ownerRole }} · Due {{ formatShortDate(task.dueDate) }}
                  <template v-if="task.assigneeEmail"> · {{ task.assigneeEmail }}</template>
                </div>
              </div>
              <span class="ob-tag ob-tag--overdue ob-tabular">{{ pluralize(task.daysOverdue, 'day') }} late</span>
              <a class="k-btn k-btn--ghost" :href="href(`journeys/${encodeURIComponent(task.journeyName)}`)" @click="go(`journeys/${encodeURIComponent(task.journeyName)}`, $event)">
                Open
              </a>
            </div>
          </div>
        </section>

        <section v-if="ownerBottlenecks.length > 0" class="k-card ob-bottleneck-card" aria-label="Risk and owner bottleneck digest">
          <div class="ob-bottleneck-head">
            <h3 class="ob-chart-title">Owner Bottlenecks</h3>
            <span class="ob-cell-sub">Ranked by required overdue</span>
          </div>
          <ul class="ob-bottleneck-list">
            <li v-for="item in ownerBottlenecks" :key="item.owner" class="ob-bottleneck-item">
              <div class="ob-bottleneck-top">
                <span class="ob-bottleneck-owner" :title="item.owner">{{ item.owner }}</span>
                <div class="ob-bottleneck-badges">
                  <span v-if="item.requiredOverdueCount > 0" class="ob-tag ob-tag--overdue ob-tabular">
                    {{ item.requiredOverdueCount }} req
                  </span>
                  <span class="ob-tag ob-tabular">{{ pluralize(item.overdueCount, 'task') }}</span>
                </div>
              </div>
              <div class="ob-progress-track">
                <div
                  class="ob-progress-fill ob-progress-fill--danger"
                  :style="{ width: `${Math.round((item.overdueCount / maxBottleneckCount) * 100)}%` }"
                />
              </div>
              <div class="ob-bottleneck-sub ob-tabular">
                <span>{{ pluralize(item.journeyNames.length, 'journey') }} · max {{ pluralize(item.maxDaysOverdue, 'day') }} late</span>
                <a class="ob-link" :href="href('tasks')" @click="go('tasks', $event)">View</a>
              </div>
            </li>
          </ul>
        </section>
      </div>

      <InlineNotification
        v-if="loaded && plans.length === 0"
        variant="info"
        message="No playbook templates yet. Seed demo data or create a playbook in the Playbooks tab to start your first journey."
      />

      <!-- Track & Health Filter Chips + Search -->
      <div class="ob-filter-bar">
        <div class="ob-chip-group" role="group" aria-label="Filter by track">
          <button
            v-for="chip in trackChips"
            :key="chip.value"
            type="button"
            class="ob-chip"
            :class="{ 'ob-chip--active': kindFilter === chip.value }"
            @click="kindFilter = chip.value"
          >
            {{ chip.label }}
          </button>
        </div>
        <div class="ob-chip-group" role="group" aria-label="Filter by health status">
          <button
            v-for="chip in healthChips"
            :key="chip.value"
            type="button"
            class="ob-chip"
            :class="{ 'ob-chip--active': healthFilter === chip.value }"
            @click="healthFilter = chip.value"
          >
            {{ chip.label }}
          </button>
        </div>
      </div>

      <div class="ob-toolbar">
        <div class="ob-search-wrap">
          <Search :size="14" class="ob-search-icon" />
          <input
            v-model="search"
            class="k-input ob-search-input"
            type="search"
            placeholder="Search journeys, people, departments…"
            aria-label="Search journeys"
          />
        </div>
        <div class="ob-filter-select">
          <FormSelect v-model="stateFilter" :options="stateOptions" aria-label="Filter by state" />
        </div>
        <div class="ob-toolbar-spacer" />
        <span class="ob-cell-sub ob-tabular">{{ pluralize(filteredJourneys.length, 'journey') }}</span>
      </div>

      <!-- Empty state -->
      <div v-if="loaded && filteredJourneys.length === 0" class="ob-empty">
        <Users :size="28" />
        <p class="ob-empty-title">No onboarding journeys match</p>
        <p class="ob-empty-desc">
          Start a journey from a reusable playbook template, or load realistic employee and customer sample data.
        </p>
        <div class="ob-row-actions">
          <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="handleSeedDemo">
            <Sparkles :size="14" />
            <span>Seed Demo</span>
          </button>
          <button v-if="plans.length > 0" type="button" class="k-btn k-btn--primary" @click="startModalOpen = true">
            <Plus :size="14" />
            <span>Start Journey</span>
          </button>
        </div>
      </div>

      <!-- Journeys Table -->
      <div v-else class="k-card ob-table-scroll">
        <table class="k-table">
          <colgroup>
            <col style="width: 26%" />
            <col style="width: 10%" />
            <col style="width: 11%" />
            <col style="width: 10%" />
            <col style="width: 17%" />
            <col style="width: 8%" />
            <col style="width: 11%" />
            <col style="width: 86px" />
          </colgroup>
          <thead>
            <tr>
              <th>Subject</th>
              <th>Track</th>
              <th>Health</th>
              <th>State</th>
              <th>Progress</th>
              <th class="ob-num">Overdue</th>
              <th>Start Date</th>
              <th class="ob-actions-col">Action</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="j in filteredJourneys" :key="j.name">
              <td>
                <div class="ob-subject-cell">
                  <span class="ob-cell-title">{{ j.subjectName }}</span>
                  <div class="ob-subject-sub-row">
                    <span class="ob-cell-sub">{{ j.department || j.planRef }}</span>
                    <span v-if="j.welcomeDocRef" class="ob-mini-badge" title="Worksuite Welcome Packet linked">
                      <FileText :size="10" />
                    </span>
                    <span v-if="j.sandboxInstanceRef" class="ob-mini-badge" title="Dev Sandbox provisioned">
                      <Box :size="10" />
                    </span>
                  </div>
                </div>
              </td>
              <td>
                <span class="ob-tag">{{ kindLabel(j.kind) }}</span>
              </td>
              <td>
                <StatusBadge :status="healthLabel(j.health)" :tone="healthTone(j.health)" />
              </td>
              <td>
                <StatusBadge :status="stateLabel(j.state)" :tone="stateTone(j.state)" />
              </td>
              <td>
                <div class="ob-progress-cell">
                  <div class="ob-progress-track">
                    <div
                      class="ob-progress-fill"
                      :class="{
                        'ob-progress-fill--success': j.progressBps === 10000,
                        'ob-progress-fill--danger': j.overdueTasks > 0 && j.progressBps < 10000,
                      }"
                      :style="{ width: `${Math.round(j.progressBps / 100)}%` }"
                    />
                  </div>
                  <span class="ob-progress-label ob-tabular">{{ formatBpsPercent(j.progressBps) }}</span>
                </div>
              </td>
              <td class="ob-num">
                <span v-if="j.overdueTasks > 0" class="ob-tag ob-tag--overdue ob-tabular">{{ j.overdueTasks }}</span>
                <span v-else class="ob-cell-sub ob-tabular">0</span>
              </td>
              <td class="ob-tabular">{{ formatShortDate(j.startDate) }}</td>
              <td class="ob-actions-col">
                <div class="ob-row-actions">
                  <a
                    class="k-btn k-btn--ghost"
                    :href="href(`journeys/${encodeURIComponent(j.name)}`)"
                    @click="go(`journeys/${encodeURIComponent(j.name)}`, $event)"
                  >
                    Open
                  </a>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <StartJourneyModal
      :open="startModalOpen"
      :api="api"
      :plans="plans"
      :repositories="integrations?.code.repositories"
      :crm-accounts="crm.accounts"
      @close="startModalOpen = false"
      @started="onJourneyStarted"
    />

    <ModalDialog
      :open="digestModalOpen"
      title="Executive Weekly Launch Digest"
      :description="`Markdown summary generated from live workspace metrics (${overview?.today ?? 'today'}).`"
      size="lg"
      @close="digestModalOpen = false"
    >
      <div class="ob-modal-form">
        <pre class="ob-preview-markdown">{{ digestMarkdown }}</pre>
        <div class="ob-modal-actions">
          <button type="button" class="k-btn k-btn--ghost" @click="handleCopyDigest">
            <Copy :size="13" />
            <span>Copy Markdown</span>
          </button>
          <button type="button" class="k-btn k-btn--primary" @click="handleDownloadDigest">
            <Download :size="13" />
            <span>Download .md</span>
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="digestModalOpen = false">Close</button>
        </div>
      </div>
    </ModalDialog>
  </ResourcePage>
</template>
