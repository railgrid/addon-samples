<script setup lang="ts">
import { Bot, CheckCircle2, FileText, FlaskConical, GitPullRequest, MessageSquareHeart, Workflow } from 'lucide-vue-next'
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
  const cd = map.code
  const fa = map.factory
  const ws = map.worksuite
  const ag = map.agents
  return [
    {
      id: 'code',
      label: 'Code',
      available: !!cd?.available,
      detail: cd?.available ? plural(cd.secondaryCount ?? cd.count, 'PR') : 'unbound',
      icon: GitPullRequest,
    },
    {
      id: 'factory',
      label: 'Factory',
      available: !!fa?.available,
      detail: fa?.available ? plural(fa.count, 'pipe') : 'unbound',
      icon: Workflow,
    },
    {
      id: 'worksuite',
      label: 'Worksuite',
      available: !!ws?.available,
      detail: ws?.available ? plural(ws.count, 'doc') : 'unbound',
      icon: FileText,
    },
    {
      id: 'agents',
      label: 'Agents',
      available: !!ag?.available,
      detail: ag?.available ? plural(ag.count, 'agent') : 'unbound',
      icon: Bot,
    },
    {
      id: 'feedback',
      label: 'Feedback',
      available: props.companions.feedback.available,
      detail: props.companions.feedback.available ? plural(props.companions.feedback.items.length, 'req') : 'unbound',
      icon: MessageSquareHeart,
    },
    {
      id: 'experiments',
      label: 'Experiments',
      available: props.companions.experiments.available,
      detail: props.companions.experiments.available ? plural(props.companions.experiments.items.length, 'test') : 'unbound',
      icon: FlaskConical,
    },
  ]
})

const connectedCount = computed(() => pills.value.filter(p => p.available).length)
</script>

<template>
  <section class="cl-apps-bar" aria-label="Connected Railgrid apps">
    <div class="cl-apps-label">
      <CheckCircle2 v-if="connectedCount > 0" :size="13" class="cl-icon-success" aria-hidden="true" />
      <span>Connected</span>
      <span class="cl-tabular cl-apps-count">{{ connectedCount }}/{{ pills.length }}</span>
    </div>
    <div class="cl-apps-list">
      <span
        v-for="pill in pills"
        :key="pill.id"
        class="cl-app-pill"
        :class="pill.available ? 'cl-app-pill--on' : 'cl-app-pill--off'"
        :title="pill.available ? `${pill.label} connected (${pill.detail})` : `${pill.label} not bound in this workspace`"
      >
        <span class="cl-app-dot" :class="pill.available ? 'cl-app-dot--on' : ''" aria-hidden="true" />
        <component :is="pill.icon" :size="12" aria-hidden="true" />
        <span class="cl-app-name">{{ pill.label }}</span>
        <span class="cl-app-detail cl-tabular">{{ pill.detail }}</span>
      </span>
    </div>
  </section>
</template>
