# tailnet

`tailnet` 是一个独立的、Windows-first 的 userspace Tailscale 本地代理。它通过 `tsnet` 在用户态接入 tailnet，在同一个本地环回端口同时提供 HTTP/CONNECT 与 SOCKS5 显式代理，并支持可选的 loopback TCP 端口转发；不依赖 FlClash/mihomo，不安装 TUN 适配器，也不修改系统全局代理。

## 设计目标

- **显式代理**：浏览器/应用显式指向 `http://127.0.0.1:7891`，只影响按代理配置发起连接的进程。
- **同端口双协议**：HTTP/CONNECT 与 SOCKS5 复用 `listenAddr`（默认 `127.0.0.1:7891`），端口可配置。
- **单选网卡 allowlist**：设置页每行网卡使用 radio 单选，只有选中的 Windows 网卡允许承载 tailnet 流量；未选中的网卡在 tailnet 进程内一律视为黑名单。所有 tsnet 出站连接、DNS 查询、UDP/组播、控制/DERP 和代理/转发都绑定到该网卡，不自动切换网卡。
- **Fail-closed**：选定网卡失效、名称不匹配或接口 Index 改变时，关闭本地代理并停止旧运行时；未选择网卡时全部网卡按黑名单处理。网卡恢复后才会按新绑定重新建立连接，绝不回退到其他网卡。
- **默认最小暴露**：默认只允许 tailnet 地址、MagicDNS、已接受子网路由和 exit node 路由；公网直连必须显式开启 `allowPublic`。
- **用户态安装与免安装 ZIP**：Release 同时提供 Inno Setup 用户态安装包与免安装 ZIP；两者都不需要管理员权限、系统服务或 TUN 驱动，数据统一保存在 `%APPDATA%\tailnet`。

## 架构

```text
浏览器/应用
   |  显式 HTTP/CONNECT/SOCKS5 代理（可选认证）
   v
127.0.0.1:7891 + loopback TCP forwards
   |
   v
tailnet-core.exe (proxymux + HTTP/SOCKS5/forwards + tsnet userspace)
   |  严格绑定选定网卡
   v
tailnet/DERP

tailnet.exe (Flutter 桌面端) -- 本地控制 API（Bearer token；敏感写入需管理员令牌）--> tailnet-core.exe
```

- `tailnet-core.exe`：Go 服务，负责 `tsnet.Server`、Windows 网卡绑定、同端口 HTTP/CONNECT/SOCKS5 代理、loopback TCP 端口转发和本地控制 API。
- `tailnet-core-launcher.exe`：Windows GUI 子系统小型启动器；桌面端通过它以 `CREATE_NO_WINDOW` 启动 `tailnet-core.exe` 并托管进程生命周期，避免弹出控制台窗口，同时保留 `tailnet-core.exe` 的直接 CLI 能力。
- `tailnet.exe`：Flutter Windows 桌面端，负责窗口、托盘、设置界面和 core 生命周期管理。
- 桌面端启动 core 后通过随机 Bearer token 访问 `127.0.0.1` 上的控制 API；修改敏感设置、退出登录和切换出口节点还需管理员密码签发的短时内存令牌。代理端口只监听环回地址。

## 功能

