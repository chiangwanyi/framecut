<script setup>
import { computed, ref, watch } from 'vue'
import {
  ArrowRight,
  Check,
  Film,
  Gauge,
  Info,
  LoaderCircle,
  Minus,
  Package,
  Plus,
  RotateCcw,
  Settings2,
  Sparkles,
} from '@lucide/vue'
import { api } from '../lib/api'
import { registerJob, setMode, toast } from '../store'
import { bytesToMB, clamp, codecLabel, formatBitrate, formatBytes, formatClock, fpsText } from '../lib/format'

const props = defineProps({
  media: { type: Object, required: true },
})

const method = ref('size')
const targetMB = ref(25)
const crf = ref(23)
const codec = ref('h264')
const resolution = ref('original')
const fps = ref('original')
const audioEnabled = ref(true)
const audioBitrate = ref('128k')
const speed = ref('medium')
const submitting = ref(false)

const resolutionHeights = { original: 0, '1080p': 1080, '720p': 720, '480p': 480, '360p': 360 }
const resolutionLabels = { original: '原始', '1080p': '1080P', '720p': '720P', '480p': '480P', '360p': '360P' }
const audioOptions = ['64k', '96k', '128k', '192k', '256k']
const speedOptions = [
  { id: 'veryfast', label: '快速', hint: '速度优先，适合快速出片与预览。' },
  { id: 'medium', label: '均衡', hint: '速度与体积的平衡，日常推荐。' },
  { id: 'slow', label: '慢速', hint: '编码更细致，同画质下体积更小，但耗时更长。' },
]

const sourceMB = computed(() => bytesToMB(props.media.size))
const proxyProcessing = computed(() => !props.media.browserPlayable && props.media.proxyStatus === 'processing')
const proxyFailed = computed(() => !props.media.browserPlayable && props.media.proxyStatus === 'failed')

function applyDefaults() {
  const m = props.media
  const srcMB = bytesToMB(m.size)
  const duration = Number(m.duration) || 0
  // 默认取原片大小的 40%，同时保证默认值不会低于最低码率要求。
  const minForAudio = m.hasAudio && duration > 0 ? Math.ceil((((80 + 128) * duration) / 8192 / 0.97) * 10) / 10 : 0.1
  let t = Math.max(0.1, Math.round(srcMB * 0.4 * 10) / 10, minForAudio)
  if (!Number.isFinite(t)) t = 0.1
  if (t > 100000) t = 100000
  targetMB.value = Math.round(t * 10) / 10
  crf.value = 23
  codec.value = 'h264'
  resolution.value = m.height > 1080 ? '1080p' : 'original'
  fps.value = 'original'
  audioEnabled.value = !!m.hasAudio
  audioBitrate.value = '128k'
  speed.value = 'medium'
  method.value = 'size'
  submitting.value = false
}

watch(() => props.media.id, applyDefaults, { immediate: true })

const outDims = computed(() => {
  const h = resolutionHeights[resolution.value]
  if (!h || h >= props.media.height) return { width: props.media.width, height: props.media.height }
  let w = Math.round((props.media.width * h) / props.media.height)
  if (w % 2 === 1) w++
  return { width: w, height: h }
})

const resolutionOptions = computed(() =>
  ['original', '1080p', '720p', '480p', '360p'].map((id) => {
    const h = resolutionHeights[id]
    const disabled = h > 0 && h >= props.media.height
    return { id, label: resolutionLabels[id], disabled }
  }),
)

const fpsOptions = computed(() => {
  const opts = [{ id: 'original', label: `原始${props.media.fps ? `（${fpsText(props.media.fps)}）` : ''}` }]
  const src = Number(props.media.fps) || 0
  for (const f of [30, 25, 24]) {
    if (!src || f < src - 0.5) opts.push({ id: String(f), label: `${f} fps` })
  }
  return opts
})

watch(fpsOptions, (opts) => {
  if (!opts.some((o) => o.id === fps.value)) fps.value = 'original'
})

