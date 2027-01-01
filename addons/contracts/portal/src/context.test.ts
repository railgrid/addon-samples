import { describe, expect, it, vi } from 'vitest'
import { canAskAssistant, subscribeAssistant } from './context'

describe('context helpers', () => {
  it('guards optional assistant capabilities', () => {
    expect(canAskAssistant(null)).toBe(false)
    expect(canAskAssistant({ assistantAvailable: true, askAssistant: vi.fn() } as never)).toBe(true)

    const unsub = subscribeAssistant(null, () => false)
    expect(typeof unsub).toBe('function')
    unsub()
  })
})
