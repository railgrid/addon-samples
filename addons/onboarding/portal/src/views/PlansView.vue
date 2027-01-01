<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { ArrowDown, ArrowUp, BookOpen, ClipboardList, Copy, Download, Play, Plus, Sparkles, Trash2, Upload, Users } from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  ACTION_HINTS,
  actionHintLabel,
  buildDuplicatePlan,
  exportPlaybookJSON,
  formatBpsPercent,
  formatDayOffset,
  kindLabel,
  KINDS,
  parseAndValidatePlaybookImport,
  phaseLabel,
  PHASES,
  pluralize,
  slugify,
  type ActionHint,
  type OnboardingKind,
  type OnboardingPhase,
  type OnboardingPlan,
  type PlanTask,
} from '../addon'
import { errorMessage, type OnboardingAPI } from '../api'
import { publishOnboardingViewState, type OnboardingContext } from '../context'
import { seedDemoOnboardingData } from '../demoData'
import StartJourneyModal from './StartJourneyModal.vue'

const props = defineProps<{
  api: OnboardingAPI
  ctx: OnboardingContext
  focusName?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const plans = ref<OnboardingPlan[]>([])
const loading = ref(false)
const loaded = ref(false)
const error = ref<string | null>(null)
const seeding = ref(false)
const duplicatingName = ref<string | null>(null)

// Playbook JSON Import modal state
const importOpen = ref(false)
const importRaw = ref('')
const importBusy = ref(false)
const importSubmitErr = ref('')

const importValidation = computed(() => {
  if (!importRaw.value.trim()) return null
  return parseAndValidatePlaybookImport(importRaw.value, plans.value.map(p => p.metadata.name))
})

function handleExportPlanJSON(plan: OnboardingPlan): void {
  const json = exportPlaybookJSON(plan)
  const blob = new Blob([json], { type: 'application/json;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${plan.metadata.name}.playbook.json`
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
  toast('ok', `Exported ${plan.metadata.name}.playbook.json.`)
}

function openImportModal(): void {
  importRaw.value = ''
  importSubmitErr.value = ''
  importOpen.value = true
}

function onImportFileSelected(event: Event): void {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  const reader = new FileReader()
  reader.onload = () => {
    importRaw.value = typeof reader.result === 'string' ? reader.result : ''
  }
  reader.readAsText(file)
}

async function submitImport(): Promise<void> {
  importSubmitErr.value = ''
  const result = importValidation.value
  if (!result || !result.ok) return
  importBusy.value = true
  try {
    await props.api.createPlan(result.plan)
    toast('ok', `Imported playbook "${result.plan.spec?.displayName ?? result.plan.metadata.name}".`)
    importOpen.value = false
    await load()
  } catch (e) {
    importSubmitErr.value = errorMessage(e)
  } finally {
    importBusy.value = false
  }
}

const startModalOpen = ref(false)
const startPlanName = ref('')

// Create Plan modal state
const createOpen = ref(false)
const createBusy = ref(false)
const createErr = ref('')
const planDisplayName = ref('')
const planNameSlug = ref('')
const planKind = ref<OnboardingKind>('employee')
const planDept = ref('')
const planOwnerEmail = ref('')
const planDurationDays = ref(30)
const planDesc = ref('')
const planTasks = ref<PlanTask[]>([])

const kindOptions = computed(() => KINDS.map(k => ({ value: k.value, label: k.label })))
const phaseOptions = computed(() => PHASES.map(p => ({ value: p.value, label: p.label })))
const actionHintOptions = computed(() => ACTION_HINTS.map(h => ({ value: h.value, label: h.label })))

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    plans.value = await props.api.listPlans()
    loaded.value = true
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  publishOnboardingViewState(props.ctx, 'playbooks')
  void load()
})

useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.watchPlans()] }),
  () => {
    void load()
  },
)

function openNewPlan(): void {
  createErr.value = ''
  planDisplayName.value = ''
  planNameSlug.value = ''
  planKind.value = 'employee'
  planDept.value = ''
  planOwnerEmail.value = ''
  planDurationDays.value = 30
  planDesc.value = ''
  planTasks.value = [
    { id: 'setup-access', title: 'Provision workspace access', phase: 'pre_start', ownerRole: 'IT', dayOffset: -2, required: true, actionHint: 'provision_sandbox' },
    { id: 'kickoff', title: 'Complete kickoff intro', phase: 'day_1', ownerRole: 'Manager', dayOffset: 0, required: true, actionHint: 'schedule_kickoff' },
    { id: 'welcome-doc', title: 'Publish 30-60-90 welcome packet', phase: 'week_1', ownerRole: 'Manager', dayOffset: 2, required: false, actionHint: 'worksuite_doc' },
  ]
  createOpen.value = true
}

