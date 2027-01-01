# Railframe

[![Railgrid Add-on](https://img.shields.io/badge/Railgrid-Add--on-6b48e8)](https://railgrid.ai)
[![Template: addon-backend](https://img.shields.io/badge/Template-addon--backend-0ea5e9)](#architecture)
[![License: Apache 2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](../../LICENSE)

Code-first React/TSX motion-graphics video studio add-on for Railgrid workspaces. Railframe pairs live workspace-managed web app projects with headless browser frame capture, Postgres-backed storyboard history, embedded agent skills, and client-side MP4/PNG export.

> **Sample software only — no commercial support.** Apache 2.0 reference sample demonstrating deep Railgrid platform integration.

## Features

- **Code-First Deterministic Studio:** Define `<Composition>` and `<Still>` scenes in React/TSX using frame-driven APIs (`useCurrentFrame`, `useVideoConfig`, `spring`, `interpolate`, `interpolateColors`, `Easing`, `Sequence`, `Series`, `random(seed)`).
- **Live Interactive Preview + Full-Bleed Workbench:** Library → Full-Bleed Studio navigation built on Railgrid's canonical `<WorkbenchHeader>` (`48px`), edge-to-edge live preview stage, draggable In/Out work area handles, clickable timeline sequence markers, audio waveform tracks, and Props/Renders/Assets inspector.
- **Headless Browser Frame Capture:** Connects to a workspace Playwright MCP browser instance (via `infrastructure` `instances/proxy`) to discover composition manifests from `src/Root.tsx` and capture deterministic PNG/JPEG frames and storyboards.
- **Postgres-Isolated Storyboards (RLS):** Stores captured storyboard renders and frame artifacts in PostgreSQL with forced workspace-level row-level security (`FORCE ROW LEVEL SECURITY`).
- **Audio Mixing & Client-Side Export:** Collects declarative `<Audio>` / `<AudioTrack>` / `<Video>` manifests across frames and exports H.264 + AAC MP4s or lossless PNG stills directly in the Console via WebCodecs.
- **Agent-Native Workflows:** Ships an embedded `SKILL.md` (`skills/railframe/SKILL.md`), publishes passive context via `ctx.publishViewState(...)` for the floating Workspace Assistant overlay, and exposes RBAC-checked MCP tools.

## Railgrid Platform Integrations

| Capability | Railgrid Add-on / SDK | How Railframe Uses It |
| --- | --- | --- |
| Backing app projects & live preview | `agents` (`apps.ai.railgrid.ai`) | Creates or attaches `simple-webapp` Projects, uploads scaffold files, syncs dev sandboxes, and authorizes live preview URLs |
| Headless browser rendering | `infrastructure` (`infrastructure.railgrid.ai`) | Resolves or provisions a Playwright MCP browser `Instance` and drives frame capture over `instances/proxy` |
| Persistent render storage | `sdk/database` (PostgreSQL) | Workspace-isolated storyboard & frame ledger with `FORCE ROW LEVEL SECURITY` |
| Assistant & MCP tools | Embedded `Skills` + `publishViewState` + `Tools` | Teaches agents deterministic TSX rules and lets them create projects, list compositions, capture visual frames, and record storyboards |
| Console UI | Canonical `PortalKit` (`Tabs`, `WorkbenchHeader`) | Library → full-bleed Studio (`FullBleed: true` on `videoprojects` resource route) with Light/Dark Violet Circuit tokens |

## Architecture

- **API Group:** `railframe.samples.railgrid.ai/v1alpha1` (`VideoProject`, `RenderJob`)
- **Database:** PostgreSQL (`renders`, `render_frames`) with workspace-scoped RLS policies
- **UI Pages:** `Video projects`, `Renders`, and full-bleed `studio/{name}` resource route
- **MCP Tools:** `create_video_project`, `list_compositions`, `capture_frame`, `record_storyboard`
- **Embedded Scaffold:** `scaffold/files/` (deterministic React/TSX runtime + `marketing-demo` and `blank` starters)

## Development & Verification

```bash
make generate
make verify-generate
make vet
RAILGRID_TEST_POSTGRES_URL="postgres://addon:addon@127.0.0.1:15432/addon_railframe_test?sslmode=disable" go test -race -count=1 ./...
make portal-test
make portal
make build
```

To build the container image from the monorepo root:

```bash
docker build -f addons/railframe/Dockerfile addons/railframe
```
