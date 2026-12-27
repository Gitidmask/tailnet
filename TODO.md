# tailnet TODO

状态：`[ ]` 未开始，`[~]` 已启动/进行中，`[x]` 已完成。

P0 面向 v0.1 收尾；P1 面向 v0.2。参考实现仅作为设计参考：`OpenMinis/tsproxy` 与
`ItalyPaleAle/tailsocks` 为 MIT，可复用并注明出处；`bobtheskull-flameeyes/ts-proxy` 未声明
许可证，只借鉴设计，不复制代码；`SagerNet/sing-box` 与本项目同为 GPL-3.0。

## 交付验收目标

- [ ] **G1** 独立运行：不依赖 FlClash、mihomo，产物可单独启动。
- [ ] **G2** 严格网卡控制：所有 tsnet/代理/DNS 出口绑定选定网卡；网卡不可用时 fail-closed，绝不回落到其他网卡。
- [ ] **G3** 后台运行：关闭窗口隐藏到托盘，服务持续运行。
- [ ] **G4** 界面友好：视觉与 FlClash 一致，状态/设备/设置分区清晰，无拥挤布局。
- [ ] **G5** 零系统侵入：不安装 TUN，不修改系统全局代理。
- [ ] **G6** 代理端口可配置：默认 `127.0.0.1:7891`，设置修改后重新绑定生效。
- [ ] **G7** UI 异步操作：轮询、保存、登录、ping、托盘操作不阻塞界面。
- [ ] **G8** 完成本文档 P0 与 P1 全部条目。
- [ ] **G9** GitHub Actions 构建通过，并在 GitHub Release 看到安装包（`v*` tag 触发）。
- [ ] **G10** 下载 Release 产物到本地，启动后用 computer use 自动点击验证。
- [ ] **G11** 验证过程中严格检查流量控制（绑定接口、fail-closed、无跨网卡回退）。
- [ ] **G12** 界面布局审查：留白/字号/滚动/窄窗口布局合理友好。

## P0（v0.1）

- [x] **P0-1 代理转发加固**（来源：tailsocks）
  - 范围：`core/internal/proxy`、`core/internal/server`（按实际包名）。
  - 内容：CONNECT 先拨号再 Hijack、无端口默认 443、Hijack 后重放 `brw.Reader.Buffered()`、
    双向复制支持 `CloseWrite` 半关闭；`httputil.ReverseProxy` 使用 `Rewrite`（不泄漏
    `X-Forwarded-For`）、`Proxy:nil`、`DisableCompression:true`、`MaxIdleConnsPerHost:32`、
    `IdleConnTimeout:90s`、`FlushInterval:-1`，剥离 `Proxy-Connection` 与
    `Proxy-Authorization`；origin-form 请求返回 400；`http.Server.ReadHeaderTimeout:30s`；
    关闭使用 5s 超时 `Shutdown`。
  - 验收：单测覆盖 CONNECT 已缓冲字节重放、半关闭、无上述 header 泄漏、origin-form 400、
    SSE/WebSocket 流式转发；`go test ./...` 全绿。
  - 状态：已完成并验收。

- [x] **P0-2 短名 MagicDNS 回退**（来源：Tailscale issue #22778）
  - 范围：`core/internal/runtime` 的 `UserDialPlan` 封装。
  - 内容：受限于锁定的 2026-08 `metacubex/tailscale` fork，userspace 对 Tailscale Service
    短名解析可能失败；当 host 不含 `.` 且 `MagicDNSSuffix` 非空时，原始计划失败后用
    `host + "." + MagicDNSSuffix` 再试一次，仍走同一 tailnet-only/allowPublic 策略。
  - 验收：单测覆盖短名失败后补全 FQDN 成功、补全后仍不符合策略时拒绝、普通 FQDN 不受影响。
  - 状态：已完成并验收。

- [x] **P0-3 Exit node 能力与下拉选择**（来源：sing-box）
  - 范围：`docs/api-contract.md`、`core/internal/runtime`、`app/lib` 状态/设置/设备页。
  - 内容：Status Peer 增加 `exitNodeOption`（`peer.ExitNodeOption`），Status 暴露当前
    exit node；设置页与设备页从可做 exit node 的设备中选择/清除，保留手输 IP/名称作为兜底。
  - 验收：契约更新；fake runtime 单测；widget 测试验证下拉仅列出可选设备、切换后调用
    `/api/exit-node` 并刷新状态。
  - 状态：已完成并验收（status peer 字段、设置页/设备页下拉与手动兜底、fake/API/widget 测试）。

- [x] **P0-4 登录体验**（来源：tsproxy）
  - 范围：`app/lib` 状态页、`app/pubspec.yaml`（如需 `url_launcher`）。
  - 内容：`authUrl` 显示为可点击链接，提供复制与打开浏览器按钮；区分 `needs_login` 与
    `needs_approval` 的提示；可选“自动打开一次”；进入 `running` 后清理待处理登录状态。
  - 验收：widget 测试覆盖 authUrl 展示/复制/打开回调、`needs_approval` 文案、状态变为
    `running` 后不再显示登录按钮。
  - 状态：已完成并验收（可点击/复制/打开、自动打开一次、needs_approval 指引与 running 清理）。

