<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, Sparkles, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, watch } from 'vue'
import type { DocPage } from '../addon'
import type { WikiContext } from '../context'

const props = defineProps<{
  open: boolean
  ctx: WikiContext
  activePage?: DocPage | null
}>()

const emit = defineEmits<{
  close: []
}>()

const workspaceAgents = useWorkspaceAgents(() => (props.open ? props.ctx : null))
const thread = useAgentThread(() => (props.open ? props.ctx : null), {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx.subPath,
})

const hasAgents = computed(() => workspaceAgents.agents.value.length > 0)

const starterPrompts = computed(() => {
  if (props.activePage) {
    const title = props.activePage.spec?.title || props.activePage.metadata.name
    return [
      `Summarize "${title}" and highlight open gaps`,
      `Suggest cross-links and related runbooks for "${title}"`,
      `Draft a tighter executive summary for ${props.activePage.metadata.name}`,
    ]
  }
  return [
    'List the most important handbook docs in this workspace',
    'Find draft wiki pages that need review or publishing',
    'Draft a new onboarding checklist doc structure',
  ]
})

function onKeydown(e: KeyboardEvent): void {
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
    <template v-if="open">
      <div class="wk-drawer-backdrop" aria-hidden="true" @click="emit('close')" />
      <aside
        class="wk-drawer"
        role="dialog"
        aria-modal="true"
        aria-label="Knowledge Copilot"
      >
        <header class="wk-drawer-header">
          <div class="wk-drawer-title-group">
            <Sparkles :size="15" aria-hidden="true" />
            <h2 class="wk-drawer-title">Knowledge Copilot</h2>
          </div>
          <button
            type="button"
            class="wk-drawer-close"
            aria-label="Close Knowledge Copilot"
            @click="emit('close')"
          >
            <X :size="16" aria-hidden="true" />
          </button>
        </header>

        <div class="wk-drawer-pickers">
          <AgentPicker
            v-if="hasAgents"
            :agents="workspaceAgents.agents.value"
            v-model="workspaceAgents.selectedName.value"
          />
          <AgentSessionPicker v-if="hasAgents" :thread="thread" />
        </div>

        <div v-if="!workspaceAgents.loading.value && !hasAgents" class="wk-drawer-empty">
          <Bot :size="28" aria-hidden="true" />
          <h3 class="wk-empty-title">Agents not connected</h3>
          <p class="wk-subtitle">
            Bind the optional <code>agents</code> add-on in this workspace to chat with the Knowledge Copilot directly over your wiki docs.
          </p>
        </div>

        <div v-else class="wk-drawer-thread">
          <AgentThread
            :thread="thread"
            :framed="false"
            :hide-host-overlay="false"
            :theme="ctx.theme"
            placeholder="Ask about wiki pages, history, or runbooks…"
          >
            <template #empty="{ send, busy }">
              <div class="k-ai-thread__empty">
                <h3 class="k-ai-thread__empty-title">How can I help with your docs?</h3>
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
      </aside>
    </template>
  </Teleport>
</template>
