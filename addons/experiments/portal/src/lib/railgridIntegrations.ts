import type { AddonFetch } from '@portal/addons/addonFetch'
import type { AddonContext } from '@portal/addons/addonContext'
import { addonTargetHref } from '@portal/addons/addonLinks'
import type { IntegrationResource, IntegrationStatus, IntegrationsResponse } from '../addon'

export type PlatformAddonKey =
  | 'code'
  | 'worksuite'
  | 'factory'
  | 'agents'
  | 'semantic-ai'
  | 'data-warehouse'

export interface PlatformProbeSpec {
  key: PlatformAddonKey
  label: string
  group: string
  version: string
  resource: string
  secondaryResource?: string
  defaultPath: string
  description: string
}

export const PLATFORM_SPECS: readonly PlatformProbeSpec[] = [
  {
    key: 'code',
    label: 'Code',
    group: 'code.railgrid.ai',
    version: 'v1alpha1',
    resource: 'repositories',
    secondaryResource: 'pullrequests',
    defaultPath: 'repositories',
    description: 'Link repositories & open pull requests to experiments.',
  },
  {
    key: 'worksuite',
    label: 'Worksuite',
    group: 'worksuite.railgrid.ai',
    version: 'v1alpha1',
    resource: 'documents',
    secondaryResource: 'documentlibraries',
    defaultPath: 'documents',
    description: 'Publish Statsig-style Experiment Readouts as collaborative docs.',
  },
  {
    key: 'factory',
    label: 'Factory',
    group: 'factory.providers.railgrid.ai',
    version: 'v1alpha1',
    resource: 'pipelines',
    secondaryResource: 'workitems',
    defaultPath: 'work',
    description: 'Create Draft rollout & feature-flag cleanup WorkItems.',
  },
  {
    key: 'agents',
    label: 'Agents',
    group: 'agents.ai.railgrid.ai',
    version: 'v1alpha1',
    resource: 'agents',
    defaultPath: '',
    description: 'Launch an Experiment Analyst thread pre-seeded with live stats.',
  },
  {
    key: 'semantic-ai',
    label: 'Semantic AI',
    group: 'semantic-ai.railgrid.ai',
    version: 'v1alpha1',
    resource: 'semanticmodels',
    defaultPath: 'models',
    description: 'Compile governed metric SQL from Ossie SemanticModels.',
  },
  {
    key: 'data-warehouse',
    label: 'Data Warehouse',
    group: 'data-warehouse.railgrid.ai',
    version: 'v1alpha1',
    resource: 'tables',
    secondaryResource: 'warehouses',
    defaultPath: 'tables',
    description: 'Execute SQL against imported tables to sync exposure & conversion data.',
  },
] as const

interface CachedProbe {
  at: number
  status: IntegrationStatus
}

const CACHE_TTL_MS = 60_000
const probeCache = new Map<string, CachedProbe>()

function cacheKey(cluster: string, addon: PlatformAddonKey): string {
  return `${cluster}::${addon}`
}

export function clearIntegrationProbeCache(cluster?: string): void {
  if (!cluster) {
    probeCache.clear()
    return
  }
  for (const key of probeCache.keys()) {
    if (key.startsWith(`${cluster}::`)) probeCache.delete(key)
  }
}

interface RawKubeItem {
  metadata?: { name?: string; uid?: string }
  spec?: Record<string, unknown>
  status?: Record<string, unknown>
}

function asStr(v: unknown): string {
  return typeof v === 'string' ? v.trim() : ''
}

