<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  Calendar,
  CheckCircle2,
  Flame,
  Plus,
  Send,
  ShieldAlert,
  Smile,
  Trash2,
  TrendingUp,
  Users,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  GROUP,
  VERSION,
  formatBpsPercent,
  formatMoodScore,
  formatSchedule,
  formatShortDate,
  pluralize,
  slugify,
  type CheckinPrompt,
  type StandupEntry,
  type TeamDetailResponse,
} from '../addon'
import { errorMessage, type StandupsAPI } from '../api'
import BlockerActionModal from '../components/BlockerActionModal.vue'
import MoodIcon from '../components/MoodIcon.vue'
import SubmitCheckinModal from '../components/SubmitCheckinModal.vue'
import type { AssistantEvent, StandupsContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: StandupsAPI
  ctx: StandupsContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const emit = defineEmits<{ dismissCited: [] }>()

const detail = ref<TeamDetailResponse | null>(null)
const selectedDate = ref<string>('')
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const showCheckin = ref(false)
const blockerModalOpen = ref(false)
const blockerModalMode = ref<'escalate' | 'resolve'>('resolve')
const blockerModalEntry = ref<StandupEntry | null>(null)

const showNewPrompt = ref(false)
const promptTitle = ref('')
const promptCadence = ref<'daily' | 'weekly' | 'retro'>('daily')
const promptSaving = ref(false)
const promptError = ref<string | null>(null)

async function load(dateOverride?: string) {
  loading.value = true
  try {
    const res = await props.api.teamDetail(props.name, { date: dateOverride || selectedDate.value || undefined, days: 14 })
    detail.value = res
    if (!selectedDate.value) selectedDate.value = res.selectedDate
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }), () => load())
watch(() => props.cited, ev => {
  if (ev && ev.name === props.name) void load()
})

const dateOptions = computed(() =>
  (detail.value?.availableDates ?? []).map(d => ({
    value: d,
    label: d === detail.value?.todayDate ? `${formatShortDate(d)} (Today)` : formatShortDate(d),
  })),
)

const statCards = computed<ResourceStatCard[]>(() => {
  const m = detail.value?.metrics
  return [
    { id: 'members', label: 'Team Members', value: `${m?.memberCount ?? 0}`, detail: formatSchedule(detail.value?.team.spec?.scheduleDays), icon: Users },
    {
      id: 'today',
      label: "Today's Entries",
      value: `${m?.entriesToday ?? 0} / ${m?.expectedToday ?? 0}`,
      detail: detail.value?.todayDate ? formatShortDate(detail.value.todayDate) : 'Today',
      icon: CheckCircle2,
      tone: (m && m.expectedToday > 0 && m.entriesToday >= m.expectedToday) ? 'success' : 'default',
    },
    {
      id: 'part',
      label: '7d Participation',
      value: formatBpsPercent(m?.participationBps7d),
      detail: 'Scheduled days',
      icon: TrendingUp,
      tone: (m?.participationBps7d ?? 0) >= 8000 ? 'success' : 'default',
    },
    {
      id: 'blockers',
      label: 'Active Blockers',
      value: `${m?.openBlockerCount ?? 0}`,
      detail: `${m?.escalatedCount ?? 0} escalated`,
      icon: AlertTriangle,
      tone: (m?.escalatedCount ?? 0) > 0 ? 'danger' : ((m?.openBlockerCount ?? 0) > 0 ? 'warning' : 'success'),
    },
    {
      id: 'mood',
      label: 'Avg Mood (7d)',
      value: m?.avgMoodScoreBps ? `${formatMoodScore(m.avgMoodScoreBps)} / 5` : '—',
      detail: 'Sentiment score',
      icon: Smile,
    },
  ]
})

function openBlockerAction(mode: 'escalate' | 'resolve', entry: StandupEntry) {
  blockerModalMode.value = mode
  blockerModalEntry.value = entry
  blockerModalOpen.value = true
}

function initials(name: string): string {
  return name.split(/\s+/).filter(Boolean).slice(0, 2).map(p => p[0]?.toUpperCase() ?? '').join('') || '?'
}

