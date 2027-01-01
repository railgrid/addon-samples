<script setup lang="ts">
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { AlertCircle, Check, CheckCircle2, Copy, Upload } from 'lucide-vue-next'
import { ref, watch } from 'vue'
import type { MeetingDocResult } from '../addon'
import type { SchedulerContext } from '../context'
import { publishWorksuiteDocWithSession } from '../lib/railgridIntegrations'

const props = defineProps<{
  result: MeetingDocResult | null
  ctx: SchedulerContext
}>()

const emit = defineEmits<{
  close: []
  published: [documentName: string, library: string]
}>()

const publishing = ref(false)
const sessionError = ref('')
const sessionSuccess = ref<{ documentName: string; library: string } | null>(null)
const copied = ref(false)

watch(
  () => props.result,
  () => {
    publishing.value = false
    sessionError.value = ''
    sessionSuccess.value = null
    copied.value = false
  },
)

async function publishWithSession() {
  if (!props.result?.previewMarkdown) return
  publishing.value = true
  sessionError.value = ''
  try {
    const res = await publishWorksuiteDocWithSession(props.ctx, {
      library: props.result.library || 'default',
      title: props.result.title,
      markdown: props.result.previewMarkdown,
    })
    if (res.ok && res.documentName) {
      sessionSuccess.value = { documentName: res.documentName, library: res.library }
      toast('ok', `Published "${props.result.title}" with your session.`)
      emit('published', res.documentName, res.library)
    } else {
      sessionError.value = res.error || 'Could not publish document with your session.'
    }
  } finally {
    publishing.value = false
  }
}

async function copyMarkdown() {
  if (!props.result?.previewMarkdown) return
  try {
    await navigator.clipboard.writeText(props.result.previewMarkdown)
    copied.value = true
    toast('ok', 'Meeting notes Markdown copied.')
    setTimeout(() => (copied.value = false), 1800)
  } catch {
    toast('error', 'Clipboard unavailable; select and copy from the preview below.')
  }
}
</script>

<template>
  <ModalDialog
    :open="!!result"
    :title="result?.available || sessionSuccess ? 'Worksuite Meeting Notes created' : 'Meeting Notes Preview (Worksuite fallback)'"
    size="md"
    @close="emit('close')"
  >
    <div v-if="result" class="sc-app" style="padding-bottom: 0; gap: 12px;">
      <div
        class="sc-notice"
        :class="result.available || sessionSuccess ? 'sc-notice--success' : ''"
      >
        <CheckCircle2 v-if="result.available || sessionSuccess" :size="14" />
        <AlertCircle v-else :size="14" />
        <span v-if="sessionSuccess">
          Published document <strong>{{ sessionSuccess.documentName }}</strong> in library <code>{{ sessionSuccess.library }}</code> via your user session.
        </span>
        <span v-else-if="result.available">
          Saved document <strong>{{ result.documentName }}</strong> in library <code>{{ result.library }}</code>.
        </span>
        <span v-else>
          {{ result.reason || 'Worksuite add-on call was unavailable. You can publish directly with your session or copy the Markdown below.' }}
        </span>
      </div>

      <div v-if="sessionError" class="sc-notice sc-notice--danger">
        <AlertCircle :size="14" />
        <span>{{ sessionError }}</span>
      </div>

      <div v-if="result.previewMarkdown" class="sc-doc-preview">{{ result.previewMarkdown }}</div>

      <div class="sc-modal-footer" style="justify-content: space-between; flex-wrap: wrap;">
        <div class="sc-actions">
          <button
            v-if="result.previewMarkdown"
            class="k-btn k-btn--ghost sc-icon-btn"
            type="button"
            @click="copyMarkdown"
          >
            <Check v-if="copied" :size="12" />
            <Copy v-else :size="12" />
            {{ copied ? 'Copied' : 'Copy Markdown' }}
          </button>
          <button
            v-if="!result.available && !sessionSuccess && result.previewMarkdown"
            class="k-btn k-btn--primary sc-icon-btn"
            type="button"
            :disabled="publishing"
            @click="publishWithSession"
          >
            <Upload :size="12" />
            {{ publishing ? 'Publishing...' : 'Publish with your session' }}
          </button>
        </div>
        <button class="k-btn k-btn--ghost" type="button" @click="emit('close')">Done</button>
      </div>
    </div>
  </ModalDialog>
</template>
