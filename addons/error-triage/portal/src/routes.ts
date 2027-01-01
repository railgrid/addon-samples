// Routes below the add-on's page in the console (ctx.subPath):
//   '' | 'issues'        Error Queue (default)
//   'issues/<name>'      ErrorIssue detail + stack trace + Postgres triage log
//   'sources'            ErrorSource list + 1-click Demo Mock seeder
//   'sources/new'        Create ErrorSource form
//   'sources/<name>'     ErrorSource detail
export type Route =
  | { page: 'issues' }
  | { page: 'issue-detail'; name: string }
  | { page: 'sources' }
  | { page: 'source-create' }
  | { page: 'source-detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'sources') return { page: 'sources' }
  if (parts.length === 2 && parts[0] === 'sources' && parts[1] === 'new') return { page: 'source-create' }
  if (parts.length === 2 && parts[0] === 'sources') {
    try {
      return { page: 'source-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'sources' }
    }
  }
  if (parts.length === 2 && parts[0] === 'issues') {
    try {
      return { page: 'issue-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'issues' }
    }
  }
  return { page: 'issues' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'issues':
      return 'issues'
    case 'issue-detail':
      return `issues/${encodeURIComponent(route.name)}`
    case 'sources':
      return 'sources'
    case 'source-create':
      return 'sources/new'
    case 'source-detail':
      return `sources/${encodeURIComponent(route.name)}`
  }
}
