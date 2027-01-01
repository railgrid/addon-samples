<script setup lang="ts">
import { BookOpen, Bot, FileText, GitPullRequest, Server, ShieldAlert, Radio } from 'lucide-vue-next'
import { computed } from 'vue'
import type { IntegrationsResponse } from '../addon'
import type { RunbooksDirectory, StatuspageDirectory } from '../lib/railgridIntegrations'

const props = defineProps<{
  integrations: IntegrationsResponse | null
  statuspage: StatuspageDirectory | null
  runbooks: RunbooksDirectory | null
  loading?: boolean
}>()

interface AppPill {
  key: string
  label: string
  meta: string
  tone: 'ok' | 'warn' | 'muted'
  title: string
  icon: unknown
}

const pills = computed<AppPill[]>(() => {
  const i = props.integrations
  const edgeNodes = i ? i.edges.clusterCount + i.edges.serverCount : 0
  return [
    {
      key: 'edges',
      label: 'Edges',
      meta: i?.edges.available ? `${i.edges.connectedCount}/${edgeNodes}` : 'Off',
      tone: i?.edges.available ? (i.edges.disconnectedCount > 0 ? 'warn' : 'ok') : 'muted',
      title: i?.edges.available
        ? `${i.edges.clusterCount} clusters, ${i.edges.serverCount} servers (${i.edges.connectedCount} connected)`
        : i?.edges.reason || 'Edges not connected',
      icon: Radio,
    },
    {
      key: 'infrastructure',
      label: 'Infra',
      meta: i?.infrastructure.available ? `${i.infrastructure.readyCount}/${i.infrastructure.instanceCount}` : 'Off',
      tone: i?.infrastructure.available ? (i.infrastructure.failedCount > 0 ? 'warn' : 'ok') : 'muted',
      title: i?.infrastructure.available
        ? `${i.infrastructure.readyCount} ready, ${i.infrastructure.failedCount} failed`
        : i?.infrastructure.reason || 'Infrastructure not connected',
      icon: Server,
    },
    {
      key: 'worksuite',
      label: 'Worksuite',
      meta: i?.worksuite.available
        ? `${i.worksuite.documentCount} ${i.worksuite.documentCount === 1 ? 'doc' : 'docs'}`
        : 'Off',
      tone: i?.worksuite.available ? 'ok' : 'muted',
      title: i?.worksuite.available
        ? `${i.worksuite.libraryCount} ${i.worksuite.libraryCount === 1 ? 'library' : 'libraries'}, ${i.worksuite.documentCount} ${i.worksuite.documentCount === 1 ? 'document' : 'documents'}`
        : i?.worksuite.reason || 'Worksuite not connected (session fallback available)',
      icon: FileText,
    },
    {
      key: 'factory',
      label: 'Factory',
      meta: i?.factory.available
        ? `${i.factory.pipelineCount} ${i.factory.pipelineCount === 1 ? 'pipe' : 'pipes'}`
        : 'Off',
      tone: i?.factory.available ? 'ok' : 'muted',
      title: i?.factory.available
        ? `${i.factory.pipelineCount} ${i.factory.pipelineCount === 1 ? 'pipeline' : 'pipelines'}, ${i.factory.workItemCount} work items (Draft-only remediation)`
        : i?.factory.reason || 'Factory not connected',
      icon: GitPullRequest,
    },
    {
      key: 'agents',
      label: 'Agents',
      meta: i?.agents.available ? `${i.agents.agentCount}` : 'Off',
      tone: i?.agents.available ? 'ok' : 'muted',
      title: i?.agents.available
        ? `${i.agents.agentCount} agents, ${i.agents.runCount} runs`
        : i?.agents.reason || 'Agents not connected',
      icon: Bot,
    },
    {
      key: 'statuspage',
      label: 'Statuspage',
      meta: props.statuspage?.available ? `${props.statuspage.activeCount} active` : 'Off',
      tone: props.statuspage?.available ? (props.statuspage.activeCount > 0 ? 'warn' : 'ok') : 'muted',
      title: props.statuspage?.available
        ? `${props.statuspage.incidents.length} incidents (${props.statuspage.activeCount} active)`
        : props.statuspage?.reason || 'Statuspage companion not bound',
      icon: ShieldAlert,
    },
    {
      key: 'runbooks',
      label: 'Runbooks',
      meta: props.runbooks?.available ? `${props.runbooks.runbooks.length}` : 'Off',
      tone: props.runbooks?.available ? 'ok' : 'muted',
      title: props.runbooks?.available
        ? `${props.runbooks.runbooks.length} runbooks available for remediation`
        : props.runbooks?.reason || 'Runbooks companion not bound',
      icon: BookOpen,
    },
  ]
})

const connectedCount = computed(() => pills.value.filter(p => p.tone !== 'muted').length)
</script>

<template>
  <div class="up-apps-bar" role="region" aria-label="Connected Railgrid apps">
    <span class="up-apps-bar__label">
      <strong>Connected Apps</strong>
      <span class="up-num"> · {{ loading && !integrations ? 'Checking…' : `${connectedCount}/7 active` }}</span>
    </span>
    <div class="up-apps-bar__pills">
      <span
        v-for="pill in pills"
        :key="pill.key"
        class="up-app-pill"
        :class="`up-app-pill--${pill.tone}`"
        :title="pill.title"
      >
        <component :is="pill.icon" :size="12" aria-hidden="true" />
        <span class="up-app-pill__name">{{ pill.label }}</span>
        <span class="up-app-pill__meta">{{ pill.meta }}</span>
      </span>
    </div>
  </div>
</template>
