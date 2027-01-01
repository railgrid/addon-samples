# addon-cert-watch

![Built with Railgrid](https://img.shields.io/badge/Built%20with-Railgrid-111827?style=flat-square)

*Apache 2.0 reference add-on — fork and own it; not covered by Railgrid commercial SLAs.*

A Railgrid add-on for monitoring TLS certificate expiration, chain validity, DNS resolution, and optional HTTP status across `WatchedEndpoint` resources (`certs.samples.railgrid.ai/v1alpha1`).

See [SPEC.md](SPEC.md) for the complete API, prober, verb, MCP tool, and UI specification.

## Features

- **Cluster-scoped `WatchedEndpoint` CRD** with configurable warning/critical expiry thresholds, check interval, tags, optional HTTP check path, and `live` / `mock` probe modes.
- **Real TLS + Mock probers (`probe/`)**: inspects DNS, peer certificate chain, TLS version, cipher suite, SANs, validity dates, and optional HTTP GET status; includes deterministic mock mode for offline demos.
- **Watch-driven reconciler**: updates `status`, `CertValid`, and `Ready` conditions and schedules checks via `RequeueAfter` (no background ticker loops).
- **Verbs on `watchedendpoints`**:
  - `check-now` (`POST`): run an immediate probe and persist status.
  - `inspect-chain` (`GET`, `ReadOnly: true`): inspect full parsed certificate chain details.
- **MCP tools** (authorized via `call.Allowed`):
  - `check_endpoint`
  - `list_expiring_certs` (`withinDays?`)
- **Console UI (`portal/`)**:
  - **Cert Watch** dashboard with KPI tiles (`Total`, `Healthy`, `Warning`, `Critical`), status filter tabs, days-remaining badges, **Check now**, and 1-click **Add Demo Endpoints**.
  - **Endpoint Detail** with SANs, issuer, validity dates, resolved IPs, HTTP status, expandable chain inspection disclosure, and **Ask the assistant**.
  - **New Endpoint** creation form with `<FormSelect>` probe mode picker.

## Development & Verification

```sh
GOWORK=off make generate
GOWORK=off make verify-generate
GOWORK=off make build
GOWORK=off make test
GOWORK=off go vet ./...
```

## License

Apache License 2.0.
