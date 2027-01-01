<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { computed, ref, watch } from 'vue'
import { errorMessage, type ErrorTriageAPI } from '../api'
import type { ErrorIssue } from '../addon'

export type TriageActionKind = 'assign' | 'resolve' | 'ignore' | 'reopen'

const props = defineProps<{
  open: boolean
  action: TriageActionKind
  issue: ErrorIssue | null
  api: ErrorTriageAPI
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  done: [action: TriageActionKind, issueName: string]
}>()

const assignee = ref('')
const note = ref('')
const linkedPR = ref('')
const busy = ref(false)
const formError = ref('')

watch(
  () => [props.open, props.action, props.issue?.metadata.name],
  () => {
    if (!props.open) return
    formError.value = ''
    assignee.value = props.issue?.status?.assignee ?? ''
    note.value = ''
    linkedPR.value = props.issue?.status?.linkedPR ?? ''
  },
)

const meta = computed(() => {
  switch (props.action) {
    case 'assign':
      return { title: 'Assign Error Issue', submit: 'Assign', danger: false }
    case 'resolve':
      return { title: 'Resolve Error Issue', submit: 'Resolve', danger: false }
    case 'ignore':
      return { title: 'Ignore Error Issue', submit: 'Ignore', danger: true }
    case 'reopen':
      return { title: 'Reopen Error Issue', submit: 'Reopen', danger: false }
  }
})

async function submit() {
  if (!props.issue) return
  formError.value = ''
  const name = props.issue.metadata.name

  if (props.action === 'assign' && !assignee.value.trim()) {
    formError.value = 'Assignee is required.'
    return
  }
  if (props.action === 'ignore' && !note.value.trim()) {
    formError.value = 'A reason note is required when ignoring an issue.'
    return
  }

  busy.value = true
  try {
    switch (props.action) {
      case 'assign':
        await props.api.assign(name, { assignee: assignee.value.trim(), note: note.value.trim() || undefined })
        break
      case 'resolve':
        await props.api.resolve(name, { note: note.value.trim() || undefined, linkedPR: linkedPR.value.trim() || undefined })
        break
      case 'ignore':
        await props.api.ignore(name, { note: note.value.trim() })
        break
      case 'reopen':
        await props.api.reopen(name, { note: note.value.trim() || undefined })
        break
    }
    emit('done', props.action, name)
    emit('update:open', false)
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
    :title="meta.title"
    :description="issue?.spec?.title || issue?.metadata.name || ''"
    :danger="meta.danger"
    :busy="busy"
    size="md"
    @update:open="emit('update:open', $event)"
  >
    <form class="et-modal-form" novalidate @submit.prevent="submit">
      <label v-if="action === 'assign'" class="et-field" for="et-modal-assignee">
        <span class="et-field-label">Assignee</span>
        <input
          id="et-modal-assignee"
          v-model="assignee"
          class="k-input"
          placeholder="oncall@company.com or alice"
          required
          :disabled="busy"
        />
      </label>

      <label v-if="action === 'resolve'" class="et-field" for="et-modal-pr">
        <span class="et-field-label">Linked PR (optional)</span>
        <input
          id="et-modal-pr"
          v-model="linkedPR"
          class="k-input"
          placeholder="https://github.com/org/repo/pull/123"
          :disabled="busy"
        />
      </label>

      <label class="et-field" for="et-modal-note">
        <span class="et-field-label">{{ action === 'ignore' ? 'Reason (required)' : 'Note (optional)' }}</span>
        <textarea
          id="et-modal-note"
          v-model="note"
          class="k-input"
          rows="3"
          maxlength="1000"
          :required="action === 'ignore'"
          :disabled="busy"
          :placeholder="action === 'ignore' ? 'Explain why this error is safe to ignore…' : 'Add triage context for the audit log…'"
        />
      </label>

      <InlineNotification v-if="formError" tone="error" :message="formError" />

      <div class="et-modal-actions">
        <button class="k-btn k-btn--ghost" type="button" :disabled="busy" @click="emit('update:open', false)">Cancel</button>
        <button
          class="k-btn"
          :class="meta.danger ? 'k-btn--danger' : 'k-btn--primary'"
          type="submit"
          :disabled="busy"
        >
          {{ busy ? 'Saving…' : meta.submit }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