const audioKbps = computed(() => (props.media.hasAudio && audioEnabled.value ? parseInt(audioBitrate.value, 10) || 0 : 0))

const sizeCalc = computed(() => {
  const target = Number(targetMB.value)
  if (!Number.isFinite(target) || target <= 0) return { valid: false, videoKbps: 0, message: '请输入有效的目标大小' }
  if (target < 0.1) return { valid: false, videoKbps: 0, message: '目标大小至少为 0.1 MB' }
  if (target > 102400) return { valid: false, videoKbps: 0, message: '目标大小过大（最大 100 GB）' }
  const duration = Number(props.media.duration) || 0
  if (duration <= 0) return { valid: false, videoKbps: 0, message: '素材时长无效，无法计算码率' }
  const totalKbps = (target * 8192) / duration
  const videoKbps = Math.floor(totalKbps * 0.97) - audioKbps.value
  const minMB = Math.ceil((((80 + audioKbps.value) * duration) / 8192 / 0.97) * 10) / 10
  if (videoKbps < 80) {
    return {
      valid: false,
      videoKbps: 0,
      minMB,
      message: `目标过小：当前时长与音频设置下至少需要约 ${Math.max(0.1, minMB).toFixed(1)} MB`,
    }
  }
  if (videoKbps > 200000) return { valid: false, videoKbps: 0, message: '目标大小过大（视频码率超过 200 Mbps），请调低目标' }
  return { valid: true, videoKbps, totalKbps, minMB }
})

const quickTargets = computed(() => {
  const src = sourceMB.value
  const list = []
  const push = (label, value) => {
    const v = Math.max(0.1, Math.round(value * 10) / 10)
    if (!list.some((x) => Math.abs(x.value - v) < 0.051)) list.push({ label, value: v })
  }
  push('原片 30%', src * 0.3)
  push('原片 50%', src * 0.5)
  push('原片 70%', src * 0.7)
  for (const v of [10, 25, 50, 100]) {
    if (v < src * 0.95) push(`${v} MB`, v)
  }
  return list.slice(0, 6)
})

const estimatedMB = computed(() => {
  if (method.value === 'size') {
    const t = Number(targetMB.value)
    return sizeCalc.value.valid ? t : 0
  }
  const src = sourceMB.value
  if (!src) return 0
  const pix = (outDims.value.width * outDims.value.height) / (props.media.width * props.media.height)
  const srcFps = Number(props.media.fps) || 30
  const outFps = fps.value === 'original' ? srcFps : Number(fps.value) || srcFps
  const fpsFactor = 0.82 + 0.18 * clamp(outFps / srcFps, 0.25, 1)
  const codecFactor = codec.value === 'h265' ? 0.66 : 1
  const factor = 0.55 * Math.pow(2, (23 - Number(crf.value)) / 6) * Math.pow(clamp(pix, 0.05, 1), 0.82) * fpsFactor * codecFactor
  return Math.round(src * clamp(factor, 0.012, 1.8) * 10) / 10
})

const estimatedBytes = computed(() => estimatedMB.value * 1024 * 1024)
const estimatedDisplay = computed(() => (estimatedMB.value > 0 ? formatBytes(estimatedBytes.value) : '—'))
const savingsPct = computed(() => {
  if (!sourceMB.value || !(estimatedMB.value > 0)) return 0
  return Math.round((1 - estimatedMB.value / sourceMB.value) * 100)
})
const estBarWidth = computed(() => {
  if (!(estimatedMB.value > 0) || !sourceMB.value) return '0%'
  return `${clamp((estimatedMB.value / sourceMB.value) * 100, 3, 100)}%`
})
const estimatedBitrateText = computed(() => {
  const duration = Number(props.media.duration) || 0
  if (!duration) return '—'
  if (method.value === 'size') return sizeCalc.value.valid ? `${sizeCalc.value.videoKbps} kbps` : '—'
  if (!(estimatedMB.value > 0)) return '—'
  return `${Math.round((estimatedBytes.value * 8) / duration / 1000)} kbps`
})

