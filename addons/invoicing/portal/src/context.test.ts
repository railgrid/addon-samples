import { describe, expect, it, vi } from 'vitest'
import { canAskAssistant, subscribeAssistant, type InvoicingContext } from './context'

const base = { addon: 'invoicing', cluster: 'team1' } as unknown as InvoicingContext

describe('assistant context helpers', () => {
  it('checks whether askAssistant is available', () => {
    expect(canAskAssistant(null)).toBe(false)
    expect(canAskAssistant(base)).toBe(false)
    expect(canAskAssistant({ ...base, assistantAvailable: true, askAssistant: vi.fn() })).toBe(true)
  })

  it('subscribes safely when onAssistantEvent is absent or present', () => {
    expect(() => subscribeAssistant(null, () => false)()).not.toThrow()
    expect(() => subscribeAssistant(base, () => false)()).not.toThrow()
    const unsub = vi.fn()
    const onAssistantEvent = vi.fn(() => unsub)
    const handler = () => true
    subscribeAssistant({ ...base, onAssistantEvent }, handler)()
    expect(onAssistantEvent).toHaveBeenCalledWith(handler)
    expect(unsub).toHaveBeenCalledOnce()
  })
})
