<script setup lang="ts">
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import ResourcePage from '@portal/portalkit/ResourcePage.vue'
import ResourceSectionCard from '@portal/portalkit/ResourceSectionCard.vue'
import ResourceTimestamp from '@portal/portalkit/ResourceTimestamp.vue'
import StatusBadge from '@portal/portalkit/StatusBadge.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { toast } from '@portal/portalkit/toast'
import { useWatchRefresh } from '@portal/portalkit/useWatch'
import { Activity, CalendarPlus, Cpu, Download, Link2, Plus, Server, Trash2 } from 'lucide-vue-next'
import { computed, onBeforeUnmount, ref } from 'vue'
import {
  ANNOTATION_EDGE_CLUSTER,
  ANNOTATION_EDGE_SERVER,
  ANNOTATION_INFRA_INSTANCE,
  COMPONENT_STATUS_OPTIONS,
  MAINTENANCE_STATUS_OPTIONS,
  NAME_PATTERN,
  componentStatusLabel,
  componentStatusTone,
  maintenanceStatusLabel,
  maintenanceStatusTone,
  newMaintenanceWindow,
  newServiceComponent,
  slugifyName,
  type ComponentStatus,
  type IntegrationsResponse,
  type MaintenanceStatus,
  type MaintenanceWindow,
  type ServiceComponent,
} from '../addon'
import { errorMessage, type StatuspageAPI } from '../api'
import type { StatuspageContext } from '../context'
import { buildComponentsCSV, buildMaintenancesCSV, downloadCSV } from '../lib/export'

const props = defineProps<{
  api: StatuspageAPI
  ctx: StatuspageContext
  focusComponent?: string
  focusMaintenance?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

if (props.ctx.publishViewState) {
  props.ctx.publishViewState({
    mode: 'statuspage-components',
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['statuspage', 'incidents'] } : {}),
  })
}
onBeforeUnmount(() => props.ctx.publishViewState?.(null))

const components = ref<ServiceComponent[]>([])
const maintenances = ref<MaintenanceWindow[]>([])
const integrations = ref<IntegrationsResponse | null>(null)
const loaded = ref(false)
const loading = ref(false)
const error = ref<string | null>(null)
const busyItem = ref<string | null>(null)

// Create component modal
const compModal = ref(false)
const compBusy = ref(false)
const compDisplayName = ref('')
const compName = ref('')
const compGroup = ref('Core Platform')
const compDesc = ref('')
const compStatus = ref<ComponentStatus>('operational')
const compOrder = ref(0)
const compError = ref('')

// Map Edge / Infra Health modal
const mapModal = ref(false)
const mapTarget = ref<ServiceComponent | null>(null)
const mapEdgeCluster = ref('')
const mapEdgeServer = ref('')
const mapInfraInstance = ref('')
const mapBusy = ref(false)
const mapError = ref('')

// Record uptime modal
const uptimeModal = ref(false)
const uptimeTarget = ref('')
const uptimeDay = ref(new Date().toISOString().slice(0, 10))
const uptimePct = ref(99.95)
const uptimeDowntime = ref(0)
const uptimeIncidents = ref(0)
const uptimeBusy = ref(false)
const uptimeError = ref('')

// Schedule maintenance modal
const mwModal = ref(false)
const mwBusy = ref(false)
const mwTitle = ref('')
const mwName = ref('')
const mwDesc = ref('')
const mwStart = ref(new Date(Date.now() + 86_400_000).toISOString().slice(0, 16))
const mwEnd = ref(new Date(Date.now() + 93_600_000).toISOString().slice(0, 16))
const mwComponents = ref<string[]>([])
const mwError = ref('')

