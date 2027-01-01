<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  Bot,
  CheckCircle2,
  Clock,
  Download,
  ExternalLink,
  Eye,
  Headphones,
  HelpCircle,
  Inbox,
  Layers,
  Lock,
  MessageSquare,
  PanelRightClose,
  PanelRightOpen,
  Plus,
  RefreshCw,
  Search,
  Send,
  Slash,
  Sparkles,
  Star,
  UserCheck,
  UserX,
  X,
} from 'lucide-vue-next'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  NAME_PATTERN,
  formatCompactCountdown,
  formatDuration,
  formatRelativeTime,
  formatSLACountdown,
  initialsFor,
  newTicket,
  parseTags,
  slugifyName,
  ticketActiveDueAt,
  ticketPriorityLabel,
  ticketPriorityTone,
  ticketSLAUrgency,
  ticketStatusLabel,
  ticketStatusTone,
  type InboxItem,
  type IntegrationsResponse,
  type MessageVisibility,
  type ReplyMacro,
  type SupportQueue,
  type TicketMessage,
  type TicketPriority,
  type TicketStatus,
} from '../addon'
import { errorMessage, type HelpdeskAPI } from '../api'
import TicketIntegrationsPanel from '../components/TicketIntegrationsPanel.vue'
import type { HelpdeskContext } from '../context'
import { seedDemoWorkspace } from '../demo'
import { buildInboxCSV, downloadCSV } from '../lib/export'
import { probeCRMDirectory, type CRMDirectory } from '../lib/railgridIntegrations'
import {
  linkedOpenIssues,
  requesterTicketHistory,
  summarizeBulkResolveGuard,
} from '../lib/triage'
import { routePath } from '../routes'

const props = defineProps<{
  api: HelpdeskAPI
  ctx: HelpdeskContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

type SavedViewId = 'all-open' | 'unassigned' | 'sla-risk' | 'my-open' | 'resolved'

const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const items = ref<InboxItem[]>([])
const queues = ref<SupportQueue[]>([])
const macros = ref<ReplyMacro[]>([])
const integrations = ref<IntegrationsResponse | null>(null)
const crm = ref<CRMDirectory | null>(null)

// View & filtering state (persisted in localStorage per workspace)
const workspaceEl = ref<HTMLElement | null>(null)
const isCompactContainer = ref(false)
let wsResizeObserver: ResizeObserver | null = null
const VALID_VIEWS = new Set<SavedViewId>(['all-open', 'unassigned', 'sla-risk', 'my-open', 'resolved'])
const prefsKey = computed(() => `helpdesk:inbox-prefs:${props.ctx.cluster || 'default'}`)

function loadSavedPrefs(): { view: SavedViewId; queue: string; priority: string } {
  try {
    const raw = typeof window !== 'undefined' ? window.localStorage?.getItem(prefsKey.value) : null
    if (raw) {
      const parsed = JSON.parse(raw) as { view?: string; queue?: string; priority?: string }
      return {
        view: parsed.view && VALID_VIEWS.has(parsed.view as SavedViewId) ? (parsed.view as SavedViewId) : 'all-open',
        queue: typeof parsed.queue === 'string' ? parsed.queue : '',
        priority: typeof parsed.priority === 'string' ? parsed.priority : '',
      }
    }
  } catch {
    // Ignore storage errors in sandboxed/private contexts.
  }
  return { view: 'all-open', queue: '', priority: '' }
}

const initialPrefs = loadSavedPrefs()
const activeView = ref<SavedViewId>(initialPrefs.view)
const activeQueue = ref(initialPrefs.queue)
const priorityFilter = ref(initialPrefs.priority)
const searchQuery = ref('')
const showContextRail = ref(true)
const copilotOpen = ref(false)
const shortcutsOpen = ref(false)

// Bulk triage selection state
const bulkSelected = ref<string[]>([])
const bulkAssignee = ref('')
const bulkBusy = ref(false)

const bulkSelectedSet = computed(() => new Set(bulkSelected.value))
const bulkSelectedItems = computed(() =>
  items.value.filter(i => bulkSelectedSet.value.has(i.name)),
)
const allVisibleSelected = computed(() =>
  filteredItems.value.length > 0 && filteredItems.value.every(i => bulkSelectedSet.value.has(i.name)),
)

function toggleBulkItem(name: string): void {
  const next = new Set(bulkSelected.value)
  if (next.has(name)) next.delete(name)
  else next.add(name)
  bulkSelected.value = [...next]
}

function toggleSelectAllVisible(): void {
  if (allVisibleSelected.value) {
    const visible = new Set(filteredItems.value.map(i => i.name))
    bulkSelected.value = bulkSelected.value.filter(n => !visible.has(n))
  } else {
    const next = new Set(bulkSelected.value)
    for (const item of filteredItems.value) next.add(item.name)
    bulkSelected.value = [...next]
  }
}

function clearBulkSelection(): void {
  bulkSelected.value = []
}

async function runBulkAssign(): Promise<void> {
  const assignee = bulkAssignee.value.trim()
  if (!bulkSelected.value.length || bulkBusy.value) return
  bulkBusy.value = true
  try {
    let okCount = 0
    for (const name of bulkSelected.value) {
      const res = await props.api.assign(name, assignee)
      onTicketUpdated(res.ticket)
      okCount++
    }
    toast('ok', assignee ? `Assigned ${okCount} ticket${okCount === 1 ? '' : 's'} to ${assignee}` : `Unassigned ${okCount} ticket${okCount === 1 ? '' : 's'}`)
    bulkAssignee.value = ''
    clearBulkSelection()
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    bulkBusy.value = false
  }
}

async function runBulkResolve(): Promise<void> {
  const targets = bulkSelectedItems.value
  if (!targets.length || bulkBusy.value) return
  const guard = summarizeBulkResolveGuard(targets)
  if (guard.ticketsWithLinks > 0) {
    const ok = await confirmDialog({
      title: 'Resolve tickets with linked engineering issues?',
      message: `${guard.ticketsWithLinks} of ${guard.total} selected ticket(s) link external engineering work: ${guard.links.slice(0, 4).join('; ')}. Resolve anyway?`,
      confirmLabel: 'Resolve Anyway',
    })
    if (!ok) return
  }
  bulkBusy.value = true
  try {
    let okCount = 0
    for (const item of targets) {
      if (isOpenStatus(item.status)) {
        const res = await props.api.transition(item.name, 'resolved')
        onTicketUpdated(res.ticket)
        okCount++
      }
    }
    toast('ok', `Resolved ${okCount} ticket${okCount === 1 ? '' : 's'}`)
    clearBulkSelection()
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    bulkBusy.value = false
  }
}

watch([activeView, activeQueue, priorityFilter], () => {
  try {
    if (typeof window !== 'undefined') {
      window.localStorage?.setItem(
        prefsKey.value,
        JSON.stringify({
          view: activeView.value,
          queue: activeQueue.value,
          priority: priorityFilter.value,
        }),
      )
    }
  } catch {
    // Ignore storage errors.
  }
})

function exportInboxCSV(): void {
  downloadCSV(`helpdesk-inbox-${props.ctx.cluster || 'workspace'}.csv`, buildInboxCSV(filteredItems.value))
  toast('ok', `Exported ${filteredItems.value.length} ticket${filteredItems.value.length === 1 ? '' : 's'} to CSV`)
}

// Live clock tick every 30s so SLA countdowns stay accurate
const nowTick = ref(new Date())
let tickTimer: ReturnType<typeof setInterval> | null = null

// Active ticket & thread state
const selectedName = ref('')
const threadLoading = ref(false)
const messages = ref<TicketMessage[]>([])
const visibility = ref<MessageVisibility>('public')
const composerBody = ref('')
const attachedMacro = ref<ReplyMacro | null>(null)
const sending = ref(false)
const savingControl = ref(false)
const assigneeDraft = ref('')
const composerEl = ref<HTMLTextAreaElement | null>(null)
const searchEl = ref<HTMLInputElement | null>(null)

// Slash command macro picker state
const macroMenuOpen = ref(false)
const macroQuery = ref('')
const macroHighlight = ref(0)

// Create ticket modal state
const seeding = ref(false)
const createOpen = ref(false)
const creating = ref(false)
const createError = ref<string | null>(null)
const form = reactive({
  name: '',
  nameTouched: false,
  queueRef: '',
  subject: '',
  requesterEmail: '',
  requesterName: '',
  priority: 'normal' as TicketPriority,
  assignee: '',
  tags: '',
  description: '',
})

// AgentKit AI Triage Copilot state (initialized lazily when drawer opens)
const workspaceAgents = useWorkspaceAgents(() => (copilotOpen.value ? props.ctx : null))
const copilotThread = useAgentThread(() => (copilotOpen.value ? props.ctx : null), {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx.subPath,
})

const currentUserEmail = computed(() => (props.ctx.user?.email ?? '').trim().toLowerCase())

const queueMap = computed(() => {
  const map = new Map<string, SupportQueue>()
  for (const q of queues.value) map.set(q.metadata.name, q)
  return map
})

function queueDisplay(name: string): string {
  return queueMap.value.get(name)?.spec?.displayName || name
}

function isOpenStatus(status: string): boolean {
  return status === 'open' || status === 'pending'
}

function isAtRisk(item: InboxItem): boolean {
  const urg = ticketSLAUrgency(item, nowTick.value)
  return urg === 'breached' || urg === 'risk'
}

const viewCounts = computed(() => {
  let unassigned = 0
  let slaRisk = 0
  let myOpen = 0
  let allOpen = 0
  let resolved = 0
  for (const item of items.value) {
    if (isOpenStatus(item.status)) {
      allOpen++
      if (!item.assignee?.trim()) unassigned++
      if (isAtRisk(item)) slaRisk++
      if (currentUserEmail.value && item.assignee?.trim().toLowerCase() === currentUserEmail.value) {
        myOpen++
      }
    } else {
      resolved++
    }
  }
  return { unassigned, slaRisk, myOpen, allOpen, resolved }
})

const savedViews = computed(() => [
  { id: 'all-open' as SavedViewId, label: 'All Open', icon: Inbox, count: viewCounts.value.allOpen, danger: false },
  { id: 'unassigned' as SavedViewId, label: 'Unassigned', icon: UserX, count: viewCounts.value.unassigned, danger: false },
  { id: 'sla-risk' as SavedViewId, label: 'SLA At Risk', icon: AlertTriangle, count: viewCounts.value.slaRisk, danger: viewCounts.value.slaRisk > 0 },
  { id: 'my-open' as SavedViewId, label: 'My Open', icon: UserCheck, count: viewCounts.value.myOpen, danger: false },
  { id: 'resolved' as SavedViewId, label: 'Resolved', icon: CheckCircle2, count: viewCounts.value.resolved, danger: false },
])

function queueOpenCount(queueName: string): number {
  return items.value.filter(i => i.queueRef === queueName && isOpenStatus(i.status)).length
}

const filteredItems = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return items.value.filter(item => {
    if (activeQueue.value && item.queueRef !== activeQueue.value) return false
    if (!activeQueue.value) {
      if (activeView.value === 'all-open' && !isOpenStatus(item.status)) return false
      if (activeView.value === 'unassigned' && (!isOpenStatus(item.status) || Boolean(item.assignee?.trim()))) return false
      if (activeView.value === 'sla-risk' && (!isOpenStatus(item.status) || !isAtRisk(item))) return false
      if (activeView.value === 'my-open') {
        if (!isOpenStatus(item.status)) return false
        if (!currentUserEmail.value || item.assignee?.trim().toLowerCase() !== currentUserEmail.value) return false
      }
      if (activeView.value === 'resolved' && isOpenStatus(item.status)) return false
    }
    if (priorityFilter.value && item.priority !== priorityFilter.value) return false
    if (q) {
      const haystack = [
        item.name,
        item.subject,
        item.description ?? '',
        item.requesterEmail,
        item.requesterName ?? '',
        item.assignee ?? '',
        ...(item.tags ?? []),
      ].join(' ').toLowerCase()
      if (!haystack.includes(q)) return false
    }
    return true
  })
})

