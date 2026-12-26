<template>
  <el-config-provider :locale="elementLocale">
    <router-view />
  </el-config-provider>
</template>

<script setup>
// 根组件：登录页与后台外壳都由路由决定；这里同时把 Element Plus 组件
// 的语言包跟着后台语言（admin.language）切换。
import { computed, watch } from 'vue'
import { useRoute } from 'vue-router'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import enUs from 'element-plus/es/locale/lang/en'
import { useI18n } from './i18n'

const { t, lang } = useI18n()
const route = useRoute()

const elementLocale = computed(() => (lang.value === 'en' ? enUs : zhCn))

// 语言或路由变化时同步浏览器标签标题（与路由守卫里的逻辑保持一致）
watch(
  [() => route.meta.title, lang],
  () => {
    const title = route.meta && route.meta.title
    document.title = title ? `${t(title)} · Kernpad` : t('app.title')
  },
  { immediate: true }
)
</script>
