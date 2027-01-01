<script setup lang="ts">
import ConditionsPanel from '@portal/portalkit/ConditionsPanel.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { isKubeNotFound } from '@portal/portalkit/kube'
import { useWatchedCollection, useWatchRefresh } from '@portal/portalkit/useWatch'
import { MessageSquare, Trash2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import {
  grantPhase,
  grantPhaseTone,
  policyMaxDuration,
  policyScopeLabel,
  policyStatus,
  riskLabel,
  type AccessGrant,
  type AccessPolicy,
} from '../addon'
import { errorMessage, type K8sAccessAPI } from '../api'
import { canAskAssistant, type AssistantEvent, type K8sAccessContext } from '../context'
import { routePath } from '../routes'
import { askToDeletePolicy, removePolicy } from './remove'

const props = defineProps<{
  api: K8sAccessAPI
  ctx: K8sAccessContext
  name: string
  cited: AssistantEvent | null
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()
const emit = defineEmits<{ 'dismiss-cited': [] }>()

const policy = ref<AccessPolicy | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const deleteError = ref('')
const deleting = ref(false)

const { items: allGrants, synced: grantsSynced } = useWatchedCollection<AccessGrant>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchGrants(),
}))

const policyGrants = computed(() =>
  allGrants.value.filter(g => g.spec?.policyRef === props.name),
)

const grantColumns = [
  { key: 'name', label: 'Grant', primary: true },
  { key: 'subject', label: 'Subject' },
  { key: 'duration', label: 'Duration' },
  { key: 'phase', label: 'Phase' },
]

const grantRows = computed(() =>
  policyGrants.value.map(g => {
    const phase = grantPhase(g)
    return {
      name: g.metadata.name,
      subject: g.spec?.subject ?? '—',
      duration: `${g.spec?.durationMinutes ?? 0}m`,
      phase,
      tone: grantPhaseTone(phase),
    }
  }),
)

async function load() {
  loading.value = true
  try {
    policy.value = await props.api.getPolicy(props.name)
    error.value = null
  } catch (e) {
    error.value = isKubeNotFound(e) ? `There is no AccessPolicy ${props.name} in this workspace.` : errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: [props.api.watchPolicies(props.name)] }), load)

const citedHere = computed(() => props.cited?.resource === 'accesspolicies' && props.cited?.name === props.name)
watch(() => props.cited, event => {
  if (event?.resource === 'accesspolicies' && event.name === props.name) void load()
})

const status = computed(() => (policy.value ? policyStatus(policy.value) : ''))
const statusTone = computed(() =>
  status.value === 'Reachable' ? 'success' : status.value === 'Unreachable' ? 'danger' : 'warning',
)
const showAsk = computed(() => canAskAssistant(props.ctx))

function ask() {
  const p = policy.value
  const message = p
    ? `Review AccessPolicy "${props.name}" (${p.spec?.displayName ?? props.name}) in this workspace: edge cluster "${p.spec?.clusterRef ?? ''}", scope "${policyScopeLabel(p)}", role "${p.spec?.roleName ?? ''}", risk "${p.spec?.riskLevel ?? 'low'}", max duration ${policyMaxDuration(p)} minutes. Is the target cluster reachable, and what active grants exist?`
    : `Review AccessPolicy "${props.name}" in this workspace.`
  props.ctx.askAssistant?.(message)
}

