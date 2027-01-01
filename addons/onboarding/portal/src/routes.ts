// Routes under ctx.subPath:
//   '' | 'journeys'      Active Journeys & Overdue Radar
//   'journeys/<name>'    Interactive Journey Timeline & Phase Checklist
//   'plans'              Playbook Templates Library
//   'plans/<name>'       Playbook Templates Library focused on one plan
//   'tasks'              Cross-Journey Task Queue
export type Route =
  | { page: 'journeys' }
  | { page: 'journey-detail'; name: string }
  | { page: 'plans'; name?: string }
  | { page: 'tasks' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'plans') return { page: 'plans' }
  if (parts.length === 2 && parts[0] === 'plans') {
    try {
      return { page: 'plans', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'plans' }
    }
  }
  if (parts.length === 1 && parts[0] === 'tasks') return { page: 'tasks' }
  if (parts.length === 2 && parts[0] === 'journeys') {
    try {
      return { page: 'journey-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'journeys' }
    }
  }
  return { page: 'journeys' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'journeys':
      return 'journeys'
    case 'journey-detail':
      return `journeys/${encodeURIComponent(route.name)}`
    case 'plans':
      return route.name ? `plans/${encodeURIComponent(route.name)}` : 'plans'
    case 'tasks':
      return 'tasks'
  }
}
