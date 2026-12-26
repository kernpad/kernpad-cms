<template>
  <div class="admin-shell">
    <a class="kp-skip-link" href="#kp-content">{{ t('a11y.skipToContent') }}</a>
    <SideNav
      :collapsed="collapsed"
      :mobile-open="mobileOpen"
      @navigate="mobileOpen = false"
      @toggle="toggleCollapse"
    />
    <div v-if="mobileOpen" class="kp-sidebar-mask" @click="mobileOpen = false"></div>

    <div class="kp-main" :class="{ 'is-collapsed': collapsed }">
      <header class="kp-topbar">
        <button class="kp-icon-btn kp-mobile-menu-btn kp-mobile-only" type="button" :title="t('topbar.openMenu')" @click="mobileOpen = true">
          <el-icon><Menu /></el-icon>
        </button>

        <nav class="kp-breadcrumb" :aria-label="t('topbar.breadcrumb')">
          <template v-for="(crumb, i) in crumbs" :key="i">
            <span v-if="i > 0" class="sep">/</span>
            <router-link v-if="crumb.to && i < crumbs.length - 1" :to="crumb.to">{{ t(crumb.label) }}</router-link>
            <span v-else class="current">{{ t(crumb.label) }}</span>
          </template>
        </nav>

        <div class="kp-topbar-spacer"></div>

        <button class="kp-search-trigger" type="button" :title="t('topbar.searchTitle')" @click="paletteOpen = true">
          <el-icon><Search /></el-icon>
          <span>{{ t('topbar.search') }}</span>
          <kbd class="kp-kbd">Ctrl K</kbd>
        </button>

        <div class="kp-topbar-actions">
          <el-tooltip :content="t('topbar.write')" placement="bottom">
            <button class="kp-icon-btn" type="button" :title="t('topbar.write')" :aria-label="t('topbar.write')" @click="router.push('/content/new?type=post')">
              <el-icon><EditPen /></el-icon>
            </button>
          </el-tooltip>
          <el-tooltip :content="t('topbar.viewSite')" placement="bottom">
            <a class="kp-icon-btn" :href="siteUrl" target="_blank" rel="noopener" :title="t('topbar.viewSite')" :aria-label="t('topbar.viewSite')">
              <el-icon><Monitor /></el-icon>
            </a>
          </el-tooltip>

          <NotificationBell />

          <el-dropdown trigger="click" placement="bottom-end" @command="onThemeCommand">
            <button
              class="kp-icon-btn"
              type="button"
              :title="t('topbar.theme', { mode: t('theme.' + theme.mode) })"
              :aria-label="t('topbar.switchTheme')"
            >
              <el-icon><component :is="THEME_ICONS[theme.mode]" /></el-icon>
            </button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item v-for="mode in THEME_MODES" :key="mode" :command="mode">
                  <el-icon><component :is="THEME_ICONS[mode]" /></el-icon>
                  <span class="theme-option">{{ t('theme.' + mode) }}</span>
                  <el-icon v-if="theme.mode === mode" class="theme-check"><Check /></el-icon>
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>

          <el-dropdown trigger="click" placement="bottom-end" @command="onUserCommand">
            <div class="kp-user-trigger" role="button" tabindex="0">
              <span class="kp-avatar">
                <img v-if="avatarSrc" :src="avatarSrc" :alt="t('topbar.avatar')" />
                <template v-else>{{ initial }}</template>
              </span>
              <div class="kp-user-meta">
                <strong>{{ displayName() }}</strong>
                <span>{{ roleLabel(session.user && session.user.role) }}</span>
              </div>
              <el-icon class="kp-user-caret"><ArrowDown /></el-icon>
            </div>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="profile">
                  <el-icon><UserFilled /></el-icon>
                  {{ t('topbar.profile') }}
                </el-dropdown-item>
                <el-dropdown-item command="site">
                  <el-icon><Monitor /></el-icon>
                  {{ t('topbar.site') }}
                </el-dropdown-item>
                <el-dropdown-item
                  v-for="item in SUPPORTED_LANGUAGES"
                  :key="item.value"
                  :command="`lang:${item.value}`"
                  :divided="item.value === SUPPORTED_LANGUAGES[0].value"
                >
                  <el-icon><ChatDotRound /></el-icon>
                  <span class="theme-option">{{ item.label }}</span>
                  <el-icon v-if="lang === item.value" class="theme-check"><Check /></el-icon>
                </el-dropdown-item>
                <el-dropdown-item command="logout" divided>
                  <el-icon><SwitchButton /></el-icon>
                  {{ t('topbar.logout') }}
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </header>

      <main id="kp-content" class="kp-content" tabindex="-1">
        <router-view v-if="allowed" v-slot="{ Component }">
          <component :is="Component" :key="route.path" />
        </router-view>
        <ForbiddenPanel v-else :perm="route.meta.perm" />
      </main>

      <nav class="kp-mobile-tabbar">
        <router-link
          v-for="tab in mobileTabs"
          :key="tab.to"
          :to="tab.to"
          class="kp-mobile-tab"
          :class="{ active: isTabActive(tab) }"
        >
          <el-icon><component :is="tab.icon" /></el-icon>
          <span>{{ t(tab.label) }}</span>
        </router-link>
      </nav>
    </div>

    <CommandPalette v-model="paletteOpen" />
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import SideNav from './SideNav.vue'
import CommandPalette from './CommandPalette.vue'
import ForbiddenPanel from './ForbiddenPanel.vue'
import NotificationBell from './NotificationBell.vue'
import { can, displayName, logout, session } from '../session'
import { roleLabel } from '../utils'
import { THEME_ICONS, setThemeMode, theme } from '../theme'
import { SUPPORTED_LANGUAGES, useI18n } from '../i18n'