const selectedTicket = computed(() =>
  items.value.find(i => i.name === selectedName.value) ?? filteredItems.value[0] ?? null,
)

const requesterHistory = computed(() =>
  requesterTicketHistory(items.value, selectedTicket.value, 5),
)

function jumpToTicket(name: string): void {
  selectedName.value = name
  if (isCompactContainer.value) {
    showContextRail.value = false
  }
}

const activeListTitle = computed(() => {
  if (activeQueue.value) return queueDisplay(activeQueue.value)
  return savedViews.value.find(v => v.id === activeView.value)?.label ?? 'Inbox'
})

const connectedCount = computed(() => {
  let n = 0
  if (integrations.value?.factory?.available) n++
  if (integrations.value?.planner?.available) n++
  if (integrations.value?.worksuite?.available) n++
  if (integrations.value?.code?.available) n++
  if (integrations.value?.agents?.available) n++
  if (crm.value?.available) n++
  return n
})

const statusOptions: FormSelectOption[] = [
  { value: 'open', label: 'Open' },
  { value: 'pending', label: 'Pending' },
  { value: 'resolved', label: 'Resolved' },
  { value: 'closed', label: 'Closed' },
]

const priorityOptions: FormSelectOption[] = [
  { value: 'urgent', label: 'Urgent' },
  { value: 'high', label: 'High' },
  { value: 'normal', label: 'Normal' },
  { value: 'low', label: 'Low' },
]

const compactQueueOptions = computed<FormSelectOption[]>(() =>
  queues.value.map(q => ({
    value: q.metadata.name,
    label: q.spec?.displayName || q.metadata.name,
  })),
)

const createQueueOptions = computed<FormSelectOption[]>(() =>
  queues.value.map(q => ({
    value: q.metadata.name,
    label: q.spec?.displayName ? `${q.spec.displayName} (${q.metadata.name})` : q.metadata.name,
  })),
)

const filteredMacros = computed(() => {
  const q = macroQuery.value.trim().toLowerCase()
  const activeQueueRef = selectedTicket.value?.queueRef ?? ''
  return macros.value
    .filter(m => {
      if (!q) return true
      return (
        m.metadata.name.toLowerCase().includes(q) ||
        (m.spec?.title ?? '').toLowerCase().includes(q) ||
        (m.spec?.body ?? '').toLowerCase().includes(q)
      )
    })
    .sort((a, b) => {
      const aMatch = a.spec?.queueRef === activeQueueRef ? 0 : 1
      const bMatch = b.spec?.queueRef === activeQueueRef ? 0 : 1
      if (aMatch !== bMatch) return aMatch - bMatch
      return a.metadata.name.localeCompare(b.metadata.name)
    })
})

// SLA progress computation for right context rail
function slaProgressPct(createdAt: string | undefined, dueAt: string | undefined, completedAt?: string): number {
  if (!createdAt || !dueAt) return 0
  const start = Date.parse(createdAt)
  const due = Date.parse(dueAt)
  const end = completedAt ? Date.parse(completedAt) : nowTick.value.getTime()
  if (Number.isNaN(start) || Number.isNaN(due) || due <= start) return 0
  return Math.max(4, Math.min(100, Math.round(((end - start) / (due - start)) * 100)))
}

function slaBarClass(item: InboxItem, kind: 'frt' | 'res'): string {
  const dueAt = kind === 'frt' ? item.firstResponseDueAt : item.resolutionDueAt
  const doneAt = kind === 'frt' ? item.firstResponseAt : item.resolvedAt
  if (!dueAt) return 'hd-sla-bar-fill--ok'
  const dueMs = Date.parse(dueAt)
  if (doneAt) return Date.parse(doneAt) > dueMs ? 'hd-sla-bar-fill--breached' : 'hd-sla-bar-fill--ok'
  const rem = (dueMs - nowTick.value.getTime()) / 1000
  if (rem < 0) return 'hd-sla-bar-fill--breached'
  if (rem <= 1800) return 'hd-sla-bar-fill--risk'
  return 'hd-sla-bar-fill--ok'
}

// Publish view state for Railgrid assistant & triage copilot
function syncViewState(): void {
  if (!props.ctx.publishViewState) return
  const ticket = selectedTicket.value
  const state: Record<string, unknown> = {
    mode: copilotOpen.value ? 'helpdesk-copilot' : 'helpdesk-inbox',
    ...(ticket ? { selected: [ticket.name], selectedCount: 1 } : {}),
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['helpdesk', 'support'] } : {}),
  }
  props.ctx.publishViewState(state)
}

watch([selectedName, copilotOpen], syncViewState)

