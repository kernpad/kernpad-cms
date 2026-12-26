import { reactive } from 'vue'
import { api, setCsrfToken, getCsrfToken } from './api'
import { t } from './i18n'

/** 角色兜底权限：当 /me 未返回 permissions 时用于前端显隐，后端仍会二次校验。 */
const ROLE_PERMISSIONS = {
  super_admin: ['*'],
  admin: [
    'content:create',
    'content:update:any',
    'content:update:own',
    'content:publish',
    'content:submit',
    'content:approve',
    'content:delete',
    'content:purge',
    'content:read:draft',
    'user:manage',
    'settings:write',
    'theme:manage',
    'plugin:install',
    'plugin:manage',
    'audit:read',
    'media:manage',
    'backup:run',
    'comment:moderate',
    'taxonomy:manage'
  ],
  editor: [
    'content:create',
    'content:update:any',
    'content:publish',
    'content:submit',
    'content:delete',
    'content:read:draft',
    'media:manage',
    'comment:moderate',
    'taxonomy:manage'
  ],
  author: [
    'content:create',
    'content:update:own',
    'content:publish',
    'content:read:draft',
    'media:manage',
    'taxonomy:manage'
  ],
  contributor: ['content:create', 'content:update:own', 'content:read:draft', 'content:submit', 'media:manage'],
  subscriber: []
}

export const session = reactive({
  ready: false,
  loading: false,
  user: null,
  permissions: [],
  site: { title: 'Kernpad', tagline: '', url: '', installed: true },
  version: '',
  loginError: '',
  twoFactorChallenge: '',
  retryAfter: 0
})

function applyMe(data) {
  session.user = data.user || null
  session.permissions = Array.isArray(data.permissions) ? data.permissions : []
  if (data.site) session.site = { ...session.site, ...data.site }
  session.version = data.version || ''
  if (data.csrf) setCsrfToken(data.csrf)
}

/** 首次进入或刷新时拉取登录态；失败时保持未登录。 */
export async function initSession(force = false) {
  if (session.ready && !force) return session.user
  if (session.loading) return session.user
  session.loading = true
  try {
    const data = await api.get('/me', { silent: true })
    applyMe(data)
  } catch (err) {
    session.user = null
    session.permissions = []
    if (err && err.status && err.status !== 401) {
      session.loginError = err.message || t('login.error.session')
    }
  } finally {
    session.loading = false
    session.ready = true
  }
  return session.user
}

export async function login(username, password, code = '', captcha = null) {
  session.loginError = ''
  session.retryAfter = 0
  try {
    const payload = { username, password }
    if (code) {
      payload.code = code
      payload.challenge = session.twoFactorChallenge
    }
    if (captcha && captcha.id) {
      payload.captcha_id = captcha.id
      payload.captcha_code = captcha.code
    }
    const data = await api.post('/auth/login', payload, { silent: true })
    if (data && data.two_factor) {
      session.twoFactorChallenge = data.challenge || ''
      return null
    }
    session.twoFactorChallenge = ''
    if (data && data.csrf) setCsrfToken(data.csrf)
    if (data && data.user) session.user = data.user
    // 登录响应不含权限，补拉 /me
    const me = await api.get('/me', { silent: true })
    applyMe(me)
    session.ready = true
    return session.user
  } catch (err) {
    session.user = null
    if (err && err.status === 429) {
      session.retryAfter =
        (err.data && (err.data.retry_after || (err.data.error && err.data.error.retry_after))) ||
        60
      session.loginError = t('login.error.rateLimited', { seconds: session.retryAfter })
    } else if (err && err.status === 401) {
      session.loginError = t('login.error.invalid')
    } else {
      session.loginError = (err && err.message) || t('login.error.failed')
    }
    throw err
  }
}

export async function requestPasswordReset(username) {
  return api.post('/auth/forgot', { username }, { silent: true })
}

export async function logout() {  try {
    if (getCsrfToken()) await api.post('/auth/logout', undefined, { silent: true })
  } catch {
    /* 即使后端失败，本地也退出 */
  }
  resetSession()
}

export function resetSession() {
  session.user = null
  session.permissions = []
  session.ready = true
  session.loginError = ''
  setCsrfToken('')
}

function hasPermission(perm) {
  if (!perm) return true
  const list = session.permissions
  if (list.includes('*') || list.includes(perm)) return true
  const wildcard = list.find((p) => p.endsWith(':*') && perm.startsWith(p.slice(0, -1)))
  if (wildcard) return true
  if (!list.length) {
    const fallback = ROLE_PERMISSIONS[session.user && session.user.role] || []
    return fallback.includes('*') || fallback.includes(perm)
  }
  return false
}

/** 按钮/页面权限判断。 */
export function can(perm) {
  if (Array.isArray(perm)) return perm.some((p) => hasPermission(p))
  return hasPermission(perm)
}

export function isSuperAdmin() {
  return session.user && session.user.role === 'super_admin'
}

export function displayName() {
  const u = session.user
  if (!u) return t('common.guest')
  return u.display_name || u.username || t('common.user')
}

export function avatarUrl() {
  const u = session.user
  if (!u) return ''
  return u.avatar_url || ''
}
