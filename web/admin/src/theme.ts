import { reactive } from 'vue'

/** 主题偏好：浅色 / 深色 / 跟随系统。 */
export type ThemeMode = 'light' | 'dark' | 'system'
export type ResolvedTheme = 'light' | 'dark'

const STORAGE_KEY = 'kp-theme'
const MEDIA_QUERY = '(prefers-color-scheme: dark)'
const MODES: ThemeMode[] = ['light', 'dark', 'system']

const media =
  typeof window !== 'undefined' && typeof window.matchMedia === 'function'
    ? window.matchMedia(MEDIA_QUERY)
    : null

export const THEME_LABELS: Record<ThemeMode, string> = {
  light: '浅色',
  dark: '深色',
  system: '跟随系统'
}

export const THEME_ICONS: Record<ThemeMode, string> = {
  light: 'Sunny',
  dark: 'Moon',
  system: 'Monitor'
}

function readStored(): ThemeMode {
  try {
    const value = window.localStorage.getItem(STORAGE_KEY)
    if (value && (MODES as string[]).includes(value)) return value as ThemeMode
  } catch {
    /* 隐私模式下 localStorage 可能不可用 */
  }
  return 'system'
}

function prefersDark(): boolean {
  return Boolean(media && media.matches)
}

function resolve(mode: ThemeMode): ResolvedTheme {
  if (mode === 'system') return prefersDark() ? 'dark' : 'light'
  return mode
}

export const theme = reactive({
  mode: readStored() as ThemeMode,
  resolved: 'light' as ResolvedTheme
})

function apply() {
  if (typeof document === 'undefined') return
  theme.resolved = resolve(theme.mode)
  const root = document.documentElement
  root.classList.toggle('dark', theme.resolved === 'dark')
  root.dataset.theme = theme.resolved
  root.style.colorScheme = theme.resolved
  const meta = document.querySelector('meta[name="theme-color"]')
  if (meta) {
    meta.setAttribute('content', theme.resolved === 'dark' ? '#12142a' : '#f6f7fb')
  }
}

/** 切换偏好并持久化；返回实际生效的主题。 */
export function setThemeMode(mode: ThemeMode) {
  theme.mode = (MODES as string[]).includes(mode) ? mode : 'system'
  try {
    if (theme.mode === 'system') window.localStorage.removeItem(STORAGE_KEY)
    else window.localStorage.setItem(STORAGE_KEY, theme.mode)
  } catch {
    /* 忽略存储失败，本次会话内仍然生效 */
  }
  apply()
  return theme.resolved
}

/** 在三种偏好之间循环：浅色 → 深色 → 跟随系统。 */
export function cycleTheme() {
  const index = MODES.indexOf(theme.mode)
  return setThemeMode(MODES[(index + 1) % MODES.length])
}

/**
 * 应用已保存的偏好，并跟随系统外观变化。
 * 在 main.js 挂载应用前调用一次即可。
 */
export function initTheme() {
  apply()
  if (media) {
    const listener = () => {
      if (theme.mode === 'system') apply()
    }
    if (typeof media.addEventListener === 'function') media.addEventListener('change', listener)
    else if (typeof media.addListener === 'function') media.addListener(listener)
  }
  // 其他标签页切换主题时保持同步
  if (typeof window !== 'undefined') {
    window.addEventListener('storage', (event) => {
      if (event.key !== STORAGE_KEY) return
      theme.mode = readStored()
      apply()
    })
  }
}

export default theme
