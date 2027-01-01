<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, Sparkles, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted } from 'vue'
import type { FeedbackContext } from '../context'

const props = defineProps<{
  ctx: FeedbackContext
  agentsAvailable: boolean
  subjectTitle?: string
  subjectName?: string
  contextSummary?: string
}>()

const emit = defineEmits<{ close: [] }>()

const workspaceAgents = useWorkspaceAgents(() => props.ctx)
const thread = useAgentThread(() => props.ctx, {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx?.subPath,
})

const displayTitle = computed(() => props.subjectTitle || 'Product Roadmap')
const starterPrompts = computed(() => {
  if (props.subjectName) {
    return [
      {
        label: 'Draft PRD & acceptance criteria',
        prompt: `Draft a concise Product Requirements Document (problem, ARR business case, acceptance criteria, and launch risks) for FeatureRequest "${props.subjectName}" (${displayTitle.value}).`,
      },
      {
        label: 'Prioritize vs roadmap',
        prompt: `Analyze customer demand, Enterprise CRM tier impact, and comments for "${props.subjectName}". Should we commit it next quarter, run an experiment, or defer?`,
      },
      {
        label: 'Draft official customer reply',
        prompt: `Write a crisp, empathetic Official Team update comment for "${props.subjectName}" summarizing current status and next steps.`,
      },
    ]
  }
  return [
    {
      label: 'Rank Q1 roadmap priorities',
      prompt: 'Analyze our ARR-weighted Feedback Board leaderboard and recommend the top 3 requests to commit for next quarter with evidence.',
    },
    {
      label: 'Spot Enterprise churn risks',
      prompt: 'Which under-review or planned feature requests carry the highest Enterprise ARR concentration and need immediate attention?',
    },
    {
      label: 'Find duplicate themes',
      prompt: 'Review all active feature requests and suggest themes or duplicate items we should consolidate.',
    },
  ]
})

function runStarter(prompt: string): void {
  void thread.send(prompt)
}

function onKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') emit('close')
}

onMounted(() => window.addEventListener('keydown', onKeydown))
onBeforeUnmount(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <div class="fb-drawer-backdrop" @click="emit('close')" />
  <aside class="fb-drawer" role="dialog" aria-modal="true" aria-label="Product Strategist Copilot">
    <div class="fb-drawer-header">
      <div class="fb-row" style="gap: 8px;">
        <Sparkles :size="15" class="fb-icon-accent" aria-hidden="true" />
        <h2 class="fb-drawer-title">Product Strategist</h2>
      </div>
      <button type="button" class="k-btn k-btn--ghost" aria-label="Close Product Strategist drawer" @click="emit('close')">
        <X :size="14" aria-hidden="true" />
      </button>
    </div>

    <div v-if="agentsAvailable" class="fb-drawer-toolbar">
      <AgentPicker
        v-model="workspaceAgents.selectedName.value"
        :agents="workspaceAgents.agents.value"
        :loading="workspaceAgents.loading.value"
        align="start"
      />
      <AgentSessionPicker :thread="thread" align="end" />
    </div>

    <div v-if="!agentsAvailable" class="fb-drawer-empty">
      <Bot :size="26" class="fb-icon-muted" aria-hidden="true" />
      <h3 class="fb-drawer-empty-title">Agents add-on not connected</h3>
      <p class="fb-drawer-empty-desc">
        Bind the Railgrid <strong>Agents</strong> add-on in this workspace to open the Product Strategist copilot pre-seeded with the <code>feedback-triage</code> skill.
      </p>
    </div>

    <div v-else class="fb-drawer-body">
      <AgentThread
        :thread="thread"
        :framed="false"
        :hide-host-overlay="true"
        placeholder="Ask about ARR impact, PRDs, or roadmap order…"
        empty-title="Product Strategist"
        :empty-description="contextSummary || `Context ready for ${displayTitle}`"
      >
        <template #empty="{ busy }">
          <div class="k-ai-thread__empty">
            <h3 class="k-ai-thread__empty-title">{{ displayTitle }}</h3>
            <p class="fb-drawer-empty-desc" style="max-width: 34ch; margin: 0 auto 12px;">
              Pre-seeded with live feedback metrics and the bundled <code>feedback-triage</code> playbook.
            </p>
            <div class="k-ai-chip-row k-ai-chip-row--centered">
              <button
                v-for="item in starterPrompts"
                :key="item.label"
                type="button"
                class="k-ai-chip"
                :disabled="busy || !workspaceAgents.selectedName.value"
                @click="runStarter(item.prompt)"
              >
                {{ item.label }}
              </button>
            </div>
          </div>
        </template>
        <template #composer-before="{ busy }">
          <div v-if="thread.messages.value.length" class="k-ai-chip-row">
            <button
              type="button"
              class="k-ai-chip"
              :disabled="busy"
              @click="runStarter(`Should we generate a Worksuite PRD and promote ${subjectName || 'the top request'} to a Draft Factory WorkItem?`)"
            >
              PRD &amp; Factory checklist
            </button>
          </div>
        </template>
      </AgentThread>
    </div>
  </aside>
</template>
