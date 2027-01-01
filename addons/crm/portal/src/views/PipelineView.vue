<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceStatCards, { type ResourceStatCard } from '@portal/portalkit/ResourceStatCards.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection, useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  ArrowRight,
  BarChart3,
  Clock,
  DollarSign,
  Download,
  Kanban,
  MessageSquare,
  Plus,
  Search,
  Sparkles,
  Table2,
  Target,
  TrendingUp,
  Trophy,
} from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  formatMoney,
  HIGH_VALUE_CENTS,
  isClosingThisMonth,
  isRottenDeal,
  nextStage,
  STAGE_LABELS,
  STAGE_OPTIONS,
  stageTone,
  type Account,
  type Contact,
  type DealCard,
  type DealStage,
  type IntegrationsResponse,
  type PipelineSummary,
} from '../addon'
import { errorMessage, type AdvanceStageInput, type CrmAPI } from '../api'
import { canAskAssistant, type CrmContext } from '../context'
import { seedDemoWorkspace } from '../demo'
import { downloadCsv } from '../lib/csv'
import { toggleSelectAll, toggleSelection } from '../lib/healthRisk'
import { companionClient, type CompanionAvailability } from '../lib/railgridIntegrations'
import { routePath } from '../routes'
import DealCreateModal from './DealCreateModal.vue'
import DealStrategistDrawer from './DealStrategistDrawer.vue'
import PipelineCharts from './PipelineCharts.vue'
import StageTransitionModal from './StageTransitionModal.vue'

type QuickFilter = 'all' | 'closing-month' | 'at-risk' | 'high-value'

const props = defineProps<{
  api: CrmAPI
  ctx: CrmContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const emit = defineEmits<{ 'open-quick-jump': [] }>()

const { items: accounts } = useWatchedCollection<Account>(() => ({ fetch: props.ctx.fetch, target: props.api.watchAccounts() }))
const { items: contacts } = useWatchedCollection<Contact>(() => ({ fetch: props.ctx.fetch, target: props.api.watchContacts() }))

const summary = ref<PipelineSummary | null>(null)
const integrations = ref<IntegrationsResponse | null>(null)
const companions = ref<CompanionAvailability>({ scheduler: false, onboarding: false, helpdesk: false })
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const viewMode = ref<'board' | 'table'>('board')
const showCharts = ref(true)
const searchQuery = ref('')

const FILTER_STORAGE_KEY = computed(() => `crm:pipeline-filter:${props.ctx.cluster}`)
const VALID_QUICK_FILTERS: readonly QuickFilter[] = ['all', 'closing-month', 'at-risk', 'high-value']

function readSavedFilter(): QuickFilter {
  try {
    const raw = window.localStorage?.getItem(FILTER_STORAGE_KEY.value)
    if (raw && (VALID_QUICK_FILTERS as readonly string[]).includes(raw)) return raw as QuickFilter
  } catch {
    // Ignore storage access errors inside sandboxed iframes.
  }
  return 'all'
}

const quickFilter = ref<QuickFilter>(readSavedFilter())
watch(quickFilter, next => {
  try {
    window.localStorage?.setItem(FILTER_STORAGE_KEY.value, next)
  } catch {
    // Non-fatal.
  }
})

// Bulk selection state for Table mode
const selectedDealNames = ref<string[]>([])
const bulkTargetStage = ref<DealStage>('qualified')
const bulkLossReason = ref('')
const bulkBusy = ref(false)
const bulkStageOptions = STAGE_OPTIONS.map(o => ({ value: o.value, label: o.label }))

const seeding = ref(false)
const showCreate = ref(false)
const drawerOpen = ref(false)

const transitionDeal = ref<DealCard | null>(null)
const transitionTarget = ref<DealStage>('qualified')

// Drag-and-drop state
const draggingDeal = ref<DealCard | null>(null)
const dragOverStage = ref<DealStage | null>(null)

async function load() {
  loading.value = true
  try {
    summary.value = await props.api.pipeline()
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

async function loadIntegrations() {
  try {
    integrations.value = await props.api.integrations()
  } catch {
    integrations.value = null
  }
  try {
    companions.value = await companionClient(props.ctx).probeAvailability()
  } catch {
    companions.value = { scheduler: false, onboarding: false, helpdesk: false }
  }
}

void load()
void loadIntegrations()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchDeals(), props.api.watchAccounts()] }), load)

