<script setup>
import { onBeforeUnmount, onMounted, ref, watchEffect } from 'vue'
import {
  ArrowRight,
  CloudUpload,
  Gauge,
  RefreshCw,
  Scissors,
  ShieldCheck,
  Sparkles,
  Upload,
} from '@lucide/vue'
import AppHeader from './components/AppHeader.vue'
import MediaLibrary from './components/MediaLibrary.vue'
import RoughCutWorkspace from './components/RoughCutWorkspace.vue'
import CompressWorkspace from './components/CompressWorkspace.vue'
import JobsWorkspace from './components/JobsWorkspace.vue'
import OutputModal from './components/OutputModal.vue'
import ToastStack from './components/ToastStack.vue'
import { MODES, bootstrap, selectedMedia, store, uploadFiles } from './store'

const dragDepth = ref(0)
const dragging = ref(false)
const emptyFile = ref(null)
let bootStarted = false

function hasFiles(e) {
  return Array.from(e.dataTransfer?.types || []).includes('Files')
}

function onDragEnter(e) {
  if (!hasFiles(e)) return
  e.preventDefault()
  dragDepth.value++
  dragging.value = true
}

function onDragOver(e) {
  if (!hasFiles(e)) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
}

function onDragLeave(e) {
  if (!hasFiles(e)) return
  dragDepth.value = Math.max(0, dragDepth.value - 1)
  if (dragDepth.value === 0) dragging.value = false
}

function onDrop(e) {
  if (!hasFiles(e)) return
  e.preventDefault()
  dragDepth.value = 0
  dragging.value = false
  const files = e.dataTransfer?.files
  if (files && files.length) uploadFiles(files)
}

function syncHash() {
  const mode = window.location.hash.replace('#', '')
  if (MODES.includes(mode) && store.mode !== mode) store.mode = mode
}

function pickEmptyFile() {
  if (store.uploading) return
  emptyFile.value?.click()
}

function onEmptyPicked(e) {
  const files = e.target.files
  if (files && files.length) uploadFiles(files)
  e.target.value = ''
}

function retryBoot() {
  bootStarted = false
  runBoot()
}

function runBoot() {
  if (bootStarted) return
  bootStarted = true
  bootstrap()
}

watchEffect(() => {
  const active = store.jobs.filter((j) => j.status === 'queued' || j.status === 'running').length
  document.title = active > 0 ? `(${active}) 帧间 FrameCut` : '帧间 FrameCut · 视频粗剪与压缩'
})

onMounted(() => {
  const initial = window.location.hash.replace('#', '')
  if (MODES.includes(initial)) store.mode = initial
  runBoot()
  window.addEventListener('dragenter', onDragEnter)
  window.addEventListener('dragover', onDragOver)
  window.addEventListener('dragleave', onDragLeave)
  window.addEventListener('drop', onDrop)
  window.addEventListener('hashchange', syncHash)
})

onBeforeUnmount(() => {
  window.removeEventListener('dragenter', onDragEnter)
  window.removeEventListener('dragover', onDragOver)
  window.removeEventListener('dragleave', onDragLeave)
  window.removeEventListener('drop', onDrop)
  window.removeEventListener('hashchange', syncHash)
})
</script>

