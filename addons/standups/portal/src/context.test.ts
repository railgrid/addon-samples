import { describe, expect, it, vi } from 'vitest'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'
import { canAskAssistant, subscribeAssistant, type StandupsContext } from './context'

const base = { addon: 'standups', cluster: 'team1' } as unknown as StandupsContext

describe('assistant hooks', () => {
  it('are absent on a console without an assistant', () => {
    expect(canAskAssistant(base)).toBe(false)
    expect(canAskAssistant(null)).toBe(false)
    expect(() => subscribeAssistant(base, vi.fn())()).not.toThrow()
  })

  it('offer Ask Assistant when available', () => {
    const askAssistant = vi.fn()
    expect(canAskAssistant({ ...base, assistantAvailable: false, askAssistant })).toBe(false)
    expect(canAskAssistant({ ...base, assistantAvailable: true, askAssistant })).toBe(true)
  })

  it('subscribes and unsubscribes to cited StandupTeam events', () => {
    let listener: AssistantEventHandler | null = null
    const ctx = { ...base, onAssistantEvent: (h: AssistantEventHandler) => { listener = h; return () => { listener = null } } }
    const handler = vi.fn(() => true)
    const stop = subscribeAssistant(ctx, handler)
    const event = { type: 'resource' as const, resource: 'standupteams', name: 'core-platform', path: 'teams/core-platform' }
    expect(listener!(event)).toBe(true)
    expect(handler).toHaveBeenCalledWith(event)
    stop()
    expect(listener).toBeNull()
  })
})
