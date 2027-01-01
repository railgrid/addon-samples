import { describe, expect, it, vi } from 'vitest'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'
import { canAskAssistant, subscribeAssistant, type VendorsContext } from './context'

const base = { addon: 'vendors', cluster: 'ws1' } as unknown as VendorsContext

describe('assistant hooks', () => {
  it('are absent when assistant is unavailable', () => {
    expect(canAskAssistant(base)).toBe(false)
    expect(canAskAssistant(null)).toBe(false)
    expect(() => subscribeAssistant(base, vi.fn())()).not.toThrow()
  })

  it('reports availability when askAssistant is present', () => {
    const askAssistant = vi.fn()
    expect(canAskAssistant({ ...base, assistantAvailable: false, askAssistant })).toBe(false)
    expect(canAskAssistant({ ...base, assistantAvailable: true, askAssistant })).toBe(true)
  })

  it('subscribes and unsubscribes to assistant resource citations', () => {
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
    const event = { type: 'resource' as const, resource: 'vendors', name: 'snowflake-cloud', path: 'vendors/snowflake-cloud' }
    expect(listener!(event)).toBe(true)
    expect(handler).toHaveBeenCalledWith(event)
    stop()
    expect(listener).toBeNull()
  })
})
