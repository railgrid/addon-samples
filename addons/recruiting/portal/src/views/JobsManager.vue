<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Archive,
  Pause,
  Play,
  Plus,
  Search,
  Trash2,
  UserPlus,
} from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  ACTIVE_STAGES,
  employmentTypeLabel,
  formatBpsPercent,
  formatSalaryBand,
  formatShortDate,
  jobStateLabel,
  jobStateTone,
  pluralize,
  stageLabel,
  type CandidateStage,
  type JobState,
  type JobView,
  type OverviewData,
} from '../addon'
import { errorMessage, type RecruitingAPI } from '../api'
import type { RecruitingContext } from '../context'
import CandidateModal from './CandidateModal.vue'
import JobModal from './JobModal.vue'

const props = defineProps<{
  api: RecruitingAPI
  ctx: RecruitingContext
  highlightJob?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const overview = ref<OverviewData | null>(null)
const loaded = ref(false)
const loading = ref(false)
const busyJob = ref<string | null>(null)
const error = ref<string | null>(null)

const searchQuery = ref('')
const stateFilter = ref('')
const showJobModal = ref(false)
const showCandidateModal = ref(false)
const modalDefaultJob = ref<string | undefined>(undefined)

const stateOptions = [
  { value: '', label: 'All states' },
  { value: 'open', label: 'Open' },
  { value: 'paused', label: 'Paused' },
  { value: 'draft', label: 'Draft' },
  { value: 'closed', label: 'Closed' },
]

async function load() {
  loading.value = true
  try {
    overview.value = await props.api.overview()
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }), load)

const openings = computed(() => overview.value?.openings ?? [])
const filteredJobs = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return openings.value.filter(j => {
    if (stateFilter.value && j.state !== stateFilter.value) return false
    if (q) {
      const hay = `${j.title} ${j.code ?? ''} ${j.department ?? ''} ${j.location ?? ''} ${j.hiringManager ?? ''}`.toLowerCase()
      if (!hay.includes(q)) return false
    }
    return true
  })
})

function stageColorClass(stage: CandidateStage): string {
  switch (stage) {
    case 'hired':
    case 'offer': return 'rc-stage-seg--success'
    case 'onsite':
    case 'interview': return 'rc-stage-seg--accent'
    case 'screen': return 'rc-stage-seg--sky'
    default: return 'rc-stage-seg--muted'
  }
}

function stageBreakdown(job: JobView) {
  const counts = job.stageCounts ?? {}
  const activeSum = ACTIVE_STAGES.reduce((s, st) => s + (counts[st] ?? 0), 0)
  return {
    total: activeSum,
    segments: ACTIVE_STAGES
      .map(stage => ({
        stage,
        label: stageLabel(stage),
        count: counts[stage] ?? 0,
        pct: activeSum > 0 ? ((counts[stage] ?? 0) / activeSum) * 100 : 0,
        cls: stageColorClass(stage),
      }))
      .filter(seg => seg.count > 0),
  }
}