async function load(): Promise<void> {
  loading.value = true
  try {
    const [cList, mList, integ] = await Promise.all([
      props.api.listComponents(),
      props.api.listMaintenances(),
      props.api.integrations().catch(() => null),
    ])
    components.value = cList.sort((a, b) => {
      const g = (a.spec?.group || 'Core Services').localeCompare(b.spec?.group || 'Core Services')
      if (g !== 0) return g
      const o = (a.spec?.displayOrder ?? 0) - (b.spec?.displayOrder ?? 0)
      if (o !== 0) return o
      return (a.spec?.displayName || a.metadata.name).localeCompare(b.spec?.displayName || b.metadata.name)
    })
    maintenances.value = mList.sort((a, b) => (a.spec?.scheduledStart || '').localeCompare(b.spec?.scheduledStart || ''))
    integrations.value = integ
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

const componentCountLabel = computed(() => `${components.value.length} component(s)`)

const edgeClusterOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'None' },
  ...(integrations.value?.edges.clusters ?? []).map(c => ({
    value: c.name,
    label: `${c.name} (${c.connected ? 'Online' : 'Offline'})`,
  })),
])

const edgeServerOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'None' },
  ...(integrations.value?.edges.servers ?? []).map(s => ({
    value: s.name,
    label: `${s.name} (${s.connected ? 'Online' : 'Offline'})`,
  })),
])

const infraInstanceOptions = computed<FormSelectOption[]>(() => [
  { value: '', label: 'None' },
  ...(integrations.value?.infrastructure.instances ?? []).map(i => ({
    value: i.name,
    label: `${i.name} (${i.ready ? 'Ready' : i.phase || 'Pending'})`,
  })),
])

function exportComponents(): void {
  const csv = buildComponentsCSV(components.value)
  downloadCSV(`statuspage-components-${new Date().toISOString().slice(0, 10)}.csv`, csv)
  toast('ok', `Exported ${components.value.length} component(s) to CSV.`)
}

function exportMaintenances(): void {
  const csv = buildMaintenancesCSV(maintenances.value)
  downloadCSV(`statuspage-maintenance-${new Date().toISOString().slice(0, 10)}.csv`, csv)
  toast('ok', `Exported ${maintenances.value.length} maintenance window(s) to CSV.`)
}

function openMapModal(comp: ServiceComponent): void {
  mapTarget.value = comp
  mapEdgeCluster.value = comp.metadata.annotations?.[ANNOTATION_EDGE_CLUSTER] || ''
  mapEdgeServer.value = comp.metadata.annotations?.[ANNOTATION_EDGE_SERVER] || ''
  mapInfraInstance.value = comp.metadata.annotations?.[ANNOTATION_INFRA_INSTANCE] || ''
  mapError.value = ''
  mapModal.value = true
}

async function saveMappings(): Promise<void> {
  if (!mapTarget.value) return
  mapBusy.value = true
  mapError.value = ''
  try {
    const nextAnnotations: Record<string, string> = { ...(mapTarget.value.metadata.annotations || {}) }
    if (mapEdgeCluster.value.trim()) nextAnnotations[ANNOTATION_EDGE_CLUSTER] = mapEdgeCluster.value.trim()
    else delete nextAnnotations[ANNOTATION_EDGE_CLUSTER]
    if (mapEdgeServer.value.trim()) nextAnnotations[ANNOTATION_EDGE_SERVER] = mapEdgeServer.value.trim()
    else delete nextAnnotations[ANNOTATION_EDGE_SERVER]
    if (mapInfraInstance.value.trim()) nextAnnotations[ANNOTATION_INFRA_INSTANCE] = mapInfraInstance.value.trim()
    else delete nextAnnotations[ANNOTATION_INFRA_INSTANCE]

    await props.api.updateComponent({
      ...mapTarget.value,
      metadata: {
        ...mapTarget.value.metadata,
        annotations: nextAnnotations,
      },
    })
    mapModal.value = false
    toast('ok', `Updated Edge / Infra mapping for ${mapTarget.value.metadata.name}.`)
    await load()
  } catch (e) {
    mapError.value = errorMessage(e)
  } finally {
    mapBusy.value = false
  }
}

function openCompModal(): void {
  compDisplayName.value = ''
  compName.value = ''
  compGroup.value = 'Core Platform'
  compDesc.value = ''
  compStatus.value = 'operational'
  compOrder.value = components.value.length + 1
  compError.value = ''
  compModal.value = true
}