const THEME_MODES = ['light', 'dark', 'system']

const { t, lang, changeLanguage } = useI18n()

const route = useRoute()
const router = useRouter()

const paletteOpen = ref(false)
const mobileOpen = ref(false)
const collapsed = ref(false)
try {
  collapsed.value = localStorage.getItem('kp_sidebar_collapsed') === '1'
} catch {
  collapsed.value = false
}

const crumbs = computed(() => {
  const meta = route.meta || {}
  if (meta.crumb && meta.crumb.length) return meta.crumb
  return [{ label: meta.title || 'nav.dashboard' }]
})

const allowed = computed(() => !route.meta.perm || can(route.meta.perm))

const siteUrl = computed(() => session.site.url || (typeof window !== 'undefined' ? window.location.origin : ''))

const avatarSrc = computed(() => {
  const u = session.user
  if (!u) return ''
  return u.avatar_url || ''
})

const initial = computed(() => {
  const name = displayName()
  return name.slice(0, 1).toUpperCase()
})

const mobileTabs = [
  { label: 'nav.center.workbench', to: '/', icon: 'Odometer' },
  { label: 'nav.center.content', to: '/content', icon: 'Document' },
  { label: 'nav.center.community', to: '/community', icon: 'ChatLineSquare' },
  { label: 'nav.center.system', to: '/system', icon: 'Setting' }
]

function isTabActive(tab) {
  if (tab.to === '/') return route.path === '/'
  return route.path === tab.to
    || route.path.startsWith(`${tab.to}/`)
    || (tab.to === '/content' && route.path.startsWith('/content'))
}

function toggleCollapse() {
  collapsed.value = !collapsed.value
  try {
    localStorage.setItem('kp_sidebar_collapsed', collapsed.value ? '1' : '0')
  } catch {
    /* ignore */
  }
}

async function onUserCommand(command) {
  if (command === 'profile') {
    router.push('/profile')
  } else if (command === 'site') {
    window.open(siteUrl.value, '_blank', 'noopener')
  } else if (command === 'logout') {
    try {
      await ElMessageBox.confirm(t('topbar.logoutMessage'), t('topbar.logoutTitle'), {
        confirmButtonText: t('topbar.logout'),
        cancelButtonText: t('common.cancel'),
        type: 'warning'
      })
    } catch {
      return
    }
    await logout()
    router.replace('/login')
  } else if (typeof command === 'string' && command.startsWith('lang:')) {
    const next = command.slice(5)
    if (next === lang.value) return
    try {
      await changeLanguage(next)
      ElMessage.success(t('topbar.languageSaved'))
    } catch (err) {
      // 语言已在本地生效，只是没能写回服务器设置
      ElMessage.warning(
        t('topbar.languageSaveFailed', { message: (err && err.message) || t('common.unknown') })
      )
    }
  }
}

function onThemeCommand(mode) {
  setThemeMode(mode)
}

function onKeydown(e) {
  if ((e.ctrlKey || e.metaKey) && (e.key === 'k' || e.key === 'K')) {
    e.preventDefault()
    paletteOpen.value = true
  }
}

watch(
  () => route.fullPath,
  () => {
    mobileOpen.value = false
  }
)

watch(mobileOpen, (open) => {
  document.body.style.overflow = open ? 'hidden' : ''
})

onMounted(() => {
  window.addEventListener('keydown', onKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onKeydown)
  document.body.style.overflow = ''
})
</script>

<style scoped>
.theme-option {
  flex: 1;
  margin-left: 8px;
}

.theme-check {
  margin-left: 12px;
  color: var(--kp-primary);
  font-size: 13px;
}
</style>
