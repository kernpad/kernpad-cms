import { reactive } from 'vue'
import api from './api'

/** 通知中心的一条消息。 */
export interface NotificationItem {
  id: string
  kind: string
  title: string
  body: string
  link: string
  read: boolean
  createdAt: string
}

interface NotificationResponse {
  items?: NotificationItem[]
  unread?: number
}

/** 未读数在多处使用（顶栏铃铛、页面标题），因此放在模块级状态里。 */
export const notificationState = reactive({
  unread: 0,
  items: [] as NotificationItem[],
  loading: false
})

interface RawNotification {
  id?: string
  kind?: string
  title?: string
  body?: string
  link?: string
  read?: boolean
  created_at?: string
  createdAt?: string
}

function normalize(raw: RawNotification): NotificationItem {
  return {
    id: String(raw.id || ''),
    kind: String(raw.kind || 'system'),
    title: String(raw.title || ''),
    body: String(raw.body || ''),
    link: String(raw.link || ''),
    read: Boolean(raw.read),
    createdAt: String(raw.createdAt || raw.created_at || '')
  }
}

/** 拉取通知列表与未读数（limit 后端限制 1–50，默认 20）。 */
export async function fetchNotifications(limit = 20): Promise<NotificationItem[]> {
  notificationState.loading = true
  try {
    const data = (await api.get(`/notifications?limit=${limit}`, { silent: true })) as
      | NotificationResponse
      | null
    const items = Array.isArray(data?.items) ? data.items.map(normalize) : []
    notificationState.items = items
    notificationState.unread = Number(data?.unread ?? items.filter((i) => !i.read).length) || 0
    return items
  } catch {
    // 通知属于锦上添花的功能，失败时不打扰用户
    return notificationState.items
  } finally {
    notificationState.loading = false
  }
}

/** 只刷新未读数，轮询用（列表在打开面板时才加载）。 */
export async function refreshUnread(): Promise<number> {
  try {
    const data = (await api.get('/notifications?limit=1', { silent: true })) as
      | NotificationResponse
      | null
    const unread = Number(data?.unread ?? 0)
    if (Number.isFinite(unread)) notificationState.unread = unread
  } catch {
    /* 静默失败 */
  }
  return notificationState.unread
}

/** 标记单条已读，返回剩余未读数。 */
export async function markRead(id: string): Promise<number> {
  const item = notificationState.items.find((i) => i.id === id)
  if (item && item.read) return notificationState.unread
  await api.post(`/notifications/${id}/read`, undefined, { silent: true })
  if (item) item.read = true
  notificationState.unread = Math.max(0, notificationState.unread - 1)
  return notificationState.unread
}

/** 全部标为已读。 */
export async function markAllRead(): Promise<void> {
  await api.post('/notifications/read-all', undefined, { silent: true })
  notificationState.items.forEach((item) => {
    item.read = true
  })
  notificationState.unread = 0
}

/** 相对时间：刚刚 / 12 分钟前 / 3 小时前 / 昨天 09:20 / 11-28 09:20。 */
export function relativeTime(value?: string): string {
  if (!value) return ''
  const time = new Date(value)
  const ts = time.getTime()
  if (!Number.isFinite(ts)) return ''
  const diff = Date.now() - ts
  if (diff < 60 * 1000) return '刚刚'
  if (diff < 60 * 60 * 1000) return `${Math.floor(diff / 60000)} 分钟前`
  if (diff < 24 * 60 * 60 * 1000) return `${Math.floor(diff / 3600000)} 小时前`
  const pad = (n: number) => String(n).padStart(2, '0')
  const today = new Date()
  const sameDay =
    time.getFullYear() === today.getFullYear() &&
    time.getMonth() === today.getMonth() &&
    time.getDate() === today.getDate()
  if (sameDay) return `${pad(time.getHours())}:${pad(time.getMinutes())}`
  const yesterday = new Date(today.getTime() - 86400000)
  if (
    time.getFullYear() === yesterday.getFullYear() &&
    time.getMonth() === yesterday.getMonth() &&
    time.getDate() === yesterday.getDate()
  ) {
    return `昨天 ${pad(time.getHours())}:${pad(time.getMinutes())}`
  }
  return `${pad(time.getMonth() + 1)}-${pad(time.getDate())} ${pad(time.getHours())}:${pad(time.getMinutes())}`
}
