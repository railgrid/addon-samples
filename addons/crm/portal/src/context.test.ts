import { describe, expect, it, vi } from 'vitest'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'
import { canAskAssistant, subscribeAssistant, type CrmContext } from './context'

const base = { addon: 'crm', cluster: 'team1' } as unknown as CrmContext

describe('the assistant hooks', () => {
  it('are absent on a console without an assistant', () => {
    expect(canAskAssistant(base)).toBe(false)
    expect(canAskAssistant(null)).toBe(false)
    expect(() => subscribeAssistant(base, vi.fn())()).not.toThrow()
  })

  it('offer the question only when the assistant is available', () => {
    const askAssistant = vi.fn()
    expect(canAskAssistant({ ...base, assistantAvailable: false, askAssistant })).toBe(false)
    expect(canAskAssistant({ ...base, assistantAvailable: true, askAssistant })).toBe(true)
  })

  it('hand the page what the assistant cited, until unsubscribed', () => {
    let listener: AssistantEventHandler | null = null
    const ctx = { ...base, onAssistantEvent: (h: AssistantEventHandler) => { listener = h; return () => { listener = null } } }
    const handler = vi.fn(() => true)
    const stop = subscribeAssistant(ctx, handler)
    const event = { type: 'resource' as const, resource: 'deals', name: 'acme-q1', path: 'deals/acme-q1' }
    expect(listener!(event)).toBe(true)
    expect(handler).toHaveBeenCalledWith(event)
    stop()
    expect(listener).toBeNull()
  })
})
