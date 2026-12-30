# tailnet v0.1 contract

Windows-first userspace Tailscale proxy. No mihomo, Clash, TUN adapter, or system proxy changes.
GPL-3.0.

## Processes

- `tailnet.exe` — Flutter desktop UI. Owns the window, tray icon, and sidecar lifecycle.
- `tailnet-core.exe` — Go service. Owns `tsnet.Server`, interface binding, the loopback HTTP/SOCKS5
  proxy, TCP forwards, and the loopback control API. It uses the console subsystem so
  `tailnet-core.exe status` / `logout` work directly from a terminal.
- `tailnet-core-launcher.exe` — Windows GUI-subsystem helper shipped beside `tailnet-core.exe`.
  The UI launches it instead of opening a console window; it starts the sibling `tailnet-core.exe`
  with `CREATE_NO_WINDOW`, inherits its stdout/stderr pipes, waits for it, propagates its exit code,
  and assigns it to a kill-on-close Job Object so terminating the helper cannot orphan the core.

The UI resolves `tailnet-core.exe` from the same directory as `tailnet.exe` (override with
`TAILNET_CORE_PATH`), prefers the sibling `tailnet-core-launcher.exe` when present, creates a random
control token, sets `TAILNET_CONTROL_TOKEN`, and passes `--control-listen 127.0.0.1:0`. The core
starts its control API first, writes exactly one line to stdout:

```text
TAILNET_READY {"control":"127.0.0.1:54321","proxy":"127.0.0.1:7891"}
```

All later logs go to stderr and `<dataDir>\tailnet-core.log`, never stdout. The UI reads stdout until
that prefix appears (20 s timeout), then polls `GET /api/status` every 1000 ms. On exit the UI sends
`POST /api/shutdown`, waits up to 3 s, then terminates the recorded process if needed.

Data directory: `%APPDATA%\tailnet` (override with `--data-dir` or `TAILNET_DATA_DIR`). Config:
`<dataDir>\config.json` (encrypted envelope; see Security at rest). Tailscale state directory:
`<dataDir>\state` unless `config.stateDir` is set; its identity store is
`<stateDir>\tailscaled.state` (encrypted envelope). Other files that `tsnet` writes under
`<stateDir>` are not encrypted by this layer.

### Headless CLI and session file

After the control listener is ready and before emitting `TAILNET_READY`, the core atomically writes
`<dataDir>\control.session.json` as a `tailnet-sealed-v1` envelope (purpose `control-session`,
mode `0600` best effort). Its decrypted payload is:

```json
{"control":"127.0.0.1:54321","token":"..."}
```

Plaintext or malformed session files are rejected fail-closed. The session file is removed on
normal shutdown. A missing, corrupt, or stale file must produce a clear CLI error; the token must
never be printed by the core or CLI.

- `tailnet-core.exe status [--data-dir DIR]` sends `GET /api/status` with
  `Authorization: Bearer <token>` and writes the API JSON to stdout on 2xx.
- `tailnet-core.exe logout [--data-dir DIR]` reads the administrator password from stdin (no echo
  on a TTY; otherwise one line), calls `POST /api/admin/unlock` for a short-lived admin token, then
  sends `POST /api/logout` with both `Authorization: Bearer <token>` and
  `X-Tailnet-Admin-Token`, and writes the API JSON to stdout on 2xx. The password is never accepted
  as an argument or written to disk.
- `--data-dir` defaults through `TAILNET_DATA_DIR` and `%APPDATA%\tailnet` using the same
  resolution as service mode. CLI requests use the session loopback address, do not follow
  redirects or environment proxies, and have bounded timeouts.
- Non-2xx responses, connection failures, malformed responses, and missing/stale sessions write a
  readable message to stderr and exit nonzero. JSON error messages (for example `403`/`429` from
  admin unlock or `409` from `logout`) are extracted from the API `{"error":"..."}` body.
- Service mode `TAILNET_READY` output and behavior are unchanged.

