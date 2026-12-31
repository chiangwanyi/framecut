#!/usr/bin/env bash
# 一键构建 FrameCut（macOS / Linux / Git Bash）：
#   1. 构建前端（Vue3 + Tailwind → internal/webui/dist）
#   2. 编译 Go 程序，把前端与内置 FFmpeg 压缩包一起嵌入单个可执行文件
#
# 说明：169 MB 的 FFmpeg 压缩包不放在 Git 仓库里。本地缺少它时，脚本会自动从
# GitHub Releases 下载并校验 SHA256；也可以运行 scripts/pack-ffmpeg.sh 从本地
# FFmpeg 重新打包。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

BUNDLE="internal/ffmpeg/bin/windows-amd64/ffmpeg-bundle.zip"
BUNDLE_URL="https://github.com/chiangwanyi/framecut/releases/download/v1.0.0/ffmpeg-bundle.zip"
BUNDLE_SHA="aede008ed56d73a9548c9dd746acf087042e9e5d493f8c38d09eb137974ebc63"

if [ ! -f "$BUNDLE" ]; then
  echo "==> 未找到内置 FFmpeg 压缩包，从 GitHub Releases 下载（约 169 MB，仅首次需要）"
  mkdir -p "$(dirname "$BUNDLE")"
  if ! curl -fL --retry 3 -o "$BUNDLE.download" "$BUNDLE_URL"; then
    rm -f "$BUNDLE.download"
    echo "下载失败：请手动下载 $BUNDLE_URL 放到 $BUNDLE，或用 scripts/pack-ffmpeg.sh <ffmpeg 目录> 重新打包" >&2
    exit 1
  fi
  actual="$(sha256sum "$BUNDLE.download" | awk '{print $1}')"
  if [ "$actual" != "$BUNDLE_SHA" ]; then
    rm -f "$BUNDLE.download"
    echo "SHA256 校验失败（实际 $actual），已删除下载文件" >&2
    exit 1
  fi
  mv "$BUNDLE.download" "$BUNDLE"
fi

command -v npm >/dev/null 2>&1 || { echo "未找到 npm，请先安装 Node.js 18+" >&2; exit 1; }
command -v go >/dev/null 2>&1 || { echo "未找到 go，请先安装 Go 1.24+" >&2; exit 1; }

if [ ! -d web/node_modules ]; then
  echo "==> 安装前端依赖 (npm install)"
  (cd web && npm install)
fi

echo "==> 构建前端 (npm run build)"
(cd web && npm run build)

echo "==> 编译可执行文件 (go build)"
OUT="framecut"
case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*) OUT="framecut.exe" ;;
esac
go build -trimpath -ldflags "-s -w" -o "$OUT" .
ls -lh "$OUT"
echo "构建完成: $ROOT/$OUT"
