<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import { confirmDialog } from '@portal/portalkit/confirm'
import { useToast } from '@portal/portalkit/toast'
import { AlertCircle, Download, Mail, Pencil, Plus, Trash2 } from 'lucide-vue-next'
import { computed, onMounted, ref, watch } from 'vue'
import {
  formatShortDate,
  pluralize,
  stateLabel,
  type EngagementResponse,
  type OverviewResponse,
  type ProductArea,
} from '../addon'
import { errorMessage, type ChangelogAPI } from '../api'
import AdoptionCharts from '../components/AdoptionCharts.vue'
import ProductAreaModal from '../components/ProductAreaModal.vue'
import { buildEngagementCSV, downloadTextFile } from '../lib/export'
import { routePath } from '../routes'

const props = defineProps<{
  api: ChangelogAPI
  initialArea?: string
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent) => void
}>()

const { toast } = useToast()
const loading = ref(true)
const error = ref('')
const data = ref<EngagementResponse | null>(null)
const overview = ref<OverviewResponse | null>(null)
const areas = ref<ProductArea[]>([])
const areaFilter = ref(props.initialArea || 'all')

const subEmail = ref('')
const subArea = ref('*')
const subBusy = ref(false)

const areaModalOpen = ref(false)
const editingArea = ref<ProductArea | null>(null)
const areaSaving = ref(false)
const areaError = ref('')

const areaFilterOptions = computed(() => [
  { value: 'all', label: 'All product areas' },
  ...areas.value.map(a => ({ value: a.metadata.name, label: a.spec?.displayName || a.metadata.name })),
])

const subAreaOptions = computed(() => [
  { value: '*', label: 'All areas (*)' },
  ...areas.value.map(a => ({ value: a.metadata.name, label: a.spec?.displayName || a.metadata.name })),
])

function areaBadgeClass(token?: string): string {
  if (token === 'info') return 'cl-badge--sky'
  return token ? `cl-badge--${token}` : 'cl-badge--accent'
}

