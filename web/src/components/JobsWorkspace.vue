<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  Activity,
  ArrowRight,
  Ban,
  CircleCheck,
  CircleX,
  Clock,
  Download,
  Eye,
  Film,
  Gauge,
  HardDrive,
  ListVideo,
  LoaderCircle,
  MonitorPlay,
  Scissors,
  Trash2,
} from '@lucide/vue'
import { cancelJob, deleteJob, openOutput, setMode, store, toast } from '../store'
import { codecLabel, elapsedSeconds, formatBytes, formatClock, formatDate, formatEta } from '../lib/format'

const filter = ref('all')
const confirmDeleteId = ref(null)
const now = ref(Date.now())
let confirmTimer = null
let clockTimer = null

const filters = [
  { id: 'all', label: '全部' },
  { id: 'active', label: '进行中' },
  { id: 'done', label: '已完成' },
  { id: 'other', label: '失败 / 取消' },
]

const counts = computed(() => ({
  all: store.jobs.length,
  active: store.jobs.filter((j) => j.status === 'queued' || j.status === 'running').length,
  done: store.jobs.filter((j) => j.status === 'done').length,
  other: store.jobs.filter((j) => j.status === 'failed' || j.status === 'canceled').length,
}))

const filteredJobs = computed(() => {
  switch (filter.value) {
    case 'active':
      return store.jobs.filter((j) => j.status === 'queued' || j.status === 'running')
    case 'done':
      return store.jobs.filter((j) => j.status === 'done')
    case 'other':
      return store.jobs.filter((j) => j.status === 'failed' || j.status === 'canceled')
    default:
      return store.jobs
  }
})

function isActive(job) {
  return job.status === 'queued' || job.status === 'running'
}

function statusLabel(status) {
  return { queued: '排队中', running: '处理中', done: '已完成', failed: '失败', canceled: '已取消' }[status] || status
}

function statusClass(job) {
  switch (job.status) {
    case 'running':
      return job.type === 'compress'
        ? 'border-mint-400/30 bg-mint-400/[.1] text-mint-200'
        : 'border-amber-400/30 bg-amber-400/[.1] text-amber-200'
    case 'queued':
      return 'border-white/10 bg-white/[.04] text-white/55'
    case 'done':
      return 'border-mint-400/25 bg-mint-400/[.08] text-mint-300'
    case 'failed':
      return 'border-red-400/30 bg-red-500/[.1] text-red-200'
    case 'canceled':
      return 'border-white/10 bg-white/[.03] text-white/45'
    default:
      return 'border-white/10 bg-white/[.04] text-white/55'
  }
}

function statusIcon(job) {
  switch (job.status) {
    case 'queued':
      return Clock
    case 'running':
      return LoaderCircle
    case 'done':
      return CircleCheck
    case 'failed':
      return CircleX
    case 'canceled':
      return Ban
    default:
      return Clock
  }
}

function barClass(job) {
  return job.type === 'compress'
    ? 'bg-gradient-to-r from-mint-600 via-mint-500 to-mint-300'
    : 'bg-gradient-to-r from-amber-600 via-amber-400 to-amber-300'
}

function elapsed(job) {
  return elapsedSeconds(job.startedAt, job.finishedAt, now.value)
}

function savedPct(job) {
  const src = Number(job.params?.sourceSize) || 0
  if (job.type !== 'compress' || !src || !job.outputSize) return 0
  return Math.max(0, Math.round((1 - job.outputSize / src) * 100))
}

function askDelete(job) {
  if (confirmDeleteId.value === job.id) {
    confirmDeleteId.value = null
    if (confirmTimer) window.clearTimeout(confirmTimer)
    deleteJob(job.id)
    return
  }
  confirmDeleteId.value = job.id
  if (confirmTimer) window.clearTimeout(confirmTimer)
  confirmTimer = window.setTimeout(() => {
    confirmDeleteId.value = null
  }, 3200)
}

function onCancel(job) {
  cancelJob(job.id)
}