- 普通 HTTP 转发、HTTPS `CONNECT` 隧道、WebSocket Upgrade 流式转发，以及同端口的 SOCKS5 CONNECT。
- tailnet、MagicDNS、短名回退、已接受子网路由和 exit node 路由；拒绝环回/链路本地/组播目标，取消授权时按 fail-closed 拒绝。
- 可选代理认证：HTTP Basic（`407`）与 SOCKS5 RFC 1929，恒定时间比较；密码可直接配置或从密码文件读取，凭据不写日志。
- 可选 loopback TCP 端口转发（如 `127.0.0.1:5432 -> db.tailnet:5432`），复用同一目标策略和网卡绑定。
- 设备列表、在线/离线分组、直连/中继信息、延迟探测、并发“全部测速”、流量统计、最近活动与 exit node 下拉/手动兜底切换。
- Windows 网卡单选 radio allowlist（只有选中网卡允许承载流量，未选中视为黑名单 fail-closed）、刷新/当前默认网卡一键选择、监听地址、`allowPublic`、accept-routes、hostname、authKey、control URL、ephemeral 等设置。
- 系统托盘状态图标与提示随状态变化；关闭窗口隐藏到托盘，菜单支持显示主窗口、打开设置和优雅退出。
- 开机自启（当前用户 HKCU Run）、启动最小化到托盘、记忆并校正窗口位置/大小、一键打开日志/配置目录。
- `/api/health` 与状态页健康摘要：版本、连接/网卡/代理/转发状态、协议列表、Go 内存与默认 512 MiB `GOMEMLIMIT`。
- 无头 CLI `tailnet-core.exe status` / `logout`（控制台子系统，可在 PowerShell/终端直接等待并取得退出码），通过 AES-GCM 加密的 `%APPDATA%\tailnet\control.session.json` 访问本机控制 API；`logout` 从终端或标准输入读取管理员密码以换取短时管理员令牌。
- 配置与 Tailscale 节点状态静态加密：`config.json`、`tailscaled.state`、`security.json` 和 `control.session.json` 使用 AES-256-GCM 加密信封，密钥由 Windows DPAPI 保护的 `vault.key` 自动解锁；旧明文配置/状态首次启动时先写入加密 `.v1.bak` 再替换，之后明文文件一律 fail-closed。
- 管理员密码：首次修改敏感设置时设置，使用 Argon2id 校验，连续 5 次错误限速 30 秒；正确密码只换取 5 分钟有效的内存管理员令牌，不落盘。忘记密码可在设置中重置安全数据并重新填写 Tailnet 凭据。
- 配置与状态原子加密写入、单实例锁、日志 10 MiB 轮转；日志和 CLI 输出不记录 authKey、控制 token、管理员密码或代理密码。
- Inno Setup 用户态安装包，提供开始菜单快捷方式、可选桌面快捷方式和卸载入口；另提供免安装 ZIP，解压后直接运行 `tailnet.exe`。

## 仓库结构

```text
tailnet/
├─ core/                         # Go 服务（tailnet-core.exe）
│  ├─ cmd/tailnet-core/          # 服务与 CLI 入口
│  ├─ cmd/tailnet-core-launcher/ # 桌面端隐藏控制台启动器
│  └─ go.mod, go.sum
├─ app/                          # Flutter Windows 桌面端（tailnet.exe）
│  ├─ lib/                       # Dart UI 与 core 管理逻辑
│  ├─ test/                      # Flutter 测试
│  ├─ windows/                   # Windows runner（CMake / Win32）
│  └─ plugins/prism_ui/          # prism_ui 子模块
├─ packaging/windows/
│  └─ tailnet.iss                # Inno Setup 安装脚本
├─ tool/
│  ├─ build_windows.ps1          # 本地 Windows 构建脚本
│  └─ package_portable.ps1       # 校验 Release 目录并生成免安装 ZIP
├─ docs/
│  ├─ api-contract.md            # core 与 UI 共享接口契约
│  ├─ build.md                   # 构建、打包与 CI 排查
│  └─ performance.md             # 内存上限、基准与测量记录
└─ .github/workflows/windows.yml # Windows CI 与 Release 发布
```

## 快速开始

### 使用 Release

Release 同时提供安装包与免安装 ZIP，任选其一：

- **安装包**：从 GitHub Releases 下载 `tailnet-windows-x64-setup.exe`，运行后按当前用户安装到 `%LOCALAPPDATA%\Programs\tailnet`，无需管理员权限。
- **免安装 ZIP**：下载 `tailnet-windows-x64-portable.zip`，解压到任意可写目录（例如 `D:\Apps\tailnet`），直接运行其中的 `tailnet.exe`；请整体保留解压目录，不要只移动单个文件。

