<template>
  <div>
    <PageHeader :title="t('page.pluginMarket.title')" :description="t('page.pluginMarket.subtitle')">
      <el-button @click="$router.push('/plugins')">
        <el-icon><Back /></el-icon>
        {{ t('market.backToInstalled') }}
      </el-button>
      <el-button :loading="loading" @click="loadCatalog">
        <el-icon><Refresh /></el-icon>
        {{ t('market.refreshCatalog') }}
      </el-button>
    </PageHeader>

    <div class="market-toolbar">
      <el-radio-group v-model="source" @change="onSourceChange">
        <el-radio-button value="official">{{ t('market.source.official') }}</el-radio-button>
        <el-radio-button value="custom">{{ t('market.source.custom') }}</el-radio-button>
      </el-radio-group>
      <el-input
        v-model="keyword"
        class="market-search"
        :placeholder="t('market.searchPlaceholder')"
        clearable
      >
        <template #prefix><el-icon><Search /></el-icon></template>
      </el-input>
      <span class="market-count">共 {{ filtered.length }} 个插件</span>
    </div>

    <div v-if="source === 'custom'" class="source-panel kp-card">
      <div class="source-head">
        <div>
          <strong>自定义插件源</strong>
          <p>填写返回 Kernpad 插件目录 JSON 的地址，保存后会与官方目录合并展示。</p>
        </div>
        <el-button size="small" :loading="savingSource" @click="saveSources">保存源</el-button>
      </div>
      <div class="source-chips">
        <span v-for="(url, index) in sources" :key="url" class="source-chip">
          {{ url }}
          <button type="button" title="移除" @click="removeSource(index)">
            <el-icon><Close /></el-icon>
          </button>
        </span>
        <span v-if="!sources.length" class="source-empty">还没有配置自定义源</span>
      </div>
      <div class="source-add">
        <el-input
          v-model="newSource"
          placeholder="https://example.com/kernpad/plugins.json"
          @keyup.enter="addSource"
        />
        <el-button @click="addSource">添加</el-button>
      </div>
    </div>

    <div v-if="loading" class="plugin-grid">
      <div v-for="n in 6" :key="n" class="plugin-card market-skeleton">
        <div class="ms-head">
          <div class="ms-logo"></div>
          <div class="ms-lines">
            <div class="ms-line"></div>
            <div class="ms-line short"></div>
          </div>
        </div>
        <div class="ms-line"></div>
        <div class="ms-line short"></div>
        <div class="ms-foot"></div>
      </div>
    </div>

    <div v-else-if="filtered.length" class="plugin-grid">
      <article v-for="plugin in filtered" :key="plugin.id" class="plugin-card market-card">
        <div class="plugin-head">
          <div class="plugin-logo">{{ (plugin.name || plugin.id || 'P').slice(0, 1).toUpperCase() }}</div>
          <div class="market-head-main">
            <h4>
              {{ plugin.name || plugin.id }}
              <span v-if="plugin.verified" class="verified-badge">
                <el-icon><CircleCheckFilled /></el-icon>
                已认证
              </span>
              <span v-if="hasUpdate(plugin)" class="update-badge">{{ updateBadge(plugin) }}</span>
            </h4>
            <div class="p-meta">
              <span>{{ plugin.author || '匿名作者' }}</span>
              <span>v{{ plugin.version || '1.0.0' }}</span>
            </div>
          </div>
        </div>

        <p class="plugin-desc">{{ plugin.description || '这个插件还没有填写描述。' }}</p>

        <div class="market-meta">
          <span class="rating">
            <el-rate v-model="myScores[plugin.id]" size="small" @change="(v) => rate(plugin.id, v)" />
            <span class="rating-box">
              <span class="rating-text">{{ ratingText(plugin.id) }}</span>
              <span v-if="distRows(plugin.id).length" class="rating-bars">
                <span v-for="row in distRows(plugin.id)" :key="row.star" class="rating-bar">
                  <em>{{ row.star }}</em>
                  <i><b :style="{ width: row.pct + '%' }"></b></i>
                  <span>{{ row.count }}</span>
                </span>
              </span>
              <a v-if="ratings[plugin.id] && ratings[plugin.id].mine" class="rating-clear" @click="clearMine(plugin.id)">清除我的评分</a>
            </span>
          </span>
          <span class="downloads">
            <el-icon><Download /></el-icon>
            {{ formatDownloads(plugin.downloads) }} 次下载
          </span>
          <span class="source-tag">{{ sourceLabel(plugin) }}</span>
        </div>

        <div class="plugin-foot">
          <span class="install-state" :class="{ installed: plugin.installed }">
            <el-icon v-if="plugin.installed"><CircleCheck /></el-icon>
            {{ plugin.installed ? '已在站点中' : '尚未安装' }}
          </span>
          <el-button
            v-if="!plugin.installed"
            type="primary"
            size="small"
            :loading="installing === plugin.id"
            :disabled="upgrading === plugin.id"
            @click="install(plugin)"
          >{{ t('common.install') }}</el-button>
          <el-button
            v-else-if="hasUpdate(plugin)"
            type="primary"
            size="small"
            :loading="upgrading === plugin.id"
            :disabled="installing === plugin.id"
            @click="upgrade(plugin)"
          >
            升级
          </el-button>
          <el-button v-else size="small" disabled>已安装</el-button>
        </div>
      </article>
    </div>

    <EmptyState
      v-else
      :title="source === 'custom' ? '自定义源里还没有插件' : '没有匹配的插件'"
      :description="
        source === 'custom'
          ? '先在上方添加一个可用的插件目录地址，保存后刷新目录。'
          : '换个关键词试试，或刷新目录获取最新插件。'
      "
      :action-text="source === 'custom' ? '' : '刷新目录'"
      @action="loadCatalog"
    />
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import api from '../api'
import { session } from '../session'

