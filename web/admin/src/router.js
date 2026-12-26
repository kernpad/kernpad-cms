import { createRouter, createWebHistory } from 'vue-router'
import { initSession, session } from './session'
import { loadLanguage, t } from './i18n'

const centerCrumb = (key) => [{ label: key }]

const routes = [
  {
    path: '/login',
    name: 'login',
    component: () => import('./views/LoginView.vue'),
    meta: { public: true, title: 'nav.login' }
  },
  {
    path: '/',
    component: () => import('./components/AppShell.vue'),
    children: [
      {
        path: '',
        name: 'workbench',
        component: () => import('./views/WorkbenchView.vue'),
        meta: { title: 'nav.center.workbench', crumb: centerCrumb('nav.center.workbench') }
      },
      {
        path: 'content',
        name: 'content',
        component: () => import('./views/ContentHubView.vue'),
        meta: { title: 'nav.center.content', crumb: centerCrumb('nav.center.content') }
      },
      {
        path: 'content/new',
        name: 'content-new',
        component: () => import('./views/ContentEditView.vue'),
        meta: {
          title: 'nav.write',
          crumb: [
            { label: 'nav.center.content', to: '/content' },
            { label: 'nav.new' }
          ]
        }
      },
      {
        path: 'content/:id',
        name: 'content-edit',
        component: () => import('./views/ContentEditView.vue'),
        meta: {
          title: 'nav.editContent',
          crumb: [
            { label: 'nav.center.content', to: '/content' },
            { label: 'nav.edit' }
          ]
        }
      },
      {
        path: 'community',
        name: 'community',
        component: () => import('./views/CommunityHubView.vue'),
        meta: { title: 'nav.center.community', crumb: centerCrumb('nav.center.community') }
      },
      {
        path: 'ecosystem',
        name: 'ecosystem',
        component: () => import('./views/EcosystemHubView.vue'),
        meta: { title: 'nav.center.ecosystem', crumb: centerCrumb('nav.center.ecosystem') }
      },
      {
        path: 'system',
        name: 'system',
        component: () => import('./views/SystemHubView.vue'),
        meta: { title: 'nav.center.system', crumb: centerCrumb('nav.center.system') }
      },
      {
        path: 'profile',
        name: 'profile',
        component: () => import('./views/ProfileView.vue'),
        meta: { title: 'nav.profile', crumb: [{ label: 'nav.center.system' }, { label: 'nav.profile' }] }
      },

      /* ---------- 旧路径兼容：合并到 5 个中心，保留原 query ---------- */
      { path: 'dashboard', redirect: (to) => ({ path: '/', query: to.query }) },
      { path: 'analytics', redirect: (to) => ({ path: '/', query: { ...to.query, section: 'analytics' } }) },
      { path: 'search-stats', redirect: (to) => ({ path: '/', query: { ...to.query, section: 'search' } }) },
      { path: 'media', redirect: (to) => ({ path: '/content', query: { ...to.query, section: 'media' } }) },
      { path: 'taxonomy', redirect: (to) => ({ path: '/content', query: { ...to.query, section: 'taxonomy' } }) },
      { path: 'comments', redirect: (to) => ({ path: '/community', query: { ...to.query, section: 'comments' } }) },
      { path: 'review', redirect: (to) => ({ path: '/community', query: { ...to.query, section: 'review' } }) },
      { path: 'appearance', redirect: (to) => ({ path: '/ecosystem', query: { ...to.query, section: 'themes' } }) },
      { path: 'plugins/market', redirect: (to) => ({ path: '/ecosystem', query: { ...to.query, section: 'market' } }) },
      { path: 'plugins', redirect: (to) => ({ path: '/ecosystem', query: { ...to.query, section: 'plugins' } }) },
      { path: 'market-center', redirect: (to) => ({ path: '/ecosystem', query: { ...to.query, section: 'center' } }) },
      { path: 'settings', redirect: (to) => ({ path: '/system', query: { ...to.query, section: 'settings' } }) },
      { path: 'users', redirect: (to) => ({ path: '/system', query: { ...to.query, section: 'users' } }) },
      { path: 'roles', redirect: (to) => ({ path: '/system', query: { ...to.query, section: 'roles' } }) },
      { path: 'passkeys', redirect: (to) => ({ path: '/system', query: { ...to.query, section: 'passkeys' } }) },
      { path: 'ops/audit', redirect: (to) => ({ path: '/system', query: { ...to.query, section: 'ops', tab: 'audit' } }) },
      { path: 'ops', redirect: (to) => ({ path: '/system', query: { ...to.query, section: 'ops' } }) },
      { path: 'security', redirect: (to) => ({ path: '/system', query: { ...to.query, section: 'security' } }) },
      { path: 'api-docs', redirect: (to) => ({ path: '/system', query: { ...to.query, section: 'api' } }) },
      { path: 'email-templates', redirect: (to) => ({ path: '/system', query: { ...to.query, section: 'email' } }) },
      {
        path: ':pathMatch(.*)*',
        name: 'not-found',
        component: () => import('./views/NotFoundView.vue'),
        meta: { title: 'nav.notFound', crumb: [{ label: '404' }] }
      }
    ]
  }
]

const router = createRouter({
  history: createWebHistory('/admin/'),
  routes,
  scrollBehavior(to, from, saved) {
    if (saved) return saved
    return { top: 0 }
  }
})

router.beforeEach(async (to) => {
  if (!session.ready) await initSession()
  // 登录后读取后台语言设置（admin.language），避免刷新后语言回退
  if (session.user) await loadLanguage().catch(() => {})
  if (to.meta.public) {
    if (session.user && to.name === 'login') {
      return typeof to.query.next === 'string' && to.query.next.startsWith('/')
        ? to.query.next
        : '/'
    }
    return true
  }
  if (!session.user) {
    return { path: '/login', query: { next: to.fullPath } }
  }
  return true
})

router.afterEach((to) => {
  const title = to.meta && to.meta.title
  document.title = title ? `${t(title)} · Kernpad` : t('app.title')
})

export default router
