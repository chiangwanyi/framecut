import { computed, reactive } from 'vue'
import { api, uploadVideo } from './lib/api'

export const MODES = ['cut', 'compress', 'jobs']

export const store = reactive({
  system: null,
  media: [],
  jobs: [],
  selectedId: null,
  mode: 'cut',
  booted: false,
  bootError: '',
  uploading: null, // { name, progress, index, total }
  modalJobId: null,
  toasts: [],
  libraryOpen: false,
  online: true,
})

export const selectedMedia = computed(() => store.media.find((m) => m.id === store.selectedId) || null)

let toastSeq = 0
export function toast(message, type = 'info', ttl = 3600) {
  const id = ++toastSeq
  store.toasts.push({ id, message, type })
  if (store.toasts.length > 4) store.toasts.shift()
  window.setTimeout(() => dismissToast(id), ttl)
}

export function dismissToast(id) {
  const i = store.toasts.findIndex((t) => t.id === id)
  if (i >= 0) store.toasts.splice(i, 1)
}

export function setMode(mode) {
  if (!MODES.includes(mode)) mode = 'cut'
  store.mode = mode
  store.libraryOpen = false
  const target = `#${mode}`
  if (window.location.hash !== target) window.history.replaceState(null, '', target)
}

export function selectMedia(id) {
  store.selectedId = id
  store.libraryOpen = false
  if (store.mode === 'jobs') setMode('cut')
}

export function openOutput(jobId) {
  store.modalJobId = jobId
}

export function closeOutput() {
  store.modalJobId = null
}

// ---------- 轮询与任务通知 ----------

let jobSnapshot = new Map()
let snapshotReady = false
let pollTimer = null
let pollRunning = false
let pollAgain = false

function activeJobCount() {
  return store.jobs.filter((j) => j.status === 'queued' || j.status === 'running').length
}

function proxyPending() {
  return store.media.some((m) => m.proxyStatus === 'processing')
}

function applyJobs(jobs) {
  const next = new Map()
  for (const job of jobs) {
    next.set(job.id, job.status)
    const prev = jobSnapshot.get(job.id)
    if (snapshotReady && prev && prev !== job.status) {
      if (job.status === 'done') {
        toast(`「${job.title}」已导出完成`, 'success', 4500)
      } else if (job.status === 'failed') {
        toast(`「${job.title}」导出失败：${job.error || '未知错误'}`, 'error', 6500)
      } else if (job.status === 'canceled' && prev !== 'canceled') {
        toast(`已取消「${job.title}」`, 'info')
      }
    }
  }
  jobSnapshot = next
  snapshotReady = true
  store.jobs = jobs
}

export async function refreshJobs() {
  const data = await api.listJobs()
  applyJobs(data.jobs || [])
}

export async function refreshMedia({ silent = false } = {}) {
  const data = await api.listMedia()
  const list = data.media || []
  store.media = list
  if (!store.selectedId || !list.some((m) => m.id === store.selectedId)) {
    store.selectedId = list[0]?.id ?? null
  }
  if (!silent) store.online = true
}

async function pollTick() {
  if (pollRunning) {
    pollAgain = true
    return
  }
  pollRunning = true
  pollAgain = false
  try {
    await refreshJobs()
    if (activeJobCount() > 0 || proxyPending()) {
      await refreshMedia({ silent: true })
    }
    store.online = true
  } catch (e) {
    store.online = false
  } finally {
    pollRunning = false
    const delay = pollAgain ? 80 : activeJobCount() > 0 ? 450 : proxyPending() ? 800 : 5000
    pollTimer = window.setTimeout(pollTick, delay)
  }
}

export function startPolling() {
  if (pollTimer) window.clearTimeout(pollTimer)
  pollTimer = window.setTimeout(pollTick, 500)
}

export function wakePolling() {
  if (pollTimer) {
    window.clearTimeout(pollTimer)
    pollTimer = window.setTimeout(pollTick, 60)
  }
}

export async function bootstrap() {
  store.bootError = ''
  try {
    const [sys, mediaRes, jobsRes] = await Promise.all([api.system(), api.listMedia(), api.listJobs()])
    store.system = sys
    const list = mediaRes.media || []
    store.media = list
    if (!store.selectedId || !list.some((m) => m.id === store.selectedId)) {
      store.selectedId = list[0]?.id ?? null
    }
    applyJobs(jobsRes.jobs || [])
    store.booted = true
    store.online = true
    startPolling()
  } catch (e) {
    store.bootError = e.message || '初始化失败'
    store.booted = true
  }
}

// ---------- 素材操作 ----------

export async function uploadFiles(fileList) {
  const files = Array.from(fileList || [])
  if (!files.length) return
  if (store.uploading) {
    toast('正在导入其他文件，请稍候', 'info')
    return
  }
  let imported = 0
  let lastId = null
  for (let i = 0; i < files.length; i++) {
    const file = files[i]
    store.uploading = { name: file.name, progress: 0, index: i + 1, total: files.length }
    try {
      const media = await uploadVideo(file, (p) => {
        if (store.uploading) store.uploading.progress = p
      })
      store.media.unshift(media)
      imported++
      lastId = media.id
      if (files.length === 1) toast(`已导入「${media.name}」`, 'success')
    } catch (e) {
      toast(`「${file.name}」导入失败：${e.message}`, 'error', 6500)
    }
  }
  store.uploading = null
  if (lastId) {
    store.selectedId = lastId
    store.libraryOpen = false
    if (store.mode === 'jobs') setMode('cut')
    if (files.length > 1 && imported > 0) toast(`已导入 ${imported} 个素材`, 'success')
    wakePolling()
  }
}

export async function removeMedia(id) {
  try {
    await api.deleteMedia(id)
    const idx = store.media.findIndex((m) => m.id === id)
    if (idx >= 0) store.media.splice(idx, 1)
    if (store.selectedId === id) store.selectedId = store.media[0]?.id ?? null
    toast('素材已移除', 'info')
    return true
  } catch (e) {
    toast(e.message, 'error', 5000)
    return false
  }
}

// ---------- 任务操作 ----------

export function registerJob(job) {
  if (!job?.id) return
  jobSnapshot.set(job.id, job.status)
  const idx = store.jobs.findIndex((j) => j.id === job.id)
  if (idx >= 0) store.jobs[idx] = job
  else store.jobs.unshift(job)
  wakePolling()
}

export async function cancelJob(id) {
  try {
    const job = await api.cancelJob(id)
    const idx = store.jobs.findIndex((j) => j.id === id)
    if (idx >= 0) store.jobs[idx] = job
    toast('已取消任务', 'info')
    wakePolling()
  } catch (e) {
    toast(e.message, 'error', 5000)
  }
}

export async function deleteJob(id) {
  try {
    await api.deleteJob(id)
    const idx = store.jobs.findIndex((j) => j.id === id)
    if (idx >= 0) store.jobs.splice(idx, 1)
    jobSnapshot.delete(id)
    if (store.modalJobId === id) closeOutput()
    toast('任务记录与输出文件已删除', 'info')
  } catch (e) {
    toast(e.message, 'error', 5000)
  }
}
