# ShellCN SDK changelog

## v0.2.0

The first release on **plugin protocol 2** and **manifest API 2**. A plugin
built against an older SDK is refused by a v0.2 gateway with a message that
names the plugin, its SDK and protocol, and the required ones (in the gateway
log and on the admin Protocols page). Rebuild every plugin against v0.2.0 and
release it together with the gateway; there is no compatibility mode.

Requirements: Go 1.26.12 or later (`go` directive and CI `setup-go`); grpc
1.83.

### Upgrade checklist

1. `go get github.com/charlesng35/shellcn/sdk@v0.2.0 && go mod tidy`.
2. Fix the compile errors listed under "Breaking: Go API".
3. Run your manifest test (`plugintest.ValidatePlugin`); fix what the stricter
   validation reports (see "Breaking: manifest validation").
4. Review the behaviour changes, then adopt the new APIs where they replace
   hand-written code.

### Breaking: wire protocol

| Before (v0.1.26) | After (v0.2.0) |
|---|---|
| `grpcplugin.ProtocolVersion = 1` | `2`. A protocol 1 plugin is refused: `plugin "x" (shellcn-plugin-x) was built with ShellCN SDK v0.1.26 (plugin protocol 1); this gateway requires plugin protocol 2 (SDK v0.2.0 or later). Rebuild it against the current SDK or install a release made for this gateway.` Marketplace index entries must carry `protocolVersion: 2`. |
| `plugin.CurrentAPIVersion = 1` | `2`. Plugins that set `APIVersion: plugin.CurrentAPIVersion` only recompile; a literal `1` must change. |
| Errors crossed as `status.Error(code, text)`; `ErrTooLarge` and `ErrAlreadyExists` had no code (HTTP 500, message hidden); `ErrConflict` came back as `AlreadyExists`; timeouts and cancellations lost their 504/499 | One map in `grpcplugin/errors.go`: every class (`canceled`, `deadline_exceeded`, `invalid_input`, `not_found`, `unauthorized`, `forbidden`, `already_exists`, `conflict`, `unavailable`, `not_supported`, `too_large`) has its own code and travels in a `pluginv1.ErrorDetail`, together with a `ValidationError`'s field errors and an `UntrustedError`'s trust challenge. The gateway answers with the same status and message as for a built-in plugin. |
| `ConfigChecker`, `ConfigProber`/`Field.Probe` and `UntrustedError` worked only for built-in plugins; an external plugin declaring a `Field.Probe` was refused at registration | They work for external plugins: the manifest declares the capabilities, the host exposes exactly those, and new `CheckConfig`/`ProbeConfig` RPCs carry them. A probe dials its target through the gateway like a session. |
| A session always looked like an HTTP proxy to the gateway | Only a session that implements `plugin.HTTPProxy` is one (502 became the built-in 501). |

### Breaking: Go API

| Before | After |
|---|---|
| `ConfigChecker.CheckConfig(config map[string]any) []FieldError` | `CheckConfig(ctx context.Context, config map[string]any) ([]FieldError, error)`. Return `nil, nil` when the config passes; an error fails the save as a whole. |
| `plugin.CopyTerminalInput(ch, client)` next to `go io.Copy(client, ch)` | Removed: it consumed the panel's pause/resume frames without gating output. `return plugin.ServeTerminal(client, ch)`, or `NewTerminalBridge(client, resize)` with `Output()` and `CopyInput(w)` for an upstream that is not a `Channel`. When input ends first, `ServeTerminal` now calls `CloseWrite` on the channel (if it has one) and drains output for up to `TerminalDrainGrace` (2 s). |
| `NeedsTypedConfirm(a ProjectedAction) bool` | `NeedsTypedConfirm(a ProjectedAction, input map[string]any) bool` (pass `nil` when the action has no input). |
| `RedactResult(result, keys []string)` | `RedactResult(result, rt.Redaction())`. |
| `RedactedKeys(routes)` + `EchoesRedactedValue(body, keys)` | `EchoesRedactedValue(body, plugin.RedactionOf(routes))`. |
| `plugin.WebProxyCapabilitySameOrigin` | Removed. Proxied apps run on their own isolated origin; validation rejects `"same_origin"`. |
| `RemoteDesktopConfig.Audio` | Removed. `ViewOnlyField` names a bool config field that makes the plugin drop input. |
| `Schema.ValidateValues` returned the first error as plain text | Returns `*ValidationError` with every `FieldError`. Match with `errors.Is(err, plugin.ErrInvalidInput)` or `plugin.FieldErrorsFrom(err)`, never on the text. |

