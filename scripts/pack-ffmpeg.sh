# 仅用于验证/重新生成内置压缩包（Git Bash / macOS / Linux）。
# 需要系统里有 zip 命令；没有的话直接在 Windows 上运行 scripts/pack-ffmpeg.ps1 即可。
#
# 用法: scripts/pack-ffmpeg.sh <含 ffmpeg.exe 与 ffprobe.exe 的目录>
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SRC="${1:-}"
if [ -z "$SRC" ] || [ ! -d "$SRC" ]; then
  echo "用法: $0 <ffmpeg 目录>" >&2
  exit 1
fi
command -v zip >/dev/null 2>&1 || { echo "未找到 zip 命令，请在 Windows 上使用 scripts/pack-ffmpeg.ps1" >&2; exit 1; }

TOOL_DIR="$SRC"
[ -f "$SRC/ffmpeg.exe" ] || TOOL_DIR="$SRC/bin"
[ -f "$TOOL_DIR/ffmpeg.exe" ] || { echo "在 $SRC 中找不到 ffmpeg.exe" >&2; exit 1; }
[ -f "$TOOL_DIR/ffprobe.exe" ] || { echo "在 $SRC 中找不到 ffprobe.exe" >&2; exit 1; }

OUT="$ROOT/internal/ffmpeg/bin/windows-amd64/ffmpeg-bundle.zip"
mkdir -p "$(dirname "$OUT")"
rm -f "$OUT"

FILES=(ffmpeg.exe ffprobe.exe)
for extra in LICENSE README.txt; do
  [ -f "$TOOL_DIR/$extra" ] && FILES+=("$extra")
done

(cd "$TOOL_DIR" && zip -9 -q "$OUT" "${FILES[@]}")
ls -lh "$OUT"
echo "已生成 $OUT（如替换了版本，请同步修改 internal/ffmpeg/runtime.go 的 BundleVersion）"
