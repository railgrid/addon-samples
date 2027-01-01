import { describe, expect, it } from 'vitest'
import {
  clearIntegrationProbeCache,
  probeAllPlatformGroups,
  publishWorksuiteDocumentDirect,
} from './railgridIntegrations'

describe('railgridIntegrations probe & 404/403 caching', () => {
  it('caches 404/403 platform groups as unavailable without re-fetching and projects Code PR phase/htmlURL', async () => {
    clearIntegrationProbeCache('ws-cache-test')
    let calls = 0
    const fetch = async (input: RequestInfo | URL) => {
      calls++
      const url = String(input)
      if (url.includes('semantic-ai.railgrid.ai')) {
        return new Response('not found', { status: 404 })
      }
      if (url.includes('data-warehouse.railgrid.ai')) {
        return new Response('forbidden', { status: 403 })
      }
      if (url.includes('code.railgrid.ai/v1alpha1/repositories')) {
        return new Response(
          JSON.stringify({ items: [{ metadata: { name: 'addon-experiments' }, spec: { owner: 'railgrid/addon-samples', name: 'addon-experiments' } }] }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      if (url.includes('code.railgrid.ai/v1alpha1/pullrequests')) {
        return new Response(
          JSON.stringify({
            items: [
              {
                metadata: { name: 'pr-99' },
                spec: { title: 'feat: drawer', repositoryRef: 'addon-experiments', branch: 'feat/drawer' },
                status: { phase: 'Merged', htmlURL: 'https://github.com/railgrid/addon-samples/tree/main/addons/experiments/pull/99', number: 99 },
              },
            ],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        )
      }
      return new Response(JSON.stringify({ items: [] }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    }

    const first = await probeAllPlatformGroups({ fetch, cluster: 'ws-cache-test' })
    expect(first.integrations['semantic-ai'].available).toBe(false)
    expect(first.integrations['data-warehouse'].available).toBe(false)
    expect(first.integrations['code'].available).toBe(true)
    expect(first.integrations['code'].count).toBe(1)
    expect(first.integrations['code'].secondary?.[0]).toMatchObject({
      name: 'pr-99',
      status: 'Merged',
      url: 'https://github.com/railgrid/addon-samples/tree/main/addons/experiments/pull/99',
    })
    const callsAfterFirst = calls

    const second = await probeAllPlatformGroups({ fetch, cluster: 'ws-cache-test' })
    expect(second.integrations['semantic-ai'].available).toBe(false)
    expect(calls).toBe(callsAfterFirst)
  })
})

describe('publishWorksuiteDocumentDirect', () => {
  it('posts directly to Worksuite documentlibraries/default/create-document and returns created doc ref', async () => {
    let seenUrl = ''
    let seenBody = ''
    const fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
      seenUrl = String(input)
      seenBody = String(init?.body ?? '')
      return new Response(
        JSON.stringify({ result: { document: { name: 'doc-exp-1234', title: 'Readout: Checkout' } } }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      )
    }

    const res = await publishWorksuiteDocumentDirect(
      { fetch, cluster: 'ws-123' },
      { name: 'readout-checkout', title: 'Readout: Checkout', markdown: '# Readout' },
    )
    expect(seenUrl).toBe('/clusters/ws-123/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/default/create-document')
    expect(JSON.parse(seenBody)).toEqual({
      input: { name: 'readout-checkout', title: 'Readout: Checkout', markdown: '# Readout' },
    })
    expect(res).toEqual({
      ok: true,
      status: 200,
      documentRef: 'doc-exp-1234',
      title: 'Readout: Checkout',
    })
  })

  it('surfaces honest 403/404 and network errors without throwing', async () => {
    const res403 = await publishWorksuiteDocumentDirect(
      { fetch: async () => new Response('', { status: 403 }), cluster: 'ws-1' },
      { title: 'T', markdown: '# M' },
    )
    expect(res403.ok).toBe(false)
    expect(res403.status).toBe(403)
    expect(res403.error).toContain('HTTP 403')

    const res404 = await publishWorksuiteDocumentDirect(
      { fetch: async () => new Response(JSON.stringify({ error: { message: 'library not found' } }), { status: 404 }), cluster: 'ws-1' },
      { title: 'T', markdown: '# M', libraryName: 'custom-lib' },
    )
    expect(res404.ok).toBe(false)
    expect(res404.status).toBe(404)
    expect(res404.error).toBe('library not found')

    const resErr = await publishWorksuiteDocumentDirect(
      { fetch: async () => { throw new Error('network reset') }, cluster: 'ws-1' },
      { title: 'T', markdown: '# M' },
    )
    expect(resErr.ok).toBe(false)
    expect(resErr.status).toBe(0)
    expect(resErr.error).toContain('network reset')
  })
})
