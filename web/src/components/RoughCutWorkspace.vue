<script setup>
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  ArrowDown,
  ArrowRight,
  ArrowUp,
  Check,
  Film,
  Info,
  Layers,
  LoaderCircle,
  Maximize,
  Minimize,
  Pause,
  Play,
  Redo2,
  RotateCcw,
  Scissors,
  SkipBack,
  SkipForward,
  Trash2,
  Undo2,
  Volume2,
  VolumeX,
  X,
  Zap,
  ZoomIn,
  ZoomOut,
} from '@lucide/vue'
import CutTimeline from './CutTimeline.vue'
import { api } from '../lib/api'
import { registerJob, setMode, store, toast } from '../store'
import { clamp, codecLabel, formatBytes, formatClock, fpsText } from '../lib/format'

const props = defineProps({
  media: { type: Object, required: true },
})

const videoEl = ref(null)
const stageEl = ref(null)
const playerEl = ref(null)
const timelineWrap = ref(null)

const isFullscreen = ref(false)

const segments = ref([])
const selectedKey = ref(null)
const currentTime = ref(0)
const playing = ref(false)
const previewMode = ref('cut')
const videoReady = ref(false)
const videoError = ref(false)
const muted = ref(false)
const pxPerSec = ref(40)
const autoFit = ref(true)

const undoStack = ref([])
const redoStack = ref([])

const exportMode = ref('precise')
const quality = ref('balanced')
const submitting = ref(false)

const qualityOptions = [
  { id: 'high', label: '高画质', crf: 18 },
  { id: 'balanced', label: '均衡', crf: 21 },
  { id: 'small', label: '小体积', crf: 24 },
]
const crfMap = { high: 18, balanced: 21, small: 24 }

let segSeq = 0
let rafId = null
let cutIndex = 0
let jumpLock = false
let jumpAt = 0
let trimPending = false
let resizeObserver = null

const duration = computed(() => Number(props.media.duration) || 0)
const previewUrl = computed(() => props.media.previewUrl || '')
const proxyProcessing = computed(() => !props.media.browserPlayable && props.media.proxyStatus === 'processing')
const proxyFailed = computed(() => !props.media.browserPlayable && props.media.proxyStatus === 'failed')
const totalDuration = computed(() => segments.value.reduce((sum, s) => sum + Math.max(0, s.end - s.start), 0))
const canUndo = computed(() => undoStack.value.length > 0)
const canRedo = computed(() => redoStack.value.length > 0)
const fastDisabled = computed(() => !props.media.fastCopyOk)
const fastReason = computed(() => props.media.fastCopyReason || '当前编码格式不支持直接拼接')
const selectedSegment = computed(() => segments.value.find((s) => s.key === selectedKey.value) || null)

const estimatedSize = computed(() => {
  const srcBitrate = props.media.bitrate || (duration.value > 0 ? (props.media.size * 8) / duration.value : 0)
  if (!srcBitrate || !totalDuration.value) return 0
  const factor =
    exportMode.value === 'fast'
      ? 0.98
      : { high: 1.02, balanced: 0.74, small: 0.5 }[quality.value] || 0.74
  return (srcBitrate * totalDuration.value * factor) / 8
})

// ---------- 初始化与媒体切换 ----------

function makeFullSegment() {
  return { key: `seg-${++segSeq}`, start: 0, end: duration.value }
}

function resetForMedia() {
  pausePlayback()
  segSeq = 0
  segments.value = [makeFullSegment()]
  selectedKey.value = segments.value[0]?.key || null
  currentTime.value = 0
  previewMode.value = 'cut'
  videoReady.value = false
  videoError.value = false
  playing.value = false
  undoStack.value = []
  redoStack.value = []
  exportMode.value = 'precise'
  quality.value = 'balanced'
  submitting.value = false
  trimPending = false
  cutIndex = 0
  jumpLock = false
  nextTick(() => {
    fitZoom(true)
    if (videoEl.value) {
      try {
        videoEl.value.currentTime = 0
      } catch {
        /* 忽略尚未加载时的定位 */
      }
    }
  })
}

watch(() => props.media.id, resetForMedia, { immediate: true })

watch(
  () => props.media.previewUrl,
  async (url) => {
    videoReady.value = false
    videoError.value = false
    if (!url) return
    await nextTick()
    const v = videoEl.value
    if (v) {
      try {
        v.load()
      } catch {
        /* 忽略 */
      }
    }
  },
)

watch(fastDisabled, (disabled) => {
  if (disabled && exportMode.value === 'fast') exportMode.value = 'precise'
})

// ---------- 播放控制 ----------

function stopTick() {
  if (rafId) {
    cancelAnimationFrame(rafId)
    rafId = null
  }
}

function pausePlayback() {
  const v = videoEl.value
  if (v && !v.paused) v.pause()
  playing.value = false
  stopTick()
}

