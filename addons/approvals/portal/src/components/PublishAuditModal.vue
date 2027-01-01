<script setup lang="ts">
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { AlertTriangle, CheckCircle2, Copy, Download, FileText, Loader2, Send } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import type { ApprovalRequest, PublishAuditDocResult } from '../addon'
import { errorMessage, type ApprovalsAPI } from '../api'
import type { ApprovalsContext } from '../context'
import { triggerTextDownload } from '../lib/csv'
import { copyToClipboard, publishWorksuiteDocWithSession } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  api: ApprovalsAPI
  ctx: ApprovalsContext
  request: ApprovalRequest | null
  libraries: ReadonlyArray<{ name: string; displayName?: string }>
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  published: [docName: string, library: string]
}>()

const title = ref('')
const library = ref('default')
const executiveSummary = ref('')
const followUpNotes = ref('')

const publishing = ref(false)
const sessionPublishing = ref(false)
const showInputs = ref(true)
const error = ref<string | null>(null)
const sessionError = ref<string | null>(null)
const copied = ref(false)
const result = ref<PublishAuditDocResult | null>(null)
const sessionDocName = ref<string | null>(null)

watch(
  () => props.open,
  isOpen => {
    if (!isOpen) return
    title.value = props.request ? `Approval Audit Trail: ${props.request.spec?.title || props.request.metadata.name}` : ''
    library.value = props.libraries[0]?.name || 'default'
    executiveSummary.value = ''
    followUpNotes.value = ''
    error.value = null
    sessionError.value = null
    copied.value = false
    result.value = null
    sessionDocName.value = null
    showInputs.value = true
  },
)

const isFallback = computed(() => result.value !== null && !result.value.available && !sessionDocName.value)
const isPublished = computed(() => Boolean(result.value?.available || sessionDocName.value))
const publishedDoc = computed(() => sessionDocName.value || result.value?.document || '')

async function submit() {
  if (!props.request) return
  publishing.value = true
  error.value = null
  sessionError.value = null
  try {
    const res = await props.api.publishAuditDoc(props.request.metadata.name, {
      library: library.value.trim() || 'default',
      title: title.value.trim() || undefined,
      executiveSummary: executiveSummary.value.trim() || undefined,
      followUpNotes: followUpNotes.value.trim() || undefined,
    })
    result.value = res
    if (res.available && res.document) {
      showInputs.value = false
      emit('published', res.document, res.library)
    } else {
      showInputs.value = false
    }
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    publishing.value = false
  }
}

async function publishWithSession() {
  if (!result.value) return
  sessionPublishing.value = true
  sessionError.value = null
  try {
    const docName = result.value.document || `approval-audit-${Date.now()}`
    const res = await publishWorksuiteDocWithSession(props.ctx, {
      library: result.value.library || library.value || 'default',
      name: docName,
      title: result.value.title || title.value,
      markdown: result.value.previewMarkdown,
    })
    if (!res.ok) {
      sessionError.value = res.error || `Worksuite rejected request (HTTP ${res.status}).`
      return
    }
    sessionDocName.value = res.document || docName
    emit('published', sessionDocName.value, result.value.library || 'default')
  } finally {
    sessionPublishing.value = false
  }
}

async function copyMarkdown() {
  if (!result.value?.previewMarkdown) return
  if (await copyToClipboard(result.value.previewMarkdown)) {
    copied.value = true
    setTimeout(() => { copied.value = false }, 2000)
  }
}

function downloadMarkdown() {
  if (!result.value?.previewMarkdown) return
  const base = (props.request?.metadata.name || 'approval-audit').replace(/[^a-z0-9-_]+/gi, '-')
  triggerTextDownload(`${base}-audit-trail.md`, result.value.previewMarkdown, 'text/markdown;charset=utf-8')
}

function close() {
  emit('update:open', false)
}
</script>

