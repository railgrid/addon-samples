<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { statuspageAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type StatuspageContext } from './context'
import { parseRoute } from './routes'
import ComponentsAndMaintenanceView from './views/ComponentsAndMaintenanceView.vue'
import IncidentDetailView from './views/IncidentDetailView.vue'
import IncidentsView from './views/IncidentsView.vue'
import StatusOverviewView from './views/StatusOverviewView.vue'

const props = defineProps<{ ctx: StatuspageContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? statuspageAPI(props.ctx) : null))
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
      if (event.resource !== 'statusincidents' && event.resource !== 'servicecomponents' && event.resource !== 'maintenancewindows') {
        return false
      }
      cited.value = { ...event }
      return event.resource === 'statusincidents' && route.value.page === 'incident-detail' && route.value.name === event.name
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
  <div class="sp-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to view system status.</p>
    <template v-else>
      <IncidentDetailView
        v-if="route.page === 'incident-detail'"
        :key="`${workspaceKey}:inc:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <IncidentsView
        v-else-if="route.page === 'incidents'"
        :key="`${workspaceKey}:incidents`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <ComponentsAndMaintenanceView
        v-else-if="route.page === 'components'"
        :key="`${workspaceKey}:components`"
        :api="api"
        :ctx="ctx"
        :focus-component="route.focusComponent"
        :focus-maintenance="route.focusMaintenance"
        :href="href"
        :go="go"
      />
      <StatusOverviewView
        v-else
        :key="`${workspaceKey}:overview`"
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
