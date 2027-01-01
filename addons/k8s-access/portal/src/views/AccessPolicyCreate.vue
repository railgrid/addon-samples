<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { computed, ref } from 'vue'
import { NAME_PATTERN, newPolicy, type EdgeKubernetesCluster, type RiskLevel } from '../addon'
import { errorMessage, type K8sAccessAPI } from '../api'
import { routePath } from '../routes'

const props = defineProps<{
  api: K8sAccessAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const edgeClusters = ref<EdgeKubernetesCluster[]>([])
const edgesLoaded = ref(false)
void props.api.listEdgeClusters().then(list => {
  edgeClusters.value = list
  edgesLoaded.value = true
  if (!clusterRef.value && list.length === 1) {
    clusterRef.value = list[0].metadata.name
  }
})

const name = ref('')
const displayName = ref('')
const clusterRef = ref('')
const namespace = ref('')
const roleName = ref('view')
const maxDurationMinutes = ref('60')
const riskLevel = ref<RiskLevel>('low')

const nameError = ref('')
const displayNameError = ref('')
const clusterError = ref('')
const roleError = ref('')
const durationError = ref('')
const formError = ref('')
const submitting = ref(false)

const clusterOptions = computed<FormSelectOption[]>(() =>
  edgeClusters.value.map(cluster => ({
    value: cluster.metadata.name,
    label: `${cluster.metadata.name} (${cluster.status?.connected ? 'Connected' : 'Disconnected'})`,
  })),
)

const riskOptions: FormSelectOption[] = [
  { value: 'low', label: 'Low — read-only or low-blast-radius' },
  { value: 'medium', label: 'Medium — namespace mutation' },
  { value: 'high', label: 'High — admin or cluster-wide scope' },
]

function validate(): boolean {
  const trimmedName = name.value.trim()
  nameError.value =
    NAME_PATTERN.test(trimmedName) && trimmedName.length <= 63
      ? ''
      : 'Lowercase letters, digits, and dashes, starting and ending with a letter or digit.'
  displayNameError.value = displayName.value.trim() ? '' : 'Enter a display name.'
  clusterError.value = clusterRef.value.trim() ? '' : 'Specify the target KubernetesCluster edge name.'
  roleError.value = roleName.value.trim() ? '' : 'Specify the ClusterRole name (e.g. view, edit, admin).'
  const dur = Number.parseInt(maxDurationMinutes.value, 10)
  durationError.value = Number.isFinite(dur) && dur >= 1 && dur <= 10080 ? '' : 'Enter a duration between 1 and 10080 minutes.'
  return !nameError.value && !displayNameError.value && !clusterError.value && !roleError.value && !durationError.value
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  try {
    const policyName = name.value.trim()
    await props.api.createPolicy(
      newPolicy({
        name: policyName,
        displayName: displayName.value,
        clusterRef: clusterRef.value,
        namespace: namespace.value,
        roleName: roleName.value,
        maxDurationMinutes: Number.parseInt(maxDurationMinutes.value, 10),
        riskLevel: riskLevel.value,
      }),
    )
    props.go(routePath({ page: 'policy-detail', name: policyName }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e)
      ? `An AccessPolicy named ${name.value.trim()} already exists.`
      : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New Access Policy</h2>
      <p class="k-create-description">
        Configure an edge cluster target, RBAC role, namespace scope, maximum grant duration, and risk level.
      </p>
    </header>

    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <div class="ka-two-col">
            <label class="ka-field" for="ka-policy-name">
              <span class="ka-field-label">Policy Name</span>
              <input
                id="ka-policy-name"
                v-model="name"
                class="k-input"
                placeholder="staging-app-edit"
                autocomplete="off"
                required
                :aria-invalid="nameError ? 'true' : undefined"
              />
              <span v-if="nameError" class="ka-field-error" role="alert">{{ nameError }}</span>
            </label>

            <label class="ka-field" for="ka-policy-display">
              <span class="ka-field-label">Display Name</span>
              <input
                id="ka-policy-display"
                v-model="displayName"
                class="k-input"
                placeholder="Staging App Edit"
                autocomplete="off"
                required
                :aria-invalid="displayNameError ? 'true' : undefined"
              />
              <span v-if="displayNameError" class="ka-field-error" role="alert">{{ displayNameError }}</span>
            </label>
          </div>

          <div class="ka-field">
            <span id="ka-policy-cluster-label" class="ka-field-label">Edge Cluster</span>
            <FormSelect
              v-if="edgeClusters.length > 0"
              id="ka-policy-cluster"
              v-model="clusterRef"
              :options="clusterOptions"
              labelledby="ka-policy-cluster-label"
              placeholder="Select an edge cluster"
              :invalid="!!clusterError"
              :error-message="clusterError"
              required
            />
            <template v-else>
              <input
                id="ka-policy-cluster"
                v-model="clusterRef"
                class="k-input"
                placeholder="edge-staging"
                autocomplete="off"
                required
                :aria-invalid="clusterError ? 'true' : undefined"
              />
              <span v-if="edgesLoaded" class="ka-field-hint">
                No KubernetesCluster edges found in this workspace yet. Enter a cluster name to pre-create this policy.
              </span>
            </template>
            <span v-if="clusterError" class="ka-field-error" role="alert">{{ clusterError }}</span>
          </div>

          <div class="ka-two-col">
            <label class="ka-field" for="ka-policy-namespace">
              <span class="ka-field-label">Namespace (optional)</span>
              <input
                id="ka-policy-namespace"
                v-model="namespace"
                class="k-input"
                placeholder="Leave empty for ClusterRoleBinding"
                autocomplete="off"
              />
              <span class="ka-field-hint">Non-empty creates a RoleBinding; empty creates a cluster-wide ClusterRoleBinding.</span>
            </label>

            <label class="ka-field" for="ka-policy-role">
              <span class="ka-field-label">ClusterRole Name</span>
              <input
                id="ka-policy-role"
                v-model="roleName"
                class="k-input"
                placeholder="view, edit, or admin"
                autocomplete="off"
                required
                :aria-invalid="roleError ? 'true' : undefined"
              />
              <span v-if="roleError" class="ka-field-error" role="alert">{{ roleError }}</span>
            </label>
          </div>

          <div class="ka-two-col">
            <label class="ka-field" for="ka-policy-duration">
              <span class="ka-field-label">Max Duration (minutes)</span>
              <input
                id="ka-policy-duration"
                v-model="maxDurationMinutes"
                class="k-input"
                type="number"
                min="1"
                max="10080"
                required
                :aria-invalid="durationError ? 'true' : undefined"
              />
              <span v-if="durationError" class="ka-field-error" role="alert">{{ durationError }}</span>
            </label>

            <div class="ka-field">
              <span id="ka-policy-risk-label" class="ka-field-label">Risk Level</span>
              <FormSelect
                id="ka-policy-risk"
                v-model="riskLevel"
                :options="riskOptions"
                labelledby="ka-policy-risk-label"
              />
            </div>
          </div>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>

      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('accesspolicies')" @click="go('accesspolicies', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
          {{ submitting ? 'Creating…' : 'Create Policy' }}
        </button>
      </div>
    </form>
  </section>
</template>
