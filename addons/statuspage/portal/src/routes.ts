// Page routing for the statuspage add-on (mirrors main.go UI.Pages & UI.ResourceRoutes).
export type Route =
  | { page: 'overview' }
  | { page: 'incidents' }
  | { page: 'incident-detail'; name: string }
  | { page: 'components'; focusComponent?: string; focusMaintenance?: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'incidents') return { page: 'incidents' }
  if (parts.length === 2 && parts[0] === 'incidents') {
    try {
      return { page: 'incident-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'incidents' }
    }
  }
  if (parts.length === 1 && parts[0] === 'components') return { page: 'components' }
  if (parts.length === 2 && parts[0] === 'components') {
    try {
      return { page: 'components', focusComponent: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'components' }
    }
  }
  if (parts.length === 2 && parts[0] === 'maintenance') {
    try {
      return { page: 'components', focusMaintenance: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'components' }
    }
  }
  return { page: 'overview' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'overview':
      return 'status'
    case 'incidents':
      return 'incidents'
    case 'incident-detail':
      return `incidents/${encodeURIComponent(route.name)}`
    case 'components':
      if (route.focusComponent) return `components/${encodeURIComponent(route.focusComponent)}`
      if (route.focusMaintenance) return `maintenance/${encodeURIComponent(route.focusMaintenance)}`
      return 'components'
  }
}