The core takes an exclusive process-lifetime lock at `<stateDir>\tailnet-core.lock` before starting
the control API or runtime. A second core for the same state directory reports a clear error and
exits nonzero without modifying existing state. `tailnet-core.log` rotates to
`tailnet-core.log.old` when it exceeds 10 MiB (one old file retained). Config/state files use
0600 permissions and directories 0700 on a best-effort basis. `authKey`, the control token, admin
passwords/tokens, proxy passwords, and password-file contents must never appear in stdout, stderr,
logs, or error strings.

## Config

```json
{
  "interfaceName": "",
  "listenAddr": "127.0.0.1:7891",
  "hostname": "",
  "authKey": "",
  "controlUrl": "",
  "stateDir": "",
  "acceptRoutes": false,
  "exitNode": "",
  "exitNodeAllowLanAccess": true,
  "ephemeral": false,
  "allowPublic": false,
  "forwards": [],
  "proxyAuth": {
    "username": "",
    "password": "",
    "passwordFile": ""
  }
}
```

- `interfaceName`: single-select allowlist entry and required to run. Empty means `unconfigured`
  (control API only; no proxy, no tsnet) and all interfaces are treated as blacklisted/fail-closed.
  Non-empty must name the only allowed Windows interface; every other interface is treated as
  blacklisted. It must exist, be up, be non-loopback, and have a non-loopback unicast address.
  TCP, UDP, DNS, control/DERP, proxy, and forward egress are bound to this interface only. If the
  interface is missing or down, its name does not match the selected name, or its index changes,
  runtime/proxy stop and fail closed without falling back to another interface. UDP packet
  listeners bind to the selected interface's address and multicast egress is pinned to that
  interface.
- `listenAddr`: loopback only (`127.0.0.1`, `localhost`, `::1`), explicit port `1..65535`.
- `controlUrl`: empty or absolute `http`/`https` URL with a host.
- `allowPublic`: default `false`. When false only destinations that `tsnet` routes via Tailscale
  are allowed (tailnet IPs, MagicDNS names, accepted subnet routes, and exit-node routes). When
  true, non-tailnet destinations are also dialed through the bound interface.
- `forwards`: default `[]`, at most 64 rules. Each rule is
  `{"listen":"127.0.0.1:5432","target":"db.tailnet:5432"}`. `listen` must be loopback
  (`127.0.0.1`, `localhost`, or `::1`) with an explicit port 1..65535 and must not duplicate
  another forward or the normalized `listenAddr`. `target` must be a syntactically valid
  `host:port` with an explicit port and no scheme, path, userinfo, or whitespace. Target policy is
  enforced when a connection is dialed.
- `proxyAuth`: default all empty (disabled). When enabled, `username` must be non-empty and exactly
  one of `password` or `passwordFile` must be non-empty. `username` and `password` are at most 255
  bytes. `passwordFile` may be absolute or relative to the directory containing `config.json`,
  is limited to 4096 bytes, and has only one trailing CRLF/LF removed; an empty or unreadable
  file is an error. Credentials are compared in constant time.
- `authKey` and `proxyAuth.password` are stored only inside the encrypted config; control API and
  CLI output redact them, and logs must never contain them. Logout clears saved `authKey` so a
  later start does not reuse it.
- Config writes use the authenticated envelope and atomic replace described under Security at rest.

## Security at rest

Secret-bearing files under `<dataDir>` use the `tailnet-sealed-v1` envelope: AES-256-GCM with a
fresh 12-byte nonce and JSON fields `format`, `version` (`1`), `algorithm` (`AES-256-GCM`),
`purpose`, `nonce`, and `ciphertext`. GCM AAD binds format, version, algorithm, purpose, and the
canonical absolute file path (case-insensitive on Windows), so ciphertext copied to another path or
used for another purpose fails authentication. Writes use a same-directory temporary file, `fsync`,
atomic rename, and `0600` best-effort permissions.

- **Master key**: `<dataDir>\vault.key` stores a random 32-byte master key and the
  `securityConfigured` marker inside a Windows DPAPI-protected payload (`CurrentUser`,
  `CRYPTPROTECT_UI_FORBIDDEN`, so no UI prompt is shown). Per-purpose 32-byte keys are derived with
  HMAC-SHA256. Non-Windows builds use a compile/test-only protector and must not be treated as a
  production security boundary.
