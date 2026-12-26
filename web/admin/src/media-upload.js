import api from './api'

let driverPromise = null

/**
 * 读取一次存储方式并缓存：'s3' 走浏览器直传，其余按本地 multipart 上传。
 * 失败时回退到本地，保证媒体库上传不会因为读取设置出错而整体不可用。
 */
export function getStorageDriver() {
  if (!driverPromise) {
    driverPromise = api
      .get('/settings', { silent: true })
      .then((data) => {
        const settings = (data && data.settings) || {}
        return String(settings['storage.driver'] || '').toLowerCase() === 's3' ? 's3' : 'local'
      })
      .catch(() => 'local')
  }
  return driverPromise
}

/** 设置页保存后调用，让媒体库重新读取 storage.driver。 */
export function resetStorageDriver() {
  driverPromise = null
}

/**
 * 上传单个文件，返回后端媒体对象。
 * - s3：POST /media/presign → fetch(PUT 到桶) → POST /media/commit
 * - 其他：multipart POST /media
 * 请求静默执行，失败时抛出可读的中文 Error，由调用方统一提示。
 */
export async function uploadMediaFile(file) {
  const driver = await getStorageDriver()
  if (driver === 's3') return uploadDirect(file)
  if (file.size > 8 * 1024 * 1024) return uploadChunked(file)

  const form = new FormData()
  form.append('file', file)
  return api.upload('/media', form, { silent: true })
}

const CHUNK_SIZE = 4 * 1024 * 1024
const MAX_CHUNKED_SIZE = 512 * 1024 * 1024

function chunkKey(file) {
  return `kp-chunk-upload:${file.name}:${file.size}:${file.lastModified || 0}`
}

async function uploadChunked(file) {
  if (file.size > MAX_CHUNKED_SIZE) {
    throw new Error('文件超过 512MB 上限，请先压缩后再上传')
  }
  const total = Math.ceil(file.size / CHUNK_SIZE)
  let uploadId = ''
  try { uploadId = localStorage.getItem(chunkKey(file)) || '' } catch { /* ignore */ }
  let received = new Set()
  if (uploadId) {
    try {
      const state = await api.get(`/media/upload/${encodeURIComponent(uploadId)}`, { silent: true })
      uploadId = state.upload_id || uploadId
      received = new Set(Array.isArray(state.received) ? state.received : [])
    } catch {
      uploadId = ''
      received = new Set()
    }
  }
  if (!uploadId) {
    const rand = Math.random().toString(36).slice(2, 10)
    uploadId = `c${Date.now().toString(36)}${rand}`
  }
  try { localStorage.setItem(chunkKey(file), uploadId) } catch { /* ignore */ }

  for (let index = 0; index < total; index++) {
    if (received.has(index)) continue
    const chunk = file.slice(index * CHUNK_SIZE, Math.min(file.size, (index + 1) * CHUNK_SIZE))
    const form = new FormData()
    form.append('upload_id', uploadId)
    form.append('index', String(index))
    form.append('total', String(total))
    form.append('chunk', chunk, file.name || 'chunk')
    await api.upload('/media/upload-chunk', form, { silent: true })
  }
  const media = await api.post('/media/upload-complete', {
    upload_id: uploadId,
    filename: file.name,
    alt: ''
  }, { silent: true })
  try { localStorage.removeItem(chunkKey(file)) } catch { /* ignore */ }
  return media
}

async function uploadDirect(file) {
  const type = file.type || 'application/octet-stream'
  const ticket = await api.post(
    '/media/presign',
    { name: file.name, size: file.size, type },
    { silent: true }
  )
  if (!ticket || !ticket.url || !ticket.key) {
    throw new Error('直传签名无效，请检查服务端对象存储配置')
  }

  const headers = { ...(ticket.headers || {}) }
  const hasContentType = Object.keys(headers).some((name) => name.toLowerCase() === 'content-type')
  if (!hasContentType) headers['Content-Type'] = type

  let res
  try {
    res = await fetch(ticket.url, {
      method: ticket.method || 'PUT',
      headers,
      body: file,
      // 预签名 URL 已自带鉴权，携带后台会话 cookie 会破坏签名
      credentials: 'omit'
    })
  } catch (err) {
    const reason = (err && err.message) || '网络错误'
    throw withDirectFlag(new Error(`无法连接对象存储：${reason}`))
  }

  if (!res.ok) {
    const detail = await readErrorBody(res)
    throw withDirectFlag(
      new Error(
        `对象存储上传失败（HTTP ${res.status}）${
          detail ? `：${detail}` : '，请检查桶权限与跨域（CORS）配置'
        }`
      )
    )
  }

  return api.post(
    '/media/commit',
    { key: ticket.key, name: file.name, type, size: file.size },
    { silent: true }
  )
}

function withDirectFlag(err) {
  err.direct = true
  return err
}

async function readErrorBody(res) {
  try {
    const text = (await res.text()).trim()
    if (!text) return ''
    // S3 的失败响应是 XML，取 <Message> 比整段 XML 可读
    const match = /<Message>([\s\S]*?)<\/Message>/i.exec(text)
    return (match ? match[1] : text).slice(0, 200)
  } catch {
    return ''
  }
}
