# ShellCN SDK changelog

## Unreleased

- **Admin-only settings.** `Field.AdminOnly` marks a top-level, non-secret text or textarea connection setting that widens what a connection can reach, such as the host folders it may open. Only a platform administrator may set or change it: on create, update or test, a change by anyone else is refused with 403 ("Only an administrator can set or change <label> on a connection."). Each change is audited on `connection.create` / `connection.update` at the privileged risk level, with `admin_only_changes` holding `key: "old" -> "new"`. A manifest declaring it on a secret or any other field type fails validation. The connection form shows it read-only to everyone else, saying an administrator sets it. An administrator who can see another user's connection (owner's share) changes its admin-only settings through the same update route ("Admin settings" in the connection header): that request may carry only the name and config, any other change is refused with 403, the edit view returns only the admin-only settings, and the audit records the owner as `owner`. Probing an admin-only field (`FieldProbe`) is likewise for administrators only, including on a connection shared with them.
- **Probe advice.** `ProbeResult.Note` is the plugin's own advice on checking a probed value before applying it. When set, the review dialog shows it in place of the core's default wording, which is written for pinning a server's identity key.
- **Connection saves never overwrite each other.** A connection's detail carries `version`; an update that sends the version it loaded is refused with 409 ("This connection was changed by someone else. Reload to see the latest.") when the connection changed since, and the form offers Reload after confirming that unsaved edits are discarded. `version` is required on every `PUT /api/connections/{id}`: a save without one, or with a non-numeric one, is refused with 400, so no client gets last-write-wins by leaving it out.
- **Admin-only settings stay with the target they were set for.** When the owner moves a connection to another target (another transport, or a change to any plain, non-secret setting such as its host) without an administrator changing the admin-only settings in the same save, those settings are cleared, audited as a privileged change, and named in the response's `adminSettingsCleared` (the form warns which). Enrolling a new agent clears them the same way (audited with `reason: agent enrolled`), and duplicating a connection copies none of them.
- **Probe-only fields.** `FieldProbe.Exclusive` makes the probe the only way to fill its field: the form shows the value read-only. When a save is refused only over such fields, the form runs the probe as the next step and raises no error toast. A probe that needs an offline agent answers 503 with "The agent for this connection is offline. Start or enrol it, then use <probe label> again."
- **Upgrade note: the Docker Compose file editor is off until roots are set.** The editor now opens and deploys only projects inside the connection's **Compose project roots** (one absolute host folder per line, e.g. `/srv/stacks`), an admin-only setting. Existing Docker connections have none, so their Compose file tab explains what to set until an administrator adds the folders, on their own connection or, on a connection shared with them, under Admin settings. Each root is pinned with **Pin roots**, which records through the connection's agent the filesystem and folder the Docker host mounts for it; a root cannot be saved without its pin, and the editor refuses a root that no longer matches its pin exactly. Pinning and saving accept only a mount of the root's own path, so a root that is a link, or a host folder seen through a parent mount (some rootless or nested-container hosts), is refused: use the host's own path. The pins are read-only in the form; only Pin roots sets them. Container labels only say which project lives where; a project outside every root, a project folder that is a symlink out of its root, and a root that is a symlink, then or later, are refused.
- **File details and share links.** `FileBrowserRoutes.Details` names a `GET` route answering `{sections: [{title, rows: [{label, value, mono}]}]}` for the path param; the file browser shows it under an entry's properties. `FileBrowserRoutes.Link` names a `GET` route answering `{url, expiresIn}` for the path param and an `expiry` param in seconds; the file browser offers "Share link…" on files. Both must be `GET` routes.
- **Reserved audit keys.** `rc.AuditDetail` drops keys that stand for the core's own audit fields (`path`, `connection`, `actor`, `user`, `route`, `event`, `risk`, `result`, `error`, `source`, `session`, `ip`, `time`, `timestamp`, `remote_addr`, `id`, `params` and their `_id` forms, in any case or with any separator). `plugin.IsReservedAuditKey(key)` reports them. The gateway drops them again for every plugin, in-process or external, so a plugin cannot pose as the request's path, connection or actor.
- **Concurrent audit detail.** `rc.AuditDetail` is safe to call from several goroutines of one handler, and `AuditDetails()` returns a copy. Call it before the handler returns: the gateway reads the detail then, and a later call (from a goroutine left running) is dropped and logged at debug level.
- **Terminal output stops with the client.** A `TerminalBridge` output write fails with the client context's error once the client is gone, also when input ending has just lifted a pause. Before, such a write could still be handed to the departed client.
- **Lookup addresses stay out of client text.** `UserMessage` and `PublicError` drop the resolver and local socket a failed name lookup names: `lookup db on 10.0.0.2:53: read udp 172.17.0.3:39283->10.0.0.2:53: i/o timeout` reads `lookup db: i/o timeout`, also when the cause was flattened into text.
- **A classified cancellation keeps its status.** A `context.Canceled` wrapped in an SDK sentinel takes that sentinel's status (`ErrUnavailable` → 503); only an unclassified cancellation is 499, the client having gone away.
- **Timeouts are 504 where the deadline stays in the chain.** `fmt.Errorf("%w: %w", plugin.ErrUnavailable, err)` over a context deadline is 504 with the cause `timeout`, and its detail is hidden; flattened with `%v`, the same failure stays 503 with its text. The built-in plugins and the plugin host keep the cause on every dial, handshake and session-open path, so a timeout there is 504 and a refused or failed connection stays 503 with its text, whichever plugin dialled. Wrap your own dial errors the same way to match.
- **`webproxy.Serve` uses `ReverseProxy.Rewrite`** in place of the `Director` that Go 1.26 deprecated. The gateway's own request headers (`X-Forwarded-*`, `Forwarded`, `Accept-Encoding: identity`) are set after hop-by-hop removal, so a client can no longer strip them by naming them in `Connection`. `X-Forwarded-For` is the same as before (the inbound chain plus the peer). Query parameters Go cannot parse (a bare `;`, a bad `%` escape) are dropped before forwarding, as `Rewrite` always does.
- **`plugintest.StreamClient.Err`.** After `Close`, `Err()` returns what the stream handler returned, so a test can assert a clean end after a client disconnect.
- **Minimum Go is 1.26.0.** The SDK module's `go` directive drops from 1.26.12 to 1.26.0, the lowest version that builds: its dependencies (grpc 1.86, `golang.org/x/crypto`, `x/net`, `x/sys`, `x/text`, go-playground/validator) declare `go 1.26.0`, so `go mod tidy` raises anything lower to 1.26.0, and the SDK builds and vets with the Go 1.26.0 toolchain. The gateway itself now builds with Go 1.27.5, but a plugin module does not have to follow it: the directive is a floor, and keeping it low lets an external plugin stay on any supported Go 1.26 or 1.27 toolchain. Build releases with a patched toolchain (Go 1.26.12 or 1.27.5 or later); the directive does not pick your toolchain's patch level.
- **Table controls.** `TableConfig.Controls []TableControl` declares filters above a table's rows, such as an "Active only" toggle or a kind select. The control's value is merged into the source params and the page reloads; the user's choice is remembered per table. A toggle (`Type` empty or `"toggle"`) sends `Param=On` while on and omits `Param` while off. A select (`"select"`) sends the chosen `Options` value, and an empty value omits `Param`. `Default` is the starting value. `Validate` reports an empty or repeated param, a missing label, a toggle without `On`, a select without options and a default that is not offered.
- **Pausable auto-refresh.** A table with `RefreshIntervalMs` lets the user pause auto-refresh or choose another cadence; `RefreshIntervalMs` is the default. No manifest change is needed.

