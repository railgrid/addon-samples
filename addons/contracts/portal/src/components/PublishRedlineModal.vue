<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { Copy, Download, FileText, Send } from 'lucide-vue-next'
import { computed, reactive, ref, watch } from 'vue'
import { formatCents, type Agreement, type IntegrationsResponse } from '../addon'
import { errorMessage, parseResult, type ContractsAPI } from '../api'
import type { ContractsContext } from '../context'
import { downloadTextFile, type CRMMatch, type InvoicingMatch } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  api: ContractsAPI
  ctx: ContractsContext
  agreement: Agreement | null
  integrations: IntegrationsResponse | null
  crmMatch?: CRMMatch | null
  invoicingMatch?: InvoicingMatch | null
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
  redlineSummary: '',
  riskNotes: '',
  includeBody: true,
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

const commercialContextNote = computed(() => {
  const parts: string[] = []
  if (props.crmMatch) {
    const a = props.crmMatch.account
    parts.push(
      `- **CRM Account:** ${a.displayName} (${a.tier} tier, live ARR $${props.crmMatch.liveARRDollars.toLocaleString('en-US')}, open pipeline ${formatCents(props.crmMatch.openPipelineCents, 'USD')})`,
    )
    if (props.crmMatch.deals.length > 0) {
      parts.push(
        `- **Linked Deals:** ${props.crmMatch.deals.map(d => `${d.displayName} [${d.stage}, ${formatCents(d.amountCents, d.currency)}]`).join('; ')}`,
      )
    }
  }
  if (props.invoicingMatch) {
    const m = props.invoicingMatch
    parts.push(
      `- **Invoicing AR (${m.customer.displayName}):** status \`${m.arStatus}\`, open balance ${formatCents(m.openBalanceCents, m.customer.currency)}, collected ${formatCents(m.totalPaidCents, m.customer.currency)}${m.overdueCount > 0 ? ` (${m.overdueCount} overdue)` : ''}`,
    )
  }
  return parts.join('\n')
})

watch(
  () => props.open,
  isOpen => {
    if (!isOpen || !props.agreement) return
    formError.value = null
    fallback.value = null
    showInputsWithFallback.value = false
    const libs = props.integrations?.worksuite.libraries ?? []
    form.library = libs[0]?.name || 'default'
    form.title = `Redline & Contract Summary: ${props.agreement.spec?.title || props.agreement.metadata.name}`
    form.redlineSummary = ''
    form.riskNotes = ''
    form.includeBody = true
  },
)

async function submitPublish(): Promise<void> {
  if (!props.agreement || busy.value) return
  formError.value = null
  fallback.value = null
  busy.value = true
  try {
    const res = await props.api.publishRedlineDoc(props.agreement.metadata.name, {
      library: form.library || 'default',
      title: form.title.trim() || undefined,
      redlineSummary: form.redlineSummary.trim() || undefined,
      riskNotes: form.riskNotes.trim() || undefined,
      commercialNote: commercialContextNote.value || undefined,
      includeBody: form.includeBody,
    })
    if (!res.available) {
      fallback.value = {
        reason: res.reason || 'Worksuite is unavailable via the add-on service account.',
        library: res.library || 'default',
        document: res.document || `redline-${props.agreement.metadata.name}`,
        title: res.title || form.title.trim(),
        markdown: res.previewMarkdown || '',
      }
      return
    }
    toast('ok', `Published redline summary ${res.document} to Worksuite`)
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
    const result = await parseResult<{ document?: { name?: string; title?: string } }>(res)
    const createdName = result?.document?.name || fb.document
    toast('ok', `Published redline summary ${createdName} with your session`)
    emit('published', createdName)
    emit('close')
  } catch (err) {
    fb.sessionError = `Direct session publish failed: ${errorMessage(err)}. Copy or download the Markdown summary below.`
  } finally {
    sessionBusy.value = false
  }
}

async function copyMarkdown(): Promise<void> {
  if (!fallback.value?.markdown) return
  try {
    await navigator.clipboard.writeText(fallback.value.markdown)
    toast('ok', 'Copied Redline Summary Markdown')
  } catch {
    toast('error', 'Clipboard copy unavailable')
  }
}

