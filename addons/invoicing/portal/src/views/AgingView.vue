<script setup lang="ts">
import FormSelect from '@portal/portalkit/FormSelect.vue'
import ModalDialog from '@portal/portalkit/ModalDialog.vue'
import { toast } from '@portal/portalkit/toast'
import {
  AlertTriangle,
  CheckCircle2,
  Clock,
  Download,
  Pencil,
  RefreshCw,
  Sparkles,
  TrendingUp,
  UserPlus,
  Wallet,
} from 'lucide-vue-next'
import { computed, onMounted, ref } from 'vue'
import {
  BUCKET_LABELS,
  formatBps,
  formatCents,
  formatShortDate,
  newCustomerAccount,
  pluralize,
  slugifyName,
  type AgingBucket,
  type AgingResponse,
  type CustomerAccount,
} from '../addon'
import { errorMessage, triggerCsvDownload, type InvoicingAPI } from '../api'
import type { InvoicingContext } from '../context'
import { formatArrDollars, matchCustomerToCRM, type CRMProbeResult } from '../lib/railgridIntegrations'
import { routePath } from '../routes'

const props = defineProps<{
  api: InvoicingAPI
  ctx: InvoicingContext
  crm: CRMProbeResult
  href: (path: string) => string | undefined
  go: (path: string, event?: MouseEvent, options?: { replace?: boolean }) => void
}>()

const emit = defineEmits<{
  'open-copilot': [meta?: { title?: string }]
}>()

const loading = ref(true)
const error = ref('')
const report = ref<AgingResponse | null>(null)
const exporting = ref(false)
const hoveredBucket = ref<AgingBucket | null>(null)
const hoveredMonth = ref<string | null>(null)

// Customer Account modal (create or edit)
const custOpen = ref(false)
const custBusy = ref(false)
const custError = ref('')
const editingCustomer = ref<CustomerAccount | null>(null)
const cDisplayName = ref('')
const cEmail = ref('')
const cAddress = ref('')
const cTaxId = ref('')
const cTerms = ref('30')
const cCurrency = ref('USD')
const cNotes = ref('')

const currencyOptions = [
  { value: 'USD', label: 'USD' },
  { value: 'EUR', label: 'EUR' },
  { value: 'GBP', label: 'GBP' },
  { value: 'CAD', label: 'CAD' },
  { value: 'AUD', label: 'AUD' },
]

const totalOpen = computed(() => report.value?.totalOpenCents ?? 0)
const bucket0To30 = computed(() => {
  if (!report.value) return 0
  if (typeof report.value.bucket0To30Cents === 'number') return report.value.bucket0To30Cents
  return report.value.buckets
    .filter(b => b.bucket === 'current' || b.bucket === '1_30')
    .reduce((sum, b) => sum + b.amountCents, 0)
})

const monthlySeries = computed(() => report.value?.monthlyCollections ?? [])

const agingChartBars = computed(() => {
  const buckets = report.value?.buckets ?? []
  const maxVal = Math.max(1, ...buckets.map(b => b.amountCents))
  const chartTop = 24
  const chartBottom = 172
  const chartH = chartBottom - chartTop
  const slotW = 500 / Math.max(1, buckets.length)
  const barW = Math.min(54, slotW * 0.56)

  return {
    maxVal,
    chartTop,
    chartBottom,
    bars: buckets.map((b, idx) => {
      const h = b.amountCents > 0 ? Math.max(6, Math.round((b.amountCents / maxVal) * chartH)) : 0
      const cx = idx * slotW + slotW / 2
      return {
        ...b,
        x: Math.round(cx - barW / 2),
        y: chartBottom - h,
        w: Math.round(barW),
        h,
        cx: Math.round(cx),
        color: bucketBarColor(b.bucket),
      }
    }),
  }
})

const collectionChartBars = computed(() => {
  const pts = monthlySeries.value
  const maxVal = Math.max(1, ...pts.flatMap(p => [p.invoicedCents, p.collectedCents]))
  const chartTop = 24
  const chartBottom = 172
  const chartH = chartBottom - chartTop
  const slotW = 500 / Math.max(1, pts.length)
  const barW = Math.min(20, slotW * 0.28)

  return {
    maxVal,
    chartTop,
    chartBottom,
    groups: pts.map((p, idx) => {
      const invH = p.invoicedCents > 0 ? Math.max(4, Math.round((p.invoicedCents / maxVal) * chartH)) : 0
      const colH = p.collectedCents > 0 ? Math.max(4, Math.round((p.collectedCents / maxVal) * chartH)) : 0
      const cx = idx * slotW + slotW / 2
      return {
        ...p,
        cx: Math.round(cx),
        invX: Math.round(cx - barW - 2),
        invY: chartBottom - invH,
        invH,
        colX: Math.round(cx + 2),
        colY: chartBottom - colH,
        colH,
        barW: Math.round(barW),
      }
    }),
  }
})

