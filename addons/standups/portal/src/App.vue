<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { standupsAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type StandupsContext } from './context'
import { parseRoute } from './routes'
import BlockersDigest from './views/BlockersDigest.vue'
import StandupsHome from './views/StandupsHome.vue'
import TeamDetail from './views/TeamDetail.vue'

const props = defineProps<{ ctx: StandupsContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? standupsAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'standupteams') return false
      cited.value = { ...event }
      return route.value.page === 'team' && route.value.name === event.name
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
  <div class="su-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to open Standups.</p>
    <template v-else>
      <TeamDetail
        v-if="route.page === 'team'"
        :key="`${workspaceKey}:team:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <BlockersDigest
        v-else-if="route.page === 'blockers'"
        :key="`${workspaceKey}:blockers`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <StandupsHome
        v-else
        :key="`${workspaceKey}:standups`"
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
