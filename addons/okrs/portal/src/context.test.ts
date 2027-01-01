import { describe, expect, it } from 'vitest'
import { canAskAssistant, subscribeAssistant } from './context'

describe('context helpers', () => {
  it('detects assistant availability safely', () => {
    expect(canAskAssistant(null)).toBe(false)
    expect(canAskAssistant({ assistantAvailable: true, askAssistant: () => {} } as never)).toBe(true)
  })

  it('returns no-op unsubscribe when assistant events are unsupported', () => {
    const unsub = subscribeAssistant(null, () => false)
    expect(typeof unsub).toBe('function')
    unsub()
  })
})
