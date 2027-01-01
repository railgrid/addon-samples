<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { Sparkles } from 'lucide-vue-next'
import { computed, onScopeDispose, ref, watch } from 'vue'
import type { IntegrationsResponse } from './addon'
import { changelogAPI } from './api'
import ConnectedAppsBar from './components/ConnectedAppsBar.vue'
import ReleaseCopilotDrawer from './components/ReleaseCopilotDrawer.vue'
import { subscribeAssistant, type ChangelogContext } from './context'
import {
  emptyCompanions,
  fetchCompanionIntegrations,
  publishChangelogViewState,
  type CompanionIntegrations,
} from './lib/railgridIntegrations'
import { parseRoute, routePath } from './routes'
import EngagementView from './views/EngagementView.vue'
import FeedView from './views/FeedView.vue'
import ReleaseDetailView from './views/ReleaseDetailView.vue'

const props = defineProps<{ ctx: ChangelogContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? changelogAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

const integrations = ref<IntegrationsResponse | null>(null)
const companions = ref<CompanionIntegrations>(emptyCompanions())
const copilotOpen = ref(false)
const copilotSubject = ref<{ name?: string; title?: string; summary?: string }>({})

const agentsAvailable = computed(() => !!integrations.value?.integrations?.agents?.available)

async function refreshIntegrations(): Promise<void> {
  const ctx = props.ctx
  const client = api.value
  if (!ctx || !client) {
    integrations.value = null
    companions.value = emptyCompanions()
    return
  }
  const [plat, comp] = await Promise.all([
    client.integrations().catch(() => null),
    fetchCompanionIntegrations(ctx).catch(() => emptyCompanions()),
  ])
  if (props.ctx?.cluster === ctx.cluster) {
    integrations.value = plat
    companions.value = comp
  }
}

watch(workspaceKey, () => {
  resolveConfirm(false)
  copilotOpen.value = false
  copilotSubject.value = {}
  void refreshIntegrations()
}, { immediate: true })

watch(
  () => [props.ctx?.cluster, route.value.page, route.value.page === 'release' ? route.value.name : '', route.value.page === 'engagement' ? route.value.area ?? '' : ''],
  () => {
    const r = route.value
    if (r.page === 'release') {
      publishChangelogViewState(props.ctx, 'release', { release: r.name })
    } else if (r.page === 'engagement') {
      publishChangelogViewState(props.ctx, 'engagement', r.area ? { area: r.area } : undefined)
    } else {
      publishChangelogViewState(props.ctx, 'feed')
    }
  },
  { immediate: true },
)

let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource') return false
      if (event.resource === 'releasenotes') {
        return route.value.page === 'release' && route.value.name === event.name
      }
      return false
    })
  },
  { immediate: true },
)
onScopeDispose(() => unsubscribe())

function openCopilot(subject?: { name?: string; title?: string; summary?: string }): void {
  copilotSubject.value = subject ?? {}
  copilotOpen.value = true
}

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
  <div class="cl-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to view the changelog.</p>
    <template v-else>
      <nav class="cl-nav-bar" aria-label="Changelog navigation">
        <div class="cl-header-actions">
          <a
            :href="href(routePath({ page: 'feed' }))"
            class="k-btn"
            :class="route.page === 'feed' || route.page === 'release' ? 'k-btn--primary' : 'k-btn--ghost'"
            @click="go(routePath({ page: 'feed' }), $event)"
          >
            Feed
          </a>
          <a
            :href="href(routePath({ page: 'engagement' }))"
            class="k-btn"
            :class="route.page === 'engagement' ? 'k-btn--primary' : 'k-btn--ghost'"
            @click="go(routePath({ page: 'engagement' }), $event)"
          >
            Engagement
          </a>
        </div>
        <button type="button" class="k-btn k-btn--ghost" @click="openCopilot()">
          <Sparkles :size="14" class="cl-icon-accent" aria-hidden="true" />
          <span>Release Copilot</span>
        </button>
      </nav>

      <ConnectedAppsBar :integrations="integrations" :companions="companions" />

      <ReleaseDetailView
        v-if="route.page === 'release'"
        :key="`${workspaceKey}:release:${route.name}`"
        :ctx="ctx"
        :api="api"
        :name="route.name"
        :integrations="integrations"
        :companions="companions"
        :href="href"
        :go="go"
        @open-copilot="openCopilot"
      />
      <EngagementView
        v-else-if="route.page === 'engagement'"
        :key="`${workspaceKey}:engagement:${route.area ?? 'all'}`"
        :api="api"
        :initial-area="route.area"
        :href="href"
        :go="go"
      />
      <FeedView
        v-else
        :key="`${workspaceKey}:feed`"
        :api="api"
        :integrations="integrations"
        :companions="companions"
        :href="href"
        :go="go"
        @open-copilot="openCopilot"
      />

      <ReleaseCopilotDrawer
        v-if="copilotOpen"
        :ctx="ctx"
        :agents-available="agentsAvailable"
        :subject-name="copilotSubject.name"
        :subject-title="copilotSubject.title"
        :context-summary="copilotSubject.summary"
        @close="copilotOpen = false"
      />
    </template>
    <ConfirmDialog />
    <ToastHost owner="fallback" />
  </div>
</template>
