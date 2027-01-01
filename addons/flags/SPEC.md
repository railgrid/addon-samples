# `addon-flags` Specification

## Overview

`addon-flags` is a Railgrid reference add-on that provides Kubernetes-style feature flags (KRM objects only, no external database) with deterministic FNV-1a percentage rollouts, allow/deny targeting lists, per-environment rules, and instant kill switches.

- **Template:** `addon` (workspace KRM objects + add-on server)
- **Add-on name:** `flags`
- **Go module:** `github.com/railgrid/addon-samples/addons/flags`
- **API group/version:** `flags.samples.railgrid.ai/v1alpha1`

## API Resource

### `Flag` (`flags`, cluster-scoped)

Cluster-scoped so verbs can be served directly on `Flag` objects.

#### `spec`
- `displayName` (`string`, optional): Human-readable name.
- `key` (`string`, required, 1–128 chars): Evaluation key passed by applications.
- `description` (`string`, optional): What the flag controls.
- `defaultValue` (`bool`, required): Fallback result when no environment rule matches.
- `killSwitch` (`bool`, optional): When `true`, forces every evaluation to `false`.
- `environments` (`[]EnvironmentRule`, optional):
  - `name` (`string`, required, 1–64 chars)
  - `enabled` (`bool`, required)
  - `rolloutPercent` (`int`, 0–100)
  - `allowList` (`[]string`, optional)
  - `denyList` (`[]string`, optional)
- `tags` (`[]string`, optional)

#### `status`
- `activeEnvironments` (`int`): Count of enabled environments (0 when `killSwitch` is active).
- `lastEvaluatedAt` (`*metav1.Time`, optional)
- `lastToggledBy` (`string`, optional): Identity that last invoked `toggle` or `kill-switch`.
- `lastToggledAt` (`*metav1.Time`, optional): Timestamp of last `toggle` or `kill-switch`.
- `observedGeneration` (`int64`)
- `conditions` (`[]metav1.Condition`): `Ready` condition (`Reconciled` or `KillSwitchActive`).

## Deterministic Evaluation Engine (`evaluate`)

Bucket computation uses 32-bit FNV-1a over `<flagKey>:<env>:<subject>` modulo `100` (integer in `[0, 99]`).

Evaluation precedence (strict top-to-bottom):
1. `spec.killSwitch == true` → `value: false`, `reason: "kill_switch"`
2. Subject in matching environment's `denyList` → `value: false`, `reason: "deny_list"`
3. Subject in matching environment's `allowList` → `value: true`, `reason: "allow_list"`
4. Matching environment has `enabled == false` → `value: false`, `reason: "env_disabled"`
5. Rollout percentage (`rolloutPercent`):
   - `>= 100` → `value: true`, `reason: "rollout_in"`
   - `<= 0` → `value: false`, `reason: "rollout_out"`
   - `bucket < rolloutPercent` → `value: true`, `reason: "rollout_in"`
   - otherwise → `value: false`, `reason: "rollout_out"`
6. No matching environment rule → `value: spec.defaultValue`, `reason: "default"`

Returns `{key, environment, value, reason, matchedRule, bucket}`.

## Reconciler (`controllers/flag.go`)

Watch-driven multicluster reconciler (`flags-flag`) with no polling loops or goroutines. Updates `status.activeEnvironments`, `status.observedGeneration`, and the `Ready` condition only when values change.

## Verbs (`flags`)

- `POST .../flags/<name>/evaluate` (`ReadOnly: true`)
  - Input: `{environment, subject?}`
  - Output: `{key, environment, value, reason, matchedRule, bucket}`
- `POST .../flags/<name>/toggle`
  - Input: `{environment, enabled, rolloutPercent?, note?}`
  - Upserts the environment rule (preserving existing allow/deny lists), updates `status.lastToggledBy`, `status.lastToggledAt`, and `status.activeEnvironments`.
- `POST .../flags/<name>/kill-switch`
  - Input: `{active, note?}`
  - Sets `spec.killSwitch`, updates `status.lastToggledBy`, `status.lastToggledAt`, and `status.activeEnvironments`.

## MCP Tools (`tools.go`)

Every tool checks `call.Allowed(...)` before reading or mutating any `Flag`:

- `evaluate_flag`: Requires `get` on `flags/<name>`. Evaluates a flag via the FNV-1a engine.
- `list_flags_summary`: Requires `list` on `flags`. Summarizes flags, active environments, and kill switches.
- `toggle_flag`: Requires `get` and `update` on `flags/<name>`. Updates/upserts an environment rule and audit metadata.

## Console UI (`portal/`)

Built as a single light-DOM micro-frontend using `@portal/portalkit/...` components, `k-*` classes, and Railgrid's Violet Circuit light-first semantic tokens.

1. **Feature Flags (`flags`)**: KPI summary strip, quick-create form, environment filter tabs, kill-switch badges, rollout progress bars, quick toggle/kill-switch actions, delete with confirmation dialog, and an inline interactive **Flag Evaluator**.
2. **Flag Detail (`flags/<name>`)**: Overview facts, instant kill-switch action, **"Ask the assistant"** integration, editable per-environment rules (enabled, rollout %, allow/deny lists, quick toggle, add/remove env), server-side **Evaluator**, and `ConditionsPanel`.
3. **New Flag (`new`)**: Dedicated creation form for flag metadata and initial environment rules.
