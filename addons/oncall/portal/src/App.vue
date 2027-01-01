<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { oncallAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type OnCallContext } from './context'
import { parseRoute } from './routes'
import ConnectionDetail from './views/ConnectionDetail.vue'
import ConnectionList from './views/ConnectionList.vue'
import IncidentCreate from './views/IncidentCreate.vue'
import IncidentDetail from './views/IncidentDetail.vue'
import IncidentList from './views/IncidentList.vue'

const props = defineProps<{ ctx: OnCallContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? oncallAPI(props.ctx) : null))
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
      if (event.resource !== 'incidents' && event.resource !== 'oncallconnections') return false
      cited.value = { ...event }
      if (event.resource === 'incidents') {
        return route.value.page === 'incident-detail' && route.value.name === event.name
      }
      return route.value.page === 'connection-detail' && route.value.name === event.name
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
  <div class="oc-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage on-call incidents and connections.</p>
    <template v-else>
      <IncidentCreate
        v-if="route.page === 'incident-create'"
        :key="`${workspaceKey}:incident-create`"
        :api="api"
        :href="href"
        :go="go"
      />
      <IncidentDetail
        v-else-if="route.page === 'incident-detail'"
        :key="`${workspaceKey}:incident:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <ConnectionDetail
        v-else-if="route.page === 'connection-detail'"
        :key="`${workspaceKey}:connection:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <ConnectionList
        v-else-if="route.page === 'connections'"
        :key="`${workspaceKey}:connections`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <IncidentList
        v-else
        :key="`${workspaceKey}:incidents`"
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
