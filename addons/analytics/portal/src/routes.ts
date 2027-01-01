export type Route =
  | { page: 'insights' }
  | { page: 'insight-create' }
  | { page: 'insight-detail'; name: string }
  | { page: 'sources' }
  | { page: 'source-create' }
  | { page: 'source-detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'sources') return { page: 'sources' }
  if (parts.length === 2 && parts[0] === 'sources' && parts[1] === 'new') return { page: 'source-create' }
  if (parts.length === 2 && parts[0] === 'sources') {
    try {
      return { page: 'source-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'sources' }
    }
  }
  if (parts.length === 2 && parts[0] === 'insights' && parts[1] === 'new') return { page: 'insight-create' }
  if (parts.length === 2 && parts[0] === 'insights') {
    try {
      return { page: 'insight-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'insights' }
    }
  }
  return { page: 'insights' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'insights':
      return 'insights'
    case 'insight-create':
      return 'insights/new'
    case 'insight-detail':
      return `insights/${encodeURIComponent(route.name)}`
    case 'sources':
      return 'sources'
    case 'source-create':
      return 'sources/new'
    case 'source-detail':
      return `sources/${encodeURIComponent(route.name)}`
  }
}
