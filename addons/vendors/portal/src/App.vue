<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { vendorsAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type VendorsContext } from './context'
import { parseRoute } from './routes'
import ReviewDetail from './views/ReviewDetail.vue'
import SpendAnalytics from './views/SpendAnalytics.vue'
import VendorDetail from './views/VendorDetail.vue'
import VendorOverview from './views/VendorOverview.vue'

const props = defineProps<{ ctx: VendorsContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? vendorsAPI(props.ctx) : null))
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
      if (event.resource !== 'vendors' && event.resource !== 'securityreviews') return false
      cited.value = { ...event }
      if (event.resource === 'vendors' && route.value.page === 'vendor-detail' && route.value.name === event.name) return true
      if (event.resource === 'securityreviews' && route.value.page === 'review-detail' && route.value.name === event.name) return true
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
  <div class="vn-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage SaaS vendors and security reviews.</p>
    <template v-else>
      <VendorDetail
        v-if="route.page === 'vendor-detail'"
        :key="`${workspaceKey}:vendor:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <ReviewDetail
        v-else-if="route.page === 'review-detail'"
        :key="`${workspaceKey}:review:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <SpendAnalytics
        v-else-if="route.page === 'spend'"
        :key="`${workspaceKey}:spend`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <VendorOverview
        v-else
        :key="`${workspaceKey}:vendors`"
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
