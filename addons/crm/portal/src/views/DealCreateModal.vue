<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { X } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  NAME_PATTERN,
  newDeal,
  slugify,
  STAGE_DEFAULT_PROBABILITY,
  STAGE_OPTIONS,
  type Account,
  type Contact,
  type Deal,
  type DealStage,
} from '../addon'
import { errorMessage, type CrmAPI } from '../api'

const props = defineProps<{
  open: boolean
  api: CrmAPI
  accounts: Account[]
  contacts: Contact[]
  defaultAccountRef?: string
}>()

const emit = defineEmits<{
  close: []
  created: [deal: Deal]
}>()

const displayName = ref('')
const name = ref('')
const nameEdited = ref(false)
const accountRef = ref('')
const primaryContactRef = ref('')
const amountDollars = ref(50000)
const stage = ref<DealStage>('lead')
const probability = ref(10)
const expectedCloseDate = ref('')
const owner = ref('')
const nextStep = ref('')
const submitting = ref(false)
const formError = ref('')

const accountOptions = computed(() =>
  props.accounts.map(a => ({
    value: a.metadata.name,
    label: a.spec?.displayName || a.metadata.name,
  })),
)

const contactOptions = computed(() => [
  { value: '', label: 'None' },
  ...props.contacts
    .filter(c => !accountRef.value || c.spec?.accountRef === accountRef.value)
    .map(c => ({ value: c.metadata.name, label: `${c.spec?.fullName || c.metadata.name}${c.spec?.title ? ` · ${c.spec.title}` : ''}` })),
])

const stageOptions = STAGE_OPTIONS.map(o => ({ value: o.value, label: o.label }))

watch(displayName, val => {
  if (!nameEdited.value) name.value = slugify(val, 'deal')
})

watch(stage, next => {
  probability.value = STAGE_DEFAULT_PROBABILITY[next]
})

watch(
  () => props.open,
  isOpen => {
    if (!isOpen) return
    displayName.value = ''
    name.value = ''
    nameEdited.value = false
    accountRef.value = props.defaultAccountRef || props.accounts[0]?.metadata.name || ''
    primaryContactRef.value = ''
    amountDollars.value = 50000
    stage.value = 'lead'
    probability.value = STAGE_DEFAULT_PROBABILITY.lead
    expectedCloseDate.value = ''
    owner.value = ''
    nextStep.value = ''
    formError.value = ''
  },
)

async function submit() {
  formError.value = ''
  if (!displayName.value.trim()) {
    formError.value = 'Deal title is required.'
    return
  }
  const objName = name.value.trim() || slugify(displayName.value, 'deal')
  if (!NAME_PATTERN.test(objName)) {
    formError.value = 'Resource name must be a lowercase DNS label (letters, digits, hyphens).'
    return
  }
  if (!accountRef.value) {
    formError.value = 'Select an account for this deal.'
    return
  }
  if (!(amountDollars.value >= 0)) {
    formError.value = 'Deal amount must be 0 or greater.'
    return
  }
  submitting.value = true
  try {
    const created = await props.api.createDeal(
      newDeal(objName, {
        displayName: displayName.value.trim(),
        accountRef: accountRef.value,
        primaryContactRef: primaryContactRef.value || undefined,
        amountCents: Math.round(amountDollars.value * 100),
        currency: 'USD',
        stage: stage.value,
        probability: probability.value,
        expectedCloseDate: expectedCloseDate.value || undefined,
        owner: owner.value.trim() || undefined,
        nextStep: nextStep.value.trim() || undefined,
      }),
    )
    toast('ok', `Created deal ${created.spec?.displayName || created.metadata.name}.`)
    emit('created', created)
    emit('close')
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `A deal named "${objName}" already exists.` : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div v-if="open" class="crm-modal-backdrop" role="dialog" aria-modal="true" aria-label="New deal" @click.self="emit('close')">
    <form class="crm-modal" @submit.prevent="submit">
      <div class="crm-modal__header">
        <h3 class="crm-modal__title">New deal</h3>
        <button class="k-btn k-btn--text" type="button" aria-label="Close" @click="emit('close')">
          <X :size="16" aria-hidden="true" />
        </button>
      </div>

      <label class="crm-field">
        <span class="crm-field-label">Deal title</span>
        <input v-model="displayName" class="k-input" type="text" placeholder="Acme Global Expansion" required />
      </label>

      <div class="crm-field-grid">
        <label class="crm-field">
          <span class="crm-field-label">Account</span>
          <FormSelect
            v-model="accountRef"
            :options="accountOptions"
            placeholder="Select account…"
            aria-label="Account"
          />
          <span v-if="!accountOptions.length" class="crm-muted">Create an account first.</span>
        </label>
        <label class="crm-field">
          <span class="crm-field-label">Primary contact</span>
          <FormSelect
            v-model="primaryContactRef"
            :options="contactOptions"
            placeholder="None"
            aria-label="Primary contact"
          />
        </label>
      </div>

      <div class="crm-field-grid">
        <label class="crm-field">
          <span class="crm-field-label">Amount (USD)</span>
          <input v-model.number="amountDollars" class="k-input" type="number" min="0" step="100" required />
        </label>
        <label class="crm-field">
          <span class="crm-field-label">Stage</span>
          <FormSelect
            :model-value="stage"
            :options="stageOptions"
            aria-label="Stage"
            @update:model-value="stage = $event as DealStage"
          />
        </label>
      </div>

      <div class="crm-field-grid">
        <label class="crm-field">
          <span class="crm-field-label">Probability (%)</span>
          <input v-model.number="probability" class="k-input" type="number" min="0" max="100" />
        </label>
        <label class="crm-field">
          <span class="crm-field-label">Expected close date</span>
          <input v-model="expectedCloseDate" class="k-input" type="date" />
        </label>
      </div>

      <div class="crm-field-grid">
        <label class="crm-field">
          <span class="crm-field-label">Owner</span>
          <input v-model="owner" class="k-input" type="text" placeholder="Elena Vance" />
        </label>
        <label class="crm-field">
          <span class="crm-field-label">Resource name (ID)</span>
          <input v-model="name" class="k-input" type="text" placeholder="acme-global-expansion" @input="nameEdited = true" />
        </label>
      </div>

      <label class="crm-field">
        <span class="crm-field-label">Next step</span>
        <input v-model="nextStep" class="k-input" type="text" placeholder="Send security review & pricing proposal" />
      </label>

      <InlineNotification v-if="formError" tone="error" :message="formError" />

      <div class="crm-modal__actions">
        <button class="k-btn k-btn--ghost" type="button" @click="emit('close')">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting || !accountOptions.length">
          {{ submitting ? 'Creating…' : 'Create deal' }}
        </button>
      </div>
    </form>
  </div>
</template>
