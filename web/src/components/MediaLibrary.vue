<script setup>
import { computed, onBeforeUnmount, ref } from 'vue'
import { CloudUpload, Film, LoaderCircle, Plus, ShieldCheck, Trash2, Check, X } from '@lucide/vue'
import { store, selectMedia, uploadFiles, removeMedia } from '../store'
import { formatBytes, formatClock, codecLabel, fpsText } from '../lib/format'

defineProps({
  showClose: { type: Boolean, default: false },
})
defineEmits(['close'])

const fileInput = ref(null)
const confirmId = ref(null)
let confirmTimer = null

const ffmpegShort = computed(() => (store.system ? `FFmpeg ${store.system.ffmpeg.displayVersion}` : 'FFmpeg'))

function pickFile() {
  if (store.uploading) return
  fileInput.value?.click()
}

function onPick(e) {
  const files = e.target.files
  if (files && files.length) uploadFiles(files)
  e.target.value = ''
}

function askDelete(id) {
  if (confirmId.value === id) {
    confirmId.value = null
    if (confirmTimer) window.clearTimeout(confirmTimer)
    removeMedia(id)
    return
  }
  confirmId.value = id
  if (confirmTimer) window.clearTimeout(confirmTimer)
  confirmTimer = window.setTimeout(() => {
    confirmId.value = null
  }, 3200)
}

function hideBroken(e) {
  e.target.style.opacity = '0'
}

