<script setup lang="ts">
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { useToast } from '@portal/portalkit/toast'
import { AlertCircle, CheckCircle2, ChevronDown, ChevronUp, Copy, Download, ExternalLink, UploadCloud } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import type { DocPage, WorksuiteExportResult } from '../addon'
import { errorMessage, type WikiAPI } from '../api'
import type { WikiContext } from '../context'
import {
  buildPageMarkdownExport,
  copyTextToClipboard,
  downloadTextFile,
  publishWorksuiteDocWithSession,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  page: DocPage | null
  api: WikiAPI
  ctx: WikiContext
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  close: []
}>()

const { toast } = useToast({ source: 'wiki' })
const title = ref('')
const libraryName = ref('default')
const notes = ref('')
const editInputs = ref(true)

const busy = ref(false)
const sessionBusy = ref(false)
const error = ref('')
const result = ref<WorksuiteExportResult | null>(null)
const sessionCreated = ref<{ name: string; title: string } | null>(null)

watch(
  () => [props.open, props.page?.metadata.name],
  ([isOpen]) => {
    if (!isOpen || !props.page) return
    title.value = props.page.spec?.title || props.page.metadata.name
    libraryName.value = 'default'
    notes.value = ''
    error.value = ''
    result.value = null
    sessionCreated.value = null
    editInputs.value = true
  },
  { immediate: true },
)

const previewMarkdown = computed(() => {
  if (result.value?.previewMarkdown) return result.value.previewMarkdown
  return props.page ? buildPageMarkdownExport(props.page) : ''
})

const exportSlug = computed(() => {
  if (result.value?.slug) return result.value.slug
  const base = (props.page?.metadata.name || 'page').replace(/[^a-z0-9-]/gi, '-').toLowerCase()
  return `wiki-${base}`.slice(0, 56)
})

const isUnavailableFallback = computed(() => Boolean(result.value && !result.value.available && !sessionCreated.value))

async function runExport(): Promise<void> {
  if (!props.page) return
  busy.value = true
  error.value = ''
  sessionCreated.value = null
  try {
    const res = await props.api.exportToWorksuite(props.page.metadata.name, {
      title: title.value.trim() || undefined,
      libraryName: libraryName.value.trim() || 'default',
      notes: notes.value.trim() || undefined,
    })
    result.value = res
    if (res.available && res.created) {
      toast('ok', `Exported to Worksuite document ${res.document?.name || res.slug}`)
    } else {
      editInputs.value = false
    }
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function publishWithSession(): Promise<void> {
  sessionBusy.value = true
  error.value = ''
  try {
    const res = await publishWorksuiteDocWithSession(props.ctx, {
      library: libraryName.value.trim() || 'default',
      slug: exportSlug.value,
      title: title.value.trim() || props.page?.spec?.title || props.page?.metadata.name || 'Wiki Export',
      markdown: previewMarkdown.value,
    })
    if (!res.ok) {
      error.value = res.error || 'Could not publish with your session.'
      return
    }
    sessionCreated.value = { name: res.documentName || exportSlug.value, title: res.title || title.value }
    toast('ok', `Published ${sessionCreated.value.name} with your session.`)
  } finally {
    sessionBusy.value = false
  }
}

async function copyMarkdown(): Promise<void> {
  const ok = await copyTextToClipboard(previewMarkdown.value)
  toast(ok ? 'ok' : 'error', ok ? 'Copied Markdown to clipboard.' : 'Clipboard copy failed.')
}

function downloadMarkdown(): void {
  const filename = `${props.page?.metadata.name || 'wiki-page'}.md`
  downloadTextFile(filename, previewMarkdown.value, 'text/markdown;charset=utf-8')
  toast('ok', `Downloaded ${filename}`)
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="Export to Worksuite"
    description="Publish this wiki page as a Worksuite Document in library default or download the Markdown bundle."
    size="lg"
    panel-class="wk-modal-panel"
    :busy="busy || sessionBusy"
    @update:open="emit('update:open', $event)"
    @close="emit('close')"
  >
    <div class="wk-modal-form wk-export-modal">
      <div v-if="sessionCreated" class="wk-notice wk-notice--success" role="status">
        <CheckCircle2 :size="14" aria-hidden="true" />
        <span>
          Published with your session: <strong>{{ sessionCreated.title }}</strong> (<code>{{ sessionCreated.name }}</code>)
        </span>
      </div>
      <div v-else-if="result?.available && result?.created" class="wk-notice wk-notice--success" role="status">
        <CheckCircle2 :size="14" aria-hidden="true" />
        <span>{{ result.message }}</span>
      </div>
      <div v-else-if="isUnavailableFallback" class="wk-notice wk-notice--sky" role="status">
        <AlertCircle :size="14" aria-hidden="true" />
        <span>
          {{ result?.message }}
          <template v-if="result?.reason"> ({{ result.reason }})</template>
        </span>
      </div>

      <div v-if="error" class="wk-notice wk-notice--danger" role="alert">
        <AlertCircle :size="14" aria-hidden="true" />
        <span>{{ error }}</span>
      </div>

      <div v-if="isUnavailableFallback" class="wk-export-toggle-row">
        <button class="k-btn k-btn--text" type="button" @click="editInputs = !editInputs">
          <ChevronUp v-if="editInputs" :size="13" aria-hidden="true" />
          <ChevronDown v-else :size="13" aria-hidden="true" />
          {{ editInputs ? 'Hide export inputs' : 'Edit inputs' }}
        </button>
      </div>

      <div v-if="editInputs" class="wk-export-fields">
        <div class="wk-field-row">
          <label class="wk-field">
            <span class="wk-field-label">Document Title</span>
            <input v-model="title" class="k-input wk-input-raised" placeholder="Architecture Overview" />
          </label>
          <label class="wk-field">
            <span class="wk-field-label">Worksuite Library</span>
            <input v-model="libraryName" class="k-input wk-input-raised" placeholder="default" />
          </label>
        </div>
        <label class="wk-field">
          <span class="wk-field-label">Export Notes (optional)</span>
          <input v-model="notes" class="k-input wk-input-raised" placeholder="Context for readers in Worksuite" />
        </label>
      </div>

      <div class="wk-field">
        <span class="wk-field-label">Markdown Preview</span>
        <pre class="wk-export-preview">{{ previewMarkdown }}</pre>
      </div>

      <div class="wk-modal-footer wk-modal-footer--nowrap">
        <button
          v-if="isUnavailableFallback"
          class="k-btn k-btn--primary"
          type="button"
          :disabled="sessionBusy"
          @click="publishWithSession"
        >
          <ExternalLink :size="13" aria-hidden="true" />
          {{ sessionBusy ? 'Publishing…' : 'Publish with your session' }}
        </button>
        <button
          v-else-if="!result?.created && !sessionCreated"
          class="k-btn k-btn--primary"
          type="button"
          :disabled="busy || !page"
          @click="runExport"
        >
          <UploadCloud :size="13" aria-hidden="true" />
          {{ busy ? 'Exporting…' : 'Export to Worksuite' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="copyMarkdown">
          <Copy :size="13" aria-hidden="true" />
          Copy Markdown
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="downloadMarkdown">
          <Download :size="13" aria-hidden="true" />
          Download .md
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy || sessionBusy" @click="emit('close')">
          Close
        </button>
      </div>
    </div>
  </ModalDialog>
</template>
