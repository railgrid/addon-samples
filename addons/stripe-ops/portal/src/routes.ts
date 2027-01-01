export interface RefundPrefill {
  connectionRef?: string
  chargeID?: string
  customerEmail?: string
  amountCents?: string
}

export type Route =
  | { page: 'refunds' }
  | { page: 'refund-create'; prefill?: RefundPrefill }
  | { page: 'refund-detail'; name: string }
  | { page: 'connections'; selected?: string }
  | { page: 'connection-create' }

function parsePrefill(queryString: string | undefined): RefundPrefill | undefined {
  if (!queryString) return undefined
  const params = new URLSearchParams(queryString)
  const prefill: RefundPrefill = {}
  const conn = params.get('connection')?.trim()
  const charge = params.get('charge')?.trim()
  const email = params.get('email')?.trim()
  const amount = params.get('amount')?.trim()
  if (conn) prefill.connectionRef = conn
  if (charge) prefill.chargeID = charge
  if (email) prefill.customerEmail = email
  if (amount) prefill.amountCents = amount
  return Object.keys(prefill).length > 0 ? prefill : undefined
}

export function parseRoute(subPath: string | undefined): Route {
  const [rawPath, query] = (subPath ?? '').split('?')
  const parts = rawPath.split('/').filter(Boolean)

  if (parts.length === 0 || (parts.length === 1 && parts[0] === 'refunds')) {
    return { page: 'refunds' }
  }
  if (parts.length === 2 && parts[0] === 'refunds' && parts[1] === 'new') {
    return { page: 'refund-create', prefill: parsePrefill(query) }
  }
  if (parts.length === 2 && parts[0] === 'refunds') {
    try {
      return { page: 'refund-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'refunds' }
    }
  }
  if (parts.length === 1 && parts[0] === 'connections') {
    return { page: 'connections' }
  }
  if (parts.length === 2 && parts[0] === 'connections' && parts[1] === 'new') {
    return { page: 'connection-create' }
  }
  if (parts.length === 2 && parts[0] === 'connections') {
    try {
      return { page: 'connections', selected: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'connections' }
    }
  }
  return { page: 'refunds' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'refunds':
      return 'refunds'
    case 'refund-create': {
      const p = route.prefill
      if (!p) return 'refunds/new'
      const params = new URLSearchParams()
      if (p.connectionRef) params.set('connection', p.connectionRef)
      if (p.chargeID) params.set('charge', p.chargeID)
      if (p.customerEmail) params.set('email', p.customerEmail)
      if (p.amountCents) params.set('amount', p.amountCents)
      const qs = params.toString()
      return qs ? `refunds/new?${qs}` : 'refunds/new'
    }
    case 'refund-detail':
      return `refunds/${encodeURIComponent(route.name)}`
    case 'connections':
      return route.selected ? `connections/${encodeURIComponent(route.selected)}` : 'connections'
    case 'connection-create':
      return 'connections/new'
  }
}
