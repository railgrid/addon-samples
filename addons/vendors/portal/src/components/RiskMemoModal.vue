<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { CheckCircle2, Copy, Download, FileText, Pencil, Send } from 'lucide-vue-next'
import { reactive, ref, watch } from 'vue'
import type { WorksuiteRiskMemoResult } from '../addon'
import { errorMessage, type VendorsAPI } from '../api'
import type { VendorsContext } from '../context'
import { copyTextToClipboard, downloadMarkdownFile, publishWorksuiteDocDirect } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  api: VendorsAPI
  ctx: VendorsContext
  reviewName: string
  reviewTitle: string
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
}>()

const form = reactive({
  title: '',
  libraryName: 'default',
  notes: '',
})

const publishing = ref(false)
const directPublishing = ref(false)
const result = ref<WorksuiteRiskMemoResult | null>(null)
const err = ref('')
const directErr = ref('')
const directSuccess = ref<{ docName: string; title: string } | null>(null)
const editingInputs = ref(true)

watch(
  () => props.open,
  open => {
    if (open) {
      form.title = `Risk Memo: ${props.reviewTitle || props.reviewName}`
      form.libraryName = 'default'
      form.notes = ''
      result.value = null
      err.value = ''
      directErr.value = ''
      directSuccess.value = null
      editingInputs.value = true
    }
  },
)

async function publish() {
  if (publishing.value) return
  publishing.value = true
  err.value = ''
  directErr.value = ''
  directSuccess.value = null
  try {
    const out = await props.api.publishRiskMemo(props.reviewName, {
      title: form.title.trim(),
      libraryName: form.libraryName.trim() || 'default',
      notes: form.notes.trim(),
    })
    result.value = out
    if (out.created) {
      editingInputs.value = false
      toast('ok', `Published Risk Memo ${out.document?.name || out.docName} to Worksuite.`)
    } else {
      editingInputs.value = false
    }
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    publishing.value = false
  }
}

async function publishWithSession() {
  if (!result.value || directPublishing.value) return
  directPublishing.value = true
  directErr.value = ''
  try {
    const out = await publishWorksuiteDocDirect(props.ctx, result.value.library || 'default', {
      name: result.value.docName || `risk-memo-${props.reviewName}`,
      title: result.value.title,
      markdown: result.value.previewMarkdown,
    })
    if (!out.ok) {
      directErr.value = out.error || 'Could not publish document with your session.'
      return
    }
    directSuccess.value = {
      docName: out.docName || result.value.docName,
      title: out.title || result.value.title,
    }
    toast('ok', `Published ${directSuccess.value.docName} with your session.`)
  } finally {
    directPublishing.value = false
  }
}

async function copyMarkdown() {
  if (!result.value?.previewMarkdown) return
  const ok = await copyTextToClipboard(result.value.previewMarkdown)
  toast(ok ? 'ok' : 'error', ok ? 'Risk Memo Markdown copied.' : 'Clipboard access denied.')
}

function downloadMarkdown() {
  if (!result.value?.previewMarkdown) return
  downloadMarkdownFile(result.value.docName || `${props.reviewName}-risk-memo.md`, result.value.previewMarkdown)
  toast('ok', 'Downloaded Risk Memo .md file.')
}
</script>

