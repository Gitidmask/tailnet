# tailnet repository instructions

Independent Windows-first userspace Tailscale HTTP proxy. GPL-3.0.

- `core/`: Go service (`tailnet-core.exe`) using `github.com/metacubex/tailscale/tsnet`,
  Windows interface binding, local HTTP/CONNECT proxy, and local control API.
- `app/`: Flutter Windows desktop UI (`tailnet.exe`) using the `prism_ui` submodule at
  `app/plugins/prism_ui` and FlClash-matching surfaces. FlClash at `D:\MyCode\FlClash` is a
  read-only style reference. Use Flutter 3.50.1 for `app/` (matching CI and FlClash);
  `prism_ui` at the pinned commit uses Flutter 3.50 APIs.
- `docs/api-contract.md` is the shared contract between the Go service and Flutter UI.
- Network downloads may be slow: use `http://192.168.31.111:7890` as the HTTP/HTTPS proxy for
  build/download commands when needed. Never write this address into repository files.
- 千万不要将流量打到有线网卡：未经用户明确允许，任何联网验证、探索或 agent 后台流量都不得
  经有线网卡发送；无法确认出口或检测到有线网卡承载流量时，立即停止联网并报告用户。
- Do not copy secrets (Tailscale auth keys, control tokens) into logs, fixtures, or commits.
- Write tests first for behavior changes and run the relevant checks:
  - Go: `go test ./...`, `go vet ./...`, `gofmt -l .`
  - Flutter: `flutter analyze`, `flutter test`, `dart format --set-exit-if-changed lib test`
- Keep comments minimal; comments only carry what code cannot say.
- File ownership is defined by the Orca task spec. Do not edit files outside your ownership.
- Workers must load `fastsh` with `tool_search` (`mcp__fastsh run run_batch session`) before
  shell work; fall back to native shell only when fastsh cannot express the command.
