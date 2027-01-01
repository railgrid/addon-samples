# addon-k8s-access Specification

- **Template:** `addon` (KRM objects only, no database)
- **Add-on name:** `k8s-access`
- **API group:** `access.samples.railgrid.ai/v1alpha1`
- **Cross-addon dependency:** `edges` (`edges.UseKubernetesClusters()` with read/write `kubernetesclusters/k8s` verbs: `get`, `create`, `update`, `patch`, `delete`)

## Kinds (cluster-scoped)

### `AccessPolicy` (`accesspolicies`)
- `spec`:
  - `displayName` (`string`): human-friendly policy name
  - `clusterRef` (`string`): name of the workspace `KubernetesCluster` edge
  - `namespace` (`string`, optional): empty = cluster-wide `ClusterRoleBinding`, non-empty = namespaced `RoleBinding`
  - `roleName` (`string`): `ClusterRole` name (e.g. `view`, `edit`, `admin`)
  - `maxDurationMinutes` (`int`, default `60`): maximum allowed grant duration
  - `riskLevel` (`low` | `medium` | `high`, default `low`)
- `status`:
  - `activeGrants` (`int`)
  - `clusterReachable` (`bool`)
  - `lastError` (`string`, optional)
  - `observedGeneration` (`int64`)
  - `conditions` (`Ready`)

### `AccessGrant` (`accessgrants`)
- `spec`:
  - `policyRef` (`string`)
  - `subject` (`string`, RBAC `User` subject username/email)
  - `durationMinutes` (`int`)
  - `justification` (`string`, optional)
- `status`:
  - `phase` (`Pending` | `Active` | `Expired` | `Denied` | `Revoked`)
  - `bindingName` (`string`, optional)
  - `approvedBy` (`string`, optional)
  - `approvedAt` (`*metav1.Time`, optional)
  - `expiresAt` (`*metav1.Time`, optional)
  - `revokedBy` (`string`, optional)
  - `revokedAt` (`*metav1.Time`, optional)
  - `decisionNote` (`string`, optional)
  - `lastError` (`string`, optional)
  - `observedGeneration` (`int64`)
  - `conditions` (`Ready`)

## Reconciler Behavior
- Validates `policyRef` exists and `durationMinutes > 0 && durationMinutes <= policy.EffectiveMaxDurationMinutes()` (otherwise `Ready=False`).
- Defaults empty `phase` to `Pending`.
- Attaches finalizer `access.samples.railgrid.ai/binding-cleanup` to clean up edge bindings before deleting an `Active` grant.
- When `phase == Active`: uses an injectable `EdgeClientFactory` (defaulting to `edges.KubernetesConfig` + `kubernetes.NewForConfig`) to ensure a real `RoleBinding` (when `namespace != ""`) or `ClusterRoleBinding` (when `namespace == ""`) labeled `access.samples.railgrid.ai/grant-uid: <uid>` on the edge cluster, and requeues after the remaining TTL (`expiresAt - now`).
- When `now >= expiresAt` (while `Active`) or `phase == Revoked`: deletes the binding from the edge cluster (ignoring `NotFound`) and transitions to `Expired` or retains `Revoked` with `revokedAt` set.
- Updates `AccessPolicy.status.activeGrants` and `status.clusterReachable`, gracefully handling 0 connected edges, `NotFound`, disconnected clusters, and HTTP 502 errors without crashing.

## Verbs (cluster-scoped on `accessgrants`)
- `approve` (POST `{note?}`): transitions `Pending` -> `Active`, sets `approvedBy`, `approvedAt`, `expiresAt`. Rejects if already decided or duration exceeds policy maximum.
- `deny` (POST `{note}`): transitions `Pending` -> `Denied`, requires non-empty `note`, sets `decisionNote`, `revokedBy`, `revokedAt`.
- `revoke` (POST `{note?}`): transitions `Active` -> `Revoked`, sets `revokedBy`, `revokedAt`, `decisionNote`.

## MCP Tools (all enforce `call.Allowed`)
- `request_access`: creates a `Pending` `AccessGrant` (never self-approves).
- `list_active_grants`: returns currently `Active` grants with `remainingMinutes`.
- `revoke_access`: revokes an `Active` grant if authorized (`get` on `accessgrants` and `create` on `accessgrants/revoke`).
- `list_edge_clusters`: lists available `KubernetesCluster` edges from the workspace.

## Console Pages (`portal/`)
1. **Access Grants** (default page): status tabs (`Pending`, `Active`, `History`), live TTL countdown, inline Approve / Deny / Revoke actions, and New Request form using `<FormSelect>`.
2. **Access Policies**: policy catalog with risk-level badges, cluster/namespace/role details, active grant count, create form, and detail page with "Ask the assistant".
