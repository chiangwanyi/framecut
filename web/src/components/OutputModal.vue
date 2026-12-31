<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Clock, Download, Film, Gauge, HardDrive, MonitorPlay, Scissors, TriangleAlert, X } from '@lucide/vue'
import { closeOutput, store } from '../store'
import { codecLabel, formatBytes, formatClock } from '../lib/format'

const job = computed(() => store.jobs.find((j) => j.id === store.modalJobId) || null)
const videoError = ref(false)

watch(
  () => store.modalJobId,
  () => {
    videoError.value = false
  },
)

const savedPct = computed(() => {
  const j = job.value
  const src = Number(j?.params?.sourceSize) || 0
  if (!j || j.type !== 'compress' || !src || !j.outputSize) return 0
  return Math.max(0, Math.round((1 - j.outputSize / src) * 100))
})

function onKey(e) {
  if (e.key === 'Escape') closeOutput()
}

onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <Teleport to="body">
    <div v-if="job" class="fixed inset-0 z-[100] flex items-center justify-center p-3 sm:p-6" role="dialog" aria-modal="true" aria-label="成片预览">
      <div class="absolute inset-0 animate-fadeIn bg-black/80 backdrop-blur-md" @click="closeOutput"></div>

      <div class="relative flex max-h-[93vh] w-full max-w-4xl animate-floatIn flex-col overflow-hidden rounded-2xl border border-white/[.1] bg-ink-900 shadow-[0_40px_100px_-20px_rgba(0,0,0,.9)]">
        <div class="flex items-start gap-3 border-b border-white/[.06] px-4 py-3.5 sm:px-5">
          <span
            class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border"
            :class="
              job.type === 'compress'
                ? 'border-mint-400/25 bg-mint-400/[.09] text-mint-300'
                : 'border-amber-400/25 bg-amber-400/[.09] text-amber-300'
            "
          >
            <Gauge v-if="job.type === 'compress'" :size="17" />
            <Scissors v-else :size="17" />
          </span>
          <div class="min-w-0 flex-1">
            <h2 class="truncate text-[14px] font-semibold text-cream" :title="job.title">{{ job.title }}</h2>
            <p class="mt-1 truncate text-[11px] text-white/40">{{ job.summary }}</p>
          </div>
          <button type="button" class="icon-btn shrink-0" aria-label="关闭预览" @click="closeOutput">
            <X :size="17" />
          </button>
        </div>

        <div class="relative flex min-h-0 flex-1 items-center justify-center bg-black">
          <div v-if="!videoError" class="relative aspect-video max-h-[62vh] w-full">
            <video
              :key="job.id"
              :src="`/api/jobs/${job.id}/stream`"
              class="h-full w-full object-contain"
              controls
              autoplay
              playsinline
              preload="metadata"
              @error="videoError = true"
            ></video>
          </div>
          <div v-else class="flex aspect-video w-full max-w-xl flex-col items-center justify-center gap-3 px-6 text-center">
            <span class="flex h-12 w-12 items-center justify-center rounded-2xl border border-amber-400/25 bg-amber-400/[.08] text-amber-300">
              <TriangleAlert :size="21" />
            </span>
            <p class="text-[13px] font-medium text-cream/85">浏览器无法直接播放该成片</p>
            <p class="max-w-sm text-[11.5px] leading-relaxed text-white/45">编码本身已成功导出，可下载后用本地播放器（如 VLC / PotPlayer）打开。</p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-white/[.06] px-4 py-3 sm:px-5">
          <div class="flex flex-wrap items-center gap-x-4 gap-y-2 text-[11.5px] text-white/55">
            <span class="flex items-center gap-1.5"><HardDrive :size="13" class="text-white/35" /><span class="font-mono text-cream/85">{{ formatBytes(job.outputSize) }}</span></span>
            <span class="flex items-center gap-1.5"><Clock :size="13" class="text-white/35" /><span class="font-mono text-cream/80">{{ formatClock(job.outputDuration, { ms: true }) }}</span></span>
            <span v-if="job.outputWidth" class="flex items-center gap-1.5"><MonitorPlay :size="13" class="text-white/35" /><span class="font-mono text-cream/80">{{ job.outputWidth }}×{{ job.outputHeight }}</span></span>
            <span v-if="job.outputCodec" class="flex items-center gap-1.5"><Film :size="13" class="text-white/35" /><span class="text-cream/80">{{ codecLabel(job.outputCodec) }} · MP4</span></span>
            <span v-if="savedPct > 0" class="rounded-full border border-mint-400/25 bg-mint-400/[.08] px-2 py-0.5 text-[10.5px] font-medium text-mint-300">
              比原片小 {{ savedPct }}%
            </span>
          </div>
          <div class="ml-auto flex items-center gap-2">
            <button type="button" class="btn-ghost" @click="closeOutput">关闭</button>
            <a
              class="no-underline"
              :class="job.type === 'compress' ? 'btn-mint h-9 px-4 text-[12.5px]' : 'btn-amber h-9 px-4 text-[12.5px]'"
              :href="`/api/jobs/${job.id}/download`"
              :download="job.outputName"
            >
              <Download :size="15" />
              下载成片
            </a>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>
