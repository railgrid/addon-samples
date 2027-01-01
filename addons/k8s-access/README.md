# addon-k8s-access

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

> *Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.*

Just-in-time, time-bounded Kubernetes RBAC access broker for Railgrid workspaces. Define reusable `AccessPolicy` objects targeting connected edge clusters, submit `AccessGrant` requests, approve/deny/revoke them via verbs or Console UI, and let the reconciler automatically provision and expire real `RoleBinding` / `ClusterRoleBinding` objects on edge clusters.

## Edge Cluster Dependency

This add-on uses the Railgrid `edges` add-on (`KubernetesCluster` resources via `edges.UseKubernetesClusters()` with write verbs on `kubernetesclusters/k8s` to create, update, and delete RBAC bindings).

When **0 edge clusters are connected** in a workspace, `addon-k8s-access` degrades gracefully:
- Policies and grants can still be created and inspected.
- `AccessPolicy.status.clusterReachable` reports `false` with a `Ready=False` condition (`ClusterNotFound`, `ClusterDisconnected`, or `ClusterUnreachable`) and `lastError` without crashing.
- The Console UI displays an informational banner and lets you pre-create policies by entering a target cluster name manually.

## API & Features

- **API Group:** `access.samples.railgrid.ai/v1alpha1`
- **Cluster-scoped Kinds:**
  - `AccessPolicy` (`accesspolicies`): target `clusterRef`, optional `namespace` (empty = `ClusterRoleBinding`, non-empty = `RoleBinding`), `roleName`, `maxDurationMinutes` (default `60`), `riskLevel` (`low` | `medium` | `high`).
  - `AccessGrant` (`accessgrants`): `policyRef`, `subject` (RBAC `User`), `durationMinutes`, `justification`, lifecycle `phase` (`Pending` | `Active` | `Expired` | `Denied` | `Revoked`).
- **Verbs on `accessgrants`:** `approve`, `deny`, `revoke`
- **MCP Tools (all enforce `call.Allowed`):**
  - `request_access`
  - `list_active_grants`
  - `revoke_access`
  - `list_edge_clusters`
- **Console UI Pages:**
  - **Access Grants** (default): Pending / Active / History tabs, live TTL countdown, inline Approve / Deny / Revoke actions, New Request form with `<FormSelect>`.
  - **Access Policies**: policy catalog with risk-level badges, cluster reachability, active grant counts, create form, and detail view with **Ask the assistant**.

## Development

All Go and Make commands should be run with `GOWORK=off`:

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

See [SPEC.md](./SPEC.md) for the complete specification.
