<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { flagsAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type FlagsContext } from './context'
import { parseRoute } from './routes'
import FlagCreate from './views/FlagCreate.vue'
import FlagDetail from './views/FlagDetail.vue'
import FlagList from './views/FlagList.vue'

const props = defineProps<{ ctx: FlagsContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? flagsAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'flags') return false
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
  <div class="fl-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage its feature flags.</p>
    <template v-else>
      <FlagCreate v-if="route.page === 'create'" :key="`${workspaceKey}:new`" :api="api" :href="href" :go="go" />
      <FlagDetail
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
      <FlagList v-else :key="`${workspaceKey}:list`" :api="api" :ctx="ctx" :href="href" :go="go" />
    </template>
    <ConfirmDialog />
    <ToastHost owner="fallback" />
  </div>
</template>
