# ShellCN changelog

Gateway changes that need action when upgrading. The plugin SDK has its own
changelog in `sdk/CHANGELOG.md`.

## Unreleased

- **Prometheus scraping moves to a dedicated listener.** `/metrics` is served
  without credentials only on `server.metrics_addr`, by default `127.0.0.1` on
  the server port + 2 (`127.0.0.1:8083` for the default `:8081`). The main
  listener answers `/metrics` only with `Authorization: Bearer
  <server.metrics_token>` and otherwise returns 401; it no longer admits
  loopback or forwarded addresses, which a same-host reverse proxy made
  spoofable.
  - A Prometheus on the same host: point the scrape target at the metrics
    listener, e.g. `targets: ["127.0.0.1:8083"]`.
  - A remote Prometheus: set `server.metrics_token` (or
    `SHELLCN_SERVER_METRICS_TOKEN`, or `server.metrics_token_file`) and add
    `authorization: { type: Bearer, credentials_file: /path/to/token }` to the
    scrape job against the main listener.
  - Set `server.metrics_addr: ""` to turn the listener off, or a `host:port` to
    bind elsewhere.
- **Client addresses behind proxies.** The address recorded in audit entries
  and used by the login rate limit is now the first untrusted hop counted from
  the right of `X-Forwarded-For` (then `Forwarded`, then `X-Real-IP`), not the
  leftmost one, which the client can write.
