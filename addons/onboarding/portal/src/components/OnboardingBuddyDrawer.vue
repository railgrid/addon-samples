<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, watch } from 'vue'
import { clearOnboardingViewState, publishOnboardingViewState, type OnboardingContext } from '../context'

const props = defineProps<{
  ctx: OnboardingContext
  open: boolean
  journeyName: string
  subjectName: string
  kind: string
  health: string
  overdueCount: number
}>()

const emit = defineEmits<{
  close: []
}>()

const workspaceAgents = useWorkspaceAgents(() => props.ctx)
const thread = useAgentThread(() => props.ctx, {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: false,
  returnTo: () => props.ctx.subPath,
})

watch(
  () => [props.open, props.journeyName] as const,
  ([isOpen, jName]) => {
    if (isOpen) {
      publishOnboardingViewState(props.ctx, 'journey-buddy', { journey: jName, kind: props.kind })
    } else {
      publishOnboardingViewState(props.ctx, 'journey-detail', { journey: jName })
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  clearOnboardingViewState(props.ctx)
  window.removeEventListener('keydown', onKeydown)
})

function onKeydown(e: KeyboardEvent): void {
  if (e.key === 'Escape' && props.open) emit('close')
}

watch(
  () => props.open,
  isOpen => {
    if (isOpen) window.addEventListener('keydown', onKeydown)
    else window.removeEventListener('keydown', onKeydown)
  },
  { immediate: true },
)

const starterPrompts = computed(() => [
  `Summarize progress and risks for ${props.subjectName} (${props.journeyName})`,
  props.overdueCount > 0
    ? `Draft polite follow-up reminders for the ${props.overdueCount} overdue tasks on ${props.journeyName}`
    : `Draft a warm week-1 check-in message for ${props.subjectName}`,
  `Generate a personalized 30-60-90 Day Plan welcome packet in Worksuite for ${props.journeyName}`,
])

const noAgents = computed(() => !workspaceAgents.loading.value && workspaceAgents.agents.value.length === 0)
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="ob-buddy-backdrop" @click.self="emit('close')">
      <aside class="ob-buddy-drawer" role="dialog" aria-modal="false" aria-label="Onboarding Buddy AI assistant">
        <div class="ob-buddy-head">
          <div class="ob-buddy-head-top">
            <div class="ob-buddy-title">
              <Bot :size="16" />
              <span>Onboarding Buddy</span>
            </div>
            <button type="button" class="k-btn k-btn--text ob-buddy-close" aria-label="Close Onboarding Buddy" @click="emit('close')">
              <X :size="16" />
            </button>
          </div>
          <div v-if="workspaceAgents.agents.value.length > 0" class="ob-buddy-controls">
            <AgentPicker
              v-model="workspaceAgents.selectedName.value"
              :agents="workspaceAgents.agents.value"
            />
            <AgentSessionPicker :thread="thread" />
          </div>
        </div>

        <div v-if="noAgents" class="ob-buddy-empty">
          <Bot :size="24" />
          <p class="ob-empty-title">No workspace agent available</p>
          <p class="ob-empty-desc">
            Bind the Railgrid Agents add-on and configure an agent to chat directly with onboarding context.
          </p>
        </div>

        <div v-else class="ob-buddy-thread">
          <AgentThread
            :thread="thread"
            :framed="false"
            :hide-host-overlay="true"
            :theme="ctx.theme"
            placeholder="Ask Onboarding Buddy to draft check-ins, triage overdue tasks, or build a welcome packet…"
          >
            <template #empty="{ send, busy }">
              <div class="k-ai-thread__empty">
                <h3 class="k-ai-thread__empty-title">Onboarding Buddy for {{ subjectName }}</h3>
                <p class="ob-buddy-subtitle">
                  Track: {{ kind }} · Health: {{ health.replace('_', ' ') }}
                </p>
                <div class="k-ai-chip-row k-ai-chip-row--centered" style="margin-top: 12px">
                  <button
                    v-for="prompt in starterPrompts"
                    :key="prompt"
                    type="button"
                    class="k-ai-chip"
                    :disabled="busy"
                    @click="send(prompt)"
                  >
                    {{ prompt }}
                  </button>
                </div>
              </div>
            </template>
            <template #composer-before="{ send, busy }">
              <div v-if="thread.messages.value.length" class="k-ai-chip-row">
                <button type="button" class="k-ai-chip" :disabled="busy" @click="send(`List overdue tasks for ${journeyName}`)">
                  Overdue check
                </button>
                <button type="button" class="k-ai-chip" :disabled="busy" @click="send(`Create a concise status update for ${subjectName}'s manager`)">
                  Manager update
                </button>
              </div>
            </template>
          </AgentThread>
        </div>
      </aside>
    </div>
  </Teleport>
</template>
