<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { recruitingAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type RecruitingContext } from './context'
import { parseRoute } from './routes'
import CandidateDetail from './views/CandidateDetail.vue'
import JobsManager from './views/JobsManager.vue'
import PipelineOverview from './views/PipelineOverview.vue'

const props = defineProps<{ ctx: RecruitingContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? recruitingAPI(props.ctx) : null))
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
      if (event.resource === 'candidates') {
        cited.value = { ...event }
        return route.value.page === 'candidate' && route.value.name === event.name
      }
      if (event.resource === 'jobopenings') {
        cited.value = { ...event }
        return route.value.page === 'jobs'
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
  <div class="rc-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage hiring pipelines and interview scorecards.</p>
    <template v-else>
      <CandidateDetail
        v-if="route.page === 'candidate'"
        :key="`${workspaceKey}:cand:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <JobsManager
        v-else-if="route.page === 'jobs'"
        :key="`${workspaceKey}:jobs`"
        :api="api"
        :ctx="ctx"
        :highlight-job="route.name"
        :href="href"
        :go="go"
      />
      <PipelineOverview
        v-else
        :key="`${workspaceKey}:pipeline`"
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