function tick() {
  rafId = requestAnimationFrame(tick)
  const v = videoEl.value
  if (!v || !playing.value || v.paused) return
  if (previewMode.value !== 'cut') {
    currentTime.value = Math.min(v.currentTime, duration.value)
    return
  }
  const segs = segments.value
  if (!segs.length) {
    pausePlayback()
    return
  }
  if (cutIndex >= segs.length) cutIndex = segs.length - 1
  if (cutIndex < 0) cutIndex = 0
  const seg = segs[cutIndex]
  if (jumpLock) {
    if (v.currentTime >= seg.start - 0.08 && v.currentTime < seg.end + 0.12) {
      jumpLock = false
    } else if (performance.now() - jumpAt > 700) {
      jumpLock = false
    }
    return
  }
  if (v.currentTime >= seg.end - 0.035) {
    if (cutIndex < segs.length - 1) {
      cutIndex++
      const next = segs[cutIndex]
      jumpLock = true
      jumpAt = performance.now()
      v.currentTime = next.start + 0.004
      currentTime.value = next.start
      if (v.paused) v.play().catch(() => {})
    } else {
      v.pause()
      playing.value = false
      currentTime.value = seg.end
      stopTick()
    }
  } else {
    currentTime.value = v.currentTime
  }
}

function startTick() {
  stopTick()
  rafId = requestAnimationFrame(tick)
}

async function togglePlay() {
  const v = videoEl.value
  if (!v || !previewUrl.value) return
  if (playing.value) {
    pausePlayback()
    return
  }
  if (previewMode.value === 'cut') {
    const segs = segments.value
    if (!segs.length) return
    let idx = segs.findIndex((s) => currentTime.value >= s.start - 0.005 && currentTime.value < s.end - 0.04)
    if (idx < 0) idx = segs.findIndex((s) => s.start >= currentTime.value - 0.005)
    if (idx < 0) idx = 0
    cutIndex = idx
    jumpLock = false
    const seg = segs[idx]
    let startAt = currentTime.value
    if (startAt < seg.start - 0.005 || startAt >= seg.end - 0.04) startAt = seg.start
    startAt = clamp(startAt, 0, Math.max(0, duration.value - 0.02))
    if (Math.abs(v.currentTime - startAt) > 0.02) v.currentTime = startAt
    currentTime.value = startAt
  } else {
    if (currentTime.value >= duration.value - 0.04) {
      v.currentTime = 0
      currentTime.value = 0
    } else if (Math.abs(v.currentTime - currentTime.value) > 0.03) {
      v.currentTime = currentTime.value
    }
  }
  playing.value = true
  try {
    await v.play()
  } catch {
    playing.value = false
    stopTick()
    toast('浏览器暂时无法播放该素材，请稍候重试', 'error')
  }
}

function seekTo(t) {
  pausePlayback()
  const time = clamp(Number(t) || 0, 0, duration.value)
  currentTime.value = time
  const v = videoEl.value
  if (!v || !previewUrl.value) return
  if (previewMode.value === 'cut') {
    const idx = segments.value.findIndex((s) => time >= s.start - 0.005 && time < s.end - 0.005)
    if (idx >= 0) cutIndex = idx
  }
  try {
    v.currentTime = Math.min(time, Math.max(0, duration.value - 0.01))
  } catch {
    /* 忽略 */
  }
}

function skipBy(delta) {
  seekTo(currentTime.value + delta)
}

// ---------- 全屏 ----------

function fullscreenElement() {
  return document.fullscreenElement || document.webkitFullscreenElement || document.msFullscreenElement || null
}

function onFullscreenChange() {
  isFullscreen.value = !!playerEl.value && fullscreenElement() === playerEl.value
}

async function enterFullscreen() {
  const wrap = playerEl.value
  if (!wrap) return
  const request = wrap.requestFullscreen || wrap.webkitRequestFullscreen || wrap.msRequestFullscreen
  if (request) {
    try {
      await request.call(wrap)
    } catch {
      /* 浏览器拒绝或权限不足时保持原样 */
    }
    return
  }
  // iOS Safari 只允许 <video> 自身进入系统全屏播放器
  const v = videoEl.value
  if (v && typeof v.webkitEnterFullscreen === 'function') {
    try {
      v.webkitEnterFullscreen()
    } catch {
      /* 忽略 */
    }
  }
}

async function exitFullscreen() {
  if (!fullscreenElement()) return
  const exit = document.exitFullscreen || document.webkitExitFullscreen || document.msExitFullscreen
  if (!exit) return
  try {
    await exit.call(document)
  } catch {
    /* 忽略 */
  }
}

function toggleFullscreen() {
  if (fullscreenElement() === playerEl.value) exitFullscreen()
  else enterFullscreen()
}

function setPreviewMode(mode) {
  if (previewMode.value === mode) return
  pausePlayback()
  previewMode.value = mode
  if (mode === 'cut') {
    const time = currentTime.value
    const inside = segments.value.some((s) => time >= s.start - 0.005 && time < s.end - 0.03)
    if (!inside) {
      const next = segments.value.find((s) => s.start >= time - 0.005) || segments.value[0]
      if (next) seekTo(next.start)
    }
  }
}

