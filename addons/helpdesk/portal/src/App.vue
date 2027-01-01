<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { helpdeskAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type HelpdeskContext } from './context'
import { parseRoute, routePath } from './routes'
import InboxView from './views/InboxView.vue'
import MetricsView from './views/MetricsView.vue'
import QueuesAndMacrosView from './views/QueuesAndMacrosView.vue'
import TicketDetailView from './views/TicketDetailView.vue'

const props = defineProps<{ ctx: HelpdeskContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? helpdeskAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')
const isFullBleed = computed(() => Boolean(props.ctx && api.value && route.value.page === 'inbox'))

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}

watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource') return false
      if (
        event.resource !== 'tickets' &&
        event.resource !== 'supportqueues' &&
        event.resource !== 'replymacros'
      ) {
        return false
      }
      cited.value = { ...event }
      if (event.resource === 'tickets') {
        return route.value.page === 'ticket' && route.value.name === event.name
      }
      if (event.resource === 'supportqueues') {
        return route.value.page === 'queues' && route.value.name === event.name
      }
      return route.value.page === 'macros' && route.value.name === event.name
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
  <div
    class="helpdesk-app"
    :class="isFullBleed ? 'helpdesk-app--fullbleed' : 'helpdesk-app--framed'"
  >
    <p v-if="!ctx || !api" class="k-resource-page__subtitle" style="padding: 20px;">
      Select a workspace to open the Helpdesk Console.
    </p>
    <template v-else>
      <TicketDetailView
        v-if="route.page === 'ticket'"
        :key="`${workspaceKey}:ticket:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <MetricsView
        v-else-if="route.page === 'metrics'"
        :key="`${workspaceKey}:metrics`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <QueuesAndMacrosView
        v-else-if="route.page === 'queues' || route.page === 'macros'"
        :key="`${workspaceKey}:${route.page}`"
        :api="api"
        :ctx="ctx"
        :section="route.page"
        :selected-name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <InboxView
        v-else
        :key="`${workspaceKey}:${routePath({ page: 'inbox' })}`"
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
