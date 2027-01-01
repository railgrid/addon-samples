// Routes served below the add-on's page path (ctx.subPath):
//
//   '' | 'forms'       FormsListView
//   'forms/<name>'     FormDetailView
//
// Keep in step with addon.UI Pages and ResourceRoutes in main.go.
export type Route =
  | { page: 'list' }
  | { page: 'detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 2 && parts[0] === 'forms') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'list' }
    }
  }
  return { page: 'list' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'list':
      return 'forms'
    case 'detail':
      return `forms/${encodeURIComponent(route.name)}`
  }
}
