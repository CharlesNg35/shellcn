# ShellCN — Platform Manifest (document v2, plugin API v2)

> An open-source **infrastructure access gateway / operations cockpit**: a single
> Go binary (with an embedded Vue frontend) through which users reach their SSH
> servers, SFTP/FTP/SMB/NFS/WebDAV/cloud storage, Docker hosts, Kubernetes
> clusters, Proxmox, databases (SQL & NoSQL), and remote desktops (VNC/RDP) — all
> behind one unified, audited, policy-controlled interface.
>
> ShellCN is a **client/gateway**, not a service provider. It brokers secure,
> observable access to infrastructure; it does not host it.

This is the canonical architecture spec. It records the **design model and the
invariants** — the "why". It is **not** an API reference: concrete types,
signatures, and field lists live in the code, and this document points at those
files rather than duplicating them (duplicated type dumps rot). When a section
names a source file, read that file for the exact shape; read this document for
the contract the shape must honor. The manifest wire/API version accepted by the
core is `APIVersion: 2`, spoken over plugin protocol 2 (§5.7).

**Plugin model in one line:** every protocol is a Go **plugin** — first-party and
compiled in, or third-party and loaded at runtime as an isolated subprocess (§5.7)
— that exposes one **versioned manifest** (declarative data) plus typed **route
handlers** (behavior). The core validates the manifest, owns security / sessions /
routing / audit / rendering, and serves the browser a _projection_ of the
manifest. The frontend renders entirely from that projection — **adding a plugin
requires zero frontend changes.**

---

## 1. Guiding principles

1. **Plugins declare; the core owns.** A plugin ships a typed **manifest**
   (identity, config schema, views, resources, actions, streams, route metadata)
   and route handlers. The core owns rendering, routing, sessions, authn/authz,
   policy, secrets, audit, and transport. Plugins never become mini-applications:
   no UI code, no HTTP plumbing, no auth logic, no storage.
2. **The manifest is the contract.** One **versioned** manifest per plugin,
   validated on registration; the core serves the browser a **rendering
   projection** of it, and the frontend renders from that projection only.
3. **Keep the declarative model small and typed.** The manifest is _data_
   (fields, columns, trees, IDs), never a scripting language. Logic goes in a
   route handler — never in the manifest.
4. **Data, not pixels.** Plugins describe _what_ to show and _what_ can be done.
   The frontend is a universal renderer of ~20 panel types. (Grafana / Terraform
   / kubectl model.)
5. **One connection, many capabilities, many channels.** A single authenticated
   session is multiplexed: SSH yields a terminal, SFTP, and snippets without
   re-authenticating.
6. **Secure and auditable from day one.** AuthN/AuthZ/policy/audit and
   encryption-at-rest are core requirements, designed as interfaces with simple
   first implementations (embedded RBAC, local encrypted vault).
7. **Single self-contained binary.** Pure-Go dependencies only, so the frontend
   and datastore embed cleanly. Even remote desktops stay in-process: VNC streams
   raw RFB and RDP is decoded by a pure-Go client, both bridged to the browser's
   noVNC engine — no external daemon.

---

## 2. Non-goals (v1)

- **No in-process native (`.so`) loading.** The gateway never loads Go `.so`
  plugins into its own address space. First-party plugins are compiled in;
  third-party plugins **are** loaded dynamically at runtime, but as
  **process-isolated gRPC subprocesses** (§5.7) — never in-process. Browser-side
  WebAssembly is allowed only through the generic `PanelWasm` contract: the core
  owns the sandboxed iframe, asset loading, route/stream bridge, auth, CSP,
  validation, and lifecycle.
- **No automatic HA failover / session rebalancing.** Live sessions and agent
  tunnels are memory-resident on the instance that owns them; ShellCN does not
  replicate that state or fail an in-flight session over to another instance.
  Multi-instance deployment **is** supported: a store-backed **live-state lease**
  pins each connection's live state to its owner and other instances transparently
  reverse-proxy to the lease holder (§8.5). Out of scope is shared/replicated
  session state and automatic failover — if the owner dies, its live sessions are
  re-established on a new owner on next use.
- **No plugin-shipped arbitrary UI / iframe escape hatch.** Plugins cannot ship
  raw HTML/JS/frontend code. They may declare a sandboxed `PanelWasm` when a use
  case genuinely needs an isolated WASM program; bridge access is explicit in the
  manifest and limited to declared routes, streams, and assets.
- **No SPICE.** No production-grade browser client exists. RDP is decoded
  in-process by the pure-Go `grdp` client and bridged to noVNC/RFB (§6.2); the
  core exposes a generic `remote_desktop` panel contract and does not let plugins
  select a browser renderer.

---

## 3. Domain model (glossary)

| Term           | Meaning                                                                                                                                                              |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Connection** | Stored config describing _how to reach_ one target. Owned by a user, optionally shared. May hold inline encrypted secrets or reference reusable credentials.        |
| **Credential** | A reusable encrypted secret bundle (SSH key/password, DB password, API token) with its own ownership/grants, referenced by many connections without exposing values. |
| **Protocol**   | The plugin id a connection uses (`ssh`, `docker`, `postgres`, …).                                                                                                   |
| **Plugin**     | A stateless singleton that _declares_ a manifest and _connects_. Compiled in, or an out-of-tree subprocess (§5.7).                                                  |
| **Manifest**   | The plugin's single versioned contract: identity, config schema, views, resources, actions, streams, route metadata.                                               |
| **Session**    | A live, authenticated runtime for one connection. Holds all per-connection state.                                                                                   |
| **Channel**    | One stream inside a session: terminal, log tail, VNC framebuffer, metrics feed, streaming query. Tracked by the core for lifecycle/audit.                           |
| **Capability** | Declarative tag of what a connection/resource supports (`terminal`, `filesystem`…). Feature detection / panel selection only — **never** behavior dispatch.         |
| **Resource**   | A managed object exposed by a connection (container, pod, VM, table), identified by a stable `ResourceIdentity`.                                                     |
| **Action**     | A named operation on a connection/resource. A UI affordance pointing at a **route**; risk/permission live on the route.                                             |
| **Stream**     | A long-lived channel a panel binds to (terminal, logs, desktop, metrics). Points at a WS **route**.                                                                 |
| **Route**      | A typed server endpoint with metadata (id, method, permission, risk, audit, input schema). The **only** behavior mechanism.                                         |
| **Panel**      | A core frontend component that renders a capability (Terminal, Table, Metrics…).                                                                                    |
| **Transport**  | How a session reaches its target: `direct` (ShellCN dials out) or `agent` (an agent inside the target dials back). Orthogonal to protocol (§8.2).                   |
| **Agent**      | `shellcn-agent`: a plugin-agnostic reverse-tunnel proxy run inside a private target, exposing a socket/port/API back to the gateway (§8.3).                         |

**Critical distinction** (this killed the "Docker terminal tab" bug):

- **Connection-level** capability → meaningful without selecting a resource (SSH
  terminal, Docker container _list_). Rendered as a connection tab/tree.
- **Resource-level** capability → only meaningful for a specific resource (exec
  into _this_ container, console of _this_ VM). Rendered in that resource's
  **DetailView**.

---

## 4. Architecture: who owns what

| Core platform                                                     | Plugin                                   |
| ----------------------------------------------------------------- | ---------------------------------------- |
| AuthN (OIDC-ready + local), platform sessions                     | Protocol handshake / upstream auth       |
| AuthZ (RBAC + ownership/grants + policy), action-risk enforcement | —                                        |
| Connection + reusable credential storage; secret encryption       | Config **schema** (field shapes only)    |
| Session registry, lifecycle, **channel tracking**                 | Per-connection state in its `Session`    |
| Route mounting, auth-wrapping, validation, audit                  | Route **handlers** (pure business logic) |
| Error normalization, pagination                                   | Returns typed data / errors              |
| Manifest validation + **browser projection**                      | One **versioned manifest**               |
| UI shell, panels, schema/tree/table renderers                     | UI **declarations** (manifest data)      |
| Egress policy / SSRF guard, observability                         | Declares target from validated config    |

A plugin handler **never** sees `http.ResponseWriter`, status codes, headers,
cookies, or auth. It receives a typed `RequestContext` and returns `(any, error)`.

**Plugin storage is core-owned.** A plugin may persist small plugin-owned objects
through `rc.Storage`, supplying only a logical collection + key/value. The core
resolves and persists the plugin ID, authenticated user ID, connection ID, and
timestamps. `Put` always writes the resolved connection-owned row; scope is only a
read/list/delete filter. Empty scope means current-connection; `UserStorage`
reads across that user's rows for the current plugin.

---

## 5. The Plugin contract

**Types:** `sdk/plugin/session.go` (`Plugin`, `Session`, `ConnectConfig`,
`NetTransport`). A `Plugin` is a **stateless singleton**: it `Manifest()`s
(declarative data), exposes typed `Routes()` (handlers), and `Connect()`s
(returns a `Session` holding _all_ per-connection state). It holds no
per-connection state on itself — one instance serves every connection.

Invariants:

- **Routes are the one behavior mechanism.** No `HandleAction`, no plugin-owned
  HTTP. Every effect is a route handler wrapped by the core.
- **`Connect` receives a `ConnectConfig`** built by the core: decrypted config,
  resolved credentials, and a `NetTransport` wired for the connection's mode. The
  plugin uses the layer its client needs and **never branches on direct-vs-agent**
  (§8.2).
