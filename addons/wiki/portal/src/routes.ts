export type Route =
  | { page: 'pages' }
  | { page: 'detail'; name: string }
  | { page: 'spaces'; name?: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'spaces') return { page: 'spaces' }
  if (parts.length === 2 && parts[0] === 'spaces') {
    try {
      return { page: 'spaces', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'spaces' }
    }
  }
  if (parts.length === 2 && parts[0] === 'pages') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'pages' }
    }
  }
  return { page: 'pages' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'pages':
      return 'pages'
    case 'detail':
      return `pages/${encodeURIComponent(route.name)}`
    case 'spaces':
      return route.name ? `spaces/${encodeURIComponent(route.name)}` : 'spaces'
  }
}
