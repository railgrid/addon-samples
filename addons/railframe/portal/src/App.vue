<script setup lang="ts">
// Root shell for Railframe: Library -> Full-Bleed Editor navigation matching
// addon-worksuite. Top-level pages ("Video projects", "Renders") use the
// standard AddonPage header + primary <Tabs>; opening a VideoProject enters
// full-bleed Studio with its own 48px WorkbenchHeader.
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import Tabs, { type PortalTabItem } from '@portal/portalkit/Tabs.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideWorkbenchChrome } from '@portal/portalkit/workbenchChrome'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { provideModalPanelClass } from '@portal/portalkit/modal-scope'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { Film, Layers } from 'lucide-vue-next'
import { computed, onScopeDispose, ref, watch } from 'vue'
import { railframeAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type RailframeContext } from './context'
import { activeSectionTab, parseRoute } from './routes'
import RendersView from './views/RendersView.vue'
import StudioView from './views/StudioView.vue'
import VideoProjectCreate from './views/VideoProjectCreate.vue'
import VideoProjectDetail from './views/VideoProjectDetail.vue'
import VideoProjectList from './views/VideoProjectList.vue'

const props = defineProps<{ ctx: RailframeContext | null }>()
provideModalPanelClass('rf-app')
provideWorkbenchChrome(() => props.ctx)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? railframeAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')
const focusMode = ref(false)

const isStudioRoute = computed(() => Boolean(props.ctx && api.value && route.value.page === 'studio'))

watch(workspaceKey, () => {
  resolveConfirm(false)
  focusMode.value = false
})

watch(
  () => route.value.page,
  page => {
    if (page !== 'studio') focusMode.value = false
  },
)

watch(
  [() => props.ctx, isStudioRoute],
  ([ctx, studio], [prevCtx]) => {
    if (prevCtx && prevCtx !== ctx) {
      prevCtx.setFullBleed?.(false)
    }
    ctx?.setFullBleed?.(studio)
  },
  { immediate: true },
)

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource' || event.resource !== 'videoprojects') return false
      cited.value = { ...event }
      return (route.value.page === 'studio' || route.value.page === 'detail') && route.value.name === event.name
    })
  },
  { immediate: true },
)
onScopeDispose(() => {
  unsubscribe()
  props.ctx?.setFullBleed?.(false)
})

watch(
  [() => props.ctx, route],
  ([ctx, currentRoute]) => {
    if (!ctx?.publishViewState) return
    ctx.publishViewState({
      mode: currentRoute.page,
      ...((currentRoute.page === 'detail' || currentRoute.page === 'studio') && currentRoute.name
        ? { selected: [currentRoute.name], location: { videoProject: currentRoute.name } }
        : {}),
      ...(ctx.viewStateSkillTags ? { skillTags: ['video', 'motion-graphics', 'railframe'] } : {}),
    })
  },
  { immediate: true },
)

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

const tabs = computed<PortalTabItem[]>(() => [
  { id: 'videoprojects', label: 'Video projects', icon: Film, href: href('videoprojects') },
  { id: 'renders', label: 'Renders', icon: Layers, href: href('renders') },
])
const activeTab = computed(() => activeSectionTab(route.value))
</script>

<template>
  <div
    class="rf-app"
    :class="{
      'rf-app--full-bleed': isStudioRoute,
      'rf-app--focus': isStudioRoute && focusMode,
    }"
  >
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">
      Select a workspace to open Railframe.
    </p>
    <template v-else>
      <Tabs
        v-if="activeTab"
        :tabs="tabs"
        :active="activeTab"
        aria-label="Railframe sections"
        @select="(id: string) => go(id)"
      />

      <VideoProjectCreate
        v-if="route.page === 'create'"
        :key="`${workspaceKey}:new`"
        :api="api"
        :href="href"
        :go="go"
      />
      <VideoProjectDetail
        v-else-if="route.page === 'detail'"
        :key="`${workspaceKey}:detail:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @dismiss-cited="cited = null"
      />
      <RendersView
        v-else-if="route.page === 'renders'"
        :key="`${workspaceKey}:renders`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
      />
      <StudioView
        v-else-if="route.page === 'studio'"
        :key="`${workspaceKey}:studio`"
        :api="api"
        :ctx="ctx"
        :project-name="route.name"
        :focus-mode="focusMode"
        :href="href"
        :go="go"
        @update:focus-mode="focusMode = $event"
      />
      <VideoProjectList
        v-else
        :key="`${workspaceKey}:list`"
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
