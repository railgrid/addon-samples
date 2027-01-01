<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { computed, ref, watch } from 'vue'
import {
  COLOR_TOKEN_OPTIONS,
  NAME_PATTERN,
  newProductArea,
  parseTags,
  slugify,
  type ProductArea,
  type ProductAreaColorToken,
} from '../addon'

const props = defineProps<{
  open: boolean
  initial?: ProductArea | null
  saving?: boolean
  error?: string
}>()

const emit = defineEmits<{
  close: []
  save: [payload: ProductArea, isEdit: boolean]
}>()

const isEdit = computed(() => !!props.initial)
const name = ref('')
const displayName = ref('')
const description = ref('')
const owner = ref('')
const colorToken = ref<ProductAreaColorToken>('accent')
const tagsText = ref('')
const validationError = ref('')

watch(
  () => props.open,
  open => {
    if (!open) return
    validationError.value = ''
    const a = props.initial
    if (a) {
      name.value = a.metadata.name
      displayName.value = a.spec?.displayName ?? ''
      description.value = a.spec?.description ?? ''
      owner.value = a.spec?.owner ?? ''
      colorToken.value = a.spec?.colorToken ?? 'accent'
      tagsText.value = (a.spec?.tags ?? []).join(', ')
    } else {
      name.value = ''
      displayName.value = ''
      description.value = ''
      owner.value = ''
      colorToken.value = 'accent'
      tagsText.value = ''
    }
  },
)

function maybeFillSlug() {
  if (!isEdit.value && !name.value && displayName.value) {
    name.value = slugify(displayName.value)
  }
}

function submit() {
  validationError.value = ''
  const trimmedDisplay = displayName.value.trim()
  if (!trimmedDisplay) {
    validationError.value = 'Display name is required.'
    return
  }
  const objName = isEdit.value ? props.initial!.metadata.name : (name.value.trim() || slugify(trimmedDisplay))
  if (!NAME_PATTERN.test(objName)) {
    validationError.value = 'Resource name must be a lowercase DNS label.'
    return
  }
  const spec: NonNullable<ProductArea['spec']> = {
    displayName: trimmedDisplay,
    description: description.value.trim(),
    owner: owner.value.trim(),
    colorToken: colorToken.value,
    tags: parseTags(tagsText.value),
  }
  if (isEdit.value && props.initial) {
    emit('save', { ...props.initial, spec }, true)
  } else {
    emit('save', newProductArea(objName, spec), false)
  }
}
</script>

<template>
  <ModalDialog :open="open" :title="isEdit ? 'Edit product area' : 'New product area'" size="md" panel-class="cl-modal-panel" @close="emit('close')">
    <form class="cl-form-grid" @submit.prevent="submit">
      <div v-if="validationError || error" class="cl-field cl-field--full">
        <div class="cl-notice cl-notice--error cl-notice--full">{{ validationError || error }}</div>
      </div>

      <div class="cl-field cl-field--full">
        <label class="cl-field-label" for="cl-pa-display">Display name</label>
        <input id="cl-pa-display" v-model="displayName" class="k-input" type="text" placeholder="Core Platform" @blur="maybeFillSlug" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label" for="cl-pa-name">Resource name</label>
        <input id="cl-pa-name" v-model="name" class="k-input" type="text" :disabled="isEdit" placeholder="core-platform" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label">Color token</label>
        <FormSelect v-model="colorToken" :options="COLOR_TOKEN_OPTIONS" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label" for="cl-pa-owner">Owner</label>
        <input id="cl-pa-owner" v-model="owner" class="k-input" type="text" placeholder="platform-team" />
      </div>

      <div class="cl-field">
        <label class="cl-field-label" for="cl-pa-tags">Tags</label>
        <input id="cl-pa-tags" v-model="tagsText" class="k-input" type="text" placeholder="infra, security" />
      </div>

      <div class="cl-field cl-field--full">
        <label class="cl-field-label" for="cl-pa-desc">Description</label>
        <textarea id="cl-pa-desc" v-model="description" class="k-input" rows="3" placeholder="Runtime reliability, performance, and platform updates."></textarea>
      </div>

      <div class="cl-field cl-field--full cl-modal-footer">
        <button type="button" class="k-btn k-btn--ghost" @click="emit('close')">Cancel</button>
        <button type="submit" class="k-btn k-btn--primary" :disabled="saving">
          {{ saving ? 'Saving…' : isEdit ? 'Save area' : 'Create area' }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