- **Encrypted files**: `config.json` (purpose `config`), `security.json` (purpose `security`),
  `control.session.json` (purpose `control-session`), and `<stateDir>\tailscaled.state` (key
  derived for `state`, envelope purpose `tailscale-state`) are sealed. `security.json` contains an
  Argon2id password hash, never a plaintext password. The core uses the DPAPI-unlocked vault to
  decrypt config, security data, and state automatically, so normal startup and launch-at-login do
  not prompt for the administrator password; CLI commands decrypt `control.session.json` through
  the same vault.
- **Legacy migration**: on service startup under the single-instance lock, and only when no
  pre-existing vault key exists, an existing plaintext `config.json` or `tailscaled.state` is first
  written to an encrypted `<file>.v1.bak` envelope (same purpose, backup path in AAD) and then
  atomically replaced with the encrypted file. Once a vault exists, plaintext config/state is
  rejected (`ErrPlaintextRejected` or authentication failure) instead of being migrated. A missing
  or unreadable `vault.key` while encrypted config exists prevents startup; encrypted config or
  state that cannot be authenticated blocks runtime startup with a fail-closed config error.
- **Administrator security state**: `security.json` holds the Argon2id hash (default 64 MiB,
  3 passes, 4 threads, 16-byte random salt) and is paired with the DPAPI-protected
  `securityConfigured` marker in `vault.key`. If `security.json` is deleted or corrupted while
  that marker is set, loading administrator security fails closed instead of silently disabling
  the password. If neither file exists, the first sensitive action sets up a password.
- **Secrets in responses and logs**: API responses replace `config.authKey` and
  `config.proxyAuth.password` with `""` and report presence via
  `secrets: {"authKeySet": bool, "proxyPasswordSet": bool}`. `tailnet-core.exe status` recursively
  redacts token/secret-key fields. Logs must never record authKey, tokens, proxy passwords, or
  password-file contents.
- **Forgotten-password recovery**: `POST /api/admin/reset` with exact `{"confirm":"RESET"}` stops
  the runtime and removes `<configPath>`, `<configPath>.v1.bak`, `<dataDir>\security.json`,
  `<stateDir>\tailscaled.state`, `<stateDir>\tailscaled.state.v1.bak`, and
  `<stateDir>\tailscaled.log.conf`, then clears saved config to defaults and clears the administrator
  password and in-memory admin sessions. It preserves `vault.key`, rotation logs,
  `ui-preferences.json`, and other non-identity `tsnet` files. The user must set an administrator
  password again and re-enter Tailnet credentials/state. `/api/admin/reset` and bootstrap
  `/api/admin/setup` intentionally require the core bearer token but not an existing admin token so
  recovery and first setup remain possible. Because `interfaceName` is the sole allowlist entry,
  clearing config leaves the allowlist empty: all interfaces remain blacklisted and the runtime
  stays unconfigured/fail-closed until the user explicitly selects an allowed interface again.
- **Boundary**: this at-rest protection is scoped to the current Windows user. A process running as
  the same user (or an administrator) that can call DPAPI, run `tailnet-core.exe`, read process
  memory, or reverse engineer the client may bypass the application-layer guard; this is not
  separate-user isolation or OS-level anti-tamper. Auxiliary caches that `tsnet` writes under the
  state directory are outside this encryption layer; the `ipn.StateStore` identity file is covered.
  The interface allowlist is enforced inside the `tailnet-core`/`tailnet` processes only. It does
  not install OS firewall/WFP rules and does not prevent other processes (including
  `tailscaled.exe`, browsers, or other Tailscale clients) from using unselected interfaces.

## Control API

Loopback HTTP on `--control-listen` (default `127.0.0.1:0`). Every `/api/*` request needs
`Authorization: Bearer <token>` (401 otherwise). Requests with any `Origin` header get 403. `Host`
must be `127.0.0.1:<port>`, `localhost:<port>`, or `[::1]:<port>` (403 otherwise). Body limit 1 MiB.
JSON errors are `{"error":"message"}` with status 400 (validation), 401, 403 (host/origin or missing
admin authorization), 404, 409 (state), 429 (password rate limit), 500, 502 (dial/upstream), or
503 (security unavailable).

