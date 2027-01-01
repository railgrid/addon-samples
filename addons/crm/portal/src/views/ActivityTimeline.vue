<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import { ArrowRightLeft, Calendar, Mail, MessageSquare, Phone, StickyNote } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import { ACTIVITY_TYPE_OPTIONS, type Activity, type ActivityType, type UserActivityType } from '../addon'
import { errorMessage, type LogActivityInput } from '../api'

const props = defineProps<{
  activities: Activity[]
  loading?: boolean
  error?: string | null
  placeholder?: string
  showEntityBadge?: boolean
  submitActivity: (input: LogActivityInput) => Promise<void>
}>()

const typeOptions = ACTIVITY_TYPE_OPTIONS.map(o => ({ value: o.value, label: o.label }))
const activityType = ref<UserActivityType>('note')
const subject = ref('')
const body = ref('')
const submitting = ref(false)
const submitError = ref('')
const filterType = ref<'all' | ActivityType>('all')

const FILTER_OPTIONS: Array<{ value: 'all' | ActivityType; label: string }> = [
  { value: 'all', label: 'All' },
  { value: 'note', label: 'Notes' },
  { value: 'call', label: 'Calls' },
  { value: 'email', label: 'Emails' },
  { value: 'meeting', label: 'Meetings' },
  { value: 'stage_change', label: 'Stage changes' },
]

const filtered = computed(() => {
  if (filterType.value === 'all') return props.activities
  return props.activities.filter(a => a.activityType === filterType.value)
})

function iconFor(type: ActivityType) {
  switch (type) {
    case 'call':
      return Phone
    case 'email':
      return Mail
    case 'meeting':
      return Calendar
    case 'stage_change':
      return ArrowRightLeft
    default:
      return StickyNote
  }
}

function badgeClass(type: ActivityType): string {
  switch (type) {
    case 'stage_change':
      return 'crm-badge--accent'
    case 'meeting':
      return 'k-badge--success'
    case 'call':
      return 'k-badge--warning'
    default:
      return 'k-badge--muted'
  }
}

function labelFor(type: ActivityType): string {
  switch (type) {
    case 'stage_change':
      return 'Stage'
    case 'meeting':
      return 'Meeting'
    case 'call':
      return 'Call'
    case 'email':
      return 'Email'
    default:
      return 'Note'
  }
}

async function onSubmit() {
  submitError.value = ''
  if (!subject.value.trim()) {
    submitError.value = 'Enter a short subject line.'
    return
  }
  submitting.value = true
  try {
    await props.submitActivity({
      activityType: activityType.value,
      subject: subject.value.trim(),
      body: body.value.trim() || undefined,
    })
    subject.value = ''
    body.value = ''
  } catch (e) {
    submitError.value = errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="crm-stack">
    <form class="crm-composer" @submit.prevent="onSubmit">
      <div class="crm-composer__row">
        <FormSelect
          :model-value="activityType"
          :options="typeOptions"
          aria-label="Activity type"
          @update:model-value="activityType = $event as UserActivityType"
        />
        <input
          v-model="subject"
          class="k-input"
          type="text"
          :placeholder="placeholder || 'Log a call, email, meeting, or note…'"
          autocomplete="off"
        />
      </div>
      <textarea
        v-model="body"
        class="k-input"
        rows="2"
        placeholder="Optional context, takeaways, or next steps…"
      />
      <InlineNotification v-if="submitError" tone="error" :message="submitError" dismissible @dismiss="submitError = ''" />
      <div class="crm-composer__actions">
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
          <MessageSquare :size="14" aria-hidden="true" />
          {{ submitting ? 'Logging…' : 'Log activity' }}
        </button>
      </div>
    </form>

    <div class="crm-chip-row" role="group" aria-label="Filter activities">
      <button
        v-for="opt in FILTER_OPTIONS"
        :key="opt.value"
        type="button"
        class="k-btn"
        :class="filterType === opt.value ? 'k-btn--primary' : 'k-btn--ghost'"
        @click="filterType = opt.value"
      >
        {{ opt.label }}
      </button>
    </div>

    <InlineNotification v-if="error" tone="error" :message="error" />
    <p v-else-if="loading && !activities.length" class="crm-muted">Loading timeline…</p>
    <p v-else-if="!filtered.length" class="crm-muted">No activities recorded yet.</p>

    <ul v-else class="crm-timeline">
      <li v-for="item in filtered" :key="item.id" class="crm-timeline-item">
        <div class="crm-timeline-item__head">
          <div class="crm-timeline-item__title-wrap">
            <span class="k-badge" :class="badgeClass(item.activityType)">
              <component :is="iconFor(item.activityType)" :size="12" aria-hidden="true" />
              {{ labelFor(item.activityType) }}
            </span>
            <span class="crm-timeline-item__subject">{{ item.subject }}</span>
          </div>
        </div>
        <p v-if="item.body" class="crm-timeline-item__body">{{ item.body }}</p>
        <div class="crm-timeline-item__meta">
          <div class="crm-timeline-item__meta-left">
            <span>{{ item.actor || 'system' }}</span>
            <span>·</span>
            <ResourceTimestamp :value="item.occurredAt" label="Occurred" />
          </div>
          <span v-if="showEntityBadge" class="k-badge k-badge--muted">{{ item.entityKind }} · {{ item.entityName }}</span>
        </div>
      </li>
    </ul>
  </div>
</template>
