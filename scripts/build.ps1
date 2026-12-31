#requires -Version 5.1
<#
  一键构建 FrameCut（Windows）：
    1. 构建前端（Vue3 + Tailwind → internal\webui\dist）
    2. 编译 Go 程序，把前端与内置 FFmpeg 压缩包一起嵌入 framecut.exe

  说明：169 MB 的 FFmpeg 压缩包不放在 Git 仓库里。本地缺少它时，脚本会自动从
  GitHub Releases 下载并校验 SHA256；也可以运行 scripts\pack-ffmpeg.ps1 从本地
  FFmpeg 重新打包。
#>
$ErrorActionPreference = 'Stop'

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$bundle = 'internal\ffmpeg\bin\windows-amd64\ffmpeg-bundle.zip'
$bundleUrl = 'https://github.com/chiangwanyi/framecut/releases/download/v1.0.0/ffmpeg-bundle.zip'
$bundleSha = 'aede008ed56d73a9548c9dd746acf087042e9e5d493f8c38d09eb137974ebc63'

if (-not (Test-Path $bundle)) {
    Write-Host '==> 未找到内置 FFmpeg 压缩包，从 GitHub Releases 下载（约 169 MB，仅首次需要）'
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $bundle) | Out-Null
    $tmp = "$bundle.download"
    $oldProgress = $ProgressPreference
    $ProgressPreference = 'SilentlyContinue'
    try {
        Invoke-WebRequest -Uri $bundleUrl -OutFile $tmp -UseBasicParsing
        $hash = (Get-FileHash $tmp -Algorithm SHA256).Hash.ToLower()
        if ($hash -ne $bundleSha) { throw "SHA256 校验失败（实际 $hash）" }
        Move-Item -Force $tmp $bundle
    } catch {
        if (Test-Path $tmp) { Remove-Item -Force $tmp }
        throw "下载内置 FFmpeg 压缩包失败: $($_.Exception.Message)`n可手动下载 $bundleUrl 放到 $bundle，或运行 scripts\pack-ffmpeg.ps1 -FFmpegDir <目录> 从本地 FFmpeg 重新打包"
    } finally {
        $ProgressPreference = $oldProgress
    }
}

if (-not (Get-Command npm -ErrorAction SilentlyContinue)) { throw '未找到 npm，请先安装 Node.js 18+' }
if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw '未找到 go，请先安装 Go 1.24+' }

Push-Location web
try {
    if (-not (Test-Path 'node_modules')) {
        Write-Host '==> 安装前端依赖 (npm install)'
        npm install
        if ($LASTEXITCODE -ne 0) { throw 'npm install 失败' }
    }
    Write-Host '==> 构建前端 (npm run build)'
    npm run build
    if ($LASTEXITCODE -ne 0) { throw '前端构建失败' }
} finally {
    Pop-Location
}

Write-Host '==> 编译可执行文件 (go build)'
go build -trimpath -ldflags '-s -w' -o framecut.exe .
if ($LASTEXITCODE -ne 0) { throw 'Go 构建失败' }

$size = [math]::Round((Get-Item framecut.exe).Length / 1MB, 1)
Write-Host "构建完成: $root\framecut.exe ($size MB)"
Write-Host '运行: .\framecut.exe -open'