- **`NetTransport` exposes two layers** because "use the dialer for everything" is
  wrong: `DialContext` (L4 — socket/TCP protocols: SSH, Docker, Postgres, …) and
  `HTTP()` (L7 — fat clients like client-go that need base URL + RoundTripper +
  auth; in agent mode the agent's L7 reverse-proxy injects credentials).

### 5.1 Manifest — server-side source of truth

**Type:** `sdk/plugin/manifest.go` (`Manifest`, `Icon`, `Category`, `Layout`,
`AgentProfile`). The manifest declares identity, config `Schema`, capabilities,
credential kinds, supported transports (+ `AgentProfile` iff agent is supported),
layout + tabs/tree, resources, actions, header actions, scope filters, and
streams.

- **Categories** are core-owned display metadata (grouping in pickers), not
  behavior dispatch. Keys are an open builtin vocabulary (`shell`, `files`,
  `containers`, `databases`, `orchestration`, …); the browser gets the resolved
  `{key,label,icon,order}`.
- **Route _metadata_ lives in `Routes()` (§5.3), never in the manifest.** Actions
  and Streams only **reference** a `RouteID` + UI affordances + optional params.
  Permission and risk are single-sourced on the route.
- **Icons are structured** (`Icon{Type,Value}`): Lucide glyph (any name, resolved
  at runtime, casing/separator-insensitive), URL, base64 data URI, emoji, or raw
  SVG. The same type is used everywhere. URL/base64 are sanitized + size-bounded;
  inline SVG is DOMPurify-sanitized (scripts/handlers stripped) before DOM
  injection; unknown/empty falls back to a placeholder glyph.

### 5.2 Browser projection (rendering contract)

**Code:** `sdk/plugin/projection.go`, served via `GET /api/plugins` and
`GET /api/plugins/{name}`. The browser must **render** but never **execute**. The
projection **includes** identity, category, config schema, layout, tabs/tree,
resource columns + actions (with `risk` + `requiresConfirm`), stream kinds, panel
configs, the shared panel-config schema, and route bindings (`RouteID` + params
only). It **excludes** handler funcs, raw mount paths, permission keys,
audit-event names, and any server-only route internals. The opaque `RouteID` is
the only handle the browser holds; the core resolves it to a URL (§7.1).

### 5.3 Routes — typed, with metadata

**Type:** `sdk/plugin/route.go` (`Route`, `RiskLevel`, `Method`, `Handler`,
`StreamHandler`). A route carries an id (the UI/audit/policy handle), method,
plugin-relative path template, permission key, risk, audit event, optional input
`Schema`, timeout, and a handler (`Handle` for HTTP, `Stream` for `WS`).

Risk tiers: `safe` (read), `write` (create/update), `destructive` (delete/
truncate/restore), `privileged` (shell/exec/raw socket).

**The core wraps every route:** authn → authz (permission + risk) → session
resolution → input validation → audit → handler → error normalization. Dispatch
lives in `internal/server/dispatch.go`; the same `resolveRoute` path serves both
HTTP dispatch and AI/tool invocation, so nothing bypasses authz/audit.

### 5.4 RequestContext — typed access

**Type:** `sdk/plugin/context.go` (`RequestContext`, `PageRequest`, `Page`).
Handlers bind the body into a typed struct with `rc.Bind(&dst)` (validated),
read path params with `rc.Param`, the query with `rc.Query`, and pagination with
`rc.Page`. This exists to kill a real bug: `params["replicas"].(int)` **panics**
because JSON numbers decode to `float64`. Typed binding, no assertions. The core
guarantees the concrete `Session` type per protocol, so
`rc.Session.(*fooSession)` is safe.

A handler that performs several kinds of operation in one request (an LDIF
import that adds, renames, deletes and sets passwords) checks each extra
permission with `rc.Require(permission, risk)`. The core attaches the same
connection policy it applied to the route, at no less than the route's own
risk: a lower risk passed to `Require` is raised to the route's. Without that
policy attached,
`Require` refuses (it fails closed). Such a handler validates the whole request
first and changes nothing when any part is invalid or not permitted.

### 5.5 Actions & Streams — UI affordances over routes

**Types:** `sdk/plugin/ui.go` (`Action`, `ActionSuccess`, `ActionEffect`,
`Stream`, `StreamKind`, `ScopeFilter`). An `Action` references a `RouteID` (which
holds method/permission/risk/audit/input) plus UI affordances: label/icon,
optional params, confirm text, `OnSuccess`, an `Open` target (`view`/`dock`/
`dialog`/`url`), an optional hosted `Panel`+`Config`, `EnabledWhen`, `IconOnly`,
and `Group`. `risk`/`requiresConfirm`/`onSuccess` are projected for UI flow; the
**enforced** permission/risk stay on the route.

Design points the code must honor:

- **`OnSuccess` is a declarative follow-up:** switch tab, `navigate` (e.g. `list`
  so a deleted resource's detail doesn't linger), or typed `Effects` —
  `terminal_input` (write a route's returned text into a visible terminal instead
  of a hidden exec) and `open_panel` (open a dock/dialog panel whose source params
  interpolate the action's JSON result via `${response.x}`, expressing multi-step
  flows — "Debug" adds an ephemeral container then opens an exec into it — with no
  bespoke server glue).
- **`HeaderActions`** pin connection-wide affordances (not bound to a selected
  resource) to the workspace header center; they show once connected and reuse the
  same `Open` targets.
- **Scope filters (`Manifest.Scope`)** are global header selectors whose value is
  injected into **every** request for the connection (the Lens/Headlamp namespace
  picker, generalized). Every control encodes to a single string param under
  `p.<Param>`; multiselect joins with the framework `ScopeSeparator` constant and
  the handler splits with `rc.ParamList`. Changing a selector re-fetches lists and
  re-attaches watches without collapsing the tree or remounting an identified
  detail. Plugin-agnostic: the core treats the value as opaque. A filter's
  sourced options are read under the other scope params, so changing one reloads
  the others' options. `HideWithoutChoice` hides a filter whose options offer
  nothing beyond its `AllLabel` entry and drops a remembered value the complete
  list no longer offers. Kubernetes uses it for the kubeconfig context picker:
  a `context` param selects a lazily built per-context child of the session,
  offered only when the connection enables context switching, and a proxy URL
  for a switched context carries a `/context/{name}/` segment.
- **`EnabledWhen`** reuses the structured `Condition` (§6.1) against the active
  **row fields**; when false the action renders **disabled, not hidden** (a
  stopped container still shows a greyed `Stop`). Absent → always enabled.
- **Grouping & overflow:** same-`Group` actions collapse into one labelled
  dropdown; standalone buttons past a small cap fold into `More ▾`. **Row (bulk)
  bars stay lean** — destructive removal only (delete/drop/truncate/kill);
  lifecycle/edit/single-item actions live on the detail header.
- **Visual hierarchy is the renderer's, not the plugin's:** a bar has at most
  one solid button — a list toolbar's first ungrouped `write` action; detail
  headers, selection bars and the connection header stay outlined. `destructive`
  actions are outlined in danger and trail the bar (first to fold into
  `More ▾`), `privileged` ones outlined in warn; a group made only of
  destructive actions (a "Danger zone") gets a danger trigger. Every action
  needs a `Label`: an `IconOnly` button shows it as a tooltip and accessible
  name. Connection `HeaderActions` are never `IconOnly`; the header folds them.
- **Confirmation scales with risk:** `destructive` and `Critical` actions
  confirm with a danger-styled button. `Critical` actions and `privileged`
  mutations aimed at a target (not panel openers, downloads or text typed into
  a visible terminal) also require typing the target and confirm in danger; a
  privileged action without a target (create a user) confirms in warn.
  `Target` names the row in the dialog title and result toast
  (`"${record.pid} (${record.user})"` → "Terminate session 1234 (alice)"),
  `ConfirmPhrase` is what to type (default: the resource name; a literal such
  as `flush_all` works with no target at all, e.g. on a toolbar), and
  `ConfirmText` may interpolate the same tokens. The tokens, checked by the
  validator, are: `${record.*}` (the row), `${resource.*}` (the object the
  action **targets**: the row's `ref` on a row action, the shown resource on a
  toolbar or detail header), `${panel.*}` (the resource the hosting panel shows,
  the same on its toolbar, rows and detail — how a row action reaches its
  parent), `${input.*}` (a field of the route's `Input` as typed into the
  action's form, so a delete-by-selector asks the user to retype the selector)
  and `${connection.id|name|protocol}`. `${panel.*}` also resolves in action
  params and bodies. Bulk confirmations list the selected targets and type
  their count.
- **The gateway enforces the typed confirmation.** A request to a `Critical`
  route, or one whose input matches `CriticalWhen`, runs only when its
  `X-ShellCN-Confirm` header (percent-encoded, at most 512 bytes) equals the
  phrase the gateway derives from the request itself, for built-in and
  external plugins alike. `Route.ConfirmTarget` names where the phrase comes
  from: a route parameter, a top-level input field, or the connection's name;
  left unset it is the route's last path parameter, and a critical route with
  neither fails validation at plugin load. A parameter or a scalar field
  confirms with its value; a list with one string or number item with that
  item; any other list (several items, or one object) with its item count; a
  missing, empty, boolean or object target, or one made only of invisible
  characters, makes the request unconfirmable (400). A field target is read
  only from its exact key: a body with another key equal to it but for case
  is refused (a struct bind matches keys case-insensitively), and a field
  target needs an input schema that declares it, except `ids` read through
  `PreviewIDs`, whose body may then hold no other key. The phrases are compared after removing control and format
  characters (a zero-width space), NFC normalization and trimming, case
  kept. Otherwise the wrapper answers `428 Precondition Required` before the
  handler runs, with a `confirmation` prompt: the expected phrase, the action's
  label, the targets (at most 20), the count, and the request's route
  parameters as context (path parameters first), which the dialog shows above
  the phrase so a person sees the whole target, such as the schema of a table. The header is the caller's
  text, not a proof a person typed it, but it binds the confirmation to what
  runs: a request aimed at another target asks for another phrase. Only after
  a match is the gateway's phrase audited as `confirmed`, a key no plugin can
  write. The renderer never computes a critical phrase: it sends the call, and
  on a 428 its dialog shows what the gateway says will run and asks for the
  gateway's phrase. A bulk run asks for the count of held targets and resends
  each with its own phrase; the binding of each target to its own phrase is
  then the client's, while the gateway still checks every request. Every other route call (form submits, editor
  saves, uploads) goes through the same request helpers, whose app-wide dialog
  does the same, so a route that turns critical never strands a caller. The
  AI tools derive the same phrase; the chat approval of a critical call carries
  what the user typed, and the call runs only when it matches, never from
  model output. A download is fetched by navigation and
  cannot carry it: validation rejects a critical `routes.download`, and the
  gateway mints no download ticket for a critical route. Make the critical
  step an action that prepares the file instead.
- **Streams confirm in-band.** A WebSocket route cannot be `Critical` (a
  stream carries no per-operation header). A critical operation inside a
  stream (a destructive console command, a typed confirm in a terminal) holds
  the operation and asks over the stream itself, as `QueryStream` does with
  `QueryPolicy` and its `requiresConfirmation` frame, and audits the answer.
- **Criticality can depend on the request.** `Route.CriticalWhen` is a
  `Condition` over the route's `Input` values: the request is critical only when
  it matches (delete-all or delete-by-filter, not delete-by-ids; a real run, not
  a dry run), so one route serves both without a split. Only destructive routes
  may declare it, never together with `Critical`, and only over declared input
  fields. It is judged on the values the handler reads (`Schema.RequestValues`:
  the request, where a null, or `""` for a field with a default, counts as
  absent; then the defaults of fields the form shows; then an absent toggle as
  `false`), so omitting or nulling a field cannot skip the gate. The renderer re-evaluates it as the
  user fills the form; the AI tools send the same defaulted body and ask even
  under auto-approve when it matches. `${input.*}` may not name a secret field. A
  privileged bulk action that gets the typed confirmation (`plugin.NeedsTypedConfirm`,
  shared with the renderer through `sdk/plugin/testdata/typed_confirm_cases.json`)
  must declare both `Target` and `ConfirmPhrase`.
  A bulk action declares its `Noun` (`{One: "session", Other: "sessions"}`,
  chosen by `Intl.PluralRules`) and, when its label is not "<verb> <noun>", a
  `Verb`; the dialog then asks the question ("Terminate 3 sessions?", button
  "Terminate 3 sessions") and `ConfirmText` states only the consequence, so one
  text reads for one target and many; a consequence that reads in the plural
  adds `ConfirmTextOne` for a single target. Results report "n of m succeeded"; the
  details dialog, headed by the noun, marks each target with an icon, its error kind (from the HTTP
  status) and the server's sentence.
- **An action may raise its route's risk.** `Action.Risk` above the route's
  risk (a destructive "Drop replica" over a write `exec` route) is the risk
  the projection carries, so the renderer confirms, colours and asks for the
  typed phrase by it. The validator rejects one below the route's. The gateway
  still authorizes, audits and serves the AI tools by the route's risk: the
  action's risk is a confirmation, not a permission.
- **Privileged panel saves are typed.** The projection lists the privileged
  write routes (`privilegedRoutes`); a form panel submit or code editor save
  through one asks the user to type the resource name (else the connection
  name) first, in the same dialog a privileged action uses. A preview (dry run)
  does not ask.
- **Connection header** keeps the title readable: when showing the header
  actions' labels would squeeze the title, they fold to icons (label kept as
  tooltip and accessible name); the title truncates with an ellipsis.
- **`StreamResource`** is a server-push watch of resource state (list deltas or
  object snapshots). Panels opt in with a `Watch *DataSource`; the renderer keeps
  them fresh without polling. Treated like a log stream for keepalive.

### 5.6 ResourceIdentity — stable identity vs display label

**Type:** `sdk/plugin/ui.go` (`ResourceIdentity{Kind,Scope,Namespace,Name,UID}`).
The UI keys/links by `UID` and shows `Name`. `Scope` is one level above
`Namespace` for deep hierarchies (a SQL table: `Scope`=database,
`Namespace`=schema, `Name`=table); it interpolates as `${resource.scope}`
wherever `${resource.namespace}` does.

- **Tab disambiguation is derived from the tree, not hand-stamped.** Two tabs can
  share a name (`users` from DB A vs B), so a tab carries a dim qualifier built
  from the **tree ancestor path** (or the root group's name for flat resources).
  Automatic for any declared tree — no per-plugin qualifier field. Items opened
  outside the tree fall back to `Scope`/`Namespace`.
- **Never stamp a _soft grouping_ onto `Scope`/`Namespace`.** Those are the
  resource's hierarchical **address** (used to fetch it), not a display hint. A
  Docker container's compose project is a label → put it in a column or nest it in
  the **tree**, so the ancestor-path mechanism shows it only when navigated
  through.

### 5.7 External plugins (out-of-tree, dynamically loaded)

The plugin contract is not limited to compiled-in code. Third-party protocols
ship as **out-of-tree, separately compiled Go binaries** built against the SDK
(`sdk/grpcplugin`) and dropped into the configured plugins directory
(`cfg.Plugins.Dir`, e.g. `/data/plugins.d`). They implement the **same**
`Manifest`/`Routes`/`Connect` contract — the projection is byte-identical
in-process vs out — so the core and frontend cannot tell them apart.

- **Loading & supervision** (`internal/extplugin`): each external plugin runs as a
  **process-isolated gRPC subprocess** via `hashicorp/go-plugin`. The `Manager`
  loads on discovery, **crash-respawns**, hot-swaps (`Update`: start new
  subprocess, validate manifest, atomically swap the registry entry, drain old
  sessions, then stop the old — no gateway restart), and `Uninstall`s. External
  and compiled-in plugins register into the one `internal/pluginregistry.Registry`,
  so router/projection/dispatch treat them identically.
- **The security boundary holds across the process split.** A subprocess gets
  **no ambient authority** — it cannot dial the network, touch the DB, or write
  audit on its own. Every privileged effect is a **gRPC callback into the core**
  (`hostServer`): `DialTarget` goes through the core egress/SSRF guard (§9.4) and
  the connection's transport; L7 is wired the same way; `Storage` is core-scoped
  exactly like `rc.Storage`; `Audit` flows into the core audit log.
- **Optional capabilities cross the boundary.** The manifest response declares
  which optional interfaces the subprocess implements (`ConfigChecker`,
  `ConfigProber`), and the host adapter exposes exactly those, so the registry,
  the connection service and the probe endpoint detect them as for a built-in
  plugin; a field probe declared without a prober is refused at registration in
  both cases. A probe reaches its target through a short-lived `Host` service
  backed by the core transport, like a session. Checks and probes are bounded
  at 30 s. Every brokered conn (a dialled target, a stream, a channel) is
  served for exactly one pipe: its server stops when the pipe ends, when the
  Host service it was dialled through stops, or after 30 s if never opened. Session capabilities (the HTTP
  proxy) and channel capabilities (resize, desktop init) are re-exposed the same
  way.
- **Typed errors cross the boundary, mapped in one place**
  (`sdk/grpcplugin/errors.go`). Each class (`canceled`, `deadline_exceeded`,
  `invalid_input`, `not_found`, `unauthorized`, `forbidden`, `already_exists`,
  `conflict`, `unavailable`, `agent_unavailable`, `not_supported`, `too_large`)
  has a gRPC code and travels as its kind in a `pluginv1.ErrorDetail`, with the
  per-field errors of a `ValidationError` and the challenge of an
  `UntrustedError`. A refining class (`agent_unavailable` refines
  `unavailable`) shares its parent's code; the kind carries the refinement. The receiving side
  rebuilds the same typed error with the sender's message unchanged, so the HTTP
  status, the safe message, form field errors and trust-on-first-use behave
  exactly as for a built-in plugin; only an unclassified fault is a hidden 500.
  Both directions (plugin→core and core→plugin callbacks) use the same map.
- **Plugin version.** `Manifest.Version` is the plugin's own version. The
  outcome of a user's last session on a connection (the health dot, and Home's
  "needs attention") is stamped with the plugin's `name@Version`. Under another
  version a recorded "ok" is not shown, since the new version may refuse a
  config the old one accepted; a recorded error still shows, as the
  conservative outcome the next session replaces. A plugin bumps `Version`
  whenever a config it used to accept may now be refused. An edit that changes
  how the connection is reached (`ReachChanged`: transport, config, a secret or
  the recording policy) clears every user's recorded health; a rename or
  environment change does not. An outcome from a session
  opened before that edit is not recorded.
- **Protocol versioning.** `grpcplugin.ProtocolVersion` (2 since SDK v0.2.0) is
  bumped on any breaking change to the proto, the manifest JSON or the manifest
  rules the core enforces. The host still completes the handshake of an older
  protocol only to read the plugin's name, then refuses it with an actionable
  message naming the plugin, its SDK version (read from the binary's Go build
  info) and protocol, and the required protocol and SDK. The refusal is logged
  per binary and listed on the admin Protocols page. Because only current
  plugins load, logs streams are always guarded where the handler runs.
- **Boundary test.** `internal/server/extplugin_boundary_test.go` builds a real
  subprocess plugin and drives probes, trust, typed and validation errors,
  conditional typed confirmation, and the logs and terminal streams through the
  gateway's HTTP and WebSocket API, so the boundary cannot regress silently.
- **Marketplace** (`internal/pluginmarket`): index sources
  (`cfg.Plugins.Market.Indexes`) are resolved for discovery/install, feeding the
  `Manager` lifecycle.