async function createPrompt() {
  if (!detail.value) return
  promptError.value = null
  if (!promptTitle.value.trim()) {
    promptError.value = 'Title is required.'
    return
  }
  const slug = `${props.name}-${slugify(promptTitle.value) || 'prompt'}`
  promptSaving.value = true
  try {
    await props.api.createPrompt({
      apiVersion: `${GROUP}/${VERSION}`,
      kind: 'CheckinPrompt',
      metadata: { name: slug },
      spec: {
        teamRef: props.name,
        title: promptTitle.value.trim(),
        cadence: promptCadence.value,
        active: true,
        questions: [
          { id: 'yesterday', text: 'What did you finish?', required: true, kind: 'text' },
          { id: 'today', text: 'What is next?', required: true, kind: 'text' },
          { id: 'blockers', text: 'Any blockers?', required: false, kind: 'blocker' },
          { id: 'mood', text: 'How are you feeling?', required: true, kind: 'mood' },
        ],
      },
    })
    showNewPrompt.value = false
    promptTitle.value = ''
    toast('ok', 'Created check-in prompt.')
    await load()
  } catch (e) {
    promptError.value = errorMessage(e)
  } finally {
    promptSaving.value = false
  }
}

async function togglePrompt(prompt: CheckinPrompt) {
  const currentlyActive = prompt.spec?.active !== false
  try {
    await props.api.updatePrompt({
      ...prompt,
      spec: {
        ...prompt.spec,
        active: !currentlyActive,
      },
    })
    toast('ok', currentlyActive ? 'Prompt paused.' : 'Prompt resumed.')
    await load()
  } catch (e) {
    toast('error', `Failed to update prompt: ${errorMessage(e)}`)
  }
}

