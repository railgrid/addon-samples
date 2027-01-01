import type { AddonContext } from '@portal/addons/addonContext'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'

export type { AssistantEvent } from '@portal/addons/assistantEvents'

export type SchedulerContext = AddonContext

export function canAskAssistant(ctx: SchedulerContext | null | undefined): boolean {
  return !!ctx && ctx.assistantAvailable === true && typeof ctx.askAssistant === 'function'
}

export function subscribeAssistant(ctx: SchedulerContext | null | undefined, handler: AssistantEventHandler): () => void {
  if (!ctx || typeof ctx.onAssistantEvent !== 'function') return () => {}
  return ctx.onAssistantEvent(handler)
}
