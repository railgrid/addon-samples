<script setup lang="ts">
import { Bot, Code2, FileCheck2, FileText, Receipt, Sparkles } from 'lucide-vue-next'
import { computed } from 'vue'
import { pluralize, type IntegrationsResponse } from '../addon'
import type { CompanionIntegrations } from '../lib/railgridIntegrations'

const props = withDefaults(
  defineProps<{
    integrations: IntegrationsResponse | null
    companions: CompanionIntegrations
    loading?: boolean
    showCopilot?: boolean
  }>(),
  {
    loading: false,
    showCopilot: true,
  },
)

const emit = defineEmits<{
  'open-copilot': []
}>()

interface AppPill {
  key: string
  label: string
  available: boolean
  detail: string
  tooltip: string
  tone: 'sky' | 'accent' | 'success'
}

const pills = computed<AppPill[]>(() => {
  const map = props.integrations?.integrations ?? {}
  const ws = map.worksuite
  const code = map.code
  const agents = map.agents
  const contracts = props.companions.contracts
  const expenses = props.companions.expenses

  return [
    {
      key: 'worksuite',
      label: 'Worksuite',
      available: Boolean(ws?.available),
      detail: ws?.available ? pluralize(ws.count, 'doc') : 'Not connected',
      tooltip: ws?.available ? `Worksuite connected (${pluralize(ws.count, 'document')})` : ws?.reason || 'Optional Worksuite integration not bound',
      tone: 'sky',
    },
    {
      key: 'code',
      label: 'Code',
      available: Boolean(code?.available),
      detail: code?.available
        ? `${pluralize(code.count, 'repo')}${code.secondaryCount ? ` · ${pluralize(code.secondaryCount, 'PR')}` : ''}`
        : 'Not connected',
      tooltip: code?.available ? `Code connected (${pluralize(code.count, 'repository', 'repositories')})` : code?.reason || 'Optional Code integration not bound',
      tone: 'accent',
    },
    {
      key: 'agents',
      label: 'Agents',
      available: Boolean(agents?.available),
      detail: agents?.available ? pluralize(agents.count, 'agent') : 'Not connected',
      tooltip: agents?.available ? `Agents connected (${pluralize(agents.count, 'agent')})` : agents?.reason || 'Optional Agents integration not bound',
      tone: 'accent',
    },
    {
      key: 'contracts',
      label: 'Contracts',
      available: contracts.available,
      detail: contracts.available ? pluralize(contracts.items.length, 'agr', 'agrs') : 'Not connected',
      tooltip: contracts.available ? `Companion Contracts add-on (${pluralize(contracts.items.length, 'agreement')})` : contracts.reason || 'Contracts add-on not bound',
      tone: 'success',
    },
    {
      key: 'expenses',
      label: 'Expenses',
      available: expenses.available,
      detail: expenses.available ? pluralize(expenses.items.length, 'report') : 'Not connected',
      tooltip: expenses.available ? `Companion Expenses add-on (${pluralize(expenses.items.length, 'report')})` : expenses.reason || 'Expenses add-on not bound',
      tone: 'sky',
    },
  ]
})

const connectedCount = computed(() => pills.value.filter(p => p.available).length)
</script>

<template>
  <div class="vn-apps-bar" role="region" aria-label="Connected Railgrid apps">
    <div class="vn-apps-pills">
      <span class="vn-apps-label">
        Connected
        <span class="vn-apps-count">{{ connectedCount }}/{{ pills.length }}</span>
      </span>
      <span
        v-for="pill in pills"
        :key="pill.key"
        class="vn-app-pill"
        :class="pill.available ? `is-connected is-${pill.tone}` : 'is-absent'"
        :title="pill.tooltip"
      >
        <FileText v-if="pill.key === 'worksuite'" :size="12" aria-hidden="true" />
        <Code2 v-else-if="pill.key === 'code'" :size="12" aria-hidden="true" />
        <Bot v-else-if="pill.key === 'agents'" :size="12" aria-hidden="true" />
        <FileCheck2 v-else-if="pill.key === 'contracts'" :size="12" aria-hidden="true" />
        <Receipt v-else :size="12" aria-hidden="true" />
        <strong class="vn-app-pill-name">{{ pill.label }}</strong>
        <span class="vn-app-pill-detail">{{ loading && !integrations ? 'Checking…' : pill.detail }}</span>
      </span>
    </div>

    <button
      v-if="showCopilot !== false"
      type="button"
      class="k-btn k-btn--ghost k-btn--sm vn-btn-inline vn-copilot-trigger"
      @click="emit('open-copilot')"
    >
      <Sparkles :size="13" aria-hidden="true" />
      <span>TPRM Copilot</span>
    </button>
  </div>
</template>
