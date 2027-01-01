<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, watch } from 'vue'
import { clearRecruitingViewState, publishRecruitingViewState, type RecruitingContext } from '../context'

const props = defineProps<{
  ctx: RecruitingContext
  open: boolean
  modeLabel?: string
  candidateName?: string
  candidateFullName?: string
  jobTitle?: string
  stage?: string
  consensusLabel?: string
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
  () => [props.open, props.candidateName] as const,
  ([isOpen, cName]) => {
    if (isOpen) {
      publishRecruitingViewState(props.ctx, cName ? 'candidate-copilot' : 'pipeline-copilot', cName ? { candidate: cName } : undefined)
    } else {
      publishRecruitingViewState(props.ctx, cName ? 'candidate-detail' : 'pipeline', cName ? { candidate: cName } : undefined)
    }
  },
  { immediate: true },
)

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

onBeforeUnmount(() => {
  clearRecruitingViewState(props.ctx)
  window.removeEventListener('keydown', onKeydown)
})

const starterPrompts = computed(() => {
  if (props.candidateName && props.candidateFullName) {
    return [
      `Synthesize all scorecards and risks for ${props.candidateFullName} (${props.candidateName})`,
      `Generate 4 targeted follow-up interview questions addressing rubric gaps for ${props.candidateFullName}`,
      `Draft an executive offer brief for ${props.candidateFullName} to publish to Worksuite`,
    ]
  }
  return [
    'Summarize our pipeline conversion funnel and highlight the biggest stage bottleneck',
    'Which candidates have Strong Hire consensus and are ready for offer?',
    'Flag any candidates stuck in the same stage for more than 7 days',
  ]
})

const noAgents = computed(() => !workspaceAgents.loading.value && workspaceAgents.agents.value.length === 0)
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="rc-copilot-backdrop" @click.self="emit('close')">
      <aside class="rc-copilot-drawer" role="dialog" aria-modal="false" aria-label="Recruiting Copilot">
        <div class="rc-copilot-head">
          <div class="rc-copilot-head-top">
            <div class="rc-copilot-title">
              <Bot :size="16" aria-hidden="true" />
              <span>Recruiting Copilot</span>
            </div>
            <button
              type="button"
              class="k-btn k-btn--text rc-copilot-close"
              aria-label="Close Recruiting Copilot"
              @click="emit('close')"
            >
              <X :size="16" aria-hidden="true" />
            </button>
          </div>
          <div v-if="workspaceAgents.agents.value.length > 0" class="rc-copilot-controls">
            <AgentPicker
              v-model="workspaceAgents.selectedName.value"
              :agents="workspaceAgents.agents.value"
            />
            <AgentSessionPicker :thread="thread" />
          </div>
        </div>

        <div v-if="noAgents" class="rc-copilot-empty">
          <Bot :size="24" aria-hidden="true" />
          <p class="rc-copilot-empty-title">No workspace agent available</p>
          <p class="rc-copilot-empty-desc">
            Bind the Railgrid Agents add-on and configure an agent to debrief candidates, diagnose funnel bottlenecks, and draft interview packets.
          </p>
        </div>

        <div v-else class="rc-copilot-thread">
          <AgentThread
            :thread="thread"
            :framed="false"
            :hide-host-overlay="true"
            :theme="ctx.theme"
            placeholder="Ask about scorecards, hiring consensus, funnel bottlenecks, or offer briefs…"
          >
            <template #empty="{ send, busy }">
              <div class="k-ai-thread__empty">
                <h3 class="k-ai-thread__empty-title">
                  {{ candidateFullName ? `Debrief ${candidateFullName}` : 'Recruiting Pipeline Copilot' }}
                </h3>
                <p class="rc-copilot-subtitle">
                  <template v-if="candidateFullName">
                    {{ [jobTitle, stage, consensusLabel].filter(Boolean).join(' · ') }}
                  </template>
                  <template v-else>
                    {{ modeLabel || 'Analyze conversion rates, scorecards, and offer readiness' }}
                  </template>
                </p>
                <div class="k-ai-chip-row k-ai-chip-row--centered" style="margin-top: 12px;">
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
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="send(candidateName ? `Publish an interview packet in Worksuite for ${candidateName}` : 'Summarize pipeline funnel metrics')"
                >
                  {{ candidateName ? 'Publish packet' : 'Funnel summary' }}
                </button>
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="send(candidateName ? `Compare ${candidateFullName}'s rubric scores across reviewers` : 'List candidates awaiting scorecards')"
                >
                  {{ candidateName ? 'Compare rubrics' : 'Pending reviews' }}
                </button>
              </div>
            </template>
          </AgentThread>
        </div>
      </aside>
    </div>
  </Teleport>
</template>
