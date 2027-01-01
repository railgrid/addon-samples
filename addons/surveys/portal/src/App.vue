<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { BarChart3, Megaphone } from 'lucide-vue-next'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { surveysAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type SurveysContext } from './context'
import { parseRoute } from './routes'
import CampaignsList from './views/CampaignsList.vue'
import SurveyDetail from './views/SurveyDetail.vue'
import SurveysList from './views/SurveysList.vue'

const props = defineProps<{ ctx: SurveysContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? surveysAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'surveys') return false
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
  <div class="sv-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage surveys and feedback.</p>
    <template v-else>
      <div class="sv-nav">
        <nav class="sv-nav-tabs" aria-label="Surveys navigation">
          <a
            :href="href('surveys')"
            class="sv-nav-tab"
            :class="{ 'is-active': route.page === 'surveys' || route.page === 'detail' }"
            @click="go('surveys', $event)"
          >
            <BarChart3 :size="15" />
            <span>Surveys</span>
          </a>
          <a
            :href="href('campaigns')"
            class="sv-nav-tab"
            :class="{ 'is-active': route.page === 'campaigns' }"
            @click="go('campaigns', $event)"
          >
            <Megaphone :size="15" />
            <span>Campaigns</span>
          </a>
        </nav>
      </div>

      <SurveyDetail
        v-if="route.page === 'detail'"
        :key="`${workspaceKey}:survey:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <CampaignsList
        v-else-if="route.page === 'campaigns'"
        :key="`${workspaceKey}:campaigns`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <SurveysList
        v-else
        :key="`${workspaceKey}:surveys`"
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