async function setState(job: JobView, next: JobState) {
  busyJob.value = job.name
  try {
    await props.api.updateJobState(job.name, { state: next })
    toast('ok', `${job.title} set to ${jobStateLabel(next)}`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busyJob.value = null
  }
}

function addCandidateFor(job: JobView) {
  modalDefaultJob.value = job.name
  showCandidateModal.value = true
}

async function deleteJob(job: JobView) {
  const ok = await confirmDialog({
    title: `Delete ${job.title}?`,
    message: 'Removes this requisition and deletes any Postgres scorecards associated with it.',
    confirmLabel: 'Delete opening',
    danger: true,
  })
  if (!ok) return
  busyJob.value = job.name
  try {
    await props.api.deleteJob(job.name)
    toast('ok', `Deleted ${job.title}`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busyJob.value = null
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Job Openings"
    subtitle="Manage requisitions, headcount attainment, stage breakdown mini-bars, salary bands, and interview rubrics."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <div class="rc-action-group">
        <button class="k-btn k-btn--primary" type="button" @click="showJobModal = true">
          <Plus :size="14" aria-hidden="true" /> New Job
        </button>
      </div>
    </template>

    <div class="rc-stack">
      <div class="rc-toolbar">
        <div class="rc-filters">
          <div class="rc-search-wrap">
            <Search :size="14" class="rc-search-icon" aria-hidden="true" />
            <input v-model="searchQuery" class="k-input rc-search-input" placeholder="Search requisitions..." autocomplete="off" />
          </div>
          <div class="rc-filter-select">
            <FormSelect v-model="stateFilter" :options="stateOptions" aria-label="Filter by state" />
          </div>
        </div>
        <span class="rc-cell-sub">{{ pluralize(filteredJobs.length, 'opening') }}</span>
      </div>

      <InlineNotification
        v-if="loaded && !error && !filteredJobs.length"
        tone="info"
        message="No job openings match the current filters. Create a requisition to start tracking candidates."
      />

      <div v-if="filteredJobs.length" class="rc-jobs-grid">
        <article
          v-for="job in filteredJobs"
          :key="job.name"
          class="rc-job-card"
          :class="{ 'is-highlighted': highlightJob === job.name }"
        >
          <div class="rc-job-head">
            <div class="rc-job-title-wrap">
              <h3 class="rc-job-title">{{ job.title }}</h3>
              <span class="rc-job-sub">
                {{ [job.code, job.department, job.location, employmentTypeLabel(job.employmentType)].filter(Boolean).join(' · ') }}
              </span>
            </div>
            <StatusBadge :tone="jobStateTone(job.state)" :status="jobStateLabel(job.state)" class="rc-badge-nowrap" />
          </div>

          <div class="rc-job-metrics">
            <div class="rc-job-metric">
              <span class="rc-job-metric-label">Candidates</span>
              <span class="rc-job-metric-val">{{ job.candidateCount }}</span>
            </div>
            <div class="rc-job-metric">
              <span class="rc-job-metric-label">Offers</span>
              <span class="rc-job-metric-val">{{ job.offerCount }}</span>
            </div>
            <div class="rc-job-metric">
              <span class="rc-job-metric-label">Scorecards</span>
              <span class="rc-job-metric-val">{{ job.scorecardCount }}</span>
            </div>
            <div class="rc-job-metric">
              <span class="rc-job-metric-label">Days Open</span>
              <span class="rc-job-metric-val">{{ job.daysOpen }}d</span>
            </div>
          </div>

          <div class="rc-job-progress">
            <div class="rc-job-progress-meta">
              <span>Candidate Stage Breakdown</span>
              <span>{{ stageBreakdown(job).total }} active/hired</span>
            </div>
            <div class="rc-stage-minibar" role="img" :aria-label="`Candidate stage breakdown for ${job.title}`">
              <div
                v-for="seg in stageBreakdown(job).segments"
                :key="seg.stage"
                class="rc-stage-seg"
                :class="seg.cls"
                :style="{ width: `${seg.pct}%` }"
                :title="`${seg.label}: ${seg.count}`"
              />
            </div>
            <div v-if="stageBreakdown(job).segments.length" class="rc-stage-legend">
              <span v-for="seg in stageBreakdown(job).segments" :key="seg.stage" class="rc-stage-legend-item">
                <span class="rc-stage-dot" :class="seg.cls" />
                {{ seg.label }} {{ seg.count }}
              </span>
            </div>
          </div>

          <div class="rc-job-progress">
            <div class="rc-job-progress-meta">
              <span>Headcount: {{ job.hiredCount }} / {{ job.headcount }} filled</span>
              <span>{{ formatBpsPercent(job.attainmentBps) }}</span>
            </div>
            <div class="rc-bar-track">
              <div
                class="rc-bar-fill rc-bar-fill--success"
                :style="{ width: `${Math.min(100, job.attainmentBps / 100)}%` }"
              />
            </div>
          </div>

          <div class="rc-header-pill-row" style="font-size: 12px; color: var(--color-text-secondary, #454866); gap: 4px 12px;">
            <span>Band: <strong>{{ formatSalaryBand(job.salaryMinCents, job.salaryMaxCents) }}</strong></span>
            <span v-if="job.hiringManager">HM: {{ job.hiringManager }}</span>
            <span v-if="job.targetCloseDate">Target {{ formatShortDate(job.targetCloseDate) }}</span>
          </div>

          <div class="rc-chips" aria-label="Rubric criteria">
            <span v-for="crit in job.rubricCriteria" :key="crit" class="rc-chip">{{ crit }}</span>
          </div>

          <div class="rc-job-foot">
            <div class="rc-job-foot-group">
              <button
                v-if="job.state !== 'open'"
                class="k-btn k-btn--ghost rc-btn-compact"
                type="button"
                :disabled="busyJob === job.name"
                @click="setState(job, 'open')"
              >
                <Play :size="12" aria-hidden="true" /> Open
              </button>
              <button
                v-if="job.state === 'open'"
                class="k-btn k-btn--ghost rc-btn-compact"
                type="button"
                :disabled="busyJob === job.name"
                @click="setState(job, 'paused')"
              >
                <Pause :size="12" aria-hidden="true" /> Pause
              </button>
              <button
                v-if="job.state !== 'closed'"
                class="k-btn k-btn--ghost rc-btn-compact"
                type="button"
                :disabled="busyJob === job.name"
                @click="setState(job, 'closed')"
              >
                <Archive :size="12" aria-hidden="true" /> Close
              </button>
            </div>
            <div class="rc-job-foot-group">
              <button class="k-btn k-btn--ghost rc-btn-compact" type="button" @click="addCandidateFor(job)">
                <UserPlus :size="12" aria-hidden="true" /> Add
              </button>
              <button class="k-btn k-btn--danger rc-btn-compact" type="button" :disabled="busyJob === job.name" aria-label="Delete job opening" @click="deleteJob(job)">
                <Trash2 :size="12" aria-hidden="true" />
              </button>
            </div>
          </div>
        </article>
      </div>
    </div>

    <JobModal :open="showJobModal" :api="api" @close="showJobModal = false" @created="load" />
    <CandidateModal
      :open="showCandidateModal"
      :api="api"
      :jobs="openings"
      :default-job="modalDefaultJob"
      @close="showCandidateModal = false"
      @created="load"
    />
  </ResourcePage>
</template>
