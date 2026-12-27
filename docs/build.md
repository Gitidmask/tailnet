# 构建、打包与 CI

本文说明 `tailnet` v0.1 的 Windows 本地构建、免安装 ZIP、Inno Setup 打包和 GitHub Actions 工作流。项目当前版本为 `0.1.1`。

## 前置环境

| 组件 | 版本 / 要求 | 用途 |
| --- | --- | --- |
| 操作系统 | Windows 10/11 x64 | 当前仅支持 Windows x64 |
| PowerShell | PowerShell 7（`pwsh`） | 运行 `tool/build_windows.ps1` |
| Go | 1.27.1（CI 固定版本；至少满足 `core/go.mod`） | 构建 `tailnet-core.exe` |
| Flutter | 3.50.1（stable，CI 固定版本） | 构建 `tailnet.exe` |
| Visual Studio 2022 | “使用 C++ 的桌面开发”工作负载 | 提供 MSVC、Windows SDK、CMake 工具 |
| Inno Setup | 6.3 及以上（建议最新 6.x） | 编译 `packaging/windows/tailnet.iss`（仅构建安装包时需要） |
| Git | 任意较新版本 | 获取代码与 `app/plugins/prism_ui` 子模块 |

### 环境安装要点

1. **PowerShell 7**：安装后确认 `pwsh --version` 输出 7.x。不要用旧版 Windows PowerShell 代替。
2. **Go 1.27.1**：从 Go 官网下载 Windows x64 安装包，安装后重新打开终端，确认 `go version`。本地版本可以略高于 `core/go.mod` 的最低要求，但建议与 CI 的 `1.27.1` 保持一致。
3. **Flutter 3.50.1**：使用 Flutter 官方安装包、对应版本的 SDK 归档或版本管理工具安装 stable 渠道的 `3.50.1`，确认 `flutter --version` 与 `flutter doctor -v`。Flutter 自带 Dart SDK，无需单独安装 Dart。
4. **Visual Studio 2022**：在 Visual Studio Installer 中勾选“使用 C++ 的桌面开发”，并确保包含 MSVC v143 x64/x86 生成工具、Windows 10/11 SDK，以及“适用于 Windows 的 C++ CMake 工具”。如果 `flutter doctor -v` 报 CMake 或 Ninja 缺失，请一并安装。
5. **Inno Setup 6**：从 Inno Setup 官网安装 6.3 或更高版本。`tool/build_windows.ps1` 会先查找 `PATH` 中的 `iscc`，再检查 `C:\Program Files (x86)\Inno Setup 6\ISCC.exe`。如果安装在自定义目录且 `iscc` 不在 `PATH`，请手动把安装目录加入 `PATH`。
6. **Git 子模块**：仓库包含 `app/plugins/prism_ui` 子模块，克隆时必须初始化：

   ```powershell
   git clone --recurse-submodules https://github.com/Gitidmask/tailnet.git
   cd tailnet
   # 已有仓库：
   git submodule update --init --recursive
   ```

   为避免 Windows 路径长度限制导致 CMake/Flutter 失败，可执行：

   ```powershell
   git config --global core.longpaths true
   ```

## 网络与代理环境变量

下载 Go 模块、Flutter 依赖或安装包时如网络较慢，可在当前 PowerShell 7 会话中临时设置代理。请将示例地址替换为你自己的代理地址，不要把真实代理地址写入仓库文件：

```powershell
$env:HTTP_PROXY = 'http://proxy.example.com:8080'
$env:HTTPS_PROXY = 'http://proxy.example.com:8080'
$env:NO_PROXY = '127.0.0.1,localhost,::1'
```

仅 Git 访问 GitHub 需要代理时，可单独配置：

```powershell
git config --global http.proxy 'http://proxy.example.com:8080'
git config --global https.proxy 'http://proxy.example.com:8080'
# 用完后取消：
git config --global --unset http.proxy
git config --global --unset https.proxy
```

代理环境变量只影响当前终端会话；关闭终端即失效。CI 中通常不需要这些设置，除非自建 runner 的网络环境要求代理。

## 本地构建

在仓库根目录执行：

```powershell
pwsh -NoProfile -File tool/build_windows.ps1
```

脚本基于 `$PSScriptRoot` 定位仓库根目录，可从任意当前目录调用；它会按顺序执行：

