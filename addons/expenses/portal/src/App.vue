<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { Bot, ReceiptText, ShieldCheck } from 'lucide-vue-next'
import { computed, onBeforeUnmount, onScopeDispose, ref, watch } from 'vue'
import type { IntegrationsResponse } from './addon'
import { expensesAPI } from './api'
import CopilotDrawer from './components/CopilotDrawer.vue'
import { subscribeAssistant, type AssistantEvent, type ExpensesContext } from './context'
import {
  fetchCompanionApprovals,
  fetchCompanionVendors,
  type CompanionApproval,
  type CompanionResult,
  type CompanionVendor,
} from './lib/railgridIntegrations'
import { parseRoute } from './routes'
import PoliciesView from './views/PoliciesView.vue'
import ReportDetail from './views/ReportDetail.vue'
import ReportList from './views/ReportList.vue'

const props = defineProps<{ ctx: ExpensesContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? expensesAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

const copilotOpen = ref(false)
const integrations = ref<IntegrationsResponse | null>(null)
const companionApprovals = ref<CompanionResult<CompanionApproval> | null>(null)
const companionVendors = ref<CompanionResult<CompanionVendor> | null>(null)

async function loadIntegrations(): Promise<void> {
  const ctx = props.ctx
  const client = api.value
  if (!ctx || !client) {
    integrations.value = null
    companionApprovals.value = null
    companionVendors.value = null
    return
  }
  const [platform, approvals, vendors] = await Promise.all([
    client.integrations().catch(() => ({
      worksuite: { available: false, count: 0, reason: 'Integrations probe unavailable' },
      agents: { available: false, count: 0, reason: 'Integrations probe unavailable' },
    })),
    fetchCompanionApprovals(ctx),
    fetchCompanionVendors(ctx),
  ])
  if (props.ctx?.cluster === ctx.cluster) {
    integrations.value = platform
    companionApprovals.value = approvals
    companionVendors.value = vendors
  }
}

watch(workspaceKey, () => {
  resolveConfirm(false)
  copilotOpen.value = false
  void loadIntegrations()
}, { immediate: true })

function publishState(): void {
  const ctx = props.ctx
  if (!ctx || typeof ctx.publishViewState !== 'function') return
  const mode = route.value.page === 'detail'
    ? 'report-detail'
    : route.value.page === 'policies'
      ? 'policies-analytics'
      : 'reports-list'
  if (ctx.viewStateSkillTags === true) {
    ctx.publishViewState({ mode, skillTags: ['expenses', 'finance'] })
  } else {
    ctx.publishViewState({ mode })
  }
}

watch([() => props.ctx, () => route.value.page], publishState, { immediate: true })
onBeforeUnmount(() => {
  props.ctx?.publishViewState?.(null)
})

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'expensereports') return false
      cited.value = { ...event }
      return route.value.page === 'detail' && route.value.name === event.name
    })
  },
  { immediate: true },
)
onScopeDispose(() => unsubscribe())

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
</script>

<template>
  <div class="ex-app">
    <p v-if="!ctx || !api" class="ex-subtitle">Select a workspace to manage expenses.</p>
    <template v-else>
      <nav class="ex-nav" aria-label="Expenses navigation">
        <div class="ex-nav__links">
          <a
            class="ex-nav__link"
            :class="{ 'ex-nav__link--active': route.page === 'reports' || route.page === 'detail' }"
            :href="href('reports')"
            @click="go('reports', $event)"
          >
            <ReceiptText :size="15" aria-hidden="true" />
            Reports
          </a>
          <a
            class="ex-nav__link"
            :class="{ 'ex-nav__link--active': route.page === 'policies' }"
            :href="href('policies')"
            @click="go('policies', $event)"
          >
            <ShieldCheck :size="15" aria-hidden="true" />
            Policies &amp; Spend
          </a>
        </div>
        <button
          type="button"
          class="k-btn k-btn--ghost ex-copilot-trigger"
          @click="copilotOpen = true"
        >
          <Bot :size="14" aria-hidden="true" />
          Controller Copilot
        </button>
      </nav>

      <ReportDetail
        v-if="route.page === 'detail'"
        :key="`${workspaceKey}:detail:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        :integrations="integrations"
        :approvals="companionApprovals"
        :vendors="companionVendors"
        @dismiss-cited="cited = null"
      />
      <PoliciesView
        v-else-if="route.page === 'policies'"
        :key="`${workspaceKey}:policies`"
        :api="api"
        :ctx="ctx"
        :focus="route.focus"
        :integrations="integrations"
        :approvals="companionApprovals"
        :vendors="companionVendors"
      />
      <ReportList
        v-else
        :key="`${workspaceKey}:reports`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
        :integrations="integrations"
        :approvals="companionApprovals"
        :vendors="companionVendors"
      />

      <CopilotDrawer
        :open="copilotOpen"
        :ctx="ctx"
        :report-name="route.page === 'detail' ? route.name : undefined"
        @close="copilotOpen = false"
      />
    </template>
    <ConfirmDialog />
    <ToastHost owner="fallback" />
  </div>
</template>
