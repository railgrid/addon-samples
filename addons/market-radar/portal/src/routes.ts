// Routes below the add-on's page in the console (ctx.subPath):
//
//   '' | 'digest'          Feed & Digest (cross-source search + 7-day KPIs)
//   'sources'              Watch Sources list (create, demo sources, poll now)
//   'new'                  Create WatchSource form
//   'sources/<name>'       WatchSource detail (status, items, poll now)
//   'sources/<name>/edit'  Edit WatchSource form
//
// Keep in sync with UI.Pages and UI.ResourceRoutes in main.go.
export type Route =
  | { page: 'digest' }
  | { page: 'sources' }
  | { page: 'create' }
  | { page: 'edit'; name: string }
  | { page: 'detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'sources') return { page: 'sources' }
  if (parts.length === 1 && parts[0] === 'new') return { page: 'create' }
  if (parts.length === 2 && parts[0] === 'sources') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'sources' }
    }
  }
  if (parts.length === 3 && parts[0] === 'sources' && parts[2] === 'edit') {
    try {
      return { page: 'edit', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'sources' }
    }
  }
  return { page: 'digest' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'digest':
      return 'digest'
    case 'sources':
      return 'sources'
    case 'create':
      return 'new'
    case 'detail':
      return `sources/${encodeURIComponent(route.name)}`
    case 'edit':
      return `sources/${encodeURIComponent(route.name)}/edit`
  }
}
