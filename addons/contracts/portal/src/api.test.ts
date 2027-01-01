import { describe, expect, it, vi } from 'vitest'
import { contractsAPI, parseResult } from './api'

function jsonResponse(payload: unknown, status = 200): Response {
  return new Response(JSON.stringify(payload), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('contractsAPI', () => {
  it('wraps every verb POST body in the {"input": ...} envelope', async () => {
    const calls: Array<{ url: string; method?: string; body?: string }> = []
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push({
        url: String(input),
        method: init?.method,
        body: typeof init?.body === 'string' ? init.body : undefined,
      })
      return jsonResponse({ result: { ok: true } })
    })

    const api = contractsAPI({ cluster: 'team-alpha', fetch: fetchMock as unknown as typeof fetch })

    await api.send('acme-msa', { note: 'Ready for signature' })
    await api.sign('acme-msa', {
      signerName: 'Jane Doe',
      signerEmail: 'jane@acme.example',
      signerRole: 'Customer',
      signatureText: 'Jane Doe',
    })
    await api.voidAgreement('acme-msa', { reason: 'Replaced by v2' })
    await api.renew('acme-msa', { termMonths: 12, renewalNoticeDays: 45 })
    await api.verifyChain('acme-msa')
    await api.publishRedlineDoc('acme-msa', { library: 'default', redlineSummary: 'Capped liability' })

    expect(calls).toHaveLength(6)
    expect(calls.map(c => c.method)).toEqual(['POST', 'POST', 'POST', 'POST', 'POST', 'POST'])

    expect(calls[0].url).toContain('/agreements/acme-msa/send')
    expect(JSON.parse(calls[0].body!)).toEqual({ input: { note: 'Ready for signature' } })

    expect(calls[1].url).toContain('/agreements/acme-msa/sign')
    expect(JSON.parse(calls[1].body!)).toEqual({
      input: {
        signerName: 'Jane Doe',
        signerEmail: 'jane@acme.example',
        signerRole: 'Customer',
        signatureText: 'Jane Doe',
      },
    })

    expect(calls[2].url).toContain('/agreements/acme-msa/void')
    expect(JSON.parse(calls[2].body!)).toEqual({ input: { reason: 'Replaced by v2' } })

    expect(calls[3].url).toContain('/agreements/acme-msa/renew')
    expect(JSON.parse(calls[3].body!)).toEqual({ input: { termMonths: 12, renewalNoticeDays: 45 } })

    expect(calls[4].url).toContain('/agreements/acme-msa/verify-chain')
    expect(JSON.parse(calls[4].body!)).toEqual({ input: {} })

    expect(calls[5].url).toContain('/agreements/acme-msa/publish-redline-doc')
    expect(JSON.parse(calls[5].body!)).toEqual({
      input: { library: 'default', redlineSummary: 'Capped liability' },
    })
  })

  it('reads overview, audit, renewals, and integrations endpoints via GET', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      expect(init?.method).toBe('GET')
      return jsonResponse({ result: { url: String(input) } })
    })
    const api = contractsAPI({ cluster: 'ws-1', fetch: fetchMock as unknown as typeof fetch })

    await api.overview()
    await api.audit('northstar-msa', 'redline')
    await api.renewals(180)
    await api.integrations()

    expect(fetchMock).toHaveBeenCalledTimes(4)
    expect(String(fetchMock.mock.calls[0][0])).toContain('/overview')
    expect(String(fetchMock.mock.calls[1][0])).toContain('/audit?agreement=northstar-msa&q=redline')
    expect(String(fetchMock.mock.calls[2][0])).toContain('/renewals?withinDays=180')
    expect(String(fetchMock.mock.calls[3][0])).toContain('/integrations')
  })

  it('surfaces backend error envelopes cleanly', async () => {
    const res = jsonResponse({ error: { code: 'AlreadySigned', message: 'signer has already signed' } }, 409)
    await expect(parseResult(res)).rejects.toThrow('signer has already signed')
  })
})
