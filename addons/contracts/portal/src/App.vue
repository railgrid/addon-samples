<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { contractsAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type ContractsContext } from './context'
import { parseRoute } from './routes'
import AgreementDetail from './views/AgreementDetail.vue'
import AgreementList from './views/AgreementList.vue'
import RenewalsAndTemplates from './views/RenewalsAndTemplates.vue'

const props = defineProps<{ ctx: ContractsContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? contractsAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || (event.resource !== 'agreements' && event.resource !== 'contracttemplates')) {
        return false
      }
      cited.value = { ...event }
      if (event.resource === 'agreements') {
        return route.value.page === 'detail' && route.value.name === event.name
      }
      return route.value.page === 'renewals'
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
  <div class="ct-app">
    <p v-if="!ctx || !api" class="ct-subtitle">Select a workspace to manage contracts.</p>
    <template v-else>
      <AgreementDetail
        v-if="route.page === 'detail'"
        :key="`${workspaceKey}:agr:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <RenewalsAndTemplates
        v-else-if="route.page === 'renewals'"
        :key="`${workspaceKey}:renewals`"
        :api="api"
        :ctx="ctx"
        :highlight-template="route.templateName"
        :href="href"
        :go="go"
      />
      <AgreementList
        v-else
        :key="`${workspaceKey}:agreements`"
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
