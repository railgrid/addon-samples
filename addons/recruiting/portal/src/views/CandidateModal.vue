<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import { computed, ref, watch } from 'vue'
import { slugify, type CandidateSource, type CandidateStage, type JobView } from '../addon'
import { errorMessage, type RecruitingAPI } from '../api'

const props = defineProps<{
  open: boolean
  api: RecruitingAPI
  jobs: JobView[]
  defaultJob?: string
}>()

const emit = defineEmits<{
  close: []
  created: [name: string]
}>()

const fullName = ref('')
const email = ref('')
const jobRef = ref('')
const source = ref<CandidateSource>('inbound')
const stage = ref<CandidateStage>('applied')
const currentCompany = ref('')
const location = ref('')
const referrer = ref('')
const portfolioUrl = ref('')
const notes = ref('')
const busy = ref(false)
const formError = ref('')

const jobOptions = computed(() =>
  props.jobs.map(j => ({ value: j.name, label: j.code ? `${j.title} (${j.code})` : j.title })),
)

const sourceOptions = [
  { value: 'referral', label: 'Referral' },
  { value: 'inbound', label: 'Inbound' },
  { value: 'outbound', label: 'Outbound' },
  { value: 'agency', label: 'Agency' },
  { value: 'internal', label: 'Internal' },
]

const stageOptions = [
  { value: 'applied', label: 'Applied' },
  { value: 'screen', label: 'Screen' },
  { value: 'interview', label: 'Interview' },
  { value: 'onsite', label: 'Onsite' },
  { value: 'offer', label: 'Offer' },
]

watch(() => props.open, isOpen => {
  if (isOpen) {
    fullName.value = ''
    email.value = ''
    jobRef.value = props.defaultJob || props.jobs[0]?.name || ''
    source.value = 'inbound'
    stage.value = 'applied'
    currentCompany.value = ''
    location.value = ''
    referrer.value = ''
    portfolioUrl.value = ''
    notes.value = ''
    formError.value = ''
  }
})

const derivedName = computed(() => slugify(fullName.value))

async function submit() {
  formError.value = ''
  if (!fullName.value.trim()) {
    formError.value = 'Candidate name is required.'
    return
  }
  if (!email.value.trim() || !email.value.includes('@')) {
    formError.value = 'A valid email address is required.'
    return
  }
  if (!jobRef.value) {
    formError.value = 'Select a job opening first.'
    return
  }
  const name = derivedName.value
  if (!name) {
    formError.value = 'Candidate name must contain letters or numbers.'
    return
  }

  const today = new Date().toISOString().slice(0, 10)
  busy.value = true
  try {
    await props.api.createCandidate({
      metadata: { name },
      spec: {
        jobRef: jobRef.value,
        fullName: fullName.value.trim(),
        email: email.value.trim(),
        source: source.value,
        stage: stage.value,
        currentCompany: currentCompany.value.trim() || undefined,
        location: location.value.trim() || undefined,
        referrer: referrer.value.trim() || undefined,
        portfolioUrl: portfolioUrl.value.trim() || undefined,
        appliedAt: today,
        stageEnteredAt: today,
        notes: notes.value.trim() || undefined,
      },
    })
    toast('ok', `Added candidate "${fullName.value.trim()}"`)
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
    title="Add candidate"
    description="Track a new applicant against a job opening in this workspace."
    size="md"
    :busy="busy"
    @close="emit('close')"
  >
    <form id="rc-new-cand-form" class="rc-form-grid" @submit.prevent="submit">
      <div class="rc-field rc-form-full">
        <label class="rc-field-label" for="rc-cand-name">Full name *</label>
        <input id="rc-cand-name" v-model="fullName" class="k-input" placeholder="Elena Rostova" required />
        <span v-if="derivedName" class="rc-cell-sub">Object name: {{ derivedName }}</span>
      </div>

      <div class="rc-field rc-form-full">
        <label class="rc-field-label" for="rc-cand-email">Email *</label>
        <input id="rc-cand-email" v-model="email" class="k-input" type="email" placeholder="elena@example.org" required />
      </div>

      <div class="rc-field rc-form-full">
        <label class="rc-field-label" for="rc-cand-job">Job opening *</label>
        <FormSelect id="rc-cand-job" v-model="jobRef" :options="jobOptions" placeholder="Create a job opening first" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-cand-source">Source</label>
        <FormSelect id="rc-cand-source" v-model="source" :options="sourceOptions" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-cand-stage">Initial stage</label>
        <FormSelect id="rc-cand-stage" v-model="stage" :options="stageOptions" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-cand-company">Current company</label>
        <input id="rc-cand-company" v-model="currentCompany" class="k-input" placeholder="CloudScale" />
      </div>

      <div class="rc-field">
        <label class="rc-field-label" for="rc-cand-location">Location</label>
        <input id="rc-cand-location" v-model="location" class="k-input" placeholder="Seattle, WA" />
      </div>

      <div v-if="source === 'referral'" class="rc-field rc-form-full">
        <label class="rc-field-label" for="rc-cand-referrer">Referrer</label>
        <input id="rc-cand-referrer" v-model="referrer" class="k-input" placeholder="Maya Lin" />
      </div>

      <div class="rc-field rc-form-full">
        <label class="rc-field-label" for="rc-cand-url">Portfolio / Resume URL</label>
        <input id="rc-cand-url" v-model="portfolioUrl" class="k-input" type="url" placeholder="https://github.com/..." />
      </div>

      <div class="rc-field rc-form-full">
        <label class="rc-field-label" for="rc-cand-notes">Notes</label>
        <textarea id="rc-cand-notes" v-model="notes" class="k-input" rows="2" placeholder="Sourcing context or compensation expectations." />
      </div>

      <p v-if="formError" class="rc-field-error rc-form-full">{{ formError }}</p>
    </form>

    <template #footer>
      <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="emit('close')">Cancel</button>
      <button class="k-btn k-btn--primary" type="submit" form="rc-new-cand-form" :disabled="busy || !jobs.length">
        {{ busy ? 'Adding...' : 'Add candidate' }}
      </button>
    </template>
  </ModalDialog>
</template>
