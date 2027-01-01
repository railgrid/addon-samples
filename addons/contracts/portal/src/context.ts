import type { AddonContext } from '@portal/addons/addonContext'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'

export type { AssistantEvent } from '@portal/addons/assistantEvents'

export type ContractsContext = AddonContext

export function canAskAssistant(ctx: ContractsContext | null | undefined): boolean {
  return !!ctx && ctx.assistantAvailable === true && typeof ctx.askAssistant === 'function'
}

export function subscribeAssistant(ctx: ContractsContext | null | undefined, handler: AssistantEventHandler): () => void {
  if (!ctx || typeof ctx.onAssistantEvent !== 'function') return () => {}
  return ctx.onAssistantEvent(handler)
}
