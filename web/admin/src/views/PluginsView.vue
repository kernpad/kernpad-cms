<template>
  <div>
    <PageHeader :title="t('page.plugins.title')" :description="t('page.plugins.subtitle')">
      <el-button @click="$router.push('/plugins/market')">
        <el-icon><Shop /></el-icon>
        {{ t('nav.pluginMarket') }}
      </el-button>
      <el-button @click="openUpdates">
        <el-icon><Timer /></el-icon>
        更新记录
      </el-button>
      <el-button :loading="checking" @click="checkUpdates">
        <el-icon><Refresh /></el-icon>
        检查更新
      </el-button>
      <el-button type="primary" :loading="installing" @click="pickPackage">
        <el-icon><Upload /></el-icon>
        {{ t('plugins.installLocal') }}
      </el-button>
    </PageHeader>

    <input ref="fileInput" type="file" accept=".kpkg" hidden @change="installPackage" />
    <input ref="upgradeInput" type="file" accept=".kpkg" hidden @change="upgradePackage" />

    <div class="trust-card kp-card">
      <div class="trust-text">
        <strong>插件签名</strong>
        <p>配置 Ed25519 公钥后，市场与本地安装都会校验 .kpkg 包的签名；未签名的包仍可安装，但不会显示“已认证”。</p>
      </div>
      <el-button size="small" :loading="savingKey" @click="openTrustKey">
        {{ trustKey ? t('plugins.changeKey') : t('plugins.setKey') }}
      </el-button>
    </div>
    <el-dialog v-model="keyDialog" title="插件签名公钥" width="480px">
      <p class="trust-hint">
        填入发布者的 Ed25519 公钥（64 位 hex）。配置后，只有签名匹配的 .kpkg 会显示“已认证”；签名不匹配的包会被拒绝安装。留空表示关闭签名校验。
      </p>
      <el-input v-model="keyInput" type="textarea" :rows="3" placeholder="例如 3f2a…（留空关闭校验）" />
      <template #footer>
        <el-button @click="keyDialog = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="savingKey" @click="saveTrustKey">{{ t('common.save') }}</el-button>
      </template>
    </el-dialog>

    <div class="plugin-stats">
      <div class="stat-chip">
        <span class="dot ok"></span>
        {{ t('plugins.stats.installed') }} <strong>{{ items.length }}</strong>
      </div>
      <div class="stat-chip">
        <span class="dot on"></span>{{ t('common.enabled') }}<strong>{{ enabledCount }}</strong>
      </div>
      <div class="stat-chip">
        <span class="dot off"></span>{{ t('common.disabled') }}<strong>{{ items.length - enabledCount }}</strong>
      </div>
      <div v-if="faultCount" class="stat-chip warn">
        <span class="dot warn"></span>
        {{ t('plugins.stats.fault') }} <strong>{{ faultCount }}</strong>
      </div>
      <span class="stats-tip">
        {{ t('plugins.hint') }}
      </span>
    </div>

    <div v-if="loading" class="plugin-grid">
      <div v-for="n in 3" :key="n" class="plugin-card plugin-skeleton">
        <div class="ps-head">
          <div class="ps-logo"></div>
          <div class="ps-lines">
            <div class="ps-line"></div>
            <div class="ps-line short"></div>
          </div>
        </div>
        <div class="ps-line"></div>
        <div class="ps-line short"></div>
      </div>
    </div>

    <div v-else-if="items.length" class="plugin-grid">
      <article v-for="plugin in items" :key="plugin.id" class="plugin-card">
        <div class="plugin-head">
          <div class="plugin-logo">{{ (plugin.name || plugin.id || 'P').slice(0, 1).toUpperCase() }}</div>
          <div class="p-head-main">
            <h4>
              {{ plugin.name || plugin.id }}
              <span class="p-version">v{{ plugin.version || '1.0.0' }}</span>
              <el-tag
                v-if="compatMap[plugin.id]"
                size="small"
                :type="compatMap[plugin.id].compatible ? 'success' : 'warning'"
                :title="compatMap[plugin.id].reason || ''"
              >
                {{ compatMap[plugin.id].compatible ? '可更新 v' + compatMap[plugin.id].to : '不兼容' }}
              </el-tag>
              <span v-if="backupLabel(plugin)" class="p-backup">{{ backupLabel(plugin) }}</span>
            </h4>
            <div class="p-meta">
              <span>{{ plugin.author || t('plugins.unknownAuthor') }}</span>
              <span class="p-id">{{ plugin.id }}</span>
            </div>
          </div>
          <span class="status-pill" :class="plugin.enabled ? 'published' : 'draft'">
            {{ plugin.enabled ? t('plugins.stats.enabled') : t('plugins.stats.disabled') }}
          </span>
        </div>

        <p class="plugin-desc">{{ plugin.description || t('plugins.noDesc') }}</p>

        <div v-if="plugin.last_error || (plugin.faults && plugin.faults.length)" class="plugin-error">
          <el-icon><WarningFilled /></el-icon>
          <div>
            <strong>{{ t('plugins.faultTitle') }}</strong>
            <p>{{ plugin.last_error || plugin.faults.join('；') }}</p>
          </div>
        </div>

        <div v-if="plugin.hooks && plugin.hooks.length" class="plugin-hooks">
          <span class="hooks-label">{{ t('plugins.hooks') }}</span>
          <span v-for="hook in plugin.hooks.slice(0, 4)" :key="hook" class="hook-tag">{{ hook }}</span>
          <span v-if="plugin.hooks.length > 4" class="hook-tag more">+{{ plugin.hooks.length - 4 }}</span>
        </div>

        <div class="plugin-foot">
          <span class="p-state">
            <span class="state-dot" :class="{ on: plugin.enabled }"></span>
            {{ plugin.enabled ? t('plugins.running') : t('plugins.notLoaded') }}
          </span>
          <div class="plugin-actions">
            <el-button
              size="small"
              :loading="busy === `upgrade-${plugin.id}`"
              :disabled="busy === `rollback-${plugin.id}`"
              @click="pickUpgrade(plugin)"
            >
              {{ t('plugins.upgrade') }}
            </el-button>
            <el-button
              v-if="plugin.has_backup && plugin.backup_version"
              size="small"
              :loading="busy === `rollback-${plugin.id}`"
              :disabled="busy === `upgrade-${plugin.id}`"
              @click="rollback(plugin)"
            >
              {{ t('plugins.rollbackTo', { version: plugin.backup_version }) }}
            </el-button>
            <el-button size="small" @click="showLogs(plugin)">{{ t('plugins.logs.button') }}</el-button>
            <el-button
              size="small"
              :type="plugin.enabled ? 'default' : 'primary'"
              plain
              :loading="busy === `toggle-${plugin.id}`"
              :disabled="transferring(plugin)"
              @click="toggle(plugin)"
            >
              {{ plugin.enabled ? t('common.disable') : t('common.enable') }}
            </el-button>
            <el-button
              size="small"
              type="danger"
              plain
              :loading="busy === `remove-${plugin.id}`"
              :disabled="transferring(plugin)"
              @click="remove(plugin)"
            >{{ t('common.uninstall') }}</el-button>
          </div>
        </div>
      </article>
    </div>

    <EmptyState
      v-else
      :title="t('plugins.empty.title')"
      :description="t('plugins.empty.desc')"
      :action-text="t('plugins.empty.action')"
      @action="$router.push('/plugins/market')"
    />

    <el-drawer v-model="logsOpen" :title="t('plugins.logs.title', { name: logsTitle })" size="620px" destroy-on-close>
      <div v-if="logsLoading" class="logs-loading">
        <el-skeleton :rows="6" animated />
      </div>
      <template v-else>
        <div v-if="!logs.length" class="logs-empty">{{ t('plugins.logs.empty') }}</div>
        <div v-else class="log-view">
          <div v-for="(line, index) in logs" :key="index" class="log-line">
            <span class="ln">{{ index + 1 }}</span>
            <span class="lt">{{ line }}</span>
          </div>
        </div>
      </template>
      <template #footer>
        <div class="drawer-foot">
          <el-button @click="loadLogs" :loading="logsLoading">{{ t('common.refresh') }}</el-button>
          <el-button @click="logsOpen = false">{{ t('common.close') }}</el-button>
        </div>
      </template>
    </el-drawer>

    <el-drawer v-model="updatesOpen" title="自动更新记录" size="560px">
      <div class="update-filter">
        <el-radio-group v-model="updateFilter" size="small" @change="loadUpdates">
          <el-radio-button value="all">全部</el-radio-button>
          <el-radio-button value="success">成功</el-radio-button>
          <el-radio-button value="failed">失败</el-radio-button>
          <el-radio-button value="rollback">回滚</el-radio-button>
          <el-radio-button value="skipped">跳过</el-radio-button>
        </el-radio-group>
      </div>
      <div v-loading="updatesLoading" class="update-list">
        <div v-for="row in updates" :key="row.id" class="update-row">
          <div class="update-top">
            <span class="update-plugin">{{ row.object_id }}</span>
            <el-tag size="small" :type="updateTagType(row)">{{ updateTagText(row) }}</el-tag>
            <span class="update-time">{{ formatTime(row.created_at) }}</span>
          </div>
          <p class="update-detail">{{ row.detail || '—' }}</p>
        </div>
        <EmptyState v-if="!updatesLoading && !updates.length" title="还没有自动更新记录" description="开启「自动更新插件」并等待下一次检查后，这里会出现记录。" />
      </div>
      <template #footer>
        <div class="drawer-foot">
          <div v-if="progress.running" class="update-progress">
            <el-progress :percentage="progressPct" :stroke-width="8" />
            <div class="muted small">{{ progress.done }}/{{ progress.total }} · 正在处理 {{ progress.current || '…' }}</div>
          </div>
          <el-button @click="exportUpdates">导出 CSV</el-button>
          <el-button type="primary" :loading="runningUpdate" :disabled="progress.running" @click="runUpdateNow">立即执行</el-button>
          <el-button :loading="updatesLoading" @click="loadUpdates">{{ t('common.refresh') }}</el-button>
          <el-button @click="updatesOpen = false">{{ t('common.close') }}</el-button>
        </div>
      </template>
    </el-drawer>
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import api from '../api'

