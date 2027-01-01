// Routes under ctx.subPath:
//   '' | 'assets'      Asset inventory overview & ledger
//   'assets/<name>'    Asset detail, checkout/checkin, maintenance log
//   'licenses'         SaaS seat utilization, warranty watch, categories
export type Route =
  | { page: 'assets' }
  | { page: 'detail'; name: string }
  | { page: 'licenses' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'licenses') return { page: 'licenses' }
  if (parts.length === 2 && parts[0] === 'assets') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'assets' }
    }
  }
  return { page: 'assets' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'assets':
      return 'assets'
    case 'licenses':
      return 'licenses'
    case 'detail':
      return `assets/${encodeURIComponent(route.name)}`
  }
}
