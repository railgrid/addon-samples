<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, Sparkles, X } from 'lucide-vue-next'
import { onBeforeUnmount, onMounted, watch } from 'vue'
import type { UptimeContext } from '../context'

const props = defineProps<{
  open: boolean
  ctx: UptimeContext
  title?: string
  monitorName?: string
  contextHint?: string
}>()

const emit = defineEmits<{ close: [] }>()

const workspaceAgents = useWorkspaceAgents(() => props.ctx)
const thread = useAgentThread(() => props.ctx, {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx.subPath,
})

function publishState() {
  props.ctx.setAssistantOverlay?.(props.open ? 'hidden' : 'default')
  if (!props.ctx.publishViewState) return
  props.ctx.publishViewState({
    mode: props.open ? 'uptime-sre-copilot' : (props.monitorName ? 'uptime-monitor-detail' : 'uptime-monitors-list'),
    ...(props.ctx.viewStateSkillTags ? { skillTags: ['uptime', 'sre'] } : {}),
  })
}

watch(() => props.open, publishState, { immediate: true })
watch(() => props.monitorName, publishState)

function onKeydown(e: KeyboardEvent) {
  if (props.open && e.key === 'Escape') {
    e.preventDefault()
    emit('close')
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  props.ctx.setAssistantOverlay?.('default')
  props.ctx.publishViewState?.(null)
})

const starters = [
  'Summarize 30-day SLA health & firing alerts',
  'Diagnose P95/P99 latency spikes and root causes',
  'Draft an executive SLA report for Worksuite',
  'Recommend remediation steps for Draft Factory WorkItem',
]
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="up-copilot-overlay" aria-live="polite">
      <div class="up-copilot-backdrop" aria-hidden="true" @click="emit('close')" />
      <aside
        class="up-copilot-drawer"
        role="dialog"
        aria-modal="true"
        :aria-label="title || 'SRE Copilot'"
      >
        <div class="up-copilot-drawer__head">
          <div class="up-copilot-drawer__title-group">
            <span class="up-copilot-drawer__icon" aria-hidden="true">
              <Bot :size="15" />
            </span>
            <div>
              <h2 class="up-copilot-drawer__title">{{ title || 'SRE Copilot' }}</h2>
              <p class="up-copilot-drawer__sub">{{ contextHint || 'Synthetic monitoring & SLA assistant' }}</p>
            </div>
          </div>
          <button
            class="k-btn k-btn--ghost up-copilot-close"
            type="button"
            aria-label="Close SRE Copilot"
            @click="emit('close')"
          >
            <X :size="15" aria-hidden="true" />
          </button>
        </div>

        <div class="up-copilot-drawer__pickers">
          <AgentPicker
            :agents="workspaceAgents.agents.value"
            :loading="workspaceAgents.loading.value"
            v-model="workspaceAgents.selectedName.value"
          />
          <AgentSessionPicker :thread="thread" />
        </div>

        <div class="up-copilot-drawer__body">
          <div v-if="!workspaceAgents.loading.value && workspaceAgents.agents.value.length === 0" class="up-copilot-empty">
            <Sparkles :size="20" aria-hidden="true" />
            <p class="up-copilot-empty__title">No workspace Agents bound yet</p>
            <p class="up-copilot-empty__desc">
              Bind the <code>agents</code> add-on and configure an Agent to run interactive SRE diagnostics, SLA reporting, and remediation drafting directly inside Uptime.
            </p>
          </div>
          <AgentThread
            v-else
            :thread="thread"
            :framed="false"
            :hide-host-overlay="false"
            placeholder="Ask SRE Copilot about latency, SLAs, or failures…"
          >
            <template #empty="{ send, busy }">
              <div class="k-ai-thread__empty">
                <h3 class="k-ai-thread__empty-title">How can I help with reliability?</h3>
                <div class="k-ai-chip-row k-ai-chip-row--centered">
                  <button
                    v-for="prompt in starters"
                    :key="prompt"
                    class="k-ai-chip"
                    type="button"
                    :disabled="busy"
                    @click="send(monitorName ? `${prompt} for monitor ${monitorName}` : prompt)"
                  >
                    {{ prompt }}
                  </button>
                </div>
              </div>
            </template>
            <template #composer-before="{ send, busy }">
              <div v-if="thread.messages.value.length" class="k-ai-chip-row">
                <button
                  class="k-ai-chip"
                  type="button"
                  :disabled="busy"
                  @click="send('Draft a concise Worksuite SLA summary')"
                >
                  SLA summary
                </button>
                <button
                  class="k-ai-chip"
                  type="button"
                  :disabled="busy"
                  @click="send('Suggest Draft Factory remediation criteria')"
                >
                  Remediation criteria
                </button>
              </div>
            </template>
          </AgentThread>
        </div>
      </aside>
    </div>
  </Teleport>
</template>
