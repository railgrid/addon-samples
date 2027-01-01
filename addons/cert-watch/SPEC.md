# Specification: `addon-cert-watch`

- **Template:** `addon` (KRM workspace objects only; no relational database)
- **Add-on name:** `cert-watch`
- **Go module:** `github.com/railgrid/addon-samples/addons/cert-watch`
- **API group & version:** `certs.samples.railgrid.ai/v1alpha1`

## Kind: `WatchedEndpoint` (cluster-scoped, plural `watchedendpoints`)

Cluster-scoped so verbs (`check-now`, `inspect-chain`) can be served directly on each object.

### `spec`

| Field | Type | Default | Constraints | Purpose |
|-------|------|---------|-------------|---------|
| `displayName` | `string` | — | max 128 | Optional human-friendly label |
| `host` | `string` | required | 1..253 | DNS hostname or IP address to probe |
| `port` | `int` | `443` | 1..65535 | TCP port for TLS handshake |
| `path` | `string` | — | max 512 | Optional HTTP GET path checked over TLS |
| `probeMode` | `live \| mock` | `live` | enum | Live TCP/TLS probe or deterministic offline mock |
| `warnDaysBeforeExpiry` | `int` | `30` | 1..365 | Marks endpoint `Warning` when `daysRemaining <= warnDaysBeforeExpiry` |
| `criticalDaysBeforeExpiry` | `int` | `7` | 1..365 | Marks endpoint `Critical` when `daysRemaining <= criticalDaysBeforeExpiry` |
| `checkIntervalMinutes` | `int` | `60` | 5..10080 | Interval between scheduled reconciler requeues |
| `tags` | `[]string` | — | optional | Grouping labels |

### `status`

| Field | Type | Purpose |
|-------|------|---------|
| `health` | `Healthy \| Warning \| Critical \| Unreachable` | Classified endpoint status |
| `subject` | `string` | Leaf certificate CN/DN |
| `issuer` | `string` | Leaf certificate issuer CN/DN |
| `notBefore` | `*metav1.Time` | Leaf certificate start of validity |
| `notAfter` | `*metav1.Time` | Leaf certificate expiration timestamp |
| `daysRemaining` | `int` | Floored whole days remaining until `notAfter` (negative when expired) |
| `sans` | `[]string` | Sorted DNS and IP Subject Alternative Names |
| `httpStatus` | `int` | Status code from optional HTTP GET check |
| `resolvedIPs` | `[]string` | Sorted IP addresses returned by DNS resolution |
| `lastCheckedAt` | `*metav1.Time` | Timestamp of the most recent probe |
| `lastError` | `string` | Most recent probe error, if any |
| `observedGeneration` | `int64` | Generation corresponding to current status |
| `conditions` | `[]metav1.Condition` | `CertValid` and `Ready` conditions |

## Prober (`probe/`)

- `Prober` interface (`Probe(ctx, Request) Result`)
- `LiveProber`: resolves DNS (`net.Resolver.LookupHost`), performs `tls.Dialer.DialContext` with sane timeouts, captures TLS version, cipher suite, and full peer certificate chain (`[]CertificateInfo`), and performs an optional HTTP GET check when `path` is set.
- `MockProber`: deterministic offline certificates keyed by host (`api` ~240d Healthy, `staging`/`warn`/`expiring` ~18d Warning, `legacy`/`critical`/`urgent`/`expired` ~3d Critical, `down`/`offline`/`unreachable` Unreachable) classified dynamically against configured warn/critical thresholds.
- `MultiProber`: dispatches between `LiveProber` and `MockProber` according to `spec.probeMode`.

## Reconciler (`controllers/watchedendpoint.go`)

Watch-driven via `multicluster-runtime` with no background goroutine loops or tickers:

- Probes immediately when `status.lastCheckedAt` is unset, `status.observedGeneration != metadata.generation`, or `checkIntervalMinutes` has elapsed.
- Writes status fields plus `CertValid` and `Ready` conditions via `ApplyProbeResult`.
- Requeues using `RequeueAfter(checkIntervalMinutes)` on success or a shorter backoff (`2m`, capped by interval) when unreachable or reporting an error.

## Verbs on `watchedendpoints`

- `POST /clusters/<workspace>/apis/certs.samples.railgrid.ai/v1alpha1/watchedendpoints/<name>/check-now` (`ReadOnly: false`): executes an immediate probe, persists updated `status`, and returns `{name, result}`.
- `GET /clusters/<workspace>/apis/certs.samples.railgrid.ai/v1alpha1/watchedendpoints/<name>/inspect-chain` (`ReadOnly: true`): executes a read-only probe and returns parsed certificate chain details without mutating object status.

## MCP Tools (`tools.go`)

Every tool verifies caller permissions with `call.Allowed(...)` before acting:

- `check_endpoint`: checks `get` on `watchedendpoints` and `update` on `watchedendpoints/status`, probes the named endpoint, updates its status, and returns the summary + probe result.
- `list_expiring_certs` (`withinDays?`, default `30`, `ReadOnlyHint: true`): checks `list` on `watchedendpoints` and returns unreachable, expired, and soon-expiring endpoints sorted by urgency.

## Console Pages (`portal/`)

Built with Vue 3, `@portal/portalkit/...` components, `k-*` classes, and light-default semantic CSS tokens via `ctx.fetch`:

1. **Cert Watch** (`watchedendpoints`, default): KPI tiles (`Total`, `Healthy`, `Warning`, `Critical`), status filter tabs, days-remaining badges, per-row **Check now** button, and 1-click **Add Demo Endpoints** button for `mock` mode.
2. **Endpoint Detail** (`watchedendpoints/{name}`): certificate metrics, SANs, issuer, validity dates, resolved IPs, HTTP status, expandable read-only certificate chain inspection (`inspect-chain`), conditions, **Check now**, and **Ask the assistant**.
3. **Create Endpoint** (`new`): validated creation form using `<FormSelect>` for `probeMode`.
