<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, Sparkles, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted } from 'vue'
import type { Experiment, ExperimentResults } from '../addon'
import type { ExperimentsContext } from '../context'

const props = defineProps<{
  ctx: ExperimentsContext
  experiment: Experiment | null
  results: ExperimentResults | null
  agentsAvailable: boolean
}>()

const emit = defineEmits<{
  close: []
}>()

const workspaceAgents = useWorkspaceAgents(() => props.ctx)
const thread = useAgentThread(() => props.ctx, {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx?.subPath,
})

const expName = computed(() => props.experiment?.metadata.name ?? props.results?.experimentName ?? 'this experiment')
const expTitle = computed(() => props.experiment?.spec?.displayName || expName.value)

const starterPrompts = computed(() => [
  {
    label: 'Audit SRM & ship readiness',
    prompt: `Analyze experiment "${expName.value}" (${expTitle.value}): check Sample Ratio Mismatch, 95% confidence intervals, statistical power, and guardrail metrics, then give a clear SHIP / HOLD / ROLLBACK recommendation.`,
  },
  {
    label: 'Explain segment lift variance',
    prompt: `Inspect the segment breakdown and cumulative trend for "${expName.value}". Are any cohorts driving disproportionate lift or regressing?`,
  },
  {
    label: 'Draft executive readout summary',
    prompt: `Write a crisp executive readout summary for "${expName.value}" covering hypothesis, sample size, SRM diagnostics, primary & guardrail lifts, and recommended rollout plan.`,
  },
])

function runStarter(prompt: string): void {
  void thread.send(prompt)
}

function onDrawerKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape') emit('close')
}

onMounted(() => {
  window.addEventListener('keydown', onDrawerKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onDrawerKeydown)
})
</script>

<template>
  <aside class="xp-drawer" role="dialog" aria-modal="true" aria-label="Experiment Analyst">
    <div class="xp-drawer-header">
      <div class="xp-drawer-title-group">
        <Sparkles :size="15" class="xp-accent-icon" />
        <h2 class="xp-card-title">Experiment Analyst</h2>
      </div>
      <button type="button" class="k-btn k-btn--ghost" aria-label="Close analyst drawer" @click="emit('close')">
        <X :size="14" />
      </button>
    </div>

    <div v-if="agentsAvailable" class="xp-drawer-toolbar">
      <AgentPicker
        v-model="workspaceAgents.selectedName.value"
        :agents="workspaceAgents.agents.value"
        :loading="workspaceAgents.loading.value"
        align="start"
      />
      <AgentSessionPicker :thread="thread" align="end" />
    </div>

    <div v-if="!agentsAvailable" class="xp-empty" style="flex: 1;">
      <Bot :size="26" />
      <h3 class="xp-empty-title">Agents add-on not connected</h3>
      <p class="xp-subtitle">
        Bind the Railgrid <strong>Agents</strong> add-on in this workspace to converse with an Experiment Analyst pre-seeded with live metrics and skills.
      </p>
    </div>

    <div v-else class="xp-drawer-body">
      <AgentThread
        :thread="thread"
        :framed="false"
        :hide-host-overlay="true"
        placeholder="Ask about lift, SRM, guardrails, or rollout…"
        empty-title="Experiment Analyst"
        :empty-description="`Context loaded for ${expTitle}`"
      >
        <template #empty="{ busy }">
          <div class="k-ai-thread__empty">
            <h3 class="k-ai-thread__empty-title">Analyze {{ expTitle }}</h3>
            <p class="xp-subtitle" style="max-width: 34ch; margin: 0 auto 12px;">
              Pre-seeded with live experiment results, SRM checks, and the bundled experiment-analysis playbook.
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
              @click="runStarter(`Should we publish the Worksuite readout and queue a Draft Factory rollout WorkItem for ${expName}?`)"
            >
              Readout &amp; rollout checklist
            </button>
          </div>
        </template>
      </AgentThread>
    </div>
  </aside>
</template>
