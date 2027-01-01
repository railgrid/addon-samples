// Add-on routes below ctx.subPath:
//   '' | 'inbox'            approval inbox, KPIs, filters, seed demo
//   'requests/<name>'       request detail, quorum stepper, actions, audit trail
//   'policies'              approval policies library & builder
//   'policies/<name>'       approval policies library focusing <name>
export type Route =
  | { page: 'inbox' }
  | { page: 'request'; name: string }
  | { page: 'policies'; focusName?: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'policies') {
    return { page: 'policies' }
  }
  if (parts.length === 2 && parts[0] === 'policies') {
    try {
      return { page: 'policies', focusName: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'policies' }
    }
  }
  if (parts.length === 2 && parts[0] === 'requests') {
    try {
      return { page: 'request', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'inbox' }
    }
  }
  return { page: 'inbox' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'inbox':
      return 'inbox'
    case 'request':
      return `requests/${encodeURIComponent(route.name)}`
    case 'policies':
      return route.focusName ? `policies/${encodeURIComponent(route.focusName)}` : 'policies'
  }
}
