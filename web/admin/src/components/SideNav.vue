<template>
  <aside class="kp-sidebar" :class="{ 'is-collapsed': navCollapsed, 'is-open': mobileOpen }">
    <div class="kp-brand">
      <BrandMark :size="34" />
      <div class="kp-brand-text">
        <strong>Kernpad</strong>
        <span>Content Studio</span>
      </div>
    </div>

    <div class="kp-sidebar-scroll">
      <template v-for="section in sections" :key="section.label">
        <div class="nav-section-label" :class="{ 'nav-quick-label': section.quick }">{{ t(section.label) }}</div>
        <el-tooltip
          v-for="item in section.items"
          :key="item.to"
          :content="t(item.label)"
          placement="right"
          :disabled="!navCollapsed"
          :show-after="120"
          :hide-after="0"
          popper-class="kp-nav-tooltip"
        >
          <router-link
            :to="item.to"
            class="nav-item"
            :class="{ active: isActive(item) }"
            :aria-label="t(item.label)"
            @click="$emit('navigate')"
          >
            <el-icon><component :is="item.icon" /></el-icon>
            <span class="nav-label">{{ t(item.label) }}</span>
          </router-link>
        </el-tooltip>
      </template>
    </div>

    <div class="kp-sidebar-foot">
      <div class="kp-sidebar-card">
        <span class="kp-dot"></span>
        <div>
          <strong>{{ t('topbar.status') }}</strong>
          <span>Kernpad {{ version || 'CMS' }}</span>
        </div>
      </div>
      <button class="kp-collapse-btn" type="button" :title="collapsed ? t('topbar.expand') : t('topbar.collapse')" @click="$emit('toggle')">
        <el-icon><component :is="collapsed ? 'DArrowRight' : 'DArrowLeft'" /></el-icon>
      </button>
    </div>
  </aside>
</template>

<script setup>
import { computed } from 'vue'
import { useRoute } from 'vue-router'
import BrandMark from './BrandMark.vue'
import { can, session } from '../session'
import { useI18n } from '../i18n'

const { t } = useI18n()

const props = defineProps({
  collapsed: { type: Boolean, default: false },
  mobileOpen: { type: Boolean, default: false }
})
defineEmits(['navigate', 'toggle'])

// 移动端抽屉始终显示完整文字，避免折叠状态把手机菜单压成只有图标
const navCollapsed = computed(() => props.collapsed && !props.mobileOpen)

const route = useRoute()
const version = computed(() => session.version)

const sections = computed(() => {
  const groups = [
    {
      label: 'nav.main',
      items: [
        { label: 'nav.center.workbench', to: '/', icon: 'Odometer', exact: true },
        { label: 'nav.center.content', to: '/content', icon: 'Document' },
        { label: 'nav.center.community', to: '/community', icon: 'ChatLineSquare' },
        { label: 'nav.center.ecosystem', to: '/ecosystem', icon: 'Shop' },
        { label: 'nav.center.system', to: '/system', icon: 'Setting' }
      ]
    },
    {
      label: 'nav.quick',
      quick: true,
      items: [
        { label: 'nav.quick.write', to: '/content/new?type=post', icon: 'EditPen', perm: 'content:create' },
        { label: 'nav.quick.media', to: '/content?section=media', icon: 'Upload', perm: 'media:manage' },
        { label: 'nav.quick.backup', to: '/system?section=ops&tab=backups', icon: 'Download', perm: 'audit:read' }
      ]
    }
  ]
  return groups
    .map((g) => ({ ...g, items: g.items.filter((it) => !it.perm || can(it.perm)) }))
    .filter((g) => g.items.length)
})

function isActive(item) {
  const path = route.path
  if (item.to.includes('?')) {
    const [targetPath, queryString] = item.to.split('?')
    if (path !== targetPath) return false
    const params = new URLSearchParams(queryString)
    for (const [key, value] of params) {
      if (String(route.query[key] ?? '') !== value) return false
    }
    return true
  }
  if (item.exact) return path === item.to
  return path === item.to || path.startsWith(`${item.to}/`)
}
</script>
