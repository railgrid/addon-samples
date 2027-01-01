<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { Plus } from 'lucide-vue-next'
import { ref, watch } from 'vue'
import { GROUP, NAME_PATTERN, TIMEZONE_OPTIONS, VERSION, WEEKDAYS, parseMembersText, slugify } from '../addon'
import { errorMessage, type StandupsAPI } from '../api'

const props = defineProps<{
  open: boolean
  api: StandupsAPI
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  created: [teamName: string]
}>()

const displayName = ref('')
const name = ref('')
const nameTouched = ref(false)
const timezone = ref('America/Los_Angeles')
const promptHour = ref(9)
const scheduleDays = ref<number[]>([1, 2, 3, 4, 5])
const leadEmail = ref('')
const membersText = ref('')
const notes = ref('')
const saving = ref(false)
const formError = ref<string | null>(null)

watch(() => props.open, isOpen => {
  if (!isOpen) return
  displayName.value = ''
  name.value = ''
  nameTouched.value = false
  timezone.value = 'America/Los_Angeles'
  promptHour.value = 9
  scheduleDays.value = [1, 2, 3, 4, 5]
  leadEmail.value = ''
  membersText.value = ''
  notes.value = ''
  formError.value = null
})

watch(displayName, val => {
  if (!nameTouched.value) name.value = slugify(val)
})

function toggleDay(day: number) {
  if (scheduleDays.value.includes(day)) {
    if (scheduleDays.value.length > 1) {
      scheduleDays.value = scheduleDays.value.filter(d => d !== day)
    }
  } else {
    scheduleDays.value = [...scheduleDays.value, day].sort((a, b) => a - b)
  }
}

async function create() {
  formError.value = null
  const teamName = name.value.trim()
  if (!displayName.value.trim()) {
    formError.value = 'Display name is required.'
    return
  }
  if (!NAME_PATTERN.test(teamName)) {
    formError.value = 'Team slug must be lowercase letters, numbers, and hyphens.'
    return
  }
  const members = parseMembersText(membersText.value)
  saving.value = true
  try {
    await props.api.createTeam({
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'StandupTeam',
      metadata: { name: teamName },
      spec: {
        displayName: displayName.value.trim(),
        slug: teamName,
        timezone: timezone.value,
        scheduleDays: scheduleDays.value,
        promptHour: Number(promptHour.value) || 9,
        leadEmail: leadEmail.value.trim() || members[0]?.email || '',
        members,
        active: true,
        notes: notes.value.trim(),
      },
    })
    // Seed a default daily check-in prompt so the team is immediately usable.
    await props.api.createPrompt({
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'CheckinPrompt',
      metadata: { name: `${teamName}-daily` },
      spec: {
        teamRef: teamName,
        title: 'Daily Async Check-in',
        cadence: 'daily',
        active: true,
        questions: [
          { id: 'yesterday', text: 'What did you finish yesterday?', required: true, kind: 'text' },
          { id: 'today', text: 'What are you focused on today?', required: true, kind: 'text' },
          { id: 'blockers', text: 'Any blockers or help needed?', required: false, kind: 'blocker' },
          { id: 'mood', text: 'How are you feeling about pace?', required: true, kind: 'mood' },
        ],
      },
    })
    emit('update:open', false)
    emit('created', teamName)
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
    title="New Standup Team"
    description="Creates a StandupTeam and a default Daily Async Check-in prompt."
    size="md"
    :busy="saving"
    @update:open="emit('update:open', $event)"
  >
    <form id="su-new-team-form" class="su-form" @submit.prevent="create">
      <div class="su-form-grid">
        <div class="su-field">
          <label class="su-field-label" for="su-team-display">Display Name</label>
          <input id="su-team-display" v-model="displayName" class="k-input" placeholder="Core Platform" required />
        </div>
        <div class="su-field">
          <label class="su-field-label" for="su-team-slug">Slug</label>
          <input id="su-team-slug" v-model="name" class="k-input" placeholder="core-platform" required @input="nameTouched = true" />
        </div>
      </div>

      <div class="su-form-grid">
        <div class="su-field">
          <label class="su-field-label" for="su-team-tz">Timezone</label>
          <FormSelect id="su-team-tz" v-model="timezone" :options="TIMEZONE_OPTIONS" />
        </div>
        <div class="su-field">
          <label class="su-field-label" for="su-team-hour">Reminder Hour (0–23)</label>
          <input id="su-team-hour" v-model.number="promptHour" class="k-input" type="number" min="0" max="23" />
        </div>
      </div>

      <div class="su-field">
        <span class="su-field-label">Schedule Days</span>
        <div class="su-day-pills">
          <button
            v-for="w in WEEKDAYS"
            :key="w.day"
            type="button"
            class="su-day-pill"
            :class="{ 'is-selected': scheduleDays.includes(w.day) }"
            @click="toggleDay(w.day)"
          >
            {{ w.short }}
          </button>
        </div>
      </div>

      <div class="su-field">
        <label class="su-field-label" for="su-team-lead">Lead Email</label>
        <input id="su-team-lead" v-model="leadEmail" class="k-input" type="email" placeholder="lead@example.com" />
      </div>

      <div class="su-field">
        <label class="su-field-label" for="su-team-members">Members (one per line: Name, email, role)</label>
        <textarea
          id="su-team-members"
          v-model="membersText"
          class="k-input su-textarea"
          placeholder="Maya Chen, maya@acme.dev, Staff Engineer&#10;Liam Patel, liam@acme.dev, Backend Engineer"
        />
      </div>

      <div class="su-field">
        <label class="su-field-label" for="su-team-notes">Team Norms (optional)</label>
        <textarea id="su-team-notes" v-model="notes" class="k-input su-textarea" placeholder="Async before 10am local time; escalate blockers older than 24h." />
      </div>

      <p v-if="formError" class="su-field-error" role="alert">{{ formError }}</p>
    </form>

    <template #footer>
      <button class="k-btn k-btn--ghost" type="button" :disabled="saving" @click="emit('update:open', false)">Cancel</button>
      <button class="k-btn k-btn--primary" type="submit" form="su-new-team-form" :disabled="saving">
        <Plus :size="14" aria-hidden="true" />
        {{ saving ? 'Creating…' : 'Create Team' }}
      </button>
    </template>
  </ModalDialog>
</template>