function projectResource(spec: PlatformProbeSpec, item: RawKubeItem, isSecondary = false): IntegrationResource {
  const name = asStr(item.metadata?.name)
  const sp = item.spec ?? {}
  const st = item.status ?? {}

  if (spec.key === 'code' && !isSecondary) {
    const owner = asStr(sp.owner)
    const repo = asStr(sp.name)
    const displayName = owner && repo ? `${owner}/${repo}` : repo || name
    return {
      name,
      displayName,
      kind: 'Repository',
      subtitle: asStr(sp.description),
      meta: { defaultBranch: asStr(sp.defaultBranch) || 'main' },
    }
  }
  if (spec.key === 'code' && isSecondary) {
    return {
      name,
      displayName: asStr(sp.title) || name,
      kind: 'PullRequest',
      subtitle: asStr(sp.branch),
      status: asStr(st.phase) || asStr(st.state) || 'open',
      url: asStr(st.htmlURL) || asStr(st.url),
      meta: {
        repositoryRef: asStr(sp.repositoryRef),
        branch: asStr(sp.branch),
        number: String(st.number ?? sp.number ?? ''),
      },
    }
  }
  if (spec.key === 'worksuite' && !isSecondary) {
    return { name, displayName: asStr(sp.title) || name, kind: 'Document' }
  }
  if (spec.key === 'factory' && !isSecondary) {
    return {
      name,
      displayName: asStr(sp.displayName) || name,
      kind: 'Pipeline',
      subtitle: asStr(sp.repositoryRef),
      status: st.ready === true ? 'Ready' : 'NotReady',
      meta: { repositoryRef: asStr(sp.repositoryRef) },
    }
  }
  if (spec.key === 'factory' && isSecondary) {
    const pr = (st.pullRequest ?? {}) as Record<string, unknown>
    return {
      name,
      displayName: asStr(sp.title) || name,
      kind: 'WorkItem',
      subtitle: asStr(sp.pipelineRef),
      status: asStr(st.phase) || asStr(sp.state) || 'Draft',
      url: asStr(pr.url),
      meta: { pipelineRef: asStr(sp.pipelineRef), state: asStr(sp.state) || 'Draft' },
    }
  }
  if (spec.key === 'semantic-ai') {
    return {
      name,
      displayName: asStr(sp.displayName) || name,
      kind: 'SemanticModel',
      subtitle: asStr(sp.description),
      status: st.ready === true ? 'Ready' : 'Draft',
    }
  }
  if (spec.key === 'data-warehouse' && !isSecondary) {
    const qualified = [asStr(sp.catalog), asStr(sp.schema), asStr(sp.table)].filter(Boolean).join('.')
    return {
      name,
      displayName: asStr(sp.displayName) || name,
      kind: 'Table',
      subtitle: qualified,
      meta: {
        uid: asStr(item.metadata?.uid),
        warehouseRef: asStr(sp.warehouseRef),
        qualified,
      },
    }
  }
  return {
    name,
    displayName: asStr(sp.displayName) || asStr(sp.title) || name,
    kind: isSecondary ? spec.secondaryResource ?? 'Item' : spec.resource,
    subtitle: asStr(sp.description),
  }
}

async function fetchKubeList(
  fetcher: AddonFetch,
  cluster: string,
  group: string,
  version: string,
  resource: string,
): Promise<{ ok: boolean; status: number; items: RawKubeItem[] }> {
  const path = `/clusters/${encodeURIComponent(cluster)}/apis/${group}/${version}/${resource}?limit=50`
  try {
    const resp = await fetcher(path, { method: 'GET', headers: { Accept: 'application/json' } })
    if (resp.status === 404 || resp.status === 403 || resp.status === 401) {
      return { ok: false, status: resp.status, items: [] }
    }
    if (!resp.ok) {
      return { ok: false, status: resp.status, items: [] }
    }
    const data = (await resp.json()) as { items?: RawKubeItem[] }
    return { ok: true, status: resp.status, items: Array.isArray(data?.items) ? data.items : [] }
  } catch {
    return { ok: false, status: 0, items: [] }
  }
}

/**
 * Probes one platform add-on group cleanly via ctx.fetch and caches 404/403
 * unavailability so pages never spam missing optional groups.
 */
export async function probePlatformGroup(
  ctx: Pick<AddonContext, 'fetch' | 'cluster'>,
  spec: PlatformProbeSpec,
  force = false,
): Promise<IntegrationStatus> {
  const key = cacheKey(ctx.cluster, spec.key)
  const cached = probeCache.get(key)
  if (!force && cached && Date.now() - cached.at < CACHE_TTL_MS) {
    return cached.status
  }

  const primary = await fetchKubeList(ctx.fetch, ctx.cluster, spec.group, spec.version, spec.resource)
  if (!primary.ok) {
    const status: IntegrationStatus = {
      addon: spec.key,
      group: spec.group,
      available: false,
      count: 0,
      reason: primary.status === 403 || primary.status === 401
        ? 'permission not granted in this workspace'
        : 'not bound in this workspace',
      items: [],
    }
    probeCache.set(key, { at: Date.now(), status })
    return status
  }

  let secondary: IntegrationResource[] = []
  let secondaryCount = 0
  if (spec.secondaryResource) {
    const sec = await fetchKubeList(ctx.fetch, ctx.cluster, spec.group, spec.version, spec.secondaryResource)
    if (sec.ok) {
      secondaryCount = sec.items.length
      secondary = sec.items.map(item => projectResource(spec, item, true))
    }
  }

  const status: IntegrationStatus = {
    addon: spec.key,
    group: spec.group,
    available: true,
    count: primary.items.length,
    secondaryCount,
    items: primary.items.map(item => projectResource(spec, item, false)),
    ...(secondary.length ? { secondary } : {}),
  }
  probeCache.set(key, { at: Date.now(), status })
  return status
}