function addTaskRow(): void {
  const n = planTasks.value.length + 1
  planTasks.value.push({
    id: `task-${n}`,
    title: '',
    phase: 'day_1' as OnboardingPhase,
    ownerRole: 'Manager',
    dayOffset: 1,
    required: false,
    actionHint: '',
  })
}

function moveTask(index: number, delta: -1 | 1): void {
  const target = index + delta
  if (target < 0 || target >= planTasks.value.length) return
  const next = [...planTasks.value]
  const [item] = next.splice(index, 1)
  next.splice(target, 0, item)
  planTasks.value = next
}

function removeTaskRow(index: number): void {
  if (planTasks.value.length <= 1) return
  planTasks.value.splice(index, 1)
}

async function submitPlan(): Promise<void> {
  createErr.value = ''
  const title = planDisplayName.value.trim()
  if (!title) {
    createErr.value = 'Playbook display name is required.'
    return
  }
  const name = slugify(planNameSlug.value.trim() || title)
  const cleanedTasks: PlanTask[] = []
  const seen = new Set<string>()
  for (let i = 0; i < planTasks.value.length; i++) {
    const t = planTasks.value[i]
    if (!t.title.trim()) {
      createErr.value = `Task ${i + 1} needs a title.`
      return
    }
    const baseId = slugify(t.id || t.title).replace(/[^a-z0-9_-]/g, '-').slice(0, 48) || `task-${i + 1}`
    const id = seen.has(baseId) ? `${baseId}-${i + 1}` : baseId
    seen.add(id)
    cleanedTasks.push({
      id,
      title: t.title.trim(),
      description: t.description?.trim() || undefined,
      phase: t.phase,
      ownerRole: t.ownerRole.trim() || 'Manager',
      dayOffset: Math.max(-14, Math.min(180, Math.round(Number(t.dayOffset) || 0))),
      required: !!t.required,
      actionHint: t.actionHint || undefined,
    })
  }
  createBusy.value = true
  try {
    await props.api.createPlan({
      metadata: { name },
      spec: {
        displayName: title,
        slug: name,
        kind: planKind.value,
        department: planDept.value.trim() || undefined,
        ownerEmail: planOwnerEmail.value.trim() || undefined,
        description: planDesc.value.trim() || undefined,
        durationDays: Math.max(1, Math.min(365, Math.round(Number(planDurationDays.value) || 30))),
        active: true,
        tasks: cleanedTasks,
      },
    })
    toast('ok', `Created playbook "${title}".`)
    createOpen.value = false
    await load()
  } catch (e) {
    createErr.value = errorMessage(e)
  } finally {
    createBusy.value = false
  }
}

function openStartFromPlan(name: string): void {
  startPlanName.value = name
  startModalOpen.value = true
}