const source = ref('official')
const keyword = ref('')
const catalog = ref([])
const loading = ref(true)
const installing = ref('')
const upgrading = ref('')
const ratings = ref({})
const myScores = ref({})

function ratingText(id) {
  const r = ratings.value[id]
  return r && r.count ? r.average.toFixed(1) + ' (' + r.count + ')' : '暂无评分'
}

async function loadRatings() {
  try {
    const d = await api.get('/market/ratings?kind=plugin')
    ratings.value = (d && d.items) || {}
    const mine = {}
    Object.entries(ratings.value).forEach(([k, v]) => { if (v.mine) mine[k] = v.mine })
    myScores.value = mine
  } catch (e) { /* ignore */ }
}

function distRows(id) {
  const r = ratings.value[id]
  if (!r || !r.count) return []
  const d = r.distribution || {}
  return [5, 4, 3, 2, 1].map((star) => {
    const count = Number(d[String(star)] || 0)
    return { star, count, pct: Math.round((count / r.count) * 100) }
  })
}

async function clearMine(id) {
  const uid = session.user && session.user.id
  if (!uid) return
  try {
    await api.del('/market/ratings?kind=plugin&target_id=' + encodeURIComponent(id) + '&user_id=' + encodeURIComponent(uid))
    const d = await api.get('/market/ratings?kind=plugin')
    ratings.value = (d && d.items) || {}
    delete myScores.value[id]
    ElMessage.success('已清除评分')
  } catch (e) {
    ElMessage.error(e.message || '清除失败')
  }
}

async function rate(id, score) {
  if (!score) return
  try {
    const d = await api.post('/market/ratings', { kind: 'plugin', target_id: id, score })
    ratings.value = { ...ratings.value, [id]: d.summary }
    ElMessage.success('已评分')
  } catch (e) {
    ElMessage.error(e.message || '评分失败')
  }
}
const sources = ref([])
const newSource = ref('')
const savingSource = ref(false)