let loadSeq = 0
async function load(background = false): Promise<void> {
  const seq = ++loadSeq
  loading.value = true
  if (!background) error.value = null
  try {
    const [inboxRes, queuesRes, macrosRes] = await Promise.all([
      props.api.inbox({ limit: 200 }),
      props.api.listQueues(),
      props.api.listMacros(),
    ])
    if (seq !== loadSeq) return
    items.value = inboxRes.items ?? []
    queues.value = [...queuesRes].sort((a, b) => a.metadata.name.localeCompare(b.metadata.name))
    macros.value = [...macrosRes].sort((a, b) => a.metadata.name.localeCompare(b.metadata.name))
    if (!selectedName.value || !items.value.some(i => i.name === selectedName.value)) {
      selectedName.value = filteredItems.value[0]?.name ?? items.value[0]?.name ?? ''
    }
    error.value = null
    loaded.value = true
    syncViewState()
  } catch (err) {
    if (seq !== loadSeq) return
    error.value = errorMessage(err)
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

async function loadOptionalIntegrations(forceCRM = false): Promise<void> {
  const [intRes, crmRes] = await Promise.allSettled([
    props.api.integrations(),
    probeCRMDirectory(props.ctx, { force: forceCRM }),
  ])
  if (intRes.status === 'fulfilled') integrations.value = intRes.value
  if (crmRes.status === 'fulfilled') crm.value = crmRes.value
}

let msgSeq = 0
async function loadThread(ticketName: string): Promise<void> {
  if (!ticketName) {
    messages.value = []
    return
  }
  const seq = ++msgSeq
  threadLoading.value = true
  try {
    const res = await props.api.messages(ticketName)
    if (seq !== msgSeq) return
    messages.value = res.items ?? []
  } catch (err) {
    if (seq !== msgSeq) return
    toast('error', errorMessage(err))
  } finally {
    if (seq === msgSeq) threadLoading.value = false
  }
}

watch(
  () => selectedTicket.value?.name,
  name => {
    if (name && name !== selectedName.value) selectedName.value = name
    assigneeDraft.value = selectedTicket.value?.assignee ?? ''
    attachedMacro.value = null
    macroMenuOpen.value = false
    if (name) void loadThread(name)
    else messages.value = []
  },
  { immediate: true },
)

function selectView(id: SavedViewId): void {
  activeQueue.value = ''
  activeView.value = id
  const first = filteredItems.value[0]
  if (first) selectedName.value = first.name
}

function selectQueue(queueName: string): void {
  activeQueue.value = activeQueue.value === queueName ? '' : queueName
  const first = filteredItems.value[0]
  if (first) selectedName.value = first.name
}

function onTicketUpdated(updated: InboxItem): void {
  const idx = items.value.findIndex(i => i.name === updated.name)
  if (idx >= 0) items.value[idx] = updated
  void loadThread(updated.name)
}

async function sendReply(): Promise<void> {
  const ticket = selectedTicket.value
  const body = composerBody.value.trim()
  if (!ticket || !body || sending.value) return
  sending.value = true
  try {
    const macro = attachedMacro.value
    const res = await props.api.reply(ticket.name, {
      body,
      visibility: visibility.value,
      ...(macro ? { macroRef: macro.metadata.name } : {}),
    })
    messages.value = [...messages.value, res.message]
    onTicketUpdated(res.ticket)

    if (macro && visibility.value === 'public') {
      if (macro.spec?.setStatus && macro.spec.setStatus !== ticket.status) {
        const tRes = await props.api.transition(ticket.name, macro.spec.setStatus)
        onTicketUpdated(tRes.ticket)
      }
      if (macro.spec?.tags?.length) {
        const mergedTags = [...new Set([...(ticket.tags ?? []), ...macro.spec.tags])]
        await props.api.patchTicket(ticket.name, { spec: { tags: mergedTags } })
      }
    }

    composerBody.value = ''
    attachedMacro.value = null
    macroMenuOpen.value = false
    toast('ok', visibility.value === 'internal' ? 'Internal note added' : 'Reply sent')
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    sending.value = false
  }
}

async function handleStatusChange(nextStatus: string): Promise<void> {
  const ticket = selectedTicket.value
  const target = nextStatus as TicketStatus
  if (!ticket || !target || target === ticket.status || savingControl.value) return
  if (target === 'resolved' || target === 'closed') {
    const linked = linkedOpenIssues(ticket)
    if (linked.length > 0) {
      const ok = await confirmDialog({
        title: `Resolve ticket with linked issue${linked.length === 1 ? '' : 's'}?`,
        message: `${ticket.name} is linked to ${linked.join(' and ')}. Verify whether engineering work is finished before closing this customer thread.`,
        confirmLabel: target === 'closed' ? 'Close Anyway' : 'Resolve Anyway',
      })
      if (!ok) return
    }
  }
  savingControl.value = true
  try {
    const res = await props.api.transition(ticket.name, target)
    onTicketUpdated(res.ticket)
    toast('ok', `Status set to ${ticketStatusLabel(target)}`)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    savingControl.value = false
  }
}

async function handlePriorityChange(nextPriority: string): Promise<void> {
  const ticket = selectedTicket.value
  const priority = nextPriority as TicketPriority
  if (!ticket || !priority || priority === ticket.priority || savingControl.value) return
  savingControl.value = true
  try {
    await props.api.patchTicket(ticket.name, { spec: { priority } })
    toast('ok', `Priority set to ${ticketPriorityLabel(priority)}`)
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    savingControl.value = false
  }
}

async function handleQueueChange(queueRef: string): Promise<void> {
  const ticket = selectedTicket.value
  if (!ticket || !queueRef || queueRef === ticket.queueRef || savingControl.value) return
  savingControl.value = true
  try {
    await props.api.patchTicket(ticket.name, { spec: { queueRef } })
    toast('ok', `Moved to ${queueDisplay(queueRef)}`)
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    savingControl.value = false
  }
}

async function saveAssignee(): Promise<void> {
  const ticket = selectedTicket.value
  if (!ticket || savingControl.value) return
  savingControl.value = true
  try {
    const res = await props.api.assign(ticket.name, assigneeDraft.value.trim())
    onTicketUpdated(res.ticket)
    toast('ok', assigneeDraft.value.trim() ? `Assigned to ${assigneeDraft.value.trim()}` : 'Ticket unassigned')
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    savingControl.value = false
  }
}

async function rateTicket(score: number): Promise<void> {
  const ticket = selectedTicket.value
  if (!ticket) return
  try {
    const res = await props.api.rate(ticket.name, score)
    onTicketUpdated(res.ticket)
    toast('ok', `CSAT saved (${score}/5)`)
  } catch (err) {
    toast('error', errorMessage(err))
  }
}

// Slash-command macro picker
function onComposerInput(): void {
  const val = composerBody.value
  const slashIdx = val.lastIndexOf('/')
  if (slashIdx >= 0 && (slashIdx === 0 || /\s/.test(val[slashIdx - 1]))) {
    const query = val.slice(slashIdx + 1)
    if (!/\s/.test(query)) {
      macroQuery.value = query
      macroMenuOpen.value = true
      macroHighlight.value = 0
      return
    }
  }
  macroMenuOpen.value = false
}

function toggleMacroMenu(): void {
  if (macroMenuOpen.value) {
    macroMenuOpen.value = false
    return
  }
  macroQuery.value = ''
  macroHighlight.value = 0
  macroMenuOpen.value = true
}

function insertMacro(macro: ReplyMacro): void {
  const body = macro.spec?.body ?? ''
  const val = composerBody.value
  const slashIdx = val.lastIndexOf('/')
  if (macroMenuOpen.value && slashIdx >= 0 && (slashIdx === 0 || /\s/.test(val[slashIdx - 1]))) {
    const prefix = val.slice(0, slashIdx)
    composerBody.value = prefix ? `${prefix}${body}` : body
  } else {
    composerBody.value = val.trim() ? `${val.trim()}\n\n${body}` : body
  }
  attachedMacro.value = macro
  macroMenuOpen.value = false
  void nextTick(() => composerEl.value?.focus())
}

function onComposerKeydown(event: KeyboardEvent): void {
  if (macroMenuOpen.value && filteredMacros.value.length > 0) {
    if (event.key === 'ArrowDown') {
      event.preventDefault()
      macroHighlight.value = (macroHighlight.value + 1) % filteredMacros.value.length
      return
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault()
      macroHighlight.value = (macroHighlight.value - 1 + filteredMacros.value.length) % filteredMacros.value.length
      return
    }
    if (event.key === 'Enter' || event.key === 'Tab') {
      event.preventDefault()
      insertMacro(filteredMacros.value[macroHighlight.value])
      return
    }
    if (event.key === 'Escape') {
      event.preventDefault()
      macroMenuOpen.value = false
      return
    }
  }
  if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
    event.preventDefault()
    void sendReply()
  }
}

// Global keyboard shortcuts: j/k move, r reply, n note, e resolve/reopen, / search
function onGlobalKeydown(event: KeyboardEvent): void {
  if (createOpen.value || event.metaKey || event.ctrlKey || event.altKey) return
  const target = event.target as HTMLElement | null
  const isTyping =
    target?.tagName === 'INPUT' ||
    target?.tagName === 'TEXTAREA' ||
    target?.tagName === 'SELECT' ||
    Boolean(target?.isContentEditable)
  if (isTyping) return

  const key = event.key.toLowerCase()
  const list = filteredItems.value
  if (key === 'j' || event.key === 'ArrowDown') {
    if (!list.length) return
    event.preventDefault()
    const idx = list.findIndex(i => i.name === selectedTicket.value?.name)
    const next = list[(idx + 1) % list.length]
    if (next) selectedName.value = next.name
    return
  }
  if (key === 'k' || event.key === 'ArrowUp') {
    if (!list.length) return
    event.preventDefault()
    const idx = list.findIndex(i => i.name === selectedTicket.value?.name)
    const prev = list[(idx - 1 + list.length) % list.length]
    if (prev) selectedName.value = prev.name
    return
  }
  if (key === 'r') {
    event.preventDefault()
    visibility.value = 'public'
    void nextTick(() => composerEl.value?.focus())
    return
  }
  if (key === 'n') {
    event.preventDefault()
    visibility.value = 'internal'
    void nextTick(() => composerEl.value?.focus())
    return
  }
  if (key === 'e' && selectedTicket.value) {
    event.preventDefault()
    const next: TicketStatus = isOpenStatus(selectedTicket.value.status) ? 'resolved' : 'open'
    void handleStatusChange(next)
    return
  }
  if (key === '/') {
    event.preventDefault()
    searchEl.value?.focus()
    return
  }
  if (event.key === '?') {
    event.preventDefault()
    shortcutsOpen.value = !shortcutsOpen.value
    return
  }
  if (event.key === 'Escape' && shortcutsOpen.value) {
    event.preventDefault()
    shortcutsOpen.value = false
  }
}

// Create ticket modal
function openCreateModal(): void {
  createError.value = null
  form.name = ''
  form.nameTouched = false
  form.queueRef = queues.value[0]?.metadata.name ?? ''
  form.subject = ''
  form.requesterEmail = ''
  form.requesterName = ''
  form.priority = 'normal'
  form.assignee = ''
  form.tags = ''
  form.description = ''
  createOpen.value = true
}

watch(
  () => form.subject,
  subject => {
    if (!form.nameTouched) {
      const slug = slugifyName(subject, 'ticket')
      form.name = slug.startsWith('tkt-') ? slug : `tkt-${slug}`.slice(0, 56).replace(/-+$/, '')
    }
  },
)

async function submitTicket(): Promise<void> {
  createError.value = null
  const name = form.name.trim()
  const queueRef = form.queueRef.trim()
  const subject = form.subject.trim()
  const requesterEmail = form.requesterEmail.trim()

  if (!queueRef) {
    createError.value = 'Select a SupportQueue before creating a ticket.'
    return
  }
  if (!subject) {
    createError.value = 'Subject is required.'
    return
  }
  if (!requesterEmail || !requesterEmail.includes('@')) {
    createError.value = 'Valid requester email is required.'
    return
  }
  if (!NAME_PATTERN.test(name)) {
    createError.value = 'Resource name must be lowercase alphanumeric with hyphens (DNS-1123).'
    return
  }

  creating.value = true
  try {
    const ticket = newTicket(name, {
      queueRef,
      subject,
      requesterEmail,
      ...(form.requesterName.trim() ? { requesterName: form.requesterName.trim() } : {}),
      priority: form.priority,
      status: 'open',
      ...(form.assignee.trim() ? { assignee: form.assignee.trim() } : {}),
      ...(parseTags(form.tags).length ? { tags: parseTags(form.tags) } : {}),
      ...(form.description.trim() ? { description: form.description.trim() } : {}),
    })
    await props.api.createTicket(ticket)
    createOpen.value = false
    toast('ok', `Ticket "${subject}" created`)
    await load(true)
    selectedName.value = name
  } catch (err) {
    createError.value = errorMessage(err)
  } finally {
    creating.value = false
  }
}

async function handleSeedDemo(): Promise<void> {
  seeding.value = true
  try {
    const res = await seedDemoWorkspace(props.api)
    await load(true)
    if (res.queuesCreated + res.macrosCreated + res.ticketsCreated + res.messagesAdded === 0) {
      toast('info', 'Demo workspace is already seeded')
    } else {
      toast('ok', `Seeded ${res.queuesCreated} queues, ${res.macrosCreated} macros, ${res.ticketsCreated} tickets`)
    }
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    seeding.value = false
  }
}

function sendCopilotPrompt(text: string): void {
  const t = selectedTicket.value
  const contextPrefix = t
    ? `Ticket ${t.name} ("${t.subject}", requester: ${t.requesterEmail}, priority: ${t.priority}, status: ${t.status}): `
    : ''
  void copilotThread.send(`${contextPrefix}${text}`)
}

onMounted(() => {
  props.ctx.setFullBleed?.(true)
  window.addEventListener('keydown', onGlobalKeydown)
  tickTimer = setInterval(() => { nowTick.value = new Date() }, 30_000)
  if (workspaceEl.value && typeof ResizeObserver !== 'undefined') {
    const applyWidth = (w: number) => {
      const compact = w > 0 && w < 1120
      if (compact && !isCompactContainer.value) {
        showContextRail.value = false
      } else if (!compact && isCompactContainer.value) {
        showContextRail.value = true
      }
      isCompactContainer.value = compact
    }
    applyWidth(workspaceEl.value.getBoundingClientRect().width)
    wsResizeObserver = new ResizeObserver(entries => {
      const w = entries[0]?.contentRect.width ?? 0
      applyWidth(w)
    })
    wsResizeObserver.observe(workspaceEl.value)
  } else if (typeof window !== 'undefined' && window.innerWidth < 1340) {
    isCompactContainer.value = true
    showContextRail.value = false
  }
  void load()
  void loadOptionalIntegrations()
  syncViewState()
})

onBeforeUnmount(() => {
  wsResizeObserver?.disconnect()
  wsResizeObserver = null
  props.ctx.setFullBleed?.(false)
  props.ctx.publishViewState?.(null)
  window.removeEventListener('keydown', onGlobalKeydown)
  if (tickTimer) clearInterval(tickTimer)
})

useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: props.api.watchAll() }),
  () => { void load(true) },
)
</script>

