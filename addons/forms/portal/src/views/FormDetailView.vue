<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  ArrowDown,
  ArrowUp,
  BarChart3,
  CheckCircle2,
  Download,
  FileText,
  Inbox,
  MessageSquare,
  Plus,
  Send,
  Settings2,
  Trash2,
} from 'lucide-vue-next'
import { computed, reactive, ref, watch } from 'vue'
import {
  FIELD_KEY_PATTERN,
  FIELD_TYPE_OPTIONS,
  effectiveStatus,
  formBadgeTone,
  formatDuration,
  isFieldVisible,
  statusLabel,
  stringifyAnswer,
  type FieldType,
  type Form,
  type FormAnalytics,
  type FormField,
  type FormSubmission,
} from '../addon'
import { errorMessage, type FormsAPI } from '../api'
import { canAskAssistant, type AssistantEvent, type FormsContext } from '../context'

type Tab = 'fill' | 'submissions' | 'analytics' | 'schema'

const props = defineProps<{
  api: FormsAPI
  ctx: FormsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const activeTab = ref<Tab>('fill')
const form = ref<Form | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const actionBusy = ref(false)

const submissions = ref<FormSubmission[]>([])
const subsLoading = ref(false)
const subsError = ref<string | null>(null)
const subSearch = ref('')
const selectedSub = ref<FormSubmission | null>(null)

const analytics = ref<FormAnalytics | null>(null)
const analyticsLoading = ref(false)
const analyticsError = ref<string | null>(null)
const exporting = ref(false)

// Live form runner state
const answers = reactive<Record<string, unknown>>({})
const fieldErrors = reactive<Record<string, string>>({})
const submitting = ref(false)
const submitConfirmation = ref('')
const submitError = ref('')
const startedAt = ref(Date.now())

// Schema editor state
interface EditableField {
  key: string
  label: string
  type: FieldType
  required: boolean
  optionsText: string
  placeholder: string
  showIfField: string
  showIfEquals: string
}

const schemaDraft = reactive({
  title: '',
  description: '',
  category: '',
  allowAnonymous: false,
  confirmationMessage: '',
  tagsText: '',
  fields: [] as EditableField[],
})
const savingSchema = ref(false)
const schemaError = ref('')

const lifecycle = computed(() => effectiveStatus(form.value?.spec?.status))
const fields = computed(() => form.value?.spec?.fields ?? [])
const visibleFields = computed(() => fields.value.filter(f => isFieldVisible(f, fields.value, answers)))
const showAsk = computed(() => canAskAssistant(props.ctx))
const citedHere = computed(() => props.cited?.name === props.name)

function syncSchemaFromForm(f: Form) {
  schemaDraft.title = f.spec?.title ?? ''
  schemaDraft.description = f.spec?.description ?? ''
  schemaDraft.category = f.spec?.category ?? ''
  schemaDraft.allowAnonymous = !!f.spec?.allowAnonymous
  schemaDraft.confirmationMessage = f.spec?.confirmationMessage ?? ''
  schemaDraft.tagsText = (f.spec?.tags ?? []).join(', ')
  schemaDraft.fields = (f.spec?.fields ?? []).map(field => ({
    key: field.key,
    label: field.label,
    type: field.type,
    required: !!field.required,
    optionsText: (field.options ?? []).join(', '),
    placeholder: field.placeholder ?? '',
    showIfField: field.showIfField ?? '',
    showIfEquals: field.showIfEquals ?? '',
  }))
}

async function loadForm() {
  loading.value = true
  try {
    const f = await props.api.get(props.name)
    form.value = f
    syncSchemaFromForm(f)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `Form "${props.name}" was not found.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadSubmissions() {
  subsLoading.value = true
  try {
    const out = await props.api.submissions({ form: props.name, limit: 200 })
    submissions.value = out.submissions
    subsError.value = null
    if (selectedSub.value && !out.submissions.some(s => s.id === selectedSub.value?.id)) {
      selectedSub.value = null
    }
  } catch (e) {
    subsError.value = errorMessage(e)
  } finally {
    subsLoading.value = false
  }
}

async function loadAnalytics() {
  analyticsLoading.value = true
  try {
    analytics.value = await props.api.analytics({ form: props.name })
    analyticsError.value = null
  } catch (e) {
    analyticsError.value = errorMessage(e)
  } finally {
    analyticsLoading.value = false
  }
}

void loadForm()
void loadSubmissions()
void loadAnalytics()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchTarget(props.name)] }), loadForm)
watch(() => props.cited, event => { if (event?.name === props.name) void loadForm() })
watch(activeTab, tab => {
  if (tab === 'submissions') void loadSubmissions()
  if (tab === 'analytics') void loadAnalytics()
})

const filteredSubmissions = computed(() => {
  const q = subSearch.value.trim().toLowerCase()
  if (!q) return submissions.value
  return submissions.value.filter(s =>
    s.submittedBy.toLowerCase().includes(q) ||
    s.source.toLowerCase().includes(q) ||
    s.id.toLowerCase().includes(q) ||
    JSON.stringify(s.answers).toLowerCase().includes(q),
  )
})

function resetRunner() {
  for (const key of Object.keys(answers)) delete answers[key]
  for (const key of Object.keys(fieldErrors)) delete fieldErrors[key]
  submitConfirmation.value = ''
  submitError.value = ''
  startedAt.value = Date.now()
}

function selectOptions(field: FormField) {
  return (field.options ?? []).map(opt => ({ value: opt, label: opt }))
}

function validateClient(): boolean {
  for (const key of Object.keys(fieldErrors)) delete fieldErrors[key]
  let ok = true
  for (const f of visibleFields.value) {
    const val = answers[f.key]
    const empty = val === undefined || val === null || String(val).trim() === ''
    if (f.required && empty) {
      fieldErrors[f.key] = 'This field is required.'
      ok = false
      continue
    }
    if (empty) continue
    if (f.type === 'email' && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(String(val).trim())) {
      fieldErrors[f.key] = 'Enter a valid email address.'
      ok = false
    }
    if (f.type === 'number' && Number.isNaN(Number(val))) {
      fieldErrors[f.key] = 'Enter a valid number.'
      ok = false
    }
  }
  return ok
}

async function submitResponse() {
  submitError.value = ''
  if (lifecycle.value !== 'published') {
    submitError.value = 'Publish this form before accepting submissions.'
    return
  }
  if (!validateClient()) return

  const payloadAnswers: Record<string, unknown> = {}
  for (const f of visibleFields.value) {
    const val = answers[f.key]
    if (val === undefined || val === null || val === '') continue
    if (f.type === 'number') payloadAnswers[f.key] = Number(val)
    else payloadAnswers[f.key] = val
  }
  const durationSeconds = Math.max(1, Math.round((Date.now() - startedAt.value) / 1000))

  submitting.value = true
  try {
    const res = await props.api.submit(props.name, {
      answers: payloadAnswers,
      source: 'console',
      durationSeconds,
    })
    submitConfirmation.value = res.confirmationMessage
    toast('ok', 'Submission recorded.')
    await Promise.all([loadForm(), loadSubmissions(), loadAnalytics()])
  } catch (e) {
    submitError.value = errorMessage(e)
    toast('error', `Submit failed: ${errorMessage(e)}`)
  } finally {
    submitting.value = false
  }
}

async function removeSubmission(sub: FormSubmission) {
  const ok = await confirmDialog({
    title: 'Delete submission?',
    message: `Remove submission from ${sub.submittedBy} permanently.`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteSubmission(props.name, sub.id)
    toast('info', 'Submission deleted.')
    await Promise.all([loadForm(), loadSubmissions(), loadAnalytics()])
  } catch (e) {
    toast('error', `Could not delete submission: ${errorMessage(e)}`)
  }
}

async function exportCSV() {
  exporting.value = true
  try {
    const payload = await props.api.exportCSV({ form: props.name })
    const blob = new Blob([payload.csv], { type: 'text/csv;charset=utf-8;' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = payload.filename || `${props.name}-submissions.csv`
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    URL.revokeObjectURL(url)
    toast('ok', `Exported ${payload.count} row(s) to ${payload.filename}.`)
  } catch (e) {
    toast('error', `CSV export failed: ${errorMessage(e)}`)
  } finally {
    exporting.value = false
  }
}

async function setLifecycle(target: 'publish' | 'close') {
  actionBusy.value = true
  try {
    if (target === 'publish') {
      await props.api.publish(props.name)
      toast('ok', `Form "${props.name}" published.`)
    } else {
      await props.api.close(props.name)
      toast('info', `Form "${props.name}" closed.`)
    }
    await loadForm()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    actionBusy.value = false
  }
}

async function destroyForm() {
  const ok = await confirmDialog({
    title: `Delete form "${props.name}"?`,
    message: 'The form and every submission row in PostgreSQL will be deleted.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  actionBusy.value = true
  try {
    await props.api.remove(props.name, form.value?.metadata.uid)
    toast('info', `Form "${props.name}" deleted.`)
    props.go('forms', undefined, { replace: true })
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    actionBusy.value = false
  }
}

function addSchemaField() {
  const n = schemaDraft.fields.length + 1
  schemaDraft.fields.push({
    key: `field_${n}`,
    label: '',
    type: 'text',
    required: false,
    optionsText: '',
    placeholder: '',
    showIfField: '',
    showIfEquals: '',
  })
}

function moveSchemaField(idx: number, delta: number) {
  const next = idx + delta
  if (next < 0 || next >= schemaDraft.fields.length) return
  const [item] = schemaDraft.fields.splice(idx, 1)
  schemaDraft.fields.splice(next, 0, item)
}

function schemaParentOptions(currentKey: string) {
  return [
    { value: '', label: 'Always visible' },
    ...schemaDraft.fields
      .filter(f => f.key && f.key !== currentKey)
      .map(f => ({ value: f.key, label: `${f.label || f.key} (${f.key})` })),
  ]
}

async function saveSchema() {
  if (!form.value) return
  schemaError.value = ''
  if (!schemaDraft.title.trim()) {
    schemaError.value = 'Title is required.'
    return
  }
  const seen = new Set<string>()
  const compiled: FormField[] = []
  for (const f of schemaDraft.fields) {
    const key = f.key.trim()
    const label = f.label.trim()
    if (!FIELD_KEY_PATTERN.test(key)) {
      schemaError.value = `Field key "${key}" must start with a letter and use letters, digits, or underscores.`
      return
    }
    if (seen.has(key)) {
      schemaError.value = `Duplicate field key "${key}".`
      return
    }
    seen.add(key)
    if (!label) {
      schemaError.value = `Field "${key}" requires a label.`
      return
    }
    const options = f.type === 'select'
      ? f.optionsText.split(/[\n,]/).map(o => o.trim()).filter(Boolean)
      : undefined
    if (f.type === 'select' && (!options || options.length === 0)) {
      schemaError.value = `Select field "${key}" needs at least one option.`
      return
    }
    compiled.push({
      key,
      label,
      type: f.type,
      required: f.required,
      options,
      placeholder: f.placeholder.trim() || undefined,
      showIfField: f.showIfField || undefined,
      showIfEquals: f.showIfField ? f.showIfEquals.trim() : undefined,
    })
  }

  savingSchema.value = true
  try {
    const updated: Form = {
      ...form.value,
      spec: {
        ...form.value.spec,
        title: schemaDraft.title.trim(),
        description: schemaDraft.description.trim() || undefined,
        category: schemaDraft.category.trim() || undefined,
        allowAnonymous: schemaDraft.allowAnonymous,
        confirmationMessage: schemaDraft.confirmationMessage.trim() || undefined,
        tags: schemaDraft.tagsText.split(',').map(t => t.trim()).filter(Boolean),
        fields: compiled,
      },
    }
    form.value = await props.api.update(updated)
    syncSchemaFromForm(form.value)
    toast('ok', 'Form schema saved.')
    await loadAnalytics()
  } catch (e) {
    schemaError.value = errorMessage(e)
  } finally {
    savingSchema.value = false
  }
}

function askAssistant() {
  props.ctx.askAssistant?.(
    `Analyze submissions and response trends for the form "${props.name}" (${form.value?.spec?.title ?? ''}). Summarize key takeaways, rating averages, and any drop-offs across conditional fields.`,
  )
}

function answerSummary(sub: FormSubmission): string {
  const entries = Object.entries(sub.answers).slice(0, 3)
  if (entries.length === 0) return '—'
  return entries.map(([k, v]) => `${k}: ${stringifyAnswer(v)}`).join(' · ')
}
</script>

<template>
  <ResourceBackLink :href="href('forms') ?? ''" @back="go('forms', $event)">Forms</ResourceBackLink>
  <ResourcePage
    :title="form?.spec?.title ?? name"
    kind="Form"
    :subtitle="form?.spec?.description"
    :loaded="loaded && !!form"
    :loading="loading"
    :error="error"
    :stale="!!form && !!error"
    retryable
    @retry="loadForm"
  >
    <template v-if="form" #status>
      <StatusBadge :status="statusLabel(lifecycle)" :tone="formBadgeTone(lifecycle)" />
    </template>
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!form" @click="askAssistant">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button
        v-if="lifecycle !== 'published'"
        class="k-btn k-btn--primary"
        type="button"
        :disabled="actionBusy || !form"
        @click="setLifecycle('publish')"
      >
        Publish
      </button>
      <button
        v-else
        class="k-btn k-btn--ghost"
        type="button"
        :disabled="actionBusy || !form"
        @click="setLifecycle('close')"
      >
        Close
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="actionBusy || !form" @click="destroyForm">
        <Trash2 :size="14" aria-hidden="true" /> Delete
      </button>
    </template>

    <InlineNotification
      v-if="citedHere"
      tone="info"
      message="Opened from the assistant's reply. Showing current form state."
      dismissible
      @dismiss="emit('dismiss-cited')"
    />

    <!-- Tabs -->
    <div class="fm-tabs" role="tablist" aria-label="Form sections">
      <button
        class="fm-tab"
        :class="{ 'fm-tab--active': activeTab === 'fill' }"
        role="tab"
        type="button"
        :aria-selected="activeTab === 'fill'"
        @click="activeTab = 'fill'"
      >
        <FileText :size="14" aria-hidden="true" /> Fill / Preview
      </button>
      <button
        class="fm-tab"
        :class="{ 'fm-tab--active': activeTab === 'submissions' }"
        role="tab"
        type="button"
        :aria-selected="activeTab === 'submissions'"
        @click="activeTab = 'submissions'"
      >
        <Inbox :size="14" aria-hidden="true" /> Submissions
        <span class="fm-tab-count">{{ submissions.length }}</span>
      </button>
      <button
        class="fm-tab"
        :class="{ 'fm-tab--active': activeTab === 'analytics' }"
        role="tab"
        type="button"
        :aria-selected="activeTab === 'analytics'"
        @click="activeTab = 'analytics'"
      >
        <BarChart3 :size="14" aria-hidden="true" /> Analytics
      </button>
      <button
        class="fm-tab"
        :class="{ 'fm-tab--active': activeTab === 'schema' }"
        role="tab"
        type="button"
        :aria-selected="activeTab === 'schema'"
        @click="activeTab = 'schema'"
      >
        <Settings2 :size="14" aria-hidden="true" /> Schema
        <span class="fm-tab-count">{{ fields.length }}</span>
      </button>
    </div>

    <!-- TAB 1: Fill / Preview -->
    <section v-if="activeTab === 'fill' && form" class="fm-runner">
      <InlineNotification
        v-if="lifecycle !== 'published'"
        tone="warning"
        :message="`This form is currently ${lifecycle}. Preview conditional fields below, or publish it to accept submissions.`"
      />
      <InlineNotification v-if="submitError" tone="error" :message="submitError" dismissible @dismiss="submitError = ''" />

      <div v-if="submitConfirmation" class="fm-confirmation">
        <div style="display: flex; align-items: center; gap: 8px; color: var(--color-success, #067246); font-weight: 600;">
          <CheckCircle2 :size="18" aria-hidden="true" />
          Response recorded
        </div>
        <p style="margin: 0; font-size: 14px; color: var(--color-text-primary, #14152a);">{{ submitConfirmation }}</p>
        <div class="fm-actions-inline" style="margin-top: 6px;">
          <button class="k-btn k-btn--primary" type="button" @click="resetRunner">Submit another response</button>
          <button class="k-btn k-btn--ghost" type="button" @click="activeTab = 'analytics'">View analytics</button>
        </div>
      </div>

      <form v-else class="fm-runner" @submit.prevent="submitResponse">
        <div v-for="field in visibleFields" :key="field.key" class="fm-field-group">
          <label class="fm-field-label">
            <span>{{ field.label }}</span>
            <span v-if="field.required" class="fm-req" aria-label="required">*</span>
            <span v-if="field.showIfField" class="fm-tag fm-tag--accent">
              if {{ field.showIfField }} = {{ field.showIfEquals }}
            </span>
          </label>

          <input
            v-if="field.type === 'text' || field.type === 'email'"
            v-model="answers[field.key]"
            class="k-input"
            :type="field.type"
            :placeholder="field.placeholder"
          />

          <input
            v-else-if="field.type === 'number'"
            v-model="answers[field.key]"
            class="k-input"
            type="number"
            step="any"
            :placeholder="field.placeholder"
          />

          <textarea
            v-else-if="field.type === 'textarea'"
            class="k-input"
            rows="3"
            :value="String(answers[field.key] ?? '')"
            :placeholder="field.placeholder"
            @input="(e) => (answers[field.key] = (e.target as HTMLTextAreaElement).value)"
          />

          <FormSelect
            v-else-if="field.type === 'select'"
            :model-value="String(answers[field.key] ?? '')"
            :options="selectOptions(field)"
            :placeholder="field.placeholder || 'Select an option…'"
            :aria-label="field.label"
            @update:model-value="(v) => (answers[field.key] = v)"
          />

          <div v-else-if="field.type === 'boolean'" class="fm-bool-row">
            <button
              class="fm-choice-btn"
              :class="{ 'fm-choice-btn--active': answers[field.key] === true }"
              type="button"
              @click="answers[field.key] = true"
            >
              Yes
            </button>
            <button
              class="fm-choice-btn"
              :class="{ 'fm-choice-btn--active': answers[field.key] === false }"
              type="button"
              @click="answers[field.key] = false"
            >
              No
            </button>
          </div>

          <div v-else-if="field.type === 'rating'" class="fm-rating-row" role="group" :aria-label="field.label">
            <button
              v-for="score in [1, 2, 3, 4, 5]"
              :key="score"
              class="fm-rating-btn"
              :class="{ 'fm-rating-btn--active': answers[field.key] === score }"
              type="button"
              @click="answers[field.key] = score"
            >
              {{ score }}
            </button>
          </div>

          <span v-if="fieldErrors[field.key]" class="fm-field-error">{{ fieldErrors[field.key] }}</span>
        </div>

        <div class="fm-actions-inline">
          <button
            class="k-btn k-btn--primary"
            type="submit"
            :disabled="submitting || lifecycle !== 'published' || fields.length === 0"
          >
            <Send :size="14" aria-hidden="true" />
            {{ submitting ? 'Submitting…' : 'Submit response' }}
          </button>
          <button class="k-btn k-btn--ghost" type="button" @click="resetRunner">Clear answers</button>
        </div>
      </form>
    </section>

    <!-- TAB 2: Submissions -->
    <section v-else-if="activeTab === 'submissions'" style="display: flex; flex-direction: column; gap: 14px;">
      <div class="fm-toolbar">
        <input
          v-model="subSearch"
          class="k-input fm-search"
          type="search"
          placeholder="Search submitter, source, ID, or answer text…"
          aria-label="Search submissions"
        />
        <button class="k-btn k-btn--ghost" type="button" :disabled="exporting || submissions.length === 0" @click="exportCSV">
          <Download :size="14" aria-hidden="true" />
          {{ exporting ? 'Exporting…' : 'Export CSV' }}
        </button>
      </div>

      <InlineNotification v-if="subsError" tone="error" :message="subsError" dismissible @dismiss="subsError = ''" />

      <div v-if="subsLoading && submissions.length === 0" class="fm-empty">
        <p class="fm-empty-text">Loading submissions…</p>
      </div>
      <div v-else-if="filteredSubmissions.length === 0" class="fm-empty">
        <h3 class="fm-empty-title">No submissions yet</h3>
        <p class="fm-empty-text">Switch to Fill / Preview to submit a response, or use the MCP tool submit_form.</p>
      </div>
      <div v-else class="fm-split">
        <div class="fm-table-wrap">
          <table class="k-table">
            <thead>
              <tr>
                <th>Submitter</th>
                <th>Preview</th>
                <th>Source</th>
                <th>Duration</th>
                <th>Submitted</th>
                <th style="text-align: right;">Actions</th>
              </tr>
            </thead>
            <tbody>
              <tr
                v-for="sub in filteredSubmissions"
                :key="sub.id"
                :class="{ 'fm-row-selected': selectedSub?.id === sub.id }"
                style="cursor: pointer;"
                @click="selectedSub = sub"
              >
                <td style="font-weight: 500;">{{ sub.submittedBy }}</td>
                <td style="max-width: 280px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;">
                  {{ answerSummary(sub) }}
                </td>
                <td><span class="fm-tag">{{ sub.source }}</span></td>
                <td>{{ formatDuration(sub.durationSeconds) }}</td>
                <td><ResourceTimestamp :value="sub.submittedAt" label="Submitted" /></td>
                <td>
                  <div class="fm-row-actions">
                    <button
                      class="k-btn k-btn--danger"
                      type="button"
                      :aria-label="`Delete submission ${sub.id}`"
                      @click.stop="removeSubmission(sub)"
                    >
                      <Trash2 :size="13" aria-hidden="true" />
                    </button>
                  </div>
                </td>
              </tr>
            </tbody>
          </table>
        </div>

        <ResourceSectionCard
          v-if="selectedSub"
          title="Submission Detail"
          :description="selectedSub.id"
        >
          <dl class="fm-facts" style="margin-bottom: 12px;">
            <dt>Submitted by</dt><dd>{{ selectedSub.submittedBy }}</dd>
            <dt>Source</dt><dd>{{ selectedSub.source }}</dd>
            <dt>Duration</dt><dd>{{ formatDuration(selectedSub.durationSeconds) }}</dd>
            <dt>Timestamp</dt><dd><ResourceTimestamp :value="selectedSub.submittedAt" label="Submitted" /></dd>
          </dl>
          <span class="k-eyebrow" style="display: block; margin-bottom: 6px;">Answers (JSON)</span>
          <pre class="fm-json">{{ JSON.stringify(selectedSub.answers, null, 2) }}</pre>
        </ResourceSectionCard>
        <ResourceSectionCard v-else title="Inspector" description="Select a row to inspect formatted fields and raw JSON answers." />
      </div>
    </section>

    <!-- TAB 3: Analytics -->
    <section v-else-if="activeTab === 'analytics'" style="display: flex; flex-direction: column; gap: 16px;">
      <div style="display: flex; justify-content: space-between; align-items: center; gap: 12px;">
        <span class="k-eyebrow">Analytics Summary</span>
        <button class="k-btn k-btn--primary" type="button" :disabled="exporting || (analytics?.totalSubmissions ?? 0) === 0" @click="exportCSV">
          <Download :size="14" aria-hidden="true" />
          {{ exporting ? 'Exporting…' : 'Export CSV' }}
        </button>
      </div>

      <InlineNotification v-if="analyticsError" tone="error" :message="analyticsError" dismissible @dismiss="analyticsError = ''" />

      <div v-if="analyticsLoading && !analytics" class="fm-empty">
        <p class="fm-empty-text">Aggregating analytics…</p>
      </div>
      <template v-else-if="analytics">
        <div class="fm-kpi-grid">
          <div class="fm-kpi-card">
            <span class="k-eyebrow">Responses</span>
            <span class="k-kpi fm-kpi-value">{{ analytics.totalSubmissions }}</span>
            <span class="fm-kpi-sub">Total recorded</span>
          </div>
          <div class="fm-kpi-card">
            <span class="k-eyebrow">Completion Rate</span>
            <span class="k-kpi fm-kpi-value">{{ analytics.completionRate }}</span>
            <span class="fm-kpi-sub">Visible fields answered</span>
          </div>
          <div class="fm-kpi-card">
            <span class="k-eyebrow">Avg Duration</span>
            <span class="k-kpi fm-kpi-value">{{ formatDuration(analytics.avgDurationSeconds) }}</span>
            <span class="fm-kpi-sub">Time to complete</span>
          </div>
          <div class="fm-kpi-card">
            <span class="k-eyebrow">Last Response</span>
            <span class="k-kpi fm-kpi-value" style="font-size: 16px;">
              <ResourceTimestamp v-if="analytics.lastSubmissionAt" :value="analytics.lastSubmissionAt" label="Last response" />
              <span v-else>—</span>
            </span>
            <span class="fm-kpi-sub">Newest submission</span>
          </div>
        </div>

        <div class="fm-analytics-grid">
          <ResourceSectionCard
            v-for="fa in analytics.fields"
            :key="fa.key"
            :title="fa.label"
            :description="`${fa.type} · ${fa.answeredCount}/${fa.visibleCount} visible answered (${fa.responseRate}%)`"
          >
            <template v-if="fa.average !== undefined" #actions>
              <span class="fm-tag fm-tag--accent">
                Avg {{ fa.average }}<template v-if="fa.type === 'rating'"> / 5</template>
              </span>
            </template>

            <div v-if="fa.options && fa.options.length > 0" class="fm-bar-list">
              <div v-for="opt in fa.options" :key="opt.value" class="fm-bar-item">
                <div class="fm-bar-meta">
                  <span>{{ fa.type === 'rating' ? `${opt.value} ★` : opt.value }}</span>
                  <span>{{ opt.count }} ({{ opt.percent }}%)</span>
                </div>
                <div class="fm-bar-track">
                  <div class="fm-bar-fill" :style="{ width: `${opt.percent}%` }" />
                </div>
              </div>
            </div>

            <dl v-else-if="fa.type === 'number' && fa.average !== undefined" class="fm-facts">
              <dt>Average</dt><dd>{{ fa.average }}</dd>
              <dt>Minimum</dt><dd>{{ fa.min }}</dd>
              <dt>Maximum</dt><dd>{{ fa.max }}</dd>
            </dl>

            <ul v-else-if="fa.samples && fa.samples.length > 0" class="fm-sample-list">
              <li v-for="(sample, idx) in fa.samples" :key="idx" class="fm-sample-item">{{ sample }}</li>
            </ul>

            <p v-else style="margin: 0; font-size: 12px; color: var(--color-text-muted, #60637b);">No responses yet.</p>
          </ResourceSectionCard>
        </div>
      </template>
    </section>

    <!-- TAB 4: Schema -->
    <section v-else-if="activeTab === 'schema' && form" style="display: flex; flex-direction: column; gap: 16px;">
      <InlineNotification v-if="schemaError" tone="error" :message="schemaError" dismissible @dismiss="schemaError = ''" />

      <ResourceSectionCard title="Form Metadata" description="Update title, description, confirmation copy, and anonymous access.">
        <div class="fm-form-grid">
          <label class="fm-input-label">
            Title
            <input v-model="schemaDraft.title" class="k-input" type="text" />
          </label>
          <label class="fm-input-label">
            Category
            <input v-model="schemaDraft.category" class="k-input" type="text" />
          </label>
          <label class="fm-input-label fm-span-2">
            Description
            <textarea v-model="schemaDraft.description" class="k-input" rows="2" />
          </label>
          <label class="fm-input-label">
            Confirmation message
            <input v-model="schemaDraft.confirmationMessage" class="k-input" type="text" />
          </label>
          <label class="fm-input-label">
            Tags (comma-separated)
            <input v-model="schemaDraft.tagsText" class="k-input" type="text" />
          </label>
          <label class="fm-checkbox-row fm-span-2">
            <input v-model="schemaDraft.allowAnonymous" type="checkbox" />
            Allow anonymous submissions
          </label>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard title="Fields & Conditional Logic" description="Reorder fields, edit options, or configure showIfField rules.">
        <template #actions>
          <button class="k-btn k-btn--ghost" type="button" @click="addSchemaField">
            <Plus :size="14" aria-hidden="true" /> Add field
          </button>
        </template>

        <div style="display: flex; flex-direction: column; gap: 12px;">
          <div v-for="(field, idx) in schemaDraft.fields" :key="idx" class="fm-field-editor">
            <div class="fm-field-editor-head">
              <span class="fm-card-slug">#{{ idx + 1 }} · {{ field.key || 'new' }}</span>
              <div class="fm-actions-inline">
                <button class="k-btn k-btn--ghost" type="button" :disabled="idx === 0" aria-label="Move up" @click="moveSchemaField(idx, -1)">
                  <ArrowUp :size="13" aria-hidden="true" />
                </button>
                <button class="k-btn k-btn--ghost" type="button" :disabled="idx === schemaDraft.fields.length - 1" aria-label="Move down" @click="moveSchemaField(idx, 1)">
                  <ArrowDown :size="13" aria-hidden="true" />
                </button>
                <button class="k-btn k-btn--danger" type="button" aria-label="Delete field" @click="schemaDraft.fields.splice(idx, 1)">
                  <Trash2 :size="13" aria-hidden="true" />
                </button>
              </div>
            </div>

            <div class="fm-form-grid">
              <label class="fm-input-label">
                Key
                <input v-model="field.key" class="k-input" type="text" />
              </label>
              <div class="fm-input-label">
                Type
                <FormSelect v-model="field.type" :options="FIELD_TYPE_OPTIONS" aria-label="Field type" />
              </div>
              <label class="fm-input-label fm-span-2">
                Label
                <input v-model="field.label" class="k-input" type="text" />
              </label>
              <label v-if="field.type === 'select'" class="fm-input-label fm-span-2">
                Options (comma or newline separated)
                <textarea v-model="field.optionsText" class="k-input" rows="2" />
              </label>
              <label v-else class="fm-input-label">
                Placeholder
                <input v-model="field.placeholder" class="k-input" type="text" />
              </label>
              <label class="fm-checkbox-row" style="align-self: end; padding-bottom: 6px;">
                <input v-model="field.required" type="checkbox" />
                Required when visible
              </label>
              <div class="fm-input-label">
                Show if field…
                <FormSelect v-model="field.showIfField" :options="schemaParentOptions(field.key)" aria-label="Conditional parent field" />
              </div>
              <label v-if="field.showIfField" class="fm-input-label">
                …equals
                <input v-model="field.showIfEquals" class="k-input" type="text" />
              </label>
            </div>
          </div>
        </div>

        <div class="fm-actions-inline" style="margin-top: 14px; justify-content: flex-end;">
          <button class="k-btn k-btn--ghost" type="button" @click="form && syncSchemaFromForm(form)">Reset</button>
          <button class="k-btn k-btn--primary" type="button" :disabled="savingSchema" @click="saveSchema">
            {{ savingSchema ? 'Saving…' : 'Save Schema' }}
          </button>
        </div>
      </ResourceSectionCard>

      <ConditionsPanel
        :conditions="form.status?.conditions ?? []"
        :generation="form.metadata.generation"
        :observed-generation="form.status?.observedGeneration"
        empty-text="Form reconciler has not reported conditions yet."
      />
    </section>
  </ResourcePage>
</template>
