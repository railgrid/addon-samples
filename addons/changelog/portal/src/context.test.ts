import { describe, expect, it, vi } from 'vitest'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'
import { canAskAssistant, subscribeAssistant, type ChangelogContext } from './context'

const base = { addon: 'changelog', cluster: 'team1' } as unknown as ChangelogContext

describe('assistant hooks', () => {
  it('handles consoles without assistant hooks', () => {
    expect(canAskAssistant(base)).toBe(false)
    expect(canAskAssistant(null)).toBe(false)
    expect(() => subscribeAssistant(base, vi.fn())()).not.toThrow()
  })

  it('reports availability when assistant is configured', () => {
    const askAssistant = vi.fn()
    expect(canAskAssistant({ ...base, assistantAvailable: false, askAssistant })).toBe(false)
    expect(canAskAssistant({ ...base, assistantAvailable: true, askAssistant })).toBe(true)
  })

  it('dispatches assistant resource events until unsubscribed', () => {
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
    const event = { type: 'resource' as const, resource: 'releasenotes', name: 'v2-6-0', path: 'releases/v2-6-0' }
    expect(listener!(event)).toBe(true)
    expect(handler).toHaveBeenCalledWith(event)
    stop()
    expect(listener).toBeNull()
  })
})
