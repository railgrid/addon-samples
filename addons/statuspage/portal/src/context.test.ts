import { describe, expect, it, vi } from 'vitest'
import { canAskAssistant, subscribeAssistant, type StatuspageContext } from './context'

describe('context helpers', () => {
  it('guards askAssistant availability', () => {
    expect(canAskAssistant(null)).toBe(false)
    expect(canAskAssistant({ assistantAvailable: false } as StatuspageContext)).toBe(false)
    expect(canAskAssistant({ assistantAvailable: true, askAssistant: vi.fn() } as unknown as StatuspageContext)).toBe(true)
  })

  it('subscribes and safely no-ops without onAssistantEvent', () => {
    const noop = subscribeAssistant(null, () => false)
    expect(() => noop()).not.toThrow()

    const unsub = vi.fn()
    const onAssistantEvent = vi.fn(() => unsub)
    const ctx = { onAssistantEvent } as unknown as StatuspageContext
    const handler = () => true
    const off = subscribeAssistant(ctx, handler)
    expect(onAssistantEvent).toHaveBeenCalledWith(handler)
    off()
    expect(unsub).toHaveBeenCalled()
  })
})