启动后：

1. 在设置中通过 radio 选择唯一允许的网卡并保存；未选中的网卡按黑名单 fail-closed。首次敏感操作会要求设置管理员密码（8–256 字节且不能为空白）。
2. 完成 tailnet 登录后，将浏览器或应用的 HTTP 代理设置为 `http://127.0.0.1:7891`；支持 SOCKS5 的应用也可指向同一地址。

> 如果仓库尚未发布 Release，或需要从源码验证，可按下一节本地构建。安装包和免安装 ZIP 都只包含程序文件，配置、Tailscale 状态、日志与界面偏好统一保存在 `%APPDATA%\tailnet`；卸载或删除解压目录不会自动删除该目录。免安装版如已开启开机自启，移动解压目录后原 HKCU Run 值仍指向旧路径（设置会显示为关闭）；请从新位置启动 `tailnet.exe` 并重新开启“开机自启”开关以写入当前路径。

### 本地构建

需要 Windows 10/11 x64、PowerShell 7、Go 1.27.1、Flutter 3.50.1（stable）、Visual Studio 2022 的 C++ 桌面开发工作负载、已初始化的 `app/plugins/prism_ui` 子模块，以及 Inno Setup 6.3+（仅构建安装包时需要；免安装 ZIP 不需要 Inno Setup）。完整环境与排查见 [docs/build.md](docs/build.md)。

```powershell
git clone --recurse-submodules https://github.com/Gitidmask/tailnet.git
cd tailnet
pwsh -NoProfile -File tool/build_windows.ps1
```

脚本会检查 `go` 和 `flutter`、运行测试、构建 `tailnet-core.exe` 与 Flutter Windows Release、复制 core 到 Release 目录、校验 Release 目录并生成免安装 ZIP，最后在未跳过安装包时调用 `iscc` 生成安装包（找不到 `iscc` 会明确报错）。

输出：

- 便携目录：`app/build/windows/x64/runner/Release/`（包含 `tailnet.exe`、`tailnet-core.exe`、`tailnet-core-launcher.exe`、DLL 与 `data/`）。
- 免安装 ZIP：`dist/tailnet-windows-x64-portable.zip`（由 `tool/package_portable.ps1` 生成；只包含 Release 目录中的程序文件，不包含 `unins000.*`）。
- 安装包：`dist/tailnet-windows-x64-setup.exe`。

常用参数：

```powershell
pwsh -NoProfile -File tool/build_windows.ps1 -SkipTests
pwsh -NoProfile -File tool/build_windows.ps1 -SkipInstaller
pwsh -NoProfile -File tool/build_windows.ps1 -Configuration Release
```

- `-SkipTests`：跳过 `go test ./...` 与 `flutter test`。
- `-SkipInstaller`：不构建 Inno Setup 安装包，仍生成便携目录和免安装 ZIP。
- `-Configuration Release`：默认且当前唯一支持的 Flutter Windows 构建配置；便携目录、免安装 ZIP 与安装包都只打包 Release 产物。

找不到 `iscc` 时，未指定 `-SkipInstaller` 的构建会明确报错；安装 Inno Setup 6.3+ 或将 `ISCC.exe` 加入 `PATH` 后重试。

## 使用说明

### 首次配置与登录

1. 启动 `tailnet.exe`。首次启动若未选择允许网卡，请进入设置页通过 radio 选择一个处于启用状态、拥有非环回单播地址的网卡并保存；未选中的网卡按黑名单 fail-closed。首次敏感操作会先要求设置管理员密码。
2. 保存后 core 会启动本地控制 API，并按所选网卡启动 tsnet 运行时。在状态页点击登录，打开或复制 `authUrl` 在浏览器中完成 tailnet 授权；新登录链接可按设置自动打开一次。
3. 等待状态从 `needs_login` / `needs_approval` 进入 `running`。如果 tailnet 管理端要求设备审批，需要先在管理端批准。
4. 运行时进入 `running` 且网卡绑定成功后，本地代理才会在设置中的监听地址（默认 `127.0.0.1:7891`）开始监听。
5. 可在设置中填写 `authKey` 用于无人值守登录；退出登录会清除保存的 `authKey`。
6. 后续修改设置、退出登录或切换出口节点会在需要时弹出“管理员解锁”；正确密码在内存中保持 5 分钟有效。开机自启不会弹出密码框，会自动解密现有配置和节点状态并保持现有配置。

