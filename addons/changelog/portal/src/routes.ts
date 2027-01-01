// The add-on's pages below its mount path (ctx.subPath):
//
//   '' | 'feed'             chronological Release Notes Feed
//   'releases/<name>'       Release Detail view
//   'engagement'            Engagement Analytics, Subscribers & Product Areas
//   'engagement/<area>'     Engagement Analytics filtered to a ProductArea

export type Route =
  | { page: 'feed' }
  | { page: 'release'; name: string }
  | { page: 'engagement'; area?: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'engagement') {
    return { page: 'engagement' }
  }
  if (parts.length === 2 && parts[0] === 'engagement') {
    try {
      return { page: 'engagement', area: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'engagement' }
    }
  }
  if (parts.length === 2 && parts[0] === 'releases') {
    try {
      return { page: 'release', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'feed' }
    }
  }
  return { page: 'feed' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'feed':
      return 'feed'
    case 'release':
      return `releases/${encodeURIComponent(route.name)}`
    case 'engagement':
      return route.area ? `engagement/${encodeURIComponent(route.area)}` : 'engagement'
  }
}