function compactDollars(cents: number): string {
  const dollars = Math.trunc(cents / 100)
  if (dollars === 0) return '$0'
  if (dollars >= 1000) {
    const tenths = Math.round(dollars / 100)
    return `$${(tenths / 10).toFixed(tenths % 10 === 0 ? 0 : 1)}k`
  }
  return `$${dollars}`
}

function pct(amount: number): string {
  if (totalOpen.value <= 0 || amount <= 0) return '0%'
  const p = Math.round((amount * 1000) / totalOpen.value) / 10
  return `${Math.max(p, 1.5)}%`
}

function bucketBarColor(bucket: AgingBucket): string {
  switch (bucket) {
    case 'current':
      return 'var(--color-success, #067246)'
    case '1_30':
      return 'var(--color-accent, #6b48e8)'
    case '31_60':
      return 'var(--color-warning, #8f5500)'
    case '61_90':
      return 'var(--iv-chart-orange, #c2410c)'
    case '90_plus':
      return 'var(--color-danger, #b22a32)'
  }
}

function crmArrForCustomer(c: { name: string; displayName: string; billingEmail: string }): string | null {
  if (!props.crm.available) return null
  const match = matchCustomerToCRM(props.crm, c)
  if (!match?.account.spec?.arrCents) return null
  return formatArrDollars(match.account.spec.arrCents)
}

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    report.value = await props.api.aging()
  } catch (err) {
    error.value = errorMessage(err)
  } finally {
    loading.value = false
  }
}

function openCreateCustomer(): void {
  editingCustomer.value = null
  custError.value = ''
  cDisplayName.value = ''
  cEmail.value = ''
  cAddress.value = ''
  cTaxId.value = ''
  cTerms.value = '30'
  cCurrency.value = 'USD'
  cNotes.value = ''
  custOpen.value = true
}

async function openEditCustomer(name: string): Promise<void> {
  custError.value = ''
  try {
    const acct = await props.api.getCustomer(name)
    editingCustomer.value = acct
    cDisplayName.value = acct.spec?.displayName ?? name
    cEmail.value = acct.spec?.billingEmail ?? ''
    cAddress.value = acct.spec?.companyAddress ?? ''
    cTaxId.value = acct.spec?.taxId ?? ''
    cTerms.value = String(acct.spec?.paymentTermsDays ?? 30)
    cCurrency.value = acct.spec?.currency ?? 'USD'
    cNotes.value = acct.spec?.notes ?? ''
    custOpen.value = true
  } catch (err) {
    toast('error', `Unable to load customer: ${errorMessage(err)}`)
  }
}

async function submitCustomer(): Promise<void> {
  custError.value = ''
  const displayName = cDisplayName.value.trim()
  if (!displayName) {
    custError.value = 'Display name is required.'
    return
  }
  const terms = Number.parseInt(cTerms.value, 10)
  if (!Number.isFinite(terms) || terms < 0 || terms > 365) {
    custError.value = 'Payment terms must be between 0 and 365 days.'
    return
  }
  custBusy.value = true
  try {
    if (editingCustomer.value) {
      await props.api.updateCustomer({
        ...editingCustomer.value,
        spec: {
          ...editingCustomer.value.spec,
          displayName,
          billingEmail: cEmail.value.trim() || undefined,
          companyAddress: cAddress.value.trim() || undefined,
          taxId: cTaxId.value.trim() || undefined,
          paymentTermsDays: terms,
          currency: cCurrency.value,
          notes: cNotes.value.trim() || undefined,
        },
      })
      toast('ok', `Customer updated: ${displayName}.`)
    } else {
      await props.api.createCustomer(newCustomerAccount({
        displayName,
        billingEmail: cEmail.value.trim() || undefined,
        companyAddress: cAddress.value.trim() || undefined,
        taxId: cTaxId.value.trim() || undefined,
        paymentTermsDays: terms,
        currency: cCurrency.value,
        notes: cNotes.value.trim() || undefined,
      }, slugifyName(displayName)))
      toast('ok', `Customer created: ${displayName}.`)
    }
    custOpen.value = false
    await load()
  } catch (err) {
    custError.value = errorMessage(err)
  } finally {
    custBusy.value = false
  }
}

