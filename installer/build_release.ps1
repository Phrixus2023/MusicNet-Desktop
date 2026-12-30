# 构建 MusicNet Desktop 本地发行包（exe + 便携 zip + NSIS 安装包）。
# 用法：pwsh -File installer\build_release.ps1
param(
    [string]$Version = '0.1.106',
    [switch]$SkipTests
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not $SkipTests) {
    $env:CGO_ENABLED = '0'
    & go test ./internal/cache ./internal/model ./internal/p2p ./internal/server
    if ($LASTEXITCODE -ne 0) { throw 'go test failed' }
}

$name = "MusicNet-Desktop-v$Version-windows-amd64"
$releaseRoot = Join-Path $root 'release'
$bundle = Join-Path $releaseRoot $name
$zip = Join-Path $releaseRoot "$name.zip"
$setup = Join-Path $releaseRoot "$name-Setup.exe"

New-Item -ItemType Directory -Path (Join-Path $bundle 'docs') -Force | Out-Null
if (Test-Path (Join-Path $bundle 'redist')) { Remove-Item (Join-Path $bundle 'redist') -Recurse -Force }

$env:CGO_ENABLED = '0'
& go build -tags "desktop,production" -trimpath -ldflags "-H windowsgui -s -w -X main.version=$Version" -o (Join-Path $bundle 'musicnet.exe') .
if ($LASTEXITCODE -ne 0) { throw 'go build failed' }

# 统一 Yao 宿主：打包自带 yaod.exe，避免用户机器没有 Yao-Core 源码 / Go 工具链时无法启动 P2P。
$yaoCore = Join-Path (Split-Path -Parent $root) 'Yao-Core'
$yaodOut = Join-Path $bundle 'yaod.exe'
$yaodBuilt = $false
if (Test-Path (Join-Path $yaoCore 'cmd\yaod')) {
    $oldLoc = Get-Location
    Set-Location $yaoCore
    try {
        & go build -trimpath -ldflags "-s -w" -o $yaodOut ./cmd/yaod
        if ($LASTEXITCODE -eq 0) { $yaodBuilt = $true }
    } finally {
        Set-Location $oldLoc
    }
}
if (-not $yaodBuilt) {
    $fallback = Join-Path $yaoCore 'yaod.exe'
    if (Test-Path $fallback) { Copy-Item $fallback $yaodOut -Force; $yaodBuilt = $true }
}
if (-not $yaodBuilt) { throw '未找到或无法构建 yaod.exe（需要同级 Yao-Core 目录）' }

Copy-Item (Join-Path $root 'README.md') (Join-Path $bundle 'README.md') -Force
Copy-Item (Join-Path $root 'docs\HELP.md') (Join-Path $bundle 'docs\HELP.md') -Force
Copy-Item (Join-Path $root 'docs\RELEASE_NOTES.md') (Join-Path $bundle 'RELEASE_NOTES.md') -Force

$exeHash = (Get-FileHash (Join-Path $bundle 'musicnet.exe') -Algorithm SHA256).Hash.ToLower()
$yaodHash = (Get-FileHash (Join-Path $bundle 'yaod.exe') -Algorithm SHA256).Hash.ToLower()
@("SHA256 $exeHash  musicnet.exe", "SHA256 $yaodHash  yaod.exe") | Set-Content (Join-Path $bundle 'SHA256SUMS.txt') -Encoding ascii

if (Test-Path $zip) { Remove-Item $zip -Force }
Compress-Archive -Path $bundle -DestinationPath $zip -CompressionLevel Optimal

$nsis = Get-Command makensis -ErrorAction SilentlyContinue
if (-not $nsis) {
    foreach ($p in @('C:\Program Files (x86)\NSIS\makensis.exe', 'C:\Program Files\NSIS\makensis.exe')) {
        if (Test-Path $p) { $nsis = $p; break }
    }
}
if (-not $nsis) { throw '未找到 makensis.exe，请先安装 NSIS 3（winget install NSIS.NSIS）' }
Push-Location (Join-Path $root 'installer')
try {
    # NSIS 中文脚本需使用带 BOM 的 UTF-8 编码
    $nsiPath = Join-Path $root 'installer\musicnet.nsi'
    $nsiText = [System.IO.File]::ReadAllText($nsiPath, [System.Text.Encoding]::UTF8)
    [System.IO.File]::WriteAllText($nsiPath, $nsiText, (New-Object System.Text.UTF8Encoding($true)))
    & $nsis '/V2' 'musicnet.nsi'
    if ($LASTEXITCODE -ne 0) { throw 'makensis failed' }
} finally {
    Pop-Location
}

$checksums = @(
    "SHA256 $((Get-FileHash $zip -Algorithm SHA256).Hash.ToLower())  $name.zip",
    "SHA256 $((Get-FileHash $setup -Algorithm SHA256).Hash.ToLower())  $name-Setup.exe"
)
$checksums | Set-Content (Join-Path $releaseRoot 'SHA256SUMS.txt') -Encoding ascii
Get-ChildItem $releaseRoot | Select-Object Name, Length, LastWriteTime
