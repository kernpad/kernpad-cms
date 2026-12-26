import { createApp } from 'vue'
import ElementPlus from 'element-plus'
import * as ElementPlusIconsVue from '@element-plus/icons-vue'
import 'element-plus/dist/index.css'
import 'element-plus/theme-chalk/dark/css-vars.css'
import './styles/base.css'
import './styles/theme-dark.css'
import './styles/hub.css'
import App from './App.vue'
import router from './router'
import { setAuthFailureHandler } from './api'
import { resetSession, session } from './session'
import { initTheme } from './theme'

// 深色模式：挂载前先落 html.dark，避免首屏闪白
initTheme()

const app = createApp(App)

for (const [key, component] of Object.entries(ElementPlusIconsVue)) {
  app.component(key, component)
}

// Element Plus 的语言包由 App.vue 里的 <el-config-provider> 接管，随 admin.language 切换
app.use(ElementPlus)
app.use(router)

// 任意请求 401：清空登录态并回到登录页（保留 next）
setAuthFailureHandler(() => {
  resetSession()
  session.ready = true
  const current = router.currentRoute.value
  if (current.path !== '/login') {
    router.replace({ path: '/login', query: { next: current.fullPath } })
  }
})

app.mount('#app')
