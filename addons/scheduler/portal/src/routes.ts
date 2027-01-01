export type Route =
  | { page: 'events' }
  | { page: 'event-detail'; name: string }
  | { page: 'schedules'; focusName?: string }
  | { page: 'bookings' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'schedules') return { page: 'schedules' }
  if (parts.length === 2 && parts[0] === 'schedules') {
    try {
      return { page: 'schedules', focusName: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'schedules' }
    }
  }
  if (parts.length === 1 && parts[0] === 'bookings') return { page: 'bookings' }
  if (parts.length === 2 && parts[0] === 'events') {
    try {
      return { page: 'event-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'events' }
    }
  }
  return { page: 'events' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'events':
      return 'events'
    case 'event-detail':
      return `events/${encodeURIComponent(route.name)}`
    case 'schedules':
      return route.focusName ? `schedules/${encodeURIComponent(route.focusName)}` : 'schedules'
    case 'bookings':
      return 'bookings'
  }
}
