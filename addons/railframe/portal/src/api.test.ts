import { describe, expect, it } from 'vitest'
import type { CaptureStreamEvent } from './addon'
import { endpointResult, railframeAPI } from './api'

function fakeFetch(answer: (url: string, init?: RequestInit) => Response) {
  const calls: Array<{ url: string; init?: RequestInit }> = []
  const fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    calls.push({ url, init })
    return answer(url, init)
  }
  return { fetch, calls }
}

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const api = '/clusters/team1/apis/railframe.samples.railgrid.ai/v1alpha1'

describe('railframeAPI', () => {
  it('lists VideoProjects and RenderJobs through ctx.fetch', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.includes('/videoprojects')) {
        return json({ kind: 'VideoProjectList', metadata: {}, items: [{ metadata: { name: 'launch-reel' } }] })
      }
      return json({ kind: 'RenderJobList', metadata: {}, items: [{ metadata: { name: 'job-1' } }] })
    })
    const client = railframeAPI({ fetch, cluster: 'team1' })
    const projects = await client.list()
    const jobs = await client.listRenderJobs()
    expect(projects.map(p => p.metadata.name)).toEqual(['launch-reel'])
    expect(jobs.map(j => j.metadata.name)).toEqual(['job-1'])
    expect(calls[0].url.startsWith(`${api}/videoprojects`)).toBe(true)
    expect(calls[1].url.startsWith(`${api}/renderjobs`)).toBe(true)
  })

  it('calls VideoProject verbs (seed-scaffold, sync-compositions, set-preview-access, capture-frame)', async () => {
    const { fetch, calls } = fakeFetch(url => {
      if (url.endsWith('/seed-scaffold')) {
        return json({ result: { videoProject: 'launch-reel', projectName: 'demo', seedTemplate: 'marketing-demo', filesCount: 5, synced: true } })
      }
      if (url.endsWith('/sync-compositions')) {
        return json({ result: { videoProject: 'launch-reel', projectName: 'demo', browserInstance: 'rf-b', activeCompositionId: 'LaunchPromo', compositions: [] } })
      }
      if (url.endsWith('/set-preview-access')) {
        return json({ result: { videoProject: 'launch-reel', projectName: 'demo', mode: 'public', previewPrivate: false } })
      }
      return json({ result: { compositionId: 'LaunchPromo', frame: 12, width: 1280, height: 720, mediaType: 'image/png', imageBase64: 'AAA' } })
    })
    const client = railframeAPI({ fetch, cluster: 'team1' })
    const seeded = await client.seedScaffold('launch-reel', 'marketing-demo')
    const synced = await client.syncCompositions('launch-reel')
    const preview = await client.setPreviewAccess('launch-reel', 'public')
    const captured = await client.captureFrame('launch-reel', { compositionId: 'LaunchPromo', frame: 12 })

    expect(seeded.synced).toBe(true)
    expect(synced.activeCompositionId).toBe('LaunchPromo')
    expect(preview.previewPrivate).toBe(false)
    expect(captured.frame).toBe(12)
    expect(calls.map(c => c.url)).toEqual([
      `${api}/videoprojects/launch-reel/seed-scaffold`,
      `${api}/videoprojects/launch-reel/sync-compositions`,
      `${api}/videoprojects/launch-reel/set-preview-access`,
      `${api}/videoprojects/launch-reel/capture-frame`,
    ])
    expect(JSON.parse(String(calls[0].init?.body))).toEqual({ input: { seedTemplate: 'marketing-demo' } })
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({ input: { mode: 'public' } })
    expect(JSON.parse(String(calls[3].init?.body))).toEqual({ input: { compositionId: 'LaunchPromo', frame: 12 } })
  })

  it('streams NDJSON events from capture-frames and throws on stream error events', async () => {
    const ndjson = [
      JSON.stringify({ type: 'start', compositionId: 'LaunchPromo', totalFrames: 2, width: 640, height: 360, format: 'jpeg' }),
      JSON.stringify({ type: 'frame', index: 0, frame: 0, width: 640, height: 360, mediaType: 'image/jpeg', imageBase64: 'f0' }),
      JSON.stringify({ type: 'frame', index: 1, frame: 1, width: 640, height: 360, mediaType: 'image/jpeg', imageBase64: 'f1' }),
      JSON.stringify({ type: 'done', captured: 2 }),
    ].join('\n')

    const { fetch, calls } = fakeFetch(
      () => new Response(ndjson, { status: 200, headers: { 'Content-Type': 'application/x-ndjson' } }),
    )
    const client = railframeAPI({ fetch, cluster: 'team1' })
    const events: CaptureStreamEvent[] = []
    const res = await client.captureFramesStream('launch-reel', { startFrame: 0, endFrame: 1 }, ev => {
      events.push(ev)
    })
    expect(res.captured).toBe(2)
    expect(events.map(e => e.type)).toEqual(['start', 'frame', 'frame', 'done'])
    expect(calls[0].url).toBe(`${api}/videoprojects/launch-reel/capture-frames`)

    const errNdjson = JSON.stringify({ type: 'error', error: 'browser not ready', captured: 0 }) + '\n'
    const errClient = railframeAPI({
      fetch: async () => new Response(errNdjson, { status: 200, headers: { 'Content-Type': 'application/x-ndjson' } }),
      cluster: 'team1',
    })
    await expect(errClient.captureFramesStream('launch-reel', {}, () => {})).rejects.toThrow('browser not ready')
  })

  it('calls backend renders endpoints (GET/POST/DELETE)', async () => {
    const { fetch, calls } = fakeFetch((_url, init) => {
      if (init?.method === 'POST') return json({ result: { render: { id: 'r1', videoProject: 'launch-reel' } } })
      if (init?.method === 'DELETE') return json({ result: { deleted: true, id: 'r1' } })
      return json({ result: { renders: [{ id: 'r1', videoProject: 'launch-reel' }] } })
    })
    const client = railframeAPI({ fetch, cluster: 'team1' })
    const listOut = await client.listRenders('launch-reel', 20)
    const createOut = await client.createRender({
      videoProject: 'launch-reel',
      compositionId: 'LaunchPromo',
      mode: 'mp4-client',
      fps: 30,
      width: 1280,
      height: 720,
      durationFrames: 150,
    })
    const delOut = await client.deleteRender('r1')

    expect(listOut.renders[0].id).toBe('r1')
    expect(createOut.render.id).toBe('r1')
    expect(delOut).toEqual({ deleted: true, id: 'r1' })
    expect(calls[0].url).toBe(`${api}/renders?videoProject=launch-reel&limit=20`)
    expect(calls[1].url).toBe(`${api}/renders`)
    expect(calls[2].url).toBe(`${api}/renders/r1`)
  })

  it('lists workspace apps projects, files, uploads public/ assets, and fetches files-raw', async () => {
    const appsApi = '/clusters/team1/apis/apps.ai.railgrid.ai/v1alpha1'
    const { fetch, calls } = fakeFetch((url, init) => {
      if (url.startsWith(`${appsApi}/projects?`) || url === `${appsApi}/projects`) {
        return json({
          kind: 'ProjectList',
          metadata: {},
          items: [{ metadata: { name: 'demo-app' }, spec: { displayName: 'Demo App', templateName: 'simple-webapp' }, status: { phase: 'Ready' } }],
        })
      }
      if (url.endsWith('/files')) {
        return json({ result: { files: [{ path: 'public/theme.mp3', size: 1200 }] } })
      }
      if (url.endsWith('/files-upload')) {
        return json({ result: { uploaded: true } })
      }
      if (url.includes('/files-raw?path=')) {
        return new Response(new Uint8Array([1, 2, 3, 4]), { status: 200 })
      }
      return json({ error: { message: `unexpected ${init?.method} ${url}` } }, 404)
    })

    const client = railframeAPI({ fetch, cluster: 'team1' })
    const appsProjects = await client.listAppsProjects()
    expect(appsProjects).toEqual([{ name: 'demo-app', displayName: 'Demo App', template: 'simple-webapp', phase: 'Ready' }])

    const files = await client.listProjectFiles('demo-app')
    expect(files).toEqual([{ path: 'public/theme.mp3', name: undefined, size: 1200 }])

    await client.uploadProjectAsset('demo-app', 'theme.mp3', 'AQID', 'public')
    expect(JSON.parse(String(calls[2].init?.body))).toEqual({
      input: {
        dir: 'public',
        overwrite: true,
        files: [{ name: 'theme.mp3', content: 'AQID', encoding: 'base64' }],
      },
    })

    const raw = await client.fetchProjectRawFile('demo-app', 'public/theme.mp3')
    expect(new Uint8Array(raw)).toEqual(new Uint8Array([1, 2, 3, 4]))
    expect(calls[3].url).toBe(`${appsApi}/projects/demo-app/files-raw?path=public%2Ftheme.mp3`)
  })
})

describe('endpointResult', () => {
  it("throws the add-on's error", async () => {
    await expect(endpointResult(json({ error: { code: 'Forbidden', message: 'you may not list renders' } }, 403))).rejects.toThrow(
      'you may not list renders',
    )
  })
  it("throws kcp's refusal", async () => {
    await expect(endpointResult(json({ kind: 'Status', message: 'renders is forbidden' }, 403))).rejects.toThrow('forbidden')
  })
})