<template>
  <div ref="workspaceEl" class="hd-workspace">
    <!-- Top Bar -->
    <header class="hd-topbar">
      <div class="hd-topbar__left">
        <div class="hd-brand">
          <span class="hd-brand__mark" aria-hidden="true">
            <Headphones :size="13" :stroke-width="2.1" />
          </span>
          <span>Helpdesk</span>
        </div>

        <nav class="hd-topnav" aria-label="Helpdesk sections">
          <a
            class="hd-topnav__link is-active"
            :href="href(routePath({ page: 'inbox' }))"
            @click="go(routePath({ page: 'inbox' }), $event)"
          >Inbox</a>
          <a
            class="hd-topnav__link"
            :href="href(routePath({ page: 'queues' }))"
            @click="go(routePath({ page: 'queues' }), $event)"
          >Queues</a>
          <a
            class="hd-topnav__link"
            :href="href(routePath({ page: 'macros' }))"
            @click="go(routePath({ page: 'macros' }), $event)"
          >Macros</a>
          <a
            class="hd-topnav__link"
            :href="href(routePath({ page: 'metrics' }))"
            @click="go(routePath({ page: 'metrics' }), $event)"
          >Metrics</a>
        </nav>

        <div class="hd-topbar-search">
          <Search class="hd-topbar-search__icon" :size="13" :stroke-width="1.8" aria-hidden="true" />
          <input
            ref="searchEl"
            v-model="searchQuery"
            type="search"
            class="k-input"
            aria-label="Search tickets"
            placeholder="Search tickets…"
          >
          <span class="hd-kbd" aria-hidden="true">/</span>
        </div>
      </div>

      <div class="hd-topbar__right">
        <div v-if="integrations" class="hd-int-dots" :title="`${connectedCount} of 6 integrations connected`">
          <span class="hd-dot" :class="integrations.factory.available ? 'hd-dot--on' : 'hd-dot--off'" title="Factory" />
          <span class="hd-dot" :class="integrations.planner.available ? 'hd-dot--on' : 'hd-dot--off'" title="Planner" />
          <span class="hd-dot" :class="integrations.worksuite.available ? 'hd-dot--on' : 'hd-dot--off'" title="Worksuite" />
          <span class="hd-dot" :class="integrations.code.available ? 'hd-dot--on' : 'hd-dot--off'" title="Code" />
          <span class="hd-dot" :class="integrations.agents.available ? 'hd-dot--on' : 'hd-dot--off'" title="Agents" />
          <span class="hd-dot" :class="crm?.available ? 'hd-dot--on' : 'hd-dot--off'" title="CRM" />
          <span class="hd-num">{{ connectedCount }}/6 live</span>
        </div>

        <button
          type="button"
          class="k-btn k-btn--ghost hd-btn-sm"
          :class="{ 'is-active': copilotOpen }"
          @click="copilotOpen = !copilotOpen"
        >
          <Bot :size="13" :stroke-width="1.9" aria-hidden="true" />
          Copilot
        </button>

        <button
          type="button"
          class="k-btn k-btn--ghost hd-icon-btn"
          :disabled="filteredItems.length === 0"
          title="Export current view to CSV"
          aria-label="Export inbox CSV"
          @click="exportInboxCSV"
        >
          <Download :size="13" :stroke-width="1.8" aria-hidden="true" />
        </button>

        <button
          type="button"
          class="k-btn k-btn--ghost hd-icon-btn"
          title="Keyboard shortcuts (?)"
          aria-label="Keyboard shortcuts"
          :aria-expanded="shortcutsOpen"
          @click="shortcutsOpen = !shortcutsOpen"
        >
          <HelpCircle :size="13" :stroke-width="1.8" aria-hidden="true" />
        </button>

        <button
          type="button"
          class="k-btn k-btn--ghost hd-icon-btn"
          :disabled="loading"
          title="Refresh inbox"
          aria-label="Refresh inbox"
          @click="load(true); loadOptionalIntegrations(true)"
        >
          <RefreshCw :size="13" :stroke-width="1.8" aria-hidden="true" />
        </button>

        <button
          v-if="items.length === 0"
          type="button"
          class="k-btn k-btn--ghost hd-btn-sm"
          :disabled="seeding"
          @click="handleSeedDemo"
        >
          <Sparkles :size="13" :stroke-width="1.8" aria-hidden="true" />
          {{ seeding ? 'Seeding…' : 'Seed Demo' }}
        </button>

        <button
          type="button"
          class="k-btn k-btn--primary hd-btn-sm"
          @click="openCreateModal"
        >
          <Plus :size="13" :stroke-width="2" aria-hidden="true" />
          New Ticket
        </button>
      </div>
    </header>

    <!-- 3-Pane (+ optional Context Rail) Body -->
    <div class="hd-panes" :class="{ 'hd-panes--no-context': !showContextRail }">
      <!-- Pane 1: Saved Views & Queues Rail -->
      <aside class="hd-pane-rail" aria-label="Saved views and queues">
        <div class="hd-rail-group">
          <div class="hd-rail-heading">Views</div>
          <button
            v-for="view in savedViews"
            :key="view.id"
            type="button"
            class="hd-rail-item"
            :class="{ 'is-active': !activeQueue && activeView === view.id }"
            @click="selectView(view.id)"
          >
            <span class="hd-rail-item__label">
              <component :is="view.icon" :size="13" :stroke-width="1.8" aria-hidden="true" />
              <span>{{ view.label }}</span>
            </span>
            <span class="hd-rail-count" :class="{ 'hd-rail-count--danger': view.danger }">
              {{ view.count }}
            </span>
          </button>
        </div>

        <div class="hd-rail-group">
          <div class="hd-rail-heading">Queues</div>
          <div v-if="queues.length === 0" class="hd-muted" style="padding: 4px 8px;">
            No queues yet
          </div>
          <button
            v-for="q in queues"
            :key="q.metadata.name"
            type="button"
            class="hd-rail-item"
            :class="{ 'is-active': activeQueue === q.metadata.name }"
            @click="selectQueue(q.metadata.name)"
          >
            <div style="display: flex; flex-direction: column; min-width: 0; gap: 1px;">
              <span class="hd-rail-item__label">
                <Layers :size="12" :stroke-width="1.8" aria-hidden="true" />
                <span class="hd-truncate">{{ q.spec?.displayName || q.metadata.name }}</span>
              </span>
              <span class="hd-rail-sub">
                {{ formatDuration(q.spec?.firstResponseSLASeconds) }} / {{ formatDuration(q.spec?.resolutionSLASeconds) }}
              </span>
            </div>
            <span class="hd-rail-count">{{ queueOpenCount(q.metadata.name) }}</span>
          </button>
        </div>

        <div class="hd-rail-shortcuts" aria-label="Keyboard shortcuts">
          <span class="hd-shortcut-pair"><span class="hd-kbd">j/k</span> Move</span>
          <span class="hd-shortcut-pair"><span class="hd-kbd">r</span> Reply</span>
          <span class="hd-shortcut-pair"><span class="hd-kbd">n</span> Note</span>
          <span class="hd-shortcut-pair"><span class="hd-kbd">e</span> Resolve</span>
        </div>
      </aside>

      <!-- Pane 2: Scrollable Ticket List -->
      <section class="hd-pane-list" aria-label="Ticket list">
        <div class="hd-list-head">
          <div class="hd-row" style="gap: 6px; min-width: 0;">
            <input
              v-if="filteredItems.length > 0"
              type="checkbox"
              class="hd-bulk-check"
              :checked="allVisibleSelected"
              aria-label="Select all visible tickets"
              @change="toggleSelectAllVisible"
            >
            <h2 class="hd-list-head__title hd-truncate">{{ activeListTitle }}</h2>
          </div>
          <span class="hd-rail-count">{{ filteredItems.length }}</span>
        </div>

        <!-- Live SLA Breach Summary Banner -->
        <button
          v-if="viewCounts.slaRisk > 0 && (activeQueue || activeView !== 'sla-risk')"
          type="button"
          class="hd-sla-alert-banner"
          :aria-label="`Filter to ${viewCounts.slaRisk} tickets at SLA risk`"
          @click="selectView('sla-risk')"
        >
          <span class="hd-row" style="gap: 5px; min-width: 0;">
            <AlertTriangle :size="12" :stroke-width="2" aria-hidden="true" />
            <span class="hd-truncate hd-num">
              {{ viewCounts.slaRisk }} ticket{{ viewCounts.slaRisk === 1 ? '' : 's' }} at SLA risk
            </span>
          </span>
          <span class="hd-sla-alert-banner__cta">View</span>
        </button>

        <!-- Compact Bulk Triage Bar -->
        <div v-if="bulkSelected.length > 0" class="hd-bulk-bar" role="region" aria-label="Bulk ticket actions">
          <div class="hd-row hd-row--between" style="gap: 6px;">
            <strong class="hd-num" style="font-size: 11.5px;">{{ bulkSelected.length }} selected</strong>
            <div class="hd-row" style="gap: 4px;">
              <button
                type="button"
                class="k-btn k-btn--primary hd-btn-xs"
                :disabled="bulkBusy"
                @click="runBulkResolve"
              >
                <CheckCircle2 :size="11" aria-hidden="true" />
                Resolve
              </button>
              <button
                type="button"
                class="k-btn k-btn--ghost hd-btn-xs"
                :disabled="bulkBusy"
                aria-label="Clear selection"
                @click="clearBulkSelection"
              >
                Clear
              </button>
            </div>
          </div>
          <div class="hd-row" style="gap: 4px;">
            <input
              v-model="bulkAssignee"
              type="text"
              class="k-input"
              style="flex: 1; min-width: 0; height: 25px; font-size: 11.5px;"
              placeholder="Assign owner…"
              aria-label="Bulk assign owner"
              @keydown.enter="runBulkAssign"
            >
            <button
              type="button"
              class="k-btn k-btn--ghost hd-btn-xs"
              :disabled="bulkBusy"
              @click="runBulkAssign"
            >
              Assign
            </button>
          </div>
        </div>

        <div class="hd-list-filters" role="group" aria-label="Filter by priority">
          <button
            type="button"
            class="hd-chip-filter"
            :class="{ 'is-active': priorityFilter === '' }"
            @click="priorityFilter = ''"
          >All</button>
          <button
            v-for="p in ['urgent', 'high', 'normal', 'low']"
            :key="p"
            type="button"
            class="hd-chip-filter"
            :class="{ 'is-active': priorityFilter === p }"
            @click="priorityFilter = priorityFilter === p ? '' : p"
          >{{ ticketPriorityLabel(p) }}</button>
        </div>

        <div v-if="error" class="hd-empty" style="margin: 12px;">
          <p class="hd-empty__title">Failed to load inbox</p>
          <p class="hd-empty__body">{{ error }}</p>
          <button type="button" class="k-btn k-btn--ghost hd-btn-sm" @click="load()">Retry</button>
        </div>

        <div v-else-if="!loaded" class="hd-muted" style="padding: 20px; text-align: center;">
          Loading conversations…
        </div>

        <div v-else-if="filteredItems.length === 0" class="hd-empty" style="margin: 12px;">
          <p class="hd-empty__title">{{ items.length === 0 ? 'Inbox is empty' : 'No tickets in this view' }}</p>
          <p class="hd-empty__body">
            {{
              items.length === 0
                ? 'Seed sample queues, macros, and tickets to explore the 3-pane support desk.'
                : 'Switch saved view or clear your search/priority filters.'
            }}
          </p>
          <button
            v-if="items.length === 0"
            type="button"
            class="k-btn k-btn--primary hd-btn-sm"
            :disabled="seeding"
            @click="handleSeedDemo"
          >
            <Sparkles :size="13" aria-hidden="true" />
            Seed Demo Workspace
          </button>
        </div>

        <div v-else class="hd-list-scroll" role="listbox" aria-label="Tickets">
          <button
            v-for="item in filteredItems"
            :key="item.name"
            type="button"
            role="option"
            :aria-selected="selectedTicket?.name === item.name"
            class="hd-ticket-row"
            :class="{
              'is-selected': selectedTicket?.name === item.name,
              'is-unread': isOpenStatus(item.status) && !item.firstResponseAt,
            }"
            @click="selectedName = item.name"
          >
            <div class="hd-ticket-row__top">
              <span class="hd-ticket-row__who">
                <input
                  type="checkbox"
                  class="hd-bulk-check"
                  :checked="bulkSelectedSet.has(item.name)"
                  :aria-label="`Select ticket ${item.name}`"
                  @click.stop="toggleBulkItem(item.name)"
                >
                <span class="hd-prio-dot" :class="`hd-prio-dot--${item.priority}`" :title="ticketPriorityLabel(item.priority)" />
                <span class="hd-truncate">{{ item.requesterName || item.requesterEmail }}</span>
              </span>
              <span class="hd-muted hd-num" style="flex-shrink: 0;">
                {{ formatRelativeTime(item.lastMessageAt || item.createdAt, nowTick) }}
              </span>
            </div>

            <div class="hd-ticket-row__subject">{{ item.subject }}</div>
            <div v-if="item.description" class="hd-ticket-row__snippet">{{ item.description }}</div>

            <div class="hd-ticket-row__foot">
              <span class="hd-sla-pill" :class="`hd-sla-pill--${ticketSLAUrgency(item, nowTick)}`">
                <Clock :size="10" :stroke-width="2" aria-hidden="true" />
                <template v-if="!isOpenStatus(item.status)">
                  {{ item.slaBreached ? 'Breached' : 'Met' }}
                </template>
                <template v-else>
                  {{ ticketActiveDueAt(item).label }} {{ formatCompactCountdown(ticketActiveDueAt(item).dueAt, nowTick) }}
                </template>
              </span>

              <span class="hd-row" style="gap: 4px;">
                <span v-if="item.factoryWorkItem" class="hd-mini-badge" title="Escalated to Factory">WI</span>
                <span v-if="item.worksuiteDoc" class="hd-mini-badge" title="KB Doc published">KB</span>
                <span v-if="item.plannerIssue" class="hd-mini-badge" title="Planner issue linked">{{ item.plannerIssue }}</span>
                <span class="hd-muted hd-num hd-row" style="gap: 2px;">
                  <MessageSquare :size="11" aria-hidden="true" />
                  {{ item.messageCount }}
                </span>
              </span>
            </div>
          </button>
        </div>
      </section>

      <!-- Pane 3: Live Conversation Thread + Segmented Composer -->
      <main class="hd-pane-thread" aria-label="Conversation thread">
        <template v-if="selectedTicket">
          <div class="hd-thread-header">
            <div class="hd-row hd-row--between" style="gap: 8px; align-items: flex-start;">
              <div style="min-width: 0; flex: 1;">
                <h1 class="hd-thread-header__title hd-truncate">{{ selectedTicket.subject }}</h1>
                <div class="hd-thread-meta">
                  <span class="hd-mono hd-muted hd-thread-slug">{{ selectedTicket.name }}</span>
                  <span class="hd-muted">·</span>
                  <span class="hd-muted hd-truncate">{{ queueDisplay(selectedTicket.queueRef) }}</span>
                  <StatusBadge
                    :status="ticketPriorityLabel(selectedTicket.priority)"
                    :tone="ticketPriorityTone(selectedTicket.priority)"
                  />
                </div>
              </div>

              <div class="hd-row" style="flex-shrink: 0; gap: 5px;">
                <button
                  type="button"
                  class="k-btn k-btn--ghost hd-btn-xs"
                  :disabled="savingControl"
                  @click="handleStatusChange(isOpenStatus(selectedTicket.status) ? 'resolved' : 'open')"
                >
                  <CheckCircle2 :size="12" :stroke-width="1.9" aria-hidden="true" />
                  {{ isOpenStatus(selectedTicket.status) ? 'Resolve' : 'Reopen' }}
                </button>
                <a
                  class="k-btn k-btn--ghost hd-icon-btn"
                  :href="href(routePath({ page: 'ticket', name: selectedTicket.name }))"
                  title="Open full ticket page"
                  aria-label="Open full ticket page"
                  @click="go(routePath({ page: 'ticket', name: selectedTicket.name }), $event)"
                >
                  <ExternalLink :size="13" :stroke-width="1.8" aria-hidden="true" />
                </a>
                <button
                  type="button"
                  class="k-btn k-btn--ghost hd-icon-btn"
                  :title="showContextRail ? 'Hide context rail' : 'Show context rail'"
                  :aria-label="showContextRail ? 'Hide context rail' : 'Show context rail'"
                  @click="showContextRail = !showContextRail"
                >
                  <PanelRightClose v-if="showContextRail" :size="14" :stroke-width="1.8" aria-hidden="true" />
                  <PanelRightOpen v-else :size="14" :stroke-width="1.8" aria-hidden="true" />
                </button>
              </div>
            </div>

            <div class="hd-thread-controls">
              <div class="hd-row hd-row--wrap" style="gap: 6px; min-width: 0; flex: 1;">
                <div style="width: 108px; flex-shrink: 0;">
                  <FormSelect
                    :model-value="selectedTicket.status"
                    :options="statusOptions"
                    aria-label="Status"
                    size="sm"
                    :disabled="savingControl"
                    @update:model-value="handleStatusChange"
                  />
                </div>
                <div style="width: 100px; flex-shrink: 0;">
                  <FormSelect
                    :model-value="selectedTicket.priority"
                    :options="priorityOptions"
                    aria-label="Priority"
                    size="sm"
                    :disabled="savingControl"
                    @update:model-value="handlePriorityChange"
                  />
                </div>
                <div style="width: 184px; flex-shrink: 0;">
                  <FormSelect
                    :model-value="selectedTicket.queueRef"
                    :options="compactQueueOptions"
                    aria-label="Transfer queue"
                    size="sm"
                    :disabled="savingControl || compactQueueOptions.length === 0"
                    @update:model-value="handleQueueChange"
                  />
                </div>
                <div class="hd-row" style="gap: 4px; min-width: 0; flex: 1 1 160px; max-width: 240px;">
                  <input
                    v-model="assigneeDraft"
                    type="text"
                    class="k-input"
                    style="width: 100%; min-width: 0; flex: 1; height: 28px; font-size: 12px;"
                    placeholder="Assign owner…"
                    aria-label="Assignee"
                    @keydown.enter="saveAssignee"
                  >
                  <button
                    type="button"
                    class="k-btn k-btn--ghost hd-btn-xs"
                    style="flex-shrink: 0;"
                    :disabled="savingControl"
                    @click="saveAssignee"
                  >Assign</button>
                </div>
              </div>

              <div v-if="selectedTicket.tags?.length" class="hd-tags">
                <span v-for="tag in selectedTicket.tags.slice(0, 4)" :key="tag" class="hd-tag">{{ tag }}</span>
              </div>
            </div>
          </div>

          <div class="hd-thread-scroll">
            <!-- Initial Customer Request -->
            <article class="hd-thread-origin">
              <div class="hd-thread-origin__head">
                <div class="hd-message__author" style="flex: 1 1 180px;">
                  <span class="hd-avatar" aria-hidden="true">
                    {{ initialsFor(selectedTicket.requesterName, selectedTicket.requesterEmail) }}
                  </span>
                  <span class="hd-truncate">{{ selectedTicket.requesterName || selectedTicket.requesterEmail }}</span>
                  <span class="hd-muted hd-truncate">{{ selectedTicket.requesterEmail }}</span>
                </div>
                <span style="flex-shrink: 0; white-space: nowrap;">
                  <ResourceTimestamp :value="selectedTicket.createdAt" label="Created" :interactive="false" />
                </span>
              </div>
              <p class="hd-message__body">{{ selectedTicket.description || selectedTicket.subject }}</p>
            </article>

            <div v-if="threadLoading && messages.length === 0" class="hd-muted" style="text-align: center; padding: 12px;">
              Loading thread…
            </div>

            <article
              v-for="msg in messages"
              :key="msg.id"
              class="hd-message"
              :class="msg.visibility === 'internal' ? 'hd-message--internal' : 'hd-message--public'"
            >
              <header class="hd-message__head">
                <div class="hd-message__author" style="flex: 1 1 160px;">
                  <span
                    class="hd-avatar"
                    :class="{ 'hd-avatar--agent': msg.author !== selectedTicket.requesterEmail }"
                    aria-hidden="true"
                  >
                    {{
                      msg.author === selectedTicket.requesterEmail
                        ? initialsFor(selectedTicket.requesterName, msg.author)
                        : initialsFor(undefined, msg.author)
                    }}
                  </span>
                  <span class="hd-truncate">{{ msg.author }}</span>
                  <span
                    v-if="msg.visibility === 'internal'"
                    class="hd-visibility-pill hd-visibility-pill--internal"
                  >
                    <Lock :size="10" :stroke-width="2" aria-hidden="true" />
                    Internal Note
                  </span>
                  <span
                    v-else-if="msg.author === selectedTicket.requesterEmail"
                    class="hd-mini-badge"
                  >
                    Customer
                  </span>
                  <span
                    v-else
                    class="hd-visibility-pill hd-visibility-pill--public"
                  >
                    <Eye :size="10" :stroke-width="2" aria-hidden="true" />
                    Public Reply
                  </span>
                  <span v-if="msg.macroRef" class="hd-slug-pill">/{{ msg.macroRef }}</span>
                </div>
                <span style="flex-shrink: 0; white-space: nowrap;">
                  <ResourceTimestamp :value="msg.createdAt" label="Sent" :interactive="false" />
                </span>
              </header>
              <p class="hd-message__body">{{ msg.body }}</p>
            </article>
          </div>

          <!-- Docked Composer -->
          <div class="hd-composer-dock">
            <!-- Floating `/` Slash-Command Macro Picker -->
            <div v-if="macroMenuOpen" class="hd-macro-popover" role="listbox" aria-label="Reply macros">
              <div class="hd-macro-popover__head">
                <span>Macros matching /{{ macroQuery }}</span>
                <span>Enter to insert · Esc close</span>
              </div>
              <div v-if="filteredMacros.length === 0" class="hd-muted" style="padding: 8px;">
                No matching macros found.
              </div>
              <button
                v-for="(m, idx) in filteredMacros"
                :key="m.metadata.name"
                type="button"
                class="hd-macro-option"
                :class="{ 'is-active': idx === macroHighlight }"
                @mouseenter="macroHighlight = idx"
                @click="insertMacro(m)"
              >
                <div class="hd-row hd-row--between">
                  <span style="font-weight: 600; font-size: 12.5px;">{{ m.spec?.title || m.metadata.name }}</span>
                  <span class="hd-row" style="gap: 4px;">
                    <span class="hd-slug-pill">/{{ m.metadata.name }}</span>
                    <StatusBadge
                      v-if="m.spec?.setStatus"
                      :status="`→ ${ticketStatusLabel(m.spec.setStatus)}`"
                      :tone="ticketStatusTone(m.spec.setStatus)"
                    />
                  </span>
                </div>
                <span class="hd-muted hd-truncate">{{ m.spec?.body }}</span>
              </button>
            </div>

            <div class="hd-composer-box" :class="{ 'hd-composer-box--internal': visibility === 'internal' }">
              <div class="hd-row hd-row--between">
                <div class="hd-segmented" role="group" aria-label="Reply visibility">
                  <button
                    type="button"
                    class="hd-segmented__btn"
                    :class="{ 'is-active': visibility === 'public' }"
                    @click="visibility = 'public'"
                  >
                    <Eye :size="12" :stroke-width="1.8" aria-hidden="true" />
                    Public Reply
                  </button>
                  <button
                    type="button"
                    class="hd-segmented__btn"
                    :class="{ 'is-active is-active-internal': visibility === 'internal' }"
                    @click="visibility = 'internal'"
                  >
                    <Lock :size="12" :stroke-width="1.8" aria-hidden="true" />
                    Internal Note
                  </button>
                </div>

                <div class="hd-row" style="gap: 6px;">
                  <span v-if="attachedMacro" class="hd-slug-pill">
                    /{{ attachedMacro.metadata.name }}
                    <button
                      type="button"
                      style="border: none; background: transparent; color: inherit; cursor: pointer; padding: 0 0 0 4px;"
                      aria-label="Detach macro"
                      @click="attachedMacro = null"
                    >×</button>
                  </span>
                  <button
                    type="button"
                    class="k-btn k-btn--ghost hd-btn-xs"
                    @click="toggleMacroMenu"
                  >
                    <Slash :size="11" :stroke-width="2" aria-hidden="true" />
                    Macro
                  </button>
                </div>
              </div>

              <textarea
                ref="composerEl"
                v-model="composerBody"
                class="hd-composer-textarea"
                :placeholder="
                  visibility === 'internal'
                    ? 'Add an internal note (hidden from customer). Type / for macros…'
                    : 'Reply to customer. Type / for macros…'
                "
                aria-label="Composer message"
                @input="onComposerInput"
                @keydown="onComposerKeydown"
              />

              <div class="hd-row hd-row--between" style="flex-wrap: wrap; gap: 6px;">
                <span class="hd-muted" style="white-space: nowrap;">
                  <template v-if="visibility === 'internal'">
                    Agents only · preserves FRT
                  </template>
                  <template v-else>
                    <span class="hd-kbd">⌘⏎</span> send · <span class="hd-kbd">/</span> macros
                  </template>
                </span>
                <button
                  type="button"
                  class="k-btn k-btn--primary hd-btn-sm"
                  style="flex-shrink: 0;"
                  :disabled="sending || !composerBody.trim()"
                  @click="sendReply"
                >
                  <Send :size="12" :stroke-width="1.9" aria-hidden="true" />
                  {{ sending ? 'Sending…' : visibility === 'internal' ? 'Add Note' : 'Send Reply' }}
                </button>
              </div>
            </div>
          </div>
        </template>

        <div v-else class="hd-empty" style="margin: auto; max-width: 420px;">
          <Headphones :size="24" :stroke-width="1.5" aria-hidden="true" />
          <p class="hd-empty__title">Select a conversation</p>
          <p class="hd-empty__body">
            Choose a ticket from the list or press <span class="hd-kbd">j</span> / <span class="hd-kbd">k</span> to navigate.
          </p>
        </div>
      </main>

      <!-- Pane 4: Collapsible Right Context Rail (inline >= 1120px, slide-over overlay < 1120px) -->
      <div
        v-if="showContextRail && isCompactContainer && selectedTicket"
        class="hd-context-backdrop"
        @click="showContextRail = false"
      />
      <aside v-if="showContextRail && selectedTicket" class="hd-pane-context" aria-label="Ticket context">
        <div v-if="isCompactContainer" class="hd-row hd-row--between" style="padding-bottom: 2px;">
          <strong style="font-size: 12px; color: var(--color-text-secondary, #565975);">Ticket Context</strong>
          <button
            type="button"
            class="k-btn k-btn--ghost hd-icon-btn"
            aria-label="Close context rail"
            @click="showContextRail = false"
          >
            <X :size="14" aria-hidden="true" />
          </button>
        </div>
        <!-- SLA Timers -->
        <section class="hd-ctx-section" aria-label="SLA Timers">
          <h3 class="hd-ctx-section__title">
            <span>SLA Timers</span>
            <span class="hd-sla-pill" :class="`hd-sla-pill--${ticketSLAUrgency(selectedTicket, nowTick)}`">
              {{
                selectedTicket.slaBreached
                  ? 'Breached'
                  : isOpenStatus(selectedTicket.status)
                    ? 'Active'
                    : 'Met'
              }}
            </span>
          </h3>

          <div class="hd-stack--tight" style="display: flex; flex-direction: column;">
            <div class="hd-row hd-row--between" style="font-size: 11.5px;">
              <span class="hd-secondary">First Response</span>
              <span class="hd-num" style="font-weight: 600;">
                {{
                  selectedTicket.firstResponseAt
                    ? 'Responded'
                    : formatSLACountdown(selectedTicket.firstResponseDueAt, nowTick)
                }}
              </span>
            </div>
            <div class="hd-sla-bar-track">
              <div
                class="hd-sla-bar-fill"
                :class="slaBarClass(selectedTicket, 'frt')"
                :style="{ width: `${slaProgressPct(selectedTicket.createdAt, selectedTicket.firstResponseDueAt, selectedTicket.firstResponseAt)}%` }"
              />
            </div>
          </div>

          <div class="hd-stack--tight" style="display: flex; flex-direction: column;">
            <div class="hd-row hd-row--between" style="font-size: 11.5px;">
              <span class="hd-secondary">Resolution</span>
              <span class="hd-num" style="font-weight: 600;">
                {{
                  selectedTicket.resolvedAt
                    ? 'Resolved'
                    : formatSLACountdown(selectedTicket.resolutionDueAt, nowTick)
                }}
              </span>
            </div>
            <div class="hd-sla-bar-track">
              <div
                class="hd-sla-bar-fill"
                :class="slaBarClass(selectedTicket, 'res')"
                :style="{ width: `${slaProgressPct(selectedTicket.createdAt, selectedTicket.resolutionDueAt, selectedTicket.resolvedAt)}%` }"
              />
            </div>
          </div>
        </section>

        <!-- CRM Customer Card + Factory / Worksuite / Planner + Code PRs -->
        <TicketIntegrationsPanel
          :api="api"
          :ctx="ctx"
          :ticket="selectedTicket"
          :integrations="integrations"
          :crm="crm"
          @updated="onTicketUpdated"
          @refresh="load(true); loadOptionalIntegrations(true)"
        />

        <!-- Requester Ticket History -->
        <section class="hd-ctx-section" aria-label="Requester Ticket History">
          <h3 class="hd-ctx-section__title">
            <span>Requester History</span>
            <span class="hd-num hd-muted">{{ requesterHistory.length }}</span>
          </h3>
          <div v-if="requesterHistory.length === 0" class="hd-muted">
            No other tickets from this requester.
          </div>
          <div v-else class="hd-stack--tight" style="display: flex; flex-direction: column;">
            <button
              v-for="hist in requesterHistory"
              :key="hist.name"
              type="button"
              class="hd-history-row"
              :aria-label="`Open ticket ${hist.subject}`"
              @click="jumpToTicket(hist.name)"
            >
              <span class="hd-row" style="gap: 6px; min-width: 0;">
                <span class="hd-prio-dot" :class="`hd-prio-dot--${hist.priority}`" aria-hidden="true" />
                <span class="hd-truncate" style="font-weight: 500;">{{ hist.subject }}</span>
              </span>
              <span class="hd-row hd-row--between" style="font-size: 10.5px; color: var(--color-text-muted, #60637b);">
                <span class="hd-mono">{{ hist.status }}</span>
                <span class="hd-num">{{ formatRelativeTime(hist.lastMessageAt || hist.createdAt, nowTick) }}</span>
              </span>
            </button>
          </div>
        </section>

        <!-- Queue & CSAT Quick Edit -->
        <section class="hd-ctx-section" aria-label="Ticket Properties">
          <h3 class="hd-ctx-section__title"><span>Queue &amp; CSAT</span></h3>
          <FormSelect
            :model-value="selectedTicket.queueRef"
            :options="compactQueueOptions"
            aria-label="Queue"
            size="sm"
            :disabled="savingControl || compactQueueOptions.length === 0"
            @update:model-value="handleQueueChange"
          />
          <div class="hd-csat-stars" role="group" aria-label="CSAT Rating">
            <button
              v-for="score in [1, 2, 3, 4, 5]"
              :key="score"
              type="button"
              class="hd-star-btn"
              :class="{ 'is-selected': (selectedTicket.csatRating ?? 0) >= score }"
              :aria-label="`Rate ${score} out of 5`"
              @click="rateTicket(score)"
            >
              <Star :size="13" :stroke-width="1.8" aria-hidden="true" />
            </button>
            <span v-if="selectedTicket.csatRating" class="hd-muted hd-num" style="margin-left: 4px;">
              {{ selectedTicket.csatRating }}/5
            </span>
          </div>
        </section>
      </aside>
    </div>

    <!-- Keyboard Shortcuts Popover (?) -->
    <div v-if="shortcutsOpen" class="hd-shortcuts-backdrop" @click.self="shortcutsOpen = false">
      <div class="hd-shortcuts-popover" role="dialog" aria-label="Keyboard shortcuts">
        <div class="hd-row hd-row--between" style="margin-bottom: 8px;">
          <strong style="font-size: 13px;">Keyboard Shortcuts</strong>
          <button
            type="button"
            class="k-btn k-btn--ghost hd-icon-btn"
            aria-label="Close shortcuts"
            @click="shortcutsOpen = false"
          >
            <X :size="14" aria-hidden="true" />
          </button>
        </div>
        <div class="hd-shortcuts-grid">
          <span class="hd-shortcut-row"><span class="hd-kbd">j</span> / <span class="hd-kbd">↓</span> <span>Next ticket</span></span>
          <span class="hd-shortcut-row"><span class="hd-kbd">k</span> / <span class="hd-kbd">↑</span> <span>Previous ticket</span></span>
          <span class="hd-shortcut-row"><span class="hd-kbd">r</span> <span>Focus Public Reply</span></span>
          <span class="hd-shortcut-row"><span class="hd-kbd">n</span> <span>Focus Internal Note</span></span>
          <span class="hd-shortcut-row"><span class="hd-kbd">e</span> <span>Resolve / Reopen ticket</span></span>
          <span class="hd-shortcut-row"><span class="hd-kbd">/</span> <span>Search inbox / Insert macro</span></span>
          <span class="hd-shortcut-row"><span class="hd-kbd">⌘⏎</span> <span>Send reply or note</span></span>
          <span class="hd-shortcut-row"><span class="hd-kbd">?</span> <span>Toggle shortcuts dialog</span></span>
        </div>
      </div>
    </div>

    <!-- AI Triage Copilot Slide-Over Drawer -->
    <div
      v-if="copilotOpen"
      class="hd-copilot-backdrop"
      @click.self="copilotOpen = false"
    >
      <aside class="hd-copilot-drawer" role="dialog" aria-label="AI Triage Copilot">
        <header class="hd-copilot-drawer__head">
          <div class="hd-row" style="gap: 7px;">
            <Bot :size="15" :stroke-width="2" aria-hidden="true" />
            <strong style="font-size: 13px;">AI Triage Copilot</strong>
            <span v-if="selectedTicket" class="hd-slug-pill">{{ selectedTicket.name }}</span>
          </div>
          <button
            type="button"
            class="k-btn k-btn--ghost hd-icon-btn"
            aria-label="Close Copilot"
            @click="copilotOpen = false"
          >
            <X :size="15" aria-hidden="true" />
          </button>
        </header>

        <div v-if="integrations && !integrations.agents.available" class="hd-empty" style="margin: 16px;">
          <Bot :size="22" :stroke-width="1.6" aria-hidden="true" />
          <p class="hd-empty__title">Agents add-on unavailable</p>
          <p class="hd-empty__body">
            Bind <span class="hd-mono">agents.ai.railgrid.ai</span> in this workspace to enable live AI triage, reply drafting, and root-cause summaries.
          </p>
        </div>

        <div v-else class="hd-copilot-drawer__body">
          <AgentThread
            :thread="copilotThread"
            :framed="false"
            :hide-host-overlay="true"
            placeholder="Ask Copilot to triage, draft a reply, or escalate…"
            empty-title="Support Triage Copilot"
            empty-description="Uses your live ticket context and support-triage skill."
          >
            <template #header>
              <div class="hd-row hd-row--between" style="width: 100%; padding: 6px 10px;">
                <AgentPicker
                  :agents="workspaceAgents.agents.value"
                  v-model="workspaceAgents.selectedName.value"
                />
                <AgentSessionPicker :thread="copilotThread" />
              </div>
            </template>
            <template #empty="{ busy }">
              <div class="k-ai-thread__empty">
                <h2 class="k-ai-thread__empty-title">Triage this ticket</h2>
                <div class="k-ai-chip-row k-ai-chip-row--centered">
                  <button
                    type="button"
                    class="k-ai-chip"
                    :disabled="busy"
                    @click="sendCopilotPrompt('Draft an empathetic public reply acknowledging impact and next steps.')"
                  >Draft reply</button>
                  <button
                    type="button"
                    class="k-ai-chip"
                    :disabled="busy"
                    @click="sendCopilotPrompt('Summarize root cause and draft a Worksuite KB article outline.')"
                  >Summarize root cause</button>
                  <button
                    type="button"
                    class="k-ai-chip"
                    :disabled="busy"
                    @click="sendCopilotPrompt('Check SLA risk and recommend whether to escalate as a Draft Factory WorkItem.')"
                  >Check SLA &amp; escalate</button>
                </div>
              </div>
            </template>
          </AgentThread>
        </div>
      </aside>
    </div>

    <!-- New Ticket Modal -->
    <ModalDialog
      :open="createOpen"
      title="New Support Ticket"
      description="Route a customer inquiry into a SupportQueue with priority and SLA tracking."
      size="lg"
      :busy="creating"
      @close="createOpen = false"
      @update:open="createOpen = $event"
    >
      <div class="hd-stack hd-modal-scope">
        <div v-if="queues.length === 0" class="hd-empty">
          <p class="hd-empty__title">No SupportQueues found</p>
          <p class="hd-empty__body">
            Create a SupportQueue first or click Seed Demo to populate queues, macros, and tickets.
          </p>
        </div>

        <div class="hd-form-grid">
          <label class="hd-field">
            <span class="hd-field-label">Support Queue *</span>
            <FormSelect
              v-model="form.queueRef"
              :options="createQueueOptions"
              aria-label="Support Queue"
              placeholder="Select queue"
              :disabled="queues.length === 0"
            />
          </label>
          <label class="hd-field">
            <span class="hd-field-label">Priority</span>
            <FormSelect
              v-model="form.priority"
              :options="priorityOptions"
              aria-label="Ticket priority"
            />
          </label>
        </div>

        <label class="hd-field">
          <span class="hd-field-label">Subject *</span>
          <input
            v-model="form.subject"
            type="text"
            class="k-input"
            placeholder="e.g. SSO SAML assertion failing for eu-west workspace"
          >
        </label>

        <div class="hd-form-grid">
          <label class="hd-field">
            <span class="hd-field-label">Requester Email *</span>
            <input v-model="form.requesterEmail" type="email" class="k-input" placeholder="alex@customer.io">
          </label>
          <label class="hd-field">
            <span class="hd-field-label">Requester Name</span>
            <input v-model="form.requesterName" type="text" class="k-input" placeholder="Alex Rivera">
          </label>
        </div>

        <div class="hd-form-grid">
          <label class="hd-field">
            <span class="hd-field-label">Assignee</span>
            <input v-model="form.assignee" type="text" class="k-input" placeholder="Optional (defaults to queue owner)">
          </label>
          <label class="hd-field">
            <span class="hd-field-label">Tags (comma-separated)</span>
            <input v-model="form.tags" type="text" class="k-input" placeholder="auth, production, enterprise">
          </label>
        </div>

        <label class="hd-field">
          <span class="hd-field-label">Description</span>
          <textarea v-model="form.description" class="k-input hd-textarea" placeholder="Steps to reproduce or customer message…" />
        </label>

        <label class="hd-field">
          <span class="hd-field-label">Resource Name (DNS-1123)</span>
          <input v-model="form.name" type="text" class="k-input hd-mono" @input="form.nameTouched = true">
        </label>

        <p v-if="createError" class="hd-field-error" role="alert">{{ createError }}</p>
      </div>

      <template #footer>
        <button type="button" class="k-btn k-btn--ghost" :disabled="creating" @click="createOpen = false">Cancel</button>
        <button type="button" class="k-btn k-btn--primary" :disabled="creating || queues.length === 0" @click="submitTicket">
          {{ creating ? 'Creating…' : 'Create Ticket' }}
        </button>
      </template>
    </ModalDialog>
  </div>
</template>
