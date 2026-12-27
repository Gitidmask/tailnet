# tailnet

`tailnet` 是一个独立的、Windows-first 的 userspace Tailscale HTTP/CONNECT 代理。它通过 `tsnet` 在用户态接入 tailnet，将本地环回地址 `http://127.0.0.1:7891` 作为显式 HTTP 代理提供给浏览器和应用使用，不安装 TUN 适配器，也不修改系统全局代理。

## 设计目标

- **显式代理**：浏览器/应用显式指向 `http://127.0.0.1:7891`，只影响按代理配置发起连接的进程。
- **严格网卡绑定**：所有 tsnet 出站连接和 DNS 查询都绑定到选定的 Windows 网卡，不自动切换网卡。
- **Fail-closed**：选定网卡失效时关闭本地代理并停止运行时；网卡恢复后才会重新建立连接。
- **默认最小暴露**：默认只允许 tailnet 地址、MagicDNS、已接受子网路由和 exit node 路由；公网直连必须显式开启 `allowPublic`。
- **用户态安装**：Windows 安装包按当前用户安装，不需要管理员权限、系统服务或 TUN 驱动。

## 架构

```text
浏览器/应用
   |  显式 HTTP 代理
   v
127.0.0.1:7891
   |
   v
tailnet-core.exe (HTTP/CONNECT + tsnet userspace)
   |  严格绑定选定网卡
   v
tailnet/DERP

tailnet.exe (Flutter 桌面端) -- 本地控制 API（Bearer token）--> tailnet-core.exe
```

- `tailnet-core.exe`：Go 服务，负责 `tsnet.Server`、Windows 网卡绑定、HTTP/CONNECT 本地代理和本地控制 API。
- `tailnet.exe`：Flutter Windows 桌面端，负责窗口、托盘、设置界面和 core 生命周期管理。
- 桌面端启动 core 后通过随机 Bearer token 访问 `127.0.0.1` 上的控制 API；代理端口只监听环回地址。

## 功能

- 普通 HTTP 转发、HTTPS `CONNECT` 隧道和 WebSocket Upgrade 流式转发。
- tailnet、MagicDNS、已接受子网路由和 exit node 路由。
- 设备列表、在线状态、直连/中继信息、延迟探测（ping）和 exit node 切换。
- Windows 网卡选择、监听地址、`allowPublic`、hostname、authKey、control URL、ephemeral 等设置。
- 系统托盘；关闭窗口时隐藏到托盘，托盘菜单支持显示窗口和退出。
- 配置原子写入，日志不记录 authKey 或控制 token。
- Inno Setup 用户态安装包，提供开始菜单快捷方式、可选桌面快捷方式和卸载入口。

## 仓库结构

```text
tailnet/
├─ core/                         # Go 服务（tailnet-core.exe）
│  ├─ cmd/tailnet-core/          # 服务入口
│  └─ go.mod, go.sum
├─ app/                          # Flutter Windows 桌面端（tailnet.exe）
│  ├─ lib/                       # Dart UI 与 core 管理逻辑
│  ├─ test/                      # Flutter 测试
│  ├─ windows/                   # Windows runner（CMake / Win32）
│  └─ plugins/prism_ui/          # prism_ui 子模块
├─ packaging/windows/
│  └─ tailnet.iss                # Inno Setup 安装脚本
├─ tool/
│  └─ build_windows.ps1          # 本地 Windows 构建脚本
├─ docs/
│  ├─ api-contract.md            # core 与 UI 共享接口契约
│  └─ build.md                   # 构建、打包与 CI 排查
└─ .github/workflows/windows.yml # Windows CI 与 Release 发布
```

## 快速开始

### 使用 Release

1. 从 GitHub Releases 下载 `tailnet-windows-x64-setup.exe`。
2. 运行安装包，按当前用户安装到 `%LOCALAPPDATA%\Programs\tailnet`，无需管理员权限。
3. 启动 `tailnet.exe`，在设置中选择网卡并保存。
4. 完成 tailnet 登录后，将浏览器或应用的 HTTP 代理设置为 `http://127.0.0.1:7891`。

