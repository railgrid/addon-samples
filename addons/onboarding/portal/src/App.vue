<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, watch } from 'vue'
import { onboardingAPI } from './api'
import { subscribeAssistant, type OnboardingContext } from './context'
import { parseRoute } from './routes'
import JourneyDetailView from './views/JourneyDetailView.vue'
import JourneysView from './views/JourneysView.vue'
import PlansView from './views/PlansView.vue'
import TasksView from './views/TasksView.vue'

const props = defineProps<{ ctx: OnboardingContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? onboardingAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource') return false
      if (event.resource === 'onboardingjourneys') {
        return route.value.page === 'journey-detail' && route.value.name === event.name
      }
      if (event.resource === 'onboardingplans') {
        return route.value.page === 'plans' && route.value.name === event.name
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
  <div class="ob-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage onboarding playbooks and journeys.</p>
    <template v-else>
      <JourneyDetailView
        v-if="route.page === 'journey-detail'"
        :key="`${workspaceKey}:journey:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :href="href"
        :go="go"
      />
      <PlansView
        v-else-if="route.page === 'plans'"
        :key="`${workspaceKey}:plans:${route.name ?? ''}`"
        :api="api"
        :ctx="ctx"
        :focus-name="route.name"
        :href="href"
        :go="go"
      />
      <TasksView
        v-else-if="route.page === 'tasks'"
        :key="`${workspaceKey}:tasks`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <JourneysView
        v-else
        :key="`${workspaceKey}:journeys`"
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
