// Recruiting add-on routes under ctx.subPath:
//
//   '' | 'pipeline'       Recruiting Overview & Pipeline Funnel
//   'candidates/<name>'   Candidate Profile & Structured Scorecards
//   'jobs'                Job Openings Manager
//   'jobs/<name>'         Job Openings Manager focused on one opening
export type Route =
  | { page: 'pipeline' }
  | { page: 'jobs'; name?: string }
  | { page: 'candidate'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'jobs') return { page: 'jobs' }
  if (parts.length === 2 && parts[0] === 'jobs') {
    try {
      return { page: 'jobs', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'jobs' }
    }
  }
  if (parts.length === 2 && parts[0] === 'candidates') {
    try {
      return { page: 'candidate', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'pipeline' }
    }
  }
  return { page: 'pipeline' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'pipeline':
      return 'pipeline'
    case 'jobs':
      return route.name ? `jobs/${encodeURIComponent(route.name)}` : 'jobs'
    case 'candidate':
      return `candidates/${encodeURIComponent(route.name)}`
  }
}
