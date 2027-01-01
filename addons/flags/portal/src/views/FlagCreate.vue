<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { ref } from 'vue'
import { errorMessage, type FlagsAPI } from '../api'
import { NAME_PATTERN, newFlag, parseSubjectList, type EnvironmentRule } from '../addon'
import { routePath } from '../routes'

const props = defineProps<{
  api: FlagsAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const name = ref('')
const key = ref('')
const displayName = ref('')
const description = ref('')
const defaultValue = ref(false)
const killSwitch = ref(false)
const tags = ref('')
const envDefaults = ref<EnvironmentRule[]>([
  { name: 'production', enabled: false, rolloutPercent: 0 },
  { name: 'staging', enabled: true, rolloutPercent: 100 },
  { name: 'development', enabled: true, rolloutPercent: 100 },
])

const nameError = ref('')
const keyError = ref('')
const formError = ref('')
const submitting = ref(false)

function validate(): boolean {
  const trimmedName = name.value.trim()
  const resolvedKey = key.value.trim() || trimmedName
  nameError.value = NAME_PATTERN.test(trimmedName) && trimmedName.length <= 63
    ? ''
    : 'Lowercase letters, digits and dashes, starting and ending with a letter or digit (max 63 chars).'
  keyError.value = resolvedKey && resolvedKey.length <= 128
    ? ''
    : 'Provide a flag key (up to 128 characters).'
  return !nameError.value && !keyError.value
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  const trimmedName = name.value.trim()
  const resolvedKey = key.value.trim() || trimmedName
  try {
    await props.api.create(newFlag({
      name: trimmedName,
      key: resolvedKey,
      displayName: displayName.value.trim() || undefined,
      description: description.value.trim() || undefined,
      defaultValue: defaultValue.value,
      killSwitch: killSwitch.value,
      tags: parseSubjectList(tags.value),
      environments: envDefaults.value.map(env => ({
        name: env.name,
        enabled: env.enabled,
        rolloutPercent: Math.max(0, Math.min(100, Math.round(Number(env.rolloutPercent) || 0))),
      })),
    }))
    props.go(routePath({ page: 'detail', name: trimmedName }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `A Flag named ${trimmedName} already exists.` : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New feature flag</h2>
      <p class="k-create-description">Define a Flag with deterministic FNV-1a rollout rules across environments and an optional kill switch.</p>
    </header>
    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <div class="fl-create-grid">
            <label class="fl-field" for="fl-create-name">
              <span class="fl-field-label">Resource Name</span>
              <input
                id="fl-create-name"
                v-model="name"
                class="k-input"
                placeholder="checkout-redesign"
                autocomplete="off"
                required
                :aria-invalid="nameError ? 'true' : undefined"
              />
              <span v-if="nameError" class="fl-field-error" role="alert">{{ nameError }}</span>
            </label>
            <label class="fl-field" for="fl-create-key">
              <span class="fl-field-label">Flag Key</span>
              <input
                id="fl-create-key"
                v-model="key"
                class="k-input"
                placeholder="checkout_redesign (defaults to name)"
                autocomplete="off"
                :aria-invalid="keyError ? 'true' : undefined"
              />
              <span v-if="keyError" class="fl-field-error" role="alert">{{ keyError }}</span>
            </label>
          </div>

          <div class="fl-create-grid">
            <label class="fl-field" for="fl-create-display">
              <span class="fl-field-label">Display Name</span>
              <input id="fl-create-display" v-model="displayName" class="k-input" placeholder="Checkout Redesign" autocomplete="off" />
            </label>
            <label class="fl-field" for="fl-create-tags">
              <span class="fl-field-label">Tags</span>
              <input id="fl-create-tags" v-model="tags" class="k-input" placeholder="billing, growth" autocomplete="off" />
            </label>
          </div>

          <label class="fl-field" for="fl-create-desc">
            <span class="fl-field-label">Description</span>
            <textarea id="fl-create-desc" v-model="description" class="k-input fl-textarea" placeholder="Explain what this flag controls and when it should be removed." />
          </label>

          <div class="fl-rule-actions">
            <label class="fl-inline-check">
              <input v-model="defaultValue" type="checkbox" />
              <span>Default value enabled (when no environment rule matches)</span>
            </label>
            <label class="fl-inline-check">
              <input v-model="killSwitch" type="checkbox" />
              <span>Start with kill switch active</span>
            </label>
          </div>

          <div class="fl-rule-list">
            <span class="fl-field-label">Initial Environment Rules</span>
            <div v-for="env in envDefaults" :key="env.name" class="fl-rule-card">
              <div class="fl-rule-head">
                <strong class="fl-rule-title">{{ env.name }}</strong>
                <label class="fl-inline-check">
                  <input v-model="env.enabled" type="checkbox" />
                  <span>{{ env.enabled ? 'Enabled' : 'Disabled' }}</span>
                </label>
                <div class="fl-range-row">
                  <input v-model.number="env.rolloutPercent" class="fl-range-input" type="range" min="0" max="100" />
                  <input v-model.number="env.rolloutPercent" class="k-input fl-number-input" type="number" min="0" max="100" />
                </div>
              </div>
            </div>
          </div>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>
      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('flags')" @click="go('flags', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">{{ submitting ? 'Creating…' : 'Create flag' }}</button>
      </div>
    </form>
  </section>
</template>
