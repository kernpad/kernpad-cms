<template>
  <div ref="rootRef" class="kp-notif">
    <button
      type="button"
      class="kp-icon-btn kp-notif-btn"
      :title="notificationState.unread ? t('notification.unreadTitle', { count: notificationState.unread }) : t('notification.title')"
      @click="toggle"
    >
      <el-icon><Bell /></el-icon>
      <span v-if="notificationState.unread > 0" class="kp-notif-badge">
        {{ notificationState.unread > 99 ? '99+' : notificationState.unread }}
      </span>
    </button>

    <Teleport to="body">
      <transition name="notif-pop">
        <div
          v-if="open"
          ref="panelRef"
          class="kp-notif-pop"
          :class="{ 'is-mobile': isMobile }"
          role="dialog"
          :aria-label="t('notification.title')"
        >
          <div class="kp-notif-head">
            <div class="head-title">
              {{ t('notification.title') }}
              <span v-if="notificationState.unread" class="head-count">
                {{ t('notification.unreadCount', { count: notificationState.unread }) }}
              </span>
            </div>
            <div class="head-actions">
              <button
                type="button"
                class="head-link"
                :disabled="!notificationState.unread || marking"
                @click="onReadAll"
              >
                {{ t('notification.markAllRead') }}
              </button>
              <button type="button" class="head-close" :title="t('notification.close')" @click="close">
                <el-icon><Close /></el-icon>
              </button>
            </div>
          </div>

          <div v-if="loading && !items.length" class="kp-notif-empty">{{ t('notification.loading') }}</div>
          <div v-else-if="!items.length" class="kp-notif-empty">
            <el-icon><BellFilled /></el-icon>
            <p>{{ t('notification.empty') }}</p>
          </div>
          <div v-else class="kp-notif-list">
            <button
              v-for="item in items"
              :key="item.id"
              type="button"
              class="kp-notif-item"
              :class="{ 'is-unread': !item.read }"
              @click="openItem(item)"
            >
              <span class="item-kind" :class="`tone-${kindTone(item.kind)}`">
                <el-icon><component :is="kindIcon(item.kind)" /></el-icon>
              </span>
              <span class="item-body">
                <span class="item-top">
                  <span class="item-title">{{ item.title }}</span>
                  <span class="item-time">{{ relativeTime(item.createdAt) }}</span>
                </span>
                <span v-if="item.body" class="item-desc">{{ item.body }}</span>
              </span>
              <span v-if="!item.read" class="item-dot" :title="t('notification.unreadDot')" />
            </button>
          </div>

          <div class="kp-notif-foot">{{ t('notification.footer') }}</div>
        </div>
      </transition>
    </Teleport>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  fetchNotifications,
  markAllRead,
  markRead,
  notificationState,
  refreshUnread,
  relativeTime
} from '../notifications'
import { useI18n } from '../i18n'

const { t } = useI18n()
const router = useRouter()
const rootRef = ref(null)
const panelRef = ref(null)
const open = ref(false)
const loading = ref(false)
const marking = ref(false)
const isMobile = ref(false)

const items = computed(() => notificationState.items)

const KIND_ICONS = {
  content: 'Document',
  published: 'EditPen',
  comment: 'ChatDotRound',
  backup: 'Files',
  security: 'Lock',
  job: 'Timer',
  user: 'User'
}

const KIND_TONES = {
  content: 'brand',
  published: 'success',
  comment: 'brand',
  backup: 'info',
  security: 'warning',
  job: 'info',
  user: 'brand'
}

function kindIcon(kind) {
  return KIND_ICONS[kind] || 'Bell'
}

function kindTone(kind) {
  return KIND_TONES[kind] || 'info'
}

let timer = null

async function load() {
  loading.value = true
  try {
    await fetchNotifications(20)
  } finally {
    loading.value = false
  }
}

async function toggle() {
  if (open.value) {
    close()
    return
  }
  open.value = true
  await load()
}

function close() {
  open.value = false
}

async function onReadAll() {
  if (marking.value || !notificationState.unread) return
  marking.value = true
  try {
    await markAllRead()
    ElMessage.success(t('notification.markedAllRead'))
  } catch {
    ElMessage.error(t('notification.markFailed'))
  } finally {
    marking.value = false
  }
}

