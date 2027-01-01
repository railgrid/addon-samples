export type Route =
  | { page: 'experiments' }
  | { page: 'detail'; name: string }
  | { page: 'metrics' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'metrics') return { page: 'metrics' }
  if (parts.length === 2 && parts[0] === 'experiments') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'experiments' }
    }
  }
  return { page: 'experiments' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'experiments':
      return 'experiments'
    case 'metrics':
      return 'metrics'
    case 'detail':
      return `experiments/${encodeURIComponent(route.name)}`
  }
}
