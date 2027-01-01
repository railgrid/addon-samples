<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import ResourceBackLink from '@portal/portalkit/ResourceBackLink.vue'
import { isKubeAlreadyExists } from '@portal/portalkit/kube'
import { computed, onMounted, ref } from 'vue'
import { errorMessage, type OnCallAPI } from '../api'
import {
  NAME_PATTERN,
  newIncident,
  type EdgeClusterSummary,
  type OnCallConnection,
  type SeverityLevel,
} from '../addon'
import { routePath } from '../routes'

const props = defineProps<{
  api: OnCallAPI
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const connections = ref<OnCallConnection[]>([])
const edges = ref<EdgeClusterSummary[]>([])
const name = ref('')
const connectionRef = ref('')
const title = ref('')
const service = ref('')
const severity = ref<SeverityLevel>('sev2')
const summary = ref('')
const externalID = ref('')
const affectedEdge = ref('')
const errors = ref<Record<string, string>>({})
const formError = ref('')
const submitting = ref(false)

onMounted(async () => {
  const [conns, clusters] = await Promise.all([
    props.api.listConnections().catch(() => [] as OnCallConnection[]),
    props.api.listEdgeClusters(),
  ])
  connections.value = conns
  edges.value = clusters
  if (!connectionRef.value && conns.length > 0) {
    connectionRef.value = conns[0].metadata.name
  }
})

const connectionOptions = computed(() =>
  connections.value.map(c => ({
    value: c.metadata.name,
    label: c.spec?.displayName ? `${c.spec.displayName} (${c.metadata.name})` : c.metadata.name,
  })),
)

const severityOptions = [
  { value: 'sev1', label: 'SEV1 — Critical outage' },
  { value: 'sev2', label: 'SEV2 — Major degradation' },
  { value: 'sev3', label: 'SEV3 — Minor issue' },
  { value: 'sev4', label: 'SEV4 — Low / informational' },
]

const edgeOptions = computed(() => [
  { value: '', label: 'None' },
  ...edges.value.map(e => ({ value: e.metadata.name, label: e.metadata.name })),
])

function validate(): boolean {
  const e: Record<string, string> = {}
  if (!NAME_PATTERN.test(name.value) || name.value.length > 63) {
    e.name = 'Use lowercase letters, digits, and dashes (starting and ending with a letter or digit).'
  }
  if (!connectionRef.value.trim()) e.connectionRef = 'Select or enter an OnCallConnection name.'
  if (!title.value.trim()) e.title = 'Enter a short incident title.'
  errors.value = e
  return Object.keys(e).length === 0
}

async function submit() {
  formError.value = ''
  if (!validate()) return
  submitting.value = true
  try {
    await props.api.createIncident(
      newIncident({
        name: name.value,
        connectionRef: connectionRef.value,
        title: title.value,
        service: service.value,
        severity: severity.value,
        summary: summary.value,
        externalID: externalID.value,
        affectedEdge: affectedEdge.value,
      }),
    )
    props.go(routePath({ page: 'incident-detail', name: name.value }), undefined, { replace: true })
  } catch (e) {
    formError.value = isKubeAlreadyExists(e) ? `Incident ${name.value} already exists.` : errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <ResourceBackLink :href="href('incidents') ?? ''" @back="go('incidents', $event)">Incidents</ResourceBackLink>
  <section class="k-create-page">
    <header class="k-create-header">
      <h2 class="k-create-title">New incident</h2>
      <p class="k-create-description">Create an incident record tracked in kcp with an audit timeline in Postgres.</p>
    </header>
    <form class="k-create-surface" :aria-busy="submitting" novalidate @submit.prevent="submit">
      <div class="k-create-body">
        <div class="k-create-fields">
          <div class="oc-form-grid">
            <label class="oc-field" for="inc-name">
              <span class="oc-field-label">Object name</span>
              <input id="inc-name" v-model="name" class="k-input" placeholder="checkout-5xx-spike" autocomplete="off" required />
              <span v-if="errors.name" class="oc-field-error" role="alert">{{ errors.name }}</span>
            </label>
            <div class="oc-field">
              <span class="oc-field-label">Connection</span>
              <FormSelect
                v-if="connectionOptions.length"
                v-model="connectionRef"
                :options="connectionOptions"
                placeholder="Select a connection"
              />
              <input v-else v-model="connectionRef" class="k-input" placeholder="demo-mock" />
              <span v-if="connectionOptions.length === 0" class="oc-field-hint">No connections found yet — create one on Connections or enter its name.</span>
              <span v-if="errors.connectionRef" class="oc-field-error" role="alert">{{ errors.connectionRef }}</span>
            </div>
          </div>

          <label class="oc-field" for="inc-title">
            <span class="oc-field-label">Title</span>
            <input id="inc-title" v-model="title" class="k-input" placeholder="Elevated 5xx error rate on checkout-api" required />
            <span v-if="errors.title" class="oc-field-error" role="alert">{{ errors.title }}</span>
          </label>

          <div class="oc-form-grid">
            <div class="oc-field">
              <span class="oc-field-label">Severity</span>
              <FormSelect v-model="severity" :options="severityOptions" aria-label="Severity" />
            </div>
            <label class="oc-field" for="inc-service">
              <span class="oc-field-label">Service</span>
              <input id="inc-service" v-model="service" class="k-input" placeholder="checkout-api" />
            </label>
          </div>

          <div class="oc-form-grid">
            <div class="oc-field">
              <span class="oc-field-label">Affected edge cluster (optional)</span>
              <FormSelect v-model="affectedEdge" :options="edgeOptions" placeholder="None" />
            </div>
            <label class="oc-field" for="inc-ext-id">
              <span class="oc-field-label">External ID (optional)</span>
              <input id="inc-ext-id" v-model="externalID" class="k-input" placeholder="PD-12345" />
            </label>
          </div>

          <label class="oc-field" for="inc-summary">
            <span class="oc-field-label">Summary</span>
            <textarea id="inc-summary" v-model="summary" class="k-input" rows="3" placeholder="Customer impact, symptoms, and initial observations…" />
          </label>

          <InlineNotification v-if="formError" tone="error" :message="formError" />
        </div>
      </div>
      <div class="k-create-actions">
        <a class="k-btn k-btn--ghost" :href="href('incidents')" @click="go('incidents', $event)">Cancel</a>
        <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
          {{ submitting ? 'Creating…' : 'Create incident' }}
        </button>
      </div>
    </form>
  </section>
</template>