async function exportCsv(): Promise<void> {
  exporting.value = true
  try {
    const csv = await props.api.exportCsv()
    triggerCsvDownload('ar-aging-ledger.csv', csv)
    toast('ok', 'Exported formula-safe RFC 4180 CSV.')
  } catch (err) {
    toast('error', `Export failed: ${errorMessage(err)}`)
  } finally {
    exporting.value = false
  }
}

onMounted(load)
</script>

<template>
  <section class="iv-header">
    <div class="iv-header-title">
      <h1 class="iv-title">A/R Aging &amp; Collections</h1>
      <p class="iv-subtitle">
        Receivables aged across 0–30d, 31–60d, 61–90d, and 90d+ buckets with cash collection analytics.
      </p>
    </div>
    <div class="iv-header-actions">
      <button class="k-btn k-btn--ghost" type="button" @click="emit('open-copilot', { title: 'A/R Aging Review' })">
        <Sparkles :size="14" />
        AR Copilot
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="exporting" @click="exportCsv">
        <Download :size="14" />
        Export CSV
      </button>
      <button class="k-btn k-btn--ghost" type="button" :disabled="loading" aria-label="Refresh" @click="load">
        <RefreshCw :size="14" />
      </button>
      <button class="k-btn k-btn--primary" type="button" @click="openCreateCustomer">
        <UserPlus :size="14" />
        New Customer
      </button>
    </div>
  </section>

  <div v-if="error" class="iv-notice iv-notice--error" role="alert">
    <AlertTriangle :size="15" />
    <span>{{ error }}</span>
  </div>

  <div v-if="loading && !report" class="iv-card">
    <div class="iv-empty"><p class="iv-empty-text">Loading A/R aging report…</p></div>
  </div>

  <template v-else-if="report">
    <section class="iv-kpi-grid" aria-label="Collection summary">
      <div class="iv-kpi-card">
        <div class="iv-kpi-top">
          <span class="iv-kpi-label">Total Open A/R</span>
          <Wallet :size="15" class="iv-muted" />
        </div>
        <div class="iv-kpi-value">{{ formatCents(report.totalOpenCents) }}</div>
        <div class="iv-kpi-meta">{{ pluralize(report.openInvoiceCount, 'open invoice') }} · 0–30d: {{ formatCents(bucket0To30) }}</div>
      </div>

      <div class="iv-kpi-card">
        <div class="iv-kpi-top">
          <span class="iv-kpi-label">Total Overdue</span>
          <AlertTriangle :size="15" class="iv-muted" />
        </div>
        <div class="iv-kpi-value" :class="{ 'iv-kpi-value--danger': report.totalOverdueCents > 0 }">
          {{ formatCents(report.totalOverdueCents) }}
        </div>
        <div class="iv-kpi-meta">As of {{ formatShortDate(report.asOf) }}</div>
      </div>

      <div class="iv-kpi-card">
        <div class="iv-kpi-top">
          <span class="iv-kpi-label">Collected (30d)</span>
          <CheckCircle2 :size="15" class="iv-muted" />
        </div>
        <div class="iv-kpi-value iv-kpi-value--success">{{ formatCents(report.collected30dCents ?? 0) }}</div>
        <div class="iv-kpi-meta">90d: {{ formatCents(report.collected90dCents ?? report.totalCollectedCents ?? 0) }}</div>
      </div>

      <div class="iv-kpi-card">
        <div class="iv-kpi-top">
          <span class="iv-kpi-label">Collection Rate</span>
          <TrendingUp :size="15" class="iv-muted" />
        </div>
        <div class="iv-kpi-value">{{ formatBps(report.collectionRateBps ?? 0) }}</div>
        <div class="iv-kpi-meta">
          <Clock :size="12" />
          <span>Avg {{ report.averageDaysToPay ?? 0 }}d to pay</span>
        </div>
      </div>
    </section>

    <section class="iv-charts-grid">
      <div class="iv-card">
        <div class="iv-card-header">
          <h2 class="iv-card-title">A/R Aging Buckets</h2>
          <span class="iv-muted iv-tabular" style="font-size: 12px;">
            0–30d: <strong>{{ formatCents(bucket0To30) }}</strong>
          </span>
        </div>
        <div class="iv-card-body">
          <svg
            class="iv-svg-chart"
            viewBox="0 0 500 212"
            role="img"
            aria-label="A/R Aging Buckets vertical bar chart"
          >
            <line
              v-for="frac in [0, 0.33, 0.66, 1]"
              :key="frac"
              x1="8"
              x2="492"
              :y1="Math.round(agingChartBars.chartBottom - frac * (agingChartBars.chartBottom - agingChartBars.chartTop))"
              :y2="Math.round(agingChartBars.chartBottom - frac * (agingChartBars.chartBottom - agingChartBars.chartTop))"
              class="iv-chart-gridline"
            />
            <g
              v-for="bar in agingChartBars.bars"
              :key="bar.bucket"
              class="iv-chart-bar-group"
              @mouseenter="hoveredBucket = bar.bucket"
              @mouseleave="hoveredBucket = null"
            >
              <rect
                v-if="bar.h > 0"
                :x="bar.x"
                :y="bar.y"
                :width="bar.w"
                :height="bar.h"
                rx="3"
                :fill="bar.color"
                :opacity="hoveredBucket && hoveredBucket !== bar.bucket ? 0.5 : 1"
              >
                <title>{{ bar.label }}: {{ formatCents(bar.amountCents) }} ({{ pluralize(bar.invoiceCount, 'invoice') }})</title>
              </rect>
              <text
                :x="bar.cx"
                :y="bar.h > 0 ? bar.y - 6 : agingChartBars.chartBottom - 6"
                text-anchor="middle"
                class="iv-chart-val"
              >
                {{ compactDollars(bar.amountCents) }}
              </text>
              <text
                :x="bar.cx"
                y="192"
                text-anchor="middle"
                class="iv-chart-label"
              >
                {{ bar.label }}
              </text>
              <text
                :x="bar.cx"
                y="206"
                text-anchor="middle"
                class="iv-chart-sublabel"
              >
                {{ pluralize(bar.invoiceCount, 'inv') }}
              </text>
            </g>
          </svg>

          <div class="iv-aging-stack" role="img" aria-label="Receivables aging stacked bar" style="margin-top: 12px;">
            <div
              v-for="b in report.buckets"
              v-show="b.amountCents > 0"
              :key="b.bucket"
              class="iv-aging-seg"
              :class="`iv-aging-seg--${b.bucket}`"
              :style="{ width: pct(b.amountCents) }"
              :title="`${b.label}: ${formatCents(b.amountCents)} (${pluralize(b.invoiceCount, 'invoice')})`"
            />
          </div>
        </div>
      </div>

      <div class="iv-card">
        <div class="iv-card-header">
          <h2 class="iv-card-title">Cash Collection (6 Months)</h2>
          <div class="iv-chart-legend">
            <span class="iv-legend-item">
              <span class="iv-legend-swatch iv-legend-swatch--invoiced" />
              Invoiced
            </span>
            <span class="iv-legend-item">
              <span class="iv-legend-swatch iv-legend-swatch--collected" />
              Collected
            </span>
          </div>
        </div>
        <div class="iv-card-body">
          <svg
            v-if="collectionChartBars.groups.length > 0"
            class="iv-svg-chart"
            viewBox="0 0 500 212"
            role="img"
            aria-label="6-month cash collection vs invoiced bar chart"
          >
            <line
              v-for="frac in [0, 0.33, 0.66, 1]"
              :key="frac"
              x1="8"
              x2="492"
              :y1="Math.round(collectionChartBars.chartBottom - frac * (collectionChartBars.chartBottom - collectionChartBars.chartTop))"
              :y2="Math.round(collectionChartBars.chartBottom - frac * (collectionChartBars.chartBottom - collectionChartBars.chartTop))"
              class="iv-chart-gridline"
            />
            <g
              v-for="g in collectionChartBars.groups"
              :key="g.month"
              @mouseenter="hoveredMonth = g.month"
              @mouseleave="hoveredMonth = null"
            >
              <rect
                v-if="g.invH > 0"
                :x="g.invX"
                :y="g.invY"
                :width="g.barW"
                :height="g.invH"
                rx="2"
                class="iv-bar-invoiced"
                :opacity="hoveredMonth && hoveredMonth !== g.month ? 0.45 : 1"
              >
                <title>{{ g.label }} Invoiced: {{ formatCents(g.invoicedCents) }}</title>
              </rect>
              <rect
                v-if="g.colH > 0"
                :x="g.colX"
                :y="g.colY"
                :width="g.barW"
                :height="g.colH"
                rx="2"
                class="iv-bar-collected"
                :opacity="hoveredMonth && hoveredMonth !== g.month ? 0.45 : 1"
              >
                <title>{{ g.label }} Collected: {{ formatCents(g.collectedCents) }} ({{ pluralize(g.paymentCount, 'payment') }})</title>
              </rect>
              <text
                :x="g.cx"
                :y="Math.min(g.invH > 0 ? g.invY : collectionChartBars.chartBottom, g.colH > 0 ? g.colY : collectionChartBars.chartBottom) - 6"
                text-anchor="middle"
                class="iv-chart-val"
              >
                {{ compactDollars(Math.max(g.collectedCents, g.invoicedCents)) }}
              </text>
              <text :x="g.cx" y="192" text-anchor="middle" class="iv-chart-label">{{ g.label }}</text>
              <text :x="g.cx" y="206" text-anchor="middle" class="iv-chart-sublabel">{{ compactDollars(g.collectedCents) }}</text>
            </g>
          </svg>
          <div v-else class="iv-empty" style="padding: 36px 12px;">
            <p class="iv-empty-text">No monthly collection data recorded yet.</p>
          </div>

          <div class="iv-collection-strip">
            <span>All-Time Collected: <strong class="iv-tabular">{{ formatCents(report.totalCollectedCents ?? 0) }}</strong></span>
            <span>Rate: <strong class="iv-tabular">{{ formatBps(report.collectionRateBps ?? 0) }}</strong></span>
            <span>Avg DSO: <strong class="iv-tabular">{{ report.averageDaysToPay ?? 0 }}d</strong></span>
          </div>
        </div>
      </div>
    </section>

    <section class="iv-card">
      <div class="iv-card-header">
        <h2 class="iv-card-title">Customer Balances</h2>
        <span class="iv-muted" style="font-size: 12px;">{{ pluralize(report.customers.length, 'customer') }}</span>
      </div>
      <div class="iv-table-wrap">
        <table class="k-table">
          <colgroup>
            <col style="width: 24%" />
            <col style="width: 10%" />
            <col style="width: 10%" />
            <col style="width: 10%" />
            <col style="width: 10%" />
            <col style="width: 10%" />
            <col style="width: 11%" />
            <col style="width: 84px" />
          </colgroup>
          <thead>
            <tr>
              <th>Customer</th>
              <th class="iv-num">Current</th>
              <th class="iv-num">1–30d</th>
              <th class="iv-num">31–60d</th>
              <th class="iv-num">61–90d</th>
              <th class="iv-num">90d+</th>
              <th class="iv-num">Open Balance</th>
              <th class="iv-num">Action</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="report.customers.length === 0">
              <td colspan="8" class="iv-muted" style="text-align: center; padding: 20px;">
                No customer accounts yet. Create one to start invoicing.
              </td>
            </tr>
            <tr v-for="c in report.customers" :key="c.name">
              <td :title="c.billingEmail">
                <span class="iv-customer-cell">
                  <span class="iv-ellipsis">{{ c.displayName }}</span>
                  <span v-if="crmArrForCustomer(c)" class="iv-pill iv-pill--sky">{{ crmArrForCustomer(c) }} ARR</span>
                </span>
              </td>
              <td class="iv-num">{{ formatCents(c.currentCents, c.currency) }}</td>
              <td class="iv-num">{{ formatCents(c.bucket1To30Cents, c.currency) }}</td>
              <td class="iv-num">{{ formatCents(c.bucket31To60Cents, c.currency) }}</td>
              <td class="iv-num">{{ formatCents(c.bucket61To90Cents, c.currency) }}</td>
              <td class="iv-num">{{ formatCents(c.bucket90PlusCents, c.currency) }}</td>
              <td class="iv-num iv-strong">{{ formatCents(c.openBalanceCents, c.currency) }}</td>
              <td class="iv-actions-cell">
                <button
                  class="k-btn k-btn--ghost iv-btn-sm"
                  type="button"
                  @click="openEditCustomer(c.name)"
                >
                  <Pencil :size="12" />
                  Edit
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <section class="iv-card">
      <div class="iv-card-header">
        <h2 class="iv-card-title">Open Receivables</h2>
        <span class="iv-muted" style="font-size: 12px;">{{ pluralize(report.invoices.length, 'open invoice') }}</span>
      </div>
      <div class="iv-table-wrap">
        <table class="k-table">
          <colgroup>
            <col style="width: 16%" />
            <col style="width: 24%" />
            <col style="width: 12%" />
            <col style="width: 12%" />
            <col style="width: 12%" />
            <col style="width: 12%" />
            <col style="width: 84px" />
          </colgroup>
          <thead>
            <tr>
              <th>Invoice</th>
              <th>Customer</th>
              <th>Due Date</th>
              <th>Bucket</th>
              <th class="iv-num">Days Past</th>
              <th class="iv-num">Balance Due</th>
              <th class="iv-num">Action</th>
            </tr>
          </thead>
          <tbody>
            <tr v-if="report.invoices.length === 0">
              <td colspan="7" class="iv-muted" style="text-align: center; padding: 20px;">
                All invoices are current or settled.
              </td>
            </tr>
            <tr v-for="inv in report.invoices" :key="inv.name">
              <td>
                <a
                  class="iv-link"
                  :href="href(routePath({ page: 'detail', name: inv.name }))"
                  @click="go(routePath({ page: 'detail', name: inv.name }), $event)"
                >
                  {{ inv.invoiceNumber || inv.name }}
                </a>
              </td>
              <td class="iv-ellipsis">{{ inv.customerName }}</td>
              <td class="iv-muted iv-tabular">{{ formatShortDate(inv.dueAt) }}</td>
              <td>
                <span :class="inv.daysPastDue > 0 ? 'iv-pill iv-pill--danger' : 'iv-pill iv-pill--success'">
                  {{ BUCKET_LABELS[inv.bucket] }}
                </span>
              </td>
              <td class="iv-num">{{ inv.daysPastDue }}</td>
              <td class="iv-num iv-strong">{{ formatCents(inv.balanceDueCents, inv.currency) }}</td>
              <td class="iv-actions-cell">
                <a
                  class="k-btn k-btn--ghost iv-btn-sm"
                  :href="href(routePath({ page: 'detail', name: inv.name }))"
                  @click="go(routePath({ page: 'detail', name: inv.name }), $event)"
                >
                  Open
                </a>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>
  </template>

  <ModalDialog
    :open="custOpen"
    :title="editingCustomer ? 'Edit Customer Account' : 'New Customer Account'"
    description="Manage billing contact details and default net payment terms."
    panel-class="iv-modal-panel"
    :busy="custBusy"
    @close="custOpen = false"
  >
    <div v-if="custError" class="iv-notice iv-notice--error iv-mb-12" role="alert">
      <AlertTriangle :size="14" />
      <span>{{ custError }}</span>
    </div>
    <form @submit.prevent="submitCustomer">
      <div class="iv-form-grid">
        <label class="iv-field iv-field--full">
          <span class="iv-field-label">Display Name</span>
          <input v-model="cDisplayName" class="k-input" type="text" placeholder="Northwind Industrial Supply" required />
        </label>
        <label class="iv-field">
          <span class="iv-field-label">Billing Email</span>
          <input v-model="cEmail" class="k-input" type="email" placeholder="ap@company.example" />
        </label>
        <label class="iv-field">
          <span class="iv-field-label">Tax ID / EIN / VAT</span>
          <input v-model="cTaxId" class="k-input" type="text" placeholder="EIN 91-4820193" />
        </label>
        <label class="iv-field">
          <span class="iv-field-label">Payment Terms (days)</span>
          <input v-model="cTerms" class="k-input" type="number" min="0" max="365" required />
        </label>
        <div class="iv-field">
          <span class="iv-field-label">Currency</span>
          <FormSelect v-model="cCurrency" :options="currencyOptions" />
        </div>
        <label class="iv-field iv-field--full">
          <span class="iv-field-label">Billing Address</span>
          <textarea v-model="cAddress" class="k-input" rows="2" placeholder="Street, suite, city, state, postal code" />
        </label>
        <label class="iv-field iv-field--full">
          <span class="iv-field-label">Notes</span>
          <textarea v-model="cNotes" class="k-input" rows="2" placeholder="Internal billing notes…" />
        </label>
      </div>
      <div class="iv-modal-actions">
        <button class="k-btn k-btn--ghost" type="button" :disabled="custBusy" @click="custOpen = false">Cancel</button>
        <button class="k-btn k-btn--primary" type="submit" :disabled="custBusy">
          {{ custBusy ? 'Saving…' : editingCustomer ? 'Save Changes' : 'Create Customer' }}
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
