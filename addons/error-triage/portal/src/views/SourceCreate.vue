<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { computed, ref } from 'vue'
import { errorMessage, type ErrorTriageAPI } from '../api'
import { NAME_PATTERN, SECRET_OWNER_LABEL, newErrorSource, type SourceProvider } from '../addon'
import { routePath } from '../routes'

const props = defineProps<{
  api: ErrorTriageAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const name = ref('')
const displayName = ref('')
const provider = ref<SourceProvider>('mock')
const organization = ref('')
const project = ref('')
const baseURL = ref('')
const secretRef = ref('')
const pollIntervalMinutes = ref('5')

const nameError = ref('')
const displayNameError = ref('')
const formError = ref('')
const submitting = ref(false)

const providerOptions = [
  { value: 'mock', label: 'Mock (built-in sample exceptions)' },
  { value: 'sentry', label: 'Sentry REST API v0' },
  { value: 'rollbar', label: 'Rollbar REST API v1' },
]

const needsSecret = computed(() => provider.value === 'sentry' || provider.value === 'rollbar')

function validate(): boolean {
  nameError.value = NAME_PATTERN.test(name.value) && name.value.length <= 63
    ? ''
    : 'Lowercase letters, digits, and dashes only.'
  displayNameError.value = displayName.value.trim() && displayName.value.length <= 128
    ? ''
    : 'Display name is required (up to 128 characters).'
  formError.value = ''
  if (provider.value === 'sentry' && (!organization.value.trim() || !project.value.trim())) {
    formError.value = 'Sentry sources require both organization and project.'
    return false
  }
  if (needsSecret.value && !secretRef.value.trim()) {
    formError.value = `${provider.value} sources require a Secret name in namespace "default".`
    return false
  }
  const interval = Number(pollIntervalMinutes.value)
  if (!Number.isFinite(interval) || interval < 1 || interval > 1440) {
    formError.value = 'Poll interval must be between 1 and 1440 minutes.'
    return false
  }
  return !nameError.value && !displayNameError.value
}

async function submit() {
  if (!validate()) return
  submitting.value = true
  try {
    await props.api.createSource(newErrorSource({
      name: name.value,
      displayName: displayName.value.trim(),
      provider: provider.value,
      organization: organization.value,
      project: project.value,
      baseURL: baseURL.value,
      secretRef: secretRef.value,
      pollIntervalMinutes: Number(pollIntervalMinutes.value),
    }))
    props.go(routePath({ page: 'source-detail', name: name.value }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `An ErrorSource named ${name.value} already exists.` : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New error source</h2>
      <p class="k-create-description">Connect a mock feed, Sentry project, or Rollbar project to sync exceptions into Error Queue.</p>
    </header>
    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <div class="et-field-grid">
            <label class="et-field" for="src-name">
              <span class="et-field-label">Name</span>
              <input id="src-name" v-model="name" class="k-input" placeholder="prod-sentry" autocomplete="off" required />
              <span v-if="nameError" class="et-field-error" role="alert">{{ nameError }}</span>
            </label>
            <label class="et-field" for="src-display">
              <span class="et-field-label">Display name</span>
              <input id="src-display" v-model="displayName" class="k-input" placeholder="Production Sentry" autocomplete="off" required />
              <span v-if="displayNameError" class="et-field-error" role="alert">{{ displayNameError }}</span>
            </label>
          </div>

          <div class="et-field-grid">
            <div class="et-field">
              <span class="et-field-label">Provider</span>
              <FormSelect
                :model-value="provider"
                :options="providerOptions"
                aria-label="Provider"
                @update:model-value="provider = $event as SourceProvider"
              />
            </div>
            <label class="et-field" for="src-interval">
              <span class="et-field-label">Poll interval (minutes)</span>
              <input id="src-interval" v-model="pollIntervalMinutes" class="k-input" type="number" min="1" max="1440" />
            </label>
          </div>

          <template v-if="needsSecret">
            <div class="et-note-card">
              Create a Secret in namespace <code class="et-mono">default</code> with key <code class="et-mono">token</code> and label <code class="et-mono">{{ SECRET_OWNER_LABEL }}</code> so the add-on can read it.
            </div>
            <div class="et-field-grid">
              <label class="et-field" for="src-org">
                <span class="et-field-label">Organization {{ provider === 'sentry' ? '(required)' : '(optional)' }}</span>
                <input id="src-org" v-model="organization" class="k-input" placeholder="acme-org" autocomplete="off" />
              </label>
              <label class="et-field" for="src-project">
                <span class="et-field-label">Project {{ provider === 'sentry' ? '(required)' : '(optional)' }}</span>
                <input id="src-project" v-model="project" class="k-input" placeholder="web-api" autocomplete="off" />
              </label>
            </div>
            <div class="et-field-grid">
              <label class="et-field" for="src-secret">
                <span class="et-field-label">Secret name</span>
                <input id="src-secret" v-model="secretRef" class="k-input" placeholder="sentry-api-token" autocomplete="off" />
              </label>
              <label class="et-field" for="src-url">
                <span class="et-field-label">Base URL (optional override)</span>
                <input
                  id="src-url"
                  v-model="baseURL"
                  class="k-input"
                  :placeholder="provider === 'sentry' ? 'https://sentry.io' : 'https://api.rollbar.com'"
                  autocomplete="off"
                />
              </label>
            </div>
          </template>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>
      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('sources')" @click="go('sources', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
          {{ submitting ? 'Creating…' : 'Create source' }}
        </button>
      </div>
    </form>
  </section>
</template>
