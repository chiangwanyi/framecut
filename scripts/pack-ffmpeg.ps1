#requires -Version 5.1
<#
  重新打包内置 FFmpeg 压缩包。
  压缩包会被 //go:embed 编进 framecut.exe，首次运行时自动解压到用户缓存目录。

  用法示例：
    scripts\pack-ffmpeg.ps1 -FFmpegDir 'C:\ffmpeg\bin'
    scripts\pack-ffmpeg.ps1 -FFmpegDir 'C:\ffmpeg' -OutFile 'C:\tmp\ffmpeg-bundle.zip'

  说明：
    - 目录中必须包含 ffmpeg.exe 与 ffprobe.exe（可以同目录，也可以分别在 bin 子目录里）。
    - LICENSE / README.txt 若存在会一并打包，随程序分发的合规说明更完整。
    - 升级内置包后请同步修改 internal/ffmpeg/runtime.go 里的 BundleVersion（缓存目录名）。
#>
param(
    [Parameter(Mandatory = $true)][string]$FFmpegDir,
    [string]$OutFile = ''
)

$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
if (-not $OutFile) {
    $OutFile = Join-Path $root 'internal\ffmpeg\bin\windows-amd64\ffmpeg-bundle.zip'
}
$src = (Resolve-Path $FFmpegDir).Path

function Find-Tool([string]$name) {
    foreach ($candidate in @((Join-Path $src $name), (Join-Path $src "bin\$name"))) {
        if (Test-Path $candidate) { return (Resolve-Path $candidate).Path }
    }
    return $null
}

$ffmpeg = Find-Tool 'ffmpeg.exe'
$ffprobe = Find-Tool 'ffprobe.exe'
if (-not $ffmpeg) { throw "在 $src 中找不到 ffmpeg.exe" }
if (-not $ffprobe) { throw "在 $src 中找不到 ffprobe.exe" }

$toolDir = Split-Path -Parent $ffmpeg
$files = @($ffmpeg, $ffprobe)
foreach ($extra in @('LICENSE', 'README.txt')) {
    $p = Join-Path $toolDir $extra
    if (Test-Path $p) { $files += (Resolve-Path $p).Path }
}

$outDir = Split-Path -Parent $OutFile
if (-not (Test-Path $outDir)) { New-Item -ItemType Directory -Force -Path $outDir | Out-Null }
if (Test-Path $OutFile) { Remove-Item -Force $OutFile }

foreach ($f in $files) { Write-Host "  + $(Split-Path -Leaf $f)" }
Compress-Archive -Path $files -DestinationPath $OutFile -CompressionLevel Optimal

$size = [math]::Round((Get-Item $OutFile).Length / 1MB, 1)
Write-Host "已生成 $OutFile ($size MB)"
Write-Host '提示：若替换了 FFmpeg 版本，请同步更新 internal/ffmpeg/runtime.go 的 BundleVersion 并重新构建。'