const crfLabel = computed(() => {
  const v = Number(crf.value) || 23
  if (v <= 19) return '接近原画'
  if (v <= 23) return '高画质'
  if (v <= 27) return '均衡'
  if (v <= 31) return '小体积'
  return '高压缩'
})
const crfFill = computed(() => `${clamp(((Number(crf.value) || 23) - 16) / 19, 0, 1) * 100}%`)

const warnings = computed(() => {
  const list = []
  if (method.value === 'size') {
    if (!sizeCalc.value.valid) {
      list.push({ level: 'error', text: sizeCalc.value.message })
      return list
    }
    const target = Number(targetMB.value)
    if (target >= sourceMB.value) {
      list.push({ level: 'warn', text: '目标大小不小于原文件，压缩后体积可能不会变小，建议把目标设得更低。' })
    }
    if (sizeCalc.value.videoKbps < 250) {
      list.push({ level: 'warn', text: '视频码率偏低，画面可能出现明显压缩痕迹，建议同时降低分辨率或改用 H.265。' })
    } else if (sizeCalc.value.videoKbps < 650 && props.media.height >= 1080) {
      list.push({ level: 'warn', text: '对 1080P 及以上素材，该码率偏低，可考虑降到 720P 获得更干净的画面。' })
    }
  } else {
    const v = Number(crf.value) || 23
    if (v <= 18) list.push({ level: 'info', text: 'CRF ≤ 18 接近视觉无损，输出体积可能接近甚至超过原文件。' })
    else if (v >= 31) list.push({ level: 'warn', text: 'CRF ≥ 31 压缩强度较高，细节和暗部可能出现涂抹感，建议导出后预览确认。' })
    if (resolution.value === 'original' && v <= 20 && sourceMB.value > 20) {
      list.push({ level: 'info', text: '保持原分辨率与高画质时体积仍然可观，可适当降低分辨率或切换到 H.265。' })
    }
  }
  return list
})
const primaryWarning = computed(() => warnings.value[0] || null)

const estimateNote = computed(() =>
  method.value === 'size'
    ? '按目标体积与两遍编码推算，实际大小会因容器开销与画面复杂度略有偏差。'
    : '根据 CRF、分辨率、帧率与编码器粗略估算，仅供参考，实际大小以导出结果为准。',
)

const currentSpeedHint = computed(() => speedOptions.find((s) => s.id === speed.value)?.hint || '')

const statItems = computed(() => {
  const m = props.media
  return [
    { label: '原始大小', value: formatBytes(m.size) },
    { label: '时长', value: formatClock(m.duration, { ms: true }) },
    { label: '分辨率', value: `${m.width}×${m.height}` },
    {
      label: '编码',
      value: `${codecLabel(m.videoCodec)}${m.hasAudio ? ' · ' + codecLabel(m.audioCodec) : ' · 无音频'}`,
    },
  ]
})

function stepTarget(delta) {
  const cur = Number(targetMB.value) || 0
  targetMB.value = Math.round(clamp(cur + delta, 0.1, 102400) * 10) / 10
}

