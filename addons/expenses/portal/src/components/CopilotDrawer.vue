<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, X } from 'lucide-vue-next'
import { onBeforeUnmount, onMounted, watch } from 'vue'
import type { ExpensesContext } from '../context'

const props = defineProps<{
  open: boolean
  ctx: ExpensesContext
  reportName?: string
}>()

const emit = defineEmits<{
  close: []
}>()

const workspaceAgents = useWorkspaceAgents(() => props.ctx)
const thread = useAgentThread(() => props.ctx, {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx.subPath,
})

function onKeydown(event: KeyboardEvent): void {
  if (props.open && event.key === 'Escape') {
    event.preventDefault()
    emit('close')
  }
}

watch(
  () => props.open,
  isOpen => {
    props.ctx.setAssistantOverlay?.(isOpen ? 'hidden' : 'default')
  },
)

onMounted(() => window.addEventListener('keydown', onKeydown))
onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  props.ctx.setAssistantOverlay?.('default')
})

const starterPrompts = [
  'Audit policy violations across active expense reports',
  'Summarize spend by category and top budget risks',
  'Draft an executive finance review memo for this month',
]
</script>

<template>
  <div v-if="open" class="ex-copilot-overlay" role="dialog" aria-modal="true" aria-label="Finance Controller Copilot">
    <div class="ex-copilot-backdrop" @click="emit('close')" />
    <aside class="ex-copilot-drawer">
      <header class="ex-copilot-head">
        <div class="ex-copilot-head__title">
          <Bot :size="16" aria-hidden="true" />
          <div>
            <strong>Finance Controller Copilot</strong>
            <div class="ex-muted">
              {{ reportName ? `Focused on ${reportName}` : 'Workspace spend & policy advisor' }}
            </div>
          </div>
        </div>
        <button
          type="button"
          class="k-btn k-btn--text ex-copilot-close"
          aria-label="Close Finance Controller Copilot"
          @click="emit('close')"
        >
          <X :size="16" aria-hidden="true" />
        </button>
      </header>

      <div v-if="!workspaceAgents.loading.value && workspaceAgents.agents.value.length === 0" class="ex-copilot-empty">
        <Bot :size="24" aria-hidden="true" />
        <h3>No workspace agent configured</h3>
        <p class="ex-subtitle">
          Bind the Railgrid <strong>Agents</strong> add-on and create an agent to chat with Finance Controller Copilot
          using the embedded <code>expense-ops</code> skill and MCP tools.
        </p>
      </div>

      <div v-else class="ex-copilot-body">
        <div class="ex-copilot-pickers">
          <AgentPicker
            :agents="workspaceAgents.agents.value"
            v-model="workspaceAgents.selectedName.value"
          />
          <AgentSessionPicker :thread="thread" />
        </div>
        <div class="ex-copilot-thread">
          <AgentThread
            :thread="thread"
            :framed="false"
            :hide-host-overlay="true"
            placeholder="Ask about spend, policy flags, or audit packets…"
          >
            <template #empty="{ send, busy }">
              <div class="k-ai-thread__empty">
                <h2 class="k-ai-thread__empty-title">Finance Controller Copilot</h2>
                <p class="ex-subtitle">Ask about policy compliance, reimbursements, or spend anomalies.</p>
                <div class="k-ai-chip-row k-ai-chip-row--centered">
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
          </AgentThread>
        </div>
      </div>
    </aside>
  </div>
</template>
