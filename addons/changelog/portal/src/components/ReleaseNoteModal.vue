<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { computed, ref, watch } from 'vue'
import {
  AUDIENCE_OPTIONS,
  CATEGORY_OPTIONS,
  NAME_PATTERN,
  STATE_OPTIONS,
  newReleaseNote,
  parseTags,
  renderMarkdown,
  slugify,
  type ProductArea,
  type ReleaseAudience,
  type ReleaseCategory,
  type ReleaseNote,
  type ReleaseState,
} from '../addon'

const props = defineProps<{
  open: boolean
  areas: ProductArea[]
  initial?: ReleaseNote | null
  saving?: boolean
  error?: string
}>()

const emit = defineEmits<{
  close: []
  save: [payload: ReleaseNote, isEdit: boolean]
}>()

const isEdit = computed(() => !!props.initial)
const name = ref('')
const title = ref('')
const summary = ref('')
const bodyMarkdown = ref('')
const category = ref<ReleaseCategory>('new')
const version = ref('')
const productAreaRef = ref('')
const author = ref('')
const state = ref<ReleaseState>('draft')
const audience = ref<ReleaseAudience>('public')
const pinned = ref(false)
const tagsText = ref('')
const previewMode = ref(false)
const validationError = ref('')

const areaOptions = computed(() => [
  { value: '', label: 'None (general)' },
  ...props.areas.map(a => ({ value: a.metadata.name, label: a.spec?.displayName || a.metadata.name })),
])

const previewHtml = computed(() => renderMarkdown(bodyMarkdown.value))

watch(
  () => props.open,
  open => {
    if (!open) return
    validationError.value = ''
    previewMode.value = false
    const rn = props.initial
    if (rn) {
      name.value = rn.metadata.name
      title.value = rn.spec?.title ?? ''
      summary.value = rn.spec?.summary ?? ''
      bodyMarkdown.value = rn.spec?.bodyMarkdown ?? ''
      category.value = rn.spec?.category ?? 'new'
      version.value = rn.spec?.version ?? ''
      productAreaRef.value = rn.spec?.productAreaRef ?? ''
      author.value = rn.spec?.author ?? ''
      state.value = rn.spec?.state ?? 'draft'
      audience.value = rn.spec?.audience ?? 'public'
      pinned.value = !!rn.spec?.pinned
      tagsText.value = (rn.spec?.tags ?? []).join(', ')
    } else {
      name.value = ''
      title.value = ''
      summary.value = ''
      bodyMarkdown.value = ''
      category.value = 'new'
      version.value = ''
      productAreaRef.value = props.areas[0]?.metadata.name ?? ''
      author.value = ''
      state.value = 'draft'
      audience.value = 'public'
      pinned.value = false
      tagsText.value = ''
    }
  },
)

function maybeFillSlug() {
  if (!isEdit.value && !name.value && title.value) {
    const prefix = version.value ? `${version.value}-` : ''
    name.value = slugify(prefix + title.value)
  }
}

function submit() {
  validationError.value = ''
  const trimmedTitle = title.value.trim()
  if (!trimmedTitle) {
    validationError.value = 'Title is required.'
    return
  }
  const objName = isEdit.value ? props.initial!.metadata.name : (name.value.trim() || slugify(trimmedTitle))
  if (!NAME_PATTERN.test(objName)) {
    validationError.value = 'Name must be a lowercase DNS label (letters, digits, hyphens).'
    return
  }
  const spec: NonNullable<ReleaseNote['spec']> = {
    title: trimmedTitle,
    summary: summary.value.trim(),
    bodyMarkdown: bodyMarkdown.value,
    category: category.value,
    version: version.value.trim(),
    productAreaRef: productAreaRef.value,
    author: author.value.trim(),
    state: state.value,
    audience: audience.value,
    pinned: pinned.value,
    tags: parseTags(tagsText.value),
    publishedAt:
      state.value === 'published'
        ? props.initial?.spec?.publishedAt || new Date().toISOString().replace(/\.\d{3}Z$/, 'Z')
        : props.initial?.spec?.publishedAt,
  }
  if (isEdit.value && props.initial) {
    emit('save', { ...props.initial, spec }, true)
  } else {
    emit('save', newReleaseNote(objName, spec), false)
  }
}
</script>

<template>
  <ModalDialog :open="open" :title="isEdit ? 'Edit release note' : 'New release note'" size="lg" panel-class="cl-modal-panel" @close="emit('close')">
    <form class="cl-form-grid" @submit.prevent="submit">
      <div v-if="validationError || error" class="cl-field cl-field--full">
        <div class="cl-notice cl-notice--error cl-notice--full">{{ validationError || error }}</div>
      </div>

      <div class="cl-field cl-field--full">
        <label class="cl-field-label" for="cl-rn-title">Title</label>
        <input id="cl-rn-title" v-model="title" class="k-input" type="text" placeholder="Smart Release Digests & RSS Feeds" @blur="maybeFillSlug" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label" for="cl-rn-name">Resource name</label>
        <input id="cl-rn-name" v-model="name" class="k-input" type="text" :disabled="isEdit" placeholder="v2-6-0-smart-digests" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label" for="cl-rn-version">Version</label>
        <input id="cl-rn-version" v-model="version" class="k-input" type="text" placeholder="v2.6.0" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label">Category</label>
        <FormSelect v-model="category" :options="CATEGORY_OPTIONS" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label">Product area</label>
        <FormSelect v-model="productAreaRef" :options="areaOptions" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label">State</label>
        <FormSelect v-model="state" :options="STATE_OPTIONS" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label">Audience</label>
        <FormSelect v-model="audience" :options="AUDIENCE_OPTIONS" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label" for="cl-rn-author">Author</label>
        <input id="cl-rn-author" v-model="author" class="k-input" type="text" placeholder="Maya Lin" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label" for="cl-rn-tags">Tags (comma-separated)</label>
        <input id="cl-rn-tags" v-model="tagsText" class="k-input" type="text" placeholder="launch, rss, api" />
      </div>

      <div class="cl-field cl-field--full">
        <label class="cl-field-label" for="cl-rn-summary">Summary</label>
        <input id="cl-rn-summary" v-model="summary" class="k-input" type="text" placeholder="Concise one-line announcement shown in feeds." />
      </div>

      <div class="cl-field cl-field--full">
        <div style="display: flex; align-items: center; justify-content: space-between;">
          <label class="cl-field-label" for="cl-rn-body">Body (Markdown)</label>
          <button type="button" class="k-btn k-btn--text" @click="previewMode = !previewMode">
            {{ previewMode ? 'Edit Markdown' : 'Preview' }}
          </button>
        </div>
        <div v-if="previewMode" class="cl-preview-box cl-prose" v-html="previewHtml || '<p>Nothing to preview yet.</p>'"></div>
        <textarea
          v-else
          id="cl-rn-body"
          v-model="bodyMarkdown"
          class="k-input"
          rows="7"
          placeholder="### Highlights&#10;- Added native RSS 2.0 and Atom syndication."
        ></textarea>
      </div>

      <div class="cl-field cl-field--full">
        <label class="cl-checkbox">
          <input v-model="pinned" type="checkbox" />
          <span>Pin this release note to the top of the feed</span>
        </label>
      </div>

      <div class="cl-field cl-field--full cl-modal-footer">
        <button type="button" class="k-btn k-btn--ghost" @click="emit('close')">Cancel</button>
        <button type="submit" class="k-btn k-btn--primary" :disabled="saving">
          {{ saving ? 'Saving…' : isEdit ? 'Save changes' : 'Create release note' }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