const rottenTotal = computed(() => {
  if (typeof summary.value?.rottenDealCount === 'number') return summary.value.rottenDealCount
  return (summary.value?.stages ?? []).reduce((acc, st) => acc + st.deals.filter(d => isRottenDeal(d)).length, 0)
})

const kpiCards = computed<ResourceStatCard[]>(() => {
  const s = summary.value
  const staleNote = rottenTotal.value > 0 ? ` · ${rottenTotal.value} stale` : ''
  return [
    {
      id: 'open-pipeline',
      label: 'Open Pipeline',
      value: formatMoney(s?.openPipelineCents ?? 0),
      detail: `${s?.openDealCount ?? 0} active${staleNote}`,
      icon: DollarSign,
      tone: rottenTotal.value > 0 ? 'warning' : 'default',
    },
    {
      id: 'weighted-forecast',
      label: 'Weighted Forecast',
      value: formatMoney(s?.weightedPipelineCents ?? 0),
      detail: 'Probability-adjusted',
      icon: TrendingUp,
      tone: 'default',
    },
    {
      id: 'won-revenue',
      label: 'Won Revenue',
      value: formatMoney(s?.wonRevenueCents ?? 0),
      detail: `${s?.wonDealCount ?? 0} closed-won`,
      icon: Trophy,
      tone: 'success',
    },
    {
      id: 'win-rate',
      label: 'Win Rate',
      value: `${(s?.winRate ?? 0).toFixed(1)}%`,
      detail: `${s?.wonDealCount ?? 0}W / ${s?.lostDealCount ?? 0}L closed`,
      icon: Target,
      tone: (s?.winRate ?? 0) >= 50 ? 'success' : 'warning',
    },
  ]
})

const integrationPills = computed(() => [
  {
    key: 'worksuite',
    label: 'Worksuite',
    on: !!integrations.value?.worksuite.available,
    detail: integrations.value?.worksuite.available ? `${integrations.value.worksuite.count} docs` : 'Unavailable',
  },
  {
    key: 'agents',
    label: 'Agents',
    on: !!integrations.value?.agents.available,
    detail: integrations.value?.agents.available ? `${integrations.value.agents.count} agents` : 'Unavailable',
  },
  {
    key: 'code',
    label: 'Code',
    on: !!integrations.value?.code.available,
    detail: integrations.value?.code.available ? `${integrations.value.code.count} repos` : 'Unavailable',
  },
  {
    key: 'scheduler',
    label: 'Scheduler',
    on: companions.value.scheduler,
    detail: companions.value.scheduler ? 'Connected' : 'Optional',
  },
  {
    key: 'onboarding',
    label: 'Onboarding',
    on: companions.value.onboarding,
    detail: companions.value.onboarding ? 'Connected' : 'Optional',
  },
  {
    key: 'helpdesk',
    label: 'Helpdesk',
    on: companions.value.helpdesk,
    detail: companions.value.helpdesk ? 'Connected' : 'Optional',
  },
])

function matchesQuickFilter(d: DealCard): boolean {
  switch (quickFilter.value) {
    case 'closing-month':
      return d.stage !== 'closed-won' && d.stage !== 'closed-lost' && isClosingThisMonth(d.expectedCloseDate)
    case 'at-risk':
      return isRottenDeal(d)
    case 'high-value':
      return d.amountCents >= HIGH_VALUE_CENTS
    default:
      return true
  }
}

const filteredStages = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return (summary.value?.stages ?? []).map(stage => {
    const deals = stage.deals.filter(d => {
      if (!matchesQuickFilter(d)) return false
      if (!q) return true
      return (
        d.displayName.toLowerCase().includes(q) ||
        d.accountRef.toLowerCase().includes(q) ||
        (d.accountDisplayName || '').toLowerCase().includes(q) ||
        (d.owner || '').toLowerCase().includes(q) ||
        (d.nextStep || '').toLowerCase().includes(q)
      )
    })
    const totalCents = deals.reduce((acc, d) => acc + d.amountCents, 0)
    const weightedCents = deals.reduce((acc, d) => acc + d.weightedCents, 0)
    const rottenCount = deals.filter(d => isRottenDeal(d)).length
    return { ...stage, deals, totalCents, weightedCents, rottenCount, count: deals.length }
  })
})