Sensitive mutations — `PUT /api/settings`, `POST /api/logout`, and `POST /api/exit-node` — also
require `X-Tailnet-Admin-Token`. The token is issued only by `POST /api/admin/setup` or
`POST /api/admin/unlock`, is a random 32-byte value held only in core memory, expires after 5
minutes, and at most 32 unexpired sessions are retained. Missing, invalid, or expired admin tokens
return 403. Read endpoints, `/api/login`, `/api/ping`, `/api/shutdown`, and the bootstrap/recovery
endpoints (`/api/security`, `/api/admin/setup`, `/api/admin/unlock`, `/api/admin/reset`) require
only the core bearer token. Responses never contain `authKey` or proxy passwords.

### `GET /api/health`

Requires bearer auth. The control API returns 200 whenever it is reachable:

```json
{
  "ok": true,
  "version": "0.1.2",
  "state": "running",
  "online": true,
  "interfaceAvailable": true,
  "proxyListening": true,
  "protocols": ["http", "socks5"],
  "forwardsListening": 0,
  "forwardsTotal": 0,
  "error": "",
  "memory": {
    "allocBytes": 12345678,
    "heapAllocBytes": 12345678,
    "sysBytes": 23456789,
    "numGC": 12,
    "limitBytes": 536870912
  }
}
```

`error` merges every non-empty value among `status.error`, `status.proxy.error`, and
`status.interface.error` with `"; "` in that order, without credentials. `ok` is true only when the
status query succeeds, `state != "failed"`, and the merged `error` is empty. If the status query
fails, return `200` with `ok:false`, `state:"unknown"`, and an explanatory `error`. `protocols` is
always a non-null array.

### `GET /api/interfaces`

`200 {"interfaces":[{"name":"WLAN","index":12,"addresses":["192.168.1.20/24"],"up":true,"loopback":false,"default":false}]}`

All OS interfaces. Sort: non-loopback first, up first, then name case-insensitively. `default` is
true only for the interface selected by the current IPv4 default-route lookup (false when
unavailable or on non-Windows platforms).

### `GET /api/status`

```json
{
  "state": "unconfigured",
  "backendState": "",
  "error": "",
  "authUrl": "",
  "hostname": "",
  "addresses": [],
  "magicDnsSuffix": "",
  "online": false,
  "health": [],
  "routes": [],
  "peers": [],
  "exitNode": "",
  "forwards": [],
  "config": { "...": "current config" },
  "secrets": { "authKeySet": false, "proxyPasswordSet": false },
  "proxy": {
    "listening": false,
    "address": "127.0.0.1:7891",
    "protocols": ["http", "socks5"],
    "error": ""
  },
  "interface": {"name": "", "index": 0, "available": false, "error": ""},
  "dataDir": "",
  "configPath": "",
  "version": "0.1.2"
}
```

- `state`: `unconfigured | starting | needs_login | needs_approval | running | stopped | failed`.
- `backendState`: raw tsnet backend state (`NoState`, `NeedsLogin`, `NeedsMachineAuth`,
  `Starting`, `Running`, `Stopped`), empty when no runtime.
- `addresses`: self Tailscale IPs. `routes`: accepted peer subnet routes (deduplicated, sorted,
  excludes invalid, `/0`, Tailscale ranges, link-local, multicast).
- `exitNode`: current configured exit-node selector, mirroring `config.exitNode` (peer name,
  IP, `auto:<expr>`, or empty).
- `forwards`: non-null array in config order. Each item is
  `{"listen":"127.0.0.1:5432","target":"db.tailnet:5432","listening":false,"error":""}`.
- `proxy.protocols`: capability list, always `["http","socks5"]`; both protocols share the single
  loopback listener when listening.
- Peer: `{"id","hostname","os","online","active","direct","peerRelay","relay","relayName",
  "exitNodeOption","exitNode","rxBytes","txBytes","lastSeen","addresses"}`. `id` is the stable node
  ID; `exitNodeOption` means the peer is approved to be an exit node; `exitNode` means it is the
  currently selected exit node; `rxBytes`/`txBytes` are byte counters; `lastSeen` is RFC3339 UTC or
  `""` for zero. `direct` is true when a peer endpoint is present. Sort: online first, hostname
  case-insensitively, then relay.
