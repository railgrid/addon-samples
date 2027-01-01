import { describe, expect, it, vi } from 'vitest'
import type { AssistantEventHandler } from '@portal/addons/assistantEvents'
import { canAskAssistant, clearRecruitingViewState, publishRecruitingViewState, subscribeAssistant, type RecruitingContext } from './context'

const base = { addon: 'recruiting', cluster: 'team1' } as unknown as RecruitingContext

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
    const event = { type: 'resource' as const, resource: 'candidates', name: 'elena-rostova', path: 'candidates/elena-rostova' }
    expect(listener!(event)).toBe(true)
    expect(handler).toHaveBeenCalledWith(event)
    stop()
    expect(listener).toBeNull()
  })

  it('gates skillTags in publishViewState on viewStateSkillTags', () => {
    const pub = vi.fn()
    publishRecruitingViewState({ ...base, publishViewState: pub, viewStateSkillTags: false }, 'pipeline')
    expect(pub).toHaveBeenLastCalledWith({ mode: 'pipeline' })
    publishRecruitingViewState({ ...base, publishViewState: pub, viewStateSkillTags: true }, 'candidate-detail', { candidate: 'elena' })
    expect(pub).toHaveBeenLastCalledWith({ mode: 'candidate-detail', location: { candidate: 'elena' }, skillTags: ['recruiting', 'hiring'] })
    clearRecruitingViewState({ ...base, publishViewState: pub })
    expect(pub).toHaveBeenLastCalledWith(null)
  })
})
