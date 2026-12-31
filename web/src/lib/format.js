export function clamp(v, min, max) {
  return Math.min(max, Math.max(min, v))
}

const pad = (n) => String(n).padStart(2, '0')

/** 将秒格式化为 mm:ss 或 h:mm:ss；ms=true 时保留一位小数。 */
export function formatClock(sec, { ms = false } = {}) {
  let value = Number(sec)
  if (!Number.isFinite(value) || value < 0) value = 0
  let totalSec
  let frac = ''
  if (ms) {
    const tenths = Math.floor(value * 10 + 1e-6)
    totalSec = Math.floor(tenths / 10)
    frac = '.' + (tenths % 10)
  } else {
    totalSec = Math.floor(value + 1e-6)
  }
  const h = Math.floor(totalSec / 3600)
  const m = Math.floor((totalSec % 3600) / 60)
  const s = totalSec % 60
  if (h > 0) return `${h}:${pad(m)}:${pad(s)}${frac}`
  return `${pad(m)}:${pad(s)}${frac}`
}

/** 时间线刻度标签：短间隔显示一位小数。 */
export function formatRuler(sec, interval) {
  return formatClock(sec, { ms: interval < 1 })
}

export function formatBytes(n) {
  const value = Number(n) || 0
  if (value < 1024) return `${Math.round(value)} B`
  const units = ['KB', 'MB', 'GB', 'TB']
  let v = value / 1024
  let i = 0
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024
    i++
  }
  return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`
}

export function bytesToMB(n) {
  return (Number(n) || 0) / (1024 * 1024)
}

export function formatBitrate(bps) {
  const v = Number(bps) || 0
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(2)} Mbps`
  if (v >= 1000) return `${Math.round(v / 1000)} kbps`
  return `${Math.round(v)} bps`
}

export function formatEta(sec) {
  const v = Number(sec) || 0
  if (v <= 0) return ''
  if (v < 1) return '即将完成'
  if (v < 60) return `约 ${Math.ceil(v)} 秒`
  const m = Math.floor(v / 60)
  const s = Math.round(v % 60)
  return `约 ${m} 分 ${s} 秒`
}

const CODEC_NAMES = {
  h264: 'H.264',
  avc: 'H.264',
  hevc: 'H.265',
  h265: 'H.265',
  vp8: 'VP8',
  vp9: 'VP9',
  av1: 'AV1',
  mpeg4: 'MPEG-4',
  mpeg2video: 'MPEG-2',
  wmv3: 'WMV',
  aac: 'AAC',
  mp3: 'MP3',
  opus: 'Opus',
  vorbis: 'Vorbis',
  ac3: 'AC-3',
  flac: 'FLAC',
  pcm_s16le: 'PCM',
}

export function codecLabel(codec) {
  if (!codec) return '—'
  const key = String(codec).toLowerCase()
  return CODEC_NAMES[key] || key.toUpperCase()
}

export function fpsText(fps) {
  const v = Number(fps)
  if (!Number.isFinite(v) || v <= 0) return '—'
  const rounded = Math.round(v)
  if (Math.abs(v - rounded) < 0.02) return `${rounded} fps`
  return `${v.toFixed(2)} fps`
}

export function formatDate(iso) {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return '—'
  const now = new Date()
  const sameDay = d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate()
  const hm = `${pad(d.getHours())}:${pad(d.getMinutes())}`
  if (sameDay) return `今天 ${hm}`
  const md = `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${hm}`
  return d.getFullYear() === now.getFullYear() ? md : `${d.getFullYear()}-${md}`
}

export function elapsedSeconds(startIso, endIso, nowMs) {
  if (!startIso) return 0
  const start = new Date(startIso).getTime()
  const end = endIso ? new Date(endIso).getTime() : nowMs
  return Math.max(0, (end - start) / 1000)
}

export function roundTo(v, step) {
  return Math.round(v / step) * step
}
