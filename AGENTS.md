# AGENTS.md — `railgrid/addon-samples`

Guidance for AI coding agents and contributors working in this monorepo. Every new or updated add-on under `addons/<name>/` MUST follow these instructions before designing, editing, or reviewing code.

## Mandatory Reading (Before Any Work)

1. **This repo's UI & porting standard:** Read [`CONFORMANCE.md`](./CONFORMANCE.md) in full before creating or changing any add-on UI. It defines the **5-Gate Railgrid-Native Porting Standard** (inlined in summary below).
2. **Upstream `railgrid/railgrid` add-on guidance:** Read the authoritative scaffold and UI docs from the sibling checkout (`../railgrid/`) when available, or from `github.com/railgrid/railgrid`:
   - `hack/addon-scaffold/AGENTS.md` — core add-on structure, SDK contracts, and build rules
   - `hack/addon-scaffold/flavours/backend/AGENTS.md` — backend endpoints, verbs, controllers, and MCP tools (for backend add-ons)
   - `hack/addon-scaffold/flavours/database/AGENTS.md` — migrations, forced Postgres RLS, and finalizer cleanup (for database add-ons)
   - `pkg/addons/ai/builtinskills/build-addon/SKILL.md` — end-to-end add-on authoring workflow
   - `pkg/addons/ai/builtinskills/build-addon/ui-guide.md` — canonical Violet Circuit tokens, `AddonPage` / `<Tabs>` / `<WorkbenchHeader>` archetypes, and `@portal/portalkit` recipes
3. **Target add-on instructions:** Read `addons/<name>/AGENTS.md` when working inside an existing add-on.

## 5-Gate Summary (Full Rules in [`CONFORMANCE.md`](./CONFORMANCE.md))

1. **Gate 1 — Archetype & Component Contract First (Hybrid Per-Route):** Pair **Archetype 1 (`FullBleed: false`)** (`AddonPage` + primary `@portal/portalkit/Tabs.vue` + `<ResourcePage>` / `<ResourceTable>` / `<ResourceSectionCard>` / `<ResourceStatCards>` / `<StatusBadge>` / `<ActionMenu>` / `<InlineNotification>` / `<FormSelect>`) for collections, tables, analytics, and settings with **Archetype 3 (`FullBleed: true` + `48px` `<WorkbenchHeader>`)** for high-density operational workbenches (triaging inboxes, timelines, canvases, editors) or **Archetype 2** (`<AgentThreadWorkspace>`) for chat-native views. Bright line: never invent a 4th layout (no hand-rolled `.my-topbar`, no custom section-nav pill bars inside `<WorkbenchHeader>` `#actions`, no clones of `ResourceTable` / `ActionMenu` / `StatusBadge` / `Tabs`).
2. **Gate 2 — Executable Conformance Tests:** Ship `addons/<name>/portal/src/railgridConformance.test.ts` enforcing primary `<Tabs>` on Archetype 1 routes, `<WorkbenchHeader>` with `mobile-nav="auto"` on Archetype 3 routes, matching `FullBleed` metadata in `main.go`, `Spec.Logo`, `@portal/portalkit` reuse, CSS line budget (`<= 950` lines), `:focus-visible`, semantic `--color-*` tokens (never `--color-border)` or dark-hex light fallbacks), and clean-room rules.
3. **Gate 3 — Shell-First Thin Slice:** Validate the bare native shell live inside the Railgrid Console next to a built-in add-on before layering deep domain widgets.
4. **Gate 4 — Side-by-Side Native Swap Test:** During visual verification, capture a built-in Railgrid add-on (`code` or `agents`) in the same Console alongside the sample add-on across Light and Dark themes and verify native parity (chrome, tables/cards/badges, single primary CTA per screen, `1280×800` and `640px` responsiveness, keyboard focus and ARIA).
5. **Gate 5 — Domain vs. Chrome Split:** Port domain mechanics, invariants, safety rules, and workflows faithfully; discard external chrome and map every surface onto native Railgrid Console primitives.

## Monorepo & Engineering Invariants

- **Self-contained add-ons:** Each `addons/<name>/` is an independent Go/Portal project compatible with Railgrid monorepo spawning. Do **not** add a root `go.work`, `go.mod`, `package.json`, `pnpm-workspace.yaml`, or `turbo.json`.
- **Clean working tree & artifacts:** Never commit build artifacts (`bin/`, `node_modules/`, `portal/dist/main.js`; keep `portal/dist/.gitkeep` tracked). Do not add CI workflow files unless explicitly requested.
- **Clean-room rule:** Do not reference third-party analog vendors or external products anywhere in code, comments, UI copy, `SKILL.md`, documentation, commit messages, or pull request descriptions.
- **KRM & numeric precision:** Zero floating-point fields (`float64`/`float32` / `type: number`) in CRDs or rollup structs; use integer seconds, integer cents, and integer basis points (`0..10000`).
- **Database safety (when using `sdk/database`):** Forced non-superuser Postgres Row Level Security (`ENABLE ROW LEVEL SECURITY` + `FORCE ROW LEVEL SECURITY` keyed by leading `workspace` column), numbered immutable migrations (never edit already-shipped migrations), and atomic finalizer cleanup on CR deletion.
- **Safe AI / MCP boundaries:** Never auto-send external customer replies without explicit human approval (draft-only tools/verbs by default), enforce `spec.state: "Draft"` on escalated Factory WorkItems, respect `excludeFromAI` / restricted-thread exclusions across MCP and assistant context, and keep formula-safe CSV exports (`=`, `+`, `-`, `@`, `\t`, `\r`, `\n`).
- **Verification before opening a PR:** Run `go vet ./...`, `make verify-generate` (or idempotent `make generate`), `go test -race -count=1 ./...` against non-superuser Postgres, and in `portal/` run `npm test` (including `railgridConformance.test.ts`), `npx vue-tsc --noEmit`, and `npm run build`, followed by live Console verification (Gate 4 Swap Test).