<template>
  <ModalDialog
    :open="open"
    panel-class="vn-modal"
    title="Publish Risk Memo to Worksuite"
    description="Exports vendor spend, deterministic risk score breakdown, compliance checklist, and remediation items as a Worksuite Document."
    size="lg"
    :busy="publishing || directPublishing"
    @update:open="emit('update:open', $event)"
  >
    <div class="vn-modal-body">
      <div v-if="editingInputs" class="vn-form-grid">
        <div class="vn-field">
          <label class="vn-field-label" for="rm-title">Document title</label>
          <input id="rm-title" v-model="form.title" class="k-input" placeholder="Risk Memo: Vendor review" />
        </div>
        <div class="vn-field">
          <label class="vn-field-label" for="rm-lib">Worksuite library</label>
          <input id="rm-lib" v-model="form.libraryName" class="k-input" placeholder="default" />
        </div>
        <div class="vn-field vn-form-span-2">
          <label class="vn-field-label" for="rm-notes">Analyst notes (optional)</label>
          <textarea
            id="rm-notes"
            v-model="form.notes"
            class="k-input"
            rows="2"
            placeholder="Executive recommendation, compensating controls, or renewal guidance…"
          />
        </div>
      </div>

      <div v-else-if="result" class="vn-modal-summary-row">
        <span class="vn-modal-meta">
          <FileText :size="13" aria-hidden="true" />
          <strong>{{ result.title }}</strong>
          <span class="vn-slug-pill">{{ result.library }}</span>
        </span>
        <button
          type="button"
          class="k-btn k-btn--text k-btn--sm vn-btn-inline"
          @click="editingInputs = true"
        >
          <Pencil :size="12" aria-hidden="true" />
          <span>Edit inputs</span>
        </button>
      </div>

      <p v-if="err" class="vn-field-error">{{ err }}</p>

      <template v-if="result && (result.created || directSuccess)">
        <InlineNotification
          tone="success"
          title="Published to Worksuite"
          :message="`Document ${directSuccess?.docName || result.document?.name || result.docName} is ready in library '${result.library}'.`"
        />
      </template>

      <template v-else-if="result && !result.available">
        <InlineNotification
          tone="warning"
          title="Worksuite backend unavailable"
          :message="`${result.reason ? `${result.reason}. ` : ''}${result.message}`"
        />
        <p v-if="directErr" class="vn-field-error">{{ directErr }}</p>
      </template>

      <div v-if="result?.previewMarkdown" class="vn-md-preview-wrap">
        <div class="vn-md-preview-head">
          <span>Markdown preview</span>
          <span class="vn-md-preview-bytes">{{ result.previewMarkdown.length.toLocaleString() }} chars</span>
        </div>
        <pre class="vn-md-preview">{{ result.previewMarkdown }}</pre>
      </div>

      <div class="vn-modal-footer vn-modal-footer--nowrap">
        <template v-if="result && !result.created && !directSuccess">
          <button
            type="button"
            class="k-btn k-btn--primary k-btn--sm vn-btn-inline"
            :disabled="directPublishing"
            @click="publishWithSession"
          >
            <Send :size="13" aria-hidden="true" />
            <span>{{ directPublishing ? 'Publishing…' : 'Publish with your session' }}</span>
          </button>
          <button
            type="button"
            class="k-btn k-btn--ghost k-btn--sm vn-btn-inline"
            @click="copyMarkdown"
          >
            <Copy :size="13" aria-hidden="true" />
            <span>Copy Markdown</span>
          </button>
          <button
            type="button"
            class="k-btn k-btn--ghost k-btn--sm vn-btn-inline"
            @click="downloadMarkdown"
          >
            <Download :size="13" aria-hidden="true" />
            <span>Download .md</span>
          </button>
        </template>
        <template v-else-if="result && (result.created || directSuccess)">
          <button
            type="button"
            class="k-btn k-btn--ghost k-btn--sm vn-btn-inline"
            @click="copyMarkdown"
          >
            <Copy :size="13" aria-hidden="true" />
            <span>Copy Markdown</span>
          </button>
          <button
            type="button"
            class="k-btn k-btn--ghost k-btn--sm vn-btn-inline"
            @click="downloadMarkdown"
          >
            <Download :size="13" aria-hidden="true" />
            <span>Download .md</span>
          </button>
          <span class="vn-pill vn-pill--success">
            <CheckCircle2 :size="12" aria-hidden="true" />
            <span>Saved</span>
          </span>
        </template>
        <button
          v-else
          type="button"
          class="k-btn k-btn--primary k-btn--sm vn-btn-inline"
          :disabled="publishing"
          @click="publish"
        >
          <FileText :size="13" aria-hidden="true" />
          <span>{{ publishing ? 'Generating…' : 'Publish Risk Memo' }}</span>
        </button>
        <button
          type="button"
          class="k-btn k-btn--ghost k-btn--sm"
          :disabled="publishing || directPublishing"
          @click="emit('update:open', false)"
        >
          Close
        </button>
      </div>
    </div>
  </ModalDialog>
</template>
