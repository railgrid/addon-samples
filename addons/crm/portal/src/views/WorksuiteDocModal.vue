<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { toast } from '@portal/portalkit/toast'
import { Check, Copy, FileText, Upload, X } from 'lucide-vue-next'
import { ref, watch } from 'vue'
import type { CreatedDocRef, WorksuiteDocResult } from '../addon'
import type { CrmContext } from '../context'
import { publishWorksuiteDocWithSession } from '../lib/railgridIntegrations'

const props = defineProps<{
  result: WorksuiteDocResult | null
  ctx?: CrmContext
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
  () => props.result,
  () => {
    copied.value = false
    publishingSession.value = false
    sessionError.value = ''
    sessionDoc.value = null
    sessionLibrary.value = ''
  },
)

async function copyMarkdown() {
  if (!props.result?.markdown) return
  try {
    await navigator.clipboard.writeText(props.result.markdown)
    copied.value = true
    toast('ok', 'Markdown copied to clipboard.')
    setTimeout(() => { copied.value = false }, 2000)
  } catch {
    toast('error', 'Clipboard copy failed — select text manually.')
  }
}

async function publishWithSession() {
  if (!props.result || !props.ctx) return
  publishingSession.value = true
  sessionError.value = ''
  try {
    const out = await publishWorksuiteDocWithSession(props.ctx, {
      library: props.result.library || 'default',
      title: props.result.title,
      markdown: props.result.markdown,
    })
    if (!out.ok || !out.document) {
      const codeHint = out.status ? ` (HTTP ${out.status})` : ''
      sessionError.value = `Could not publish with your session${codeHint}: ${out.error || 'unavailable'}. Use Copy Markdown to save manually.`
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
  <div v-if="result" class="crm-modal-backdrop" role="dialog" aria-modal="true" :aria-label="result.title" @click.self="emit('close')">
    <div class="crm-modal crm-modal--wide">
      <div class="crm-modal__header">
        <div>
          <h3 class="crm-modal__title"><FileText :size="16" aria-hidden="true" /> {{ result.title }}</h3>
          <p class="crm-muted">
            <template v-if="sessionDoc">
              Published with your session to library <code>{{ sessionLibrary }}</code> as <code>{{ sessionDoc.name }}</code>
            </template>
            <template v-else-if="result.available && result.document">
              Published to Worksuite library <code>{{ result.library }}</code> as <code>{{ result.document.name }}</code>
            </template>
            <template v-else>
              Worksuite preview mode ({{ result.reason || 'library unavailable' }})
            </template>
          </p>
        </div>
        <button class="k-btn k-btn--text" type="button" aria-label="Close" @click="emit('close')">
          <X :size="16" aria-hidden="true" />
        </button>
      </div>

      <InlineNotification
        v-if="sessionDoc"
        tone="success"
        :message="`Published '${sessionDoc.title}' (${sessionDoc.name}) to Worksuite with your session and logged a timeline note.`"
      />
      <InlineNotification
        v-else-if="result.available && result.document"
        tone="success"
        :message="`Created Worksuite document '${result.document.title}' (${result.document.name}) and logged a timeline note.`"
      />
      <InlineNotification
        v-else
        tone="info"
        :message="`Worksuite backend write unavailable (${result.reason || 'not bound'}). You can retry with your browser session or copy the formatted Markdown below.`"
      />
      <InlineNotification v-if="sessionError" tone="error" :message="sessionError" />

      <pre class="crm-markdown-preview">{{ result.markdown }}</pre>

      <div class="crm-modal__actions">
        <button
          v-if="!result.available && !sessionDoc && ctx"
          class="k-btn k-btn--ghost"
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
        <button class="k-btn k-btn--primary" type="button" @click="emit('close')">Done</button>
      </div>
    </div>
  </div>
</template>
