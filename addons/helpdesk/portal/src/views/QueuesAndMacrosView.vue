<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  Layers,
  MessageSquareText,
  Pencil,
  Plus,
  RefreshCw,
  Sparkles,
  Trash2,
} from 'lucide-vue-next'
import { computed, onMounted, reactive, ref, watch } from 'vue'
import {
  NAME_PATTERN,
  formatDuration,
  newReplyMacro,
  newSupportQueue,
  parseTags,
  resourceStatus,
  slugifyName,
  ticketStatusLabel,
  ticketStatusTone,
  type ReplyMacro,
  type SupportQueue,
  type TicketStatus,
} from '../addon'
import { errorMessage, type HelpdeskAPI } from '../api'
import type { AssistantEvent, HelpdeskContext } from '../context'
import { seedDemoWorkspace } from '../demo'
import { routePath } from '../routes'

const props = defineProps<{
  api: HelpdeskAPI
  ctx: HelpdeskContext
  section: 'queues' | 'macros'
  selectedName?: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{ 'dismiss-cited': [] }>()

const loaded = ref(false)
const loading = ref(false)
const refreshMode = ref<'foreground' | 'background'>('foreground')
const error = ref<string | null>(null)
const stale = ref(false)

const queues = ref<SupportQueue[]>([])
const macros = ref<ReplyMacro[]>([])
const seeding = ref(false)
const deletingName = ref<string | null>(null)

// Inline edit/create state for Queue modal
const queueModalOpen = ref(false)
const queueEditingName = ref<string | null>(null)
const savingQueue = ref(false)
const queueError = ref<string | null>(null)
const queueForm = reactive({
  displayName: '',
  name: '',
  nameTouched: false,
  description: '',
  defaultAssignee: '',
  firstResponseMinutes: '15',
  resolutionMinutes: '180',
  routingTags: '',
})

// Inline edit/create state for Macro modal (with live composer preview!)
const macroModalOpen = ref(false)
const macroEditingName = ref<string | null>(null)
const savingMacro = ref(false)
const macroError = ref<string | null>(null)
const macroForm = reactive({
  title: '',
  name: '',
  nameTouched: false,
  queueRef: '',
  setStatus: '' as '' | TicketStatus,
  tags: '',
  body: '',
})

const pageMeta = computed(() =>
  props.section === 'queues'
    ? {
        title: 'Support Queues',
        kind: 'SupportQueue',
        subtitle: 'Configure routing groups, default assignees, and first-response / resolution SLA targets.',
      }
    : {
        title: 'Reply Macros',
        kind: 'ReplyMacro',
        subtitle: 'Reusable slash-command canned replies (/slug) with status transitions and live preview.',
      },
)

const citedName = computed(() => {
  if (props.cited?.type !== 'resource') return null
  if (props.section === 'queues' && props.cited.resource === 'supportqueues') return props.cited.name
  if (props.section === 'macros' && props.cited.resource === 'replymacros') return props.cited.name
  return null
})

const queueMap = computed(() => {
  const map = new Map<string, SupportQueue>()
  for (const q of queues.value) map.set(q.metadata.name, q)
  return map
})

function queueDisplay(name?: string): string {
  if (!name) return 'All queues (global)'
  return queueMap.value.get(name)?.spec?.displayName || name
}

const macroQueueOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'All queues (global)' },
  ...queues.value.map(q => ({
    value: q.metadata.name,
    label: q.spec?.displayName ? `${q.spec.displayName} (${q.metadata.name})` : q.metadata.name,
  })),
])

const macroStatusOptions: FormSelectOption[] = [
  { value: '', label: 'Keep current status' },
  { value: 'open', label: 'Open' },
  { value: 'pending', label: 'Pending' },
  { value: 'resolved', label: 'Resolved' },
  { value: 'closed', label: 'Closed' },
]