- `hostname`: live tsnet hostname, falling back to config hostname. `online` is true only in
  `Running`. `error` carries the binding/runtime/proxy failure.
- `interface.available` reflects the selected interface; loss of it fails closed (stop tsnet and
  close the proxy; no fallback to another interface). If the interface name remains available but
  its Windows interface index changes, fail closed and restart against the new index.
- `config` is redacted: `authKey` and `proxyAuth.password` are always `""`. `secrets` reports
  whether those values are stored without disclosing them.

### `GET /api/settings`

`200 {"config":{...},"secrets":{"authKeySet":false,"proxyPasswordSet":false},"dataDir":"...","configPath":"..."}`

`config` is redacted in the same way as `GET /api/status`; `secrets` carries the presence flags.

### `PUT /api/settings`

Requires `X-Tailnet-Admin-Token`. Body: partial top-level config fields. Validate syntax (400 on
error), merge, save, apply. If present, `forwards` and `proxyAuth` replace their entire
arrays/objects rather than merging nested fields. Omitted fields are preserved; an explicitly
present `authKey: ""` clears the saved auth key. For a redacted UI, `proxyAuth` with a non-empty
`username`, empty `password`, and empty `passwordFile` preserves the previously saved proxy
password; otherwise the replacement object is validated as supplied.

- Only `allowPublic` changed: update policy in place.
- Only `listenAddr` changed: rebind proxy.
- Only `forwards` changed: rebuild port-forward listeners without restarting tsnet.
- Only `proxyAuth` changed: re-read and apply credentials in place. If a password file cannot be
  read, fail closed (close the proxy) and put the error in `status.proxy.error`.
- Any runtime field changed (`interfaceName`, `hostname`, `authKey`, `controlUrl`, `stateDir`,
  `acceptRoutes`, `exitNode`, `exitNodeAllowLanAccess`, `ephemeral`): restart tsnet.
- Runtime bind failures (missing interface, port in use) are reflected in `status.error`, not
  rejected by PUT.

`200 {"status": <status>}` where `<status>` uses the same redacted config and `secrets` fields as
`GET /api/status`.

### `GET /api/security`

Requires bearer auth. `200 {"passwordConfigured":false}`. `503` if administrator security is
unavailable.

### `POST /api/admin/setup`

Requires bearer auth; no existing admin token is needed for first setup. Body:
`{"password":"..."}`. The password must be 8–256 bytes and not blank; it is hashed with Argon2id
and stored only inside encrypted `security.json`.

- `200 {"token":"...","expiresAt":"2026-12-30T02:05:00Z"}` — `expiresAt` is RFC3339 UTC; the
  token is the `X-Tailnet-Admin-Token` value for sensitive mutations.
- `400` weak password; `409` administrator password already configured; `503` security unavailable.

### `POST /api/admin/unlock`

Requires bearer auth. Body: `{"password":"..."}`.

- `200 {"token":"...","expiresAt":"..."}` — same short-lived admin token response as setup.
- `409` administrator password is not configured; `403` invalid password; `429` rate limited.
  Five failed attempts trigger a 30-second lockout; a successful unlock resets the failure state.

### `POST /api/admin/reset`

Requires bearer auth; intentionally does not require an existing admin token or password because it
is the forgotten-password recovery path. Body: `{"confirm":"RESET"}` (exact match).

- `200 {"ok":true}` after stopping the runtime and performing the cleanup listed under Security at
  rest. The user must set a new administrator password and re-enter Tailnet credentials/state.
- `400` confirmation is not exactly `RESET`; `503` security unavailable.

### `POST /api/login`

Requires bearer auth only. Start interactive login (`StartLoginInteractive`).
`200 {"ok":true}`; `409` when not running or unconfigured.

### `POST /api/logout`

Requires `X-Tailnet-Admin-Token`. Log out, clear saved `authKey`, `200 {"ok":true}`; `409` when not
running or unconfigured; `403` when administrator authorization is missing or expired.

### `POST /api/exit-node`