### Breaking: manifest validation

A binary that compiles can still be refused at registration; the gateway runs
the validation of its own SDK on every plugin.

| Rule | Before | After |
|---|---|---|
| File browser upload cap | `FileUploadConfig{RouteID: ..., FieldName: "files"}` | `MaxBytes` between 1 byte and 128 MiB (`plugin.MaxUploadBytes`) whenever `RouteID` is set. |
| Redacted detail fields | `ObjectDetailField{Redacted: true}` with a placeholder from the handler | Return the real value; the source route must redact the key (`Route.Redact` or `Route.RedactWhen`). Optional `Reveal` names a `GET`, `RiskPrivileged`, `RevealsSecret` route returning `{"value": ...}`. A redacting route feeds only read-only panels, never a stream. |
| Portable regex validators | `^[^\s\x00]{1,250}$` | No `\s`/`\S`, inline flags, `(?P<..>)`, `\A`, `\z`, `\Q..\E`, `\p{..}`, POSIX classes or `\x{..}`: write `[^\x00-\x20\x7f]` or `[ \t\r\n\f\v]`. |
| `Route.Critical` | any risk | Only on `RiskDestructive` routes. |
| `Route.CriticalWhen` (new) | n/a | Only on destructive routes, never with `Critical`, needs an `Input` and may only reference its fields. |
| Action `Label` | could be empty | Required. |
| Confirm templates (`Target`, `ConfirmPhrase`, `ConfirmText`) | unchecked, or only `${record.*}`/`${resource.*}` | Tokens are `${record.<field>}`, `${resource.<kind\|scope\|namespace\|name\|uid>}`, `${panel.<same keys>}`, `${input.<Input field>}` and `${connection.<id\|name\|protocol>}`; `ConfirmText` is now checked too. |
| Redact paths | dot-separated keys | The same, and the last segment may be a glob (`config.*password*`); a `RedactWhen` rule needs a field and a condition. |
| Graph layout | any string | `""`, `grid`, `lr`, `tb` or `manual`; `expandRouteId` must be a readable route. |
| Code editor `OriginalKey` | n/a | Must not collide with the save body key, `force` or `DryRunKey`. |
| KV member routes, query-editor control option sources | n/a | Must reference existing routes of the right method. |
| Field probes | n/a | `Field.Probe` only on top-level connection fields, with a label and non-secret `Target` keys; the plugin must implement `ConfigProber` (built-in or external alike). |
| `OptionValue`/`OptionLabel` | n/a | Only together with `OptionsSource`. |

### Behaviour changes (no compile error)

- **Typed confirmation.** `RiskPrivileged` routes and critical routes make the
  user type a phrase, except actions that only open a dock or dialog panel,
  open a URL or type into a terminal. The default phrase is the resource name,
  then the record's `ref.name`/`id`/`uid`/`_id`/`name`/`key`. A literal
  `ConfirmPhrase` now also works on a toolbar action with no target (it was
  ignored before and the dialog fell back to an untyped confirm).
- **Logs streams are guarded** wherever the handler runs (in the plugin process
  for external plugins): a `0x1e` at the start of a source line is dropped and
  only `WriteLogNotice` emits a notice line. Every loaded plugin is on protocol
  2, so no stream reaches the browser unguarded.
- **Validation semantics** match the browser: `eq`/`in` compare canonical
  strings (`22` equals `"22"`), `min`/`max` on strings count code points, an
  unknown nested object key is an error, whitespace-only strings are empty.
- **Terminal panel** sends `pause`/`resume` frames and clamps sizes to 1000.
- **Sorting.** `rc.Page()` reads every repeated `sort` param into
  `PageRequest.Sort` (up to `MaxSortKeys`, 8; more is a 400), and `SortRows`
  orders by all of them; it used to keep only the first.
