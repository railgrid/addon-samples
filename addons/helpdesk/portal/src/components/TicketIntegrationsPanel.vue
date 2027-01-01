<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import {
  BookOpen,
  Building2,
  Copy,
  ExternalLink,
  GitPullRequest,
  Kanban,
  Send,
  Wrench,
} from 'lucide-vue-next'
import { computed, reactive, ref } from 'vue'
import {
  formatCurrencyCompact,
  type InboxItem,
  type IntegrationsResponse,
} from '../addon'
import { endpointResult, errorMessage, type HelpdeskAPI } from '../api'
import type { HelpdeskContext } from '../context'
import {
  buildDraftWorkItemPayload,
  draftWorkItemToYAML,
} from '../lib/export'
import {
  matchCRMCustomer,
  matchCodePRs,
  type CRMDirectory,
} from '../lib/railgridIntegrations'

const props = defineProps<{
  api: HelpdeskAPI
  ctx: HelpdeskContext
  ticket: InboxItem
  integrations: IntegrationsResponse | null
  crm: CRMDirectory | null
}>()

const emit = defineEmits<{
  updated: [ticket: InboxItem]
  refresh: []
}>()

const crmMatch = computed(() =>
  props.crm ? matchCRMCustomer(props.crm, props.ticket.requesterEmail) : { available: false, matched: false, openDeals: [] },
)

const matchedPRs = computed(() => matchCodePRs(props.integrations, props.ticket))

const pipelineOptions = computed<FormSelectOption[]>(() => {
  const pipes = props.integrations?.factory?.pipelines ?? []
  return pipes.map(p => ({
    value: p.name,
    label: p.displayName ? `${p.displayName} (${p.name})` : p.name,
  }))
})

const libraryOptions = computed<FormSelectOption[]>(() => {
  const libs = props.integrations?.worksuite?.libraries ?? []
  return [
    { value: '', label: libs.length ? `${libs[0].name} (auto)` : 'default (virtual library)' },
    ...libs.map(l => ({ value: l.name, label: l.title ? `${l.title} (${l.name})` : l.name })),
  ]
})

const plannerIssueOptions = computed<FormSelectOption[]>(() => {
  const issues = props.integrations?.planner?.issues ?? []
  return [
    { value: '', label: 'Select mirrored issue…' },
    ...issues.map(i => ({
      value: i.name,
      label: i.key ? `${i.key} — ${i.title || i.name}` : i.title || i.name,
    })),
  ]
})

const plannerBoardOptions = computed<FormSelectOption[]>(() => {
  const boards = props.integrations?.planner?.boards ?? []
  return [
    { value: '', label: 'No board (link locally)' },
    ...boards.map(b => ({ value: b.name, label: b.displayName ? `${b.displayName} (${b.name})` : b.name })),
  ]
})

async function copyText(text: string, label: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    toast('ok', `${label} copied to clipboard`)
  } catch {
    toast('info', `Select and copy the ${label.toLowerCase()} manually`)
  }
}

// Escalate to Factory Modal
const factoryOpen = ref(false)
const factoryBusy = ref(false)
const factoryError = ref<string | null>(null)
const factoryDraftRemediation = ref<{ yaml: string; json: string } | null>(null)
const factoryForm = reactive({
  pipelineRef: '',
  title: '',
  reproductionSteps: '',
  acceptanceCriteria: '',
})

function openFactoryModal(): void {
  factoryError.value = null
  factoryDraftRemediation.value = null
  factoryForm.pipelineRef = props.integrations?.factory?.pipelines?.[0]?.name ?? ''
  factoryForm.title = `[${props.ticket.name}] ${props.ticket.subject}`.slice(0, 180)
  factoryForm.reproductionSteps = props.ticket.description ?? ''
  factoryForm.acceptanceCriteria = 'Fix root cause and add regression test\nConfirm customer scenario passes'
  factoryOpen.value = true
}

