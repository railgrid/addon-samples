<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { marketRadarAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type MarketRadarContext } from './context'
import { parseRoute } from './routes'
import FeedDigest from './views/FeedDigest.vue'
import WatchSourceDetail from './views/WatchSourceDetail.vue'
import WatchSourceForm from './views/WatchSourceForm.vue'
import WatchSourceList from './views/WatchSourceList.vue'

const props = defineProps<{ ctx: MarketRadarContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? marketRadarAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'watchsources') return false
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
  <div class="mr-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to open Market Radar.</p>
    <template v-else>
      <WatchSourceForm
        v-if="route.page === 'create'"
        :key="`${workspaceKey}:new`"
        mode="create"
        :api="api"
        :href="href"
        :go="go"
      />
      <WatchSourceForm
        v-else-if="route.page === 'edit'"
        :key="`${workspaceKey}:edit:${route.name}`"
        mode="edit"
        :name="route.name"
        :api="api"
        :href="href"
        :go="go"
      />
      <WatchSourceDetail
        v-else-if="route.page === 'detail'"
        :key="`${workspaceKey}:detail:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <WatchSourceList
        v-else-if="route.page === 'sources'"
        :key="`${workspaceKey}:sources`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <FeedDigest
        v-else
        :key="`${workspaceKey}:digest`"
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
