<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Scale, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onMounted } from 'vue'
import { formatCents, type Agreement, type IntegrationsResponse, type OverviewResponse } from '../addon'
import type { ContractsContext } from '../context'
import type { CRMMatch, InvoicingMatch } from '../lib/railgridIntegrations'

const props = defineProps<{
  open: boolean
  ctx: ContractsContext
  integrations: IntegrationsResponse | null
  agreement?: Agreement | null
  overview?: OverviewResponse | null
  crmMatch?: CRMMatch | null
  invoicingMatch?: InvoicingMatch | null
}>()

const emit = defineEmits<{ close: [] }>()

const workspaceAgents = useWorkspaceAgents(() => (props.open ? props.ctx : null))
const copilotThread = useAgentThread(() => (props.open ? props.ctx : null), {
  agent: workspaceAgents.selectedName,
  autoSelectLatest: true,
  returnTo: () => props.ctx.subPath,
})

const agentsUnavailable = computed(() => Boolean(props.integrations && !props.integrations.agents.available))

function sendPrompt(instruction: string): void {
  const lines: string[] = []
  if (props.agreement) {
    const ag = props.agreement
    lines.push(
      `Agreement: ${ag.metadata.name} (${ag.spec?.title ?? ''}, counterparty=${ag.spec?.counterparty ?? ''}, category=${ag.spec?.category ?? 'MSA'}, state=${ag.spec?.state ?? 'draft'}, value=${formatCents(ag.spec?.valueCents, ag.spec?.currency)})`,
    )
    if (ag.spec?.expiresAt) {
      lines.push(
        `Renewal terms: expires ${ag.spec.expiresAt}, autoRenew=${Boolean(ag.spec.autoRenew)}, notice=${ag.spec.renewalNoticeDays ?? 60}d, risk=${ag.status?.renewalRisk ?? 'none'}`,
      )
    }
    if (props.crmMatch) {
      lines.push(
        `CRM Account: ${props.crmMatch.account.displayName} (tier=${props.crmMatch.account.tier}, live ARR=$${props.crmMatch.liveARRDollars.toLocaleString('en-US')}, deals=${props.crmMatch.deals.length})`,
      )
    }
    if (props.invoicingMatch) {
      lines.push(
        `Invoicing AR: ${props.invoicingMatch.arStatus} (open=${formatCents(props.invoicingMatch.openBalanceCents, props.invoicingMatch.customer.currency)}, overdue=${props.invoicingMatch.overdueCount})`,
      )
    }
  } else if (props.overview) {
    lines.push(
      `Portfolio: ${props.overview.totalAgreements} agreements, active ACV ${formatCents(props.overview.totalActiveValueCents, 'USD')}, awaiting signature ${props.overview.awaitingSignature}, ACV at risk <=90d ${formatCents(props.overview.acvAtRiskCents, 'USD')}`,
    )
  }

  const prompt = lines.length > 0 ? `${instruction}\n\nContext:\n- ${lines.join('\n- ')}` : instruction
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
    class="ct-copilot-backdrop"
    @click.self="emit('close')"
  >
    <aside
      class="ct-copilot-drawer"
      role="dialog"
      aria-modal="true"
      aria-label="Legal and Deal-Desk Copilot"
    >
      <header class="ct-copilot-drawer__head">
        <div class="ct-copilot-drawer__title">
          <Scale :size="15" :stroke-width="2" aria-hidden="true" />
          <span>Legal Copilot</span>
          <span v-if="agreement?.metadata.name" class="ct-pill ct-mono ct-copilot-drawer__pill" :title="agreement.metadata.name">
            {{ agreement.metadata.name }}
          </span>
        </div>
        <button
          type="button"
          class="k-btn k-btn--ghost ct-btn-xs"
          aria-label="Close Legal Copilot"
          @click="emit('close')"
        >
          <X :size="14" aria-hidden="true" />
        </button>
      </header>

      <div v-if="agentsUnavailable" class="ct-copilot-unavailable">
        <Scale :size="24" :stroke-width="1.6" aria-hidden="true" />
        <h3>Agents add-on unavailable</h3>
        <p>
          Bind <code>agents.ai.railgrid.ai</code> in this workspace to enable the live Legal / Deal-Desk Copilot backed by the embedded <code>contract-ops</code> skill.
        </p>
      </div>

      <div v-else class="ct-copilot-drawer__body">
        <AgentThread
          :thread="copilotThread"
          :framed="false"
          :hide-host-overlay="true"
          placeholder="Ask Legal Copilot about clauses, renewal risk, CRM variance, or redlines…"
          empty-title="Legal / Deal-Desk Copilot"
          empty-description="Uses your live agreements, SHA-256 chain verification, renewal calendar, and the contract-ops skill."
        >
          <template #header>
            <div class="ct-copilot-pickers">
              <AgentPicker
                :agents="workspaceAgents.agents.value"
                v-model="workspaceAgents.selectedName.value"
              />
              <AgentSessionPicker :thread="copilotThread" />
            </div>
          </template>
          <template #empty="{ busy }">
            <div class="k-ai-thread__empty">
              <h2 class="k-ai-thread__empty-title">Accelerate deal desk &amp; renewals</h2>
              <div class="k-ai-chip-row k-ai-chip-row--centered">
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="sendPrompt('Review key clauses, liability caps, auto-renewal opt-out windows, and missing signatures. Highlight any commercial risks.')"
                >Review clauses &amp; risks</button>
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="sendPrompt('Analyze upcoming contract renewals within 90 days, rank ACV at risk, and draft proactive renewal outreach notes.')"
                >Renewal &amp; ACV-at-risk brief</button>
                <button
                  type="button"
                  class="k-ai-chip"
                  :disabled="busy"
                  @click="sendPrompt('Draft a concise executive redline summary ready to publish to Worksuite, including CRM ARR alignment and signature chain status.')"
                >Draft Worksuite redline</button>
              </div>
            </div>
          </template>
          <template #composer-before="{ busy }">
            <div v-if="copilotThread.messages.value.length" class="k-ai-chip-row">
              <button
                type="button"
                class="k-ai-chip"
                :disabled="busy"
                @click="sendPrompt('Verify signature chain integrity and summarize remaining execution blockers.')"
              >Verify execution readiness</button>
              <button
                type="button"
                class="k-ai-chip"
                :disabled="busy"
                @click="sendPrompt('Compare contract value against live CRM ARR and flag any Invoicing AR risk before renewal.')"
              >Check CRM &amp; AR alignment</button>
            </div>
          </template>
        </AgentThread>
      </div>
    </aside>
  </div>
</template>
