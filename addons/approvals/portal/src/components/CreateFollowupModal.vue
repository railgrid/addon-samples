<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { AlertTriangle, CheckCircle2, Copy, Download, Loader2, Workflow } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import type { ApprovalRequest, CreateFollowupWorkItemResult, FactoryPipelineSummary } from '../addon'
import { errorMessage, type ApprovalsAPI } from '../api'
import { triggerTextDownload } from '../lib/csv'
import { copyToClipboard } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  api: ApprovalsAPI
  request: ApprovalRequest | null
  pipelines: ReadonlyArray<FactoryPipelineSummary>
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  created: [workItemName: string, pipelineRef: string]
}>()

const title = ref('')
const pipelineRef = ref('')
const notes = ref('')
const formatTab = ref<'yaml' | 'json'>('yaml')
const showInputs = ref(true)
const submitting = ref(false)
const error = ref<string | null>(null)
const copied = ref(false)
const result = ref<CreateFollowupWorkItemResult | null>(null)

const pipelineOptions = computed(() =>
  props.pipelines.map(p => ({
    value: p.name,
    label: p.displayName ? `${p.displayName} (${p.name})` : p.name,
  })),
)

watch(
  () => props.open,
  isOpen => {
    if (!isOpen) return
    title.value = props.request
      ? `Follow-up: ${props.request.spec?.title || props.request.metadata.name} (${props.request.spec?.category || 'approval'})`
      : ''
    pipelineRef.value = props.pipelines[0]?.name || ''
    notes.value = ''
    formatTab.value = 'yaml'
    showInputs.value = true
    error.value = null
    copied.value = false
    result.value = null
  },
)

const activeManifest = computed(() =>
  formatTab.value === 'yaml' ? result.value?.manifestYAML ?? '' : result.value?.manifestJSON ?? '',
)

async function submit() {
  if (!props.request) return
  submitting.value = true
  error.value = null
  try {
    const res = await props.api.createFollowupWorkItem(props.request.metadata.name, {
      pipelineRef: pipelineRef.value.trim() || undefined,
      title: title.value.trim() || undefined,
      notes: notes.value.trim() || undefined,
    })
    result.value = res
    showInputs.value = false
    if (res.available && res.created && res.workItem) {
      emit('created', res.workItem, res.pipelineRef || pipelineRef.value)
    }
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    submitting.value = false
  }
}

async function copyManifest() {
  if (!activeManifest.value) return
  if (await copyToClipboard(activeManifest.value)) {
    copied.value = true
    setTimeout(() => { copied.value = false }, 2000)
  }
}

function downloadManifest() {
  if (!activeManifest.value) return
  const ext = formatTab.value
  const base = (props.request?.metadata.name || 'followup').replace(/[^a-z0-9-_]+/gi, '-')
  triggerTextDownload(`${base}-draft-workitem.${ext}`, activeManifest.value, ext === 'json' ? 'application/json' : 'text/yaml')
}

function close() {
  emit('update:open', false)
}
</script>

