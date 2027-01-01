# Railgrid Add-on Samples

High-craft sample add-ons for [Railgrid](https://github.com/railgrid/railgrid), organized as a monorepo compatible with Railgrid's multi-project monorepo support.

> [!IMPORTANT]
> **Sample software only — no commercial support.**
> The add-ons in this repository are Apache 2.0 sample and reference implementations demonstrating what can be built by deeply integrating with Railgrid's control plane, sandboxes, agents, and console. They carry no commercial SLA or support commitment; fork and adapt them as your own. For core platform issues or commercial support, see [railgrid/railgrid](https://github.com/railgrid/railgrid) and [railgrid.ai](https://railgrid.ai).

---

## Using This Monorepo with Railgrid

Each add-on lives in its own self-contained directory at `addons/<name>/` with its own `go.mod`, `Dockerfile`, CRDs (`*.samples.railgrid.ai`), embedded skills, and Vue 3 console UI (`portal/`). There is intentionally **no** root `go.work`, `go.mod`, or `package.json`, so importing any single add-on into a Railgrid development sandbox never pulls in unrelated sibling modules.

Each add-on also has a matching path-filtered GitHub Actions workflow at `.github/workflows/build-<name>.yaml` that:
- Runs only when `addons/<name>/**` or `.github/workflows/build-<name>.yaml` changes (or on `<name>/v*` tags / manual dispatch).
- Verifies generated code, runs `go vet`, unit tests (with Postgres 17 for database/backend add-ons), portal tests/build, and `go build`.
- Publishes container images to `ghcr.io/<owner>/<repo>/<name>/addon` tagged `sha-<commit>` and `latest` (matching Railgrid's subpath package naming on both this repository and forks).

### Spawn an Add-on Project in Railgrid

1. **Fork or import `railgrid/addon-samples`** into your Railgrid workspace.
2. When importing in the Railgrid Console, **monorepo discovery** detects each `addons/<name>` directory automatically and pre-configures its subpath (`addons/<name>`) and workflow (`.github/workflows/build-<name>.yaml`).
3. **Select the matching template** from the catalog below (`addon`, `addon-database`, or `addon-backend`). *(Discovery currently defaults Go projects to `application`, so be sure to choose the add-on template listed for the sample.)*
4. Iterate live inside your workspace sandbox with full KRM CRDs, Postgres RLS (where applicable), RBAC-gated verbs/MCP tools, and Console pages.

---

## Add-on Catalog

| Add-on | Template | API Group | Railgrid Integrations | What it does |
| --- | --- | --- | --- | --- |
| [`railframe`](addons/railframe) | `addon-backend` | `railframe.samples.railgrid.ai` | `agents` (`apps` Projects & live previews), `infrastructure` (headless Playwright browser Instances), Postgres RLS, Workspace Assistant overlay & embedded `SKILL.md` | Code-first React/TSX motion-graphics video studio with deterministic frame capture, storyboard history, timeline editor, audio mixing, and client-side MP4/PNG export |

---

## Templates Reference

| Template | When to use it |
| --- | --- |
| **`addon`** | State fits Kubernetes-style workspace objects (KRM), reconcilers, verbs, MCP tools, and Console pages |
| **`addon-database`** | Adds a workspace-scoped Postgres database (`FORCE ROW LEVEL SECURITY`) for history, logs, or queryable rows |
| **`addon-backend`** | Adds backend HTTP endpoints and background reconcilers deriving queryable state into Postgres |

---

## Local Development

Each sample is built and tested independently from its own directory:

```bash
cd addons/<name>
make generate
make verify-generate
make vet
make test
make build
```

For `addon-database` and `addon-backend` samples, database tests run against a real Postgres 17 instance when `RAILGRID_TEST_POSTGRES_URL` is set (or via `make postgres && make test-database`):

```bash
RAILGRID_TEST_POSTGRES_URL="postgres://addon:addon@127.0.0.1:15432/addon?sslmode=disable" go test -race -count=1 ./...
```

To build a sample container image from the repository root:

```bash
docker build -f addons/<name>/Dockerfile addons/<name>
```

---

## Links

- **Platform & Docs:** [railgrid.ai](https://railgrid.ai) · [Documentation](https://railgrid.ai/docs/) · [Railgrid Cloud](https://console.railgrid.ai)
- **Core Repo & Scaffold:** [railgrid/railgrid](https://github.com/railgrid/railgrid) · [railgrid/scaffold-addon](https://github.com/railgrid/scaffold-addon)
- **License:** [Apache 2.0](LICENSE)