function targetPath(link) {
  if (!link) return ''
  if (/^https?:\/\//i.test(link)) return link
  const path = link.startsWith('/admin') ? link.slice('/admin'.length) || '/' : link
  return path.startsWith('/') ? path : `/${path}`
}

async function openItem(item) {
  if (!item.read) {
    try {
      await markRead(item.id)
    } catch {
      /* 标记失败不阻断跳转 */
    }
  }
  const link = targetPath(item.link)
  if (!link) return
  if (/^https?:\/\//i.test(link)) {
    window.open(link, '_blank', 'noopener')
    close()
    return
  }
  close()
  router.push(link).catch(() => {
    ElMessage.warning(t('notification.linkMissing'))
  })
}

function onDocumentPointer(event) {
  if (!open.value) return
  const target = event.target
  if (panelRef.value && panelRef.value.contains(target)) return
  if (rootRef.value && rootRef.value.contains(target)) return
  close()
}

function onKeydown(event) {
  if (event.key === 'Escape' && open.value) close()
}

function onFocus() {
  if (document.visibilityState === 'visible') refreshUnread()
}

let mediaQuery = null

function onMediaChange(event) {
  isMobile.value = event.matches
}

onMounted(() => {
  refreshUnread()
  timer = window.setInterval(() => {
    if (document.visibilityState === 'visible') refreshUnread()
  }, 60000)
  window.addEventListener('focus', onFocus)
  document.addEventListener('visibilitychange', onFocus)
  document.addEventListener('pointerdown', onDocumentPointer)
  document.addEventListener('keydown', onKeydown)
  mediaQuery = window.matchMedia('(max-width: 720px)')
  isMobile.value = mediaQuery.matches
  if (typeof mediaQuery.addEventListener === 'function') {
    mediaQuery.addEventListener('change', onMediaChange)
  }
})

onBeforeUnmount(() => {
  if (timer) window.clearInterval(timer)
  window.removeEventListener('focus', onFocus)
  document.removeEventListener('visibilitychange', onFocus)
  document.removeEventListener('pointerdown', onDocumentPointer)
  document.removeEventListener('keydown', onKeydown)
  if (mediaQuery && typeof mediaQuery.removeEventListener === 'function') {
    mediaQuery.removeEventListener('change', onMediaChange)
  }
})
</script>

<style scoped>
.kp-notif {
  position: relative;
  display: inline-flex;
}

.kp-notif-btn {
  position: relative;
}

.kp-notif-badge {
  position: absolute;
  top: 2px;
  right: 1px;
  min-width: 16px;
  height: 16px;
  padding: 0 4px;
  border-radius: 999px;
  background: #dc2626;
  color: #fff;
  font-size: 10px;
  line-height: 16px;
  font-weight: 600;
  text-align: center;
  box-shadow: 0 0 0 2px var(--kp-card);
}

.kp-notif-pop {
  position: fixed;
  top: 72px;
  right: 24px;
  width: 380px;
  max-height: min(70vh, 560px);
  display: flex;
  flex-direction: column;
  background: #fff;
  border: 1px solid var(--kp-line);
  border-radius: 14px;
  box-shadow: var(--kp-shadow-lg);
  z-index: 2100;
  overflow: hidden;
}

.kp-notif-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 13px 14px 12px;
  border-bottom: 1px solid var(--kp-line-soft);
}

.head-title {
  font-size: 13.5px;
  font-weight: 650;
  color: var(--kp-ink);
  display: flex;
  align-items: center;
  gap: 8px;
}

.head-count {
  font-size: 11px;
  font-weight: 500;
  color: var(--kp-muted);
}

.head-actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.head-link {
  border: none;
  background: none;
  color: var(--kp-primary);
  font-size: 12px;
  cursor: pointer;
  padding: 3px 4px;
  border-radius: 6px;
}

.head-link:disabled {
  color: var(--kp-muted);
  cursor: not-allowed;
  opacity: 0.7;
}

.head-link:not(:disabled):hover {
  background: rgba(79, 70, 229, 0.08);
}

.head-close {
  border: none;
  background: none;
  color: var(--kp-muted);
  width: 26px;
  height: 26px;
  border-radius: 7px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
}

.head-close:hover {
  background: rgba(0, 0, 0, 0.06);
}

.kp-notif-list {
  overflow-y: auto;
  padding: 6px;
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.kp-notif-item {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  width: 100%;
  text-align: left;
  border: none;
  background: none;
  padding: 10px 9px;
  border-radius: 10px;
  cursor: pointer;
  position: relative;
  font-family: inherit;
}

.kp-notif-item:hover {
  background: #f7f7fc;
}

.kp-notif-item.is-unread {
  background: #f6f5ff;
}

.item-kind {
  flex-shrink: 0;
  width: 28px;
  height: 28px;
  border-radius: 8px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 14px;
}

.tone-brand {
  background: rgba(79, 70, 229, 0.1);
  color: var(--kp-primary);
}

.tone-success {
  background: rgba(16, 185, 129, 0.12);
  color: #059669;
}

.tone-info {
  background: rgba(107, 114, 128, 0.12);
  color: #4b5563;
}

.tone-warning {
  background: rgba(245, 158, 11, 0.14);
  color: #b45309;
}

.item-body {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.item-top {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 8px;
}

.item-title {
  font-size: 12.8px;
  color: var(--kp-ink);
  font-weight: 550;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.item-time {
  flex-shrink: 0;
  font-size: 10.5px;
  color: var(--kp-muted);
}

.item-desc {
  font-size: 11.8px;
  line-height: 1.55;
  color: var(--kp-ink-soft);
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}

.item-dot {
  position: absolute;
  top: 14px;
  right: 7px;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--kp-primary);
}

.kp-notif-empty {
  padding: 44px 20px;
  text-align: center;
  color: var(--kp-muted);
  font-size: 12.5px;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 8px;
}

.kp-notif-empty .el-icon {
  font-size: 26px;
  opacity: 0.5;
}

.kp-notif-foot {
  padding: 9px 14px;
  border-top: 1px solid var(--kp-line-soft);
  font-size: 10.8px;
  color: var(--kp-muted);
  text-align: center;
}

.notif-pop-enter-active,
.notif-pop-leave-active {
  transition: opacity 0.14s ease, transform 0.14s ease;
}

.notif-pop-enter-from,
.notif-pop-leave-to {
  opacity: 0;
  transform: translateY(-6px) scale(0.99);
}

/* 移动端：整屏抽屉 */
.kp-notif-pop.is-mobile {
  top: 0;
  right: 0;
  left: 0;
  bottom: 0;
  width: 100%;
  max-height: none;
  border-radius: 0;
  border: none;
  height: 100vh;
  height: 100dvh;
}

.kp-notif-pop.is-mobile .kp-notif-head {
  padding-top: max(14px, env(safe-area-inset-top));
}

.kp-notif-pop.is-mobile .kp-notif-list {
  flex: 1;
}

.kp-notif-pop.is-mobile .kp-notif-item {
  padding: 13px 10px;
}

.kp-notif-pop.is-mobile .item-title {
  font-size: 13.5px;
}

.kp-notif-pop.is-mobile .item-desc {
  font-size: 12.5px;
}
</style>
