export type OKRsRoute =
  | { page: 'alignment' }
  | { page: 'cycles' }
  | { page: 'objective'; name: string }

export function parseRoute(subPath: string | null | undefined): OKRsRoute {
  const parts = (subPath ?? '')
    .split('?')[0]
    .split('/')
    .map(p => p.trim())
    .filter(Boolean)

  if (parts[0] === 'cycles') {
    return { page: 'cycles' }
  }
  if (parts[0] === 'objectives' && parts[1]) {
    try {
      return { page: 'objective', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'objective', name: parts[1] }
    }
  }
  return { page: 'alignment' }
}

export function objectivePath(name: string): string {
  return `objectives/${encodeURIComponent(name)}`
}
