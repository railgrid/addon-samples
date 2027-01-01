<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { MessageSquare, Plus, ShieldAlert, ShieldCheck, ShieldOff, X } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  NAME_PATTERN,
  formatTimestamp,
  freezeIsActive,
  freezePhase,
  fromDatetimeLocal,
  newFreezeWindow,
  overrideIsActive,
  overridePhase,
  phaseTone,
  splitList,
  toDatetimeLocal,
  type DeployOverride,
  type FreezeWindow,
  type GateDecision,
} from '../addon'
import { errorMessage, type ReleaseGatesAPI } from '../api'
import { canAskAssistant, type ReleaseGatesContext } from '../context'
import { routePath } from '../routes'
import { askDeleteFreeze, deleteFreeze } from './confirm'

const props = defineProps<{
  api: ReleaseGatesAPI
  ctx: ReleaseGatesContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const {
  items: freezes,
  synced: freezesSynced,
  error: freezesError,
} = useWatchedCollection<FreezeWindow>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.freezesWatchTarget(),
}))

const {
  items: overrides,
  synced: overridesSynced,
} = useWatchedCollection<DeployOverride>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.overridesWatchTarget(),
}))

const showCreate = ref(false)
const showAllFreezes = ref(false)
const deleting = ref<Record<string, boolean>>({})
const actionError = ref('')

// Check Deploy Gate state
const checkFreeze = ref('')
const checkEnv = ref('prod')
const checkService = ref('')
const checking = ref(false)
const checkError = ref('')
const checkResult = ref<GateDecision | null>(null)

// Create Freeze form state
const now = new Date()
const defaultStart = toDatetimeLocal(now)
const defaultEnd = toDatetimeLocal(new Date(now.getTime() + 2 * 60 * 60 * 1000))

const fwName = ref('')
const fwDisplayName = ref('')
const fwEnvironments = ref('prod')
const fwServices = ref('')
const fwStartsAt = ref(defaultStart)
const fwEndsAt = ref(defaultEnd)
const fwReason = ref('')
const fwOwner = ref('')
const fwError = ref('')
const creating = ref(false)

const activeFreezes = computed(() => freezes.value.filter(fw => freezeIsActive(fw)))
const scheduledFreezes = computed(() => freezes.value.filter(fw => freezePhase(fw) === 'Scheduled'))
const activeOverridesCount = computed(() => overrides.value.filter(o => overrideIsActive(o)).length)
const pendingOverridesCount = computed(() => overrides.value.filter(o => overridePhase(o) === 'Pending').length)

const bannerState = computed(() => {
  if (activeFreezes.value.length > 0) {
    const count = activeFreezes.value.length
    const envs = Array.from(new Set(activeFreezes.value.flatMap(fw => fw.spec?.environments ?? []))).join(', ')
    return {
      variant: 'rg-banner--blocked',
      icon: ShieldOff,
      badge: 'Blocked',
      tone: 'danger' as const,
      title: `${count} active freeze ${count === 1 ? 'window' : 'windows'} blocking deploys`,
      text: envs
        ? `Affected environments: ${envs}. Approved overrides temporarily lift matching freezes.`
        : 'Matching deployments require an approved DeployOverride.',
    }
  }
  if (scheduledFreezes.value.length > 0) {
    const next = [...scheduledFreezes.value].sort((a, b) =>
      Date.parse(a.spec?.startsAt ?? '') - Date.parse(b.spec?.startsAt ?? ''),
    )[0]
    return {
      variant: 'rg-banner--scheduled',
      icon: ShieldAlert,
      badge: 'Scheduled',
      tone: 'warning' as const,
      title: 'Deploys are currently open — upcoming freeze scheduled',
      text: `Next window "${next.spec?.displayName || next.metadata.name}" starts ${formatTimestamp(next.spec?.startsAt)}.`,
    }
  }
  return {
    variant: 'rg-banner--open',
    icon: ShieldCheck,
    badge: 'Open',
    tone: 'success' as const,
    title: 'All deployment gates are open',
    text: 'No active or scheduled freeze windows are blocking deployments in this workspace.',
  }
})

const freezeOptions = computed<FormSelectOption[]>(() =>
  freezes.value.map(fw => ({
    value: fw.metadata.name,
    label: fw.spec?.displayName ? `${fw.spec.displayName} (${fw.metadata.name})` : fw.metadata.name,
  })),
)

const effectiveCheckFreeze = computed({
  get: () => checkFreeze.value || freezes.value[0]?.metadata.name || '',
  set: (value: string) => { checkFreeze.value = value },
})

const visibleFreezes = computed(() => {
  if (showAllFreezes.value) return freezes.value
  return freezes.value.filter(fw => {
    const phase = freezePhase(fw)
    return phase !== 'Ended'
  })
})

