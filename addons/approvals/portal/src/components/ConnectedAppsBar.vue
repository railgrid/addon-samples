<script setup lang="ts">
import { Bot, FileSignature, FileText, GitPullRequest, Receipt, ShieldAlert, Workflow } from 'lucide-vue-next'
import { computed } from 'vue'
import { pluralize, type IntegrationsResponse } from '../addon'
import type { CompanionDirectory } from '../lib/railgridIntegrations'

const props = defineProps<{
  platform: IntegrationsResponse | null
  companions: CompanionDirectory | null
  loading?: boolean
}>()

interface Pill {
  key: string
  label: string
  detail: string
  available: boolean
  reason?: string
  icon: unknown
}

const pills = computed<Pill[]>(() => {
  const p = props.platform
  const c = props.companions

  return [
    {
      key: 'worksuite',
      label: 'Worksuite',
      detail: p?.worksuite.available
        ? pluralize(p.worksuite.documentCount, 'doc')
        : 'Offline',
      available: !!p?.worksuite.available,
      reason: p?.worksuite.reason,
      icon: FileText,
    },
    {
      key: 'factory',
      label: 'Factory',
      detail: p?.factory.available
        ? pluralize(p.factory.pipelineCount, 'pipe')
        : 'Offline',
      available: !!p?.factory.available,
      reason: p?.factory.reason,
      icon: Workflow,
    },
    {
      key: 'code',
      label: 'Code',
      detail: p?.code.available
        ? `${pluralize(p.code.repoCount, 'repo')} · ${pluralize(p.code.prCount, 'PR')}`
        : 'Offline',
      available: !!p?.code.available,
      reason: p?.code.reason,
      icon: GitPullRequest,
    },
    {
      key: 'agents',
      label: 'Agents',
      detail: p?.agents.available
        ? pluralize(p.agents.agentCount, 'agent')
        : 'Offline',
      available: !!p?.agents.available,
      reason: p?.agents.reason,
      icon: Bot,
    },
    {
      key: 'expenses',
      label: 'Expenses',
      detail: c?.expenses.available
        ? pluralize(c.expenses.items.length, 'report')
        : 'Absent',
      available: !!c?.expenses.available,
      reason: c?.expenses.reason,
      icon: Receipt,
    },
    {
      key: 'contracts',
      label: 'Contracts',
      detail: c?.contracts.available
        ? pluralize(c.contracts.items.length, 'deal')
        : 'Absent',
      available: !!c?.contracts.available,
      reason: c?.contracts.reason,
      icon: FileSignature,
    },
    {
      key: 'vendors',
      label: 'Vendors',
      detail: c?.vendors.available
        ? pluralize(c.vendors.items.length, 'vendor')
        : 'Absent',
      available: !!c?.vendors.available,
      reason: c?.vendors.reason,
      icon: ShieldAlert,
    },
  ]
})

const connectedCount = computed(() => pills.value.filter(x => x.available).length)
</script>

<template>
  <section class="ap-apps-bar" aria-label="Connected Railgrid apps">
    <div class="ap-apps-bar__head">
      <span class="k-eyebrow">Connected Apps</span>
      <span class="ap-apps-bar__count">{{ connectedCount }}/{{ pills.length }} active</span>
    </div>
    <div class="ap-apps-bar__list">
      <span
        v-for="pill in pills"
        :key="pill.key"
        class="ap-app-pill"
        :class="pill.available ? 'ap-app-pill--on' : 'ap-app-pill--off'"
        :title="pill.available ? `${pill.label}: ${pill.detail}` : `${pill.label}: ${pill.reason || 'not bound in this workspace'}`"
      >
        <span class="ap-app-pill__dot" aria-hidden="true" />
        <component :is="pill.icon" :size="12" aria-hidden="true" />
        <span class="ap-app-pill__name">{{ pill.label }}</span>
        <span class="ap-app-pill__detail">{{ loading ? '…' : pill.detail }}</span>
      </span>
    </div>
  </section>
</template>
