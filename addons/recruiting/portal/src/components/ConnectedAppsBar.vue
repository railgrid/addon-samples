<script setup lang="ts">
import { Bot, Calendar, CheckCircle2, Code2, FileText, UserCheck } from 'lucide-vue-next'
import { computed } from 'vue'
import { pluralize, type IntegrationsData } from '../addon'
import type { OnboardingProbeResult, SchedulerProbeResult } from '../lib/railgridIntegrations'

const props = defineProps<{
  integrations: IntegrationsData | null
  scheduler: SchedulerProbeResult
  onboarding: OnboardingProbeResult
}>()

const apps = computed(() => [
  {
    id: 'worksuite',
    label: 'Worksuite',
    icon: FileText,
    connected: !!props.integrations?.worksuite.available,
    detail: props.integrations?.worksuite.available
      ? pluralize(props.integrations.worksuite.documentCount, 'doc')
      : 'Offline',
    title: props.integrations?.worksuite.available
      ? 'Publish Interview Packets & Offer Briefs to Worksuite'
      : (props.integrations?.worksuite.reason || 'Worksuite not bound in this workspace'),
  },
  {
    id: 'code',
    label: 'Code',
    icon: Code2,
    connected: !!props.integrations?.code.available,
    detail: props.integrations?.code.available
      ? `${pluralize(props.integrations.code.repositoryCount, 'repo')} · ${pluralize(props.integrations.code.pullRequestCount, 'PR')}`
      : 'Offline',
    title: props.integrations?.code.available
      ? 'Link take-home repositories and pull requests'
      : (props.integrations?.code.reason || 'Code not bound in this workspace'),
  },
  {
    id: 'agents',
    label: 'Agents',
    icon: Bot,
    connected: !!props.integrations?.agents.available,
    detail: props.integrations?.agents.available
      ? `${props.integrations.agents.agentCount} ready`
      : 'Offline',
    title: props.integrations?.agents.available
      ? 'Recruiting Copilot enabled'
      : (props.integrations?.agents.reason || 'Agents not bound in this workspace'),
  },
  {
    id: 'scheduler',
    label: 'Scheduler',
    icon: Calendar,
    connected: props.scheduler.available,
    detail: props.scheduler.available
      ? pluralize(props.scheduler.eventTypes.length, 'type')
      : 'Optional',
    title: props.scheduler.available
      ? '1-click interview scheduling via addon-scheduler'
      : (props.scheduler.reason || 'Install addon-scheduler for 1-click interview booking'),
  },
  {
    id: 'onboarding',
    label: 'Onboarding',
    icon: UserCheck,
    connected: props.onboarding.available,
    detail: props.onboarding.available
      ? pluralize(props.onboarding.plans.length, 'plan')
      : 'Optional',
    title: props.onboarding.available
      ? '1-click new-hire handoff via addon-onboarding'
      : (props.onboarding.reason || 'Install addon-onboarding for offer/hired handoff'),
  },
])
</script>

<template>
  <div class="rc-apps-bar" role="region" aria-label="Connected Railgrid apps">
    <span class="rc-apps-label">Connected apps</span>
    <div class="rc-apps-list">
      <span
        v-for="app in apps"
        :key="app.id"
        class="rc-app-pill"
        :class="{ 'is-connected': app.connected }"
        :title="app.title"
      >
        <component :is="app.icon" :size="12" aria-hidden="true" />
        <span class="rc-app-pill-name">{{ app.label }}</span>
        <span class="rc-app-pill-meta">
          <CheckCircle2 v-if="app.connected" :size="11" aria-hidden="true" />
          {{ app.detail }}
        </span>
      </span>
    </div>
  </div>
</template>
