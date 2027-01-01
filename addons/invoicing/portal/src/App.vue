<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { BarChart3, Bot, Building2, FileSignature, FileText, Sparkles } from 'lucide-vue-next'
import { computed, onScopeDispose, ref, watch } from 'vue'
import type { IntegrationsResponse } from './addon'
import { invoicingAPI } from './api'
import CollectionsCopilotDrawer from './components/CollectionsCopilotDrawer.vue'
import { subscribeAssistant, type AssistantEvent, type InvoicingContext } from './context'
import {
  probeContracts,
  probeCRM,
  type ContractsProbeResult,
  type CRMProbeResult,
} from './lib/railgridIntegrations'
import { parseRoute } from './routes'
import AgingView from './views/AgingView.vue'
import InvoiceDetailView from './views/InvoiceDetailView.vue'
import InvoicesView from './views/InvoicesView.vue'

const props = defineProps<{ ctx: InvoicingContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? invoicingAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

const integrations = ref<IntegrationsResponse | null>(null)
const crm = ref<CRMProbeResult>({ available: false, accounts: [], contacts: [], deals: [] })
const contracts = ref<ContractsProbeResult>({ available: false, agreements: [] })

const copilotOpen = ref(false)
const copilotContext = ref<{ title?: string; invoiceNumber?: string; customerName?: string }>({})

function publishCurrentViewState(): void {
  const ctx = props.ctx
  if (!ctx || typeof ctx.publishViewState !== 'function') return
  const mode = route.value.page === 'detail' ? 'invoice-detail' : route.value.page
  if (ctx.viewStateSkillTags) {
    ctx.publishViewState({ mode, skillTags: ['invoicing', 'billing'] })
  } else {
    ctx.publishViewState({ mode })
  }
}

watch([() => props.ctx, route], () => publishCurrentViewState(), { immediate: true })

async function loadIntegrations(): Promise<void> {
  const ctx = props.ctx
  const client = api.value
  if (!ctx || !client) {
    integrations.value = null
    crm.value = { available: false, accounts: [], contacts: [], deals: [] }
    contracts.value = { available: false, agreements: [] }
    return
  }
  const [platformRes, crmRes, contractsRes] = await Promise.all([
    client.integrations().catch(() => ({
      worksuite: { available: false, libraryCount: 0, documentCount: 0, libraries: [], documents: [] },
      agents: { available: false, agentCount: 0, runCount: 0, agents: [] },
    })),
    probeCRM(ctx),
    probeContracts(ctx),
  ])
  if (props.ctx?.cluster !== ctx.cluster) return
  integrations.value = platformRes
  crm.value = crmRes
  contracts.value = contractsRes
}

watch(workspaceKey, () => {
  resolveConfirm(false)
  copilotOpen.value = false
  copilotContext.value = {}
  void loadIntegrations()
}, { immediate: true })

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'invoices') return false
      cited.value = { ...event }
      return route.value.page === 'detail' && route.value.name === event.name
    })
  },
  { immediate: true },
)
onScopeDispose(() => {
  unsubscribe()
  props.ctx?.publishViewState?.(null)
})

function href(path: string): string | undefined {
  const ctx = props.ctx
  return ctx ? addonTargetHref(ctx, { addon: ctx.addon, path }) : undefined
}

function go(path: string, event?: MouseEvent, options?: { replace?: boolean }): void {
  if (event) {
    if (!isPlainClick(event)) return
    event.preventDefault()
  }
  props.ctx?.navigate(path, options)
}

function openCopilot(meta?: { title?: string; invoiceNumber?: string; customerName?: string }): void {
  copilotContext.value = meta ?? {}
  copilotOpen.value = true
}

const worksuiteStatus = computed(() => integrations.value?.worksuite)
const agentsStatus = computed(() => integrations.value?.agents)
</script>

