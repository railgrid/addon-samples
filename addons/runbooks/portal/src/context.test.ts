import { describe, expect, it, vi } from 'vitest'
import { canAskAssistant, subscribeAssistant, type RunbooksContext } from './context'

describe('context helpers', () => {
  it('handles older consoles without assistant helpers', () => {
    expect(canAskAssistant(null)).toBe(false)
    expect(canAskAssistant({} as RunbooksContext)).toBe(false)
    const unsub = subscribeAssistant({} as RunbooksContext, vi.fn())
    expect(typeof unsub).toBe('function')
    unsub()
  })

  it('detects and subscribes when assistant is available', () => {
    const off = vi.fn()
    const onAssistantEvent = vi.fn(() => off)
    const ctx = { assistantAvailable: true, askAssistant: vi.fn(), onAssistantEvent } as unknown as RunbooksContext
    expect(canAskAssistant(ctx)).toBe(true)
    const handler = vi.fn(() => false)
    const unsub = subscribeAssistant(ctx, handler)
    expect(onAssistantEvent).toHaveBeenCalledWith(handler)
    unsub()
    expect(off).toHaveBeenCalledOnce()
  })
})
