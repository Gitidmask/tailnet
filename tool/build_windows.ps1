#Requires -Version 7.0
[CmdletBinding()]
param(
    [switch]$SkipTests,
    [switch]$SkipInstaller,
    [ValidateSet('Release')]
    [string]$Configuration = 'Release'
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

if (-not $PSScriptRoot) {
    throw '无法确定脚本所在目录。'
}

$repoRoot = Split-Path -Parent $PSScriptRoot
$coreDir = Join-Path $repoRoot 'core'
$appDir = Join-Path $repoRoot 'app'
$coreOutput = Join-Path $coreDir 'build\tailnet-core.exe'
$launcherOutput = Join-Path $coreDir 'build\tailnet-core-launcher.exe'
$releaseDir = Join-Path $appDir "build\windows\x64\runner\$Configuration"
$releaseCore = Join-Path $releaseDir 'tailnet-core.exe'
$releaseLauncher = Join-Path $releaseDir 'tailnet-core-launcher.exe'
$issPath = Join-Path $repoRoot 'packaging\windows\tailnet.iss'
$distDir = Join-Path $repoRoot 'dist'
$installerPath = Join-Path $distDir 'tailnet-windows-x64-setup.exe'
$portableScript = Join-Path $PSScriptRoot 'package_portable.ps1'
$portableZip = Join-Path $distDir 'tailnet-windows-x64-portable.zip'

function Find-CommandPath {
    param(
        [Parameter(Mandatory)]
        [string]$Name,
        [Parameter(Mandatory)]
        [string]$Hint
    )

    $command = Get-Command -Name $Name -CommandType Application -ErrorAction SilentlyContinue |
        Select-Object -First 1
    if (-not $command) {
        throw "未找到 $Name。$Hint"
    }
    return $command.Source
}

function Invoke-External {
    param(
        [Parameter(Mandatory)]
        [string]$FilePath,
        [Parameter(Mandatory)]
        [string[]]$ArgumentList,
        [Parameter(Mandatory)]
        [string]$WorkingDirectory,
        [Parameter(Mandatory)]
        [string]$Description
    )

    Write-Host "==> $Description"
    Push-Location -LiteralPath $WorkingDirectory
    try {
        & $FilePath @ArgumentList
        if ($LASTEXITCODE -ne 0) {
            throw "$Description 失败，退出码：$LASTEXITCODE"
        }
    } finally {
        Pop-Location
    }
}

function Find-IsccPath {
    $command = Get-Command -Name 'iscc' -CommandType Application -ErrorAction SilentlyContinue |
        Select-Object -First 1
    if ($command) {
        return $command.Source
    }

    $candidates = @()
    if (${env:ProgramFiles(x86)}) {
        $candidates += Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 6\ISCC.exe'
    }
    if ($env:ProgramFiles) {
        $candidates += Join-Path $env:ProgramFiles 'Inno Setup 6\ISCC.exe'
    }
    $candidates += 'C:\Program Files (x86)\Inno Setup 6\ISCC.exe'

    foreach ($candidate in $candidates | Select-Object -Unique) {
        if (Test-Path -LiteralPath $candidate -PathType Leaf) {
            return $candidate
        }
    }
    return $null
}

$go = Find-CommandPath -Name 'go' -Hint '请安装 Go 并确保 go 在 PATH 中。'
$flutter = Find-CommandPath -Name 'flutter' -Hint '请安装 Flutter 并确保 flutter 在 PATH 中。'

if (-not (Test-Path -LiteralPath $coreDir -PathType Container)) {
    throw "未找到 core 目录：$coreDir"
}
if (-not (Test-Path -LiteralPath $appDir -PathType Container)) {
    throw "未找到 app 目录：$appDir"
}

if (-not $SkipTests) {
    Invoke-External -FilePath $go -ArgumentList @('test', './...') -WorkingDirectory $coreDir -Description '运行 go test ./...'
}

New-Item -ItemType Directory -Force -Path (Join-Path $coreDir 'build') | Out-Null
Invoke-External -FilePath $go -ArgumentList @(
    'build',
    '-trimpath',
    '-ldflags',
    '-s -w',
    '-o',
    'build/tailnet-core.exe',
    './cmd/tailnet-core'
) -WorkingDirectory $coreDir -Description '构建 tailnet-core.exe'

if (-not (Test-Path -LiteralPath $coreOutput -PathType Leaf)) {
    throw "Go 构建未生成预期文件：$coreOutput"
}

Invoke-External -FilePath $go -ArgumentList @(
    'build',
    '-trimpath',
    '-ldflags',
    '-s -w -H=windowsgui',
    '-o',
    'build/tailnet-core-launcher.exe',
    './cmd/tailnet-core-launcher'
) -WorkingDirectory $coreDir -Description '构建 tailnet-core-launcher.exe'

if (-not (Test-Path -LiteralPath $launcherOutput -PathType Leaf)) {
    throw "Go 构建未生成预期文件：$launcherOutput"
}

Invoke-External -FilePath $flutter -ArgumentList @('pub', 'get') -WorkingDirectory $appDir -Description '运行 flutter pub get'

if (-not $SkipTests) {
    Invoke-External -FilePath $flutter -ArgumentList @('test') -WorkingDirectory $appDir -Description '运行 flutter test'
}

Invoke-External -FilePath $flutter -ArgumentList @('build', 'windows', '--release') -WorkingDirectory $appDir -Description '运行 flutter build windows --release'

$appExe = Join-Path $releaseDir 'tailnet.exe'
if (-not (Test-Path -LiteralPath $releaseDir -PathType Container)) {
    throw "Flutter 输出目录不存在：$releaseDir"
}
if (-not (Test-Path -LiteralPath $appExe -PathType Leaf)) {
    throw "Flutter 构建未生成预期文件：$appExe"
}

Copy-Item -LiteralPath $coreOutput -Destination $releaseCore -Force
if (-not (Test-Path -LiteralPath $releaseCore -PathType Leaf)) {
    throw "复制 tailnet-core.exe 失败：$releaseCore"
}
Copy-Item -LiteralPath $launcherOutput -Destination $releaseLauncher -Force
if (-not (Test-Path -LiteralPath $releaseLauncher -PathType Leaf)) {
    throw "复制 tailnet-core-launcher.exe 失败：$releaseLauncher"
}

$pwsh = Join-Path $PSHOME 'pwsh.exe'
if (-not (Test-Path -LiteralPath $pwsh -PathType Leaf)) {
    throw "未找到 PowerShell 7 可执行文件：$pwsh"
}
New-Item -ItemType Directory -Force -Path $distDir | Out-Null
Invoke-External -FilePath $pwsh -ArgumentList @(
    '-NoProfile',
    '-File',
    $portableScript,
    '-SourceDir',
    $releaseDir,
    '-OutputPath',
    $portableZip
) -WorkingDirectory $repoRoot -Description '构建免安装 ZIP'

if ($SkipInstaller) {
    Write-Host '已跳过 Inno Setup 安装包（-SkipInstaller）。'
} else {
    $iscc = Find-IsccPath
    if (-not $iscc) {
        throw '未找到 Inno Setup 编译器 iscc。请安装 Inno Setup 6（建议 6.3 及以上），将 ISCC.exe 加入 PATH，或使用 -SkipInstaller 跳过安装包构建。'
    }
    if (-not (Test-Path -LiteralPath $issPath -PathType Leaf)) {
        throw "未找到 Inno Setup 脚本：$issPath"
    }

    New-Item -ItemType Directory -Force -Path $distDir | Out-Null
    Invoke-External -FilePath $iscc -ArgumentList @($issPath) -WorkingDirectory $repoRoot -Description '构建 Inno Setup 安装包'
    if (-not (Test-Path -LiteralPath $installerPath -PathType Leaf)) {
        throw "Inno Setup 未生成预期文件：$installerPath"
    }
}

Write-Host ''
Write-Host 'Windows 构建完成：'
Write-Host "  便携目录：$releaseDir"
Write-Host "  免安装 ZIP：$portableZip"
if ($SkipInstaller) {
    Write-Host '  安装包：已跳过（-SkipInstaller）'
} else {
    Write-Host "  安装包：$installerPath"
}
