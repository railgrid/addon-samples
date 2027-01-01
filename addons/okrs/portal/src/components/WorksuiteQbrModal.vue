<script setup lang="ts">
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { AlertCircle, Check, CheckCircle2, Copy, Download, FileText, Info, Upload } from 'lucide-vue-next'
import { ref, watch } from 'vue'
import type { CreatedDocRef, WorksuiteDocResult } from '../addon'
import type { OKRsContext } from '../context'
import { downloadMarkdownFile, publishWorksuiteDocWithSession } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  result: WorksuiteDocResult | null
  ctx: OKRsContext
}>()

const emit = defineEmits<{
  close: []
  published: [doc: CreatedDocRef, library: string]
}>()

const copied = ref(false)
const publishingSession = ref(false)
const sessionError = ref('')
const sessionDoc = ref<CreatedDocRef | null>(null)
const sessionLibrary = ref('')

watch(
  () => [props.open, props.result] as const,
  () => {
    copied.value = false
    publishingSession.value = false
    sessionError.value = ''
    sessionDoc.value = null
    sessionLibrary.value = ''
  },
)

function markdownText(): string {
  return props.result?.previewMarkdown || props.result?.markdown || ''
}

async function copyMarkdown(): Promise<void> {
  const md = markdownText()
  if (!md) return
  try {
    await navigator.clipboard.writeText(md)
    copied.value = true
    toast('ok', 'Markdown copied to clipboard.')
    setTimeout(() => { copied.value = false }, 2000)
  } catch {
    toast('error', 'Clipboard copy failed — select text manually.')
  }
}

function downloadMd(): void {
  const md = markdownText()
  if (!md || !props.result) return
  const slug = props.result.title
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 48) || 'okr-qbr'
  downloadMarkdownFile(`${slug}.md`, md)
  toast('ok', `Downloaded ${slug}.md.`)
}

async function publishWithSession(): Promise<void> {
  if (!props.result) return
  publishingSession.value = true
  sessionError.value = ''
  try {
    const out = await publishWorksuiteDocWithSession(props.ctx, {
      library: props.result.library || 'default',
      title: props.result.title,
      markdown: markdownText(),
    })
    if (!out.ok || !out.document) {
      const statusHint = out.status ? ` (HTTP ${out.status})` : ''
      sessionError.value = `Could not publish with your session${statusHint}: ${out.error || 'unavailable'}. Use Copy Markdown or Download .md below.`
      return
    }
    sessionDoc.value = out.document
    sessionLibrary.value = out.library
    toast('ok', `Published "${out.document.title}" to Worksuite.`)
    emit('published', out.document, out.library)
  } finally {
    publishingSession.value = false
  }
}
</script>

<template>
  <ModalDialog
    :open="open && !!result"
    :title="result?.title || 'Publish QBR to Worksuite'"
    :description="sessionDoc ? `Published with your session to ${sessionLibrary}` : result?.available ? `Published to Worksuite library ${result.library}` : 'Worksuite preview & session publish fallback'"
    size="lg"
    :busy="publishingSession"
    @close="emit('close')"
  >
    <div v-if="result" class="ok-modal-scope ok-form">
      <div v-if="sessionDoc" class="ok-notice ok-notice--success">
        <CheckCircle2 :size="15" aria-hidden="true" />
        <span>
          Published <strong>{{ sessionDoc.title }}</strong> (<code>{{ sessionDoc.name }}</code>) to Worksuite library <code>{{ sessionLibrary }}</code> with your session.
        </span>
      </div>
      <div v-else-if="result.available && result.document" class="ok-notice ok-notice--success">
        <CheckCircle2 :size="15" aria-hidden="true" />
        <span>
          Created Worksuite Document <strong>{{ result.document.title }}</strong> (<code>{{ result.document.name }}</code>) in library <code>{{ result.library }}</code>.
        </span>
      </div>
      <div v-else class="ok-notice ok-notice--sky">
        <Info :size="15" aria-hidden="true" />
        <span>
          Backend write unavailable ({{ result.reason || 'Worksuite not bound' }}). You can retry directly with your browser session, copy the Markdown, or download a <code>.md</code> file.
        </span>
      </div>

      <div v-if="sessionError" class="ok-notice ok-notice--danger" role="alert">
        <AlertCircle :size="15" aria-hidden="true" />
        <span>{{ sessionError }}</span>
      </div>

      <div class="ok-md-header">
        <span class="ok-kr-meta" style="display:inline-flex;align-items:center;gap:5px;">
          <FileText :size="13" aria-hidden="true" />
          QBR Markdown Preview
        </span>
        <span class="ok-badge ok-tabular">{{ markdownText().length }} chars</span>
      </div>

      <pre class="ok-md-preview">{{ markdownText() }}</pre>

      <div class="ok-modal-actions">
        <button
          v-if="!result.available && !sessionDoc"
          class="k-btn k-btn--primary"
          type="button"
          :disabled="publishingSession"
          @click="publishWithSession"
        >
          <Upload :size="14" aria-hidden="true" />
          {{ publishingSession ? 'Publishing…' : 'Publish with your session' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="copyMarkdown">
          <component :is="copied ? Check : Copy" :size="14" aria-hidden="true" />
          {{ copied ? 'Copied' : 'Copy Markdown' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="downloadMd">
          <Download :size="14" aria-hidden="true" />
          Download .md
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="emit('close')">
          Done
        </button>
      </div>
    </div>
  </ModalDialog>
</template>