- [x] **P0-5 单实例与状态/日志安全**（来源：tailsocks / ts-proxy）
  - 范围：`core/internal/server`、`core/cmd/tailnet-core`、`app/windows/runner`（如做应用级
    单实例）。
  - 内容：核心对 `stateDir` 加文件锁或命名互斥量，第二实例明确报错退出；日志按 10 MB 轮转
    （`tailnet-core.log` -> `.old`）；`config.json` 与 state 目录权限收紧；日志/错误绝不输出
    `authKey` 或控制 token。
  - 验收：测试覆盖第二个实例被拒绝、日志轮转、敏感字段不出现在日志中；Windows 实机验证
    `stateDir` 被占用时状态可读且错误清晰。
  - 状态：已完成并验收（锁/轮转/权限/脱敏测试，编译后实例与 CLI 实机冒烟通过）。

- [~] **P0-6 托盘状态联动**（来源：FlClash / ts-proxy）
  - 范围：`app/lib` 托盘/窗口管理、`app/assets`。
  - 内容：托盘图标/tooltip 随 `unconfigured` / `needs_login` / `running` / `failed` 变化；
    右键菜单显示当前状态，并提供显示窗口、打开设置、退出；双击托盘显示窗口。
  - 验收：widget/单元测试覆盖状态到托盘文案/图标的映射；Windows 实机验证关闭窗口隐藏、
    托盘恢复与退出均干净结束 sidecar。
  - 状态：代码、状态图标/菜单映射与单测已完成；待 Release 实机托盘验收。

## P1（v0.2）

- [x] **P1-1 同端口 SOCKS5**（来源：Tailscale `tsnet.Server.Loopback`）
  - 范围：`core/internal/proxy`、`docs/api-contract.md`、`app/lib` 文案。
  - 内容：利用 `github.com/metacubex/tailscale/net/proxymux.SplitSOCKSAndHTTP` 与
    `net/socks5.Server`，在 `127.0.0.1:7891` 同时提供 HTTP 与 SOCKS5；SOCKS5 复用同一
    policy dialer（tailnet-only、禁止 loopback/链路本地/组播、绑定网卡）。
  - 验收：测试覆盖 HTTP 与 SOCKS5 共存、SOCKS5 CONNECT 成功、策略拒绝、接口失效 fail-closed。
  - 状态：已完成并验收（proxymux 同端口、policy/认证、重绑定关闭与 Go 测试）。

- [x] **P1-2 TCP 端口转发**（来源：tailsocks `--tcp LISTEN=TARGET`）
  - 范围：`docs/api-contract.md`、`core/internal/config`、`core/internal/proxy`、`app/lib`。
  - 内容：设置增加端口转发规则（如 `127.0.0.1:5432=db.tailnet:5432`）；监听地址必须
    loopback；目标走同一 policy dialer 与绑定网卡；接口失效时全部关闭，恢复后重启。
  - 验收：配置校验/去重单测；转发成功与策略拒绝测试；UI 增删规则与状态展示的 widget 测试。
  - 状态：已完成并验收（配置/策略/生命周期/UI 增删与状态展示测试）。

- [x] **P1-3 可选代理认证**（来源：tailsocks / tsproxy）
  - 范围：`core` 配置/代理、`app` 设置页。
  - 内容：HTTP Basic（407 + `Proxy-Authenticate`）与 SOCKS5 RFC 1929；恒定时间比较；
    密码可来自配置或文件；loopback 下默认关闭，为将来 LAN 监听或共享电脑做准备。
  - 验收：认证成功/失败、缺少凭据 407、SOCKS5 认证失败测试；确保凭据不落日志。
  - 状态：已完成并验收（HTTP Basic/SOCKS5 RFC 1929、密码文件 fail-closed、恒定时间比较与脱敏）。

- [x] **P1-4 健康检查与可观测性**（来源：ts-proxy / sing-box）
  - 范围：`core/internal/control`、状态模型、`app/lib` 设备页。
  - 内容：`/api/health` 扩展为返回 `ok`/`version`/`state`/`online`/接口与代理状态（保持
    token 保护）；Peer 增加 `rx`/`tx`/`lastSeen`；设备页增加“全部测速”；按需提供无头 CLI
    `status` / `logout`。
  - 验收：API 契约测试；fake 状态单测；设备页“全部测速”widget 测试。
  - 状态：已完成并验收（health 字段/错误聚合/内存、设备流量与全量测速、status/logout CLI 与 session 文件实机冒烟）。

- [~] **P1-5 桌面体验补齐**（来源：FlClash）
  - 范围：`app/lib`、`app/windows`。
  - 内容：开机自启（当前用户 Run 项）、启动最小化到托盘、记住窗口位置与大小、设置页
    “使用当前默认网卡”和刷新网卡、日志/配置目录一键打开。
  - 验收：窗口几何持久化与开机自启单元测试；Windows 实机验证托盘启动与恢复。
  - 状态：代码、几何/自启沙箱与偏好测试已完成；待 Release 实机托盘/自启验收。

- [x] **P1-6 资源上限**（来源：ts-proxy）
  - 范围：`core/cmd/tailnet-core`。
  - 内容：评估后为 Go core 设置保守的默认 `GOMEMLIMIT`/`GOGC`（允许环境变量覆盖）；
    在长时间运行与峰值流量下验证不触发频繁 GC，记录默认值依据。
  - 验收：基准/压测记录（内存与延迟）；`/api/health` 可选返回内存指标。
  - 状态：已完成并验收（默认 512 MiB `GOMEMLIMIT`、覆盖测试、/api/health 内存与 docs/performance.md 基准记录）。
