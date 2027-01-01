<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { schedulerAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type SchedulerContext } from './context'
import { parseRoute } from './routes'
import BookingsView from './views/BookingsView.vue'
import EventDetailView from './views/EventDetailView.vue'
import EventsView from './views/EventsView.vue'
import SchedulesView from './views/SchedulesView.vue'

const props = defineProps<{ ctx: SchedulerContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? schedulerAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'eventtypes') return false
      cited.value = { ...event }
      return route.value.page === 'event-detail' && route.value.name === event.name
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
  <div class="sc-app">
    <p v-if="!ctx || !api" class="sc-subtitle">Select a workspace to manage event types, schedules, and bookings.</p>
    <template v-else>
      <EventDetailView
        v-if="route.page === 'event-detail'"
        :key="`${workspaceKey}:event:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :href="href"
        :go="go"
      />
      <SchedulesView
        v-else-if="route.page === 'schedules'"
        :key="`${workspaceKey}:schedules`"
        :api="api"
        :focus-name="route.focusName"
        :href="href"
        :go="go"
      />
      <BookingsView
        v-else-if="route.page === 'bookings'"
        :key="`${workspaceKey}:bookings`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <EventsView
        v-else
        :key="`${workspaceKey}:events`"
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
