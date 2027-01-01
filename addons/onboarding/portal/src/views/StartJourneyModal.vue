<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { computed, ref, watch } from 'vue'
import {
  formatDayOffset,
  KINDS,
  phaseLabel,
  PHASES,
  pluralize,
  slugify,
  todayISO,
  type OnboardingKind,
  type OnboardingPlan,
} from '../addon'
import { errorMessage, type OnboardingAPI } from '../api'
import type { CRMAccountItem } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  api: OnboardingAPI
  plans: OnboardingPlan[]
  initialPlanName?: string
  repositories?: Array<{ name: string; displayName: string }>
  crmAccounts?: CRMAccountItem[]
}>()

const emit = defineEmits<{
  close: []
  started: [journeyName: string]
}>()

const planName = ref('')
const subjectName = ref('')
const subjectEmail = ref('')
const kind = ref<OnboardingKind>('employee')
const department = ref('')
const managerEmail = ref('')
const buddyEmail = ref('')
const startDate = ref(todayISO())
const repositoryRef = ref('')
const crmAccountRef = ref('')
const notes = ref('')
const busy = ref(false)
const err = ref('')

const planOptions = computed(() =>
  props.plans.map(p => ({
    value: p.metadata.name,
    label: p.spec?.displayName ? `${p.spec.displayName} (${p.metadata.name})` : p.metadata.name,
  })),
)

const selectedPlan = computed(() => props.plans.find(p => p.metadata.name === planName.value) ?? null)

const selectedPlanPhases = computed(() => {
  const tasks = selectedPlan.value?.spec?.tasks ?? []
  const counts: Record<string, number> = {}
  for (const t of tasks) {
    counts[t.phase] = (counts[t.phase] ?? 0) + 1
  }
  return PHASES.filter(p => (counts[p.value] ?? 0) > 0).map(p => ({
    phase: p.value,
    label: phaseLabel(p.value),
    count: counts[p.value],
  }))
})

const requiredCount = computed(() => (selectedPlan.value?.spec?.tasks ?? []).filter(t => t.required).length)

const previewTasks = computed(() => (selectedPlan.value?.spec?.tasks ?? []).slice(0, 5))

const kindOptions = computed(() => KINDS.map(k => ({ value: k.value, label: k.label })))

const repoOptions = computed(() => [
  { value: '', label: 'None' },
  ...(props.repositories ?? []).map(r => ({ value: r.name, label: r.displayName || r.name })),
])

const crmOptions = computed(() => [
  { value: '', label: 'Auto-match by name/email' },
  ...(props.crmAccounts ?? []).map(a => ({ value: a.metadata.name, label: a.spec?.displayName || a.metadata.name })),
])

watch(
  () => props.open,
  isOpen => {
    if (!isOpen) return
    err.value = ''
    const chosen = props.initialPlanName && props.plans.some(p => p.metadata.name === props.initialPlanName)
      ? props.initialPlanName
      : props.plans.find(p => p.spec?.active !== false)?.metadata.name ?? props.plans[0]?.metadata.name ?? ''
    planName.value = chosen
    applyPlanDefaults(chosen)
    subjectName.value = ''
    subjectEmail.value = ''
    managerEmail.value = ''
    buddyEmail.value = ''
    repositoryRef.value = ''
    crmAccountRef.value = ''
    startDate.value = todayISO()
    notes.value = ''
  },
)

watch(planName, value => {
  applyPlanDefaults(value)
})

function applyPlanDefaults(name: string): void {
  const plan = props.plans.find(p => p.metadata.name === name)
  if (!plan) return
  if (plan.spec?.kind) kind.value = plan.spec.kind
  if (plan.spec?.department) department.value = plan.spec.department
}

