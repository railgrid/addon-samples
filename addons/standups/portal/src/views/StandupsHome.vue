<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  Flame,
  MessageSquare,
  Plus,
  Send,
  ShieldAlert,
  Smile,
  Sparkles,
  TrendingUp,
  Users,
} from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  formatAgeHours,
  formatBpsPercent,
  formatMoodScore,
  formatSchedule,
  formatShortDate,
  offsetISODate,
  pluralize,
  type CheckinPrompt,
  type OverviewResponse,
  type StandupEntry,
  type StandupTeam,
} from '../addon'
import { errorMessage, type StandupsAPI } from '../api'
import BlockerActionModal from '../components/BlockerActionModal.vue'
import MoodIcon from '../components/MoodIcon.vue'
import NewTeamModal from '../components/NewTeamModal.vue'
import SubmitCheckinModal from '../components/SubmitCheckinModal.vue'
import { canAskAssistant, type StandupsContext } from '../context'
import { seedDemoWorkspace } from '../demo'
import { routePath } from '../routes'

const props = defineProps<{
  api: StandupsAPI
  ctx: StandupsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const overview = ref<OverviewResponse | null>(null)
const teams = ref<StandupTeam[]>([])
const prompts = ref<CheckinPrompt[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const seeding = ref(false)
const exporting = ref(false)

const showNewTeam = ref(false)
const showCheckin = ref(false)
const checkinTeam = ref<string | undefined>(undefined)

const blockerModalOpen = ref(false)
const blockerModalMode = ref<'escalate' | 'resolve'>('resolve')
const blockerModalEntry = ref<StandupEntry | null>(null)

async function load() {
  loading.value = true
  try {
    const [ov, teamList, promptList] = await Promise.all([
      props.api.overview(),
      props.api.listTeams(),
      props.api.listPrompts(),
    ])
    overview.value = ov
    teams.value = teamList
    prompts.value = promptList
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }), load)

const statCards = computed<ResourceStatCard[]>(() => {
  const k = overview.value?.kpis
  const activeBlockers = k?.activeBlockers ?? 0
  return [
    {
      id: 'teams',
      label: 'Active Teams',
      value: k ? `${k.activeTeams}` : '0',
      detail: pluralize(k?.totalMembers ?? 0, 'member'),
      icon: Users,
    },
    {
      id: 'today',
      label: "Today's Check-ins",
      value: k ? `${k.entriesToday} / ${k.expectedToday}` : '0 / 0',
      detail: overview.value?.date ? formatShortDate(overview.value.date) : 'Today',
      icon: CheckCircle2,
      tone: (k && k.expectedToday > 0 && k.entriesToday >= k.expectedToday) ? 'success' : 'default',
    },
    {
      id: 'participation',
      label: '7d Participation',
      value: formatBpsPercent(k?.participationBps7d),
      detail: 'Scheduled days',
      icon: TrendingUp,
      tone: (k?.participationBps7d ?? 0) >= 8000 ? 'success' : ((k?.participationBps7d ?? 0) >= 5000 ? 'warning' : 'default'),
    },
    {
      id: 'blockers',
      label: 'Active Blockers',
      value: `${activeBlockers}`,
      detail: `${k?.escalatedBlockers ?? 0} escalated · ${k?.resolvedBlockers ?? 0} resolved`,
      icon: AlertTriangle,
      tone: (k?.escalatedBlockers ?? 0) > 0 ? 'danger' : (activeBlockers > 0 ? 'warning' : 'success'),
    },
    {
      id: 'mood',
      label: 'Avg Mood (7d)',
      value: k?.avgMoodScoreBps ? `${formatMoodScore(k.avgMoodScoreBps)} / 5` : '—',
      detail: 'Team sentiment',
      icon: Smile,
    },
  ]
})

function openCheckin(teamName?: string) {
  checkinTeam.value = teamName
  showCheckin.value = true
}

function openBlockerAction(mode: 'escalate' | 'resolve', entry: StandupEntry) {
  blockerModalMode.value = mode
  blockerModalEntry.value = entry
  blockerModalOpen.value = true
}

function initials(name: string): string {
  return name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map(part => part[0]?.toUpperCase() ?? '')
    .join('') || '?'
}

function teamDisplay(teamName: string): string {
  return overview.value?.teams.find(t => t.name === teamName)?.displayName || teamName
}

function progressTone(bps: number): string {
  if (bps >= 8000) return 'su-progress-fill--success'
  if (bps >= 5000) return ''
  return 'su-progress-fill--warning'
}

async function seedDemo() {
  seeding.value = true
  try {
    await seedDemoWorkspace(props.api)
    toast('ok', 'Seeded demo teams, prompts, check-ins, and blocker radar entries.')
    await load()
  } catch (e) {
    toast('error', `Failed to seed demo data: ${errorMessage(e)}`)
  } finally {
    seeding.value = false
  }
}

async function exportCSV() {
  exporting.value = true
  try {
    const csv = await props.api.exportCSV({ from: offsetISODate(-29), to: offsetISODate(0) })
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `standups-${offsetISODate(-29)}-to-${offsetISODate(0)}.csv`
    a.click()
    URL.revokeObjectURL(url)
    toast('ok', 'Exported 30-day standups CSV.')
  } catch (e) {
    toast('error', `Export failed: ${errorMessage(e)}`)
  } finally {
    exporting.value = false
  }
}

const showAsk = computed(() => canAskAssistant(props.ctx))
function askAssistant() {
  props.ctx.askAssistant?.('Summarize today’s standup check-ins, participation rate, mood trends, and any escalated blockers across all teams.')
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Standups"
    subtitle="Async team check-ins, streaks, sentiment, and active blocker radar across the workspace."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <div class="su-header-actions">
        <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="askAssistant">
          <MessageSquare :size="14" aria-hidden="true" /> Ask Assistant
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="exporting" @click="exportCSV">
          <Download :size="14" aria-hidden="true" /> Export CSV
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemo">
          <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? 'Seeding…' : 'Seed Demo' }}
        </button>
        <button class="k-btn k-btn--ghost" type="button" :disabled="teams.length === 0" @click="openCheckin()">
          <Send :size="14" aria-hidden="true" /> Submit Check-in
        </button>
        <button class="k-btn k-btn--primary" type="button" @click="showNewTeam = true">
          <Plus :size="14" aria-hidden="true" /> New Team
        </button>
      </div>
    </template>

    <div class="su-sections">
      <ResourceStatCards :cards="statCards" aria-label="Standup overview metrics" />

      <InlineNotification
        v-if="loaded && !error && (overview?.teams.length ?? 0) === 0"
        tone="info"
        message="No standup teams yet. Create a team or click Seed Demo to populate realistic check-ins, streaks, and blockers."
      />

      <ResourceSectionCard
        v-if="overview && overview.teams.length > 0"
        title="Teams"
        description="Click any team to inspect member streaks, daily updates, and prompt templates."
      >
        <div class="su-teams-grid">
          <a
            v-for="t in overview.teams"
            :key="t.name"
            class="su-team-card"
            :href="href(routePath({ page: 'team', name: t.name }))"
            @click="go(routePath({ page: 'team', name: t.name }), $event)"
          >
            <div class="su-team-card__head">
              <div style="min-width: 0;">
                <h3 class="su-team-card__title">{{ t.displayName }}</h3>
                <p class="su-team-card__sub">
                  {{ pluralize(t.memberCount, 'member') }} · {{ formatSchedule(t.scheduleDays) }} · {{ t.timezone }}
                </p>
              </div>
              <StatusBadge
                :status="t.escalatedCount > 0 ? `${t.escalatedCount} escalated` : (t.openBlockerCount > 0 ? `${t.openBlockerCount} blocked` : (t.active ? 'Active' : 'Paused'))"
                :tone="t.escalatedCount > 0 ? 'danger' : (t.openBlockerCount > 0 ? 'warning' : (t.active ? 'success' : 'muted'))"
              />
            </div>

            <div>
              <div style="display: flex; justify-content: space-between; font-size: 11.5px; margin-bottom: 4px; color: var(--color-text-muted, #60637b);">
                <span>7d participation</span>
                <strong style="color: var(--color-text-primary, #14152a);">{{ formatBpsPercent(t.participationBps7d) }}</strong>
              </div>
              <div class="su-progress-track">
                <div
                  class="su-progress-fill"
                  :class="progressTone(t.participationBps7d)"
                  :style="{ width: `${Math.min(100, Math.round((t.participationBps7d || 0) / 100))}%` }"
                />
              </div>
            </div>

            <div class="su-team-card__metrics">
              <div class="su-metric">
                <span class="su-metric__label">Today</span>
                <span class="su-metric__value">{{ t.entriesToday }} / {{ t.expectedToday }}</span>
              </div>
              <div class="su-metric">
                <span class="su-metric__label">Avg Mood</span>
                <span class="su-metric__value">{{ formatMoodScore(t.avgMoodScoreBps) }}</span>
              </div>
              <div class="su-metric">
                <span class="su-metric__label">Top Streak</span>
                <span class="su-metric__value">
                  <Flame :size="13" aria-hidden="true" style="color: var(--color-warning, #9a6700);" />
                  {{ t.topStreakDays }}d
                </span>
              </div>
            </div>
          </a>
        </div>
      </ResourceSectionCard>

      <div v-if="overview && (overview.todayFeed.length > 0 || overview.activeBlockers.length > 0)" class="su-two-col">
        <ResourceSectionCard
          title="Recent Check-ins"
          description="Latest async updates submitted across teams."
        >
          <div v-if="overview.todayFeed.length === 0" class="su-empty">No check-ins recorded yet.</div>
          <div v-else class="su-feed-list">
            <article
              v-for="entry in overview.todayFeed"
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
                    <span class="su-author__sub">
                      <a
                        class="su-link"
                        :href="href(routePath({ page: 'team', name: entry.teamName }))"
                        @click="go(routePath({ page: 'team', name: entry.teamName }), $event)"
                      >{{ teamDisplay(entry.teamName) }}</a>
                      · {{ formatShortDate(entry.entryDate) }}
                    </span>
                  </div>
                </div>
                <MoodIcon :mood="entry.mood" />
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
                  </div>
                  <StatusBadge
                    :status="entry.blockerStatus"
                    :tone="entry.blockerStatus === 'escalated' ? 'danger' : (entry.blockerStatus === 'open' ? 'warning' : 'success')"
                  />
                </div>
              </div>
            </article>
          </div>
        </ResourceSectionCard>

        <ResourceSectionCard
          title="Active Blocker Radar"
          description="Open and escalated blockers needing attention."
        >
          <template #actions>
            <a
              class="k-btn k-btn--ghost"
              :href="href(routePath({ page: 'blockers' }))"
              @click="go(routePath({ page: 'blockers' }), $event)"
            >
              View All Blockers
            </a>
          </template>
          <div v-if="overview.activeBlockers.length === 0" class="su-empty">
            No active blockers across the workspace.
          </div>
          <div v-else class="su-feed-list">
            <article
              v-for="bl in overview.activeBlockers"
              :key="bl.id"
              class="su-checkin-card"
              :class="bl.blockerStatus === 'escalated' ? 'su-checkin-card--escalated' : 'su-checkin-card--blocked'"
            >
              <div class="su-checkin-card__head">
                <div style="min-width: 0;">
                  <span class="su-cell-title">{{ bl.authorName }} · {{ teamDisplay(bl.teamName) }}</span>
                  <span class="su-cell-sub">
                    Age {{ formatAgeHours(bl.ageHours) }}
                    <template v-if="bl.blockerOwner"> · Owner: {{ bl.blockerOwner }}</template>
                  </span>
                </div>
                <StatusBadge
                  :status="bl.blockerStatus"
                  :tone="bl.blockerStatus === 'escalated' ? 'danger' : 'warning'"
                />
              </div>
              <p style="margin: 0; font-size: 13px; color: var(--color-text-primary, #14152a);">{{ bl.blockerText }}</p>
              <div class="su-btn-row" style="justify-content: flex-end;">
                <button
                  v-if="bl.blockerStatus === 'open'"
                  class="k-btn k-btn--ghost"
                  type="button"
                  @click="openBlockerAction('escalate', bl)"
                >
                  <ShieldAlert :size="13" aria-hidden="true" /> Escalate
                </button>
                <button
                  class="k-btn k-btn--primary"
                  type="button"
                  @click="openBlockerAction('resolve', bl)"
                >
                  <CheckCircle2 :size="13" aria-hidden="true" /> Resolve
                </button>
              </div>
            </article>
          </div>
        </ResourceSectionCard>
      </div>
    </div>

    <NewTeamModal
      v-model:open="showNewTeam"
      :api="api"
      @created="(teamName) => { toast('ok', `Created team ${teamName}.`); load() }"
    />
    <SubmitCheckinModal
      v-model:open="showCheckin"
      :api="api"
      :teams="teams"
      :prompts="prompts"
      :default-team="checkinTeam"
      @submitted="() => { toast('ok', 'Check-in submitted.'); load() }"
    />
    <BlockerActionModal
      v-model:open="blockerModalOpen"
      :mode="blockerModalMode"
      :entry="blockerModalEntry"
      :api="api"
      @done="() => { toast('ok', blockerModalMode === 'escalate' ? 'Blocker escalated.' : 'Blocker resolved.'); load() }"
    />
  </ResourcePage>
</template>
