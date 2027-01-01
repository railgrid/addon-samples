<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { computed, ref, watch } from 'vue'
import {
  NAME_PATTERN,
  effectiveMaxRefundCents,
  formatCents,
  newRefundRequest,
  type RefundReason,
  type StripeConnection,
} from '../addon'
import { errorMessage, type StripeOpsAPI } from '../api'
import type { StripeOpsContext } from '../context'
import { routePath, type RefundPrefill } from '../routes'

const props = defineProps<{
  api: StripeOpsAPI
  ctx: StripeOpsContext
  prefill?: RefundPrefill
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const { items: connections } = useWatchedCollection<StripeConnection>(
  () => ({ fetch: props.ctx.fetch, target: props.api.connections.watchTarget() }),
)

const randomSuffix = Math.random().toString(16).slice(2, 8)
const name = ref(`refund-${randomSuffix}`)
const connectionRef = ref(props.prefill?.connectionRef ?? '')
const chargeID = ref(props.prefill?.chargeID ?? '')
const customerEmail = ref(props.prefill?.customerEmail ?? '')
const amountCentsText = ref(props.prefill?.amountCents ?? '7900')
const reason = ref<RefundReason>('requested_by_customer')
const notes = ref('')

const formError = ref('')
const submitting = ref(false)

watch(connections, list => {
  if (!connectionRef.value && list.length > 0) {
    connectionRef.value = list[0].metadata.name
  }
}, { immediate: true })

const connectionOptions = computed<FormSelectOption[]>(() =>
  connections.value.map(c => ({
    value: c.metadata.name,
    label: `${c.spec?.displayName || c.metadata.name} (${c.spec?.mode === 'live' ? 'live' : 'mock'})`,
  })),
)

const reasonOptions: FormSelectOption[] = [
  { value: 'requested_by_customer', label: 'Requested by customer' },
  { value: 'duplicate', label: 'Duplicate charge' },
  { value: 'fraudulent', label: 'Fraudulent' },
]

const selectedConnection = computed(() =>
  connections.value.find(c => c.metadata.name === connectionRef.value),
)
const amountCents = computed(() => {
  const parsed = Number.parseInt(amountCentsText.value.trim(), 10)
  return Number.isFinite(parsed) ? parsed : 0
})
const maxCap = computed(() => effectiveMaxRefundCents(selectedConnection.value))
const overCap = computed(() => amountCents.value > maxCap.value)

function validate(): string | null {
  if (!NAME_PATTERN.test(name.value.trim()) || name.value.trim().length > 63) {
    return 'Object name must use lowercase letters, digits, and dashes (max 63 chars).'
  }
  if (!connectionRef.value.trim()) {
    return 'Select a StripeConnection first.'
  }
  if (!chargeID.value.trim()) {
    return 'Charge ID is required (e.g. ch_mock_initech_001).'
  }
  if (!customerEmail.value.trim()) {
    return 'Customer email is required.'
  }
  if (amountCents.value <= 0) {
    return 'Amount in cents must be a positive integer.'
  }
  return null
}

async function submit() {
  formError.value = ''
  const err = validate()
  if (err) {
    formError.value = err
    return
  }
  submitting.value = true
  try {
    const cleanName = name.value.trim()
    await props.api.refunds.create(
      newRefundRequest({
        name: cleanName,
        connectionRef: connectionRef.value.trim(),
        chargeID: chargeID.value.trim(),
        customerEmail: customerEmail.value.trim(),
        amountCents: amountCents.value,
        reason: reason.value,
        notes: notes.value.trim(),
      }),
    )
    props.go(routePath({ page: 'refund-detail', name: cleanName }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e)
      ? `A RefundRequest named ${name.value.trim()} already exists.`
      : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New refund request</h2>
      <p class="k-create-description">Draft a PendingApproval RefundRequest for human review against the connection's policy cap.</p>
    </header>

    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <InlineNotification
            v-if="connections.length === 0"
            tone="warning"
            message="No StripeConnections exist yet. Create a demo mock connection on Connections & Lookup first."
          />

          <div class="so-form-grid">
            <label class="so-field" for="rr-name">
              <span class="so-field-label">Request name</span>
              <input id="rr-name" v-model="name" class="k-input" autocomplete="off" required />
            </label>

            <div class="so-field">
              <label class="so-field-label" for="rr-connection">StripeConnection</label>
              <FormSelect
                id="rr-connection"
                v-model="connectionRef"
                :options="connectionOptions"
                placeholder="Select a connection"
                :disabled="connectionOptions.length === 0"
              />
            </div>
          </div>

          <div class="so-form-grid">
            <label class="so-field" for="rr-charge">
              <span class="so-field-label">Charge ID</span>
              <input id="rr-charge" v-model="chargeID" class="k-input" placeholder="ch_mock_initech_001" autocomplete="off" required />
            </label>

            <label class="so-field" for="rr-email">
              <span class="so-field-label">Customer email</span>
              <input id="rr-email" v-model="customerEmail" class="k-input" type="email" placeholder="initech@example.com" autocomplete="off" required />
            </label>
          </div>

          <div class="so-form-grid">
            <label class="so-field" for="rr-amount">
              <span class="so-field-label">Amount (cents)</span>
              <input id="rr-amount" v-model="amountCentsText" class="k-input" inputmode="numeric" placeholder="7900" required />
              <span class="so-field-hint" :class="{ 'so-policy-note--over': overCap }">
                {{ formatCents(amountCents) }} · Policy cap: {{ formatCents(maxCap) }}
                <template v-if="overCap"> (exceeds cap — approve-and-issue will block)</template>
              </span>
            </label>

            <div class="so-field">
              <label class="so-field-label" for="rr-reason">Reason</label>
              <FormSelect
                id="rr-reason"
                :model-value="reason"
                :options="reasonOptions"
                @update:model-value="reason = $event as RefundReason"
              />
            </div>
          </div>

          <label class="so-field" for="rr-notes">
            <span class="so-field-label">Notes (optional)</span>
            <textarea id="rr-notes" v-model="notes" class="k-input" rows="3" maxlength="1000" placeholder="Duplicate retry observed on invoice #5120" />
          </label>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>

      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('refunds')" @click="go('refunds', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting || connections.length === 0">
          {{ submitting ? 'Creating…' : 'Create refund request' }}
        </button>
      </div>
    </form>
  </section>
</template>
