// Client-side routes under ctx.subPath:
//
//   '' | 'surveys'      surveys overview, KPIs, list, and demo seed
//   'surveys/<name>'    interactive score hero, histogram, segment table, record form, verbatim feed
//   'campaigns'         campaigns manager with target progress bars and CRUD modals
export type Route =
  | { page: 'surveys' }
  | { page: 'detail'; name: string }
  | { page: 'campaigns' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'campaigns') return { page: 'campaigns' }
  if (parts.length === 2 && parts[0] === 'surveys') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'surveys' }
    }
  }
  return { page: 'surveys' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'surveys':
      return 'surveys'
    case 'detail':
      return `surveys/${encodeURIComponent(route.name)}`
    case 'campaigns':
      return 'campaigns'
  }
}
