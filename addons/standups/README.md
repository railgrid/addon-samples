# addon-standups

Standalone native Railgrid add-on for **async team check-ins, participation streaks, mood tracking, blocker radar, and Markdown/CSV digests** (no external SaaS integrations required).

- **API Group / Version**: `standups.samples.railgrid.ai/v1alpha1`
- **Build Name / Element**: `standups` / `<railgrid-addon-standups>`
- **CRDs** (cluster-scoped, pure integer metrics):
  - `StandupTeam` (`standupteams`) — roster, IANA timezone, scheduled weekdays, reminder hour, lead email, and reconciled KPIs (`memberCount`, `promptCount`, `openBlockerCount`, `entriesToday`, `participationBps7d`, `avgMoodScoreBps`).
  - `CheckinPrompt` (`checkinprompts`) — structured daily/weekly/retro check-in prompts referencing a `StandupTeam`.
- **Database**: Postgres `standup_entries` table with forced row-level security (`railgrid_workspace` policy keyed on `workspace`) and idempotent daily upserts under a transaction-scoped advisory lock.
- **Verbs** (on `StandupTeam`, POST `{"input": ...}`): `submit-checkin`, `escalate-blocker`, `resolve-blocker`.
- **Endpoints** (GET): `/overview`, `/team-detail/<name>`, `/blockers`, `/digest`, `/export` (RFC 4180 CSV with CWE-1236 formula neutralization).
- **MCP Tools**: `list_standup_teams`, `get_team_standups`, `submit_standup_checkin`, `list_open_blockers`, `escalate_standup_blocker`, `resolve_standup_blocker`, `generate_standup_digest`.

## Local verification

```bash
make generate
RAILGRID_TEST_POSTGRES_URL="postgres://postgres:postgres@127.0.0.1:5439/addon_standups?sslmode=disable" go test -v -race -count=1 ./...
cd portal && npm ci && npm test && npm run build
```