<template>
  <div class="relative flex h-full flex-col overflow-hidden">
    <AppHeader />

    <div class="relative flex min-h-0 flex-1">
      <!-- 桌面端素材库 -->
      <aside class="hidden w-[300px] shrink-0 flex-col border-r border-white/[.06] bg-ink-950/45 backdrop-blur-sm lg:flex">
        <MediaLibrary />
      </aside>

      <!-- 移动端素材库抽屉 -->
      <div v-if="store.libraryOpen" class="fixed inset-0 z-40 lg:hidden">
        <div class="absolute inset-0 bg-black/70 backdrop-blur-sm" @click="store.libraryOpen = false"></div>
        <aside class="absolute inset-y-0 left-0 flex w-[86vw] max-w-[330px] animate-floatIn flex-col border-r border-white/[.1] bg-ink-900 shadow-2xl">
          <div class="min-h-0 flex-1">
            <MediaLibrary show-close @close="store.libraryOpen = false" />
          </div>
        </aside>
      </div>

      <!-- 主工作区 -->
      <main class="min-w-0 flex-1 overflow-hidden">
        <!-- 启动加载 -->
        <div v-if="!store.booted" class="flex h-full flex-col items-center justify-center px-6 text-center">
          <span class="relative flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-amber-300 via-amber-400 to-amber-600 shadow-amber">
            <span class="absolute inset-0 animate-pulseSoft rounded-2xl bg-amber-300/40 blur-xl"></span>
            <svg viewBox="0 0 24 24" class="relative h-7 w-7 text-[#1b1206]" fill="none" aria-hidden="true">
              <path d="M5.2 4.6v14.8" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" />
              <path d="M9.4 7.1v9.8l8.2-4.9-8.2-4.9Z" fill="currentColor" />
            </svg>
          </span>
          <p class="mt-5 text-[14px] font-medium text-cream/85">正在启动工作台…</p>
          <p class="mt-1.5 text-[11.5px] text-white/40">正在检查内置 FFmpeg 运行时并恢复素材库</p>
        </div>

        <!-- 启动失败 -->
        <div v-else-if="store.bootError" class="flex h-full items-center justify-center p-6">
          <div class="panel max-w-md p-6 text-center">
            <span class="mx-auto flex h-12 w-12 items-center justify-center rounded-2xl border border-red-400/25 bg-red-500/[.08] text-red-300">
              <RefreshCw :size="20" />
            </span>
            <h2 class="mt-4 text-[15px] font-semibold text-cream/90">无法连接本地服务</h2>
            <p class="mt-2 text-[12px] leading-relaxed text-white/45">{{ store.bootError }}</p>
            <button type="button" class="btn-amber mt-5 h-10 px-5 text-[12.5px]" @click="retryBoot">重新连接</button>
          </div>
        </div>

        <!-- 任务中心（无素材时也可查看历史） -->
        <JobsWorkspace v-else-if="store.mode === 'jobs'" />

        <!-- 未导入素材的空状态 -->
        <div v-else-if="!selectedMedia" class="flex h-full overflow-y-auto overflow-x-hidden p-4 sm:p-6">
          <div class="m-auto w-full max-w-2xl py-4">
            <div class="panel relative overflow-hidden p-6 sm:p-9">
              <div class="pointer-events-none absolute -right-24 -top-24 h-64 w-64 rounded-full bg-amber-400/[.09] blur-3xl"></div>
              <div class="pointer-events-none absolute -bottom-28 -left-20 h-64 w-64 rounded-full bg-mint-400/[.06] blur-3xl"></div>

              <div class="relative flex flex-col items-center text-center">
                <div class="relative mb-6 h-[132px] w-[220px]">
                  <div class="absolute left-1/2 top-1/2 h-[96px] w-[164px] -translate-x-1/2 -translate-y-1/2 -rotate-6 rounded-2xl border border-white/[.08] bg-white/[.025]"></div>
                  <div class="absolute left-1/2 top-1/2 h-[102px] w-[172px] -translate-x-1/2 -translate-y-1/2 rotate-3 rounded-2xl border border-amber-400/20 bg-amber-400/[.05]"></div>
                  <div class="absolute left-1/2 top-1/2 flex h-[108px] w-[180px] -translate-x-1/2 -translate-y-1/2 items-center justify-center overflow-hidden rounded-2xl border border-amber-400/35 bg-gradient-to-br from-ink-800 to-ink-900 shadow-[0_20px_50px_-20px_rgba(255,180,84,.45)]">
                    <div class="absolute inset-x-0 top-0 flex justify-between px-3 pt-2 opacity-30">
                      <span v-for="i in 7" :key="'t' + i" class="h-1.5 w-3 rounded-sm bg-amber-200"></span>
                    </div>
                    <div class="absolute inset-x-0 bottom-0 flex justify-between px-3 pb-2 opacity-30">
                      <span v-for="i in 7" :key="'b' + i" class="h-1.5 w-3 rounded-sm bg-amber-200"></span>
                    </div>
                    <span class="flex h-11 w-11 items-center justify-center rounded-full bg-amber-400 text-ink-950 shadow-amber">
                      <svg viewBox="0 0 24 24" class="ml-0.5 h-5 w-5" fill="currentColor" aria-hidden="true"><path d="M8 5.5v13l10-6.5-10-6.5Z" /></svg>
                    </span>
                  </div>
                  <span class="absolute -right-1 top-2 flex h-9 w-9 items-center justify-center rounded-xl border border-white/10 bg-ink-800 text-amber-300 shadow-xl">
                    <Scissors :size="16" />
                  </span>
                  <span class="absolute -left-1 bottom-2 flex h-9 w-9 items-center justify-center rounded-xl border border-mint-400/25 bg-ink-800 text-mint-300 shadow-xl">
                    <Gauge :size="16" />
                  </span>
                </div>

                <h1 class="text-[22px] font-semibold tracking-tight text-cream sm:text-[26px]">导入第一段视频，开始剪与压</h1>
                <p class="mt-2.5 max-w-md text-[12.5px] leading-relaxed text-white/45">
                  把长视频里不要的片段剪掉，再把成片压到合适的大小。全部处理都在本机完成，由随程序内置的 FFmpeg 驱动。
                </p>

                <div class="mt-6 flex flex-wrap items-center justify-center gap-2.5">
                  <button type="button" class="btn-amber h-11 px-5 text-[13px]" :disabled="!!store.uploading" @click="pickEmptyFile">
                    <Upload :size="16" />
                    {{ store.uploading ? '正在导入…' : '导入视频' }}
                    <ArrowRight v-if="!store.uploading" :size="15" class="opacity-70" />
                  </button>
                  <button type="button" class="btn-ghost !h-11 !px-4 !text-[12.5px]" :disabled="!!store.uploading" @click="pickEmptyFile">
                    <CloudUpload :size="15" />
                    选择视频文件
                  </button>
                </div>
                <p class="mt-3 text-[10.5px] leading-relaxed text-white/32">
                  支持 MP4 · MOV · MKV · AVI · WebM 等常见格式，单个文件最大 16 GB；也可以直接把视频拖到窗口任意位置
                </p>
              </div>

              <div class="relative mt-8 grid gap-2.5 sm:grid-cols-3">
                <div class="rounded-xl border border-white/[.055] bg-white/[.02] p-3.5 text-left">
                  <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-amber-400/10 text-amber-300"><Scissors :size="15" /></span>
                  <h3 class="mt-2.5 text-[12.5px] font-medium text-cream/90">粗剪：拆分与重排</h3>
                  <p class="mt-1 text-[11px] leading-relaxed text-white/40">在时间线上拆分、修剪、剪除与排序片段，实时预览成片效果。</p>
                </div>
                <div class="rounded-xl border border-white/[.055] bg-white/[.02] p-3.5 text-left">
                  <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-mint-400/10 text-mint-300"><Gauge :size="15" /></span>
                  <h3 class="mt-2.5 text-[12.5px] font-medium text-cream/90">压缩：体积或画质</h3>
                  <p class="mt-1 text-[11px] leading-relaxed text-white/40">按目标大小两遍编码，或用 CRF 控制画质，支持 H.264 / H.265。</p>
                </div>
                <div class="rounded-xl border border-white/[.055] bg-white/[.02] p-3.5 text-left">
                  <span class="flex h-8 w-8 items-center justify-center rounded-lg bg-white/[.06] text-white/60"><ShieldCheck :size="15" /></span>
                  <h3 class="mt-2.5 text-[12.5px] font-medium text-cream/90">内置 FFmpeg，开箱即用</h3>
                  <p class="mt-1 text-[11px] leading-relaxed text-white/40">运行时已打包进程序，无需安装 FFmpeg 或配置环境变量。</p>
                </div>
              </div>
            </div>
            <p class="mt-3 flex items-center justify-center gap-1.5 text-center text-[10.5px] text-white/28">
              <Sparkles :size="11" />
              所有素材与成片只保存在本机数据目录，不会上传到任何服务器
            </p>
          </div>
        </div>

        <!-- 粗剪台 / 压缩工坊 -->
        <RoughCutWorkspace v-else-if="store.mode === 'cut'" :key="selectedMedia.id" :media="selectedMedia" />
        <CompressWorkspace v-else-if="store.mode === 'compress'" :key="selectedMedia.id" :media="selectedMedia" />
      </main>
    </div>

    <input
      ref="emptyFile"
      type="file"
      class="hidden"
      multiple
      accept="video/*,.mkv,.avi,.ts,.mts,.flv,.wmv,.mpg,.mpeg,.3gp,.m4v,.mov,.webm"
      @change="onEmptyPicked"
    />

    <OutputModal />
    <ToastStack />

    <!-- 全局拖拽遮罩 -->
    <div
      v-if="dragging"
      class="pointer-events-none fixed inset-0 z-[150] flex animate-fadeIn items-center justify-center bg-ink-950/80 p-6 backdrop-blur-md"
    >
      <div class="flex w-full max-w-lg flex-col items-center rounded-3xl border-2 border-dashed border-amber-400/60 bg-amber-400/[.06] px-8 py-12 text-center shadow-amber">
        <span class="flex h-16 w-16 items-center justify-center rounded-2xl bg-amber-400 text-ink-950">
          <CloudUpload :size="28" />
        </span>
        <p class="mt-5 text-[18px] font-semibold text-cream">松开鼠标，导入视频</p>
        <p class="mt-2 text-[12px] text-white/50">支持 MP4 / MOV / MKV / AVI / WebM 等，可同时拖入多个文件</p>
      </div>
    </div>
  </div>
</template>