function downloadMarkdown(): void {
  if (!fallback.value?.markdown) return
  const filename = `${fallback.value.document || 'redline-summary'}.md`
  downloadTextFile(fallback.value.markdown, filename, 'text/markdown;charset=utf-8')
  toast('ok', `Downloaded ${filename}`)
}
</script>

<template>
  <ModalDialog
    :open="open"
    panel-class="ct-modal-panel"
    size="lg"
    title="Publish Redline & Summary to Worksuite"
    description="Compiles commercial terms, SHA-256 signature verification, CRM/AR correlation, and legal redline notes into a Worksuite Document."
    :busy="busy || sessionBusy"
    @close="emit('close')"
  >
    <div class="ct-modal-body">
      <div v-if="!fallback || showInputsWithFallback" class="ct-form-grid">
        <div class="ct-field">
          <label class="ct-field-label">Worksuite Library</label>
          <FormSelect v-model="form.library" :options="libraryOptions" aria-label="Worksuite Library" />
        </div>
        <div class="ct-field">
          <label class="ct-field-label" for="ct-redline-title">Document Title</label>
          <input id="ct-redline-title" v-model="form.title" type="text" class="k-input" />
        </div>
        <div class="ct-field ct-form-full">
          <label class="ct-field-label" for="ct-redline-summary">Redline &amp; Clause Review Summary</label>
          <textarea
            id="ct-redline-summary"
            v-model="form.redlineSummary"
            class="k-input"
            rows="3"
            placeholder="Summarize negotiated clause edits, liability caps, SLA carve-outs, or payment term exceptions…"
          />
        </div>
        <div class="ct-field ct-form-full">
          <label class="ct-field-label" for="ct-redline-risks">Legal &amp; Deal-Desk Risk Notes</label>
          <textarea
            id="ct-redline-risks"
            v-model="form.riskNotes"
            class="k-input"
            rows="3"
            placeholder="- [ ] Confirm 60-day renewal opt-out notice&#10;- [ ] Validate SOC 2 / GDPR sub-processor annex"
          />
        </div>
        <div class="ct-field ct-form-full">
          <label class="ct-notice" style="cursor: pointer">
            <input v-model="form.includeBody" type="checkbox" />
            <span>Include full contract Markdown body snapshot in Worksuite document</span>
          </label>
        </div>
      </div>

      <p v-if="formError" class="ct-inline-error" role="alert">{{ formError }}</p>

      <div v-if="fallback" class="ct-remediation-box" role="status">
        <div class="ct-remediation-head">
          <strong class="ct-remediation-title">Worksuite unavailable via add-on service account</strong>
          <div class="ct-remediation-actions">
            <button
              type="button"
              class="k-btn k-btn--text ct-btn-xs"
              @click="showInputsWithFallback = !showInputsWithFallback"
            >
              <span>{{ showInputsWithFallback ? 'Hide inputs' : 'Edit inputs' }}</span>
            </button>
            <button
              type="button"
              class="k-btn k-btn--primary ct-btn-xs"
              :disabled="sessionBusy"
              @click="publishWithUserSession"
            >
              <Send :size="11" aria-hidden="true" />
              <span>{{ sessionBusy ? 'Publishing…' : 'Publish with your session' }}</span>
            </button>
            <button type="button" class="k-btn k-btn--ghost ct-btn-xs" @click="copyMarkdown">
              <Copy :size="11" aria-hidden="true" />
              <span>Copy Markdown</span>
            </button>
            <button type="button" class="k-btn k-btn--ghost ct-btn-xs" @click="downloadMarkdown">
              <Download :size="11" aria-hidden="true" />
              <span>Download .md</span>
            </button>
          </div>
        </div>
        <p class="ct-subtitle" style="margin: 0">{{ fallback.reason }}</p>
        <p v-if="fallback.sessionError" class="ct-inline-error" role="alert">{{ fallback.sessionError }}</p>
        <textarea
          readonly
          class="k-input ct-code-preview"
          :value="fallback.markdown"
          aria-label="Redline Summary Markdown Preview"
        />
      </div>
    </div>

    <template #footer>
      <div class="ct-modal-footer">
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
