<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { Copy, Download, FileText, Send } from 'lucide-vue-next'
import { computed, reactive, ref, watch } from 'vue'
import type { ExecutionDetailResponse, IntegrationsResponse } from '../addon'
import { endpointResult, errorMessage, type RunbooksAPI } from '../api'
import type { RunbooksContext } from '../context'
import { downloadTextFile } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  api: RunbooksAPI
  ctx: RunbooksContext
  detail: ExecutionDetailResponse | null
  integrations: IntegrationsResponse | null
}>()

const emit = defineEmits<{
  close: []
  published: [docName: string]
}>()

const busy = ref(false)
const sessionBusy = ref(false)
const formError = ref<string | null>(null)
const showInputsWithFallback = ref(false)
const fallback = ref<{
  reason: string
  library: string
  document: string
  title: string
  markdown: string
  sessionError?: string
} | null>(null)

const form = reactive({
  library: 'default',
  title: '',
  rootCause: '',
  followUpActions: '',
  includeCommands: true,
})

const libraryOptions = computed<FormSelectOption[]>(() => {
  const libs = props.integrations?.worksuite.libraries ?? []
  const opts: FormSelectOption[] = [{ value: 'default', label: 'default (Workspace Library)' }]
  for (const l of libs) {
    if (l.name && l.name !== 'default') {
      opts.push({ value: l.name, label: l.title ? `${l.title} (${l.name})` : l.name })
    }
  }
  return opts
})

watch(
  () => props.open,
  isOpen => {
    if (!isOpen || !props.detail) return
    formError.value = null
    fallback.value = null
    showInputsWithFallback.value = false
    const libs = props.integrations?.worksuite.libraries ?? []
    form.library = libs[0]?.name || 'default'
    form.title = `Post-Execution Audit Report: ${props.detail.execution.spec?.title ?? props.detail.execution.metadata.name}`
    form.rootCause = props.detail.execution.spec?.summary ?? ''
    form.followUpActions = ''
    form.includeCommands = true
  },
)

async function submitPublish(): Promise<void> {
  if (!props.detail || busy.value) return
  formError.value = null
  fallback.value = null
  busy.value = true
  try {
    const res = await props.api.publishAuditDoc(props.detail.execution.metadata.name, {
      library: form.library || 'default',
      title: form.title.trim() || undefined,
      rootCause: form.rootCause.trim() || undefined,
      followUpActions: form.followUpActions.trim() || undefined,
      includeCommands: form.includeCommands,
    })
    if (!res.available) {
      fallback.value = {
        reason: res.reason || 'Worksuite is unavailable via the add-on service account.',
        library: res.library || 'default',
        document: res.document || `audit-${props.detail.execution.metadata.name}`,
        title: res.title || form.title.trim(),
        markdown: res.previewMarkdown || '',
      }
      return
    }
    toast('ok', `Published audit report ${res.document} to Worksuite`)
    emit('published', res.document || '')
    emit('close')
  } catch (err) {
    formError.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function publishWithUserSession(): Promise<void> {
  const fb = fallback.value
  if (!fb || sessionBusy.value) return
  fb.sessionError = undefined
  sessionBusy.value = true
  try {
    const lib = encodeURIComponent(fb.library || 'default')
    const url = `/clusters/${encodeURIComponent(props.ctx.cluster)}/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/${lib}/create-document`
    const res = await props.ctx.fetch(url, {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        input: {
          name: fb.document,
          title: fb.title,
          markdown: fb.markdown,
        },
      }),
    })
    const result = await endpointResult<{ document?: { name?: string; title?: string } }>(res)
    const createdName = result?.document?.name || fb.document
    toast('ok', `Published audit report ${createdName} with your session`)
    emit('published', createdName)
    emit('close')
  } catch (err) {
    fb.sessionError = `Direct session publish failed: ${errorMessage(err)}. Copy or download the Markdown report below.`
  } finally {
    sessionBusy.value = false
  }
}

async function copyMarkdown(): Promise<void> {
  if (!fallback.value?.markdown) return
  try {
    await navigator.clipboard.writeText(fallback.value.markdown)
    toast('ok', 'Copied Audit Report Markdown')
  } catch {
    toast('error', 'Clipboard copy unavailable')
  }
}

