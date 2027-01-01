// The add-on's pages, below its own page in the console (ctx.subPath):
//
//   '' | 'watchedendpoints'      Cert Watch list
//   'new'                        create endpoint form
//   'watchedendpoints/<name>'    endpoint detail
//
// Addon spec.ui (main.go) names 'watchedendpoints' as a page and
// 'watchedendpoints/{name}' as the resource route: keep them in step.

export type Route =
  | { page: 'list' }
  | { page: 'create' }
  | { page: 'detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'new') return { page: 'create' }
  if (parts.length === 2 && parts[0] === 'watchedendpoints') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'list' }
    }
  }
  return { page: 'list' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'list':
      return 'watchedendpoints'
    case 'create':
      return 'new'
    case 'detail':
      return `watchedendpoints/${encodeURIComponent(route.name)}`
  }
}
