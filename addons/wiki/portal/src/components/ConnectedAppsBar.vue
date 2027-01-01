<script setup lang="ts">
import { Bot, BookCheck, FileText, GitBranch, KanbanSquare, Link2 } from 'lucide-vue-next'
import { computed } from 'vue'
import type { IntegrationsResponse } from '../addon'
import type { RunbooksDirectory } from '../lib/railgridIntegrations'

const props = defineProps<{
  integrations: IntegrationsResponse | null
  runbooks: RunbooksDirectory | null
  loading?: boolean
}>()

const emit = defineEmits<{
  'open-copilot': []
}>()

function pluralCount(n: number, singular: string, plural?: string): string {
  return n === 1 ? `1 ${singular}` : `${n} ${plural ?? `${singular}s`}`
}

interface AppPill {
  key: string
  label: string
  connected: boolean
  detail: string
  tone: 'sky' | 'accent' | 'success' | 'muted'
  clickable?: boolean
}

const pills = computed<AppPill[]>(() => {
  const m = props.integrations?.integrations ?? {}
  const ws = m.worksuite
  const code = m.code
  const planner = m.planner
  const agents = m.agents
  const rb = props.runbooks

  return [
    {
      key: 'worksuite',
      label: 'Worksuite',
      connected: Boolean(ws?.available),
      detail: ws?.available
        ? pluralCount(ws.count, 'doc')
        : ws?.reason
          ? 'Unavailable'
          : 'Not bound',
      tone: ws?.available ? 'sky' : 'muted',
    },
    {
      key: 'code',
      label: 'Code',
      connected: Boolean(code?.available),
      detail: code?.available
        ? `${pluralCount(code.count, 'repo')}${code.secondaryCount ? ` · ${pluralCount(code.secondaryCount, 'PR')}` : ''}`
        : 'Not bound',
      tone: code?.available ? 'success' : 'muted',
    },
    {
      key: 'planner',
      label: 'Planner',
      connected: Boolean(planner?.available),
      detail: planner?.available
        ? `${pluralCount(planner.count, 'board')}${planner.secondaryCount ? ` · ${pluralCount(planner.secondaryCount, 'issue')}` : ''}`
        : 'Not bound',
      tone: planner?.available ? 'accent' : 'muted',
    },
    {
      key: 'agents',
      label: 'Agents',
      connected: Boolean(agents?.available),
      detail: agents?.available ? pluralCount(agents.count, 'agent') : 'Not bound',
      tone: agents?.available ? 'accent' : 'muted',
      clickable: Boolean(agents?.available),
    },
    {
      key: 'runbooks',
      label: 'Runbooks',
      connected: Boolean(rb?.available),
      detail: rb?.available ? pluralCount(rb.runbooks.length, 'runbook') : 'Not bound',
      tone: rb?.available ? 'sky' : 'muted',
    },
  ]
})

const connectedCount = computed(() => pills.value.filter(p => p.connected).length)
</script>

<template>
  <section class="wk-apps-bar" aria-label="Connected Railgrid apps">
    <div class="wk-apps-label">
      <Link2 :size="13" aria-hidden="true" />
      <span>Connected Apps</span>
      <span class="wk-apps-summary">{{ connectedCount }}/{{ pills.length }}</span>
    </div>
    <div class="wk-apps-list">
      <template v-for="pill in pills" :key="pill.key">
        <button
          v-if="pill.clickable"
          type="button"
          class="wk-app-pill"
          :class="pill.connected ? `wk-app-pill--${pill.tone}` : 'wk-app-pill--off'"
          @click="emit('open-copilot')"
        >
          <span class="wk-app-dot" aria-hidden="true" />
          <Bot :size="12" aria-hidden="true" />
          <strong class="wk-app-name">{{ pill.label }}</strong>
          <span class="wk-app-detail">{{ loading ? '…' : pill.detail }}</span>
        </button>
        <div
          v-else
          class="wk-app-pill"
          :class="pill.connected ? `wk-app-pill--${pill.tone}` : 'wk-app-pill--off'"
        >
          <span class="wk-app-dot" aria-hidden="true" />
          <FileText v-if="pill.key === 'worksuite'" :size="12" aria-hidden="true" />
          <GitBranch v-else-if="pill.key === 'code'" :size="12" aria-hidden="true" />
          <KanbanSquare v-else-if="pill.key === 'planner'" :size="12" aria-hidden="true" />
          <Bot v-else-if="pill.key === 'agents'" :size="12" aria-hidden="true" />
          <BookCheck v-else :size="12" aria-hidden="true" />
          <strong class="wk-app-name">{{ pill.label }}</strong>
          <span class="wk-app-detail">{{ loading ? '…' : pill.detail }}</span>
        </div>
      </template>
    </div>
  </section>
</template>