- **Still-enforced non-goals (§2):** never in-process (no `.so`); manifest + route
  handlers only — no arbitrary UI, HTTP, auth, or storage.

---

## 6. Schema & declarative UI

### 6.1 Fields, secrets, and structured conditions

**Types:** `sdk/plugin/schema.go` (`Schema`, `Group`, `Field`, `FieldType`,
`Condition`, `Rule`, `Operator`, `Validator`, `CredentialKind`,
`CredentialKindInfo`, `CredentialSelector`).

- **Structured conditions, not a string DSL.** The rejected `ShowWhen:
  "auth == private_key"` mini-language forced a parser/evaluator on the frontend (a
  security + complexity hazard). `Condition` composes `AllOf`/`AnyOf`/`All`/`Any`/
  `Not` boolean logic over `Rule{Field,Op,Value}`. `Field` resolves a **dotted
  path** (`can.delete` → `record.can.delete`, exact flat key wins first). **One
  shared evaluator** runs identically in Go (server-side `VisibleWhen`) and the
  browser. Convention: absent predicate **fails open** for `EnabledWhen`, so an
  action the user might be able to perform is never hidden.
- **Collapsed groups.** A `Group` with `Collapsed` renders folded under its
  name (a toggleable fieldset) for optional settings most connections leave
  alone, such as timeouts and limits under "Advanced". Its fields stay in the
  form and are submitted as usual; a validation error inside opens it.
- **Hidden means absent for the handler.** The request's own values decide what
  `VisibleWhen` hides, so the route gate type- and key-checks a hidden field's
  value and then strips it: a handler only ever reads fields the form would
  show. Choice fields take single values only (text, number, boolean); options
  from an `OptionsSource` are checked for membership by the handler with
  `CheckChoice`.
- **Field types map to PrimeVue controls** by the renderer (the numeric widget —
  plain/stepper/slider — is the plugin's choice; `min`/`max` come from validators,
  enforced server-side too). Adding a field type is a renderer concern only.
