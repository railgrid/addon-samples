<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { Check, Copy, ShieldCheck, Workflow } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import type { IntegrationResource, PromoteFactoryResult } from '../addon'

const props = defineProps<{
  open: boolean
  requestTitle: string
  pipelines: IntegrationResource[]
  busy: boolean
  result: PromoteFactoryResult | null
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  submit: [payload: { pipelineRef?: string; title?: string; notes?: string }]
}>()

const selectedPipeline = ref('')
const workTitle = ref('')
const notes = ref('')
const manifestFormat = ref<'yaml' | 'json'>('yaml')
const copied = ref(false)

watch(
  () => props.open,
  open => {
    if (open) {
      workTitle.value = props.requestTitle
      notes.value = ''
      copied.value = false
      if (!selectedPipeline.value && props.pipelines.length > 0) {
        selectedPipeline.value = props.pipelines[0].name
      }
    }
  },
)

const pipelineOptions = computed(() =>
  props.pipelines.map(p => ({
    value: p.name,
    label: p.displayName && p.displayName !== p.name ? `${p.displayName} (${p.name})` : p.name,
  })),
)

const activeManifest = computed(() => {
  if (!props.result) return ''
  return manifestFormat.value === 'yaml' ? (props.result.manifestYAML || '') : (props.result.manifestJSON || '')
})

async function copyManifest() {
  if (!activeManifest.value) return
  try {
    await navigator.clipboard.writeText(activeManifest.value)
    copied.value = true
    toast('ok', `Copied Draft WorkItem ${manifestFormat.value.toUpperCase()} manifest.`)
    setTimeout(() => { copied.value = false }, 2000)
  } catch {
    toast('error', 'Clipboard unavailable.')
  }
}

function submit() {
  emit('submit', {
    pipelineRef: selectedPipeline.value || undefined,
    title: workTitle.value.trim() || undefined,
    notes: notes.value.trim() || undefined,
  })
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="Promote to Factory (Draft Only)"
    description="Creates a parked Draft WorkItem so engineering reviews scope before autonomous PR execution."
    size="lg"
    :busy="busy"
    @update:open="v => emit('update:open', v)"
  >
    <div class="fb-modal-scope fb-stack">
      <div class="fb-safety-banner">
        <ShieldCheck :size="15" class="fb-icon-success" aria-hidden="true" />
        <span>Strictly creates <code>spec.state: "Draft"</code> — never auto-starts an <code>Active</code> autonomous run.</span>
      </div>

      <template v-if="result">
        <InlineNotification
          v-if="result.created"
          tone="success"
          :message="`Created Draft WorkItem &quot;${result.workItemRef}&quot; on pipeline &quot;${result.pipelineRef}&quot;.`"
        />
        <InlineNotification
          v-else-if="result.schemaLag"
          tone="warning"
          :message="result.remediation || result.message"
        />
        <InlineNotification
          v-else
          tone="warning"
          :message="result.reason ? `${result.message} (${result.reason})` : result.message"
        />

        <div v-if="result.manifestYAML || result.manifestJSON" class="fb-stack" style="gap: 8px;">
          <div class="fb-row" style="justify-content: space-between;">
            <div class="fb-row" style="gap: 6px;">
              <button
                type="button"
                class="fb-seg-btn"
                :class="{ 'fb-seg-btn--active': manifestFormat === 'yaml' }"
                @click="manifestFormat = 'yaml'"
              >
                YAML
              </button>
              <button
                type="button"
                class="fb-seg-btn"
                :class="{ 'fb-seg-btn--active': manifestFormat === 'json' }"
                @click="manifestFormat = 'json'"
              >
                JSON
              </button>
            </div>
            <button type="button" class="k-btn k-btn--ghost" @click="copyManifest">
              <Check v-if="copied" :size="13" aria-hidden="true" />
              <Copy v-else :size="13" aria-hidden="true" />
              {{ copied ? 'Copied' : 'Copy Draft Manifest' }}
            </button>
          </div>
          <pre class="fb-code-box">{{ activeManifest }}</pre>
        </div>

        <div class="fb-row" style="justify-content: flex-end;">
          <button type="button" class="k-btn k-btn--ghost" @click="emit('update:open', false)">Close</button>
        </div>
      </template>

      <form v-else class="fb-stack" @submit.prevent="submit">
        <div class="fb-field">
          <label class="fb-field-label">Factory Pipeline</label>
          <FormSelect
            v-if="pipelineOptions.length > 0"
            v-model="selectedPipeline"
            :options="pipelineOptions"
            placeholder="Select pipeline"
          />
          <input
            v-else
            v-model="selectedPipeline"
            class="k-input"
            placeholder="Optional pipeline name (Factory unbound — returns Draft manifest)"
          />
        </div>
        <div class="fb-field">
          <label class="fb-field-label" for="fac-title">WorkItem Title</label>
          <input id="fac-title" v-model="workTitle" class="k-input" required />
        </div>
        <div class="fb-field">
          <label class="fb-field-label" for="fac-notes">Engineering Notes (optional)</label>
          <textarea id="fac-notes" v-model="notes" class="k-input" rows="3" placeholder="Architecture constraints, linked docs, rollout notes…" />
        </div>
        <div class="fb-row" style="justify-content: flex-end;">
          <button type="button" class="k-btn k-btn--ghost" :disabled="busy" @click="emit('update:open', false)">Cancel</button>
          <button type="submit" class="k-btn k-btn--primary" :disabled="busy">
            <Workflow :size="13" aria-hidden="true" />
            {{ busy ? 'Promoting…' : 'Create Draft WorkItem' }}
          </button>
        </div>
      </form>
    </div>
  </ModalDialog>
</template>
