import { describe, expect, it, vi } from 'vitest'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'
import { canAskAssistant, subscribeAssistant, type ReleaseGatesContext } from './context'

const base = { addon: 'release-gates', cluster: 'team1' } as unknown as ReleaseGatesContext

describe('assistant hooks', () => {
  it('handles consoles without assistant support', () => {
    expect(canAskAssistant(base)).toBe(false)
    expect(canAskAssistant(null)).toBe(false)
    expect(() => subscribeAssistant(base, vi.fn())()).not.toThrow()
  })

  it('enables Ask the assistant only when available', () => {
    const askAssistant = vi.fn()
    expect(canAskAssistant({ ...base, assistantAvailable: false, askAssistant })).toBe(false)
    expect(canAskAssistant({ ...base, assistantAvailable: true, askAssistant })).toBe(true)
  })

  it('delivers resource citation events until unsubscribed', () => {
    let listener: AssistantEventHandler | null = null
    const ctx = {
      ...base,
      onAssistantEvent: (h: AssistantEventHandler) => {
        listener = h
        return () => { listener = null }
      },
    }
    const handler = vi.fn(() => true)
    const stop = subscribeAssistant(ctx, handler)
    const event = { type: 'resource' as const, resource: 'freezewindows', name: 'q4', path: 'freezewindows/q4' }
    expect(listener!(event)).toBe(true)
    expect(handler).toHaveBeenCalledWith(event)
    stop()
    expect(listener).toBeNull()
  })
})