function onLoadedMetadata() {
  videoReady.value = true
  videoError.value = false
  const v = videoEl.value
  if (!v) return
  const target = clamp(currentTime.value, 0, Math.max(0, duration.value - 0.01))
  if (Math.abs(v.currentTime - target) > 0.05) {
    try {
      v.currentTime = target
    } catch {
      /* 忽略 */
    }
  }
}

function onTimeUpdate() {
  const v = videoEl.value
  if (!v) return
  if (!playing.value || previewMode.value !== 'cut') {
    if (!playing.value) currentTime.value = Math.min(v.currentTime, duration.value)
  }
}

function onVideoPlay() {
  playing.value = true
  startTick()
}

function onVideoPause() {
  playing.value = false
  stopTick()
}

function onVideoEnded() {
  playing.value = false
  stopTick()
  if (previewMode.value !== 'cut') currentTime.value = duration.value
}

function onVideoError() {
  videoError.value = true
  videoReady.value = false
  pausePlayback()
}

// ---------- 片段编辑与历史记录 ----------

function snapshot() {
  return {
    segments: segments.value.map((s) => ({ ...s })),
    selectedKey: selectedKey.value,
  }
}

function pushHistory() {
  undoStack.value.push(snapshot())
  if (undoStack.value.length > 80) undoStack.value.shift()
  redoStack.value = []
}

function applySnapshot(snap) {
  pausePlayback()
  segments.value = snap.segments.map((s) => ({ ...s }))
  selectedKey.value = snap.selectedKey && segments.value.some((s) => s.key === snap.selectedKey) ? snap.selectedKey : segments.value[0]?.key || null
  if (currentTime.value > duration.value) currentTime.value = 0
}

function undo() {
  if (!undoStack.value.length) return
  redoStack.value.push(snapshot())
  const snap = undoStack.value.pop()
  applySnapshot(snap)
}

function redo() {
  if (!redoStack.value.length) return
  undoStack.value.push(snapshot())
  const snap = redoStack.value.pop()
  applySnapshot(snap)
}

function splitAtPlayhead() {
  const t = currentTime.value
  const idx = segments.value.findIndex((s) => t > s.start + 0.1 - 1e-6 && t < s.end - 0.1 + 1e-6)
  if (idx < 0) {
    toast('请把播放头移到某个片段内部（距离边缘至少 0.1 秒）再拆分', 'info')
    return
  }
  pausePlayback()
  pushHistory()
  const seg = segments.value[idx]
  const cut = Math.round(t * 1000) / 1000
  const left = { key: seg.key, start: seg.start, end: cut }
  const right = { key: `seg-${++segSeq}`, start: cut, end: seg.end }
  segments.value.splice(idx, 1, left, right)
  selectedKey.value = right.key
}

function removeSegment(key) {
  const idx = segments.value.findIndex((s) => s.key === key)
  if (idx < 0) return
  if (segments.value.length <= 1) {
    toast('至少保留一个片段，可点击「重置」恢复完整视频', 'info')
    return
  }
  pausePlayback()
  pushHistory()
  segments.value.splice(idx, 1)
  const next = segments.value[Math.min(idx, segments.value.length - 1)]
  selectedKey.value = next?.key || null
}

function deleteSelected() {
  if (!selectedKey.value) {
    toast('请先在时间线上选中一个片段', 'info')
    return
  }
  removeSegment(selectedKey.value)
}

function moveSegment(idx, dir) {
  const target = idx + dir
  if (target < 0 || target >= segments.value.length) return
  pausePlayback()
  pushHistory()
  const arr = segments.value
  ;[arr[idx], arr[target]] = [arr[target], arr[idx]]
}

function resetAll() {
  if (segments.value.length === 1 && segments.value[0].start === 0 && Math.abs(segments.value[0].end - duration.value) < 1e-6) return
  pausePlayback()
  pushHistory()
  segments.value = [makeFullSegment()]
  selectedKey.value = segments.value[0].key
  seekTo(0)
}

function onTimelineSelect(key) {
  if (segments.value.some((s) => s.key === key)) selectedKey.value = key
}

function onTrimBegin() {
  pausePlayback()
  trimPending = true
}

function onTrim({ key, start, end }) {
  const seg = segments.value.find((s) => s.key === key)
  if (!seg) return
  if (trimPending) {
    pushHistory()
    trimPending = false
  }
  seg.start = start
  seg.end = end
}

function onTrimEnd() {
  trimPending = false
}

function onSegmentClick(seg) {
  selectedKey.value = seg.key
  seekTo(seg.start)
}

// ---------- 缩放 ----------

function fitPxPerSec() {
  const width = timelineWrap.value?.clientWidth || 760
  return Math.round(clamp((width - 2) / Math.max(duration.value, 0.1), 0.8, 160) * 10) / 10
}

function fitZoom(markAuto = true) {
  if (markAuto) autoFit.value = true
  pxPerSec.value = fitPxPerSec()
}

function zoomBy(factor) {
  autoFit.value = false
  pxPerSec.value = clamp(Math.round(pxPerSec.value * factor * 10) / 10, 0.8, 400)
}

// ---------- 导出 ----------