<template>
  <ModalDialog
    :open="open"
    size="lg"
    panel-class="ap-modal-scope"
    title="Create Draft Follow-up in Factory"
    description="Follow-up WorkItems are strictly created with spec.state: Draft so stakeholders review scope before autonomous runs begin."
    @close="close"
  >
    <div class="ap-modal-stack">
      <div v-if="error" class="ap-notice ap-notice--danger">
        <AlertTriangle :size="14" aria-hidden="true" />
        <span>{{ error }}</span>
      </div>

      <div v-if="result?.created" class="ap-notice ap-notice--success">
        <CheckCircle2 :size="15" aria-hidden="true" />
        <span>
          Created Draft WorkItem <code>{{ result.workItem }}</code> on pipeline
          <code>{{ result.pipelineRef }}</code> (<code>state: Draft</code>).
        </span>
      </div>

      <div v-else-if="result && !result.available" class="ap-notice ap-notice--warning">
        <AlertTriangle :size="15" aria-hidden="true" />
        <div class="ap-notice__body">
          <strong>{{ result.schemaLag ? 'Factory CRD schema lag detected (Draft state rejected).' : 'Factory WorkItem creation unavailable.' }}</strong>
          <span>{{ result.remediation || result.reason }}</span>
        </div>
        <button class="k-btn k-btn--text ap-btn-inline" type="button" @click="showInputs = !showInputs">
          {{ showInputs ? 'Hide inputs' : 'Edit inputs' }}
        </button>
      </div>

      <div v-if="showInputs" class="ap-form-grid">
        <div class="ap-field ap-field--full">
          <label class="ap-field-label" for="ap-wi-title">WorkItem Title</label>
          <input id="ap-wi-title" v-model="title" class="k-input" placeholder="Follow-up task title" />
        </div>
        <div class="ap-field">
          <label class="ap-field-label" for="ap-wi-pipe">Factory Pipeline</label>
          <FormSelect
            v-if="pipelineOptions.length > 0"
            id="ap-wi-pipe"
            v-model="pipelineRef"
            :options="pipelineOptions"
            placeholder="Select pipeline"
          />
          <input v-else id="ap-wi-pipe" v-model="pipelineRef" class="k-input" placeholder="No workspace pipelines found" />
        </div>
        <div class="ap-field">
          <span class="ap-field-label">Safety Posture</span>
          <div class="ap-draft-lock">
            <span class="ap-pill ap-pill--sky">state: Draft (Locked)</span>
          </div>
        </div>
        <div class="ap-field ap-field--full">
          <label class="ap-field-label" for="ap-wi-notes">Provisioning / Remediation Notes (optional)</label>
          <textarea id="ap-wi-notes" v-model="notes" class="k-input" rows="2" placeholder="Specific access scopes, vendor PO details, or verification steps…" />
        </div>
      </div>

      <div v-if="result && (result.manifestYAML || result.manifestJSON)" class="ap-preview-box">
        <div class="ap-preview-box__head">
          <span class="ap-preview-box__title">
            <Workflow :size="13" aria-hidden="true" />
            Draft WorkItem Manifest
          </span>
          <div class="ap-tab-strip">
            <button
              type="button"
              class="ap-tab-btn"
              :class="{ 'ap-tab-btn--active': formatTab === 'yaml' }"
              @click="formatTab = 'yaml'"
            >
              YAML
            </button>
            <button
              type="button"
              class="ap-tab-btn"
              :class="{ 'ap-tab-btn--active': formatTab === 'json' }"
              @click="formatTab = 'json'"
            >
              JSON
            </button>
          </div>
        </div>
        <pre class="ap-preview-pre">{{ activeManifest }}</pre>
      </div>
    </div>

    <template #footer>
      <div class="ap-modal-footer-row">
        <button
          v-if="!result?.created"
          class="k-btn k-btn--primary"
          type="button"
          :disabled="submitting"
          @click="submit"
        >
          <Loader2 v-if="submitting" :size="13" class="ap-spin" aria-hidden="true" />
          <Workflow v-else :size="13" aria-hidden="true" />
          {{ submitting ? 'Creating Draft…' : result && !result.available ? 'Retry Draft Creation' : 'Create Draft WorkItem' }}
        </button>
        <button
          v-if="activeManifest"
          class="k-btn k-btn--ghost"
          type="button"
          @click="copyManifest"
        >
          <Copy :size="13" aria-hidden="true" />
          {{ copied ? 'Copied' : `Copy ${formatTab.toUpperCase()}` }}
        </button>
        <button
          v-if="activeManifest"
          class="k-btn k-btn--ghost"
          type="button"
          @click="downloadManifest"
        >
          <Download :size="13" aria-hidden="true" />
          Download
        </button>
        <button class="k-btn k-btn--ghost" type="button" @click="close">Close</button>
      </div>
    </template>
  </ModalDialog>
</template>
