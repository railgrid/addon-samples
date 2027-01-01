<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { ArrowDown, ArrowUp, Plus, Sparkles, Trash2, X } from 'lucide-vue-next'
import { computed, reactive, ref } from 'vue'
import {
  FIELD_KEY_PATTERN,
  FIELD_TYPE_OPTIONS,
  FORM_STATUS_OPTIONS,
  NAME_PATTERN,
  buildDemoSeed,
  formBadgeTone,
  newFormObject,
  slugifyFormName,
  statusLabel,
  type FieldType,
  type FormField,
  type FormLifecycle,
  type FormOverview,
} from '../addon'
import { errorMessage, type FormsAPI } from '../api'
import type { FormsContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: FormsAPI
  ctx: FormsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const overview = ref<FormOverview | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const search = ref('')
const statusFilter = ref('all')
const seeding = ref(false)
const busyName = ref('')

const statusFilterOptions = [
  { value: 'all', label: 'All statuses' },
  { value: 'published', label: 'Published' },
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
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchTarget()] }), load)

const filteredForms = computed(() => {
  const list = overview.value?.forms ?? []
  const q = search.value.trim().toLowerCase()
  return list.filter(f => {
    if (statusFilter.value !== 'all' && f.status !== statusFilter.value) return false
    if (!q) return true
    return (
      f.title.toLowerCase().includes(q) ||
      f.name.toLowerCase().includes(q) ||
      (f.category ?? '').toLowerCase().includes(q) ||
      (f.tags ?? []).some(t => t.toLowerCase().includes(q))
    )
  })
})

const detailPath = (name: string) => routePath({ page: 'detail', name })

async function seedDemoWorkspace() {
  seeding.value = true
  try {
    const existing = await props.api.list()
    const existingNames = new Set(existing.map(f => f.metadata.name))
    const seedForms = buildDemoSeed()
    let formsCreated = 0
    let subsCreated = 0

    for (const seed of seedForms) {
      let formObj = existing.find(f => f.metadata.name === seed.name)
      if (!existingNames.has(seed.name)) {
        formObj = await props.api.create(newFormObject(seed.name, seed.spec))
        formsCreated++
      }
      if (!formObj) continue

      const existingSubs = await props.api.submissions({ form: seed.name, limit: 100 })
      if (existingSubs.count === 0 && seed.spec.status === 'published') {
        for (const sub of seed.submissions) {
          const ts = new Date(Date.now() - sub.daysAgo * 24 * 3600 * 1000).toISOString().replace(/\.\d{3}Z$/, 'Z')
          await props.api.submit(seed.name, {
            answers: sub.answers,
            submittedBy: sub.submittedBy,
            source: sub.source,
            durationSeconds: sub.durationSeconds,
            submittedAt: ts,
          })
          subsCreated++
        }
      }
    }

    await load()
    if (formsCreated === 0 && subsCreated === 0) {
      toast('info', 'Demo workspace is already seeded.')
    } else {
      toast('ok', `Seeded ${formsCreated} form(s) and ${subsCreated} submission(s).`)
    }
  } catch (e) {
    toast('error', `Seed failed: ${errorMessage(e)}`)
  } finally {
    seeding.value = false
  }
}

async function toggleStatus(name: string, target: 'publish' | 'close') {
  busyName.value = name
  try {
    if (target === 'publish') {
      await props.api.publish(name)
      toast('ok', `Form "${name}" published.`)
    } else {
      await props.api.close(name)
      toast('info', `Form "${name}" closed.`)
    }
    await load()
  } catch (e) {
    toast('error', `Could not update ${name}: ${errorMessage(e)}`)
  } finally {
    busyName.value = ''
  }
}

