import type { AddonContext } from '@portal/addons/addonContext'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'

export type { AssistantEvent } from '@portal/addons/assistantEvents'

export type RecruitingContext = AddonContext

export function canAskAssistant(ctx: RecruitingContext | null | undefined): boolean {
  return !!ctx && ctx.assistantAvailable === true && typeof ctx.askAssistant === 'function'
}

export function subscribeAssistant(ctx: RecruitingContext | null | undefined, handler: AssistantEventHandler): () => void {
  if (!ctx || typeof ctx.onAssistantEvent !== 'function') return () => {}
  return ctx.onAssistantEvent(handler)
}

export function publishRecruitingViewState(
  ctx: RecruitingContext | null | undefined,
  mode: string,
  location?: Record<string, string | number | boolean>,
): void {
  if (!ctx || typeof ctx.publishViewState !== 'function') return
  const state: { mode: string; location?: Record<string, string | number | boolean>; skillTags?: string[] } = { mode }
  if (location && Object.keys(location).length > 0) state.location = location
  if (ctx.viewStateSkillTags) state.skillTags = ['recruiting', 'hiring']
  ctx.publishViewState(state)
}

export function clearRecruitingViewState(ctx: RecruitingContext | null | undefined): void {
  if (!ctx || typeof ctx.publishViewState !== 'function') return
  ctx.publishViewState(null)
}
