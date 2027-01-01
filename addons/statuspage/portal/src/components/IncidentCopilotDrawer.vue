<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, X } from 'lucide-vue-next'
import { onBeforeUnmount, onMounted } from 'vue'
import type { IntegrationsResponse, StatusIncident } from '../addon'
import type { StatuspageContext } from '../context'

const props = defineProps<{
  open: boolean
  ctx: StatuspageContext
  incident: StatusIncident
  integrations: IntegrationsResponse | null
}>()

const emit = defineEmits<{ close: [] }>()

const workspaceAgents = useWorkspaceAgents(() => (props.open ? props.ctx : null))
const thread = useAgentThread(() => (props.open ? props.ctx : null), {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx.subPath,
})

function sendPrompt(prompt: string): void {
  const scope = (props.incident.spec?.affectedComponents ?? []).join(', ') || 'none listed'
  const prefix = `[Incident: ${props.incident.metadata.name} | "${props.incident.spec?.title || props.incident.metadata.name}" | status=${props.incident.spec?.status || 'investigating'} | impact=${props.incident.spec?.impact || 'minor'} | components=${scope}]\n`
  void thread.send(`${prefix}${prompt}`)
}

function onKeydown(event: KeyboardEvent): void {
  if (props.open && event.key === 'Escape') {
    event.preventDefault()
    emit('close')
  }
}

onMounted(() => window.addEventListener('keydown', onKeydown))
onBeforeUnmount(() => window.removeEventListener('keydown', onKeydown))
</script>

<template>
  <div
    v-if="open"
    class="sp-copilot-backdrop"
    @click.self="emit('close')"
  >
    <aside class="sp-copilot-drawer" role="dialog" aria-modal="true" aria-label="Incident Comms Copilot">
      <header class="sp-copilot-drawer__head">
        <div class="sp-copilot-drawer__title">
          <Bot :size="15" :stroke-width="2" aria-hidden="true" />
          <strong>Incident Comms Copilot</strong>
          <span class="sp-slug-pill">{{ incident.metadata.name }}</span>
        </div>
        <button
          type="button"
          class="k-btn k-btn--ghost sp-icon-btn"
          aria-label="Close Copilot"
          @click="emit('close')"
        >
          <X :size="15" aria-hidden="true" />
        </button>
      </header>

      <div v-if="integrations && !integrations.agents.available" class="sp-copilot-empty">
        <Bot :size="24" :stroke-width="1.6" aria-hidden="true" />
        <h3 class="sp-copilot-empty__title">Agents add-on unavailable</h3>
        <p class="sp-copilot-empty__body">
          Bind <code>agents.ai.railgrid.ai</code> in this workspace to draft customer updates, blameless postmortems, and remediation plans live.
        </p>
        <p class="sp-copilot-empty__hint">
          In the meantime, use the built-in Customer Comms Templates and Worksuite Postmortem preview right on this page.
        </p>
      </div>

      <div v-else class="sp-copilot-drawer__body">
        <AgentThread
          :thread="thread"
          :framed="false"
          :hide-host-overlay="true"
          placeholder="Draft a customer update, postmortem, or follow-up plan…"
          empty-title="Incident Comms Copilot"
          empty-description="Uses live incident context and the bundled incident-comms skill."
        >
          <template #header>
            <div class="sp-copilot-pickers">
              <AgentPicker
                :agents="workspaceAgents.agents.value"
                v-model="workspaceAgents.selectedName.value"
              />
              <AgentSessionPicker :thread="thread" />
            </div>
          </template>
          <template #empty="{ busy }">
            <div class="k-ai-thread__empty">
              <h2 class="k-ai-thread__empty-title">Accelerate incident comms</h2>
              <div class="k-ai-chip-row k-ai-chip-row--centered">
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="sendPrompt('Draft a calm, blame-free customer status update for the current phase with next update ETA.')"
                >Draft customer update</button>
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="sendPrompt('Draft a blameless Worksuite postmortem outline including timeline milestones and preventive actions.')"
                >Outline postmortem</button>
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="sendPrompt('Recommend concrete preventive remediation tasks to create as a Draft Factory WorkItem.')"
                >Plan remediation</button>
              </div>
            </div>
          </template>
        </AgentThread>
      </div>
    </aside>
  </div>
</template>
