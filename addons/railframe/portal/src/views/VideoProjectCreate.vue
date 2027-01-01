<script setup lang="ts">
// Create form for a Railframe VideoProject with a live FormSelect picker of
// existing workspace apps.ai.railgrid.ai Projects.
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { computed, onMounted, ref } from 'vue'
import { NAME_PATTERN, newVideoProject, type AppsProjectSummary, type PreviewAccess, type SeedTemplate } from '../addon'
import { errorMessage, type RailframeAPI } from '../api'
import { routePath } from '../routes'

const props = defineProps<{
  api: RailframeAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const seedOptions: FormSelectOption[] = [
  { value: 'marketing-demo', label: 'Marketing demo (animated compositions)' },
  { value: 'blank', label: 'Blank starter composition' },
]

const previewAccessOptions: FormSelectOption[] = [
  { value: 'public', label: 'Public dev preview (recommended — connects in all browsers)' },
  { value: 'private', label: 'Private dev preview (requires browser auth cookies)' },
]

const name = ref('')
const displayName = ref('')
const description = ref('')
const seedTemplate = ref<SeedTemplate>('marketing-demo')
const previewAccess = ref<PreviewAccess>('public')
const projectRef = ref('')
const defaultComposition = ref('')
const browserInstanceRef = ref('')
const errors = ref<Record<string, string>>({})
const formError = ref('')
const submitting = ref(false)

const appsProjects = ref<AppsProjectSummary[]>([])
const loadingAppsProjects = ref(true)
const appsProjectsNote = ref('')

onMounted(async () => {
  loadingAppsProjects.value = true
  try {
    appsProjects.value = await props.api.listAppsProjects()
    if (appsProjects.value.length === 0) {
      appsProjectsNote.value = 'No existing apps Projects found in this workspace yet; Railframe will auto-create a new simple-webapp project.'
    }
  } catch (e) {
    appsProjectsNote.value = `Could not list workspace apps Projects (${errorMessage(e)}); Railframe will auto-create a new simple-webapp project.`
  } finally {
    loadingAppsProjects.value = false
  }
})

const projectOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'Auto-create new simple-webapp project' },
  ...appsProjects.value.map(p => ({
    value: p.name,
    label: p.displayName ? `${p.displayName} (${p.name}${p.phase ? ` · ${p.phase}` : ''})` : `${p.name}${p.phase ? ` (${p.phase})` : ''}`,
  })),
])

function validate(): boolean {
  const e: Record<string, string> = {}
  if (!NAME_PATTERN.test(name.value) || name.value.length > 63) {
    e.name = 'Lowercase letters, digits and dashes, starting and ending with a letter or digit.'
  }
  if (!displayName.value.trim()) {
    e.displayName = 'Display name is required.'
  }
  if (projectRef.value.trim() && (!NAME_PATTERN.test(projectRef.value.trim()) || projectRef.value.trim().length > 63)) {
    e.projectRef = 'Must be a valid Kubernetes resource name if specified.'
  }
  errors.value = e
  return Object.keys(e).length === 0
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  try {
    await props.api.create(
      newVideoProject(name.value.trim(), {
        displayName: displayName.value.trim(),
        description: description.value,
        seedTemplate: seedTemplate.value,
        previewAccess: previewAccess.value,
        projectRef: projectRef.value,
        defaultComposition: defaultComposition.value,
        browserInstanceRef: browserInstanceRef.value,
      }),
    )
    props.go(routePath({ page: 'studio', name: name.value.trim() }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e)
      ? `A VideoProject named "${name.value.trim()}" already exists.`
      : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New video project</h2>
      <p class="k-create-description">
        Railframe provisions or links a simple-webapp React project and a headless Playwright browser sandbox for deterministic video rendering.
      </p>
    </header>
    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <label class="rf-field" for="rf-name">
            <span class="rf-field-label">Name</span>
            <input
              id="rf-name"
              v-model="name"
              class="k-input"
              placeholder="launch-reel"
              autocomplete="off"
              required
            />
            <span v-if="errors.name" class="rf-field-error" role="alert">{{ errors.name }}</span>
          </label>

          <label class="rf-field" for="rf-display-name">
            <span class="rf-field-label">Display name</span>
            <input
              id="rf-display-name"
              v-model="displayName"
              class="k-input"
              placeholder="Product Launch Reel"
              autocomplete="off"
              required
            />
            <span v-if="errors.displayName" class="rf-field-error" role="alert">{{ errors.displayName }}</span>
          </label>

          <label class="rf-field" for="rf-description">
            <span class="rf-field-label">Description (optional)</span>
            <textarea
              id="rf-description"
              v-model="description"
              class="k-input"
              rows="2"
              placeholder="60fps animated launch announcement and feature tour"
            />
          </label>

          <div class="rf-field">
            <span class="rf-field-label">Seed template</span>
            <FormSelect
              v-model="seedTemplate"
              :options="seedOptions"
              aria-label="Seed template"
            />
          </div>

          <div class="rf-field">
            <span class="rf-field-label">Embedded Live Preview access</span>
            <FormSelect
              v-model="previewAccess"
              :options="previewAccessOptions"
              aria-label="Embedded Live Preview access"
            />
            <span class="rf-field-hint">
              Public dev preview lets Live Studio embed your React canvas without third-party cookie stalls; source code and workspace remain private.
            </span>
          </div>

          <div class="rf-inline-grid">
            <div class="rf-field">
              <span class="rf-field-label">Backing apps Project (optional)</span>
              <FormSelect
                v-model="projectRef"
                :options="projectOptions"
                :disabled="loadingAppsProjects"
                aria-label="Backing apps Project"
              />
              <span v-if="appsProjectsNote" class="rf-field-hint">{{ appsProjectsNote }}</span>
              <span v-if="errors.projectRef" class="rf-field-error" role="alert">{{ errors.projectRef }}</span>
            </div>

            <label class="rf-field" for="rf-default-comp">
              <span class="rf-field-label">Default composition ID (optional)</span>
              <input
                id="rf-default-comp"
                v-model="defaultComposition"
                class="k-input"
                placeholder="railgrid-demo"
                autocomplete="off"
              />
            </label>
          </div>

          <label class="rf-field" for="rf-browser-ref">
            <span class="rf-field-label">Existing Playwright Instance (optional)</span>
            <input
              id="rf-browser-ref"
              v-model="browserInstanceRef"
              class="k-input"
              placeholder="Auto-provisioned if empty"
              autocomplete="off"
            />
          </label>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>
      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('videoprojects')" @click="go('videoprojects', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
          {{ submitting ? 'Creating…' : 'Create video project' }}
        </button>
      </div>
    </form>
  </section>
</template>
