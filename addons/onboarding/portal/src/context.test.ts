import { describe, expect, it, vi } from 'vitest'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'
import { canAskAssistant, subscribeAssistant, type OnboardingContext } from './context'

const base = { addon: 'onboarding', cluster: 'team1' } as unknown as OnboardingContext

describe('assistant hooks', () => {
  it('are absent on a console without an assistant', () => {
    expect(canAskAssistant(base)).toBe(false)
    expect(canAskAssistant(null)).toBe(false)
    expect(() => subscribeAssistant(base, vi.fn())()).not.toThrow()
  })

  it('offer the question only when the assistant is available', () => {
    const askAssistant = vi.fn()
    expect(canAskAssistant({ ...base, assistantAvailable: false, askAssistant })).toBe(false)
    expect(canAskAssistant({ ...base, assistantAvailable: true, askAssistant })).toBe(true)
  })

  it('forward assistant resource citations until unsubscribed', () => {
    let listener: AssistantEventHandler | null = null
    const ctx = {
      ...base,
      onAssistantEvent: (h: AssistantEventHandler) => {
        listener = h
        return () => {
          listener = null
        }
      },
    }
    const handler = vi.fn(() => true)
    const stop = subscribeAssistant(ctx, handler)
    const event = {
      type: 'resource' as const,
      resource: 'onboardingjourneys',
      name: 'maya-patel-eng',
      path: 'journeys/maya-patel-eng',
    }
    expect(listener!(event)).toBe(true)
    expect(handler).toHaveBeenCalledWith(event)
    stop()
    expect(listener).toBeNull()
  })
})
