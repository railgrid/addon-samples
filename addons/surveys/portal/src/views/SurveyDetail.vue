<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  ArrowLeft,
  BarChart3,
  Download,
  Lock,
  MessageSquareText,
  Play,
  RefreshCw,
  Search,
  Send,
  Tag,
  Trash2,
  X,
} from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import {
  formatScore,
  parseTags,
  pctOf,
  pluralize,
  scaleValues,
  scoreTone,
  sentimentBucket,
  type Campaign,
  type ScoreSummary,
  type Survey,
  type SurveyResponse,
  type SurveyState,
  type SurveyType,
} from '../addon'
import { errorMessage, type SurveysAPI } from '../api'
import type { AssistantEvent, SurveysContext } from '../context'

const props = defineProps<{
  api: SurveysAPI
  ctx: SurveysContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()

const loading = ref(true)
const busyAction = ref(false)
const submitting = ref(false)
const error = ref('')

const survey = ref<Survey | null>(null)
const summary = ref<ScoreSummary | null>(null)
const responses = ref<SurveyResponse[]>([])
const campaigns = ref<Campaign[]>([])

// Filters for verbatim feed
const filterSentiment = ref('')
const filterSegment = ref('')
const filterTag = ref('')
const filterSearch = ref('')

// Record Response form
const selectedScore = ref<number | null>(null)
const respSegment = ref('enterprise')
const respCampaign = ref('')
const respRespondent = ref('')
const respComment = ref('')
const respTags = ref('')
const formError = ref('')

// Inline tag editor
const editingId = ref<string | null>(null)
const editingTagsText = ref('')
const savingTags = ref(false)

const surveyType = computed<SurveyType>(() => (survey.value?.spec?.type ?? 'nps') as SurveyType)
const surveyState = computed<SurveyState>(() => (survey.value?.spec?.state ?? 'draft') as SurveyState)
const buttons = computed(() => scaleValues(surveyType.value))

const sentimentFilterOptions = computed<FormSelectOption[]>(() => {
  if (surveyType.value === 'nps') {
    return [
      { value: '', label: 'All sentiments' },
      { value: 'promoter', label: 'Promoter (9–10)' },
      { value: 'passive', label: 'Passive (7–8)' },
      { value: 'detractor', label: 'Detractor (0–6)' },
    ]
  }
  return [
    { value: '', label: 'All sentiments' },
    { value: 'positive', label: 'Positive' },
    { value: 'neutral', label: 'Neutral' },
    { value: 'negative', label: 'Negative' },
  ]
})

const segmentFormOptions: FormSelectOption[] = [
  { value: 'enterprise', label: 'Enterprise' },
  { value: 'smb', label: 'SMB' },
  { value: 'self-serve', label: 'Self-serve' },
  { value: 'unknown', label: 'Unknown' },
]

const segmentFilterOptions = computed<FormSelectOption[]>(() => {
  const seen = new Set<string>(['enterprise', 'smb', 'self-serve', 'unknown'])
  for (const s of summary.value?.segments ?? []) seen.add(s.segment)
  return [{ value: '', label: 'All segments' }, ...[...seen].sort().map(s => ({ value: s, label: s }))]
})

const campaignOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'Direct (no campaign)' },
  ...campaigns.value
    .filter(c => c.spec?.surveyRef === props.name)
    .map(c => ({ value: c.metadata.name, label: c.spec?.displayName || c.metadata.name })),
])

const maxDistCount = computed(() => Math.max(1, ...(summary.value?.distribution.map(b => b.count) ?? [1])))
const maxTrendCount = computed(() => Math.max(1, ...(summary.value?.trend.map(t => t.responseCount) ?? [1])))

const positiveLabel = computed(() => (surveyType.value === 'nps' ? 'Promoters' : 'Positive'))
const neutralLabel = computed(() => (surveyType.value === 'nps' ? 'Passives' : 'Neutral'))
const negativeLabel = computed(() => (surveyType.value === 'nps' ? 'Detractors' : 'Negative'))

function barToneClass(sentiment: string): string {
  const bucket = sentimentBucket(sentiment)
  if (bucket === 'promoter') return 'sv-seg-promoter'
  if (bucket === 'passive') return 'sv-seg-passive'
  return 'sv-seg-detractor'
}

