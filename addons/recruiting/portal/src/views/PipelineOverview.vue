<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Bot,
  Briefcase,
  CheckCircle2,
  ClipboardCheck,
  Clock,
  Download,
  Kanban,
  List,
  Plus,
  Search,
  Sparkles,
  Star,
  UserPlus,
  Users,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  ACTIVE_STAGES,
  formatBpsPercent,
  formatScore,
  formatShortDate,
  pluralize,
  sourceLabel,
  stageLabel,
  stageTone,
  type CandidateStage,
  type IntegrationsData,
  type OverviewData,
  type PipelineData,
} from '../addon'
import { errorMessage, type RecruitingAPI } from '../api'
import ConnectedAppsBar from '../components/ConnectedAppsBar.vue'
import FunnelChartSVG from '../components/FunnelChartSVG.vue'
import RecruitingCopilotDrawer from '../components/RecruitingCopilotDrawer.vue'
import SourceDonutSVG from '../components/SourceDonutSVG.vue'
import { publishRecruitingViewState, type RecruitingContext } from '../context'
import {
  probeOnboarding,
  probeScheduler,
  type OnboardingProbeResult,
  type SchedulerProbeResult,
} from '../lib/railgridIntegrations'
import { routePath } from '../routes'
import CandidateModal from './CandidateModal.vue'
import JobModal from './JobModal.vue'

const props = defineProps<{
  api: RecruitingAPI
  ctx: RecruitingContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const overview = ref<OverviewData | null>(null)
const pipeline = ref<PipelineData | null>(null)
const integrations = ref<IntegrationsData | null>(null)
const scheduler = ref<SchedulerProbeResult>({ available: false, eventTypes: [] })
const onboarding = ref<OnboardingProbeResult>({ available: false, plans: [] })
const loaded = ref(false)
const loading = ref(false)
const seeding = ref(false)
const exporting = ref(false)
const error = ref<string | null>(null)

const viewMode = ref<'table' | 'board'>('table')
const searchQuery = ref('')
const jobFilter = ref('')
const stageFilter = ref('')
const sourceFilter = ref('')

const showJobModal = ref(false)
const showCandidateModal = ref(false)
const copilotOpen = ref(false)

async function load() {
  loading.value = true
  try {
    const [ov, pl] = await Promise.all([
      props.api.overview(),
      props.api.pipeline(jobFilter.value || undefined),
    ])
    overview.value = ov
    pipeline.value = pl
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadIntegrations() {
  const [integRes, schedRes, obRes] = await Promise.allSettled([
    props.api.integrations(),
    probeScheduler(props.ctx),
    probeOnboarding(props.ctx),
  ])
  if (integRes.status === 'fulfilled') integrations.value = integRes.value
  if (schedRes.status === 'fulfilled') scheduler.value = schedRes.value
  if (obRes.status === 'fulfilled') onboarding.value = obRes.value
}

onMounted(() => {
  publishRecruitingViewState(props.ctx, 'pipeline')
  void load()
  void loadIntegrations()
})

useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }), load)

const jobOptions = computed(() => [
  { value: '', label: 'All openings' },
  ...(overview.value?.openings ?? []).map(j => ({ value: j.name, label: j.code ? `${j.title} (${j.code})` : j.title })),
])

const stageOptions = [
  { value: '', label: 'All stages' },
  { value: 'applied', label: 'Applied' },
  { value: 'screen', label: 'Screen' },
  { value: 'interview', label: 'Interview' },
  { value: 'onsite', label: 'Onsite' },
  { value: 'offer', label: 'Offer' },
  { value: 'hired', label: 'Hired' },
  { value: 'rejected', label: 'Rejected' },
  { value: 'withdrawn', label: 'Withdrawn' },
]

const sourceOptions = [
  { value: '', label: 'All sources' },
  { value: 'referral', label: 'Referral' },
  { value: 'inbound', label: 'Inbound' },
  { value: 'outbound', label: 'Outbound' },
  { value: 'agency', label: 'Agency' },
  { value: 'internal', label: 'Internal' },
]