async function createComp(): Promise<void> {
  const dn = compDisplayName.value.trim()
  if (!dn) {
    compError.value = 'Display name is required.'
    return
  }
  const slug = compName.value.trim() || slugifyName(dn, 'component')
  if (!NAME_PATTERN.test(slug)) {
    compError.value = 'Object name must be a lowercase DNS label (a-z, 0-9, hyphens).'
    return
  }
  compBusy.value = true
  compError.value = ''
  try {
    await props.api.createComponent(
      newServiceComponent({
        name: slug,
        displayName: dn,
        group: compGroup.value.trim() || 'Core Services',
        description: compDesc.value.trim(),
        status: compStatus.value,
        displayOrder: Number(compOrder.value) || 0,
      }),
    )
    compModal.value = false
    toast('ok', `Added component "${dn}".`)
    await load()
  } catch (e) {
    compError.value = errorMessage(e)
  } finally {
    compBusy.value = false
  }
}

async function changeCompStatus(name: string, nextStatus: string): Promise<void> {
  busyItem.value = `comp:${name}`
  try {
    await props.api.setComponentStatus(name, nextStatus as ComponentStatus)
    toast('ok', `${name} set to ${componentStatusLabel(nextStatus)}.`)
    await load()
  } catch (e) {
    toast('error', `Failed to update status: ${errorMessage(e)}`)
  } finally {
    busyItem.value = null
  }
}