const quickFilterOptions = computed<Array<{ value: QuickFilter; label: string }>>(() => [
  { value: 'all', label: 'All Deals' },
  { value: 'closing-month', label: 'Closing This Month' },
  { value: 'at-risk', label: rottenTotal.value > 0 ? `At Risk (${rottenTotal.value})` : 'At Risk' },
  { value: 'high-value', label: 'High Value ($100k+)' },
])

const allPipelineDeals = computed(() => (summary.value?.stages ?? []).flatMap(s => s.deals))

const allFilteredDeals = computed(() =>
  filteredStages.value.flatMap(stage =>
    stage.deals.map(d => ({
      ...d,
      stageLabel: STAGE_LABELS[d.stage] ?? d.stage,
      accountLabel: d.accountDisplayName || d.accountRef,
      rotten: isRottenDeal(d),
    })),
  ),
)

const tableColumns = [
  { key: 'select', label: '', ariaLabel: 'Select deal' },
  { key: 'displayName', label: 'Deal', primary: true },
  { key: 'accountLabel', label: 'Account' },
  { key: 'stage', label: 'Stage' },
  { key: 'amountCents', label: 'Amount' },
  { key: 'weightedCents', label: 'Weighted' },
  { key: 'probability', label: 'Prob.' },
  { key: 'daysInStage', label: 'Age' },
  { key: 'expectedCloseDate', label: 'Close date' },
  { key: 'owner', label: 'Owner' },
]

const visibleDealNames = computed(() => allFilteredDeals.value.map(d => d.name))
const selectedDeals = computed(() => {
  const set = new Set(selectedDealNames.value)
  return allFilteredDeals.value.filter(d => set.has(d.name))
})
const allVisibleSelected = computed(
  () => visibleDealNames.value.length > 0 && visibleDealNames.value.every(n => selectedDealNames.value.includes(n)),
)

function onToggleDeal(name: string) {
  selectedDealNames.value = toggleSelection(selectedDealNames.value, name)
}

function onToggleAllDeals() {
  selectedDealNames.value = toggleSelectAll(selectedDealNames.value, visibleDealNames.value)
}

function exportSelectedCsv() {
  const list = selectedDeals.value
  if (!list.length) return
  downloadCsv(
    `crm-pipeline-selected-${new Date().toISOString().slice(0, 10)}.csv`,
    ['Name', 'Deal', 'Account', 'Stage', 'Amount (USD)', 'Weighted (USD)', 'Probability %', 'Days in Stage', 'Stale', 'Expected Close', 'Owner', 'Next Step'],
    list.map(d => [
      d.name,
      d.displayName,
      d.accountLabel,
      d.stageLabel,
      (d.amountCents / 100).toFixed(2),
      (d.weightedCents / 100).toFixed(2),
      d.probability,
      d.daysInStage,
      d.rotten ? 'Yes' : 'No',
      d.expectedCloseDate || '',
      d.owner || '',
      d.nextStep || '',
    ]),
  )
  toast('ok', `Exported ${list.length} selected deals to CSV.`)
}

async function applyBulkStageMove() {
  const targets = selectedDeals.value.filter(d => d.stage !== bulkTargetStage.value)
  if (!targets.length) {
    toast('info', `Selected deals are already in ${STAGE_LABELS[bulkTargetStage.value]}.`)
    return
  }
  if (bulkTargetStage.value === 'closed-lost' && !bulkLossReason.value.trim()) {
    toast('error', 'Enter a loss reason before bulk moving deals to Closed Lost.')
    return
  }
  bulkBusy.value = true
  let moved = 0
  let failed = 0
  try {
    for (const deal of targets) {
      try {
        await props.api.advanceDealStage(deal.name, {
          stage: bulkTargetStage.value,
          note: `Bulk stage move (${STAGE_LABELS[deal.stage]} → ${STAGE_LABELS[bulkTargetStage.value]}).`,
          lossReason: bulkTargetStage.value === 'closed-lost' ? bulkLossReason.value.trim() : undefined,
        })
        moved += 1
      } catch {
        failed += 1
      }
    }
    if (moved > 0) toast('ok', `Moved ${moved} ${moved === 1 ? 'deal' : 'deals'} to ${STAGE_LABELS[bulkTargetStage.value]}${failed ? ` (${failed} failed)` : ''}.`)
    else if (failed > 0) toast('error', `Could not move ${failed} selected ${failed === 1 ? 'deal' : 'deals'}.`)
    selectedDealNames.value = []
    bulkLossReason.value = ''
    await load()
  } finally {
    bulkBusy.value = false
  }
}

