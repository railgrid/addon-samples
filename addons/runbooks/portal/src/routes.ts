// Routes below ctx.subPath:
//   '' | 'runbooks'            -> Catalog & active executions dashboard
//   'runbooks/<name>'          -> Catalog focused on a specific runbook
//   'executions/<name>'        -> Interactive step-by-step execution console
//   'history'                  -> Execution history & reliability dashboard
export type Route =
  | { page: 'catalog'; runbook?: string }
  | { page: 'execution'; name: string }
  | { page: 'history' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'history') return { page: 'history' }
  if (parts.length === 2 && parts[0] === 'executions') {
    try {
      return { page: 'execution', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'history' }
    }
  }
  if (parts.length === 2 && parts[0] === 'runbooks') {
    try {
      return { page: 'catalog', runbook: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'catalog' }
    }
  }
  return { page: 'catalog' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'catalog':
      return route.runbook ? `runbooks/${encodeURIComponent(route.runbook)}` : 'runbooks'
    case 'execution':
      return `executions/${encodeURIComponent(route.name)}`
    case 'history':
      return 'history'
  }
}
