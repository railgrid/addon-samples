<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { okrsAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type OKRsContext } from './context'
import { parseRoute } from './routes'
import AlignmentView from './views/AlignmentView.vue'
import CyclesView from './views/CyclesView.vue'
import ObjectiveDetailView from './views/ObjectiveDetailView.vue'

const props = defineProps<{ ctx: OKRsContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? okrsAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'objectives') return false
      cited.value = { ...event }
      return route.value.page === 'objective' && route.value.name === event.name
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
  <div class="ok-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage OKRs.</p>
    <template v-else>
      <ObjectiveDetailView
        v-if="route.page === 'objective'"
        :key="`${workspaceKey}:obj:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <CyclesView
        v-else-if="route.page === 'cycles'"
        :key="`${workspaceKey}:cycles`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <AlignmentView
        v-else
        :key="`${workspaceKey}:alignment`"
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
