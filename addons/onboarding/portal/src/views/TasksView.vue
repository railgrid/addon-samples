<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { AlertTriangle, BookOpen, Check, ClipboardList, Search, UserCheck, Users } from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import { formatShortDate, phaseLabel, PHASES, pluralize, taskStatusLabel, type MaterializedTask } from '../addon'
import { errorMessage, type OnboardingAPI } from '../api'
import { publishOnboardingViewState, type OnboardingContext } from '../context'

const props = defineProps<{
  api: OnboardingAPI
  ctx: OnboardingContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const tasks = ref<MaterializedTask[]>([])
const today = ref('')
const loading = ref(false)
const loaded = ref(false)
const error = ref<string | null>(null)
const busyKey = ref<string | null>(null)

const search = ref('')
const quickView = ref<'all' | 'overdue' | 'due_soon' | 'required' | 'in_progress' | 'completed'>('all')
const phaseFilter = ref('all')
const assigneeFilter = ref('all')
const allKnownAssignees = ref<string[]>([])

// Inline quick-reassign state
const reassignTaskId = ref<string | null>(null)
const reassignEmail = ref('')
const reassignDueDate = ref('')
const reassignBusy = ref(false)

const phaseOptions = computed(() => [
  { value: 'all', label: 'All phases' },
  ...PHASES.map(p => ({ value: p.value, label: p.label })),
])

const assigneeOptions = computed(() => [
  { value: 'all', label: 'All owners' },
  ...allKnownAssignees.value.map(email => ({ value: email, label: email })),
])

const quickChips = [
  { value: 'all', label: 'All Tasks' },
  { value: 'overdue', label: 'Overdue' },
  { value: 'due_soon', label: 'Due in 7 Days' },
  { value: 'required', label: 'Required Open' },
  { value: 'in_progress', label: 'In Progress' },
  { value: 'completed', label: 'Completed' },
] as const

async function load(): Promise<void> {
  loading.value = true
  error.value = null
  try {
    const res = await props.api.tasks({
      status: quickView.value === 'in_progress' || quickView.value === 'completed' ? quickView.value : undefined,
      overdue: quickView.value === 'overdue',
      phase: phaseFilter.value !== 'all' ? phaseFilter.value : undefined,
      assignee: assigneeFilter.value !== 'all' ? assigneeFilter.value : undefined,
      search: search.value.trim() || undefined,
    })
    tasks.value = res.tasks
    today.value = res.today
    if (assigneeFilter.value === 'all' && quickView.value === 'all' && phaseFilter.value === 'all' && !search.value.trim()) {
      const seen = new Set<string>()
      for (const t of res.tasks) {
        if (t.assigneeEmail?.trim()) seen.add(t.assigneeEmail.trim())
      }
      allKnownAssignees.value = Array.from(seen).sort()
    } else if (allKnownAssignees.value.length === 0) {
      const seen = new Set<string>()
      for (const t of res.tasks) {
        if (t.assigneeEmail?.trim()) seen.add(t.assigneeEmail.trim())
      }
      allKnownAssignees.value = Array.from(seen).sort()
    }
    loaded.value = true
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  publishOnboardingViewState(props.ctx, 'task-queue')
  void load()
})

watch([quickView, phaseFilter, assigneeFilter], () => {
  void load()
})

useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: [props.api.watchJourneys()] }),
  () => {
    void load()
  },
)

const visibleTasks = computed(() => {
  if (quickView.value === 'required') {
    return tasks.value.filter(t => t.required && t.status !== 'completed' && t.status !== 'skipped')
  }
  if (quickView.value === 'due_soon') {
    const base = today.value ? new Date(`${today.value}T00:00:00Z`).getTime() : Date.now()
    const horizon = base + 7 * 86_400_000
    return tasks.value.filter(t => {
      if (t.status === 'completed' || t.status === 'skipped') return false
      const due = new Date(`${t.dueDate}T00:00:00Z`).getTime()
      return !Number.isNaN(due) && due >= base && due <= horizon
    })
  }
  return tasks.value
})

