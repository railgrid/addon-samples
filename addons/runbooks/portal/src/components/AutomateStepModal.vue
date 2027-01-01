<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { Copy, Download, ShieldCheck, Workflow } from 'lucide-vue-next'
import { computed, reactive, ref, watch } from 'vue'
import type { AutomateStepWorkItemResult, IntegrationsResponse, Runbook, TargetKind } from '../addon'
import { errorMessage, type RunbooksAPI } from '../api'
import { downloadTextFile } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  api: RunbooksAPI
  runbook: Runbook | null
  initialStepId?: string
  targetKind?: TargetKind
  targetName?: string
  integrations: IntegrationsResponse | null
}>()

const emit = defineEmits<{
  close: []
  created: [res: AutomateStepWorkItemResult]
}>()

const busy = ref(false)
const formError = ref<string | null>(null)
const remediation = ref<AutomateStepWorkItemResult | null>(null)
const showInputsWithRemediation = ref(false)
const previewFormat = ref<'yaml' | 'json'>('yaml')

const form = reactive({
  stepId: '',
  pipelineRef: '',
  title: '',
  notes: '',
})

const stepOptions = computed<FormSelectOption[]>(() =>
  (props.runbook?.spec?.steps ?? []).map((s, i) => ({
    value: s.id,
    label: `${i + 1}. ${s.title}`,
  })),
)

const pipelineOptions = computed<FormSelectOption[]>(() => {
  const pipes = props.integrations?.factory.pipelines ?? []
  if (pipes.length === 0) {
    return [{ value: '', label: 'Auto / No Factory pipelines discovered' }]
  }
  return pipes.map(p => ({
    value: p.name,
    label: p.displayName ? `${p.displayName} (${p.name})` : p.name,
  }))
})

watch(
  () => [props.open, props.initialStepId, props.runbook?.metadata.name],
  ([isOpen]) => {
    if (!isOpen || !props.runbook) return
    formError.value = null
    remediation.value = null
    showInputsWithRemediation.value = false
    previewFormat.value = 'yaml'
    const steps = props.runbook.spec?.steps ?? []
    const chosen = steps.find(s => s.id === props.initialStepId) ?? steps[0]
    form.stepId = chosen?.id ?? ''
    form.pipelineRef = props.integrations?.factory.pipelines?.[0]?.name ?? ''
    form.title = chosen ? `Automate runbook step: ${chosen.title} (${props.runbook.spec?.service ?? ''})` : ''
    form.notes = ''
  },
)

watch(
  () => form.stepId,
  stepId => {
    if (!props.open || !props.runbook) return
    const step = props.runbook.spec?.steps?.find(s => s.id === stepId)
    if (step) {
      form.title = `Automate runbook step: ${step.title} (${props.runbook.spec?.service ?? ''})`
    }
  },
)

const manifestPreview = computed(() => {
  if (!remediation.value) return ''
  return previewFormat.value === 'yaml'
    ? remediation.value.manifestYAML || ''
    : remediation.value.manifestJSON || ''
})

async function submitAutomate(): Promise<void> {
  if (!props.runbook || busy.value) return
  formError.value = null
  remediation.value = null
  busy.value = true
  try {
    const res = await props.api.automateStepWorkItem(props.runbook.metadata.name, {
      stepId: form.stepId || undefined,
      pipelineRef: form.pipelineRef || undefined,
      title: form.title.trim() || undefined,
      notes: form.notes.trim() || undefined,
      targetKind: props.targetKind,
      targetName: props.targetName,
    })
    if (!res.available || !res.created) {
      remediation.value = res
      return
    }
    toast('ok', `Created Draft Factory WorkItem ${res.workItem}`)
    emit('created', res)
    emit('close')
  } catch (err) {
    formError.value = errorMessage(err)
  } finally {
    busy.value = false
  }
}

async function copyManifest(): Promise<void> {
  if (!manifestPreview.value) return
  try {
    await navigator.clipboard.writeText(manifestPreview.value)
    toast('ok', `Copied Draft WorkItem ${previewFormat.value.toUpperCase()}`)
  } catch {
    toast('error', 'Clipboard copy unavailable')
  }
}

function downloadManifest(): void {
  if (!manifestPreview.value) return
  const ext = previewFormat.value === 'yaml' ? 'yaml' : 'json'
  const filename = `factory-draft-${form.stepId || 'step'}.${ext}`
  downloadTextFile(
    manifestPreview.value,
    filename,
    ext === 'yaml' ? 'application/yaml;charset=utf-8' : 'application/json;charset=utf-8',
  )
  toast('ok', `Downloaded ${filename}`)
}
</script>