const showAsk = computed(() => canAskAssistant(props.ctx))

const strategistPrompts = [
  'Summarize our top weighted forecast deals and close-month risk.',
  'Which open deals look stale or rotten, and what next step unblocks each?',
  'Analyze our stage conversion funnel drop-offs and recommend coaching actions.',
]

function askAssistant() {
  drawerOpen.value = true
}

function dealPath(name: string) {
  return routePath({ page: 'deal-detail', name })
}

function accountPath(name: string) {
  return routePath({ page: 'account-detail', name })
}

function openQuickAdvance(deal: DealCard) {
  const next = nextStage(deal.stage)
  if (!next) return
  transitionDeal.value = deal
  transitionTarget.value = next
}

function onDragStart(deal: DealCard, event: DragEvent) {
  draggingDeal.value = deal
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', deal.name)
  }
}

function onDragEnd() {
  draggingDeal.value = null
  dragOverStage.value = null
}

function onDragOver(stage: DealStage, event: DragEvent) {
  if (!draggingDeal.value || draggingDeal.value.stage === stage) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = 'move'
  dragOverStage.value = stage
}

function onDragLeave(stage: DealStage) {
  if (dragOverStage.value === stage) dragOverStage.value = null
}

async function onDrop(targetStage: DealStage, event: DragEvent) {
  event.preventDefault()
  const deal = draggingDeal.value
  draggingDeal.value = null
  dragOverStage.value = null
  if (!deal || deal.stage === targetStage) return

  if (targetStage === 'closed-lost') {
    transitionDeal.value = deal
    transitionTarget.value = targetStage
    return
  }

  try {
    await props.api.advanceDealStage(deal.name, {
      stage: targetStage,
      note: `Moved via pipeline board drag-and-drop (${STAGE_LABELS[deal.stage]} → ${STAGE_LABELS[targetStage]}).`,
    })
    toast('ok', `Moved "${deal.displayName}" to ${STAGE_LABELS[targetStage]}.`)
    await load()
  } catch (e) {
    toast('error', `Could not move deal: ${errorMessage(e)}`)
  }
}

async function submitTransition(input: AdvanceStageInput) {
  if (!transitionDeal.value) return
  await props.api.advanceDealStage(transitionDeal.value.name, input)
  toast('ok', `Moved "${transitionDeal.value.displayName}" to ${STAGE_LABELS[input.stage]}.`)
  await load()
}

function exportPipelineCsv() {
  downloadCsv(
    `crm-pipeline-${new Date().toISOString().slice(0, 10)}.csv`,
    ['Name', 'Deal', 'Account', 'Stage', 'Amount (USD)', 'Weighted (USD)', 'Probability %', 'Days in Stage', 'Stale', 'Expected Close', 'Owner', 'Next Step'],
    allFilteredDeals.value.map(d => [
      d.name,
      d.displayName,
      d.accountLabel,
      d.stageLabel,
      (d.amountCents / 100).toFixed(2),
      (d.weightedCents / 100).toFixed(2),
      d.probability,
      d.daysInStage,
      d.rotten ? 'Yes' : 'No',
      d.expectedCloseDate || '',
      d.owner || '',
      d.nextStep || '',
    ]),
  )
  toast('ok', `Exported ${allFilteredDeals.value.length} deals to CSV.`)
}