async function submitFactory(): Promise<void> {
  factoryError.value = null
  factoryDraftRemediation.value = null
  factoryBusy.value = true
  const criteria = factoryForm.acceptanceCriteria
    .split('\n')
    .map(s => s.trim())
    .filter(Boolean)
  try {
    const res = await props.api.escalateFactory(props.ticket.name, {
      pipelineRef: factoryForm.pipelineRef || undefined,
      title: factoryForm.title.trim() || undefined,
      reproductionSteps: factoryForm.reproductionSteps.trim() || undefined,
      acceptanceCriteria: criteria.length ? criteria : undefined,
    })
    factoryOpen.value = false
    toast('ok', `Created Draft WorkItem ${res.workItem}`)
    emit('updated', res.ticket)
    emit('refresh')
  } catch (err) {
    const msg = errorMessage(err)
    factoryError.value = msg
    const lower = msg.toLowerCase()
    if (lower.includes('draft') || lower.includes('spec.state') || lower.includes('supported values')) {
      const payload = buildDraftWorkItemPayload(props.ticket, {
        pipelineRef: factoryForm.pipelineRef || undefined,
        title: factoryForm.title.trim() || undefined,
        reproductionSteps: factoryForm.reproductionSteps.trim() || undefined,
        acceptanceCriteria: criteria.length ? criteria : undefined,
      })
      factoryDraftRemediation.value = {
        yaml: draftWorkItemToYAML(payload),
        json: JSON.stringify(payload, null, 2),
      }
    }
  } finally {
    factoryBusy.value = false
  }
}

// Publish KB Doc Modal (with graceful backend fallback + direct user-session retry)
const kbOpen = ref(false)
const kbBusy = ref(false)
const kbUserBusy = ref(false)
const kbError = ref<string | null>(null)
const kbFallback = ref<{
  reason: string
  library: string
  document: string
  title: string
  markdown: string
  userError?: string
} | null>(null)
const kbForm = reactive({
  library: '',
  title: '',
  rootCause: '',
  resolution: '',
  includeInternalNotes: false,
})

function openKBModal(): void {
  kbError.value = null
  kbFallback.value = null
  kbForm.library = ''
  kbForm.title = `KB: ${props.ticket.subject}`
  kbForm.rootCause = ''
  kbForm.resolution = ''
  kbForm.includeInternalNotes = false
  kbOpen.value = true
}

async function submitKB(): Promise<void> {
  kbError.value = null
  kbFallback.value = null
  kbBusy.value = true
  try {
    const res = await props.api.publishKBDoc(props.ticket.name, {
      library: kbForm.library || undefined,
      title: kbForm.title.trim() || undefined,
      rootCause: kbForm.rootCause.trim() || undefined,
      resolution: kbForm.resolution.trim() || undefined,
      includeInternalNotes: kbForm.includeInternalNotes,
    })
    if (!res.available) {
      kbFallback.value = {
        reason: res.reason || 'Worksuite is unavailable via the add-on service account.',
        library: res.library || 'default',
        document: res.document || `kb-${props.ticket.name}`,
        title: res.title || kbForm.title.trim() || `KB: ${props.ticket.subject}`,
        markdown: res.previewMarkdown || '',
      }
      return
    }
    kbOpen.value = false
    toast('ok', `Published KB doc ${res.document}`)
    emit('updated', res.ticket)
    emit('refresh')
  } catch (err) {
    kbError.value = errorMessage(err)
  } finally {
    kbBusy.value = false
  }
}

async function publishKBWithUserSession(): Promise<void> {
  const fb = kbFallback.value
  if (!fb || kbUserBusy.value) return
  fb.userError = undefined
  kbUserBusy.value = true
  try {
    const lib = encodeURIComponent(fb.library || 'default')
    const url = `/clusters/${encodeURIComponent(props.ctx.cluster)}/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/${lib}/create-document`
    const res = await props.ctx.fetch(url, {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({
        input: {
          name: fb.document,
          title: fb.title,
          markdown: fb.markdown,
        },
      }),
    })
    const result = await endpointResult<{ document?: { name?: string; title?: string } }>(res)
    const createdName = result?.document?.name || fb.document
    kbOpen.value = false
    toast('ok', `Published KB doc ${createdName} with your session`)
    emit('refresh')
  } catch (err) {
    fb.userError = `Direct session publish failed: ${errorMessage(err)}. Copy the Markdown below to create the document manually.`
  } finally {
    kbUserBusy.value = false
  }
}

// Link Planner Issue Modal
const plannerOpen = ref(false)
const plannerBusy = ref(false)
const plannerError = ref<string | null>(null)
const plannerForm = reactive({
  selectedIssue: '',
  manualIssue: '',
  board: '',
  addComment: true,
  comment: '',
})

