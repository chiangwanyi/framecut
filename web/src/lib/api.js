async function request(path, { method = 'GET', body } = {}) {
  const opts = { method, headers: {} }
  if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json'
    opts.body = JSON.stringify(body)
  }
  let res
  try {
    res = await fetch(path, opts)
  } catch (e) {
    throw new Error('无法连接本地服务，请确认 FrameCut 仍在运行')
  }
  const text = await res.text()
  let data = null
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      data = null
    }
  }
  if (!res.ok) {
    throw new Error(data?.error || `请求失败（${res.status}）`)
  }
  return data
}

export const api = {
  system: () => request('/api/system'),
  listMedia: () => request('/api/media'),
  deleteMedia: (id) => request(`/api/media/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  roughCut: (payload) => request('/api/roughcut/export', { method: 'POST', body: payload }),
  compress: (payload) => request('/api/compress', { method: 'POST', body: payload }),
  listJobs: () => request('/api/jobs'),
  cancelJob: (id) => request(`/api/jobs/${encodeURIComponent(id)}/cancel`, { method: 'POST' }),
  deleteJob: (id) => request(`/api/jobs/${encodeURIComponent(id)}`, { method: 'DELETE' }),
}

/** 使用 XHR 上传以获得真实的上传进度。 */
export function uploadVideo(file, onProgress) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', '/api/media/upload')
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && typeof onProgress === 'function') {
        onProgress(Math.min(99, Math.round((e.loaded / e.total) * 100)))
      }
    }
    xhr.onload = () => {
      let data = null
      try {
        data = JSON.parse(xhr.responseText || 'null')
      } catch {
        data = null
      }
      if (xhr.status >= 200 && xhr.status < 300 && data?.id) {
        if (typeof onProgress === 'function') onProgress(100)
        resolve(data)
      } else {
        reject(new Error(data?.error || `导入失败（${xhr.status}）`))
      }
    }
    xhr.onerror = () => reject(new Error('网络中断，上传失败'))
    xhr.onabort = () => reject(new Error('上传已取消'))
    const form = new FormData()
    form.append('file', file, file.name)
    xhr.send(form)
  })
}
