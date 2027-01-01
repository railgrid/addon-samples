import type { AddonContext } from '@portal/addons/addonContext'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'

export type { AssistantEvent } from '@portal/addons/assistantEvents'

export type VendorsContext = AddonContext

export function canAskAssistant(ctx: VendorsContext | null | undefined): boolean {
  return !!ctx && ctx.assistantAvailable === true && typeof ctx.askAssistant === 'function'
}

export function subscribeAssistant(ctx: VendorsContext | null | undefined, handler: AssistantEventHandler): () => void {
  if (!ctx || typeof ctx.onAssistantEvent !== 'function') return () => {}
  return ctx.onAssistantEvent(handler)
}