数据目录默认为 `%APPDATA%\tailnet`：

- 主密钥：`%APPDATA%\tailnet\vault.key`（由 Windows DPAPI 当前用户保护随机 32 字节主密钥和 `securityConfigured` 标记，不弹窗）
- 配置：`%APPDATA%\tailnet\config.json`（AES-GCM 加密信封；旧明文迁移备份为同目录 `config.json.v1.bak`，同样加密）
- Tailscale 状态：`%APPDATA%\tailnet\state`，其中节点身份文件 `tailscaled.state` 使用 AES-GCM 加密（旧明文备份为同目录 `tailscaled.state.v1.bak`，同样加密）；`tsnet` 写入该目录的其他辅助缓存文件不在本层加密范围内
- 管理员安全数据：`%APPDATA%\tailnet\security.json`（加密保存 Argon2id 密码校验数据）
- 日志：`%APPDATA%\tailnet\tailnet-core.log`（超过 10 MiB 轮转为 `tailnet-core.log.old`）
- 控制会话：`%APPDATA%\tailnet\control.session.json`（AES-GCM 加密信封，`0600` 尽力收紧，正常退出删除）
- 界面偏好：`%APPDATA%\tailnet\ui-preferences.json`

`vault.key` 丢失或损坏会导致已加密的配置、节点状态和管理员安全数据无法解密，core 会按 fail-closed 处理；必须先恢复原 `vault.key`（或自行清理损坏的加密文件后重新配置），因此不要把 `vault.key` 单独复制到其他 Windows 账户或机器。`vault.key` 仍可用时，忘记管理员密码可在设置中重置安全数据并重新填写 Tailnet 凭据。

### 浏览器与应用代理设置

浏览器推荐使用 HTTP 代理指向 `127.0.0.1:7891`；HTTPS 站点由浏览器通过 `CONNECT` 自动走同一代理。支持 SOCKS5 的客户端也可以使用同一地址（协议选择 SOCKS5）；SOCKS5 的域名在代理侧按 tailnet 策略解析。

Chrome / Edge 启动参数示例：

```powershell
chrome.exe --proxy-server="http://127.0.0.1:7891"
msedge.exe --proxy-server="http://127.0.0.1:7891"
```

如不想影响日常浏览器配置，可附加独立用户目录：

```powershell
msedge.exe --proxy-server="http://127.0.0.1:7891" --user-data-dir="$env:TEMP\edge-tailnet"
```

如果 `chrome.exe` 或 `msedge.exe` 不在 `PATH` 中，请使用浏览器的完整安装路径，或在快捷方式的“目标”末尾追加启动参数。

也可在支持代理扩展的浏览器中安装同类扩展（例如 SwitchyOmega）并配置 HTTP 代理 `127.0.0.1:7891`；不同浏览器对扩展的支持情况请以实际版本为准。浏览器默认会绕过 `localhost` / `127.0.0.1`，请保持该行为，因为本代理会拒绝环回目标。

命令行验证示例：

```powershell
curl.exe --proxy http://127.0.0.1:7891 http://<tailnet-host>/
curl.exe --proxy socks5h://127.0.0.1:7891 http://<tailnet-host>/
```

若启用了代理认证，使用 `--proxy-user <用户名>:<密码>`（或在应用内填写 HTTP Basic/SOCKS5 凭据）。

### 设置说明

