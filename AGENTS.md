# AGENTS.md — Working agreement for ShellCN

## Project

ShellCN is a self-hosted **infrastructure access gateway / operations cockpit**: a
single Go binary with an embedded Vue 3 frontend that brokers secure, audited
access to SSH, SFTP, Docker, Kubernetes, Proxmox, databases, remote desktops, and
more. Every protocol is a **first-party, compiled-in Go plugin** that declares a
**versioned manifest** (config schema, layout, resources, actions, streams,
routes). The **core** owns rendering, security, sessions, transport, and audit.
The **frontend is a universal renderer** driven entirely by the manifest
projection — **adding a plugin requires zero frontend changes.**

**Authoritative docs (read before coding):**

- [`docs/specs/project.md`](docs/specs/project.md) — architecture (source of truth).

## How to work here

1. Read `docs/specs/project.md` (relevant section) before coding.
2. Keep changes aligned with the manifest-driven architecture and existing plugin/core boundaries.
3. A change is done only when its tests pass.
4. **Changelog fragments, never `CHANGELOG.md` edits.** A PR that changes the
   SDK's public API or behaviour, or that needs a gateway upgrade or breaking
   note, adds one fragment with `make change` (pick the project; written to
   `.changes/unreleased/`). Kind `Upgrade` for steps users or plugin authors
   must take and `Breaking` for incompatible changes; both lead the release
   notes. `make changelog-release PROJECT=sdk|gateway RELEASE=vX.Y.Z` folds
   them into `sdk/CHANGELOG.md` or `CHANGELOG.md`.
5. **After implementing anything, always run `make fmt`, then `make lint` and
   `make test` — all must be green before you finish or hand off.** Never leave
   code unformatted or tests/lint failing. See [Commands](#commands).

## Verify before you build (IMPORTANT)

- Before using **any** library, framework, API, or "best practice," **verify it
  with `context7` (library docs) and web search.** Use current/latest docs and
  practices — do **not** rely on training memory for library APIs; they change.
- Prefer **existing, maintained packages** (npm / Go) over building from scratch.
  Check the package's current docs via context7 first.

## Code style

- **Minimal comments.** Write self-documenting code; comment only a non-obvious
  _why_ (a constraint, an invariant, a workaround). No verbose or obvious
  comments, no narrating what the code does.
  - **No references to the spec, milestones, tasks, or PRs in source files** —
    e.g. never write `(v2 §14)`, `// per M0`, or `// added for issue #12`. That
    metadata rots as the code evolves; keep it in the PR description or docs.
    Spec citations belong in docs, not in `.go`/`.ts`/`.vue` files.
- **Small, focused units.** No god-components, no mixing concerns in one file —
  split into small components + composables (frontend) and small packages +
  functions (Go). DX matters.
- **Reuse over reinvention** (see above).
- **Latest practices, verified** (see above).

## Architecture invariants (don't violate)

- Plugins are **stateless singletons**; all per-connection state lives in the
  `Session` (mutex-guard lazily-opened sub-clients).
- Plugins ship **manifest + route handlers only** — never UI, HTTP plumbing,
  auth, or storage.
- **Bump a plugin's `Manifest.Version`** whenever a config it used to accept
  may now be refused: recorded connection health is stamped with
  `name@Version`, and only a bump hides a stale "ok".
- Plugins are **wired in one place:** add a first-party plugin by appending its
  constructor to `all()` in `plugins/registry.go`; `cmd/server` calls
  `plugins.Register(reg)`. No per-plugin edits to `main.go`, the router, or the
  frontend.
- The **frontend never special-cases a plugin** — it renders whatever the
  manifest projection declares (panels, tabs, tree, actions).
- **Secrets** are encrypted above the store (store sees ciphertext); never
  returned to the client or logged.
- Every route carries **permission + risk + audit**; the core wrapper enforces
  authn → authz → validate → audit → handler.
- **Lazy-load** heavy panels/data; first paint stays constant regardless of catalog size.

## Frontend & UX (use the stack, don't reinvent)

- **Always prefer an existing PrimeVue component — for _every_ UI element, not
  just buttons.** UI is built with **PrimeVue** (unstyled mode + a Tailwind
  **pass-through preset** in `web/src/primevue/preset.ts`) and **VueUse**
  composables. Before writing any markup, **check whether PrimeVue already
  provides the component** ([primevue.org](https://primevue.org) component list)
  and use it, styled through the preset. **Build your own only when PrimeVue has
  no equivalent — and justify it in the PR.**
  - Map the UI need to its PrimeVue component, e.g.: tables → `DataTable` +
    `Column`; trees → `Tree`; tabs → `Tabs`/`TabList`/`Tab`/`TabPanels`/
    `TabPanel`; modals → `Dialog` (focus trap/Escape/aria-modal built in);
    toasts → `Toast` + `useToast`; menus → `Menu`/`TieredMenu`; overlays →
    `Popover`/`Drawer`; forms → `InputText`, `Password`, `Textarea`, `Select`,
    `MultiSelect`, `ToggleSwitch`, `InputNumber`, `Checkbox`, `RadioButton`,
    `AutoComplete`, `DatePicker`, `FileUpload`; and **every clickable control →
    `Button`** (the preset styles `severity`/`variant`
    (`text`/`outlined`/`link`)/`size`/`rounded`, incl. icon-only).
  - **Never hand-roll what a committed component covers** — no bespoke native
    `<button>`/`<input>`/`<select>`/menu/modal with ad-hoc Tailwind. A raw
    element is acceptable only where PrimeVue genuinely offers nothing (e.g. an
    xterm/noVNC/Monaco host, a plain layout `<div>`, a semantic nav row), and
    must still be styled via the preset's shared classes.
- **Always confirm the component via `context7` + websearch — never from
  memory.** Before using any PrimeVue/VueUse component or composable, look it up:
  (1) does PrimeVue have it, and (2) its **current** props/slots/events/pass-through
  keys and usage. PrimeVue APIs change between versions; do not guess. This is the
  same rule as "Verify before you build" — it applies to every component you wire.
- **UX is a first-class requirement — follow best practices:**
  - **Accessible by default** (WAI-ARIA): correct roles, labels, keyboard
    operability, visible `focus-visible` rings, focus management in dialogs.
  - **Perceived performance:** skeleton/loading states (not bare spinners),
    optimistic where safe, lazy-load heavy panels.
  - **Clear states:** meaningful empty states, actionable errors (retry), and
    **action feedback via toasts** (success/failure) — never silent.
  - **Motion:** subtle transitions that respect `prefers-reduced-motion`.
  - **Theming:** dark/light via surface/primary tokens; sufficient contrast.
  - **Generic & manifest-driven:** UX patterns live in the core renderer/panels,
    never per-plugin.

## Commands

- `make build` — vite build → embed → `go build` (single binary)
- `make dev-web` / `make dev-api` — Vite HMR / Go server (`--dev`, proxies `/api`)
- `make fmt` — format Go (gofumpt) + frontend (Prettier)
- `make lint` — golangci-lint + ESLint · `make test` — `go test -race` + Vitest
- **Run `make fmt && make lint && make test` after every change** (see [How to work here](#how-to-work-here), step 5).
- GORM runs `AutoMigrate` on startup — no codegen, no migrate target.

## Stack

**Backend:** Go — chi (router), GORM (cross-DB store, `AutoMigrate`), Casbin
(RBAC), pure-Go drivers (glebarez/modernc sqlite / pgx / mysql), coder/websocket.
**Frontend:** Vue 3 + Vite + TypeScript + Pinia + PrimeVue (unstyled) + Tailwind +
xterm.js + noVNC + Monaco.
