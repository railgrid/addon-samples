<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { analyticsAPI } from './api'
import { subscribeAssistant, type AnalyticsContext, type AssistantEvent } from './context'
import { parseRoute } from './routes'
import InsightCreate from './views/InsightCreate.vue'
import InsightDetail from './views/InsightDetail.vue'
import InsightsOverview from './views/InsightsOverview.vue'
import SourceCreate from './views/SourceCreate.vue'
import SourceDetail from './views/SourceDetail.vue'
import SourcesView from './views/SourcesView.vue'

const props = defineProps<{ ctx: AnalyticsContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? analyticsAPI(props.ctx) : null))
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
      if (event.resource !== 'savedinsights' && event.resource !== 'analyticssources') return false
      cited.value = { ...event }
      if (event.resource === 'savedinsights' && route.value.page === 'insight-detail' && route.value.name === event.name) {
        return true
      }
      if (event.resource === 'analyticssources' && route.value.page === 'source-detail' && route.value.name === event.name) {
        return true
      }
      return false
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
  <div class="an-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to inspect product analytics.</p>
    <template v-else>
      <SourceCreate
        v-if="route.page === 'source-create'"
        :key="`${workspaceKey}:source-new`"
        :api="api"
        :href="href"
        :go="go"
      />
      <SourceDetail
        v-else-if="route.page === 'source-detail'"
        :key="`${workspaceKey}:source:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <InsightCreate
        v-else-if="route.page === 'insight-create'"
        :key="`${workspaceKey}:insight-new`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <InsightDetail
        v-else-if="route.page === 'insight-detail'"
        :key="`${workspaceKey}:insight:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <SourcesView
        v-else-if="route.page === 'sources'"
        :key="`${workspaceKey}:sources`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <InsightsOverview
        v-else
        :key="`${workspaceKey}:insights`"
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