## v0.2.0

Changes since **sdk/v0.1.26**. This is the first release on **plugin
protocol 2** and **manifest API 2**. A plugin built against an older SDK is
refused by a v0.2 gateway with a message naming the plugin, its SDK and
protocol, and the required ones (in the gateway log and on Settings →
Protocols → Installed plugins). Rebuild every plugin against v0.2.0 and release
it with the gateway; there is no compatibility mode.

Requirements: Go 1.26.12 or later; grpc 1.83.

### Upgrade checklist

1. `go get github.com/charlesng35/shellcn/sdk@v0.2.0 && go mod tidy`.
2. Fix the compile errors under "Breaking: Go API" (four removals and two
   type changes).
3. Run your manifest test (`plugintest.ValidatePlugin`) and fix what the
   stricter validation reports ("Breaking: manifest validation").
4. Read "Behaviour changes", then adopt the new APIs where they replace
   hand-written code.

### Breaking: wire protocol

| v0.1.26 | v0.2.0 |
|---|---|
| `grpcplugin.ProtocolVersion = 1` | `2`. A protocol 1 plugin is refused: `plugin "x" (shellcn-plugin-x) was built with ShellCN SDK v0.1.26, which speaks plugin protocol 1; this gateway requires plugin protocol 2 (SDK v0.2.0 or later). Rebuild it against the current SDK or install a release made for this gateway.` Marketplace index entries must carry `protocolVersion: 2`. |
| `plugin.CurrentAPIVersion = 1` | `2`. Manifests that set `APIVersion: plugin.CurrentAPIVersion` only recompile; a literal `1` must change. |
| Errors crossed as a bare gRPC code: `ErrConflict` came back as `AlreadyExists`, timeouts and cancellations became hidden 500s, and the message gained a doubled prefix (`not found: not found: …`) | One map (`grpcplugin/errors.go`) for every class, carried in a `pluginv1.ErrorDetail` with a `ValidationError`'s fields and an `UntrustedError`'s challenge. The gateway answers with the same status and message as for a built-in plugin. |
| An external plugin's config could only be checked by its schema | Config checks, field probes and trust challenges cross the boundary (new `CheckConfig`/`ProbeConfig` RPCs; the manifest response declares the capabilities). |
| Brokered conns lived until the plugin exited | Each brokered conn stops when its stream ends, when the Host service it was dialled through stops, or after 30 s if never opened. A stream handler's error after the stream opened ends the stream with that error. |

