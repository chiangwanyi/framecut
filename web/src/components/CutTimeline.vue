<script setup>
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { clamp, formatClock, formatRuler, roundTo } from '../lib/format'

const props = defineProps({
  mediaId: { type: String, required: true },
  duration: { type: Number, required: true },
  segments: { type: Array, required: true },
  selectedKey: { type: String, default: null },
  currentTime: { type: Number, default: 0 },
  pxPerSec: { type: Number, default: 40 },
  playing: { type: Boolean, default: false },
})

const emit = defineEmits(['seek', 'scrub-start', 'select', 'trim-begin', 'trim', 'trim-end'])

const inner = ref(null)
const viewport = ref(null)
const activeHandle = ref(null)
const MIN_CLIP = 0.1
const TRIM_STEP = 0.05
const FILM_TILES = 16

const totalWidth = computed(() => Math.max(24, props.duration * props.pxPerSec))
const playheadX = computed(() => clamp(props.currentTime, 0, props.duration) * props.pxPerSec)

const ordered = computed(() =>
  props.segments.map((seg, index) => ({
    ...seg,
    order: index + 1,
  })),
)

const gaps = computed(() => {
  const sorted = [...props.segments].sort((a, b) => a.start - b.start)
  const out = []
  let cursor = 0
  for (const seg of sorted) {
    if (seg.start - cursor > 0.004) out.push({ start: cursor, end: seg.start })
    cursor = Math.max(cursor, seg.end)
  }
  if (props.duration - cursor > 0.004) out.push({ start: cursor, end: props.duration })
  return out
})

const ticks = computed(() => {
  const pps = props.pxPerSec
  const dur = props.duration
  if (!dur || pps <= 0) return []
  const intervals = [0.25, 0.5, 1, 2, 5, 10, 15, 30, 60, 120, 300, 600, 900, 1800, 3600]
  const major = intervals.find((iv) => iv * pps >= 74) || 3600
  const div = major * pps >= 120 ? 5 : 2
  const minor = major / div
  const count = Math.floor(dur / minor + 1e-6)
  const out = []
  for (let i = 0; i <= count; i++) {
    const t = Math.round(i * minor * 1000) / 1000
    const isMajor = i % div === 0
    out.push({ time: t, x: t * pps, major: isMajor, label: isMajor ? formatRuler(t, major) : '' })
  }
  return out
})

function segWidth(seg) {
  return Math.max(2, (seg.end - seg.start) * props.pxPerSec)
}

function thumbSrc(i) {
  return `/api/media/${props.mediaId}/thumb?i=${i}&n=${FILM_TILES}&w=480`
}

function hideBroken(e) {
  e.target.style.opacity = '0'
}

function timeFromClientX(clientX) {
  const rect = inner.value?.getBoundingClientRect()
  if (!rect) return 0
  return clamp((clientX - rect.left) / props.pxPerSec, 0, props.duration)
}

let dragCleanup = null

function onTrackPointerDown(e) {
  if (e.button !== undefined && e.button !== 0) return
  const segEl = e.target.closest?.('[data-seg]')
  if (segEl) emit('select', segEl.dataset.key)
  emit('scrub-start')
  emit('seek', timeFromClientX(e.clientX))
  document.body.classList.add('no-select')

  const move = (ev) => emit('seek', timeFromClientX(ev.clientX))
  const stop = () => {
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', stop)
    window.removeEventListener('pointercancel', stop)
    document.body.classList.remove('no-select')
    dragCleanup = null
  }
  dragCleanup = stop
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', stop)
  window.addEventListener('pointercancel', stop)
}