const filtered = computed(() => {
  const list = catalog.value.filter((p) => {
    if (source.value === 'official') return p.source === 'official' || !p.source
    return p.source !== 'official'
  })
  const q = keyword.value.trim().toLowerCase()
  if (!q) return list
  return list.filter((p) =>
    [p.name, p.id, p.author, p.description].some((v) => String(v || '').toLowerCase().includes(q))
  )
})

function sourceLabel(plugin) {
  if (!plugin.source || plugin.source === 'official') return '官方'
  return String(plugin.source).replace(/^https?:\/\//, '')
}

/**
 * 优先用后端返回的 has_update；目录没带该字段时回退到版本号比较，
 * 且必须已安装，避免把未安装的插件误标成“有更新”。
 */
function hasUpdate(plugin) {
  if (!plugin.installed) return false
  if (typeof plugin.has_update === 'boolean') return plugin.has_update
  const installed = String(plugin.installed_version || '').trim()
  const latest = String(plugin.version || '').trim()
  return !!installed && !!latest && installed !== latest
}

/** 徽标文案：有已安装版本时给出完整的「旧 → 新」。 */
function updateBadge(plugin) {
  const from = String(plugin.installed_version || '').trim()
  const to = String(plugin.version || '').trim()
  return from ? `有更新 v${from} → v${to}` : `有更新 → v${to}`
}

function formatDownloads(value) {
  const n = Number(value || 0)
  if (n >= 1000000) return `${(n / 1000000).toFixed(1)}M`
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`
  return String(n)
}

async function loadCatalog() {
  loading.value = true
  try {
    const data = await api.get('/plugins/catalog')
    catalog.value = (data && data.items) || []
  } catch {
    catalog.value = []
  } finally {
    loading.value = false
  }
}

async function loadSources() {
  try {
    const data = await api.get('/plugins/sources')
    sources.value = (data && data.urls) || []
  } catch {
    sources.value = []
  }
}

function onSourceChange() {
  if (source.value === 'custom') loadSources()
}

function addSource() {
  const url = newSource.value.trim()
  if (!url) return
  if (!/^https?:\/\/\S+$/i.test(url)) {
    ElMessage.warning('插件源地址需以 http:// 或 https:// 开头')
    return
  }
  if (sources.value.includes(url)) {
    ElMessage.info('这个源已经在列表里了')
    return
  }
  sources.value.push(url)
  newSource.value = ''
}

function removeSource(index) {
  sources.value.splice(index, 1)
}

async function saveSources() {
  savingSource.value = true
  try {
    await api.put('/plugins/sources', { urls: sources.value })
    ElMessage.success('插件源已保存')
    await loadCatalog()
  } catch {
    /* api 已提示 */
  } finally {
    savingSource.value = false
  }
}

async function install(plugin) {
  if (installing.value || upgrading.value) return
  installing.value = plugin.id
  try {
    await api.post(`/plugins/catalog/${plugin.id}/install`)
    plugin.installed = true
    plugin.installed_version = plugin.version
    plugin.has_update = false
    ElMessage.success(`「${plugin.name || plugin.id}」安装成功，可到插件页启用`)
  } catch {
    /* api 已提示 */
  } finally {
    installing.value = ''
  }
}

/** 市场一键升级：走 catalog upgrade，成功后整表刷新拿最新的 has_update。 */
async function upgrade(plugin) {
  if (upgrading.value || installing.value) return
  upgrading.value = plugin.id
  try {
    // silent: 409 version_not_newer / 422 签名或包无效需要原样展示后端文案
    const data = await api.post(`/plugins/catalog/${plugin.id}/upgrade`, undefined, { silent: true })
    const from = (data && data.from_version) || plugin.installed_version || ''
    const to = (data && (data.version || (data.plugin && data.plugin.version))) || plugin.version || ''
    ElMessage.success(`已从 ${from} 升级到 ${to}`)
    await loadCatalog()
  } catch (err) {
    ElMessage.error((err && err.message) || '升级失败，请稍后重试')
  } finally {
    upgrading.value = ''
  }
}

onMounted(() => {
  loadCatalog()
  loadSources()
  loadRatings()
})
</script>

<style scoped>
.market-toolbar {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
  margin-bottom: 16px;
}

.market-search {
  width: 300px;
  max-width: 100%;
}

.market-count {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
}

.source-panel {
  padding: 16px 18px;
  margin-bottom: 16px;
}

.source-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.source-head strong {
  font-size: 12.5px;
  color: #1f2340;
}

.source-head p {
  margin: 4px 0 0;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
  line-height: 1.6;
}

.source-chips {
  display: flex;
  gap: 7px;
  flex-wrap: wrap;
  margin: 12px 0 10px;
}

.source-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  background: #eef2ff;
  color: #4338ca;
  font-family: var(--kp-mono, ui-monospace, monospace);
  font-size: 10.5px;
  border-radius: 7px;
  padding: 5px 8px;
  max-width: 100%;
  word-break: break-all;
}

.source-chip button {
  border: none;
  background: none;
  color: #818cf8;
  cursor: pointer;
  display: inline-flex;
  padding: 0;
}

.source-chip button:hover {
  color: #4338ca;
}

.source-empty {
  font-size: 11.5px;
  color: #b0b4c4;
  padding: 5px 0;
}

.source-add {
  display: flex;
  gap: 8px;
}

.source-add .el-input {
  max-width: 460px;
}

.market-head-main {
  min-width: 0;
  flex: 1;
}

.market-meta {
  display: flex;
  align-items: center;
  gap: 10px;
  font-size: 11px;
  color: var(--kp-muted, #6b7280);
}

.downloads {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.source-tag {
  background: #f6f7fb;
  border-radius: 5px;
  padding: 2px 6px;
  max-width: 160px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.install-state {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11px;
  color: var(--kp-muted, #6b7280);
}

.update-badge {
  display: inline-flex;
  align-items: center;
  background: #fef3c7;
  color: #b45309;
  font-size: 10px;
  font-weight: 600;
  padding: 2px 6px;
  border-radius: 5px;
}

.install-state.installed {
  color: #059669;
}

.market-skeleton {
  min-height: 190px;
}

.ms-head {
  display: flex;
  gap: 12px;
}

.ms-logo {
  width: 42px;
  height: 42px;
  border-radius: 11px;
  background: #f2f3f9;
}

.ms-lines {
  flex: 1;
  display: grid;
  gap: 7px;
  padding-top: 4px;
}

.ms-line {
  height: 10px;
  border-radius: 5px;
  background: #f2f3f9;
}

.ms-line.short {
  width: 55%;
}

.ms-foot {
  height: 30px;
  border-top: 1px solid #f5f5fa;
  margin-top: auto;
}

@media (max-width: 720px) {
  .plugin-foot {
    flex-wrap: wrap;
    row-gap: 8px;
  }

  /* 窄屏下按钮单独换行并靠右，避免和安装状态挤在同一行 */
  .plugin-foot .el-button {
    margin-left: auto;
  }

  .market-toolbar {
    gap: 10px;
  }
}

@media (max-width: 640px) {
  .market-search {
    width: 100%;
    order: 3;
  }

  .market-count {
    margin-left: 0;
  }

  .source-add {
    flex-direction: column;
  }

  .source-add .el-input {
    max-width: none;
  }
}
.rating { display: inline-flex; align-items: center; gap: 6px; }
.rating-text { color: var(--kp-muted); font-size: 12px; }
.rating-box { display: inline-flex; flex-direction: column; gap: 2px; }
.rating-bars { display: flex; flex-direction: column; gap: 1px; }
.rating-bar { display: flex; align-items: center; gap: 4px; font-size: 10px; color: var(--kp-muted); }
.rating-bar em { width: 8px; font-style: normal; }
.rating-bar i { width: 54px; height: 4px; border-radius: 2px; background: var(--kp-line-soft); overflow: hidden; display: inline-block; }
.rating-bar i b { display: block; height: 100%; background: #f0a020; }
.rating-clear { font-size: 11px; color: var(--kp-primary); cursor: pointer; }
</style>