<template>
  <div class="iv-app">
    <p v-if="!ctx || !api" class="iv-subtitle">Select a workspace to manage invoices and accounts receivable.</p>
    <template v-else>
      <div class="iv-topbar iv-no-print">
        <nav class="iv-tabs" aria-label="Invoicing navigation">
          <a
            class="iv-tab"
            :class="{ 'iv-tab--active': route.page === 'invoices' || route.page === 'detail' }"
            :href="href('invoices')"
            @click="go('invoices', $event)"
          >
            <FileText :size="15" />
            Invoices
          </a>
          <a
            class="iv-tab"
            :class="{ 'iv-tab--active': route.page === 'aging' }"
            :href="href('aging')"
            @click="go('aging', $event)"
          >
            <BarChart3 :size="15" />
            A/R Aging
          </a>
        </nav>

        <div class="iv-connected-bar" aria-label="Connected apps">
          <span
            class="iv-conn-pill"
            :class="{ 'iv-conn-pill--on': worksuiteStatus?.available }"
            :title="worksuiteStatus?.available ? `Worksuite connected (${worksuiteStatus.documentCount} docs)` : (worksuiteStatus?.reason || 'Worksuite not bound')"
          >
            <span class="iv-conn-dot" :class="{ 'iv-conn-dot--on': worksuiteStatus?.available }" />
            <FileText :size="12" />
            <span>Worksuite</span>
            <span v-if="worksuiteStatus?.available" class="iv-conn-count">{{ worksuiteStatus.documentCount }}</span>
          </span>

          <span
            class="iv-conn-pill"
            :class="{ 'iv-conn-pill--on': crm.available }"
            :title="crm.available ? `CRM connected (${crm.accounts.length} accounts)` : (crm.reason || 'CRM not bound')"
          >
            <span class="iv-conn-dot" :class="{ 'iv-conn-dot--on': crm.available }" />
            <Building2 :size="12" />
            <span>CRM</span>
            <span v-if="crm.available" class="iv-conn-count">{{ crm.accounts.length }}</span>
          </span>

          <span
            class="iv-conn-pill"
            :class="{ 'iv-conn-pill--on': contracts.available }"
            :title="contracts.available ? `Contracts connected (${contracts.agreements.length} agreements)` : (contracts.reason || 'Contracts not bound')"
          >
            <span class="iv-conn-dot" :class="{ 'iv-conn-dot--on': contracts.available }" />
            <FileSignature :size="12" />
            <span>Contracts</span>
            <span v-if="contracts.available" class="iv-conn-count">{{ contracts.agreements.length }}</span>
          </span>

          <button
            class="iv-conn-pill iv-conn-pill--action"
            :class="{ 'iv-conn-pill--on': agentsStatus?.available }"
            type="button"
            :title="agentsStatus?.available ? 'Open AR Collections Copilot' : 'Agents not bound in this workspace'"
            @click="openCopilot(route.page === 'detail' ? copilotContext : { title: route.page === 'aging' ? 'A/R Aging Review' : 'Invoices Overview' })"
          >
            <span class="iv-conn-dot" :class="{ 'iv-conn-dot--on': agentsStatus?.available }" />
            <Bot v-if="!agentsStatus?.available" :size="12" />
            <Sparkles v-else :size="12" />
            <span>Copilot</span>
          </button>
        </div>
      </div>

      <InvoiceDetailView
        v-if="route.page === 'detail'"
        :key="`${workspaceKey}:detail:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :crm="crm"
        :contracts="contracts"
        :worksuite-available="Boolean(worksuiteStatus?.available)"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
        @open-copilot="openCopilot"
      />
      <AgingView
        v-else-if="route.page === 'aging'"
        :key="`${workspaceKey}:aging`"
        :api="api"
        :ctx="ctx"
        :crm="crm"
        :href="href"
        :go="go"
        @open-copilot="openCopilot"
      />
      <InvoicesView
        v-else
        :key="`${workspaceKey}:invoices`"
        :api="api"
        :ctx="ctx"
        :crm="crm"
        :contracts="contracts"
        :href="href"
        :go="go"
        @open-copilot="openCopilot"
      />

      <CollectionsCopilotDrawer
        :open="copilotOpen"
        :ctx="ctx"
        :context-title="copilotContext.title"
        :invoice-number="copilotContext.invoiceNumber"
        :customer-name="copilotContext.customerName"
        @close="copilotOpen = false"
      />
    </template>
    <ConfirmDialog />
    <ToastHost owner="fallback" />
  </div>
</template>
