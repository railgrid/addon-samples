<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTable from '@portal/portalkit/ResourceTable.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Download, Plus } from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref } from 'vue'
import {
  ANNOTATION_FACTORY_WORKITEM,
  ANNOTATION_POSTMORTEM_DOC,
  INCIDENT_IMPACT_OPTIONS,
  INCIDENT_STATUS_OPTIONS,
  NAME_PATTERN,
  formatDuration,
  incidentImpactLabel,
  incidentImpactTone,
  incidentStatusLabel,
  incidentStatusTone,
  newStatusIncident,
  slugifyName,
  type IncidentImpact,
  type IncidentStatus,
  type ServiceComponent,
  type StatusIncident,
} from '../addon'
import { errorMessage, type StatuspageAPI } from '../api'
import type { StatuspageContext } from '../context'
import { buildIncidentsCSV, downloadCSV } from '../lib/export'
import { routePath } from '../routes'

const props = defineProps<{
  api: StatuspageAPI
  ctx: StatuspageContext
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

if (props.ctx.publishViewState) {
  props.ctx.publishViewState({
    mode: 'statuspage-incidents',
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['statuspage', 'incidents'] } : {}),
  })
}
onBeforeUnmount(() => props.ctx.publishViewState?.(null))

const incidents = ref<StatusIncident[]>([])
const components = ref<ServiceComponent[]>([])
const filter = ref<'all' | 'active' | 'resolved'>('all')
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)

const createOpen = ref(false)
const submitting = ref(false)
const formTitle = ref('')
const formName = ref('')
const formImpact = ref<IncidentImpact>('minor')
const formStatus = ref<IncidentStatus>('investigating')
const formComponents = ref<string[]>([])
const formMessage = ref('')
const formError = ref('')

async function load(): Promise<void> {
  loading.value = true
  try {
    const [incList, compList] = await Promise.all([props.api.listIncidents(), props.api.listComponents()])
    incidents.value = incList.sort((a, b) => (b.spec?.startedAt || b.metadata.creationTimestamp || '').localeCompare(a.spec?.startedAt || a.metadata.creationTimestamp || ''))
    components.value = compList.sort((a, b) => (a.spec?.displayName || a.metadata.name).localeCompare(b.spec?.displayName || b.metadata.name))
    error.value = null
  } catch (e) {
    error.value = errorMessage(e)
  } finally {
    loaded.value = true
    loading.value = false
  }
}
void load()
useWatchRefresh(() => ({ fetch: props.ctx.fetch, targets: props.api.watchTargets() }), load)

const filtered = computed(() => {
  return incidents.value.filter(inc => {
    const st = inc.spec?.status || 'investigating'
    if (filter.value === 'active') return st !== 'resolved'
    if (filter.value === 'resolved') return st === 'resolved'
    return true
  })
})

const columns = [
  { key: 'title', label: 'Incident', primary: true },
  { key: 'impact', label: 'Impact' },
  { key: 'status', label: 'Status' },
  { key: 'components', label: 'Affected' },
  { key: 'updates', label: 'Updates' },
  { key: 'duration', label: 'Duration' },
  { key: 'startedAt', label: 'Started' },
]

const rows = computed(() =>
  filtered.value.map(inc => ({
    key: inc.metadata.name,
    name: inc.metadata.name,
    title: inc.spec?.title || inc.metadata.name,
    impact: inc.spec?.impact || 'minor',
    status: inc.spec?.status || 'investigating',
    components: (inc.spec?.affectedComponents || []).join(', ') || '—',
    updates: inc.status?.updateCount ?? 0,
    duration: formatDuration(inc.status?.durationMinutes),
    startedAt: inc.spec?.startedAt || inc.metadata.creationTimestamp || '',
    hasPostmortem: Boolean(inc.metadata.annotations?.[ANNOTATION_POSTMORTEM_DOC]),
    hasWorkItem: Boolean(inc.metadata.annotations?.[ANNOTATION_FACTORY_WORKITEM]),
  })),
)

const activeCount = computed(() => incidents.value.filter(i => (i.spec?.status || 'investigating') !== 'resolved').length)
const resolvedCount = computed(() => incidents.value.length - activeCount.value)

function exportCSV(): void {
  const csv = buildIncidentsCSV(filtered.value)
  const date = new Date().toISOString().slice(0, 10)
  downloadCSV(`statuspage-incidents-${date}.csv`, csv)
  toast('ok', `Exported ${filtered.value.length} incident(s) to CSV.`)
}

function openCreate(): void {
  formTitle.value = ''
  formName.value = ''
  formImpact.value = 'minor'
  formStatus.value = 'investigating'
  formComponents.value = []
  formMessage.value = ''
  formError.value = ''
  createOpen.value = true
}

function toggleComponent(name: string): void {
  if (formComponents.value.includes(name)) {
    formComponents.value = formComponents.value.filter(c => c !== name)
  } else {
    formComponents.value = [...formComponents.value, name]
  }
}

