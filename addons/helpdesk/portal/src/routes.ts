export type Route =
  | { page: 'inbox' }
  | { page: 'ticket'; name: string }
  | { page: 'queues'; name?: string }
  | { page: 'macros'; name?: string }
  | { page: 'metrics' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 0 || (parts.length === 1 && parts[0] === 'inbox')) {
    return { page: 'inbox' }
  }
  if (parts.length === 2 && parts[0] === 'tickets') {
    try {
      return { page: 'ticket', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'inbox' }
    }
  }
  if (parts[0] === 'queues') {
    if (parts.length === 2) {
      try {
        return { page: 'queues', name: decodeURIComponent(parts[1]) }
      } catch {
        return { page: 'queues' }
      }
    }
    return { page: 'queues' }
  }
  if (parts[0] === 'macros') {
    if (parts.length === 2) {
      try {
        return { page: 'macros', name: decodeURIComponent(parts[1]) }
      } catch {
        return { page: 'macros' }
      }
    }
    return { page: 'macros' }
  }
  if (parts.length === 1 && parts[0] === 'metrics') {
    return { page: 'metrics' }
  }
  return { page: 'inbox' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'inbox':
      return 'inbox'
    case 'ticket':
      return `tickets/${encodeURIComponent(route.name)}`
    case 'queues':
      return route.name ? `queues/${encodeURIComponent(route.name)}` : 'queues'
    case 'macros':
      return route.name ? `macros/${encodeURIComponent(route.name)}` : 'macros'
    case 'metrics':
      return 'metrics'
  }
}
