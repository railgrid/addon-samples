<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, ShieldCheck, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, watch } from 'vue'
import type { ApprovalRequest } from '../addon'
import type { ApprovalsContext } from '../context'

const props = defineProps<{
  open: boolean
  ctx: ApprovalsContext
  request?: ApprovalRequest | null
  agentsAvailable?: boolean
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

const hasAgents = computed(() => props.agentsAvailable !== false && workspaceAgents.agents.value.length > 0)

const starterPrompts = computed(() => {
  if (props.request) {
    const title = props.request.spec?.title || props.request.metadata.name
    return [
      `Review "${title}" quorum progress and SLA risk`,
      `Draft a concise executive summary for the Worksuite audit trail`,
      `Suggest follow-up provisioning tasks for a Draft Factory WorkItem`,
    ]
  }
  return [
    'Summarize SLA-breached approvals and what to review first',
    'Compare purchase approvals above $10,000 by risk and quorum',
    'Flag any approval policies with bottlenecked stages',
  ]
})

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.open) {
    e.preventDefault()
    emit('close')
  }
}

watch(
  () => props.open,
  isOpen => {
    if (isOpen) {
      window.addEventListener('keydown', onKeydown)
    } else {
      window.removeEventListener('keydown', onKeydown)
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="ap-copilot-backdrop" @click="emit('close')" />
    <aside
      v-if="open"
      class="ap-copilot-drawer"
      role="dialog"
      aria-modal="false"
      aria-label="Governance Copilot"
    >
      <header class="ap-copilot-drawer__head">
        <div class="ap-copilot-drawer__title-group">
          <span class="ap-copilot-drawer__badge">
            <ShieldCheck :size="14" aria-hidden="true" />
          </span>
          <div>
            <h2 class="ap-copilot-drawer__title">Governance Copilot</h2>
            <p class="ap-copilot-drawer__sub">
              {{ request ? request.metadata.name : 'Workspace approval triage' }}
            </p>
          </div>
        </div>
        <button class="k-btn k-btn--text" type="button" aria-label="Close copilot" @click="emit('close')">
          <X :size="16" aria-hidden="true" />
        </button>
      </header>

      <div v-if="hasAgents" class="ap-copilot-drawer__pickers">
        <AgentPicker
          v-model="workspaceAgents.selectedName.value"
          :agents="workspaceAgents.agents.value"
          :loading="workspaceAgents.loading.value"
        />
        <AgentSessionPicker :thread="thread" />
      </div>

      <div class="ap-copilot-drawer__body">
        <AgentThread
          v-if="hasAgents"
          :thread="thread"
          :framed="false"
          :hide-host-overlay="false"
          :theme="ctx.theme"
          placeholder="Ask about quorum, SLA risk, or audit notes…"
        >
          <template #empty="{ send, busy }">
            <div class="k-ai-thread__empty">
              <h3 class="k-ai-thread__empty-title">How can I help with approvals?</h3>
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
          <template #composer-before="{ send, busy }">
            <div v-if="thread.messages.value.length" class="k-ai-chip-row">
              <button
                type="button"
                class="k-ai-chip"
                :disabled="busy"
                @click="send('Summarize remaining quorum gates as a checklist')"
              >
                Checklist
              </button>
              <button
                type="button"
                class="k-ai-chip"
                :disabled="busy"
                @click="send('Draft an audit-ready decision summary')"
              >
                Audit summary
              </button>
            </div>
          </template>
        </AgentThread>

        <div v-else class="ap-copilot-empty">
          <span class="ap-copilot-empty__icon">
            <Bot :size="22" aria-hidden="true" />
          </span>
          <h3 class="ap-copilot-empty__title">Agents add-on not bound</h3>
          <p class="ap-copilot-empty__desc">
            Bind the optional <strong>Agents</strong> add-on in this workspace to chat with Governance Copilot
            using the embedded <code>approval-ops</code> skill.
          </p>
        </div>
      </div>
    </aside>
  </Teleport>
</template>
