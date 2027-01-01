<script setup lang="ts">
import { Bot, Building2, FileText, GitBranch, Receipt } from 'lucide-vue-next'
import { computed } from 'vue'
import { formatCompactCurrency, pluralize, type IntegrationsResponse } from '../addon'
import type { CRMDirectory, InvoicingDirectory } from '../lib/railgridIntegrations'

const props = defineProps<{
  integrations: IntegrationsResponse | null
  crm?: CRMDirectory | null
  invoicing?: InvoicingDirectory | null
  loading?: boolean
}>()

interface AppPill {
  id: string
  label: string
  kind: 'worksuite' | 'code' | 'agents' | 'crm' | 'invoicing'
  connected: boolean
  alert?: boolean
  metric: string
  detail: string
}

const pills = computed<AppPill[]>(() => {
  const i = props.integrations
  const c = props.crm
  const inv = props.invoicing

  const totalCRM = c?.available ? c.accounts.reduce((sum, a) => sum + a.arrCents, 0) : 0
  const overdueInvoices = inv?.available ? inv.invoices.filter(x => x.overdue && x.balanceDueCents > 0).length : 0

  return [
    {
      id: 'worksuite',
      label: 'Worksuite',
      kind: 'worksuite',
      connected: Boolean(i?.worksuite.available),
      metric: i?.worksuite.available ? pluralize(i.worksuite.documentCount, 'doc') : 'Off',
      detail: i?.worksuite.available
        ? `${i.worksuite.documentCount} documents across ${Math.max(1, i.worksuite.libraryCount)} library`
        : i?.worksuite.reason || 'worksuite.railgrid.ai not bound',
    },
    {
      id: 'code',
      label: 'Code',
      kind: 'code',
      connected: Boolean(i?.code.available),
      metric: i?.code.available ? pluralize(i.code.repositoryCount, 'repo') : 'Off',
      detail: i?.code.available
        ? `${i.code.repositoryCount} repositories · ${i.code.pullRequestCount} PRs`
        : i?.code.reason || 'code.railgrid.ai not bound',
    },
    {
      id: 'agents',
      label: 'Agents',
      kind: 'agents',
      connected: Boolean(i?.agents.available),
      metric: i?.agents.available ? pluralize(i.agents.agentCount, 'agent') : 'Off',
      detail: i?.agents.available
        ? `${i.agents.agentCount} agents · ${i.agents.runCount} runs`
        : i?.agents.reason || 'agents.ai.railgrid.ai not bound',
    },
    {
      id: 'crm',
      label: 'CRM',
      kind: 'crm',
      connected: Boolean(c?.available),
      metric: c?.available ? `${pluralize(c.accounts.length, 'acct')} · ${formatCompactCurrency(totalCRM, 'USD')}` : 'Off',
      detail: c?.available
        ? `${c.accounts.length} CRM accounts (${formatCompactCurrency(totalCRM, 'USD')} ARR) · ${c.deals.length} deals`
        : c?.reason || 'crm.samples.railgrid.ai not bound',
    },
    {
      id: 'invoicing',
      label: 'Invoicing',
      kind: 'invoicing',
      connected: Boolean(inv?.available),
      alert: Boolean(inv?.available && overdueInvoices > 0),
      metric: inv?.available
        ? overdueInvoices > 0
          ? `${overdueInvoices} overdue`
          : pluralize(inv.invoices.length, 'inv', 'invs')
        : 'Off',
      detail: inv?.available
        ? `${inv.customers.length} customers · ${inv.invoices.length} invoices · ${overdueInvoices} overdue`
        : inv?.reason || 'invoicing.samples.railgrid.ai not bound',
    },
  ]
})

const connectedCount = computed(() => pills.value.filter(p => p.connected).length)
</script>

<template>
  <section class="ct-apps-bar" aria-label="Connected Railgrid Apps">
    <div class="ct-apps-bar__label">
      <span>Connected Apps</span>
      <span class="ct-apps-bar__count ct-tabular">{{ connectedCount }}/{{ pills.length }}</span>
    </div>
    <div class="ct-apps-bar__pills">
      <div
        v-for="pill in pills"
        :key="pill.id"
        class="ct-app-pill"
        :class="{
          'is-connected': pill.connected,
          'is-alert': pill.alert,
        }"
        :title="pill.detail"
      >
        <span class="ct-app-pill__dot" aria-hidden="true" />
        <FileText v-if="pill.kind === 'worksuite'" :size="12" aria-hidden="true" />
        <GitBranch v-else-if="pill.kind === 'code'" :size="12" aria-hidden="true" />
        <Bot v-else-if="pill.kind === 'agents'" :size="12" aria-hidden="true" />
        <Building2 v-else-if="pill.kind === 'crm'" :size="12" aria-hidden="true" />
        <Receipt v-else :size="12" aria-hidden="true" />
        <span class="ct-app-pill__name">{{ pill.label }}</span>
        <span class="ct-app-pill__metric ct-tabular">{{ loading && !integrations ? '…' : pill.metric }}</span>
      </div>
    </div>
  </section>
</template>
