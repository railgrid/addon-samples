<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { errorTriageAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type ErrorTriageContext } from './context'
import { parseRoute } from './routes'
import IssueDetail from './views/IssueDetail.vue'
import IssueQueue from './views/IssueQueue.vue'
import SourceCreate from './views/SourceCreate.vue'
import SourceDetail from './views/SourceDetail.vue'
import SourceList from './views/SourceList.vue'

const props = defineProps<{ ctx: ErrorTriageContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? errorTriageAPI(props.ctx) : null))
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
      if (event.resource === 'errorissues') {
        cited.value = { ...event }
        return route.value.page === 'issue-detail' && route.value.name === event.name
      }
      if (event.resource === 'errorsources') {
        cited.value = { ...event }
        return route.value.page === 'source-detail' && route.value.name === event.name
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
  <div class="et-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to triage errors.</p>
    <template v-else>
      <IssueDetail
        v-if="route.page === 'issue-detail'"
        :key="`${workspaceKey}:issue:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <SourceCreate
        v-else-if="route.page === 'source-create'"
        :key="`${workspaceKey}:source-new`"
        :api="api"
        :href="href"
        :go="go"
      />
      <SourceDetail
        v-else-if="route.page === 'source-detail'"
        :key="`${workspaceKey}:source:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <SourceList
        v-else-if="route.page === 'sources'"
        :key="`${workspaceKey}:sources`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <IssueQueue
        v-else
        :key="`${workspaceKey}:issues`"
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