| 设置 | 配置键 | 默认值 | 说明 |
| --- | --- | --- | --- |
| 网卡 | `interfaceName` | 空 | 单选 allowlist 的唯一允许项；空值表示全部网卡按黑名单处理。非空必须是存在、已启用且带非环回单播地址的 Windows 网卡；其他网卡在 tailnet 进程内一律视为黑名单。丢失、名称不匹配或 Index 改变时 fail-closed，不回退。 |
| 监听地址 | `listenAddr` | `127.0.0.1:7891` | 仅允许环回地址和显式端口。修改后重新绑定本地代理。 |
| 允许公网直连 | `allowPublic` | `false` | 关闭时只允许经 tailnet 路由的目标；开启后非 tailnet 目标也走选定网卡。环回、链路本地和组播目标始终拒绝。 |
| 接受子网路由 | `acceptRoutes` | `false` | 设置 tsnet 的 `RouteAll`，接受对端宣告的子网路由。 |
| 出口节点 | `exitNode` | 空 | 可填写对端名称、IP 或 `auto:<expr>`（如 `auto:any`）；留空清除。 |
| 出口节点允许访问局域网 | `exitNodeAllowLanAccess` | `true` | 使用 exit node 时是否允许访问其局域网。 |
| TCP 端口转发 | `forwards` | `[]` | 最多 64 条 `{"listen":"127.0.0.1:5432","target":"db.tailnet:5432"}`。`listen` 只能是回环地址且不可重复，目标走同一策略 dialer。 |
| 代理认证 | `proxyAuth` | 全空 | `{"username","password","passwordFile"}`。启用时用户名必填，密码与密码文件二选一；HTTP 使用 Basic，SOCKS5 使用 RFC 1929。 |
| 主机名 | `hostname` | 空 | tailnet 中显示的设备名；留空使用默认值。 |
| 控制服务器 | `controlUrl` | 空 | 留空使用 Tailscale 默认控制服务器；如填写，必须是带 host 的 http/https 绝对 URL。 |
| 认证密钥 | `authKey` | 空 | 用于无人值守登录；仅加密保存在 `config.json`，API/CLI/日志均脱敏，退出登录时清除。 |
| 状态目录 | `stateDir` | 空 | 留空使用 `%APPDATA%\tailnet\state`。 |
| 临时节点 | `ephemeral` | `false` | 是否注册为临时节点。 |

带运行时字段的设置变更会重启 tsnet；切换允许网卡会关闭旧运行时并按新网卡重新绑定全部出站、DNS、UDP 与本地代理；只改 `listenAddr` 会重新绑定代理；只改 `forwards` 会重建转发监听；只改 `proxyAuth` 会重新读取凭据；只改 `allowPublic` 会原地更新目标策略。

### 无头 CLI

桌面端通过 `TAILNET_CONTROL_TOKEN` 与 `--control-listen 127.0.0.1:0` 启动 core。独立运行或排查时可使用 CLI，会话文件由正在运行的 core 写成加密信封，并在正常退出时删除。`status` 使用本机 DPAPI 保护的 `vault.key` 自动解密会话；`logout` 还会提示输入管理员密码（TTY 无回显，非 TTY 从 stdin 读取一行），先调用 `/api/admin/unlock` 换取短时管理员令牌，再调用 `POST /api/logout`。密码不会作为命令行参数或写入磁盘：

```powershell
tailnet-core.exe status
tailnet-core.exe logout
tailnet-core.exe status --data-dir "$env:APPDATA\tailnet"
```

CLI 将 API JSON 输出到 stdout；缺失/损坏/过期会话、连接失败或非 2xx 响应会把可读错误写到 stderr 并以非零码退出。`logout` 的错误密码 `403`、限速 `429`、状态错误 `409` 等 API 错误会映射为可读消息。stdout/stderr 都不会打印控制 token、管理员令牌或管理员密码。