async function handleDuplicatePlan(plan: OnboardingPlan): Promise<void> {
  duplicatingName.value = plan.metadata.name
  try {
    const copy = buildDuplicatePlan(plan, plans.value.map(p => p.metadata.name))
    await props.api.createPlan(copy)
    toast('ok', `Duplicated playbook as "${copy.spec?.displayName ?? copy.metadata.name}".`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    duplicatingName.value = null
  }
}

async function handleDeletePlan(plan: OnboardingPlan): Promise<void> {
  const ok = await confirmDialog({
    title: 'Delete playbook?',
    message: `Delete template "${plan.spec?.displayName ?? plan.metadata.name}"? Existing journeys keep their materialized tasks.`,
    confirmLabel: 'Delete playbook',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deletePlan(plan.metadata.name, plan.metadata.uid)
    toast('ok', `Deleted playbook ${plan.metadata.name}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  }
}

async function handleSeedDemo(): Promise<void> {
  seeding.value = true
  try {
    await seedDemoOnboardingData(props.api)
    toast('ok', 'Seeded demo playbooks and journeys.')
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    seeding.value = false
  }
}

function phaseCounts(plan: OnboardingPlan): Array<{ phase: string; label: string; count: number }> {
  const map: Record<string, number> = {}
  for (const t of plan.spec?.tasks ?? []) {
    map[t.phase] = (map[t.phase] ?? 0) + 1
  }
  return PHASES.filter(p => (map[p.value] ?? 0) > 0).map(p => ({
    phase: p.value,
    label: phaseLabel(p.value),
    count: map[p.value],
  }))
}

function planHints(plan: OnboardingPlan): string[] {
  const hints = new Set<string>()
  for (const t of plan.spec?.tasks ?? []) {
    if (t.actionHint) hints.add(actionHintLabel(t.actionHint))
  }
  return [...hints].filter(Boolean)
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Playbook Builder"
    subtitle="Design reusable onboarding playbooks with phased milestones, day offsets, and Railgrid action hints."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :retryable="true"
    @retry="load"
  >
    <template #actions>
      <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="handleSeedDemo">
        <Sparkles :size="15" />
        <span>{{ seeding ? 'Seeding…' : 'Seed Demo' }}</span>
      </button>
      <button type="button" class="k-btn k-btn--ghost" @click="openImportModal">
        <Upload :size="15" />
        <span>Import JSON</span>
      </button>
      <button type="button" class="k-btn k-btn--primary" @click="openNewPlan">
        <Plus :size="15" />
        <span>New Playbook</span>
      </button>
    </template>

    <div class="ob-stack">
      <nav class="ob-nav-tabs" aria-label="Onboarding sections">
        <a class="ob-nav-tab" :href="href('journeys')" @click="go('journeys', $event)">
          <Users :size="14" />
          <span>Journeys</span>
        </a>
        <a class="ob-nav-tab ob-nav-tab--active" :href="href('plans')" @click="go('plans', $event)">
          <BookOpen :size="14" />
          <span>Playbooks</span>
        </a>
        <a class="ob-nav-tab" :href="href('tasks')" @click="go('tasks', $event)">
          <ClipboardList :size="14" />
          <span>Task Queue</span>
        </a>
      </nav>

      <div v-if="loaded && plans.length === 0" class="ob-empty">
        <BookOpen :size="28" />
        <p class="ob-empty-title">No playbooks yet</p>
        <p class="ob-empty-desc">Create a reusable employee, customer, contractor, or partner onboarding playbook.</p>
        <div class="ob-row-actions">
          <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="handleSeedDemo">
            <Sparkles :size="14" />
            <span>Seed Demo</span>
          </button>
          <button type="button" class="k-btn k-btn--ghost" @click="openImportModal">
        <Upload :size="15" />
        <span>Import JSON</span>
      </button>
      <button type="button" class="k-btn k-btn--primary" @click="openNewPlan">
            <Plus :size="14" />
            <span>New Playbook</span>
          </button>
        </div>
      </div>

      <section v-else class="ob-plan-grid" aria-label="Playbook templates">
        <article
          v-for="plan in plans"
          :key="plan.metadata.name"
          class="ob-plan-card"
          :style="focusName === plan.metadata.name ? { borderColor: 'var(--color-accent, #6b48e8)' } : undefined"
        >
          <div class="ob-plan-card-head">
            <div style="min-width: 0">
              <h3 class="ob-plan-card-title">{{ plan.spec?.displayName || plan.metadata.name }}</h3>
              <span class="ob-cell-sub">{{ plan.metadata.name }}<template v-if="plan.spec?.department"> · {{ plan.spec.department }}</template></span>
            </div>
            <div class="ob-plan-badges">
              <span class="ob-tag">{{ kindLabel(plan.spec?.kind) }}</span>
              <StatusBadge :status="plan.spec?.active === false ? 'Paused' : 'Active'" :tone="plan.spec?.active === false ? 'muted' : 'success'" />
            </div>
          </div>

          <p class="ob-plan-desc">{{ plan.spec?.description || 'Reusable phased onboarding checklist template.' }}</p>

          <div class="ob-plan-stats ob-tabular">
            <span>{{ pluralize(plan.spec?.tasks?.length ?? 0, 'task') }}</span>
            <span>{{ pluralize(plan.spec?.durationDays ?? 30, 'day') }}</span>
            <span>{{ pluralize(plan.status?.activeJourneyCount ?? 0, 'active journey') }}</span>
            <span>Avg {{ formatBpsPercent(plan.status?.avgCompletionBps) }}</span>
          </div>

          <div class="ob-phase-chips">
            <span v-for="pc in phaseCounts(plan)" :key="pc.phase" class="ob-phase-chip ob-tabular">
              {{ pc.label }}: {{ pc.count }}
            </span>
          </div>

          <div v-if="planHints(plan).length > 0" class="ob-phase-chips">
            <span v-for="h in planHints(plan)" :key="h" class="ob-tag ob-tag--required">{{ h }}</span>
          </div>

          <div class="ob-plan-timeline">
            <div v-for="t in (plan.spec?.tasks ?? []).slice(0, 4)" :key="t.id" class="ob-plan-timeline-row">
              <span class="ob-offset-badge ob-tabular">{{ formatDayOffset(t.dayOffset) }}</span>
              <span class="ob-plan-timeline-title">{{ t.title }}</span>
              <span v-if="t.required" class="ob-cell-sub">Req</span>
            </div>
            <p v-if="(plan.spec?.tasks?.length ?? 0) > 4" class="ob-cell-sub" style="margin: 2px 0 0">
              + {{ (plan.spec?.tasks?.length ?? 0) - 4 }} more tasks
            </p>
          </div>

          <div class="ob-plan-card-foot">
            <div style="display: inline-flex; align-items: center; gap: 2px; min-width: 0">
              <button
                type="button"
                class="k-btn k-btn--text"
                :aria-label="`Export ${plan.metadata.name} as JSON`"
                @click="handleExportPlanJSON(plan)"
              >
                <Download :size="13" />
                <span>JSON</span>
              </button>
              <button
                type="button"
                class="k-btn k-btn--text"
                :disabled="duplicatingName === plan.metadata.name"
                @click="handleDuplicatePlan(plan)"
              >
                <Copy :size="13" />
                <span>{{ duplicatingName === plan.metadata.name ? 'Copying…' : 'Duplicate' }}</span>
              </button>
              <button type="button" class="k-btn k-btn--text" @click="handleDeletePlan(plan)">
                <Trash2 :size="13" />
                <span>Delete</span>
              </button>
            </div>
            <button type="button" class="k-btn k-btn--primary" @click="openStartFromPlan(plan.metadata.name)">
              <Play :size="13" />
              <span>Start</span>
            </button>
          </div>
        </article>
      </section>
    </div>

    <!-- Visual Playbook Builder Modal -->
    <ModalDialog
      :open="createOpen"
      title="New Onboarding Playbook"
      description="Reorder tasks, set phase milestones, day offsets, and optional Railgrid action hints."
      size="lg"
      :busy="createBusy"
      @close="createOpen = false"
    >
      <form class="ob-modal-form ob-builder-form" @submit.prevent="submitPlan">
        <div class="ob-builder-scroll">
          <div class="ob-form-grid">
            <label class="ob-field">
              <span class="ob-field-label">Display name</span>
              <input v-model="planDisplayName" class="k-input" type="text" placeholder="Sales Account Executive Ramp" required />
            </label>
            <label class="ob-field">
              <span class="ob-field-label">Resource name (optional slug)</span>
              <input v-model="planNameSlug" class="k-input" type="text" placeholder="sales-ae-ramp" />
            </label>
            <label class="ob-field">
              <span class="ob-field-label">Track / Kind</span>
              <FormSelect v-model="planKind" :options="kindOptions" aria-label="Playbook kind" />
            </label>
            <label class="ob-field">
              <span class="ob-field-label">Department / segment</span>
              <input v-model="planDept" class="k-input" type="text" placeholder="Revenue" />
            </label>
            <label class="ob-field">
              <span class="ob-field-label">Owner email</span>
              <input v-model="planOwnerEmail" class="k-input" type="email" placeholder="ops@acme.dev" />
            </label>
            <label class="ob-field">
              <span class="ob-field-label">Duration (days)</span>
              <input v-model.number="planDurationDays" class="k-input" type="number" min="1" max="365" />
            </label>
            <label class="ob-field ob-field--full">
              <span class="ob-field-label">Description</span>
              <textarea v-model="planDesc" class="k-input" rows="2" placeholder="Goals and audience for this playbook." />
            </label>
          </div>

          <div class="ob-stack" style="gap: 8px; margin-top: 10px">
            <div style="display: flex; align-items: center; justify-content: space-between">
              <span class="ob-field-label">Checklist tasks ({{ planTasks.length }})</span>
              <button type="button" class="k-btn k-btn--ghost" @click="addTaskRow">
                <Plus :size="13" />
                <span>Add task</span>
              </button>
            </div>
            <div v-for="(t, idx) in planTasks" :key="idx" class="ob-builder-row">
              <div class="ob-builder-top">
                <div class="ob-builder-reorder">
                  <button type="button" class="k-btn k-btn--text" :disabled="idx === 0" aria-label="Move task up" @click="moveTask(idx, -1)">
                    <ArrowUp :size="12" />
                  </button>
                  <button type="button" class="k-btn k-btn--text" :disabled="idx === planTasks.length - 1" aria-label="Move task down" @click="moveTask(idx, 1)">
                    <ArrowDown :size="12" />
                  </button>
                </div>
                <input v-model="t.title" class="k-input ob-builder-title" type="text" placeholder="Task title" required />
                <label class="ob-checkbox">
                  <input v-model="t.required" type="checkbox" />
                  <span>Required</span>
                </label>
                <button type="button" class="k-btn k-btn--text" :disabled="planTasks.length <= 1" aria-label="Remove task" @click="removeTaskRow(idx)">
                  <Trash2 :size="14" />
                </button>
              </div>
              <div class="ob-builder-bottom">
                <FormSelect v-model="t.phase" :options="phaseOptions" aria-label="Task phase" />
                <input v-model="t.ownerRole" class="k-input" type="text" placeholder="Owner role" />
                <div class="ob-offset-input">
                  <input v-model.number="t.dayOffset" class="k-input ob-tabular" type="number" min="-14" max="180" title="Day offset (-14..180)" />
                  <span class="ob-offset-badge ob-tabular">{{ formatDayOffset(t.dayOffset) }}</span>
                </div>
                <FormSelect
                  :model-value="t.actionHint ?? ''"
                  :options="actionHintOptions"
                  aria-label="Railgrid action hint"
                  @update:model-value="v => (t.actionHint = v as ActionHint)"
                />
              </div>
            </div>
          </div>

          <p v-if="createErr" class="ob-field-error">{{ createErr }}</p>
        </div>

        <div class="ob-modal-actions ob-builder-footer">
          <button type="button" class="k-btn k-btn--ghost" :disabled="createBusy" @click="createOpen = false">Cancel</button>
          <button type="submit" class="k-btn k-btn--primary" :disabled="createBusy">
            {{ createBusy ? 'Creating…' : 'Create playbook' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <!-- Import Playbook JSON Modal -->
    <ModalDialog
      :open="importOpen"
      title="Import Playbook JSON"
      description="Upload or paste an exported playbook JSON file. Schema and day offsets are validated before creating."
      size="md"
      :busy="importBusy"
      @close="importOpen = false"
    >
      <form class="ob-modal-form" @submit.prevent="submitImport">
        <label class="ob-field">
          <span class="ob-field-label">Upload .json file (optional)</span>
          <input class="k-input" type="file" accept=".json,application/json" @change="onImportFileSelected" />
        </label>
        <label class="ob-field">
          <span class="ob-field-label">Playbook JSON payload</span>
          <textarea
            v-model="importRaw"
            class="k-input ob-import-textarea"
            rows="9"
            placeholder='{"name":"my-playbook","spec":{"displayName":"My Playbook","kind":"employee","durationDays":30,"tasks":[{"title":"Day 1 intro","phase":"day_1","ownerRole":"Manager","dayOffset":0,"required":true}]}}'
          />
        </label>

        <div v-if="importValidation && !importValidation.ok" class="ob-import-errors">
          <p v-for="msg in importValidation.errors" :key="msg" class="ob-field-error" style="margin: 0">{{ msg }}</p>
        </div>
        <div v-else-if="importValidation && importValidation.ok" class="ob-preview-pane">
          <div class="ob-preview-head">
            <strong>{{ importValidation.plan.spec?.displayName }}</strong>
            <span class="ob-tag">{{ kindLabel(importValidation.plan.spec?.kind) }}</span>
          </div>
          <div class="ob-preview-stats ob-tabular">
            <span>Slug: <code>{{ importValidation.plan.metadata.name }}</code></span>
            <span>·</span>
            <span>{{ pluralize(importValidation.plan.spec?.tasks?.length ?? 0, 'task') }}</span>
            <span>·</span>
            <span>{{ pluralize(importValidation.plan.spec?.durationDays ?? 30, 'day') }}</span>
          </div>
        </div>

        <p v-if="importSubmitErr" class="ob-field-error">{{ importSubmitErr }}</p>

        <div class="ob-modal-actions">
          <button type="button" class="k-btn k-btn--ghost" :disabled="importBusy" @click="importOpen = false">Cancel</button>
          <button type="submit" class="k-btn k-btn--primary" :disabled="importBusy || !importValidation?.ok">
            {{ importBusy ? 'Importing…' : 'Import Playbook' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <StartJourneyModal
      :open="startModalOpen"
      :api="api"
      :plans="plans"
      :initial-plan-name="startPlanName"
      @close="startModalOpen = false"
      @started="name => go(`journeys/${encodeURIComponent(name)}`)"
    />
  </ResourcePage>
</template>
