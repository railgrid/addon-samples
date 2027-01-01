import type { AddonContext } from '@portal/addons/addonContext'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'

export type { AssistantEvent } from '@portal/addons/assistantEvents'

export type CrmContext = AddonContext & {
  setViewState?: (state: { mode?: string; skillTags?: string[]; [key: string]: unknown }) => void
}

export function canAskAssistant(ctx: CrmContext | null | undefined): boolean {
  return !!ctx && ctx.assistantAvailable === true && typeof ctx.askAssistant === 'function'
}

export function subscribeAssistant(ctx: CrmContext | null | undefined, handler: AssistantEventHandler): () => void {
  if (!ctx || typeof ctx.onAssistantEvent !== 'function') return () => {}
  return ctx.onAssistantEvent(handler)
}
