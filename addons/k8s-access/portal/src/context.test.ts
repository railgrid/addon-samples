import { describe, expect, it, vi } from 'vitest'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'
import { canAskAssistant, subscribeAssistant, type K8sAccessContext } from './context'

const base = { addon: 'k8s-access', cluster: 'team1' } as unknown as K8sAccessContext

describe('assistant hooks', () => {
  it('handle older consoles without assistant fields', () => {
    expect(canAskAssistant(base)).toBe(false)
    expect(canAskAssistant(null)).toBe(false)
    expect(() => subscribeAssistant(base, vi.fn())()).not.toThrow()
  })

  it('enable Ask the assistant only when available', () => {
    const askAssistant = vi.fn()
    expect(canAskAssistant({ ...base, assistantAvailable: false, askAssistant })).toBe(false)
    expect(canAskAssistant({ ...base, assistantAvailable: true, askAssistant })).toBe(true)
  })

  it('deliver resource citations until unsubscribed', () => {
    let listener: AssistantEventHandler | null = null
    const ctx = {
      ...base,
      onAssistantEvent: (h: AssistantEventHandler) => {
        listener = h
        return () => {
          listener = null
        }
      },
    }
    const handler = vi.fn(() => true)
    const stop = subscribeAssistant(ctx, handler)
    const event = {
      type: 'resource' as const,
      resource: 'accesspolicies',
      name: 'prod-view',
      path: 'accesspolicies/prod-view',
    }
    expect(listener!(event)).toBe(true)
    expect(handler).toHaveBeenCalledWith(event)
    stop()
    expect(listener).toBeNull()
  })
})
