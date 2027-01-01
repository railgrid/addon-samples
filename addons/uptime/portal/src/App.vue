<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { Activity, ShieldAlert } from 'lucide-vue-next'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { uptimeAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type UptimeContext } from './context'
import { parseRoute } from './routes'
import MonitorDetailView from './views/MonitorDetailView.vue'
import MonitorListView from './views/MonitorListView.vue'
import PoliciesAndMaintenanceView from './views/PoliciesAndMaintenanceView.vue'

const props = defineProps<{ ctx: UptimeContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? uptimeAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'uptimemonitors') return false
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
  <div class="up-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage uptime monitors.</p>
    <template v-else>
      <nav v-if="route.page !== 'detail'" class="up-nav" aria-label="Uptime sections">
        <a
          class="up-nav-link"
          :class="{ 'up-nav-link--active': route.page === 'monitors' }"
          :href="href('monitors')"
          @click="go('monitors', $event)"
        >
          <Activity :size="14" aria-hidden="true" />
          Monitors
        </a>
        <a
          class="up-nav-link"
          :class="{ 'up-nav-link--active': route.page === 'policies' }"
          :href="href('policies')"
          @click="go('policies', $event)"
        >
          <ShieldAlert :size="14" aria-hidden="true" />
          Policies &amp; Maintenance
        </a>
      </nav>

      <MonitorDetailView
        v-if="route.page === 'detail'"
        :key="`${workspaceKey}:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <PoliciesAndMaintenanceView
        v-else-if="route.page === 'policies'"
        :key="`${workspaceKey}:policies`"
        :api="api"
        :ctx="ctx"
      />
      <MonitorListView
        v-else
        :key="`${workspaceKey}:monitors`"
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