async function submit(): Promise<void> {
  err.value = ''
  if (!planName.value) {
    err.value = 'Select a playbook template first.'
    return
  }
  if (!subjectName.value.trim()) {
    err.value = 'Subject name is required.'
    return
  }
  if (!/^\d{4}-\d{2}-\d{2}$/.test(startDate.value)) {
    err.value = 'Start date must be YYYY-MM-DD.'
    return
  }
  busy.value = true
  try {
    const uniqueSlug = `${slugify(subjectName.value)}-${Math.random().toString(36).slice(2, 6)}`
    const res = await props.api.startJourney(planName.value, {
      name: uniqueSlug,
      subjectName: subjectName.value.trim(),
      subjectEmail: subjectEmail.value.trim() || undefined,
      kind: kind.value,
      department: department.value.trim() || undefined,
      managerEmail: managerEmail.value.trim() || undefined,
      buddyEmail: buddyEmail.value.trim() || undefined,
      startDate: startDate.value,
      state: 'active',
      repositoryRef: repositoryRef.value || undefined,
      crmAccountRef: crmAccountRef.value || undefined,
      notes: notes.value.trim() || undefined,
    })
    emit('started', res.journey.metadata.name)
    emit('close')
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <ModalDialog
    :open="open"
    title="Start Onboarding Journey"
    description="Launch a phased journey from a playbook template. No sandboxes are auto-provisioned on creation."
    size="lg"
    :busy="busy"
    @close="emit('close')"
  >
    <form class="ob-modal-form ob-wizard-grid" @submit.prevent="submit">
      <div class="ob-form-grid">
        <label class="ob-field ob-field--full">
          <span class="ob-field-label">Playbook template</span>
          <FormSelect v-model="planName" :options="planOptions" placeholder="Choose playbook" aria-label="Playbook template" />
        </label>

        <label class="ob-field">
          <span class="ob-field-label">Hire or customer name</span>
          <input v-model="subjectName" class="k-input" type="text" placeholder="Maya Patel or Northstar" required />
        </label>

        <label class="ob-field">
          <span class="ob-field-label">Subject email</span>
          <input v-model="subjectEmail" class="k-input" type="email" placeholder="maya@acme.dev" />
        </label>

        <label class="ob-field">
          <span class="ob-field-label">Track / Kind</span>
          <FormSelect v-model="kind" :options="kindOptions" aria-label="Onboarding kind" />
        </label>

        <label class="ob-field">
          <span class="ob-field-label">Department / segment</span>
          <input v-model="department" class="k-input" type="text" placeholder="Engineering" />
        </label>

        <label class="ob-field">
          <span class="ob-field-label">Manager / owner email</span>
          <input v-model="managerEmail" class="k-input" type="email" placeholder="manager@acme.dev" />
        </label>

        <label class="ob-field">
          <span class="ob-field-label">Buddy / SE email</span>
          <input v-model="buddyEmail" class="k-input" type="email" placeholder="buddy@acme.dev" />
        </label>

        <label class="ob-field">
          <span class="ob-field-label">Start date (UTC)</span>
          <input v-model="startDate" class="k-input" type="date" required />
        </label>

        <label v-if="repositories && repositories.length > 0" class="ob-field">
          <span class="ob-field-label">Code repository (optional)</span>
          <FormSelect v-model="repositoryRef" :options="repoOptions" aria-label="Code repository" />
        </label>

        <label v-if="kind === 'customer' && crmAccounts && crmAccounts.length > 0" class="ob-field ob-field--full">
          <span class="ob-field-label">Linked CRM Account (optional)</span>
          <FormSelect v-model="crmAccountRef" :options="crmOptions" aria-label="CRM Account" />
        </label>

        <label class="ob-field ob-field--full">
          <span class="ob-field-label">Notes</span>
          <textarea v-model="notes" class="k-input" rows="2" placeholder="Optional context, team scope, or launch notes." />
        </label>
      </div>

      <!-- Live Playbook Preview Pane -->
      <aside v-if="selectedPlan" class="ob-preview-pane" aria-label="Playbook preview">
        <div class="ob-preview-head">
          <strong>{{ selectedPlan.spec?.displayName || selectedPlan.metadata.name }}</strong>
          <span class="ob-tag">{{ pluralize(selectedPlan.spec?.durationDays ?? 30, 'day') }}</span>
        </div>
        <p class="ob-preview-desc">
          {{ selectedPlan.spec?.description || 'Phased checklist template materialized on start.' }}
        </p>
        <div class="ob-preview-stats ob-tabular">
          <span>{{ pluralize(selectedPlan.spec?.tasks?.length ?? 0, 'task') }}</span>
          <span>·</span>
          <span>{{ requiredCount }} required</span>
        </div>
        <div class="ob-phase-chips">
          <span v-for="pc in selectedPlanPhases" :key="pc.phase" class="ob-phase-chip">
            {{ pc.label }}: {{ pc.count }}
          </span>
        </div>
        <ul class="ob-preview-list">
          <li v-for="task in previewTasks" :key="task.id" class="ob-preview-item">
            <span class="ob-offset-badge ob-tabular">{{ formatDayOffset(task.dayOffset) }}</span>
            <span class="ob-preview-item-title">{{ task.title }}</span>
            <span v-if="task.required" class="ob-tag ob-tag--required">Req</span>
          </li>
        </ul>
        <p v-if="(selectedPlan.spec?.tasks?.length ?? 0) > 5" class="ob-cell-sub">
          + {{ (selectedPlan.spec?.tasks?.length ?? 0) - 5 }} more tasks materialized on launch
        </p>
      </aside>

      <p v-if="err" class="ob-field-error ob-field--full">{{ err }}</p>

      <div class="ob-modal-actions ob-field--full">
        <button type="button" class="k-btn k-btn--ghost" :disabled="busy" @click="emit('close')">Cancel</button>
        <button type="submit" class="k-btn k-btn--primary" :disabled="busy || plans.length === 0">
          {{ busy ? 'Starting…' : 'Start journey' }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
