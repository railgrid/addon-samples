<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { observabilityAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type ObservabilityContext } from './context'
import { parseRoute } from './routes'
import ObservabilityOverview from './views/ObservabilityOverview.vue'
import SilenceDetail from './views/SilenceDetail.vue'
import SilencesAndSources from './views/SilencesAndSources.vue'
import SourceCreate from './views/SourceCreate.vue'
import SourceDetail from './views/SourceDetail.vue'

const props = defineProps<{ ctx: ObservabilityContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? observabilityAPI(props.ctx) : null))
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
      if (event.resource !== 'telemetrysources' && event.resource !== 'silencerequests') return false
      cited.value = { ...event }
      if (event.resource === 'telemetrysources') {
        return route.value.page === 'source-detail' && route.value.name === event.name
      }
      return route.value.page === 'silence-detail' && route.value.name === event.name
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
  <div class="obs-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to inspect observability monitors and silences.</p>
    <template v-else>
      <SourceCreate
        v-if="route.page === 'source-create'"
        :key="`${workspaceKey}:source-create`"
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
      <SilenceDetail
        v-else-if="route.page === 'silence-detail'"
        :key="`${workspaceKey}:silence:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <SilencesAndSources
        v-else-if="route.page === 'silences'"
        :key="`${workspaceKey}:silences`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <ObservabilityOverview
        v-else
        :key="`${workspaceKey}:observability`"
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
