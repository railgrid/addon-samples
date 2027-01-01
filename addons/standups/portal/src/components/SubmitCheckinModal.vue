<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { CloudRain, Frown, Meh, Send, Smile, Sparkles } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { todayISODate, type CheckinPrompt, type StandupTeam } from '../addon'
import { errorMessage, type StandupsAPI } from '../api'

const props = defineProps<{
  open: boolean
  api: StandupsAPI
  teams: StandupTeam[]
  prompts: CheckinPrompt[]
  defaultTeam?: string
  defaultPrompt?: string
  defaultDate?: string
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  submitted: []
}>()

const selectedTeam = ref('')
const selectedPrompt = ref('')
const selectedMember = ref('')
const authorName = ref('')
const authorEmail = ref('')
const entryDate = ref(todayISODate())
const yesterday = ref('')
const today = ref('')
const blockerText = ref('')
const mood = ref(4)
const answers = ref<Record<string, string>>({})
const saving = ref(false)
const formError = ref<string | null>(null)

const moodOptions = [
  { value: 1, label: 'Struggling', icon: CloudRain },
  { value: 2, label: 'Low', icon: Frown },
  { value: 3, label: 'Steady', icon: Meh },
  { value: 4, label: 'Good', icon: Smile },
  { value: 5, label: 'Thriving', icon: Sparkles },
] as const

const teamOptions = computed(() =>
  props.teams.map(t => ({ value: t.metadata.name, label: t.spec?.displayName || t.metadata.name })),
)

const currentTeam = computed(() => props.teams.find(t => t.metadata.name === selectedTeam.value))
const teamPrompts = computed(() => props.prompts.filter(p => p.spec?.teamRef === selectedTeam.value))
const promptOptions = computed(() =>
  teamPrompts.value.map(p => ({ value: p.metadata.name, label: `${p.spec?.title || p.metadata.name} (${p.spec?.cadence || 'daily'})` })),
)
const activePrompt = computed(() => teamPrompts.value.find(p => p.metadata.name === selectedPrompt.value))
const customQuestions = computed(() => (activePrompt.value?.spec?.questions ?? []).filter(q => q.kind === 'text'))

const memberOptions = computed(() => [
  ...(currentTeam.value?.spec?.members ?? []).map(m => ({ value: m.email, label: `${m.name} (${m.email})` })),
  { value: '__custom__', label: 'Other member…' },
])

watch(() => props.open, isOpen => {
  if (!isOpen) return
  formError.value = null
  selectedTeam.value = props.defaultTeam || props.teams[0]?.metadata.name || ''
  entryDate.value = props.defaultDate || todayISODate()
  yesterday.value = ''
  today.value = ''
  blockerText.value = ''
  mood.value = 4
  answers.value = {}
})

watch(selectedTeam, () => {
  const candidates = teamPrompts.value
  if (props.defaultPrompt && candidates.some(p => p.metadata.name === props.defaultPrompt)) {
    selectedPrompt.value = props.defaultPrompt
  } else {
    selectedPrompt.value = candidates.find(p => p.spec?.active !== false)?.metadata.name || candidates[0]?.metadata.name || ''
  }
  const firstMember = currentTeam.value?.spec?.members?.[0]
  if (firstMember) {
    selectedMember.value = firstMember.email
    authorName.value = firstMember.name
    authorEmail.value = firstMember.email
  } else {
    selectedMember.value = '__custom__'
    authorName.value = ''
    authorEmail.value = ''
  }
})

watch(selectedMember, email => {
  if (email === '__custom__') return
  const member = currentTeam.value?.spec?.members?.find(m => m.email === email)
  if (member) {
    authorName.value = member.name
    authorEmail.value = member.email
  }
})

