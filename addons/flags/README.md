# addon-flags

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

Feature flags add-on for Railgrid workspaces with deterministic FNV-1a percentage rollouts, allow/deny targeting lists, per-environment rules, instant kill switches, MCP tools, and Console UI pages.

*Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.*

## Features

- **API:** Cluster-scoped `Flag` (`flags.samples.railgrid.ai/v1alpha1`) stored purely as workspace KRM objects.
- **Deterministic Evaluation (`evaluate`):** 32-bit FNV-1a hashing of `<flagKey>:<env>:<subject> % 100` with strict precedence (`killSwitch` → `denyList` → `allowList` → `!env.enabled` → `rolloutPercent` → `defaultValue`).
- **Verbs on `flags`:**
  - `evaluate` (`ReadOnly: true`): `{environment, subject?}` → `{key, environment, value, reason, matchedRule, bucket}`
  - `toggle`: `{environment, enabled, rolloutPercent?, note?}`
  - `kill-switch`: `{active, note?}`
- **MCP Tools:** `evaluate_flag`, `list_flags_summary`, and `toggle_flag` — each authorized via `call.Allowed(...)`.
- **Console UI (`portal/`):** Feature Flags list with KPIs, environment tabs, rollout progress bars, quick actions, inline quick-create, and interactive Flag Evaluator; Flag Detail page with per-environment rules editor, kill switch, evaluator, and **Ask the assistant**.

See [SPEC.md](SPEC.md) for the full technical specification.

## Development

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```
