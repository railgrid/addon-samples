# addon-release-gates

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

*Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.*

**`release-gates`** is a Railgrid reference add-on that provides time-bounded deployment freeze windows (`FreezeWindow`) and auditable, expiring deploy overrides (`DeployOverride`) in Kubernetes-style workspace APIs (`releases.samples.railgrid.ai/v1alpha1`).

See [SPEC.md](SPEC.md) for the complete API, evaluation, reconciler, verb, MCP tool, and UI specification.

## Capabilities
- **Cluster-scoped CRDs:** `FreezeWindow` (`freezewindows`) and `DeployOverride` (`deployoverrides`), with generated deepcopy and CRD manifests.
- **Deterministic gate evaluation (`gates/`):** Pure `Evaluate(now, env, service, freezes, overrides)` check supporting environment/service scoping and expiring overrides.
- **Watch-driven reconcilers (`controllers/`):** Exact `RequeueAfter` transitions for freeze window start/end and override TTL expiry — no polling loops or background tickers.
- **Verbs:**
  - `freezewindows/check-allowed` (`ReadOnly: true`)
  - `deployoverrides/approve`
  - `deployoverrides/deny`
  - `deployoverrides/revoke`
- **Authorized MCP tools (`tools.go`):** `check_deploy_allowed`, `request_deploy_override` (never self-approves), and `list_active_freezes`, each guarded by `call.Allowed(...)`.
- **Console UI (`portal/`):**
  - **Release Gates** (default): live status banner, freeze windows table, interactive Check Deploy Gate tester, create freeze form, and Ask the assistant.
  - **Overrides**: `Pending` / `Active` / `History` tabs, inline Approve / Deny / Revoke actions, and create override form using `<FormSelect>`.

## Development & Verification

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

## License

Apache License 2.0 — see source file headers.
