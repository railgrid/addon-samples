<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { ref } from 'vue'
import { NAME_PATTERN, newAnalyticsSource, type ProviderType } from '../addon'
import { errorMessage, type AnalyticsAPI } from '../api'
import { routePath } from '../routes'

const props = defineProps<{
  api: AnalyticsAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const providerOptions = [
  { value: 'mock', label: 'Mock (deterministic SaaS demo)' },
  { value: 'posthog', label: 'PostHog REST API' },
  { value: 'mixpanel', label: 'Mixpanel Query API' },
]

const name = ref('')
const displayName = ref('')
const provider = ref<ProviderType>('mock')
const projectId = ref('')
const baseUrl = ref('')
const secretRef = ref('')
const pollIntervalMinutes = ref(30)
const errors = ref<Record<string, string>>({})
const formError = ref('')
const submitting = ref(false)

function validate(): boolean {
  const e: Record<string, string> = {}
  if (!NAME_PATTERN.test(name.value) || name.value.length > 63) {
    e.name = 'Lowercase letters, digits, and dashes only.'
  }
  if (pollIntervalMinutes.value < 5) {
    e.pollIntervalMinutes = 'Minimum 5 minutes.'
  }
  if (provider.value !== 'mock' && !secretRef.value.trim()) {
    e.secretRef = 'Required for PostHog and Mixpanel (Secret name in default namespace).'
  }
  errors.value = e
  return Object.keys(e).length === 0
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  try {
    await props.api.createSource(
      newAnalyticsSource(name.value, {
        displayName: displayName.value.trim() || undefined,
        provider: provider.value,
        projectId: projectId.value.trim() || undefined,
        baseUrl: baseUrl.value.trim() || undefined,
        secretRef: secretRef.value.trim() || undefined,
        pollIntervalMinutes: pollIntervalMinutes.value,
      }),
    )
    props.go(routePath({ page: 'source-detail', name: name.value }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `A source named ${name.value} already exists.` : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New analytics source</h2>
      <p class="k-create-description">Connect a mock, PostHog, or Mixpanel project. Credentials stay in a labeled Secret in the default namespace.</p>
    </header>
    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <div class="an-field">
            <label class="an-field-label" for="src-name">Name</label>
            <input id="src-name" v-model="name" class="k-input" placeholder="product-posthog" autocomplete="off" required />
            <span v-if="errors.name" class="an-field-error" role="alert">{{ errors.name }}</span>
          </div>

          <div class="an-field">
            <label class="an-field-label" for="src-display">Display name</label>
            <input id="src-display" v-model="displayName" class="k-input" placeholder="Product Analytics" autocomplete="off" />
          </div>

          <div class="an-field">
            <label class="an-field-label" for="src-provider">Provider</label>
            <FormSelect id="src-provider" v-model="provider" :options="providerOptions" />
          </div>

          <div class="an-field">
            <label class="an-field-label" for="src-project">Project ID</label>
            <input id="src-project" v-model="projectId" class="k-input" placeholder="12345" autocomplete="off" />
          </div>

          <div class="an-field">
            <label class="an-field-label" for="src-baseurl">Base URL (optional)</label>
            <input id="src-baseurl" v-model="baseUrl" class="k-input" placeholder="https://app.posthog.com" autocomplete="off" />
          </div>

          <div class="an-field">
            <label class="an-field-label" for="src-secret">Secret ref (default namespace, label railgrid.ai/owner=analytics)</label>
            <input id="src-secret" v-model="secretRef" class="k-input" placeholder="posthog-api-token" autocomplete="off" />
            <span v-if="errors.secretRef" class="an-field-error" role="alert">{{ errors.secretRef }}</span>
          </div>

          <div class="an-field">
            <label class="an-field-label" for="src-poll">Poll interval (minutes)</label>
            <input id="src-poll" v-model.number="pollIntervalMinutes" class="k-input" type="number" min="5" />
            <span v-if="errors.pollIntervalMinutes" class="an-field-error" role="alert">{{ errors.pollIntervalMinutes }}</span>
          </div>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>
      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('sources')" @click="go('sources', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">{{ submitting ? 'Creating…' : 'Create source' }}</button>
      </div>
    </form>
  </section>
</template>
