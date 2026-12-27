# 性能、资源上限与流量控制记录

本文记录 `tailnet-core.exe` 的默认资源上限、代理引擎基准、控制 API 延迟和 Windows 实机网卡绑定证据。测量对象是 2026-12-27 本地构建的 `core`（Go `1.23.6 windows/amd64`）；CI 使用 Go `1.27.1` 重新构建并运行测试。

## 默认资源上限

`core/cmd/tailnet-core/resources.go` 在环境变量 `GOMEMLIMIT` 未设置或为空值时调用
`debug.SetMemoryLimit(512 << 20)`，即 512 MiB 软上限，并在日志中记录生效值。若用户显式设置
`GOMEMLIMIT`，保留该覆盖值且不写入默认值；`GOGC` 保持 Go 运行时默认值，不做额外调整。

选择 512 MiB 的依据：

- 实测空载 `tailnet-core.exe` 的进程工作集约 22 MiB、私有内存约 21 MiB，Go heap 约
  1.7 MiB；512 MiB 给 `tsnet`/netstack、连接缓冲区、goroutine 栈和突发 GC 留出充足余量。
- 上限是 Go 软内存限制，而不是硬性 Job 内存封顶；达到上限时运行时提高 GC 频率，避免正常
  长连接被直接终止。
- 可以以环境变量覆盖，便于在较大 tailnet/高并发场景下按机器资源调整。

`GOMEMLIMIT` 默认与覆盖行为由单元测试覆盖：

```powershell
cd core
go test -count=1 -run 'TestP1(MemoryLimit|ApplyDefaultMemoryLimit)' -v ./cmd/tailnet-core
```

## 测量环境

- Windows 11 专业版，Build 26300，x64
- Intel Core i5-14600K（20 逻辑处理器），约 64 GiB 内存
- Go `go1.23.6 windows/amd64`
- `tailnet-core.exe` 本地构建，`GOMEMLIMIT` 未设置

## 代理引擎基准

命令：

```powershell
cd core
go test -run '^$' -bench 'BenchmarkProxy' -benchmem -benchtime=2s ./internal/proxy
```

结果（2026-12-27）：

| 基准 | 迭代 | 延迟 | 吞吐 | 分配 | 分配次数 |
| --- | ---: | ---: | ---: | ---: | ---: |
| `BenchmarkProxyHTTPForward`（1 KiB 响应） | 19,534 | 121,303 ns/op | 8.44 MB/s | 46,392 B/op | 162 allocs/op |
| `BenchmarkProxyConnectEcho`（CONNECT + 1 KiB echo + close） | 5,133 | 527,014 ns/op | 1.94 MB/s | 126,090 B/op | 132 allocs/op |

基准范围说明：

- 上游是同一台机器上的 loopback TCP/HTTP 测试服务器；测试用 policy dialer 模拟已授权的
  `ViaTailscale=true` 路径，避免依赖真实 Tailscale 登录状态。
- `BenchmarkProxyHTTPForward` 包含 HTTP 代理请求、共享 `http.Transport`、1 KiB 响应和客户端
  读取；使用 keep-alive 连接。
- `BenchmarkProxyConnectEcho` 每次迭代完成一次 CONNECT 握手、1 KiB 双向隧道传输和关闭，因此
  测量的是短连接路径而不是长连接纯吞吐。
- 这些数字用于回归比较和证明本地代理开销可控，不代表跨公网或 DERP 中继的吞吐。

## 控制 API 与进程内存

以未配置网卡的空载 core 启动（因此不包含 `tsnet` netstack 内存），使用复用的
`System.Net.HttpClient` 顺序请求控制 API：

| 路径 | 请求数 | 平均 | p50 | p95 | p99 | 最大 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `GET /api/status` | 500 | 0.105 ms | 0.097 ms | 0.136 ms | 0.192 ms | 1.512 ms |
| `GET /api/health` | 500 | 0.121 ms | 0.115 ms | 0.149 ms | 0.229 ms | 0.579 ms |

同一进程在请求前后的 `/api/health.memory`：

| 时点 | `heapAllocBytes` | `sysBytes` | `numGC` | `limitBytes` |
| --- | ---: | ---: | ---: | ---: |
| 空载初始 | 841,344 | 8,800,504 | 0 | 536,870,912 |
| 1000 次请求后 | 1,678,768 | 13,584,632 | 1 | 536,870,912 |

请求后进程快照：Working Set 22.01 MiB，Private Bytes 20.93 MiB，13 个线程，211 个句柄。
`limitBytes=536870912` 验证了默认 512 MiB `GOMEMLIMIT` 已通过 `/api/health` 可观测地生效。

## Windows 实机网卡绑定与流量控制

本机两块活动网卡：

| 网卡 | InterfaceIndex | IPv4 | 备注 |
| --- | ---: | --- | --- |
| `WLAN` | 14 | `192.168.31.79/24` | 本机默认路由优先级较低（InterfaceMetric 50） |
| `以太网 5` | 18 | `192.168.31.159/24` | 实际默认出口（InterfaceMetric 20） |

环境门控实机测试：

```powershell
$env:TAILNET_LIVE_INTERFACE = 'WLAN'
$env:TAILNET_LIVE_ALT_INTERFACE = '以太网 5'
$env:TAILNET_LIVE_TARGET = '20.205.243.168:443'
go test -count=1 -v ./internal/bind -run 'TestLive'
```

结果：

- 绑定 `WLAN`（index 14）拨号 `20.205.243.168:443`，连接本地源 IP 为 `192.168.31.79`。
- 绑定 `以太网 5`（index 18）拨号同一目标，连接本地源 IP 为 `192.168.31.159`。
- 使用不存在的接口 index `1048576` 拨号直接失败：
  `bind IPv4 to interface 1048576: An invalid argument was supplied.`，没有回退到系统默认网卡。

为确认流量确实只走选定网卡，对局域网目标 `192.168.31.1:80` 各执行 100 次经 bound dialer 的
TCP 连接，并用 `Get-NetAdapterStatistics` 读取前后增量：

| 选定网卡 | 选定网卡 Rx / Tx 增量 | 另一网卡 Rx / Tx 增量 |
| --- | ---: | ---: |
| `WLAN` | +12,545 / +23,052 bytes | `以太网 5`：+527 / +120 bytes（系统背景流量） |
| `以太网 5` | +13,275 / +22,854 bytes | `WLAN`：+686 / +337 bytes（系统背景流量） |

选定网卡的连接握手流量集中在所选网卡，另一网卡仅有少量背景噪声；结合源 IP 断言、非法接口
Index 拒绝，以及 `core/internal/runtime` 中模拟接口丢失/恢复与 Index 变化重启的确定性测试，
验证了严格绑定和 fail-closed 行为。

为避免中断当前机器的真实网络，没有在实机上禁用活动网卡；接口消失、恢复和同名网卡 Index
变化场景由 `TestManagerInterfaceLossFailsClosedAndRecovers` 与
`TestP1ManagerRestartsOnInterfaceIndexChange` 等测试覆盖。
