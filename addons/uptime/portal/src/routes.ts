export type Route =
  | { page: 'monitors' }
  | { page: 'detail'; name: string }
  | { page: 'policies' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'policies') return { page: 'policies' }
  if (parts.length === 2 && parts[0] === 'monitors') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'monitors' }
    }
  }
  return { page: 'monitors' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'monitors':
      return 'monitors'
    case 'detail':
      return `monitors/${encodeURIComponent(route.name)}`
    case 'policies':
      return 'policies'
  }
}
