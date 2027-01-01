<script setup lang="ts">
import { Bot, Building2, CheckCircle2, FileText, FlaskConical, GitPullRequest, Kanban, Workflow } from 'lucide-vue-next'
import { computed } from 'vue'
import type { IntegrationsResponse } from '../addon'
import type { CompanionIntegrations } from '../lib/railgridIntegrations'

const props = defineProps<{
  integrations: IntegrationsResponse | null
  companions: CompanionIntegrations
}>()

interface AppPill {
  id: string
  label: string
  available: boolean
  detail: string
  icon: unknown
}

function plural(n: number, singular: string, pluralForm = `${singular}s`): string {
  return `${n} ${n === 1 ? singular : pluralForm}`
}

const pills = computed<AppPill[]>(() => {
  const map = props.integrations?.integrations ?? {}
  const ws = map.worksuite
  const fa = map.factory
  const pl = map.planner
  const cd = map.code
  const ag = map.agents
  return [
    {
      id: 'crm',
      label: 'CRM',
      available: props.companions.crm.available,
      detail: props.companions.crm.available ? plural(props.companions.crm.accounts.length, 'acct') : 'unbound',
      icon: Building2,
    },
    {
      id: 'experiments',
      label: 'Experiments',
      available: props.companions.experiments.available,
      detail: props.companions.experiments.available ? plural(props.companions.experiments.items.length, 'test') : 'unbound',
      icon: FlaskConical,
    },
    {
      id: 'worksuite',
      label: 'Worksuite',
      available: !!ws?.available,
      detail: ws?.available ? plural(ws.count, 'doc') : 'unbound',
      icon: FileText,
    },
    {
      id: 'factory',
      label: 'Factory',
      available: !!fa?.available,
      detail: fa?.available ? plural(fa.count, 'pipe') : 'unbound',
      icon: Workflow,
    },
    {
      id: 'planner',
      label: 'Planner',
      available: !!pl?.available,
      detail: pl?.available ? plural(pl.secondaryCount ?? pl.count, 'issue') : 'unbound',
      icon: Kanban,
    },
    {
      id: 'code',
      label: 'Code',
      available: !!cd?.available,
      detail: cd?.available ? plural(cd.secondaryCount ?? cd.count, 'PR') : 'unbound',
      icon: GitPullRequest,
    },
    {
      id: 'agents',
      label: 'Agents',
      available: !!ag?.available,
      detail: ag?.available ? plural(ag.count, 'agent') : 'unbound',
      icon: Bot,
    },
  ]
})

const connectedCount = computed(() => pills.value.filter(p => p.available).length)
</script>

<template>
  <section class="fb-apps-bar" aria-label="Connected Railgrid apps">
    <div class="fb-apps-label">
      <CheckCircle2 v-if="connectedCount > 0" :size="13" class="fb-icon-success" aria-hidden="true" />
      <span>Connected Apps</span>
      <span class="fb-tabular fb-apps-count">{{ connectedCount }}/{{ pills.length }}</span>
    </div>
    <div class="fb-apps-list">
      <span
        v-for="pill in pills"
        :key="pill.id"
        class="fb-app-pill"
        :class="pill.available ? 'fb-app-pill--on' : 'fb-app-pill--off'"
        :title="pill.available ? `${pill.label} connected (${pill.detail})` : `${pill.label} not bound in this workspace`"
      >
        <span class="fb-app-dot" :class="pill.available ? 'fb-app-dot--on' : ''" aria-hidden="true" />
        <component :is="pill.icon" :size="12" aria-hidden="true" />
        <span class="fb-app-name">{{ pill.label }}</span>
        <span class="fb-app-detail fb-tabular">{{ pill.detail }}</span>
      </span>
    </div>
  </section>
</template>
