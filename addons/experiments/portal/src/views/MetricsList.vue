<script setup lang="ts">
import AddonLink from '@portal/portalkit/AddonLink.vue'
import FormSelect, { type FormSelectOption } from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { useToast } from '@portal/portalkit/toast'
import {
  AlertTriangle,
  BarChart3,
  Database,
  Edit3,
  ExternalLink,
  Layers,
  Plus,
  RefreshCw,
  Trash2,
} from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  GROUP,
  NAME_PATTERN,
  VERSION,
  directionLabel,
  pluralize,
  sourceTypeLabel,
  type IntegrationsResponse,
  type MetricDefinition,
  type MetricDirection,
  type MetricSourceType,
  type MetricUnit,
} from '../addon'
import { errorMessage, type ExperimentsAPI } from '../api'
import PowerCalculator from '../components/PowerCalculator.vue'
import type { ExperimentsContext } from '../context'
import { shouldFocusSearchOnSlash } from '../lib/analysis'
import { probeAllPlatformGroups } from '../lib/railgridIntegrations'

const props = defineProps<{
  api: ExperimentsAPI
  ctx: ExperimentsContext
}>()

const { toast } = useToast({ source: 'experiments' })
const loading = ref(true)
const error = ref('')
const metrics = ref<MetricDefinition[]>([])
const integrations = ref<IntegrationsResponse>({ order: [], integrations: {} })

const search = ref('')
const searchInputRef = ref<HTMLInputElement | null>(null)
const sourceFilter = ref<'all' | MetricSourceType>('all')

function onMetricsKeydown(event: KeyboardEvent): void {
  if (modalOpen.value) return
  const target = event.target as HTMLElement | null
  if (
    shouldFocusSearchOnSlash({
      key: event.key,
      ctrlKey: event.ctrlKey,
      metaKey: event.metaKey,
      altKey: event.altKey,
      targetTagName: target?.tagName,
      targetContentEditable: target?.isContentEditable,
    })
  ) {
    event.preventDefault()
    searchInputRef.value?.focus()
    searchInputRef.value?.select()
  }
}

const semanticInteg = computed(() => integrations.value.integrations['semantic-ai'])
const warehouseInteg = computed(() => integrations.value.integrations['data-warehouse'])

const filteredMetrics = computed(() => {
  const q = search.value.trim().toLowerCase()
  return metrics.value.filter(m => {
    const src = m.spec?.sourceType || 'native'
    if (sourceFilter.value !== 'all' && src !== sourceFilter.value) return false
    if (!q) return true
    return (
      m.metadata.name.toLowerCase().includes(q) ||
      (m.spec?.displayName ?? '').toLowerCase().includes(q) ||
      (m.spec?.eventName ?? '').toLowerCase().includes(q) ||
      (m.spec?.semanticModelRef ?? '').toLowerCase().includes(q) ||
      (m.spec?.warehouseTableRef ?? '').toLowerCase().includes(q)
    )
  })
})

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    const [mList, integ] = await Promise.all([
      props.api.listMetrics(),
      props.api.integrations().catch(() => probeAllPlatformGroups(props.ctx)),
    ])
    metrics.value = mList
    integrations.value = integ
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

const modalOpen = ref(false)
const editing = ref<MetricDefinition | null>(null)
const saving = ref(false)
const formError = ref('')
const formName = ref('')
const formDisplayName = ref('')
const formEventName = ref('')
const formDescription = ref('')
const formDirection = ref<MetricDirection>('higher_is_better')
const formUnit = ref<MetricUnit>('percent')
const formSourceType = ref<MetricSourceType>('native')
const formSemanticModelRef = ref('')
const formSemanticDataset = ref('')
const formSemanticMetric = ref('')
const formWarehouseTableRef = ref('')
const formSQLTemplate = ref('')
const formMDE = ref(8)
const formTags = ref('')

const directionOptions: FormSelectOption[] = [
  { value: 'higher_is_better', label: 'Higher is better' },
  { value: 'lower_is_better', label: 'Lower is better (guardrail)' },
]