async function load() {
  loading.value = true
  error.value = ''
  try {
    const [eng, ov, areaList] = await Promise.all([
      props.api.engagement({ days: 14, limit: 10, area: areaFilter.value === 'all' ? undefined : areaFilter.value }),
      props.api.overview().catch(() => null),
      props.api.listAreas(),
    ])
    data.value = eng
    overview.value = ov
    areas.value = areaList
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function exportCSV() {
  if (!data.value) return
  downloadTextFile('changelog-engagement.csv', buildEngagementCSV(data.value), 'text/csv;charset=utf-8')
  toast('ok', 'Exported engagement analytics CSV.')
}

async function onSubscribe() {
  if (!subEmail.value.trim()) return
  const targetArea = subArea.value === '*' ? areas.value[0]?.metadata.name : subArea.value
  if (!targetArea) {
    toast('error', 'Create a product area first before adding subscribers.')
    return
  }
  subBusy.value = true
  try {
    const res = await props.api.subscribe(targetArea, subEmail.value.trim(), {
      allAreas: subArea.value === '*',
      active: true,
    })
    subEmail.value = ''
    toast('ok', `${res.created ? 'Subscriber added' : 'Subscriber updated'}: ${res.subscriber.email} (${res.subscriber.productAreaRef === '*' ? 'all areas' : res.subscriber.productAreaRef})`)
    await load()
  } catch (err) {
    toast('error', `Subscribe failed: ${errorMessage(err)}`)
  } finally {
    subBusy.value = false
  }
}

function openNewArea() {
  editingArea.value = null
  areaError.value = ''
  areaModalOpen.value = true
}

function openEditArea(area: ProductArea) {
  editingArea.value = area
  areaError.value = ''
  areaModalOpen.value = true
}

async function onSaveArea(payload: ProductArea, isEdit: boolean) {
  areaSaving.value = true
  areaError.value = ''
  try {
    if (isEdit) {
      await props.api.updateArea(payload)
      toast('ok', 'Product area updated')
    } else {
      await props.api.createArea(payload)
      toast('ok', 'Product area created')
    }
    areaModalOpen.value = false
    await load()
  } catch (err) {
    areaError.value = errorMessage(err)
  } finally {
    areaSaving.value = false
  }
}

async function onDeleteArea(area: ProductArea) {
  const ok = await confirmDialog({
    title: 'Delete product area',
    message: `Delete "${area.spec?.displayName || area.metadata.name}"? Release notes referencing it will remain.`,
    confirmLabel: 'Delete',
    danger: true,
  })
  if (!ok) return
  try {
    await props.api.removeArea(area.metadata.name, area.metadata.uid)
    toast('ok', 'Product area deleted')
    await load()
  } catch (err) {
    toast('error', `Delete failed: ${errorMessage(err)}`)
  }
}

watch(areaFilter, () => {
  void load()
})

onMounted(() => {
  void load()
})
</script>

<template>
  <div class="cl-stack">
    <header class="cl-page-header">
      <div>
        <h1 class="cl-page-header__title">Engagement &amp; Product Areas</h1>
        <p class="cl-page-header__subtitle">
          14-day readership trends, adoption charts, subscriber management, and product area taxonomy.
        </p>
      </div>
      <div class="cl-header-actions">
        <div class="cl-filter-select">
          <FormSelect v-model="areaFilter" :options="areaFilterOptions" />
        </div>
        <button type="button" class="k-btn k-btn--ghost" :disabled="!data" @click="exportCSV">
          <Download :size="14" aria-hidden="true" />
          <span>Export CSV</span>
        </button>
        <button type="button" class="k-btn k-btn--primary" @click="openNewArea">
          <Plus :size="14" aria-hidden="true" />
          <span>New Area</span>
        </button>
      </div>
    </header>

    <div v-if="error" class="cl-notice cl-notice--error cl-notice--full">
      <AlertCircle :size="15" aria-hidden="true" />
      <span>{{ error }}</span>
    </div>

    <section class="cl-kpi-grid" aria-label="Engagement KPIs">
      <div class="cl-kpi-card">
        <span class="k-eyebrow">Total Views</span>
        <span class="cl-kpi-value">{{ data?.totalViews ?? 0 }}</span>
        <span class="cl-kpi-hint">Last 14 days trended below</span>
      </div>
      <div class="cl-kpi-card">
        <span class="k-eyebrow">Total Reactions</span>
        <span class="cl-kpi-value">{{ data?.totalReactions ?? 0 }}</span>
        <span class="cl-kpi-hint">5 reaction types supported</span>
      </div>
      <div class="cl-kpi-card">
        <span class="k-eyebrow">Avg Engagement</span>
        <span class="cl-kpi-value">{{ data?.avgEngagementRate ?? 0 }}%</span>
        <span class="cl-kpi-hint">Reactions per view</span>
      </div>
      <div class="cl-kpi-card">
        <span class="k-eyebrow">Active Subscribers</span>
        <span class="cl-kpi-value">{{ data?.subscriberCount ?? 0 }}</span>
        <span class="cl-kpi-hint">{{ pluralize(data?.wildcardSubscribers ?? 0, 'all-area follower') }}</span>
      </div>
    </section>

    <AdoptionCharts
      :daily-series="data?.dailySeries ?? []"
      :reaction-totals="data?.reactionTotals ?? {}"
      :overview="overview"
      :areas="overview?.areas ?? []"
      :loading="loading"
    />

    <section class="cl-card">
      <div class="cl-card__header">
        <div class="cl-card__title-wrap">
          <h2 class="cl-card__title">Top Releases</h2>
        </div>
      </div>

      <div class="cl-table-wrap">
        <table class="k-table">
          <thead>
            <tr>
              <th>Release</th>
              <th>Version</th>
              <th>State</th>
              <th class="cl-num">Views</th>
              <th class="cl-num">Reactions</th>
              <th class="cl-num">Rate</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!data?.topReleases?.length">
              <td colspan="6" style="color: var(--color-text-muted, #60637b);">No engagement recorded yet.</td>
            </tr>
            <tr v-for="item in data?.topReleases ?? []" :key="item.releaseUid">
              <td>
                <a
                  :href="href(routePath({ page: 'release', name: item.releaseName }))"
                  class="cl-card__title-link"
                  @click="go(routePath({ page: 'release', name: item.releaseName }), $event)"
                >
                  {{ item.title }}
                </a>
              </td>
              <td>
                <span v-if="item.version" class="cl-version">{{ item.version }}</span>
                <span v-else>—</span>
              </td>
              <td><span class="cl-badge">{{ stateLabel(item.state) }}</span></td>
              <td class="cl-num">{{ item.viewCount }}</td>
              <td class="cl-num">{{ item.reactionCount }}</td>
              <td class="cl-num">{{ item.engagementRate }}%</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="cl-card">
      <div class="cl-card__header">
        <div class="cl-card__title-wrap">
          <h2 class="cl-card__title">Subscribers</h2>
        </div>
        <div class="cl-card__actions">
          <span class="cl-badge cl-badge--accent">{{ pluralize(data?.subscribers?.length ?? 0, 'subscription') }}</span>
        </div>
      </div>

      <form class="cl-card cl-card--tinted" style="padding: 12px 14px;" @submit.prevent="onSubscribe">
        <div class="cl-subscribe-row">
          <div class="cl-field">
            <label class="cl-field-label" for="cl-sub-email">Subscriber email</label>
            <input id="cl-sub-email" v-model="subEmail" class="k-input" type="email" required placeholder="reader@company.com" />
          </div>
          <div class="cl-field" style="max-width: 240px;">
            <label class="cl-field-label">Product area</label>
            <FormSelect v-model="subArea" :options="subAreaOptions" />
          </div>
          <button type="submit" class="k-btn k-btn--primary" :disabled="subBusy">
            <Mail :size="14" aria-hidden="true" />
            <span>{{ subBusy ? 'Subscribing…' : 'Subscribe' }}</span>
          </button>
        </div>
      </form>

      <div class="cl-table-wrap">
        <table class="k-table">
          <thead>
            <tr>
              <th>Email</th>
              <th>Product Area</th>
              <th>Status</th>
              <th>Subscribed</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="!data?.subscribers?.length">
              <td colspan="4" style="color: var(--color-text-muted, #60637b);">No subscribers yet. Add one above or seed demo data.</td>
            </tr>
            <tr v-for="sub in data?.subscribers ?? []" :key="sub.id">
              <td>{{ sub.email }}</td>
              <td>
                <span class="cl-badge">{{ sub.productAreaRef === '*' ? 'All areas (*)' : sub.productAreaRef }}</span>
              </td>
              <td>
                <span class="cl-badge" :class="sub.active ? 'cl-badge--success' : ''">
                  {{ sub.active ? 'Active' : 'Inactive' }}
                </span>
              </td>
              <td>{{ formatShortDate(sub.subscribedAt) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="cl-card">
      <div class="cl-card__header">
        <div class="cl-card__title-wrap">
          <h2 class="cl-card__title">Product Areas</h2>
        </div>
        <div class="cl-card__actions">
          <button type="button" class="k-btn k-btn--ghost" @click="openNewArea">
            <Plus :size="14" aria-hidden="true" />
            <span>Add Area</span>
          </button>
        </div>
      </div>

      <div v-if="!areas.length" class="cl-summary">No product areas configured yet.</div>
      <div v-else class="cl-area-grid">
        <article v-for="area in areas" :key="area.metadata.name" class="cl-card" style="padding: 14px 16px;">
          <div class="cl-card__header">
            <div class="cl-card__title-wrap">
              <span class="cl-badge" :class="areaBadgeClass(area.spec?.colorToken)">
                {{ area.spec?.displayName || area.metadata.name }}
              </span>
            </div>
            <div class="cl-card__actions">
              <button type="button" class="k-btn k-btn--ghost" aria-label="Edit area" @click="openEditArea(area)">
                <Pencil :size="13" aria-hidden="true" />
              </button>
              <button type="button" class="k-btn k-btn--danger" aria-label="Delete area" @click="onDeleteArea(area)">
                <Trash2 :size="13" aria-hidden="true" />
              </button>
            </div>
          </div>
          <p class="cl-summary" style="font-size: 13px;">{{ area.spec?.description || 'No description provided.' }}</p>
          <div class="cl-meta-row">
            <span>{{ area.status?.publishedCount ?? 0 }} published</span>
            <span>{{ pluralize(area.status?.subscriberCount ?? 0, 'subscriber') }}</span>
            <span v-if="area.spec?.owner">Owner: {{ area.spec.owner }}</span>
          </div>
        </article>
      </div>
    </section>

    <ProductAreaModal
      :open="areaModalOpen"
      :initial="editingArea"
      :saving="areaSaving"
      :error="areaError"
      @close="areaModalOpen = false"
      @save="onSaveArea"
    />
  </div>
</template>
