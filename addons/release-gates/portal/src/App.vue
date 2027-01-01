<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { releaseGatesAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type ReleaseGatesContext } from './context'
import { parseRoute } from './routes'
import FreezeDetailView from './views/FreezeDetailView.vue'
import OverrideDetailView from './views/OverrideDetailView.vue'
import OverridesView from './views/OverridesView.vue'
import ReleaseGatesView from './views/ReleaseGatesView.vue'

const props = defineProps<{ ctx: ReleaseGatesContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? releaseGatesAPI(props.ctx) : null))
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
      if (event.resource === 'freezewindows') {
        cited.value = { ...event }
        return route.value.page === 'freeze-detail' && route.value.name === event.name
      }
      if (event.resource === 'deployoverrides') {
        cited.value = { ...event }
        return route.value.page === 'override-detail' && route.value.name === event.name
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
  <div class="rg-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage release gates.</p>
    <template v-else>
      <FreezeDetailView
        v-if="route.page === 'freeze-detail'"
        :key="`${workspaceKey}:fw:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <OverrideDetailView
        v-else-if="route.page === 'override-detail'"
        :key="`${workspaceKey}:ovr:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <OverridesView
        v-else-if="route.page === 'overrides'"
        :key="`${workspaceKey}:overrides`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <ReleaseGatesView
        v-else
        :key="`${workspaceKey}:gates`"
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
