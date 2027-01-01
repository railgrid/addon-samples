<script setup lang="ts">
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { CheckCircle2, ShieldAlert } from 'lucide-vue-next'
import { ref, watch } from 'vue'
import type { StandupEntry } from '../addon'
import { errorMessage, type StandupsAPI } from '../api'

const props = defineProps<{
  open: boolean
  mode: 'escalate' | 'resolve'
  entry: StandupEntry | null
  api: StandupsAPI
}>()

const emit = defineEmits<{
  'update:open': [value: boolean]
  done: []
}>()

const owner = ref('')
const resolution = ref('')
const saving = ref(false)
const formError = ref<string | null>(null)

watch(() => props.open, isOpen => {
  if (!isOpen) return
  formError.value = null
  owner.value = props.entry?.blockerOwner || ''
  resolution.value = ''
})

async function submit() {
  if (!props.entry) return
  formError.value = null
  saving.value = true
  try {
    if (props.mode === 'escalate') {
      await props.api.escalateBlocker(props.entry.teamName, {
        entryId: props.entry.id,
        owner: owner.value.trim() || undefined,
      })
    } else {
      await props.api.resolveBlocker(props.entry.teamName, {
        entryId: props.entry.id,
        resolution: resolution.value.trim() || 'Resolved',
      })
    }
    emit('update:open', false)
    emit('done')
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
    :title="mode === 'escalate' ? 'Escalate Blocker' : 'Resolve Blocker'"
    :description="entry ? `${entry.authorName} · ${entry.teamName}` : ''"
    size="sm"
    :busy="saving"
    @update:open="emit('update:open', $event)"
  >
    <form id="su-blocker-action-form" class="su-form" @submit.prevent="submit">
      <div v-if="entry" class="su-field">
        <span class="su-field-label">Blocker</span>
        <p style="margin: 0; font-size: 13px; color: var(--color-text-primary, #14152a);">{{ entry.blockerText }}</p>
      </div>

      <div v-if="mode === 'escalate'" class="su-field">
        <label class="su-field-label" for="su-bl-owner">Escalation Owner (email or name)</label>
        <input id="su-bl-owner" v-model="owner" class="k-input" placeholder="lead@example.com" />
        <span class="su-field-hint">Defaults to the team lead when left blank.</span>
      </div>

      <div v-else class="su-field">
        <label class="su-field-label" for="su-bl-res">Resolution Note</label>
        <textarea id="su-bl-res" v-model="resolution" class="k-input su-textarea" placeholder="How was this blocker cleared?" required />
      </div>

      <p v-if="formError" class="su-field-error" role="alert">{{ formError }}</p>
    </form>

    <template #footer>
      <button class="k-btn k-btn--ghost" type="button" :disabled="saving" @click="emit('update:open', false)">Cancel</button>
      <button
        class="k-btn"
        :class="mode === 'escalate' ? 'k-btn--danger' : 'k-btn--primary'"
        type="submit"
        form="su-blocker-action-form"
        :disabled="saving"
      >
        <ShieldAlert v-if="mode === 'escalate'" :size="14" aria-hidden="true" />
        <CheckCircle2 v-else :size="14" aria-hidden="true" />
        {{ saving ? 'Saving…' : (mode === 'escalate' ? 'Escalate Blocker' : 'Mark Resolved') }}
      </button>
    </template>
  </ModalDialog>
</template>