function pillToneClass(sentiment: string): string {
  const bucket = sentimentBucket(sentiment)
  if (bucket === 'promoter') return 'is-good'
  if (bucket === 'passive') return 'is-warn'
  return 'is-bad'
}

function scoreToneClass(tone: 'good' | 'warn' | 'bad' | 'muted'): string {
  if (tone === 'good') return 'is-good'
  if (tone === 'warn') return 'is-warn'
  if (tone === 'bad') return 'is-bad'
  return ''
}

function formatDate(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })
}

async function loadAll(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const [s, npsData, respData, campList] = await Promise.all([
      props.api.getSurvey(props.name),
      props.api.nps(props.name),
      props.api.responses({
        survey: props.name,
        sentiment: filterSentiment.value || undefined,
        segment: filterSegment.value || undefined,
        tag: filterTag.value || undefined,
        q: filterSearch.value.trim() || undefined,
        limit: 100,
      }),
      props.api.listCampaigns(),
    ])
    survey.value = s
    summary.value = npsData.summary
    responses.value = respData.responses
    campaigns.value = campList
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

async function loadResponses(): Promise<void> {
  try {
    const data = await props.api.responses({
      survey: props.name,
      sentiment: filterSentiment.value || undefined,
      segment: filterSegment.value || undefined,
      tag: filterTag.value || undefined,
      q: filterSearch.value.trim() || undefined,
      limit: 100,
    })
    responses.value = data.responses
  } catch (err) {
    error.value = errorMessage(err)
  }
}

function toggleTagFilter(tag: string): void {
  filterTag.value = filterTag.value === tag ? '' : tag
}

async function handleLaunch(): Promise<void> {
  busyAction.value = true
  error.value = ''
  try {
    await props.api.launchSurvey(props.name)
    toast('ok', 'Survey launched and now accepting responses.')
    await loadAll()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busyAction.value = false
  }
}

async function handleClose(): Promise<void> {
  const ok = await confirmDialog({
    title: 'Close survey?',
    message: `Closing "${survey.value?.spec?.title || props.name}" stops new responses while preserving all historical feedback.`,
    confirmLabel: 'Close Survey',
  })
  if (!ok) return
  busyAction.value = true
  error.value = ''
  try {
    await props.api.closeSurvey(props.name)
    toast('ok', 'Survey closed.')
    await loadAll()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busyAction.value = false
  }
}

async function handleDelete(): Promise<void> {
  const ok = await confirmDialog({
    title: 'Delete survey?',
    message: `Delete "${survey.value?.spec?.title || props.name}" and all of its stored responses? This cannot be undone.`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  busyAction.value = true
  error.value = ''
  try {
    await props.api.deleteSurvey(props.name, survey.value?.metadata.uid)
    toast('ok', 'Survey deleted.')
    props.go('surveys', undefined, { replace: true })
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busyAction.value = false
  }
}

async function handleExportCSV(): Promise<void> {
  try {
    const csv = await props.api.exportCSV({
      survey: props.name,
      sentiment: filterSentiment.value || undefined,
      segment: filterSegment.value || undefined,
      tag: filterTag.value || undefined,
      q: filterSearch.value.trim() || undefined,
    })
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `${props.name}-responses.csv`
    document.body.appendChild(link)
    link.click()
    link.remove()
    URL.revokeObjectURL(url)
    toast('ok', 'CSV export downloaded.')
  } catch (err) {
    error.value = errorMessage(err)
  }
}

async function submitResponse(): Promise<void> {
  formError.value = ''
  if (selectedScore.value === null) {
    formError.value = 'Select a score before submitting.'
    return
  }
  submitting.value = true
  try {
    await props.api.recordResponse(props.name, {
      score: selectedScore.value,
      segment: respSegment.value,
      campaignRef: respCampaign.value || undefined,
      respondent: respRespondent.value.trim() || undefined,
      comment: respComment.value.trim() || undefined,
      tags: parseTags(respTags.value),
      source: 'console',
    })
    selectedScore.value = null
    respRespondent.value = ''
    respComment.value = ''
    respTags.value = ''
    toast('ok', 'Response recorded.')
    await loadAll()
  } catch (err) {
    formError.value = errorMessage(err)
  } finally {
    submitting.value = false
  }
}

function startEditTags(r: SurveyResponse): void {
  editingId.value = r.id
  editingTagsText.value = (r.tags ?? []).join(', ')
}

async function saveTags(r: SurveyResponse): Promise<void> {
  savingTags.value = true
  try {
    const updated = await props.api.tagResponse(props.name, r.id, parseTags(editingTagsText.value))
    responses.value = responses.value.map(item => (item.id === r.id ? updated.response : item))
    editingId.value = null
    toast('ok', 'Tags updated.')
    const npsData = await props.api.nps(props.name)
    summary.value = npsData.summary
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    savingTags.value = false
  }
}

watch([filterSentiment, filterSegment, filterTag], () => {
  if (!loading.value) loadResponses()
})

watch(
  () => props.cited,
  ev => {
    if (ev && ev.name === props.name) loadAll()
  },
)

onMounted(loadAll)
</script>

<template>
  <div class="sv-card-header">
    <div style="display: flex; align-items: center; gap: 10px; min-width: 0;">
      <a :href="href('surveys')" class="k-btn k-btn--ghost" @click="go('surveys', $event)">
        <ArrowLeft :size="14" />
        <span>Surveys</span>
      </a>
      <div style="min-width: 0;">
        <div style="display: flex; align-items: center; gap: 8px; flex-wrap: nowrap;">
          <h1 style="margin: 0; font-size: 18px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis;">
            {{ survey?.spec?.title || name }}
          </h1>
          <span class="sv-pill is-accent">{{ surveyType.toUpperCase() }}</span>
          <span class="sv-pill" :class="surveyState === 'live' ? 'is-good' : surveyState === 'closed' ? 'is-warn' : ''">
            {{ surveyState }}
          </span>
        </div>
        <p class="sv-card-subtitle" style="white-space: nowrap; overflow: hidden; text-overflow: ellipsis;">
          {{ survey?.spec?.prompt }}
        </p>
      </div>
    </div>

    <div class="sv-header-actions">
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="loadAll">
        <RefreshCw :size="14" />
        <span>Refresh</span>
      </button>
      <button class="k-btn k-btn--ghost" type="button" @click="handleExportCSV">
        <Download :size="14" />
        <span>Export CSV</span>
      </button>
      <button
        v-if="surveyState === 'draft'"
        class="k-btn k-btn--primary"
        type="button"
        :disabled="busyAction"
        @click="handleLaunch"
      >
        <Play :size="14" />
        <span>Launch</span>
      </button>
      <button
        v-if="surveyState === 'live'"
        class="k-btn k-btn--ghost"
        type="button"
        :disabled="busyAction"
        @click="handleClose"
      >
        <Lock :size="14" />
        <span>Close</span>
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="busyAction" @click="handleDelete">
        <Trash2 :size="14" />
        <span>Delete</span>
      </button>
    </div>
  </div>

  <div v-if="cited && cited.name === name" class="sv-notice">
    <span>Highlighted from Workspace Assistant.</span>
    <button class="k-btn k-btn--text" type="button" @click="emit('dismiss-cited')">
      <X :size="13" />
    </button>
  </div>

  <div v-if="error" class="sv-notice is-error">
    <AlertCircle :size="15" />
    <span>{{ error }}</span>
  </div>

  <div v-if="loading && !summary" class="sv-empty">
    <p class="sv-empty-text">Loading survey breakdown…</p>
  </div>

  <template v-else-if="summary">
    <!-- Score Hero Card -->
    <div class="sv-card">
      <div class="sv-hero-grid">
        <div class="sv-hero-score">
          <span class="k-eyebrow">{{ surveyType.toUpperCase() }} Score</span>
          <div class="sv-hero-num" :class="scoreToneClass(scoreTone(surveyType, summary.score, summary.responseCount))">
            {{ formatScore(surveyType, summary.score, summary.responseCount) }}
          </div>
          <span class="sv-card-subtitle">
            {{ pluralize(summary.responseCount, 'response') }} · Scale {{ summary.minScore }}–{{ summary.maxScore }}
          </span>
        </div>

        <div style="display: flex; flex-direction: column; gap: 10px; min-width: 0;">
          <div class="sv-mini-bar is-lg">
            <div class="sv-seg-promoter" :style="{ width: `${pctOf(summary.promotersCount, summary.responseCount)}%` }" />
            <div class="sv-seg-passive" :style="{ width: `${pctOf(summary.passivesCount, summary.responseCount)}%` }" />
            <div class="sv-seg-detractor" :style="{ width: `${pctOf(summary.detractorsCount, summary.responseCount)}%` }" />
          </div>
          <div class="sv-bar-legend">
            <span>
              <span class="sv-legend-dot sv-seg-promoter" />
              <strong>{{ summary.promotersCount }}</strong> {{ positiveLabel }} ({{ pctOf(summary.promotersCount, summary.responseCount) }}%)
            </span>
            <span>
              <span class="sv-legend-dot sv-seg-passive" />
              <strong>{{ summary.passivesCount }}</strong> {{ neutralLabel }} ({{ pctOf(summary.passivesCount, summary.responseCount) }}%)
            </span>
            <span>
              <span class="sv-legend-dot sv-seg-detractor" />
              <strong>{{ summary.detractorsCount }}</strong> {{ negativeLabel }} ({{ pctOf(summary.detractorsCount, summary.responseCount) }}%)
            </span>
          </div>
        </div>
      </div>
    </div>

    <!-- Distribution + 14-day Trend -->
    <div class="sv-two-col">
      <div class="sv-card">
        <div class="sv-card-header">
          <h2 class="sv-card-title">
            <BarChart3 :size="15" />
            <span>Score Distribution</span>
          </h2>
          <span class="sv-card-subtitle">Exact counts ({{ summary.minScore }}–{{ summary.maxScore }})</span>
        </div>
        <div class="sv-histogram">
          <div v-for="bucket in summary.distribution" :key="bucket.score" class="sv-hist-col">
            <span class="sv-hist-count">{{ bucket.count || '' }}</span>
            <div class="sv-hist-track" :title="`Score ${bucket.score}: ${bucket.count} (${bucket.pct}%)`">
              <div
                class="sv-hist-bar"
                :class="barToneClass(bucket.sentiment)"
                :style="{ height: `${bucket.count ? Math.max(8, Math.round((bucket.count / maxDistCount) * 100)) : 0}%` }"
              />
            </div>
            <span class="sv-hist-label">{{ bucket.score }}</span>
          </div>
        </div>
      </div>

      <div class="sv-card">
        <div class="sv-card-header">
          <h2 class="sv-card-title">
            <BarChart3 :size="15" />
            <span>14-Day Response Volume</span>
          </h2>
          <span class="sv-card-subtitle">UTC daily buckets</span>
        </div>
        <div class="sv-histogram">
          <div v-for="pt in summary.trend" :key="pt.date" class="sv-hist-col">
            <span class="sv-hist-count">{{ pt.responseCount || '' }}</span>
            <div class="sv-hist-track" :title="`${pt.date}: ${pluralize(pt.responseCount, 'response')}, score ${pt.score}`">
              <div
                class="sv-hist-bar"
                style="background: var(--color-accent, #6b48e8);"
                :style="{ height: `${pt.responseCount ? Math.max(10, Math.round((pt.responseCount / maxTrendCount) * 100)) : 0}%` }"
              />
            </div>
            <span class="sv-hist-label">{{ pt.date.slice(8) }}</span>
          </div>
        </div>
      </div>
    </div>

    <!-- Segment Breakdown + Top Verbatim Themes -->
    <div class="sv-two-col">
      <div class="sv-card">
        <div class="sv-card-header">
          <h2 class="sv-card-title">Segment Breakdown</h2>
          <span class="sv-card-subtitle">{{ survey?.spec?.segmentLabel || 'Account Tier' }}</span>
        </div>
        <div v-if="!summary.segments.length" class="sv-card-subtitle">No responses recorded yet.</div>
        <div v-else class="sv-table-wrap">
          <table class="k-table">
            <thead>
              <tr>
                <th style="width: 34%;">Segment</th>
                <th class="sv-num" style="width: 22%;">Responses</th>
                <th class="sv-num" style="width: 20%;">Score</th>
                <th style="width: 24%;">Split</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="seg in summary.segments" :key="seg.segment">
                <td>
                  <button
                    class="k-btn k-btn--text"
                    type="button"
                    style="padding: 0; font-weight: 600;"
                    @click="filterSegment = filterSegment === seg.segment ? '' : seg.segment"
                  >
                    {{ seg.segment }}
                  </button>
                </td>
                <td class="sv-num">{{ seg.responseCount }}</td>
                <td class="sv-num">
                  <span class="sv-score-badge" :class="scoreToneClass(scoreTone(surveyType, seg.score, seg.responseCount))">
                    {{ formatScore(surveyType, seg.score, seg.responseCount) }}
                  </span>
                </td>
                <td>
                  <div class="sv-mini-bar">
                    <div class="sv-seg-promoter" :style="{ width: `${pctOf(seg.promotersCount, seg.responseCount)}%` }" />
                    <div class="sv-seg-passive" :style="{ width: `${pctOf(seg.passivesCount, seg.responseCount)}%` }" />
                    <div class="sv-seg-detractor" :style="{ width: `${pctOf(seg.detractorsCount, seg.responseCount)}%` }" />
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <div class="sv-card">
        <div class="sv-card-header">
          <h2 class="sv-card-title">
            <Tag :size="15" />
            <span>Top Verbatim Themes</span>
          </h2>
          <button
            v-if="filterTag"
            class="k-btn k-btn--text"
            type="button"
            @click="filterTag = ''"
          >
            Clear filter
          </button>
        </div>
        <div v-if="!summary.themes.length" class="sv-card-subtitle">Tag verbatim responses to surface recurring themes.</div>
        <div v-else class="sv-tag-cloud">
          <button
            v-for="theme in summary.themes"
            :key="theme.tag"
            type="button"
            class="sv-pill is-btn"
            :class="{ 'is-accent': filterTag === theme.tag }"
            @click="toggleTagFilter(theme.tag)"
          >
            <span>{{ theme.tag }}</span>
            <strong>{{ theme.count }}</strong>
          </button>
        </div>
      </div>
    </div>

    <!-- Interactive Record Response Form -->
    <div class="sv-card-tint">
      <div class="sv-card-header">
        <h2 class="sv-card-title">
          <Send :size="15" />
          <span>Record Response</span>
        </h2>
        <span class="sv-card-subtitle">
          {{ surveyState === 'live' ? `Select a score from ${summary.minScore} to ${summary.maxScore}` : `Survey is ${surveyState} — launch it to record responses` }}
        </span>
      </div>

      <form v-if="surveyState === 'live'" class="sv-form-grid" @submit.prevent="submitResponse">
        <div class="sv-field is-full">
          <span class="sv-field-label">{{ survey?.spec?.prompt }}</span>
          <div class="sv-scale-buttons">
            <button
              v-for="val in buttons"
              :key="val"
              type="button"
              class="sv-scale-btn"
              :class="{ 'is-selected': selectedScore === val }"
              @click="selectedScore = val"
            >
              {{ val }}
            </button>
          </div>
        </div>

        <div class="sv-field">
          <label class="sv-field-label">Segment</label>
          <FormSelect v-model="respSegment" :options="segmentFormOptions" />
        </div>

        <div class="sv-field">
          <label class="sv-field-label">Campaign attribution</label>
          <FormSelect v-model="respCampaign" :options="campaignOptions" />
        </div>

        <div class="sv-field">
          <label class="sv-field-label" for="sv-resp-who">Respondent (optional)</label>
          <input id="sv-resp-who" v-model="respRespondent" class="k-input" type="text" placeholder="alex@acme.io" />
        </div>

        <div class="sv-field">
          <label class="sv-field-label" for="sv-resp-tags">Theme tags (comma-separated)</label>
          <input id="sv-resp-tags" v-model="respTags" class="k-input" type="text" placeholder="onboarding, speed" />
        </div>

        <div class="sv-field is-full">
          <label class="sv-field-label" for="sv-resp-comment">{{ survey?.spec?.followUpPrompt || 'Verbatim comment (optional)' }}</label>
          <textarea id="sv-resp-comment" v-model="respComment" class="k-input" rows="2" placeholder="Share context behind this score…" />
        </div>

        <div v-if="formError" class="sv-field is-full">
          <span class="sv-field-error">{{ formError }}</span>
        </div>

        <div class="sv-field is-full" style="flex-direction: row; justify-content: flex-end;">
          <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
            <Send :size="14" />
            <span>{{ submitting ? 'Recording…' : 'Submit Response' }}</span>
          </button>
        </div>
      </form>
    </div>

    <!-- Filterable Verbatim Feedback Feed -->
    <div class="sv-card">
      <div class="sv-card-header">
        <h2 class="sv-card-title">
          <MessageSquareText :size="15" />
          <span>Verbatim Feedback ({{ responses.length }})</span>
        </h2>
        <button
          v-if="filterSentiment || filterSegment || filterTag || filterSearch"
          class="k-btn k-btn--text"
          type="button"
          @click="filterSentiment = ''; filterSegment = ''; filterTag = ''; filterSearch = ''; loadResponses()"
        >
          Reset filters
        </button>
      </div>

      <div class="sv-filter-bar">
        <div class="sv-search">
          <Search :size="14" class="sv-search-icon" />
          <input
            v-model="filterSearch"
            class="k-input"
            type="search"
            placeholder="Search comments or respondents…"
            @keyup.enter="loadResponses"
          />
        </div>
        <div class="sv-select-wrap">
          <FormSelect v-model="filterSentiment" :options="sentimentFilterOptions" size="sm" aria-label="Filter sentiment" />
        </div>
        <div class="sv-select-wrap">
          <FormSelect v-model="filterSegment" :options="segmentFilterOptions" size="sm" aria-label="Filter segment" />
        </div>
        <button class="k-btn k-btn--ghost" type="button" @click="loadResponses">Search</button>
      </div>

      <div v-if="!responses.length" class="sv-empty">
        <p class="sv-empty-text">No responses match your filters.</p>
      </div>

      <div v-else class="sv-feedback-list">
        <div v-for="r in responses" :key="r.id" class="sv-feedback-item">
          <div class="sv-feedback-head">
            <div class="sv-feedback-meta">
              <span class="sv-score-badge" :class="pillToneClass(r.sentiment)">{{ r.score }}</span>
              <span class="sv-pill" :class="pillToneClass(r.sentiment)">{{ r.sentiment }}</span>
              <span class="sv-pill">{{ r.segment }}</span>
              <span v-if="r.campaignRef" class="sv-pill is-accent">{{ r.campaignRef }}</span>
              <span v-if="r.respondent">{{ r.respondent }}</span>
            </div>
            <span class="sv-card-subtitle">{{ formatDate(r.respondedAt) }} · {{ r.source }}</span>
          </div>

          <p v-if="r.comment" class="sv-feedback-comment">{{ r.comment }}</p>

          <div v-if="editingId === r.id" class="sv-tag-editor">
            <input
              v-model="editingTagsText"
              class="k-input"
              type="text"
              style="flex: 1 1 200px; max-width: 360px;"
              placeholder="speed, onboarding"
              @keyup.enter="saveTags(r)"
            />
            <button class="k-btn k-btn--primary" type="button" :disabled="savingTags" @click="saveTags(r)">Save</button>
            <button class="k-btn k-btn--ghost" type="button" :disabled="savingTags" @click="editingId = null">Cancel</button>
          </div>

          <div v-else class="sv-tag-editor">
            <button
              v-for="tag in r.tags"
              :key="tag"
              type="button"
              class="sv-pill is-btn"
              :class="{ 'is-accent': filterTag === tag }"
              @click="toggleTagFilter(tag)"
            >
              {{ tag }}
            </button>
            <button class="k-btn k-btn--text" type="button" @click="startEditTags(r)">
              <Tag :size="13" />
              <span>{{ r.tags.length ? 'Edit tags' : 'Add tags' }}</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  </template>
</template>
