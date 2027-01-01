<script setup lang="ts">
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { webhookRouterAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type WebhookRouterContext } from './context'
import { parseRoute } from './routes'
import DeliveriesView from './views/DeliveriesView.vue'
import EndpointCreate from './views/EndpointCreate.vue'
import EndpointDetail from './views/EndpointDetail.vue'
import EndpointList from './views/EndpointList.vue'

const props = defineProps<{ ctx: WebhookRouterContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? webhookRouterAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'webhookendpoints') return false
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
  <div class="wr-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to inspect webhook deliveries and endpoints.</p>
    <template v-else>
      <EndpointCreate
        v-if="route.page === 'create'"
        :key="`${workspaceKey}:new`"
        :api="api"
        :href="href"
        :go="go"
      />
      <EndpointDetail
        v-else-if="route.page === 'detail'"
        :key="`${workspaceKey}:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <EndpointList
        v-else-if="route.page === 'list'"
        :key="`${workspaceKey}:list`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <DeliveriesView
        v-else
        :key="`${workspaceKey}:deliveries`"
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