### Breaking: Go API

These are the only removals and signature changes against v0.1.26.

**`plugin.CopyTerminalInput` is removed.** It consumed the panel's pause and
resume frames without holding output back. `ServeTerminal` replaces the whole
copy loop (telnet, nomad and surrealdb in contrib):

```go
// v0.1.26
errc := make(chan error, 2)
go func() {
	_, err := io.Copy(client, ch)
	errc <- err
}()
go func() {
	errc <- plugin.CopyTerminalInput(ch, client)
}()
select {
case <-client.Context().Done():
	return nil
case err := <-errc:
	if err == io.EOF {
		return nil
	}
	return err
}

// v0.2.0
return plugin.ServeTerminal(client, ch)
```

`ServeTerminal` honours `pause`/`resume`, applies resizes, and when input ends
first it half-closes the upstream (`CloseWrite`) and drains its output for up
to `TerminalDrainGrace` (2 s). For an upstream that is not a `Channel`, use
`NewTerminalBridge(client, resize)` with `Output()` and `CopyInput(w)`.

| v0.1.26 | v0.2.0 |
|---|---|
| `plugin.WebProxyCapabilitySameOrigin` | Removed: proxied apps always run on their own isolated origin, and validation rejects `"same_origin"`. Delete the capability. |
| `grpcplugin.ServeConn(broker, srv) uint32` | `ServeConn(broker, srv, owned ...io.Closer) *Served`: use `.ID` for the broker id. The server serves one Pipe and stops itself; `owned` is closed if the peer never opens it. `grpcplugin.Serve` serves any services the same way. Only plugins that broker their own conns call it. |
| `RemoteDesktopConfig.Audio` | Removed (it was never wired). `ViewOnlyField` names a bool config field that makes the plugin drop input. |
| `Schema.ValidateValues` returned the first problem as plain text | Returns `*ValidationError` carrying every `FieldError`. Match it with `errors.Is(err, plugin.ErrInvalidInput)` or `plugin.FieldErrorsFrom(err)`, never on the text. |
| `plugin.PanelTerminalGrid` (`"terminal_grid"`) and `TerminalGridConfig` | Removed: one terminal panel now splits into panes and tabs itself. Use `PanelTerminal` with `TerminalConfig{MaxPanes: n, Zoom: ..., Search: ...}`; `DefaultPanes` is gone (the panel opens one pane). |
| `WarnAt`/`CriticalAt float64` on `UsageSpec`, `MetricGauge` and `MetricSeries`, where 0 meant unset | `*float64`: write `WarnAt: plugin.Threshold(80)`. nil is unset and 0 is a threshold like any other, so "critical at 0 free" can be expressed; the JSON carries `0` when set. |

