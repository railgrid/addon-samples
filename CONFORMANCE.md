# Railgrid Add-on Conformance Standard

Every sample add-on in this repository MUST follow the **5-Gate Railgrid-Native Porting Standard** so add-on pages look, feel, and behave identically to built-in Railgrid Console views across Light and Dark themes.

---

## Gate 1 — Archetype & Component Contract First

Before writing any UI code, map every route to one of the three canonical Railgrid archetypes defined in `ui-guide.md` and publish an explicit `@portal/portalkit` mapping table:

| Archetype | When to use | Outer shell | `UI.Pages` / `UI.ResourceRoutes` |
| --- | --- | --- | --- |
| **1. Standard CRUD / Resource** | Lists, tables, settings, analytics, forms, and object details | `AddonPage` header (`<AddonLogo>` + title + description) + primary `<Tabs>` + `<ResourcePage>` / `<ResourceTable>` | `FullBleed: false` (default) |
| **2. Chat-Native Full-Bleed** | Dedicated conversational assistants (`Uses: agents`) | `<AgentThreadWorkspace>` (hides host assistant FAB) | `FullBleed: true` on thread route(s) |
| **3. Non-Chat Full-Bleed Workbench** | High-density triaging inboxes, visual canvases, timelines, or document/media editors | `<WorkbenchHeader>` (`48px`) + `<ToolbarButton>` / `<PanelToggle>` / `<SaveStatus>` + `provideWorkbenchChrome` | `FullBleed: true` strictly on workbench/editor routes |

Rules:
- **Hybrid Per-Route Archetypes** are a first-class Railgrid pattern (matching built-in add-ons like `agents`, which pairs full-bleed `Threads` with tabbed management views): pair **Archetype 3 (`FullBleed: true` + `<WorkbenchHeader>`)** for high-density operational workbenches (triaging inboxes, timelines, canvases, editors) with **Archetype 1 (`FullBleed: false` + `AddonPage` + primary `<Tabs>`)** for collections, tables, analytics, and settings.
- **Bright line — never invent a 4th layout:** hand-rolled `.my-topbar` headers, custom section-nav pill bars inside `<WorkbenchHeader>` `#actions`, and hand-rolled clones of `ResourceTable` / `ActionMenu` / `StatusBadge` / `Tabs` are forbidden.
- Do not build standalone blank HTML mocks for standard Archetype 1 views — build directly against `@portal/portalkit`.

### Canonical `portalkit` Mapping

| Need | Required Component | Avoid |
| --- | --- | --- |
| Top-level section switcher | `@portal/portalkit/Tabs.vue` (`variant="primary"`, icons, `href`) | Hand-rolled header nav pills or custom topbars |
| Page header, subtitle, CTA | `@portal/portalkit/ResourcePage.vue` (`#actions`, `#subnav`) | Custom `.page-head` flex rows |
| Secondary section tabs | `@portal/portalkit/Tabs.vue` (`variant="secondary"`) | Hand-rolled segmented pill bars |
| Filterable/searchable tables | `@portal/portalkit/ResourceTable.vue` | Hand-rolled `<table class="k-table">` + search/chip bars |
| Section containers | `@portal/portalkit/ResourceSectionCard.vue` | Nested `.k-card` inside `.k-card` |
| KPI metric tiles | `@portal/portalkit/ResourceStatCards.vue` | Custom `.kpi-grid` divs |
| Exception/status badges | `@portal/portalkit/StatusBadge.vue` | Bordered pills on static metadata |
| Overflow / row action menus | `@portal/portalkit/ActionMenu.vue` (`quiet`) | Hand-rolled absolute dropdown popovers |
| Contextual notices | `@portal/portalkit/InlineNotification.vue` | Stacked full-width colored strips |
| Dropdown pickers | `@portal/portalkit/FormSelect.vue` | Raw unstyled `<select>` controls |

---

## Gate 2 — Executable Conformance Tests (`railgridConformance.test.ts`)

Every add-on ships a Vitest suite (`portal/src/railgridConformance.test.ts`) that asserts:
1. `App.vue` mounts `@portal/portalkit/Tabs.vue` with primary variant, `lucide-vue-next` icons, `href`, and labels/IDs synced to `main.go`'s `UI.Pages`.
2. Zero custom `<Teleport>` hacks, zero hand-rolled header nav bars, and `FullBleed: false` on standard Archetype 1 routes.
3. Views compose native `@portal/portalkit` primitives (`ResourcePage`, `ResourceTable`, `ResourceSectionCard`, `ResourceStatCards`, `StatusBadge`, `ActionMenu`, `Tabs`).
4. Custom CSS stays lean (target `<= 900` lines, hard cap `<= 950`), defines `:focus-visible`, uses semantic `--color-*` tokens only (zero `--color-border)` and zero dark-hex light fallbacks).
5. `main.go` sets a 24×24 stroke-only `Spec.Logo: addon.SVGLogo(...)`.
6. Clean-room language: zero third-party vendor/product names in code, comments, tests, or documentation.

---

## Gate 3 — Shell-First Thin Slice Approval

Land and inspect the bare native shell (primary `<Tabs>` + `<ResourcePage>` + empty `<ResourceTable>`) live inside the Railgrid Console side-by-side with a built-in add-on **before** layering deep domain widgets or visualizations.

---

## Gate 4 — Side-by-Side Native Swap Test

During verification, capture a built-in Railgrid add-on (`code` or `agents`) in the **same Console** alongside the sample add-on (Light and Dark themes) and score five native-fit checks:
1. Does the outer chrome (`<AddonLogo>`, page title, description, primary `<Tabs>`) match built-in add-ons pixel-for-pixel?
2. Are tables, KPI tiles, section cards, and badges visually indistinguishable from native Console surfaces?
3. Is there at most **one** solid `.k-btn--primary` action per screen, with secondary actions quiet (`--ghost`, `--text`, or `<ActionMenu quiet>`)?
4. Do Light, Dark, `1280×800`, and narrow (`640px`) viewports hold cleanly with zero clipping or horizontal overflow?
5. Are keyboard focus rings, ARIA labels, and live announcements present on every interactive control?

---

## Gate 5 — Domain vs. Chrome Split

Port **domain mechanics, invariants, safety rules, and workflows** faithfully (e.g., SLA clocks, Row Level Security, draft-only approvals, collision guards, audit trails). **Discard external chrome** and map every control onto native Railgrid Console primitives.