/**
 * Probes all 6 Railgrid platform groups in parallel directly via ctx.fetch.
 * Used as a fallback or companion to backend GET /integrations.
 */
export async function probeAllPlatformGroups(
  ctx: Pick<AddonContext, 'fetch' | 'cluster'>,
  force = false,
): Promise<IntegrationsResponse> {
  const entries = await Promise.all(PLATFORM_SPECS.map(spec => probePlatformGroup(ctx, spec, force)))
  const integrations: Record<string, IntegrationStatus> = {}
  for (const st of entries) {
    integrations[st.addon] = st
  }
  return {
    order: PLATFORM_SPECS.map(s => s.key),
    integrations,
  }
}

export function platformAddonHref(ctx: AddonContext, addon: PlatformAddonKey, path?: string): string | undefined {
  const spec = PLATFORM_SPECS.find(s => s.key === addon)
  return addonTargetHref(ctx, { addon, path: path ?? spec?.defaultPath })
}

export function platformSpecOf(addon: string): PlatformProbeSpec | undefined {
  return PLATFORM_SPECS.find(s => s.key === addon)
}

export interface DirectWorksuitePublishInput {
  name?: string
  title: string
  markdown: string
  libraryName?: string
}

export interface DirectWorksuitePublishResult {
  ok: boolean
  status: number
  documentRef?: string
  title?: string
  error?: string
}

/**
 * Calls Worksuite's virtual `documentlibraries/<lib>/create-document` verb
 * directly using the signed-in user's Console session (`ctx.fetch`), serving
 * as an honest fallback when the add-on backend's cross-addon `verbcall`
 * receives 404/403 from kcp/Worksuite.
 */
export async function publishWorksuiteDocumentDirect(
  ctx: Pick<AddonContext, 'fetch' | 'cluster'>,
  input: DirectWorksuitePublishInput,
): Promise<DirectWorksuitePublishResult> {
  const lib = (input.libraryName || 'default').trim() || 'default'
  const path = `/clusters/${encodeURIComponent(ctx.cluster)}/apis/worksuite.railgrid.ai/v1alpha1/documentlibraries/${encodeURIComponent(lib)}/create-document`
  const payload: Record<string, unknown> = {
    title: input.title,
    markdown: input.markdown,
  }
  if (input.name?.trim()) {
    payload.name = input.name.trim()
  }
  try {
    const resp = await ctx.fetch(path, {
      method: 'POST',
      headers: {
        Accept: 'application/json',
        'Content-Type': 'application/json',
      },
      body: JSON.stringify({ input: payload }),
    })
    const text = await resp.text()
    let parsed: {
      result?: { document?: { name?: string; title?: string } }
      error?: { message?: string; code?: string }
      message?: string
    } = {}
    try {
      parsed = text ? JSON.parse(text) : {}
    } catch {
      // Non-JSON response; use HTTP status below.
    }
    if (!resp.ok || parsed.error) {
      const msg =
        parsed.error?.message ||
        parsed.message ||
        (resp.status === 403
          ? 'Worksuite denied document creation for your session (HTTP 403).'
          : resp.status === 404
            ? 'Worksuite DocumentLibrary endpoint was not found in this workspace (HTTP 404).'
            : `Worksuite returned HTTP ${resp.status}.`)
      return { ok: false, status: resp.status, error: msg }
    }
    const doc = parsed.result?.document
    return {
      ok: true,
      status: resp.status,
      documentRef: doc?.name || input.name,
      title: doc?.title || input.title,
    }
  } catch (err) {
    return {
      ok: false,
      status: 0,
      error: err instanceof Error ? err.message : String(err),
    }
  }
}
