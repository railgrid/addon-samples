import { describe, expect, it, vi } from 'vitest'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'
import { canAskAssistant, subscribeAssistant, type AssetsContext } from './context'

const base = { addon: 'assets', cluster: 'team1' } as unknown as AssetsContext

describe('assistant hooks', () => {
  it('are safe when console has no assistant', () => {
    expect(canAskAssistant(base)).toBe(false)
    expect(canAskAssistant(null)).toBe(false)
    expect(() => subscribeAssistant(base, vi.fn())()).not.toThrow()
  })

  it('offer assistant when available', () => {
    const askAssistant = vi.fn()
    expect(canAskAssistant({ ...base, assistantAvailable: false, askAssistant })).toBe(false)
    expect(canAskAssistant({ ...base, assistantAvailable: true, askAssistant })).toBe(true)
  })

  it('delivers cited resource events until unsubscribed', () => {
    let listener: AssistantEventHandler | null = null
    const ctx = { ...base, onAssistantEvent: (h: AssistantEventHandler) => { listener = h; return () => { listener = null } } }
    const handler = vi.fn(() => true)
    const stop = subscribeAssistant(ctx, handler)
    const event = { type: 'resource' as const, resource: 'assets', name: 'mbp-16-m4-01', path: 'assets/mbp-16-m4-01' }
    expect(listener!(event)).toBe(true)
    expect(handler).toHaveBeenCalledWith(event)
    stop()
    expect(listener).toBeNull()
  })
})
