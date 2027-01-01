<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { Inbox, ShieldCheck } from 'lucide-vue-next'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { approvalsAPI } from './api'
import { subscribeAssistant, type ApprovalsContext, type AssistantEvent } from './context'
import { parseRoute } from './routes'
import InboxView from './views/InboxView.vue'
import PoliciesView from './views/PoliciesView.vue'
import RequestDetailView from './views/RequestDetailView.vue'

const props = defineProps<{ ctx: ApprovalsContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? approvalsAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'approvalrequests') return false
      cited.value = { ...event }
      return route.value.page === 'request' && route.value.name === event.name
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
  <div class="ap-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage approvals.</p>
    <template v-else>
      <nav v-if="route.page !== 'request'" class="ap-nav-tabs" aria-label="Approvals navigation">
        <a
          class="ap-nav-tab"
          :class="{ 'ap-nav-tab--active': route.page === 'inbox' }"
          :href="href('inbox')"
          @click="go('inbox', $event)"
        >
          <Inbox :size="14" aria-hidden="true" />
          Inbox
        </a>
        <a
          class="ap-nav-tab"
          :class="{ 'ap-nav-tab--active': route.page === 'policies' }"
          :href="href('policies')"
          @click="go('policies', $event)"
        >
          <ShieldCheck :size="14" aria-hidden="true" />
          Policies
        </a>
      </nav>

      <RequestDetailView
        v-if="route.page === 'request'"
        :key="`${workspaceKey}:req:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <PoliciesView
        v-else-if="route.page === 'policies'"
        :key="`${workspaceKey}:policies:${route.focusName ?? ''}`"
        :api="api"
        :ctx="ctx"
        :focus-name="route.focusName"
        :href="href"
        :go="go"
      />
      <InboxView
        v-else
        :key="`${workspaceKey}:inbox`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
    </template>
    <ConfirmDialog />
    <ToastHost owner="fallback" />
  </div>
</template>