function openPlannerModal(): void {
  plannerError.value = null
  plannerForm.selectedIssue = props.integrations?.planner?.issues?.[0]?.name ?? ''
  plannerForm.manualIssue = props.ticket.plannerIssue ?? ''
  plannerForm.board = props.integrations?.planner?.boards?.[0]?.name ?? ''
  plannerForm.addComment = Boolean(props.integrations?.planner?.boards?.length)
  plannerForm.comment = ''
  plannerOpen.value = true
}

async function submitPlanner(): Promise<void> {
  plannerError.value = null
  const issue = (plannerForm.manualIssue.trim() || plannerForm.selectedIssue.trim())
  if (!issue) {
    plannerError.value = 'Select a mirrored Planner issue or enter an issue key.'
    return
  }
  plannerBusy.value = true
  try {
    const res = await props.api.linkPlanner(props.ticket.name, {
      issue,
      board: plannerForm.board || undefined,
      addComment: plannerForm.addComment,
      comment: plannerForm.comment.trim() || undefined,
    })
    plannerOpen.value = false
    if (res.commentNote) {
      toast('info', `Linked ${res.issueKey || res.issue} (${res.commentNote})`)
    } else {
      toast('ok', `Linked Planner issue ${res.issueKey || res.issue}`)
    }
    emit('updated', res.ticket)
    emit('refresh')
  } catch (err) {
    plannerError.value = errorMessage(err)
  } finally {
    plannerBusy.value = false
  }
}
</script>