async function destroy() {
  if (!(await askToDeletePolicy(props.name))) return
  deleting.value = true
  deleteError.value = ''
  try {
    await removePolicy(props.api, props.name, policy.value?.metadata.uid)
    props.go('accesspolicies', undefined, { replace: true })
  } catch (e) {
    deleteError.value = errorMessage(e)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('accesspolicies') ?? ''" @back="go('accesspolicies', $event)">
    Access Policies
  </ResourceBackLink>
  <ResourcePage
    :title="policy?.spec?.displayName || name"
    kind="AccessPolicy"
    :loaded="loaded && !!policy"
    :loading="loading"
    :error="error"
    :stale="!!policy && !!error"
    retryable
    @retry="load"
  >
    <template v-if="status" #status>
      <StatusBadge :status="status" :tone="statusTone" />
    </template>
    <template #actions>
      <button v-if="showAsk" class="k-btn k-btn--ghost" type="button" :disabled="!policy" @click="ask">
        <MessageSquare :size="14" aria-hidden="true" /> Ask the assistant
      </button>
      <button class="k-btn k-btn--danger" type="button" :disabled="deleting || !policy" @click="destroy">
        <Trash2 :size="14" aria-hidden="true" /> {{ deleting ? 'Deleting…' : 'Delete' }}
      </button>
    </template>

    <div class="ka-sections">
      <InlineNotification
        v-if="citedHere"
        tone="info"
        message="Opened from the assistant's reply."
        dismissible
        @dismiss="emit('dismiss-cited')"
      />
      <InlineNotification v-if="deleteError" tone="error" :message="deleteError" dismissible @dismiss="deleteError = ''" />
      <InlineNotification
        v-if="policy?.status?.lastError"
        tone="warning"
        title="Edge cluster unreachable"
        :message="policy.status.lastError"
      />

      <template v-if="policy">
        <ResourceSectionCard title="Policy Spec" description="Target edge cluster, RBAC binding scope, and risk classification.">
          <dl class="ka-facts">
            <dt>Object Name</dt><dd class="ka-mono">{{ policy.metadata.name }}</dd>
            <dt>Edge Cluster</dt><dd class="ka-mono">{{ policy.spec?.clusterRef || '—' }}</dd>
            <dt>Scope / Namespace</dt><dd>{{ policyScopeLabel(policy) }}</dd>
            <dt>ClusterRole</dt><dd class="ka-mono">{{ policy.spec?.roleName || '—' }}</dd>
            <dt>Max Duration</dt><dd>{{ policyMaxDuration(policy) }} minutes</dd>
            <dt>Risk Level</dt>
            <dd>
              <span class="ka-risk" :class="`ka-risk--${policy.spec?.riskLevel || 'low'}`">
                {{ riskLabel(policy.spec?.riskLevel) }}
              </span>
            </dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Status" description="Live grant usage and edge connectivity.">
          <dl class="ka-facts">
            <dt>Active Grants</dt><dd>{{ policy.status?.activeGrants ?? 0 }}</dd>
            <dt>Cluster Reachable</dt><dd>{{ policy.status?.clusterReachable ? 'Yes' : 'No' }}</dd>
            <dt>Generation</dt><dd>{{ policy.metadata.generation ?? '—' }} (observed {{ policy.status?.observedGeneration ?? '—' }})</dd>
          </dl>
        </ResourceSectionCard>

        <ResourceSectionCard title="Grants Using This Policy" description="AccessGrant objects governed by this policy.">
          <ResourceTable
            :columns="grantColumns"
            :rows="grantRows"
            aria-label="Policy grants"
            row-key="name"
            :loaded="grantsSynced"
            empty-text="No grants have requested this policy yet."
            @row-click="(row) => go(routePath({ page: 'grant-detail', name: String(row.name) }))"
          >
            <template #name="{ value }">
              <a
                class="k-btn k-btn--ghost k-table-resource-link"
                :href="href(routePath({ page: 'grant-detail', name: String(value) }))"
                @click.stop="go(routePath({ page: 'grant-detail', name: String(value) }), $event)"
              >
                {{ value }}
              </a>
            </template>
            <template #phase="{ row }">
              <StatusBadge
                :status="String(row.phase)"
                :tone="row.tone as 'success' | 'warning' | 'danger' | 'muted'"
              />
            </template>
          </ResourceTable>
        </ResourceSectionCard>

        <ConditionsPanel
          :conditions="policy.status?.conditions ?? []"
          :generation="policy.metadata.generation"
          :observed-generation="policy.status?.observedGeneration"
          empty-text="No reconciliation conditions reported yet."
        />
      </template>
    </div>
  </ResourcePage>
</template>
