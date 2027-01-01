import { describe, expect, it } from 'vitest'
import { canAskAssistant, subscribeAssistant, type SchedulerContext } from './context'

describe('context helpers', () => {
  it('returns false when assistant is unavailable', () => {
    expect(canAskAssistant(null)).toBe(false)
    expect(canAskAssistant({ assistantAvailable: false } as SchedulerContext)).toBe(false)
  })

  it('returns true when assistantAvailable and askAssistant are present', () => {
    const ctx = { assistantAvailable: true, askAssistant: () => {} } as unknown as SchedulerContext
    expect(canAskAssistant(ctx)).toBe(true)
  })

  it('returns a safe noop unsubscribe when onAssistantEvent is absent', () => {
    const unsub = subscribeAssistant(null, () => false)
    expect(() => unsub()).not.toThrow()
  })
})
