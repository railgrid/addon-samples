<script setup lang="ts">
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { CheckCircle2, Copy, Download, ExternalLink, FileText, Info, Send } from 'lucide-vue-next'
import { ref, watch } from 'vue'
import type { AuditPacketResult } from '../addon'
import type { ExpensesContext } from '../context'
import { publishWorksuiteDocumentWithSession } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  ctx: ExpensesContext
  result: AuditPacketResult | null
  busy: boolean
  error: string
  reportName: string
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  close: []
  published: [documentName: string]
}>()

const sessionBusy = ref(false)
const sessionError = ref('')
const sessionDocName = ref('')
const copied = ref(false)
const editInputs = ref(false)
const customTitle = ref('')
const customDocName = ref('')

watch(
  () => [props.open, props.result],
  () => {
    if (props.result) {
      customTitle.value = props.result.title
      customDocName.value = props.result.documentName
    }
    sessionError.value = ''
    sessionDocName.value = ''
    copied.value = false
    editInputs.value = false
  },
  { immediate: true },
)

const isPublished = () => !!props.result?.available || !!sessionDocName.value
const activeDocName = () => sessionDocName.value || props.result?.documentName || ''

function worksuiteHref(docName: string): string | undefined {
  return addonTargetHref(props.ctx, { addon: 'worksuite', path: `documents/${encodeURIComponent(docName)}` })
}

function openWorksuiteDoc(docName: string, event: MouseEvent): void {
  if (!isPlainClick(event)) return
  if (typeof props.ctx.navigateTo === 'function') {
    event.preventDefault()
    props.ctx.navigateTo({ addon: 'worksuite', path: `documents/${encodeURIComponent(docName)}` })
  }
}

async function publishWithSession(): Promise<void> {
  if (!props.result) return
  sessionBusy.value = true
  sessionError.value = ''
  try {
    const out = await publishWorksuiteDocumentWithSession(props.ctx, {
      name: (customDocName.value || props.result.documentName || `expense-audit-${props.reportName}`).trim(),
      title: (customTitle.value || props.result.title || `Audit Packet — ${props.reportName}`).trim(),
      markdown: props.result.previewMarkdown,
    })
    sessionDocName.value = out.documentName
    emit('published', out.documentName)
  } catch (err) {
    sessionError.value = err instanceof Error ? err.message : String(err)
  } finally {
    sessionBusy.value = false
  }
}

async function copyMarkdown(): Promise<void> {
  if (!props.result?.previewMarkdown) return
  try {
    await navigator.clipboard.writeText(props.result.previewMarkdown)
    copied.value = true
    setTimeout(() => { copied.value = false }, 2000)
  } catch {
    sessionError.value = 'Clipboard access denied — use Download .md instead.'
  }
}

function downloadMarkdown(): void {
  if (!props.result?.previewMarkdown) return
  const filename = `${(customDocName.value || props.reportName || 'expense-audit-packet').replace(/[^a-z0-9._-]+/gi, '-')}.md`
  const blob = new Blob([props.result.previewMarkdown], { type: 'text/markdown;charset=utf-8;' })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}
</script>

<template>
  <ModalDialog
    :open="open"
    panel-class="ex-modal-panel"
    title="Publish Audit Packet to Worksuite"
    description="Export the compliance summary, itemized ledger, and immutable audit trail as a Worksuite Document."
    size="lg"
    :busy="busy || sessionBusy"
    @update:open="emit('update:open', $event)"
    @close="emit('close')"
  >
    <div class="ex-modal-body">
      <div v-if="busy" class="ex-modal-loading">
        <FileText :size="18" aria-hidden="true" />
        <span>Generating audit packet and contacting Worksuite…</span>
      </div>

      <div v-else-if="error" class="ex-error" role="alert">{{ error }}</div>

      <template v-else-if="result">
        <div v-if="isPublished()" class="ex-notice ex-notice--success" role="status">
          <CheckCircle2 :size="16" aria-hidden="true" />
          <div class="ex-notice__content">
            <strong>Audit packet published to Worksuite</strong>
            <span>Document <code>{{ activeDocName() }}</code> is ready for finance review.</span>
          </div>
          <a
            class="k-btn k-btn--ghost"
            :href="worksuiteHref(activeDocName())"
            @click="openWorksuiteDoc(activeDocName(), $event)"
          >
            <ExternalLink :size="13" aria-hidden="true" />
            Open in Worksuite
          </a>
        </div>

        <div v-else class="ex-notice ex-notice--sky" role="status">
          <Info :size="16" aria-hidden="true" />
          <div class="ex-notice__content">
            <strong>Server-side Worksuite publish unavailable</strong>
            <span>{{ result.reason || 'Publish directly with your browser session, copy Markdown, or download .md.' }}</span>
          </div>
          <button
            type="button"
            class="k-btn k-btn--text"
            @click="editInputs = !editInputs"
          >
            {{ editInputs ? 'Hide inputs' : 'Edit inputs' }}
          </button>
        </div>

        <div v-if="sessionError" class="ex-error" role="alert">{{ sessionError }}</div>

        <div v-if="!isPublished() && editInputs" class="ex-form-grid">
          <label class="ex-field">
            <span class="ex-label">Document Title</span>
            <input v-model="customTitle" type="text" class="k-input" />
          </label>
          <label class="ex-field">
            <span class="ex-label">Document Name (DNS label)</span>
            <input v-model="customDocName" type="text" class="k-input" />
          </label>
        </div>

        <div class="ex-preview-box">
          <div class="ex-preview-box__head">
            <span>Markdown Preview</span>
            <span class="ex-muted">{{ result.title }}</span>
          </div>
          <pre class="ex-preview-pre">{{ result.previewMarkdown }}</pre>
        </div>
      </template>
    </div>

    <template #footer>
      <div class="ex-modal-footer">
        <div class="ex-modal-footer__actions">
          <button
            v-if="result && !isPublished()"
            type="button"
            class="k-btn k-btn--primary"
            :disabled="sessionBusy || busy"
            @click="publishWithSession"
          >
            <Send :size="13" aria-hidden="true" />
            {{ sessionBusy ? 'Publishing…' : 'Publish with your session' }}
          </button>
          <button
            v-if="result"
            type="button"
            class="k-btn k-btn--ghost"
            :disabled="sessionBusy"
            @click="copyMarkdown"
          >
            <Copy :size="13" aria-hidden="true" />
            {{ copied ? 'Copied' : 'Copy Markdown' }}
          </button>
          <button
            v-if="result"
            type="button"
            class="k-btn k-btn--ghost"
            :disabled="sessionBusy"
            @click="downloadMarkdown"
          >
            <Download :size="13" aria-hidden="true" />
            Download .md
          </button>
        </div>
        <button
          type="button"
          class="k-btn k-btn--ghost"
          :disabled="sessionBusy || busy"
          @click="emit('close')"
        >
          Close
        </button>
      </div>
    </template>
  </ModalDialog>
</template>
