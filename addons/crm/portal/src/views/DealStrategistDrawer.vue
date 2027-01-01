<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import InlineNotification from '@portal/portalkit/InlineNotification.vue'
import { Sparkles, X } from 'lucide-vue-next'
import { onBeforeUnmount, watch } from 'vue'
import type { CrmContext } from '../context'

const props = defineProps<{
  open: boolean
  ctx: CrmContext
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
      props.ctx.setViewState?.({ mode: props.mode, skillTags: ['crm', 'sales'] })
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  props.ctx.setViewState?.({ mode: 'crm' })
})
</script>

<template>
  <aside
    v-if="open"
    class="crm-drawer"
    role="complementary"
    :aria-label="title"
  >
    <header class="crm-drawer__header">
      <div class="crm-drawer__title-row">
        <Sparkles :size="15" class="crm-accent-icon" aria-hidden="true" />
        <h3 class="crm-drawer__title">{{ title }}</h3>
      </div>
      <button class="k-btn k-btn--text" type="button" aria-label="Close strategist drawer" @click="emit('close')">
        <X :size="16" aria-hidden="true" />
      </button>
    </header>

    <div v-if="workspaceAgents.agents.value.length" class="crm-drawer__toolbar">
      <AgentPicker
        :agents="workspaceAgents.agents.value"
        :loading="workspaceAgents.loading.value"
        :model-value="workspaceAgents.selectedName.value"
        align="start"
        @update:model-value="workspaceAgents.selectedName.value = $event"
      />
      <AgentSessionPicker :thread="thread" />
    </div>

    <div class="crm-drawer__body">
      <InlineNotification
        v-if="!workspaceAgents.loading.value && !workspaceAgents.agents.value.length"
        tone="info"
        message="No workspace Agents are bound yet. Bind the Railgrid Agents add-on to enable embedded Deal Strategist coaching."
      />
      <AgentThread
        v-else
        :thread="thread"
        :framed="false"
        :hide-host-overlay="true"
        placeholder="Ask about deal risks, strategy, or draft an executive email…"
      >
        <template #empty="{ send, busy }">
          <div class="k-ai-thread__empty">
            <h4 class="k-ai-thread__empty-title">{{ title }}</h4>
            <p class="crm-muted" style="text-align: center; margin: 0 0 12px">
              Powered by Railgrid Agents with the bundled <code>crm-revenue-ops</code> skill.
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
</template>