<template>
  <!-- CRM Customer Card -->
  <section class="hd-ctx-section" aria-label="CRM Customer Context">
    <h3 class="hd-ctx-section__title">
      <span class="hd-row" style="gap: 5px;">
        <Building2 :size="12" :stroke-width="2" aria-hidden="true" />
        Customer (CRM)
      </span>
      <span
        v-if="crmMatch.available && crmMatch.account?.tier"
        class="hd-mini-badge hd-mini-badge--accent"
      >
        {{ crmMatch.account.tier }}
      </span>
    </h3>

    <template v-if="crmMatch.available && crmMatch.matched">
      <div class="hd-stack--tight" style="display: flex; flex-direction: column;">
        <div style="font-size: 13px; font-weight: 650;">
          {{ crmMatch.account?.displayName || crmMatch.contact?.fullName }}
        </div>
        <div v-if="crmMatch.contact" class="hd-muted">
          {{ crmMatch.contact.fullName }}
          <template v-if="crmMatch.contact.title"> · {{ crmMatch.contact.title }}</template>
        </div>
      </div>

      <div v-if="crmMatch.account" class="hd-crm-kv">
        <div class="hd-crm-stat">
          <span class="hd-crm-stat__label">ARR</span>
          <span class="hd-crm-stat__val">{{ formatCurrencyCompact(crmMatch.account.arr) }}</span>
        </div>
        <div class="hd-crm-stat">
          <span class="hd-crm-stat__label">Owner</span>
          <span class="hd-crm-stat__val hd-truncate">{{ crmMatch.account.owner || '—' }}</span>
        </div>
        <div class="hd-crm-stat">
          <span class="hd-crm-stat__label">Health</span>
          <span class="hd-crm-stat__val">{{ crmMatch.account.health || '—' }}</span>
        </div>
        <div class="hd-crm-stat">
          <span class="hd-crm-stat__label">Open Deals</span>
          <span class="hd-crm-stat__val">{{ crmMatch.openDeals.length }}</span>
        </div>
      </div>

      <div v-if="crmMatch.openDeals.length" class="hd-stack--tight" style="display: flex; flex-direction: column;">
        <div
          v-for="deal in crmMatch.openDeals.slice(0, 3)"
          :key="deal.name"
          class="hd-link-chip"
        >
          <span class="hd-truncate">{{ deal.title }}</span>
          <span class="hd-num hd-muted">{{ deal.stage || '' }} {{ formatCurrencyCompact(deal.amount) }}</span>
        </div>
      </div>
    </template>

    <div v-else-if="crmMatch.available" class="hd-muted">
      No matching CRM account for <span class="hd-mono">{{ ticket.requesterEmail }}</span>.
    </div>
    <div v-else class="hd-muted">
      Connect <span class="hd-mono">addon-crm</span> to enrich tickets with tier, ARR, and open deals.
    </div>
  </section>

  <!-- Platform Actions & Linked Artifacts -->
  <section class="hd-ctx-section" aria-label="Platform Escalations">
    <h3 class="hd-ctx-section__title">
      <span>Escalations &amp; KB</span>
    </h3>

    <div v-if="ticket.factoryWorkItem || ticket.worksuiteDoc || ticket.plannerIssue" class="hd-stack--tight" style="display: flex; flex-direction: column;">
      <div v-if="ticket.factoryWorkItem" class="hd-link-chip">
        <span class="hd-row hd-truncate" style="gap: 5px;">
          <Wrench :size="12" :stroke-width="2" aria-hidden="true" />
          <span class="hd-mono hd-truncate">{{ ticket.factoryWorkItem }}</span>
        </span>
        <span class="hd-mini-badge">Draft</span>
      </div>
      <div v-if="ticket.worksuiteDoc" class="hd-link-chip">
        <span class="hd-row hd-truncate" style="gap: 5px;">
          <BookOpen :size="12" :stroke-width="2" aria-hidden="true" />
          <span class="hd-mono hd-truncate">{{ ticket.worksuiteDoc }}</span>
        </span>
        <span class="hd-mini-badge">KB</span>
      </div>
      <a
        v-if="ticket.plannerIssue && ticket.plannerIssueURL"
        class="hd-link-chip"
        :href="ticket.plannerIssueURL"
        target="_blank"
        rel="noopener noreferrer"
      >
        <span class="hd-row hd-truncate" style="gap: 5px;">
          <Kanban :size="12" :stroke-width="2" aria-hidden="true" />
          <span class="hd-mono">{{ ticket.plannerIssue }}</span>
        </span>
        <ExternalLink :size="11" aria-hidden="true" />
      </a>
      <div v-else-if="ticket.plannerIssue" class="hd-link-chip">
        <span class="hd-row hd-truncate" style="gap: 5px;">
          <Kanban :size="12" :stroke-width="2" aria-hidden="true" />
          <span class="hd-mono">{{ ticket.plannerIssue }}</span>
        </span>
        <span v-if="ticket.plannerBoard" class="hd-muted hd-mono">{{ ticket.plannerBoard }}</span>
      </div>
    </div>

    <div class="hd-action-list">
      <button
        type="button"
        class="k-btn k-btn--ghost hd-btn-xs"
        :disabled="integrations !== null && !integrations.factory.available"
        @click="openFactoryModal"
      >
        <Wrench :size="12" :stroke-width="1.8" aria-hidden="true" />
        Escalate to Factory (Draft)
      </button>
      <button
        type="button"
        class="k-btn k-btn--ghost hd-btn-xs"
        @click="openKBModal"
      >
        <BookOpen :size="12" :stroke-width="1.8" aria-hidden="true" />
        Publish KB → Worksuite
      </button>
      <button
        type="button"
        class="k-btn k-btn--ghost hd-btn-xs"
        @click="openPlannerModal"
      >
        <Kanban :size="12" :stroke-width="1.8" aria-hidden="true" />
        Link Planner Issue
      </button>
    </div>
  </section>

  <!-- Linked Code PRs -->
  <section class="hd-ctx-section" aria-label="Linked Code Pull Requests">
    <h3 class="hd-ctx-section__title">
      <span class="hd-row" style="gap: 5px;">
        <GitPullRequest :size="12" :stroke-width="2" aria-hidden="true" />
        Linked PRs
      </span>
      <span v-if="integrations?.code.available" class="hd-num hd-muted">
        {{ matchedPRs.length || integrations.code.pullRequestCount }}
      </span>
    </h3>

    <div v-if="matchedPRs.length" class="hd-stack--tight" style="display: flex; flex-direction: column;">
      <a
        v-for="pr in matchedPRs"
        :key="pr.name"
        class="hd-link-chip"
        :href="pr.htmlURL || undefined"
        :target="pr.htmlURL ? '_blank' : undefined"
        rel="noopener noreferrer"
      >
        <span class="hd-truncate">
          <span v-if="pr.number" class="hd-mono">#{{ pr.number }}</span>
          {{ pr.title || pr.name }}
        </span>
        <span class="hd-mini-badge">{{ pr.merged ? 'Merged' : pr.phase || 'Open' }}</span>
      </a>
    </div>
    <div v-else-if="integrations?.code.available" class="hd-muted">
      No PRs matched ticket tags yet ({{ integrations.code.repositoryCount }} repos connected).
    </div>
    <div v-else class="hd-muted">
      Code integration unavailable in this workspace.
    </div>
  </section>

  <!-- Modal: Escalate to Factory Draft WorkItem -->
  <ModalDialog
    :open="factoryOpen"
    title="Escalate to Factory WorkItem"
    description="Creates a Draft WorkItem (never Active) with full ticket context for engineering review."
    size="md"
    :busy="factoryBusy"
    @close="factoryOpen = false"
    @update:open="factoryOpen = $event"
  >
    <div class="hd-stack hd-modal-scope">
      <label class="hd-field">
        <span class="hd-field-label">Target Pipeline</span>
        <FormSelect
          v-model="factoryForm.pipelineRef"
          :options="pipelineOptions"
          aria-label="Target Factory Pipeline"
          placeholder="Auto-select first available pipeline"
          :disabled="pipelineOptions.length === 0"
        />
        <span v-if="pipelineOptions.length === 0" class="hd-muted">
          No pipelines discovered; the backend will validate availability.
        </span>
      </label>

      <label class="hd-field">
        <span class="hd-field-label">WorkItem Title</span>
        <input v-model="factoryForm.title" type="text" class="k-input">
      </label>

      <label class="hd-field">
        <span class="hd-field-label">Reproduction Steps &amp; Impact</span>
        <textarea
          v-model="factoryForm.reproductionSteps"
          class="k-input hd-textarea"
          placeholder="Steps to reproduce, affected tenants, logs…"
        />
      </label>

      <label class="hd-field">
        <span class="hd-field-label">Acceptance Criteria (one per line)</span>
        <textarea
          v-model="factoryForm.acceptanceCriteria"
          class="k-input hd-textarea"
          style="min-height: 68px;"
        />
      </label>

      <p v-if="factoryError" class="hd-field-error" role="alert">{{ factoryError }}</p>

      <div v-if="factoryDraftRemediation" class="hd-remediation-box">
        <div class="hd-row hd-row--between">
          <strong style="font-size: 12px;">Draft WorkItem Payload (state: "Draft")</strong>
          <div class="hd-row" style="gap: 4px;">
            <button
              type="button"
              class="k-btn k-btn--ghost hd-btn-xs"
              @click="copyText(factoryDraftRemediation.yaml, 'Draft YAML')"
            >
              <Copy :size="11" aria-hidden="true" />
              Copy YAML
            </button>
            <button
              type="button"
              class="k-btn k-btn--ghost hd-btn-xs"
              @click="copyText(factoryDraftRemediation.json, 'Draft JSON')"
            >
              <Copy :size="11" aria-hidden="true" />
              Copy JSON
            </button>
          </div>
        </div>
        <p class="hd-muted" style="margin: 0;">
          Upgrade the workspace Factory <code>WorkItem</code> CRD to allow <code>state: "Draft"</code>, or apply this spec once upgraded. Helpdesk never auto-creates <code>Active</code> WorkItems.
        </p>
        <pre class="hd-code-preview">{{ factoryDraftRemediation.yaml }}</pre>
      </div>
    </div>

    <template #footer>
      <button type="button" class="k-btn k-btn--ghost" :disabled="factoryBusy" @click="factoryOpen = false">
        Cancel
      </button>
      <button type="button" class="k-btn k-btn--primary" :disabled="factoryBusy" @click="submitFactory">
        {{ factoryBusy ? 'Creating Draft…' : 'Create Draft WorkItem' }}
      </button>
    </template>
  </ModalDialog>

  <!-- Modal: Publish KB Doc to Worksuite -->
  <ModalDialog
    :open="kbOpen"
    title="Publish KB Article to Worksuite"
    description="Generates a structured troubleshooting and root-cause document in Worksuite."
    size="md"
    :busy="kbBusy || kbUserBusy"
    @close="kbOpen = false"
    @update:open="kbOpen = $event"
  >
    <div class="hd-stack hd-modal-scope">
      <label class="hd-field">
        <span class="hd-field-label">Document Library</span>
        <FormSelect
          v-model="kbForm.library"
          :options="libraryOptions"
          aria-label="Worksuite Document Library"
          size="sm"
        />
      </label>

      <label class="hd-field">
        <span class="hd-field-label">Article Title</span>
        <input v-model="kbForm.title" type="text" class="k-input">
      </label>

      <label class="hd-field">
        <span class="hd-field-label">Root Cause</span>
        <textarea
          v-model="kbForm.rootCause"
          class="k-input hd-textarea"
          style="min-height: 70px;"
          placeholder="Explain what triggered the issue…"
        />
      </label>

      <label class="hd-field">
        <span class="hd-field-label">Resolution Steps</span>
        <textarea
          v-model="kbForm.resolution"
          class="k-input hd-textarea"
          style="min-height: 70px;"
          placeholder="Document the verified fix or workaround…"
        />
      </label>

      <label class="hd-check">
        <input v-model="kbForm.includeInternalNotes" type="checkbox">
        <span>Include internal agent notes in the article timeline</span>
      </label>

      <p v-if="kbError" class="hd-field-error" role="alert">{{ kbError }}</p>

      <div v-if="kbFallback" class="hd-remediation-box">
        <div class="hd-row hd-row--between" style="flex-wrap: wrap; gap: 6px;">
          <strong style="font-size: 12px;">Worksuite unavailable via add-on</strong>
          <div class="hd-row" style="gap: 4px;">
            <button
              type="button"
              class="k-btn k-btn--primary hd-btn-xs"
              :disabled="kbUserBusy"
              @click="publishKBWithUserSession"
            >
              <Send :size="11" aria-hidden="true" />
              {{ kbUserBusy ? 'Publishing…' : 'Publish with your session' }}
            </button>
            <button
              type="button"
              class="k-btn k-btn--ghost hd-btn-xs"
              @click="copyText(kbFallback.markdown, 'Markdown')"
            >
              <Copy :size="11" aria-hidden="true" />
              Copy Markdown
            </button>
          </div>
        </div>
        <p class="hd-muted" style="margin: 0;">{{ kbFallback.reason }}</p>
        <p v-if="kbFallback.userError" class="hd-field-error">{{ kbFallback.userError }}</p>
        <textarea
          readonly
          class="k-input hd-code-preview"
          style="min-height: 110px; width: 100%;"
          :value="kbFallback.markdown"
          aria-label="KB Markdown Preview"
        />
      </div>
    </div>

    <template #footer>
      <button type="button" class="k-btn k-btn--ghost" :disabled="kbBusy || kbUserBusy" @click="kbOpen = false">
        Cancel
      </button>
      <button type="button" class="k-btn k-btn--primary" :disabled="kbBusy || kbUserBusy" @click="submitKB">
        {{ kbBusy ? 'Publishing…' : 'Publish to Worksuite' }}
      </button>
    </template>
  </ModalDialog>

  <!-- Modal: Link Planner Issue -->
  <ModalDialog
    :open="plannerOpen"
    title="Link Planner Issue"
    description="Associate this ticket with an existing Planner issue and optionally post a triage comment."
    size="md"
    :busy="plannerBusy"
    @close="plannerOpen = false"
    @update:open="plannerOpen = $event"
  >
    <div class="hd-stack hd-modal-scope">
      <label v-if="plannerIssueOptions.length > 1" class="hd-field">
        <span class="hd-field-label">Mirrored Issue</span>
        <FormSelect
          v-model="plannerForm.selectedIssue"
          :options="plannerIssueOptions"
          aria-label="Mirrored Planner Issue"
        />
      </label>

      <label class="hd-field">
        <span class="hd-field-label">Or enter Issue Key / Name</span>
        <input
          v-model="plannerForm.manualIssue"
          type="text"
          class="k-input hd-mono"
          placeholder="e.g. ENG-42"
        >
      </label>

      <label class="hd-field">
        <span class="hd-field-label">Board (optional for upstream comment)</span>
        <FormSelect
          v-model="plannerForm.board"
          :options="plannerBoardOptions"
          aria-label="Planner Board"
          :disabled="plannerBoardOptions.length <= 1"
        />
      </label>

      <label class="hd-check">
        <input v-model="plannerForm.addComment" type="checkbox">
        <span>Post triage comment when a board is configured</span>
      </label>

      <label v-if="plannerForm.addComment" class="hd-field">
        <span class="hd-field-label">Comment (optional override)</span>
        <textarea
          v-model="plannerForm.comment"
          class="k-input hd-textarea"
          style="min-height: 64px;"
          placeholder="Defaults to ticket summary and requester context…"
        />
      </label>

      <p v-if="plannerError" class="hd-field-error" role="alert">{{ plannerError }}</p>
    </div>

    <template #footer>
      <button type="button" class="k-btn k-btn--ghost" :disabled="plannerBusy" @click="plannerOpen = false">
        Cancel
      </button>
      <button type="button" class="k-btn k-btn--primary" :disabled="plannerBusy" @click="submitPlanner">
        {{ plannerBusy ? 'Linking…' : 'Link Issue' }}
      </button>
    </template>
  </ModalDialog>
</template>
