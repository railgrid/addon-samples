import type { AddonContext } from '@portal/addons/addonContext'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'

export type { AssistantEvent } from '@portal/addons/assistantEvents'

export type OKRsContext = AddonContext

export function canAskAssistant(ctx: OKRsContext | null | undefined): boolean {
  return !!ctx && ctx.assistantAvailable === true && typeof ctx.askAssistant === 'function'
}

export function subscribeAssistant(ctx: OKRsContext | null | undefined, handler: AssistantEventHandler): () => void {
  if (!ctx || typeof ctx.onAssistantEvent !== 'function') return () => {}
  return ctx.onAssistantEvent(handler)
}

export function publishOkrsViewState(ctx: OKRsContext | null | undefined, mode: string): void {
  if (!ctx || typeof ctx.publishViewState !== 'function') return
  const payload = ctx.viewStateSkillTags
    ? { mode, skillTags: ['okrs', 'strategy'] }
    : { mode }
  ctx.publishViewState(payload)
}
