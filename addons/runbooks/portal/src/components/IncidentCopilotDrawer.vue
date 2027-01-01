<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted } from 'vue'
import type { ExecutionDetailResponse, IntegrationsResponse } from '../addon'
import type { RunbooksContext } from '../context'
import type { CorrelatedTarget, StatuspageIncidentRecord } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  ctx: RunbooksContext
  integrations: IntegrationsResponse | null
  detail: ExecutionDetailResponse | null
  activeTarget: CorrelatedTarget | null
  correlatedIncidents: StatuspageIncidentRecord[]
}>()

const emit = defineEmits<{ close: [] }>()

const workspaceAgents = useWorkspaceAgents(() => (props.open ? props.ctx : null))
const copilotThread = useAgentThread(() => (props.open ? props.ctx : null), {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx.subPath,
})

const agentsUnavailable = computed(() => Boolean(props.integrations && !props.integrations.agents.available))

const activeStep = computed(() => {
  const steps = props.detail?.steps ?? []
  return steps.find(s => s.status === 'failed') ?? steps.find(s => s.status === 'in_progress') ?? steps.find(s => s.status === 'pending') ?? null
})

function sendPrompt(instruction: string): void {
  const exec = props.detail?.execution
  const rb = props.detail?.runbook
  const contextLines = [
    exec ? `Execution: ${exec.metadata.name} (${exec.spec?.title ?? ''}, state=${exec.spec?.state}, env=${exec.spec?.environment})` : '',
    rb ? `Runbook: ${rb.metadata.name} (service=${rb.spec?.service}, severity=${rb.spec?.severity})` : '',
    props.activeTarget ? `Target: ${props.activeTarget.kind}/${props.activeTarget.name} (${props.activeTarget.status})` : '',
    activeStep.value ? `Current step #${activeStep.value.stepOrder}: ${activeStep.value.title} [${activeStep.value.status}]` : '',
    props.correlatedIncidents.length > 0
      ? `Correlated Statuspage incident: ${props.correlatedIncidents[0].title} (${props.correlatedIncidents[0].impact}/${props.correlatedIncidents[0].status})`
      : '',
  ].filter(Boolean)

  const prompt = contextLines.length > 0 ? `${instruction}\n\nContext:\n- ${contextLines.join('\n- ')}` : instruction
  void copilotThread.send(prompt)
}

function handleKeydown(event: KeyboardEvent): void {
  if (props.open && event.key === 'Escape') {
    event.preventDefault()
    emit('close')
  }
}

onMounted(() => window.addEventListener('keydown', handleKeydown))
onBeforeUnmount(() => window.removeEventListener('keydown', handleKeydown))
</script>

<template>
  <div
    v-if="open"
    class="rb-copilot-backdrop"
    @click.self="emit('close')"
  >
    <aside
      class="rb-copilot-drawer"
      role="dialog"
      aria-modal="true"
      aria-label="Incident Responder Copilot"
    >
      <header class="rb-copilot-drawer__head">
        <div class="rb-copilot-drawer__title">
          <Bot :size="15" :stroke-width="2" aria-hidden="true" />
          <span>Incident Responder Copilot</span>
          <span v-if="detail?.execution.metadata.name" class="rb-mono-pill">
            {{ detail.execution.metadata.name }}
          </span>
        </div>
        <button
          type="button"
          class="k-btn k-btn--ghost rb-copilot-close"
          aria-label="Close Copilot"
          @click="emit('close')"
        >
          <X :size="14" aria-hidden="true" />
        </button>
      </header>

      <div v-if="agentsUnavailable" class="rb-copilot-unavailable">
        <Bot :size="24" :stroke-width="1.6" aria-hidden="true" />
        <h3>Agents add-on unavailable</h3>
        <p>
          Bind <code>agents.ai.railgrid.ai</code> in this workspace to enable the live Incident Responder Copilot with the bundled <code>runbook-ops</code> skill.
        </p>
      </div>

      <div v-else class="rb-copilot-drawer__body">
        <AgentThread
          :thread="copilotThread"
          :framed="false"
          :hide-host-overlay="true"
          placeholder="Ask Copilot to triage a step, verify rollback safety, or draft an audit…"
          empty-title="Incident Responder Copilot"
          empty-description="Uses your live execution ledger, Edge/Infra target context, and the runbook-ops skill."
        >
          <template #header>
            <div class="rb-copilot-pickers">
              <AgentPicker
                :agents="workspaceAgents.agents.value"
                v-model="workspaceAgents.selectedName.value"
              />
              <AgentSessionPicker :thread="copilotThread" />
            </div>
          </template>
          <template #empty="{ busy }">
            <div class="k-ai-thread__empty">
              <h2 class="k-ai-thread__empty-title">Respond with runbook context</h2>
              <div class="k-ai-chip-row k-ai-chip-row--centered">
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="sendPrompt('Analyze the current execution step, verify pre-conditions, and highlight rollback safety checks before advancing.')"
                >Verify next step &amp; rollback</button>
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="sendPrompt('Generate targeted read-only diagnostic commands for our bound Edge/Infrastructure target to confirm root cause.')"
                >Edge/Infra diagnostics</button>
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="sendPrompt('Draft a concise post-execution root cause summary and follow-up automation items for Worksuite & Factory Draft.')"
                >Draft audit summary</button>
              </div>
            </div>
          </template>
          <template #composer-before="{ busy }">
            <div v-if="copilotThread.messages.value.length" class="k-ai-chip-row">
              <button
                type="button"
                class="k-ai-chip"
                :disabled="busy"
                @click="sendPrompt('Summarize execution state and remaining approval gates for an executive incident handoff.')"
              >Executive handoff</button>
              <button
                type="button"
                class="k-ai-chip"
                :disabled="busy"
                @click="sendPrompt('Which manual step in this runbook is the best candidate to automate as a Draft Factory WorkItem?')"
              >Suggest step to automate</button>
            </div>
          </template>
        </AgentThread>
      </div>
    </aside>
  </div>
</template>