async function startCompress() {
  if (submitting.value) return
  if (method.value === 'size' && !sizeCalc.value.valid) {
    toast(sizeCalc.value.message, 'error', 4500)
    return
  }
  submitting.value = true
  try {
    const job = await api.compress({
      mediaId: props.media.id,
      method: method.value,
      targetMB: method.value === 'size' ? Number(targetMB.value) : 0,
      crf: method.value === 'quality' ? Number(crf.value) : 23,
      codec: codec.value,
      resolution: resolution.value,
      fps: fps.value,
      audioEnabled: !!(props.media.hasAudio && audioEnabled.value),
      audioBitrate: audioBitrate.value,
      speed: speed.value,
    })
    registerJob(job)
    toast('压缩任务已加入导出队列', 'success')
    setMode('jobs')
  } catch (e) {
    toast(e.message, 'error', 5200)
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <div class="h-full overflow-y-auto p-4 sm:p-5">
    <div class="mx-auto grid max-w-[1480px] gap-4 xl:grid-cols-[minmax(0,1fr)_392px]">
      <!-- 左侧：预览、规格、预估 -->
      <div class="flex min-w-0 flex-col gap-4">
        <div class="flex flex-wrap items-end justify-between gap-3">
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <span class="inline-flex items-center gap-1.5 rounded-full border border-mint-400/25 bg-mint-400/[.08] px-2.5 py-1 text-[10.5px] font-medium text-mint-300">
                <Gauge :size="12" />
                压缩工坊
              </span>
              <h1 class="truncate text-[15px] font-semibold tracking-tight text-cream" :title="media.name">{{ media.name }}</h1>
            </div>
            <p class="mt-1.5 text-[11.5px] text-white/40">选择目标大小或画质，内置 FFmpeg 会自动完成缩放、编码与 MP4 封装。</p>
          </div>
          <span class="chip">输出 MP4 · H.264 / H.265</span>
        </div>

        <!-- 预览 -->
        <div class="panel overflow-hidden">
          <div class="relative aspect-video max-h-[44vh] w-full bg-black">
            <video
              v-if="media.previewUrl"
              :key="media.id + '|' + media.previewUrl"
              :src="media.previewUrl"
              :poster="media.posterUrl"
              controls
              playsinline
              preload="metadata"
              class="h-full w-full object-contain"
            ></video>
            <div v-else class="absolute inset-0 flex flex-col items-center justify-center gap-3 px-6 text-center">
              <img v-if="!proxyFailed" :src="media.posterUrl" alt="" class="absolute inset-0 h-full w-full object-cover opacity-20 blur-sm" />
              <div class="absolute inset-0 bg-gradient-to-t from-black/80 to-black/40"></div>
              <LoaderCircle v-if="proxyProcessing" :size="24" class="relative animate-spin text-mint-300" />
              <Film v-else :size="24" class="relative text-white/40" />
              <p class="relative text-[12.5px] text-cream/85">
                {{ proxyProcessing ? '正在生成预览代理，稍后即可播放…' : '该素材暂不支持浏览器内预览，仍可正常压缩' }}
              </p>
            </div>
          </div>
          <div class="grid grid-cols-2 gap-px bg-white/[.055] sm:grid-cols-4">
            <div v-for="item in statItems" :key="item.label" class="bg-ink-900/85 px-3.5 py-3">
              <div class="section-label">{{ item.label }}</div>
              <div class="mt-1.5 truncate text-[13px] font-medium text-cream/95">{{ item.value }}</div>
            </div>
          </div>
        </div>

        <!-- 压缩预估 -->
        <section class="panel p-4">
          <div class="flex items-center justify-between">
            <div class="flex items-center gap-1.5">
              <Sparkles :size="14" class="text-mint-400" />
              <h2 class="text-[12.5px] font-semibold tracking-wide text-cream">压缩预估</h2>
            </div>
            <span class="chip !text-[10px]">实时计算</span>
          </div>

          <div class="mt-4 grid gap-4 lg:grid-cols-[minmax(0,1fr)_auto] lg:items-center">
            <div class="min-w-0">
              <div class="flex flex-wrap items-end gap-x-3 gap-y-2">
                <div>
                  <div class="text-[10.5px] text-white/40">原文件</div>
                  <div class="mt-1 font-mono text-[18px] font-medium text-white/50 line-through decoration-white/20">{{ formatBytes(media.size) }}</div>
                </div>
                <ArrowRight :size="18" class="mb-1.5 shrink-0 text-white/25" />
                <div>
                  <div class="text-[10.5px] text-white/40">预计输出</div>
                  <div class="mt-1 font-mono text-[26px] font-semibold leading-none text-mint-300">{{ estimatedDisplay }}</div>
                </div>
                <span
                  v-if="savingsPct > 0"
                  class="mb-0.5 rounded-full border border-mint-400/25 bg-mint-400/[.1] px-2.5 py-1 text-[11px] font-medium text-mint-300"
                >
                  预计节省 {{ savingsPct }}%
                </span>
                <span
                  v-else-if="estimatedMB > 0"
                  class="mb-0.5 rounded-full border border-amber-400/25 bg-amber-400/[.1] px-2.5 py-1 text-[11px] font-medium text-amber-200"
                >
                  预计增大 {{ Math.abs(savingsPct) }}%
                </span>
              </div>

              <div class="mt-4 space-y-2.5">
                <div class="flex items-center gap-2.5">
                  <span class="w-8 shrink-0 text-[10.5px] text-white/35">原片</span>
                  <div class="h-2 flex-1 overflow-hidden rounded-full bg-white/[.06]">
                    <div class="h-full rounded-full bg-white/25" style="width: 100%"></div>
                  </div>
                </div>
                <div class="flex items-center gap-2.5">
                  <span class="w-8 shrink-0 text-[10.5px] text-mint-300/70">预计</span>
                  <div class="h-2 flex-1 overflow-hidden rounded-full bg-white/[.06]">
                    <div
                      class="h-full rounded-full bg-gradient-to-r from-mint-600 to-mint-300 transition-[width] duration-300"
                      :class="savingsPct <= 0 && estimatedMB > 0 ? '!bg-gradient-to-r !from-amber-500 !to-amber-300' : ''"
                      :style="{ width: estBarWidth }"
                    ></div>
                  </div>
                </div>
              </div>
              <p class="mt-3 text-[10.5px] leading-relaxed text-white/35">{{ estimateNote }}</p>
            </div>

            <div class="flex flex-col items-start gap-1.5 rounded-2xl border border-white/[.06] bg-black/20 px-4 py-3 lg:min-w-[172px] lg:justify-center">
              <div class="section-label">{{ method === 'size' ? '预计视频码率' : '预计总码率' }}</div>
              <div class="font-mono text-[20px] font-medium leading-none text-cream">{{ estimatedBitrateText }}</div>
              <div class="text-[10.5px] leading-relaxed text-white/40">
                {{ method === 'size' ? '两遍编码，更贴近目标体积' : '单遍 CRF 编码，速度更快' }}
              </div>
            </div>
          </div>

          <div
            v-if="primaryWarning"
            class="mt-3.5 flex items-start gap-2 rounded-xl border px-3 py-2.5 text-[11.5px] leading-relaxed"
            :class="
              primaryWarning.level === 'error'
                ? 'border-red-400/25 bg-red-500/[.08] text-red-200'
                : primaryWarning.level === 'warn'
                  ? 'border-amber-400/25 bg-amber-400/[.07] text-amber-200/90'
                  : 'border-white/10 bg-white/[.03] text-white/55'
            "
          >
            <Info :size="14" class="mt-0.5 shrink-0" />
            <span>{{ primaryWarning.text }}</span>
          </div>
        </section>
      </div>

      <!-- 右侧：压缩设置 -->
      <section class="panel flex h-fit flex-col p-4 xl:sticky xl:top-0">
        <div class="flex items-center justify-between">
          <div class="flex items-center gap-1.5">
            <Settings2 :size="14" class="text-mint-400" />
            <h2 class="text-[12.5px] font-semibold tracking-wide text-cream">压缩设置</h2>
          </div>
          <button type="button" class="btn-ghost !px-2 !py-1 !text-[10.5px]" title="恢复推荐参数" @click="applyDefaults">
            <RotateCcw :size="12" />
            重置
          </button>
        </div>

        <!-- 压缩方式 -->
        <div class="mt-4">
          <div class="section-label">压缩方式</div>
          <div class="mt-2 grid grid-cols-2 gap-2">
            <button
              type="button"
              class="rounded-xl border p-2.5 text-left transition-all duration-150"
              :class="method === 'size' ? 'border-mint-400/60 bg-mint-400/[.08]' : 'border-white/[.07] bg-white/[.02] hover:border-white/[.14]'"
              @click="method = 'size'"
            >
              <div class="flex items-center gap-2">
                <Package :size="14" :class="method === 'size' ? 'text-mint-300' : 'text-white/45'" />
                <span class="text-[12px] font-medium text-cream/95">目标大小</span>
                <span v-if="method === 'size'" class="ml-auto flex h-4 w-4 items-center justify-center rounded-full bg-mint-400 text-ink-950">
                  <Check :size="11" :stroke-width="3" />
                </span>
              </div>
              <p class="mt-1.5 text-[10.5px] leading-relaxed text-white/42">两遍编码，贴近指定体积</p>
            </button>
            <button
              type="button"
              class="rounded-xl border p-2.5 text-left transition-all duration-150"
              :class="method === 'quality' ? 'border-mint-400/60 bg-mint-400/[.08]' : 'border-white/[.07] bg-white/[.02] hover:border-white/[.14]'"
              @click="method = 'quality'"
            >
              <div class="flex items-center gap-2">
                <Sparkles :size="14" :class="method === 'quality' ? 'text-mint-300' : 'text-white/45'" />
                <span class="text-[12px] font-medium text-cream/95">画质优先</span>
                <span v-if="method === 'quality'" class="ml-auto flex h-4 w-4 items-center justify-center rounded-full bg-mint-400 text-ink-950">
                  <Check :size="11" :stroke-width="3" />
                </span>
              </div>
              <p class="mt-1.5 text-[10.5px] leading-relaxed text-white/42">CRF 单遍，画质更可控</p>
            </button>
          </div>

          <!-- 目标大小 -->
          <div v-if="method === 'size'" class="mt-3 rounded-xl border border-white/[.06] bg-black/20 p-3">
            <label class="text-[11.5px] text-white/50" for="target-size">目标文件大小</label>
            <div class="mt-2 flex items-center gap-2">
              <button type="button" class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-white/[.08] bg-white/[.03] text-white/60 transition hover:bg-white/[.08] hover:text-cream" aria-label="减少 0.5 MB" @click="stepTarget(-0.5)">
                <Minus :size="15" />
              </button>
              <div class="relative min-w-0 flex-1">
                <input
                  id="target-size"
                  v-model.number="targetMB"
                  type="number"
                  min="0.1"
                  step="0.1"
                  inputmode="decimal"
                  class="h-10 w-full rounded-xl border bg-ink-950/70 pl-3 pr-10 text-center font-mono text-[18px] font-medium outline-none transition"
                  :class="sizeCalc.valid ? 'border-white/10 text-cream focus:border-mint-400/60' : 'border-red-400/50 text-red-200 focus:border-red-400'"
                />
                <span class="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-[11px] text-white/35">MB</span>
              </div>
              <button type="button" class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-white/[.08] bg-white/[.03] text-white/60 transition hover:bg-white/[.08] hover:text-cream" aria-label="增加 0.5 MB" @click="stepTarget(0.5)">
                <Plus :size="15" />
              </button>
            </div>
            <div class="mt-2.5 flex flex-wrap gap-1.5">
              <button
                v-for="p in quickTargets"
                :key="p.label"
                type="button"
                class="rounded-lg border px-2 py-1 text-[10.5px] transition"
                :class="
                  Math.abs(Number(targetMB) - p.value) < 0.05
                    ? 'border-mint-400/50 bg-mint-400/10 text-mint-200'
                    : 'border-white/[.07] bg-white/[.02] text-white/50 hover:border-white/20 hover:text-cream'
                "
                @click="targetMB = p.value"
              >
                {{ p.label }}
              </button>
            </div>
            <div class="mt-2.5 flex items-center justify-between text-[10.5px]">
              <span class="text-white/40">视频码率约</span>
              <span class="font-mono" :class="sizeCalc.valid ? 'text-cream/85' : 'text-red-300'">{{ sizeCalc.valid ? `${sizeCalc.videoKbps} kbps` : '—' }}</span>
            </div>
          </div>

          <!-- 画质优先 -->
          <div v-else class="mt-3 rounded-xl border border-white/[.06] bg-black/20 p-3">
            <div class="flex items-center justify-between">
              <label class="text-[11.5px] text-white/50" for="crf-range">CRF 画质系数</label>
              <span class="font-mono text-[18px] font-semibold leading-none text-mint-300">{{ crf }}</span>
            </div>
            <input
              id="crf-range"
              v-model.number="crf"
              type="range"
              min="16"
              max="35"
              step="1"
              class="fc-range mt-2"
              :style="{ '--fill': crfFill, '--range-color': '#5fe3c4' }"
            />
            <div class="flex items-center justify-between text-[10px] text-white/35">
              <span>16 · 高画质</span>
              <span class="font-medium text-mint-300/85">{{ crfLabel }}</span>
              <span>35 · 小体积</span>
            </div>
            <p class="mt-2 text-[10.5px] leading-relaxed text-white/38">CRF 数值越大，体积越小、细节越少；18–24 是日常最常用的区间。</p>
          </div>
        </div>

        <div class="my-4 hairline"></div>

        <!-- 输出规格 -->
        <div>
          <div class="section-label">输出规格</div>
          <div class="mt-2.5 grid grid-cols-2 gap-2">
            <button
              type="button"
              class="rounded-xl border p-2.5 text-left transition-all duration-150"
              :class="codec === 'h264' ? 'border-mint-400/55 bg-mint-400/[.07]' : 'border-white/[.07] bg-white/[.02] hover:border-white/[.14]'"
              @click="codec = 'h264'"
            >
              <div class="flex items-center justify-between">
                <span class="text-[12px] font-medium text-cream/95">H.264</span>
                <span v-if="codec === 'h264'" class="flex h-4 w-4 items-center justify-center rounded-full bg-mint-400 text-ink-950"><Check :size="11" :stroke-width="3" /></span>
              </div>
              <p class="mt-1 text-[10.5px] text-white/42">兼容性最佳</p>
            </button>
            <button
              type="button"
              class="rounded-xl border p-2.5 text-left transition-all duration-150"
              :class="codec === 'h265' ? 'border-mint-400/55 bg-mint-400/[.07]' : 'border-white/[.07] bg-white/[.02] hover:border-white/[.14]'"
              @click="codec = 'h265'"
            >
              <div class="flex items-center justify-between">
                <span class="text-[12px] font-medium text-cream/95">H.265 <span class="ml-1 text-[9.5px] font-normal text-mint-300/80">HEVC</span></span>
                <span v-if="codec === 'h265'" class="flex h-4 w-4 items-center justify-center rounded-full bg-mint-400 text-ink-950"><Check :size="11" :stroke-width="3" /></span>
              </div>
              <p class="mt-1 text-[10.5px] text-white/42">同画质体积更小</p>
            </button>
          </div>

          <div class="mt-3.5">
            <div class="flex items-center justify-between">
              <span class="text-[11.5px] text-white/50">分辨率</span>
              <span class="font-mono text-[10.5px] text-white/35">输出 {{ outDims.width }}×{{ outDims.height }}</span>
            </div>
            <div class="mt-2 grid grid-cols-5 gap-1 rounded-xl border border-white/[.06] bg-black/20 p-1">
              <button
                v-for="r in resolutionOptions"
                :key="r.id"
                type="button"
                class="rounded-lg px-1 py-1.5 text-[11px] transition disabled:cursor-not-allowed disabled:text-white/15"
                :class="resolution === r.id ? 'bg-mint-400 font-medium text-ink-950' : 'text-white/55 hover:bg-white/[.05] hover:text-cream'"
                :disabled="r.disabled"
                :title="r.disabled ? '不超过原始分辨率' : `输出高度 ${resolutionHeights[r.id] || media.height}px`"
                @click="resolution = r.id"
              >
                {{ r.label }}
              </button>
            </div>
          </div>

          <div class="mt-3.5 grid grid-cols-2 gap-2.5">
            <div class="min-w-0">
              <label class="text-[11.5px] text-white/50" for="fps-select">帧率</label>
              <select
                id="fps-select"
                v-model="fps"
                class="mt-1.5 h-9 w-full rounded-xl border border-white/[.08] bg-ink-950/70 px-2.5 text-[11.5px] text-cream/90 outline-none transition focus:border-mint-400/50"
              >
                <option v-for="o in fpsOptions" :key="o.id" :value="o.id" class="bg-ink-900">{{ o.label }}</option>
              </select>
            </div>
            <div class="min-w-0">
              <label class="text-[11.5px] text-white/50">音频</label>
              <div class="mt-1.5 flex h-9 items-center gap-1.5">
                <template v-if="media.hasAudio">
                  <button
                    type="button"
                    class="h-9 shrink-0 rounded-xl border px-2.5 text-[11px] transition"
                    :class="audioEnabled ? 'border-mint-400/45 bg-mint-400/10 text-mint-200' : 'border-white/[.08] bg-white/[.02] text-white/45 hover:text-cream'"
                    @click="audioEnabled = !audioEnabled"
                  >
                    {{ audioEnabled ? '保留' : '移除' }}
                  </button>
                  <select
                    v-model="audioBitrate"
                    :disabled="!audioEnabled"
                    class="h-9 min-w-0 flex-1 rounded-xl border border-white/[.08] bg-ink-950/70 px-2 text-[11.5px] text-cream/90 outline-none transition focus:border-mint-400/50 disabled:cursor-not-allowed disabled:opacity-40"
                  >
                    <option v-for="b in audioOptions" :key="b" :value="b" class="bg-ink-900">{{ b.replace('k', ' kbps') }}</option>
                  </select>
                </template>
                <span v-else class="flex h-9 flex-1 items-center rounded-xl border border-white/[.06] bg-black/20 px-2.5 text-[11px] text-white/35">无音频轨道</span>
              </div>
            </div>
          </div>

          <div class="mt-3.5">
            <div class="text-[11.5px] text-white/50">编码速度</div>
            <div class="mt-2 grid grid-cols-3 gap-1 rounded-xl border border-white/[.06] bg-black/20 p-1">
              <button
                v-for="s in speedOptions"
                :key="s.id"
                type="button"
                class="rounded-lg px-2 py-1.5 text-[11.5px] transition"
                :class="speed === s.id ? 'bg-mint-400 font-medium text-ink-950' : 'text-white/55 hover:bg-white/[.05] hover:text-cream'"
                @click="speed = s.id"
              >
                {{ s.label }}
              </button>
            </div>
            <p class="mt-1.5 text-[10.5px] text-white/35">{{ currentSpeedHint }}</p>
          </div>
        </div>

        <div class="my-4 hairline"></div>

        <div class="flex flex-wrap items-center gap-1.5">
          <span class="chip !px-2 !py-0.5 !text-[10px]">MP4</span>
          <span class="chip !px-2 !py-0.5 !text-[10px]">{{ codec === 'h265' ? 'H.265' : 'H.264' }}</span>
          <span class="chip !px-2 !py-0.5 !text-[10px]">{{ outDims.width }}×{{ outDims.height }}</span>
          <span class="chip !px-2 !py-0.5 !text-[10px]">{{ fps === 'original' ? '原始帧率' : fps + ' fps' }}</span>
          <span class="chip !px-2 !py-0.5 !text-[10px]">{{ !media.hasAudio || !audioEnabled ? '无音频' : 'AAC ' + audioBitrate }}</span>
        </div>

        <button
          type="button"
          class="btn-mint mt-3 h-12 w-full text-[13.5px]"
          :disabled="submitting || (method === 'size' && !sizeCalc.valid)"
          @click="startCompress"
        >
          <LoaderCircle v-if="submitting" :size="17" class="animate-spin" />
          <Gauge v-else :size="17" />
          {{ submitting ? '正在提交…' : '开始压缩' }}
          <ArrowRight v-if="!submitting" :size="16" class="opacity-70" />
        </button>
        <p class="mt-2 text-center text-[10.5px] leading-relaxed text-white/35">提交后可在「任务」中查看实时进度，完成后直接预览与下载</p>
      </section>
    </div>
  </div>
</template>