function goWorkspace(mode) {
  if (!store.selectedId && store.media.length) store.selectedId = store.media[0].id
  if (!store.media.length) {
    toast('请先在左侧导入一段视频素材', 'info')
    return
  }
  setMode(mode)
}

onMounted(() => {
  clockTimer = window.setInterval(() => {
    now.value = Date.now()
  }, 1000)
})

onBeforeUnmount(() => {
  if (clockTimer) window.clearInterval(clockTimer)
  if (confirmTimer) window.clearTimeout(confirmTimer)
})
</script>

<template>
  <div class="h-full overflow-y-auto p-4 sm:p-5">
    <div class="mx-auto max-w-4xl">
      <div class="flex flex-wrap items-end justify-between gap-3">
        <div>
          <div class="flex items-center gap-2">
            <span class="flex h-8 w-8 items-center justify-center rounded-xl border border-amber-400/25 bg-amber-400/[.09] text-amber-300">
              <ListVideo :size="16" />
            </span>
            <h1 class="text-[19px] font-semibold tracking-tight text-cream">导出任务</h1>
            <span v-if="counts.active > 0" class="inline-flex items-center gap-1.5 rounded-full border border-amber-400/25 bg-amber-400/[.09] px-2.5 py-1 text-[10.5px] font-medium text-amber-200">
              <Activity :size="11" />
              {{ counts.active }} 个进行中
            </span>
          </div>
          <p class="mt-2 text-[11.5px] leading-relaxed text-white/42">任务按提交顺序逐个执行，进度由 FFmpeg 实时回报；完成后可直接预览或下载成片。</p>
        </div>
        <div class="hidden items-center gap-4 text-[11px] text-white/40 sm:flex">
          <div><span class="font-mono text-[15px] font-medium text-cream/85">{{ counts.all }}</span> 全部任务</div>
          <div class="h-6 w-px bg-white/10"></div>
          <div><span class="font-mono text-[15px] font-medium text-mint-300">{{ counts.done }}</span> 已完成</div>
        </div>
      </div>

      <div v-if="store.jobs.length" class="mt-5 flex flex-wrap items-center gap-1.5">
        <button
          v-for="f in filters"
          :key="f.id"
          type="button"
          class="flex h-8 items-center gap-1.5 rounded-xl border px-3 text-[11.5px] font-medium transition"
          :class="
            filter === f.id
              ? 'border-white/15 bg-cream text-ink-950'
              : 'border-white/[.07] bg-white/[.025] text-white/55 hover:border-white/15 hover:text-cream'
          "
          @click="filter = f.id"
        >
          {{ f.label }}
          <span
            class="rounded-md px-1.5 py-0.5 font-mono text-[10px] leading-none"
            :class="filter === f.id ? 'bg-ink-950/10 text-ink-950/70' : 'bg-white/[.06] text-white/45'"
          >
            {{ counts[f.id] }}
          </span>
        </button>
      </div>

      <!-- 空状态：没有任何任务 -->
      <div v-if="!store.jobs.length" class="panel mt-5 flex flex-col items-center justify-center px-6 py-16 text-center">
        <div class="relative mb-5 flex h-24 w-24 items-center justify-center">
          <span class="absolute inset-0 rounded-full border border-dashed border-white/[.12]"></span>
          <span class="absolute inset-3 rounded-full border border-white/[.06]"></span>
          <span class="flex h-12 w-12 items-center justify-center rounded-2xl bg-gradient-to-br from-amber-400/20 to-amber-400/[.04] text-amber-300">
            <Scissors :size="22" />
          </span>
        </div>
        <h2 class="text-[15px] font-semibold text-cream/90">还没有导出任务</h2>
        <p class="mt-2 max-w-sm text-[12px] leading-relaxed text-white/42">
          去粗剪台剪掉不要的片段，或者到压缩工坊把视频变小——提交后的任务会出现在这里，并保留历史记录。
        </p>
        <div class="mt-5 flex flex-wrap items-center justify-center gap-2">
          <button type="button" class="btn-amber h-10 px-4 text-[12.5px]" @click="goWorkspace('cut')">
            <Scissors :size="15" />
            去粗剪台
            <ArrowRight :size="14" class="opacity-70" />
          </button>
          <button type="button" class="btn-ghost !h-10 !px-4 !text-[12.5px]" @click="goWorkspace('compress')">
            <Gauge :size="15" />
            去压缩工坊
          </button>
        </div>
      </div>

      <!-- 筛选为空 -->
      <div v-else-if="!filteredJobs.length" class="panel mt-4 flex flex-col items-center justify-center px-6 py-12 text-center">
        <span class="flex h-11 w-11 items-center justify-center rounded-2xl bg-white/[.04] text-white/35">
          <ListVideo :size="19" />
        </span>
        <p class="mt-3 text-[13px] text-cream/75">该分组下暂无任务</p>
        <button type="button" class="btn-ghost mt-3" @click="filter = 'all'">查看全部任务</button>
      </div>

      <!-- 任务列表 -->
      <div v-else class="mt-4 space-y-3">
        <article
          v-for="job in filteredJobs"
          :key="job.id"
          class="panel animate-floatIn p-4 sm:p-5"
        >
          <div class="flex flex-col gap-4 sm:flex-row sm:items-start">
            <div
              class="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl border"
              :class="
                job.type === 'compress'
                  ? 'border-mint-400/25 bg-mint-400/[.09] text-mint-300'
                  : 'border-amber-400/25 bg-amber-400/[.09] text-amber-300'
              "
            >
              <Gauge v-if="job.type === 'compress'" :size="19" />
              <Scissors v-else :size="19" />
            </div>

            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
                <h3 class="min-w-0 truncate text-[13.5px] font-medium text-cream" :title="job.title">{{ job.title }}</h3>
                <span class="chip !px-1.5 !py-0.5 !text-[9.5px]">{{ job.type === 'roughcut' ? '粗剪' : '压缩' }}</span>
                <span class="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[10px] font-medium" :class="statusClass(job)">
                  <component :is="statusIcon(job)" :size="11" :class="job.status === 'running' ? 'animate-spin' : ''" />
                  {{ statusLabel(job.status) }}
                </span>
                <span class="ml-auto hidden text-[10.5px] text-white/30 sm:inline">{{ formatDate(job.createdAt) }}</span>
              </div>
              <p class="mt-1.5 text-[11.5px] leading-relaxed text-white/45">{{ job.summary }}</p>

              <!-- 进行中 -->
              <div v-if="isActive(job)" class="mt-3.5 rounded-xl border border-white/[.06] bg-black/20 px-3.5 py-3">
                <div class="flex items-center justify-between gap-3">
                  <div class="flex min-w-0 flex-wrap items-center gap-2">
                    <span class="text-[11.5px] font-medium text-cream/85">{{ job.stage || (job.status === 'queued' ? '排队中' : '处理中') }}</span>
                    <span v-if="job.totalPasses > 1 && job.pass > 0" class="chip !px-1.5 !py-0.5 !text-[9.5px]">
                      第 {{ job.pass }}/{{ job.totalPasses }} 遍
                    </span>
                  </div>
                  <span class="mono-num shrink-0 text-[18px] font-semibold leading-none" :class="job.type === 'compress' ? 'text-mint-300' : 'text-amber-300'">
                    {{ Math.floor(job.progress || 0) }}<span class="text-[11px] font-normal opacity-60">%</span>
                  </span>
                </div>
                <div class="mt-2.5 h-2 overflow-hidden rounded-full bg-white/[.07]">
                  <div
                    class="h-full rounded-full transition-[width] duration-500"
                    :class="[barClass(job), job.status === 'running' ? 'progress-shine' : '']"
                    :style="{ width: (job.status === 'queued' ? 0 : Math.max(2, job.progress || 0)) + '%' }"
                  ></div>
                </div>
                <div class="mt-2.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-[10.5px] text-white/40">
                  <span v-if="job.status === 'queued'">等待前一个任务完成…</span>
                  <template v-else>
                    <span v-if="job.speed">速度 <span class="font-mono text-white/65">{{ job.speed }}</span></span>
                    <span v-if="job.eta > 0">剩余 <span class="font-mono text-white/65">{{ formatEta(job.eta) }}</span></span>
                    <span v-if="job.startedAt">已用时 <span class="font-mono text-white/65">{{ formatClock(elapsed(job)) }}</span></span>
                  </template>
                </div>
              </div>

              <!-- 失败 -->
              <div
                v-else-if="job.status === 'failed'"
                class="mt-3 flex items-start gap-2 rounded-xl border border-red-400/20 bg-red-500/[.07] px-3 py-2.5 text-[11.5px] leading-relaxed text-red-200/90"
              >
                <CircleX :size="14" class="mt-0.5 shrink-0" />
                <span>{{ job.error || '导出失败，请调整参数后重试' }}</span>
              </div>

              <!-- 已取消 -->
              <div v-else-if="job.status === 'canceled'" class="mt-3 text-[11.5px] text-white/35">任务已取消，未生成输出文件。</div>

              <!-- 已完成 -->
              <div
                v-else-if="job.status === 'done'"
                class="mt-3.5 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-xl border border-white/[.06] bg-black/20 px-3.5 py-2.5 text-[11.5px]"
              >
                <div class="flex items-center gap-1.5" title="输出大小">
                  <HardDrive :size="13" class="text-white/35" />
                  <span class="font-mono text-cream/90">{{ formatBytes(job.outputSize) }}</span>
                </div>
                <div class="flex items-center gap-1.5" title="成片时长">
                  <Clock :size="13" class="text-white/35" />
                  <span class="font-mono text-cream/80">{{ formatClock(job.outputDuration, { ms: true }) }}</span>
                </div>
                <div v-if="job.outputWidth" class="flex items-center gap-1.5" title="输出分辨率">
                  <MonitorPlay :size="13" class="text-white/35" />
                  <span class="font-mono text-cream/80">{{ job.outputWidth }}×{{ job.outputHeight }}</span>
                </div>
                <div v-if="job.outputCodec" class="flex items-center gap-1.5" title="输出编码">
                  <Film :size="13" class="text-white/35" />
                  <span class="text-cream/80">{{ codecLabel(job.outputCodec) }}</span>
                </div>
                <div
                  v-if="job.type === 'compress' && savedPct(job) > 0"
                  class="rounded-full border border-mint-400/25 bg-mint-400/[.08] px-2 py-0.5 text-[10.5px] font-medium text-mint-300"
                >
                  比原片小 {{ savedPct(job) }}%
                </div>
              </div>
            </div>

            <!-- 操作 -->
            <div class="flex shrink-0 flex-wrap items-center gap-1.5 sm:w-[96px] sm:flex-col sm:items-stretch">
              <template v-if="job.status === 'done'">
                <button type="button" class="btn-ghost !justify-center" @click="openOutput(job.id)">
                  <Eye :size="14" />
                  预览
                </button>
                <a
                  class="btn-ghost no-underline !justify-center"
                  :href="`/api/jobs/${job.id}/download`"
                  :download="job.outputName"
                >
                  <Download :size="14" />
                  下载
                </a>
              </template>
              <button
                v-if="isActive(job)"
                type="button"
                class="btn-ghost !justify-center hover:!border-red-400/35 hover:!bg-red-500/10 hover:!text-red-200"
                @click="onCancel(job)"
              >
                <Ban :size="14" />
                取消任务
              </button>
              <button
                v-if="!isActive(job)"
                type="button"
                class="btn-ghost !justify-center"
                :class="confirmDeleteId === job.id ? '!border-red-400/45 !bg-red-500/15 !text-red-200' : 'hover:!border-red-400/30 hover:!text-red-200'"
                @click="askDelete(job)"
              >
                <Trash2 :size="14" />
                {{ confirmDeleteId === job.id ? '确认删除' : '删除' }}
              </button>
            </div>
          </div>
        </article>
      </div>
    </div>
  </div>
</template>
