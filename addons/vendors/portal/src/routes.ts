// Routes under ctx.subPath:
//   '' | 'vendors'      Spend & Risk Overview
//   'vendors/<name>'    Vendor Risk & Spend Profile
//   'reviews/<name>'    Interactive Security Assessment Checklist
//   'spend'             Spend & Compliance Analytics
export type Route =
  | { page: 'vendors' }
  | { page: 'vendor-detail'; name: string }
  | { page: 'review-detail'; name: string }
  | { page: 'spend' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'spend') return { page: 'spend' }
  if (parts.length === 2 && parts[0] === 'vendors') {
    try {
      return { page: 'vendor-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'vendors' }
    }
  }
  if (parts.length === 2 && parts[0] === 'reviews') {
    try {
      return { page: 'review-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'vendors' }
    }
  }
  return { page: 'vendors' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'vendors':
      return 'vendors'
    case 'vendor-detail':
      return `vendors/${encodeURIComponent(route.name)}`
    case 'review-detail':
      return `reviews/${encodeURIComponent(route.name)}`
    case 'spend':
      return 'spend'
  }
}
