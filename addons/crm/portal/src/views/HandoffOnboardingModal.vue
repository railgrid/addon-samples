<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { Rocket, X } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { errorMessage } from '../api'
import { companionClient, type OnboardingJourney, type OnboardingPlan } from '../lib/railgridIntegrations'
import type { CrmContext } from '../context'

const props = defineProps<{
  open: boolean
  ctx: CrmContext
  plans: OnboardingPlan[]
  defaultSubjectName: string
  defaultSubjectEmail?: string
  dealTitle: string
  dealRef: string
}>()

const emit = defineEmits<{
  close: []
  started: [journey: OnboardingJourney, planName: string]
}>()

const client = computed(() => companionClient(props.ctx))
const selectedPlan = ref('')
const subjectName = ref('')
const subjectEmail = ref('')
const startDate = ref('')
const notes = ref('')
const submitting = ref(false)
const formError = ref('')

const planOptions = computed(() =>
  props.plans.map(p => ({
    value: p.metadata.name,
    label: `${p.spec?.displayName || p.metadata.name}${p.spec?.durationDays ? ` (${p.spec.durationDays}d)` : ''}`,
  })),
)

const activePlan = computed(() => props.plans.find(p => p.metadata.name === selectedPlan.value))

watch(
  () => props.open,
  isOpen => {
    if (!isOpen) return
    const customerPlan = props.plans.find(p => p.spec?.kind === 'customer') || props.plans[0]
    selectedPlan.value = customerPlan?.metadata.name || ''
    subjectName.value = props.defaultSubjectName
    subjectEmail.value = props.defaultSubjectEmail || ''
    startDate.value = new Date().toISOString().slice(0, 10)
    notes.value = `Handed off from CRM deal "${props.dealTitle}" (${props.dealRef}).`
    formError.value = ''
  },
)

async function submit() {
  formError.value = ''
  if (!selectedPlan.value) {
    formError.value = 'Select an onboarding playbook.'
    return
  }
  if (!subjectName.value.trim()) {
    formError.value = 'Customer name is required.'
    return
  }
  submitting.value = true
  try {
    const journey = await client.value.startOnboardingJourney(selectedPlan.value, {
      subjectName: subjectName.value.trim(),
      subjectEmail: subjectEmail.value.trim() || undefined,
      kind: 'customer',
      startDate: startDate.value,
      notes: notes.value.trim() || undefined,
    })
    emit('started', journey, activePlan.value?.spec?.displayName || selectedPlan.value)
    emit('close')
  } catch (e) {
    formError.value = errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div v-if="open" class="crm-modal-backdrop" role="dialog" aria-modal="true" aria-label="Hand Off to Customer Onboarding" @click.self="emit('close')">
    <form class="crm-modal" @submit.prevent="submit">
      <div class="crm-modal__header">
        <div>
          <h3 class="crm-modal__title"><Rocket :size="16" aria-hidden="true" /> Hand Off to Customer Onboarding</h3>
          <p class="crm-muted">Launches a live journey in Railgrid Onboarding from this deal.</p>
        </div>
        <button class="k-btn k-btn--text" type="button" aria-label="Close" @click="emit('close')">
          <X :size="16" aria-hidden="true" />
        </button>
      </div>

      <label class="crm-field">
        <span class="crm-field-label">Onboarding plan</span>
        <FormSelect v-model="selectedPlan" :options="planOptions" placeholder="Select plan…" aria-label="Onboarding plan" />
        <span v-if="activePlan?.spec?.description" class="crm-muted">{{ activePlan.spec.description }}</span>
      </label>

      <div class="crm-field-grid">
        <label class="crm-field">
          <span class="crm-field-label">Customer / team name</span>
          <input v-model="subjectName" class="k-input" type="text" required />
        </label>
        <label class="crm-field">
          <span class="crm-field-label">Kickoff contact email</span>
          <input v-model="subjectEmail" class="k-input" type="email" placeholder="champion@customer.io" />
        </label>
      </div>

      <label class="crm-field">
        <span class="crm-field-label">Kickoff date</span>
        <input v-model="startDate" class="k-input" type="date" required />
      </label>

      <label class="crm-field">
        <span class="crm-field-label">Handoff notes</span>
        <textarea v-model="notes" class="k-input" rows="3" placeholder="Commercial commitments, success criteria, technical risks…" />
      </label>

      <InlineNotification v-if="formError" tone="error" :message="formError" />

      <div class="crm-modal__actions">
        <button class="k-btn k-btn--ghost" type="button" @click="emit('close')">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting || !planOptions.length">
          {{ submitting ? 'Starting…' : 'Start onboarding journey' }}
        </button>
      </div>
    </form>
  </div>
</template>
