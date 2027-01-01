<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { computed, ref } from 'vue'
import {
  DEFAULT_MAX_REFUND_CENTS,
  NAME_PATTERN,
  SECRET_OWNER_LABEL,
  formatCents,
  newStripeConnection,
  type ConnectionMode,
} from '../addon'
import { errorMessage, type StripeOpsAPI } from '../api'
import { routePath } from '../routes'

const props = defineProps<{
  api: StripeOpsAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const name = ref('')
const displayName = ref('')
const mode = ref<ConnectionMode>('mock')
const secretRef = ref('')
const maxRefundCentsText = ref(String(DEFAULT_MAX_REFUND_CENTS))
const formError = ref('')
const submitting = ref(false)

const modeOptions: FormSelectOption[] = [
  { value: 'mock', label: 'mock — deterministic demo fixtures (no API key)' },
  { value: 'live', label: 'live — Stripe REST API (reads Secret apiKey)' },
]

const maxRefundCents = computed(() => {
  const n = Number.parseInt(maxRefundCentsText.value.trim(), 10)
  return Number.isFinite(n) ? n : 0
})

async function submit() {
  formError.value = ''
  const cleanName = name.value.trim()
  if (!NAME_PATTERN.test(cleanName) || cleanName.length > 63) {
    formError.value = 'Name must use lowercase letters, digits, and dashes (max 63 chars).'
    return
  }
  if (!displayName.value.trim()) {
    formError.value = 'Display name is required.'
    return
  }
  if (mode.value === 'live' && !secretRef.value.trim()) {
    formError.value = 'secretRef is required when mode is live.'
    return
  }
  if (maxRefundCents.value <= 0) {
    formError.value = 'Max refund cap must be a positive integer (cents).'
    return
  }

  submitting.value = true
  try {
    await props.api.connections.create(
      newStripeConnection({
        name: cleanName,
        displayName: displayName.value.trim(),
        mode: mode.value,
        secretRef: secretRef.value.trim() || undefined,
        maxRefundCents: maxRefundCents.value,
      }),
    )
    props.go(routePath({ page: 'connections', selected: cleanName }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e)
      ? `A StripeConnection named ${cleanName} already exists.`
      : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New Stripe connection</h2>
      <p class="k-create-description">Connect a workspace to deterministic mock billing fixtures or the live Stripe REST API.</p>
    </header>

    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <div class="so-form-grid">
            <label class="so-field" for="conn-name">
              <span class="so-field-label">Name</span>
              <input id="conn-name" v-model="name" class="k-input" placeholder="demo-stripe" autocomplete="off" required />
            </label>

            <label class="so-field" for="conn-display">
              <span class="so-field-label">Display name</span>
              <input id="conn-display" v-model="displayName" class="k-input" placeholder="Production Billing" autocomplete="off" required />
            </label>
          </div>

          <div class="so-form-grid">
            <div class="so-field">
              <label class="so-field-label" for="conn-mode">Mode</label>
              <FormSelect
                id="conn-mode"
                :model-value="mode"
                :options="modeOptions"
                @update:model-value="mode = $event as ConnectionMode"
              />
            </div>

            <label class="so-field" for="conn-cap">
              <span class="so-field-label">Max refund cap (cents)</span>
              <input id="conn-cap" v-model="maxRefundCentsText" class="k-input" inputmode="numeric" placeholder="50000" required />
              <span class="so-field-hint">{{ formatCents(maxRefundCents) }} maximum per approved refund</span>
            </label>
          </div>

          <label v-if="mode === 'live'" class="so-field" for="conn-secret">
            <span class="so-field-label">Secret name (in namespace default)</span>
            <input id="conn-secret" v-model="secretRef" class="k-input" placeholder="stripe-live-key" autocomplete="off" required />
            <span class="so-field-hint">
              Create a Secret in <span class="so-code-inline">default</span> holding <span class="so-code-inline">apiKey</span> and labeled <span class="so-code-inline">{{ SECRET_OWNER_LABEL }}</span>.
            </span>
          </label>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>

      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('connections')" @click="go('connections', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
          {{ submitting ? 'Creating…' : 'Create connection' }}
        </button>
      </div>
    </form>
  </section>
</template>