async function deleteComp(comp: ServiceComponent): Promise<void> {
  const ok = await confirmDialog({
    title: 'Delete Component',
    message: `Delete "${comp.spec?.displayName || comp.metadata.name}" and its 90-day uptime rows from Postgres?`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.removeComponent(comp.metadata.name, comp.metadata.uid)
    toast('ok', `Deleted component "${comp.metadata.name}".`)
    await load()
  } catch (e) {
    toast('error', `Delete failed: ${errorMessage(e)}`)
  }
}

function openUptimeModal(name: string): void {
  uptimeTarget.value = name
  uptimeDay.value = new Date().toISOString().slice(0, 10)
  uptimePct.value = 99.95
  uptimeDowntime.value = 0
  uptimeIncidents.value = 0
  uptimeError.value = ''
  uptimeModal.value = true
}

async function submitUptime(): Promise<void> {
  uptimeBusy.value = true
  uptimeError.value = ''
  try {
    const res = await props.api.recordUptime(uptimeTarget.value, {
      day: uptimeDay.value,
      uptimePct: Number(uptimePct.value),
      downtimeMinutes: Number(uptimeDowntime.value) || 0,
      incidentsCount: Number(uptimeIncidents.value) || 0,
    })
    uptimeModal.value = false
    toast('ok', `Recorded uptime for ${uptimeTarget.value} (90d avg: ${res.uptime90d}).`)
    await load()
  } catch (e) {
    uptimeError.value = errorMessage(e)
  } finally {
    uptimeBusy.value = false
  }
}

function openMwModal(): void {
  mwTitle.value = ''
  mwName.value = ''
  mwDesc.value = ''
  mwComponents.value = []
  mwError.value = ''
  mwModal.value = true
}

function toggleMwComp(name: string): void {
  if (mwComponents.value.includes(name)) {
    mwComponents.value = mwComponents.value.filter(c => c !== name)
  } else {
    mwComponents.value = [...mwComponents.value, name]
  }
}

async function createMw(): Promise<void> {
  const title = mwTitle.value.trim()
  if (!title) {
    mwError.value = 'Title is required.'
    return
  }
  const slug = mwName.value.trim() || slugifyName(title, 'maintenance')
  if (!NAME_PATTERN.test(slug)) {
    mwError.value = 'Object name must be a lowercase DNS label (a-z, 0-9, hyphens).'
    return
  }
  const startISO = new Date(mwStart.value).toISOString().replace(/\.\d{3}Z$/, 'Z')
  const endISO = new Date(mwEnd.value).toISOString().replace(/\.\d{3}Z$/, 'Z')
  if (new Date(endISO).getTime() <= new Date(startISO).getTime()) {
    mwError.value = 'Scheduled end must be after scheduled start.'
    return
  }
  mwBusy.value = true
  mwError.value = ''
  try {
    await props.api.createMaintenance(
      newMaintenanceWindow({
        name: slug,
        title,
        description: mwDesc.value.trim(),
        affectedComponents: mwComponents.value,
        scheduledStart: startISO,
        scheduledEnd: endISO,
      }),
    )
    mwModal.value = false
    toast('ok', `Scheduled maintenance "${title}".`)
    await load()
  } catch (e) {
    mwError.value = errorMessage(e)
  } finally {
    mwBusy.value = false
  }
}

async function transitionMw(name: string, nextStatus: string): Promise<void> {
  busyItem.value = `mw:${name}`
  try {
    await props.api.transitionMaintenance(name, nextStatus as MaintenanceStatus)
    toast('ok', `Maintenance ${name} moved to ${maintenanceStatusLabel(nextStatus)}.`)
    await load()
  } catch (e) {
    toast('error', `Transition failed: ${errorMessage(e)}`)
  } finally {
    busyItem.value = null
  }
}

async function deleteMw(mw: MaintenanceWindow): Promise<void> {
  const ok = await confirmDialog({
    title: 'Delete Maintenance Window',
    message: `Delete "${mw.spec?.title || mw.metadata.name}"?`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.removeMaintenance(mw.metadata.name, mw.metadata.uid)
    toast('ok', `Deleted maintenance "${mw.metadata.name}".`)
    await load()
  } catch (e) {
    toast('error', `Delete failed: ${errorMessage(e)}`)
  }
}
</script>

<template>
  <ResourcePage
    variant="collection"
    title="Components & Maintenance"
    subtitle="Manage monitored ServiceComponents, map live Edge & Infrastructure resources, log uptime, and schedule maintenance."
    :loaded="loaded"
    :loading="loading"
    :error="error"
    :stale="loaded && !!error"
    retryable
    @retry="load"
  >
    <template #actions>
      <button class="k-btn k-btn--ghost" type="button" @click="openMwModal">
        <CalendarPlus :size="14" aria-hidden="true" /> Schedule Maintenance
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openCompModal">
        <Plus :size="14" aria-hidden="true" /> Add Component
      </button>
    </template>

    <div class="sp-stack">
      <ResourceSectionCard title="Service Components" :description="componentCountLabel">
        <template #actions>
          <button class="k-btn k-btn--ghost" type="button" :disabled="components.length === 0" @click="exportComponents">
            <Download :size="13" aria-hidden="true" /> Export CSV
          </button>
        </template>
        <div v-if="components.length" class="sp-event-list">
          <div
            v-for="comp in components"
            :key="comp.metadata.name"
            class="sp-event-item"
            :class="{ 'sp-event-item--highlighted': focusComponent === comp.metadata.name }"
          >
            <div class="sp-comp-card-row">
              <div class="sp-comp-card-info">
                <div class="sp-component-row__title-row">
                  <span class="sp-event-item__title">{{ comp.spec?.displayName || comp.metadata.name }}</span>
                  <span v-if="comp.metadata.annotations?.[ANNOTATION_EDGE_CLUSTER]" class="sp-mapping-badge sp-mapping-badge--muted">
                    <Server :size="11" aria-hidden="true" /> {{ comp.metadata.annotations[ANNOTATION_EDGE_CLUSTER] }}
                  </span>
                  <span v-if="comp.metadata.annotations?.[ANNOTATION_EDGE_SERVER]" class="sp-mapping-badge sp-mapping-badge--muted">
                    <Server :size="11" aria-hidden="true" /> {{ comp.metadata.annotations[ANNOTATION_EDGE_SERVER] }}
                  </span>
                  <span v-if="comp.metadata.annotations?.[ANNOTATION_INFRA_INSTANCE]" class="sp-mapping-badge sp-mapping-badge--muted">
                    <Cpu :size="11" aria-hidden="true" /> {{ comp.metadata.annotations[ANNOTATION_INFRA_INSTANCE] }}
                  </span>
                </div>
                <div class="sp-event-item__meta">
                  <span>{{ comp.spec?.group || 'Core Services' }}</span>
                  <span class="sp-num">30d: {{ comp.status?.uptime30d || '100.000%' }}</span>
                  <span class="sp-num">90d: {{ comp.status?.uptime90d || '100.000%' }}</span>
                  <span v-if="comp.status?.activeIncidents" class="sp-num">{{ comp.status.activeIncidents }} active</span>
                </div>
              </div>
              <div class="sp-comp-card-actions">
                <StatusBadge :status="componentStatusLabel(comp.spec?.status)" :tone="componentStatusTone(comp.spec?.status)" />
                <div class="sp-select-wrap">
                  <FormSelect
                    :model-value="comp.spec?.status || 'operational'"
                    :options="COMPONENT_STATUS_OPTIONS"
                    size="sm"
                    :disabled="busyItem === `comp:${comp.metadata.name}`"
                    :aria-label="`Change status for ${comp.spec?.displayName || comp.metadata.name}`"
                    @update:model-value="val => changeCompStatus(comp.metadata.name, val)"
                  />
                </div>
                <button class="k-btn k-btn--ghost" type="button" @click="openMapModal(comp)">
                  <Link2 :size="13" aria-hidden="true" /> Map
                </button>
                <button class="k-btn k-btn--ghost" type="button" @click="openUptimeModal(comp.metadata.name)">
                  <Activity :size="13" aria-hidden="true" /> Uptime
                </button>
                <button class="k-btn k-btn--danger" type="button" :aria-label="`Delete ${comp.metadata.name}`" @click="deleteComp(comp)">
                  <Trash2 :size="13" aria-hidden="true" />
                </button>
              </div>
            </div>
            <p v-if="comp.spec?.description" class="sp-component-row__desc">{{ comp.spec.description }}</p>
          </div>
        </div>
        <p v-else class="sp-empty">No components created yet. Add one or seed demo data from the Status Overview.</p>
      </ResourceSectionCard>

      <ResourceSectionCard title="Maintenance Windows" description="Planned changes communicated on the workspace status page.">
        <template #actions>
          <button class="k-btn k-btn--ghost" type="button" :disabled="maintenances.length === 0" @click="exportMaintenances">
            <Download :size="13" aria-hidden="true" /> Export CSV
          </button>
        </template>
        <div v-if="maintenances.length" class="sp-event-list">
          <div
            v-for="mw in maintenances"
            :key="mw.metadata.name"
            class="sp-event-item"
            :class="{ 'sp-event-item--highlighted': focusMaintenance === mw.metadata.name }"
          >
            <div class="sp-comp-card-row">
              <div class="sp-comp-card-info">
                <span class="sp-event-item__title">{{ mw.spec?.title || mw.metadata.name }}</span>
                <div class="sp-event-item__meta">
                  <span>Start: <ResourceTimestamp v-if="mw.spec?.scheduledStart" :value="mw.spec.scheduledStart" label="Start" /></span>
                  <span>End: <ResourceTimestamp v-if="mw.spec?.scheduledEnd" :value="mw.spec.scheduledEnd" label="End" /></span>
                  <span v-if="mw.spec?.affectedComponents?.length">{{ mw.spec.affectedComponents.join(', ') }}</span>
                </div>
              </div>
              <div class="sp-comp-card-actions">
                <StatusBadge :status="maintenanceStatusLabel(mw.spec?.status)" :tone="maintenanceStatusTone(mw.spec?.status)" />
                <div class="sp-select-wrap sp-select-wrap--sm">
                  <FormSelect
                    :model-value="mw.spec?.status || 'scheduled'"
                    :options="MAINTENANCE_STATUS_OPTIONS"
                    size="sm"
                    :disabled="busyItem === `mw:${mw.metadata.name}`"
                    :aria-label="`Transition maintenance ${mw.spec?.title || mw.metadata.name}`"
                    @update:model-value="val => transitionMw(mw.metadata.name, val)"
                  />
                </div>
                <button class="k-btn k-btn--danger" type="button" :aria-label="`Delete ${mw.metadata.name}`" @click="deleteMw(mw)">
                  <Trash2 :size="13" aria-hidden="true" />
                </button>
              </div>
            </div>
            <p v-if="mw.spec?.description" class="sp-component-row__desc">{{ mw.spec.description }}</p>
          </div>
        </div>
        <p v-else class="sp-empty">No maintenance windows scheduled.</p>
      </ResourceSectionCard>
    </div>

    <!-- Map Edge / Infra Health Modal -->
    <ModalDialog
      v-model:open="mapModal"
      title="Map Edge / Infrastructure Health"
      :description="`Link ${mapTarget?.spec?.displayName || mapTarget?.metadata.name || 'component'} to live Railgrid Edge or Infrastructure resources.`"
      :busy="mapBusy"
    >
      <form class="sp-form sp-modal-scope" @submit.prevent="saveMappings">
        <div class="sp-field">
          <label class="sp-field-label">Kubernetes Cluster (edges.railgrid.ai)</label>
          <FormSelect
            v-if="edgeClusterOptions.length > 1"
            v-model="mapEdgeCluster"
            :options="edgeClusterOptions"
            aria-label="Edge Kubernetes Cluster"
          />
          <input v-else v-model="mapEdgeCluster" class="k-input" placeholder="e.g. prod-us-east (optional)" />
        </div>
        <div class="sp-field">
          <label class="sp-field-label">Linux Server (edges.railgrid.ai)</label>
          <FormSelect
            v-if="edgeServerOptions.length > 1"
            v-model="mapEdgeServer"
            :options="edgeServerOptions"
            aria-label="Edge Linux Server"
          />
          <input v-else v-model="mapEdgeServer" class="k-input" placeholder="e.g. webhook-node-01 (optional)" />
        </div>
        <div class="sp-field">
          <label class="sp-field-label">Infrastructure Instance (infrastructure.railgrid.ai)</label>
          <FormSelect
            v-if="infraInstanceOptions.length > 1"
            v-model="mapInfraInstance"
            :options="infraInstanceOptions"
            aria-label="Infrastructure Instance"
          />
          <input v-else v-model="mapInfraInstance" class="k-input" placeholder="e.g. pg-primary-app (optional)" />
        </div>
        <p v-if="mapError" class="sp-field-error">{{ mapError }}</p>
        <div class="sp-inline-actions" style="justify-content: flex-end">
          <button class="k-btn k-btn--ghost" type="button" :disabled="mapBusy" @click="mapModal = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="mapBusy">{{ mapBusy ? 'Saving…' : 'Save Mapping' }}</button>
        </div>
      </form>
    </ModalDialog>

    <ModalDialog v-model:open="compModal" title="Add Service Component" :busy="compBusy">
      <form class="sp-form sp-modal-scope" @submit.prevent="createComp">
        <div class="sp-field">
          <label class="sp-field-label" for="c-display">Display Name</label>
          <input id="c-display" v-model="compDisplayName" class="k-input" placeholder="API Gateway" required />
        </div>
        <div class="sp-form-row">
          <div class="sp-field">
            <label class="sp-field-label" for="c-name">Object Name (optional)</label>
            <input id="c-name" v-model="compName" class="k-input" :placeholder="slugifyName(compDisplayName, 'component')" />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="c-group">Group</label>
            <input id="c-group" v-model="compGroup" class="k-input" placeholder="Core Platform" />
          </div>
        </div>
        <div class="sp-form-row">
          <div class="sp-field">
            <label class="sp-field-label">Initial Status</label>
            <FormSelect v-model="compStatus" :options="COMPONENT_STATUS_OPTIONS" aria-label="Initial component status" />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="c-order">Display Order</label>
            <input id="c-order" v-model.number="compOrder" class="k-input" type="number" min="0" />
          </div>
        </div>
        <div class="sp-field">
          <label class="sp-field-label" for="c-desc">Description</label>
          <textarea id="c-desc" v-model="compDesc" class="k-input" rows="2" placeholder="Optional description shown on the status page" />
        </div>
        <p v-if="compError" class="sp-field-error">{{ compError }}</p>
        <div class="sp-inline-actions" style="justify-content: flex-end">
          <button class="k-btn k-btn--ghost" type="button" :disabled="compBusy" @click="compModal = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="compBusy">{{ compBusy ? 'Adding…' : 'Add Component' }}</button>
        </div>
      </form>
    </ModalDialog>

    <ModalDialog v-model:open="uptimeModal" title="Record Daily Uptime" :description="`Upsert a daily uptime sample for ${uptimeTarget}.`" :busy="uptimeBusy">
      <form class="sp-form sp-modal-scope" @submit.prevent="submitUptime">
        <div class="sp-form-row">
          <div class="sp-field">
            <label class="sp-field-label" for="u-day">Day (UTC)</label>
            <input id="u-day" v-model="uptimeDay" class="k-input" type="date" required />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="u-pct">Uptime % (0–100)</label>
            <input id="u-pct" v-model.number="uptimePct" class="k-input" type="number" step="0.001" min="0" max="100" required />
          </div>
        </div>
        <div class="sp-form-row">
          <div class="sp-field">
            <label class="sp-field-label" for="u-down">Downtime Minutes</label>
            <input id="u-down" v-model.number="uptimeDowntime" class="k-input" type="number" min="0" />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="u-incs">Incidents Count</label>
            <input id="u-incs" v-model.number="uptimeIncidents" class="k-input" type="number" min="0" />
          </div>
        </div>
        <p v-if="uptimeError" class="sp-field-error">{{ uptimeError }}</p>
        <div class="sp-inline-actions" style="justify-content: flex-end">
          <button class="k-btn k-btn--ghost" type="button" :disabled="uptimeBusy" @click="uptimeModal = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="uptimeBusy">{{ uptimeBusy ? 'Saving…' : 'Save Sample' }}</button>
        </div>
      </form>
    </ModalDialog>

    <ModalDialog v-model:open="mwModal" title="Schedule Maintenance Window" :busy="mwBusy">
      <form class="sp-form sp-modal-scope" @submit.prevent="createMw">
        <div class="sp-field">
          <label class="sp-field-label" for="m-title">Title</label>
          <input id="m-title" v-model="mwTitle" class="k-input" placeholder="PostgreSQL 17 minor upgrade" required />
        </div>
        <div class="sp-field">
          <label class="sp-field-label" for="m-name">Object Name (optional)</label>
          <input id="m-name" v-model="mwName" class="k-input" :placeholder="slugifyName(mwTitle, 'maintenance')" />
        </div>
        <div class="sp-form-row">
          <div class="sp-field">
            <label class="sp-field-label" for="m-start">Scheduled Start</label>
            <input id="m-start" v-model="mwStart" class="k-input" type="datetime-local" required />
          </div>
          <div class="sp-field">
            <label class="sp-field-label" for="m-end">Scheduled End</label>
            <input id="m-end" v-model="mwEnd" class="k-input" type="datetime-local" required />
          </div>
        </div>
        <div class="sp-field">
          <label class="sp-field-label">Affected Components</label>
          <div v-if="components.length" class="sp-chip-row">
            <button
              v-for="comp in components"
              :key="comp.metadata.name"
              class="sp-chip"
              :class="{ 'sp-chip--active': mwComponents.includes(comp.metadata.name) }"
              type="button"
              @click="toggleMwComp(comp.metadata.name)"
            >
              {{ comp.spec?.displayName || comp.metadata.name }}
            </button>
          </div>
        </div>
        <div class="sp-field">
          <label class="sp-field-label" for="m-desc">Description</label>
          <textarea id="m-desc" v-model="mwDesc" class="k-input" rows="2" placeholder="Expected customer impact and rollback plan…" />
        </div>
        <p v-if="mwError" class="sp-field-error">{{ mwError }}</p>
        <div class="sp-inline-actions" style="justify-content: flex-end">
          <button class="k-btn k-btn--ghost" type="button" :disabled="mwBusy" @click="mwModal = false">Cancel</button>
          <button class="k-btn k-btn--primary" type="submit" :disabled="mwBusy">{{ mwBusy ? 'Scheduling…' : 'Schedule Window' }}</button>
        </div>
      </form>
    </ModalDialog>
  </ResourcePage>
</template>
