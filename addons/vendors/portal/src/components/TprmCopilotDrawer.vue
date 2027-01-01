<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, Sparkles, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, watch } from 'vue'
import type { VendorsContext } from '../context'

const props = withDefaults(
  defineProps<{
    open: boolean
    ctx: VendorsContext
    scopeLabel?: string
    contextHint?: string
    starterPrompts?: string[]
  }>(),
  {
    scopeLabel: 'Workspace',
    contextHint: '',
    starterPrompts: () => [
      'Summarize critical & high-risk SaaS vendors',
      'List SOC 2, DPA, and renewal expirations in the next 45 days',
      'Identify top spend categories and consolidation opportunities',
      'Audit open critical security findings and remediation dates',
    ],
  },
)

const emit = defineEmits<{
  'update:open': [value: boolean]
}>()

const workspaceAgents = useWorkspaceAgents(() => (props.open ? props.ctx : null))
const thread = useAgentThread(() => (props.open ? props.ctx : null), {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx.subPath,
})

const hasAgents = computed(() => workspaceAgents.agents.value.length > 0)

function close() {
  emit('update:open', false)
}

function onKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && props.open) {
    event.preventDefault()
    close()
  }
}

watch(
  () => props.open,
  open => {
    if (open) {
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

function sendPrompt(prompt: string) {
  const text = props.contextHint ? `${prompt}\n\nContext: ${props.contextHint}` : prompt
  void thread.send(text)
}
</script>

<template>
  <template v-if="open">
    <div class="vn-copilot-backdrop" aria-hidden="true" @click="close" />
    <aside
      class="vn-copilot-drawer"
      role="dialog"
      aria-modal="false"
      aria-label="TPRM Analyst Copilot"
    >
      <div class="vn-copilot-drawer__head">
        <div class="vn-copilot-drawer__title">
          <Sparkles :size="15" class="vn-copilot-icon" aria-hidden="true" />
          <strong>TPRM Copilot</strong>
          <span v-if="scopeLabel" class="vn-slug-pill">{{ scopeLabel }}</span>
        </div>
        <button
          type="button"
          class="k-btn k-btn--text k-btn--sm vn-drawer-close"
          aria-label="Close TPRM Copilot"
          @click="close"
        >
          <X :size="16" />
        </button>
      </div>

      <div v-if="workspaceAgents.loading.value && !hasAgents" class="vn-copilot-state">
        <Bot :size="24" class="vn-kpi-icon" />
        <p class="vn-empty-desc">Checking available workspace agents…</p>
      </div>

      <div v-else-if="!hasAgents" class="vn-copilot-state">
        <Bot :size="26" class="vn-kpi-icon" />
        <h3 class="vn-empty-title">No agents available</h3>
        <p class="vn-empty-desc">
          Bind the optional <strong>Agents</strong> add-on in this workspace to chat with the TPRM Analyst Copilot about risk scores, spend, and renewals.
        </p>
        <button
          v-if="ctx.assistantAvailable && ctx.askAssistant"
          type="button"
          class="k-btn k-btn--primary k-btn--sm"
          @click="ctx.askAssistant(starterPrompts[0])"
        >
          Open Workspace Assistant
        </button>
      </div>

      <div v-else class="vn-copilot-drawer__body">
        <div class="vn-copilot-pickers">
          <AgentPicker
            v-model="workspaceAgents.selectedName.value"
            :agents="workspaceAgents.agents.value"
            :loading="workspaceAgents.loading.value"
            align="start"
          />
          <AgentSessionPicker :thread="thread" align="end" />
        </div>
        <AgentThread
          :thread="thread"
          :framed="false"
          :theme="ctx.theme"
          placeholder="Ask about vendor risk, renewals, or spend…"
        >
          <template #empty="{ busy }">
            <div class="k-ai-thread__empty">
              <h2 class="k-ai-thread__empty-title">Vendor Risk &amp; Spend Copilot</h2>
              <p class="k-ai-thread__empty-desc">
                Powered by workspace tools and the embedded <code>vendor-risk-ops</code> skill.
              </p>
              <div class="k-ai-chip-row k-ai-chip-row--centered">
                <button
                  v-for="prompt in starterPrompts"
                  :key="prompt"
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="sendPrompt(prompt)"
                >
                  {{ prompt }}
                </button>
              </div>
            </div>
          </template>
          <template #composer-before="{ busy }">
            <div v-if="thread.messages.value.length" class="k-ai-chip-row">
              <button
                v-for="prompt in starterPrompts.slice(0, 2)"
                :key="prompt"
                type="button"
                class="k-ai-chip"
                :disabled="busy"
                @click="sendPrompt(prompt)"
              >
                {{ prompt }}
              </button>
            </div>
          </template>
        </AgentThread>
      </div>
    </aside>
  </template>
</template>
