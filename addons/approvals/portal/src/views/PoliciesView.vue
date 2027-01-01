<script setup lang="ts">
import { confirmDialog } from '@portal/portalkit/confirm'
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import { useToast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import {
  AlertTriangle,
  ArrowDown,
  ArrowRight,
  ArrowUp,
  Clock,
  Pencil,
  Plus,
  ShieldCheck,
  Trash2,
} from 'lucide-vue-next'
import { ref } from 'vue'
import {
  CATEGORY_OPTIONS,
  NAME_PATTERN,
  formatCategory,
  formatCents,
  makePolicyObject,
  parseApprovers,
  pluralize,
  slugifyName,
  type ApprovalCategory,
  type ApprovalPolicy,
  type PolicyStage,
} from '../addon'
import { errorMessage, type ApprovalsAPI } from '../api'
import type { ApprovalsContext } from '../context'

const props = defineProps<{
  api: ApprovalsAPI
  ctx: ApprovalsContext
  focusName?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const { toast } = useToast({ scope: 'approvals' })
const policies = ref<ApprovalPolicy[]>([])
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

interface StageDraft {
  id: string
  key: string
  label: string
  approversText: string
  quorum: number
}

const showModal = ref(false)
const editingPolicy = ref<ApprovalPolicy | null>(null)
const saving = ref(false)
const formError = ref<string | null>(null)

const formName = ref('')
const formDisplayName = ref('')
const formDescription = ref('')
const formCategory = ref<string>('purchase')
const formMinAmountDollars = ref('0')
const formSLAHours = ref(24)
const formTags = ref('')
const formStages = ref<StageDraft[]>([])

let draftSeq = 1
function newStageDraft(partial?: Partial<PolicyStage>): StageDraft {
  return {
    id: `stg-${draftSeq++}`,
    key: partial?.key ?? '',
    label: partial?.label ?? '',
    approversText: partial?.approvers?.join(', ') ?? '',
    quorum: partial?.quorum ?? 1,
  }
}

async function load() {
  loading.value = true
  try {
    policies.value = await props.api.listPolicies()
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}

void load()
useWatchRefresh(
  () => ({
    fetch: props.ctx.fetch,
    targets: [props.api.watchPolicies()],
  }),
  load,
)

function openCreate() {
  editingPolicy.value = null
  formError.value = null
  formName.value = ''
  formDisplayName.value = ''
  formDescription.value = ''
  formCategory.value = 'purchase'
  formMinAmountDollars.value = '0'
  formSLAHours.value = 24
  formTags.value = ''
  formStages.value = [
    newStageDraft({ key: 'manager', label: 'Manager Review', approvers: ['manager@company.io'], quorum: 1 }),
    newStageDraft({ key: 'finance', label: 'Finance Sign-Off', approvers: ['finance@company.io'], quorum: 1 }),
  ]
  showModal.value = true
}

function openEdit(pol: ApprovalPolicy) {
  editingPolicy.value = pol
  formError.value = null
  formName.value = pol.metadata.name
  formDisplayName.value = pol.spec?.displayName ?? pol.metadata.name
  formDescription.value = pol.spec?.description ?? ''
  formCategory.value = pol.spec?.category ?? 'purchase'
  formMinAmountDollars.value = ((pol.spec?.minAmountCents ?? 0) / 100).toFixed(2)
  formSLAHours.value = pol.spec?.slaHours ?? 24
  formTags.value = (pol.spec?.tags ?? []).join(', ')
  formStages.value = (pol.spec?.stages ?? []).map(s => newStageDraft(s))
  if (formStages.value.length === 0) {
    formStages.value.push(newStageDraft())
  }
  showModal.value = true
}

function addStage() {
  if (formStages.value.length >= 10) return
  formStages.value.push(newStageDraft({ key: `stage-${formStages.value.length + 1}`, label: '', quorum: 1 }))
}

function removeStage(idx: number) {
  if (formStages.value.length <= 1) return
  formStages.value.splice(idx, 1)
}

function moveStage(idx: number, dir: -1 | 1) {
  const next = idx + dir
  if (next < 0 || next >= formStages.value.length) return
  const arr = [...formStages.value]
  const [moved] = arr.splice(idx, 1)
  arr.splice(next, 0, moved)
  formStages.value = arr
}

async function savePolicy() {
  formError.value = null
  const displayName = formDisplayName.value.trim()
  if (!displayName) {
    formError.value = 'Display name is required.'
    return
  }

  const name = editingPolicy.value
    ? editingPolicy.value.metadata.name
    : (formName.value.trim() || slugifyName(displayName))
  if (!NAME_PATTERN.test(name)) {
    formError.value = 'Object name must be lowercase letters, numbers, and hyphens (e.g. saas-procurement).'
    return
  }

  const slaHours = Math.trunc(Number(formSLAHours.value))
  if (!Number.isFinite(slaHours) || slaHours < 1 || slaHours > 720) {
    formError.value = 'SLA hours must be between 1 and 720.'
    return
  }

  const rawMin = formMinAmountDollars.value.replace(/[$,\s]/g, '') || '0'
  if (!/^\d+(\.\d{1,2})?$/.test(rawMin)) {
    formError.value = 'Minimum amount must be a valid non-negative number.'
    return
  }
  const [whole, frac = ''] = rawMin.split('.')
  const minAmountCents = Number(whole) * 100 + Number(frac.padEnd(2, '0'))

  const stages: PolicyStage[] = []
  const seenKeys = new Set<string>()
  for (let i = 0; i < formStages.value.length; i++) {
    const s = formStages.value[i]
    const label = s.label.trim()
    const key = (s.key.trim() || slugifyName(label) || `stage-${i + 1}`)
    if (!label) {
      formError.value = `Stage ${i + 1} needs a label.`
      return
    }
    if (seenKeys.has(key)) {
      formError.value = `Duplicate stage key "${key}". Each stage key must be unique.`
      return
    }
    seenKeys.add(key)
    const approvers = parseApprovers(s.approversText)
    if (approvers.length === 0) {
      formError.value = `Stage "${label}" requires at least one approver.`
      return
    }
    const quorum = Math.trunc(Number(s.quorum))
    if (!Number.isFinite(quorum) || quorum < 1) {
      formError.value = `Stage "${label}" quorum must be at least 1.`
      return
    }
    if (quorum > approvers.length) {
      formError.value = `Stage "${label}" quorum (${quorum}) cannot exceed its approver count (${approvers.length}).`
      return
    }
    stages.push({ key, label, approvers, quorum })
  }

  const tags = formTags.value.split(',').map(t => t.trim()).filter(Boolean)
  const spec = {
    displayName,
    description: formDescription.value.trim() || undefined,
    category: formCategory.value as ApprovalCategory,
    minAmountCents,
    slaHours,
    stages,
    tags: tags.length > 0 ? tags : undefined,
  }

  saving.value = true
  try {
    if (editingPolicy.value) {
      await props.api.updatePolicy({
        ...editingPolicy.value,
        spec,
      })
      toast('ok', `Updated policy ${name}.`)
    } else {
      await props.api.createPolicy(makePolicyObject(name, spec))
      toast('ok', `Created policy ${name}.`)
    }
    showModal.value = false
    await load()
  } catch (e) {
    formError.value = errorMessage(e)
  } finally {
    saving.value = false
  }
}

async function deletePolicy(pol: ApprovalPolicy) {
  const ok = await confirmDialog({
    title: `Delete policy ${pol.metadata.name}?`,
    message: 'Existing requests referencing this policy will report PolicyNotFound until reassigned.',
    confirmLabel: 'Delete policy',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deletePolicy(pol.metadata.name, pol.metadata.uid)
    toast('ok', `Deleted policy ${pol.metadata.name}.`)
    await load()
  } catch (e) {
    error.value = errorMessage(e)
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Approval Policies"
    subtitle="Configure reusable multi-stage workflows, approver groups, quorum counts, and SLA targets."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button class="k-btn k-btn--primary" type="button" @click="openCreate">
        <Plus :size="14" aria-hidden="true" />
        New Policy
      </button>
    </template>

    <div v-if="loaded && policies.length === 0" class="ap-card">
      <div class="ap-empty">
        <div class="ap-empty-icon">
          <ShieldCheck :size="22" aria-hidden="true" />
        </div>
        <h3 class="ap-empty-title">No approval policies configured</h3>
        <p class="ap-empty-desc">Create your first multi-stage approval policy with sequential stages, quorum requirements, and SLA hours.</p>
        <div class="ap-empty-actions">
          <button class="k-btn k-btn--primary" type="button" @click="openCreate">
            <Plus :size="14" aria-hidden="true" />
            New Policy
          </button>
        </div>
      </div>
    </div>

    <div v-else class="ap-policy-grid">
      <section
        v-for="pol in policies"
        :key="pol.metadata.name"
        class="ap-card"
        :style="focusName === pol.metadata.name ? 'border-color: var(--color-accent, #6b48e8);' : undefined"
      >
        <div class="ap-card-header">
          <div class="ap-card-title-group">
            <h2 class="ap-card-title">{{ pol.spec?.displayName || pol.metadata.name }}</h2>
            <p class="ap-card-desc"><code>{{ pol.metadata.name }}</code></p>
          </div>
          <div class="ap-card-actions">
            <button class="k-btn k-btn--ghost" type="button" @click="openEdit(pol)">
              <Pencil :size="12" aria-hidden="true" />
              Edit
            </button>
            <button class="k-btn k-btn--danger" type="button" aria-label="Delete policy" @click="deletePolicy(pol)">
              <Trash2 :size="12" aria-hidden="true" />
            </button>
          </div>
        </div>

        <div class="ap-card-body ap-sections">
          <p v-if="pol.spec?.description" class="ap-justification ap-muted">{{ pol.spec.description }}</p>

          <div class="ap-action-group">
            <span class="ap-pill ap-pill--accent">{{ formatCategory(pol.spec?.category) }}</span>
            <span class="ap-pill">
              <Clock :size="11" aria-hidden="true" />
              {{ pol.spec?.slaHours ?? 24 }}h SLA
            </span>
            <span v-if="(pol.spec?.minAmountCents ?? 0) > 0" class="ap-pill">
              Min {{ formatCents(pol.spec!.minAmountCents!, 'USD') }}
            </span>
            <span class="ap-pill">{{ pluralize(pol.spec?.stages?.length ?? 0, 'stage') }}</span>
          </div>

          <div class="ap-pipeline" aria-label="Stage pipeline">
            <template v-for="(stage, idx) in (pol.spec?.stages ?? [])" :key="stage.key">
              <span class="ap-pipeline-stage">
                <strong>{{ stage.label }}</strong>
                <span class="ap-muted">({{ stage.quorum }}/{{ stage.approvers.length }})</span>
              </span>
              <ArrowRight
                v-if="idx < (pol.spec?.stages?.length ?? 0) - 1"
                :size="13"
                class="ap-pipeline-arrow"
                aria-hidden="true"
              />
            </template>
          </div>

          <div class="ap-policy-metrics">
            <div class="ap-policy-metric">
              <span class="ap-policy-metric-label">Requests</span>
              <span class="ap-policy-metric-val">{{ pol.status?.requestCount ?? 0 }}</span>
            </div>
            <div class="ap-policy-metric">
              <span class="ap-policy-metric-label">Pending</span>
              <span class="ap-policy-metric-val">{{ pol.status?.pendingCount ?? 0 }}</span>
            </div>
            <div class="ap-policy-metric">
              <span class="ap-policy-metric-label">Breached</span>
              <span class="ap-policy-metric-val" :style="(pol.status?.breachedCount ?? 0) > 0 ? 'color: var(--color-danger, #b22a32);' : undefined">
                {{ pol.status?.breachedCount ?? 0 }}
              </span>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Create / Edit Policy Modal -->
    <ModalDialog
      :open="showModal"
      size="lg"
      panel-class="ap-modal-scope"
      :title="editingPolicy ? `Edit Policy: ${editingPolicy.metadata.name}` : 'New Approval Policy'"
      description="Configure sequential review stages, authorized approvers, unique-vote quorum, and SLA hours."
      @close="showModal = false"
    >
      <form class="ap-modal-stack" @submit.prevent="savePolicy">
        <div v-if="formError" class="ap-notice ap-notice--danger">
          <AlertTriangle :size="14" aria-hidden="true" />
          <span>{{ formError }}</span>
        </div>

        <div class="ap-form-grid">
          <div class="ap-field">
            <label class="ap-field-label" for="pol-display">Display Name</label>
            <input id="pol-display" v-model="formDisplayName" class="k-input" placeholder="e.g. SaaS Procurement" required />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="pol-name">Object Name</label>
            <input
              id="pol-name"
              v-model="formName"
              class="k-input"
              placeholder="auto-generated from display name"
              :disabled="!!editingPolicy"
            />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="pol-category">Category</label>
            <FormSelect id="pol-category" v-model="formCategory" :options="CATEGORY_OPTIONS" />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="pol-sla">SLA Hours</label>
            <input id="pol-sla" v-model.number="formSLAHours" type="number" min="1" max="720" class="k-input" />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="pol-min">Min Amount (USD)</label>
            <input id="pol-min" v-model="formMinAmountDollars" class="k-input" placeholder="0.00" inputmode="decimal" />
          </div>

          <div class="ap-field">
            <label class="ap-field-label" for="pol-tags">Tags (comma-separated)</label>
            <input id="pol-tags" v-model="formTags" class="k-input" placeholder="finance, soc2" />
          </div>

          <div class="ap-field ap-field--full">
            <label class="ap-field-label" for="pol-desc">Description</label>
            <textarea id="pol-desc" v-model="formDescription" class="k-input" rows="2" placeholder="When this policy applies…" />
          </div>
        </div>

        <div class="ap-stage-section-head">
          <span class="ap-field-label">Sequential Stages ({{ formStages.length }}/10)</span>
          <button class="k-btn k-btn--ghost ap-btn-sm" type="button" :disabled="formStages.length >= 10" @click="addStage">
            <Plus :size="12" aria-hidden="true" />
            Add Stage
          </button>
        </div>

        <div v-for="(stage, idx) in formStages" :key="stage.id" class="ap-stage-builder-item">
          <div class="ap-stage-builder-head">
            <span class="ap-field-label">Stage {{ idx + 1 }}</span>
            <div class="ap-row-end">
              <button class="k-btn k-btn--text" type="button" :disabled="idx === 0" aria-label="Move stage up" @click="moveStage(idx, -1)">
                <ArrowUp :size="13" aria-hidden="true" />
              </button>
              <button class="k-btn k-btn--text" type="button" :disabled="idx === formStages.length - 1" aria-label="Move stage down" @click="moveStage(idx, 1)">
                <ArrowDown :size="13" aria-hidden="true" />
              </button>
              <button class="k-btn k-btn--text" type="button" :disabled="formStages.length <= 1" aria-label="Remove stage" @click="removeStage(idx)">
                <Trash2 :size="13" aria-hidden="true" />
              </button>
            </div>
          </div>

          <div class="ap-form-grid">
            <div class="ap-field">
              <label class="ap-field-label">Label</label>
              <input v-model="stage.label" class="k-input" placeholder="e.g. Security Review" />
            </div>
            <div class="ap-field">
              <label class="ap-field-label">Key</label>
              <input v-model="stage.key" class="k-input" placeholder="e.g. security" />
            </div>
            <div class="ap-field">
              <label class="ap-field-label">Approvers (comma or newline)</label>
              <input v-model="stage.approversText" class="k-input" placeholder="alice@co.io, bob@co.io" />
            </div>
            <div class="ap-field">
              <label class="ap-field-label">Quorum (unique votes)</label>
              <input v-model.number="stage.quorum" type="number" min="1" class="k-input" />
            </div>
          </div>
        </div>
      </form>

      <template #footer>
        <div class="ap-modal-footer-row">
          <button class="k-btn k-btn--ghost" type="button" @click="showModal = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="button" :disabled="saving" @click="savePolicy">
            {{ saving ? 'Saving…' : editingPolicy ? 'Save Changes' : 'Create Policy' }}
          </button>
        </div>
      </template>
    </ModalDialog>
  </ResourcePage>
</template>
