<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { X } from 'lucide-vue-next'
import { ref, watch } from 'vue'
import { STAGE_DEFAULT_PROBABILITY, STAGE_LABELS, STAGE_OPTIONS, type DealStage } from '../addon'
import { errorMessage, type AdvanceStageInput } from '../api'

const props = defineProps<{
  open: boolean
  dealName: string
  dealTitle: string
  currentStage: DealStage
  initialTargetStage: DealStage
  onSubmitTransition: (input: AdvanceStageInput) => Promise<void>
}>()

const emit = defineEmits<{ close: [] }>()

const targetStage = ref<DealStage>(props.initialTargetStage)
const probability = ref<number>(STAGE_DEFAULT_PROBABILITY[props.initialTargetStage])
const note = ref('')
const lossReason = ref('')
const winReason = ref('')
const error = ref('')
const submitting = ref(false)

const stageOptions = STAGE_OPTIONS.map(o => ({ value: o.value, label: o.label }))

watch(
  () => [props.open, props.initialTargetStage] as const,
  ([isOpen, next]) => {
    if (!isOpen) return
    targetStage.value = next
    probability.value = STAGE_DEFAULT_PROBABILITY[next]
    note.value = ''
    lossReason.value = ''
    winReason.value = ''
    error.value = ''
  },
  { immediate: true },
)

watch(targetStage, next => {
  probability.value = STAGE_DEFAULT_PROBABILITY[next]
})

async function submit() {
  error.value = ''
  if (targetStage.value === props.currentStage) {
    error.value = `Deal is already in ${STAGE_LABELS[props.currentStage]}.`
    return
  }
  if (targetStage.value === 'closed-lost' && !lossReason.value.trim()) {
    error.value = 'Loss reason is required when marking a deal Closed Lost.'
    return
  }
  if (probability.value < 0 || probability.value > 100) {
    error.value = 'Probability must be between 0 and 100.'
    return
  }
  submitting.value = true
  try {
    let combinedNote = note.value.trim()
    if (targetStage.value === 'closed-won' && winReason.value.trim()) {
      const winLine = `Win reason: ${winReason.value.trim()}`
      combinedNote = combinedNote ? `${combinedNote}\n${winLine}` : winLine
    }
    await props.onSubmitTransition({
      stage: targetStage.value,
      note: combinedNote || undefined,
      lossReason: targetStage.value === 'closed-lost' ? lossReason.value.trim() : undefined,
      probability: probability.value,
    })
    emit('close')
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div v-if="open" class="crm-modal-backdrop" role="dialog" aria-modal="true" :aria-label="`Update stage for ${dealTitle}`" @click.self="emit('close')">
    <form class="crm-modal" @submit.prevent="submit">
      <div class="crm-modal__header">
        <div>
          <h3 class="crm-modal__title">Advance stage</h3>
          <p class="crm-muted">{{ dealTitle }} · currently {{ STAGE_LABELS[currentStage] }}</p>
        </div>
        <button class="k-btn k-btn--text" type="button" aria-label="Close" @click="emit('close')">
          <X :size="16" aria-hidden="true" />
        </button>
      </div>

      <div class="crm-field-grid">
        <label class="crm-field">
          <span class="crm-field-label">Target stage</span>
          <FormSelect
            :model-value="targetStage"
            :options="stageOptions"
            aria-label="Target stage"
            @update:model-value="targetStage = $event as DealStage"
          />
        </label>
        <label class="crm-field">
          <span class="crm-field-label">Win probability (%)</span>
          <input v-model.number="probability" class="k-input" type="number" min="0" max="100" />
        </label>
      </div>

      <label v-if="targetStage === 'closed-lost'" class="crm-field">
        <span class="crm-field-label">Loss reason (required)</span>
        <input v-model="lossReason" class="k-input" type="text" placeholder="e.g. Budget frozen, selected competitor, deferred" required />
      </label>

      <label v-else-if="targetStage === 'closed-won'" class="crm-field">
        <span class="crm-field-label">Win reason (optional)</span>
        <input v-model="winReason" class="k-input" type="text" placeholder="e.g. Executive sponsor alignment, strongest ROI, faster rollout" />
      </label>

      <label class="crm-field">
        <span class="crm-field-label">Transition note (optional)</span>
        <textarea v-model="note" class="k-input" rows="3" placeholder="What moved this deal forward?" />
      </label>

      <InlineNotification v-if="error" tone="error" :message="error" />

      <div class="crm-modal__actions">
        <button class="k-btn k-btn--ghost" type="button" @click="emit('close')">Cancel</button>
        <button
          class="k-btn"
          :class="targetStage === 'closed-lost' ? 'k-btn--danger-solid' : 'k-btn--primary'"
          type="submit"
          :disabled="submitting"
        >
          {{ submitting ? 'Updating…' : `Move to ${STAGE_LABELS[targetStage]}` }}
        </button>
      </div>
    </form>
  </div>
</template>
