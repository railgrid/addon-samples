// Every request of the assets add-on's pages goes through ctx.fetch.
// All verb POSTs strictly wrap payloads in {"input": ...} per sdk/addon.Input.
import { createKubeClient, kubeResourcePath, type KubeClient, type KubeResourceRef } from '@portal/portalkit/kube'
import type { WatchTarget } from '@portal/portalkit/watch'
import {
  assetDetailEndpoint,
  assetsRef,
  categoriesRef,
  exportEndpoint,
  licensesEndpoint,
  overviewEndpoint,
  type Asset,
  type AssetCategory,
  type AssetDetailResponse,
  type AssetState,
  type Assignment,
  type LicensesResponse,
  type MaintenanceEvent,
  type MaintenanceKind,
  type OverviewResponse,
} from './addon'
import type { AssetsContext } from './context'

export interface CheckoutPayload {
  assigneeName: string
  assigneeEmail?: string
  department?: string
  seatCount?: number
  dueReturnAt?: string
  note?: string
}

export interface CheckinPayload {
  assignmentId?: string
  note?: string
}

export interface LogMaintenancePayload {
  kind: MaintenanceKind
  summary: string
  costCents?: number
  performedBy?: string
  performedAt?: string
  nextDueAt?: string
  setState?: AssetState | ''
}

export interface SetStatePayload {
  state: AssetState
  force?: boolean
  note?: string
}

export interface AssetsAPI {
  kube: KubeClient
  listAssets(): Promise<Asset[]>
  getAsset(name: string): Promise<Asset>
  createAsset(asset: Asset): Promise<Asset>
  updateAsset(asset: Asset): Promise<Asset>
  removeAsset(name: string, uid?: string): Promise<void>
  listCategories(): Promise<AssetCategory[]>
  createCategory(category: AssetCategory): Promise<AssetCategory>
  updateCategory(category: AssetCategory): Promise<AssetCategory>
  removeCategory(name: string, uid?: string): Promise<void>
  // Backend endpoints
  overview(): Promise<OverviewResponse>
  assetDetail(name: string): Promise<AssetDetailResponse>
  licenses(onlyAlerts?: boolean): Promise<LicensesResponse>
  exportCSV(): Promise<string>
  assetCSV(name: string): Promise<string>
  // Verbs (all POST {"input": ...})
  checkout(name: string, input: CheckoutPayload): Promise<{ assignment: Assignment; seatsUsed: number; totalSeats: number; state: AssetState; assignedTo: string }>
  checkin(name: string, input: CheckinPayload): Promise<{ assignment: Assignment; seatsUsed: number; state: AssetState; assignedTo: string }>
  logMaintenance(name: string, input: LogMaintenancePayload): Promise<{ event: MaintenanceEvent; maintenanceCount: number; state: AssetState }>
  setState(name: string, input: SetStatePayload): Promise<{ name: string; state: AssetState; seatsUsed: number; autoReturned: number; assignedTo: string }>
  watchTargets(): WatchTarget[]
  watchAsset(name: string): WatchTarget[]
}

export function assetsAPI(ctx: Pick<AssetsContext, 'fetch' | 'cluster'>): AssetsAPI {
  const kube = createKubeClient({ fetch: ctx.fetch, cluster: ctx.cluster, fieldManager: 'assets-portal' })

  const endpoint = async <T>(ref: KubeResourceRef, name?: string, query: Record<string, string | undefined> = {}): Promise<T> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) if (value) params.set(key, value)
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref, { name }) + (qs ? `?${qs}` : '')
    return endpointResult<T>(await ctx.fetch(path, { method: 'GET', headers: { Accept: 'application/json' } }))
  }

  const endpointText = async (ref: KubeResourceRef, name?: string, query: Record<string, string | undefined> = {}): Promise<string> => {
    const params = new URLSearchParams()
    for (const [key, value] of Object.entries(query)) if (value) params.set(key, value)
    const qs = params.toString()
    const path = kubeResourcePath(ctx.cluster, ref, { name }) + (qs ? `?${qs}` : '')
    const res = await ctx.fetch(path, { method: 'GET', headers: { Accept: 'text/csv, application/json' } })
    if (!res.ok) {
      const text = await res.text()
      throw new Error(text || `${res.status} ${res.statusText}`.trim())
    }
    return res.text()
  }

  const verb = async <T>(name: string, action: string, input: unknown): Promise<T> => {
    const path = kube.verbPath(assetsRef, name, action)
    const res = await ctx.fetch(path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ input }),
    })
    return endpointResult<T>(res)
  }

  return {
    kube,
    listAssets: () => kube.listAll<Asset>(assetsRef),
    getAsset: name => kube.get<Asset>(assetsRef, name),
    createAsset: asset => kube.create<Asset>(assetsRef, asset),
    updateAsset: asset => kube.update<Asset>(assetsRef, asset),
    async removeAsset(name, uid) {
      await kube.delete(assetsRef, name, uid ? { preconditions: { uid } } : {})
    },
    listCategories: () => kube.listAll<AssetCategory>(categoriesRef),
    createCategory: category => kube.create<AssetCategory>(categoriesRef, category),
    updateCategory: category => kube.update<AssetCategory>(categoriesRef, category),
    async removeCategory(name, uid) {
      await kube.delete(categoriesRef, name, uid ? { preconditions: { uid } } : {})
    },
    overview: () => endpoint<OverviewResponse>(overviewEndpoint),
    assetDetail: name => endpoint<AssetDetailResponse>(assetDetailEndpoint, name),
    licenses: onlyAlerts => endpoint<LicensesResponse>(licensesEndpoint, undefined, onlyAlerts ? { alerts: 'true' } : {}),
    exportCSV: () => endpointText(exportEndpoint),
    assetCSV: name => endpointText(assetDetailEndpoint, name, { format: 'csv' }),
    checkout: (name, input) => verb(name, 'checkout', input),
    checkin: (name, input) => verb(name, 'checkin', input),
    logMaintenance: (name, input) => verb(name, 'log-maintenance', input),
    setState: (name, input) => verb(name, 'set-state', input),
    watchTargets: () => [
      { cluster: ctx.cluster, ref: assetsRef },
      { cluster: ctx.cluster, ref: categoriesRef },
    ],
    watchAsset: name => [
      { cluster: ctx.cluster, ref: assetsRef, fieldSelector: `metadata.name=${name}` },
      { cluster: ctx.cluster, ref: categoriesRef },
    ],
  }
}

export async function endpointResult<T>(response: Response): Promise<T> {
  const text = await response.text()
  let body: { result?: T; error?: { code?: string; message?: string }; message?: string } = {}
  try {
    body = text ? JSON.parse(text) : {}
  } catch {
    // Non-JSON response: fall back to status line.
  }
  if (!response.ok || body.error) {
    const message = body.error?.message || body.message || `${response.status} ${response.statusText}`.trim()
    throw new Error(message)
  }
  return body.result as T
}

export function errorMessage(error: unknown): string {
  if (error instanceof Error) return error.message
  return String(error)
}