<template>
  <ModalDialog
    :open="open"
    :teleport-to="false"
    size="md"
    title="Automate Runbook Step → Factory Draft"
    description="Creates a strictly Draft-state Factory WorkItem so an engineer reviews automation before execution."
    :busy="busy"
    @close="emit('close')"
  >
    <div class="rb-modal-body">
      <div class="rb-safety-banner">
        <ShieldCheck :size="14" aria-hidden="true" />
        <span>
          <strong>Draft-only safety contract:</strong> WorkItems are strictly created with <code>spec.state: "Draft"</code> (never <code>"Active"</code>).
        </span>
      </div>

      <div v-if="!remediation || showInputsWithRemediation" class="rb-form-grid">
        <div class="rb-field">
          <label class="rb-field-label">Manual Step to Automate</label>
          <FormSelect v-model="form.stepId" :options="stepOptions" aria-label="Step to automate" size="sm" />
        </div>
        <div class="rb-field">
          <label class="rb-field-label">Factory Pipeline</label>
          <FormSelect v-model="form.pipelineRef" :options="pipelineOptions" aria-label="Factory Pipeline" size="sm" />
        </div>
        <div class="rb-field rb-field--full">
          <label class="rb-field-label" for="rb-auto-title">WorkItem Title</label>
          <input id="rb-auto-title" v-model="form.title" type="text" class="k-input" />
        </div>
        <div class="rb-field rb-field--full">
          <label class="rb-field-label" for="rb-auto-notes">SRE Automation Requirements (optional)</label>
          <textarea
            id="rb-auto-notes"
            v-model="form.notes"
            class="k-input rb-textarea"
            placeholder="Include idempotency checks, dry-run flags, target Edge constraints, or rollback verification…"
          />
        </div>
      </div>

      <p v-if="formError" class="rb-inline-error" role="alert">{{ formError }}</p>

      <div v-if="remediation" class="rb-remediation-box" role="status">
        <div class="rb-remediation-head">
          <strong class="rb-remediation-title">
            {{ remediation.schemaLag ? 'Factory CRD Schema Lag — Copyable Draft Manifest' : 'Factory Unavailable — Copyable Draft Manifest' }}
          </strong>
          <div class="rb-remediation-actions">
            <button
              type="button"
              class="k-btn k-btn--text rb-btn-xs"
              @click="showInputsWithRemediation = !showInputsWithRemediation"
            >
              <span>{{ showInputsWithRemediation ? 'Hide inputs' : 'Edit inputs' }}</span>
            </button>
            <div class="rb-seg-group" role="tablist" aria-label="Manifest format">
              <button
                type="button"
                class="rb-seg-btn"
                :class="{ 'is-active': previewFormat === 'yaml' }"
                role="tab"
                :aria-selected="previewFormat === 'yaml'"
                @click="previewFormat = 'yaml'"
              >YAML</button>
              <button
                type="button"
                class="rb-seg-btn"
                :class="{ 'is-active': previewFormat === 'json' }"
                role="tab"
                :aria-selected="previewFormat === 'json'"
                @click="previewFormat = 'json'"
              >JSON</button>
            </div>
            <button type="button" class="k-btn k-btn--ghost rb-btn-xs" @click="copyManifest">
              <Copy :size="11" aria-hidden="true" />
              <span>Copy {{ previewFormat.toUpperCase() }}</span>
            </button>
            <button type="button" class="k-btn k-btn--ghost rb-btn-xs" @click="downloadManifest">
              <Download :size="11" aria-hidden="true" />
              <span>Download</span>
            </button>
          </div>
        </div>
        <p class="rb-muted" style="margin: 0">{{ remediation.remediation || remediation.reason }}</p>
        <pre class="rb-code-preview">{{ manifestPreview }}</pre>
      </div>
    </div>

    <template #footer>
      <div class="rb-modal-footer">
        <button type="button" class="k-btn k-btn--ghost" :disabled="busy" @click="emit('close')">Cancel</button>
        <button type="button" class="k-btn k-btn--primary" :disabled="busy || !form.stepId" @click="submitAutomate">
          <Workflow :size="13" aria-hidden="true" />
          <span>{{ busy ? 'Creating Draft…' : 'Create Draft WorkItem' }}</span>
        </button>
      </div>
    </template>
  </ModalDialog>
</template>
