<script setup lang="ts">
import {
  BookOpen,
  Bot,
  Cpu,
  Headphones,
  Server,
  TerminalSquare,
  Wrench,
} from 'lucide-vue-next'
import { computed } from 'vue'
import type { IntegrationsResponse } from '../addon'
import type { HelpdeskDirectory, RunbooksDirectory } from '../lib/railgridIntegrations'

const props = defineProps<{
  integrations: IntegrationsResponse | null
  helpdesk: HelpdeskDirectory | null
  runbooks: RunbooksDirectory | null
}>()

interface AppPill {
  id: string
  label: string
  icon: unknown
  available: boolean
  detail: string
  tone: 'ok' | 'warn' | 'muted'
}

const plural = (n: number, singular: string, pluralForm = `${singular}s`): string =>
  `${n} ${n === 1 ? singular : pluralForm}`

const pills = computed<AppPill[]>(() => {
  const i = props.integrations
  const hd = props.helpdesk
  const rb = props.runbooks

  const edges = i?.edges
  const infra = i?.infrastructure
  const ws = i?.worksuite
  const fac = i?.factory
  const ag = i?.agents

  const edgeTotal = (edges?.clusterCount ?? 0) + (edges?.serverCount ?? 0)
  const edgeDisconnected = edges?.disconnectedCount ?? 0

  return [
    {
      id: 'edges',
      label: 'Edges',
      icon: Server,
      available: Boolean(edges?.available),
      detail: edges?.available
        ? edgeDisconnected > 0
          ? `${edges.connectedCount}/${edgeTotal} online`
          : `${plural(edgeTotal, 'node')} online`
        : 'Not bound',
      tone: edges?.available ? (edgeDisconnected > 0 ? 'warn' : 'ok') : 'muted',
    },
    {
      id: 'infra',
      label: 'Infra',
      icon: Cpu,
      available: Boolean(infra?.available),
      detail: infra?.available
        ? infra.failedCount > 0
          ? `${infra.readyCount}/${infra.instanceCount} ready`
          : `${infra.instanceCount} ready`
        : 'Not bound',
      tone: infra?.available ? (infra.failedCount > 0 ? 'warn' : 'ok') : 'muted',
    },
    {
      id: 'worksuite',
      label: 'Worksuite',
      icon: BookOpen,
      available: Boolean(ws?.available),
      detail: ws?.available ? plural(ws.documentCount, 'doc') : 'Fallback ready',
      tone: ws?.available ? 'ok' : 'muted',
    },
    {
      id: 'factory',
      label: 'Factory',
      icon: Wrench,
      available: Boolean(fac?.available),
      detail: fac?.available ? plural(fac.pipelineCount, 'pipe') : 'Not bound',
      tone: fac?.available ? 'ok' : 'muted',
    },
    {
      id: 'agents',
      label: 'Agents',
      icon: Bot,
      available: Boolean(ag?.available),
      detail: ag?.available ? `${ag.agentCount} ready` : 'Not bound',
      tone: ag?.available ? 'ok' : 'muted',
    },
    {
      id: 'helpdesk',
      label: 'Helpdesk',
      icon: Headphones,
      available: Boolean(hd?.available),
      detail: hd?.available
        ? hd.urgentCount > 0
          ? `${hd.urgentCount} urgent`
          : `${hd.openCount} open`
        : 'Not bound',
      tone: hd?.available ? (hd.urgentCount > 0 ? 'warn' : 'ok') : 'muted',
    },
    {
      id: 'runbooks',
      label: 'Runbooks',
      icon: TerminalSquare,
      available: Boolean(rb?.available),
      detail: rb?.available ? plural(rb.runbooks.length, 'runbook') : 'Not bound',
      tone: rb?.available ? 'ok' : 'muted',
    },
  ]
})

const connectedCount = computed(() => pills.value.filter(p => p.available).length)
</script>

<template>
  <div class="sp-apps-bar" role="region" aria-label="Connected Railgrid apps">
    <span class="sp-apps-bar__label">
      Connected <strong class="sp-num">{{ connectedCount }}/{{ pills.length }}</strong>
    </span>
    <div class="sp-apps-bar__pills">
      <span
        v-for="pill in pills"
        :key="pill.id"
        class="sp-app-pill"
        :class="`sp-app-pill--${pill.tone}`"
        :title="`${pill.label}: ${pill.detail}`"
      >
        <component :is="pill.icon" :size="12" :stroke-width="1.9" aria-hidden="true" />
        <span class="sp-app-pill__name">{{ pill.label }}</span>
        <span class="sp-app-pill__meta">{{ pill.detail }}</span>
      </span>
    </div>
  </div>
</template>
