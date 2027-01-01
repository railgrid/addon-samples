<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { Check, Copy, Download, FileText, Send } from 'lucide-vue-next'
import { ref, watch } from 'vue'
import { slugify, type WorksuitePRDResult } from '../addon'
import type { FeedbackContext } from '../context'
import { downloadTextFile } from '../lib/export'
import { publishWorksuiteDocDirect } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  ctx: FeedbackContext
  requestName: string
  result: WorksuitePRDResult | null
  busy: boolean
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
}>()

const copied = ref(false)
const sessionPublishing = ref(false)
const sessionError = ref<string | null>(null)
const sessionDocName = ref<string | null>(null)

watch(() => props.result, () => {
  sessionError.value = null
  sessionDocName.value = null
  copied.value = false
})

async function copyMarkdown() {
  const md = props.result?.previewMarkdown || ''
  if (!md) return
  try {
    await navigator.clipboard.writeText(md)
    copied.value = true
    toast('ok', 'PRD Markdown copied to clipboard.')
    setTimeout(() => { copied.value = false }, 2000)
  } catch {
    toast('error', 'Clipboard unavailable; use Download .md instead.')
  }
}

function downloadMd() {
  const md = props.result?.previewMarkdown || ''
  if (!md) return
  downloadTextFile(`prd-${slugify(props.requestName) || 'request'}.md`, md, 'text/markdown;charset=utf-8')
  toast('ok', 'Downloaded PRD Markdown file.')
}

async function publishWithSession() {
  if (!props.result) return
  sessionPublishing.value = true
  sessionError.value = null
  const docSlug = `prd-${slugify(props.requestName).slice(0, 48)}-${Date.now().toString(36).slice(-4)}`
  const out = await publishWorksuiteDocDirect(props.ctx, props.result.library || 'default', {
    name: docSlug,
    title: props.result.title,
    markdown: props.result.previewMarkdown,
  })
  sessionPublishing.value = false
  if (out.ok) {
    sessionDocName.value = out.docName || docSlug
    toast('ok', `Published PRD "${out.title}" to Worksuite with your session.`)
  } else {
    sessionError.value = out.error || 'Could not publish document to Worksuite with your session.'
  }
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="Generate PRD in Worksuite"
    description="Product Requirements Document compiled from demand metrics, CRM voters, and comments."
    size="lg"
    :busy="busy || sessionPublishing"
    @update:open="v => emit('update:open', v)"
  >
    <div v-if="busy" class="fb-modal-scope fb-modal-loading">
      Generating PRD Markdown and checking Worksuite…
    </div>
    <div v-else-if="result" class="fb-modal-scope fb-stack">
      <InlineNotification
        v-if="result.created && result.document"
        tone="success"
        :message="`Published to Worksuite document &quot;${result.document.name}&quot; in library &quot;${result.library}&quot;.`"
      />
      <InlineNotification
        v-else-if="sessionDocName"
        tone="success"
        :message="`Published with your session to Worksuite document &quot;${sessionDocName}&quot;.`"
      />
      <InlineNotification
        v-else
        tone="warning"
        :message="result.reason ? `${result.message} (${result.reason})` : result.message"
      />

      <InlineNotification
        v-if="sessionError"
        tone="error"
        :message="`Session publish failed: ${sessionError}`"
      />

      <div class="fb-row" style="justify-content: space-between;">
        <div class="fb-row" style="gap: 6px;">
          <FileText :size="14" class="fb-icon-accent" aria-hidden="true" />
          <strong class="fb-modal-doc-title">{{ result.title }}</strong>
        </div>
        <span class="fb-chip">library: {{ result.library || 'default' }}</span>
      </div>

      <pre class="fb-code-box">{{ result.previewMarkdown }}</pre>

      <div class="fb-modal-footer">
        <div class="fb-modal-footer-actions">
          <button
            v-if="!result.created && !sessionDocName"
            type="button"
            class="k-btn k-btn--primary"
            :disabled="sessionPublishing"
            @click="publishWithSession"
          >
            <Send :size="13" aria-hidden="true" />
            {{ sessionPublishing ? 'Publishing…' : 'Publish with your session' }}
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="copyMarkdown">
            <Check v-if="copied" :size="13" aria-hidden="true" />
            <Copy v-else :size="13" aria-hidden="true" />
            {{ copied ? 'Copied' : 'Copy Markdown' }}
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="downloadMd">
            <Download :size="13" aria-hidden="true" />
            Download .md
          </button>
        </div>
        <button type="button" class="k-btn k-btn--ghost" @click="emit('update:open', false)">Close</button>
      </div>
    </div>
  </ModalDialog>
</template>
