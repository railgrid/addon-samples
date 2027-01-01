<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { stripeOpsAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type StripeOpsContext } from './context'
import { parseRoute } from './routes'
import ConnectionCreate from './views/ConnectionCreate.vue'
import ConnectionsView from './views/ConnectionsView.vue'
import RefundCreate from './views/RefundCreate.vue'
import RefundDetail from './views/RefundDetail.vue'
import RefundList from './views/RefundList.vue'

const props = defineProps<{ ctx: StripeOpsContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? stripeOpsAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}

watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource') return false
      if (event.resource !== 'refundrequests' && event.resource !== 'stripeconnections') return false
      cited.value = { ...event }
      if (event.resource === 'refundrequests') {
        return route.value.page === 'refund-detail' && route.value.name === event.name
      }
      return route.value.page === 'connections' && route.value.selected === event.name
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
  <div class="so-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage Stripe connections and refund approvals.</p>
    <template v-else>
      <RefundCreate
        v-if="route.page === 'refund-create'"
        :key="`${workspaceKey}:refunds:new`"
        :api="api"
        :ctx="ctx"
        :prefill="route.prefill"
        :href="href"
        :go="go"
      />
      <RefundDetail
        v-else-if="route.page === 'refund-detail'"
        :key="`${workspaceKey}:refunds:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <ConnectionCreate
        v-else-if="route.page === 'connection-create'"
        :key="`${workspaceKey}:connections:new`"
        :api="api"
        :href="href"
        :go="go"
      />
      <ConnectionsView
        v-else-if="route.page === 'connections'"
        :key="`${workspaceKey}:connections`"
        :api="api"
        :ctx="ctx"
        :selected="route.selected"
        :href="href"
        :go="go"
      />
      <RefundList
        v-else
        :key="`${workspaceKey}:refunds`"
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
