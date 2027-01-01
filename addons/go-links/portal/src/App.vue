<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { goLinksAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type GoLinksContext } from './context'
import { parseRoute } from './routes'
import AnalyticsView from './views/AnalyticsView.vue'
import LinkDetailView from './views/LinkDetailView.vue'
import LinksView from './views/LinksView.vue'

const props = defineProps<{ ctx: GoLinksContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? goLinksAPI(props.ctx) : null))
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
      if (event.resource !== 'shortlinks' && event.resource !== 'linkcollections') return false
      cited.value = { ...event }
      return event.resource === 'shortlinks' && route.value.page === 'detail' && route.value.name === event.name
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
  <div class="gl-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage go-links.</p>
    <template v-else>
      <LinkDetailView
        v-if="route.page === 'detail'"
        :key="`${workspaceKey}:detail:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <AnalyticsView
        v-else-if="route.page === 'analytics'"
        :key="`${workspaceKey}:analytics:${route.collection ?? ''}`"
        :api="api"
        :ctx="ctx"
        :initial-collection="route.collection"
        :href="href"
        :go="go"
      />
      <LinksView
        v-else
        :key="`${workspaceKey}:links`"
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