const items = ref([])
const updatesOpen = ref(false)
const updatesLoading = ref(false)
const updates = ref([])
const updateFilter = ref('all')
const compatMap = ref({})
const runningUpdate = ref(false)

async function runUpdateNow() {
  try {
    await ElMessageBox.confirm('立即执行一次自动更新检查并升级？', '自动更新', {
      type: 'warning',
      confirmButtonText: '执行',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  runningUpdate.value = true
  try {
    await api.post('/plugins/autoupdate/run?async=1')
    openProgressStream()
  } catch (e) {
    runningUpdate.value = false
    ElMessage.error(e.response?.data?.message || '执行失败')
  }
}

const progress = ref({ running: false, total: 0, done: 0, current: '' })
const progressPct = computed(() => {
  const t = progress.value.total || 0
  return t ? Math.round(((progress.value.done || 0) / t) * 100) : 0
})

let progressStream = null

function openProgressStream() {
  if (progressStream) progressStream.close()
  progressStream = new EventSource('/api/v1/plugins/autoupdate/stream')
  progressStream.onmessage = (ev) => {
    try {
      progress.value = JSON.parse(ev.data)
    } catch {
      return
    }
    if (!progress.value.running) {
      progressStream.close()
      progressStream = null
      finishUpdate()
    }
  }
  progressStream.onerror = () => {
    if (progressStream) {
      progressStream.close()
      progressStream = null
    }
    finishUpdate()
  }
}

async function finishUpdate() {
  runningUpdate.value = false
  progress.value = { ...progress.value, running: false }
  ElMessage.success('自动更新已结束')
  await loadUpdates()
  await loadCompat()
}
async function loadCompat() {
  try {
    const d = await api.get('/plugins/autoupdate/check?all=1')
    const map = {}
    for (const c of d.candidates || []) map[c.id] = c
    compatMap.value = map
  } catch (e) {
    compatMap.value = {}
  }
}

function exportUpdates() {
  const q = updateFilter.value === 'all' ? '' : `?action=${updateFilter.value}`
  window.open('/api/v1/plugins/updates/export.csv' + q, '_blank')
}

function updateTagType(row) {
  if (row.action.endsWith('.rollback')) return 'warning'
  if (row.action.endsWith('.skipped')) return 'info'
  if (row.action.endsWith('.failed')) return 'danger'
  return 'success'
}

function updateTagText(row) {
  if (row.action.endsWith('.rollback')) return '已回滚'
  if (row.action.endsWith('.skipped')) return '已跳过'
  if (row.action.endsWith('.failed')) return '失败'
  return '成功'
}

function formatTime(v) {
  if (!v) return ''
  return String(v).replace('T', ' ').slice(0, 16)
}

const checking = ref(false)

async function checkUpdates() {
  checking.value = true
  try {
    const data = await api.get('/plugins/autoupdate/check')
    const list = data.candidates || []
    if (!list.length) {
      ElMessage.info(data.enabled ? '所有插件都是最新版本' : '没有可更新的插件（自动更新未开启）')
      return
    }
    const text = list
      .map((c) => {
        const note = c.compatible === false ? `（${c.reason || '需 Kernpad ' + (c.requires || '?')}，将跳过）` : ''
        return `${c.name || c.id}：${c.from || '?'} → ${c.to}${note}`
      })
      .join('\n')
    await ElMessageBox.alert(text, `演练结果：${list.length} 个可更新`, {
      confirmButtonText: '知道了',
      customClass: 'pre-wrap-box',
    })
  } catch (e) {
    ElMessage.error(e.response?.data?.message || '检查更新失败')
  } finally {
    checking.value = false
  }
}

function openUpdates() {
  updatesOpen.value = true
  loadUpdates()
}

async function loadUpdates() {
  updatesLoading.value = true
  try {
    const q = updateFilter.value === 'all' ? '' : `?action=${updateFilter.value}`
    const d = await api.get('/plugins/updates' + q)
    updates.value = (d && d.items) || []
  } catch (e) {
    updates.value = []
  } finally {
    updatesLoading.value = false
  }
}
const loading = ref(true)
const installing = ref(false)
const busy = ref('')
const fileInput = ref(null)
const upgradeInput = ref(null)
const upgradeTarget = ref(null)
const logsOpen = ref(false)
const logsLoading = ref(false)
const logs = ref([])
const logsTitle = ref('')
const logsPlugin = ref('')

const enabledCount = computed(() => items.value.filter((p) => p.enabled).length)
const faultCount = computed(
  () => items.value.filter((p) => p.last_error || (p.faults && p.faults.length)).length
)

async function load() {
  loading.value = true
  try {
    const data = await api.get('/plugins')
    items.value = (data && data.items) || []
  } catch {
    items.value = []
  } finally {
    loading.value = false
  }
}

function pickPackage() {
  fileInput.value?.click()
}

async function installPackage(event) {
  const file = event.target.files && event.target.files[0]
  event.target.value = ''
  if (!file) return
  if (!file.name.toLowerCase().endsWith('.kpkg')) {
    ElMessage.warning('请选择 .kpkg 格式的插件包')
    return
  }
  installing.value = true
  try {
    const form = new FormData()
    form.append('file', file)
    await api.upload('/plugins/install', form)
    ElMessage.success(`插件「${file.name}」安装成功`)
    await load()
  } catch {
    /* api 已提示 */
  } finally {
    installing.value = false
  }
}

/** 升级/回滚进行中：同一插件的两个动作互斥，避免重复提交。 */
function transferring(plugin) {
  return busy.value === `upgrade-${plugin.id}` || busy.value === `rollback-${plugin.id}`
}

/**
 * 版本行里的回滚链：backup_versions 最多展示 3 个（后端已按最新在前排序）；
 * 只有旧接口的 backup_version 时退化成单点提示，两者都没有则不显示。
 */
function backupLabel(plugin) {
  const list = Array.isArray(plugin.backup_versions) ? plugin.backup_versions : []
  const versions = list.map((v) => String(v || '').trim()).filter(Boolean).slice(0, 3)
  if (versions.length) return `可回滚：${versions.map((v) => `v${v}`).join(' · ')}`
  const single = String(plugin.backup_version || '').trim()
  return plugin.has_backup && single ? `可回滚：v${single}` : ''
}

function pickUpgrade(plugin) {
  if (transferring(plugin)) return
  upgradeTarget.value = plugin
  const input = upgradeInput.value
  if (!input) return
  input.value = ''
  input.click()
}

async function upgradePackage(event) {
  const file = event.target.files && event.target.files[0]
  event.target.value = ''
  const plugin = upgradeTarget.value
  upgradeTarget.value = null
  if (!file || !plugin) return
  if (!file.name.toLowerCase().endsWith('.kpkg')) {
    ElMessage.warning('请选择 .kpkg 格式的插件包')
    return
  }
  busy.value = `upgrade-${plugin.id}`
  try {
    const form = new FormData()
    form.append('file', file)
    // silent: 409/422 需要原样展示后端 message，不用通用失败文案
    const data = await api.upload('/plugins/upgrade', form, { silent: true })
    const from = (data && data.from_version) || plugin.version || ''
    const to = (data && (data.version || (data.plugin && data.plugin.version))) || '新版本'
    ElMessage.success(`已从 ${from} 升级到 ${to}`)
    await load()
  } catch (err) {
    ElMessage.error((err && err.message) || '升级失败，请检查插件包后重试')
  } finally {
    busy.value = ''
  }
}

async function rollback(plugin) {
  if (transferring(plugin)) return
  const target = plugin.backup_version
  const current = plugin.version ? ` v${plugin.version}` : ''
  try {
    await ElMessageBox.confirm(
      `回滚「${plugin.name || plugin.id}」到 v${target}？站点会用上一版本的插件文件恢复，当前版本${current} 的文件会被覆盖。`,
      '回滚插件',
      { confirmButtonText: '回滚', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  busy.value = `rollback-${plugin.id}`
  try {
    const data = await api.post(`/plugins/${plugin.id}/rollback`, undefined, { silent: true })
    const version = (data && (data.version || (data.plugin && data.plugin.version))) || target
    ElMessage.success(`已回滚到 v${version}`)
    await load()
  } catch (err) {
    ElMessage.error((err && err.message) || '回滚失败，请稍后重试')
  } finally {
    busy.value = ''
  }
}

async function toggle(plugin) {
  busy.value = `toggle-${plugin.id}`
  try {
    await api.post(`/plugins/${plugin.id}/${plugin.enabled ? 'disable' : 'enable'}`)
    ElMessage.success(plugin.enabled ? '插件已停用' : '插件已启用')
    await load()
  } catch {
    /* api 已提示 */
  } finally {
    busy.value = ''
  }
}

async function remove(plugin) {
  try {
    await ElMessageBox.confirm(
      `卸载插件「${plugin.name || plugin.id}」？插件文件会从站点移除，配置可能需要手动清理。`,
      '卸载插件',
      { confirmButtonText: '卸载', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  busy.value = `remove-${plugin.id}`
  try {
    await api.del(`/plugins/${plugin.id}`)
    ElMessage.success('插件已卸载')
    await load()
  } catch {
    /* api 已提示 */
  } finally {
    busy.value = ''
  }
}

function showLogs(plugin) {
  logsPlugin.value = plugin.id
  logsTitle.value = plugin.name || plugin.id
  logs.value = []
  logsOpen.value = true
  loadLogs()
}

async function loadLogs() {
  if (!logsPlugin.value) return
  logsLoading.value = true
  try {
    const data = await api.get(`/plugins/${logsPlugin.value}/logs`)
    logs.value = Array.isArray(data) ? data : (data && data.items) || []
  } catch {
    logs.value = []
  } finally {
    logsLoading.value = false
  }
}

const trustKey = ref('')
const keyDialog = ref(false)
const keyInput = ref('')
const savingKey = ref(false)

async function loadTrustKey() {
  try {
    const data = await api.get('/settings')
    const map = (data && data.settings) || data || {}
    trustKey.value = map['plugins.trust_key'] || ''
  } catch {
    trustKey.value = ''
  }
}

function openTrustKey() {
  keyInput.value = trustKey.value
  keyDialog.value = true
}

async function saveTrustKey() {
  savingKey.value = true
  try {
    await api.put('/settings', { settings: { 'plugins.trust_key': keyInput.value.trim() } })
    ElMessage.success('已保存信任公钥')
    keyDialog.value = false
    await loadTrustKey()
  } catch {
    /* api 已提示 */
  } finally {
    savingKey.value = false
  }
}

onMounted(async () => {
  await load()
  await loadTrustKey()
  await loadCompat()
})
</script>

<style scoped>
.plugin-stats {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 16px;
}

.stat-chip {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  background: #fff;
  border: 1px solid #e6e8f0;
  border-radius: 999px;
  padding: 7px 13px;
  font-size: 11.5px;
  color: #6b7280;
}

.stat-chip strong {
  color: #1f2340;
  font-size: 12.5px;
}

.stat-chip.warn {
  border-color: #fde68a;
  background: #fffbeb;
  color: #92400e;
}

.stat-chip.warn strong {
  color: #92400e;
}

.dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #c7c9d9;
}

.dot.ok {
  background: #4f46e5;
}

.dot.on {
  background: #10b981;
}

.dot.off {
  background: #c7c9d9;
}

.dot.warn {
  background: #f59e0b;
}

.stats-tip {
  margin-left: auto;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
}

.p-head-main {
  min-width: 0;
  flex: 1;
}

.p-version {
  font-size: 10.5px;
  font-weight: 500;
  color: var(--kp-muted, #6b7280);
  background: #f6f7fb;
  padding: 1px 6px;
  border-radius: 5px;
}

.p-backup {
  font-size: 10.5px;
  font-weight: 500;
  color: var(--kp-muted, #6b7280);
}

.p-id {
  font-family: var(--kp-mono, ui-monospace, monospace);
}

.plugin-head .status-pill {
  flex: none;
  margin-top: 2px;
}

.plugin-error {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  background: #fef2f2;
  border: 1px solid #fecaca;
  color: #b91c1c;
  border-radius: 10px;
  padding: 9px 11px;
  font-size: 11.5px;
  line-height: 1.55;
}

.plugin-error .el-icon {
  margin-top: 1px;
  flex: none;
}

.plugin-error p {
  margin: 2px 0 0;
  word-break: break-word;
}

.plugin-hooks {
  display: flex;
  align-items: center;
  gap: 5px;
  flex-wrap: wrap;
}

.hooks-label {
  font-size: 10.5px;
  color: var(--kp-muted, #6b7280);
  margin-right: 2px;
}

.hook-tag {
  font-family: var(--kp-mono, ui-monospace, monospace);
  font-size: 10px;
  background: #f6f7fb;
  color: #6b7280;
  border-radius: 5px;
  padding: 2px 6px;
}

.hook-tag.more {
  color: var(--kp-muted, #6b7280);
}

.p-state {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 11px;
  color: var(--kp-muted, #6b7280);
}

.state-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #d5d7e4;
}

.state-dot.on {
  background: #10b981;
  box-shadow: 0 0 0 3px rgba(16, 185, 129, 0.12);
}

.plugin-actions {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
  justify-content: flex-end;
}

.plugin-actions .el-button + .el-button {
  margin-left: 0;
}

.plugin-skeleton {
  min-height: 180px;
}

.ps-head {
  display: flex;
  gap: 12px;
}

.ps-logo {
  width: 42px;
  height: 42px;
  border-radius: 11px;
  background: #f2f3f9;
}

.ps-lines {
  flex: 1;
  display: grid;
  gap: 7px;
  padding-top: 4px;
}

.ps-line {
  height: 10px;
  border-radius: 5px;
  background: #f2f3f9;
}

.ps-line.short {
  width: 55%;
}

.logs-loading {
  padding: 10px 0;
}

.logs-empty {
  padding: 30px 0;
  text-align: center;
  color: var(--kp-muted, #6b7280);
  font-size: 12px;
}

.drawer-foot {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

@media (max-width: 720px) {
  .stats-tip {
    display: none;
  }

  .plugin-foot {
    align-items: flex-start;
    flex-direction: column;
    gap: 10px;
  }

  .plugin-actions {
    width: 100%;
    justify-content: flex-start;
    gap: 6px;
    min-width: 0;
  }

  .plugin-actions .el-button {
    flex: 0 0 auto;
    max-width: 100%;
    margin-left: 0;
  }
}

.trust-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 14px 18px;
  margin-bottom: 16px;
}

.trust-text strong {
  display: block;
  font-size: 14px;
  margin-bottom: 4px;
}

.trust-text p {
  margin: 0;
  font-size: 12.5px;
  color: var(--muted);
  line-height: 1.6;
}

.trust-hint {
  margin: 0 0 12px;
  font-size: 13px;
  color: var(--muted);
  line-height: 1.7;
}
.update-row { padding: 10px 0; border-bottom: 1px solid var(--kp-line-soft); }
.update-top { display: flex; align-items: center; gap: 8px; }
.update-plugin { font-weight: 600; }
.update-time { margin-left: auto; color: var(--kp-muted); font-size: 12px; }
.update-detail { margin: 4px 0 0; color: var(--kp-muted); font-size: 12px; word-break: break-all; }
</style>