function slaRatioPct(q: SupportQueue): number {
  const frt = q.spec?.firstResponseSLASeconds ?? 3600
  const res = q.spec?.resolutionSLASeconds ?? 86400
  if (res <= 0) return 20
  return Math.max(8, Math.min(85, Math.round((frt / res) * 100)))
}

let loadSeq = 0
async function load(background = false): Promise<void> {
  const seq = ++loadSeq
  refreshMode.value = background && loaded.value ? 'background' : 'foreground'
  loading.value = true
  if (!background) error.value = null
  try {
    const [qList, mList] = await Promise.all([props.api.listQueues(), props.api.listMacros()])
    if (seq !== loadSeq) return
    queues.value = [...qList].sort((a, b) => a.metadata.name.localeCompare(b.metadata.name))
    macros.value = [...mList].sort((a, b) => a.metadata.name.localeCompare(b.metadata.name))
    error.value = null
    stale.value = false
    loaded.value = true
  } catch (err) {
    if (seq !== loadSeq) return
    error.value = errorMessage(err)
    stale.value = loaded.value
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

watch(
  () => queueForm.displayName,
  displayName => {
    if (!queueEditingName.value && !queueForm.nameTouched) {
      queueForm.name = slugifyName(displayName, 'support-queue')
    }
  },
)

watch(
  () => macroForm.title,
  title => {
    if (!macroEditingName.value && !macroForm.nameTouched) {
      macroForm.name = slugifyName(title, 'reply-macro')
    }
  },
)

function openCreateQueue(): void {
  queueEditingName.value = null
  queueError.value = null
  queueForm.displayName = ''
  queueForm.name = ''
  queueForm.nameTouched = false
  queueForm.description = ''
  queueForm.defaultAssignee = ''
  queueForm.firstResponseMinutes = '15'
  queueForm.resolutionMinutes = '180'
  queueForm.routingTags = ''
  queueModalOpen.value = true
}

function openEditQueue(q: SupportQueue): void {
  queueEditingName.value = q.metadata.name
  queueError.value = null
  queueForm.displayName = q.spec?.displayName ?? q.metadata.name
  queueForm.name = q.metadata.name
  queueForm.nameTouched = true
  queueForm.description = q.spec?.description ?? ''
  queueForm.defaultAssignee = q.spec?.defaultAssignee ?? ''
  queueForm.firstResponseMinutes = String(Math.max(1, Math.round((q.spec?.firstResponseSLASeconds ?? 3600) / 60)))
  queueForm.resolutionMinutes = String(Math.max(1, Math.round((q.spec?.resolutionSLASeconds ?? 86400) / 60)))
  queueForm.routingTags = (q.spec?.routingTags ?? []).join(', ')
  queueModalOpen.value = true
}

async function submitQueue(): Promise<void> {
  queueError.value = null
  const displayName = queueForm.displayName.trim()
  const name = queueForm.name.trim()
  const firstMins = Number(queueForm.firstResponseMinutes)
  const resolutionMins = Number(queueForm.resolutionMinutes)

  if (!displayName) {
    queueError.value = 'Display name is required.'
    return
  }
  if (!NAME_PATTERN.test(name)) {
    queueError.value = 'Resource name must be lowercase alphanumeric with hyphens (DNS-1123).'
    return
  }
  if (!Number.isFinite(firstMins) || firstMins <= 0 || !Number.isFinite(resolutionMins) || resolutionMins <= 0) {
    queueError.value = 'SLA targets must be positive numbers of minutes.'
    return
  }

  savingQueue.value = true
  try {
    const spec = {
      displayName,
      description: queueForm.description.trim() || undefined,
      defaultAssignee: queueForm.defaultAssignee.trim() || undefined,
      routingTags: parseTags(queueForm.routingTags),
      firstResponseSLASeconds: Math.round(firstMins * 60),
      resolutionSLASeconds: Math.round(resolutionMins * 60),
    }
    if (queueEditingName.value) {
      await props.api.patchQueue(queueEditingName.value, { spec })
      toast('ok', `Queue "${displayName}" updated`)
    } else {
      await props.api.createQueue(newSupportQueue(name, spec))
      toast('ok', `Queue "${displayName}" created`)
    }
    queueModalOpen.value = false
    await load(true)
  } catch (err) {
    queueError.value = errorMessage(err)
  } finally {
    savingQueue.value = false
  }
}

async function handleDeleteQueue(queue: SupportQueue): Promise<void> {
  const name = queue.metadata.name
  if (deletingName.value) return
  const ok = await confirmDialog({
    title: 'Delete Support Queue',
    message: `Delete queue "${queue.spec?.displayName || name}" (${name})?`,
    confirmLabel: 'Delete Queue',
    danger: true,
    verificationText: name,
    verificationLabel: 'Type the queue resource name to confirm',
    irreversibleMessage: 'Existing tickets referencing this queue will retain their queueRef string.',
  })
  if (!ok) return
  deletingName.value = name
  try {
    await props.api.deleteQueue(name, queue.metadata.uid)
    toast('ok', `Queue ${name} deleted`)
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    deletingName.value = null
  }
}

function openCreateMacro(): void {
  macroEditingName.value = null
  macroError.value = null
  macroForm.title = ''
  macroForm.name = ''
  macroForm.nameTouched = false
  macroForm.queueRef = ''
  macroForm.setStatus = ''
  macroForm.tags = ''
  macroForm.body = ''
  macroModalOpen.value = true
}

function openEditMacro(m: ReplyMacro): void {
  macroEditingName.value = m.metadata.name
  macroError.value = null
  macroForm.title = m.spec?.title ?? m.metadata.name
  macroForm.name = m.metadata.name
  macroForm.nameTouched = true
  macroForm.queueRef = m.spec?.queueRef ?? ''
  macroForm.setStatus = m.spec?.setStatus ?? ''
  macroForm.tags = (m.spec?.tags ?? []).join(', ')
  macroForm.body = m.spec?.body ?? ''
  macroModalOpen.value = true
}

async function submitMacro(): Promise<void> {
  macroError.value = null
  const title = macroForm.title.trim()
  const name = macroForm.name.trim()
  const body = macroForm.body.trim()

  if (!title) {
    macroError.value = 'Macro title is required.'
    return
  }
  if (!NAME_PATTERN.test(name)) {
    macroError.value = 'Resource name must be lowercase alphanumeric with hyphens (DNS-1123).'
    return
  }
  if (!body) {
    macroError.value = 'Macro reply body is required.'
    return
  }

  savingMacro.value = true
  try {
    const spec = {
      title,
      body,
      queueRef: macroForm.queueRef || undefined,
      setStatus: macroForm.setStatus || undefined,
      tags: parseTags(macroForm.tags),
    }
    if (macroEditingName.value) {
      await props.api.patchMacro(macroEditingName.value, { spec })
      toast('ok', `Macro "${title}" updated`)
    } else {
      await props.api.createMacro(newReplyMacro(name, spec))
      toast('ok', `Macro "${title}" created`)
    }
    macroModalOpen.value = false
    await load(true)
  } catch (err) {
    macroError.value = errorMessage(err)
  } finally {
    savingMacro.value = false
  }
}

async function handleDeleteMacro(macro: ReplyMacro): Promise<void> {
  const name = macro.metadata.name
  if (deletingName.value) return
  const ok = await confirmDialog({
    title: 'Delete Reply Macro',
    message: `Delete reply macro "${macro.spec?.title || name}" (${name})?`,
    confirmLabel: 'Delete Macro',
    danger: true,
    verificationText: name,
    verificationLabel: 'Type the macro resource name to confirm',
    irreversibleMessage: 'Agents will no longer see this macro in the slash-command picker.',
  })
  if (!ok) return
  deletingName.value = name
  try {
    await props.api.deleteMacro(name, macro.metadata.uid)
    toast('ok', `Macro ${name} deleted`)
    await load(true)
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    deletingName.value = null
  }
}

async function handleSeedDemo(): Promise<void> {
  seeding.value = true
  try {
    const res = await seedDemoWorkspace(props.api)
    await load(true)
    toast('ok', res.queuesCreated + res.macrosCreated > 0
      ? `Seeded ${res.queuesCreated} queues, ${res.macrosCreated} macros`
      : 'Demo workspace already seeded')
  } catch (err) {
    toast('error', errorMessage(err))
  } finally {
    seeding.value = false
  }
}

onMounted(() => {
  void load()
})

useWatchRefresh(
  () => ({ fetch: props.ctx.fetch, targets: props.api.watchAll() }),
  () => { void load(true) },
)
</script>

<template>
  <ResourcePage
    variant="collection"
    :title="pageMeta.title"
    :kind="pageMeta.kind"
    :subtitle="pageMeta.subtitle"
    :loaded="loaded"
    :loading="loading"
    :refresh-mode="refreshMode"
    :error="error"
    :stale="stale"
    :retryable="true"
    @retry="load()"
  >
    <template #actions>
      <button type="button" class="k-btn k-btn--ghost" :disabled="loading" @click="load(true)">
        <RefreshCw :size="14" :stroke-width="1.75" aria-hidden="true" />
        Refresh
      </button>
      <button v-if="section === 'queues'" type="button" class="k-btn k-btn--primary" @click="openCreateQueue">
        <Plus :size="14" :stroke-width="1.75" aria-hidden="true" />
        New Queue
      </button>
      <button v-else type="button" class="k-btn k-btn--primary" @click="openCreateMacro">
        <Plus :size="14" :stroke-width="1.75" aria-hidden="true" />
        New Macro
      </button>
    </template>

    <template #subnav>
      <nav class="hd-subnav" aria-label="Helpdesk sections">
        <a class="hd-subnav__link" :href="href(routePath({ page: 'inbox' }))" @click="go(routePath({ page: 'inbox' }), $event)">Inbox</a>
        <a
          class="hd-subnav__link"
          :class="{ 'is-active': section === 'queues' }"
          :href="href(routePath({ page: 'queues' }))"
          @click="go(routePath({ page: 'queues' }), $event)"
        >Queues</a>
        <a
          class="hd-subnav__link"
          :class="{ 'is-active': section === 'macros' }"
          :href="href(routePath({ page: 'macros' }))"
          @click="go(routePath({ page: 'macros' }), $event)"
        >Macros</a>
        <a class="hd-subnav__link" :href="href(routePath({ page: 'metrics' }))" @click="go(routePath({ page: 'metrics' }), $event)">Metrics</a>
      </nav>
    </template>

    <template #body>
      <div class="hd-stack">
        <InlineNotification
          v-if="citedName"
          tone="info"
          title="Highlighted by assistant"
          :message="`Your workspace assistant referenced ${citedName}.`"
          dismissible
          @dismiss="emit('dismiss-cited')"
        />

        <!-- Queues Section -->
        <template v-if="section === 'queues'">
          <div v-if="queues.length === 0" class="hd-empty">
            <Layers :size="24" :stroke-width="1.5" aria-hidden="true" />
            <p class="hd-empty__title">No SupportQueues configured</p>
            <p class="hd-empty__body">
              Create a queue with first-response and resolution SLA targets, or seed the demo workspace.
            </p>
            <div class="hd-row">
              <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="handleSeedDemo">
                <Sparkles :size="14" aria-hidden="true" />
                Seed Demo
              </button>
              <button type="button" class="k-btn k-btn--primary" @click="openCreateQueue">
                <Plus :size="14" aria-hidden="true" />
                New Queue
              </button>
            </div>
          </div>

          <div v-else class="hd-cards-grid">
            <article
              v-for="q in queues"
              :key="q.metadata.name"
              class="hd-card"
              :class="{ 'is-highlighted': selectedName === q.metadata.name || citedName === q.metadata.name }"
            >
              <div class="hd-row hd-row--between">
                <div>
                  <h3 class="hd-card__title">{{ q.spec?.displayName || q.metadata.name }}</h3>
                  <span class="hd-mono hd-muted">{{ q.metadata.name }}</span>
                </div>
                <StatusBadge :status="resourceStatus(q)" />
              </div>

              <p v-if="q.spec?.description" class="hd-card__body">{{ q.spec.description }}</p>

              <!-- SLA target visual ratio bar -->
              <div class="hd-stack--tight" style="display: flex; flex-direction: column;">
                <div class="hd-row hd-row--between" style="font-size: 11.5px;">
                  <span class="hd-secondary">FRT Target: <strong class="hd-num">{{ formatDuration(q.spec?.firstResponseSLASeconds) }}</strong></span>
                  <span class="hd-secondary">Resolution: <strong class="hd-num">{{ formatDuration(q.spec?.resolutionSLASeconds) }}</strong></span>
                </div>
                <div class="hd-sla-bar-track">
                  <div
                    class="hd-sla-bar-fill"
                    style="background: var(--color-accent, #6b48e8);"
                    :style="{ width: `${slaRatioPct(q)}%` }"
                  />
                </div>
              </div>

              <dl class="hd-facts">
                <dt>Default Owner</dt>
                <dd>{{ q.spec?.defaultAssignee || 'Unassigned' }}</dd>
                <dt>Backlog</dt>
                <dd>
                  {{ q.status?.openCount ?? 0 }} open · {{ q.status?.breachedCount ?? 0 }} breached
                  <template v-if="q.status?.avgCSAT"> · CSAT {{ q.status.avgCSAT }}</template>
                </dd>
              </dl>

              <div v-if="q.spec?.routingTags?.length" class="hd-tags">
                <span v-for="tag in q.spec.routingTags" :key="tag" class="hd-tag">{{ tag }}</span>
              </div>

              <div class="hd-row hd-row--between" style="margin-top: auto; padding-top: 4px;">
                <button type="button" class="k-btn k-btn--ghost hd-btn-xs" @click="openEditQueue(q)">
                  <Pencil :size="12" :stroke-width="1.8" aria-hidden="true" />
                  Edit SLA
                </button>
                <button
                  type="button"
                  class="k-btn k-btn--danger hd-btn-xs"
                  :disabled="deletingName === q.metadata.name"
                  @click="handleDeleteQueue(q)"
                >
                  <Trash2 :size="12" :stroke-width="1.8" aria-hidden="true" />
                  {{ deletingName === q.metadata.name ? 'Deleting…' : 'Delete' }}
                </button>
              </div>
            </article>
          </div>
        </template>

        <!-- Macros Section -->
        <template v-else>
          <div v-if="macros.length === 0" class="hd-empty">
            <MessageSquareText :size="24" :stroke-width="1.5" aria-hidden="true" />
            <p class="hd-empty__title">No ReplyMacros configured</p>
            <p class="hd-empty__body">
              Create reusable slash-command responses for fast, consistent replies, or seed the demo workspace.
            </p>
            <div class="hd-row">
              <button type="button" class="k-btn k-btn--ghost" :disabled="seeding" @click="handleSeedDemo">
                <Sparkles :size="14" aria-hidden="true" />
                Seed Demo
              </button>
              <button type="button" class="k-btn k-btn--primary" @click="openCreateMacro">
                <Plus :size="14" aria-hidden="true" />
                New Macro
              </button>
            </div>
          </div>

          <div v-else class="hd-cards-grid">
            <article
              v-for="m in macros"
              :key="m.metadata.name"
              class="hd-card"
              :class="{ 'is-highlighted': selectedName === m.metadata.name || citedName === m.metadata.name }"
            >
              <div class="hd-row hd-row--between" style="align-items: flex-start;">
                <div style="display: flex; flex-direction: column; gap: 4px; min-width: 0;">
                  <h3 class="hd-card__title">{{ m.spec?.title || m.metadata.name }}</h3>
                  <div class="hd-row" style="gap: 6px;">
                    <span class="hd-slug-pill">/{{ m.metadata.name }}</span>
                    <span class="hd-muted hd-truncate">{{ queueDisplay(m.spec?.queueRef) }}</span>
                  </div>
                </div>
                <StatusBadge
                  v-if="m.spec?.setStatus"
                  :status="`→ ${ticketStatusLabel(m.spec.setStatus)}`"
                  :tone="ticketStatusTone(m.spec.setStatus)"
                />
              </div>

              <div class="hd-macro-preview">{{ m.spec?.body }}</div>

              <div v-if="m.spec?.tags?.length" class="hd-tags">
                <span v-for="tag in m.spec.tags" :key="tag" class="hd-tag">{{ tag }}</span>
              </div>

              <div class="hd-row hd-row--between" style="margin-top: auto; padding-top: 4px;">
                <button type="button" class="k-btn k-btn--ghost hd-btn-xs" @click="openEditMacro(m)">
                  <Pencil :size="12" :stroke-width="1.8" aria-hidden="true" />
                  Edit Macro
                </button>
                <button
                  type="button"
                  class="k-btn k-btn--danger hd-btn-xs"
                  :disabled="deletingName === m.metadata.name"
                  @click="handleDeleteMacro(m)"
                >
                  <Trash2 :size="12" :stroke-width="1.8" aria-hidden="true" />
                  {{ deletingName === m.metadata.name ? 'Deleting…' : 'Delete' }}
                </button>
              </div>
            </article>
          </div>
        </template>
      </div>
    </template>
  </ResourcePage>

  <!-- Create / Edit Support Queue Modal -->
  <ModalDialog
    :open="queueModalOpen"
    :title="queueEditingName ? `Edit Queue: ${queueEditingName}` : 'New Support Queue'"
    description="Define routing defaults and SLA response/resolution targets."
    size="md"
    :busy="savingQueue"
    @close="queueModalOpen = false"
    @update:open="queueModalOpen = $event"
  >
    <div class="hd-stack hd-modal-scope">
      <div class="hd-form-grid">
        <label class="hd-field">
          <span class="hd-field-label">Display Name *</span>
          <input v-model="queueForm.displayName" type="text" class="k-input" placeholder="Platform Engineering">
        </label>
        <label class="hd-field">
          <span class="hd-field-label">Resource Name (DNS-1123)</span>
          <input
            v-model="queueForm.name"
            type="text"
            class="k-input hd-mono"
            :disabled="Boolean(queueEditingName)"
            @input="queueForm.nameTouched = true"
          >
        </label>
      </div>

      <label class="hd-field">
        <span class="hd-field-label">Description</span>
        <textarea v-model="queueForm.description" class="k-input hd-textarea" style="min-height: 64px;" />
      </label>

      <div class="hd-form-grid">
        <label class="hd-field">
          <span class="hd-field-label">First Response SLA (minutes)</span>
          <input v-model="queueForm.firstResponseMinutes" type="number" min="1" class="k-input hd-num">
        </label>
        <label class="hd-field">
          <span class="hd-field-label">Resolution SLA (minutes)</span>
          <input v-model="queueForm.resolutionMinutes" type="number" min="1" class="k-input hd-num">
        </label>
      </div>

      <div class="hd-form-grid">
        <label class="hd-field">
          <span class="hd-field-label">Default Assignee</span>
          <input v-model="queueForm.defaultAssignee" type="text" class="k-input" placeholder="oncall@company.io">
        </label>
        <label class="hd-field">
          <span class="hd-field-label">Routing Tags (comma-separated)</span>
          <input v-model="queueForm.routingTags" type="text" class="k-input" placeholder="auth, billing, infra">
        </label>
      </div>

      <p v-if="queueError" class="hd-field-error" role="alert">{{ queueError }}</p>
    </div>

    <template #footer>
      <button type="button" class="k-btn k-btn--ghost" :disabled="savingQueue" @click="queueModalOpen = false">Cancel</button>
      <button type="button" class="k-btn k-btn--primary" :disabled="savingQueue" @click="submitQueue">
        {{ savingQueue ? 'Saving…' : queueEditingName ? 'Save Changes' : 'Create Queue' }}
      </button>
    </template>
  </ModalDialog>

  <!-- Create / Edit Reply Macro Modal (with live preview) -->
  <ModalDialog
    :open="macroModalOpen"
    :title="macroEditingName ? `Edit Macro: /${macroEditingName}` : 'New Reply Macro'"
    description="Agents trigger macros in the Inbox composer by typing / followed by the slug."
    size="lg"
    :busy="savingMacro"
    @close="macroModalOpen = false"
    @update:open="macroModalOpen = $event"
  >
    <div class="hd-stack hd-modal-scope">
      <div class="hd-form-grid">
        <label class="hd-field">
          <span class="hd-field-label">Macro Title *</span>
          <input v-model="macroForm.title" type="text" class="k-input" placeholder="Acknowledge & Investigating">
        </label>
        <label class="hd-field">
          <span class="hd-field-label">Shortcut Slug (DNS-1123)</span>
          <input
            v-model="macroForm.name"
            type="text"
            class="k-input hd-mono"
            :disabled="Boolean(macroEditingName)"
            @input="macroForm.nameTouched = true"
          >
        </label>
      </div>

      <div class="hd-form-grid">
        <label class="hd-field">
          <span class="hd-field-label">Scope Queue</span>
          <FormSelect v-model="macroForm.queueRef" :options="macroQueueOptions" aria-label="Scope queue" />
        </label>
        <label class="hd-field">
          <span class="hd-field-label">Transition Status</span>
          <FormSelect v-model="macroForm.setStatus" :options="macroStatusOptions" aria-label="Transition status" />
        </label>
      </div>

      <label class="hd-field">
        <span class="hd-field-label">Add Tags (comma-separated)</span>
        <input v-model="macroForm.tags" type="text" class="k-input" placeholder="triaged, waiting-customer">
      </label>

      <label class="hd-field">
        <span class="hd-field-label">Reply Body *</span>
        <textarea
          v-model="macroForm.body"
          class="k-input hd-textarea"
          placeholder="Hi there — we reproduced the issue and are investigating…"
        />
      </label>

      <div class="hd-stack--tight" style="display: flex; flex-direction: column;">
        <span class="hd-field-label">Live Composer Preview</span>
        <div class="hd-macro-preview">
          <div class="hd-row" style="margin-bottom: 6px; gap: 6px;">
            <span class="hd-slug-pill">/{{ macroForm.name || 'slug' }}</span>
            <StatusBadge
              v-if="macroForm.setStatus"
              :status="`→ ${ticketStatusLabel(macroForm.setStatus)}`"
              :tone="ticketStatusTone(macroForm.setStatus)"
            />
          </div>
          {{ macroForm.body || 'Start typing above to preview how this macro appears in a ticket thread.' }}
        </div>
      </div>

      <p v-if="macroError" class="hd-field-error" role="alert">{{ macroError }}</p>
    </div>

    <template #footer>
      <button type="button" class="k-btn k-btn--ghost" :disabled="savingMacro" @click="macroModalOpen = false">Cancel</button>
      <button type="button" class="k-btn k-btn--primary" :disabled="savingMacro" @click="submitMacro">
        {{ savingMacro ? 'Saving…' : macroEditingName ? 'Save Changes' : 'Create Macro' }}
      </button>
    </template>
  </ModalDialog>
</template>