<template>
  <ModalDialog
    :open="open"
    size="lg"
    panel-class="ap-modal-scope"
    title="Publish Audit Trail to Worksuite"
    description="Generates a compliance-ready Markdown audit packet containing the request overview, stage quorum, and immutable decision log."
    @close="close"
  >
    <div class="ap-modal-stack">
      <div v-if="error" class="ap-notice ap-notice--danger">
        <AlertTriangle :size="14" aria-hidden="true" />
        <span>{{ error }}</span>
      </div>

      <div v-if="isPublished" class="ap-notice ap-notice--success">
        <CheckCircle2 :size="15" aria-hidden="true" />
        <span>
          Published to Worksuite library <code>{{ result?.library || library }}</code> as
          <code>{{ publishedDoc }}</code>.
        </span>
      </div>

      <template v-else-if="isFallback && result">
        <div class="ap-notice ap-notice--warning">
          <AlertTriangle :size="15" aria-hidden="true" />
          <div class="ap-notice__body">
            <strong>Worksuite add-on service account unavailable.</strong>
            <span>{{ result.reason || 'You can publish directly with your signed-in session, or copy/download the Markdown packet.' }}</span>
          </div>
          <button class="k-btn k-btn--text ap-btn-inline" type="button" @click="showInputs = !showInputs">
            {{ showInputs ? 'Hide inputs' : 'Edit inputs' }}
          </button>
        </div>

        <div v-if="sessionError" class="ap-notice ap-notice--danger">
          <AlertTriangle :size="14" aria-hidden="true" />
          <span>Session publish failed: {{ sessionError }}</span>
        </div>
      </template>

      <div v-if="showInputs" class="ap-form-grid">
        <div class="ap-field">
          <label class="ap-field-label" for="ap-ws-title">Document Title</label>
          <input id="ap-ws-title" v-model="title" class="k-input" placeholder="Approval Audit Trail" />
        </div>
        <div class="ap-field">
          <label class="ap-field-label" for="ap-ws-lib">Worksuite Library</label>
          <input id="ap-ws-lib" v-model="library" class="k-input" placeholder="default" />
        </div>
        <div class="ap-field ap-field--full">
          <label class="ap-field-label" for="ap-ws-summary">Executive Summary (optional)</label>
          <textarea id="ap-ws-summary" v-model="executiveSummary" class="k-input" rows="2" placeholder="High-level compliance context or exceptions…" />
        </div>
        <div class="ap-field ap-field--full">
          <label class="ap-field-label" for="ap-ws-notes">Follow-up Controls (optional)</label>
          <textarea id="ap-ws-notes" v-model="followUpNotes" class="k-input" rows="2" placeholder="Audit checklist items or post-approval tasks…" />
        </div>
      </div>

      <div v-if="result?.previewMarkdown" class="ap-preview-box">
        <div class="ap-preview-box__head">
          <span class="ap-preview-box__title">
            <FileText :size="13" aria-hidden="true" />
            Markdown Preview
          </span>
          <span class="ap-pill ap-pill--sky">{{ result.library }}</span>
        </div>
        <pre class="ap-preview-pre">{{ result.previewMarkdown }}</pre>
      </div>
    </div>

    <template #footer>
      <div class="ap-modal-footer-row">
        <button
          v-if="isFallback"
          class="k-btn k-btn--primary"
          type="button"
          :disabled="sessionPublishing"
          @click="publishWithSession"
        >
          <Loader2 v-if="sessionPublishing" :size="13" class="ap-spin" aria-hidden="true" />
          <Send v-else :size="13" aria-hidden="true" />
          Publish with your session
        </button>
        <button
          v-else-if="!isPublished"
          class="k-btn k-btn--primary"
          type="button"
          :disabled="publishing"
          @click="submit"
        >
          <Loader2 v-if="publishing" :size="13" class="ap-spin" aria-hidden="true" />
          <FileText v-else :size="13" aria-hidden="true" />
          {{ publishing ? 'Publishing…' : 'Publish to Worksuite' }}
        </button>

        <button
          v-if="result?.previewMarkdown"
          class="k-btn k-btn--ghost"
          type="button"
          @click="copyMarkdown"
        >
          <Copy :size="13" aria-hidden="true" />
          {{ copied ? 'Copied' : 'Copy Markdown' }}
        </button>
        <button
          v-if="result?.previewMarkdown"
          class="k-btn k-btn--ghost"
          type="button"
          @click="downloadMarkdown"
        >
          <Download :size="13" aria-hidden="true" />
          Download .md
        </button>

        <button class="k-btn k-btn--ghost" type="button" @click="close">Close</button>
      </div>
    </template>
  </ModalDialog>
</template>