async function submitCreate(): Promise<void> {
  const title = formTitle.value.trim()
  if (!title) {
    formError.value = 'Title is required.'
    return
  }
  const slug = formName.value.trim() || slugifyName(title, 'incident')
  if (!NAME_PATTERN.test(slug)) {
    formError.value = 'Object name must be a lowercase DNS label (a-z, 0-9, hyphens).'
    return
  }
  submitting.value = true
  formError.value = ''
  try {
    await props.api.createIncident(
      newStatusIncident({
        name: slug,
        title,
        impact: formImpact.value,
        status: formStatus.value,
        affectedComponents: formComponents.value,
      }),
    )
    if (formMessage.value.trim()) {
      await props.api.postIncidentUpdate(slug, {
        status: formStatus.value,
        message: formMessage.value.trim(),
      })
    }
    createOpen.value = false
    toast('ok', `Created incident "${title}".`)
    props.go(routePath({ page: 'incident-detail', name: slug }))
  } catch (e) {
    formError.value = errorMessage(e)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Incidents"
    subtitle="Track active and historical incidents, post chronological timeline updates, and export reports."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" :disabled="filtered.length === 0" @click="exportCSV">
        <Download :size="14" aria-hidden="true" /> Export CSV
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openCreate">
        <Plus :size="14" aria-hidden="true" /> New Incident
      </button>
    </template>

    <div class="sp-stack">
      <div class="sp-chip-row" role="tablist" aria-label="Filter incidents">
        <button
          class="sp-chip"
          :class="{ 'sp-chip--active': filter === 'all' }"
          type="button"
          @click="filter = 'all'"
        >
          All (<span class="sp-num">{{ incidents.length }}</span>)
        </button>
        <button
          class="sp-chip"
          :class="{ 'sp-chip--active': filter === 'active' }"
          type="button"
          @click="filter = 'active'"
        >
          Active (<span class="sp-num">{{ activeCount }}</span>)
        </button>
        <button
          class="sp-chip"
          :class="{ 'sp-chip--active': filter === 'resolved' }"
          type="button"
          @click="filter = 'resolved'"
        >
          Resolved (<span class="sp-num">{{ resolvedCount }}</span>)
        </button>
      </div>

      <ResourceSectionCard title="Incident Log" description="Select any incident to post updates, correlate support spikes, or publish a postmortem.">
        <div class="sp-table-scroll">
          <ResourceTable
            :columns="columns"
            :rows="rows"
            variant="simple"
            aria-label="Workspace incidents"
            row-key="key"
            :loaded="loaded"
            :loading="loading"
            empty-text="No incidents match the current filter."
            @row-click="row => go(routePath({ page: 'incident-detail', name: String(row.name) }))"
          >
            <template #title="{ row }">
              <div class="sp-inc-title-cell">
                <a
                  class="k-btn k-btn--text sp-inc-link"
                  :href="href(routePath({ page: 'incident-detail', name: String(row.name) }))"
                  @click.stop="go(routePath({ page: 'incident-detail', name: String(row.name) }), $event)"
                >
                  {{ row.title }}
                </a>
                <div v-if="row.hasPostmortem || row.hasWorkItem" class="sp-inc-badges">
                  <span v-if="row.hasPostmortem" class="sp-tag-badge sp-tag-badge--sky">PM</span>
                  <span v-if="row.hasWorkItem" class="sp-tag-badge">Draft</span>
                </div>
              </div>
            </template>
            <template #impact="{ value }">
              <StatusBadge :status="incidentImpactLabel(String(value))" :tone="incidentImpactTone(String(value))" />
            </template>
            <template #status="{ value }">
              <StatusBadge :status="incidentStatusLabel(String(value))" :tone="incidentStatusTone(String(value))" />
            </template>
            <template #updates="{ value }">
              <span class="sp-num">{{ value }}</span>
            </template>
            <template #duration="{ value }">
              <span class="sp-num">{{ value }}</span>
            </template>
            <template #startedAt="{ value }">
              <ResourceTimestamp v-if="value" :value="String(value)" label="Started" />
              <span v-else>—</span>
            </template>
          </ResourceTable>
        </div>
      </ResourceSectionCard>
    </div>

    <ModalDialog
      v-model:open="createOpen"
      title="Declare Incident"
      description="Create a new StatusIncident and optionally attach the opening timeline update."
      :busy="submitting"
    >
      <form class="sp-form sp-modal-scope" @submit.prevent="submitCreate">
        <div class="sp-field">
          <label class="sp-field-label" for="inc-title">Title</label>
          <input id="inc-title" v-model="formTitle" class="k-input" placeholder="Elevated API error rate in us-east" required />
        </div>
        <div class="sp-field">
          <label class="sp-field-label" for="inc-name">Object name (optional)</label>
          <input id="inc-name" v-model="formName" class="k-input" :placeholder="slugifyName(formTitle, 'incident')" />
        </div>
        <div class="sp-form-row">
          <div class="sp-field">
            <label class="sp-field-label">Impact</label>
            <FormSelect v-model="formImpact" :options="INCIDENT_IMPACT_OPTIONS" aria-label="Incident impact" />
          </div>
          <div class="sp-field">
            <label class="sp-field-label">Initial Status</label>
            <FormSelect v-model="formStatus" :options="INCIDENT_STATUS_OPTIONS" aria-label="Initial incident status" />
          </div>
        </div>
        <div class="sp-field">
          <label class="sp-field-label">Affected Components</label>
          <div v-if="components.length" class="sp-chip-row">
            <button
              v-for="comp in components"
              :key="comp.metadata.name"
              class="sp-chip"
              :class="{ 'sp-chip--active': formComponents.includes(comp.metadata.name) }"
              type="button"
              @click="toggleComponent(comp.metadata.name)"
            >
              {{ comp.spec?.displayName || comp.metadata.name }}
            </button>
          </div>
          <span v-else class="sp-seed-note">No service components exist yet. You can still declare the incident.</span>
        </div>
        <div class="sp-field">
          <label class="sp-field-label" for="inc-msg">Initial timeline update (optional)</label>
          <textarea id="inc-msg" v-model="formMessage" class="k-input" rows="3" placeholder="We are investigating reports of elevated latency…" />
        </div>
        <p v-if="formError" class="sp-field-error">{{ formError }}</p>
        <div class="sp-inline-actions" style="justify-content: flex-end">
          <button class="k-btn k-btn--ghost" type="button" :disabled="submitting" @click="createOpen = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="submitting">
            {{ submitting ? 'Creating…' : 'Create Incident' }}
          </button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