const unitOptions: FormSelectOption[] = [
  { value: 'percent', label: 'Percent (%)' },
  { value: 'count', label: 'Count' },
  { value: 'ms', label: 'Milliseconds (ms)' },
  { value: 'usd', label: 'USD ($)' },
]

const sourceOptions: FormSelectOption[] = [
  { value: 'native', label: 'Native SDK Events' },
  { value: 'semantic-ai', label: 'Semantic AI Model' },
  { value: 'data-warehouse', label: 'Data Warehouse Table' },
]

const semanticModelOptions = computed<FormSelectOption[]>(() =>
  (semanticInteg.value?.items ?? []).map(m => ({
    value: m.name,
    label: m.displayName ? `${m.displayName} (${m.name})` : m.name,
  })),
)

const warehouseTableOptions = computed<FormSelectOption[]>(() =>
  (warehouseInteg.value?.items ?? []).map(t => ({
    value: t.name,
    label: t.subtitle ? `${t.displayName || t.name} · ${t.subtitle}` : t.displayName || t.name,
  })),
)

function openCreate(preset?: { sourceType?: MetricSourceType; semanticModelRef?: string; warehouseTableRef?: string }): void {
  editing.value = null
  formError.value = ''
  formName.value = ''
  formDisplayName.value = ''
  formEventName.value = ''
  formDescription.value = ''
  formDirection.value = 'higher_is_better'
  formUnit.value = 'percent'
  formSourceType.value = preset?.sourceType ?? 'native'
  formSemanticModelRef.value = preset?.semanticModelRef ?? ''
  formSemanticDataset.value = ''
  formSemanticMetric.value = ''
  formWarehouseTableRef.value = preset?.warehouseTableRef ?? ''
  formSQLTemplate.value = ''
  formMDE.value = 8
  formTags.value = ''
  modalOpen.value = true
}

function openEdit(m: MetricDefinition): void {
  editing.value = m
  formError.value = ''
  formName.value = m.metadata.name
  formDisplayName.value = m.spec?.displayName ?? ''
  formEventName.value = m.spec?.eventName ?? ''
  formDescription.value = m.spec?.description ?? ''
  formDirection.value = m.spec?.direction ?? 'higher_is_better'
  formUnit.value = m.spec?.unit ?? 'percent'
  formSourceType.value = m.spec?.sourceType ?? 'native'
  formSemanticModelRef.value = m.spec?.semanticModelRef ?? ''
  formSemanticDataset.value = m.spec?.semanticDataset ?? ''
  formSemanticMetric.value = m.spec?.semanticMetric ?? ''
  formWarehouseTableRef.value = m.spec?.warehouseTableRef ?? ''
  formSQLTemplate.value = m.spec?.sqlTemplate ?? ''
  formMDE.value = m.spec?.minimumDetectableEffectPct ?? 8
  formTags.value = (m.spec?.tags ?? []).join(', ')
  modalOpen.value = true
}

async function submit(): Promise<void> {
  formError.value = ''
  const name = formName.value.trim()
  if (!editing.value && !NAME_PATTERN.test(name)) {
    formError.value = 'Name must be lowercase letters, numbers, or hyphens.'
    return
  }
  if (!formDisplayName.value.trim() || !formEventName.value.trim()) {
    formError.value = 'Display name and event name are required.'
    return
  }
  const tags = formTags.value.split(',').map(t => t.trim()).filter(Boolean)
  const spec: NonNullable<MetricDefinition['spec']> = {
    displayName: formDisplayName.value.trim(),
    eventName: formEventName.value.trim(),
    description: formDescription.value.trim() || undefined,
    direction: formDirection.value,
    unit: formUnit.value,
    sourceType: formSourceType.value,
    semanticModelRef: formSourceType.value === 'semantic-ai' ? formSemanticModelRef.value.trim() || undefined : undefined,
    semanticDataset: formSourceType.value === 'semantic-ai' ? formSemanticDataset.value.trim() || undefined : undefined,
    semanticMetric: formSourceType.value === 'semantic-ai' ? formSemanticMetric.value.trim() || undefined : undefined,
    warehouseTableRef: formSourceType.value === 'data-warehouse' ? formWarehouseTableRef.value.trim() || undefined : undefined,
    sqlTemplate: formSourceType.value === 'data-warehouse' ? formSQLTemplate.value.trim() || undefined : undefined,
    minimumDetectableEffectPct: Number(formMDE.value) || 0,
    tags: tags.length ? tags : undefined,
  }
  saving.value = true
  try {
    if (editing.value) {
      await props.api.updateMetric({ ...editing.value, spec })
      toast('ok', `Metric ${name} was saved.`)
    } else {
      await props.api.createMetric({
        apiVersion: `${GROUP}/${VERSION}`,
        kind: 'MetricDefinition',
        metadata: { name },
        spec,
      })
      toast('ok', `Metric ${name} is ready to use in experiments.`)
    }
    modalOpen.value = false
    await load()
  } catch (err) {
    formError.value = errorMessage(err)
  } finally {
    saving.value = false
  }
}