- **`json` / `object` / `array` fields** replace hand-typed JSON blobs. `json`
  renders the CodeMirror editor and binds back as a parsed object/array (parse
  failure blocks submit). `object` is a nested sub-form; `array` is a repeatable,
  keyboard-accessible row list (`MinItems`/`MaxItems`, `+ Add`) whose element is
  another `Field` — so "Create table columns" is a form-builder, not a blob. The
  submitted body is the nested value, so `any`-binding handlers are unchanged.
  An array of objects may set `Layout: FieldLayoutTable` ("table"): each item
  is one row with its fields as columns (header labels for sight, a hidden
  label per control for assistive tech, errors under the cell), the way a
  database tool edits columns. Validation rejects it unless every item field
  is single-line (text-like, number, select, toggle, autocomplete, duration),
  and rejects a layout on any field that is not an array.
  The default add label is sentence case ("Add column"). Rows reorder, since
  order can matter (columns in CREATE TABLE): each row's actions move it up or
  down and Alt+↑/↓ moves the focused row. Focus stays with the moved row, its
  nested state moves with it, and a polite live region announces the new
  position, naming the row by its first filled text field ("created_at moved
  to position 2 of 3") or else its number; at either end it says the row is
  already first or last.
  In a table each control's accessible name adds its row ("Nullable, column
  2"), since the visible label is the shared header. Placeholders are hints:
  in dark theme they sit a step below muted text so an empty field never
  reads as filled.
- **Route-sourced choices:** a `select`/`radio`/`multiselect` may set
  `OptionsSource` (a route) instead of static `Options`; params interpolate from
  the form context (`${resource.*}`, `${record.*}`). Keeps "name an existing
  thing" fields pickers, not free text.
- **Reserved `$…` fields** read ambient form context supplied by the core
  (`$transport`, `$protocol`), so one schema can hide direct-only fields under an
  agent tunnel without storing transport in plugin config.
- **`Secret: true` is the single source of truth** for: encrypt-at-rest (§9.3),
  redact in logs/audit, never serialize back to the client (UI shows "set / not
  set"). `credential_ref` fields carry only a credential ID (never secret
  material); the service layer resolves and attaches decrypted values to
  `ConnectConfig.Credentials` immediately before `Connect`, read via
  `CredentialValueFor(field,key)`. Each selector declares exactly one kind;
  protocols with alternative auth types use separate fields.

**Roles & sharing** (`models.Role`; frontend mirrors `constants/roles.ts` — never
hardcode strings):

- **viewer** consumes shared resources, creates nothing (create routes gated by
  `canCreate` server-side); **operator** has full self-service over its own
  connections/credentials/recordings; **admin** manages **user accounts only**.
- **Admin is a user-management role, not a super-user** — no implicit access to
  other users' connections/credentials/recordings. Resource access is purely
  ownership + grants; the Casbin role/risk policy decides _what risk tier_ a role
  may perform on resources it can already reach.
- **Sharing:** only the **owner** may share; a `manage`-grantee can edit/delete but
  **cannot re-share** (`canShare` vs `canManage`). Admins enumerate users for the
  picker; operators share by exact email (`Users.GetByEmail`). Connection sharing
  does **not** imply credential sharing — a `use`-grantee connects through the
  bound credential without reading it.
- **Accounts are deactivated, never hard-deleted** (`Disabled`, audit trail kept);
  the protected root admin can never be deactivated/demoted.
- **Recordings are private to their creator** — admin included (`RecordingService.
  List` is always actor-scoped).
- Admin surfaces live under **Settings** (users list, per-user Overview/Connections
  metadata/Audit); every user has **My activity** (`GET /audit/me`). Client gates
  (`RoleGate`) are cosmetic; the admin APIs enforce server-side.
- **Audit export:** both audit views export every row matching their filters as
  CSV, JSON or NDJSON (`GET /audit/me/export`, `GET /admin/users/{id}/audit/export`,
  `format` plus the list's filters) through the one streamed exporter
  (`internal/export`). The window ends when the export starts, so rows written
  meanwhile cannot shift its pages; pages are ordered by time, then id. Columns
  are fixed; only the admin export carries the internal error text. An export
  takes one of the user's export slots (shared with connection exports) and is
  audited as `audit.export` (subject, format, rows, outcome; risk `privileged`
  when an admin exports another user).

Credential-kind metadata comes from the core `GET /api/credential-kinds` catalog;
core owns broad shapes, plugins declare protocol-specific kinds via
`Manifest.CredentialKinds` and the registry derives `CompatibleProtocols` from the
selectors that use them (registration rejects unused or duplicate kinds).

### 6.2 Layout, tabs, tree, panels — bound to routes by ID

**Types:** `sdk/plugin/ui.go` (`Layout`, `Panel`, `PanelType`, `PanelConfig`,
`DataSource`, `Column`, `TableConfig`, `TreeGroup`, `TreeNode`, `TerminalConfig`,
`MetricsConfig`, `RemoteDesktopConfig`, and the specialized
`*Config` structs). `PanelConfig` is a **sealed interface**, so a panel's `Config`
accepts only a real config struct (assigned directly — no `.Map()` ceremony); its
JSON is the wire object the renderer reads. The shared panel-config schema is
projected from these SDK definitions (`sdk/plugin/panel_schema.go`) and consumed by
registration, plugin starter tests, marketplace ingestion, and the frontend
runtime guard, so Go and TypeScript cannot drift.

**Layouts:** `tabs` (flat top tab bar), `sidebar_tree` (hierarchical, keeps
multiple open views as a closable tab strip), `dashboard` (grid of all panels at
once), `single` (one full-bleed panel). A plugin declares a default; the user may
override per connection (stored in preferences).

**Panel types** (each is one core component; the renderer branches on none of the
plugin's identity): `terminal`, `file_browser`, `table`,
`metrics`, `log_stream`, `code_editor`, `diff`, `document`, `query_editor`,
`remote_desktop`, `form`, `enroll`, `object_detail`, `timeline`, `task_progress`,
`split`, `canvas`, `wasm`, `graph`, `trace`, `kv`, `http_client`, `dashboard`.
Adding a panel type (or a file-preview viewer, §6.4) is a one-time core addition,
like a new `PanelType` — it scales across all plugins without touching them.

**Terminal workspace:** every `terminal` panel is a workspace — terminal tabs, each
a split grid of panes, every pane its own stream on the same route and session
(`<channel>:<paneId>`). `TerminalConfig.MaxPanes` caps live shells per connection
(0 = 16, 1 = a single shell); mandatory terminal recording pins it to one pane.
`TerminalConfig.Snippets{ListRouteID, RunRouteID}` feeds the in-terminal snippet
palette: the list route returns rows with `id`, `name`, `body`; the optional run
route is called with `{id}` and its `command` is typed into the active pane. A
plugin whose upstream caps sessions per connection (e.g. OpenSSH `MaxSessions`)
opens extra connections inside its own session to honour the cap.

**Data binding & interpolation** (the load-bearing invariant):

- A panel binds via `DataSource{RouteID, Params}` — never a raw URL. Params
  interpolate `${resource.*}` (the navigable `ResourceIdentity`, present only when
  a row/tree/detail is a real resource) and `${record.*}` (the current data
  row/object; nested paths valid).
- **Single-token rule:** a param whose value is exactly one `${…}` token is
  **omitted** if it resolves to nothing (the handler applies its default); a token
  _embedded_ in a larger string must resolve or it errors loudly. The resolver
  special-cases no field name — only the token structure.
- **Renderer context invariant:** every panel host receives the same tuple
  (`connectionId`, `source`, `config`, optional `resource`, optional `record`,
  actions). Any container that mounts child panels (details, dashboards, splits,
  dock/dialog, tree workspaces) **must pass `resource`/`record` through unchanged**
  unless deliberately creating a new context. Dropping either silently omits
  single-token params.
- **URL sync:** the active location syncs to `/c/:id?v=…&vc=:connectionID` so
  Back/Forward walk visited resources and a pasted link restores the view;
  navigation is query-only so the workspace never remounts and live streams
  survive.

**Table grid** (`TableConfig`) is fully generic — no notion of databases, keys, or
links beyond a few reserved row fields a route may attach:

- `ref` — a **navigable** `ResourceIdentity` (rows with it open a DetailView);
  present only when there's a real destination.
- `_id` — a **stable opaque** row identity for keying/diff/refresh/selection;
  behavior-free (never implies navigable). Flat rows use it so they needn't fake a
  `ref`.
- `_key` — an opaque key map for inline update/delete (absent → read-only).
- `_links` — column key → `ResourceIdentity`, turning cells into links to related
  resources (the renderer doesn't know _why_ they relate).

`HiddenColumns` drops fields; the renderer hard-codes no field names beyond its
reserved keys. Editing is **opt-in and explicit**: `TableConfig.Editable` + a
per-column `Editor` (and matching Insert/Update/Delete routes); `StagedEdits`
buffers a batch and replays it through the same per-row routes; `Exportable` gives
client-side CSV/JSON of loaded rows. **Row-click is automatic** (a row whose `ref`
is a navigable kind opens it; otherwise a selectable table selects it); `RowClick`
only overrides. SQL plugins build mutations through `plugins/shared/sqldb`
(parameterized, identifier-validated, single-row-affected) — invisible to the
renderer.

**Tree** (`TreeGroup`/`TreeNode`): a node is **expandable** when it declares a
children `Source`; omit it for a **leaf** destination (`ResourceKind` → that kind's
list, `Ref` → a specific detail). A pure **container** (source that only yields
child nodes) just expands, never opening an empty tab. A leaf `TreeNode` carries
`Data` (its row fields) so a detail opened from the tree gets the **same record** a
table row would — header badge and `EnabledWhen` behave identically. Expand-vs-open
is decided purely from which field is set; no per-plugin renderer code.

**Route-reference validation at registration** (`sdk/plugin/validate.go`): every
route/action/source reference is checked. **Route IDs are plugin-owned, not global**
— a plugin named `docker` must prefix routes `docker.`, and a reference resolves
only against that plugin's route set (a plugin cannot call another's route by
spelling its ID). Read panels must source from `GET` routes; streaming panels
(`terminal`, `log_stream`, `metrics`, `query_editor`, `remote_desktop`, watch
sources, …) from `WS` routes; mutation/save sources from write methods. Dashboard/
split children validate recursively. `sdk/pluginux` additionally applies UX rules
(destructive/privileged actions must confirm; stream kind must match panel type;
tables declare column types/empty states; etc.) — errors block release.

**Specialized & sandboxed panels:** `code_editor`/`diff`/`query_editor`/`form`/
`graph`/`trace`/`kv`/`http_client` all stay route-bound with generic payloads (the
frontend never branches on plugin name); see their `*Config` in `sdk/plugin/ui.go`.

*Documents.* A `document` panel shows its payload as a JSON tree with a raw view.
`DocumentConfig.contentField` instead shows one string field of the payload as
read-only text highlighted as `language`, which is how table DDL, view and routine
definitions and LDIF render. Ctrl/Cmd+F searches either view. PostgreSQL rebuilds
table DDL from the catalog (columns with identity/generated/serial, every
constraint, non-constraint indexes, comments); MySQL returns `SHOW CREATE …`.

*Concurrent edits in `code_editor`.* A save route that sets
`CodeEditorConfig.originalKey` gets, next to the edited content, the text the
editor loaded under that body key. The contract between the route and the editor:

- The route compares the loaded text with the current server state, using the same
  rendering the editor shows. If the object changed, the route returns `409`
  (`plugin.ErrConflict`) and writes nothing.
- A conflict shows a banner with Compare (server vs. yours), Reload (it asks before
  discarding edits) and Overwrite. Overwrite sends the save again with
  `force: true`. The route must accept that hard-coded `force` body key and skip the
  check when it is set.
- A loaded text that the route cannot parse is invalid input (`400`), never a reason
  to skip the check.
- Create and template editors (no `source`) leave `originalKey` empty. They save
  last-write-wins.

Kubernetes YAML compares the cleaned manifest, which ignores `status` and
`resourceVersion`, so routine status updates are not conflicts. MongoDB compares
canonical Extended JSON, so added fields and numeric type changes count as changes,
and it replaces only while the whole document still equals the loaded one.

*Query editor sessions.* Each `query_editor` tab pins one database connection,
used and closed only by the tab's own stream, since database connections are not
safe for concurrent use. `Session.Close` cancels the running request and ends every
editor stream, and each stream then closes its connection. A closed session refuses
new connections. This covers disconnect, a config or credential change, and a
read-only toggle. Result and error frames carry `inTransaction` when the tab left a
transaction open; MySQL also counts statements run with autocommit off and XA
transactions, and clears the flag after a deadlock rollback. After `XA PREPARE`
frames also carry `transactionPrepared`: that transaction survives the session, and
the editor says so instead of promising a rollback. The editor then shows
an "Open transaction" tag and registers a close guard (below). It also warns when
its stream drops (the server rolls the transaction back), and its stream is pinned
in the live budget while the transaction is open. In read-only mode, PostgreSQL runs each statement inside its own
`BEGIN READ ONLY … ROLLBACK`, then releases session advisory locks, and rejects
transaction-control statements. The read-only deny-list of side-effect functions
(including functions that run a query given as a string, such as `query_to_xml`) is
best effort: a database role without those privileges is the real guarantee. The
row limit stops a statement on the server only where the server guarantees that it
wrote nothing: PostgreSQL's per-statement read-only transaction and a MySQL session
in read-only mode. Elsewhere the remaining rows are drained and discarded, because a
function or procedure the statement calls may still write. While that drain runs the
stream sends `progress` frames: the rows kept so far and `rowsRead`. The editor shows
those rows with a live "discarding the rest" count, and Cancel stays available. If
the drain is cancelled or times out, the error frame still carries the kept rows and
says the statement did not complete. A malformed request
frame is answered with an error frame. Closing the session closes the client, so a
stream blocked writing to a stalled peer ends promptly. Cancel routes need the
`requestId` of the request to stop.

*MongoDB shell.* The MongoDB console accepts mongosh-style statements
(`db.users.find({ age: { $gt: 30 } }).sort({ age: -1 })`, `aggregate`, the
CRUD and index methods, `db.runCommand`, `show dbs`/`show collections`) as
well as raw Extended JSON command documents. The plugin translates each
statement into the command document it runs. Arguments must be literals
(relaxed JSON plus `ObjectId`, `ISODate`, `NumberLong`, `NumberInt`,
`NumberDecimal`, `UUID`, `Timestamp` and `/regex/`), so nothing is evaluated.
Like mongosh, a plain number is sent as a double; `NumberInt` and `NumberLong`
ask for integer types. Values nest at most 100 levels deep, in shell syntax and
in Extended JSON alike, and an options argument cannot restate what the method
sets itself (`multi`, `limit`, `pipeline`, ...). Read-only mode, confirmation and
audit see the translated command. Read-only mode also refuses server-side
JavaScript (`$where`, `$function`, `$accumulator`, at any depth), in the console,
in the Documents filter and in document reads alike. A `find` without `.limit()` returns 50
documents.

*Query history and saved queries.* The core keeps each user's query-editor
history and saved queries per connection (`/api/connections/{id}/query-history`
and `/saved-queries`), behind the connection's `connection.use` access. Both are
private to their owner: other users, admins included, never list or change them.
Query text can carry secrets, so it is encrypted with the vault above the store,
never logged and never audited; search decrypts and filters in memory, which the
caps keep cheap (500 history entries per user and connection, oldest pruned on
write; 500 saved queries; 256 KiB per query). Re-running the newest query of the
same scope moves it up instead of adding a duplicate. The scope is an opaque key
the editor chooses (for example the route and database) to filter history. The
list is paged in the store (`limit`, `before` cursor), and a search decrypts one
batch at a time until the page is full.

*User preferences.* Small per-user settings that should follow the user across
browsers live on the server: `/api/me/preferences` for the user's own values
(later the choices now kept in `useUserStorage`), and
`/api/connections/{id}/preferences` for values kept on one connection (a
dashboard's layout), behind the connection's `connection.use` access. Both
offer `GET ?prefix=` and `GET`/`PUT`/`DELETE /{key}` with a `{"value": <json>}`
body. Nobody but the owner, admins included, reads or changes them. Values are
stored in plain text, so they hold UI choices only, never secrets or
credentials. The server
enforces the key shape (a lowercase namespace and up to six dot-separated
parts, at most 128 characters), at most 16 KiB of JSON per value, 500 of the
user's own keys and 100 keys per connection, counted apart so values left on a
connection the user can no longer reach never fill their own room. The cap
check and the write are atomic per user. Values are stored canonically (sorted
object keys, numbers in their shortest form), and writing the value already
stored changes nothing, so only a real change or a removal leaves one
`preference.update` or `preference.delete` audit row; the row names the key,
never the value.

*Deleting a connection* deletes everything users kept on it
(`Store.DeleteConnectionData`): grants, placements, plugin storage, AI chats and
their messages, query history, saved queries and preferences. Audit entries, recordings and
revoked agent enrollments stay as the record of what happened. A store test seeds
every model with a `connection_id` column and fails when a new one is neither
deleted nor listed as kept with a reason.

*Query console.* `QueryEditorConfig` adds three generic switches. `runAtCursor`
lets the editor send the whole text plus a UTF-16 `cursor` offset; the server picks
the statement under it with the same lexer that splits scripts, so the client never
parses SQL. A selection is sent as its own text. Every statement result carries its
`range` in the sent text, and error frames carry `statementRange` and, where the
database reports a position (PostgreSQL's error position, MySQL's "at line N"),
`errorRange`; the editor marks both. `explain` enables `explain: "plan" | "analyze"`
requests on the same stream, so audit, read-only mode, confirmation and the pinned
connection all apply: the plugin's `Explainer` rewrites the single statement
(PostgreSQL `EXPLAIN (FORMAT JSON)`, MySQL `EXPLAIN FORMAT=TREE` / `EXPLAIN ANALYZE`)
and parses the answer into a generic plan tree (`plan` on the result frame).
`EXPLAIN ANALYZE` runs the statement, so it is classified like the statement itself
and a write is refused in read-only mode. `controls` are pickers (database, schema)
whose values become stream params; a picker's options source may depend on another
picker through `${control.<param>}`, and changing a value reconnects the stream.
Error text from plugins goes through `plugin.UserMessage`, which strips the sentinel
prefixes (`unavailable:`, `invalid input:`) before it reaches the user. A handler
whose message is a full sentence returns `plugin.Explain(kind, "Session %d has
already ended.", pid)`: the kind sets the status and the user sees only the sentence.

*Close guards.* Every closable host of a connection carries a close scope: a
workbench view, dock item, dock dialog or top-level tab. Any panel inside can call
`useCloseGuard(() => reason)`, where the reason is a message, `true` for plain
unsaved changes, or nothing while closing is harmless. It is the only close guard:
forms, the code and file editors, the KV editor, staged table edits and the query
editor (an open transaction only; unsaved query text does not hold its tab) all
register through it. Every close path consults the guards:
- Closing a tab or dialog asks first ("Close this tab?"). `useCloseConfirm` resolves
  whether it closed.
- Disconnecting asks first ("Disconnect with unsaved work?") and lists the reasons
  of every host of the connection.
- Signing out asks first ("Sign out with unsaved work?") and lists the reasons
  across all connections.
- Opening a dock dialog over a guarded one asks first.
- An action that navigates from a detail view back to its list asks first.
- The workbench tab cap never closes a guarded view, and a guarded preview tab is
  kept as a regular tab instead of being replaced.
- The live-session LRU never evicts a connection session that holds a guard.

A panel whose stream must also survive live-budget eviction passes `keepLive` to
`useStream`.

`canvas` uses a JSON wire protocol via typed SDK structs (`sdk/plugin/canvas`) with
`ScaleMode` (`resize`/`fit`/`scroll`). Frames draw in order at most once per
animation frame and not while the panel is hidden; commands that answer the
plugin (`measureText`, `snapshot`, `announce`) never wait. A hidden backlog with
no full clear is dropped past a cap: the browser clears the canvas and sends a
`resize` event. Every `resize` event, even at an unchanged size, asks for a full
repaint. `PanelWasm` declares `WasmConfig` (not
`Source`): read-only route-backed `Assets`, an `Entry`, and a `Bridge` naming
allowed non-WS routes and WS streams; the browser runs it in a sandboxed iframe
with no same-origin privilege, all data access flowing through the bridge the
parent enforces. Keyboard and pointer input always reach the frame;
`WasmCapabilities` adds `audio` (autoplay), `fullscreen`, `gamepad` and
`pointerLock`. `plugin.StaticApp` is a whole plugin for such an app: it serves
the declared asset files and nothing else, and holds no connection. `remote_desktop` exposes an RFB/VNC byte stream (VNC streams raw
RFB; RDP is decoded by `grdp` into a synthetic RFB stream) and the browser
lazy-loads noVNC — no plugin-declared browser engine. `RemoteDesktopConfig.resize`
lets the panel's "Match panel size" mode send RFB `SetDesktopSize`; the shared
`rfb.FramebufferServer` answers it through a `DesktopResizer` sink, and the RDP
plugin, whose library has no display-control channel, reconnects at the new size
once the panel settles (the "reconnect" resize method): at most one logon every
3 s, each audited as a `resize-logon` operation of the desktop route, with the
user's Caps/Num/Scroll Lock state carried over. The RDP "Remote keyboard layout"
setting is sent to the server as the client layout id; on English (US) characters
without a physical key (Type it, IME and phone keyboards) go as US scancodes, on
any other layout as Unicode. RDP also sends a per-connection "Connection speed"
(performance flags: wallpaper, themes, animations, font smoothing) and an
optional start program and folder. `RemoteDesktopConfig.clipboard` enables the
panel's clipboard: the shared `rfb.FramebufferServer` speaks the RFB Extended
Clipboard (UTF-8) with noVNC, falling back to Latin-1 cut text, and the RDP plugin
bridges it to the `cliprdr` channel (text only). Scaling and picture quality are
remembered per connection in the browser. The panel reconnects on
its own, with backoff, after a network drop (1006), a server restart (1001/1012)
or an upstream failure (1011); a normal close (1000) means the remote ended the
session and waits for the user.

### 6.3 Resources, actions, detail views

**Types:** `sdk/plugin/ui.go` (`ResourceType`, `ResourceActions`, `DetailView`,
`HeaderSpec`). One model expresses K8s, Proxmox, Docker, and SQL browsers
identically — the data differs, the renderer does not.

- **One action block, three surfaces** (`ResourceActions`): `Toolbar` (list, no
  row), `Row` (bulk over selected rows — declaring any makes rows selectable, and
  it is destructive-removal only), `Detail` (the open resource's header). No
  overlap. Per-item lifecycle lives in `Detail`.
- `DefaultTab` chooses the initial detail tab (validated against `Tabs`); a
  single-tab detail renders with **no tab bar**.
- `ColumnsSource` covers runtime-only columns (a CRD's printer columns, a SQL
  view): leave `Columns` empty and point at a route returning column defs; the
  renderer fetches them (same nav params) or derives display-only columns from row
  data.
- **Badge color by value:** a `badge` column (and a `HeaderSpec.StatusField`)
  declares `Severities map[string]Severity` mapping cell value → severity; the core
  knows only severity→color, the plugin owns the domain mapping. Apply it
  consistently across list column, embedded tables, and detail header: the
  projection fills a detail header or `object_detail` badge field that declares
  no `Severities` from the resource's list column with the same key. An empty
  badge renders as a plain "—", never an empty pill. `number`/`percent` columns
  set `Precision`.
- **List columns** (`ColumnList`) show a list of names as chips, in a table the
  first three and a "+N" chip naming the rest, in object detail all of them,
  wrapped. Filters, search and copy read the items joined with ", ".
- **Object detail** lays properties out in two columns on wide panes (JSON,
  usage and long values span both), shows `datetime`/`relative_time` fields as
  a relative age with the absolute time on hover (only Go's zero time `0001-01-01T00:00:00Z` reads "—"; the Unix epoch and old dates are real data, and data grids always show dates as stored), and
  links a field to a related resource when the record carries `_links[key]`
  (k8s "Controlled by" and node, a container's image and compose project).
  Every plain value (not empty, a badge, a boolean, a usage bar or a secret)
  has a copy button right after the value. It shows while the row is hovered
  or holds focus, and always on touch screens. The rule is the same for every
  field; `Copy` no longer changes it. A value holding a long unbroken token
  (25+ characters: an image reference, digest or path) spans both columns
  rather than breaking inside the identifier; it wraps only as a last resort
  (`overflow-wrap: anywhere`), never at each punctuation mark.

### 6.4 File browser (generic, reused by every fs plugin)

**Type:** `sdk/plugin/ui.go` (`FileBrowserConfig`, `FileBrowserRoutes`,
`FileUploadConfig`, `FileEntry`). The `file_browser` panel is **one generic
component** reused unchanged by `sftp`, the SSH Files tab, `ftp`/`ftps`, `webdav`,
`smb`, `s3`, … — differences are **manifest-only**, zero per-plugin code.

- **Listing:** `Source` returns `Page[FileEntry]` for the current dir; navigating
  re-fetches with the `pathParam` updated (breadcrumb-driven, dirs before files).
  Client-side name filter, sort by name/size/modified, extension-aware icons,
  keyboard nav, `aria-current` — all in the panel.
- **Preview:** selecting a file picks a viewer by MIME/extension. Text/code is
  fetched inline (size-capped, via the CodeMirror editor); image/pdf/audio/video
  **stream bytes from the download route** (served inline) so large media never
  buffers; archives/unknown/over-cap degrade to a metadata card + download. The
  MIME→viewer map is **core, data-driven, extensible**.
- **Mutations** (upload/download/mkdir/rename/delete/move/copy/chmod/archive) are
  ordinary routes carrying risk/permission/audit; shown only when the manifest
  declares them and `Writable` is set. Path-bearing ops send the path under the
  `p.` prefix; JSON bodies are small + validated; upload is `multipart/form-data`
  (button or drag-drop). Writable UTF-8 files are editable in place with a
  dirty-gated Save.
- **Drag out:** a file row dragged to the desktop is saved as a download only
  in Chromium-based browsers (`DownloadURL`); Firefox and Safari have no such
  drag, so there a row that cannot be moved is not draggable, and Download
  (menu, toolbar or selection bar) is the way to save it.
- **Streaming & Range:** downloads/previews stream with constant memory via a
  `Download` whose handler supplies one byte source — a seekable handle (full
  Range/conditional/HEAD via `http.ServeContent`), an offset opener (single-range
  `206`), or a plain body. Backends opt into Range via optional capabilities; no
  per-plugin serving code. Auth is the session cookie, so a bare media `src`
  loads.
- **Safety:** reads are size-bounded; inline responses send
  `X-Content-Type-Options: nosniff` + `Content-Security-Policy: sandbox`; ranges
  are clamped; path traversal is validated server-side; every read/download is
  audited.
- **Streamed export:** a table's "all rows" export runs on the server
  (`internal/export`), never in the tab. The grid posts its list request
  (route id + query string) with a format (CSV, NDJSON or a JSON array), its
  columns and a row cap to `POST /api/connections/{id}/exports`. The core checks
  that request like the list request it repeats: only `GET`, `safe`-risk,
  non-stream routes that don't reveal secrets. It answers with a single-use link
  that lives 60 s and is bound to the user, the connection and the browser
  session; the request itself (filters included) stays on the server with the
  job, so the link carries only its id. The mint runs on the instance holding
  the connection's session (it opens one if none is held), so the download,
  status and cancel meet the same job. The browser downloads from that link, so the file streams to disk.
  - The core pages through the route itself: it follows the cursor, falls back
    to offsets only for a route that never gives one but gives a total, and
    takes a route that returns everything at once in one call. Pages are paced
    at ten per second.
  - An empty page that still carries a cursor does not end the export (sparse
    SCANs and filtered windows return those); 60 s without a row fails it. A cursor
    seen before, or an offset route that returns the same page again, fails it
    too, so a misbehaving route never yields a silently wrong file.
  - Offset paging reads a moving target: rows written during the export can be
    skipped or repeated. When the source's total moves, the export's status
    says so and the finishing toast warns.
  - Each page is masked through the same path as the list response. Row
    envelope keys are dropped. CSV keeps exact numbers and quotes cells that
    would read as formulas.
  - Exports stop at the row cap (100 000 by default, 1 000 000 at most); one
    is truncated only if a row remains past the cap. A file known to be cut
    before its headers go out (its first page fills the cap and the next page
    still holds rows) is named `…-truncated-…`; a source's total, which can be
    stale, never names it. A cut found later is carried by the outcome, and
    a truncated NDJSON file ends with a
    `{"$export":{"truncated":true,"rows":N}}` line. The outcome reaches a toast
    and the notification history even after the user leaves the view.
  - Authorization runs again when the download starts, then every 50 pages or
    60 s. If access is lost, the response is aborted so the browser marks the
    file failed.
  - A user runs at most two exports per instance (`429`). Each export has a
    status (`GET …/exports/{exportId}`) and can be cancelled
    (`DELETE …/exports/{exportId}`).
  - One `data.export` audit event records the route, format, row count and
    outcome (complete, truncated, aborted or failed).
  - Core lists, such as the audit log, call `export.Serve` with their own pager.
    `export.Walk` is the same walker without the file: file transfers list
    folders through it.
- **Across connections:** in dual-pane mode the right pane can browse any other
  connection's file browser (the manifest's `file_browser` tabs), and a
  selection copies or moves there. The browser never relays the bytes:
  `POST /api/transfers` names both ends (connection, listing route, params),
  the items and a conflict policy (`fail`, `overwrite`, `keep_both`), and the
  core runs the copy as a job (`GET`/`DELETE /api/transfers/{id}` for its
  progress and cancel).
  - Each step is an ordinary route call on its own connection (list,
    download, mkdir, upload, rename, delete) through the same path as
    `InvokeRoute`: authorization, validation, masking, the plugin's own
    permission checks, the upload limit and audit all apply as if the user did
    it by hand. The job re-reads the user on every step and is audited as
    `files.transfer` on both connections.
  - Folders are listed through `export.Walk`, the one server-side list walker:
    an empty page that still carries a cursor never ends a folder, and a
    listing that loops or stalls fails the transfer.
  - Every file is checked as it streams: past the upload limit, or ending at
    another size than its listing or download gave, it fails. A file counts as
    copied only when the target's upload read it to its end; an upload that
    answers ok without reading it all has not made a copy. A move deletes
    originals only once the target lists each copy at the size that was sent
    (one listing per folder); a copy the target lists at another size fails,
    and one it lists without a size keeps its original. A copy kept beside a
    taken name is confirmed against a listing taken right before its upload:
    under the name the upload's `UploadResult` reports, which must be new since
    that listing and listed at the size sent, or, without that answer, as the
    one new name at that size. A name the folder's first listing showed free is
    not listed again; if its upload reports storing the copy under another name
    (another writer took the name meanwhile), nothing proves that name, so the
    move ends as a copy: the original stays and the transfer reports it as kept.
    The same holds when the target cannot be listed. Entry names with `/`, `\`, NUL, `.` or
    `..` are refused.
  - A move deletes each file right after its copy is confirmed, then each
    folder once empty, never recursively: whatever the move did not take (a
    linked folder, which is never copied, a file whose copy could not be
    confirmed, or anything its listing did not show) stays in place, and the
    job ends saying so. A retried move therefore resumes with what is left.
  - Replacing existing files writes each copy under a temporary name and
    renames it over the old file only once whole (always for a move; for a
    copy when the target can rename and delete). Before that, the source
    folder is listed: if the temporary copy shows up there, the target is the
    source's own storage seen through another connection, so the copy is
    removed and the transfer fails without touching the original. A copy
    whose target cannot rename overwrites in place, after the same check with
    an empty probe file; without delete on the target it cannot replace. On
    the same connection, a target that is the source's folder or below an item is
    refused up front.
  - A name clash answers 409 with the clashing names before anything is
    written. Folders are walked to 64 levels and 100 000 entries.
  - A retry sends `resume`: it continues into what the earlier attempt left,
    merging the folders it made and skipping files already there at their
    size, without asking about them. A failure a retry would meet again (too
    large, refused, not supported) is marked `final`, and no retry is offered.
  - With several gateway instances the job runs on the instance holding the
    two sessions (the start is forwarded there; two ends held by different
    instances answer 503). A `transfer:<id>` lease lets status and cancel
    reach it from any instance (while its instance is unreachable status
    answers 503; once the lease lapses the job is unknown), and the limit of two per user is a pair of lease slots shared
    by all instances.

---

## 7. Data & transport protocol

### 7.1 URL scheme — RouteID, not raw paths

The browser holds opaque `RouteID`s + a params map. The core resolves them against
the route's registered path template:

```
HTTP : /api/connections/{connectionID}/x/{routeID}?p.<name>=<value>&…
WS   : wss://host/api/connections/{connectionID}/x/{routeID}?p.<name>=<value>&ticket=…
```

- **Route/path params** travel as query keys under a reserved **`p.`** prefix
  (`/vms/{vmid}/…` → `?p.vmid=101`; handler reads `rc.Param("vmid")`), keeping them
  clear of reserved list keys.
- **List controls** use reserved top-level keys: `cursor`, `limit`, `filter`,
  `sort` (§7.2).
- **Body** (POST/PUT/PATCH) is JSON by default, validated via `rc.Bind`;
  file-accepting routes declare a multipart contract (sent only when a payload
  carries `File` values).
- **Every `{name}` in a path template is mandatory identity** (`{id}`, `{kind}`,
  `{namespace}`) — a request missing it is rejected (400) before the handler.
  Optional/config values (terminal `cols`/`rows`, log `tail`/`follow`) must **not**
  be path params; they ride `p.*` with handler defaults. Baking config into a path
  makes routes brittle. Matched-but-rejected routes (missing param, authz denial)
  are logged server-side so a 4xx is never silent.

This makes plugin paths refactorable, gives audit a stable operation id, and keeps
permission checks keyed to the route — without the frontend ever building a path.

### 7.2 Pagination, filter, sort

**Types:** `sdk/plugin/context.go` (`PageRequest`, `Page[T]`). All list routes
paginate (a 10k-pod cluster must not choke). A plugin honors `Sort` itself — DB
plugins push it into `ORDER BY`; in-memory plugins use `plugin.FilterRows` /
`plugin.SortRows` (`sdk/plugin/filter.go`, `sort.go`; numeric cells compare
numerically) so every `Sortable` column actually sorts (a column may sort by an
underlying field, e.g. "age" by its `createdAt`).

**Cell values** must survive a browser's `JSON.parse`: integers beyond ±2^53 and
decimals travel as exact text (`sqldb.DisplayValue`). A JSON document cell (a
json/jsonb column) travels as `{"$json": "<exact text>"}` (`plugin.JSONText`,
`sdk/plugin/json_text.go`), so its numbers keep every digit and a JSON `null`
stays distinct from a missing value (a `null` cell). The renderer parses it
losslessly (`web/src/lib/jsonCell.ts`), saves an edit as the same marker
holding the typed text (bound to the column as text, never re-encoded), and
exports the text itself. A plugin outside this repo that sends JSON documents
should send this shape. The marker is read only in a column whose source type
(`dataType`) is json/jsonb, and server exports only in the spec's `jsonColumns`,
so an object of the same shape elsewhere (a label map) stays data. The SQL grid
binds the marker only to a json/jsonb column, after checking it is valid JSON;
filters such a column by value as a document; and sorts it by its lowercased
text in code point order, scalars included, the order the query console sorts
the same cells.

### 7.3 Live updates (no blind polling)

**Type:** `sdk/plugin/ui.go` (`ResourceEvent`, `EventType`). A list may declare a
`Watch` WS route emitting `added`/`updated`/`deleted` events; the renderer patches
in place — good for **low-churn** lists. For **high-churn** tables (process/
connection lists where nearly every row changes each tick) a plugin sets
`TableConfig.RefreshIntervalMs`: the renderer re-fetches the current page (same
sort/filter/cursor) on that cadence, bounding work to one page per tick. Neither →
manual refresh. The user can pause auto-refresh or pick another cadence; the
manifest's value is the default.

`TableConfig.Controls` declares filters above the rows (an "Active only" toggle,
a kind select). The control's value is merged into the source params, so the
plugin filters server-side and the page reloads. The user's choice is
remembered per table.

`TableConfig.Tree` shows the rows as a hierarchy (a process tree). The source's
rows are the roots. A row's children are fetched lazily from the same source with
the parent param (default `parent`) set to the row's `IDKey` value, and each
family pages with its own cursor behind a "Load more…" row. A refresh refetches
the expanded families. `HasChildrenKey` names a bool column that tells which rows
can expand. `WhenParam` ties the tree to a control toggle ("Tree view"), so the
flat list stays the default. While the search box or a column filter is active,
the matches are listed flat. In-memory plugins serve all of this with
`plugin.TreeRows` (`sdk/plugin/tree_rows.go`). The grid becomes an ARIA treegrid:
on a row's first cell, Right expands, Left collapses or moves to the parent,
Enter toggles and `*` expands the siblings.

### 7.4 WebSocket authentication

WS upgrades can't carry `Authorization`. Flow (tickets in `internal/auth`):

1. Authenticated client `POST /api/connections/{id}/tickets` with the `routeID` +
   its resolved params → a **short-lived (~30s), single-use, signed ticket** scoped
   to `(connectionID, routeID, params, user)`.
2. Client opens `wss://…/x/{routeID}?p.…&ticket=<t>`.
3. Core validates the ticket on upgrade (params must match), checks **WS origin**,
   binds the user, runs the `StreamHandler`. Same-site cookies also accepted.

Binding params into the ticket means a ticket minted for `exec into pod-A` can't be
replayed against `pod-B`.

An open stream does not keep the access it was opened with. The core
re-authorises it (same check as at open, with the user, connection, grants and
session version as they are now):
- once right after it registers, which closes the gap between the check at open
  and the stream going live;
- at once when its connection is deleted or edited, when the grant its user held
  is revoked (only that grantee's streams, off the request), when an admin
  deactivates or updates its user, or when its user changes their password;
- about every minute (`LiveRecheckInterval`, with ±10% jitter, store reads batched
  per user, connection and grant), which covers changes made on another
  instance or straight in the store.

A stream whose browser session is older than its user's session version (a
password change ends every other session) fails the check, so a stolen cookie
loses its open shells too; the browser that changed the password keeps a new
session and opens new streams.

A stream that fails the check closes with 4403 ("Your access to this connection
has ended."), which viewers treat as final (no Reconnect; the connection shows
as disconnected once the server confirms), and leaves exactly one denied audit
row however many checks reach that verdict. The plugin sessions its user may no
longer use are closed too, by whichever check ends the stream: a stream's
socket is accepted before its plugin session is acquired, so a revoke's own
session scan can miss a session still being opened, and the stream's first
check closes it instead. For the same reason, a stream still opening when a
save both changes how its connection is reached and takes its user's access
away is checked before it would close with the retryable "settings changed"
status, and closes with 4403 instead. Signing out ends the streams that browser session
opened; the same user's other devices keep theirs. The check itself treats a
signed-out browser session as ended, so a stream that registers just after the
sign-out still ends at its first check.

A connection resolves its reusable credentials through its owner, so unsharing
a credential from a user ends the use of every connection that user owns and
that signs in with it: its streams close with 4403 for every user of the
connection (one denied audit row each), and its upstream sessions, which
signed in with that credential, close. Each stream records the credentials its
connection signed in with when it opened, and the access check (right after a
stream registers, and in the periodic sweep) asks whether the connection's
owner may still use each of them, cached per owner and credential. So a revoke
that lands mid-dial, or on another instance, still ends the stream. A plugin
session signed in with a reusable credential serves every route without
signing in again, so the sweep checks those sessions too, with or without a
stream open (it runs while any is open), and closes one whose connection's
owner lost a credential; like a stream, it survives up to 5 failed lookups. The revoke
itself is the fast path: it rechecks the streams that recorded the credential,
failing closed, and the plugin sessions of the connections that reference it,
or every session when those connections cannot be listed.

When the store cannot answer, the two kinds of check differ on purpose. The
periodic check fails open, so a database failover does not cut every terminal,
but ends the stream after 5 failed checks in a row. A check an admin action
triggered fails closed: that action has just changed who may use what.

Each recheck has a deadline (`LiveRecheckTimeout`, 10 s per sweep or triggered
check; a third of it per store read), and a read that runs out counts as a
failed read, so one stuck read cannot stall the checks of other users' streams.

Every stream caps a single incoming message at `server.stream_message_limit`
(default 4 MiB). A larger message closes the stream with status 1009 (message
too big) before a plugin sees it. The limit is per message, not per stream:
the terminal sends a large paste in pieces of at most 256 Ki characters.
Agent tunnels cap a message the same way at `server.tunnel_message_limit`
(default 1 MiB, never below the 256 KiB yamux frame the tunnel sends); the
agent applies the default to what the gateway sends. A tunnel closed for an
oversized message ends with `ErrTunnelMessageTooBig`, so its disconnect is audited
as an error.

### 7.5 Stream failures carry a meaningful reason

A failed WS **upgrade** exposes no readable body, so the core **accepts the socket
first, then opens the upstream**; a dial/auth/stream failure is delivered as the
**WebSocket close reason** (trimmed to the ~123-byte frame limit), never swallowed.
This is generic across every plugin, so plugins **must** return descriptive,
user-meaningful errors (`dial ssh target: connection refused`) wrapping a sentinel
(`sdk/plugin/errors.go`) for status mapping. The browser surfaces the reason in the
stream/health UI, so "disconnected" is never reasonless.

---

## 8. Session, Channel & connectivity model

### 8.1 Session & Channel

**Code:** `internal/session`, `sdk/plugin/session.go` (`Session`, `Channel`,
`ClientStream`). Invariants:

- **Registry keyed by `(connectionID, actorScope)`**, where `actorScope` is the
  acting user's id — a shared connection does **not** share a live upstream between
  users. The registry is **per-instance**; cross-instance affinity is the
  live-state lease (§8.5). No shared/replicated session store.
- **Every request carries the acting `User` and is independently authorized and
  audited.** Authorization is never inherited from whoever opened the session.
- **Lifecycle:** lazy `Connect` on first use → browser keepalive touches the
  session while connected → idle timeout only when no channels are open → max
  sessions/channels per user → explicit disconnect → periodic `HealthCheck` →
  graceful `Close` on shutdown. A WS close is channel state, not connection health.
- **Failure status:** failed connects/health-checks close the upstream but retain a
  short-lived `error` status (reason + last check) for the UI; explicit disconnect
  clears it.
- **The core pins the session for every accepted WS stream** even if the plugin
  opens no tracked upstream `Channel`, so watch/log/desktop streams aren't reclaimed
  as idle. `Handle.OpenChannel` wraps plugin channels to enforce limits and
  preserve optional capabilities (`ResizableChannel`, `ServerInitChannel`) that
  terminal/desktop handlers discover by type assertion.
- **Text stream framing:** terminal, log, query and other text streams ride
  WebSocket text frames, which browsers reject (and close the socket on) when a
  frame is not valid UTF-8. The core writer holds back a rune split across upstream
  reads until the next write and replaces genuinely invalid bytes with U+FFFD, so
  plugins can copy raw PTY/pipe bytes. Binary protocols (RFB) negotiate the
  `binary` subprotocol instead.
- **Terminal wire protocol:** browser→server frames are keystrokes, except a frame
  that starts with `0x00` and carries JSON control: `resize` (`cols`, `rows`,
  `theme`; clamped to 1..1000), `pause` and `resume`. The panel sends `pause` when
  xterm has more than ~512 KiB of unparsed output and `resume` once it drains, and
  `plugin.ServeTerminal`/`plugin.TerminalBridge` stop reading the upstream while
  paused, so a flood back-pressures the PTY instead of the browser heap. Control
  frames are applied the moment they are read; keystrokes go to the upstream
  through a separate writer with a bounded queue, and resizes run on their own
  goroutine with only the latest size kept. An upstream that echoes input
  therefore cannot block a `resume` behind a keystroke. When the queue holds 4 MiB
  the bridge stops reading the socket, so a large paste is back-pressured to the
  upstream's pace; it first lifts any pause ("input wins"), because an echoing
  upstream could not drain the queue while its output is held.
  `ServeTerminal` is the one way to serve a terminal from a `Channel` (the old
  input-only helper, which left output ungated, is gone); `NewTerminalBridge`
  covers an upstream that is not a `Channel`. When input ends first,
  `ServeTerminal` half-closes the upstream (`CloseWrite`) and drains its output
  for a short grace period so a last reply is not lost.
  The panel never pauses before its terminal is attached, and a stream that ends
  mid-rune is flushed as U+FFFD.
- **Logs line format:** a logs stream carries newline-terminated lines of
  `[source] <RFC 3339 time> text`, both prefixes optional; the viewer shows the
  source and time in their own columns. `plugin.WriteLogLine` writes one line in
  that format and escapes line breaks inside the text. Notices about the stream
  itself go through `plugin.WriteLogNotice`; the core guard drops a notice mark
  any source line tries to forge.
- **Logs windows and resume:** with `LogStreamConfig{Since, Tail}` the viewer
  sends `since` (a duration, or after a reconnect the RFC 3339 time of the last
  line it shows, which the source must include) and `tail`; it drops the lines
  it already has. `plugin.ParseLogWindow` reads both. A source with no follow
  mode is served by `plugin.FollowLogs`, which polls from the newest time sent
  and never repeats a line already written at that time. A change feed with its
  own position (a sequence, a revision) sends it with `plugin.WriteLogCursor`; the
  viewer keeps the newest, never shows it, and sends it back as `cursor` on a
  resume (`LogWindow.Cursor`). `plugin.FollowLogsFrom` polls such a feed. The core
  guard keeps a source from forging a cursor line as it does a notice.
- **Partial metrics samples.** A metrics sampler that read only some of its
  sources returns what it has with `plugin.PartialSample(cause)`; the frame is
  sent with `metricsPartial: true` and the cause as `message`, and the panel
  charts it with a note naming what is missing. A sample with no values stays
  `metricsAvailable: false`.
- **Concurrency:** plugin structs are stateless singletons; all mutable
  per-connection state lives in the `Session`, and lazily-opened sub-clients (SFTP
  over an existing SSH client) are mutex-guarded.

### 8.2 Transport: direct vs agent (reverse connectivity)

**Type:** `sdk/plugin/session.go` (`Transport`). A target may be unreachable _from_
ShellCN (private/NAT/firewall), so connectivity is orthogonal to protocol: a
connection declares `direct` (core dials from config) or `agent` (an agent inside
the target dials back). The core wires the `NetTransport` at the layer the protocol
needs (§5); plugins share session logic across transports and **never branch on
mode**. Security-sensitive protocols may be agent-only so a shared gateway never
dials its own local Docker/Podman socket on an arbitrary user's behalf.

- **L4** (SSH, Docker, Postgres, …): `cfg.Net.DialContext`.
- **L7** (Kubernetes client-go, private REST APIs): `cfg.Net.HTTP()` — a bare
  dialer isn't enough for fat clients; in agent mode the agent runs an L7
  reverse-proxy that injects the target's credentials.

### 8.3 The agent

**Code:** `cmd/agent`, `internal/transport`. `shellcn-agent` is a single small
static Go binary (also `ghcr.io/charlesng35/shellcn-agent`). It is
**plugin-agnostic**: it proxies one declared target — an L4 forward (`tcp`/`unix`/
`udp`) or an L7 reverse-proxy that injects credentials (`http_proxy`) — over one
outbound, multiplexed (yamux), mutually-authenticated tunnel back to the gateway.
The gateway tells it the mode + endpoint at enrollment. TCP/unix streams are copied
as byte pipes; a `udp` stream is **datagram-framed** (a 2-byte length prefix per
datagram, `WriteDatagram`/`ReadDatagram`) so boundaries survive the stream tunnel,
letting SNMP/IPMI-style protocols reach targets behind NAT.

- **Per-stream forwarding (`ProxyTarget.Forward`):** normally the agent proxies
  every stream to its one `Address`; with `Forward` the gateway prefixes each L4
  stream with a `network`+`address` preamble and the agent dials that instead —
  needed to reach _more_ of the target's own network (a Docker container's web
  port). Negotiated/opt-in (advertised in the hello); stays plugin-agnostic ("dial
  what the gateway names"). Reach widens only within the same target the agent
  already fronts, so it adds no trust boundary (a Docker agent needs host
  networking).
- **Upgrades/hijacks use a loopback bridge:** client-go SPDY/WebSocket (k8s exec/
  attach/port-forward) and moby HTTP hijack (Docker/Podman exec) bypass a custom
  `DialContext` and need a real socket, so for agent transport the tunnel is fronted
  by a session-lived `127.0.0.1` bridge (`plugins/shared/loopback`); plain
  request/response rides the tunnel directly.

### 8.4 Enrollment flow

All enrollment is **connection-scoped, authenticated API** (same TLS as the rest).
The agent connect endpoint is global; the connection it binds to is determined
server-side by the enrollment token, never by the URL.

1. `POST /api/connections/{id}/agent/enrollments` → `{enrollmentId, expiresAt,
   artifacts}` — each an inline `command` (token as an **env var**) or a `url` to
   fetch (for `kubectl apply -f`).
2. Artifact fetch is guarded by a short-lived **single-use signed ticket** (§7.4);
   for `url`-delivery the real token is **minted into the body at fetch time** (the
   record stores a non-redeemable placeholder), so the credential reaches exactly
   one target and never appears in a path/query.
3. UI shows the command in a `PanelEnroll` panel with a **copy** button + live
   "waiting → online" status.
4. The agent dials the global `wss://…/api/agent/connect` and presents the token in
   the **handshake**, never the path/query. After first enrollment the
   installed-agent credential may reconnect until revoked/rotated.
5. The connection flips online; `Connect` is now served via the agent dialer.

**Security:** request paths are routinely logged, so tokens travel only as env var,
handshake message, or single-use `?ticket=`. Unused install tokens are short-lived;
enrolled-agent credentials are scoped to one connection + one `ProxyTarget` (not
repurposable); the tunnel is TLS + mutually authenticated; enroll/fetch/connect/
disconnect are audited; Docker-socket access is `privileged` risk and surfaced as
such.

### 8.5 Multi-instance: live-state leases & cross-instance proxy

**Code:** `internal/livelease` (backed by the `LiveStateLease` store model) +
`internal/server/lease_proxy.go`. Some gateway state is inherently in-memory and
non-shareable — a live session, an agent tunnel, a single-use ticket. To run more
than one instance without a shared session store, ShellCN pins that state to one
instance with a lease and proxies to the owner.

- **Leases** are store-backed, exclusive, renewable claims on a key:
  `SessionLeaseKey(connectionID, actorScope)`, `AgentLeaseKey(connectionID)`, and
  ticket-scoped keys. Modes: exclusive (default) and replace (take over a stale
  key); leases renew while live and release on teardown.
- **Instance identity:** each instance advertises an `InstanceRef` with the
  internal URLs others can reach it on, discovered from the environment (platform
  env host, ECS task metadata, private-IPv4 interfaces) — no static config in
  common cloud setups.
- **Cross-instance proxy:** before serving a connection request the core checks the
  lease holder; if another instance owns the state it transparently reverse-proxies
  there (resolve candidate URLs, probe `/healthz`, promote the reachable one via
  `PreferInternalURL`, forward). An `X-ShellCN-Lease-Proxy` header is a loop guard;
  an unreachable holder fails with `ErrUnavailable`.
- **Affinity, not failover:** any node serves any request, but the live upstream is
  opened exactly once, on the owner. If the owner dies its sessions die and are
  re-established on a new owner on next use (§2).

---

## 9. Security model

Every layer is a core module (`internal/auth`, `internal/policy`,
`internal/secrets`, `internal/audit`), not middleware glued onto plugins.

### 9.1 Authentication

OIDC/OAuth2-ready (Authentik-friendly) **and** local accounts. Platform session via
an `HttpOnly`, `SameSite=Strict` cookie + CSRF token for state-changing HTTP; WS uses
signed tickets (§7.4). Over HTTPS the cookie is `__Host-shellcn_session` (Secure,
`Path=/`, no `Domain`), so a sibling host cannot plant a copy the browser would
prefer. Every copy of the session cookie on a request is checked: junk copies are
ignored, and two valid sessions for different users are refused. The session
is a signed token, so signing out records its digest in the store
(`revoked_sessions`) until the token would have expired: the sign-out holds
after a restart and on every instance sharing the store, and a request whose
revocation the store cannot confirm is refused. An open stream treats that as
a failed lookup instead, which its periodic check tolerates a few times, so a
short store outage does not end every terminal. A sign-out the store did not
keep still clears the cookie and ends the session on this instance, but answers
with an error, since another instance would still accept the cookie. Expired
entries are pruned every ten minutes. Every
state-changing request to `/api` (any method but GET, HEAD and OPTIONS) must come
from the app's own origin: Go's `http.CrossOriginProtection` checks
`Sec-Fetch-Site`, or `Origin` against `Host` when the browser sends no
`Sec-Fetch-Site`, and answers 403 otherwise. This covers endpoints that need no
CSRF token, such as login, MFA and invitation acceptance, which also refuse a body
not declared as `application/json`. A privileged or destructive plugin route that
answers a GET (such as a volume backup that runs a helper container) must also be
reached from the app itself or typed by the user (`Sec-Fetch-Site` `same-origin`
or `none`). Optional MFA/TOTP for local accounts. v1 ships local accounts; the
OIDC interface is present from day one.

**Behind a reverse proxy.** `Forwarded` and `X-Forwarded-For/Host/Proto` are
believed only from `server.trusted_proxies` (addresses or CIDRs). The default is
**loopback only**: a trusted peer can claim any client IP and host, so trusting
private networks would let any LAN or container-bridge client dodge the per-IP
login limit and skew audit addresses. List your proxy explicitly when it runs
anywhere but this host (another container, a LAN load balancer, Cloudflare,
Tailscale `100.64.0.0/10`), or set `["none"]` to believe no forwarded headers at
all. The client address is read from the one header `server.client_ip_header`
names (`x-forwarded-for` by default, `forwarded` for HAProxy, `x-real-ip` for an
nginx that only sets that), walking its chain from the right past trusted
proxies to the first untrusted hop; a chain of only trusted hops gives the
deepest one, the LAN client. Other forwarding headers are ignored, because a
proxy only rewrites the header it is configured for and passes the rest from
the client. Besides the per-address login limit, failed passwords are limited
per account (10 in 15 minutes, then a lockout from 30 s doubling to 15 min,
reset only after 15 quiet minutes past the last lock), so a trust list that is
too wide never leaves password guessing unlimited. Every login spends the budget
of its folded spelling (accents, width, case, invisible characters and outer
spaces folded away), whether or not the account exists, so locking one
spelling and trying another reveals nothing; a name the store resolves also
spends the account's own budget, so collation variants the fold keeps apart
(MySQL's ai_ci) still share one. A login is refused when either budget is
locked, and success or an admin unlock clears both. Lockouts are audited and an admin can lift
one from the Users page. The state is in memory and per instance: a restart
clears it (the recovery when every admin is locked out; a lock also expires by
itself within 15 minutes). Behind a load balancer with N instances, both this
lockout and the per-address login limit are per instance, so an attacker who
spreads requests gets N times the guesses per window, and must fail N times
as often to lock an account everywhere. Sharing both budgets through the lease
store is the follow-up for HA. Keeping one account locked costs an attacker about
ten requests per 15 minutes; that is the accepted trade-off of a per-account
lockout. Without its proxy listed, ShellCN will see plain HTTP: the session cookie loses
`Secure` and `__Host-`, and agent commands and invitation links use `ws://` and
`http://`. `server.public_url` (e.g. `https://shellcn.example.com`), when set, is
read as browsers send it (an IDN host becomes punycode; a trailing dot is refused
at startup) and is authoritative for the scheme and host of generated links and for cookie security,
whatever the request says. An `https` public URL makes the session cookie
`Secure`, so a browser that reaches the server directly over plain `http` (for
example by its LAN address) cannot sign in. The public URL's origin is also
accepted for writes and WebSockets when a proxy rewrites `Host`, as nginx's
default `proxy_pass` does. That trust is for the exact origin (scheme, host and
effective port; the host is case-insensitive). Because of it, startup refuses a
public URL whose origin the proxy origin would also serve: the same origin, a label under a wildcard
`proxy.origin`, or the proxy listener's port when no `proxy.origin` is set.
Out-of-process plugins receive browser requests only
over the broker conn, which carries the gateway's view of the client.

### 9.1.1 Proxied web apps run on their own origin

A connection's web proxy (`/api/connections/{id}/proxy/*`) serves arbitrary
third-party HTML and scripts. It is **never** served from the app origin: there a
hostile page could read the app's storage, register a service worker, rewrite its
own redirects, or toss cookies at the app. Proxied apps are served by a separate
**proxy origin**, and the app origin answers 404 for proxy paths (except a request
relayed by a peer instance, §8.5).

- **Crossing over.** The app mints a short-lived (30 s), single-use code bound to the
  user, the app session and one connection
  (`POST /api/connections/{id}/proxy-session` → `{url}`, authenticated + CSRF). The
  browser follows `https://<proxy origin>/__shellcn/proxy-auth?code=…&next=…`. The
  proxy origin redeems the code and sets `shellcn_proxy`: `HttpOnly`,
  `SameSite=Strict`, `Secure` over HTTPS, and scoped to
  `Path=/api/connections/{id}/proxy/`. It then redirects (303) to `next`, which must
  be a plain path under that connection's proxy prefix.
- **Proxy session.** This is a signed token for one user and one connection. It never
  outlives the app session (12 h cap). Every request re-checks that the app session
  is not logged out or revoked, the user is enabled and the session version is
  unchanged, and then re-authorizes `connection.proxy`. The app session cookie is
  never accepted on the proxy origin, and gateway cookies and the CSRF header are
  stripped before any plugin sees the request.
- **The proxied app runs normally.** The panel iframe keeps `allow-same-origin`, so
  module scripts, `fetch`, storage and service workers work, all scoped to the proxy
  origin.
- **The gateway's service worker.** A page without a worker of its own gets a
  gateway worker that keeps root-absolute requests under the connection prefix. It
  is registered after the page's `load` event (or after 10 s if `load` never fires),
  followed by one reload. An app that registers its own worker at startup or on
  `load` keeps the scope, and the gateway worker is not installed. An app that
  registers later, for example after a click, runs its first session under the
  gateway worker; its own worker then replaces it, because both use the same scope.
  The app's worker script is served with the same prefix rewriting.
- **Redirects.** An upstream `Location` is read the way a browser reads it: tabs and
  newlines are dropped, `\` is treated as `/`, default ports are ignored, and dot
  segments are resolved. A target on the public or upstream host is confined to the
  connection prefix; any other host passes through. Anything ambiguous
  (non-http schemes, `http:/path`, credentials, encoded dot segments that remain)
  is answered 502.

Deployment settings (`proxy.*`, env `SHELLCN_PROXY_*`):

| Setting        | Default                 | Meaning                                                                                                                                                                                                                                                                |
| -------------- | ----------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `proxy.origin` | empty                   | Public origin for proxied apps. `https://*.proxy.example.com` gives every connection its own subdomain (`c<hash>.proxy.example.com`) and is the **recommended** setting. `https://proxy.example.com` gives one shared proxy origin. Empty means port mode (see below). |
| `proxy.addr`   | `server.addr` port + 1  | Listener for the proxy origin. The app listener also serves the configured `proxy.origin` host(s), so a reverse proxy may send both hosts to either port.                                                                                                                |

- **Wildcard subdomains.** Each connection gets its own origin. Proxied apps are
  isolated from the app and from each other. The host must match the connection in
  the path, otherwise the request gets 404. This needs a wildcard DNS record and a
  wildcard TLS certificate.
- **Single proxy origin.** Proxied apps are isolated from the app, but **not from
  each other**: a page from one connection can fetch or frame another connection's
  proxied app, because the browser sends that connection's path-scoped proxy
  cookie for any same-origin request.
- **Port mode** (no `proxy.origin`). Links use the host the browser used for the app
  and `proxy.addr`'s port, e.g. `https://shellcn.example.com:8082`. A different port
  is a different origin, so storage, service workers and scripts are isolated.
  However, it is the **same site**: cookies are shared across ports. The defences
  above (`__Host-`, checking every cookie copy, CSRF tokens, the cross-origin check
  on every state-changing request, the exact-host WebSocket origin check,
  single-use tickets) keep a proxied page away from the app. Like a single proxy
  origin, port mode gives **no isolation between connections**: every proxied app
  shares one origin. Use it for single-host or development setups, and expose the
  extra port. The server logs a warning at startup unless `proxy.origin` is a
  wildcard.
- The proxy origin must be **same-site** with the app (a subdomain of the same
  registrable domain, or the same host), or browsers will not send the
  `SameSite=Strict` proxy cookie inside the embedded panel.
- **Writes between proxied apps.** The proxy origin refuses state-changing
  requests that do not come from the origin they are sent to, so with wildcard
  subdomains one connection's page cannot post into another connection's app.
  A proxied app that expects cross-origin form posts into it (for example an
  OAuth `form_post` callback) is refused.
- **Known limits of same-site hosting.** A proxied page can set many large cookies
  on the shared site ("cookie bombing"). It cannot replace or read the app session,
  but it can push requests past a front proxy's header size limit, which then
  answers 400 until the user clears the site's cookies. A ShellCN user who can open
  a connection can also hand another user of that same connection a
  `proxy-auth` link minted by themselves; following it swaps that connection's
  proxy session to the sender's identity. Both users already reach the same
  proxied app, and the app session is untouched.
- **Proxy session binding.** Where the browser sends the app session cookie to
  the proxy origin (port mode, or a proxy origin on the app's host), a proxy
  grant is accepted only beside app sessions that all belong to its user and
  include the session that minted it; a planted second app session refuses the
  request. On a separate proxy origin (subdomains) the app cookie never
  arrives, so a single planted grant for a connection where the victim holds
  none is served as its owner (login-CSRF style: requests run with the
  planter's identity and rights, not the victim's). Binding the code exchange
  to a per-browser nonce would close this and needs a cookie on the shared
  parent domain. A signed-out victim is exposed the same way in every mode: with
  no app session cookie to compare against, a proxy grant tossed into their
  browser by a same-site page is served as the planter's. The long-term fix is a
  separate site per connection (its own registrable domain), where no other page
  can set its cookies.

### 9.2 Authorization & action risk

- **RBAC + per-connection ownership/sharing grants**, enforced on every route via
  its `Permission` + `Risk`. **v1 uses embedded Casbin**; OPA is a later additive
  option. Built-in role defaults are seeded in code; additive role/permission/risk
  grants persist in the store and load into Casbin on startup.
- **The risk model** (`safe`/`write`/`destructive`/`privileged`) lets policy
  express rules like: viewers may open terminals but not delete VMs; destructive DB
  statements require approval in production; Docker `exec` is forbidden on
  `critical` containers.

### 9.3 Secrets at rest

`Config` is not stored plaintext. `Secret: true` fields are encrypted with
AES-256-GCM (a data key wrapped by a master key from env/file/KMS), **write-only**
over the API (UI shows "set / not set"), and redacted from logs/audit. v1 ships a
local encrypted vault behind a `SecretStore` interface (OpenBao is a later
drop-in). Reusable credentials are first-class records (owner, grants, stable ID,
kind, non-secret metadata, encrypted material): a connection references one by ID,
`use`-grantees connect through it without reading the value, and rotation updates
once and affects every referencing connection. Audit records credential
ID/name/kind, never material.

Secrets a **target** returns (a token in a config listing, a password column) are
masked by the core, not the plugin: `Route.Redact` lists dotted response paths,
matched regardless of case, whose last segment may be a glob over key names,
`*` spanning `/` and `.` (`config.*password*` masks `app/db/password`), and
`Route.RedactWhen`
masks one field of the objects whose own values match a `Condition`, comparing
strings regardless of case (a name/value table: mask `value` where `name`
contains `password`, which also catches `DB_PASSWORD`, or `sensitive` is true).
Masking applies to HTTP and AI tool results, a write echoing the mask is
refused, a redacting route may only feed read-only panels and never a stream, a
detail field marked `Redacted` needs an unconditional `Redact` path, and
`ObjectDetailField.Reveal` names an audited, privileged route that returns one
value on request. A table `Column.Reveal` does the same for one cell: the grid
shows the mask with a Reveal button, calls the route with `RevealParams`
interpolated against the row, and drops revealed values whenever the rows
reload.

Some secrets sit inside a value that should stay readable. `Route.RedactCredentials`
lists paths (the same syntax) whose strings keep their text but lose their
embedded secrets (`plugin.MaskSecretValue`): a PEM private key block; the
password of a URL's userinfo (`postgres://app:********@db/prod`); password, token, key, secret and
signature values in a connection string, query string, env line or JSON, also
under a prefix (`PGPASSWORD=`, `AWS_SECRET_ACCESS_KEY=`, `X-Amz-Signature=`);
a secret command-line flag (`--password …`); and an authorization header's
credentials (`Bearer …`). The user name stays visible. The same route restrictions apply, and a write echoing the masked
text is refused.

Result columns known only at run time (a query editor, a data grid) are masked
by name with a `plugin.ColumnMask`: regular expressions over column names,
`DefaultColumnMask` when the connection names none. `ParseColumnMask` rejects a
pattern that does not compile, and a mask built from one masks every column, so
a typo never turns masking off. A masked column cannot be sorted, filtered or
searched, and a table whose primary key is masked stays read-only. Where the
driver reports the table column a result column reads (PostgreSQL), the mask
also applies by that source, so an alias (`select api_token as t`) is masked,
and a whole row of a table with a masked column (`select c from customers c`,
`array_agg(c)`) is masked as a whole.

This is display masking, not access control. It keeps secrets out of grids,
filters, copies, exports and query results, but an ad-hoc query can still read
a value where no source is reported:

- an expression or a function of the row (`upper(api_token)`,
  `row_to_json(c)`);
- a set operation (`select api_token as t … union all …`), which loses the
  column's origin;
- a view that renames the column (`create view v as select api_token as t`):
  PostgreSQL names the view's own column as the source;
- an alias on a driver that reports no source column (MySQL);
- an error message that quotes the value (`select api_token::int`).

Someone who may run SQL can read what the database lets them read: deny access
with database grants.

`plugin.IsSecretKey` is the one predicate for names that mark a secret,
compared word by word whatever the case or separator (`dbPassword`,
`DB_PASSWORD`, `redis.auth.pass`, `s3.accessKey`, `GITHUB_TOKEN`), while
`public_key`, `key_id` and `primary_key` stay readable. `DefaultColumnMask` is
that predicate (`@secret-keys` keeps it beside a connection's own patterns),
`MaskSecretValue` masks keyed values by it, and a plugin masking by name
(configuration values, env pairs) calls it rather than keeping a list.

A secret a write creates (an API key, a token, recovery codes) is shown once:
`Route.ShowOnce` lists its result paths. The renderer lifts those values out of
the result before anything else sees it and shows them in one dialog with copy
buttons and a warning that they cannot be retrieved again; closing it drops
them. The response is sent with `Cache-Control: no-store`, the AI is never
offered the route, and the core audits request parameters only, so the value
stays out of the audit as long as the plugin keeps it out of its audit details.
Only a non-GET, non-stream route may show a secret once, and its actions cannot
be bulk.

A trust challenge (`UntrustedError`) may only write to a config field the
plugin marks `Pin: true` (top-level, non-secret text), and the accepted value
passes that field's validators before it is stored.

### 9.4 Egress / SSRF

A plugin may only dial host(s) from its validated connection config; targets
(including any jump/proxy-URL fields) are checked against an egress allow/deny
policy. External plugins reach the network only via the core's `DialTarget`
callback (§5.7), so the guard applies to them too.

### 9.5 Audit & session recording

**Code:** `internal/audit`, `internal/recording`. Append-only audit keyed by route
`AuditEvent`: who, what, when, which connection, params (secrets redacted), result,
risk. Recording is **plugin-declared and off by default** — the core never records
merely because a panel is `terminal`/`remote_desktop`; the projection must declare
support and the connection policy must enable it. Two classes: **terminal/event**
(asciicast v2; output + resize captured, input disabled unless explicitly enabled)
and **desktop/graphical** (VNC/RFB + RDP; browser canvas capture, operationally
useful but not compliance-grade). Recordings are **private to their creator** (admin
included); read/delete are audited separately from the stream route.

### 9.6 Per-protocol safety (non-negotiable defaults)

- **SSH/SFTP:** password, private-key, stored-credential auth; pinned host-key
  verification by default.
- **Docker:** socket access is root-equivalent → `privileged` risk by default.
- **Databases:** read-only toggle, query timeout, row limit, dangerous-statement
  detection (`UPDATE/DELETE/TRUNCATE/DROP`), confirmation/approval hook, every query
  audited with redacted statement metadata, configurable result redaction by column
  pattern.
- **Remote desktops (RDP/VNC):** RDP verifies the server certificate (pinned by
  default) via a guard that reads the TLS 1.2 Certificate. A test fails if the RDP
  library ever negotiates TLS 1.3, because 1.3 would hide the certificate from the
  guard. A connection's **View only** setting is enforced by the gateway, which
  drops key, pointer, clipboard, scancode, power and resize messages before they
  reach the target. The plugin names that setting in its panel config
  (`viewOnlyField`), so the toolbar shows a locked **View only** state and disables
  keys, send and type. Otherwise the toolbar's view-only toggle is a local
  convenience. Clipboard auto-sync (remote copies written to the local clipboard, the
  local clipboard sent on focus) is a per-connection browser setting and is **off**
  by default. Manual send, type and copy work unless the desktop is view only. A
  browser-captured recording is capped per chunk (`recordings.max_chunk_bytes`) and
  in total (`recordings.max_bytes`). The chunk that would pass the total cap is
  not stored, and the upload answers `{"capped": true}` (a normal response, since
  reaching the cap is the expected end of a long capture). The browser then stops
  capturing and finalizes, so the recording is kept up to the cap, marked
  **truncated**, and the user is told how much was saved.

---

## 10. Observability

The gateway itself is observable, behind interfaces from day one: `log/slog`
structured logs (JSON for production, colorized console only for interactive
local); Prometheus metrics (sessions/channels open, action latency, WS
connections, failed authorizations, secret-access counts) on `/metrics`. The
dedicated metrics listener (`server.metrics_addr`, default `127.0.0.1` on the
server port + 2, skipped with a warning when that port is taken; empty to turn
off) serves it to this host without credentials, and asks for the token when
bound to a non-loopback address (with a startup warning if there is none);
the main listener serves it only to a request bearing `server.metrics_token`
(set by `SHELLCN_SERVER_METRICS_TOKEN` or `server.metrics_token_file`), and
never by address, since forwarding headers can be written by the client;
optional OpenTelemetry
traces; `/healthz` for gateway/store readiness (per-connection health is
session-owned).

---

## 11. Technology stack (committed)

**Backend:** Go 1.27+, `chi` (router), `coder/websocket`, `gorm` (cross-DB store
behind repository interfaces, `AutoMigrate`), pure-Go SQL drivers (no CGO):
`glebarez/sqlite` (default, backed by modernc — **not** the cgo `gorm.io/driver/
sqlite`), `gorm.io/driver/postgres` (pgx, also serves the Postgres plugin's LISTEN/
NOTIFY/COPY), `gorm.io/driver/mysql`. `casbin` (RBAC/ABAC), `embed` (frontend),
`log/slog`.

**Frontend:** Vue 3 (Composition API) + Vite + TypeScript, Pinia + Vue Router +
VueUse, **PrimeVue in unstyled / pass-through mode** + Tailwind (DataTable virtual
scroll, Tree, Tabs, Splitter), xterm.js (terminal), noVNC (remote desktop),
CodeMirror (code/SQL/YAML).

**PrimeVue stays on 4.5.x.** 4.5.x is the last MIT-licensed line; PrimeVue 5 is
proprietary and incompatible with the project's licence, so the frontend does
not upgrade to it. Revisit only for an MIT fork or another headless kit behind
the same pass-through preset.

**Build:** `vite build` → `web/dist` → embedded via `web/embed.go` → `go build`
→ one binary.

### 11.1 Persistence & data access (cross-database)

Scope: the **platform's own control-plane store** (users, roles, grants,
connections, reusable credentials + secrets, audit, snippets, session/agent
metadata, preferences) — **not** the database _plugins_, which manage remote DBs.

- **Cross-database, single-binary default.** SQLite is the zero-config default;
  Postgres and MySQL/MariaDB are opt-in for larger/shared deployments; all
  pure-Go. A shared external DB is also the prerequisite for **multi-instance**
  deployment — the live-state lease (§8.5) is persisted there. Full HA (replicated
  live sessions + automatic failover) additionally needs shared session state,
  which stays out of scope (§2).
- **`internal/models` IS the model layer.** Core entity structs carry `gorm:"…"`
  tags directly and are used as the GORM models — **no** parallel row/DTO + mapper
  layer. Tags don't import gorm, so the "**only `internal/store` imports gorm**"
  invariant holds. `serializer:json` for slice/map columns; secret columns
  (`User.PasswordHash`) are `json:"-"` and cleared on read.
- **Repository pattern:** the app depends on small interfaces (`UserStore`,
  `ConnectionStore`, `CredentialStore`, `AuditStore`, `GrantStore`, …) so the
  engine is swappable, the ORM never leaks, and tests use in-memory fakes.
- **Migrations are automatic via `AutoMigrate`** (additive only). Destructive
  changes are never automatic; the `internal/store` boundary preserves the option
  of versioned migrations later. Secrets are encrypted in the service layer (§9.3);
  the store only ever persists ciphertext.
- **SQLite runtime settings.** The store opens a SQLite file in WAL mode with a
  10 s `busy_timeout`, `synchronous=NORMAL`, `BEGIN IMMEDIATE` transactions and a
  pool of 4 connections, so concurrent writers (ticket leases, audit) queue
  instead of failing with `SQLITE_BUSY`. Any `_pragma`/`_txlock` set in the DSN
  wins; `_time_format` is rejected because the driver then ignores `_txlock`.
  In-memory DSNs (`:memory:`, `mode=memory`) use a single connection that never
  expires, since the database lives only as long as a connection holds it.
- **Backing up SQLite.** In WAL mode recent commits live in `shellcn.db-wal`
  next to `shellcn.db` until a checkpoint, so copying only `shellcn.db` from a
  running server can lose data. Either stop the server and copy `shellcn.db`,
  `shellcn.db-wal` and `shellcn.db-shm` together, or take a consistent online
  copy with `sqlite3 shellcn.db ".backup shellcn-backup.db"` (or `VACUUM INTO
  'shellcn-backup.db'`). Keep the database on a local disk or a local Docker
  volume: WAL's shared-memory file does not work over NFS/SMB network shares. A
  deployment that must sit on a network filesystem should use PostgreSQL or
  MySQL, or opt out of WAL with `?_pragma=journal_mode(DELETE)`.

**Caveats:** RDP is pure-Go via GPL `grdp` (decoded server-side, bridged to noVNC
as synthetic RFB) — adopting it makes ShellCN GPL-3.0. SPICE stays out of scope
until a maintained browser engine exists.

---

## 12. Frontend genericity (why adding a plugin needs zero frontend work)

The frontend is a fixed renderer driven entirely by the browser projection (§5.2):
it fetches `GET /api/plugins/{name}` → renders the workspace from `Layout` +
`Tabs`/`Tree` → each panel is one of the ~20 `PanelType` components loading/
streaming from its resolved `DataSource` → clicking a resource opens its
`DetailView`, actions render with `risk`/`requiresConfirm` styling. An agent-mode
connection with no tunnel yet renders `PanelEnroll` until it comes online (§8.4).

Invariants:

- **Long-lived runtime lives in a Pinia session/channel store, never in
  components.** Components attach/detach; switching tabs or rearranging panes never
  drops a stream.
- **Renderer state is connection-bounded.** URL locators, open views, scope values,
  tree expansion, selected rows, and stream instances are keyed by `connectionID`
  plus the view/resource identity, so two connections with overlapping resource
  kinds never restore each other's state.
- **Fixture-first for the declarative surface.** Because the renderer is the
  load-bearing bet, it's built against static fixture manifests + mock data
  (`web/fixtures`) before any real plugin. Fixtures prove the **declarative** panels
  (form/table/tree/detail/enroll); they do **not** prove **streaming** panels
  (xterm resize/backpressure, noVNC handshake), which are validated with their
  first real plugin.

### 12.1 Lazy loading & performance

Load work only when a user reaches it: **panels are code-split** (only shell +
lightweight declarative panels bundled up front; CodeMirror/noVNC/xterm/viz panels
dynamically imported on first use); **plugin projections fetched on demand** (the
connection list needs only id/title/icon); **data is lazy** (tree children on
expand, tables paginate, watches stream deltas); **sessions/channels connect
lazily** and idle-timeout out; platform modules use route-level code-splitting. Net:
first paint stays small and constant regardless of catalog size.

### 12.2 Platform management (control-plane CRUD)

Everything _inside_ a connection is manifest-rendered; the platform's own surfaces
(sign-in, connection/credential CRUD, sharing, administration) are **core UI**
backed by **control-plane CRUD APIs** (same authn → authz → audit guarantees), not
plugin-rendered. Two rules keep them consistent:

1. **The connection config form is manifest-driven too** — "Add connection" fetches
   the protocol's projection and renders its `config` `Schema` with the same generic
   `SchemaForm`; a new plugin gets create/edit for free.
2. **Secrets stay write-only (§9.3)** — edit forms show set/not-set + "replace",
   never the value.

Endpoints: connection `GET/POST/PUT/DELETE` (transport chosen here; agent shows
`PanelEnroll` until online), credential `POST/PUT(rotate)/DELETE` (write-only
material), and `POST/DELETE …/grants` for sharing (`use`/`manage`; owner-only
share). The SPA bootstraps from `GET /api/auth/me`, redirects to login on 401, and a
single client interceptor turns 401→login, 403→forbidden toast, and validation/CSRF/
agent-unavailable errors into consistent actionable feedback.

---

## 13. Worked plugin examples

The reference plugins _are_ the worked examples — read them alongside this spec:
`plugins/ssh` (flat `tabs`: terminal + files + snippets, one shared session; SFTP
reuses the TCP conn), `plugins/docker` & `plugins/kubernetes` (`sidebar_tree`,
resource details, agent transport L4/L7), `plugins/proxmox` (deep hierarchy +
remote desktop), and `plugins/postgresql` / `plugins/mysql` (query editor, schema
browser, editable grids via `plugins/shared/sqldb`). Family helpers live in
`plugins/shared`. Registration is one line in `plugins/registry.go`.

---

## 14. Repository layout & code structure (DX)

A contributor should add a protocol by writing one Go package, and read/test/run
any layer in isolation.

```
cmd/
  server/      entrypoint; wires dependencies, calls plugins.Register(reg)
  agent/       shellcn-agent: the plugin-agnostic reverse-tunnel proxy (§8.3)
internal/
  models/         core entity types = the GORM models (gorm tags on them; no DTO+mapper)
  store/          GORM repositories behind *Store interfaces — the ONLY importer of gorm (§11.1)
  service/        business logic: store + plugins + policy + secrets + audit
  server/         HTTP/WS adapters: chi router, route mounting, dispatch, projection, embed
  pluginregistry/ shared runtime registry every plugin registers into (builtin + external)
  extplugin/      out-of-tree plugin supervisor: gRPC-subprocess load/hot-update/uninstall (§5.7)
  pluginmarket/   plugin marketplace: index resolution, discovery, install
  session/        in-memory session + channel registry + lifecycle
  transport/      direct + agent dialers (NetTransport), tunnel registry, enrollment
  livelease/      store-backed live-state leases + instance-URL discovery (§8.5)
  auth/ policy/ secrets/ audit/ telemetry/ config/   security, observability, config
  ai/             AI assistant (engine confined to internal/ai/engine)
sdk/
  plugin/         Plugin/Manifest/Route/Schema/RequestContext/Session + projection + validate + plugintest
  grpcplugin/     out-of-tree plugin SDK (subprocess side of §5.7)
  pluginux/       manifest UX-lint rules
plugins/
  registry.go     the ONE place first-party plugins are wired: all() → plugins.Register(reg)
  ssh/ docker/ kubernetes/ postgresql/ …   (each: manifest + routes + session + tests)
  shared/         reusable protocol-family helpers only; no manifests, no frontend assumptions
web/
  src/            Vue app; vite build → web/dist (embedded by web/embed.go)
  fixtures/       static manifests + mock data/streams for fixture-first UI dev (§12)
```

**Conventions:** dependencies point inward (`models` ← `store`/`service` ←
`server`/transport; `models` imports no internal packages); explicit DI wired once
in `cmd/server/main.go` (no globals/service-locator/`init()` magic); small
consumer-side interfaces; `context.Context` threaded everywhere; errors wrapped
with `%w` + typed sentinels, normalized to API responses only at the server
boundary; secrets/PII never logged (redaction enforced centrally).

**The contributor promise:** a documented plugin skeleton + the `plugintest`
harness (fake `RequestContext`/`Session`/`NetTransport`, no real infrastructure);
the manifest validated at registration with actionable errors; **adding a protocol
= one plugin package + one line appended to `all()` in `plugins/registry.go` — zero
other core changes, zero frontend changes.** Tooling: `golangci-lint` + `gofumpt` +
`go vet`, no codegen; table-driven unit tests with in-memory fakes + a cross-DB
integration matrix + golden projection tests (the FE/BE contract can't drift); TS
`strict` + ESLint + Prettier; `make build · test · lint · dev`.

---

## 15. Delivery status

The platform is built out well beyond the original MVP: ~20 first-party protocol
plugins across shells, file transfer, containers/clusters, remote desktops,
databases, observability, and directory; the manifest-driven renderer; direct +
agent transport; external (out-of-tree) plugins + marketplace; live-state
multi-instance leases; session recording; and an AI assistant. The original build
order was deliberately **UI-first** — the fixture-driven renderer proven before the
real core or any protocol, streaming panels validated with their first real plugin
(terminal, logs, VNC, query) rather than mocks — because the "renders any plugin"
renderer was the load-bearing bet.

---

## 16. Open questions

- **Secrets backend:** local AES-GCM vault is v1; when do we add OpenBao?
- **Policy depth:** Casbin covers v1; do we need OPA policy-as-code, and when?
- **Connection import:** ingest `~/.ssh/config`, kubeconfig, Docker contexts?
- **Manifest/schema migration:** when a plugin's `Config` schema changes, how are
  stored connection configs migrated/validated? (Tie to `APIVersion`.)
- **Approval workflows:** how are "requires approval in production" actions queued
  and approved?
- **External plugin trust:** out-of-tree gRPC-subprocess plugins are implemented
  (§5.7); the open question is distribution trust — **signing/verification** of
  third-party plugin binaries and provenance of marketplace index sources.
- **Agent operations:** versioning/auto-update of `shellcn-agent`, agent↔core
  version skew, tunnel credential rotation, multiple agents per connection.
- **UDP over agent:** implemented via a datagram-framed `udp` agent mode (§8.3).
  Open follow-ups: connected sockets only (no broadcast/multicast, no unconnected
  multi-destination `PacketConn`), and an agent-side idle reaper for UDP flows.
- **Additional desktop renderers:** vSphere **WebMKS** and SPICE stay out of scope
  until they have maintained browser clients and a real need for a selector-backed
  renderer contract.
- **Specialized panels:** `graph`, `trace`, `kv`, `http_client` are core panels;
  their first plugins should validate protocol-specific route payloads and UX.
