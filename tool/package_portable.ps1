#Requires -Version 7.0
[CmdletBinding()]
param(
    [Parameter(Mandatory)]
    [string]$SourceDir,

    [Parameter(Mandatory)]
    [string]$OutputPath
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$source = [IO.Path]::GetFullPath($SourceDir)
$output = [IO.Path]::GetFullPath($OutputPath)

if (-not (Test-Path -LiteralPath $source -PathType Container)) {
    throw "Release directory not found: $source"
}

$required = @(
    'tailnet.exe',
    'tailnet-core.exe',
    'tailnet-core-launcher.exe',
    'flutter_windows.dll',
    'data/app.so',
    'data/icudtl.dat',
    'data/flutter_assets'
)
foreach ($item in $required) {
    $path = Join-Path $source $item
    if (-not (Test-Path -LiteralPath $path)) {
        throw "Release directory is missing required item: $item"
    }
}

$outputDir = Split-Path -Parent $output
if ($outputDir) {
    New-Item -ItemType Directory -Force -Path $outputDir | Out-Null
}
if (Test-Path -LiteralPath $output) {
    Remove-Item -LiteralPath $output -Force
}

Compress-Archive -Path (Join-Path $source '*') -DestinationPath $output -CompressionLevel Optimal

Add-Type -AssemblyName System.IO.Compression.FileSystem
$archive = [IO.Compression.ZipFile]::OpenRead($output)
try {
    $entries = @(
        $archive.Entries |
            ForEach-Object { $_.FullName -replace '\\', '/' } |
            Where-Object { $_ -and -not $_.EndsWith('/') }
    )
} finally {
    $archive.Dispose()
}

foreach ($item in $required) {
    if (-not ($entries | Where-Object { $_ -eq $item -or $_.StartsWith("$item/") })) {
        throw "Portable ZIP is missing required entry: $item"
    }
}
if ($entries | Where-Object { $_ -match '(^|/)unins000\.(exe|dat)$' }) {
    throw 'Portable ZIP must not contain Inno Setup uninstaller files.'
}

$size = (Get-Item -LiteralPath $output).Length
Write-Host "Portable ZIP: $output"
Write-Host "  entries: $($entries.Count)"
Write-Host "  bytes: $size"
