<script setup lang="ts">
import {
  Activity,
  Bot,
  Boxes,
  FileText,
  GitBranch,
  Layers,
  Workflow,
} from 'lucide-vue-next'
import { computed } from 'vue'
import { pluralize, type IntegrationsResponse } from '../addon'
import type { StatuspageDirectory } from '../lib/railgridIntegrations'

const props = defineProps<{
  integrations: IntegrationsResponse | null
  statuspage?: StatuspageDirectory | null
  loading?: boolean
}>()

interface AppPill {
  id: string
  label: string
  connected: boolean
  metric: string
  detail: string
  kind: 'edges' | 'infra' | 'code' | 'worksuite' | 'factory' | 'agents' | 'statuspage'
}

const pills = computed<AppPill[]>(() => {
  const i = props.integrations
  const sp = props.statuspage
  const activeIncidents = sp?.available
    ? sp.incidents.filter(inc => inc.status.toLowerCase() !== 'resolved').length
    : 0

  return [
    {
      id: 'edges',
      label: 'Edges',
      kind: 'edges',
      connected: Boolean(i?.edges.available),
      metric: i?.edges.available ? `${i.edges.connectedCount}/${i.edges.totalCount}` : 'Off',
      detail: i?.edges.available
        ? `${i.edges.kubernetesCount} K8s · ${i.edges.linuxCount} Linux · ${i.edges.macosCount} macOS · ${i.edges.windowsCount} Win`
        : i?.edges.reason || 'edges.railgrid.ai not bound',
    },
    {
      id: 'infra',
      label: 'Infra',
      kind: 'infra',
      connected: Boolean(i?.infrastructure.available),
      metric: i?.infrastructure.available ? `${i.infrastructure.readyCount}/${i.infrastructure.instanceCount}` : 'Off',
      detail: i?.infrastructure.available
        ? `${i.infrastructure.instanceCount} instances · ${i.infrastructure.templateCount} templates`
        : i?.infrastructure.reason || 'infrastructure.railgrid.ai not bound',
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
      id: 'worksuite',
      label: 'Worksuite',
      kind: 'worksuite',
      connected: Boolean(i?.worksuite.available),
      metric: i?.worksuite.available ? pluralize(i.worksuite.documentCount, 'doc') : 'Off',
      detail: i?.worksuite.available
        ? `${i.worksuite.documentCount} docs across ${Math.max(1, i.worksuite.libraryCount)} library`
        : i?.worksuite.reason || 'worksuite.railgrid.ai not bound',
    },
    {
      id: 'factory',
      label: 'Factory',
      kind: 'factory',
      connected: Boolean(i?.factory.available),
      metric: i?.factory.available ? pluralize(i.factory.pipelineCount, 'pipe') : 'Off',
      detail: i?.factory.available
        ? `${i.factory.pipelineCount} pipelines · ${i.factory.workItemCount} work items (Draft-safe)`
        : i?.factory.reason || 'factory.providers.railgrid.ai not bound',
    },
    {
      id: 'agents',
      label: 'Agents',
      kind: 'agents',
      connected: Boolean(i?.agents.available),
      metric: i?.agents.available ? `${i.agents.agentCount}` : 'Off',
      detail: i?.agents.available
        ? `${i.agents.agentCount} agents · ${i.agents.runCount} runs`
        : i?.agents.reason || 'agents.ai.railgrid.ai not bound',
    },
    ...(sp
      ? [
          {
            id: 'statuspage',
            label: 'Statuspage',
            kind: 'statuspage' as const,
            connected: sp.available,
            metric: sp.available ? (activeIncidents > 0 ? `${activeIncidents} active` : 'OK') : 'Off',
            detail: sp.available
              ? `${activeIncidents} active incidents · ${sp.components.length} components`
              : sp.reason || 'statuspage.samples.railgrid.ai not bound',
          },
        ]
      : []),
  ]
})

const connectedCount = computed(() => pills.value.filter(p => p.connected).length)
</script>

<template>
  <section class="rb-apps-bar" aria-label="Connected Railgrid Platform Apps">
    <div class="rb-apps-bar__label">
      <span>Platform Apps</span>
      <span class="rb-apps-bar__count">{{ connectedCount }}/{{ pills.length }}</span>
    </div>
    <div class="rb-apps-bar__pills">
      <div
        v-for="pill in pills"
        :key="pill.id"
        class="rb-app-pill"
        :class="{
          'is-connected': pill.connected,
          'is-alert': pill.kind === 'statuspage' && pill.connected && pill.metric.includes('active'),
        }"
        :title="pill.detail"
      >
        <span class="rb-app-pill__dot" aria-hidden="true" />
        <Boxes v-if="pill.kind === 'edges'" :size="12" aria-hidden="true" />
        <Layers v-else-if="pill.kind === 'infra'" :size="12" aria-hidden="true" />
        <GitBranch v-else-if="pill.kind === 'code'" :size="12" aria-hidden="true" />
        <FileText v-else-if="pill.kind === 'worksuite'" :size="12" aria-hidden="true" />
        <Workflow v-else-if="pill.kind === 'factory'" :size="12" aria-hidden="true" />
        <Bot v-else-if="pill.kind === 'agents'" :size="12" aria-hidden="true" />
        <Activity v-else :size="12" aria-hidden="true" />
        <span class="rb-app-pill__name">{{ pill.label }}</span>
        <span class="rb-app-pill__metric">{{ loading && !integrations ? '…' : pill.metric }}</span>
      </div>
    </div>
  </section>
</template>
