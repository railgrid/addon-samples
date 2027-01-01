<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Check, Plus, ShieldBan, X } from 'lucide-vue-next'
import { computed, onScopeDispose, ref } from 'vue'
import { formatTTL, grantPhase, grantPhaseTone, type AccessGrant } from '../addon'
import { errorMessage, type K8sAccessAPI } from '../api'
import type { K8sAccessContext } from '../context'
import { routePath } from '../routes'
import { askToDeleteGrant, removeGrant } from './remove'

const props = defineProps<{
  api: K8sAccessAPI
  ctx: K8sAccessContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

type Tab = 'pending' | 'active' | 'history'
type ActionKind = 'approve' | 'deny' | 'revoke'

const { items, synced, error } = useWatchedCollection<AccessGrant>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchGrants(),
}))

const activeTab = ref<Tab>('pending')
const nowMs = ref(Date.now())
const ticker = window.setInterval(() => {
  nowMs.value = Date.now()
}, 1000)
onScopeDispose(() => window.clearInterval(ticker))

const actionError = ref('')
const deleting = ref<Record<string, boolean>>({})
const decision = ref<{ name: string; action: ActionKind; note: string; busy: boolean } | null>(null)

const pendingItems = computed(() => items.value.filter(g => grantPhase(g) === 'Pending'))
const activeItems = computed(() => items.value.filter(g => grantPhase(g) === 'Active'))
const historyItems = computed(() =>
  items.value.filter(g => ['Expired', 'Denied', 'Revoked', 'Deleting'].includes(grantPhase(g))),
)

const visibleItems = computed(() => {
  if (activeTab.value === 'pending') return pendingItems.value
  if (activeTab.value === 'active') return activeItems.value
  return historyItems.value
})

const columns = computed(() => {
  if (activeTab.value === 'active') {
    return [
      { key: 'name', label: 'Grant', primary: true },
      { key: 'policyRef', label: 'Policy' },
      { key: 'subject', label: 'Subject' },
      { key: 'ttl', label: 'Time Left' },
      { key: 'phase', label: 'Phase' },
      { key: 'actions', label: '', ariaLabel: 'Actions' },
    ]
  }
  return [
    { key: 'name', label: 'Grant', primary: true },
    { key: 'policyRef', label: 'Policy' },
    { key: 'subject', label: 'Subject' },
    { key: 'duration', label: 'Duration' },
    { key: 'phase', label: 'Phase' },
    { key: 'actions', label: '', ariaLabel: 'Actions' },
  ]
})

const rows = computed(() =>
  visibleItems.value.map(grant => {
    const phase = deleting.value[grant.metadata.name] ? 'Deleting' : grantPhase(grant)
    return {
      name: grant.metadata.name,
      uid: grant.metadata.uid,
      policyRef: grant.spec?.policyRef ?? '—',
      subject: grant.spec?.subject ?? '—',
      duration: `${grant.spec?.durationMinutes ?? 0}m`,
      ttl: formatTTL(grant.status?.expiresAt, nowMs.value),
      phase,
      tone: grantPhaseTone(phase),
      actions: '',
    }
  }),
)

const emptyText = computed(() => {
  if (activeTab.value === 'pending') return 'No pending access requests.'
  if (activeTab.value === 'active') return 'No active access grants.'
  return 'No expired, denied, or revoked grants yet.'
})

const grantDetail = (name: unknown) => routePath({ page: 'grant-detail', name: String(name) })
const policyDetail = (name: unknown) => routePath({ page: 'policy-detail', name: String(name) })

function openDecision(name: string, action: ActionKind) {
  actionError.value = ''
  decision.value = { name, action, note: '', busy: false }
}

async function submitDecision() {
  if (!decision.value) return
  const current = decision.value
  if (current.action === 'deny' && !current.note.trim()) {
    actionError.value = 'A note is required when denying an access request.'
    return
  }
  decision.value = { ...current, busy: true }
  actionError.value = ''
  try {
    if (current.action === 'approve') {
      await props.api.approveGrant(current.name, current.note.trim() || undefined)
      toast('ok', `Access grant ${current.name} approved.`)
    } else if (current.action === 'deny') {
      await props.api.denyGrant(current.name, current.note.trim())
      toast('info', `Access grant ${current.name} denied.`)
    } else {
      await props.api.revokeGrant(current.name, current.note.trim() || undefined)
      toast('info', `Access grant ${current.name} revoked.`)
    }
    decision.value = null
  } catch (e) {
    actionError.value = errorMessage(e)
    if (decision.value) decision.value = { ...decision.value, busy: false }
  }
}

