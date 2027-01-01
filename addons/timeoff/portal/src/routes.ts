// Routes below ctx.subPath:
//   '' | 'timeoff'       Overview, KPI cards, pending approvals, employee balances
//   'employees/<name>'   Employee balance breakdown, requests, immutable ledger
//   'calendar'           Team OOO calendar, overlap conflicts, policies summary
export type Route =
  | { page: 'overview' }
  | { page: 'employee'; name: string }
  | { page: 'calendar' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'calendar') return { page: 'calendar' }
  if (parts.length === 2 && parts[0] === 'employees') {
    try {
      return { page: 'employee', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'overview' }
    }
  }
  return { page: 'overview' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'overview':
      return 'timeoff'
    case 'employee':
      return `employees/${encodeURIComponent(route.name)}`
    case 'calendar':
      return 'calendar'
  }
}