async function removeMetric(m: MetricDefinition): Promise<void> {
  const ok = await confirmDialog({
    title: `Delete metric ${m.metadata.name}?`,
    message: 'Experiments referencing this metric should be updated before removal.',
    confirmLabel: 'Delete metric',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.deleteMetric(m.metadata.name, m.metadata.uid)
    toast('ok', `Metric ${m.metadata.name} was removed.`)
    await load()
  } catch (err) {
    toast('error', `Delete failed: ${errorMessage(err)}`)
  }
}

function sourceBadgeClass(source: string | undefined): string {
  if (source === 'semantic-ai') return 'xp-pill--running'
  if (source === 'data-warehouse') return 'xp-pill--success'
  return ''
}

onMounted(() => {
  window.addEventListener('keydown', onMetricsKeydown)
  void load()
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onMetricsKeydown)
})
</script>

<template>
  <section class="xp-header">
    <div class="xp-header-title">
      <h1 class="xp-title">Metric Catalog &amp; Power Sizing</h1>
      <p class="xp-subtitle">
        Reusable primary and guardrail metrics sourced from Native SDK events, Semantic AI models, or Data Warehouse tables.
      </p>
    </div>
    <div class="xp-actions">
      <button type="button" class="k-btn k-btn--ghost" :disabled="loading" @click="load">
        <RefreshCw :size="14" />
        Refresh
      </button>
      <button type="button" class="k-btn k-btn--primary" @click="openCreate()">
        <Plus :size="14" />
        New Metric
      </button>
    </div>
  </section>

  <div v-if="error" class="xp-notice xp-notice--danger" role="alert">
    <AlertTriangle :size="15" />
    <span>Failed to load metrics: {{ error }}</span>
  </div>

  <!-- Metric Catalog Table -->
  <section class="xp-card">
    <div class="xp-toolbar">
      <div class="xp-search-wrap">
        <input
          ref="searchInputRef"
          v-model="search"
          type="search"
          class="k-input xp-search"
          placeholder="Search metrics, events, models, or tables…"
          aria-label="Search metrics (press / to focus)"
          @keydown.escape="search ? (search = '') : searchInputRef?.blur()"
        />
        <kbd v-if="!search" class="xp-kbd" aria-hidden="true">/</kbd>
      </div>
      <div class="xp-chip-bar" role="group" aria-label="Filter metrics by source">
        <button type="button" class="xp-filter-chip" :class="{ 'is-active': sourceFilter === 'all' }" :aria-pressed="sourceFilter === 'all'" @click="sourceFilter = 'all'">
          All ({{ metrics.length }})
        </button>
        <button type="button" class="xp-filter-chip" :class="{ 'is-active': sourceFilter === 'native' }" :aria-pressed="sourceFilter === 'native'" @click="sourceFilter = 'native'">
          Native SDK
        </button>
        <button type="button" class="xp-filter-chip" :class="{ 'is-active': sourceFilter === 'semantic-ai' }" :aria-pressed="sourceFilter === 'semantic-ai'" @click="sourceFilter = 'semantic-ai'">
          Semantic AI
        </button>
        <button type="button" class="xp-filter-chip" :class="{ 'is-active': sourceFilter === 'data-warehouse' }" :aria-pressed="sourceFilter === 'data-warehouse'" @click="sourceFilter = 'data-warehouse'">
          Data Warehouse
        </button>
      </div>
    </div>

    <div v-if="loading && !metrics.length" class="xp-empty">
      <p class="xp-subtitle">Loading metric definitions…</p>
    </div>
    <div v-else-if="!filteredMetrics.length" class="xp-empty">
      <BarChart3 :size="26" />
      <h2 class="xp-empty-title">{{ metrics.length ? 'No matching metrics' : 'No metrics defined yet' }}</h2>
      <p class="xp-subtitle">Define primary conversion or guardrail metrics to track across experiments.</p>
      <button v-if="!metrics.length" type="button" class="k-btn k-btn--primary" @click="openCreate()">
        <Plus :size="14" />
        New Metric
      </button>
    </div>
    <div v-else class="xp-table-wrap">
      <table class="k-table">
        <thead>
          <tr>
            <th>Metric</th>
            <th>Source</th>
            <th>Binding / Event</th>
            <th>Direction</th>
            <th class="xp-num">MDE</th>
            <th class="xp-num">Used By</th>
            <th class="xp-num">Actions</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="m in filteredMetrics" :key="m.metadata.name">
            <td>
              <div class="xp-name-cell">
                <strong>{{ m.spec?.displayName || m.metadata.name }}</strong>
                <span class="xp-meta-code">{{ m.metadata.name }}</span>
              </div>
            </td>
            <td>
              <span class="xp-pill" :class="sourceBadgeClass(m.spec?.sourceType)">
                {{ sourceTypeLabel(m.spec?.sourceType) }}
              </span>
            </td>
            <td>
              <div class="xp-name-cell">
                <span class="xp-meta-code">{{ m.spec?.eventName }}</span>
                <span v-if="m.spec?.semanticModelRef" class="xp-help">
                  model: {{ m.spec.semanticModelRef }}{{ m.spec.semanticMetric ? ` · ${m.spec.semanticMetric}` : '' }}
                </span>
                <span v-else-if="m.spec?.warehouseTableRef" class="xp-help">
                  table: {{ m.spec.warehouseTableRef }}
                </span>
              </div>
            </td>
            <td>
              <span class="xp-pill" :class="m.spec?.direction === 'lower_is_better' ? 'xp-pill--warning' : ''">
                {{ directionLabel(m.spec?.direction) }}
              </span>
            </td>
            <td class="xp-num xp-tabular">{{ m.spec?.minimumDetectableEffectPct ?? 0 }}%</td>
            <td class="xp-num xp-tabular">
              {{ m.status?.experimentCount ?? 0 }} {{ pluralize(m.status?.experimentCount ?? 0, 'test') }}
            </td>
            <td class="xp-num">
              <div class="xp-row-actions">
                <button type="button" class="k-btn k-btn--ghost" @click="openEdit(m)">
                  <Edit3 :size="13" />
                  Edit
                </button>
                <button type="button" class="k-btn k-btn--danger" @click="removeMetric(m)">
                  <Trash2 :size="13" />
                  Delete
                </button>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>

  <!-- Live Semantic AI & Data Warehouse Metric Browsers -->
  <section class="xp-split-grid" aria-label="Governed metric sources">
    <div class="xp-card">
      <div class="xp-card-header">
        <div class="xp-drawer-title-group">
          <Layers :size="15" class="xp-accent-icon" />
          <h2 class="xp-card-title">Semantic AI Models</h2>
        </div>
        <span class="xp-pill" :class="semanticInteg?.available ? 'xp-pill--success' : ''">
          {{ semanticInteg?.available ? `${semanticInteg.count} ${pluralize(semanticInteg.count, 'model')}` : 'Not bound' }}
        </span>
      </div>
      <template v-if="semanticInteg?.available && semanticInteg.items.length">
        <div v-for="model in semanticInteg.items" :key="model.name" class="xp-pr-row">
          <div class="xp-pr-info">
            <strong class="xp-ellipsis" :title="model.displayName || model.name">{{ model.displayName || model.name }}</strong>
            <div class="xp-meta-code xp-ellipsis" :title="`${model.name}${model.meta?.datasets ? ` · ${model.meta.datasets}` : ''}`">
              {{ model.name }}{{ model.meta?.datasets ? ` · ${model.meta.datasets}` : '' }}
            </div>
          </div>
          <button
            type="button"
            class="k-btn k-btn--ghost xp-nowrap-btn"
            @click="openCreate({ sourceType: 'semantic-ai', semanticModelRef: model.name })"
          >
            <Plus :size="13" />
            Create metric
          </button>
        </div>
      </template>
      <div v-else class="xp-well">
        <p class="xp-card-desc">
          {{
            semanticInteg?.available
              ? 'No SemanticModels published yet in this workspace.'
              : 'Bind Semantic AI to browse Ossie semantic models and import governed metrics directly into experiments.'
          }}
        </p>
        <div>
          <AddonLink :ctx="ctx" addon="semantic-ai" path="models" class="k-btn k-btn--ghost">
            <ExternalLink :size="13" />
            Open Semantic AI
          </AddonLink>
        </div>
      </div>
    </div>

    <div class="xp-card">
      <div class="xp-card-header">
        <div class="xp-drawer-title-group">
          <Database :size="15" class="xp-accent-icon" />
          <h2 class="xp-card-title">Data Warehouse Tables</h2>
        </div>
        <span class="xp-pill" :class="warehouseInteg?.available ? 'xp-pill--success' : ''">
          {{ warehouseInteg?.available ? `${warehouseInteg.count} ${pluralize(warehouseInteg.count, 'table')}` : 'Not bound' }}
        </span>
      </div>
      <template v-if="warehouseInteg?.available && warehouseInteg.items.length">
        <div v-for="tbl in warehouseInteg.items" :key="tbl.name" class="xp-pr-row">
          <div class="xp-pr-info">
            <strong class="xp-ellipsis" :title="tbl.displayName || tbl.name">{{ tbl.displayName || tbl.name }}</strong>
            <div class="xp-meta-code xp-ellipsis" :title="tbl.subtitle || tbl.name">{{ tbl.subtitle || tbl.name }}</div>
          </div>
          <button
            type="button"
            class="k-btn k-btn--ghost xp-nowrap-btn"
            @click="openCreate({ sourceType: 'data-warehouse', warehouseTableRef: tbl.name })"
          >
            <Plus :size="13" />
            Create metric
          </button>
        </div>
      </template>
      <div v-else class="xp-well">
        <p class="xp-card-desc">
          {{
            warehouseInteg?.available
              ? 'No Tables imported yet in Data Warehouse.'
              : 'Bind Data Warehouse to query Databricks or PostgreSQL tables directly for exposure and conversion sync.'
          }}
        </p>
        <div>
          <AddonLink :ctx="ctx" addon="data-warehouse" path="tables" class="k-btn k-btn--ghost">
            <ExternalLink :size="13" />
            Open Data Warehouse
          </AddonLink>
        </div>
      </div>
    </div>
  </section>

  <!-- Interactive Power & Sample Size Calculator -->
  <section class="xp-card">
    <PowerCalculator />
  </section>

  <ModalDialog
    v-model:open="modalOpen"
    :title="editing ? `Edit ${editing.metadata.name}` : 'New Metric'"
    description="Define metric source, event identifier, optimization direction, and target MDE."
    size="md"
  >
    <div class="xp-app xp-modal-body">
    <form class="xp-form-stack" @submit.prevent="submit">
      <div class="xp-field-row">
        <div class="xp-field">
          <label class="xp-label" for="m-name">Object name</label>
          <input id="m-name" v-model="formName" class="k-input" :disabled="!!editing" placeholder="checkout-conversion" required />
        </div>
        <div class="xp-field">
          <label class="xp-label" for="m-event">Event name</label>
          <input id="m-event" v-model="formEventName" class="k-input" placeholder="checkout_completed" required />
        </div>
      </div>

      <div class="xp-field-row">
        <div class="xp-field">
          <label class="xp-label" for="m-display">Display name</label>
          <input id="m-display" v-model="formDisplayName" class="k-input" placeholder="Checkout Conversion Rate" required />
        </div>
        <div class="xp-field">
          <label class="xp-label">Metric source</label>
          <FormSelect v-model="formSourceType" :options="sourceOptions" />
        </div>
      </div>

      <div v-if="formSourceType === 'semantic-ai'" class="xp-well">
        <div class="xp-field">
          <label class="xp-label">SemanticModel</label>
          <FormSelect v-if="semanticModelOptions.length" v-model="formSemanticModelRef" :options="semanticModelOptions" placeholder="Select SemanticModel" />
          <input v-else v-model="formSemanticModelRef" class="k-input xp-raised-input" placeholder="growth-core-model" />
        </div>
        <div class="xp-field-row">
          <div class="xp-field">
            <label class="xp-label" for="m-sem-ds">Dataset</label>
            <input id="m-sem-ds" v-model="formSemanticDataset" class="k-input xp-raised-input" placeholder="workspace_funnel" />
          </div>
          <div class="xp-field">
            <label class="xp-label" for="m-sem-met">Semantic metric</label>
            <input id="m-sem-met" v-model="formSemanticMetric" class="k-input xp-raised-input" placeholder="trial_activation_rate" />
          </div>
        </div>
      </div>

      <div v-else-if="formSourceType === 'data-warehouse'" class="xp-well">
        <div class="xp-field">
          <label class="xp-label">Warehouse Table</label>
          <FormSelect v-if="warehouseTableOptions.length" v-model="formWarehouseTableRef" :options="warehouseTableOptions" placeholder="Select Table" />
          <input v-else v-model="formWarehouseTableRef" class="k-input xp-raised-input" placeholder="checkout_telemetry_events" />
        </div>
        <div class="xp-field">
          <label class="xp-label" for="m-sql">SQL template (optional)</label>
          <textarea id="m-sql" v-model="formSQLTemplate" class="k-input xp-raised-input xp-code-area" rows="2" placeholder="SELECT day, variant_key, exposures, conversions FROM ... WHERE experiment_name = {{experiment_name}}" />
        </div>
      </div>

      <div class="xp-field">
        <label class="xp-label" for="m-desc">Description</label>
        <textarea id="m-desc" v-model="formDescription" class="k-input" rows="2" placeholder="What this metric captures and how it is used." />
      </div>

      <div class="xp-field-row">
        <div class="xp-field">
          <label class="xp-label">Direction</label>
          <FormSelect v-model="formDirection" :options="directionOptions" />
        </div>
        <div class="xp-field">
          <label class="xp-label">Unit</label>
          <FormSelect v-model="formUnit" :options="unitOptions" />
        </div>
      </div>

      <div class="xp-field-row">
        <div class="xp-field">
          <label class="xp-label" for="m-mde">Minimum detectable effect (%)</label>
          <input id="m-mde" v-model.number="formMDE" type="number" step="0.5" min="0" class="k-input xp-tabular" />
        </div>
        <div class="xp-field">
          <label class="xp-label" for="m-tags">Tags (comma-separated)</label>
          <input id="m-tags" v-model="formTags" class="k-input" placeholder="revenue, funnel" />
        </div>
      </div>

      <p v-if="formError" class="xp-error">{{ formError }}</p>
      <div class="xp-row-actions">
        <button type="button" class="k-btn k-btn--ghost" @click="modalOpen = false">Cancel</button>
        <button type="submit" class="k-btn k-btn--primary" :disabled="saving">
          {{ saving ? 'Saving…' : (editing ? 'Save Metric' : 'Create Metric') }}
        </button>
      </div>
    </form>
    </div>
  </ModalDialog>
</template>
