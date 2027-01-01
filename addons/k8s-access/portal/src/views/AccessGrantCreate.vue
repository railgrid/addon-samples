<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { computed, ref, watch } from 'vue'
import {
  NAME_PATTERN,
  newGrant,
  policyMaxDuration,
  policyScopeLabel,
  riskLabel,
  type AccessPolicy,
} from '../addon'
import { errorMessage, type K8sAccessAPI } from '../api'
import type { K8sAccessContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: K8sAccessAPI
  ctx: K8sAccessContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const { items: policies, synced: policiesLoaded } = useWatchedCollection<AccessPolicy>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchPolicies(),
}))

const name = ref('')
const policyRef = ref('')
const subject = ref('')
const durationMinutes = ref('30')
const justification = ref('')

const nameError = ref('')
const policyError = ref('')
const subjectError = ref('')
const durationError = ref('')
const formError = ref('')
const submitting = ref(false)

const policyOptions = computed<FormSelectOption[]>(() =>
  policies.value.map(policy => ({
    value: policy.metadata.name,
    label: `${policy.spec?.displayName || policy.metadata.name} — ${policy.spec?.clusterRef || 'unknown'} / ${policyScopeLabel(policy)} (${policy.spec?.roleName || ''}, max ${policyMaxDuration(policy)}m, ${riskLabel(policy.spec?.riskLevel)})`,
  })),
)

const selectedPolicy = computed(() =>
  policies.value.find(p => p.metadata.name === policyRef.value) ?? null,
)

const maxDuration = computed(() => (selectedPolicy.value ? policyMaxDuration(selectedPolicy.value) : 10080))

watch(policies, list => {
  if (!policyRef.value && list.length === 1) {
    policyRef.value = list[0].metadata.name
  }
})

watch(selectedPolicy, policy => {
  if (!policy) return
  const current = Number.parseInt(durationMinutes.value, 10)
  const cap = policyMaxDuration(policy)
  if (!Number.isFinite(current) || current <= 0 || current > cap) {
    durationMinutes.value = String(Math.min(30, cap))
  }
})

function validate(): boolean {
  const trimmedName = name.value.trim()
  nameError.value =
    NAME_PATTERN.test(trimmedName) && trimmedName.length <= 63
      ? ''
      : 'Lowercase letters, digits, and dashes, starting and ending with a letter or digit.'
  policyError.value = policyRef.value.trim() ? '' : 'Select an AccessPolicy.'
  subjectError.value = subject.value.trim() ? '' : 'Enter the username or email to grant access to.'
  const duration = Number.parseInt(durationMinutes.value, 10)
  if (!Number.isFinite(duration) || duration <= 0) {
    durationError.value = 'Enter a positive duration in minutes.'
  } else if (selectedPolicy.value && duration > maxDuration.value) {
    durationError.value = `Duration cannot exceed policy maximum of ${maxDuration.value} minutes.`
  } else {
    durationError.value = ''
  }
  return !nameError.value && !policyError.value && !subjectError.value && !durationError.value
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  try {
    const grantName = name.value.trim()
    await props.api.createGrant(
      newGrant({
        name: grantName,
        policyRef: policyRef.value,
        subject: subject.value,
        durationMinutes: Number.parseInt(durationMinutes.value, 10),
        justification: justification.value,
      }),
    )
    props.go(routePath({ page: 'grant-detail', name: grantName }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e)
      ? `An AccessGrant named ${name.value.trim()} already exists.`
      : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New Access Request</h2>
      <p class="k-create-description">
        Creates a Pending AccessGrant governed by a policy. A reviewer must approve it before any RBAC binding is created.
      </p>
    </header>

    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <InlineNotification
            v-if="policiesLoaded && policies.length === 0"
            tone="warning"
            title="No access policies yet"
            message="Create an AccessPolicy before submitting an access request."
          />

          <label class="ka-field" for="ka-grant-name">
            <span class="ka-field-label">Grant Name</span>
            <input
              id="ka-grant-name"
              v-model="name"
              class="k-input"
              placeholder="staging-debug-alice"
              autocomplete="off"
              required
              :aria-invalid="nameError ? 'true' : undefined"
            />
            <span v-if="nameError" class="ka-field-error" role="alert">{{ nameError }}</span>
          </label>

          <div class="ka-field">
            <span id="ka-grant-policy-label" class="ka-field-label">Access Policy</span>
            <FormSelect
              id="ka-grant-policy"
              v-model="policyRef"
              :options="policyOptions"
              labelledby="ka-grant-policy-label"
              placeholder="Select an access policy"
              :disabled="policies.length === 0"
              :invalid="!!policyError"
              :error-message="policyError"
              required
            />
            <span v-if="selectedPolicy" class="ka-field-hint">
              Cluster: {{ selectedPolicy.spec?.clusterRef }} · Scope: {{ policyScopeLabel(selectedPolicy) }} · Role: {{ selectedPolicy.spec?.roleName }} · Max: {{ maxDuration }} min
            </span>
            <span v-if="policyError" class="ka-field-error" role="alert">{{ policyError }}</span>
          </div>

          <div class="ka-two-col">
            <label class="ka-field" for="ka-grant-subject">
              <span class="ka-field-label">Subject (User / Email)</span>
              <input
                id="ka-grant-subject"
                v-model="subject"
                class="k-input"
                placeholder="alice@example.com"
                autocomplete="off"
                required
                :aria-invalid="subjectError ? 'true' : undefined"
              />
              <span v-if="subjectError" class="ka-field-error" role="alert">{{ subjectError }}</span>
            </label>

            <label class="ka-field" for="ka-grant-duration">
              <span class="ka-field-label">Duration (minutes)</span>
              <input
                id="ka-grant-duration"
                v-model="durationMinutes"
                class="k-input"
                type="number"
                min="1"
                :max="maxDuration"
                required
                :aria-invalid="durationError ? 'true' : undefined"
              />
              <span class="ka-field-hint">Allowed range: 1–{{ maxDuration }} minutes</span>
              <span v-if="durationError" class="ka-field-error" role="alert">{{ durationError }}</span>
            </label>
          </div>

          <label class="ka-field" for="ka-grant-justification">
            <span class="ka-field-label">Justification</span>
            <textarea
              id="ka-grant-justification"
              v-model="justification"
              class="k-input ka-textarea"
              placeholder="Ticket reference or incident reason for temporary access"
            />
          </label>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>

      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('accessgrants')" @click="go('accessgrants', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting || policies.length === 0">
          {{ submitting ? 'Submitting…' : 'Submit Request' }}
        </button>
      </div>
    </form>
  </section>
</template>
