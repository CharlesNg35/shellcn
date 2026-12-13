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
    bind elsewhere. When the derived port is taken (or is `proxy.addr`'s), the
    listener is skipped with a warning; an explicit address must bind. A
    non-loopback listener asks for the token when one is set.
- **Only a proxy on this host is trusted by default.** `server.trusted_proxies`
  used to default to loopback plus every private and link-local network, so any
  LAN or docker-bridge client could set the address it was logged and rate
  limited under. The default is now loopback only. **If your reverse proxy runs
  in another container or on another machine, list it**, e.g.
  `trusted_proxies: ["172.18.0.0/16"]`; otherwise ShellCN treats requests as
  plain HTTP from the proxy (cookies lose `Secure`, links use `http://`) and
  every user shares the proxy's address.
- **Client addresses behind proxies.** The address recorded in audit entries
  and used by the login rate limit comes from one header,
  `server.client_ip_header` (`x-forwarded-for` by default, `forwarded` or
  `x-real-ip`), walked from the right to the first untrusted hop; a chain of
  only trusted hops gives the deepest one. It used to take the leftmost value,
  which the client can write, and fell back across headers, so an nginx that
  only sets `X-Real-IP` passed a client's own `X-Forwarded-For` through.
  Behind HAProxy's `option forwarded`, set `client_ip_header: forwarded`.
  IPv4-mapped IPv6 addresses are now recorded as IPv4.
- **Sign-in lockout per account.** Ten failed passwords for one account within
  15 minutes lock its sign-in for 30 seconds, doubling with each further
  lockout up to 15 minutes, whatever address the attempts come from. The
  backoff starts over only after 15 quiet minutes past the last lockout. Every
  attempt counts against its folded spelling (accents, width, case, invisible
  characters and outer spaces folded away), whether or not the account exists,
  so the lockout does not reveal which accounts exist; a name the database
  resolves (MySQL's default collation matches more spellings, such as `đ` for
  `d` or `æ` for `ae`, which the fold also maps) also counts against that
  account, and either one being locked refuses the login. Lockouts are audited (`auth.login.locked`).
  An admin lifts one early with **Unlock sign-in** on the Users page (or
  `POST /api/admin/users/{id}/unlock-login`, audited as `user.login.unlock`).
  The state is held in memory per instance: restarting ShellCN clears every
  lockout, which is the recovery when the only admin is locked out, and each
  instance of a multi-instance deployment keeps its own count (as does the
  per-address limit), so N instances allow N times the guesses.
