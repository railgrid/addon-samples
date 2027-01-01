<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Info, Sparkles, X } from 'lucide-vue-next'
import { onBeforeUnmount, onMounted, watch } from 'vue'
import { publishOkrsViewState, type OKRsContext } from '../context'

const props = defineProps<{
  open: boolean
  ctx: OKRsContext
  title: string
  mode: string
  prompts: string[]
}>()

const emit = defineEmits<{ close: [] }>()

const workspaceAgents = useWorkspaceAgents(() => props.ctx)
const thread = useAgentThread(() => props.ctx, {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: false,
  returnTo: () => props.ctx.subPath,
})

watch(
  () => props.open,
  isOpen => {
    if (isOpen) {
      publishOkrsViewState(props.ctx, props.mode)
    }
  },
  { immediate: true },
)

function onKeyDown(e: KeyboardEvent): void {
  if (e.key === 'Escape' && props.open) {
    e.stopPropagation()
    emit('close')
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeyDown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeyDown)
  publishOkrsViewState(props.ctx, 'alignment')
})
</script>

<template>
  <div v-if="open" class="ok-drawer-backdrop" @click.self="emit('close')">
    <aside
      class="ok-drawer"
      role="dialog"
      aria-modal="true"
      :aria-label="title"
    >
      <header class="ok-drawer__header">
        <div class="ok-drawer__title-row">
          <Sparkles :size="15" class="ok-accent-icon" aria-hidden="true" />
          <h3 class="ok-drawer__title">{{ title }}</h3>
        </div>
        <button
          class="k-btn k-btn--text ok-drawer__close"
          type="button"
          aria-label="Close OKR Coach drawer"
          @click="emit('close')"
        >
          <X :size="16" aria-hidden="true" />
        </button>
      </header>

      <div v-if="workspaceAgents.agents.value.length" class="ok-drawer__toolbar">
        <AgentPicker
          :agents="workspaceAgents.agents.value"
          :loading="workspaceAgents.loading.value"
          :model-value="workspaceAgents.selectedName.value"
          align="start"
          @update:model-value="workspaceAgents.selectedName.value = $event"
        />
        <AgentSessionPicker :thread="thread" />
      </div>

      <div class="ok-drawer__body">
        <div v-if="!workspaceAgents.loading.value && !workspaceAgents.agents.value.length" class="ok-drawer__empty">
          <div class="ok-notice ok-notice--sky">
            <Info :size="15" aria-hidden="true" />
            <span>
              No workspace Agents are bound yet. Bind the optional <strong>Agents</strong> add-on to enable embedded OKR coaching powered by the bundled <code>okr-coaching</code> skill.
            </span>
          </div>
          <p class="ok-kr-meta" style="margin-top: 12px;">Suggested coaching prompts once connected:</p>
          <div class="ok-prompt-list">
            <div v-for="prompt in prompts" :key="prompt" class="ok-prompt-preview">{{ prompt }}</div>
          </div>
        </div>
        <AgentThread
          v-else
          :thread="thread"
          :framed="false"
          :hide-host-overlay="true"
          placeholder="Ask about at-risk KRs, check-in notes, or QBR synthesis…"
        >
          <template #empty="{ send, busy }">
            <div class="k-ai-thread__empty">
              <h4 class="k-ai-thread__empty-title">{{ title }}</h4>
              <p class="ok-kr-meta" style="text-align: center; margin: 0 0 12px;">
                Powered by Railgrid Agents with the bundled <code>okr-coaching</code> skill.
              </p>
              <div class="k-ai-chip-row k-ai-chip-row--centered">
                <button
                  v-for="prompt in prompts"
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
  </div>
</template>
