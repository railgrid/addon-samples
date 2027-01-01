export type Route =
  | { page: 'observability' }
  | { page: 'silences' }
  | { page: 'source-create' }
  | { page: 'source-detail'; name: string }
  | { page: 'silence-detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'silences') return { page: 'silences' }
  if (parts.length === 2 && parts[0] === 'sources' && parts[1] === 'new') return { page: 'source-create' }
  if (parts.length === 2 && parts[0] === 'telemetrysources') {
    try {
      return { page: 'source-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'silences' }
    }
  }
  if (parts.length === 2 && parts[0] === 'silencerequests') {
    try {
      return { page: 'silence-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'silences' }
    }
  }
  return { page: 'observability' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'observability':
      return 'observability'
    case 'silences':
      return 'silences'
    case 'source-create':
      return 'sources/new'
    case 'source-detail':
      return `telemetrysources/${encodeURIComponent(route.name)}`
    case 'silence-detail':
      return `silencerequests/${encodeURIComponent(route.name)}`
  }
}
