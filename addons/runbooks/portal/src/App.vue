<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { runbooksAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type RunbooksContext } from './context'
import { parseRoute } from './routes'
import CatalogView from './views/CatalogView.vue'
import ExecutionView from './views/ExecutionView.vue'
import HistoryView from './views/HistoryView.vue'

const props = defineProps<{ ctx: RunbooksContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? runbooksAPI(props.ctx) : null))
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
      if (event.resource !== 'runbooks' && event.resource !== 'runbookexecutions') return false
      cited.value = { ...event }
      return (
        (event.resource === 'runbookexecutions' && route.value.page === 'execution' && route.value.name === event.name) ||
        (event.resource === 'runbooks' && route.value.page === 'catalog' && route.value.runbook === event.name)
      )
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
  <div class="rb-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage operational runbooks.</p>
    <template v-else>
      <ExecutionView
        v-if="route.page === 'execution'"
        :key="`${workspaceKey}:exec:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <HistoryView
        v-else-if="route.page === 'history'"
        :key="`${workspaceKey}:history`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <CatalogView
        v-else
        :key="`${workspaceKey}:catalog`"
        :api="api"
        :ctx="ctx"
        :focus-runbook="route.runbook"
        :href="href"
        :go="go"
      />
    </template>
    <ConfirmDialog />
    <ToastHost owner="fallback" />
  </div>
</template>
