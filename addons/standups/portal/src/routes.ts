// Routes under ctx.subPath:
//   '' | 'standups'      Overview KPIs, Today's Check-in Feed, Teams Grid, Blocker snippet
//   'teams/<name>'       Team Standup Board, Streaks leaderboard, Prompts Manager
//   'blockers'           Blocker Radar & Markdown/CSV Digest
//   'prompts/<name>'     Direct resource route for CheckinPrompt (opens overview/standups)
export type Route =
  | { page: 'standups' }
  | { page: 'team'; name: string }
  | { page: 'blockers' }

export function parseRoute(subPath: string | undefined): Route {
  const parts = (subPath ?? '').split('?')[0].split('/').filter(Boolean)
  if (parts.length === 1 && parts[0] === 'blockers') return { page: 'blockers' }
  if (parts.length === 2 && parts[0] === 'teams') {
    try {
      return { page: 'team', name: decodeURIComponent(parts[1]) }
    } catch {
      return { page: 'standups' }
    }
  }
  return { page: 'standups' }
}

export function routePath(route: Route): string {
  switch (route.page) {
    case 'standups':
      return 'standups'
    case 'team':
      return `teams/${encodeURIComponent(route.name)}`
    case 'blockers':
      return 'blockers'
  }
}
