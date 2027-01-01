<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import {
  Activity,
  AlertCircle,
  BarChart3,
  MessageSquareText,
  Plus,
  RefreshCw,
  Search,
  Sparkles,
  ThumbsUp,
  TrendingUp,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  NAME_PATTERN,
  formatScore,
  newSurveyObject,
  parseTags,
  pctOf,
  pluralize,
  scoreTone,
  slugify,
  type OverviewData,
  type Survey,
  type SurveyState,
  type SurveyType,
} from '../addon'
import { errorMessage, type SurveysAPI } from '../api'
import type { SurveysContext } from '../context'
import { seedDemoWorkspace } from '../seed'

const props = defineProps<{
  api: SurveysAPI
  ctx: SurveysContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const loading = ref(true)
const seeding = ref(false)
const error = ref('')
const overview = ref<OverviewData | null>(null)
const surveys = ref<Survey[]>([])

const search = ref('')
const typeFilter = ref('all')
const stateFilter = ref('all')

const createOpen = ref(false)
const creating = ref(false)
const createError = ref('')
const formTitle = ref('')
const formName = ref('')
const formNameDirty = ref(false)
const formType = ref<SurveyType>('nps')
const formPrompt = ref('')
const formFollowUp = ref('')
const formSegmentLabel = ref('Account Tier')
const formOwner = ref('')
const formTags = ref('')
const formAllowAnonymous = ref(true)

const typeOptions: FormSelectOption[] = [
  { value: 'all', label: 'All types' },
  { value: 'nps', label: 'NPS (0–10)' },
  { value: 'csat', label: 'CSAT (1–5)' },
  { value: 'ces', label: 'CES (1–7)' },
]

const createTypeOptions: FormSelectOption[] = [
  { value: 'nps', label: 'NPS — Net Promoter Score (0–10)' },
  { value: 'csat', label: 'CSAT — Customer Satisfaction (1–5)' },
  { value: 'ces', label: 'CES — Customer Effort Score (1–7)' },
]

const stateOptions: FormSelectOption[] = [
  { value: 'all', label: 'All states' },
  { value: 'live', label: 'Live' },
  { value: 'draft', label: 'Draft' },
  { value: 'closed', label: 'Closed' },
]

interface RowItem {
  name: string
  title: string
  prompt: string
  type: SurveyType
  state: SurveyState
  score: number
  responseCount: number
  promotersCount: number
  passivesCount: number
  detractorsCount: number
  owner: string
}

const rows = computed<RowItem[]>(() => {
  const byName = new Map((overview.value?.surveys ?? []).map(s => [s.name, s]))
  return surveys.value
    .map(s => {
      const ov = byName.get(s.metadata.name)
      return {
        name: s.metadata.name,
        title: s.spec?.title || s.metadata.name,
        prompt: s.spec?.prompt || '',
        type: (s.spec?.type ?? ov?.type ?? 'nps') as SurveyType,
        state: (s.spec?.state ?? ov?.state ?? 'draft') as SurveyState,
        score: ov?.score ?? s.status?.score ?? 0,
        responseCount: ov?.responseCount ?? s.status?.responseCount ?? 0,
        promotersCount: ov?.promotersCount ?? s.status?.promotersCount ?? 0,
        passivesCount: ov?.passivesCount ?? s.status?.passivesCount ?? 0,
        detractorsCount: ov?.detractorsCount ?? s.status?.detractorsCount ?? 0,
        owner: s.spec?.owner || '',
      }
    })
    .filter(r => {
      if (typeFilter.value !== 'all' && r.type !== typeFilter.value) return false
      if (stateFilter.value !== 'all' && r.state !== stateFilter.value) return false
      const q = search.value.trim().toLowerCase()
      if (!q) return true
      return r.title.toLowerCase().includes(q) || r.name.toLowerCase().includes(q) || r.prompt.toLowerCase().includes(q) || r.owner.toLowerCase().includes(q)
    })
    .sort((a, b) => a.title.localeCompare(b.title))
})

const headlineNpsDisplay = computed(() => {
  if (!overview.value?.hasNps) return '—'
  return formatScore('nps', overview.value.headlineNps, 1)
})

const headlineNpsTone = computed(() => {
  if (!overview.value?.hasNps) return 'muted'
  return scoreTone('nps', overview.value.headlineNps, 1)
})

const avgCsatDisplay = computed(() => {
  if (!overview.value?.hasCsat) return '—'
  return formatScore('csat', overview.value.avgCsat, 1)
})

const avgCsatTone = computed(() => {
  if (!overview.value?.hasCsat) return 'muted'
  return scoreTone('csat', overview.value.avgCsat, 1)
})

function statePillClass(state: SurveyState): string {
  if (state === 'live') return 'is-good'
  if (state === 'closed') return 'is-warn'
  return ''
}

function toneClass(tone: 'good' | 'warn' | 'bad' | 'muted'): string {
  if (tone === 'good') return 'is-good'
  if (tone === 'warn') return 'is-warn'
  if (tone === 'bad') return 'is-bad'
  return ''
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const [ov, list] = await Promise.all([props.api.overview(), props.api.listSurveys()])
    overview.value = ov
    surveys.value = list
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function openCreate(): void {
  formTitle.value = ''
  formName.value = ''
  formNameDirty.value = false
  formType.value = 'nps'
  formPrompt.value = 'How likely are you to recommend our product to a colleague?'
  formFollowUp.value = 'What is the main reason for your score?'
  formSegmentLabel.value = 'Account Tier'
  formOwner.value = ''
  formTags.value = ''
  formAllowAnonymous.value = true
  createError.value = ''
  createOpen.value = true
}

function onTitleInput(value: string): void {
  formTitle.value = value
  if (!formNameDirty.value) {
    formName.value = slugify(value)
  }
}

function onTypeChange(value: string): void {
  formType.value = value as SurveyType
  if (value === 'nps') {
    formPrompt.value = 'How likely are you to recommend our product to a colleague?'
  } else if (value === 'csat') {
    formPrompt.value = 'How satisfied were you with your recent experience?'
  } else if (value === 'ces') {
    formPrompt.value = 'How easy was it to complete your task today?'
  }
}

async function submitCreate(): Promise<void> {
  createError.value = ''
  const name = formName.value.trim()
  const title = formTitle.value.trim()
  const prompt = formPrompt.value.trim()
  if (!title) {
    createError.value = 'Title is required.'
    return
  }
  if (!NAME_PATTERN.test(name)) {
    createError.value = 'Name must be lowercase letters, digits, and single hyphens.'
    return
  }
  if (!prompt) {
    createError.value = 'Primary prompt is required.'
    return
  }

  creating.value = true
  try {
    const obj = newSurveyObject({
      name,
      title,
      prompt,
      type: formType.value,
      segmentLabel: formSegmentLabel.value,
      owner: formOwner.value,
      followUpPrompt: formFollowUp.value,
      allowAnonymous: formAllowAnonymous.value,
      tags: parseTags(formTags.value),
    })
    await props.api.createSurvey(obj)
    createOpen.value = false
    toast('ok', `Created survey "${title}".`)
    props.go(`surveys/${encodeURIComponent(name)}`)
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    creating.value = false
  }
}

async function handleSeed(): Promise<void> {
  seeding.value = true
  error.value = ''
  try {
    await seedDemoWorkspace(props.api)
    toast('ok', 'Demo workspace seeded with 3 surveys, 2 campaigns, and 18 responses.')
    await load()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    seeding.value = false
  }
}

onMounted(load)
</script>

<template>
  <div class="sv-card-header">
    <div>
      <h1 class="k-resource-page__title" style="margin: 0; font-size: 20px;">Surveys</h1>
      <p class="sv-card-subtitle">Measure NPS, CSAT, and CES with exact scores, segment rollups, and verbatim feedback.</p>
    </div>
    <div class="sv-header-actions">
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading || seeding" @click="load">
        <RefreshCw :size="14" />
        <span>Refresh</span>
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="handleSeed">
        <Sparkles :size="14" />
        <span>{{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}</span>
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openCreate">
        <Plus :size="14" />
        <span>New Survey</span>
      </button>
    </div>
  </div>

  <div v-if="error" class="sv-notice is-error">
    <AlertCircle :size="15" />
    <span>{{ error }}</span>
  </div>

  <div class="sv-kpi-grid">
    <div class="sv-kpi-card">
      <div class="sv-kpi-head">
        <span class="k-eyebrow">Headline NPS</span>
        <TrendingUp :size="15" class="sv-kpi-icon" />
      </div>
      <div class="sv-kpi-value" :class="toneClass(headlineNpsTone)">{{ headlineNpsDisplay }}</div>
      <div class="sv-kpi-sub">Scale -100 to +100 across NPS surveys</div>
    </div>

    <div class="sv-kpi-card">
      <div class="sv-kpi-head">
        <span class="k-eyebrow">Live Surveys</span>
        <Activity :size="15" class="sv-kpi-icon" />
      </div>
      <div class="sv-kpi-value">{{ overview?.liveSurveys ?? 0 }}</div>
      <div class="sv-kpi-sub">{{ pluralize(overview?.totalSurveys ?? surveys.length, 'survey') }} total</div>
    </div>

    <div class="sv-kpi-card">
      <div class="sv-kpi-head">
        <span class="k-eyebrow">Total Responses</span>
        <MessageSquareText :size="15" class="sv-kpi-icon" />
      </div>
      <div class="sv-kpi-value">{{ overview?.totalResponses ?? 0 }}</div>
      <div class="sv-kpi-sub">
        {{ overview?.promotersCount ?? 0 }} prom · {{ overview?.passivesCount ?? 0 }} pass · {{ overview?.detractorsCount ?? 0 }} det
      </div>
    </div>

    <div class="sv-kpi-card">
      <div class="sv-kpi-head">
        <span class="k-eyebrow">Avg CSAT</span>
        <ThumbsUp :size="15" class="sv-kpi-icon" />
      </div>
      <div class="sv-kpi-value" :class="toneClass(avgCsatTone)">{{ avgCsatDisplay }}</div>
      <div class="sv-kpi-sub">Share of positive ratings (4–5 / 5)</div>
    </div>
  </div>

  <div class="sv-card">
    <div class="sv-card-header">
      <h2 class="sv-card-title">
        <BarChart3 :size="15" />
        <span>All Surveys ({{ rows.length }})</span>
      </h2>
      <span class="sv-card-subtitle">{{ pluralize(overview?.activeCampaigns ?? 0, 'active campaign') }}</span>
    </div>

    <div class="sv-filter-bar">
      <div class="sv-search">
        <Search :size="14" class="sv-search-icon" />
        <input
          v-model="search"
          class="k-input"
          type="search"
          placeholder="Search surveys by title, prompt, or owner…"
        />
      </div>
      <div class="sv-select-wrap">
        <FormSelect v-model="typeFilter" :options="typeOptions" aria-label="Filter by type" size="sm" />
      </div>
      <div class="sv-select-wrap">
        <FormSelect v-model="stateFilter" :options="stateOptions" aria-label="Filter by state" size="sm" />
      </div>
    </div>

    <div v-if="loading && !surveys.length" class="sv-empty">
      <p class="sv-empty-text">Loading surveys…</p>
    </div>

    <div v-else-if="!surveys.length" class="sv-empty">
      <BarChart3 :size="28" class="sv-empty-icon" />
      <h3 class="sv-empty-title">No surveys in this workspace yet</h3>
      <p class="sv-empty-text">
        Create your first NPS, CSAT, or CES instrument, or load a demo workspace with 3 surveys, 2 campaigns, and 18 sample responses.
      </p>
      <div class="sv-header-actions">
        <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="handleSeed">
          <Sparkles :size="14" />
          <span>{{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}</span>
        </button>
        <button class="k-btn k-btn--primary" type="button" @click="openCreate">
          <Plus :size="14" />
          <span>New Survey</span>
        </button>
      </div>
    </div>

    <div v-else-if="!rows.length" class="sv-empty">
      <p class="sv-empty-text">No surveys match your current filters.</p>
    </div>

    <div v-else class="sv-table-wrap">
      <table class="k-table">
        <thead>
          <tr>
            <th style="width: 34%;">Survey</th>
            <th style="width: 10%;">Type</th>
            <th style="width: 11%;">State</th>
            <th class="sv-num" style="width: 11%;">Score</th>
            <th class="sv-num" style="width: 12%;">Responses</th>
            <th style="width: 22%;">Sentiment Breakdown</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="row in rows" :key="row.name">
            <td>
              <a
                :href="href(`surveys/${encodeURIComponent(row.name)}`)"
                class="sv-cell-title"
                @click="go(`surveys/${encodeURIComponent(row.name)}`, $event)"
              >
                {{ row.title }}
              </a>
              <span class="sv-cell-sub">{{ row.prompt || row.name }}</span>
            </td>
            <td>
              <span class="sv-pill is-accent">{{ row.type.toUpperCase() }}</span>
            </td>
            <td>
              <span class="sv-pill" :class="statePillClass(row.state)">{{ row.state }}</span>
            </td>
            <td class="sv-num">
              <span class="sv-score-badge" :class="toneClass(scoreTone(row.type, row.score, row.responseCount))">
                {{ formatScore(row.type, row.score, row.responseCount) }}
              </span>
            </td>
            <td class="sv-num">{{ row.responseCount }}</td>
            <td>
              <div class="sv-mini-bar" :title="`${row.promotersCount} positive, ${row.passivesCount} neutral, ${row.detractorsCount} negative`">
                <div class="sv-seg-promoter" :style="{ width: `${pctOf(row.promotersCount, row.responseCount)}%` }" />
                <div class="sv-seg-passive" :style="{ width: `${pctOf(row.passivesCount, row.responseCount)}%` }" />
                <div class="sv-seg-detractor" :style="{ width: `${pctOf(row.detractorsCount, row.responseCount)}%` }" />
              </div>
              <span class="sv-cell-sub">
                {{ row.responseCount ? `${pctOf(row.promotersCount, row.responseCount)}% · ${pctOf(row.passivesCount, row.responseCount)}% · ${pctOf(row.detractorsCount, row.responseCount)}%` : 'No responses yet' }}
              </span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>

  <ModalDialog
    v-model:open="createOpen"
    title="New Survey"
    description="Create a draft NPS, CSAT, or CES survey. Launch it when ready to start collecting responses."
    size="md"
    :teleport-to="false"
    :busy="creating"
  >
    <form class="sv-form-grid" @submit.prevent="submitCreate">
      <div class="sv-field is-full">
        <label class="sv-field-label" for="sv-title">Title</label>
        <input
          id="sv-title"
          class="k-input"
          type="text"
          :value="formTitle"
          placeholder="Q4 Product NPS Pulse"
          @input="onTitleInput(($event.target as HTMLInputElement).value)"
        />
      </div>

      <div class="sv-field">
        <label class="sv-field-label" for="sv-name">Resource name</label>
        <input
          id="sv-name"
          v-model="formName"
          class="k-input"
          type="text"
          placeholder="q4-product-nps"
          @input="formNameDirty = true"
        />
      </div>

      <div class="sv-field">
        <label class="sv-field-label">Methodology</label>
        <FormSelect :model-value="formType" :options="createTypeOptions" @update:model-value="onTypeChange" />
      </div>

      <div class="sv-field is-full">
        <label class="sv-field-label" for="sv-prompt">Primary question</label>
        <textarea id="sv-prompt" v-model="formPrompt" class="k-input" rows="2" />
      </div>

      <div class="sv-field is-full">
        <label class="sv-field-label" for="sv-followup">Follow-up verbatim prompt</label>
        <input id="sv-followup" v-model="formFollowUp" class="k-input" type="text" placeholder="What is the main reason for your score?" />
      </div>

      <div class="sv-field">
        <label class="sv-field-label" for="sv-segment">Segment label</label>
        <input id="sv-segment" v-model="formSegmentLabel" class="k-input" type="text" placeholder="Account Tier" />
      </div>

      <div class="sv-field">
        <label class="sv-field-label" for="sv-owner">Owner</label>
        <input id="sv-owner" v-model="formOwner" class="k-input" type="text" placeholder="product-team" />
      </div>

      <div class="sv-field is-full">
        <label class="sv-field-label" for="sv-tags">Tags (comma-separated)</label>
        <input id="sv-tags" v-model="formTags" class="k-input" type="text" placeholder="quarterly, executive" />
      </div>

      <div class="sv-field is-full">
        <label style="display: inline-flex; align-items: center; gap: 8px; font-size: 13px; color: var(--color-text-secondary, #565975);">
          <input v-model="formAllowAnonymous" type="checkbox" />
          <span>Allow anonymous responses</span>
        </label>
      </div>

      <div v-if="createError" class="sv-field is-full">
        <span class="sv-field-error">{{ createError }}</span>
      </div>

      <div class="sv-field is-full" style="flex-direction: row; justify-content: flex-end; gap: 8px; margin-top: 4px;">
        <button class="k-btn k-btn--ghost" type="button" :disabled="creating" @click="createOpen = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="creating">
          {{ creating ? 'Creating…' : 'Create Survey' }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
