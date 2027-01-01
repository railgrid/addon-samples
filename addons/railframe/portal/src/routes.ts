// The add-on's pages below its own page in the console (ctx.subPath):
//
//   '' | 'videoprojects'             VideoProjects list (default landing library)
//   'new'                            Create VideoProject form
//   'studio/<name>'                  Full-bleed interactive Video Studio for one VideoProject
//   'videoprojects/<name>'           One VideoProject: runtime facts, jobs, renders, conditions
//   'renders'                        Persisted MP4 & storyboard render history
//
// Addon spec.ui (main.go) declares 'videoprojects' and 'renders'
// plus the resource route 'studio/{name}': keep them in step.
export type Route =
  | { page: 'studio'; name: string }
  | { page: 'list' }
  | { page: 'create' }
  | { page: 'detail'; name: string }
  | { page: 'renders' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'videoprojects') return { page: 'list' }
  if (parts.length === 1 && parts[0] === 'new') return { page: 'create' }
  if (parts.length === 1 && parts[0] === 'renders') return { page: 'renders' }
  if (parts.length === 2 && parts[0] === 'videoprojects') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'list' }
    }
  }
  if (parts.length === 2 && parts[0] === 'studio') {
    try {
      return { page: 'studio', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'list' }
    }
  }
  return { page: 'list' }
}

export type SectionTab = 'videoprojects' | 'renders'

export function routePath(route: Route): string {
  switch (route.page) {
    case 'studio':
      return `studio/${encodeURIComponent(route.name)}`
    case 'list':
      return 'videoprojects'
    case 'create':
      return 'new'
    case 'detail':
      return `videoprojects/${encodeURIComponent(route.name)}`
    case 'renders':
      return 'renders'
  }
}

// activeSectionTab returns the top-level section tab for route, or null on
// routes where the section tab bar is hidden (create, detail, full-bleed studio).
export function activeSectionTab(route: Route): SectionTab | null {
  switch (route.page) {
    case 'list':
      return 'videoprojects'
    case 'renders':
      return 'renders'
    case 'studio':
    case 'create':
    case 'detail':
      return null
  }
}
