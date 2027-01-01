<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Check, CheckCircle2, Copy, Download, ShieldAlert } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  formatAgeHours,
  formatBpsPercent,
  formatMoodScore,
  formatShortDate,
  offsetISODate,
  type BlockerSummary,
  type DigestResponse,
  type StandupEntry,
  type StandupTeam,
} from '../addon'
import { errorMessage, type StandupsAPI } from '../api'
import BlockerActionModal from '../components/BlockerActionModal.vue'
import type { StandupsContext } from '../context'
import { routePath } from '../routes'

const props = defineProps<{
  api: StandupsAPI
  ctx: StandupsContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const statusFilter = ref<'active' | 'open' | 'escalated' | 'resolved' | 'all'>('active')
const teamFilter = ref('')
const teams = ref<StandupTeam[]>([])
const summary = ref<BlockerSummary>({ openCount: 0, escalatedCount: 0, resolvedCount: 0, items: [] })

const digestFrom = ref(offsetISODate(-6))
const digestTo = ref(offsetISODate(0))
const digest = ref<DigestResponse | null>(null)
const copied = ref(false)
const exporting = ref(false)

const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const modalOpen = ref(false)
const modalMode = ref<'escalate' | 'resolve'>('resolve')
const modalEntry = ref<StandupEntry | null>(null)

async function load() {
  loading.value = true
  try {
    const [tList, bl, dg] = await Promise.all([
      props.api.listTeams(),
      props.api.blockers({ status: statusFilter.value, team: teamFilter.value || undefined }),
      props.api.digest({ from: digestFrom.value, to: digestTo.value, team: teamFilter.value || undefined }),
    ])
    teams.value = tList
    summary.value = bl
    digest.value = dg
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

const teamOptions = computed(() => [
  { value: '', label: 'All teams' },
  ...teams.value.map(t => ({ value: t.metadata.name, label: t.spec?.displayName || t.metadata.name })),
])

const statusTabs = computed(() => [
  { id: 'active' as const, label: 'All Active', count: summary.value.openCount + summary.value.escalatedCount },
  { id: 'open' as const, label: 'Open', count: summary.value.openCount },
  { id: 'escalated' as const, label: 'Escalated', count: summary.value.escalatedCount },
  { id: 'resolved' as const, label: 'Resolved', count: summary.value.resolvedCount },
])

function setStatus(next: 'active' | 'open' | 'escalated' | 'resolved' | 'all') {
  statusFilter.value = next
  void load()
}

function openAction(mode: 'escalate' | 'resolve', entry: StandupEntry) {
  modalMode.value = mode
  modalEntry.value = entry
  modalOpen.value = true
}

function teamDisplay(teamName: string): string {
  return teams.value.find(t => t.metadata.name === teamName)?.spec?.displayName || teamName
}

async function copyMarkdown() {
  if (!digest.value?.markdown) return
  try {
    await navigator.clipboard.writeText(digest.value.markdown)
    copied.value = true
    toast('ok', 'Copied Markdown digest.')
    setTimeout(() => { copied.value = false }, 1800)
  } catch {
    toast('error', 'Clipboard permission denied.')
  }
}

async function exportCSV() {
  exporting.value = true
  try {
    const csv = await props.api.exportCSV({ from: digestFrom.value, to: digestTo.value, team: teamFilter.value || undefined })
    const blob = new Blob([csv], { type: 'text/csv;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `standups-${digestFrom.value}-to-${digestTo.value}.csv`
    a.click()
    URL.revokeObjectURL(url)
    toast('ok', 'Exported CSV digest.')
  } catch (e) {
    toast('error', `CSV export failed: ${errorMessage(e)}`)
  } finally {
    exporting.value = false
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Blockers & Digest"
    subtitle="Track blocker age, escalation ownership, resolution time, and export Markdown or CSV standup digests."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <div class="su-header-actions">
        <div style="min-width: 170px;">
          <FormSelect
            v-model="teamFilter"
            :options="teamOptions"
            size="sm"
            aria-label="Filter by team"
            @update:model-value="() => load()"
          />
        </div>
        <button class="k-btn k-btn--ghost" type="button" :disabled="exporting" @click="exportCSV">
          <Download :size="14" aria-hidden="true" /> Export CSV
        </button>
      </div>
    </template>

    <div class="su-sections">
      <ResourceSectionCard
        title="Blocker Radar"
        description="Escalated and open blockers ordered by severity and age."
      >
        <template #actions>
          <div class="su-filter-tabs" role="tablist" aria-label="Blocker status filter">
            <button
              v-for="tab in statusTabs"
              :key="tab.id"
              type="button"
              role="tab"
              class="su-filter-tab"
              :class="{ 'is-active': statusFilter === tab.id }"
              :aria-selected="statusFilter === tab.id"
              @click="setStatus(tab.id)"
            >
              <span>{{ tab.label }}</span>
              <span class="su-filter-count">{{ tab.count }}</span>
            </button>
          </div>
        </template>

        <div v-if="summary.items.length === 0" class="su-empty">
          No blockers match the current filter.
        </div>
        <div v-else class="su-table-wrap">
          <table class="k-table">
            <colgroup>
              <col style="width: 30%;" />
              <col style="width: 15%;" />
              <col style="width: 11%;" />
              <col style="width: 14%;" />
              <col class="su-num" style="width: 8%;" />
              <col style="width: 228px;" />
            </colgroup>
            <thead>
              <tr>
                <th>Blocker</th>
                <th>Team / Author</th>
                <th>Status</th>
                <th>Owner</th>
                <th class="su-num">Age</th>
                <th class="su-actions-col">Actions</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="bl in summary.items" :key="bl.id">
                <td>
                  <span class="su-cell-title" :title="bl.blockerText">{{ bl.blockerText }}</span>
                  <span class="su-cell-sub">
                    {{ formatShortDate(bl.entryDate) }}
                    <template v-if="bl.blockerResolution"> · {{ bl.blockerResolution }}</template>
                  </span>
                </td>
                <td>
                  <a
                    class="su-link su-cell-title"
                    :href="href(routePath({ page: 'team', name: bl.teamName }))"
                    @click="go(routePath({ page: 'team', name: bl.teamName }), $event)"
                  >{{ teamDisplay(bl.teamName) }}</a>
                  <span class="su-cell-sub">{{ bl.authorName }}</span>
                </td>
                <td>
                  <StatusBadge
                    :status="bl.blockerStatus"
                    :tone="bl.blockerStatus === 'escalated' ? 'danger' : (bl.blockerStatus === 'open' ? 'warning' : 'success')"
                  />
                </td>
                <td>
                  <span class="su-cell-sub" style="color: var(--color-text-secondary, #565975);">
                    {{ bl.blockerOwner || 'Unassigned' }}
                  </span>
                </td>
                <td class="su-num">
                  {{ formatAgeHours(bl.blockerStatus === 'resolved' ? bl.resolutionHours : bl.ageHours) }}
                </td>
                <td class="su-actions-col">
                  <div v-if="bl.blockerStatus !== 'resolved'" class="su-btn-row" style="justify-content: flex-end;">
                    <button
                      v-if="bl.blockerStatus === 'open'"
                      class="k-btn k-btn--ghost"
                      type="button"
                      @click="openAction('escalate', bl)"
                    >
                      <ShieldAlert :size="13" aria-hidden="true" /> Escalate
                    </button>
                    <button
                      class="k-btn k-btn--primary"
                      type="button"
                      @click="openAction('resolve', bl)"
                    >
                      <CheckCircle2 :size="13" aria-hidden="true" /> Resolve
                    </button>
                  </div>
                  <span v-else class="su-cell-sub">Closed</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </ResourceSectionCard>

      <ResourceSectionCard
        title="Markdown Digest"
        description="Ready to paste into Slack, docs, or weekly engineering reviews."
      >
        <template #actions>
          <div class="su-inline-bar">
            <input v-model="digestFrom" class="k-input" type="date" style="width: 145px;" aria-label="Digest start date" @change="load" />
            <span style="font-size: 12px; color: var(--color-text-muted, #60637b);">to</span>
            <input v-model="digestTo" class="k-input" type="date" style="width: 145px;" aria-label="Digest end date" @change="load" />
            <button class="k-btn k-btn--ghost" type="button" @click="copyMarkdown">
              <Check v-if="copied" :size="14" aria-hidden="true" />
              <Copy v-else :size="14" aria-hidden="true" />
              {{ copied ? 'Copied' : 'Copy Markdown' }}
            </button>
          </div>
        </template>

        <div v-if="digest" style="display: flex; gap: 16px; margin-bottom: 10px; font-size: 12.5px; color: var(--color-text-secondary, #565975); flex-wrap: wrap;">
          <span><strong>{{ digest.entryCount }}</strong> check-ins</span>
          <span><strong>{{ digest.openBlockerCount }}</strong> active blockers</span>
          <span>Avg mood: <strong>{{ formatMoodScore(digest.avgMoodScoreBps) }} / 5</strong></span>
          <span v-if="digest.teams.length === 1">
            Participation: <strong>{{ formatBpsPercent(digest.teams[0].participationBps) }}</strong>
          </span>
        </div>

        <pre class="su-digest-pre">{{ digest?.markdown || 'No digest generated yet.' }}</pre>
      </ResourceSectionCard>
    </div>

    <BlockerActionModal
      v-model:open="modalOpen"
      :mode="modalMode"
      :entry="modalEntry"
      :api="api"
      @done="() => { toast('ok', modalMode === 'escalate' ? 'Blocker escalated.' : 'Blocker resolved.'); load() }"
    />
  </ResourcePage>
</template>
