export type Route =
  | { page: 'leaderboard' }
  | { page: 'roadmap' }
  | { page: 'boards' }
  | { page: 'detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'roadmap') return { page: 'roadmap' }
  if (parts.length === 1 && parts[0] === 'boards') return { page: 'boards' }
  if (parts.length === 2 && parts[0] === 'requests') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'leaderboard' }
    }
  }
  return { page: 'leaderboard' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'leaderboard':
      return 'leaderboard'
    case 'roadmap':
      return 'roadmap'
    case 'boards':
      return 'boards'
    case 'detail':
      return `requests/${encodeURIComponent(route.name)}`
  }
}