async function deletePrompt(prompt: CheckinPrompt) {
  const ok = await confirmDialog({
    title: `Delete prompt "${prompt.spec?.title || prompt.metadata.name}"?`,
    message: 'All check-in entries tied to this prompt will be permanently deleted by the reconciler.',
    confirmLabel: 'Delete Prompt',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deletePrompt(prompt.metadata.name, prompt.metadata.uid)
    toast('ok', 'Prompt deleted.')
    await load()
  } catch (e) {
    toast('error', `Failed to delete prompt: ${errorMessage(e)}`)
  }
}

async function deleteTeam() {
  if (!detail.value) return
  const ok = await confirmDialog({
    title: `Delete team "${detail.value.team.spec?.displayName || props.name}"?`,
    message: 'All standup entries belonging to this team will be permanently removed from Postgres.',
    confirmLabel: 'Delete Team',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteTeam(props.name, detail.value.team.metadata.uid)
    toast('ok', 'Team deleted.')
    props.go(routePath({ page: 'standups' }))
  } catch (e) {
    toast('error', `Failed to delete team: ${errorMessage(e)}`)
  }
}

const cadenceOptions = [
  { value: 'daily', label: 'Daily' },
  { value: 'weekly', label: 'Weekly' },
  { value: 'retro', label: 'Retro' },
] as const
</script>

<template>
  <ResourcePage
    :title="detail?.team.spec?.displayName || name"
    :subtitle="detail ? `${pluralize(detail.metrics.memberCount, 'member')} · ${formatSchedule(detail.team.spec?.scheduleDays)} · ${detail.team.spec?.timezone || 'UTC'}` : 'Team standup board'"
    kind="StandupTeam"
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="() => load()"
  >
    <template #actions>
      <div class="su-header-actions">
        <button class="k-btn k-btn--ghost" type="button" @click="showNewPrompt = true">
          <Plus :size="14" aria-hidden="true" /> New Prompt
        </button>
        <button class="k-btn k-btn--danger" type="button" :disabled="!detail" @click="deleteTeam">
          <Trash2 :size="14" aria-hidden="true" /> Delete Team
        </button>
        <button class="k-btn k-btn--primary" type="button" :disabled="!detail" @click="showCheckin = true">
          <Send :size="14" aria-hidden="true" /> Submit Check-in
        </button>
      </div>
    </template>

    <div class="su-sections">
      <ResourceBackLink
        :href="href(routePath({ page: 'standups' })) ?? '#'"
        @back="ev => go(routePath({ page: 'standups' }), ev)"
      >
        Back to Standups
      </ResourceBackLink>

      <InlineNotification
        v-if="cited && cited.name === name"
        tone="info"
        message="Opened from assistant citation."
        dismissible
        @dismiss="emit('dismissCited')"
      />

      <ResourceStatCards v-if="detail" :cards="statCards" aria-label="Team standup metrics" />

      <ResourceSectionCard
        v-if="detail"
        title="Daily Standup Board"
        :description="`Check-ins recorded for ${formatShortDate(selectedDate || detail.todayDate)}.`"
      >
        <template #actions>
          <div class="su-inline-bar">
            <Calendar :size="14" aria-hidden="true" style="color: var(--color-text-muted, #60637b);" />
            <div style="min-width: 185px;">
              <FormSelect
                v-model="selectedDate"
                :options="dateOptions"
                size="sm"
                aria-label="Check-in date"
                @update:model-value="val => load(val)"
              />
            </div>
          </div>
        </template>

        <div v-if="detail.entries.length === 0" class="su-empty">
          No check-ins recorded for {{ formatShortDate(selectedDate) }}.
        </div>
        <div v-else class="su-feed-list">
          <article
            v-for="entry in detail.entries"
            :key="entry.id"
            class="su-checkin-card"
            :class="{
              'su-checkin-card--escalated': entry.blockerStatus === 'escalated',
              'su-checkin-card--blocked': entry.blockerStatus === 'open',
            }"
          >
            <div class="su-checkin-card__head">
              <div class="su-author">
                <span class="su-avatar" aria-hidden="true">{{ initials(entry.authorName) }}</span>
                <div class="su-author__meta">
                  <span class="su-author__name">{{ entry.authorName }}</span>
                  <span class="su-author__sub">{{ entry.authorEmail }} · {{ entry.promptName }} · {{ formatShortDate(entry.updatedAt) }}</span>
                </div>
              </div>
              <MoodIcon :mood="entry.mood" show-label />
            </div>

            <div class="su-checkin-body">
              <div v-if="entry.yesterday" class="su-checkin-row">
                <span class="su-checkin-label">Yesterday</span>
                <span>{{ entry.yesterday }}</span>
              </div>
              <div v-if="entry.today" class="su-checkin-row">
                <span class="su-checkin-label">Today</span>
                <span>{{ entry.today }}</span>
              </div>
              <div
                v-if="entry.hasBlocker"
                class="su-blocker-banner"
                :class="{ 'su-blocker-banner--resolved': entry.blockerStatus === 'resolved' }"
              >
                <div style="min-width: 0;">
                  <strong style="margin-right: 6px; text-transform: uppercase; font-size: 11px;">{{ entry.blockerStatus }}</strong>
                  <span>{{ entry.blockerText }}</span>
                  <div v-if="entry.blockerOwner" style="font-size: 11.5px; color: var(--color-text-muted, #60637b); margin-top: 2px;">
                    Owner: {{ entry.blockerOwner }}
                  </div>
                  <div v-if="entry.blockerResolution" style="font-size: 11.5px; color: var(--color-text-muted, #60637b); margin-top: 2px;">
                    Resolution: {{ entry.blockerResolution }}
                  </div>
                </div>
                <div v-if="entry.blockerStatus !== 'resolved'" class="su-btn-row">
                  <button
                    v-if="entry.blockerStatus === 'open'"
                    class="k-btn k-btn--ghost"
                    type="button"
                    @click="openBlockerAction('escalate', entry)"
                  >
                    <ShieldAlert :size="13" aria-hidden="true" /> Escalate
                  </button>
                  <button
                    class="k-btn k-btn--primary"
                    type="button"
                    @click="openBlockerAction('resolve', entry)"
                  >
                    <CheckCircle2 :size="13" aria-hidden="true" /> Resolve
                  </button>
                </div>
                <StatusBadge v-else status="resolved" tone="success" />
              </div>
            </div>
          </article>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard
        v-if="detail"
        title="Member Streaks & Participation"
        description="Consecutive scheduled check-in streaks and exact basis-point participation rates."
      >
        <div v-if="detail.members.length === 0" class="su-empty">No members configured on this team.</div>
        <div v-else class="su-table-wrap">
          <table class="k-table">
            <colgroup>
              <col style="width: 30%;" />
              <col style="width: 14%;" />
              <col style="width: 12%;" />
              <col class="su-num" style="width: 11%;" />
              <col class="su-num" style="width: 11%;" />
              <col class="su-num" style="width: 11%;" />
              <col style="width: 11%;" />
            </colgroup>
            <thead>
              <tr>
                <th>Member</th>
                <th>Today</th>
                <th>Streak</th>
                <th class="su-num">7d Rate</th>
                <th class="su-num">30d Rate</th>
                <th class="su-num">Avg Mood</th>
                <th class="su-num">Blockers</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="m in detail.members" :key="m.email">
                <td>
                  <span class="su-cell-title">{{ m.name }}</span>
                  <span class="su-cell-sub">{{ m.role || m.email }}</span>
                </td>
                <td>
                  <StatusBadge :status="m.submittedToday ? 'Done' : 'Pending'" :tone="m.submittedToday ? 'success' : 'muted'" />
                </td>
                <td>
                  <span class="su-streak-pill" :class="{ 'su-streak-pill--hot': m.streakDays >= 5 }">
                    <Flame :size="12" aria-hidden="true" />
                    {{ pluralize(m.streakDays, 'day') }}
                  </span>
                </td>
                <td class="su-num">{{ formatBpsPercent(m.participationBps7d) }}</td>
                <td class="su-num">{{ formatBpsPercent(m.participationBps30d) }}</td>
                <td class="su-num">{{ formatMoodScore(m.avgMoodScoreBps) }}</td>
                <td class="su-num">{{ m.openBlockers }}</td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard
        v-if="detail"
        title="Check-in Prompts"
        description="Structured question templates attached to this team."
      >
        <div v-if="detail.prompts.length === 0" class="su-empty">No prompts configured yet.</div>
        <div v-else class="su-prompt-list">
          <div v-for="p in detail.prompts" :key="p.metadata.name" class="su-prompt-item">
            <div style="min-width: 0;">
              <div style="display: flex; align-items: center; gap: 8px; flex-wrap: wrap;">
                <span class="su-cell-title">{{ p.spec?.title || p.metadata.name }}</span>
                <StatusBadge :status="p.spec?.cadence || 'daily'" tone="muted" />
                <StatusBadge :status="p.spec?.active === false ? 'Paused' : 'Active'" :tone="p.spec?.active === false ? 'warning' : 'success'" />
              </div>
              <span class="su-cell-sub" style="margin-top: 4px;">
                {{ pluralize(p.status?.entryCount ?? 0, 'entry', 'entries') }}
                <template v-if="p.status?.lastEntryDate"> · Last: {{ formatShortDate(p.status.lastEntryDate) }}</template>
                · {{ pluralize(p.spec?.questions?.length ?? 0, 'question') }}
              </span>
            </div>
            <div class="su-btn-row">
              <button class="k-btn k-btn--ghost" type="button" @click="togglePrompt(p)">
                {{ p.spec?.active === false ? 'Resume' : 'Pause' }}
              </button>
              <button class="k-btn k-btn--danger" type="button" @click="deletePrompt(p)">
                <Trash2 :size="13" aria-hidden="true" /> Delete
              </button>
            </div>
          </div>
        </div>
      </ResourceSectionCard>
    </div>

    <SubmitCheckinModal
      v-if="detail"
      v-model:open="showCheckin"
      :api="api"
      :teams="[detail.team]"
      :prompts="detail.prompts"
      :default-team="name"
      :default-date="selectedDate"
      @submitted="() => { toast('ok', 'Check-in submitted.'); load() }"
    />

    <BlockerActionModal
      v-model:open="blockerModalOpen"
      :mode="blockerModalMode"
      :entry="blockerModalEntry"
      :api="api"
      @done="() => { toast('ok', blockerModalMode === 'escalate' ? 'Blocker escalated.' : 'Blocker resolved.'); load() }"
    />

    <ModalDialog
      v-model:open="showNewPrompt"
      title="New Check-in Prompt"
      :description="`Attach a new question template to ${detail?.team.spec?.displayName || name}.`"
      size="sm"
      :busy="promptSaving"
    >
      <form id="su-new-prompt-form" class="su-form" @submit.prevent="createPrompt">
        <div class="su-field">
          <label class="su-field-label" for="su-pr-title">Title</label>
          <input id="su-pr-title" v-model="promptTitle" class="k-input" placeholder="Weekly Sprint Retro" required />
        </div>
        <div class="su-field">
          <label class="su-field-label" for="su-pr-cadence">Cadence</label>
          <FormSelect id="su-pr-cadence" v-model="promptCadence" :options="cadenceOptions" />
        </div>
        <p v-if="promptError" class="su-field-error" role="alert">{{ promptError }}</p>
      </form>
      <template #footer>
        <button class="k-btn k-btn--ghost" type="button" :disabled="promptSaving" @click="showNewPrompt = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" form="su-new-prompt-form" :disabled="promptSaving">
          {{ promptSaving ? 'Creating…' : 'Create Prompt' }}
        </button>
      </template>
    </ModalDialog>
  </ResourcePage>
</template>
