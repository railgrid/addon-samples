<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import {
  ArrowLeft,
  ArrowRight,
  CheckCircle2,
  ClipboardCheck,
  Clock,
  FileText,
  GitFork,
  Sparkles,
  Trash2,
  TrendingDown,
  TrendingUp,
  Zap,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  computeLocalProgress,
  confidenceTone,
  formatMetric,
  formatStateLabel,
  pluralize,
  relativeTime,
  statusTone,
  type Checkin,
  type KeyResult,
  type MetricType,
  type Objective,
  type ObjectiveState,
  type WorksuiteDocResult,
} from '../addon'
import { errorMessage, type OKRsAPI } from '../api'
import CheckinModal, { type CheckinTarget } from '../components/CheckinModal.vue'
import OkrCoachDrawer from '../components/OkrCoachDrawer.vue'
import WorksuiteQbrModal from '../components/WorksuiteQbrModal.vue'
import { publishOkrsViewState, type AssistantEvent, type OKRsContext } from '../context'
import { fetchCompanionSignals, signalHintForKR, type CompanionSignals } from '../lib/railgridIntegrations'
import { objectivePath } from '../routes'

const props = defineProps<{
  api: OKRsAPI
  ctx: OKRsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

defineEmits<{
  dismissCited: []
}>()

const loading = ref(true)
const loaded = ref(false)
const err = ref('')
const objective = ref<Objective | null>(null)
const parentObj = ref<Objective | null>(null)
const krs = ref<KeyResult[]>([])
const checkins = ref<Checkin[]>([])
const signals = ref<CompanionSignals | null>(null)
const statusDraft = ref<ObjectiveState>('on_track')
const savingStatus = ref(false)

const checkinOpen = ref(false)
const checkinTarget = ref<CheckinTarget | null>(null)

const coachOpen = ref(false)
const qbrOpen = ref(false)
const qbrBusy = ref(false)
const qbrResult = ref<WorksuiteDocResult | null>(null)

const stateOptions = [
  { value: 'on_track', label: 'On track' },
  { value: 'at_risk', label: 'At risk' },
  { value: 'behind', label: 'Behind' },
  { value: 'completed', label: 'Completed' },
  { value: 'cancelled', label: 'Cancelled' },
]

const coachPrompts = computed(() => [
  `Diagnose blockers for "${objective.value?.spec?.title || props.name}" and suggest mitigation steps.`,
  'Draft a concise weekly executive update based on the latest check-ins.',
  'Are our Key Results outcome-focused and appropriately weighted?',
])

const krMap = computed(() => {
  const m = new Map<string, KeyResult>()
  for (const kr of krs.value) m.set(kr.metadata.name, kr)
  return m
})

const progressPct = computed(() => objective.value?.status?.progressPct ?? 0)

// Sparkline points sorted oldest -> newest with crisp axis padding
const chartData = computed(() => {
  const sorted = [...checkins.value].sort((a, b) => a.createdAt.localeCompare(b.createdAt))
  if (sorted.length === 0) {
    return { points: '', area: '', dots: [] as Array<{ x: number; y: number; pct: number; label: string }> }
  }
  const w = 440
  const h = 136
  const padL = 36
  const padR = 24
  const padT = 14
  const padB = 24
  const usableW = w - padL - padR
  const usableH = h - padT - padB

  const pts = sorted.map((c, idx) => {
    const x = sorted.length === 1 ? padL + usableW / 2 : padL + (idx / (sorted.length - 1)) * usableW
    const y = padT + usableH - (Math.min(100, Math.max(0, c.progressPct)) / 100) * usableH
    return { x: Number(x.toFixed(1)), y: Number(y.toFixed(1)), pct: c.progressPct, label: relativeTime(c.createdAt) }
  })
  const line = pts.map(p => `${p.x},${p.y}`).join(' ')
  const area = `${pts[0].x},${padT + usableH} ${line} ${pts[pts.length - 1].x},${padT + usableH}`
  return { points: line, area, dots: pts }
})

function krMetric(krName: string): MetricType {
  return krMap.value.get(krName)?.spec?.metricType ?? 'number'
}

function krProgress(kr: KeyResult): number {
  if (typeof kr.status?.progressPct === 'number') return kr.status.progressPct
  return computeLocalProgress(
    kr.spec?.metricType ?? 'number',
    kr.spec?.startValue ?? 0,
    kr.spec?.targetValue ?? 0,
    kr.spec?.currentValue ?? 0,
  )
}

function krSignal(kr: KeyResult): string | null {
  return signalHintForKR(kr.spec?.title || '', signals.value)
}

async function load(): Promise<void> {
  loading.value = true
  err.value = ''
  try {
    const [obj, allKRs, chkRes, sigRes] = await Promise.all([
      props.api.getObjective(props.name),
      props.api.listKeyResults(),
      props.api.checkins({ objective: props.name, limit: 100 }),
      fetchCompanionSignals(props.ctx).catch(() => null),
    ])
    objective.value = obj
    statusDraft.value = obj.spec?.state ?? 'on_track'
    krs.value = allKRs.filter(k => k.spec?.objectiveRef === props.name)
    checkins.value = chkRes.checkins ?? []
    signals.value = sigRes
    if (obj.spec?.parentObjectiveRef) {
      try {
        parentObj.value = await props.api.getObjective(obj.spec.parentObjectiveRef)
      } catch {
        parentObj.value = null
      }
    } else {
      parentObj.value = null
    }
    loaded.value = true
  } catch (e) {
    err.value = errorMessage(e)
  } finally {
    loading.value = false
  }
}

async function publishQbr(): Promise<void> {
  qbrBusy.value = true
  try {
    qbrResult.value = await props.api.publishObjectiveQbr(props.name)
    qbrOpen.value = true
  } catch (e) {
    const title = objective.value?.spec?.title || props.name
    const md = `# Objective QBR Readout — ${title}\n\n- Progress: **${progressPct.value}%**\n- State: \`${objective.value?.spec?.state || 'on_track'}\`\n\n## Key Results\n` +
      krs.value.map(k => `- **${k.spec?.title}** — ${krProgress(k)}%`).join('\n')
    qbrResult.value = {
      available: false,
      library: 'default',
      title: `OKR QBR — ${title}`,
      markdown: md,
      previewMarkdown: md,
      reason: errorMessage(e),
    }
    qbrOpen.value = true
  } finally {
    qbrBusy.value = false
  }
}

async function saveStatus(): Promise<void> {
  if (!objective.value) return
  savingStatus.value = true
  try {
    await props.api.updateObjectiveStatus(props.name, statusDraft.value)
    toast('ok', `Status updated to ${formatStateLabel(statusDraft.value)}.`)
    await load()
  } catch (e) {
    toast('error', errorMessage(e))
  } finally {
    savingStatus.value = false
  }
}

async function deleteObj(): Promise<void> {
  const ok = await confirmDialog({
    title: 'Delete objective',
    message: `Delete "${objective.value?.spec?.title || props.name}"? Linked Key Results should be removed or reassigned.`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteObjective(props.name)
    toast('ok', 'Objective deleted.')
    props.go('alignment')
  } catch (e) {
    toast('error', errorMessage(e))
  }
}

function openCheckin(kr: KeyResult): void {
  checkinTarget.value = {
    name: kr.metadata.name,
    title: kr.spec?.title ?? kr.metadata.name,
    metricType: kr.spec?.metricType ?? 'number',
    startValue: kr.spec?.startValue ?? 0,
    targetValue: kr.spec?.targetValue ?? 0,
    currentValue: kr.spec?.currentValue ?? 0,
    confidence: kr.spec?.confidence ?? 'medium',
  }
  checkinOpen.value = true
}

onMounted(() => {
  publishOkrsViewState(props.ctx, 'objective-detail')
  void load()
})
</script>

<template>
  <ResourcePage
    :title="objective?.spec?.title || name"
    :subtitle="objective?.spec?.description || 'Objective details, Key Results ledger, QBR export, and immutable check-in timeline.'"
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
        <button class="k-btn k-btn--ghost" type="button" @click="coachOpen = true">
          <Sparkles :size="14" aria-hidden="true" />
          OKR Coach
        </button>
        <button class="k-btn k-btn--primary" type="button" :disabled="qbrBusy" @click="publishQbr">
          <FileText :size="14" aria-hidden="true" />
          {{ qbrBusy ? 'Generating…' : 'Publish QBR' }}
        </button>
        <button class="k-btn k-btn--danger" type="button" @click="deleteObj">
          <Trash2 :size="14" aria-hidden="true" />
          Delete
        </button>
      </div>
    </template>

    <div v-if="objective" class="ok-stack">
      <!-- Summary strip with parent link and rolled-up stats -->
      <div class="ok-summary-strip">
        <span :class="['ok-badge', `ok-badge--${statusTone(objective.spec?.state)}`]">
          {{ formatStateLabel(objective.spec?.state) }}
        </span>
        <span><strong>Cycle:</strong> {{ objective.spec?.cycleRef }}</span>
        <span><strong>Level:</strong> {{ objective.spec?.level || 'team' }}</span>
        <span><strong>Team:</strong> {{ objective.spec?.team || 'Unassigned' }}</span>
        <span><strong>Owner:</strong> {{ objective.spec?.owner || 'Unassigned' }}</span>
        <span class="ok-tabular"><strong>Progress:</strong> {{ progressPct }}%</span>
        <span v-if="objective.spec?.parentObjectiveRef" class="ok-inline-flag">
          <GitFork :size="13" aria-hidden="true" />
          <a
            class="ok-back-link"
            :href="href(objectivePath(objective.spec.parentObjectiveRef))"
            @click="go(objectivePath(objective.spec.parentObjectiveRef), $event)"
          >
            {{ parentObj?.spec?.title || objective.spec.parentObjectiveRef }}
          </a>
        </span>
      </div>

      <!-- Status control bar -->
      <div class="ok-card">
        <div class="ok-card-header ok-card-header--wrap">
          <h2 class="ok-card-title">Update Objective Status</h2>
          <div class="ok-inline-actions">
            <div style="width:170px;">
              <FormSelect v-model="statusDraft" :options="stateOptions" />
            </div>
            <button
              class="k-btn k-btn--primary"
              type="button"
              :disabled="savingStatus || statusDraft === objective.spec?.state"
              @click="saveStatus"
            >
              {{ savingStatus ? 'Saving…' : 'Update Status' }}
            </button>
          </div>
        </div>
      </div>

      <!-- Main two-column detail layout -->
      <div class="ok-detail-grid">
        <div class="ok-stack" style="min-width:0;">
          <!-- Child KRs ledger table -->
          <div class="ok-card">
            <div class="ok-card-header">
              <h2 class="ok-card-title">Key Results Ledger</h2>
              <span class="ok-badge ok-tabular">{{ krs.length }} {{ pluralize(krs.length, 'KR') }}</span>
            </div>
            <div v-if="krs.length === 0" class="ok-card-body">
              <div class="ok-notice">No Key Results attached to this objective yet.</div>
            </div>
            <div v-else style="overflow-x:auto;">
              <table class="k-table">
                <thead>
                  <tr>
                    <th>Key Result</th>
                    <th class="ok-num">Progress</th>
                    <th>Conf</th>
                    <th class="ok-num">Action</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="kr in krs" :key="kr.metadata.name">
                    <td class="ok-kr-title-cell">
                      <div class="ok-kr-title">{{ kr.spec?.title }}</div>
                      <div class="ok-kr-meta">
                        <span class="ok-tabular">
                          {{ formatMetric(kr.spec?.metricType, kr.spec?.currentValue) }} / {{ formatMetric(kr.spec?.metricType, kr.spec?.targetValue) }}
                        </span>
                        <span aria-hidden="true">·</span>
                        <span
                          v-if="(kr.spec?.targetValue ?? 0) < (kr.spec?.startValue ?? 0)"
                          class="ok-inline-flag"
                        >
                          <TrendingDown :size="11" aria-hidden="true" />
                          Decreasing ·
                        </span>
                        <span class="ok-tabular">
                          Wt {{ kr.spec?.weight ?? 1 }} · {{ kr.status?.checkinCount ?? 0 }}
                          {{ pluralize(kr.status?.checkinCount ?? 0, 'check-in') }}
                        </span>
                      </div>
                      <div v-if="krSignal(kr)" class="ok-kr-signal">
                        <Zap :size="11" aria-hidden="true" />
                        <span class="ok-tabular">{{ krSignal(kr) }}</span>
                      </div>
                    </td>
                    <td class="ok-num">
                      <div class="ok-progress-wrap" style="width:96px;margin-left:auto;">
                        <div class="ok-progress-track">
                          <div class="ok-progress-fill" :style="{ width: `${krProgress(kr)}%` }" />
                        </div>
                        <span class="ok-progress-pct">{{ krProgress(kr) }}%</span>
                      </div>
                    </td>
                    <td>
                      <span :class="['ok-badge', `ok-badge--${confidenceTone(kr.spec?.confidence)}`]">
                        {{ kr.spec?.confidence || 'medium' }}
                      </span>
                    </td>
                    <td class="ok-num">
                      <button class="k-btn k-btn--ghost" type="button" style="padding:5px 8px;font-size:12px;" @click="openCheckin(kr)">
                        <ClipboardCheck :size="12" aria-hidden="true" />
                        Check-in
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>

          <!-- Progress trend SVG chart -->
          <div class="ok-card">
            <div class="ok-card-header">
              <h2 class="ok-card-title">
                <TrendingUp :size="15" aria-hidden="true" />
                Check-in Progress Trend
              </h2>
              <span class="ok-badge ok-tabular">{{ checkins.length }} {{ pluralize(checkins.length, 'point') }}</span>
            </div>
            <div class="ok-card-body">
              <div v-if="chartData.dots.length === 0" class="ok-notice">
                Record a check-in to plot progress over time.
              </div>
              <div v-else class="ok-chart-box">
                <svg class="ok-analytics-svg" viewBox="0 0 440 136" role="img" aria-label="Check-in progress trend chart">
                  <g v-for="t in [0, 50, 100]" :key="t">
                    <line
                      x1="36"
                      :y1="14 + (1 - t / 100) * 98"
                      x2="416"
                      :y2="14 + (1 - t / 100) * 98"
                      stroke="var(--color-border-subtle, #e7e6f1)"
                      :stroke-dasharray="t === 0 ? '' : '3 3'"
                    />
                    <text x="28" :y="14 + (1 - t / 100) * 98 + 3.5" text-anchor="end" class="ok-svg-label ok-tabular">
                      {{ t }}%
                    </text>
                  </g>
                  <polygon :points="chartData.area" fill="var(--color-accent-subtle, rgba(107, 72, 232, 0.14))" />
                  <polyline
                    :points="chartData.points"
                    fill="none"
                    stroke="var(--color-accent, #6b48e8)"
                    stroke-width="2.25"
                    stroke-linejoin="round"
                    stroke-linecap="round"
                  />
                  <g v-for="(dot, i) in chartData.dots" :key="i">
                    <circle
                      :cx="dot.x"
                      :cy="dot.y"
                      r="3.5"
                      fill="var(--color-surface-raised, #ffffff)"
                      stroke="var(--color-accent, #6b48e8)"
                      stroke-width="2"
                    >
                      <title>{{ dot.pct }}% ({{ dot.label }})</title>
                    </circle>
                    <text
                      v-if="i === 0 || i === chartData.dots.length - 1 || chartData.dots.length <= 5"
                      :x="dot.x"
                      y="128"
                      :text-anchor="chartData.dots.length > 1 && i === 0 ? 'start' : chartData.dots.length > 1 && i === chartData.dots.length - 1 ? 'end' : 'middle'"
                      class="ok-svg-label"
                    >
                      {{ dot.label }}
                    </text>
                  </g>
                </svg>
              </div>
            </div>
          </div>
        </div>

        <!-- Right column: Immutable check-in history timeline -->
        <div class="ok-card" style="align-self:start;">
          <div class="ok-card-header">
            <h2 class="ok-card-title">
              <Clock :size="15" aria-hidden="true" />
              Check-in History
            </h2>
            <span class="ok-badge ok-tabular">{{ checkins.length }}</span>
          </div>
          <div class="ok-card-body">
            <div v-if="checkins.length === 0" class="ok-notice">
              No immutable check-ins recorded yet.
            </div>
            <div v-else class="ok-timeline">
              <div v-for="c in checkins" :key="c.id" class="ok-checkin-item">
                <div class="ok-checkin-top">
                  <span class="ok-checkin-author">{{ c.author }}</span>
                  <span class="ok-checkin-time">{{ relativeTime(c.createdAt) }}</span>
                </div>
                <div class="ok-checkin-delta">
                  <span>{{ formatMetric(krMetric(c.krName), c.previousValue) }}</span>
                  <ArrowRight :size="12" aria-hidden="true" />
                  <strong>{{ formatMetric(krMetric(c.krName), c.newValue) }}</strong>
                  <span class="ok-badge ok-badge--accent ok-tabular">{{ c.progressPct }}%</span>
                  <span :class="['ok-badge', `ok-badge--${confidenceTone(c.confidence)}`]">{{ c.confidence }}</span>
                </div>
                <div class="ok-kr-meta">{{ krMap.get(c.krName)?.spec?.title || c.krName }}</div>
                <p v-if="c.note" class="ok-checkin-note">{{ c.note }}</p>
              </div>
            </div>
          </div>
        </div>
      </div>

      <div v-if="objective.status?.conditions?.length" class="ok-card">
        <div class="ok-card-header">
          <h2 class="ok-card-title">
            <CheckCircle2 :size="15" aria-hidden="true" />
            Reconciliation Status
          </h2>
        </div>
        <div class="ok-card-body">
          <div v-for="cond in objective.status.conditions" :key="cond.type" class="ok-kpi-sub">
            <strong>{{ cond.type }} ({{ cond.status }}):</strong> {{ cond.message }}
          </div>
        </div>
      </div>
    </div>

    <CheckinModal
      :open="checkinOpen"
      :target="checkinTarget"
      :api="api"
      @close="checkinOpen = false"
      @saved="load"
    />

    <WorksuiteQbrModal
      :open="qbrOpen"
      :result="qbrResult"
      :ctx="ctx"
      @close="qbrOpen = false"
    />

    <OkrCoachDrawer
      :open="coachOpen"
      :ctx="ctx"
      title="OKR Coach Copilot"
      mode="objective-detail"
      :prompts="coachPrompts"
      @close="coachOpen = false"
    />
  </ResourcePage>
</template>
