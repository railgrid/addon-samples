import { describe, expect, it } from 'vitest'
import { canAskAssistant, subscribeAssistant, type WikiContext } from './context'

describe('context helpers', () => {
  it('reports whether assistant is available', () => {
    expect(canAskAssistant(null)).toBe(false)
    expect(canAskAssistant({} as WikiContext)).toBe(false)
    expect(canAskAssistant({ assistantAvailable: true, askAssistant: () => {} } as unknown as WikiContext)).toBe(true)
  })

  it('subscribes safely when host omits onAssistantEvent', () => {
    const unsub = subscribeAssistant(null, () => false)
    expect(() => unsub()).not.toThrow()
  })
})