function onHandleDown(e, seg, side) {
  if (e.button !== undefined && e.button !== 0) return
  e.preventDefault()
  e.stopPropagation()
  if (dragCleanup) dragCleanup()

  emit('select', seg.key)
  emit('trim-begin')
  activeHandle.value = `${seg.key}-${side}`
  document.body.classList.add('no-select')
  const startClientX = e.clientX
  const origStart = seg.start
  const origEnd = seg.end
  const others = props.segments.filter((s) => s.key !== seg.key)
  const prevEnd = Math.max(0, ...others.filter((s) => s.end <= origStart + 0.003).map((s) => s.end))
  const nextStart = Math.min(props.duration, ...others.filter((s) => s.start >= origEnd - 0.003).map((s) => s.start))

  const move = (ev) => {
    const delta = (ev.clientX - startClientX) / props.pxPerSec
    if (side === 'start') {
      let next = roundTo(origStart + delta, TRIM_STEP)
      next = clamp(next, prevEnd, origEnd - MIN_CLIP)
      if (next > origEnd - MIN_CLIP) next = origEnd - MIN_CLIP
      emit('trim', {
        key: seg.key,
        start: Math.round(next * 1000) / 1000,
        end: Math.round(origEnd * 1000) / 1000,
      })
    } else {
      let next = roundTo(origEnd + delta, TRIM_STEP)
      next = clamp(next, origStart + MIN_CLIP, nextStart)
      if (next < origStart + MIN_CLIP) next = origStart + MIN_CLIP
      emit('trim', {
        key: seg.key,
        start: Math.round(origStart * 1000) / 1000,
        end: Math.round(next * 1000) / 1000,
      })
    }
  }
  const stop = () => {
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', stop)
    window.removeEventListener('pointercancel', stop)
    document.body.classList.remove('no-select')
    activeHandle.value = null
    dragCleanup = null
    emit('trim-end')
  }
  dragCleanup = stop
  window.addEventListener('pointermove', move)
  window.addEventListener('pointerup', stop)
  window.addEventListener('pointercancel', stop)
}

// 播放时让播放头保持在可视区域内
watch(
  () => [props.currentTime, props.playing],
  () => {
    if (!props.playing || activeHandle.value) return
    const vp = viewport.value
    if (!vp) return
    const px = props.currentTime * props.pxPerSec
    const left = vp.scrollLeft
    const right = left + vp.clientWidth
    if (px < left + 20) {
      vp.scrollLeft = Math.max(0, px - 20)
    } else if (px > right - 72) {
      vp.scrollLeft = px - vp.clientWidth * 0.32
    }
  },
)

onBeforeUnmount(() => {
  if (dragCleanup) dragCleanup()
  document.body.classList.remove('no-select')
})
</script>

