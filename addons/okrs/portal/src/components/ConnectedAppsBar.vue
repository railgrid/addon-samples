<script setup lang="ts">
import {
  Bot,
  CircleCheck,
  CircleDashed,
  FileText,
  FlaskConical,
  GitPullRequest,
  Kanban,
  LifeBuoy,
  TrendingUp,
} from 'lucide-vue-next'
import { computed } from 'vue'
import type { IntegrationsResponse } from '../addon'
import type { CompanionSignals } from '../lib/railgridIntegrations'

const props = defineProps<{
  integrations: IntegrationsResponse | null
  signals: CompanionSignals | null
}>()

const apps = computed(() => [
  {
    id: 'worksuite',
    label: 'Worksuite',
    icon: FileText,
    available: !!props.integrations?.worksuite.available,
    detail: props.integrations?.worksuite.available
      ? `${props.integrations.worksuite.count} docs`
      : (props.integrations?.worksuite.reason || 'Not bound'),
  },
  {
    id: 'planner',
    label: 'Planner',
    icon: Kanban,
    available: !!props.integrations?.planner.available,
    detail: props.integrations?.planner.available
      ? `${props.integrations.planner.extra?.issues ?? 0} issues`
      : (props.integrations?.planner.reason || 'Not bound'),
  },
  {
    id: 'code',
    label: 'Code',
    icon: GitPullRequest,
    available: !!props.integrations?.code.available,
    detail: props.integrations?.code.available
      ? `${props.integrations.code.extra?.openPullRequests ?? 0} open PRs`
      : (props.integrations?.code.reason || 'Not bound'),
  },
  {
    id: 'agents',
    label: 'Agents',
    icon: Bot,
    available: !!props.integrations?.agents.available,
    detail: props.integrations?.agents.available
      ? `${props.integrations.agents.count} active`
      : (props.integrations?.agents.reason || 'Not bound'),
  },
  {
    id: 'crm',
    label: 'CRM',
    icon: TrendingUp,
    available: !!props.signals?.crm.available,
    detail: props.signals?.crm.available ? 'Revenue live' : 'Optional',
  },
  {
    id: 'experiments',
    label: 'Experiments',
    icon: FlaskConical,
    available: !!props.signals?.experiments.available,
    detail: props.signals?.experiments.available ? 'Lifts live' : 'Optional',
  },
  {
    id: 'helpdesk',
    label: 'Helpdesk',
    icon: LifeBuoy,
    available: !!props.signals?.helpdesk.available,
    detail: props.signals?.helpdesk.available ? 'SLA/CSAT live' : 'Optional',
  },
])

const connectedCount = computed(() => apps.value.filter(a => a.available).length)
</script>

<template>
  <div class="ok-apps-bar" aria-label="Connected Railgrid apps">
    <div class="ok-apps-bar__label">
      <span class="ok-apps-bar__title">Connected Apps</span>
      <span class="ok-badge ok-badge--sky ok-tabular">{{ connectedCount }}/{{ apps.length }}</span>
    </div>
    <div class="ok-apps-bar__list">
      <span
        v-for="app in apps"
        :key="app.id"
        :class="['ok-app-chip', app.available ? 'ok-app-chip--live' : 'ok-app-chip--off']"
        :title="`${app.label}: ${app.detail}`"
      >
        <CircleCheck v-if="app.available" :size="12" class="ok-app-chip__dot" aria-hidden="true" />
        <CircleDashed v-else :size="12" class="ok-app-chip__dot" aria-hidden="true" />
        <component :is="app.icon" :size="12" aria-hidden="true" />
        <span>{{ app.label }}</span>
      </span>
    </div>
  </div>
</template>
