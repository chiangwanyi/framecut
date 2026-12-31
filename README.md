# 帧间 FrameCut

基于 **Go + FFmpeg** 的本地视频粗剪与压缩工具。前端是 **Vue 3 + Tailwind CSS**，构建后与 **FFmpeg 运行时一起嵌入单个可执行文件** —— 拷贝一个 `framecut.exe` 就能用，目标机器不需要安装 Go、Node、FFmpeg，也不用配置 PATH。

> **下载**：已构建好的 `framecut.exe`（Windows x64，约 177 MB）与内置 FFmpeg 压缩包见 [Releases](https://github.com/chiangwanyi/framecut/releases/latest)。

![粗剪台](docs/screenshot-cut.png)

## 功能

- **粗剪台**：在时间线上拆分、修剪、剪除、重排片段，实时预览成片效果，一键导出。
  - 成片预览会按片段顺序播放并自动跳过已剪除内容，也可以切回原片预览。
  - 精准重编码（逐帧精确，H.264 CRF 18 / 21 / 24 三档）与快速拼接（不重编码，秒级出片）两种导出模式。
  - 撤销 / 重做、片段上移下移、时间线缩放、键盘快捷键。
- **压缩工坊**：两种压缩方式，实时预估输出体积与码率。
  - **目标大小**：两遍编码（2-pass），按目标体积反推视频码率，尽量贴近目标大小。
  - **画质优先**：CRF 单遍编码（16–35），体积随画面复杂度浮动。
  - 可选 H.264 / H.265（HEVC，带 `hvc1` 标签）、分辨率（原始 / 1080P / 720P / 480P / 360P，不放大）、帧率、音频保留或移除、音频码率、编码速度。
- **任务中心**：导出任务串行排队，进度、速度、剩余时间实时刷新；支持预览成片、下载、取消、删除。重启程序时，被中断的任务会自动标记为失败并保留全部历史记录。
- **素材库**：拖拽或点击上传（单文件最大 16 GB），自动探测分辨率、帧率、编码与时长；浏览器无法直接播放的素材（如 MKV）会在后台生成 H.264 预览代理。

| 压缩工坊 | 任务中心 |
| --- | --- |
| ![压缩工坊](docs/screenshot-compress.png) | ![任务中心](docs/screenshot-jobs.png) |

## 快速开始

### 直接运行

从 [Releases](https://github.com/chiangwanyi/framecut/releases/latest) 下载 `framecut.exe`，然后：

```powershell
.\framecut.exe -open
```

首次启动会把内置的 FFmpeg 解压到用户缓存目录（约 450 MB，只需一次），随后自动打开 `http://127.0.0.1:8787`。

### 命令行参数

| 参数 | 默认值 | 说明 |
| --- | --- | --- |
| `-addr` | `127.0.0.1:8787` | HTTP 监听地址；只允许本机访问时保持默认即可 |
| `-data` | `framecut-data` | 素材与导出文件的存放目录（相对当前工作目录） |
| `-open` | `false` | 启动后自动用默认浏览器打开页面 |
| `-version` | — | 打印版本号后退出 |

## 内置 FFmpeg

- 内置的是 [gyan.dev](https://www.gyan.dev/ffmpeg/builds/) 的 **FFmpeg 9.0.2 full build**（GPLv3，含 libx264 / libx265 / AAC 等编码器），打包为 `internal/ffmpeg/bin/windows-amd64/ffmpeg-bundle.zip`（约 169 MB，内含 `ffmpeg.exe`、`ffprobe.exe`、`LICENSE`、`README.txt`），通过 `//go:embed` 直接编译进 `framecut.exe`。
- 该压缩包超过 GitHub 单文件 100 MB 的限制，因此**不在 Git 仓库中**，而是作为 [v1.0.1 Release](https://github.com/chiangwanyi/framecut/releases/tag/v1.0.1) 的附件托管；`scripts/build.*` 在本地缺少它时会自动下载并校验 SHA256（见「从源码构建」）。
- 首次运行时解压到缓存目录 `%LOCALAPPDATA%\FrameCut\runtime\ffmpeg-9.0.2-full\`（即 `os.UserCacheDir()/FrameCut/runtime/ffmpeg-<BundleVersion>`），按压缩包内文件大小校验完整性，后续启动直接复用；解压先写入临时目录再原子重命名，避免半成品。
- 运行时定位优先级：

  1. 环境变量 `FRAMECUT_FFMPEG_DIR`（指向包含 `ffmpeg.exe` 与 `ffprobe.exe` 的目录，便于替换为自己编译的版本）
  2. **内置压缩包**（仅 Windows amd64 构建）
  3. 可执行文件同级的 `ffmpeg\`、`bin\` 目录或同目录
  4. 系统 `PATH`

  页头右上角会显示当前使用的 FFmpeg 版本与来源（`内置运行时` / `自定义路径` / `本地运行时` / `系统 PATH`）。

- 环境变量 `FRAMECUT_CACHE_DIR` 可以改变内置运行时的解压位置（例如放到空间更大的磁盘）。
- 升级内置 FFmpeg：用 `scripts\pack-ffmpeg.ps1 -FFmpegDir <目录>` 重新生成压缩包，并同步修改 `internal/ffmpeg/runtime.go` 中的 `BundleVersion`（同时作为缓存目录名），然后重新构建。

> 非 Windows 平台不会嵌入 FFmpeg：请通过 `FRAMECUT_FFMPEG_DIR` 指定，或把 `ffmpeg` / `ffprobe` 放到可执行文件同级的 `ffmpeg/` 目录，或直接使用系统 `PATH`。

## 使用说明

### 粗剪台

1. 在素材库导入视频并选中，视频会出现在左侧预览区，时间线默认包含完整视频的 1 个片段。
2. 在时间线上点击定位播放头，点「拆分」（`S`）在播放头处切成两段；拖动片段两侧把手可以修剪起点 / 终点（步进 0.05 秒，片段最短 0.1 秒）。
3. 右侧「成片片段」列表的顺序就是成片播放顺序，可上移、下移；点「剪除」或按 `Delete` 移除选中的片段，被剪除的区间会在时间线上以斜纹标出。
4. 导出模式：
   - **精准重编码**：`filter_complex` 逐帧裁剪后拼接，libx264 + AAC 192k，`+faststart`，切点精确、兼容性最好。
   - **快速拼接**：直接流拷贝（`-c copy`），切点自动对齐关键帧，成片时长可能有 0–1 秒误差；仅支持 H.264 / HEVC / MPEG-4 / AV1 / VP9 视频且音频为 AAC / MP3 或无音频的素材，最多 60 个片段。

| 快捷键 | 作用 |
| --- | --- |
| `空格` | 播放 / 暂停 |
| `S` | 在播放头处拆分 |
| `Delete` / `Backspace` | 剪除选中片段 |
| `←` / `→` | 后退 / 前进 1 秒（按住 `Shift` 为 5 秒） |
| `F` | 全屏播放 / 退出全屏（也可双击画面，或点控制条右侧的全屏按钮；`Esc` 退出） |
| `Ctrl+Z` / `Ctrl+Shift+Z` 或 `Ctrl+Y` | 撤销 / 重做 |

全屏时画面与控制条一起铺满屏幕，仍可播放 / 暂停、逐秒跳转、切换成片或原片预览与静音；时间线和右侧面板会暂时隐藏，退出全屏后恢复。

### 压缩工坊

- **目标大小**：输入目标体积（0.1 MB 起）或点快捷比例，程序按
  `视频码率 = floor(目标 MB × 8192 ÷ 时长 × 0.97) − 音频码率` 计算码率（最低 80 kbps），再执行两遍编码；实际大小会因容器开销与画面复杂度略有偏差。
- **画质优先**：拖动 CRF 滑块（16–35，数值越小画质越好），单遍编码。
- 帧率可选「原始 / 30 / 25 / 24」，分辨率高于原片的档位会被禁用（不做放大）；移除音频时输出 `-an`。
- 目标体积小到不足以容纳所选音频码率时，界面会给出提示并禁用提交。

### 任务中心

- 所有导出任务进入同一个队列串行执行，卡片上显示阶段、进度、遍数、速度与剩余时间。
- 完成后可在线预览（`GET /api/jobs/{id}/stream`，支持 Range）或下载（`Content-Disposition: attachment`）。
- 取消会立即终止对应的 FFmpeg 进程并清理临时文件；删除任务会同时删除输出文件。进行中的任务需要先取消才能删除。
- 服务重启后：排队中 / 运行中的任务标记为失败（「服务重启导致任务中断，请重新提交导出」），输出文件丢失的已完成任务标记为失败，其余历史保留。

## 数据目录

```
framecut-data/
├── state.json                  # 素材与任务记录（原子写入）
├── media/<mediaId>/
│   ├── source.<ext>            # 原始素材（不改动）
│   ├── proxy.mp4               # 浏览器预览代理（仅不可直接播放的素材）
│   └── thumbs/                 # 按时间点缓存的缩略图
└── outputs/<jobId>/
    ├── <输出名>.mp4             # 成片
    └── segments/               # 快速拼接的临时分段（完成后清理）
```

## HTTP API

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 健康检查 |
| GET | `/api/system` | 版本、FFmpeg 信息与上传上限 |
| GET | `/api/media` | 素材列表 |
| POST | `/api/media/upload` | 上传素材（`multipart/form-data`，字段 `file`，流式写入） |
| GET / DELETE | `/api/media/{id}` | 素材详情 / 删除素材（有进行中任务时拒绝） |
| GET | `/api/media/{id}/stream` | 原文件（支持 Range） |
| GET | `/api/media/{id}/preview` | 优先返回代理，否则返回原文件 |
| GET | `/api/media/{id}/proxy` | 预览代理 |
| GET | `/api/media/{id}/thumb?i=1&n=10&w=640` | 第 `i` / 共 `n` 帧处的缩略图 |
| POST | `/api/roughcut/export` | 提交粗剪任务：`{mediaId, mode: "precise"\|"fast", quality: "high"\|"balanced"\|"small", segments: [{start, end}]}` |
| POST | `/api/compress` | 提交压缩任务：`{mediaId, method: "size"\|"quality", targetMB, crf, codec: "h264"\|"h265", resolution, fps, audioEnabled, audioBitrate, speed}` |
| GET | `/api/jobs` / `/api/jobs/{id}` | 任务列表 / 详情 |
| POST | `/api/jobs/{id}/cancel` | 取消任务 |
| DELETE | `/api/jobs/{id}` | 删除任务与输出文件 |
| GET | `/api/jobs/{id}/download` / `stream` | 下载 / 在线预览成片 |

错误统一返回 `{"error": "中文说明"}` 与对应的 4xx/5xx 状态码。

## 项目结构

```
.
├── main.go                      # 入口：参数解析、FFmpeg 定位、HTTP 服务与优雅退出
├── internal/
│   ├── ffmpeg/                  # 内置 FFmpeg 压缩包（go:embed）、解压与定位
│   │   └── bin/windows-amd64/ffmpeg-bundle.zip
│   ├── server/                  # HTTP 路由、素材探测、粗剪/压缩任务、任务队列
│   │   ├── server.go  media.go  roughcut.go  compress.go  jobs.go  types.go  util.go
│   │   └── server_test.go
│   └── webui/                   # 前端静态资源（go:embed all:dist）与 SPA 托管
│       └── dist/                # 由 web 构建生成
├── web/                         # Vue 3 + Vite + Tailwind CSS 前端源码
│   └── src/{App.vue, store.js, components/*, lib/*, style.css}
├── scripts/                     # 构建与 FFmpeg 打包脚本
└── docs/                        # 界面截图
```

## 从源码构建

依赖：Go 1.24+、Node.js 18+。

```bash
git clone https://github.com/chiangwanyi/framecut.git
cd framecut

# Windows（PowerShell）
.\scripts\build.ps1

# macOS / Linux / Git Bash
./scripts/build.sh
```

脚本按顺序做三件事：

1. **准备内置 FFmpeg 压缩包**：仓库里没有这个 169 MB 的文件，`scripts/build.*` 发现缺失时会自动从 [Releases](https://github.com/chiangwanyi/framecut/releases/tag/v1.0.1) 下载 `ffmpeg-bundle.zip` 并校验 SHA256。也可以手动下载后放到 `internal/ffmpeg/bin/windows-amd64/ffmpeg-bundle.zip`，或运行 `scripts/pack-ffmpeg.ps1 -FFmpegDir <含 ffmpeg.exe/ffprobe.exe 的目录>` 从本机 FFmpeg 重新打包（打包脚本生成的压缩包哈希不同，但同样可用）。
2. **构建前端**：`npm install`（缺少 `node_modules` 时）与 `npm run build`，输出到 `internal/webui/dist`。
3. **编译可执行文件**：`go build -trimpath -ldflags "-s -w"`，把前端与 FFmpeg 压缩包一起嵌入 `framecut.exe`。

> 注意：直接运行 `go build` / `go test` 前需要先有 `internal/ffmpeg/bin/windows-amd64/ffmpeg-bundle.zip`，否则 `//go:embed` 会报错。

前端开发时可以在 `web/` 下运行 `npm run dev`（Vite 会把 `/api` 代理到 `http://127.0.0.1:8787`），同时另开终端运行 `go run .`。

运行测试：

```bash
go test ./...
```

测试覆盖文件名清理、时长/体积格式化、输出分辨率与音频码率校验、浏览器可播放性与快速拼接判定、重启恢复（中断任务标记失败、输出丢失标记失败）以及基础 HTTP 路由；`internal/ffmpeg` 的测试会校验内置压缩包确实包含 `ffmpeg.exe` 与 `ffprobe.exe`。

## 仓库与发布

| 内容 | 位置 | 说明 |
| --- | --- | --- |
| 源码、脚本、文档、截图 | Git 仓库 | 约 2 MB |
| `framecut.exe`（约 177 MB） | Release `v1.0.1` 附件 | 已内嵌 FFmpeg 的单文件程序，下载即用 |
| `ffmpeg-bundle.zip`（约 169 MB） | Release `v1.0.1` 附件 | 内置 FFmpeg 9.0.2 压缩包，供源码构建使用 |

## 已知限制

- 内置 FFmpeg 压缩包只针对 Windows amd64 构建嵌入；其他平台需要自备 FFmpeg（见上文）。
- 快速拼接采用分段 MP4 流拷贝再拼接，切点落在关键帧上，成片时长与精确值可能有 0–1 秒误差；需要精确时长请使用精准重编码。
- 浏览器不能直接播放的素材会先生成 H.264 720P 预览代理（最多同时 2 个），生成期间可在时间线上编辑但暂时看不到画面。
- 任务队列为单进程串行执行，同一时间只运行一个 FFmpeg 任务。
- 面向本机使用设计：默认只监听 `127.0.0.1`，没有账号与权限体系，请不要直接暴露到公网。
- 上传上限 16 GB；粗剪最多 200 个片段；压缩目标体积范围 0.1 MB – 100 GB。

## 第三方组件与许可

| 组件 | 版本 | 许可 |
| --- | --- | --- |
| FFmpeg（内置，gyan.dev full build） | 9.0.2 | GPL v3（许可全文见内置压缩包内 `LICENSE`） |
| Go 标准库 | Go 1.24+ | BSD-3-Clause |
| Vue | 3.5 | MIT |
| Vite | 6.x | MIT |
| Tailwind CSS | 3.4 | MIT |
| @lucide/vue | 1.x | ISC |
| Inter / JetBrains Mono（@fontsource-variable） | 5.x | SIL OFL 1.1 |

由于内置的 FFmpeg 为 GPLv3 构建，再分发包含它的 `framecut.exe` 时请遵守 GPLv3 的相应要求（随附许可文本、提供对应源码等）。如果只需自用则没有额外义务；也可以删除内置压缩包并通过 `FRAMECUT_FFMPEG_DIR` 指向自行准备的 FFmpeg。
