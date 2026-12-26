import { ElMessage } from 'element-plus'
import { t } from './i18n'

const BASE = '/api/v1'
const CSRF_KEY = 'kp_csrf'

/** 统一的后端错误对象。 */
export class ApiError extends Error {
  constructor(message, { status = 0, code = 'request_failed', data = null } = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.data = data
  }
}

function readCsrf() {
  try {
    return localStorage.getItem(CSRF_KEY) || ''
  } catch {
    return ''
  }
}

let csrfToken = readCsrf()
let authFailureHandler = null
let expiredNotified = false

export function getCsrfToken() {
  return csrfToken
}

export function setCsrfToken(token) {
  csrfToken = token || ''
  try {
    if (csrfToken) localStorage.setItem(CSRF_KEY, csrfToken)
    else localStorage.removeItem(CSRF_KEY)
  } catch {
    /* localStorage 不可用时仅保留内存值 */
  }
}

export function clearCsrfToken() {
  setCsrfToken('')
}

/** 由 session 注入：401 时清理并跳转登录。 */
export function setAuthFailureHandler(fn) {
  authFailureHandler = fn
}

export function buildQuery(params = {}) {
  const search = new URLSearchParams()
  Object.entries(params).forEach(([key, value]) => {
    if (value === undefined || value === null || value === '') return
    if (Array.isArray(value)) {
      value.forEach((v) => search.append(key, v))
    } else {
      search.append(key, String(value))
    }
  })
  const str = search.toString()
  return str ? `?${str}` : ''
}

function extractError(payload, status) {
  const err = payload && typeof payload === 'object' ? payload.error : null
  if (err && typeof err === 'object') {
    return {
      message: err.message || t('error.requestFailed'),
      code: err.code || `http_${status}`
    }
  }
  if (typeof err === 'string') return { message: err, code: `http_${status}` }
  return {
    message:
      status === 404
        ? t('error.notFound')
        : status === 403
          ? t('error.forbidden')
          : status === 429
            ? t('error.tooMany')
            : t('error.http', { status }),
    code: `http_${status}`
  }
}

/**
 * 底层 fetch 封装：JSON、Cookie、CSRF、错误提示、401 处理。
 * @param {string} path 以 /api/v1 为基准的路径
 */
export async function request(path, { method = 'GET', body, silent = false, headers = {} } = {}) {
  const url = path.startsWith('/api/') ? path : `${BASE}${path}`
  const opts = {
    method,
    credentials: 'include',
    headers: { Accept: 'application/json', ...headers }
  }

  const upper = method.toUpperCase()
  if (upper !== 'GET' && upper !== 'HEAD' && upper !== 'OPTIONS') {
    const token = csrfToken || readCsrf()
    if (token) opts.headers['X-CSRF-Token'] = token
  }

  if (body instanceof FormData) {
    opts.body = body
  } else if (body !== undefined) {
    opts.headers['Content-Type'] = 'application/json'
    opts.body = JSON.stringify(body)
  }

  let res
  try {
    res = await fetch(url, opts)
  } catch {
    const err = new ApiError(t('error.network'), {
      status: 0,
      code: 'network_error'
    })
    if (!silent) ElMessage.error(err.message)
    throw err
  }

  let payload = null
  const contentType = res.headers.get('content-type') || ''
  if (res.status !== 204) {
    if (contentType.includes('application/json')) {
      try {
        payload = await res.json()
      } catch {
        payload = null
      }
    } else {
      const text = await res.text()
      payload = text ? { error: { code: `http_${res.status}`, message: text } } : null
    }
  }

  if (!res.ok) {
    const { message, code } = extractError(payload, res.status)
    const err = new ApiError(message, { status: res.status, code, data: payload })

    if (res.status === 401) {
      clearCsrfToken()
      if (authFailureHandler) authFailureHandler(err)
      if (!silent && !expiredNotified) {
        expiredNotified = true
        ElMessage.warning(t('error.sessionExpired'))
      }
      throw err
    }

    // 422 校验错误可能带字段信息
    if (!silent) ElMessage.error(message)
    throw err
  }

  return payload
}

export const api = {
  get: (path, opts) => request(path, { ...opts, method: 'GET' }),
  post: (path, body, opts) => request(path, { ...opts, method: 'POST', body }),
  put: (path, body, opts) => request(path, { ...opts, method: 'PUT', body }),
  del: (path, opts) => request(path, { ...opts, method: 'DELETE' }),
  delBody: (path, body, opts) => request(path, { ...opts, method: 'DELETE', body }),
  upload: (path, formData, opts) =>
    request(path, { ...opts, method: 'POST', body: formData })
}

export default api
