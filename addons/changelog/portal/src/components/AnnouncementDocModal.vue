<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { useToast } from '@portal/portalkit/toast'
import { Check, Copy, Download, FileText, Send } from 'lucide-vue-next'
import { ref, watch } from 'vue'
import { slugify, type AnnouncementDocResult } from '../addon'
import type { ChangelogContext } from '../context'
import { downloadTextFile } from '../lib/export'
import { publishAnnouncementDocDirect } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  ctx: ChangelogContext
  releaseName: string
  result: AnnouncementDocResult | null
  busy: boolean
}>()

const emit = defineEmits<{
  close: []
}>()

const { toast } = useToast()
const copied = ref(false)
const sessionPublishing = ref(false)
const sessionError = ref<string | null>(null)
const sessionDocName = ref<string | null>(null)

watch(() => props.result, () => {
  copied.value = false
  sessionError.value = null
  sessionDocName.value = null
})

async function copyMarkdown(): Promise<void> {
  const md = props.result?.previewMarkdown || ''
  if (!md) return
  try {
    await navigator.clipboard.writeText(md)
    copied.value = true
    toast('ok', 'Announcement Markdown copied to clipboard.')
    setTimeout(() => { copied.value = false }, 2000)
  } catch {
    toast('error', 'Clipboard unavailable; use Download .md instead.')
  }
}

function downloadMd(): void {
  const md = props.result?.previewMarkdown || ''
  if (!md) return
  downloadTextFile(`announcement-${slugify(props.releaseName) || 'release'}.md`, md, 'text/markdown;charset=utf-8')
  toast('ok', 'Downloaded announcement Markdown.')
}

async function publishWithSession(): Promise<void> {
  if (!props.result) return
  sessionPublishing.value = true
  sessionError.value = null
  const docSlug = `launch-${slugify(props.releaseName).slice(0, 44)}-${Date.now().toString(36).slice(-4)}`
  const out = await publishAnnouncementDocDirect(props.ctx, props.result.library || 'default', {
    name: docSlug,
    title: props.result.title,
    markdown: props.result.previewMarkdown,
  })
  sessionPublishing.value = false
  if (out.ok) {
    sessionDocName.value = out.docName || docSlug
    toast('ok', `Published "${out.title}" to Worksuite with your session.`)
  } else {
    sessionError.value = out.error || 'Could not publish document to Worksuite with your session.'
  }
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="Publish Launch Announcement to Worksuite"
    description="Formatted launch announcement compiled from release notes, metrics, and linked PRs."
    size="lg"
    panel-class="cl-modal-panel"
    :busy="busy || sessionPublishing"
    @close="emit('close')"
  >
    <div v-if="busy" class="cl-modal-body cl-modal-loading">
      Generating announcement Markdown and checking Worksuite…
    </div>
    <div v-else-if="result" class="cl-modal-body">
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

      <div class="cl-doc-head">
        <div class="cl-row-sm" style="min-width: 0;">
          <FileText :size="14" class="cl-icon-accent" aria-hidden="true" />
          <strong class="cl-doc-title">{{ result.title }}</strong>
        </div>
        <span class="cl-badge">library: {{ result.library || 'default' }}</span>
      </div>

      <pre class="cl-code-box">{{ result.previewMarkdown }}</pre>

      <div class="cl-modal-footer-bar cl-modal-footer-bar--nowrap">
        <div class="cl-modal-footer-actions">
          <button
            v-if="!result.created && !sessionDocName"
            type="button"
            class="k-btn k-btn--primary"
            :disabled="sessionPublishing"
            @click="publishWithSession"
          >
            <Send :size="13" aria-hidden="true" />
            <span>{{ sessionPublishing ? 'Publishing…' : 'Publish with your session' }}</span>
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="copyMarkdown">
            <Check v-if="copied" :size="13" aria-hidden="true" />
            <Copy v-else :size="13" aria-hidden="true" />
            <span>{{ copied ? 'Copied' : 'Copy Markdown' }}</span>
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="downloadMd">
            <Download :size="13" aria-hidden="true" />
            <span>Download .md</span>
          </button>
        </div>
        <button type="button" class="k-btn k-btn--ghost" @click="emit('close')">Close</button>
      </div>
    </div>
  </ModalDialog>
</template>