async function seedDemo() {
  seeding.value = true
  try {
    const res = await seedDemoWorkspace(props.api)
    const total = res.accountsCreated + res.contactsCreated + res.dealsCreated + res.activitiesCreated
    if (total === 0) {
      toast('info', 'Demo workspace records are already present.')
    } else {
      toast(
        'ok',
        `Seeded ${res.accountsCreated} accounts, ${res.contactsCreated} contacts, ${res.dealsCreated} deals, and ${res.activitiesCreated} activities.`,
      )
    }
    await load()
  } catch (e) {
    toast('error', `Seed failed: ${errorMessage(e)}`)
  } finally {
    seeding.value = false
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Pipeline"
    subtitle="Track opportunities from lead to close, forecast close-month revenue, and coordinate Railgrid revenue workflows."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost crm-kbd-trigger" type="button" @click="emit('open-quick-jump')">
        <Search :size="13" aria-hidden="true" /> Quick jump <kbd class="crm-kbd">⌘K</kbd>
      </button>
      <button class="k-btn k-btn--ghost" type="button" @click="drawerOpen = !drawerOpen">
        <MessageSquare :size="14" aria-hidden="true" /> Strategist
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="!allFilteredDeals.length" @click="exportPipelineCsv">
        <Download :size="14" aria-hidden="true" /> Export CSV
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="seeding" @click="seedDemo">
        <Sparkles :size="14" aria-hidden="true" /> {{ seeding ? 'Seeding…' : 'Seed Demo' }}
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="showCreate = true">
        <Plus :size="14" aria-hidden="true" /> New deal
      </button>
    </template>

    <div class="crm-sections">
      <div class="crm-int-bar" role="region" aria-label="Connected Railgrid apps">
        <span class="crm-int-bar__label">Railgrid Apps</span>
        <div class="crm-int-bar__pills">
          <span
            v-for="pill in integrationPills"
            :key="pill.key"
            class="crm-int-pill"
            :class="pill.on ? 'crm-int-pill--on' : 'crm-int-pill--off'"
            :title="`${pill.label}: ${pill.detail}`"
          >
            <span class="crm-int-pill__dot" aria-hidden="true" />
            <span>{{ pill.label }}</span>
            <span class="crm-int-pill__detail">{{ pill.detail }}</span>
          </span>
        </div>
      </div>

      <ResourceStatCards :cards="kpiCards" aria-label="Pipeline metrics" />

      <div class="crm-toolbar">
        <div class="crm-toolbar__left">
          <div class="crm-search-wrap">
            <Search class="crm-search-icon" :size="14" aria-hidden="true" />
            <input
              v-model="searchQuery"
              class="k-input crm-search-input"
              type="search"
              placeholder="Filter deals, accounts, or owners…"
              aria-label="Search pipeline"
            />
          </div>

          <div class="crm-chip-row" role="group" aria-label="Quick filters">
            <button
              v-for="opt in quickFilterOptions"
              :key="opt.value"
              type="button"
              class="k-btn crm-chip"
              :class="quickFilter === opt.value ? 'k-btn--primary' : 'k-btn--ghost'"
              @click="quickFilter = opt.value"
            >
              {{ opt.label }}
            </button>
          </div>
        </div>

        <div class="crm-toolbar__right">
          <button
            type="button"
            class="k-btn"
            :class="showCharts ? 'k-btn--ghost crm-btn--active' : 'k-btn--ghost'"
            @click="showCharts = !showCharts"
          >
            <BarChart3 :size="14" aria-hidden="true" /> Charts
          </button>
          <div class="crm-segmented" role="group" aria-label="Pipeline view mode">
            <button
              type="button"
              class="k-btn"
              :class="viewMode === 'board' ? 'k-btn--primary' : 'k-btn--ghost'"
              @click="viewMode = 'board'"
            >
              <Kanban :size="14" aria-hidden="true" /> Board
            </button>
            <button
              type="button"
              class="k-btn"
              :class="viewMode === 'table' ? 'k-btn--primary' : 'k-btn--ghost'"
              @click="viewMode = 'table'"
            >
              <Table2 :size="14" aria-hidden="true" /> Table
            </button>
          </div>
        </div>
      </div>

      <PipelineCharts
        v-if="showCharts && summary"
        :forecast="summary.forecastByMonth ?? []"
        :funnel="summary.winRateFunnel ?? []"
        :win-rate="summary.winRate ?? 0"
        :deals="allPipelineDeals"
      />

      <InlineNotification
        v-if="loaded && !error && (summary?.totalDealCount ?? 0) === 0"
        tone="info"
        message="Your CRM workspace is empty. Click Seed Demo to populate realistic accounts, contacts, deals, and timelines — or create your first deal."
      />

      <div v-if="viewMode === 'board'" class="crm-board" role="region" aria-label="Pipeline board">
        <section
          v-for="col in filteredStages"
          :key="col.stage"
          class="crm-column"
          :class="{ 'crm-column--drop-target': dragOverStage === col.stage }"
          @dragover="onDragOver(col.stage, $event)"
          @dragleave="onDragLeave(col.stage)"
          @drop="onDrop(col.stage, $event)"
        >
          <header class="crm-column__header">
            <div class="crm-column__title-row">
              <h3 class="crm-column__title">{{ col.label }}</h3>
              <span class="k-badge k-badge--muted crm-nowrap">{{ col.count }}</span>
            </div>
            <div class="crm-column__meta">
              <span class="crm-num crm-nowrap">{{ formatMoney(col.totalCents) }}</span>
              <span v-if="col.rottenCount > 0" class="crm-col-stale crm-nowrap" :title="`${col.rottenCount} stale deals`">
                {{ col.rottenCount }} stale
              </span>
              <span v-else-if="col.stage !== 'closed-lost' && col.stage !== 'closed-won'" class="crm-num crm-nowrap">
                {{ formatMoney(col.weightedCents) }} wtd
              </span>
            </div>
          </header>

          <div class="crm-column__cards">
            <div v-if="dragOverStage === col.stage" class="crm-drop-hint" aria-live="polite">
              Release to move to {{ col.label }}
            </div>
            <div v-if="!col.deals.length && dragOverStage !== col.stage" class="crm-column__empty">Drop deal here</div>
            <article
              v-for="deal in col.deals"
              :key="deal.name"
              class="crm-deal-card"
              :class="{
                'crm-deal-card--rotten': isRottenDeal(deal),
                'crm-deal-card--dragging': draggingDeal?.name === deal.name,
              }"
              draggable="true"
              role="button"
              tabindex="0"
              :aria-label="`${deal.displayName}, ${deal.accountDisplayName || deal.accountRef}, ${formatMoney(deal.amountCents, deal.currency)}, ${col.label}`"
              @dragstart="onDragStart(deal, $event)"
              @dragend="onDragEnd"
              @click="go(dealPath(deal.name))"
              @keydown.enter="go(dealPath(deal.name))"
              @keydown.space.prevent="go(dealPath(deal.name))"
            >
              <div class="crm-deal-card__top">
                <h4 class="crm-deal-card__title">{{ deal.displayName }}</h4>
                <a
                  class="crm-deal-card__account"
                  :href="href(accountPath(deal.accountRef))"
                  @click.stop="go(accountPath(deal.accountRef), $event)"
                >
                  {{ deal.accountDisplayName || deal.accountRef }}
                </a>
              </div>
              <div class="crm-deal-card__amount-row">
                <span class="crm-deal-card__amount">{{ formatMoney(deal.amountCents, deal.currency) }}</span>
                <span class="crm-deal-card__prob">{{ deal.probability }}%</span>
              </div>
              <div class="crm-deal-card__stale-row">
                <span v-if="deal.expectedCloseDate" class="crm-deal-card__close crm-nowrap">
                  {{ deal.expectedCloseDate }}
                </span>
                <span v-if="isRottenDeal(deal)" class="k-badge k-badge--warning crm-nowrap">
                  Stale
                </span>
              </div>
              <div class="crm-deal-card__footer">
                <div class="crm-deal-card__stats">
                  <span class="crm-deal-card__stat crm-num" :title="`${deal.daysInStage} days in stage`">
                    <Clock :size="11" aria-hidden="true" /> {{ deal.daysInStage }}d
                  </span>
                  <span v-if="deal.owner" class="crm-deal-card__owner">{{ deal.owner.split(' ')[0] }}</span>
                </div>
                <button
                  v-if="nextStage(deal.stage)"
                  type="button"
                  class="k-btn k-btn--text"
                  :title="`Move to ${STAGE_LABELS[nextStage(deal.stage)!]}`"
                  @click.stop="openQuickAdvance(deal)"
                >
                  Next <ArrowRight :size="12" aria-hidden="true" />
                </button>
              </div>
            </article>
          </div>
        </section>
      </div>

      <div v-else class="crm-stack" style="gap: 10px">
        <div class="crm-bulk-bar" role="region" aria-label="Bulk table actions">
          <div class="crm-bulk-bar__left">
            <label class="crm-bulk-check-label">
              <input
                type="checkbox"
                class="crm-bulk-check"
                :checked="allVisibleSelected"
                aria-label="Select all visible deals"
                @change="onToggleAllDeals"
              />
              <span>
                {{ selectedDealNames.length ? `${selectedDealNames.length} selected` : `Select all (${allFilteredDeals.length})` }}
              </span>
            </label>
          </div>
          <div v-if="selectedDealNames.length" class="crm-bulk-bar__actions">
            <div class="crm-bulk-stage">
              <FormSelect
                :model-value="bulkTargetStage"
                :options="bulkStageOptions"
                aria-label="Bulk target stage"
                @update:model-value="bulkTargetStage = $event as DealStage"
              />
            </div>
            <input
              v-if="bulkTargetStage === 'closed-lost'"
              v-model="bulkLossReason"
              class="k-input crm-bulk-reason"
              type="text"
              placeholder="Required loss reason…"
              aria-label="Bulk loss reason"
            />
            <button type="button" class="k-btn k-btn--primary" :disabled="bulkBusy" @click="applyBulkStageMove">
              {{ bulkBusy ? 'Moving…' : 'Move selected' }}
            </button>
            <button type="button" class="k-btn k-btn--ghost" @click="exportSelectedCsv">
              <Download :size="13" aria-hidden="true" /> Export selected
            </button>
            <button type="button" class="k-btn k-btn--text" @click="selectedDealNames = []">Clear</button>
          </div>
        </div>

        <ResourceTable
          :columns="tableColumns"
          :rows="allFilteredDeals"
          variant="simple"
          aria-label="Deals table"
          row-key="name"
          :loaded="loaded"
          :loading="loading"
          empty-text="No deals match your filters."
          @row-click="row => go(dealPath(String(row.name)))"
        >
          <template #select="{ row }">
            <input
              type="checkbox"
              class="crm-bulk-check"
              :checked="selectedDealNames.includes(String(row.name))"
              :aria-label="`Select deal ${String(row.displayName)}`"
              @click.stop
              @change="onToggleDeal(String(row.name))"
            />
          </template>
          <template #displayName="{ row }">
            <a class="crm-inline-link" :href="href(dealPath(String(row.name)))" @click.stop="go(dealPath(String(row.name)), $event)">
              {{ row.displayName }}
            </a>
          </template>
          <template #accountLabel="{ row }">
            <a class="crm-inline-link" :href="href(accountPath(String(row.accountRef)))" @click.stop="go(accountPath(String(row.accountRef)), $event)">
              {{ row.accountLabel }}
            </a>
          </template>
          <template #stage="{ row }">
            <span class="k-badge" :class="stageTone(String(row.stage))">{{ row.stageLabel }}</span>
          </template>
          <template #amountCents="{ row }">
            <span class="crm-num">{{ formatMoney(Number(row.amountCents), String(row.currency || 'USD')) }}</span>
          </template>
          <template #weightedCents="{ row }">
            <span class="crm-num">{{ formatMoney(Number(row.weightedCents), String(row.currency || 'USD')) }}</span>
          </template>
          <template #probability="{ value }"><span class="crm-num">{{ value }}%</span></template>
          <template #daysInStage="{ row }">
            <span v-if="row.rotten" class="k-badge k-badge--warning">{{ row.daysInStage }}d · Stale</span>
            <span v-else class="crm-num">{{ row.daysInStage }}d</span>
          </template>
          <template #expectedCloseDate="{ value }">{{ value || '—' }}</template>
          <template #owner="{ value }">{{ value || '—' }}</template>
        </ResourceTable>
      </div>

      <div v-if="showAsk" class="crm-assistant-hint">
        <button class="k-btn k-btn--text" type="button" @click="askAssistant">
          <Sparkles :size="13" aria-hidden="true" /> Open Deal Strategist drawer for AI pipeline coaching
        </button>
      </div>
    </div>

    <DealCreateModal
      :open="showCreate"
      :api="api"
      :accounts="accounts"
      :contacts="contacts"
      @close="showCreate = false"
      @created="load()"
    />

    <StageTransitionModal
      v-if="transitionDeal"
      :open="!!transitionDeal"
      :deal-name="transitionDeal.name"
      :deal-title="transitionDeal.displayName"
      :current-stage="transitionDeal.stage"
      :initial-target-stage="transitionTarget"
      :on-submit-transition="submitTransition"
      @close="transitionDeal = null"
    />

    <DealStrategistDrawer
      :open="drawerOpen"
      :ctx="ctx"
      title="Pipeline Strategist"
      mode="crm-pipeline"
      :prompts="strategistPrompts"
      @close="drawerOpen = false"
    />
  </ResourcePage>
</template>