const columns = [
  { key: 'name', label: 'Window', primary: true },
  { key: 'environments', label: 'Environments' },
  { key: 'services', label: 'Services' },
  { key: 'startsAt', label: 'Starts' },
  { key: 'endsAt', label: 'Ends' },
  { key: 'phase', label: 'Phase' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() => visibleFreezes.value.map(fw => ({
  name: fw.metadata.name,
  displayName: fw.spec?.displayName ?? '',
  uid: fw.metadata.uid,
  environments: fw.spec?.environments ?? [],
  services: fw.spec?.services ?? [],
  startsAt: formatTimestamp(fw.spec?.startsAt),
  endsAt: formatTimestamp(fw.spec?.endsAt),
  phase: deleting.value[fw.metadata.name] ? 'Deleting' : freezePhase(fw),
  actions: '',
})))

const showAsk = computed(() => canAskAssistant(props.ctx))
const detail = (name: unknown) => routePath({ page: 'freeze-detail', name: String(name) })

function askAssistant() {
  const activeNames = activeFreezes.value.map(fw => fw.metadata.name).join(', ') || 'none'
  const scheduledNames = scheduledFreezes.value.map(fw => fw.metadata.name).join(', ') || 'none'
  props.ctx.askAssistant?.(
    `Summarize our current release gates in this workspace: active freezes (${activeNames}), scheduled freezes (${scheduledNames}), ${activeOverridesCount.value} active overrides, and ${pendingOverridesCount.value} pending override requests. Flag any conflicts or upcoming freeze windows.`,
  )
}

async function runCheck() {
  checkError.value = ''
  checkResult.value = null
  const targetFreeze = effectiveCheckFreeze.value
  if (!checkEnv.value.trim()) {
    checkError.value = 'Enter an environment to evaluate.'
    return
  }
  if (!targetFreeze) {
    checkResult.value = {
      allowed: true,
      reason: `Allowed for ${checkEnv.value.trim()}${checkService.value.trim() ? '/' + checkService.value.trim() : ''}: no freeze windows exist in this workspace.`,
    }
    return
  }
  checking.value = true
  try {
    checkResult.value = await props.api.checkAllowed(targetFreeze, checkEnv.value.trim(), checkService.value.trim())
  } catch (e) {
    checkError.value = errorMessage(e)
  } finally {
    checking.value = false
  }
}

async function createFreeze() {
  fwError.value = ''
  const name = fwName.value.trim()
  const environments = splitList(fwEnvironments.value)
  const startsAt = fromDatetimeLocal(fwStartsAt.value)
  const endsAt = fromDatetimeLocal(fwEndsAt.value)

  if (!NAME_PATTERN.test(name) || name.length > 63) {
    fwError.value = 'Name must use lowercase letters, digits, and dashes (max 63 chars).'
    return
  }
  if (environments.length === 0) {
    fwError.value = 'Specify at least one target environment.'
    return
  }
  if (!startsAt || !endsAt) {
    fwError.value = 'Both start and end timestamps are required.'
    return
  }
  if (Date.parse(endsAt) <= Date.parse(startsAt)) {
    fwError.value = 'End time must be after start time.'
    return
  }

  creating.value = true
  try {
    await props.api.createFreeze(newFreezeWindow({
      name,
      displayName: fwDisplayName.value,
      environments,
      services: splitList(fwServices.value),
      startsAt,
      endsAt,
      reason: fwReason.value,
      owner: fwOwner.value,
    }))
    toast('ok', `Freeze window ${name} created.`)
    showCreate.value = false
    fwName.value = ''
    fwDisplayName.value = ''
    fwServices.value = ''
    fwReason.value = ''
    fwOwner.value = ''
  } catch (e) {
    fwError.value = isKubeAlreadyExists(e) ? `Freeze window "${name}" already exists.` : errorMessage(e)
  } finally {
    creating.value = false
  }
}

async function removeRow(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askDeleteFreeze(name))) return
  actionError.value = ''
  deleting.value = { ...deleting.value, [name]: true }
  try {
    await deleteFreeze(props.api, name, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    actionError.value = `Could not delete ${name}: ${errorMessage(e)}`
  } finally {
    const next = { ...deleting.value }
    delete next[name]
    deleting.value = next
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Release Gates"
    subtitle="Time-bounded deployment freeze windows and live deploy gate checks."
    :loaded="freezesSynced"
    :error="freezesError || null"
    :stale="freezesSynced && !!freezesError"
  >
    <template #actions>
      <a class="k-btn k-btn--ghost" :href="href('overrides')" @click="go('overrides', $event)">
        Overrides ({{ pendingOverridesCount }} pending)
      </a>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" @click="askAssistant">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="showCreate = !showCreate">
        <component :is="showCreate ? X : Plus" :size="14" aria-hidden="true" />
        {{ showCreate ? 'Close form' : 'New freeze window' }}
      </button>
    </template>

    <div class="rg-sections">
      <!-- Live deploy status banner -->
      <section class="rg-banner" :class="bannerState.variant" aria-live="polite">
        <div class="rg-banner__body">
          <h2 class="rg-banner__title">
            <component :is="bannerState.icon" :size="18" aria-hidden="true" />
            <span>{{ bannerState.title }}</span>
            <StatusBadge :status="bannerState.badge" :tone="bannerState.tone" />
          </h2>
          <p class="rg-banner__text">{{ bannerState.text }}</p>
        </div>
        <a class="k-btn k-btn--ghost" :href="href('overrides')" @click="go('overrides', $event)">
          Manage overrides
        </a>
      </section>

      <!-- KPI strip -->
      <div class="rg-kpi-row">
        <div class="rg-kpi-card">
          <span class="k-eyebrow">Active freezes</span>
          <span class="k-kpi rg-kpi-value">{{ activeFreezes.length }}</span>
          <span class="rg-kpi-meta">Currently blocking deploys</span>
        </div>
        <div class="rg-kpi-card">
          <span class="k-eyebrow">Scheduled freezes</span>
          <span class="k-kpi rg-kpi-value">{{ scheduledFreezes.length }}</span>
          <span class="rg-kpi-meta">Upcoming windows</span>
        </div>
        <div class="rg-kpi-card">
          <span class="k-eyebrow">Active overrides</span>
          <span class="k-kpi rg-kpi-value">{{ overridesSynced ? activeOverridesCount : '—' }}</span>
          <span class="rg-kpi-meta">Approved and unexpired</span>
        </div>
        <div class="rg-kpi-card">
          <span class="k-eyebrow">Pending approvals</span>
          <span class="k-kpi rg-kpi-value">{{ overridesSynced ? pendingOverridesCount : '—' }}</span>
          <span class="rg-kpi-meta">Awaiting reviewer action</span>
        </div>
      </div>

      <!-- Create Freeze Window inline form -->
      <section v-if="showCreate" class="rg-panel" aria-label="Create freeze window">
        <div class="rg-panel__header">
          <div>
            <h3 class="rg-panel__title">New freeze window</h3>
            <p class="rg-panel__description">Blocks matching deploys while startsAt &lt;= now &lt; endsAt. Leave services blank to freeze all services.</p>
          </div>
        </div>
        <form class="rg-sections" novalidate @submit.prevent="createFreeze">
          <div class="rg-form-grid">
            <label class="rg-field" for="rg-fw-name">
              <span class="rg-field-label">Object name</span>
              <input id="rg-fw-name" v-model="fwName" class="k-input" placeholder="holiday-freeze-2026" autocomplete="off" required />
            </label>
            <label class="rg-field" for="rg-fw-display">
              <span class="rg-field-label">Display name (optional)</span>
              <input id="rg-fw-display" v-model="fwDisplayName" class="k-input" placeholder="Holiday Release Freeze" autocomplete="off" />
            </label>
            <label class="rg-field" for="rg-fw-envs">
              <span class="rg-field-label">Environments (comma-separated)</span>
              <input id="rg-fw-envs" v-model="fwEnvironments" class="k-input" placeholder="prod, staging" autocomplete="off" required />
            </label>
            <label class="rg-field" for="rg-fw-services">
              <span class="rg-field-label">Services (optional, comma-separated)</span>
              <input id="rg-fw-services" v-model="fwServices" class="k-input" placeholder="Leave empty for all services" autocomplete="off" />
            </label>
            <label class="rg-field" for="rg-fw-start">
              <span class="rg-field-label">Starts at (local time)</span>
              <input id="rg-fw-start" v-model="fwStartsAt" class="k-input" type="datetime-local" required />
            </label>
            <label class="rg-field" for="rg-fw-end">
              <span class="rg-field-label">Ends at (local time)</span>
              <input id="rg-fw-end" v-model="fwEndsAt" class="k-input" type="datetime-local" required />
            </label>
            <label class="rg-field" for="rg-fw-owner">
              <span class="rg-field-label">Owner (optional)</span>
              <input id="rg-fw-owner" v-model="fwOwner" class="k-input" placeholder="platform-eng" autocomplete="off" />
            </label>
            <label class="rg-field rg-field--full" for="rg-fw-reason">
              <span class="rg-field-label">Reason (optional)</span>
              <textarea id="rg-fw-reason" v-model="fwReason" class="k-input" rows="2" placeholder="Peak traffic window — hotfixes require override approval." />
            </label>
          </div>
          <InlineNotification v-if="fwError" tone="error" :message="fwError" dismissible @dismiss="fwError = ''" />
          <div class="rg-form-actions">
            <button class="k-btn k-btn--ghost" type="button" @click="showCreate = false">Cancel</button>
            <button class="k-btn k-btn--primary" type="submit" :disabled="creating">
              {{ creating ? 'Creating…' : 'Create freeze window' }}
            </button>
          </div>
        </form>
      </section>

      <!-- Interactive Check Deploy Gate tester -->
      <section class="rg-panel" aria-label="Check deploy gate">
        <div class="rg-panel__header">
          <div>
            <h3 class="rg-panel__title">Check Deploy Gate</h3>
            <p class="rg-panel__description">Test whether a deployment to an environment and service is allowed right now using the live evaluation verb.</p>
          </div>
        </div>
        <form class="rg-inline-form" @submit.prevent="runCheck">
          <label class="rg-field rg-field--grow" for="rg-check-env">
            <span class="rg-field-label">Environment</span>
            <input id="rg-check-env" v-model="checkEnv" class="k-input" placeholder="prod" autocomplete="off" required />
          </label>
          <label class="rg-field rg-field--grow" for="rg-check-service">
            <span class="rg-field-label">Service (optional)</span>
            <input id="rg-check-service" v-model="checkService" class="k-input" placeholder="payments-api" autocomplete="off" />
          </label>
          <div v-if="freezeOptions.length > 0" class="rg-field rg-field--grow">
            <span class="rg-field-label">Evaluation context window</span>
            <FormSelect
              v-model="effectiveCheckFreeze"
              :options="freezeOptions"
              aria-label="Evaluation context window"
              placeholder="Select freeze window"
            />
          </div>
          <button class="k-btn k-btn--primary" type="submit" :disabled="checking">
            {{ checking ? 'Checking…' : 'Check gate' }}
          </button>
        </form>
        <InlineNotification v-if="checkError" tone="error" :message="checkError" dismissible @dismiss="checkError = ''" />
        <InlineNotification
          v-if="checkResult"
          :tone="checkResult.allowed ? 'success' : 'error'"
          :title="checkResult.allowed ? 'Deploy allowed' : `Deploy blocked by ${checkResult.blockedByFreeze}`"
          :message="checkResult.reason"
          dismissible
          @dismiss="checkResult = null"
        />
      </section>

      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <!-- Freeze windows table -->
      <div class="rg-panel">
        <div class="rg-panel__header">
          <div>
            <h3 class="rg-panel__title">Freeze windows</h3>
            <p class="rg-panel__description">
              {{ showAllFreezes ? 'Showing all freeze windows including ended history.' : 'Showing active and scheduled freeze windows.' }}
            </p>
          </div>
          <button class="k-btn k-btn--ghost" type="button" @click="showAllFreezes = !showAllFreezes">
            {{ showAllFreezes ? 'Hide ended' : 'Show ended' }}
          </button>
        </div>

        <ResourceTable
          :columns="columns"
          :rows="rows"
          aria-label="Freeze windows"
          row-key="name"
          searchable
          search-placeholder="Search freeze windows…"
          :loaded="freezesSynced"
          empty-text="No active or scheduled freeze windows."
          :row-aria-label="(row) => `Open freeze window ${String(row.name)}`"
          @row-click="(row) => go(detail(row.name))"
        >
          <template #name="{ row, value }">
            <a class="k-btn k-btn--text k-table-resource-link" :href="href(detail(value))" @click.stop="go(detail(value), $event)">
              {{ row.displayName || value }}
            </a>
          </template>
          <template #environments="{ row }">
            <div class="rg-chips">
              <span v-for="env in (row.environments as string[])" :key="env" class="rg-chip">{{ env }}</span>
            </div>
          </template>
          <template #services="{ row }">
            <span v-if="!(row.services as string[]).length" class="rg-muted">All services</span>
            <div v-else class="rg-chips">
              <span v-for="svc in (row.services as string[])" :key="svc" class="rg-chip">{{ svc }}</span>
            </div>
          </template>
          <template #phase="{ row }">
            <StatusBadge :status="String(row.phase)" :tone="phaseTone(String(row.phase))" />
          </template>
          <template #actions="{ row }">
            <div class="rg-row-actions">
              <ResourceTableDeleteButton
                :label="`Delete freeze window ${String(row.name)}`"
                :busy-label="`Deleting freeze window ${String(row.name)}…`"
                :busy="!!deleting[String(row.name)]"
                :disabled="!!deleting[String(row.name)]"
                @click="removeRow(row)"
              />
            </div>
          </template>
        </ResourceTable>
      </div>
    </div>
  </ResourcePage>
</template>