function downloadMarkdown(): void {
  if (!fallback.value?.markdown) return
  const filename = `${fallback.value.document || 'audit-report'}.md`
  downloadTextFile(fallback.value.markdown, filename, 'text/markdown;charset=utf-8')
  toast('ok', `Downloaded ${filename}`)
}
</script>

<template>
  <ModalDialog
    :open="open"
    :teleport-to="false"
    size="md"
    title="Publish Post-Execution Audit Report"
    description="Compiles execution timings, SLA variance, approval overrides, and step logs into a Worksuite document."
    :busy="busy || sessionBusy"
    @close="emit('close')"
  >
    <div class="rb-modal-body">
      <div v-if="!fallback || showInputsWithFallback" class="rb-form-grid">
        <div class="rb-field">
          <label class="rb-field-label">Worksuite Library</label>
          <FormSelect v-model="form.library" :options="libraryOptions" aria-label="Worksuite Library" size="sm" />
        </div>
        <div class="rb-field">
          <label class="rb-field-label" for="rb-audit-title">Document Title</label>
          <input id="rb-audit-title" v-model="form.title" type="text" class="k-input" />
        </div>
        <div class="rb-field rb-field--full">
          <label class="rb-field-label" for="rb-audit-rc">Root Cause &amp; Contributing Factors</label>
          <textarea
            id="rb-audit-rc"
            v-model="form.rootCause"
            class="k-input rb-textarea"
            placeholder="Summarize the triggering failure, detection lag, and recovery effectiveness…"
          />
        </div>
        <div class="rb-field rb-field--full">
          <label class="rb-field-label" for="rb-audit-followup">Follow-Up &amp; Remediation Actions</label>
          <textarea
            id="rb-audit-followup"
            v-model="form.followUpActions"
            class="k-input rb-textarea"
            placeholder="- [ ] Automate DNS weight shift via Factory Draft&#10;- [ ] Tighten standby lag alert threshold"
          />
        </div>
        <div class="rb-field rb-field--full">
          <label class="rb-checkbox-row">
            <input v-model="form.includeCommands" type="checkbox" />
            <span>Include executed CLI commands and rollback guards in report</span>
          </label>
        </div>
      </div>

      <p v-if="formError" class="rb-inline-error" role="alert">{{ formError }}</p>

      <div v-if="fallback" class="rb-remediation-box" role="status">
        <div class="rb-remediation-head">
          <strong class="rb-remediation-title">Worksuite unavailable via add-on service account</strong>
          <div class="rb-remediation-actions">
            <button
              type="button"
              class="k-btn k-btn--text rb-btn-xs"
              @click="showInputsWithFallback = !showInputsWithFallback"
            >
              <span>{{ showInputsWithFallback ? 'Hide inputs' : 'Edit inputs' }}</span>
            </button>
            <button
              type="button"
              class="k-btn k-btn--primary rb-btn-xs"
              :disabled="sessionBusy"
              @click="publishWithUserSession"
            >
              <Send :size="11" aria-hidden="true" />
              <span>{{ sessionBusy ? 'Publishing…' : 'Publish with your session' }}</span>
            </button>
            <button type="button" class="k-btn k-btn--ghost rb-btn-xs" @click="copyMarkdown">
              <Copy :size="11" aria-hidden="true" />
              <span>Copy Markdown</span>
            </button>
            <button type="button" class="k-btn k-btn--ghost rb-btn-xs" @click="downloadMarkdown">
              <Download :size="11" aria-hidden="true" />
              <span>Download .md</span>
            </button>
          </div>
        </div>
        <p class="rb-muted" style="margin: 0">{{ fallback.reason }}</p>
        <p v-if="fallback.sessionError" class="rb-inline-error" role="alert">{{ fallback.sessionError }}</p>
        <textarea
          readonly
          class="k-input rb-code-preview"
          :value="fallback.markdown"
          aria-label="Audit Report Markdown Preview"
        />
      </div>
    </div>

    <template #footer>
      <div class="rb-modal-footer">
        <button type="button" class="k-btn k-btn--ghost" :disabled="busy || sessionBusy" @click="emit('close')">
          Cancel
        </button>
        <button type="button" class="k-btn k-btn--primary" :disabled="busy || sessionBusy" @click="submitPublish">
          <FileText :size="13" aria-hidden="true" />
          <span>{{ busy ? 'Publishing…' : 'Publish to Worksuite' }}</span>
        </button>
      </div>
    </template>
  </ModalDialog>
</template>