- **Errors.** `ErrTooLarge` maps to HTTP 413. `UserMessage(err)` strips the
  classification prefixes for display. External plugin errors keep their exact
  message (no doubled `not found: not found:` prefix).

### New APIs

| Area | Use |
|---|---|
| Conditional criticality | `Route{Risk: RiskDestructive, Input: ..., CriticalWhen: &plugin.Condition{AnyOf: []plugin.Rule{{Field: "all", Op: plugin.OpEq, Value: true}, {Field: "selector", Op: plugin.OpEmpty}}}}` replaces a split into a critical and a non-critical route. `Route.IsCritical(input)` and `Condition.Matches(values)` evaluate it. |
| Confirm templates | `Action{Target: "${record.name} in ${panel.name}", ConfirmPhrase: "${input.selector}", ConfirmText: "Delete every series matching ${input.selector} on ${connection.name}?"}`. `${resource.*}` is the object the action targets (the row's `ref` on a row action); `${panel.*}` is the resource the panel shows, also usable in action params and bodies. |
| Redaction | `Route.Redact: []string{"config.*password*", "auth.token"}` (glob over key names in the last segment); `Route.RedactWhen: []plugin.RedactWhen{{Field: "value", When: plugin.Condition{AnyOf: []plugin.Rule{{Field: "name", Op: plugin.OpContains, Value: "password"}, {Field: "sensitive", Op: plugin.OpEq, Value: true}}}}}` for name/value rows. Replaces masking inside handlers. |
| Logs lines | `plugin.WriteLogLine(client, plugin.LogLine{Source: pod, At: ts, Text: msg})` writes `[source] <RFC 3339> text` with line breaks escaped, the format the viewer parses (instead of JSON `{ts,line}` objects). Notices: `plugin.WriteLogNotice(client, "No messages yet")`. `LogStreamConfig{Since: true, Tail: true}` when the source honours `since`/`tail`. |
| Config | `cfg.BoolOr("read_only", true)` for toggles that default to on; `cfg.Bool("tls")` instead of `cfg.Config["tls"].(bool)`. |
| Config checks, probes, trust | `CheckConfig(ctx, config)`, `ProbeConfig(ctx, req)` with `Field.Probe`, and `&plugin.UntrustedError{Challenge: plugin.TrustChallenge{Field: "tls_fingerprint", Value: fp, Kind: "certificate"}}` for trust-on-first-use, now for external plugins too. |
| Metrics | `plugin.ServeMetrics(rc, client, interval, sample)` stamps `ts` at sample start and backs off on errors; `CounterRates` with `RatePair` for per-second rates; `WarnAt`/`CriticalAt` thresholds. |
| Table data | `PageRows(rc, rows, defaultSort...)` (filter, multi-sort and page in memory), `QueryRows`, `SliceRows`, `OffsetCursor`, `WhereRows`, `CompareCells`, `ColumnFilter`/`ParseColumnFilter`, `Column.Filterable`, `PageRequest.Where`, `TableConfig.MenuActionIDs`, `TableConfig.SQLCopy`. |
| Panels | `PanelDocument` + `DocumentConfig`; `QueryEditorConfig{Controls, RunAtCursor, Explain}`; `CodeEditorConfig.OriginalKey` (409 on a concurrent change, `force` overrides); `KVConfig.Members*RouteID`; `GraphLayoutLR`/`TB`; `RemoteDesktopConfig.ViewOnlyField`; `ObjectDetailField.Reveal`; `Field.OptionValue`/`OptionLabel`. |
| Tests | `plugintest.OpenStream(t, rc, handler)` with `Send`/`Next`/`Request` instead of hand-written pipes. |
| webproxy (in-process) | `ClientIP`, `ClientHost`, `ClientProto`, `SetTrustedProxies`, `StripGatewayCookies`, `DropGatewaySetCookies`. |

### Not in this release

- Partial-string masking (URL userinfo), `Reveal` for table cells, show-once
  responses for created keys and tokens, and column-pattern masking for query
  results stay plugin-side.
- `Since` takes a duration or time only (no cursor), and there is no shared
  `tail` helper.
- Metric thresholds assume higher is worse.
