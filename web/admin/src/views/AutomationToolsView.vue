<template>
  <div class="automation-tools">
    <PageHeader :title="L('增强与自动化', 'Automation & tools')" :description="L('AI 提示词与用量、原生 WAL 事务级 PITR 预览和恢复。', 'AI prompt presets and usage, plus native WAL transaction-level PITR preview and restore.')">
      <el-button :loading="loading" @click="loadAll">
        <el-icon><Refresh /></el-icon>
        {{ L('刷新', 'Refresh') }}
      </el-button>
    </PageHeader>

    <el-tabs v-model="tab" class="kp-card pad">
      <el-tab-pane :label="L('AI 助手', 'AI assistant')" name="ai">
        <div v-if="!can('content:create')" class="muted">当前账号没有使用 AI 助手的权限。</div>
        <template v-else>
          <div class="automation-grid">
            <div class="automation-card">
              <div class="automation-card-head">
                <span>{{ L('引擎状态', 'Engine') }}</span>
                <el-tag :type="ai.local ? 'info' : 'success'" size="small" effect="plain">
                  {{ ai.local ? L('本地规则引擎', 'Local rules') : L('外部模型', 'External model') }}
                </el-tag>
              </div>
              <div class="automation-big">{{ ai.model || '—' }}</div>
              <div class="muted text-xs">{{ ai.base_url || L('无需网络与密钥，离线可用', 'Offline, no network or key required') }}</div>
              <div class="automation-kv">
                <span>{{ L('本月调用', 'Calls this month') }}</span><strong>{{ ai.month_calls || 0 }}</strong>
                <span>{{ L('Tokens', 'Tokens') }}</span><strong>{{ (ai.prompt_tokens || 0) + (ai.completion_tokens || 0) }}</strong>
                <span>{{ L('本月费用', 'Cost') }}</span><strong>¥{{ Number(ai.cost_yuan || 0).toFixed(4) }}</strong>
              </div>
              <div v-if="ai.over_budget" class="automation-warn">{{ L('已超过本月预算', 'Monthly budget exceeded') }} ¥{{ ai.budget_cost }}</div>
              <div class="automation-row">
                <el-button type="primary" plain :loading="testing" @click="testAI">{{ L('连接测试', 'Connection test') }}</el-button>
                <span class="muted text-xs">{{ L('每小时限', 'Rate limit') }} {{ ai.rate_limit_per_hour || 20 }} {{ L('次', 'calls') }} · {{ L('预算', 'Budget') }} {{ ai.budget_cost ? '¥' + ai.budget_cost : L('不限', 'unlimited') }}</span>
              </div>
              <div v-if="testResult" class="automation-result">
                <strong>{{ testResult.ok ? L('连接正常', 'OK') : L('测试失败', 'Failed') }}</strong>
                <span v-if="testResult.latency_ms != null" class="muted"> · {{ testResult.latency_ms }}ms</span>
                <div class="muted text-xs">{{ testResult.sample || testResult.error || '' }}</div>
              </div>
            </div>
            <div class="automation-card">
              <div class="automation-card-head">
                <span>{{ L('提示词模板', 'Prompt presets') }}</span>
                <el-button v-if="can('settings:write')" size="small" type="primary" plain @click="openPrompt()">
                  <el-icon><Plus /></el-icon>{{ L('新建', 'New') }}
                </el-button>
              </div>
              <el-table :data="prompts" size="small" :show-header="true" max-height="280">
                <el-table-column prop="name" :label="L('名称', 'Name')" min-width="120">
                  <template #default="{ row }">
                    {{ row.name }}
                    <el-tag v-if="row.builtin" size="small" type="info" effect="plain" class="automation-tag">{{ L('内置', 'Built-in') }}</el-tag>
                  </template>
                </el-table-column>
                <el-table-column prop="scene" :label="L('场景', 'Scene')" width="110" />
                <el-table-column :label="L('操作', 'Actions')" width="130">
                  <template #default="{ row }">
                    <el-button link size="small" @click="openPrompt(row, true)">{{ L('复制', 'Copy') }}</el-button>
                    <template v-if="!row.builtin && can('settings:write')">
                      <el-button link size="small" @click="openPrompt(row)">{{ L('编辑', 'Edit') }}</el-button>
                      <el-button link size="small" type="danger" @click="removePrompt(row)">{{ L('删除', 'Delete') }}</el-button>
                    </template>
                  </template>
                </el-table-column>
              </el-table>
              <div class="muted text-xs automation-hint">内置模板不可修改；可复制为自定义模板。占位符 title、content 会在调用时替换。</div>
            </div>
          </div>

          <div v-if="can('stats:read')" class="automation-card automation-usage">
            <div class="automation-card-head"><span>{{ L('AI 用量（最近 30 天）', 'AI usage (last 30 days)') }}</span></div>
            <el-table :data="usage" size="small" empty-text="还没有 AI 调用记录">
              <el-table-column prop="day" label="日期" width="120" />
              <el-table-column prop="action" label="动作" width="140" />
              <el-table-column prop="model" label="模型" min-width="160" />
              <el-table-column prop="calls" label="调用次数" width="100" />
              <el-table-column prop="tokens" label="Tokens" width="110" />
              <el-table-column label="费用" width="110">
                <template #default="{ row }">¥{{ Number(row.cost_yuan || 0).toFixed(4) }}</template>
              </el-table-column>
            </el-table>
          </div>
        </template>
      </el-tab-pane>

      <el-tab-pane :label="L('事务日志 PITR', 'Journal PITR')" name="pitr">
        <div v-if="!can('backup:run')" class="muted">当前账号没有备份与恢复权限。</div>
        <template v-else>
          <div class="automation-grid three">
            <div class="automation-card">
              <div class="automation-card-head"><span>{{ L('日志状态', 'Journal') }}</span><el-tag size="small" :type="stats.enabled ? 'success' : 'info'" effect="plain">{{ stats.enabled ? L('已启用', 'Enabled') : L('仅 SQLite', 'SQLite only') }}</el-tag></div>
              <div class="automation-big">{{ stats.commits || stats.rows || 0 }}</div>
              <div class="muted text-xs">已提交事务 · {{ stats.wal_frames || 0 }} 个 WAL 帧 · {{ stats.generations || 0 }} 个基准世代</div>
              <div class="muted text-xs">{{ L('最早', 'Oldest') }}：{{ stats.oldest || '—' }}</div>
              <div class="muted text-xs">{{ L('最新', 'Newest') }}：{{ stats.newest || '—' }}</div>
              <div class="muted text-xs">
                异地镜像：{{ stats.mirror && stats.mirror.enabled ? (stats.mirror.last_success || '等待首次同步') : '未配置（建议填写异地备份目录或开启对象存储远端备份）' }}
                <template v-if="stats.mirror && stats.mirror.last_error"> · 最近错误：{{ stats.mirror.last_error }}</template>
              </div>
            </div>
            <div class="automation-card">
              <div class="automation-card-head"><span>{{ L('恢复到时间点', 'Restore to point in time') }}</span></div>
              <el-input v-model="targetLocal" type="datetime-local" :disabled="!stats.enabled" />
              <div class="automation-row">
                <el-button :disabled="!stats.enabled || !targetLocal" :loading="previewing" @click="previewTarget">{{ L('预览', 'Preview') }}</el-button>
                <el-button type="danger" plain :disabled="!stats.enabled || !previewData || !previewData.changes" :loading="restoring" @click="restoreTarget">{{ L('恢复到该时间点', 'Restore') }}</el-button>
              </div>
              <div class="muted text-xs">基于最近基准快照回放原生 WAL 帧，按事务提交边界恢复到目标时间，仅 SQLite 生效；恢复前会自动创建当前状态快照。</div>
            </div>
            <div class="automation-card">
              <div class="automation-card-head"><span>{{ L('预览结果', 'Preview') }}</span></div>
              <template v-if="previewData">
                <div class="automation-kv">
                  <span>基准快照</span><strong>{{ previewData.base_time || '—' }}</strong>
                  <span>目标时间</span><strong>{{ previewData.target_time || '—' }}</strong>
                  <span>事务 / 已应用</span><strong>{{ previewData.changes || 0 }} / {{ previewData.applied || 0 }}</strong>
                </div>
                <div v-if="previewData.skipped_tables && previewData.skipped_tables.length" class="automation-warn">跳过表：{{ previewData.skipped_tables.join(', ') }}</div>
                <el-table v-if="previewData.preview && previewData.preview.length" :data="previewData.preview" size="small" max-height="180">
                  <el-table-column prop="ts" label="时间" width="180" />
                  <el-table-column prop="table" label="来源" width="100" />
                  <el-table-column prop="op" label="类型" width="100" />
                  <el-table-column prop="pk" label="提交 / 页数" min-width="140" />
                </el-table>
                <div v-else class="muted text-xs">该时间段没有需要回放的变更。</div>
              </template>
              <div v-else class="muted text-xs">先选择一个目标时间并点击“预览”。</div>
            </div>
          </div>
        </template>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="promptOpen" :title="promptForm.id ? L('编辑提示词', 'Edit prompt') : L('新建提示词', 'New prompt')" width="620px">
      <el-form label-position="top">
        <el-form-item label="名称">
          <el-input v-model="promptForm.name" maxlength="80" show-word-limit />
        </el-form-item>
        <el-form-item label="场景">
          <el-input v-model="promptForm.scene" placeholder="summary / titles / seo_description / polish" />
        </el-form-item>
        <el-form-item label="系统提示词">
          <el-input v-model="promptForm.system_prompt" type="textarea" :rows="4" maxlength="8000" />
        </el-form-item>
        <el-form-item label="用户提示词">
          <el-input v-model="promptForm.user_prompt" type="textarea" :rows="6" maxlength="8000" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="promptOpen = false">取消</el-button>
        <el-button type="primary" :loading="savingPrompt" @click="savePrompt">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Plus, Refresh } from '@element-plus/icons-vue'