### Breaking: manifest validation

A binary that compiles can still be refused at registration, because the
gateway validates every plugin with its own SDK. The following rules restrict
fields that existed in v0.1.26:

| Rule | v0.1.26 | v0.2.0 |
|---|---|---|
| File browser upload cap | `FileUploadConfig{RouteID: ..., FieldName: "files"}` | `MaxBytes` between 1 byte and 128 MiB (`plugin.MaxUploadBytes`) whenever `RouteID` is set. |
| Portable regex validators | `^[^\s\x00]{1,250}$` | No `\s`/`\S`, inline flags, `(?P<..>)`, `\A`, `\z`, `\Q..\E`, `\p{..}`, POSIX classes or `\x{..}`, because the browser evaluates the same pattern. Write `[^\x00-\x20\x7f]` or `[ \t\r\n\f\v]`. |
| Action `Label` | could be empty | Required. |
| Action `ConfirmText` tokens | unchecked | `${...}` tokens must be one of those listed under "Confirm templates" below. |
| Graph layout | any string | `""`, `grid`, `lr`, `tb` or `manual`; `expandRouteId` must be a readable route. |

The new fields below are validated as well. Those rules can't break a v0.1.26
manifest, but they are listed with each field.

### Behaviour changes (no compile error)

- **Validation semantics match the browser.** `eq`/`in` compare canonical
  strings (`22` equals `"22"`), `min`/`max` on strings count code points, an
  unknown nested object key is an error, and a whitespace-only string is
  empty.
- **Sorting.** `rc.Page()` reads every repeated `sort` param into
  `PageRequest.Sort` (up to `MaxSortKeys`, 8; more is a 400), and `SortRows`
  orders by all of them. It used to keep only the first.
- **Logs streams are guarded** wherever the handler runs (in the plugin process
  for external plugins). A `0x1e` at the start of a source line is dropped, and
  only `WriteLogNotice` emits a notice line.
- **Terminal panel.** It sends `pause`/`resume` frames and clamps sizes to
  1..1000.
- **Typed confirmation.** `RiskPrivileged` routes make the user type a phrase,
  except actions that only open a dock or dialog panel, open a URL or type into
  a terminal. The default phrase is the resource name, then the record's
  `ref.name`/`id`/`uid`/`_id`/`name`/`key`.
- **Privileged panel saves.** A `FormPanelConfig.SubmitRouteID` or
  `CodeEditorConfig.SaveRouteID` naming a `RiskPrivileged` route now makes the
  user type the resource name (else the connection name) before the save, as a
  privileged action does. The projection carries those routes in
  `privilegedRoutes`.