async function toggleTask(task: MaterializedTask): Promise<void> {
  busyKey.value = task.id
  const next = task.status === 'completed' ? 'pending' : 'completed'
  try {
    await props.api.updateTask(task.journeyName, { taskKey: task.taskKey, status: next })
    toast('ok', next === 'completed' ? `Completed "${task.title}".` : `Reopened "${task.title}".`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    busyKey.value = null
  }
}

function openQuickReassign(task: MaterializedTask): void {
  if (reassignTaskId.value === task.id) {
    reassignTaskId.value = null
    return
  }
  reassignTaskId.value = task.id
  reassignEmail.value = task.assigneeEmail ?? ''
  reassignDueDate.value = task.dueDate
}

async function saveQuickReassign(task: MaterializedTask): Promise<void> {
  if (!reassignEmail.value.trim() && !reassignDueDate.value.trim()) return
  reassignBusy.value = true
  try {
    await props.api.reassignTask(task.journeyName, {
      taskKey: task.taskKey,
      assigneeEmail: reassignEmail.value.trim() || undefined,
      dueDate: reassignDueDate.value.trim() || undefined,
    })
    toast('ok', `Reassigned "${task.title}".`)
    reassignTaskId.value = null
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    reassignBusy.value = false
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Task Queue"
    subtitle="Cross-journey checklist view for IT, People Ops, Managers, and Customer Success teams."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :retryable="true"
    @retry="load"
  >
    <div class="ob-stack">
      <nav class="ob-nav-tabs" aria-label="Onboarding sections">
        <a class="ob-nav-tab" :href="href('journeys')" @click="go('journeys', $event)">
          <Users :size="14" />
          <span>Journeys</span>
        </a>
        <a class="ob-nav-tab" :href="href('plans')" @click="go('plans', $event)">
          <BookOpen :size="14" />
          <span>Playbooks</span>
        </a>
        <a class="ob-nav-tab ob-nav-tab--active" :href="href('tasks')" @click="go('tasks', $event)">
          <ClipboardList :size="14" />
          <span>Task Queue</span>
        </a>
      </nav>

      <div class="ob-chip-group" role="group" aria-label="Quick task filters">
        <button
          v-for="chip in quickChips"
          :key="chip.value"
          type="button"
          class="ob-chip"
          :class="{ 'ob-chip--active': quickView === chip.value }"
          @click="quickView = chip.value"
        >
          {{ chip.label }}
        </button>
      </div>

      <form class="ob-toolbar" @submit.prevent="load">
        <div class="ob-search-wrap">
          <Search :size="14" class="ob-search-icon" />
          <input
            v-model="search"
            class="k-input ob-search-input"
            type="search"
            placeholder="Search tasks, journeys, roles…"
            aria-label="Search tasks"
          />
        </div>
        <div class="ob-filter-select">
          <FormSelect v-model="phaseFilter" :options="phaseOptions" aria-label="Filter by phase" />
        </div>
        <div class="ob-filter-select" style="min-width: 190px">
          <FormSelect v-model="assigneeFilter" :options="assigneeOptions" aria-label="Filter by owner" />
        </div>
        <button type="submit" class="k-btn k-btn--ghost">Apply</button>
        <div class="ob-toolbar-spacer" />
        <span class="ob-cell-sub ob-tabular">{{ pluralize(visibleTasks.length, 'task') }}</span>
      </form>

      <div v-if="loaded && visibleTasks.length === 0" class="ob-empty">
        <ClipboardList :size="28" />
        <p class="ob-empty-title">No tasks match these filters</p>
        <p class="ob-empty-desc">Clear filters or start a new onboarding journey to populate the checklist queue.</p>
      </div>

      <div v-else class="k-card ob-table-scroll">
        <table class="k-table">
          <colgroup>
            <col style="width: 44px" />
            <col style="width: 28%" />
            <col style="width: 10%" />
            <col style="width: 17%" />
            <col style="width: 13%" />
            <col style="width: 12%" />
            <col style="width: 196px" />
          </colgroup>
          <thead>
            <tr>
              <th aria-label="Done" />
              <th>Task</th>
              <th>Phase</th>
              <th>Assignee</th>
              <th>Due Date</th>
              <th>Status</th>
              <th class="ob-actions-col">Actions</th>
            </tr>
          </thead>
          <tbody>
            <template v-for="task in visibleTasks" :key="task.id">
              <tr>
                <td>
                  <button
                    type="button"
                    class="ob-task-check"
                    :class="{ 'ob-task-check--done': task.status === 'completed' }"
                    :disabled="busyKey === task.id"
                    :aria-label="task.status === 'completed' ? `Reopen ${task.title}` : `Complete ${task.title}`"
                    @click="toggleTask(task)"
                  >
                    <Check v-if="task.status === 'completed'" :size="12" />
                  </button>
                </td>
                <td>
                  <span class="ob-cell-title" :class="{ 'ob-task-title--done': task.status === 'completed' }">{{ task.title }}</span>
                  <span class="ob-cell-sub">
                    {{ task.journeyName }} · {{ task.ownerRole }}
                    <template v-if="task.required"> · Required</template>
                  </span>
                </td>
                <td>
                  <span class="ob-tag">{{ phaseLabel(task.phase) }}</span>
                </td>
                <td>
                  <span class="ob-cell-sub">{{ task.assigneeEmail || task.ownerRole }}</span>
                </td>
                <td>
                  <div style="display: flex; flex-direction: column; gap: 2px">
                    <span class="ob-tabular">{{ formatShortDate(task.dueDate) }}</span>
                    <span v-if="task.isOverdue" class="ob-tag ob-tag--overdue ob-tabular" style="width: fit-content">
                      <AlertTriangle :size="10" />
                      <span>{{ pluralize(task.daysOverdue, 'day') }} late</span>
                    </span>
                  </div>
                </td>
                <td>
                  <StatusBadge
                    :status="taskStatusLabel(task.status)"
                    :tone="task.status === 'completed' ? 'success' : task.status === 'skipped' ? 'muted' : task.isOverdue ? 'danger' : task.status === 'in_progress' ? 'warning' : 'muted'"
                  />
                </td>
                <td class="ob-actions-col">
                  <div class="ob-row-actions">
                    <button
                      v-if="task.status !== 'completed' && task.status !== 'skipped'"
                      type="button"
                      class="k-btn k-btn--text"
                      :aria-label="`Quick reassign ${task.title}`"
                      @click="openQuickReassign(task)"
                    >
                      <UserCheck :size="13" />
                      <span>Reassign</span>
                    </button>
                    <a
                      class="k-btn k-btn--ghost"
                      :href="href(`journeys/${encodeURIComponent(task.journeyName)}`)"
                      @click="go(`journeys/${encodeURIComponent(task.journeyName)}`, $event)"
                    >
                      Open
                    </a>
                  </div>
                </td>
              </tr>
              <tr v-if="reassignTaskId === task.id" class="ob-inline-reassign-row">
                <td colspan="7">
                  <div class="ob-quick-edit" style="margin-top: 0">
                    <input v-model="reassignEmail" class="k-input" type="email" placeholder="New assignee email" aria-label="New assignee email" />
                    <input v-model="reassignDueDate" class="k-input" type="date" aria-label="New due date" />
                    <button type="button" class="k-btn k-btn--primary" :disabled="reassignBusy" @click="saveQuickReassign(task)">
                      {{ reassignBusy ? 'Saving…' : 'Save' }}
                    </button>
                    <button type="button" class="k-btn k-btn--ghost" @click="reassignTaskId = null">Cancel</button>
                  </div>
                </td>
              </tr>
            </template>
          </tbody>
        </table>
      </div>
    </div>
  </ResourcePage>
</template>
