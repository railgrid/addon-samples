export type Route =
  | { page: 'agreements' }
  | { page: 'detail'; name: string }
  | { page: 'renewals'; templateName?: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'renewals') return { page: 'renewals' }
  if (parts.length === 2 && parts[0] === 'renewals') {
    try {
      return { page: 'renewals', templateName: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'renewals' }
    }
  }
  if (parts.length === 2 && parts[0] === 'agreements') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'agreements' }
    }
  }
  return { page: 'agreements' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'agreements':
      return 'agreements'
    case 'detail':
      return `agreements/${encodeURIComponent(route.name)}`
    case 'renewals':
      return route.templateName ? `renewals/${encodeURIComponent(route.templateName)}` : 'renewals'
  }
}
