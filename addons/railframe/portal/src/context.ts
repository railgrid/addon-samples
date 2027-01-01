// The console's side of the contract: the element's railgridContext
// (@portal/addons/addonContext.ts).

import type { AddonContext } from '@portal/addons/addonContext'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'

export type { AssistantEvent } from '@portal/addons/assistantEvents'

export type RailframeContext = AddonContext

// canAskAssistant reports whether the page may offer "Ask the assistant".
export function canAskAssistant(ctx: RailframeContext | null | undefined): boolean {
  return !!ctx && ctx.assistantAvailable === true && typeof ctx.askAssistant === 'function'
}

// subscribeAssistant hears the assistant's events, and returns the
// unsubscribe; with a console that has no assistant it hears nothing.
export function subscribeAssistant(ctx: RailframeContext | null | undefined, handler: AssistantEventHandler): () => void {
  if (!ctx || typeof ctx.onAssistantEvent !== 'function') return () => {}
  return ctx.onAssistantEvent(handler)
}