1. 检查 `go` 和 `flutter` 是否存在。
2. 运行 `go test ./...`（除非指定 `-SkipTests`）。
3. 在 `core/` 中构建 `core/build/tailnet-core.exe`（控制台子系统，供服务与 CLI 使用）和
   `core/build/tailnet-core-launcher.exe`（GUI 子系统，供桌面端隐藏控制台启动）：

   ```powershell
   go build -trimpath -ldflags "-s -w" -o build/tailnet-core.exe ./cmd/tailnet-core
   go build -trimpath -ldflags "-s -w -H=windowsgui" -o build/tailnet-core-launcher.exe ./cmd/tailnet-core-launcher
   ```

4. 在 `app/` 中运行 `flutter pub get`、`flutter test`（除非指定 `-SkipTests`）和 `flutter build windows --release`。
5. 把 `core/build/tailnet-core.exe` 与 `core/build/tailnet-core-launcher.exe` 复制到
   `app/build/windows/x64/runner/Release/`。
6. 调用 `tool/package_portable.ps1` 校验 `app/build/windows/x64/runner/Release/`，生成 `dist/tailnet-windows-x64-portable.zip`。
7. 未指定 `-SkipInstaller` 时，查找 `iscc` 并编译 `packaging/windows/tailnet.iss`，生成 `dist/tailnet-windows-x64-setup.exe`。

### 脚本参数

| 参数 | 默认 | 说明 |
| --- | --- | --- |
| `-SkipTests` | 关闭 | 跳过 `go test ./...` 与 `flutter test` |
| `-SkipInstaller` | 关闭 | 跳过 Inno Setup；保留便携目录，并照常生成免安装 ZIP |
| `-Configuration` | `Release` | Release 构建配置；当前脚本只接受 `Release`，与安装包路径和发布流程一致 |

示例：

```powershell
pwsh -NoProfile -File tool/build_windows.ps1 -SkipTests
pwsh -NoProfile -File tool/build_windows.ps1 -SkipInstaller
```

只重新生成免安装 ZIP（不重新编译 Go/Flutter）：

```powershell
pwsh -NoProfile -File tool/package_portable.ps1 `
  -SourceDir app\build\windows\x64\runner\Release `
  -OutputPath dist\tailnet-windows-x64-portable.zip
```

### 手动执行等价步骤

如需逐步排查，可在 PowerShell 7 中依次执行：

```powershell
Push-Location core
go test ./...
go vet ./...
New-Item -ItemType Directory -Force -Path build | Out-Null
go build -trimpath -ldflags "-s -w" -o build/tailnet-core.exe ./cmd/tailnet-core
go build -trimpath -ldflags "-s -w -H=windowsgui" -o build/tailnet-core-launcher.exe ./cmd/tailnet-core-launcher
Pop-Location

Push-Location app
flutter pub get
flutter analyze
flutter test
flutter build windows --release
Copy-Item -LiteralPath ..\core\build\tailnet-core.exe `
  -Destination build\windows\x64\runner\Release\tailnet-core.exe -Force
Copy-Item -LiteralPath ..\core\build\tailnet-core-launcher.exe `
  -Destination build\windows\x64\runner\Release\tailnet-core-launcher.exe -Force
Pop-Location

pwsh -NoProfile -File tool/package_portable.ps1 `
  -SourceDir app\build\windows\x64\runner\Release `
  -OutputPath dist\tailnet-windows-x64-portable.zip

iscc packaging/windows/tailnet.iss
```

注意：

- `go build -o build/tailnet-core.exe` 中的 `build` 是相对于 `core/` 的路径，最终文件是 `core/build/tailnet-core.exe`。不要在 `core/` 内再写 `-o core/build/...`，否则会变成 `core/core/build/...`。
- `tailnet-core.exe` 与 `tailnet-core-launcher.exe` 必须一起复制到 `app/build/windows/x64/runner/Release/`；桌面端优先通过 launcher 隐藏启动 core，缺少 core 或 launcher 都会导致应用无法启动 sidecar。
- 不运行 `flutter build windows --release` 就无法生成 `app/build/windows/x64/runner/Release/`，Inno Setup 会因找不到源文件失败。
- 免安装 ZIP 只打包 `app/build/windows/x64/runner/Release/` 的现有内容；手工执行时必须先完成 core 复制，再运行 `tool/package_portable.ps1`，否则会因缺少 `tailnet-core.exe` 或 `tailnet-core-launcher.exe` 失败。

## 构建产物

### 便携目录

