<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { timeoffAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type TimeoffContext } from './context'
import { parseRoute } from './routes'
import EmployeeDetail from './views/EmployeeDetail.vue'
import TeamCalendar from './views/TeamCalendar.vue'
import TimeOffOverview from './views/TimeOffOverview.vue'

const props = defineProps<{ ctx: TimeoffContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? timeoffAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'employeebalances') return false
      cited.value = { ...event }
      return route.value.page === 'employee' && route.value.name === event.name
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
  <div class="to-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage time off and leave balances.</p>
    <template v-else>
      <EmployeeDetail
        v-if="route.page === 'employee'"
        :key="`${workspaceKey}:emp:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <TeamCalendar
        v-else-if="route.page === 'calendar'"
        :key="`${workspaceKey}:calendar`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <TimeOffOverview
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
