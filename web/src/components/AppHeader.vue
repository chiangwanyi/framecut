<script setup>
import { computed } from 'vue'
import { Scissors, Gauge, ListVideo, Film } from '@lucide/vue'
import { store, setMode } from '../store'

const tabs = [
  { id: 'cut', label: '粗剪台', short: '粗剪', icon: Scissors },
  { id: 'compress', label: '压缩工坊', short: '压缩', icon: Gauge },
  { id: 'jobs', label: '任务', short: '任务', icon: ListVideo },
]

const activeCount = computed(() => store.jobs.filter((j) => j.status === 'queued' || j.status === 'running').length)
const ffmpegLabel = computed(() => (store.system ? `FFmpeg ${store.system.ffmpeg.displayVersion}` : 'FFmpeg'))
const sourceLabel = computed(() => {
  if (!store.system) return '正在加载'
  const map = { bundled: '内置运行时', env: '自定义路径', local: '本地运行时', path: '系统 PATH' }
  return map[store.system.ffmpeg.source] || '运行时'
})
const ffmpegTitle = computed(() => {
  if (!store.system) return '正在检测内置 FFmpeg'
  return `${store.system.ffmpeg.version} · ${sourceLabel.value}，无需在本机安装 FFmpeg`
})
</script>

<template>
  <header class="relative z-30 flex h-16 shrink-0 items-center gap-2 border-b border-white/[0.06] bg-ink-950/70 px-3 backdrop-blur-xl sm:gap-3 sm:px-5">
    <button class="icon-btn shrink-0 lg:hidden" aria-label="打开素材库" @click="store.libraryOpen = true">
      <Film :size="18" />
    </button>

    <button class="hidden shrink-0 items-center gap-2.5 text-left sm:flex sm:gap-3" aria-label="返回粗剪台" @click="setMode('cut')">
      <span class="relative flex h-9 w-9 items-center justify-center overflow-hidden rounded-xl bg-gradient-to-br from-amber-300 via-amber-400 to-amber-600 shadow-amber">
        <span class="absolute inset-0 bg-[radial-gradient(circle_at_30%_20%,rgba(255,255,255,.55),transparent_55%)]"></span>
        <svg viewBox="0 0 24 24" class="relative h-[19px] w-[19px] text-[#1b1206]" fill="none" aria-hidden="true">
          <path d="M5.2 4.6v14.8" stroke="currentColor" stroke-width="2.3" stroke-linecap="round" />
          <path d="M9.4 7.1v9.8l8.2-4.9-8.2-4.9Z" fill="currentColor" />
        </svg>
      </span>
      <span class="hidden leading-none sm:block">
        <span class="flex items-baseline gap-2">
          <span class="text-[17px] font-semibold tracking-tight text-cream">帧间</span>
          <span class="text-[9.5px] font-semibold tracking-[0.24em] text-white/35">FRAMECUT</span>
        </span>
        <span class="mt-1.5 hidden text-[10.5px] tracking-wide text-white/40 md:block">视频粗剪与压缩工作台</span>
      </span>
    </button>

    <nav class="mx-auto flex shrink-0 items-center gap-1 rounded-2xl border border-white/[0.07] bg-white/[0.03] p-1" aria-label="工作区切换">
      <button
        v-for="tab in tabs"
        :key="tab.id"
        type="button"
        class="flex h-8 items-center gap-1.5 rounded-xl px-2 text-[12.5px] font-medium transition-all duration-200 sm:px-3.5 sm:text-[13px]"
        :class="
          store.mode === tab.id
            ? 'bg-cream text-ink-950 shadow-[0_8px_20px_-10px_rgba(255,255,255,.45)]'
            : 'text-white/55 hover:bg-white/[0.06] hover:text-cream'
        "
        :aria-current="store.mode === tab.id ? 'page' : undefined"
        @click="setMode(tab.id)"
      >
        <component :is="tab.icon" :size="15" :stroke-width="2.1" />
        <span class="hidden sm:inline">{{ tab.label }}</span>
        <span class="sm:hidden">{{ tab.short }}</span>
        <span
          v-if="tab.id === 'jobs' && activeCount > 0"
          class="ml-0.5 flex h-[17px] min-w-[17px] items-center justify-center rounded-full px-1 text-[10px] font-semibold leading-none"
          :class="store.mode === tab.id ? 'bg-ink-950/15 text-ink-950' : 'bg-amber-400 text-ink-950'"
        >
          {{ activeCount }}
        </span>
      </button>
    </nav>

    <div class="flex shrink-0 items-center justify-end gap-2">
      <div
        class="flex h-9 items-center gap-2 rounded-full border border-white/[0.07] bg-white/[0.03] px-2.5 sm:px-3"
        :title="ffmpegTitle"
      >
        <span class="relative flex h-2 w-2">
          <span class="absolute inline-flex h-full w-full animate-ping rounded-full bg-mint-400 opacity-50"></span>
          <span class="relative inline-flex h-2 w-2 rounded-full bg-mint-400"></span>
        </span>
        <span class="text-[11.5px] font-medium text-cream/85">
          <span class="sm:hidden">FFmpeg</span>
          <span class="hidden sm:inline">{{ ffmpegLabel }}</span>
        </span>
        <span class="hidden text-[11.5px] text-white/35 md:inline">·</span>
        <span class="hidden text-[11.5px] text-white/45 md:inline">{{ sourceLabel }}</span>
      </div>
    </div>
  </header>
</template>