Requires `X-Tailnet-Admin-Token`.
`{"exitNode":"peer-or-empty"}` saves the setting and applies exit-node prefs when running
(empty clears the exit node). `200 {"status": <status>}`; `400` for invalid values; `403` when
administrator authorization is missing or expired; `502` when applying prefs to a running backend
fails.

### `POST /api/ping`

`{"address":"100.x.y.z"}` (IP literal only, like FlClash). Response:
`{"latencyMs":12,"direct":true,"peerRelay":"","relay":"","relayName":""}`. `latencyMs >= 1`.
Magically invalid address -> 400; not running -> 409; ping failure -> 502.

### `POST /api/shutdown`

`200 {"ok":true}`, then close proxy, tsnet, and the API listener and exit cleanly.

## Local proxy

Listens on `config.listenAddr`, loopback only. The single TCP listener multiplexes SOCKS5 and HTTP
with `proxymux.SplitSOCKSAndHTTP`. Started only when a runtime is active and bound; closed on
fail-closed stop. Both protocols use the same target policy and dialer.

- `CONNECT host:port`: establish upstream first, reply `HTTP/1.1 200 Connection Established\r\n\r\n`,
  replay any already-buffered bytes, then tunnel bytes bidirectionally (half-close supported where
  available). Missing port defaults to 443.
- Plain HTTP (including `ws://` Upgrade): forward with Go `httputil.ReverseProxy` over an
  `http.Transport` whose `DialContext` uses the tailnet dialer; reuse a shared transport, strip
  `Proxy-Connection` and `Proxy-Authorization`, preserve `Upgrade` and streaming
  (`FlushInterval: -1`). Origin-form proxy requests are rejected with 400; no redirect following.
- SOCKS5: CONNECT supported; UDP/BIND requests are rejected. Authentication is RFC 1929 when proxy
  auth is enabled.
- Proxy authentication: when `proxyAuth` is enabled, HTTP (both CONNECT and plain HTTP) requires
  Basic credentials and returns `407` with `Proxy-Authenticate: Basic realm="tailnet"` when missing
  or wrong. SOCKS5 requires RFC 1929 credentials. Comparisons are constant time; credentials are
  never logged.
- Target policy uses `tsnet` `UserDialPlan`:
  - Resolve `addr` (host:port, default port 80 for plain HTTP).
  - If `viaTailscale` is true, allow and dial the resolved IP:port.
  - If `viaTailscale` is false, allow only when `allowPublic` is true; then dial the resolved
    IP:port through the same tsnet dialer (its system fallback uses the bound interface).
  - Always reject loopback (`127.0.0.0/8`, `::1`), unspecified, multicast, and link-local targets
    with 403. Reject non-tailnet targets with 403 `target not in tailnet` when `allowPublic` is
    false; this includes Plan/resolution failures when `allowPublic=false`. When `allowPublic=true`,
    Plan/dial upstream failures return 502. Dial timeout 30 s.
- TCP forwards: each `forwards` rule listens only on its loopback `listen` address. Each accepted
  TCP connection dials `target` through the same policy dialer; policy denial closes it without
  dialing. All forwards close on fail-closed stop and restart when the runtime recovers. Forward
  status/errors are reported in `status.forwards`. `proxyAuth` applies to the main HTTP/SOCKS5
  listener, not to fixed TCP forwards.

## tsnet runtime

- `tsnet.Server{Dir, Store, Hostname, AuthKey, ControlURL, Ephemeral}` where `Store` is the
  encrypted `securestate.Store` implementing `ipn.StateStore` over `<stateDir>\tailscaled.state`,
  with:
  - `SystemDialer` = `net.Dialer.DialContext` with Windows interface control.
  - `SystemPacketListener` = `net.ListenConfig.ListenPacket` with the same interface control.
  - `LookupHook` = `net.Resolver{PreferGo: true, Dial: bound dialer}` so DNS also stays on the
    selected interface.
  - `envknob.SetNoLogsNoSupport()`; logs go to the log file, never stdout.
- Resource ceiling: when `GOMEMLIMIT` is unset, the core applies a 512 MiB Go memory limit and
  logs it; a user-set `GOMEMLIMIT` environment variable overrides the default. `GOGC` is unchanged.
