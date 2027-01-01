export type Route =
  | { page: 'links' }
  | { page: 'detail'; name: string }
  | { page: 'analytics'; collection?: string }

export function parseRoute(subPath: string | undefined): Route {
  const [rawPath = '', rawQuery = ''] = (subPath ?? '').split('?')
  const parts = rawPath.split('/').filter(Boolean)
  const params = new URLSearchParams(rawQuery)
  if (parts.length === 1 && parts[0] === 'analytics') {
    const collection = params.get('collection')?.trim() || undefined
    return collection ? { page: 'analytics', collection } : { page: 'analytics' }
  }
  if (parts.length === 2 && parts[0] === 'links') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'links' }
    }
  }
  return { page: 'links' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'links':
      return 'links'
    case 'detail':
      return `links/${encodeURIComponent(route.name)}`
    case 'analytics':
      return route.collection ? `analytics?collection=${encodeURIComponent(route.collection)}` : 'analytics'
  }
}