`app/build/windows/x64/runner/Release/` 包含运行所需的完整文件：

- `tailnet.exe`：Flutter 桌面端；
- `tailnet-core.exe`：Go core（同时支持终端 CLI `status` / `logout`）；
- `tailnet-core-launcher.exe`：桌面端隐藏控制台启动器；
- Flutter 与插件的 DLL；
- `data/`：Flutter 资源、AOT 库和应用数据。

### 免安装 ZIP

`tool/package_portable.ps1` 将 `app/build/windows/x64/runner/Release/` 打包为 `dist/tailnet-windows-x64-portable.zip`，打包前后会做以下校验：

- 打包前检查 Release 目录中必需的文件与目录：`tailnet.exe`、`tailnet-core.exe`、`tailnet-core-launcher.exe`、`flutter_windows.dll`、`data/app.so`、`data/icudtl.dat`、`data/flutter_assets`；
- 打包后重新打开 ZIP，确认上述必需条目全部存在；
- 拒绝包含 Inno Setup 卸载器 `unins000.exe` / `unins000.dat` 的产物；
- 输出 `Portable ZIP`、`entries` 与 `bytes`，用于本地核对和 CI 日志。

免安装 ZIP 是 Release 目录的直接压缩包，不包含安装器或卸载器。解压到任意可写目录后直接运行 `tailnet.exe` 即可；配置、Tailscale 状态、日志与界面偏好默认仍写入 `%APPDATA%\tailnet`，移动或删除解压目录不会删除该数据目录。需要重新生成时可单独运行 `tool/package_portable.ps1`（见上一节示例）。

### Inno Setup 安装包

`packaging/windows/tailnet.iss` 负责打包 `app/build/windows/x64/runner/Release/` 整个目录：

- `AppName=tailnet`、`AppVersion=0.1.1`、`AppPublisher=tailnet`；
- `PrivilegesRequired=lowest`，`DefaultDirName={localappdata}\Programs\tailnet`，按当前用户安装，无需管理员权限；
- `ArchitecturesAllowed=x64compatible` 与 `ArchitecturesInstallIn64BitMode=x64compatible`；
- `CloseApplications=yes`：升级或覆盖安装时由 Restart Manager 尝试关闭占用文件的运行中程序；
- 开始菜单快捷方式、可选桌面快捷方式、卸载入口；
- 使用 Flutter 默认图标 `app/windows/runner/resources/app_icon.ico`；
- `OutputDir={#ProjectRoot}\dist`，`OutputBaseFilename=tailnet-windows-x64-setup`，最终产物为仓库根目录下的 `dist/tailnet-windows-x64-setup.exe`。

`.iss` 通过 `AddBackslash(SourcePath) + "..\.."` 推导出仓库根目录，源目录、图标和输出目录均使用完整路径，因此可从任意工作目录调用；在仓库根目录执行 `iscc packaging/windows/tailnet.iss` 即可。安装包不包含额外下载步骤；`tailnet-core.exe` 与 `tailnet-core-launcher.exe` 必须已经在 Release 目录中。

安装包与免安装 ZIP 是两个独立产物：安装包提供安装/卸载与快捷方式，免安装 ZIP 仅需解压即可运行，二者不会互相包含。

版本升级时，请同步检查以下位置，避免安装包、文件属性与 API 版本不一致：

- `app/windows/runner/Runner.rc`（Windows 文件版本资源，当前为 `0.1.1`）；
- `packaging/windows/tailnet.iss`（`AppVersion`，当前为 `0.1.1`）；
- `docs/api-contract.md` 中的版本字段；
- `app/pubspec.yaml`（Flutter 构建版本，需与发布元数据保持一致；该文件由 UI 侧维护）。
- `tool/package_portable.ps1` 中的 Release 必需条目列表（若 Flutter 输出运行库或资源路径变化）。

## GitHub Actions

工作流位于 `.github/workflows/windows.yml`。

### 触发与约束

- `push`：`main` 分支，以及 `v*` tag；
- `pull_request`：目标分支为 `main`；
- `workflow_dispatch`：手动触发；
- 运行环境为 `windows-2022`，每个 job 的 `timeout-minutes` 为 60；
- 并发组为 `windows-${{ github.ref }}`；非 tag 引用会取消同一引用的旧运行，tag 发布不会被取消；
- 顶层权限为 `contents: read`，只有 release job 提升为 `contents: write`。

