<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { Calendar, Clock, X } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { errorMessage } from '../api'
import {
  companionClient,
  type SchedulerBooking,
  type SchedulerEventType,
  type SchedulerSlot,
} from '../lib/railgridIntegrations'
import type { CrmContext } from '../context'

const props = defineProps<{
  open: boolean
  ctx: CrmContext
  eventTypes: SchedulerEventType[]
  defaultGuestName?: string
  defaultGuestEmail?: string
  subjectContext: string
}>()

const emit = defineEmits<{
  close: []
  booked: [booking: SchedulerBooking, eventTypeTitle: string]
}>()

const client = computed(() => companionClient(props.ctx))
const selectedEventType = ref('')
const guestName = ref('')
const guestEmail = ref('')
const selectedDate = ref('')
const timezone = ref(Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC')
const selectedSlot = ref('')
const fallbackTime = ref('10:00')
const notes = ref('')
const slots = ref<SchedulerSlot[]>([])
const loadingSlots = ref(false)
const submitting = ref(false)
const formError = ref('')

const eventOptions = computed(() =>
  props.eventTypes.map(et => ({
    value: et.metadata.name,
    label: `${et.spec?.title || et.metadata.name}${et.spec?.durationMinutes ? ` (${et.spec.durationMinutes}m)` : ''}`,
  })),
)

const timezoneOptions = [
  'UTC',
  'America/Los_Angeles',
  'America/New_York',
  'America/Chicago',
  'Europe/London',
  'Europe/Berlin',
  'Asia/Tokyo',
].map(tz => ({ value: tz, label: tz }))

function tomorrowISO(): string {
  const d = new Date()
  d.setUTCDate(d.getUTCDate() + 1)
  return d.toISOString().slice(0, 10)
}

watch(
  () => props.open,
  isOpen => {
    if (!isOpen) return
    selectedEventType.value = props.eventTypes[0]?.metadata.name || ''
    guestName.value = props.defaultGuestName || ''
    guestEmail.value = props.defaultGuestEmail || ''
    selectedDate.value = tomorrowISO()
    selectedSlot.value = ''
    fallbackTime.value = '10:00'
    notes.value = `Discovery call re: ${props.subjectContext}`
    formError.value = ''
    void refreshSlots()
  },
)

watch([selectedEventType, selectedDate, timezone], () => {
  if (props.open) void refreshSlots()
})

async function refreshSlots() {
  if (!selectedEventType.value || !selectedDate.value) {
    slots.value = []
    return
  }
  loadingSlots.value = true
  selectedSlot.value = ''
  try {
    slots.value = await client.value.listSlots(selectedEventType.value, selectedDate.value, timezone.value)
    if (slots.value.length) selectedSlot.value = slots.value[0].startsAt
  } finally {
    loadingSlots.value = false
  }
}

async function submit() {
  formError.value = ''
  if (!selectedEventType.value) {
    formError.value = 'Select an event type.'
    return
  }
  if (!guestName.value.trim() || !guestEmail.value.trim()) {
    formError.value = 'Guest name and email are required.'
    return
  }
  const startsAt = selectedSlot.value || new Date(`${selectedDate.value}T${fallbackTime.value}:00Z`).toISOString()
  submitting.value = true
  try {
    const booking = await client.value.bookEvent(selectedEventType.value, {
      startsAt,
      guestName: guestName.value.trim(),
      guestEmail: guestEmail.value.trim(),
      guestTimezone: timezone.value,
      notes: notes.value.trim() || undefined,
      skipAvailabilityCheck: !selectedSlot.value,
    })
    const et = props.eventTypes.find(e => e.metadata.name === selectedEventType.value)
    emit('booked', booking, et?.spec?.title || selectedEventType.value)
    emit('close')
  } catch (e) {
    formError.value = errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div v-if="open" class="crm-modal-backdrop" role="dialog" aria-modal="true" aria-label="Book Discovery Call" @click.self="emit('close')">
    <form class="crm-modal" @submit.prevent="submit">
      <div class="crm-modal__header">
        <div>
          <h3 class="crm-modal__title"><Calendar :size="16" aria-hidden="true" /> Book Discovery Call</h3>
          <p class="crm-muted">Schedules via Railgrid Scheduler and logs the meeting in CRM.</p>
        </div>
        <button class="k-btn k-btn--text" type="button" aria-label="Close" @click="emit('close')">
          <X :size="16" aria-hidden="true" />
        </button>
      </div>

      <label class="crm-field">
        <span class="crm-field-label">Event type</span>
        <FormSelect v-model="selectedEventType" :options="eventOptions" placeholder="Select event type…" aria-label="Event type" />
      </label>

      <div class="crm-field-grid">
        <label class="crm-field">
          <span class="crm-field-label">Guest name</span>
          <input v-model="guestName" class="k-input" type="text" placeholder="Maya Patel" required />
        </label>
        <label class="crm-field">
          <span class="crm-field-label">Guest email</span>
          <input v-model="guestEmail" class="k-input" type="email" placeholder="maya@company.io" required />
        </label>
      </div>

      <div class="crm-field-grid">
        <label class="crm-field">
          <span class="crm-field-label">Date</span>
          <input v-model="selectedDate" class="k-input" type="date" required />
        </label>
        <label class="crm-field">
          <span class="crm-field-label">Timezone</span>
          <FormSelect v-model="timezone" :options="timezoneOptions" aria-label="Timezone" />
        </label>
      </div>

      <div class="crm-field">
        <span class="crm-field-label">
          <Clock :size="12" aria-hidden="true" /> Available slots
        </span>
        <p v-if="loadingSlots" class="crm-muted">Checking availability…</p>
        <div v-else-if="slots.length" class="crm-slot-grid">
          <button
            v-for="slot in slots.slice(0, 12)"
            :key="slot.startsAt"
            type="button"
            class="k-btn"
            :class="selectedSlot === slot.startsAt ? 'k-btn--primary' : 'k-btn--ghost'"
            @click="selectedSlot = slot.startsAt"
          >
            {{ slot.displayStart }}
          </button>
        </div>
        <div v-else class="crm-field-grid">
          <input v-model="fallbackTime" class="k-input" type="time" aria-label="Preferred UTC time" />
          <span class="crm-muted" style="align-self: center">Custom UTC time (no open slot window returned).</span>
        </div>
      </div>

      <label class="crm-field">
        <span class="crm-field-label">Agenda / notes</span>
        <textarea v-model="notes" class="k-input" rows="2" placeholder="Goals, participants, prep links…" />
      </label>

      <InlineNotification v-if="formError" tone="error" :message="formError" />

      <div class="crm-modal__actions">
        <button class="k-btn k-btn--ghost" type="button" @click="emit('close')">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting || !eventOptions.length">
          {{ submitting ? 'Booking…' : 'Confirm booking' }}
        </button>
      </div>
    </form>
  </div>
</template>
