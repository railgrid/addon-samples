// Client routes beneath the add-on's page in the console (ctx.subPath):
//
//   '' | 'deliveries'           delivery history, KPIs, filters, JSON inspector
//   'webhookendpoints'          endpoint list and 1-click demo creation
//   'new'                       create WebhookEndpoint form
//   'webhookendpoints/<name>'   endpoint detail and scoped deliveries
//
// Keep in step with UI.Pages and UI.ResourceRoutes in main.go.
export type Route =
  | { page: 'deliveries' }
  | { page: 'list' }
  | { page: 'create' }
  | { page: 'detail'; name: string }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'webhookendpoints') return { page: 'list' }
  if (parts.length === 1 && parts[0] === 'new') return { page: 'create' }
  if (parts.length === 2 && parts[0] === 'webhookendpoints') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'list' }
    }
  }
  return { page: 'deliveries' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'deliveries':
      return 'deliveries'
    case 'list':
      return 'webhookendpoints'
    case 'create':
      return 'new'
    case 'detail':
      return `webhookendpoints/${encodeURIComponent(route.name)}`
  }
}