### 构建 job

1. `actions/checkout@v4`，启用 `submodules: recursive`；
2. `actions/setup-go@v5`，Go `1.27.1`，缓存键依赖 `core/go.sum`；
3. `subosito/flutter-action@v2`，Flutter `3.50.1`、stable 渠道、启用缓存；
4. 在 `core/` 执行 `go test ./...`、`go vet ./...` 和 Go 构建（`tailnet-core.exe` 与 `tailnet-core-launcher.exe`）；
5. 在 `app/` 执行 `flutter pub get`、`flutter analyze`、`flutter test`、`flutter build windows --release`；
6. 复制 `core/build/tailnet-core.exe` 与 `core/build/tailnet-core-launcher.exe` 到 `app/build/windows/x64/runner/Release/`；
7. 执行 `tool/package_portable.ps1 -SourceDir app/build/windows/x64/runner/Release -OutputPath dist/tailnet-windows-x64-portable.zip`，生成并校验免安装 ZIP；
8. 检查 `iscc`；不存在时执行 `choco install innosetup -y --no-progress`，并确保 Inno Setup 目录进入后续步骤的 `PATH`；
9. 执行 `iscc packaging/windows/tailnet.iss`；
10. 使用 `actions/upload-artifact@v4` 上传 `dist/tailnet-windows-x64-setup.exe` 与 `dist/tailnet-windows-x64-portable.zip`，artifact 名称为 `tailnet-windows-x64`，`if-no-files-found: error`。

### 发布 job

只有 `push` 且引用为 `refs/tags/v*`、并且当前仓库不是 fork 时才会运行：

1. 下载 `tailnet-windows-x64` artifact；
2. 使用 `softprops/action-gh-release@v2` 创建 GitHub Release，同时上传 `tailnet-windows-x64-setup.exe` 与 `tailnet-windows-x64-portable.zip`，并自动生成 release notes；`fail_on_unmatched_files: true` 会确保缺少任一产物时发布失败。

普通推送、Pull Request 和 `workflow_dispatch` 不会创建 Release。fork 仓库即使推送 `v*` tag，也会执行构建并上传 artifact，但会跳过 release job，避免 fork 的只读 `GITHUB_TOKEN` 让发布步骤失败；需要发布时请在具备写权限的上游仓库触发，或手动下载 artifact。

发布 tag 示例：

```powershell
git tag v0.1.1
git push origin v0.1.1
```

## 常见错误与排查

### `go` 或 `flutter` 不是可识别的命令

确认安装目录已加入当前用户的 `PATH`，并重新打开 PowerShell 7。执行：

```powershell
Get-Command go
Get-Command flutter
go version
flutter --version
```

### `go: cannot find main module`

Go 命令必须在 `core/` 目录执行，因为 Go module 位于 `core/go.mod`。使用脚本或手动先 `Push-Location core`。同时确认 `core/cmd/tailnet-core/` 已存在。

### Flutter 找不到 Visual Studio 或 Windows SDK

运行 `flutter doctor -v` 查看具体缺失组件。到 Visual Studio Installer 确认已安装“使用 C++ 的桌面开发”、MSVC v143 和 Windows 10/11 SDK。修改后重新打开终端；必要时执行 `flutter clean` 再 `flutter pub get`。

### `Building with plugins requires symlink support`

Flutter 会在 `app/windows/flutter/ephemeral/.plugin_symlinks/` 下为 Windows 插件创建符号链接。普通用户创建符号链接需要 Windows 开发者模式，或以管理员身份运行终端：

1. 打开“设置 → 系统 → 开发者选项”，启用“开发人员模式”（Windows 10 版本不低于 14972）。
2. 或在已提升权限的终端中执行构建。

CI 的 `windows-2022` runner 具备所需权限；此限制只影响未启用开发者模式的本地普通用户终端。

### 找不到 `app/plugins/prism_ui` 或插件注册失败

子模块未初始化：

```powershell
git submodule update --init --recursive
```

### 找不到 `iscc` 或 Inno Setup 报未知架构

- `tool/build_windows.ps1` 在未指定 `-SkipInstaller` 时会明确报错，不会静默跳过。安装 Inno Setup 6.3+，确认 `ISCC.exe` 位于 `PATH` 或默认目录 `C:\Program Files (x86)\Inno Setup 6\ISCC.exe`。
- 报 `Unknown architecture "x64compatible"` 说明 Inno Setup 版本过旧，请升级到 6.3 及以上。
- 只验证 Flutter/Go 产物时可运行 `pwsh -NoProfile -File tool/build_windows.ps1 -SkipInstaller`。

