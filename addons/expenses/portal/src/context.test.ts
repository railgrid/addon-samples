import { describe, expect, it, vi } from 'vitest'
import { canAskAssistant, subscribeAssistant, type ExpensesContext } from './context'

describe('context helpers', () => {
  it('checks assistant availability safely', () => {
    expect(canAskAssistant(null)).toBe(false)
    expect(canAskAssistant(undefined)).toBe(false)
    expect(canAskAssistant({ assistantAvailable: false } as ExpensesContext)).toBe(false)
    expect(canAskAssistant({ assistantAvailable: true, askAssistant: vi.fn() } as unknown as ExpensesContext)).toBe(true)
  })

  it('subscribes and unsubscribes when supported', () => {
    const off = vi.fn()
    const onAssistantEvent = vi.fn(() => off)
    const unsubscribe = subscribeAssistant(
      { onAssistantEvent } as unknown as ExpensesContext,
      () => false,
    )
    expect(onAssistantEvent).toHaveBeenCalledOnce()
    unsubscribe()
    expect(off).toHaveBeenCalledOnce()

    const noop = subscribeAssistant(null, () => false)
    expect(() => noop()).not.toThrow()
  })
})
