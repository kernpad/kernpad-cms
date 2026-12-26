<script setup>
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { api } from '../api'

const spec = ref(null)
const loading = ref(false)
const error = ref('')
const q = ref('')
const activeTag = ref('')

const endpoints = computed(() => {
  const paths = (spec.value && spec.value.paths) || {}
  const out = []
  for (const [path, methods] of Object.entries(paths)) {
    for (const [method, op] of Object.entries(methods)) {
      if (!op || typeof op !== 'object') continue
      out.push({
        method: method.toUpperCase(),
        path,
        summary: op.summary || op.description || '',
        tags: op.tags || ['other']
      })
    }
  }
  return out
})

const tags = computed(() => {
  const set = new Set()
  endpoints.value.forEach((e) => e.tags.forEach((t) => set.add(t)))
  return [...set].sort()
})

const filtered = computed(() => {
  const kw = q.value.trim().toLowerCase()
  return endpoints.value.filter((e) => {
    if (activeTag.value && !e.tags.includes(activeTag.value)) return false
    if (!kw) return true
    return (e.method + ' ' + e.path + ' ' + e.summary).toLowerCase().includes(kw)
  })
})

async function load() {
  loading.value = true
  error.value = ''
  try {
    spec.value = await api.get('/openapi.json')
    if (!activeTag.value && tags.value.length) activeTag.value = tags.value[0]
  } catch (e) {
    error.value = e.message || '加载失败'
  } finally {
    loading.value = false
  }
}

async function copyCurl(item) {
  const p = item.path.replace(/^\/api\/v1/, '')
  const text = `curl -H "Authorization: Bearer kp_xxx" "https://你的域名/api/v1${p}"`
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success('已复制示例')
  } catch {
    ElMessage.warning('浏览器不允许复制，请手动选择')
  }
}

function download() {
  if (!spec.value) return
  const blob = new Blob([JSON.stringify(spec.value, null, 2)], { type: 'application/json' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = 'kernpad-openapi.json'
  a.click()
  URL.revokeObjectURL(a.href)
}

onMounted(load)
</script>

<template>
  <div class="api-docs">
    <div class="page-head">
      <div>
        <h1>API 文档</h1>
        <p>完整的 OpenAPI 3 规范，可下载后导入 Postman / Apifox；示例使用 Bearer 令牌。</p>
      </div>
      <div class="head-actions">
        <el-button :loading="loading" @click="load">刷新</el-button>
        <el-button type="primary" @click="download">下载 openapi.json</el-button>
      </div>
    </div>

    <el-alert v-if="error" type="error" :closable="false" :title="error" />

    <div v-else class="kp-card api-card">
      <div class="api-summary">
        <div class="api-meta">
          <span class="api-ver">{{ (spec && spec.info && spec.info.version) || '—' }}</span>
          <span>{{ endpoints.length }} 个接口</span>
          <span>{{ tags.length }} 个分组</span>
        </div>
        <el-input v-model="q" clearable placeholder="搜索路径、方法或说明" class="api-search" />
      </div>

      <div class="api-tags">
        <el-tag
          v-for="t in tags"
          :key="t"
          :effect="activeTag === t ? 'dark' : 'plain'"
          class="api-tag"
          @click="activeTag = t"
        >{{ t }}</el-tag>
      </div>

      <div class="api-list">
        <div v-for="e in filtered" :key="e.method + e.path" class="api-row">
          <span class="api-method" :class="'m-' + e.method.toLowerCase()">{{ e.method }}</span>
          <code class="api-path">{{ e.path.replace(/^\/api\/v1/, '') || '/' }}</code>
          <span class="api-desc">{{ e.summary && !e.summary.startsWith(e.method) ? e.summary : '' }}</span>
          <el-button size="small" text @click="copyCurl(e)">curl</el-button>
        </div>
        <div v-if="!filtered.length" class="api-empty">没有匹配的接口</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.api-docs { max-width: 1080px; }
.page-head { display: flex; align-items: flex-end; justify-content: space-between; gap: 16px; margin-bottom: 16px; }
.page-head h1 { font-size: 24px; margin: 0 0 6px; }
.page-head p { margin: 0; color: var(--kp-muted); font-size: 13px; }
.head-actions { display: flex; gap: 8px; }
.api-card { padding: 18px; }
.api-summary { display: flex; justify-content: space-between; align-items: center; gap: 16px; flex-wrap: wrap; }
.api-meta { display: flex; gap: 12px; align-items: center; color: var(--kp-muted); font-size: 13px; }
.api-ver { padding: 2px 8px; border-radius: 999px; background: var(--kp-primary-soft); color: var(--kp-primary); font-weight: 600; }
.api-search { width: 280px; }
.api-tags { display: flex; flex-wrap: wrap; gap: 8px; margin: 14px 0; }
.api-tag { cursor: pointer; }
.api-list { display: flex; flex-direction: column; }
.api-row { display: grid; grid-template-columns: 64px minmax(220px, 1fr) minmax(160px, 1.2fr) 56px; gap: 12px; align-items: center; padding: 9px 4px; border-bottom: 1px solid var(--kp-line-soft); font-size: 13px; }
.api-method { text-align: center; font-weight: 700; font-size: 11px; letter-spacing: .04em; border-radius: 6px; padding: 3px 0; background: var(--kp-line-soft); }
.m-get { color: #0369a1; } .m-post { color: #15803d; } .m-put { color: #b45309; } .m-patch { color: #7c3aed; } .m-delete { color: #b91c1c; }
.api-path { font-family: var(--kp-mono); color: var(--kp-ink); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.api-desc { color: var(--kp-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.api-empty { padding: 40px; text-align: center; color: var(--kp-muted); }
@media (max-width: 720px) {
  .api-row { grid-template-columns: 56px 1fr; }
  .api-desc, .api-row .el-button { display: none; }
  .api-search { width: 100%; }
}
</style>