### Inno Setup 报源文件不存在

确认已经完成 `flutter build windows --release`，并且 `app/build/windows/x64/runner/Release/tailnet.exe` 与 `tailnet-core.exe` 存在。检查是否误用了 `Debug` 或 `Profile` 输出目录；当前 `.iss` 只打包 `Release`。

### 免安装 ZIP 打包或校验失败

`tool/package_portable.ps1` 在打包前检查 Release 目录，并在打包后重新读取 ZIP 校验必需条目：

- 报 `Release directory is missing required item: ...`：确认已完成 `flutter build windows --release`，并把 `tailnet-core.exe`、`tailnet-core-launcher.exe` 复制到 `app/build/windows/x64/runner/Release/`；若缺少 `data/flutter_assets` 等 Flutter 产物，重新执行 `flutter build windows --release`。
- 报 `Portable ZIP must not contain Inno Setup uninstaller files.`：源目录混入了 `unins000.exe` 或 `unins000.dat`，清理源目录后重新生成。
- 报 `Portable ZIP is missing required entry: ...`：重新运行脚本；若持续失败，检查目标磁盘剩余空间及 `Compress-Archive` 的报错。

### `flutter pub get`、Go 模块下载或子模块拉取超时

在当前终端临时设置代理环境变量（示例地址仅作占位）：

```powershell
$env:HTTP_PROXY = 'http://proxy.example.com:8080'
$env:HTTPS_PROXY = 'http://proxy.example.com:8080'
```

重试失败的命令。不要把真实代理地址或凭据写入仓库文件。Go 代理异常时可检查 `go env GOPROXY`；Git 子模块失败时检查 `git config --global --get http.proxy` 是否指向可用代理。

### 安装包或目录里缺少 `tailnet-core.exe`

检查 `core/build/tailnet-core.exe` 与 `core/build/tailnet-core-launcher.exe` 是否生成，以及是否复制到 `app/build/windows/x64/runner/Release/`。脚本在复制后会校验文件存在；如果手工执行，必须在运行 `iscc` 之前完成复制。

同一检查也适用于免安装 ZIP：`tool/package_portable.ps1` 会在缺少 core 或 launcher 时直接失败，不会产出残缺 ZIP。

### 安装/覆盖时提示文件被占用

先退出 `tailnet.exe`，并确认托盘中没有残留进程。`.iss` 已开启 `CloseApplications=yes`，但被杀毒软件、外部调试器或手动启动的 `tailnet-core.exe` 锁定的文件仍可能阻止覆盖。结束相关进程或重启后再安装。

### CI 构建或打包失败

- 检查 Go/Flutter 固定版本是否可在 `windows-2022` 下载，以及 `core/go.sum`、`app/pubspec.lock` 是否已提交；
- 检查 `choco install innosetup -y --no-progress` 步骤的输出；若 runner 已预装但不在 `PATH`，脚本会使用默认路径并追加到 `GITHUB_PATH`；
- 检查 artifact 上传路径 `dist/tailnet-windows-x64-setup.exe` 是否与 `.iss` 的 `OutputDir` / `OutputBaseFilename` 一致，以及 `dist/tailnet-windows-x64-portable.zip` 是否由 `Build portable ZIP` 步骤生成；
- 如果 Release 缺少免安装 ZIP，确认 `Build portable ZIP`、`Upload Windows installer` 与 `Publish GitHub Release` 三处的文件名均为 `tailnet-windows-x64-portable.zip`；
- 如果 fork 仓库的 tag 没有生成 Release，这是设计行为：查看 `Build Windows x64` job 的 artifact，或在上游非 fork 仓库触发。

### 本地代理端口被占用

这不是构建错误。`127.0.0.1:7891` 被其他程序占用时，在 `tailnet.exe` 设置中修改 `listenAddr` 为其他环回端口，并同步修改浏览器/应用的代理地址。

### PowerShell 报 `-Configuration` 不支持 Debug/Profile

当前 `tool/build_windows.ps1` 只支持 `-Configuration Release`，因为安装脚本仅打包 `app/build/windows/x64/runner/Release/`。如需调试构建，请直接运行 `flutter build windows --debug` 或 `--profile`，不要使用安装包脚本。