async function startExport() {
  if (submitting.value) return
  if (!segments.value.length) {
    toast('至少保留一个片段才能导出', 'info')
    return
  }
  if (exportMode.value === 'fast' && fastDisabled.value) {
    toast(`${fastReason.value}，请改用精准重编码`, 'error')
    return
  }
  pausePlayback()
  submitting.value = true
  try {
    const job = await api.roughCut({
      mediaId: props.media.id,
      mode: exportMode.value,
      quality: quality.value,
      segments: segments.value.map((s) => ({ start: s.start, end: s.end })),
    })
    registerJob(job)
    toast('粗剪任务已加入导出队列', 'success')
    setMode('jobs')
  } catch (e) {
    toast(e.message, 'error', 5200)
  } finally {
    submitting.value = false
  }
}

// ---------- 键盘快捷键 ----------

function onKeydown(e) {
  if (store.mode !== 'cut' || store.modalJobId) return
  const el = e.target
  const tag = el?.tagName?.toLowerCase()
  if (tag === 'input' || tag === 'textarea' || tag === 'select' || el?.isContentEditable) return
  const mod = e.ctrlKey || e.metaKey
  if (e.code === 'Space') {
    // 空格始终用于播放 / 暂停，避免焦点停在按钮上时误触发按钮（例如刚点完全屏按钮又退出全屏）
    e.preventDefault()
    togglePlay()
  } else if (mod && e.key.toLowerCase() === 'z') {
    e.preventDefault()
    if (e.shiftKey) redo()
    else undo()
  } else if (mod && e.key.toLowerCase() === 'y') {
    e.preventDefault()
    redo()
  } else if (!mod && e.key.toLowerCase() === 's') {
    e.preventDefault()
    splitAtPlayhead()
  } else if (!mod && e.key.toLowerCase() === 'f') {
    e.preventDefault()
    toggleFullscreen()
  } else if (!mod && (e.key === 'Delete' || e.key === 'Backspace')) {
    e.preventDefault()
    deleteSelected()
  } else if (!mod && e.key === 'ArrowLeft') {
    e.preventDefault()
    skipBy(e.shiftKey ? -5 : -1)
  } else if (!mod && e.key === 'ArrowRight') {
    e.preventDefault()
    skipBy(e.shiftKey ? 5 : 1)
  }
}

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
  document.addEventListener('fullscreenchange', onFullscreenChange)
  document.addEventListener('webkitfullscreenchange', onFullscreenChange)
  nextTick(() => fitZoom(true))
  if (typeof ResizeObserver !== 'undefined' && timelineWrap.value) {
    resizeObserver = new ResizeObserver(() => {
      if (autoFit.value) pxPerSec.value = fitPxPerSec()
    })
    resizeObserver.observe(timelineWrap.value)
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  document.removeEventListener('fullscreenchange', onFullscreenChange)
  document.removeEventListener('webkitfullscreenchange', onFullscreenChange)
  if (playerEl.value && fullscreenElement() === playerEl.value) exitFullscreen()
  pausePlayback()
  stopTick()
  if (resizeObserver) resizeObserver.disconnect()
})
</script>

