export type Route =
  | { page: 'incidents' }
  | { page: 'incident-create' }
  | { page: 'incident-detail'; name: string }
  | { page: 'connections' }
  | { page: 'connection-detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'connections') return { page: 'connections' }
  if (parts.length === 2 && parts[0] === 'connections') {
    try {
      return { page: 'connection-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'connections' }
    }
  }
  if (parts.length === 2 && parts[0] === 'incidents' && parts[1] === 'new') return { page: 'incident-create' }
  if (parts.length === 2 && parts[0] === 'incidents') {
    try {
      return { page: 'incident-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'incidents' }
    }
  }
  return { page: 'incidents' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'incidents':
      return 'incidents'
    case 'incident-create':
      return 'incidents/new'
    case 'incident-detail':
      return `incidents/${encodeURIComponent(route.name)}`
    case 'connections':
      return 'connections'
    case 'connection-detail':
      return `connections/${encodeURIComponent(route.name)}`
  }
}