> 如果仓库尚未发布 Release，或需要从源码验证，可按下一节本地构建。安装包只包含程序文件；卸载不会自动删除 `%APPDATA%\tailnet` 中的配置和 Tailscale 状态。

### 本地构建

需要 Windows 10/11 x64、PowerShell 7、Go 1.27.1、Flutter 3.50.1（stable）、Visual Studio 2022 的 C++ 桌面开发工作负载、已初始化的 `app/plugins/prism_ui` 子模块，以及 Inno Setup 6.3+（仅在构建安装包时需要）。完整环境与排查见 [docs/build.md](docs/build.md)。

```powershell
git clone --recurse-submodules https://github.com/Gitidmask/tailnet.git
cd tailnet
pwsh -NoProfile -File tool/build_windows.ps1
```

脚本会检查 `go` 和 `flutter`、运行测试、构建 `tailnet-core.exe` 与 Flutter Windows Release、复制 core 到 Release 目录，并在未跳过安装包时调用 `iscc` 生成安装包（找不到 `iscc` 会明确报错）。

输出：

- 便携目录：`app/build/windows/x64/runner/Release/`（包含 `tailnet.exe`、`tailnet-core.exe`、DLL 与 `data/`）。
- 安装包：`dist/tailnet-windows-x64-setup.exe`。

常用参数：

```powershell
pwsh -NoProfile -File tool/build_windows.ps1 -SkipTests
pwsh -NoProfile -File tool/build_windows.ps1 -SkipInstaller
pwsh -NoProfile -File tool/build_windows.ps1 -Configuration Release
```

- `-SkipTests`：跳过 `go test ./...` 与 `flutter test`。
- `-SkipInstaller`：不构建 Inno Setup 安装包，只生成便携目录。
- `-Configuration Release`：默认且当前唯一支持的 Flutter Windows 构建配置；安装包只打包 Release 产物。

找不到 `iscc` 时，未指定 `-SkipInstaller` 的构建会明确报错；安装 Inno Setup 6.3+ 或将 `ISCC.exe` 加入 `PATH` 后重试。

## 使用说明

### 首次配置与登录

1. 启动 `tailnet.exe`。首次启动若未选择网卡，请进入设置页选择一个处于启用状态、拥有非环回单播地址的网卡并保存。
2. 保存后 core 会启动本地控制 API，并按所选网卡启动 tsnet 运行时。在状态页点击登录，打开或复制 `authUrl` 在浏览器中完成 tailnet 授权。
3. 等待状态从 `needs_login` / `needs_approval` 进入 `running`。如果 tailnet 管理端要求设备审批，需要先在管理端批准。
4. 运行时进入 `running` 且网卡绑定成功后，本地代理才会在设置中的监听地址（默认 `127.0.0.1:7891`）开始监听。
5. 可在设置中填写 `authKey` 用于无人值守登录；退出登录会清除保存的 `authKey`。

数据目录默认为 `%APPDATA%\tailnet`：

- 配置：`%APPDATA%\tailnet\config.json`
- Tailscale 状态：`%APPDATA%\tailnet\state`
- 日志：`%APPDATA%\tailnet\tailnet-core.log`

### 浏览器代理设置

使用 HTTP 代理（不是 SOCKS）指向 `127.0.0.1:7891`。HTTPS 站点由浏览器通过 `CONNECT` 自动走同一代理。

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

### 设置说明