<template>
  <div class="h-full overflow-y-auto overflow-x-hidden p-4 sm:p-5 xl:overflow-hidden">
    <div class="grid min-h-0 grid-cols-1 gap-4 xl:h-full xl:grid-cols-[minmax(0,1fr)_356px]">
      <!-- 左侧：预览 + 时间线 -->
      <div class="flex min-h-0 min-w-0 flex-col gap-3">
        <div class="flex items-center justify-between gap-3">
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
              <h1 class="truncate text-[15px] font-semibold tracking-tight text-cream" :title="media.name">{{ media.name }}</h1>
              <span class="chip !text-[10px]">{{ media.width }}×{{ media.height }}</span>
              <span class="chip !text-[10px]">{{ fpsText(media.fps) }}</span>
            </div>
            <p class="mt-1 truncate font-mono text-[10.5px] text-white/38">
              {{ media.container }} · {{ codecLabel(media.videoCodec) }}{{ media.hasAudio ? ' + ' + codecLabel(media.audioCodec) : ' · 无音频' }} ·
              {{ formatClock(media.duration) }} · {{ formatBytes(media.size) }}
            </p>
          </div>
          <div class="flex shrink-0 items-center gap-0.5">
            <button type="button" class="icon-btn" :disabled="!canUndo" title="撤销 (Ctrl+Z)" aria-label="撤销" @click="undo">
              <Undo2 :size="16" />
            </button>
            <button type="button" class="icon-btn" :disabled="!canRedo" title="重做 (Ctrl+Shift+Z)" aria-label="重做" @click="redo">
              <Redo2 :size="16" />
            </button>
            <div class="mx-1 h-4 w-px bg-white/10"></div>
            <button type="button" class="btn-ghost !px-2.5 !py-1.5 !text-[11.5px]" title="恢复完整视频" @click="resetAll">
              <RotateCcw :size="13" />
              重置
            </button>
          </div>
        </div>

        <!-- 播放器（全屏时连同控制条一起占满屏幕） -->
        <div
          ref="playerEl"
          data-fs-player
          class="flex min-w-0 flex-col"
          :class="isFullscreen ? 'h-full w-full gap-2.5 bg-ink-950 p-3 sm:p-4' : 'min-h-0 gap-3 xl:flex-1'"
        >
        <div
          ref="stageEl"
          data-fs-stage
          class="group relative shrink-0 overflow-hidden rounded-2xl border border-white/[.075] bg-black shadow-panel"
          :class="isFullscreen ? 'min-h-0 flex-1 rounded-xl border-white/10' : 'h-[clamp(220px,36vh,430px)] xl:h-auto xl:min-h-0 xl:flex-1'"
        >
          <template v-if="previewUrl">
            <video
              ref="videoEl"
              :src="previewUrl"
              :poster="media.posterUrl"
              class="h-full w-full cursor-pointer object-contain"
              playsinline
              preload="metadata"
              :muted="muted"
              @click="togglePlay"
              @dblclick="toggleFullscreen"
              @loadedmetadata="onLoadedMetadata"
              @timeupdate="onTimeUpdate"
              @play="onVideoPlay"
              @pause="onVideoPause"
              @ended="onVideoEnded"
              @error="onVideoError"
            ></video>
          </template>
          <template v-else>
            <img :src="media.posterUrl" alt="" class="absolute inset-0 h-full w-full scale-105 object-cover opacity-20 blur-md" />
            <div class="absolute inset-0 bg-gradient-to-t from-black/85 via-black/55 to-black/40"></div>
            <div class="absolute inset-0 flex flex-col items-center justify-center px-6 text-center">
              <template v-if="proxyProcessing">
                <span class="flex h-12 w-12 items-center justify-center rounded-2xl border border-mint-400/25 bg-mint-400/10 text-mint-300">
                  <LoaderCircle :size="22" class="animate-spin" />
                </span>
                <p class="mt-3.5 text-[13px] font-medium text-cream/90">正在生成浏览器预览代理…</p>
                <p class="mt-1.5 max-w-sm text-[11.5px] leading-relaxed text-white/45">
                  该素材的封装或编码无法被浏览器直接播放。代理生成后会自动出现在这里，你仍可先继续编辑。
                </p>
              </template>
              <template v-else>
                <span class="flex h-12 w-12 items-center justify-center rounded-2xl border border-white/10 bg-white/[.05] text-white/45">
                  <Film :size="22" />
                </span>
                <p class="mt-3.5 text-[13px] font-medium text-cream/90">
                  {{ proxyFailed ? '预览代理生成失败' : videoError ? '预览加载失败' : '该素材暂不支持浏览器内预览' }}
                </p>
                <p class="mt-1.5 max-w-sm text-[11.5px] leading-relaxed text-white/45">
                  不影响粗剪与导出：你仍然可以在时间线上拆分、修剪、排序片段，成片会由内置 FFmpeg 精确渲染。
                </p>
              </template>
            </div>
          </template>

          <!-- 顶部状态标签 -->
          <div v-if="videoReady && !videoError" class="pointer-events-none absolute left-3 top-3 flex items-center gap-1.5">
            <span
              class="flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-[10.5px] font-medium backdrop-blur-md"
              :class="previewMode === 'cut' ? 'border-amber-400/30 bg-black/55 text-amber-200' : 'border-white/10 bg-black/50 text-white/70'"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="previewMode === 'cut' ? 'bg-amber-400' : 'bg-white/50'"></span>
              {{ previewMode === 'cut' ? '成片预览' : '原片预览' }}
            </span>
            <span v-if="!media.browserPlayable" class="rounded-full border border-mint-400/25 bg-black/55 px-2.5 py-1 text-[10.5px] text-mint-300 backdrop-blur-md">
              H.264 代理
            </span>
          </div>

          <!-- 中央播放按钮 -->
          <button
            v-if="videoReady && !videoError && !playing"
            type="button"
            class="absolute left-1/2 top-1/2 flex h-14 w-14 -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full border border-white/15 bg-black/45 text-white/90 shadow-2xl backdrop-blur-md transition-all duration-200 hover:scale-105 hover:border-amber-300/50 hover:bg-amber-400 hover:text-ink-950"
            aria-label="播放"
            @click.stop="togglePlay"
          >
            <Play :size="22" fill="currentColor" class="ml-0.5" />
          </button>

          <div v-if="previewUrl && !videoReady && !videoError" class="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/35">
            <LoaderCircle :size="24" class="animate-spin text-white/60" />
          </div>
        </div>

        <!-- 播放控制条 -->
        <div class="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-2xl border border-white/[.065] bg-white/[.025] px-3 py-2">
          <div class="flex flex-wrap items-center gap-2">
            <div class="flex items-center gap-1.5">
              <button type="button" class="icon-btn" title="后退 1 秒 (←)" aria-label="后退 1 秒" @click="skipBy(-1)">
                <SkipBack :size="16" />
              </button>
              <button
                type="button"
                class="flex h-10 w-10 items-center justify-center rounded-full bg-gradient-to-br from-amber-300 to-amber-500 text-ink-950 shadow-amber transition hover:brightness-105 active:scale-95 disabled:cursor-not-allowed disabled:opacity-35 disabled:shadow-none"
                :disabled="!previewUrl"
                :aria-label="playing ? '暂停' : '播放'"
                @click="togglePlay"
              >
                <Pause v-if="playing" :size="17" fill="currentColor" />
                <Play v-else :size="17" fill="currentColor" class="ml-0.5" />
              </button>
              <button type="button" class="icon-btn" title="前进 1 秒 (→)" aria-label="前进 1 秒" @click="skipBy(1)">
                <SkipForward :size="16" />
              </button>
            </div>
          </div>

          <div class="flex items-baseline gap-1.5 font-mono text-[12px]">
            <span class="font-medium text-cream">{{ formatClock(currentTime, { ms: true }) }}</span>
            <span class="text-white/25">/</span>
            <span class="text-white/45">{{ formatClock(duration, { ms: true }) }}</span>
            <span class="ml-1 hidden text-[10px] text-white/30 sm:inline">{{ previewMode === 'cut' ? '成片' : '原片' }}时间</span>
          </div>

          <div class="ml-auto flex min-w-0 flex-wrap items-center justify-end gap-2">
            <span class="hidden items-center gap-1.5 rounded-full border border-amber-400/20 bg-amber-400/[.07] px-2.5 py-1 font-mono text-[10.5px] text-amber-200 sm:flex">
              成片 {{ formatClock(totalDuration, { ms: true }) }}
              <span class="text-amber-200/45">·</span>
              {{ segments.length }} 段
            </span>
            <div class="flex items-center rounded-xl border border-white/[.07] bg-black/25 p-0.5" role="group" aria-label="预览模式">
              <button
                type="button"
                class="rounded-lg px-2.5 py-1.5 text-[11px] font-medium transition"
                :class="previewMode === 'cut' ? 'bg-cream text-ink-950' : 'text-white/50 hover:text-cream'"
                title="按片段顺序播放，并自动跳过已剪除内容"
                @click="setPreviewMode('cut')"
              >
                成片预览
              </button>
              <button
                type="button"
                class="rounded-lg px-2.5 py-1.5 text-[11px] font-medium transition"
                :class="previewMode === 'source' ? 'bg-cream text-ink-950' : 'text-white/50 hover:text-cream'"
                title="连续播放完整原片，不跳过已剪除内容"
                @click="setPreviewMode('source')"
              >
                原片
              </button>
            </div>
            <button type="button" class="icon-btn" :title="muted ? '取消静音' : '静音'" :aria-label="muted ? '取消静音' : '静音'" @click="muted = !muted">
              <VolumeX v-if="muted" :size="16" />
              <Volume2 v-else :size="16" />
            </button>
            <button
              type="button"
              data-fs-btn
              class="icon-btn"
              :title="isFullscreen ? '退出全屏 (Esc)' : '全屏播放 (F)'"
              :aria-label="isFullscreen ? '退出全屏' : '全屏'"
              :aria-pressed="isFullscreen"
              @click="toggleFullscreen"
            >
              <Minimize v-if="isFullscreen" :size="16" />
              <Maximize v-else :size="16" />
            </button>
          </div>
        </div>
        </div>

        <!-- 时间线 -->
        <section class="panel shrink-0 px-3.5 pb-3.5 pt-3">
          <div class="mb-2.5 flex flex-wrap items-center gap-x-2 gap-y-1.5">
            <div class="flex items-center gap-1.5">
              <Layers :size="14" class="text-amber-400" />
              <h2 class="text-[12.5px] font-semibold tracking-wide text-cream">时间线</h2>
              <span class="chip !px-1.5 !py-0.5 !text-[10px]">{{ segments.length }} 个片段</span>
            </div>
            <div class="ml-auto flex items-center gap-1.5">
              <button
                type="button"
                class="inline-flex h-8 items-center gap-1.5 rounded-lg border border-amber-400/25 bg-amber-400/[.09] px-2.5 text-[11.5px] font-medium text-amber-200 transition hover:border-amber-400/45 hover:bg-amber-400/[.16]"
                title="在播放头处拆分片段 (S)"
                @click="splitAtPlayhead"
              >
                <Scissors :size="13" />
                拆分
              </button>
              <button type="button" class="icon-btn !h-8 !w-8" :disabled="segments.length <= 1" title="剪除选中片段 (Delete)" aria-label="剪除选中片段" @click="deleteSelected">
                <Trash2 :size="15" />
              </button>
              <div class="mx-0.5 h-4 w-px bg-white/10"></div>
              <button type="button" class="icon-btn !h-8 !w-8" :disabled="pxPerSec <= 0.8" title="缩小时间线" aria-label="缩小时间线" @click="zoomBy(0.75)">
                <ZoomOut :size="15" />
              </button>
              <button type="button" class="icon-btn !h-8 !w-8" :disabled="pxPerSec >= 400" title="放大时间线" aria-label="放大时间线" @click="zoomBy(1.35)">
                <ZoomIn :size="15" />
              </button>
              <button type="button" class="btn-ghost !px-2 !py-1.5 !text-[11px]" title="让整段视频适应窗口宽度" @click="fitZoom(true)">适应</button>
            </div>
          </div>

          <div ref="timelineWrap">
            <CutTimeline
              :media-id="media.id"
              :duration="duration"
              :segments="segments"
              :selected-key="selectedKey"
              :current-time="currentTime"
              :px-per-sec="pxPerSec"
              :playing="playing"
              @seek="seekTo"
              @scrub-start="pausePlayback"
              @select="onTimelineSelect"
              @trim-begin="onTrimBegin"
              @trim="onTrim"
              @trim-end="onTrimEnd"
            />
          </div>

          <div class="mt-2.5 flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-[10.5px] text-white/36">
            <span>拖动片段两侧把手修剪 · 点击轨道定位 · 点击片段选中</span>
            <span class="hidden font-mono sm:inline">空格 播放 · S 拆分 · Del 删除 · Ctrl+Z 撤销</span>
          </div>
        </section>
      </div>

      <!-- 右侧：片段列表 + 导出设置 -->
      <div class="scroll-area flex min-h-0 min-w-0 flex-col gap-3 xl:max-h-full xl:overflow-y-auto xl:pr-0.5">
        <section class="panel shrink-0 p-3.5">
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-1.5">
              <Film :size="14" class="text-amber-400" />
              <h2 class="text-[12.5px] font-semibold tracking-wide text-cream">成片片段</h2>
              <span class="chip !px-1.5 !py-0.5 !text-[10px]">{{ segments.length }}</span>
            </div>
            <div class="flex items-baseline gap-1.5">
              <span class="text-[10.5px] text-white/38">成片时长</span>
              <span class="font-mono text-[12.5px] font-medium text-amber-300">{{ formatClock(totalDuration, { ms: true }) }}</span>
            </div>
          </div>

          <div class="scroll-area mt-3 max-h-[212px] space-y-1.5 pr-1">
            <div
              v-for="(seg, idx) in segments"
              :key="seg.key"
              role="button"
              tabindex="0"
              class="group flex cursor-pointer items-center gap-2.5 rounded-xl border px-2.5 py-2 transition-all duration-150"
              :class="
                seg.key === selectedKey
                  ? 'border-amber-400/35 bg-amber-400/[.075]'
                  : 'border-white/[.055] bg-white/[.02] hover:border-white/[.12] hover:bg-white/[.04]'
              "
              @click="onSegmentClick(seg)"
              @keydown.enter.prevent="onSegmentClick(seg)"
            >
              <span
                class="flex h-6 w-6 shrink-0 items-center justify-center rounded-lg font-mono text-[11px] font-semibold"
                :class="seg.key === selectedKey ? 'bg-amber-400 text-ink-950' : 'bg-white/[.06] text-white/55'"
              >
                {{ idx + 1 }}
              </span>
              <div class="min-w-0 flex-1">
                <div class="truncate font-mono text-[11.5px] text-cream/90">
                  {{ formatClock(seg.start, { ms: true }) }} <span class="text-white/30">→</span> {{ formatClock(seg.end, { ms: true }) }}
                </div>
                <div class="mt-0.5 text-[10.5px] text-white/40">
                  片段时长 <span class="font-mono text-white/60">{{ formatClock(seg.end - seg.start, { ms: true }) }}</span>
                </div>
              </div>
              <div class="flex shrink-0 items-center gap-0.5 opacity-70 transition group-hover:opacity-100">
                <button type="button" class="icon-btn !h-6 !w-6" :disabled="idx === 0" title="上移（提前播放）" aria-label="上移" @click.stop="moveSegment(idx, -1)">
                  <ArrowUp :size="13" />
                </button>
                <button
                  type="button"
                  class="icon-btn !h-6 !w-6"
                  :disabled="idx === segments.length - 1"
                  title="下移（延后播放）"
                  aria-label="下移"
                  @click.stop="moveSegment(idx, 1)"
                >
                  <ArrowDown :size="13" />
                </button>
                <button
                  type="button"
                  class="icon-btn !h-6 !w-6 hover:!bg-red-500/15 hover:!text-red-300"
                  :disabled="segments.length <= 1"
                  title="剪除该片段"
                  aria-label="剪除该片段"
                  @click.stop="removeSegment(seg.key)"
                >
                  <X :size="13" />
                </button>
              </div>
            </div>
          </div>

          <p class="mt-2.5 flex items-start gap-1.5 text-[10.5px] leading-relaxed text-white/35">
            <Info :size="12" class="mt-[1px] shrink-0" />
            <span>列表顺序即成片播放顺序；剪除的片段会从成片中移除，可随时撤销。</span>
          </p>
        </section>

        <section class="panel shrink-0 p-3.5">
          <div class="flex items-center justify-between">
            <div class="flex items-center gap-1.5">
              <Scissors :size="14" class="text-amber-400" />
              <h2 class="text-[12.5px] font-semibold tracking-wide text-cream">导出粗剪</h2>
            </div>
            <span class="chip !px-1.5 !py-0.5 !font-mono !text-[9.5px]">MP4</span>
          </div>

          <div class="mt-3 grid grid-cols-2 gap-2">
            <button
              type="button"
              class="relative rounded-xl border p-2.5 text-left transition-all duration-150"
              :class="exportMode === 'precise' ? 'border-amber-400/60 bg-amber-400/[.08]' : 'border-white/[.07] bg-white/[.02] hover:border-white/[.14]'"
              @click="exportMode = 'precise'"
            >
              <div class="flex items-center gap-2">
                <Scissors :size="14" :class="exportMode === 'precise' ? 'text-amber-300' : 'text-white/45'" />
                <span class="text-[12px] font-medium text-cream/95">精准重编码</span>
                <span v-if="exportMode === 'precise'" class="ml-auto flex h-4 w-4 items-center justify-center rounded-full bg-amber-400 text-ink-950">
                  <Check :size="11" :stroke-width="3" />
                </span>
              </div>
              <p class="mt-1.5 text-[10.5px] leading-relaxed text-white/42">逐帧精确，兼容性最好</p>
            </button>
            <button
              type="button"
              class="relative rounded-xl border p-2.5 text-left transition-all duration-150 disabled:cursor-not-allowed disabled:opacity-40"
              :class="exportMode === 'fast' ? 'border-amber-400/60 bg-amber-400/[.08]' : 'border-white/[.07] bg-white/[.02] hover:border-white/[.14]'"
              :disabled="fastDisabled"
              :title="fastDisabled ? fastReason : '不重新编码，直接拼接片段'"
              @click="exportMode = 'fast'"
            >
              <div class="flex items-center gap-2">
                <Zap :size="14" :class="exportMode === 'fast' ? 'text-amber-300' : 'text-white/45'" />
                <span class="text-[12px] font-medium text-cream/95">快速拼接</span>
                <span v-if="exportMode === 'fast'" class="ml-auto flex h-4 w-4 items-center justify-center rounded-full bg-amber-400 text-ink-950">
                  <Check :size="11" :stroke-width="3" />
                </span>
              </div>
              <p class="mt-1.5 text-[10.5px] leading-relaxed text-white/42">不重编码，秒级出片</p>
            </button>
          </div>

          <p v-if="fastDisabled" class="mt-1.5 text-[10.5px] leading-relaxed text-amber-300/75">{{ fastReason }}，请使用精准重编码。</p>
          <p v-else-if="exportMode === 'fast'" class="mt-1.5 text-[10.5px] leading-relaxed text-amber-300/70">
            不重编码，切点自动对齐关键帧，成片时长可能有 0–1 秒误差。
          </p>

          <div v-if="exportMode === 'precise'" class="mt-3">
            <div class="mb-1.5 flex items-center justify-between">
              <span class="section-label">导出画质</span>
              <span class="font-mono text-[10.5px] text-white/40">H.264 · CRF {{ crfMap[quality] }}</span>
            </div>
            <div class="grid grid-cols-3 gap-1 rounded-xl border border-white/[.06] bg-black/20 p-1">
              <button
                v-for="q in qualityOptions"
                :key="q.id"
                type="button"
                class="rounded-lg px-2 py-1.5 text-center text-[11.5px] transition"
                :class="quality === q.id ? 'bg-amber-400 font-medium text-ink-950' : 'text-white/55 hover:bg-white/[.05] hover:text-cream'"
                @click="quality = q.id"
              >
                {{ q.label }}
              </button>
            </div>
          </div>

          <div class="mt-3 space-y-2 rounded-xl border border-white/[.055] bg-black/20 px-3 py-2.5 text-[11.5px]">
            <div class="flex items-center justify-between gap-2">
              <span class="text-white/40">成片时长</span>
              <span class="font-mono text-cream/90">{{ formatClock(totalDuration, { ms: true }) }}</span>
            </div>
            <div class="flex items-center justify-between gap-2">
              <span class="text-white/40">输出规格</span>
              <span class="truncate text-cream/90">
                {{ exportMode === 'fast' ? `${media.width}×${media.height} · 保持原编码` : `${media.width}×${media.height} · ${fpsText(media.fps)} · MP4` }}
              </span>
            </div>
            <div class="flex items-center justify-between gap-2">
              <span class="text-white/40">预估大小</span>
              <span class="font-mono text-cream/90">
                约 {{ formatBytes(estimatedSize) }}
                <span class="ml-1 font-sans text-[10px] text-white/30">估算</span>
              </span>
            </div>
          </div>

          <button type="button" class="btn-amber mt-3.5 h-12 w-full text-[13.5px]" :disabled="submitting || !segments.length" @click="startExport">
            <LoaderCircle v-if="submitting" :size="17" class="animate-spin" />
            <Scissors v-else :size="17" />
            {{ submitting ? '正在提交…' : '导出粗剪视频' }}
            <ArrowRight v-if="!submitting" :size="16" class="opacity-70" />
          </button>
          <p class="mt-2 text-center text-[10.5px] text-white/35">导出后可预览、下载成片；原素材不会被修改</p>
        </section>
      </div>
    </div>
  </div>
</template>
