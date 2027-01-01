<script setup lang="ts">
import ConfirmDialog from '@portal/portalkit/ConfirmDialog.vue'
import ToastHost from '@portal/portalkit/ToastHost.vue'
import { provideAgentThreadReturn } from '@portal/portalkit/agentThreadReturn'
import { resolveConfirm } from '@portal/portalkit/confirm'
import { useWatchedCollection } from '@portal/portalkit/useWatch'
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { computed, onBeforeUnmount, onMounted, onScopeDispose, ref, watch } from 'vue'
import type { Account, Contact, Deal } from './addon'
import { crmAPI } from './api'
import { subscribeAssistant, type AssistantEvent, type CrmContext } from './context'
import { parseRoute } from './routes'
import AccountDetailView from './views/AccountDetailView.vue'
import AccountsView from './views/AccountsView.vue'
import ContactsView from './views/ContactsView.vue'
import DealDetailView from './views/DealDetailView.vue'
import PipelineView from './views/PipelineView.vue'
import QuickJumpModal from './views/QuickJumpModal.vue'

const props = defineProps<{ ctx: CrmContext | null }>()
provideAgentThreadReturn(() => props.ctx?.agentThreadReturn)

const route = computed(() => parseRoute(props.ctx?.subPath))
const api = computed(() => (props.ctx?.cluster ? crmAPI(props.ctx) : null))
const workspaceKey = computed(() => props.ctx?.cluster ?? '')

watch(workspaceKey, () => resolveConfirm(false))

const quickJumpOpen = ref(false)
const { items: jumpDeals } = useWatchedCollection<Deal>(() =>
  api.value && props.ctx ? { fetch: props.ctx.fetch, target: api.value.watchDeals() } : null,
)
const { items: jumpAccounts } = useWatchedCollection<Account>(() =>
  api.value && props.ctx ? { fetch: props.ctx.fetch, target: api.value.watchAccounts() } : null,
)
const { items: jumpContacts } = useWatchedCollection<Contact>(() =>
  api.value && props.ctx ? { fetch: props.ctx.fetch, target: api.value.watchContacts() } : null,
)

function onGlobalKeydown(e: KeyboardEvent) {
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    quickJumpOpen.value = !quickJumpOpen.value
  }
}

onMounted(() => window.addEventListener('keydown', onGlobalKeydown))
onBeforeUnmount(() => window.removeEventListener('keydown', onGlobalKeydown))

const cited = ref<AssistantEvent | null>(null)
let unsubscribe = () => {}
watch(
  () => props.ctx,
  () => {
    unsubscribe()
    unsubscribe = subscribeAssistant(props.ctx, event => {
      if (event.type !== 'resource') return false
      if (event.resource !== 'accounts' && event.resource !== 'deals' && event.resource !== 'contacts') return false
      cited.value = { ...event }
      if (event.resource === 'accounts' && route.value.page === 'account-detail' && route.value.name === event.name) return true
      if (event.resource === 'deals' && route.value.page === 'deal-detail' && route.value.name === event.name) return true
      if (event.resource === 'contacts' && route.value.page === 'contacts' && route.value.selected === event.name) return true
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
  <div class="crm-app">
    <p v-if="!ctx || !api" class="k-resource-page__subtitle">Select a workspace to manage your CRM pipeline, accounts, and contacts.</p>
    <template v-else>
      <AccountDetailView
        v-if="route.page === 'account-detail'"
        :key="`${workspaceKey}:account:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @open-quick-jump="quickJumpOpen = true"
        @dismiss-cited="cited = null"
      />
      <DealDetailView
        v-else-if="route.page === 'deal-detail'"
        :key="`${workspaceKey}:deal:${route.name}`"
        :api="api"
        :ctx="ctx"
        :name="route.name"
        :cited="cited"
        :href="href"
        :go="go"
        @open-quick-jump="quickJumpOpen = true"
        @dismiss-cited="cited = null"
      />
      <AccountsView
        v-else-if="route.page === 'accounts'"
        :key="`${workspaceKey}:accounts`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
        @open-quick-jump="quickJumpOpen = true"
      />
      <ContactsView
        v-else-if="route.page === 'contacts'"
        :key="`${workspaceKey}:contacts`"
        :api="api"
        :ctx="ctx"
        :selected="route.selected"
        :href="href"
        :go="go"
        @open-quick-jump="quickJumpOpen = true"
      />
      <PipelineView
        v-else
        :key="`${workspaceKey}:pipeline`"
        :api="api"
        :ctx="ctx"
        :href="href"
        :go="go"
        @open-quick-jump="quickJumpOpen = true"
      />

      <QuickJumpModal
        :open="quickJumpOpen"
        :deals="jumpDeals"
        :accounts="jumpAccounts"
        :contacts="jumpContacts"
        @close="quickJumpOpen = false"
        @navigate="path => go(path)"
      />
    </template>
    <ConfirmDialog />
    <ToastHost owner="fallback" />
  </div>
</template>
