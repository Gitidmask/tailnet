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
`<dataDir>\config.json`. Tailscale state: `<dataDir>\state` unless `config.stateDir` is set.

### Headless CLI and session file

After the control listener is ready and before emitting `TAILNET_READY`, the core atomically writes
`<dataDir>\control.session.json` with mode `0600` (best effort):

```json
{"control":"127.0.0.1:54321","token":"..."}
```

The session file is removed on normal shutdown. A missing or stale file must produce a clear CLI
error; the token must never be printed by the core or CLI.

- `tailnet-core.exe status [--data-dir DIR]` sends `GET /api/status` with
  `Authorization: Bearer <token>` and writes the API JSON to stdout on 2xx.
- `tailnet-core.exe logout [--data-dir DIR]` sends `POST /api/logout` the same way and writes the
  API JSON to stdout on 2xx.
- `--data-dir` defaults through `TAILNET_DATA_DIR` and `%APPDATA%\tailnet` using the same
  resolution as service mode. CLI requests use the session loopback address, do not follow
  redirects or environment proxies, and have bounded timeouts.
- Non-2xx responses, connection failures, malformed responses, and missing/stale sessions write a
  readable message to stderr and exit nonzero. JSON error messages (for example `409` from
  `logout`) are extracted from the API `{"error":"..."}` body.
- Service mode `TAILNET_READY` output and behavior are unchanged.

The core takes an exclusive process-lifetime lock at `<stateDir>\tailnet-core.lock` before starting
the control API or runtime. A second core for the same state directory reports a clear error and
exits nonzero without modifying existing state. `tailnet-core.log` rotates to
`tailnet-core.log.old` when it exceeds 10 MiB (one old file retained). Config/state files use
0600 permissions and directories 0700 on a best-effort basis. `authKey`, the control token, proxy
passwords, and password-file contents must never appear in stdout, stderr, logs, or error strings.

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

- `interfaceName`: required to run. Empty means `unconfigured` (control API only; no proxy, no
  tsnet). Must name an existing, up, non-loopback-capable Windows interface.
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
- `authKey` is never logged. Logout clears it in the saved config so a later start does not reuse it.
- Config writes are atomic (temp file then rename).

## Control API

Loopback HTTP on `--control-listen` (default `127.0.0.1:0`). Every `/api/*` request needs
`Authorization: Bearer <token>` (401 otherwise). Requests with any `Origin` header get 403. `Host`
must be `127.0.0.1:<port>`, `localhost:<port>`, or `[::1]:<port>` (403 otherwise). Body limit 1 MiB.
JSON errors are `{"error":"message"}` with status 400 (validation), 401, 403, 404, 409 (state),
500, or 502 (dial/upstream).

The control API is loopback-only and may return secret config fields in authenticated payloads so
the local UI can edit them. Those values must never be logged.

### `GET /api/health`

Requires bearer auth. The control API returns 200 whenever it is reachable:

```json
{
  "ok": true,
  "version": "0.1.0",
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
  "proxy": {
    "listening": false,
    "address": "127.0.0.1:7891",
    "protocols": ["http", "socks5"],
    "error": ""
  },
  "interface": {"name": "", "index": 0, "available": false, "error": ""},
  "dataDir": "",
  "configPath": "",
  "version": "0.1.0"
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

### `GET /api/settings`

`200 {"config": {...}, "dataDir": "...", "configPath": "..."}`

### `PUT /api/settings`

Body: partial top-level config fields. Validate syntax (400 on error), merge, save, apply. If present,
`forwards` and `proxyAuth` replace their entire arrays/objects rather than merging nested fields.

- Only `allowPublic` changed: update policy in place.
- Only `listenAddr` changed: rebind proxy.
- Only `forwards` changed: rebuild port-forward listeners without restarting tsnet.
- Only `proxyAuth` changed: re-read and apply credentials in place. If a password file cannot be
  read, fail closed (close the proxy) and put the error in `status.proxy.error`.
- Any runtime field changed (`interfaceName`, `hostname`, `authKey`, `controlUrl`, `stateDir`,
  `acceptRoutes`, `exitNode`, `exitNodeAllowLanAccess`, `ephemeral`): restart tsnet.
- Runtime bind failures (missing interface, port in use) are reflected in `status.error`, not
  rejected by PUT.

`200 {"status": <status>}`

### `POST /api/login`

Start interactive login (`StartLoginInteractive`). `200 {"ok":true}`; `409` when not running or
unconfigured.

### `POST /api/logout`

Log out, clear saved `authKey`, `200 {"ok":true}`; `409` when not running or unconfigured.

### `POST /api/exit-node`

`{"exitNode":"peer-or-empty"}` saves the setting and applies exit-node prefs when running
(empty clears the exit node). `200 {"status": <status>}`; 400 for invalid values.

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

- `tsnet.Server{Dir, Hostname, AuthKey, ControlURL, Ephemeral}` with:
  - `SystemDialer` = `net.Dialer.DialContext` with Windows interface control.
  - `SystemPacketListener` = `net.ListenConfig.ListenPacket` with the same interface control.
  - `LookupHook` = `net.Resolver{PreferGo: true, Dial: bound dialer}` so DNS also stays on the
    selected interface.
  - `envknob.SetNoLogsNoSupport()`; logs go to the log file, never stdout.
- Resource ceiling: when `GOMEMLIMIT` is unset, the core applies a 512 MiB Go memory limit and
  logs it; a user-set `GOMEMLIMIT` environment variable overrides the default. `GOGC` is unchanged.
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
  error banner; poll 1 s without overlapping requests.
- Devices: online/offline sections, hostname/OS/addresses, relay/direct, latency ping per peer,
  “ping all” with bounded concurrency/cancel, optional rx/tx/lastSeen, and exit-node dropdown only
  listing `exitNodeOption=true` peers plus clear/manual fallback.
- Settings: interface selector with refresh, listen address, allow public, accept routes, exit node,
  hostname, auth key, control URL, ephemeral, TCP forwards editor, proxy-auth switch/user/password
  (with visibility toggle and optional password-file hint), “use default interface”, and open
  log/config directory actions; Save applies via `PUT /api/settings`; errors shown. Desktop options
  include launch at login (HKCU Run), start minimized to tray, and remembered clamped window
  geometry.
- First launch with no interface selected: open on Settings or show a banner directing selection.
- All network/file/process actions are asynchronous with loading/disabled/error states. At the
  minimum 920x640 window, pages scroll and never overflow.
