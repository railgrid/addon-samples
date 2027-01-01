<script setup lang="ts">
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTableDeleteButton from '@portal/portalkit/ResourceTableDeleteButton.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { Plus } from 'lucide-vue-next'
import { computed, ref } from 'vue'
import {
  policyMaxDuration,
  policyScopeLabel,
  policyStatus,
  riskLabel,
  type AccessPolicy,
  type EdgeKubernetesCluster,
} from '../addon'
import { errorMessage, type K8sAccessAPI } from '../api'
import type { K8sAccessContext } from '../context'
import { routePath } from '../routes'
import { askToDeletePolicy, removePolicy } from './remove'

const props = defineProps<{
  api: K8sAccessAPI
  ctx: K8sAccessContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { items, synced, error } = useWatchedCollection<AccessPolicy>(() => ({
  fetch: props.ctx.fetch,
  target: props.api.watchPolicies(),
}))

const edgeClusters = ref<EdgeKubernetesCluster[]>([])
const edgesChecked = ref(false)
void props.api.listEdgeClusters().then(list => {
  edgeClusters.value = list
  edgesChecked.value = true
})

const deleting = ref<Record<string, boolean>>({})
const deleteError = ref('')

const connectedEdgeCount = computed(() =>
  edgeClusters.value.filter(c => c.status?.connected === true).length,
)

const columns = [
  { key: 'name', label: 'Policy', primary: true },
  { key: 'clusterRef', label: 'Edge Cluster' },
  { key: 'scope', label: 'Namespace' },
  { key: 'roleName', label: 'Role' },
  { key: 'maxDuration', label: 'Max TTL' },
  { key: 'riskLevel', label: 'Risk' },
  { key: 'activeGrants', label: 'Active' },
  { key: 'status', label: 'Cluster' },
  { key: 'actions', label: '', ariaLabel: 'Actions' },
]

const rows = computed(() =>
  items.value.map(policy => {
    const status = deleting.value[policy.metadata.name] ? 'Deleting' : policyStatus(policy)
    return {
      name: policy.metadata.name,
      displayName: policy.spec?.displayName || policy.metadata.name,
      uid: policy.metadata.uid,
      clusterRef: policy.spec?.clusterRef ?? '—',
      scope: policyScopeLabel(policy),
      roleName: policy.spec?.roleName ?? '—',
      maxDuration: `${policyMaxDuration(policy)}m`,
      riskLevel: policy.spec?.riskLevel ?? 'low',
      activeGrants: policy.status?.activeGrants ?? 0,
      status,
      tone:
        status === 'Reachable'
          ? 'success'
          : status === 'Unreachable' || status === 'Deleting'
            ? 'danger'
            : 'warning',
      actions: '',
    }
  }),
)

const detail = (name: unknown) => routePath({ page: 'policy-detail', name: String(name) })

async function destroy(row: Record<string, unknown>) {
  const name = String(row.name)
  if (!(await askToDeletePolicy(name))) return
  deleteError.value = ''
  deleting.value = { ...deleting.value, [name]: true }
  try {
    await removePolicy(props.api, name, row.uid ? String(row.uid) : undefined)
  } catch (e) {
    deleteError.value = `Could not delete ${name}: ${errorMessage(e)}`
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
    title="Access Policies"
    subtitle="Define target edge clusters, RBAC roles, namespace scope, max TTL, and risk level for just-in-time grants."
    :loaded="synced"
    :error="error || null"
    :stale="synced && !!error"
  >
    <template #actions>
      <a class="k-btn k-btn--ghost" :href="href('accessgrants')" @click="go('accessgrants', $event)">
        Grants
      </a>
      <a class="k-btn k-btn--primary" :href="href('accesspolicies/new')" @click="go('accesspolicies/new', $event)">
        <Plus :size="14" aria-hidden="true" /> New Policy
      </a>
    </template>

    <div class="ka-sections">
      <InlineNotification
        v-if="edgesChecked && connectedEdgeCount === 0"
        tone="info"
        title="No connected edge clusters"
        message="You can still create and review policies now. Policies will report ClusterNotFound or ClusterDisconnected until an edge KubernetesCluster connects."
      />
      <InlineNotification v-if="deleteError" tone="error" :message="deleteError" dismissible @dismiss="deleteError = ''" />

      <ResourceTable
        :columns="columns"
        :rows="rows"
        aria-label="Access Policies"
        row-key="name"
        searchable
        search-placeholder="Search policies…"
        :loaded="synced"
        empty-text="No access policies yet. Create a policy to govern time-bounded Kubernetes RBAC grants."
        :row-aria-label="(row) => `Open access policy ${String(row.name)}`"
        @row-click="(row) => go(detail(row.name))"
      >
        <template #name="{ row }">
          <a
            class="k-btn k-btn--ghost k-table-resource-link"
            :href="href(detail(row.name))"
            @click.stop="go(detail(row.name), $event)"
          >
            {{ row.displayName }}
          </a>
        </template>
        <template #riskLevel="{ value }">
          <span class="ka-risk" :class="`ka-risk--${String(value)}`">
            {{ riskLabel(String(value)) }}
          </span>
        </template>
        <template #status="{ row }">
          <StatusBadge
            :status="String(row.status)"
            :tone="row.tone as 'success' | 'warning' | 'danger' | 'muted'"
          />
        </template>
        <template #actions="{ row }">
          <div class="ka-row-actions" @click.stop>
            <ResourceTableDeleteButton
              :label="`Delete access policy ${String(row.name)}`"
              :busy-label="`Deleting access policy ${String(row.name)}…`"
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