<template>
  <div ref="viewport" class="no-scrollbar relative overflow-x-auto overflow-y-hidden rounded-xl border border-white/[.065] bg-[#090b10]">
    <div
      ref="inner"
      class="relative no-select"
      :style="{ width: totalWidth + 'px' }"
      @pointerdown="onTrackPointerDown"
    >
      <!-- 时间刻度 -->
      <div class="relative h-7 cursor-pointer border-b border-white/[.06] bg-white/[.022]">
        <div v-for="t in ticks" :key="t.time" class="pointer-events-none absolute top-0 h-full" :style="{ left: t.x + 'px' }">
          <span class="absolute bottom-0 w-px" :class="t.major ? 'h-2.5 bg-white/25' : 'h-1.5 bg-white/[.12]'"></span>
          <span v-if="t.major" class="absolute top-[5px] whitespace-nowrap pl-1.5 font-mono text-[9.5px] leading-none text-white/45">{{ t.label }}</span>
        </div>
      </div>

      <!-- 胶片轨 -->
      <div class="relative h-[102px] overflow-hidden bg-[#0b0e14]">
        <div class="pointer-events-none absolute inset-0 flex">
          <div
            v-for="k in FILM_TILES"
            :key="k"
            class="relative h-full shrink-0 overflow-hidden"
            :style="{ width: totalWidth / FILM_TILES + 'px' }"
          >
            <img
              :src="thumbSrc(k - 1)"
              alt=""
              class="h-full w-full object-cover opacity-80"
              draggable="false"
              @error="hideBroken"
            />
            <div class="absolute inset-0 bg-gradient-to-b from-black/25 via-transparent to-black/50"></div>
            <div class="absolute inset-y-0 right-0 w-px bg-black/40"></div>
          </div>
        </div>

        <!-- 被剪除的区域 -->
        <div
          v-for="(gap, i) in gaps"
          :key="'gap-' + i"
          class="hatch pointer-events-none absolute inset-y-0 z-[2]"
          :style="{ left: gap.start * pxPerSec + 'px', width: (gap.end - gap.start) * pxPerSec + 'px' }"
        >
          <span
            v-if="(gap.end - gap.start) * pxPerSec > 82"
            class="absolute left-1/2 top-1/2 -translate-x-1/2 -translate-y-1/2 whitespace-nowrap rounded-md border border-white/10 bg-black/60 px-2 py-0.5 font-mono text-[9.5px] text-white/55 backdrop-blur-sm"
          >
            已剪除 {{ formatClock(gap.end - gap.start, { ms: true }) }}
          </span>
        </div>

        <!-- 保留的片段 -->
        <div
          v-for="seg in ordered"
          :key="seg.key"
          data-seg
          :data-key="seg.key"
          class="absolute inset-y-0 z-[3] cursor-pointer border-y-2 transition-[background-color,border-color,box-shadow] duration-150"
          :class="
            seg.key === selectedKey
              ? 'border-amber-400 bg-amber-400/[.09] shadow-[inset_0_0_0_1px_rgba(255,180,84,.35),0_0_24px_-6px_rgba(255,180,84,.45)]'
              : 'border-amber-400/45 bg-amber-300/[.02] hover:border-amber-400/80 hover:bg-amber-400/[.055]'
          "
          :style="{ left: seg.start * pxPerSec + 'px', width: segWidth(seg) + 'px' }"
        >
          <div class="pointer-events-none absolute left-2 right-2 top-2 z-[4] flex items-center gap-1.5 overflow-hidden">
            <span
              class="flex h-5 min-w-[20px] shrink-0 items-center justify-center rounded-md px-1 font-mono text-[10px] font-semibold leading-none"
              :class="seg.key === selectedKey ? 'bg-amber-400 text-ink-950' : 'bg-black/70 text-amber-300 ring-1 ring-amber-400/30'"
            >
              {{ seg.order }}
            </span>
            <span
              v-if="segWidth(seg) > 112"
              class="truncate rounded-md bg-black/65 px-1.5 py-0.5 font-mono text-[9.5px] leading-tight text-cream/85 backdrop-blur-sm"
            >
              {{ formatClock(seg.start, { ms: true }) }} – {{ formatClock(seg.end, { ms: true }) }}
            </span>
          </div>

          <!-- 左侧修剪把手 -->
          <div
            class="group absolute inset-y-0 left-0 z-[6] flex w-[12px] cursor-ew-resize items-center justify-start pl-[2px]"
            title="拖动修剪片段起点"
            @pointerdown="onHandleDown($event, seg, 'start')"
          >
            <span
              class="h-9 w-[5px] rounded-full border border-black/40 shadow-[0_0_0_1px_rgba(255,180,84,.3)] transition-all duration-150"
              :class="activeHandle === seg.key + '-start' ? 'scale-y-110 bg-amber-200' : 'bg-amber-400/85 group-hover:bg-amber-300'"
            ></span>
          </div>
          <!-- 右侧修剪把手 -->
          <div
            class="group absolute inset-y-0 right-0 z-[6] flex w-[12px] cursor-ew-resize items-center justify-end pr-[2px]"
            title="拖动修剪片段终点"
            @pointerdown="onHandleDown($event, seg, 'end')"
          >
            <span
              class="h-9 w-[5px] rounded-full border border-black/40 shadow-[0_0_0_1px_rgba(255,180,84,.3)] transition-all duration-150"
              :class="activeHandle === seg.key + '-end' ? 'scale-y-110 bg-amber-200' : 'bg-amber-400/85 group-hover:bg-amber-300'"
            ></span>
          </div>
        </div>

        <!-- 播放头 -->
        <div class="pointer-events-none absolute inset-y-0 z-[8]" :style="{ left: playheadX + 'px' }">
          <div class="absolute inset-y-0 -left-px w-[2px] bg-cream shadow-[0_0_10px_rgba(255,255,255,.5)]"></div>
          <div
            data-playhead
            class="pointer-events-auto absolute left-1/2 top-0 h-3.5 w-3.5 -translate-x-1/2 cursor-ew-resize bg-cream shadow-[0_2px_8px_rgba(0,0,0,.7)]"
            style="clip-path: polygon(0 0, 100% 0, 100% 58%, 50% 100%, 0 58%)"
          ></div>
        </div>
      </div>
    </div>
  </div>
</template>