核心在环境变量未设置 `GOMEMLIMIT` 时默认应用 512 MiB Go 内存上限；设置 `GOMEMLIMIT` 可覆盖默认值（`GOGC` 保持运行时默认）。基准与测量记录见 [docs/performance.md](docs/performance.md)。

## 安全边界与限制

- **平台范围**：v0.1 仅支持 Windows x64。
- **不做系统级接管**：不安装 TUN 适配器、不设置系统全局代理、不提供透明代理或公网入站监听；只有显式使用 HTTP/SOCKS5 代理或配置的 loopback TCP 转发的流量才会经过 `tailnet-core.exe`，不支持显式代理的应用不会被代理。
- **Fail-closed**：选定的 Windows 网卡消失、断开、名称不匹配或不再满足条件时，core 会停止 tsnet 并关闭主代理和所有转发，不会回退到其他网卡；若同名网卡的接口 Index 改变，也会先关闭旧绑定再按新 Index 重启；网卡恢复后才重试。未选择允许网卡时全部网卡按黑名单处理。
- **进程内网卡 allowlist 的边界**：`interfaceName` 是唯一允许项，未选中网卡在 `tailnet-core.exe`/`tailnet.exe` 进程内按黑名单 fail-closed；该策略不安装 Windows 服务、不写入防火墙/WFP 规则，因此不会阻止 `tailscaled.exe`、其他 Tailscale 客户端、浏览器或其他程序在 `tailnet.exe` 关闭后通过未选中网卡访问网络（包括访问 `tailscale.com`）。如需全系统在软件关闭后仍禁止未选中网卡承载 Tailscale 流量，必须另行实现并安装具有管理员权限的系统级 egress guard。
- **目标限制**：即使开启 `allowPublic`，也会拒绝环回、未指定、组播和链路本地目标；tailnet ACL、exit node 与子网路由策略仍由 Tailscale 侧决定。
- **代理认证默认关闭**：`127.0.0.1:7891` 默认无客户端认证，同一台机器上的进程可以使用它；请将本机账户视为受信任边界。可在设置中启用 HTTP Basic / SOCKS5 RFC 1929 认证，密码也可来自受限的密码文件；固定 TCP 转发不套用主代理认证。
- **本地控制面与管理员密码**：控制 API 仅监听环回地址，使用随机 Bearer token、拒绝带 `Origin` 的请求并校验 `Host`。修改设置（`PUT /api/settings`）、退出登录（`POST /api/logout`）和切换出口节点（`POST /api/exit-node`）还必须携带 `X-Tailnet-Admin-Token`；管理员令牌是随机 32 字节、仅驻留内存、5 分钟有效且最多保留 32 个。`GET /api/security`、`POST /api/admin/setup`、`POST /api/admin/unlock` 和忘记密码恢复端点 `POST /api/admin/reset` 仍只要求核心 Bearer token，其中 reset 必须提交精确的 `{"confirm":"RESET"}`。`control.session.json` 是加密信封，以 `0600` 尽力收紧权限并在正常退出时删除；不要共享数据目录。
- **静态加密与自动解锁**：`config.json`、`tailscaled.state`、`security.json` 和 `control.session.json` 使用 AES-256-GCM 信封；`vault.key` 通过 Windows DPAPI 当前用户保护（`CRYPTPROTECT_UI_FORBIDDEN`，不弹窗），内部保存随机 32 字节主密钥与 `securityConfigured` 标记，各用途密钥通过 HMAC-SHA256 派生。GCM AAD 绑定格式、算法、用途和规范化绝对路径（Windows 上不区分大小写），因此复制/调换配置或 state 文件、或换目录使用都会认证失败。旧明文配置/状态只在首次没有既有 vault 的启动中先写入加密 `.v1.bak`，再原子替换；既有 vault 之后，明文文件一律 fail-closed。启动和开机自启会自动解密现有配置和节点状态，不要求输入管理员密码。
- **管理员密码与恢复**：管理员密码要求 8–256 字节且非空白，使用 Argon2id（默认 64 MiB、3 次、4 线程、16 字节随机盐）哈希后存入加密 `security.json`；`vault.key` 中受 DPAPI 保护的 `securityConfigured` 标记防止仅删除或改写 `security.json`/外层标记来静默绕过。连续 5 次错误会限速 30 秒。忘记密码时可在设置页“安全”区重置安全数据：清除 `config.json` 及备份、`security.json`、节点 `tailscaled.state` 及备份、`tailscaled.log.conf`，随后需重新设置管理员密码并填写 Tailnet 凭据；重置保留 `vault.key`、轮转日志和界面偏好。
- **威胁模型边界**：这层保护用于阻止其他进程/agent 直接读取明文配置、复制节点状态或绕过管理员密码调用敏感控制 API，但不是不同 Windows 用户隔离或内核级防篡改。同一 Windows 用户（或管理员）下的代码仍可调用 DPAPI、运行 `tailnet-core.exe`、读取进程内存或逆向客户端，从而可能绕过应用层限制；`tsnet` 在状态目录内写入的非身份辅助缓存文件也不在本层加密范围。`/api/admin/reset` 是无旧密码的恢复入口，仅由核心 Bearer token、回环限制和 `RESET` 确认保护。
- **日志与密钥**：`tailnet-core.exe` 的 stdout 只输出启动就绪行；后续日志写入 stderr 和轮转的 `tailnet-core.log`，不会记录 authKey、控制 token、代理密码或密码文件内容。CLI 与错误信息也不打印 token。
- **代码签名**：v0.1 构建未配置代码签名；Windows SmartScreen 可能对本地或 CI 产物发出提示。
- **卸载数据**：安装包卸载或删除免安装 ZIP 解压目录都只移除程序文件，`%APPDATA%\tailnet` 保留；如不再需要，请手动删除该目录。

