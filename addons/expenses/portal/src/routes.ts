export type Route =
  | { page: 'reports' }
  | { page: 'detail'; name: string }
  | { page: 'policies'; focus?: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'policies') return { page: 'policies' }
  if (parts.length === 2 && parts[0] === 'policies') {
    try {
      return { page: 'policies', focus: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'policies' }
    }
  }
  if (parts.length === 2 && parts[0] === 'reports') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'reports' }
    }
  }
  return { page: 'reports' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'reports':
      return 'reports'
    case 'detail':
      return `reports/${encodeURIComponent(route.name)}`
    case 'policies':
      return route.focus ? `policies/${encodeURIComponent(route.focus)}` : 'policies'
  }
}
