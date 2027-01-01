<script setup lang="ts">
import {
  AlertTriangle,
  Building2,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ClipboardCheck,
  Plus,
  Target,
  TrendingDown,
  Users,
  Zap,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  confidenceTone,
  formatMetric,
  formatStateLabel,
  pluralize,
  relativeTime,
  statusTone,
  type AlignmentNode,
  type KeyResultSummary,
} from '../addon'
import { signalHintForKR, type CompanionSignals } from '../lib/railgridIntegrations'
import { objectivePath } from '../routes'

const props = withDefaults(defineProps<{
  node: AlignmentNode
  elapsedPct: number
  signals?: CompanionSignals | null
  depth?: number
  forceExpanded?: boolean | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>(), {
  depth: 0,
  signals: null,
  forceExpanded: null,
})

const emit = defineEmits<{
  checkin: [kr: KeyResultSummary]
  addKr: [objective: AlignmentNode]
}>()

const expanded = ref(true)
watch(
  () => props.forceExpanded,
  val => {
    if (typeof val === 'boolean') expanded.value = val
  },
)

const hasBody = computed(() => props.node.keyResults.length > 0 || props.node.children.length > 0)

function barClass(pct: number, state: string): string {
  if (state === 'behind') return 'ok-progress-fill--danger'
  if (state === 'at_risk') return 'ok-progress-fill--warning'
  if (pct >= 100 || state === 'completed') return 'ok-progress-fill--success'
  return ''
}

function levelLabel(level: string): string {
  if (level === 'company') return 'Company'
  if (level === 'department') return 'Department'
  return 'Team'
}

function isDecreasing(kr: KeyResultSummary): boolean {
  return kr.targetValue < kr.startValue
}

function krSignal(kr: KeyResultSummary): string | null {
  return signalHintForKR(kr.title, props.signals)
}
</script>

<template>
  <div class="ok-node-wrap">
    <div :class="['ok-obj-card', depth > 0 ? 'ok-obj-card--nested' : '']">
      <div class="ok-obj-head">
        <div class="ok-obj-left">
          <button
            class="ok-toggle-btn"
            type="button"
            :aria-expanded="expanded"
            :aria-label="expanded ? 'Collapse objective' : 'Expand objective'"
            @click="expanded = !expanded"
          >
            <ChevronDown v-if="expanded" :size="14" aria-hidden="true" />
            <ChevronRight v-else :size="14" aria-hidden="true" />
          </button>
          <div class="ok-obj-meta">
            <div class="ok-obj-title-row">
              <Building2 v-if="node.level === 'company'" :size="14" class="ok-kpi-icon" aria-hidden="true" />
              <Target v-else-if="node.level === 'department'" :size="14" class="ok-kpi-icon" aria-hidden="true" />
              <Users v-else :size="14" class="ok-kpi-icon" aria-hidden="true" />
              <a
                class="ok-obj-link"
                :href="href(objectivePath(node.name))"
                @click="go(objectivePath(node.name), $event)"
              >
                {{ node.title }}
              </a>
              <span :class="['ok-badge', node.level === 'company' ? 'ok-badge--accent' : '']">
                {{ levelLabel(node.level) }}
              </span>
              <span :class="['ok-badge', `ok-badge--${statusTone(node.state)}`]">
                {{ formatStateLabel(node.state) }}
              </span>
              <span v-if="node.cycleBreak" class="ok-badge ok-badge--warning">
                <AlertTriangle :size="11" aria-hidden="true" />
                Cycle link broken
              </span>
            </div>
            <div class="ok-obj-sub">
              <span v-if="node.team">{{ node.team }}</span>
              <span v-if="node.owner">{{ node.owner }}</span>
              <span class="ok-tabular">{{ node.keyResultCount }} {{ pluralize(node.keyResultCount, 'KR') }}</span>
              <span>Updated {{ relativeTime(node.lastCheckinAt) }}</span>
            </div>
          </div>
        </div>

        <div class="ok-obj-right">
          <span :class="['ok-badge', `ok-badge--${confidenceTone(node.confidence)}`]">
            {{ node.confidence }} conf
          </span>
          <div class="ok-progress-wrap" :title="`Actual ${node.progressPct}% vs ${elapsedPct}% cycle pace`">
            <div class="ok-progress-track">
              <div
                :class="['ok-progress-fill', barClass(node.progressPct, node.state)]"
                :style="{ width: `${Math.min(100, Math.max(0, node.progressPct))}%` }"
              />
              <div v-if="elapsedPct > 0" class="ok-pace-marker" :style="{ left: `${Math.min(100, elapsedPct)}%` }" />
            </div>
            <span class="ok-progress-pct">{{ node.progressPct }}%</span>
          </div>
          <button
            class="k-btn k-btn--ghost"
            type="button"
            title="Add Key Result"
            @click="emit('addKr', node)"
          >
            <Plus :size="13" aria-hidden="true" />
            KR
          </button>
        </div>
      </div>

      <div v-if="expanded && node.keyResults.length > 0" class="ok-kr-list">
        <table class="k-table">
          <thead>
            <tr>
              <th>Key Result</th>
              <th class="ok-num">Current</th>
              <th class="ok-num">Target</th>
              <th>Progress</th>
              <th>Status</th>
              <th class="ok-num">Action</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="kr in node.keyResults" :key="kr.name">
              <td class="ok-kr-title-cell">
                <div class="ok-kr-title">{{ kr.title }}</div>
                <div class="ok-kr-meta">
                  <span v-if="kr.owner">{{ kr.owner }}</span>
                  <span v-if="kr.owner" aria-hidden="true">·</span>
                  <span v-if="isDecreasing(kr)" class="ok-inline-flag">
                    <TrendingDown :size="11" aria-hidden="true" />
                    Lower is better
                  </span>
                  <span v-if="isDecreasing(kr)" aria-hidden="true">·</span>
                  <span class="ok-tabular">Wt {{ kr.weight }} · {{ kr.checkinCount }} {{ pluralize(kr.checkinCount, 'check-in') }}</span>
                </div>
                <div v-if="krSignal(kr)" class="ok-kr-signal">
                  <Zap :size="11" aria-hidden="true" />
                  <span class="ok-tabular">{{ krSignal(kr) }}</span>
                </div>
              </td>
              <td class="ok-num">{{ formatMetric(kr.metricType, kr.currentValue) }}</td>
              <td class="ok-num">{{ formatMetric(kr.metricType, kr.targetValue) }}</td>
              <td>
                <div class="ok-progress-wrap" style="width:98px;">
                  <div class="ok-progress-track">
                    <div
                      :class="['ok-progress-fill', barClass(kr.progressPct, kr.status)]"
                      :style="{ width: `${Math.min(100, Math.max(0, kr.progressPct))}%` }"
                    />
                    <div v-if="elapsedPct > 0" class="ok-pace-marker" :style="{ left: `${Math.min(100, elapsedPct)}%` }" />
                  </div>
                  <span class="ok-progress-pct">{{ kr.progressPct }}%</span>
                </div>
              </td>
              <td>
                <span :class="['ok-badge', `ok-badge--${statusTone(kr.status)}`]">
                  <CheckCircle2 v-if="kr.status === 'completed'" :size="11" aria-hidden="true" />
                  {{ formatStateLabel(kr.status) }}
                </span>
              </td>
              <td class="ok-num">
                <button class="k-btn k-btn--ghost" type="button" @click="emit('checkin', kr)">
                  <ClipboardCheck :size="13" aria-hidden="true" />
                  Check-in
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div v-if="expanded && node.children.length > 0 && hasBody" class="ok-node-children">
      <AlignmentNodeCard
        v-for="child in node.children"
        :key="child.name"
        :node="child"
        :elapsed-pct="elapsedPct"
        :signals="signals"
        :depth="depth + 1"
        :force-expanded="forceExpanded"
        :href="href"
        :go="go"
        @checkin="emit('checkin', $event)"
        @add-kr="emit('addKr', $event)"
      />
    </div>
  </div>
</template>
