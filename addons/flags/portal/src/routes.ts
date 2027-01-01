// Routes below the add-on's page in the console (ctx.subPath):
//
//   '' | 'flags'      Feature Flags list
//   'new'             Create a flag
//   'flags/<name>'    Flag detail

export type Route =
  | { page: 'list' }
  | { page: 'create' }
  | { page: 'detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'new') return { page: 'create' }
  if (parts.length === 2 && parts[0] === 'flags') {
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
      return 'flags'
    case 'create':
      return 'new'
    case 'detail':
      return `flags/${encodeURIComponent(route.name)}`
  }
}
