<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { ref } from 'vue'
import { NAME_PATTERN, newWebhookEndpoint, parseEventFilter, type SignatureAlgorithm } from '../addon'
import { errorMessage, type WebhookRouterAPI } from '../api'
import { routePath } from '../routes'

const props = defineProps<{
  api: WebhookRouterAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const sourceOptions: FormSelectOption[] = [
  { value: 'stripe', label: 'Stripe' },
  { value: 'github', label: 'GitHub' },
  { value: 'shopify', label: 'Shopify' },
  { value: 'custom', label: 'Custom' },
]

const algorithmOptions: FormSelectOption[] = [
  { value: 'hmac-sha256', label: 'HMAC-SHA256 (recommended)' },
  { value: 'none', label: 'None (unsigned / demo)' },
]

const name = ref('')
const displayName = ref('')
const sourcePreset = ref('stripe')
const customSource = ref('')
const signatureAlgorithm = ref<SignatureAlgorithm>('hmac-sha256')
const signatureHeader = ref('X-Signature-256')
const secretRef = ref('')
const eventFilterText = ref('')
const targetNote = ref('')
const enabled = ref(true)

const errors = ref<Record<string, string>>({})
const formError = ref('')
const submitting = ref(false)

function resolvedSource(): string {
  return sourcePreset.value === 'custom' ? customSource.value.trim() : sourcePreset.value
}

function validate(): boolean {
  const e: Record<string, string> = {}
  if (!NAME_PATTERN.test(name.value.trim()) || name.value.trim().length > 63) {
    e.name = 'Lowercase letters, digits and dashes, starting and ending with a letter or digit.'
  }
  const src = resolvedSource()
  if (!src) {
    e.source = 'Provide a source label.'
  }
  if (signatureAlgorithm.value === 'hmac-sha256' && !secretRef.value.trim()) {
    e.secretRef = 'Provide a Secret name in default/ labeled railgrid.ai/owner=webhook-router, or choose None.'
  }
  errors.value = e
  return Object.keys(e).length === 0
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  try {
    const endpoint = newWebhookEndpoint({
      name: name.value,
      displayName: displayName.value,
      source: resolvedSource(),
      signatureAlgorithm: signatureAlgorithm.value,
      signatureHeader: signatureHeader.value,
      secretRef: secretRef.value,
      eventFilter: parseEventFilter(eventFilterText.value),
      targetNote: targetNote.value,
      enabled: enabled.value,
    })
    await props.api.create(endpoint)
    props.go(routePath({ page: 'detail', name: endpoint.metadata.name }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e)
      ? `A WebhookEndpoint named ${name.value} already exists.`
      : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New webhook endpoint</h2>
      <p class="k-create-description">
        Define how incoming webhooks are signature-verified, filtered, stored in Postgres, and described for routing or assistant triage.
      </p>
    </header>

    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <div class="wr-field">
            <label class="wr-field-label" for="wr-name">Name</label>
            <input id="wr-name" v-model="name" class="k-input" placeholder="stripe-billing" autocomplete="off" required />
            <span v-if="errors.name" class="wr-field-error" role="alert">{{ errors.name }}</span>
          </div>

          <div class="wr-field">
            <label class="wr-field-label" for="wr-display-name">Display name (optional)</label>
            <input id="wr-display-name" v-model="displayName" class="k-input" placeholder="Stripe Billing Webhooks" autocomplete="off" />
          </div>

          <div class="wr-field">
            <label class="wr-field-label" for="wr-source">Source</label>
            <FormSelect
              id="wr-source"
              v-model="sourcePreset"
              :options="sourceOptions"
              aria-label="Webhook source"
            />
            <input
              v-if="sourcePreset === 'custom'"
              v-model="customSource"
              class="k-input"
              placeholder="e.g. pagerduty, linear, slack"
              autocomplete="off"
            />
            <span v-if="errors.source" class="wr-field-error" role="alert">{{ errors.source }}</span>
          </div>

          <div class="wr-field">
            <label class="wr-field-label" for="wr-algorithm">Signature algorithm</label>
            <FormSelect
              id="wr-algorithm"
              :model-value="signatureAlgorithm"
              :options="algorithmOptions"
              aria-label="Signature algorithm"
              @update:model-value="(v) => (signatureAlgorithm = v as SignatureAlgorithm)"
            />
          </div>

          <div class="wr-field">
            <label class="wr-field-label" for="wr-sig-header">Signature header</label>
            <input id="wr-sig-header" v-model="signatureHeader" class="k-input" placeholder="X-Signature-256" autocomplete="off" />
          </div>

          <div v-if="signatureAlgorithm === 'hmac-sha256'" class="wr-field">
            <label class="wr-field-label" for="wr-secret-ref">Signing secret name</label>
            <input id="wr-secret-ref" v-model="secretRef" class="k-input" placeholder="stripe-webhook-secret" autocomplete="off" />
            <p class="wr-code-note">
              Secret must live in namespace <span class="wr-mono">default</span> with label
              <span class="wr-mono">railgrid.ai/owner: webhook-router</span> and key <span class="wr-mono">secret</span>.
            </p>
            <span v-if="errors.secretRef" class="wr-field-error" role="alert">{{ errors.secretRef }}</span>
          </div>

          <div class="wr-field">
            <label class="wr-field-label" for="wr-event-filter">Event filter (optional)</label>
            <textarea
              id="wr-event-filter"
              v-model="eventFilterText"
              class="k-input"
              rows="2"
              placeholder="invoice.*, charge.failed"
            />
            <p class="wr-field-hint">Comma or newline separated. Leave empty to accept all event types.</p>
          </div>

          <div class="wr-field">
            <label class="wr-field-label" for="wr-target-note">Target routing note (optional)</label>
            <textarea
              id="wr-target-note"
              v-model="targetNote"
              class="k-input"
              rows="2"
              placeholder="Describe where verified events route or hints for the workspace assistant."
            />
          </div>

          <label class="wr-checkbox-row" for="wr-enabled">
            <input id="wr-enabled" v-model="enabled" type="checkbox" />
            <span>Enabled (accept incoming deliveries)</span>
          </label>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>

      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('webhookendpoints')" @click="go('webhookendpoints', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
          {{ submitting ? 'Creating…' : 'Create endpoint' }}
        </button>
      </div>
    </form>
  </section>
</template>