## 开发与测试

```powershell
Push-Location core
go test ./...
go vet ./...
gofmt -l .
Pop-Location

Push-Location app
flutter pub get
flutter analyze
flutter test
dart format --set-exit-if-changed lib test
Pop-Location
```

只做构建自检时可跳过测试与安装包：

```powershell
pwsh -NoProfile -File tool/build_windows.ps1 -SkipTests -SkipInstaller
```

Go 服务与 Flutter UI 的 HTTP/控制接口以 [docs/api-contract.md](docs/api-contract.md) 为准；涉及接口字段变更时需同步更新契约和对应测试。完整构建、打包与 CI 排查见 [docs/build.md](docs/build.md)。

## GitHub Actions

`.github/workflows/windows.yml` 在以下场景运行：

- `push` 到 `main` 或推送 `v*` tag；
- 面向 `main` 的 `pull_request`；
- 手动 `workflow_dispatch`。

工作流使用 `windows-2022`、Go `1.27.1` 和 Flutter `3.50.1`，缓存 Go 与 Flutter 依赖，依次执行 Go 测试/vet/build、Flutter analyze/test/build、复制 `tailnet-core.exe`、生成免安装 ZIP、安装 Inno Setup（如缺少）、生成安装包，并上传包含 `tailnet-windows-x64-setup.exe` 与 `tailnet-windows-x64-portable.zip` 的 `tailnet-windows-x64` artifact。并发组为 `windows-${{ github.ref }}`，单 job 超时为 60 分钟。

推送非 fork 仓库的 `v*` tag 时，独立的 release job 会以 `contents: write` 权限创建 GitHub Release，并同时上传 `tailnet-windows-x64-setup.exe` 与 `tailnet-windows-x64-portable.zip`。fork 仓库的 tag 仍会构建安装包与免安装 ZIP，但会跳过 release job，避免只读的 fork token 导致发布失败；可在 Actions artifact 中下载产物。

## 许可证

本项目采用 GPL-3.0 许可证，详见 [LICENSE](LICENSE)。
