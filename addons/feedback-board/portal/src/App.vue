<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { feedbackAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type FeedbackContext } from './context'
import { parseRoute } from './routes'
import BoardsView from './views/BoardsView.vue'
import LeaderboardView from './views/LeaderboardView.vue'
import RequestDetailView from './views/RequestDetailView.vue'
import RoadmapView from './views/RoadmapView.vue'

const props = defineProps<{ ctx: FeedbackContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? feedbackAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'featurerequests') return false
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
  <div class="fb-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to open the Feedback Board.</p>
    <template v-else>
      <RequestDetailView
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
      <RoadmapView
        v-else-if="route.page === 'roadmap'"
        :key="`${workspaceKey}:roadmap`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <BoardsView
        v-else-if="route.page === 'boards'"
        :key="`${workspaceKey}:boards`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <LeaderboardView
        v-else
        :key="`${workspaceKey}:leaderboard`"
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
