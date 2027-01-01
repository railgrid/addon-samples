<script setup lang="ts">
import AgentPicker from '@portal/agentkit/AgentPicker.vue'
import AgentSessionPicker from '@portal/agentkit/AgentSessionPicker.vue'
import AgentThread from '@portal/agentkit/AgentThread.vue'
import { useAgentThread, useWorkspaceAgents } from '@portal/agentkit/thread'
import { Bot, Sparkles, X } from 'lucide-vue-next'
import { computed, onBeforeUnmount, watch } from 'vue'
import type { InvoicingContext } from '../context'

const props = defineProps<{
  open: boolean
  ctx: InvoicingContext
  contextTitle?: string
  invoiceNumber?: string
  customerName?: string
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

const starters = computed(() => {
  if (props.invoiceNumber) {
    const label = props.customerName ? `${props.invoiceNumber} (${props.customerName})` : props.invoiceNumber
    return [
      `Summarize ${label} status, line items, and balance due`,
      `Draft a polite overdue reminder email for ${label}`,
      `Check payment history and aging risk on ${label}`,
    ]
  }
  return [
    'Summarize our A/R aging buckets and top overdue accounts',
    'Which customers owe the most past 30 days?',
    'Draft follow-up reminders for overdue open invoices',
  ]
})

function onKeydown(e: KeyboardEvent): void {
  if (e.key === 'Escape' && props.open) {
    e.preventDefault()
    e.stopPropagation()
    emit('close')
  }
}

watch(
  () => props.open,
  isOpen => {
    if (isOpen) {
      window.addEventListener('keydown', onKeydown, true)
    } else {
      window.removeEventListener('keydown', onKeydown, true)
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown, true)
})
</script>

<template>
  <Teleport to="body">
    <div v-if="open" class="iv-copilot-backdrop" @click="emit('close')" />
    <aside
      v-if="open"
      class="iv-copilot-drawer"
      role="dialog"
      aria-modal="false"
      aria-label="AR Collections Copilot"
    >
      <div class="iv-copilot-drawer__top">
        <div class="iv-copilot-drawer__title-group">
          <Sparkles :size="15" class="iv-copilot-drawer__icon" />
          <div class="iv-copilot-drawer__titles">
            <span class="iv-copilot-drawer__title">AR Collections Copilot</span>
            <span v-if="contextTitle" class="iv-copilot-drawer__subtitle">{{ contextTitle }}</span>
          </div>
        </div>
        <button
          class="k-btn k-btn--text iv-copilot-drawer__close"
          type="button"
          aria-label="Close AR Collections Copilot"
          @click="emit('close')"
        >
          <X :size="16" />
        </button>
      </div>

      <div v-if="workspaceAgents.error.value && !workspaceAgents.agents.value.length" class="iv-copilot-drawer__empty">
        <Bot :size="26" class="iv-copilot-drawer__empty-icon" />
        <p class="iv-copilot-drawer__empty-title">Agents not available</p>
        <p class="iv-copilot-drawer__empty-text">
          Bind the optional <code>agents</code> add-on in this workspace to chat with the AR Collections Copilot.
        </p>
      </div>

      <div v-else class="iv-copilot-drawer__thread">
        <AgentThread
          :thread="thread"
          :framed="false"
          :full-bleed="false"
          :hide-host-overlay="false"
          placeholder="Ask about receivables, aging, or payment reminders…"
        >
          <template #header>
            <div class="iv-copilot-drawer__controls">
              <AgentPicker
                v-model="workspaceAgents.selectedName.value"
                :agents="workspaceAgents.agents.value"
                :loading="workspaceAgents.loading.value"
                placeholder="Select agent"
                align="start"
              />
              <AgentSessionPicker
                :thread="thread"
                align="end"
              />
            </div>
          </template>

          <template #empty="{ send, busy }">
            <div class="k-ai-thread__empty">
              <h3 class="k-ai-thread__empty-title">Collections &amp; Billing Assistant</h3>
              <p class="iv-copilot-drawer__empty-hint">
                Ask about overdue balances, aging trends, or draft customer remittance emails.
              </p>
              <div class="k-ai-chip-row k-ai-chip-row--centered">
                <button
                  v-for="prompt in starters"
                  :key="prompt"
                  class="k-ai-chip"
                  type="button"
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
                class="k-ai-chip"
                type="button"
                :disabled="busy"
                @click="send('Summarize as a concise table with exact totals')"
              >
                Summarize as table
              </button>
              <button
                class="k-ai-chip"
                type="button"
                :disabled="busy"
                @click="send('Draft a polite follow-up email with remittance details')"
              >
                Draft reminder
              </button>
            </div>
          </template>
        </AgentThread>
      </div>
    </aside>
  </Teleport>
</template>