import PageHeader from '../components/PageHeader.vue'
import api from '../api'
import { can } from '../session'
import { getLang } from '../i18n'

const L = (zh, en) => (getLang() === 'en' ? en : zh)
const tab = ref('ai')
const loading = ref(false)
const ai = ref({})
const prompts = ref([])
const usage = ref([])
const testing = ref(false)
const testResult = ref(null)
const promptOpen = ref(false)
const savingPrompt = ref(false)
const promptForm = reactive({ id: '', name: '', scene: 'summary', system_prompt: '', user_prompt: '' })
const stats = ref({})
const targetLocal = ref('')
const previewData = ref(null)
const previewing = ref(false)
const restoring = ref(false)

function fmtLocal(d) {
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

async function loadAI() {
  if (!can('content:create')) return
  try {
    const [st, pr] = await Promise.all([api.get('/ai/status', { silent: true }), api.get('/ai/prompts', { silent: true })])
    ai.value = st || {}
    prompts.value = (pr && pr.items) || []
  } catch { /* 忽略单个面板错误 */ }
  if (can('stats:read')) {
    try {
      const u = await api.get('/ai/usage?days=30', { silent: true })
      usage.value = (u && u.items) || []
    } catch { usage.value = [] }
  }
}

async function loadPITR() {
  if (!can('backup:run')) return
  try {
    stats.value = await api.get('/ops/pitr/journal', { silent: true })
  } catch { stats.value = {} }
  if (!targetLocal.value) targetLocal.value = fmtLocal(new Date(Date.now() - 60 * 1000))
}

async function loadAll() {
  loading.value = true
  try {
    await Promise.all([loadAI(), loadPITR()])
  } finally {
    loading.value = false
  }
}

async function testAI() {
  testing.value = true
  testResult.value = null
  try {
    testResult.value = await api.post('/ai/test', {})
  } catch (e) {
    testResult.value = { ok: false, error: e.message }
  } finally {
    testing.value = false
  }
}

function openPrompt(row, copy = false) {
  promptForm.id = row && !copy ? row.id : ''
  promptForm.name = row ? (copy ? row.name + ' 副本' : row.name) : ''
  promptForm.scene = row ? row.scene : 'summary'
  promptForm.system_prompt = row ? row.system_prompt : ''
  promptForm.user_prompt = row ? row.user_prompt : ''
  promptOpen.value = true
}

async function savePrompt() {
  savingPrompt.value = true
  try {
    await api.post('/ai/prompts', {
      id: promptForm.id,
      name: promptForm.name,
      scene: promptForm.scene,
      system_prompt: promptForm.system_prompt,
      user_prompt: promptForm.user_prompt
    })
    ElMessage.success('提示词已保存')
    promptOpen.value = false
    await loadAI()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    savingPrompt.value = false
  }
}

async function removePrompt(row) {
  try {
    await ElMessageBox.confirm(`删除提示词「${row.name}」？`, '删除提示词', { type: 'warning', confirmButtonText: '删除', cancelButtonText: '取消' })
  } catch { return }
  try {
    await api.del(`/ai/prompts/${row.id}`)
    ElMessage.success('已删除')
    await loadAI()
  } catch (e) {
    ElMessage.error(e.message)
  }
}

function targetMs() {
  const t = targetLocal.value ? new Date(targetLocal.value).getTime() : NaN
  if (!Number.isFinite(t)) return 0
  return t
}

async function previewTarget() {
  const ms = targetMs()
  if (!ms) return
  previewing.value = true
  try {
    previewData.value = await api.post('/ops/pitr/journal/preview', { target_ms: ms })
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    previewing.value = false
  }
}

async function restoreTarget() {
  const ms = targetMs()
  if (!ms || !previewData.value) return
  try {
    await ElMessageBox.confirm(
      `将数据库恢复到 ${previewData.value.target_time || targetLocal.value}？恢复前会自动创建当前状态快照。`,
      '事务日志 PITR 恢复',
      { type: 'warning', confirmButtonText: '确认恢复', cancelButtonText: '取消' }
    )
  } catch { return }
  restoring.value = true
  try {
    const data = await api.post('/ops/pitr/journal/restore', { target_ms: ms, confirm: true })
    ElMessage.success(`已恢复到目标时间点（${data.restore?.applied ?? data.stats?.applied ?? 0} 个事务）`)
    await loadAll()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    restoring.value = false
  }
}

onMounted(loadAll)
</script>

<style scoped>
.automation-grid { display: grid; grid-template-columns: 1fr 1.3fr; gap: 14px; }
.automation-grid.three { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.automation-card { border: 1px solid var(--kp-line-soft); border-radius: 14px; padding: 14px; background: var(--kp-card); }
.automation-card-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 10px; font-weight: 600; }
.automation-big { font-size: 22px; font-weight: 700; line-height: 1.25; }
.automation-kv { display: grid; grid-template-columns: auto 1fr; gap: 6px 10px; margin: 10px 0; font-size: 12.5px; }
.automation-kv span { color: var(--kp-muted); }
.automation-kv strong { font-weight: 600; text-align: right; overflow: hidden; text-overflow: ellipsis; }
.automation-row { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; margin-top: 10px; }
.automation-warn { margin-top: 8px; padding: 6px 10px; border-radius: 8px; background: var(--kp-warn-soft, rgba(245, 158, 11, .14)); color: var(--kp-warn, #b45309); font-size: 12px; }
.automation-tag { margin-left: 4px; }
.automation-hint { margin-top: 8px; line-height: 1.6; }
.automation-usage { margin-top: 14px; }
.automation-result { margin-top: 10px; padding: 10px; border-radius: 10px; background: var(--kp-bg-soft, rgba(148, 163, 184, .12)); line-height: 1.55; }
@media (max-width: 900px) {
  .automation-grid, .automation-grid.three { grid-template-columns: 1fr; }
}
</style>
