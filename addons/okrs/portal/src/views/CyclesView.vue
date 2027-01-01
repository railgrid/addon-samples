<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import {
  AlertCircle,
  ArrowLeft,
  CalendarRange,
  FileText,
  Lock,
  Pencil,
  Plus,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  GROUP,
  VERSION,
  formatStateLabel,
  pluralize,
  slugify,
  statusTone,
  type Cycle,
  type CycleBrief,
  type CycleState,
  type WorksuiteDocResult,
} from '../addon'
import { errorMessage, type OKRsAPI } from '../api'
import WorksuiteQbrModal from '../components/WorksuiteQbrModal.vue'
import { publishOkrsViewState, type OKRsContext } from '../context'
import { buildClientCycleQbrMarkdown } from '../lib/railgridIntegrations'

const props = defineProps<{
  api: OKRsAPI
  ctx: OKRsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const loading = ref(true)
const loaded = ref(false)
const err = ref('')
const briefs = ref<CycleBrief[]>([])
const rawCycles = ref<Cycle[]>([])

const modalOpen = ref(false)
const editingName = ref<string | null>(null)
const formBusy = ref(false)
const formErr = ref('')
const displayName = ref('')
const startsAt = ref('2027-01-01')
const endsAt = ref('2027-03-31')
const state = ref<CycleState>('planning')
const description = ref('')

const qbrOpen = ref(false)
const qbrBusyName = ref<string | null>(null)
const qbrResult = ref<WorksuiteDocResult | null>(null)

const stateOptions = [
  { value: 'planning', label: 'Planning' },
  { value: 'active', label: 'Active' },
  { value: 'closed', label: 'Closed' },
]

const rawByName = computed(() => {
  const m = new Map<string, Cycle>()
  for (const c of rawCycles.value) m.set(c.metadata.name, c)
  return m
})

async function load(): Promise<void> {
  loading.value = true
  err.value = ''
  try {
    const [ov, list] = await Promise.all([props.api.overview(), props.api.listCycles()])
    briefs.value = ov.cycles ?? []
    rawCycles.value = list
    loaded.value = true
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

function paceBadge(c: CycleBrief): { label: string; tone: 'success' | 'warning' | 'danger' | 'neutral' } {
  if (c.state === 'planning') return { label: 'Upcoming', tone: 'neutral' }
  if (c.state === 'closed') return { label: `Closed ${c.avgProgressPct}%`, tone: 'neutral' }
  const delta = c.avgProgressPct - c.elapsedPct
  if (delta >= -10) return { label: `${delta >= 0 ? `+${delta}` : delta} pts vs pace`, tone: 'success' }
  if (delta >= -25) return { label: `${delta} pts vs pace`, tone: 'warning' }
  return { label: `${delta} pts vs pace`, tone: 'danger' }
}

function openCreate(): void {
  editingName.value = null
  displayName.value = ''
  startsAt.value = '2027-04-01'
  endsAt.value = '2027-06-30'
  state.value = 'planning'
  description.value = ''
  formErr.value = ''
  modalOpen.value = true
}

function openEdit(brief: CycleBrief): void {
  editingName.value = brief.name
  displayName.value = brief.displayName
  startsAt.value = brief.startsAt
  endsAt.value = brief.endsAt
  state.value = brief.state
  description.value = brief.description ?? ''
  formErr.value = ''
  modalOpen.value = true
}

async function submitForm(): Promise<void> {
  if (!displayName.value.trim()) {
    formErr.value = 'Display name is required.'
    return
  }
  formBusy.value = true
  formErr.value = ''
  try {
    if (editingName.value) {
      const existing = rawByName.value.get(editingName.value)
      if (!existing) throw new Error('Cycle no longer exists.')
      await props.api.updateCycle({
        ...existing,
        spec: {
          ...existing.spec,
          displayName: displayName.value.trim(),
          startsAt: startsAt.value,
          endsAt: endsAt.value,
          state: state.value,
          description: description.value.trim() || undefined,
        },
      })
      toast('ok', 'Cycle updated.')
    } else {
      const name = slugify(displayName.value)
      await props.api.createCycle({
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'Cycle',
        metadata: { name },
        spec: {
          displayName: displayName.value.trim(),
          startsAt: startsAt.value,
          endsAt: endsAt.value,
          state: state.value,
          description: description.value.trim() || undefined,
        },
      })
      toast('ok', 'Cycle created.')
    }
    modalOpen.value = false
    await load()
  } catch (e) {
    formErr.value = errorMessage(e)
  } finally {
    formBusy.value = false
  }
}

async function publishQbr(brief: CycleBrief): Promise<void> {
  qbrBusyName.value = brief.name
  try {
    qbrResult.value = await props.api.publishCycleQbr(brief.name)
    qbrOpen.value = true
  } catch (e) {
    const md = buildClientCycleQbrMarkdown(brief, [])
    qbrResult.value = {
      available: false,
      library: 'default',
      title: `QBR OKR Readout — ${brief.displayName}`,
      markdown: md,
      previewMarkdown: md,
      reason: errorMessage(e),
    }
    qbrOpen.value = true
  } finally {
    qbrBusyName.value = null
  }
}

async function closeCycle(brief: CycleBrief): Promise<void> {
  const ok = await confirmDialog({
    title: `Close ${brief.displayName}`,
    message: `Freeze ${brief.displayName} as closed and snapshot its final average progress (${brief.avgProgressPct}%)?`,
    confirmLabel: 'Close Cycle',
  })
  if (!ok) return
  try {
    await props.api.closeCycle(brief.name)
    toast('ok', `${brief.displayName} closed.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  }
}

onMounted(() => {
  publishOkrsViewState(props.ctx, 'cycles')
  void load()
})
</script>

<template>
  <ResourcePage
    title="OKR Cycles"
    subtitle="Monitor planning, active, and closed OKR cycles with elapsed-vs-completion pacing and 1-click QBR readouts."
    :loaded="loaded"
    :loading="loading"
    :error="err || null"
    :retryable="true"
    @retry="load"
  >
    <template #actions>
      <div class="ok-header-actions">
        <a class="k-btn k-btn--ghost" :href="href('alignment')" @click="go('alignment', $event)">
          <ArrowLeft :size="14" aria-hidden="true" />
          Alignment
        </a>
        <button class="k-btn k-btn--primary" type="button" @click="openCreate">
          <Plus :size="14" aria-hidden="true" />
          New Cycle
        </button>
      </div>
    </template>

    <div v-if="briefs.length === 0 && loaded" class="ok-empty">
      <CalendarRange :size="36" class="ok-empty-icon" aria-hidden="true" />
      <h2 class="ok-empty-title">No cycles created</h2>
      <p class="ok-empty-desc">Create your first quarterly or annual OKR cycle to begin setting objectives.</p>
      <div class="ok-empty-actions">
        <button class="k-btn k-btn--primary" type="button" @click="openCreate">
          <Plus :size="14" aria-hidden="true" />
          New Cycle
        </button>
      </div>
    </div>

    <div v-else class="ok-cycles-grid">
      <article v-for="c in briefs" :key="c.name" class="ok-cycle-card">
        <header class="ok-cycle-card__head">
          <div style="min-width:0;">
            <h3 class="ok-cycle-card__title">{{ c.displayName }}</h3>
            <p class="ok-kr-meta ok-tabular">{{ c.startsAt }} – {{ c.endsAt }}</p>
          </div>
          <div class="ok-inline-actions">
            <span :class="['ok-badge', `ok-badge--${statusTone(c.state)}`]">
              {{ formatStateLabel(c.state) }}
            </span>
          </div>
        </header>

        <p v-if="c.description" class="ok-cycle-card__desc">{{ c.description }}</p>

        <div class="ok-cycle-bars">
          <div class="ok-cycle-bar-row">
            <div class="ok-dist-meta">
              <span class="ok-dist-label">Completion</span>
              <span class="ok-dist-num ok-tabular">{{ c.avgProgressPct }}%</span>
            </div>
            <div class="ok-progress-track">
              <div class="ok-progress-fill" :style="{ width: `${Math.min(100, c.avgProgressPct)}%` }" />
            </div>
          </div>

          <div class="ok-cycle-bar-row">
            <div class="ok-dist-meta">
              <span class="ok-dist-label">Time Elapsed</span>
              <span class="ok-dist-num ok-tabular">{{ c.elapsedPct }}%</span>
            </div>
            <div class="ok-progress-track">
              <div class="ok-progress-fill ok-progress-fill--sky" :style="{ width: `${Math.min(100, c.elapsedPct)}%` }" />
            </div>
          </div>
        </div>

        <div class="ok-cycle-stats ok-tabular">
          <div class="ok-cycle-stat">
            <span class="ok-cycle-stat__val">{{ c.objectiveCount }}</span>
            <span class="ok-cycle-stat__lbl">{{ pluralize(c.objectiveCount, 'Objective') }}</span>
          </div>
          <div class="ok-cycle-stat">
            <span class="ok-cycle-stat__val">{{ c.keyResultCount }}</span>
            <span class="ok-cycle-stat__lbl">{{ pluralize(c.keyResultCount, 'Key Result') }}</span>
          </div>
          <div class="ok-cycle-stat">
            <span :class="['ok-cycle-stat__val', c.atRiskCount > 0 ? 'ok-kpi-value--warning' : '']">{{ c.atRiskCount }}</span>
            <span class="ok-cycle-stat__lbl">At Risk</span>
          </div>
        </div>

        <footer class="ok-cycle-card__foot">
          <span :class="['ok-badge ok-tabular', paceBadge(c).tone === 'neutral' ? '' : `ok-badge--${paceBadge(c).tone}`]">
            {{ paceBadge(c).label }}
          </span>
          <div class="ok-cycle-card__actions">
            <button
              class="k-btn k-btn--ghost"
              type="button"
              :disabled="qbrBusyName === c.name"
              @click="publishQbr(c)"
            >
              <FileText :size="13" aria-hidden="true" />
              {{ qbrBusyName === c.name ? 'Generating…' : 'QBR' }}
            </button>
            <button class="k-btn k-btn--ghost" type="button" @click="openEdit(c)">
              <Pencil :size="13" aria-hidden="true" />
              Edit
            </button>
            <button
              v-if="c.state !== 'closed'"
              class="k-btn k-btn--ghost"
              type="button"
              @click="closeCycle(c)"
            >
              <Lock :size="13" aria-hidden="true" />
              Close
            </button>
          </div>
        </footer>
      </article>
    </div>

    <ModalDialog
      :open="modalOpen"
      :title="editingName ? 'Edit Cycle' : 'New Cycle'"
      size="md"
      :busy="formBusy"
      @close="modalOpen = false"
    >
      <form class="ok-modal-scope ok-form" @submit.prevent="submitForm">
        <div v-if="formErr" class="ok-notice ok-notice--danger" role="alert">
          <AlertCircle :size="14" aria-hidden="true" />
          <span>{{ formErr }}</span>
        </div>

        <div class="ok-field">
          <label for="cyc-display">Display Name</label>
          <input id="cyc-display" v-model="displayName" class="k-input" placeholder="Q2 2027" required />
        </div>

        <div class="ok-form-row-3">
          <div class="ok-field">
            <label for="cyc-start">Start Date</label>
            <input id="cyc-start" v-model="startsAt" class="k-input" type="date" required />
          </div>
          <div class="ok-field">
            <label for="cyc-end">End Date</label>
            <input id="cyc-end" v-model="endsAt" class="k-input" type="date" required />
          </div>
          <div class="ok-field">
            <label for="cyc-state">State</label>
            <FormSelect id="cyc-state" v-model="state" :options="stateOptions" />
          </div>
        </div>

        <div class="ok-field">
          <label for="cyc-desc">Description</label>
          <textarea id="cyc-desc" v-model="description" class="k-input" placeholder="Strategic themes for this cycle" />
        </div>

        <div class="ok-modal-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="formBusy" @click="modalOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="formBusy">
            {{ formBusy ? 'Saving…' : editingName ? 'Save Changes' : 'Create Cycle' }}
          </button>
        </div>
      </form>
    </ModalDialog>

    <WorksuiteQbrModal
      :open="qbrOpen"
      :result="qbrResult"
      :ctx="ctx"
      @close="qbrOpen = false"
    />
  </ResourcePage>
</template>
