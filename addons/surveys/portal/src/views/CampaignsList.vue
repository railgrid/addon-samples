<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  Edit3,
  Megaphone,
  Plus,
  RefreshCw,
  Trash2,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  NAME_PATTERN,
  formatScore,
  newCampaignObject,
  pluralize,
  scoreTone,
  slugify,
  type Campaign,
  type CampaignChannel,
  type CampaignState,
  type Survey,
  type SurveyType,
} from '../addon'
import { errorMessage, type SurveysAPI } from '../api'
import type { SurveysContext } from '../context'

const props = defineProps<{
  api: SurveysAPI
  ctx: SurveysContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const loading = ref(true)
const error = ref('')
const campaigns = ref<Campaign[]>([])
const surveys = ref<Survey[]>([])

const modalOpen = ref(false)
const saving = ref(false)
const formError = ref('')
const editingCampaign = ref<Campaign | null>(null)

const formDisplayName = ref('')
const formName = ref('')
const formNameDirty = ref(false)
const formDescription = ref('')
const formSurveyRef = ref('')
const formChannel = ref<CampaignChannel>('in-app')
const formAudience = ref('')
const formState = ref<CampaignState>('active')
const formTarget = ref('25')

const channelOptions: FormSelectOption[] = [
  { value: 'in-app', label: 'In-app prompt' },
  { value: 'console', label: 'Console' },
  { value: 'email-digest', label: 'Email digest' },
  { value: 'mcp', label: 'MCP / Assistant' },
]

const stateOptions: FormSelectOption[] = [
  { value: 'draft', label: 'Draft' },
  { value: 'active', label: 'Active' },
  { value: 'paused', label: 'Paused' },
  { value: 'completed', label: 'Completed' },
]

const surveyMap = computed(() => new Map(surveys.value.map(s => [s.metadata.name, s])))

const surveyOptions = computed<FormSelectOption[]>(() =>
  surveys.value.map(s => ({
    value: s.metadata.name,
    label: `${s.spec?.title || s.metadata.name} (${(s.spec?.type ?? 'nps').toUpperCase()})`,
  })),
)

const activeCount = computed(() => campaigns.value.filter(c => c.spec?.state === 'active').length)
const totalAttributed = computed(() => campaigns.value.reduce((sum, c) => sum + (c.status?.responseCount ?? 0), 0))

function surveyTypeFor(refName: string | undefined): SurveyType {
  if (!refName) return 'nps'
  return (surveyMap.value.get(refName)?.spec?.type ?? 'nps') as SurveyType
}

function statePillClass(state: CampaignState | undefined): string {
  if (state === 'active') return 'is-good'
  if (state === 'paused') return 'is-warn'
  if (state === 'completed') return 'is-accent'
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
    const [campList, surveyList] = await Promise.all([props.api.listCampaigns(), props.api.listSurveys()])
    campaigns.value = campList.sort((a, b) => (a.spec?.displayName || a.metadata.name).localeCompare(b.spec?.displayName || b.metadata.name))
    surveys.value = surveyList
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function openCreate(): void {
  editingCampaign.value = null
  formDisplayName.value = ''
  formName.value = ''
  formNameDirty.value = false
  formDescription.value = ''
  formSurveyRef.value = surveys.value[0]?.metadata.name ?? ''
  formChannel.value = 'in-app'
  formAudience.value = 'Active workspace members'
  formState.value = 'active'
  formTarget.value = '25'
  formError.value = ''
  modalOpen.value = true
}

function openEdit(c: Campaign): void {
  editingCampaign.value = c
  formDisplayName.value = c.spec?.displayName || c.metadata.name
  formName.value = c.metadata.name
  formNameDirty.value = true
  formDescription.value = c.spec?.description || ''
  formSurveyRef.value = c.spec?.surveyRef || ''
  formChannel.value = (c.spec?.channel ?? 'console') as CampaignChannel
  formAudience.value = c.spec?.audience || ''
  formState.value = (c.spec?.state ?? 'draft') as CampaignState
  formTarget.value = String(c.spec?.targetResponses ?? 0)
  formError.value = ''
  modalOpen.value = true
}

function onDisplayNameInput(value: string): void {
  formDisplayName.value = value
  if (!editingCampaign.value && !formNameDirty.value) {
    formName.value = slugify(value)
  }
}

async function submitForm(): Promise<void> {
  formError.value = ''
  const displayName = formDisplayName.value.trim()
  const name = formName.value.trim()
  const surveyRef = formSurveyRef.value.trim()
  const target = Number.parseInt(formTarget.value, 10)
  if (!displayName) {
    formError.value = 'Display name is required.'
    return
  }
  if (!editingCampaign.value && !NAME_PATTERN.test(name)) {
    formError.value = 'Name must be lowercase letters, digits, and single hyphens.'
    return
  }
  if (!surveyRef) {
    formError.value = 'Select a target survey.'
    return
  }
  if (Number.isNaN(target) || target < 0) {
    formError.value = 'Target responses must be 0 or greater.'
    return
  }

  saving.value = true
  try {
    if (editingCampaign.value) {
      const updated: Campaign = {
        ...editingCampaign.value,
        spec: {
          ...editingCampaign.value.spec,
          displayName,
          description: formDescription.value.trim() || undefined,
          surveyRef,
          channel: formChannel.value,
          audience: formAudience.value.trim() || undefined,
          state: formState.value,
          targetResponses: target,
        },
      }
      await props.api.updateCampaign(updated)
      toast('ok', 'Campaign updated.')
    } else {
      const created = newCampaignObject({
        name,
        displayName,
        description: formDescription.value,
        surveyRef,
        channel: formChannel.value,
        audience: formAudience.value,
        state: formState.value,
        targetResponses: target,
      })
      await props.api.createCampaign(created)
      toast('ok', 'Campaign created.')
    }
    modalOpen.value = false
    await load()
  } catch (err) {
    formError.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}

async function removeCampaign(c: Campaign): Promise<void> {
  const ok = await confirmDialog({
    title: 'Delete campaign?',
    message: `Delete campaign "${c.spec?.displayName || c.metadata.name}"? Recorded survey responses will remain intact.`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteCampaign(c.metadata.name, c.metadata.uid)
    toast('ok', 'Campaign deleted.')
    await load()
  } catch (err) {
    error.value = errorMessage(err)
  }
}

onMounted(load)
</script>

<template>
  <div class="sv-card-header">
    <div>
      <h1 class="k-resource-page__title" style="margin: 0; font-size: 20px;">Campaigns</h1>
      <p class="sv-card-subtitle">Track survey distribution channels, audiences, and response targets.</p>
    </div>
    <div class="sv-header-actions">
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading" @click="load">
        <RefreshCw :size="14" />
        <span>Refresh</span>
      </button>
      <button class="k-btn k-btn--primary" type="button" :disabled="!surveys.length" @click="openCreate">
        <Plus :size="14" />
        <span>New Campaign</span>
      </button>
    </div>
  </div>

  <div v-if="error" class="sv-notice is-error">
    <AlertCircle :size="15" />
    <span>{{ error }}</span>
  </div>

  <div class="sv-kpi-grid" style="grid-template-columns: repeat(3, minmax(0, 1fr));">
    <div class="sv-kpi-card">
      <span class="k-eyebrow">Total Campaigns</span>
      <div class="sv-kpi-value">{{ campaigns.length }}</div>
      <div class="sv-kpi-sub">{{ pluralize(activeCount, 'active campaign') }}</div>
    </div>
    <div class="sv-kpi-card">
      <span class="k-eyebrow">Attributed Responses</span>
      <div class="sv-kpi-value">{{ totalAttributed }}</div>
      <div class="sv-kpi-sub">Matched by campaign ref</div>
    </div>
    <div class="sv-kpi-card">
      <span class="k-eyebrow">Linked Surveys</span>
      <div class="sv-kpi-value">{{ surveys.length }}</div>
      <div class="sv-kpi-sub">Available targets in workspace</div>
    </div>
  </div>

  <div class="sv-card">
    <div class="sv-card-header">
      <h2 class="sv-card-title">
        <Megaphone :size="15" />
        <span>Distribution Campaigns ({{ campaigns.length }})</span>
      </h2>
    </div>

    <div v-if="loading && !campaigns.length" class="sv-empty">
      <p class="sv-empty-text">Loading campaigns…</p>
    </div>

    <div v-else-if="!campaigns.length" class="sv-empty">
      <Megaphone :size="28" class="sv-empty-icon" />
      <h3 class="sv-empty-title">No campaigns yet</h3>
      <p class="sv-empty-text">
        {{ surveys.length ? 'Create a campaign to organize distribution across console, in-app, email digest, or MCP channels.' : 'Create a survey first, then launch campaigns targeting it.' }}
      </p>
      <button v-if="surveys.length" class="k-btn k-btn--primary" type="button" @click="openCreate">
        <Plus :size="14" />
        <span>New Campaign</span>
      </button>
    </div>

    <div v-else class="sv-table-wrap">
      <table class="k-table">
        <thead>
          <tr>
            <th style="width: 28%;">Campaign</th>
            <th style="width: 14%;">Channel</th>
            <th style="width: 11%;">State</th>
            <th style="width: 22%;">Target Progress</th>
            <th class="sv-num" style="width: 11%;">Score</th>
            <th class="sv-num" style="width: 14%;">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="c in campaigns" :key="c.metadata.name">
            <td>
              <a
                v-if="c.spec?.surveyRef"
                :href="href(`surveys/${encodeURIComponent(c.spec.surveyRef)}`)"
                class="sv-cell-title"
                @click="go(`surveys/${encodeURIComponent(c.spec.surveyRef)}`, $event)"
              >
                {{ c.spec?.displayName || c.metadata.name }}
              </a>
              <span v-else class="sv-cell-title">{{ c.spec?.displayName || c.metadata.name }}</span>
              <span class="sv-cell-sub">
                {{ c.spec?.surveyRef }} {{ c.spec?.audience ? `· ${c.spec.audience}` : '' }}
              </span>
            </td>
            <td>
              <span class="sv-pill is-accent">{{ c.spec?.channel || 'console' }}</span>
            </td>
            <td>
              <span class="sv-pill" :class="statePillClass(c.spec?.state)">{{ c.spec?.state || 'draft' }}</span>
            </td>
            <td>
              <div class="sv-progress-track">
                <div class="sv-progress-fill" :style="{ width: `${Math.min(100, c.status?.completionPct ?? 0)}%` }" />
              </div>
              <span class="sv-cell-sub">
                {{ c.status?.responseCount ?? 0 }} / {{ c.spec?.targetResponses ?? 0 }} ({{ c.status?.completionPct ?? 0 }}%)
              </span>
            </td>
            <td class="sv-num">
              <span
                class="sv-score-badge"
                :class="toneClass(scoreTone(surveyTypeFor(c.spec?.surveyRef), c.status?.score, c.status?.responseCount))"
              >
                {{ formatScore(surveyTypeFor(c.spec?.surveyRef), c.status?.score, c.status?.responseCount) }}
              </span>
            </td>
            <td class="sv-num">
              <div class="sv-row-actions">
                <button class="k-btn k-btn--ghost" type="button" title="Edit campaign" @click="openEdit(c)">
                  <Edit3 :size="13" />
                </button>
                <button class="k-btn k-btn--danger" type="button" title="Delete campaign" @click="removeCampaign(c)">
                  <Trash2 :size="13" />
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>

  <ModalDialog
    v-model:open="modalOpen"
    :title="editingCampaign ? 'Edit Campaign' : 'New Campaign'"
    description="Connect a distribution channel and target response count to a workspace survey."
    size="md"
    :teleport-to="false"
    :busy="saving"
  >
    <form class="sv-form-grid" @submit.prevent="submitForm">
      <div class="sv-field is-full">
        <label class="sv-field-label" for="cp-title">Display name</label>
        <input
          id="cp-title"
          class="k-input"
          type="text"
          :value="formDisplayName"
          placeholder="In-App Q4 NPS Banner"
          @input="onDisplayNameInput(($event.target as HTMLInputElement).value)"
        />
      </div>

      <div class="sv-field">
        <label class="sv-field-label" for="cp-name">Resource name</label>
        <input
          id="cp-name"
          v-model="formName"
          class="k-input"
          type="text"
          :disabled="!!editingCampaign"
          placeholder="inapp-q4-nps"
          @input="formNameDirty = true"
        />
      </div>

      <div class="sv-field">
        <label class="sv-field-label">Target survey</label>
        <FormSelect v-model="formSurveyRef" :options="surveyOptions" />
      </div>

      <div class="sv-field">
        <label class="sv-field-label">Channel</label>
        <FormSelect v-model="formChannel" :options="channelOptions" />
      </div>

      <div class="sv-field">
        <label class="sv-field-label">State</label>
        <FormSelect v-model="formState" :options="stateOptions" />
      </div>

      <div class="sv-field">
        <label class="sv-field-label" for="cp-audience">Audience</label>
        <input id="cp-audience" v-model="formAudience" class="k-input" type="text" placeholder="All active admins" />
      </div>

      <div class="sv-field">
        <label class="sv-field-label" for="cp-target">Target responses</label>
        <input id="cp-target" v-model="formTarget" class="k-input" type="number" min="0" max="1000000" />
      </div>

      <div class="sv-field is-full">
        <label class="sv-field-label" for="cp-desc">Description (optional)</label>
        <textarea id="cp-desc" v-model="formDescription" class="k-input" rows="2" placeholder="Cadence and goals for this campaign…" />
      </div>

      <div v-if="formError" class="sv-field is-full">
        <span class="sv-field-error">{{ formError }}</span>
      </div>

      <div class="sv-field is-full" style="flex-direction: row; justify-content: flex-end; gap: 8px; margin-top: 4px;">
        <button class="k-btn k-btn--ghost" type="button" :disabled="saving" @click="modalOpen = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="saving">
          {{ saving ? 'Saving…' : editingCampaign ? 'Save Changes' : 'Create Campaign' }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
