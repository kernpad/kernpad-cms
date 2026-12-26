import { marked } from 'marked'
import { t } from './i18n'

marked.setOptions({ gfm: true, breaks: true })

/** YYYY-MM-DD HH:mm（本地时区）。 */
export function formatDate(value, fallback = '—') {
  if (!value) return fallback
  const d = new Date(value)
  if (Number.isNaN(d.getTime())) {
    // 兼容 "2026-01-01 12:00:00" 这类无时区格式
    const alt = new Date(String(value).replace(' ', 'T'))
    if (Number.isNaN(alt.getTime())) return fallback
    return fmt(alt)
  }
  return fmt(d)
}

function fmt(d) {
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(
    d.getMinutes()
  )}`
}

export function formatDateOnly(value, fallback = '—') {
  const s = formatDate(value, fallback)
  return s === fallback ? fallback : s.slice(0, 10)
}

/** 动态里的相对时间。 */
export function relativeTime(value) {
  if (!value) return t('time.justNow')
  const d = new Date(value)
  const time = d.getTime()
  if (Number.isNaN(time)) return formatDate(value)
  const diff = Date.now() - time
  if (diff < 0) return formatDate(value)
  const min = Math.floor(diff / 60000)
  if (min < 1) return t('time.justNow')
  if (min < 60) return t('time.minutesAgo', { count: min })
  const hour = Math.floor(min / 60)
  if (hour < 24) return t('time.hoursAgo', { count: hour })
  const day = Math.floor(hour / 24)
  if (day < 7) return t('time.daysAgo', { count: day })
  if (day < 30) return t('time.weeksAgo', { count: Math.floor(day / 7) })
  return formatDate(value).slice(0, 10)
}

export function formatBytes(bytes) {
  const n = Number(bytes)
  if (!n || n < 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.min(Math.floor(Math.log(n) / Math.log(1024)), units.length - 1)
  const val = n / Math.pow(1024, i)
  return `${val >= 100 || i === 0 ? Math.round(val) : val.toFixed(1)} ${units[i]}`
}

export function formatUptime(seconds) {
  const s = Number(seconds) || 0
  const d = Math.floor(s / 86400)
  const h = Math.floor((s % 86400) / 3600)
  const m = Math.floor((s % 3600) / 60)
  if (d > 0) return t('time.uptimeDays', { days: d, hours: h })
  if (h > 0) return t('time.uptimeHours', { hours: h, minutes: m })
  return t('time.uptimeMinutes', { minutes: m })
}

export const STATUS_MAP = {
  draft: { key: 'status.draft', cls: 'draft' },
  pending_review: { key: 'status.pendingReview', cls: 'pending_review' },
  scheduled: { key: 'status.scheduled', cls: 'scheduled' },
  published: { key: 'status.published', cls: 'published' },
  archived: { key: 'status.archived', cls: 'archived' },
  trash: { key: 'status.trash', cls: 'trash' },
  pending: { key: 'status.pending', cls: 'pending' },
  approved: { key: 'status.approved', cls: 'approved' },
  spam: { key: 'status.spam', cls: 'spam' }
}

export function statusLabel(status) {
  const item = STATUS_MAP[status]
  if (item) return t(item.key)
  return status || t('common.unknown')
}

export function statusClass(status) {
  return (STATUS_MAP[status] && STATUS_MAP[status].cls) || 'draft'
}

export const ROLE_MAP = {
  super_admin: 'role.super_admin',
  admin: 'role.admin',
  editor: 'role.editor',
  author: 'role.author',
  contributor: 'role.contributor',
  subscriber: 'role.subscriber'
}

export function roleLabel(role) {
  return ROLE_MAP[role] ? t(ROLE_MAP[role]) : role || '—'
}

export const USER_STATUS_MAP = {
  active: 'status.active',
  disabled: 'status.disabled',
  pending: 'status.pendingActivation'
}

export function renderMarkdown(source) {
  if (!source) return ''
  try {
    return marked.parse(source)
  } catch {
    return `<p>${escapeHtml(source)}</p>`
  }
}

export function escapeHtml(str) {
  return String(str || '')
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&#39;')
}

/** 英文标题转 slug；中文标题交由后端生成。 */
export function slugify(input) {
  return String(input || '')
    .toLowerCase()
    .trim()
    .replace(/['"’]/g, '')
    .replace(/[^a-z0-9\u4e00-\u9fa5]+/g, '-')
    .replace(/[\u4e00-\u9fa5]/g, '')
    .replace(/-+/g, '-')
    .replace(/^-|-$/g, '')
}

export function isSlugValid(slug) {
  return /^[\p{L}\p{N}]+(?:-[\p{L}\p{N}]+)*$/u.test(slug)
}

export function wordCount(text) {
  const s = String(text || '')
  const cjk = (s.match(/[\u4e00-\u9fa5]/g) || []).length
  const words = (s.replace(/[\u4e00-\u9fa5]/g, ' ').match(/[A-Za-z0-9_'-]+/g) || []).length
  return cjk + words
}

export function absoluteUrl(base, path) {
  const p = String(path || '')
  if (/^https?:\/\//i.test(p)) return p
  const b = String(base || '').replace(/\/+$/, '')
  if (!b) return p
  return `${b}/${p.replace(/^\/+/, '')}`
}

export function mediaUrl(url) {
  if (!url) return ''
  if (/^https?:\/\//i.test(url) || url.startsWith('data:')) return url
  return url.startsWith('/') ? url : `/${url}`
}

export function copyText(text) {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    return navigator.clipboard.writeText(text)
  }
  return new Promise((resolve, reject) => {
    try {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      document.execCommand('copy')
      document.body.removeChild(ta)
      resolve()
    } catch (e) {
      reject(e)
    }
  })
}

export function debounce(fn, wait = 300) {
  let timer = null
  return function debounced(...args) {
    clearTimeout(timer)
    timer = setTimeout(() => fn.apply(this, args), wait)
  }
}

export function humanAction(action) {
  const map = {
    create: 'action.create',
    update: 'action.update',
    delete: 'action.delete',
    publish: 'action.publish',
    unpublish: 'action.unpublish',
    login: 'action.login',
    logout: 'action.logout',
    restore: 'action.restore',
    purge: 'action.purge',
    upload: 'action.upload',
    install: 'action.install',
    enable: 'action.enable',
    disable: 'action.disable',
    login_failed: 'action.loginFailed'
  }
  return map[action] ? t(map[action]) : action || t('action.other')
}
