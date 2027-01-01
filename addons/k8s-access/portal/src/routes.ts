// Routes below the add-on's page in the console (ctx.subPath):
//
//   '' | 'accessgrants'         Access Grants list (default page)
//   'accessgrants/new'          New Access Grant request form
//   'accessgrants/<name>'       Access Grant detail
//   'accesspolicies'            Access Policies catalog
//   'accesspolicies/new'        New Access Policy form
//   'accesspolicies/<name>'     Access Policy detail

export type Route =
  | { page: 'grants' }
  | { page: 'grant-create' }
  | { page: 'grant-detail'; name: string }
  | { page: 'policies' }
  | { page: 'policy-create' }
  | { page: 'policy-detail'; name: string }

function decodeSegment(value: string): string | null {
  try {
    return decodeURIComponent(value)
  } catch {
    return null
  }
}

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 0) return { page: 'grants' }
  if (parts[0] === 'accessgrants') {
    if (parts.length === 1) return { page: 'grants' }
    if (parts.length === 2 && parts[1] === 'new') return { page: 'grant-create' }
    if (parts.length === 2) {
      const name = decodeSegment(parts[1])
      return name ? { page: 'grant-detail', name } : { page: 'grants' }
    }
  }
  if (parts[0] === 'accesspolicies') {
    if (parts.length === 1) return { page: 'policies' }
    if (parts.length === 2 && parts[1] === 'new') return { page: 'policy-create' }
    if (parts.length === 2) {
      const name = decodeSegment(parts[1])
      return name ? { page: 'policy-detail', name } : { page: 'policies' }
    }
  }
  return { page: 'grants' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'grants':
      return 'accessgrants'
    case 'grant-create':
      return 'accessgrants/new'
    case 'grant-detail':
      return `accessgrants/${encodeURIComponent(route.name)}`
    case 'policies':
      return 'accesspolicies'
    case 'policy-create':
      return 'accesspolicies/new'
    case 'policy-detail':
      return `accesspolicies/${encodeURIComponent(route.name)}`
  }
}