- Identity persistence: `securestate.Store` loads/verifies the path-bound encrypted
  `tailscaled.state` cache before the backend starts. `Start` refuses a missing store; tampered
  ciphertext, ciphertext copied from another directory, or plaintext state after a vault exists
  fails closed. With no pre-existing vault, legacy plaintext state is migrated once (encrypted
  `.v1.bak` first, then atomic replacement). Writes re-seal the full cache with a fresh nonce and
  atomic replace.
- Interface control on Windows:
  - IPv4: `IP_UNICAST_IF` (31) with interface index in network byte order.
  - IPv6: `IPV6_UNICAST_IF` (31) with interface index in host byte order.
  - Handle `tcp/tcp4/tcp6/udp/udp4/udp6`; fail when the required family bind fails; tolerate a
    disabled IPv6 stack on a dual-stack socket.
- Validate interface before every start and every 1 s while active: exists, `FlagUp`, has a
  non-loopback unicast address. On loss, stop tsnet and close the proxy, report `failed` with an
  error, and retry when the interface returns.
- If the interface name remains but its index changes while active, fail closed, stop the old
  backend/listeners, and restart bound to the new index; never reuse stale bindings.
- Apply prefs after startup and when `Running`: `RouteAll` from `acceptRoutes`, exit node from
  `exitNode` (`SetExitNodeIP` for peer names/IPs, `AutoExitNode` for auto strings, clear when
  empty), and `ExitNodeAllowLANAccess`.
- Status uses `LocalClient.Status`, `CurrentDERPMap`, and peer ping uses `LocalClient.Ping` with
  `tailcfg.PingDisco`; `latencyMs = max(1, round(LatencySeconds*1000))`.

## UI surface (FlClash-style, prism_ui)

Single window with a FlClash-style custom title bar (drag region, logo, minimize/maximize/close),
left navigation (Status, Devices, Settings), `prism_ui` surfaces/colors/superellipse radii, and a
Windows system tray matching FlClash behavior: close hides to tray; tray click/double-click
restores; tray tooltip/icon reflect `unconfigured`/`needs_login`/`running`/`failed`; tray menu shows
current status, Show, Settings, and Quit. Quit stops the sidecar before destroying the window/tray.

- Status: connection state, login button + clickable/copy/open auth URL, `needs_approval`
  guidance, auto-open once while pending and clear pending auth after `running`, logout, self
  addresses, MagicDNS suffix, selected interface, proxy address/protocols, version/health summary,
  error banner; poll 1 s without overlapping requests. Logout requires administrator
  unlock/setup; cancelling leaves the session unchanged.
- Devices: online/offline sections, hostname/OS/addresses, relay/direct, latency ping per peer,
  “ping all” with bounded concurrency/cancel, optional rx/tx/lastSeen, and exit-node dropdown only
  listing `exitNodeOption=true` peers plus clear/manual fallback. Switching the exit node requires
  administrator unlock/setup.
- Settings: interface selector with refresh, listen address, allow public, accept routes, exit node,
  hostname, auth key, control URL, ephemeral, TCP forwards editor, proxy-auth switch/user/password
  (with visibility toggle and optional password-file hint), “use default interface”, and open
  log/config directory actions; Save requires administrator unlock/setup, applies via
  `PUT /api/settings`, and re-prompts once if the admin token expires (`403`). Stored `authKey` and
  proxy password are masked and an empty field means “keep unchanged”. A Security section displays
  the encryption/boundary summary and offers “重置安全数据”, which requires typing `RESET` and
  clears config/password/Tailscale state so Tailnet credentials can be entered again. Desktop
  options include launch at login (HKCU Run), start minimized to tray, and remembered clamped
  window geometry.
- First launch with no interface selected: open on Settings or show a banner directing selection.
- Administrator flow: `GET /api/security` decides whether the first sensitive action opens
  “设置管理员密码” or “管理员解锁”. A valid in-memory admin session skips repeated dialogs until
  its 5-minute expiry. Startup and launch-at-login never prompt and automatically decrypt existing
  config/state with the DPAPI-protected vault key.
- All network/file/process actions are asynchronous with loading/disabled/error states. At the
  minimum 920x640 window, pages scroll and never overflow.