onBeforeUnmount(() => {
  if (confirmTimer) window.clearTimeout(confirmTimer)
})
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <div class="flex items-center justify-between px-4 pb-3 pt-4">
      <div class="flex items-center gap-2">
        <h2 class="text-[13.5px] font-semibold tracking-wide text-cream">素材库</h2>
        <span class="rounded-md bg-white/[0.06] px-1.5 py-0.5 font-mono text-[10.5px] leading-none text-white/50">{{ store.media.length }}</span>
      </div>
      <div class="flex items-center gap-1">
        <button type="button" class="btn-ghost !px-2.5 !py-1.5 !text-[11.5px]" :disabled="!!store.uploading" @click="pickFile">
          <Plus :size="14" />
          导入
        </button>
        <button v-if="showClose" type="button" class="icon-btn" aria-label="关闭素材库" @click="$emit('close')">
          <X :size="17" />
        </button>
      </div>
    </div>

    <div class="px-4">
      <button
        type="button"
        class="group relative block w-full overflow-hidden rounded-2xl border border-dashed px-3.5 py-3.5 text-left transition-all duration-200"
        :class="
          store.uploading
            ? 'cursor-wait border-amber-400/50 bg-amber-400/[.07]'
            : 'border-white/[.13] bg-white/[.02] hover:border-amber-400/50 hover:bg-amber-400/[.045]'
        "
        :disabled="!!store.uploading"
        @click="pickFile"
      >
        <template v-if="store.uploading">
          <div class="flex items-center gap-3">
            <span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-amber-400/15 text-amber-400">
              <LoaderCircle :size="18" class="animate-spin" />
            </span>
            <div class="min-w-0 flex-1">
              <div class="flex items-baseline justify-between gap-2">
                <p class="truncate text-[12px] font-medium text-cream/90">{{ store.uploading.name }}</p>
                <span class="mono-num shrink-0 text-[11.5px] text-amber-300">{{ store.uploading.progress }}%</span>
              </div>
              <div class="mt-2 h-1 overflow-hidden rounded-full bg-white/10">
                <div class="h-full rounded-full bg-gradient-to-r from-amber-500 to-amber-300 transition-[width] duration-200" :style="{ width: store.uploading.progress + '%' }"></div>
              </div>
              <p class="mt-1.5 text-[10.5px] text-white/40">
                正在导入{{ store.uploading.total > 1 ? `（${store.uploading.index}/${store.uploading.total}）` : '' }} · 上传后自动解析元数据
              </p>
            </div>
          </div>
        </template>
        <template v-else>
          <div class="flex items-center gap-3">
            <span class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-white/[.05] text-white/55 transition group-hover:bg-amber-400/15 group-hover:text-amber-400">
              <CloudUpload :size="18" />
            </span>
            <div class="min-w-0">
              <p class="text-[12.5px] font-medium text-cream/90">拖入视频，或点击导入</p>
              <p class="mt-1 text-[10.5px] leading-relaxed text-white/40">MP4 · MOV · MKV · AVI · WebM 等</p>
            </div>
          </div>
        </template>
      </button>
      <input
        ref="fileInput"
        type="file"
        class="hidden"
        multiple
        accept="video/*,.mkv,.avi,.ts,.mts,.flv,.wmv,.mpg,.mpeg,.3gp,.m4v,.mov,.webm"
        @change="onPick"
      />
    </div>

    <div v-if="!store.media.length && !store.uploading" class="flex flex-1 flex-col items-center justify-center px-7 text-center">
      <div class="relative mb-5 flex h-20 w-20 items-center justify-center">
        <span class="absolute inset-0 rounded-full border border-dashed border-white/[.12]"></span>
        <span class="absolute inset-2 rounded-full border border-white/[.07]"></span>
        <span class="flex h-11 w-11 items-center justify-center rounded-2xl bg-gradient-to-br from-white/[.08] to-white/[.02] text-white/45">
          <Film :size="21" />
        </span>
      </div>
      <p class="text-[13px] font-medium text-cream/80">素材库还是空的</p>
      <p class="mt-1.5 text-[11.5px] leading-relaxed text-white/40">导入一段视频开始粗剪，<br />或在压缩工坊里把它变小。</p>
      <button type="button" class="btn-ghost mt-4" @click="pickFile">
        <Plus :size="14" />
        选择视频文件
      </button>
    </div>

    <div v-else class="scroll-area mt-3 min-h-0 flex-1 px-3 pb-2">
      <div
        v-for="m in store.media"
        :key="m.id"
        role="button"
        tabindex="0"
        class="group relative mb-1.5 flex w-full cursor-pointer gap-3 rounded-xl border p-2 text-left transition-all duration-150"
        :class="
          store.selectedId === m.id
            ? 'border-amber-400/35 bg-amber-400/[.075] shadow-[inset_2px_0_0_0_#ffb454]'
            : 'border-transparent hover:border-white/[.07] hover:bg-white/[.035]'
        "
        @click="selectMedia(m.id)"
        @keydown.enter.prevent="selectMedia(m.id)"
      >
        <div class="relative aspect-video w-[104px] shrink-0 overflow-hidden rounded-lg bg-gradient-to-br from-ink-750 to-ink-900 ring-1 ring-white/[.07]">
          <div class="absolute inset-0 flex items-center justify-center text-white/15">
            <Film :size="20" />
          </div>
          <img :src="m.posterUrl" alt="" class="relative h-full w-full object-cover" loading="lazy" @error="hideBroken" />
          <span class="absolute bottom-1 right-1 rounded-md bg-black/75 px-1.5 py-0.5 font-mono text-[9.5px] leading-tight text-white/90 backdrop-blur-sm">
            {{ formatClock(m.duration) }}
          </span>
          <span
            v-if="m.proxyStatus === 'processing'"
            class="absolute left-1 top-1 flex items-center gap-1 rounded-md bg-black/70 px-1.5 py-0.5 text-[9px] text-mint-300 backdrop-blur-sm"
          >
            <LoaderCircle :size="9" class="animate-spin" />
            生成预览
          </span>
          <span
            v-else-if="store.selectedId === m.id"
            class="absolute left-1 top-1 flex h-4 w-4 items-center justify-center rounded-full bg-amber-400 text-ink-950 shadow"
          >
            <Check :size="11" :stroke-width="3" />
          </span>
          <button
            type="button"
            class="absolute right-1 top-1 z-10 flex h-6 items-center justify-center gap-1 overflow-hidden rounded-md border text-[10px] font-medium backdrop-blur-md transition-all duration-150"
            :class="
              confirmId === m.id
                ? 'border-red-400/50 bg-red-500/85 px-2 text-white opacity-100'
                : 'w-6 border-white/10 bg-black/65 text-white/70 opacity-0 hover:border-red-400/40 hover:bg-red-500/80 hover:text-white focus-visible:opacity-100 group-hover:opacity-100'
            "
            :title="confirmId === m.id ? '再次点击确认移除素材' : '移除素材'"
            :aria-label="confirmId === m.id ? '确认移除素材' : '移除素材'"
            @click.stop="askDelete(m.id)"
          >
            <Trash2 :size="12" />
            <span v-if="confirmId === m.id">确认移除</span>
          </button>
        </div>

        <div class="min-w-0 flex-1 py-0.5">
          <p class="truncate text-[12.5px] font-medium text-cream/95" :title="m.name">{{ m.name }}</p>
          <div class="mt-1.5 flex flex-wrap items-center gap-1">
            <span class="chip !px-1.5 !py-0.5 !text-[10px]">{{ m.width }}×{{ m.height }}</span>
            <span class="chip !px-1.5 !py-0.5 !text-[10px]">{{ formatBytes(m.size) }}</span>
          </div>
          <p class="mt-1.5 truncate font-mono text-[10px] text-white/35">
            {{ m.container }} · {{ codecLabel(m.videoCodec) }} · {{ fpsText(m.fps) }}
          </p>
        </div>
      </div>
    </div>

    <div class="mt-auto border-t border-white/[.06] p-3.5">
      <div class="flex items-start gap-2.5 rounded-xl border border-white/[.05] bg-white/[.025] p-3">
        <ShieldCheck :size="16" class="mt-0.5 shrink-0 text-mint-400" />
        <div class="min-w-0">
          <p class="text-[11.5px] font-medium text-cream/80">本地处理，素材不出本机</p>
          <p class="mt-1 text-[10.5px] leading-relaxed text-white/38">
            内置 {{ ffmpegShort }} 运行时，无需安装 FFmpeg，也无需配置环境变量。
          </p>
        </div>
      </div>
    </div>
  </div>
</template>