| 设置 | 配置键 | 默认值 | 说明 |
| --- | --- | --- | --- |
| 网卡 | `interfaceName` | 空 | 必填。必须是存在、已启用且带非环回单播地址的 Windows 网卡；丢失时 fail-closed。 |
| 监听地址 | `listenAddr` | `127.0.0.1:7891` | 仅允许环回地址和显式端口。修改后重新绑定本地代理。 |
| 允许公网直连 | `allowPublic` | `false` | 关闭时只允许经 tailnet 路由的目标；开启后非 tailnet 目标也走选定网卡。环回、链路本地和组播目标始终拒绝。 |
| 接受子网路由 | `acceptRoutes` | `false` | 设置 tsnet 的 `RouteAll`，接受对端宣告的子网路由。 |
| 出口节点 | `exitNode` | 空 | 可填写对端名称、IP 或 `auto:<expr>`（如 `auto:any`）；留空清除。 |
| 出口节点允许访问局域网 | `exitNodeAllowLanAccess` | `true` | 使用 exit node 时是否允许访问其局域网。 |
| 主机名 | `hostname` | 空 | tailnet 中显示的设备名；留空使用默认值。 |
| 控制服务器 | `controlUrl` | 空 | 留空使用 Tailscale 默认控制服务器；如填写，必须是带 host 的 http/https 绝对 URL。 |
| 认证密钥 | `authKey` | 空 | 用于无人值守登录；保存到 `config.json`，日志不记录，退出登录时清除。 |
| 状态目录 | `stateDir` | 空 | 留空使用 `%APPDATA%\tailnet\state`。 |
| 临时节点 | `ephemeral` | `false` | 是否注册为临时节点。 |

带运行时字段的设置变更会重启 tsnet；只改 `listenAddr` 会重新绑定代理；只改 `allowPublic` 会原地更新目标策略。

## 安全边界与限制

- **平台范围**：v0.1 仅支持 Windows x64。
- **不做系统级接管**：不安装 TUN 适配器、不设置系统全局代理、不提供透明代理或入站监听；只有显式使用该 HTTP 代理的流量才会经过 `tailnet-core.exe`，不支持显式代理的应用不会被代理。
- **Fail-closed**：选定的 Windows 网卡消失、断开或不再满足条件时，core 会停止 tsnet 并关闭本地代理，不会回退到其他网卡；网卡恢复后再重试。
- **目标限制**：即使开启 `allowPublic`，也会拒绝环回、未指定、组播和链路本地目标；tailnet ACL、exit node 与子网路由策略仍由 Tailscale 侧决定。
- **本地代理无客户端认证**：`127.0.0.1:7891` 没有客户端认证，同一台机器上的进程可以使用它；请将本机账户视为受信任边界。控制 API 使用随机 Bearer token、拒绝带 `Origin` 的请求并校验 `Host`。
- **authKey 存储**：填写 `authKey` 后会以明文保存在 `%APPDATA%\tailnet\config.json`；v0.1 未接入 Windows 凭据管理器或 DPAPI。建议使用最小权限、可撤销或临时密钥，并用 Windows 账户权限保护数据目录。
- **日志与密钥**：`tailnet-core.exe` 的 stdout 只输出启动就绪行；后续日志写入 stderr 和 `tailnet-core.log`，不会记录 authKey 或控制 token。
- **代码签名**：v0.1 构建未配置代码签名；Windows SmartScreen 可能对本地或 CI 产物发出提示。
- **卸载数据**：卸载程序只移除程序文件，`%APPDATA%\tailnet` 保留；如不再需要，请手动删除该目录。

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

工作流使用 `windows-2022`、Go `1.27.1` 和 Flutter `3.50.1`，缓存 Go 与 Flutter 依赖，依次执行 Go 测试/vet/build、Flutter analyze/test/build、复制 `tailnet-core.exe`、安装 Inno Setup（如缺少）、生成安装包，并上传名为 `tailnet-windows-x64` 的 artifact。并发组为 `windows-${{ github.ref }}`，单 job 超时为 60 分钟。

推送非 fork 仓库的 `v*` tag 时，独立的 release job 会以 `contents: write` 权限创建 GitHub Release 并上传 `tailnet-windows-x64-setup.exe`。fork 仓库的 tag 仍会构建安装包，但会跳过 release job，避免只读的 fork token 导致发布失败；可在 Actions artifact 中下载产物。

## 许可证

本项目采用 GPL-3.0 许可证，详见 [LICENSE](LICENSE)。