async function removeForm(name: string, uid: string) {
  const ok = await confirmDialog({
    title: `Delete form "${name}"?`,
    message: 'The form definition and all of its stored submissions will be permanently deleted.',
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  busyName.value = name
  try {
    await props.api.remove(name, uid || undefined)
    toast('info', `Form "${name}" deleted.`)
    await load()
  } catch (e) {
    toast('error', `Could not delete ${name}: ${errorMessage(e)}`)
  } finally {
    busyName.value = ''
  }
}

// --- New Form Builder Modal ---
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

const showBuilder = ref(false)
const creating = ref(false)
const builderError = ref('')
const nameTouched = ref(false)

const draft = reactive({
  title: '',
  name: '',
  description: '',
  category: 'Feedback',
  status: 'published' as FormLifecycle,
  allowAnonymous: false,
  confirmationMessage: 'Thank you — your response has been recorded.',
  tagsText: '',
  fields: [] as EditableField[],
})

function openBuilder() {
  draft.title = ''
  draft.name = ''
  draft.description = ''
  draft.category = 'Feedback'
  draft.status = 'published'
  draft.allowAnonymous = false
  draft.confirmationMessage = 'Thank you — your response has been recorded.'
  draft.tagsText = ''
  draft.fields = [
    { key: 'contact_email', label: 'Work email', type: 'email', required: true, optionsText: '', placeholder: 'you@company.com', showIfField: '', showIfEquals: '' },
    { key: 'satisfaction', label: 'Overall satisfaction (1–5)', type: 'rating', required: true, optionsText: '', placeholder: '', showIfField: '', showIfEquals: '' },
    { key: 'follow_up', label: 'What could we improve?', type: 'textarea', required: true, optionsText: '', placeholder: 'Tell us more…', showIfField: 'satisfaction', showIfEquals: '2' },
  ]
  nameTouched.value = false
  builderError.value = ''
  showBuilder.value = true
}

function onTitleInput() {
  if (!nameTouched.value) {
    draft.name = slugifyFormName(draft.title)
  }
}

function addField() {
  const n = draft.fields.length + 1
  draft.fields.push({
    key: `question_${n}`,
    label: '',
    type: 'text',
    required: false,
    optionsText: '',
    placeholder: '',
    showIfField: '',
    showIfEquals: '',
  })
}

function removeField(index: number) {
  draft.fields.splice(index, 1)
}

function moveField(index: number, delta: number) {
  const next = index + delta
  if (next < 0 || next >= draft.fields.length) return
  const [item] = draft.fields.splice(index, 1)
  draft.fields.splice(next, 0, item)
}

function parentFieldOptions(currentKey: string) {
  return [
    { value: '', label: 'Always visible' },
    ...draft.fields
      .filter(f => f.key && f.key !== currentKey)
      .map(f => ({ value: f.key, label: `${f.label || f.key} (${f.key})` })),
  ]
}

async function createForm() {
  builderError.value = ''
  const title = draft.title.trim()
  const name = draft.name.trim()
  if (!title) {
    builderError.value = 'Title is required.'
    return
  }
  if (!NAME_PATTERN.test(name)) {
    builderError.value = 'Form name must be lowercase letters, numbers, and hyphens (DNS label).'
    return
  }
  if (draft.fields.length === 0) {
    builderError.value = 'Add at least one field.'
    return
  }

  const seenKeys = new Set<string>()
  const compiledFields: FormField[] = []
  for (const f of draft.fields) {
    const key = f.key.trim()
    const label = f.label.trim()
    if (!FIELD_KEY_PATTERN.test(key)) {
      builderError.value = `Field key "${key}" must start with a letter and contain only letters, digits, or underscores.`
      return
    }
    if (seenKeys.has(key)) {
      builderError.value = `Duplicate field key "${key}".`
      return
    }
    seenKeys.add(key)
    if (!label) {
      builderError.value = `Field "${key}" requires a label.`
      return
    }
    const options = f.type === 'select'
      ? f.optionsText.split(/[\n,]/).map(o => o.trim()).filter(Boolean)
      : undefined
    if (f.type === 'select' && (!options || options.length === 0)) {
      builderError.value = `Select field "${key}" needs at least one option.`
      return
    }
    compiledFields.push({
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

  const tags = draft.tagsText.split(',').map(t => t.trim()).filter(Boolean)
  creating.value = true
  try {
    await props.api.create(newFormObject(name, {
      title,
      description: draft.description.trim() || undefined,
      category: draft.category.trim() || undefined,
      status: draft.status,
      allowAnonymous: draft.allowAnonymous,
      confirmationMessage: draft.confirmationMessage.trim() || undefined,
      tags: tags.length ? tags : undefined,
      fields: compiledFields,
    }))
    showBuilder.value = false
    toast('ok', `Form "${title}" created.`)
    await load()
    props.go(detailPath(name))
  } catch (e) {
    builderError.value = errorMessage(e)
  } finally {
    creating.value = false
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Forms"
    subtitle="Self-hosted interactive forms, conditional logic, submissions, analytics, and CSV export — zero external SaaS keys."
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
        type="button"
        :disabled="seeding"
        @click="seedDemoWorkspace"
      >
        <Sparkles :size="14" aria-hidden="true" />
        {{ seeding ? 'Seeding…' : 'Seed Demo Workspace' }}
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openBuilder">
        <Plus :size="14" aria-hidden="true" />
        New Form
      </button>
    </template>

    <!-- 4 KPI Cards -->
    <div class="fm-kpi-grid">
      <div class="fm-kpi-card">
        <span class="k-eyebrow">Total Forms</span>
        <span class="k-kpi fm-kpi-value">{{ overview?.totalForms ?? 0 }}</span>
        <span class="fm-kpi-sub">{{ overview?.draftForms ?? 0 }} draft · {{ overview?.closedForms ?? 0 }} closed</span>
      </div>
      <div class="fm-kpi-card">
        <span class="k-eyebrow">Published</span>
        <span class="k-kpi fm-kpi-value">{{ overview?.publishedForms ?? 0 }}</span>
        <span class="fm-kpi-sub">Accepting submissions</span>
      </div>
      <div class="fm-kpi-card">
        <span class="k-eyebrow">Submissions</span>
        <span class="k-kpi fm-kpi-value">{{ overview?.totalSubmissions ?? 0 }}</span>
        <span class="fm-kpi-sub">{{ overview?.submissionsLast7d ?? 0 }} in the last 7 days</span>
      </div>
      <div class="fm-kpi-card">
        <span class="k-eyebrow">Avg Completion</span>
        <span class="k-kpi fm-kpi-value">{{ overview?.avgCompletionRate ?? '0%' }}</span>
        <span class="fm-kpi-sub">Across active forms</span>
      </div>
    </div>

    <!-- Search & Status filter -->
    <div class="fm-toolbar">
      <input
        v-model="search"
        class="k-input fm-search"
        type="search"
        placeholder="Search forms by title, slug, category, or tag…"
        aria-label="Search forms"
      />
      <div class="fm-filter-select">
        <FormSelect
          v-model="statusFilter"
          :options="statusFilterOptions"
          aria-label="Filter forms by status"
        />
      </div>
    </div>

    <!-- Empty state -->
    <div v-if="loaded && filteredForms.length === 0" class="fm-empty">
      <h2 class="fm-empty-title">
        {{ (overview?.forms.length ?? 0) === 0 ? 'No forms in this workspace yet' : 'No forms match your filters' }}
      </h2>
      <p class="fm-empty-text">
        {{
          (overview?.forms.length ?? 0) === 0
            ? 'Create a form from scratch or seed 3 realistic demo forms with sample submissions in one click.'
            : 'Try clearing the search term or switching the status filter.'
        }}
      </p>
      <div v-if="(overview?.forms.length ?? 0) === 0" class="fm-actions-inline">
        <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemoWorkspace">
          <Sparkles :size="14" aria-hidden="true" /> Seed Demo Workspace
        </button>
        <button class="k-btn k-btn--primary" type="button" @click="openBuilder">
          <Plus :size="14" aria-hidden="true" /> New Form
        </button>
      </div>
    </div>

    <!-- Form Cards Grid -->
    <div v-else class="fm-cards-grid">
      <article v-for="form in filteredForms" :key="form.name" class="fm-form-card">
        <div class="fm-card-header">
          <div>
            <h3 class="fm-card-title">{{ form.title }}</h3>
            <div class="fm-card-slug">{{ form.name }}</div>
          </div>
          <StatusBadge :status="statusLabel(form.status)" :tone="formBadgeTone(form.status)" />
        </div>

        <p v-if="form.description" class="fm-card-desc">{{ form.description }}</p>

        <div class="fm-tag-row">
          <span v-if="form.category" class="fm-tag fm-tag--accent">{{ form.category }}</span>
          <span class="fm-tag">{{ form.fieldCount }} {{ form.fieldCount === 1 ? 'field' : 'fields' }}</span>
          <span v-if="form.conditionalFieldCount > 0" class="fm-tag">{{ form.conditionalFieldCount }} conditional</span>
          <span v-if="form.allowAnonymous" class="fm-tag">Anonymous OK</span>
          <span v-for="tag in (form.tags ?? []).slice(0, 3)" :key="tag" class="fm-tag">{{ tag }}</span>
        </div>

        <div class="fm-card-stats">
          <div>
            <div class="fm-stat-label">Submissions</div>
            <div class="fm-stat-value">{{ form.submissionCount }}</div>
          </div>
          <div>
            <div class="fm-stat-label">Completion</div>
            <div class="fm-stat-value">{{ form.completionRate || '0%' }}</div>
          </div>
          <div>
            <div class="fm-stat-label">Last reply</div>
            <div class="fm-stat-value" style="font-size: 12px; font-weight: 500;">
              <ResourceTimestamp v-if="form.lastSubmissionAt" :value="form.lastSubmissionAt" label="Last submission" />
              <span v-else>—</span>
            </div>
          </div>
        </div>

        <div class="fm-card-footer">
          <a
            class="k-btn k-btn--primary"
            :href="href(detailPath(form.name))"
            @click="go(detailPath(form.name), $event)"
          >
            Open
          </a>
          <div class="fm-actions-inline">
            <button
              v-if="form.status !== 'published'"
              class="k-btn k-btn--ghost"
              type="button"
              :disabled="busyName === form.name"
              @click="toggleStatus(form.name, 'publish')"
            >
              Publish
            </button>
            <button
              v-else
              class="k-btn k-btn--ghost"
              type="button"
              :disabled="busyName === form.name"
              @click="toggleStatus(form.name, 'close')"
            >
              Close
            </button>
            <button
              class="k-btn k-btn--danger"
              type="button"
              :disabled="busyName === form.name"
              :aria-label="`Delete form ${form.name}`"
              @click="removeForm(form.name, form.uid)"
            >
              <Trash2 :size="14" aria-hidden="true" />
            </button>
          </div>
        </div>
      </article>
    </div>

    <!-- New Form Builder Modal -->
    <div v-if="showBuilder" class="fm-modal-backdrop" role="dialog" aria-modal="true" aria-labelledby="fm-builder-title">
      <div class="fm-modal">
        <div class="fm-modal-header">
          <h2 id="fm-builder-title" class="fm-modal-title">Create New Form</h2>
          <button class="k-btn k-btn--ghost" type="button" aria-label="Close builder" @click="showBuilder = false">
            <X :size="15" aria-hidden="true" />
          </button>
        </div>
        <div class="fm-modal-body">
          <InlineNotification v-if="builderError" tone="error" :message="builderError" dismissible @dismiss="builderError = ''" />

          <div class="fm-form-grid">
            <label class="fm-input-label">
              Title
              <input v-model="draft.title" class="k-input" type="text" placeholder="Customer Onboarding Survey" @input="onTitleInput" />
            </label>
            <label class="fm-input-label">
              Resource name (slug)
              <input v-model="draft.name" class="k-input" type="text" placeholder="customer-onboarding-survey" @input="nameTouched = true" />
            </label>
            <label class="fm-input-label">
              Category
              <input v-model="draft.category" class="k-input" type="text" placeholder="Onboarding, Security, Product" />
            </label>
            <div class="fm-input-label">
              Initial status
              <FormSelect v-model="draft.status" :options="FORM_STATUS_OPTIONS" aria-label="Initial form status" />
            </div>
            <label class="fm-input-label fm-span-2">
              Description
              <textarea v-model="draft.description" class="k-input" rows="2" placeholder="Explain what this form collects…" />
            </label>
            <label class="fm-input-label">
              Confirmation message
              <input v-model="draft.confirmationMessage" class="k-input" type="text" />
            </label>
            <label class="fm-input-label">
              Tags (comma-separated)
              <input v-model="draft.tagsText" class="k-input" type="text" placeholder="onboarding, feedback" />
            </label>
            <label class="fm-checkbox-row fm-span-2">
              <input v-model="draft.allowAnonymous" type="checkbox" />
              Allow anonymous submissions
            </label>
          </div>

          <div style="display: flex; align-items: center; justify-content: space-between;">
            <span class="k-eyebrow">Fields ({{ draft.fields.length }})</span>
            <button class="k-btn k-btn--ghost" type="button" @click="addField">
              <Plus :size="14" aria-hidden="true" /> Add field
            </button>
          </div>

          <div v-for="(field, idx) in draft.fields" :key="idx" class="fm-field-editor">
            <div class="fm-field-editor-head">
              <span class="fm-card-slug">Field {{ idx + 1 }}</span>
              <div class="fm-actions-inline">
                <button class="k-btn k-btn--ghost" type="button" :disabled="idx === 0" aria-label="Move field up" @click="moveField(idx, -1)">
                  <ArrowUp :size="13" aria-hidden="true" />
                </button>
                <button class="k-btn k-btn--ghost" type="button" :disabled="idx === draft.fields.length - 1" aria-label="Move field down" @click="moveField(idx, 1)">
                  <ArrowDown :size="13" aria-hidden="true" />
                </button>
                <button class="k-btn k-btn--danger" type="button" aria-label="Remove field" @click="removeField(idx)">
                  <Trash2 :size="13" aria-hidden="true" />
                </button>
              </div>
            </div>
            <div class="fm-form-grid">
              <label class="fm-input-label">
                Key
                <input v-model="field.key" class="k-input" type="text" placeholder="contact_email" />
              </label>
              <div class="fm-input-label">
                Type
                <FormSelect v-model="field.type" :options="FIELD_TYPE_OPTIONS" aria-label="Field type" />
              </div>
              <label class="fm-input-label fm-span-2">
                Question label
                <input v-model="field.label" class="k-input" type="text" placeholder="What is your work email?" />
              </label>
              <label v-if="field.type === 'select'" class="fm-input-label fm-span-2">
                Options (comma or newline separated)
                <textarea v-model="field.optionsText" class="k-input" rows="2" placeholder="Option A, Option B, Option C" />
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
                Show only if field…
                <FormSelect
                  v-model="field.showIfField"
                  :options="parentFieldOptions(field.key)"
                  aria-label="Conditional parent field"
                />
              </div>
              <label v-if="field.showIfField" class="fm-input-label">
                …equals value
                <input v-model="field.showIfEquals" class="k-input" type="text" placeholder="true, 2, Enterprise…" />
              </label>
            </div>
          </div>
        </div>
        <div class="fm-modal-footer">
          <button class="k-btn k-btn--ghost" type="button" @click="showBuilder = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="button" :disabled="creating" @click="createForm">
            {{ creating ? 'Creating…' : 'Create Form' }}
          </button>
        </div>
      </div>
    </div>
  </ResourcePage>
</template>