async function submit() {
  formError.value = null
  if (!selectedTeam.value) {
    formError.value = 'Select a team before submitting a check-in.'
    return
  }
  if (!authorEmail.value.trim()) {
    formError.value = 'Enter an author email address.'
    return
  }
  saving.value = true
  try {
    await props.api.submitCheckin(selectedTeam.value, {
      promptName: selectedPrompt.value || undefined,
      entryDate: entryDate.value || undefined,
      authorName: authorName.value.trim() || undefined,
      authorEmail: authorEmail.value.trim(),
      yesterday: yesterday.value.trim(),
      today: today.value.trim(),
      blockerText: blockerText.value.trim(),
      mood: mood.value,
      answers: answers.value,
    })
    emit('update:open', false)
    emit('submitted')
  } catch (e) {
    formError.value = errorMessage(e)
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="Submit Check-in"
    description="Daily check-ins update idempotently per team, prompt, date, and member email."
    size="md"
    :busy="saving"
    @update:open="emit('update:open', $event)"
  >
    <form id="su-submit-checkin-form" class="su-form" @submit.prevent="submit">
      <div class="su-form-grid">
        <div class="su-field">
          <label class="su-field-label" for="su-ci-team">Team</label>
          <FormSelect id="su-ci-team" v-model="selectedTeam" :options="teamOptions" placeholder="Select team" />
        </div>
        <div class="su-field">
          <label class="su-field-label" for="su-ci-prompt">Prompt</label>
          <FormSelect
            id="su-ci-prompt"
            v-model="selectedPrompt"
            :options="promptOptions"
            :disabled="promptOptions.length === 0"
            placeholder="No prompt configured"
          />
        </div>
      </div>

      <div class="su-form-grid">
        <div class="su-field">
          <label class="su-field-label" for="su-ci-member">Member</label>
          <FormSelect id="su-ci-member" v-model="selectedMember" :options="memberOptions" />
        </div>
        <div class="su-field">
          <label class="su-field-label" for="su-ci-date">Check-in Date</label>
          <input id="su-ci-date" v-model="entryDate" class="k-input" type="date" required />
        </div>
      </div>

      <div v-if="selectedMember === '__custom__'" class="su-form-grid">
        <div class="su-field">
          <label class="su-field-label" for="su-ci-name">Author Name</label>
          <input id="su-ci-name" v-model="authorName" class="k-input" placeholder="Alex Rivera" />
        </div>
        <div class="su-field">
          <label class="su-field-label" for="su-ci-email">Author Email</label>
          <input id="su-ci-email" v-model="authorEmail" class="k-input" type="email" placeholder="alex@example.com" required />
        </div>
      </div>

      <div class="su-field">
        <span class="su-field-label">Mood</span>
        <div class="su-mood-picker" role="radiogroup" aria-label="Team member mood">
          <button
            v-for="opt in moodOptions"
            :key="opt.value"
            type="button"
            class="su-mood-option"
            :class="{ 'is-selected': mood === opt.value }"
            :aria-checked="mood === opt.value"
            role="radio"
            @click="mood = opt.value"
          >
            <component :is="opt.icon" :size="16" aria-hidden="true" />
            <span>{{ opt.label }}</span>
          </button>
        </div>
      </div>

      <div class="su-field">
        <label class="su-field-label" for="su-ci-yesterday">Yesterday</label>
        <textarea id="su-ci-yesterday" v-model="yesterday" class="k-input su-textarea" placeholder="What did you wrap up since the last check-in?" />
      </div>

      <div class="su-field">
        <label class="su-field-label" for="su-ci-today">Today</label>
        <textarea id="su-ci-today" v-model="today" class="k-input su-textarea" placeholder="What are you focused on today?" />
      </div>

      <div class="su-field">
        <label class="su-field-label" for="su-ci-blocker">Blocker (optional)</label>
        <textarea id="su-ci-blocker" v-model="blockerText" class="k-input su-textarea" placeholder="Anything slowing you down or waiting on another team?" />
      </div>

      <div v-for="q in customQuestions" :key="q.id" class="su-field">
        <label class="su-field-label" :for="`su-ci-q-${q.id}`">{{ q.text }}</label>
        <input :id="`su-ci-q-${q.id}`" v-model="answers[q.id]" class="k-input" :required="q.required" />
      </div>

      <p v-if="formError" class="su-field-error" role="alert">{{ formError }}</p>
    </form>

    <template #footer>
      <button class="k-btn k-btn--ghost" type="button" :disabled="saving" @click="emit('update:open', false)">Cancel</button>
      <button class="k-btn k-btn--primary" type="submit" form="su-submit-checkin-form" :disabled="saving">
        <Send :size="14" aria-hidden="true" />
        {{ saving ? 'Submitting…' : 'Submit Check-in' }}
      </button>
    </template>
  </ModalDialog>
</template>
