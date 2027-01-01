// The console's side of the contract: the element's railgridContext
// (@portal/addons/addonContext.ts says what each field is).

import type { AddonContext } from '@portal/addons/addonContext'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'

export type { AssistantEvent } from '@portal/addons/assistantEvents'

export type OnboardingContext = AddonContext

export function canAskAssistant(ctx: OnboardingContext | null | undefined): boolean {
  return !!ctx && ctx.assistantAvailable === true && typeof ctx.askAssistant === 'function'
}

export function subscribeAssistant(ctx: OnboardingContext | null | undefined, handler: AssistantEventHandler): () => void {
  if (!ctx || typeof ctx.onAssistantEvent !== 'function') return () => {}
  return ctx.onAssistantEvent(handler)
}

export function publishOnboardingViewState(
  ctx: OnboardingContext | null | undefined,
  mode: string,
  location?: Record<string, string | number | boolean>,
): void {
  if (!ctx || typeof ctx.publishViewState !== 'function') return
  const state: { mode: string; location?: Record<string, string | number | boolean>; skillTags?: string[] } = { mode }
  if (location && Object.keys(location).length > 0) state.location = location
  if (ctx.viewStateSkillTags) state.skillTags = ['onboarding', 'people-ops']
  ctx.publishViewState(state)
}

export function clearOnboardingViewState(ctx: OnboardingContext | null | undefined): void {
  if (!ctx || typeof ctx.publishViewState !== 'function') return
  ctx.publishViewState(null)
}
