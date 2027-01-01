<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { experimentsAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type ExperimentsContext } from './context'
import { parseRoute } from './routes'
import ExperimentDetail from './views/ExperimentDetail.vue'
import ExperimentsList from './views/ExperimentsList.vue'
import MetricsList from './views/MetricsList.vue'

const props = defineProps<{ ctx: ExperimentsContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? experimentsAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'experiments') return false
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
  <div class="xp-app">
    <p v-if="!ctx || !api" class="xp-subtitle">Select a workspace to manage experiments and metrics.</p>
    <template v-else>
      <nav class="xp-tabs" aria-label="Experiments navigation">
        <a
          :href="href('experiments')"
          class="k-btn"
          :class="route.page !== 'metrics' ? 'k-btn--primary' : 'k-btn--ghost'"
          :aria-current="route.page !== 'metrics' ? 'page' : undefined"
          @click="go('experiments', $event)"
        >
          Experiments
        </a>
        <a
          :href="href('metrics')"
          class="k-btn"
          :class="route.page === 'metrics' ? 'k-btn--primary' : 'k-btn--ghost'"
          :aria-current="route.page === 'metrics' ? 'page' : undefined"
          @click="go('metrics', $event)"
        >
          Metrics
        </a>
      </nav>

      <ExperimentDetail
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
      <MetricsList
        v-else-if="route.page === 'metrics'"
        :key="`${workspaceKey}:metrics`"
        :api="api"
        :ctx="ctx"
      />
      <ExperimentsList
        v-else
        :key="`${workspaceKey}:experiments`"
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
