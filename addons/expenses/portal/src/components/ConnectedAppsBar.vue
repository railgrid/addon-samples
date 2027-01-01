<script setup lang="ts">
import { addonTargetHref, isPlainClick } from '@portal/addons/addonLinks'
import { Bot, CheckSquare, FileText, ShieldAlert } from 'lucide-vue-next'
import { computed } from 'vue'
import type { IntegrationsResponse } from '../addon'
import type { ExpensesContext } from '../context'
import type { CompanionApproval, CompanionResult, CompanionVendor } from '../lib/railgridIntegrations'

const props = defineProps<{
  ctx: ExpensesContext
  integrations: IntegrationsResponse | null
  approvals: CompanionResult<CompanionApproval> | null
  vendors: CompanionResult<CompanionVendor> | null
}>()

interface AppPill {
  key: string
  label: string
  addonName: string
  available: boolean
  detail: string
  title: string
  icon: typeof FileText
}

function shortCount(n: number, singular: string, plural = `${singular}s`): string {
  return `${n} ${n === 1 ? singular : plural}`
}

const pills = computed<AppPill[]>(() => {
  const ws = props.integrations?.worksuite
  const ag = props.integrations?.agents
  const ap = props.approvals
  const vd = props.vendors

  return [
    {
      key: 'worksuite',
      label: 'Worksuite',
      addonName: 'worksuite',
      available: !!ws?.available,
      detail: ws?.available ? shortCount(ws.count, 'doc') : 'Unavailable',
      title: ws?.available
        ? `Worksuite connected (${shortCount(ws.count, 'document')})`
        : (ws?.reason || 'Worksuite optional integration unavailable — session/export fallback active'),
      icon: FileText,
    },
    {
      key: 'agents',
      label: 'Agents',
      addonName: 'agents',
      available: !!ag?.available,
      detail: ag?.available ? shortCount(ag.count, 'agent') : 'Unavailable',
      title: ag?.available
        ? `Agents connected (${shortCount(ag.count, 'agent')})`
        : (ag?.reason || 'Agents optional integration unavailable'),
      icon: Bot,
    },
    {
      key: 'approvals',
      label: 'Approvals',
      addonName: 'approvals',
      available: !!ap?.available,
      detail: ap?.available ? shortCount(ap.items.length, 'req') : 'Optional',
      title: ap?.available
        ? `Approvals connected (${shortCount(ap.items.length, 'request')})`
        : (ap?.reason || 'Companion approvals add-on not installed'),
      icon: CheckSquare,
    },
    {
      key: 'vendors',
      label: 'Vendors',
      addonName: 'vendors',
      available: !!vd?.available,
      detail: vd?.available ? shortCount(vd.items.length, 'vendor') : 'Optional',
      title: vd?.available
        ? `Vendors connected (${shortCount(vd.items.length, 'vendor')})`
        : (vd?.reason || 'Companion vendors add-on not installed'),
      icon: ShieldAlert,
    },
  ]
})

function appHref(addonName: string): string | undefined {
  return addonTargetHref(props.ctx, { addon: addonName })
}

function openApp(addonName: string, event: MouseEvent): void {
  if (!isPlainClick(event)) return
  if (typeof props.ctx.navigateTo === 'function') {
    event.preventDefault()
    props.ctx.navigateTo({ addon: addonName })
  }
}
</script>

<template>
  <div class="ex-apps-bar" role="region" aria-label="Connected Railgrid apps">
    <span class="ex-apps-bar__label">Connected</span>
    <div class="ex-apps-bar__list">
      <a
        v-for="pill in pills"
        :key="pill.key"
        class="ex-app-pill"
        :class="pill.available ? 'ex-app-pill--on' : 'ex-app-pill--off'"
        :href="appHref(pill.addonName)"
        :title="pill.title"
        @click="openApp(pill.addonName, $event)"
      >
        <span class="ex-app-pill__dot" aria-hidden="true" />
        <component :is="pill.icon" :size="12" aria-hidden="true" />
        <span class="ex-app-pill__name">{{ pill.label }}</span>
        <span class="ex-app-pill__meta">{{ pill.detail }}</span>
      </a>
    </div>
  </div>
</template>
