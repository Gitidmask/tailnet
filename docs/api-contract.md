# tailnet v0.1 contract

Windows-first userspace Tailscale proxy. No mihomo, Clash, TUN adapter, or system proxy changes.
GPL-3.0.

## Processes

- `tailnet.exe` — Flutter desktop UI. Owns the window, tray icon, and sidecar lifecycle.
- `tailnet-core.exe` — Go service. Owns `tsnet.Server`, interface binding, the loopback HTTP/CONNECT
  proxy, and the loopback control API.

The UI launches `tailnet-core.exe` from the same directory as `tailnet.exe` (override with
`TAILNET_CORE_PATH`). It creates a random control token, sets `TAILNET_CONTROL_TOKEN`, and passes
`--control-listen 127.0.0.1:0`. The core starts its control API first, writes exactly one line to
stdout:

```text
TAILNET_READY {"control":"127.0.0.1:54321","proxy":"127.0.0.1:7891"}
```

All later logs go to stderr and `<dataDir>\tailnet-core.log`, never stdout. The UI reads stdout until
that prefix appears (20 s timeout), then polls `GET /api/status` every 1000 ms. On exit the UI sends
`POST /api/shutdown`, waits up to 3 s, then terminates the recorded process if needed.

Data directory: `%APPDATA%\tailnet` (override with `--data-dir` or `TAILNET_DATA_DIR`). Config:
`<dataDir>\config.json`. Tailscale state: `<dataDir>\state` unless `config.stateDir` is set.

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
  "allowPublic": false
}
```

- `interfaceName`: required to run. Empty means `unconfigured` (control API only; no proxy, no
  tsnet). Must name an existing, up, non-loopback-capable Windows interface.
- `listenAddr`: loopback only (`127.0.0.1`, `localhost`, `::1`), explicit port `1..65535`.
- `controlUrl`: empty or absolute `http`/`https` URL with a host.
- `allowPublic`: default `false`. When false only destinations that `tsnet` routes via Tailscale
  are allowed (tailnet IPs, MagicDNS names, accepted subnet routes, and exit-node routes). When
  true, non-tailnet destinations are also dialed through the bound interface.
- `authKey` is never logged. Logout clears it in the saved config so a later start does not reuse it.
- Config writes are atomic (temp file then rename).

## Control API

Loopback HTTP on `--control-listen` (default `127.0.0.1:0`). Every `/api/*` request needs
`Authorization: Bearer <token>` (401 otherwise). Requests with any `Origin` header get 403. `Host`
must be `127.0.0.1:<port>`, `localhost:<port>`, or `[::1]:<port>` (403 otherwise). Body limit 1 MiB.
JSON errors are `{"error":"message"}` with status 400 (validation), 401, 403, 404, 409 (state),
500, or 502 (dial/upstream).

### `GET /api/health`

`200 {"ok":true,"version":"0.1.0"}`

### `GET /api/interfaces`

`200 {"interfaces":[{"name":"WLAN","index":12,"addresses":["192.168.1.20/24"],"up":true,"loopback":false}]}`

All OS interfaces. Sort: non-loopback first, up first, then name case-insensitively.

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
  "config": { "...": "current config" },
  "proxy": {"listening": false, "address": "127.0.0.1:7891", "error": ""},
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
- Peer: `{"hostname","os","online","active","direct","peerRelay","relay","relayName","addresses"}`.
  `direct` is true when a peer endpoint is present. Sort: online first, hostname
  case-insensitively, then relay.
- `hostname`: live tsnet hostname, falling back to config hostname. `online` is true only in
  `Running`. `error` carries the binding/runtime/proxy failure.
- `interface.available` reflects the selected interface; loss of it fails closed (stop tsnet and
  close the proxy; no fallback to another interface).

### `GET /api/settings`

`200 {"config": {...}, "dataDir": "...", "configPath": "..."}`

### `PUT /api/settings`

Body: partial config fields. Validate syntax (400 on error), merge, save, apply:

- Only `allowPublic` changed: update policy in place.
- Only `listenAddr` changed: rebind proxy.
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

Listens on `config.listenAddr`, loopback only, no client auth. Started only when a runtime is active
and bound; closed on fail-closed stop.

- `CONNECT host:port`: establish upstream first, reply `HTTP/1.1 200 Connection Established\r\n\r\n`,
  then tunnel bytes bidirectionally (half-close supported where available).
- Plain HTTP (including `ws://` Upgrade): forward with Go `httputil.ReverseProxy` over an
  `http.Transport` whose `DialContext` uses the tailnet dialer; strip `Proxy-Connection`; preserve
  `Upgrade` and streaming (`FlushInterval: -1`). No redirect following.
- Target policy uses `tsnet` `UserDialPlan`:
  - Resolve `addr` (host:port, default port 80 for plain HTTP).
  - If `viaTailscale` is true, allow and dial the resolved IP:port.
  - If `viaTailscale` is false, allow only when `allowPublic` is true; then dial the resolved
    IP:port through the same tsnet dialer (its system fallback uses the bound interface).
  - Always reject loopback (`127.0.0.0/8`, `::1`), unspecified, multicast, and link-local targets
    with 403. Reject non-tailnet targets with 403 `target not in tailnet` when `allowPublic` is
    false.
  - Dial timeout 30 s. Upstream failures return 502; policy denials return 403.

## tsnet runtime

- `tsnet.Server{Dir, Hostname, AuthKey, ControlURL, Ephemeral}` with:
  - `SystemDialer` = `net.Dialer.DialContext` with Windows interface control.
  - `SystemPacketListener` = `net.ListenConfig.ListenPacket` with the same interface control.
  - `LookupHook` = `net.Resolver{PreferGo: true, Dial: bound dialer}` so DNS also stays on the
    selected interface.
  - `envknob.SetNoLogsNoSupport()`; logs go to the log file, never stdout.
- Interface control on Windows:
  - IPv4: `IP_UNICAST_IF` (31) with interface index in network byte order.
  - IPv6: `IPV6_UNICAST_IF` (31) with interface index in host byte order.
  - Handle `tcp/tcp4/tcp6/udp/udp4/udp6`; fail when the required family bind fails; tolerate a
    disabled IPv6 stack on a dual-stack socket.
- Validate interface before every start and every 1 s while active: exists, `FlagUp`, has a
  non-loopback unicast address. On loss, stop tsnet and close the proxy, report `failed` with an
  error, and retry when the interface returns.
- Apply prefs after startup and when `Running`: `RouteAll` from `acceptRoutes`, exit node from
  `exitNode` (`SetExitNodeIP` for peer names/IPs, `AutoExitNode` for auto strings, clear when
  empty), and `ExitNodeAllowLANAccess`.
- Status uses `LocalClient.Status`, `CurrentDERPMap`, and peer ping uses `LocalClient.Ping` with
  `tailcfg.PingDisco`; `latencyMs = max(1, round(LatencySeconds*1000))`.

## UI surface (FlClash-style, prism_ui)

Single window with a FlClash-style custom title bar, left navigation (Status, Devices, Settings),
`prism_ui` surfaces/colors/superellipse radii, and a Windows system tray matching FlClash behavior:
close hides to tray, tray double-click restores, tray menu has Show and Quit.

- Status: connection state, login button + copy/open auth URL, logout, self addresses, MagicDNS
  suffix, selected interface, proxy address, error banner; poll 1 s.
- Devices: online/offline sections, hostname/OS/addresses, relay/direct + latency ping button,
  quick action to set/clear exit node.
- Settings: interface selector with refresh, listen address, allow public, accept routes, exit node,
  hostname, auth key, control URL, ephemeral; Save applies via `PUT /api/settings`; errors shown.
- First launch with no interface selected: open on Settings or show a banner directing selection.
