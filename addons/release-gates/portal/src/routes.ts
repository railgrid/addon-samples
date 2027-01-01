// Routes below the add-on's base path in the console (ctx.subPath):
//
//   '' | 'gates'                 Release Gates overview (default)
//   'freezewindows/<name>'       One FreezeWindow
//   'overrides'                  Overrides list (Pending / Active / History)
//   'overrides/<name>'           One DeployOverride
//
// Kept in step with UI.Pages and UI.ResourceRoutes in main.go.

export type Route =
  | { page: 'gates' }
  | { page: 'freeze-detail'; name: string }
  | { page: 'overrides' }
  | { page: 'override-detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'overrides') {
    return { page: 'overrides' }
  }
  if (parts.length === 2 && parts[0] === 'freezewindows') {
    try {
      return { page: 'freeze-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'gates' }
    }
  }
  if (parts.length === 2 && parts[0] === 'overrides') {
    try {
      return { page: 'override-detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'overrides' }
    }
  }
  return { page: 'gates' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'gates':
      return 'gates'
    case 'freeze-detail':
      return `freezewindows/${encodeURIComponent(route.name)}`
    case 'overrides':
      return 'overrides'
    case 'override-detail':
      return `overrides/${encodeURIComponent(route.name)}`
  }
}