async function destroy(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDeleteGrant(name))) return
  actionError.value = ''
  deleting.value = { ...deleting.value, [name]: true }
  try {
    await removeGrant(props.api, name, row.uid ? String(row.uid) : undefined)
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
    title="Access Grants"
    subtitle="Request, approve, monitor, and revoke time-bounded Kubernetes RBAC access on edge clusters."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <a class="k-btn k-btn--ghost" :href="href('accesspolicies')" @click="go('accesspolicies', $event)">
        Policies
      </a>
      <a class="k-btn k-btn--primary" :href="href('accessgrants/new')" @click="go('accessgrants/new', $event)">
        <Plus :size="14" aria-hidden="true" /> New Request
      </a>
    </template>

    <div class="ka-sections">
      <div class="ka-kpi-row">
        <div class="ka-kpi-card">
          <span class="k-eyebrow">Pending</span>
          <span class="k-kpi">{{ pendingItems.length }}</span>
        </div>
        <div class="ka-kpi-card">
          <span class="k-eyebrow">Active</span>
          <span class="k-kpi">{{ activeItems.length }}</span>
        </div>
        <div class="ka-kpi-card">
          <span class="k-eyebrow">History</span>
          <span class="k-kpi">{{ historyItems.length }}</span>
        </div>
      </div>

      <nav class="ka-tabs" role="tablist" aria-label="Access grant status">
        <button
          type="button"
          role="tab"
          class="ka-tab"
          :class="{ 'ka-tab--active': activeTab === 'pending' }"
          :aria-selected="activeTab === 'pending'"
          @click="activeTab = 'pending'; decision = null"
        >
          Pending <span class="ka-tab-count">{{ pendingItems.length }}</span>
        </button>
        <button
          type="button"
          role="tab"
          class="ka-tab"
          :class="{ 'ka-tab--active': activeTab === 'active' }"
          :aria-selected="activeTab === 'active'"
          @click="activeTab = 'active'; decision = null"
        >
          Active <span class="ka-tab-count">{{ activeItems.length }}</span>
        </button>
        <button
          type="button"
          role="tab"
          class="ka-tab"
          :class="{ 'ka-tab--active': activeTab === 'history' }"
          :aria-selected="activeTab === 'history'"
          @click="activeTab = 'history'; decision = null"
        >
          History <span class="ka-tab-count">{{ historyItems.length }}</span>
        </button>
      </nav>

      <InlineNotification v-if="actionError" tone="error" :message="actionError" dismissible @dismiss="actionError = ''" />

      <form v-if="decision" class="ka-decision-card" @submit.prevent="submitDecision">
        <div class="ka-decision-header">
          <h3 class="ka-decision-title">
            {{ decision.action === 'approve' ? 'Approve' : decision.action === 'deny' ? 'Deny' : 'Revoke' }}
            grant <span class="ka-mono">{{ decision.name }}</span>
          </h3>
          <button class="k-btn k-btn--text" type="button" @click="decision = null">Cancel</button>
        </div>
        <label class="ka-field" for="ka-inline-note">
          <span class="ka-field-label">
            {{ decision.action === 'deny' ? 'Denial reason (required)' : 'Note (optional)' }}
          </span>
          <input
            id="ka-inline-note"
            v-model="decision.note"
            class="k-input"
            :placeholder="decision.action === 'deny' ? 'Explain why this request is denied' : 'Optional audit note'"
            :required="decision.action === 'deny'"
          />
        </label>
        <div class="ka-decision-actions">
          <button class="k-btn k-btn--ghost" type="button" :disabled="decision.busy" @click="decision = null">
            Cancel
          </button>
          <button
            class="k-btn"
            :class="decision.action === 'approve' ? 'k-btn--primary' : 'k-btn--danger'"
            type="submit"
            :disabled="decision.busy"
          >
            {{
              decision.busy
                ? 'Submitting…'
                : decision.action === 'approve'
                  ? 'Confirm Approve'
                  : decision.action === 'deny'
                    ? 'Confirm Deny'
                    : 'Confirm Revoke'
            }}
          </button>
        </div>
      </form>

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="Access Grants"
        row-key="name"
        searchable
        search-placeholder="Search grants…"
        :loaded="synced"
        :empty-text="emptyText"
        :row-aria-label="(row) => `Open access grant ${String(row.name)}`"
        @row-click="(row) => go(grantDetail(row.name))"
      >
        <template #name="{ value }">
          <a
            class="k-btn k-btn--ghost k-table-resource-link"
            :href="href(grantDetail(value))"
            @click.stop="go(grantDetail(value), $event)"
          >
            {{ value }}
          </a>
        </template>
        <template #policyRef="{ value }">
          <a
            v-if="value && value !== '—'"
            class="k-btn k-btn--text"
            :href="href(policyDetail(value))"
            @click.stop="go(policyDetail(value), $event)"
          >
            {{ value }}
          </a>
          <span v-else>—</span>
        </template>
        <template #ttl="{ value }">
          <span class="ka-ttl" :class="value === 'Expired' ? 'ka-ttl--expired' : 'ka-ttl--active'">
            {{ value }}
          </span>
        </template>
        <template #phase="{ row }">
          <StatusBadge
            :status="String(row.phase)"
            :tone="row.tone as 'success' | 'warning' | 'danger' | 'muted'"
          />
        </template>
        <template #actions="{ row }">
          <div class="ka-row-actions" @click.stop>
            <template v-if="row.phase === 'Pending'">
              <button
                class="k-btn k-btn--primary"
                type="button"
                @click="openDecision(String(row.name), 'approve')"
              >
                <Check :size="13" aria-hidden="true" /> Approve
              </button>
              <button
                class="k-btn k-btn--danger"
                type="button"
                @click="openDecision(String(row.name), 'deny')"
              >
                <X :size="13" aria-hidden="true" /> Deny
              </button>
            </template>
            <template v-else-if="row.phase === 'Active'">
              <button
                class="k-btn k-btn--danger"
                type="button"
                @click="openDecision(String(row.name), 'revoke')"
              >
                <ShieldBan :size="13" aria-hidden="true" /> Revoke
              </button>
            </template>
            <ResourceTableDeleteButton
              :label="`Delete access grant ${String(row.name)}`"
              :busy-label="`Deleting access grant ${String(row.name)}…`"
              :busy="!!deleting[String(row.name)]"
              :disabled="!!deleting[String(row.name)]"
              @click="destroy(row)"
            />
          </div>
        </template>
      </ResourceTable>
    </div>
  </ResourcePage>
</template>
