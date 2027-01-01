<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { AlertCircle, TrendingDown } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  computeLocalProgress,
  formatMetric,
  type Confidence,
  type MetricType,
} from '../addon'
import { errorMessage, type OKRsAPI } from '../api'

export interface CheckinTarget {
  name: string
  title: string
  metricType: MetricType
  startValue: number
  targetValue: number
  currentValue: number
  confidence: Confidence
}

const props = defineProps<{
  open: boolean
  target: CheckinTarget | null
  api: OKRsAPI
}>()

const emit = defineEmits<{
  close: []
  saved: []
}>()

const valueInput = ref('0')
const confidence = ref<Confidence>('medium')
const note = ref('')
const blocker = ref('')
const busy = ref(false)
const err = ref('')

const confidenceChoices: Array<{ value: Confidence; label: string; hint: string }> = [
  { value: 'high', label: 'High', hint: 'On pace' },
  { value: 'medium', label: 'Medium', hint: 'Watching risk' },
  { value: 'low', label: 'Low', hint: 'Needs help' },
]

const booleanOptions = [
  { value: '0', label: 'Open (0)' },
  { value: '1', label: 'Done (1)' },
]

watch(
  () => [props.open, props.target] as const,
  ([isOpen, t]) => {
    if (isOpen && t) {
      valueInput.value = String(t.currentValue ?? 0)
      confidence.value = t.confidence || 'medium'
      note.value = ''
      blocker.value = ''
      err.value = ''
    }
  },
  { immediate: true },
)

const isDecreasing = computed(() => {
  if (!props.target) return false
  return props.target.targetValue < props.target.startValue
})

const sliderMin = computed(() => {
  if (!props.target) return 0
  return Math.min(props.target.startValue, props.target.targetValue, props.target.currentValue)
})

const sliderMax = computed(() => {
  if (!props.target) return 100
  const max = Math.max(props.target.startValue, props.target.targetValue, props.target.currentValue)
  return max === sliderMin.value ? sliderMin.value + 1 : max
})

const numericValue = computed(() => {
  const n = Number(valueInput.value)
  return Number.isFinite(n) ? Math.trunc(n) : 0
})

const prevPct = computed(() => {
  if (!props.target) return 0
  return computeLocalProgress(props.target.metricType, props.target.startValue, props.target.targetValue, props.target.currentValue)
})

const previewPct = computed(() => {
  if (!props.target) return 0
  return computeLocalProgress(props.target.metricType, props.target.startValue, props.target.targetValue, numericValue.value)
})

const deltaPct = computed(() => previewPct.value - prevPct.value)

async function submit(): Promise<void> {
  if (!props.target) return
  if (!Number.isFinite(Number(valueInput.value))) {
    err.value = 'Enter a valid integer value.'
    return
  }
  busy.value = true
  err.value = ''
  const combinedNote = [note.value.trim(), blocker.value.trim() ? `Blocker: ${blocker.value.trim()}` : '']
    .filter(Boolean)
    .join('\n')
  try {
    await props.api.checkinKeyResult(props.target.name, {
      value: numericValue.value,
      confidence: confidence.value,
      note: combinedNote,
    })
    emit('saved')
    emit('close')
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="Weekly Key Result Check-in"
    :description="target?.title"
    size="md"
    :busy="busy"
    @close="emit('close')"
  >
    <form v-if="target" class="ok-modal-scope ok-form" @submit.prevent="submit">
      <div v-if="err" class="ok-notice ok-notice--danger" role="alert">
        <AlertCircle :size="14" aria-hidden="true" />
        <span>{{ err }}</span>
      </div>

      <div class="ok-tinted-panel">
        <div class="ok-checkin-preview-head">
          <span class="ok-kr-meta ok-tabular">
            Start {{ formatMetric(target.metricType, target.startValue) }} ·
            Current {{ formatMetric(target.metricType, target.currentValue) }} ·
            Target {{ formatMetric(target.metricType, target.targetValue) }}
            <span v-if="isDecreasing" class="ok-inline-flag">
              <TrendingDown :size="11" aria-hidden="true" /> lower is better
            </span>
          </span>
          <span :class="['ok-badge ok-tabular', deltaPct >= 0 ? 'ok-badge--accent' : 'ok-badge--warning']">
            {{ previewPct }}% ({{ deltaPct >= 0 ? `+${deltaPct}` : deltaPct }} pts)
          </span>
        </div>
        <div class="ok-progress-track">
          <div class="ok-progress-fill" :style="{ width: `${previewPct}%` }" />
        </div>
      </div>

      <div class="ok-field">
        <label for="checkin-value">
          New value
          <span v-if="target.metricType === 'currency_cents'"> (cents)</span>
          <span v-else-if="target.metricType === 'percent'"> (%)</span>
        </label>
        <FormSelect
          v-if="target.metricType === 'boolean'"
          id="checkin-value"
          v-model="valueInput"
          :options="booleanOptions"
        />
        <div v-else class="ok-slider-group">
          <input
            v-model="valueInput"
            class="ok-range-slider"
            type="range"
            :min="sliderMin"
            :max="sliderMax"
            step="1"
            aria-label="Adjust key result value"
          />
          <input
            id="checkin-value"
            v-model="valueInput"
            class="k-input ok-tabular"
            type="number"
            step="1"
            style="width: 132px;"
            required
          />
        </div>
      </div>

      <div class="ok-field">
        <label>Confidence</label>
        <div class="ok-conf-picker" role="radiogroup" aria-label="Confidence level">
          <button
            v-for="choice in confidenceChoices"
            :key="choice.value"
            type="button"
            role="radio"
            :aria-checked="confidence === choice.value"
            :class="[
              'ok-conf-btn',
              `ok-conf-btn--${choice.value}`,
              confidence === choice.value ? 'ok-conf-btn--selected' : '',
            ]"
            @click="confidence = choice.value"
          >
            <span class="ok-conf-btn__title">{{ choice.label }}</span>
            <span class="ok-conf-btn__hint">{{ choice.hint }}</span>
          </button>
        </div>
      </div>

      <div class="ok-field">
        <label for="checkin-note">Progress update</label>
        <textarea
          id="checkin-note"
          v-model="note"
          class="k-input"
          placeholder="What moved the needle this week?"
        />
      </div>

      <div class="ok-field">
        <label for="checkin-blocker">Blocker or ask (optional)</label>
        <input
          id="checkin-blocker"
          v-model="blocker"
          class="k-input"
          placeholder="e.g., Waiting on SSO security review from Platform"
        />
      </div>

      <div class="ok-modal-actions">
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="emit('close')">
          Cancel
        </button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="busy">
          {{ busy ? 'Saving…' : 'Save check-in' }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
