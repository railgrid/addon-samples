<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { ref } from 'vue'
import { NAME_PATTERN, newTelemetrySource, type ProviderKind } from '../addon'
import { errorMessage, type ObservabilityAPI } from '../api'
import { routePath } from '../routes'

const props = defineProps<{
  api: ObservabilityAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const name = ref('')
const displayName = ref('')
const provider = ref<ProviderKind>('mock')
const baseURL = ref('')
const secretRef = ref('')
const pollIntervalMinutes = ref(5)
const errors = ref<Record<string, string>>({})
const formError = ref('')
const submitting = ref(false)

const providerOptions = [
  { value: 'mock', label: 'Mock (built-in demo data)' },
  { value: 'prometheus', label: 'Prometheus HTTP API' },
  { value: 'datadog', label: 'Datadog REST API (v1/v2)' },
]

function validate(): boolean {
  const e: Record<string, string> = {}
  if (!NAME_PATTERN.test(name.value) || name.value.length > 63) {
    e.name = 'Lowercase letters, digits, and dashes only.'
  }
  if (provider.value === 'prometheus' && !baseURL.value.trim()) {
    e.baseURL = 'Prometheus requires a base URL.'
  }
  if (provider.value === 'datadog' && !secretRef.value.trim()) {
    e.secretRef = 'Datadog requires a secretRef in namespace default.'
  }
  if (!(pollIntervalMinutes.value >= 1 && pollIntervalMinutes.value <= 1440)) {
    e.pollIntervalMinutes = 'Must be between 1 and 1440 minutes.'
  }
  errors.value = e
  return Object.keys(e).length === 0
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  try {
    await props.api.createSource(newTelemetrySource({
      name: name.value,
      displayName: displayName.value,
      provider: provider.value,
      baseURL: baseURL.value,
      secretRef: secretRef.value,
      pollIntervalMinutes: pollIntervalMinutes.value,
    }))
    props.go(routePath({ page: 'source-detail', name: name.value }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `TelemetrySource ${name.value} already exists.` : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New telemetry source</h2>
      <p class="k-create-description">Connect a mock, Prometheus, or Datadog backend. Credentials stay in Secrets labeled railgrid.ai/owner=observability.</p>
    </header>
    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <div class="obs-field">
            <label class="obs-field-label" for="obs-src-name">Name</label>
            <input id="obs-src-name" v-model="name" class="k-input" placeholder="prod-prometheus" autocomplete="off" required />
            <span v-if="errors.name" class="obs-field-error" role="alert">{{ errors.name }}</span>
          </div>
          <div class="obs-field">
            <label class="obs-field-label" for="obs-src-display">Display name</label>
            <input id="obs-src-display" v-model="displayName" class="k-input" placeholder="Production Prometheus" />
          </div>
          <div class="obs-field">
            <label class="obs-field-label" for="obs-src-provider">Provider</label>
            <FormSelect id="obs-src-provider" v-model="provider" :options="providerOptions" />
          </div>
          <div v-if="provider !== 'mock'" class="obs-field">
            <label class="obs-field-label" for="obs-src-url">Base URL</label>
            <input id="obs-src-url" v-model="baseURL" class="k-input" :placeholder="provider === 'datadog' ? 'https://api.datadoghq.com' : 'https://prometheus.example.internal'" />
            <span v-if="errors.baseURL" class="obs-field-error" role="alert">{{ errors.baseURL }}</span>
          </div>
          <div v-if="provider !== 'mock'" class="obs-field">
            <label class="obs-field-label" for="obs-src-secret">Secret name (namespace default)</label>
            <input id="obs-src-secret" v-model="secretRef" class="k-input" placeholder="observability-datadog-creds" />
            <span class="obs-field-hint">Must include label railgrid.ai/owner=observability.</span>
            <span v-if="errors.secretRef" class="obs-field-error" role="alert">{{ errors.secretRef }}</span>
          </div>
          <div class="obs-field">
            <label class="obs-field-label" for="obs-src-poll">Poll interval (minutes)</label>
            <input id="obs-src-poll" v-model.number="pollIntervalMinutes" class="k-input" type="number" min="1" max="1440" />
            <span v-if="errors.pollIntervalMinutes" class="obs-field-error" role="alert">{{ errors.pollIntervalMinutes }}</span>
          </div>
          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>
      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('silences')" @click="go('silences', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
          {{ submitting ? 'Creating…' : 'Create source' }}
        </button>
      </div>
    </form>
  </section>
</template>
