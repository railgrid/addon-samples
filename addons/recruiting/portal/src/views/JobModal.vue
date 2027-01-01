<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { computed, ref, watch } from 'vue'
import { DEFAULT_RUBRIC_CRITERIA, slugify, type EmploymentType, type JobState } from '../addon'
import { errorMessage, type RecruitingAPI } from '../api'

const props = defineProps<{
  open: boolean
  api: RecruitingAPI
}>()

const emit = defineEmits<{
  close: []
  created: [name: string]
}>()

const title = ref('')
const code = ref('')
const department = ref('')
const location = ref('Remote')
const employmentType = ref<EmploymentType>('full_time')
const state = ref<JobState>('open')
const headcount = ref('1')
const hiringManager = ref('')
const recruiter = ref('')
const salaryMinDollars = ref('')
const salaryMaxDollars = ref('')
const targetCloseDate = ref('')
const rubricText = ref(DEFAULT_RUBRIC_CRITERIA.join('\n'))
const notes = ref('')
const busy = ref(false)
const formError = ref('')

const employmentOptions = [
  { value: 'full_time', label: 'Full-time' },
  { value: 'part_time', label: 'Part-time' },
  { value: 'contract', label: 'Contract' },
  { value: 'intern', label: 'Intern' },
]

const stateOptions = [
  { value: 'open', label: 'Open' },
  { value: 'draft', label: 'Draft' },
  { value: 'paused', label: 'Paused' },
  { value: 'closed', label: 'Closed' },
]

watch(() => props.open, isOpen => {
  if (isOpen) {
    title.value = ''
    code.value = ''
    department.value = ''
    location.value = 'Remote'
    employmentType.value = 'full_time'
    state.value = 'open'
    headcount.value = '1'
    hiringManager.value = ''
    recruiter.value = ''
    salaryMinDollars.value = ''
    salaryMaxDollars.value = ''
    targetCloseDate.value = ''
    rubricText.value = DEFAULT_RUBRIC_CRITERIA.join('\n')
    notes.value = ''
    formError.value = ''
  }
})

const derivedName = computed(() => slugify(title.value))

async function submit() {
  formError.value = ''
  if (!title.value.trim()) {
    formError.value = 'Role title is required.'
    return
  }
  const name = derivedName.value
  if (!name) {
    formError.value = 'Role title must contain letters or numbers.'
    return
  }
  const hc = Number.parseInt(headcount.value, 10)
  if (!Number.isFinite(hc) || hc < 1) {
    formError.value = 'Headcount must be at least 1.'
    return
  }
  const minVal = salaryMinDollars.value.trim() ? Number.parseInt(salaryMinDollars.value, 10) : 0
  const maxVal = salaryMaxDollars.value.trim() ? Number.parseInt(salaryMaxDollars.value, 10) : 0
  if (minVal > 0 && maxVal > 0 && maxVal < minVal) {
    formError.value = 'Maximum salary must be greater than or equal to minimum salary.'
    return
  }
  const criteria = rubricText.value
    .split(/[\n,]/)
    .map(c => c.trim())
    .filter(Boolean)

  busy.value = true
  try {
    await props.api.createJob({
      metadata: { name },
      spec: {
        title: title.value.trim(),
        code: code.value.trim() || undefined,
        department: department.value.trim() || undefined,
        location: location.value.trim() || undefined,
        employmentType: employmentType.value,
        state: state.value,
        headcount: hc,
        hiringManager: hiringManager.value.trim() || undefined,
        recruiter: recruiter.value.trim() || undefined,
        salaryMinCents: minVal > 0 ? minVal * 100 : undefined,
        salaryMaxCents: maxVal > 0 ? maxVal * 100 : undefined,
        openedAt: state.value === 'open' ? new Date().toISOString().slice(0, 10) : undefined,
        targetCloseDate: targetCloseDate.value || undefined,
        rubricCriteria: criteria.length ? criteria : [...DEFAULT_RUBRIC_CRITERIA],
        notes: notes.value.trim() || undefined,
      },
    })
    toast('ok', `Created job opening "${title.value.trim()}"`)
    emit('created', name)
    emit('close')
  } catch (e) {
    formError.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <ModalDialog
    :open="open"
    panel-class="rc-modal-scope"
    title="New job opening"
    description="Create a hiring requisition with headcount target, salary band, and interview rubric."
    size="lg"
    :busy="busy"
    @close="emit('close')"
  >
    <form id="rc-new-job-form" class="rc-form-grid" @submit.prevent="submit">
      <div class="rc-field rc-form-full">
        <label class="rc-field-label" for="rc-job-title">Role title *</label>
        <input id="rc-job-title" v-model="title" class="k-input" placeholder="Staff Platform Engineer" required />
        <span v-if="derivedName" class="rc-cell-sub">Object name: {{ derivedName }}</span>
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-code">Requisition code</label>
        <input id="rc-job-code" v-model="code" class="k-input" placeholder="REQ-2026-030" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-dept">Department</label>
        <input id="rc-job-dept" v-model="department" class="k-input" placeholder="Infrastructure" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-location">Location</label>
        <input id="rc-job-location" v-model="location" class="k-input" placeholder="Remote (US/EU)" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-emp">Employment type</label>
        <FormSelect id="rc-job-emp" v-model="employmentType" :options="employmentOptions" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-state">Initial state</label>
        <FormSelect id="rc-job-state" v-model="state" :options="stateOptions" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-headcount">Headcount</label>
        <input id="rc-job-headcount" v-model="headcount" class="k-input" type="number" min="1" max="500" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-hm">Hiring manager</label>
        <input id="rc-job-hm" v-model="hiringManager" class="k-input" placeholder="Maya Lin" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-recruiter">Recruiter</label>
        <input id="rc-job-recruiter" v-model="recruiter" class="k-input" placeholder="Jordan Brooks" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-sal-min">Min base salary (USD)</label>
        <input id="rc-job-sal-min" v-model="salaryMinDollars" class="k-input" type="number" min="0" step="1000" placeholder="190000" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-sal-max">Max base salary (USD)</label>
        <input id="rc-job-sal-max" v-model="salaryMaxDollars" class="k-input" type="number" min="0" step="1000" placeholder="230000" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-job-close">Target close date</label>
        <input id="rc-job-close" v-model="targetCloseDate" class="k-input" type="date" />
      </div>

      <div class="rc-field rc-form-full">
        <label class="rc-field-label" for="rc-job-rubric">Interview rubric criteria (one per line)</label>
        <textarea id="rc-job-rubric" v-model="rubricText" class="k-input" rows="4" />
      </div>

      <div class="rc-field rc-form-full">
        <label class="rc-field-label" for="rc-job-notes">Notes</label>
        <textarea id="rc-job-notes" v-model="notes" class="k-input" rows="2" placeholder="Hiring plan context, level calibration, or sourcing brief." />
      </div>

      <p v-if="formError" class="rc-field-error rc-form-full">{{ formError }}</p>
    </form>

    <template #footer>
      <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="emit('close')">Cancel</button>
      <button class="k-btn k-btn--primary" type="submit" form="rc-new-job-form" :disabled="busy">
        {{ busy ? 'Creating...' : 'Create opening' }}
      </button>
    </template>
  </ModalDialog>
</template>
