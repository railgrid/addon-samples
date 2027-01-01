<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { k8sAccessAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type K8sAccessContext } from './context'
import { parseRoute } from './routes'
import AccessGrantCreate from './views/AccessGrantCreate.vue'
import AccessGrantDetail from './views/AccessGrantDetail.vue'
import AccessGrantList from './views/AccessGrantList.vue'
import AccessPolicyCreate from './views/AccessPolicyCreate.vue'
import AccessPolicyDetail from './views/AccessPolicyDetail.vue'
import AccessPolicyList from './views/AccessPolicyList.vue'

const props = defineProps<{ ctx: K8sAccessContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? k8sAccessAPI(props.ctx) : null))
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
      if (event.resource !== 'accessgrants' && event.resource !== 'accesspolicies') return false
      cited.value = { ...event }
      if (event.resource === 'accessgrants') {
        return route.value.page === 'grant-detail' && route.value.name === event.name
      }
      return route.value.page === 'policy-detail' && route.value.name === event.name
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
  <div class="k8s-access-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage Kubernetes access policies and grants.</p>
    <template v-else>
      <AccessGrantCreate
        v-if="route.page === 'grant-create'"
        :key="`${workspaceKey}:grant-new`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <AccessGrantDetail
        v-else-if="route.page === 'grant-detail'"
        :key="`${workspaceKey}:grant:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <AccessPolicyList
        v-else-if="route.page === 'policies'"
        :key="`${workspaceKey}:policies`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <AccessPolicyCreate
        v-else-if="route.page === 'policy-create'"
        :key="`${workspaceKey}:policy-new`"
        :api="api"
        :href="href"
        :go="go"
      />
      <AccessPolicyDetail
        v-else-if="route.page === 'policy-detail'"
        :key="`${workspaceKey}:policy:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <AccessGrantList
        v-else
        :key="`${workspaceKey}:grants`"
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
