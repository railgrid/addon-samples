// Client-side routes beneath ctx.subPath:
//   '' | 'pipeline'       Pipeline Kanban/Table + KPIs (default)
//   'accounts'            Accounts directory
//   'accounts/<name>'     Account 360 detail
//   'deals/<name>'        Deal detail + stage stepper + timeline
//   'contacts'            Contact directory
//   'contacts/<name>'     Contact directory focused on one contact

export type Route =
  | { page: 'pipeline' }
  | { page: 'accounts' }
  | { page: 'account-detail'; name: string }
  | { page: 'deal-detail'; name: string }
  | { page: 'contacts'; selected?: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'accounts') return { page: 'accounts' }
  if (parts.length === 2 && parts[0] === 'accounts') {
    try {
      return { page: 'account-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'accounts' }
    }
  }
  if (parts.length === 2 && parts[0] === 'deals') {
    try {
      return { page: 'deal-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'pipeline' }
    }
  }
  if (parts.length === 1 && parts[0] === 'contacts') return { page: 'contacts' }
  if (parts.length === 2 && parts[0] === 'contacts') {
    try {
      return { page: 'contacts', selected: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'contacts' }
    }
  }
  return { page: 'pipeline' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'pipeline':
      return 'pipeline'
    case 'accounts':
      return 'accounts'
    case 'account-detail':
      return `accounts/${encodeURIComponent(route.name)}`
    case 'deal-detail':
      return `deals/${encodeURIComponent(route.name)}`
    case 'contacts':
      return route.selected ? `contacts/${encodeURIComponent(route.selected)}` : 'contacts'
  }
}
