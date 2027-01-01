// Routes under ctx.subPath:
//   '' | 'invoices'     KPI summary + searchable invoices ledger (default)
//   'invoices/<name>'   print-clean Invoice document card, line items & payments
//   'aging'             A/R aging dashboard, customer balances, CSV export
export type Route =
  | { page: 'invoices' }
  | { page: 'detail'; name: string }
  | { page: 'aging' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'aging') return { page: 'aging' }
  if (parts.length === 2 && parts[0] === 'invoices') {
    try {
      return { page: 'detail', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'invoices' }
    }
  }
  return { page: 'invoices' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'invoices':
      return 'invoices'
    case 'detail':
      return `invoices/${encodeURIComponent(route.name)}`
    case 'aging':
      return 'aging'
  }
}