- **Bad cursors.** `OffsetCursor` answers `ErrInvalidCursor` ("invalid
  cursor", still `ErrInvalidInput`) instead of "cursor must be an offset", and
  ignores surrounding spaces.
- **Hidden fields are checked and stripped.** The request decides what a
  `VisibleWhen` hides, so a hidden field's value is now checked for its type
  and unknown keys (it is never required), and the route gate removes it before
  the handler runs: `Bind`, `Body` and `Uploads`, and the body an external
  plugin receives, only carry fields the form would show, at any depth and for
  JSON and multipart requests alike (`Bind` decodes the stripped values, not
  the raw form). Numbers keep their exact text in `Body`. The browser never
  sends hidden fields, so users see no change.
- **Choices are single values.** A select or radio value must be text, a
  number or a boolean, and each multi-select item too: `{"$ne": ""}`, `[]` or
  `{}` are refused. With static `Options` the gateway also checks membership;
  for an `OptionsSource` it cannot, so check it with `plugin.CheckChoice`.
  `FieldJSON`, and arrays and maps without an `Item`, stay free-form by design.
- **Internal stream errors are hidden.** A stream that ends with an error the
  client may not read (a 5xx other than 503 and 501, as for HTTP) closes with
  1011 and `Internal Server Error (ref <request id>)`; the error is logged and
  audited under that ref, also when the stream's session fails to open. Typed
  errors (`ErrForbidden`, `ErrUnavailable`, ...) still close with their
  message. This covers built-in and external plugins. Only an admin's view of
  a user's audit trail shows the error text; a user's own activity
  (`/api/audit/me`) and the AI assistant's view of recent operations never
  do, for streams and HTTP alike: they show a failure's ref only.
- **Console errors follow the same rule.** A query console's failure frame
  shows a typed error's message, and an untyped one only when
  `QueryStream.OwnError` says it is the backend's own answer (a syntax error);
  anything else reads `Internal Server Error (ref …)` and its audit row
  carries the ref. `QueryStream` with `ReadOnly` or `RequireConfirm` and no
  `Query` refuses every request instead of running it unchecked.
- **Privileged saves fail closed.** Form, code editor, file editor, editable
  table and KV saves are disabled until the connection's projection has
  loaded. A table insert, update or delete, a KV write, create, delete, expiry,
  rename, copy or member change, and a file editor save through a
  `RiskPrivileged` route now ask for the typed name too (once per staged
  commit, and once per opened file); a privileged delete replaces the plain
  delete dialog. The file browser's upload, new folder, rename and delete keep
  their own dialogs without the typed name.
- **Empty lists and objects for scalar fields.** Schema validation (the route
  gate and the connection form) now refuses `[]` and `{}` for a toggle, text or
  number field ("Must be true or false.", "Must be text.") instead of treating
  them as blank. An empty `[]` for a multi-select is still blank. Input keys
  must match a field key exactly: `ALL`, `ſelector` or a Kelvin-sign `K` are
  refused as unknown, although `encoding/json` would bind them to the field.

### New APIs

| Area | Use |
|---|---|
| Errors | `ErrTooLarge` (413), `ErrAgentUnavailable` (503, "the agent for this connection is offline"; also `ErrUnavailable`), `UserMessage(err)` for display text, `ValidationError`/`FieldError`/`FieldErrorsFrom`. All of them cross the plugin boundary unchanged. |
| Critical routes | `Route.Critical: true` makes every request critical: the user types the phrase, and AI tools ask even under auto-approve. Only on `RiskDestructive` routes. |
| Conditional criticality | `Route{Risk: RiskDestructive, Input: ..., CriticalWhen: &plugin.Condition{AnyOf: []plugin.Rule{{Field: "all", Op: plugin.OpEq, Value: true}}}}`: delete-all is critical, delete-by-ids is not, on one route. It is judged on the values the handler reads (`Schema.RequestValues`: a null, or `""` for a field with a default, counts as absent; then the defaults of shown fields; then an absent toggle as `false`), in the browser and in the AI tools alike; the AI tools send that same body. `Route.IsCritical(input)`, `NeedsTypedConfirm(action, input)` and `Condition.Matches(values)` evaluate it. Not together with `Critical`, and only over `Input` fields. |
| Action risk | `Action{RouteID: "db.exec", Risk: plugin.RiskDestructive}` confirms that action as destructive although its route is a write; it can only raise the route's risk. It is a presentation hint only: authorization, audit and AI tool exposure all follow the route's risk, so guard an operation with its route. `RiskLevel.Rank()` orders the levels. |
| Confirm templates | `Action{Target: "${input.ids}", ConfirmPhrase: "${connection.name}", ConfirmText: "Delete ${input.ids} from ${connection.name}?"}`. The tokens are `${record.<field>}`, `${resource.<kind\|scope\|namespace\|name\|uid>}` (the object the action targets: the row's `ref` on a row action), `${panel.<same keys>}` (the resource the hosting panel shows, also usable in params and bodies), `${input.<non-secret Input field>}` and `${connection.<id\|name\|protocol>}`. A token that does not resolve falls back to the default wording. A literal `ConfirmPhrase` (`"flush_all"`) works with no target at all. |
| Redaction | `Route.Redact: []string{"config.*password*", "auth.token"}` masks values before they leave the gateway (HTTP and AI tools); every segment matches regardless of case, and the last one may be a glob in which `*` spans `/` and `.` (it matches `app/db/password`). For name/value rows use `Route.RedactWhen: []plugin.RedactWhen{{Field: "value", When: plugin.Condition{AnyOf: []plugin.Rule{{Field: "name", Op: plugin.OpContains, Value: "password"}, {Field: "sensitive", Op: plugin.OpEq, Value: true}}}}}`. String comparisons in `When` ignore case, so this masks `DB_PASSWORD` and `Password`. A write that echoes the mask back is refused. `RedactResult(result, rt.Redaction())`, `EchoesRedactedValue(body, plugin.RedactionOf(routes))`. |
| Secret detail fields | `ObjectDetailField{Redacted: true}` requires an unconditional `Redact` path on the source route; a `RedactWhen` rule does not count. `Reveal` names a `GET`, `RiskPrivileged`, `RevealsSecret` route returning `{"value": ...}`. |
| Logs lines | `plugin.WriteLogLine(client, plugin.LogLine{Source: pod, At: ts, Text: msg})` writes `[source] <RFC 3339> text` with line breaks escaped, the format the viewer parses. Notices: `plugin.WriteLogNotice(client, "No messages yet")`. `LogStreamConfig{Since: true, Tail: true}` when the source honours `since`/`tail`. |
| Audit detail | `rc.AuditDetail("paths", "/srv/a.txt")` adds what a route's JSON body asked for (targets, new and previous values) to that route's own audit event, which otherwise records only path parameters; a path parameter keeps its value on a clash, and it is recorded on failures too. External plugins send it back on `InvokeResponse.audit_detail` (or on the error's `ErrorDetail`), and the gateway cleans it again. Keys are `[A-Za-z0-9._-]`, at most 64 characters; at most 32 keys; values lose control and format characters and are cut to 2048 runes (`AuditDetailMaxKeys`/`MaxKey`/`MaxValue`, `CleanAuditDetail`). **Never put secrets in it.** `rc.Audit` stays for operations inside a stream. |
| Previewed confirms | `Action{Confirm: true, Noun: ..., Preview: &plugin.ActionPreview{Source: plugin.DataSource{RouteID: "x.prunable"}, SizeField: "size", Done: "deleted"}}` lists what a confirm affects before the user confirms. The confirm then POSTs exactly the listed ids, `{"ids": [...]}`, at most `MaxPreviewIDs` (1000). The action's route must be a non-`GET` with no `Input`. The preview source must page in a stable order: sort ties by id, e.g. `plugin.SortKey{Field: "size", Desc: true}, plugin.SortKey{Field: "id"}`. In the handler, `ids, err := plugin.PreviewIDs(rc)` reads them (validated, deduplicated). Act only on those that still qualify, return `plugin.PreviewOutcome{Done, Skipped: []plugin.PreviewSkip{{ID, Name, Reason}}}` and call `plugin.AuditPreview(rc, ids, outcome)`, which writes `requested`/`done`/`skipped` audit detail as "N: a, b, … and M more" (50 items, within the value cap; call it once). `plugin.AuditList(items)` ("a, b … and M more") and `plugin.AuditCountedList(items)` ("N: a, b …") format any other list-valued audit detail the same way. |
| Review-first editors | `CodeEditorConfig{SaveLabel: "Deploy", ReviewBeforeSave: true, DryRunKey: "dryRun", OriginalKey: "original", RefreshField: "content"}` makes the save button open the review: the dry-run request checks the edit (a rejection shows in full above the editor), the diff shows server preview vs live when the dry run returns `RefreshField`, else loaded vs edited, and the review's own button saves. `WarningsField` names the dry-run response's list of warnings the review shows above the diff (e.g. unset variables), and `ReviewNote` is a sentence there about what saving does. Use it for any "editable document + validate + apply" route, e.g. a Compose file deploy. |
| Column fit | `Column{MinWidth: "8rem", MaxWidth: "16rem", Priority: plugin.ColumnPriorityHigh, Truncate: plugin.TruncateMiddle}` and `TableConfig{Compact: true}` are fit hints for the grid. On a badge column, `TextKey: "status"` shows another field as the text while `Key` picks the colour. |
| Sessions | `plugin.SessionAs[*Session](rc.Session, missing, checks...)` resolves the plugin's own session through the core's borrowed handle (a plain type assertion fails on it). It never returns a zero session with a nil error: with no match it returns `missing`, or `ErrSessionUnavailable` when that is nil. |
| Icons | `plugin.Lucide("trash-2")` instead of `plugin.Icon{Type: plugin.IconLucide, Value: "trash-2"}`. |
| Read-only connections | `plugin.CheckWritable(opts.ReadOnly)` returns `ErrReadOnly` (forbidden, "read-only mode blocks write operations"). |
| Audit results | `plugin.AuditResultFor(err, plugin.ErrorIs(errNeedsReview), plugin.ErrorAs[confirmErr])`: allowed for nil, denied for a forbidden error or a matching one, error otherwise. |
| Config | `cfg.BoolOr("read_only", true)`, `cfg.StringOr("tls_mode", "disable")` (trimmed), `cfg.IntIn("row_limit", 100, 1, plugin.MaxPageLimit)` (`100` or `"100"`; clamped to both bounds, which are both required; the default when absent or not a number), `cfg.Duration("timeout", 30*time.Second)` (`"45s"`, or seconds as `10` or `"10"`; clamped to `MaxConfigDuration`, one year; the default when absent, unreadable or not positive, and at least 1ns for a positive value, so never negative or zero), `cfg.List("hosts")` / `SplitList(raw)` (comma, tab or line separated), `ParseOptionalDuration(raw, "retention")` (blank or `0` is none). |
| Config forms | Package `plugin/fields`: `fields.TLSGroup(clientCertKey, protocol)`, `fields.TLSModeSelect()`, `fields.CACertificateField()`, `fields.ClientCertificateField(key, protocol)`, `fields.TLSSettings(cfg, host, clientPEM)`, `fields.InlineAuth(mode, credentialKeys...)`, `fields.StoredAuth(mode, credentialKey)`, `fields.StoredCredential(key, label, kind, protocol)`, `fields.ReadOnlyToggle(help)`, `fields.Timeout(key, label, def)`, `fields.Limit(key, label, def, max)`, `fields.Equals`, `fields.TLSEnabled()`, `fields.TLSVerified()`. Each returns a plain `Field` or `Condition` to adjust. |
| TLS | `plugin.TLSSettings{Mode, Host, CACertificate, ClientCertificate}.Config()` builds the client `*tls.Config` with libpq `sslmode` meaning (nil when disabled): `require` encrypts without verifying, or verifies the chain when a CA is given; `verify-ca` verifies the chain against the CA (the system pool without one) but not the host name; `verify-full` verifies both and refuses an empty `Host`. The client certificate is one PEM with its key. |
| HTTP upstreams | `plugin.ErrorForHTTPStatus(resp.StatusCode, msg, overrides)` turns an upstream status into the typed error the gateway answers with the same status (422 is invalid input, 429 unavailable, an unmapped status unavailable naming it; a 3xx other than 304 is an unexpected redirect, and only 2xx and 304 are no error); `HTTPStatusFor(err)` is the reverse, the table the gateway itself uses. |
| Route values | `rc.ParamOrQuery("database")` reads the path param or, when the route does not declare it, the `p.database` query value generic panels send. |
| Query consoles | `plugin.QueryStream[Req]{Policy: plugin.QueryPolicy{ReadOnly, RequireConfirm, ConfirmMessage, Writes, NeedsReview}, Query, Run, OwnError, AuditParams, ErrorFields}.Serve(rc, client)`: one JSON request per frame, checked against the policy, run, audited and answered; an unconfirmed query is answered with `requiresConfirmation` and the message, a frame that is not JSON once with `InvalidQueryRequest` before the stream ends. `ErrNeedsConfirmation`, `QueryPolicy.Check`. The policy fails closed: `ReadOnly` without `Writes` refuses every query, and `RequireConfirm` without `NeedsReview` or `Writes` asks for every one; either flag without `Query` refuses every request. |
| Public errors | `msg, ref := plugin.PublicError(err, own)` is the text a client may see, by the gateway's rule: a typed error whose status exposes it (`plugin.ExposesStatus`: below 500, 501, 503), a held confirmation, or one `own` reports as the backend's own answer reads as `UserMessage`; anything else is `Internal Server Error (ref …)` with a new ref to audit the real error under. |
| Config checks | `CheckConfig(ctx, config) ([]FieldError, error)` (`ConfigChecker`) adds per-field errors the schema cannot express at save. |
| Probes | `Field.Probe` (top-level fields, a label, non-secret `Target` keys) with `ProbeConfig(ctx, req)` (`ConfigProber`): the form fetches a server identity through the gateway for the user to confirm. |
| Trust on first use | Return `&plugin.UntrustedError{Challenge: plugin.TrustChallenge{Field: "tls_fingerprint", Value: fp, Kind: "certificate"}}` from `HealthCheck`; the user reviews and pins it. `Field.Pin: true` must mark the target field (a top-level, non-secret text field), and the value passes the field's validators. |
| Logs windows | `w, err := plugin.ParseLogWindow(rc, time.Now(), 200)` reads the viewer's `since` (a duration, an RFC 3339 resume time, or `all`; `w.Ago` keeps a duration for sources with a relative window) and `tail` (up to `MaxLogTail`, or `all`). For a source read by polling, `plugin.FollowLogs(rc, client, w, 5*time.Second, fetch)` writes the window's last `Tail` lines, then polls `fetch(ctx, since)` from the newest time sent and writes only lines not sent yet, so the source may return lines at exactly `since`. |
| Metrics | `plugin.ServeMetrics(rc, client, interval, sample)` (stamps `ts` at sample start, backs off on errors), `CounterRates` with `RatePair`. `LowerIsWorse: true` on a `MetricGauge`, `MetricSeries` or `UsageSpec` (free space, hit ratio) warns at or below `WarnAt` and is critical at or below `CriticalAt`; the validator rejects thresholds in the wrong order for their direction. Set a threshold with `plugin.Threshold(v)`; 0 is valid. |
| Dynamic choices | `plugin.CheckChoice("namespace", value, live)` returns a field `ValidationError` unless the value (each item, for a list) is one of the live options, for fields whose options come from an `OptionsSource`. |
| Table data | `PageRows(rc, rows, defaultSort...)` (filter, multi-sort and page in memory), `QueryRows`, `SliceRows`, `OffsetCursor`, `TokenCursor{Token, Offset}.Encode()` / `DecodeTokenCursor` (an upstream continuation token plus rows into its page; a bare number is read as an offset), `ScanBudget(rc, limit)` (how far a bounded scan must read to reach the requested page), `ErrInvalidCursor`, `WhereRows`, `CompareCells`, `ColumnFilter`/`ParseColumnFilter`, `Column.Filterable`, `PageRequest.Where`, `TableConfig.MenuActionIDs`, `TableConfig.SQLCopy`. |
| Panels | `PanelDocument` + `DocumentConfig`, `QueryEditorConfig{Controls, RunAtCursor, Explain}`, `CodeEditorConfig.OriginalKey` (409 on a concurrent change; `force` overrides), `KVConfig.Members*RouteID`, `GraphLayoutLR`/`TB`, `RemoteDesktopConfig.ViewOnlyField`, `Field.OptionValue`/`OptionLabel`. |
| Terminal | `ServeTerminal(client, ch)`, `NewTerminalBridge`, `TerminalDrainGrace`. |
| Tests | `plugintest.OpenStream(t, rc, handler)` with `Send`/`Next`/`Request`, instead of hand-written pipes. |
| webproxy (in-process) | `ClientIP`, `ClientHost`, `ClientProto`, `SetTrustedProxies`, `StripGatewayCookies`, `DropGatewaySetCookies`. |

### Not in this release

- Partial-string masking (URL userinfo), `Reveal` for table cells, show-once
  responses for created keys and tokens, and column-pattern masking for query
  results stay plugin-side.
- The server does not re-check typed confirmation on HTTP requests; it is part
  of the confirm dialog. The AI tools enforce criticality on the server.