const filteredCandidates = computed(() => {
  const list = overview.value?.recentCandidates ?? []
  const q = searchQuery.value.trim().toLowerCase()
  return list.filter(c => {
    if (jobFilter.value && c.jobRef !== jobFilter.value) return false
    if (stageFilter.value && c.stage !== stageFilter.value) return false
    if (sourceFilter.value && c.source !== sourceFilter.value) return false
    if (q) {
      const hay = `${c.fullName} ${c.email} ${c.currentCompany ?? ''} ${c.jobTitle ?? ''} ${c.jobRef}`.toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

const boardColumns = computed(() => {
  const byStage: Record<CandidateStage, typeof filteredCandidates.value> = {
    applied: [],
    screen: [],
    interview: [],
    onsite: [],
    offer: [],
    hired: [],
    rejected: [],
    withdrawn: [],
  }
  for (const c of filteredCandidates.value) {
    byStage[c.stage]?.push(c)
  }
  return ACTIVE_STAGES.map(stage => ({
    stage,
    label: stageLabel(stage),
    candidates: byStage[stage],
  }))
})

const funnelSteps = computed(() => (jobFilter.value ? pipeline.value?.funnel : overview.value?.pipelineFunnel) ?? [])
const sources = computed(() => overview.value?.sourceBreakdown ?? [])
const kpis = computed(() => overview.value?.kpis)

function candidateHref(name: string) {
  return props.href(routePath({ page: 'candidate', name }))
}

function goCandidate(name: string, event?: MouseEvent) {
  props.go(routePath({ page: 'candidate', name }), event)
}

async function seedDemo() {
  seeding.value = true
  try {
    const res = await props.api.seedDemo()
    toast('ok', `Seeded ${pluralize(res.jobs, 'opening')}, ${pluralize(res.candidates, 'candidate')}, ${pluralize(res.scorecards, 'scorecard')}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    seeding.value = false
  }
}

async function exportCSV() {
  exporting.value = true
  try {
    const csv = await props.api.exportCSV({
      job: jobFilter.value || undefined,
      stage: stageFilter.value || undefined,
    })
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = 'recruiting-candidates.csv'
    document.body.appendChild(link)
    link.click()
    link.remove()
    URL.revokeObjectURL(url)
    toast('ok', 'Exported candidates CSV')
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    exporting.value = false
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Recruiting Pipeline"
    subtitle="Applicant tracking, stage funnel conversion rates, structured scorecards, and cross-addon hiring workflows."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <div class="rc-action-group">
        <button class="k-btn k-btn--ghost" type="button" @click="copilotOpen = true">
          <Bot :size="14" aria-hidden="true" /> Copilot
        </button>
        <button
          v-if="!overview?.openings?.length"
          class="k-btn k-btn--ghost"
          type="button"
          :disabled="seeding"
          @click="seedDemo"
        >
          <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? 'Seeding...' : 'Seed Demo' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="exporting" @click="exportCSV">
          <Download :size="14" aria-hidden="true" /> {{ exporting ? 'Exporting...' : 'Export CSV' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="showJobModal = true">
          <Plus :size="14" aria-hidden="true" /> New Job
        </button>
        <button class="k-btn k-btn--primary" type="button" :disabled="!overview?.openings?.length" @click="showCandidateModal = true">
          <UserPlus :size="14" aria-hidden="true" /> Add Candidate
        </button>
      </div>
    </template>

    <div class="rc-stack">
      <ConnectedAppsBar
        :integrations="integrations"
        :scheduler="scheduler"
        :onboarding="onboarding"
      />

      <div v-if="kpis" class="rc-kpi-grid" aria-label="Recruiting KPIs">
        <div class="rc-kpi-card">
          <span class="rc-kpi-label">Open Jobs <Briefcase :size="13" aria-hidden="true" /></span>
          <span class="rc-kpi-value">{{ kpis.openJobs }}</span>
          <span class="rc-kpi-detail">{{ pluralize(kpis.totalHeadcount, 'target seat') }}</span>
        </div>
        <div class="rc-kpi-card">
          <span class="rc-kpi-label">Active Pipeline <Users :size="13" aria-hidden="true" /></span>
          <span class="rc-kpi-value">{{ kpis.activeCandidates }}</span>
          <span class="rc-kpi-detail">{{ pluralize(kpis.totalCandidates, 'total candidate') }}</span>
        </div>
        <div class="rc-kpi-card">
          <span class="rc-kpi-label">Scorecards <ClipboardCheck :size="13" aria-hidden="true" /></span>
          <span class="rc-kpi-value">{{ kpis.scorecardCount }}</span>
          <span class="rc-kpi-detail">Avg {{ formatScore(kpis.avgScoreHundredths) }} / 4</span>
        </div>
        <div class="rc-kpi-card">
          <span class="rc-kpi-label">Offers Out <Star :size="13" aria-hidden="true" /></span>
          <span class="rc-kpi-value">{{ kpis.offersExtended }}</span>
          <span class="rc-kpi-detail">Pending acceptance</span>
        </div>
        <div class="rc-kpi-card">
          <span class="rc-kpi-label">Hires <CheckCircle2 :size="13" aria-hidden="true" /></span>
          <span class="rc-kpi-value">{{ kpis.hiredCount }}</span>
          <span class="rc-kpi-detail">{{ formatBpsPercent(kpis.attainmentBps) }} attainment</span>
        </div>
        <div class="rc-kpi-card">
          <span class="rc-kpi-label">Avg Stage Age <Clock :size="13" aria-hidden="true" /></span>
          <span class="rc-kpi-value">{{ kpis.avgDaysInStage }}d</span>
          <span class="rc-kpi-detail">{{ kpis.avgDaysInPipeline }}d in pipeline</span>
        </div>
      </div>

      <InlineNotification
        v-if="loaded && !error && (overview?.openings?.length ?? 0) === 0"
        tone="info"
        message="No job openings yet. Create an opening or click Seed Demo to load sample roles, candidates, and scorecards."
      />

      <div v-if="overview && overview.openings.length > 0" class="rc-analytics-grid">
        <ResourceSectionCard
          title="Stage Conversion Funnel"
          :description="jobFilter ? 'Filtered requisition progression, step conversion, and avg days in stage.' : 'Workspace-wide cumulative reach, step conversion, and avg days in stage.'"
        >
          <FunnelChartSVG :steps="funnelSteps" />
          <div class="rc-exits-strip">
            <span>Exits:</span>
            <StatusBadge tone="danger" :status="`Rejected: ${overview.rejectedCount}`" class="rc-badge-nowrap" />
            <StatusBadge tone="muted" :status="`Withdrawn: ${overview.withdrawnCount}`" class="rc-badge-nowrap" />
          </div>
        </ResourceSectionCard>

        <ResourceSectionCard title="Source Breakdown" description="Where candidates entered the pipeline.">
          <SourceDonutSVG :sources="sources" />
        </ResourceSectionCard>
      </div>

      <ResourceSectionCard
        :title="`Candidates (${filteredCandidates.length})`"
        description="Search across names, emails, companies, and requisitions."
      >
        <div class="rc-toolbar" style="margin-bottom: 12px;">
          <div class="rc-filters">
            <div class="rc-search-wrap">
              <Search :size="14" class="rc-search-icon" aria-hidden="true" />
              <input v-model="searchQuery" class="k-input rc-search-input" placeholder="Search candidates..." autocomplete="off" />
            </div>
            <div class="rc-filter-select">
              <FormSelect v-model="jobFilter" :options="jobOptions" aria-label="Filter by job opening" @update:model-value="load" />
            </div>
            <div class="rc-filter-select">
              <FormSelect v-model="stageFilter" :options="stageOptions" aria-label="Filter by stage" />
            </div>
            <div class="rc-filter-select">
              <FormSelect v-model="sourceFilter" :options="sourceOptions" aria-label="Filter by source" />
            </div>
          </div>
          <div class="rc-view-toggle" role="group" aria-label="Display mode">
            <button
              class="rc-view-btn"
              :class="{ 'is-active': viewMode === 'table' }"
              type="button"
              @click="viewMode = 'table'"
            >
              <List :size="13" aria-hidden="true" /> Table
            </button>
            <button
              class="rc-view-btn"
              :class="{ 'is-active': viewMode === 'board' }"
              type="button"
              @click="viewMode = 'board'"
            >
              <Kanban :size="13" aria-hidden="true" /> Board
            </button>
          </div>
        </div>

        <div v-if="viewMode === 'table'" class="rc-table-wrap">
          <table class="k-table" aria-label="Candidates">
            <colgroup>
              <col style="width: 24%;" />
              <col style="width: 20%;" />
              <col style="width: 11%;" />
              <col style="width: 9%;" />
              <col style="width: 10%;" />
              <col style="width: 8%;" />
              <col style="width: 8%;" />
              <col style="width: 96px;" />
            </colgroup>
            <thead>
              <tr>
                <th>Candidate</th>
                <th>Opening</th>
                <th>Stage</th>
                <th>Source</th>
                <th class="rc-num">Avg Score</th>
                <th class="rc-num">Reviews</th>
                <th class="rc-num">In Stage</th>
                <th class="rc-num">Action</th>
              </tr>
            </thead>
            <tbody>
              <tr v-if="!filteredCandidates.length">
                <td colspan="8" style="text-align: center; padding: 24px; color: var(--color-text-muted, #60637b);">
                  No candidates match the current filters.
                </td>
              </tr>
              <tr v-for="c in filteredCandidates" :key="c.name">
                <td>
                  <div class="rc-cell-primary">
                    <a class="rc-cell-link" :href="candidateHref(c.name)" @click="goCandidate(c.name, $event)">{{ c.fullName }}</a>
                    <span class="rc-cell-sub">{{ c.currentCompany ? `${c.currentCompany} · ${c.email}` : c.email }}</span>
                  </div>
                </td>
                <td>
                  <div class="rc-cell-primary">
                    <span class="rc-cell-link" style="font-weight: 500;">{{ c.jobTitle || c.jobRef }}</span>
                    <span class="rc-cell-sub">{{ c.jobCode || c.jobRef }}</span>
                  </div>
                </td>
                <td>
                  <StatusBadge :tone="stageTone(c.stage)" :status="stageLabel(c.stage)" class="rc-badge-nowrap" />
                </td>
                <td>
                  <span class="rc-cell-sub" style="color: var(--color-text-secondary, #454866);">{{ sourceLabel(c.source) }}</span>
                </td>
                <td class="rc-num">
                  <span class="rc-score-pill">
                    <Star v-if="c.scorecardCount > 0" :size="12" class="rc-score-star" aria-hidden="true" />
                    {{ c.scorecardCount > 0 ? `${formatScore(c.avgScoreHundredths)}` : '—' }}
                  </span>
                </td>
                <td class="rc-num">{{ c.scorecardCount }}</td>
                <td class="rc-num" :title="`Entered ${formatShortDate(c.stageEnteredAt)}`">{{ c.daysInStage }}d</td>
                <td class="rc-num">
                  <div class="rc-row-actions">
                    <a class="k-btn k-btn--ghost" :href="candidateHref(c.name)" @click="goCandidate(c.name, $event)">Review</a>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <div v-else class="rc-board" aria-label="Candidate pipeline board">
          <div v-for="col in boardColumns" :key="col.stage" class="rc-board-col">
            <div class="rc-board-head">
              <span>{{ col.label }}</span>
              <span class="rc-board-count">{{ col.candidates.length }}</span>
            </div>
            <a
              v-for="c in col.candidates"
              :key="c.name"
              class="rc-board-card"
              :href="candidateHref(c.name)"
              @click="goCandidate(c.name, $event)"
            >
              <span class="rc-board-card-title">{{ c.fullName }}</span>
              <span class="rc-board-card-meta">{{ c.jobTitle || c.jobRef }}</span>
              <div class="rc-board-card-foot">
                <span class="rc-score-pill">
                  <Star v-if="c.scorecardCount > 0" :size="11" class="rc-score-star" aria-hidden="true" />
                  {{ c.scorecardCount > 0 ? `${formatScore(c.avgScoreHundredths)}/4` : 'Pending' }}
                </span>
                <span>{{ c.daysInStage }}d</span>
              </div>
            </a>
            <div v-if="!col.candidates.length" class="rc-board-empty">Empty</div>
          </div>
        </div>
      </ResourceSectionCard>
    </div>

    <JobModal :open="showJobModal" :api="api" @close="showJobModal = false" @created="load" />
    <CandidateModal
      :open="showCandidateModal"
      :api="api"
      :jobs="overview?.openings ?? []"
      :default-job="jobFilter || undefined"
      @close="showCandidateModal = false"
      @created="load"
    />
    <RecruitingCopilotDrawer
      :ctx="ctx"
      :open="copilotOpen"
      mode-label="Analyze conversion rates, scorecards, and offer readiness"
      @close="copilotOpen = false"
    />
  </ResourcePage>
</template>
