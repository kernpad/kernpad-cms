<template>
  <div class="sec-view">
    <PageHeader :title="t('page.security.title')" :description="t('page.security.subtitle')">
      <el-button @click="exportAudit">
        <el-icon><Download /></el-icon>
        导出审计日志
      </el-button>
      <el-button @click="loadAll" :loading="loading">{{ t('common.refresh') }}</el-button>
    </PageHeader>

    <el-alert class="csp-alert" type="info" :closable="false" show-icon title="CSP 违规上报">
      站点启用了内容安全策略（CSP）。被浏览器拦截的违规行为会上报到
      <code>/api/v1/csp-report</code>，可在审计日志中查看。
    </el-alert>

    <el-card shadow="never" class="sec-card">
      <template #header>
        <div class="sec-head">
          <div>
            <h3>邮箱验证码登录</h3>
            <p>未开启 TOTP 时，密码通过后会向账号邮箱发送 6 位验证码。</p>
          </div>
          <el-switch v-model="emailOTP" @change="saveEmailOTP" />
        </div>
      </template>
      <div class="sec-body">
        <p class="sec-line">需要先在「设置 → 通知与邮件」配置 SMTP。验证码 10 分钟有效，最多尝试 5 次；与 TOTP 同时开启时优先 TOTP。</p>
      </div>
    </el-card>

    

    <el-card shadow="never" class="sec-card">
      <template #header>
        <div class="sec-head">
          <div>
            <h3>两步验证（TOTP）</h3>
            <p>使用 Google Authenticator、1Password 等验证器 App 生成的 6 位动态码。</p>
          </div>
          <el-tag :type="totp.enabled ? 'success' : 'info'" effect="light" round>
            {{ totp.enabled ? '已开启' : '未开启' }}
          </el-tag>
        </div>
      </template>

      <div class="sec-body">
        <template v-if="totp.enabled">
          <p class="sec-line">剩余恢复码：<strong>{{ totp.recovery_codes }}</strong> 个。恢复码只在开启时展示一次，请妥善保存。</p>
          <div class="sec-actions">
            <el-button type="primary" plain @click="openRegenerate">重新生成恢复码</el-button>
            <el-button type="danger" plain @click="openDisable">关闭两步验证</el-button>
          </div>
        </template>
        <template v-else>
          <p class="sec-line">开启后，登录需要额外输入动态码；管理员创建 API 令牌前必须先开启。</p>
          <el-button type="primary" :loading="busy" @click="startSetup">开启两步验证</el-button>
        </template>
      </div>
    </el-card>

    <el-card shadow="never" class="sec-card">
      <template #header>
        <div class="sec-head">
          <div>
            <h3>IP 访问控制</h3>
            <p>每行一个 IP 或 CIDR，例如 <code>203.0.113.7</code>、<code>10.0.0.0/8</code>。</p>
          </div>
          <el-button type="primary" :loading="busy" @click="saveIpRules">保存规则</el-button>
        </div>
      </template>
      <div class="ip-grid">
        <div class="ip-field">
          <label class="ip-label">
            黑名单
            <span class="faint text-xs">全局生效</span>
          </label>
          <el-input
            v-model="ipDeny"
            type="textarea"
            :rows="8"
            class="ip-input"
            placeholder="每行一个 IP 或 CIDR，留空表示不限制"
          />
        </div>
        <div class="ip-field">
          <label class="ip-label">
            白名单
            <span class="faint text-xs">仅限制 /admin 与 /api</span>
          </label>
          <el-input
            v-model="ipAllow"
            type="textarea"
            :rows="8"
            class="ip-input"
            placeholder="设置后仅这些地址可以访问后台与 API"
          />
        </div>
      </div>
      <p class="ip-help">
        黑名单全局生效；白名单设置后仅限制 <code>/admin</code> 与 <code>/api</code>。修改会立即应用到新请求。
      </p>
    </el-card>

    <el-card shadow="never" class="sec-card">
      <template #header>
        <div class="sec-head">
          <div>
            <h3>API 令牌</h3>
            <p>用于脚本或外部工具调用 <code>/api/v1</code>，请求头 <code>Authorization: Bearer kp_...</code>。</p>
          </div>
          <el-button type="primary" @click="openToken">新建令牌</el-button>
        </div>
      </template>
      <el-table :data="tokens" v-loading="loading" empty-text="还没有令牌">
        <el-table-column prop="name" label="名称" min-width="140" />
        <el-table-column prop="prefix" label="前缀" width="120">
          <template #default="{ row }"><code>{{ row.prefix }}…</code></template>
        </el-table-column>
        <el-table-column prop="scopes" label="权限" min-width="160">
          <template #default="{ row }">{{ row.scopes || '只读' }}</template>
        </el-table-column>
        <el-table-column label="最近使用" width="170">
          <template #default="{ row }">{{ fmt(row.last_used_at) }}</template>
        </el-table-column>
        <el-table-column label="过期" width="140">
          <template #default="{ row }">{{ row.expires_at ? fmt(row.expires_at) : '不过期' }}</template>
        </el-table-column>
        <el-table-column label="操作" width="100" fixed="right">
          <template #default="{ row }">
            <el-button link type="danger" @click="revoke(row)">吊销</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-card shadow="never" class="sec-card">
      <template #header>
        <div class="sec-head">
          <div>
            <h3>Webhook 事件回调</h3>
            <p>内容发布、评论、备份等事件会以 JSON 推送到你的地址，带 HMAC-SHA256 签名。失败会退避重试 5 次。</p>
          </div>
          <el-button type="primary" @click="openHook()">新建 Webhook</el-button>
        </div>
      </template>
      <el-table :data="hooks" v-loading="loading" empty-text="还没有 Webhook">
        <el-table-column prop="url" label="地址" min-width="260" show-overflow-tooltip />
        <el-table-column label="事件" min-width="220">
          <template #default="{ row }">
            <el-tag v-for="e in row.events" :key="e" size="small" class="ev-tag">{{ e }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag :type="row.active ? 'success' : 'info'" size="small" round>{{ row.active ? '启用' : '停用' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="230" fixed="right">
          <template #default="{ row }">
            <el-button link @click="openHook(row)">{{ t('common.edit') }}</el-button>
            <el-button link @click="openDeliveries(row)">投递记录</el-button>
            <el-button link type="primary" @click="testHook(row)">测试</el-button>
            <el-button link type="danger" @click="removeHook(row)">{{ t('common.delete') }}</el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <el-dialog v-model="setupVisible" title="绑定验证器" width="520px" destroy-on-close>
      <div v-if="setupData" class="setup-box">
        <p>1. 在验证器 App 里添加账号，输入下面的密钥（或直接导入链接）：</p>
        <div class="secret-row">
          <code>{{ setupData.secret }}</code>
          <el-button size="small" @click="copy(setupData.secret)">复制</el-button>
        </div>
        <p class="otpauth">{{ setupData.otpauth_url }}</p>
        <p>2. 输入 App 中显示的 6 位动态码：</p>
        <el-input v-model="confirmCode" placeholder="6 位动态码" maxlength="6" size="large" />
      </div>
      <template #footer>
        <el-button @click="setupVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="busy" @click="confirmSetup">确认开启</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="codesVisible" title="请保存恢复码" width="520px">
      <p class="warn">这些恢复码只显示这一次。每个只能用一次，用于丢失手机时登录。</p>
      <div class="codes">
        <code v-for="c in recoveryCodes" :key="c">{{ c }}</code>
      </div>
      <template #footer>
        <el-button @click="copy(recoveryCodes.join('\n'))">复制全部</el-button>
        <el-button type="primary" @click="codesVisible = false">我已保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="disableVisible" title="关闭两步验证" width="440px">
      <p>关闭后账号安全性会下降。请输入当前密码确认。</p>
      <el-input v-model="disablePassword" type="password" show-password placeholder="当前密码" size="large" />
      <template #footer>
        <el-button @click="disableVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="danger" :loading="busy" @click="doDisable">确认关闭</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="regenerateVisible" title="重新生成恢复码" width="460px">
      <p>旧恢复码将立即失效。请输入当前密码，以及验证器动态码或任意一个旧恢复码。</p>
      <el-input
        v-model="regeneratePassword"
        type="password"
        show-password
        placeholder="当前密码"
        size="large"
        style="margin-bottom: 10px"
      />
      <el-input v-model="regenerateCode" placeholder="6 位动态码或旧恢复码" size="large" />
      <template #footer>
        <el-button @click="regenerateVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="busy" @click="doRegenerate">确认重新生成</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="tokenVisible" title="新建 API 令牌" width="480px">
      <el-form label-position="top">
        <el-form-item label="名称">
          <el-input v-model="tokenForm.name" placeholder="例如：备份脚本" />
        </el-form-item>
        <el-form-item label="权限范围">
          <el-select v-model="tokenForm.scopes" placeholder="留空表示只读" multiple clearable style="width: 100%">
            <el-option label="写入内容" value="content:write" />
            <el-option label="发布内容" value="content:publish" />
            <el-option label="管理媒体" value="media:write" />
            <el-option label="读取审计" value="audit:read" />
          </el-select>
        </el-form-item>
        <el-form-item label="有效天数（0 表示不过期）">
          <el-input-number v-model="tokenForm.expires_days" :min="0" :max="3650" style="width: 100%" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="tokenVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="busy" @click="createToken">创建</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="plainVisible" title="令牌已创建" width="560px">
      <p class="warn">令牌只显示这一次，请立即复制保存。</p>
      <div class="secret-row">
        <code>{{ plainToken }}</code>
        <el-button size="small" @click="copy(plainToken)">复制</el-button>
      </div>
      <template #footer>
        <el-button type="primary" @click="plainVisible = false">我已保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="hookVisible" :title="hookForm.id ? '编辑 Webhook' : '新建 Webhook'" width="560px">
      <el-form label-position="top">
        <el-form-item label="回调地址">
          <el-input v-model="hookForm.url" placeholder="https://example.com/hooks/kernpad" />
        </el-form-item>
        <el-form-item label="订阅事件">
          <el-select v-model="hookForm.events" multiple style="width: 100%">
            <el-option v-for="e in eventOptions" :key="e" :label="e" :value="e" />
          </el-select>
        </el-form-item>
        <el-form-item label="签名密钥（可选，留空则不签名）">
          <el-input v-model="hookForm.secret" placeholder="用于计算 X-Kernpad-Signature" />
        </el-form-item>
        <el-form-item :label="t('common.enable')">
          <el-switch v-model="hookForm.active" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="hookVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="busy" @click="saveHook">{{ t('common.save') }}</el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="deliveriesVisible" title="投递记录" size="560px">
      <el-table :data="deliveries" empty-text="还没有投递记录" size="small">
        <el-table-column prop="event" label="事件" min-width="140" />
        <el-table-column prop="status" label="状态" width="90" />
        <el-table-column prop="response_code" label="HTTP" width="70" />
        <el-table-column prop="attempts" label="次数" width="70" />
        <el-table-column label="时间" width="150">
          <template #default="{ row }">{{ fmt(row.created_at) }}</template>
        </el-table-column>
        <el-table-column prop="last_error" label="错误" min-width="160" show-overflow-tooltip />
      </el-table>
    </el-drawer>
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import { api } from '../api'
import { session } from '../session'
import { formatDate } from '../utils'

const loading = ref(false)
const busy = ref(false)
const totp = reactive({ enabled: false, pending: false, recovery_codes: 0 })
const tokens = ref([])
const hooks = ref([])
const eventOptions = ref(['content.published', 'comment.created', 'backup.created'])

const setupVisible = ref(false)
const setupData = ref(null)
const confirmCode = ref('')
const codesVisible = ref(false)
const recoveryCodes = ref([])
const regenerateVisible = ref(false)
const regeneratePassword = ref('')
const regenerateCode = ref('')

const disableVisible = ref(false)
const disablePassword = ref('')

const tokenVisible = ref(false)
const tokenForm = reactive({ name: '', scopes: [], expires_days: 0 })
const plainVisible = ref(false)
const plainToken = ref('')

const hookVisible = ref(false)
const hookForm = reactive({ id: '', url: '', secret: '', events: [], active: true })
const deliveriesVisible = ref(false)
const deliveries = ref([])

const ipDeny = ref('')
const ipAllow = ref('')
const emailOTP = ref(false)

const fmt = (v) => formatDate(v)

async function loadAll() {
  loading.value = true
  try {
    const [st, tk, hk, me, cfg] = await Promise.all([
      api.get('/2fa'),
      api.get('/tokens'),
      api.get('/webhooks'),
      api.get('/me', { silent: true }),
      api.get('/settings', { silent: true }).catch(() => null)
    ])
    Object.assign(totp, st || {})
    tokens.value = Array.isArray(tk) ? tk : []
    hooks.value = Array.isArray(hk) ? hk : []
    if (me && Array.isArray(me.webhook_events) && me.webhook_events.length) {
      eventOptions.value = me.webhook_events
    }
    if (me && me.totp_enabled != null) totp.enabled = !!me.totp_enabled
    const settingsMap = (cfg && cfg.settings) || {}
    ipDeny.value = settingsMap['security.ip_deny'] || ''
    ipAllow.value = settingsMap['security.ip_allow'] || ''
    emailOTP.value = settingsMap['security.email_otp'] === '1'
  } catch (e) {
    ElMessage.error(e.message || '加载失败')
  } finally {
    loading.value = false
  }
}

async function saveEmailOTP(val) {
  try {
    await api.put('/settings', { settings: { 'security.email_otp': val ? '1' : '0' } }, { silent: true })
    ElMessage.success(val ? '已开启邮箱验证码登录' : '已关闭邮箱验证码登录')
  } catch (e) {
    emailOTP.value = !val
    ElMessage.error(e.message || '保存失败')
  }
}

async function saveIpRules() {
  busy.value = true
  try {
    await api.put(
      '/settings',
      {
        settings: {
          'security.ip_deny': ipDeny.value,
          'security.ip_allow': ipAllow.value
        }
      },
      { silent: true }
    )
    ElMessage.success('IP 访问控制已保存')
  } catch (e) {
    ElMessage.error(e.message || '保存失败')
  } finally {
    busy.value = false
  }
}

function exportAudit() {
  window.open('/api/v1/ops/audit/export')
}

async function startSetup() {
  busy.value = true
  try {
    setupData.value = await api.post('/2fa/setup')
    confirmCode.value = ''
    setupVisible.value = true
  } catch (e) {
    ElMessage.error(e.message || '无法开始绑定')
  } finally {
    busy.value = false
  }
}

async function confirmSetup() {
  if (!/^\d{6}$/.test(confirmCode.value.trim())) {
    ElMessage.warning('请输入 6 位动态码')
    return
  }
  busy.value = true
  try {
    const data = await api.post('/2fa/confirm', { code: confirmCode.value.trim() })
    setupVisible.value = false
    recoveryCodes.value = (data && data.recovery_codes) || []
    codesVisible.value = recoveryCodes.value.length > 0
    ElMessage.success('两步验证已开启')
    await loadAll()
  } catch (e) {
    ElMessage.error(e.message || '验证失败')
  } finally {
    busy.value = false
  }
}

function openDisable() {
  disablePassword.value = ''
  disableVisible.value = true
}

async function doDisable() {
  if (!disablePassword.value) {
    ElMessage.warning('请输入当前密码')
    return
  }
  busy.value = true
  try {
    await api.post('/2fa/disable', { password: disablePassword.value })
    disableVisible.value = false
    ElMessage.success('已关闭两步验证')
    await loadAll()
  } catch (e) {
    ElMessage.error(e.message || '关闭失败')
  } finally {
    busy.value = false
  }
}

function openRegenerate() {
  regeneratePassword.value = ''
  regenerateCode.value = ''
  regenerateVisible.value = true
}

async function doRegenerate() {
  if (!regeneratePassword.value || !regenerateCode.value.trim()) {
    ElMessage.warning('请输入当前密码和验证码')
    return
  }
  busy.value = true
  try {
    const data = await api.post('/2fa/recovery/regenerate', {
      password: regeneratePassword.value,
      code: regenerateCode.value.trim()
    })
    regenerateVisible.value = false
    recoveryCodes.value = (data && data.recovery_codes) || []
    codesVisible.value = recoveryCodes.value.length > 0
    ElMessage.success('恢复码已重新生成')
    await loadAll()
  } catch (e) {
    ElMessage.error(e.message || '无法重新生成恢复码')
  } finally {
    busy.value = false
  }
}


function openToken() {
  Object.assign(tokenForm, { name: '', scopes: [], expires_days: 0 })
  tokenVisible.value = true
}

async function createToken() {
  if (!tokenForm.name.trim()) {
    ElMessage.warning('请填写名称')
    return
  }
  busy.value = true
  try {
    const data = await api.post('/tokens', {
      name: tokenForm.name.trim(),
      scopes: tokenForm.scopes.join(','),
      expires_days: tokenForm.expires_days || 0
    })
    tokenVisible.value = false
    plainToken.value = (data && data.plain) || ''
    plainVisible.value = !!plainToken.value
    await loadAll()
  } catch (e) {
    ElMessage.error(e.message || '创建失败')
  } finally {
    busy.value = false
  }
}

async function revoke(row) {
  try {
    await ElMessageBox.confirm(`确定吊销令牌「${row.name}」？使用该令牌的脚本会立即失效。`, '吊销令牌', {
      type: 'warning'
    })
  } catch {
    return
  }
  try {
    await api.del(`/tokens/${row.id}`)
    ElMessage.success('已吊销')
    await loadAll()
  } catch (e) {
    ElMessage.error(e.message || '吊销失败')
  }
}

function openHook(row) {
  if (row) {
    Object.assign(hookForm, {
      id: row.id,
      url: row.url,
      secret: '',
      events: [...(row.events || [])],
      active: !!row.active
    })
  } else {
    Object.assign(hookForm, { id: '', url: '', secret: '', events: [...eventOptions.value], active: true })
  }
  hookVisible.value = true
}

async function saveHook() {
  if (!hookForm.url.trim()) {
    ElMessage.warning('请填写回调地址')
    return
  }
  busy.value = true
  const body = {
    url: hookForm.url.trim(),
    secret: hookForm.secret,
    events: hookForm.events,
    active: hookForm.active
  }
  try {
    if (hookForm.id) await api.put(`/webhooks/${hookForm.id}`, body)
    else await api.post('/webhooks', body)
    hookVisible.value = false
    ElMessage.success('已保存')
    await loadAll()
  } catch (e) {
    ElMessage.error(e.message || '保存失败')
  } finally {
    busy.value = false
  }
}

async function openDeliveries(row) {
  deliveries.value = []
  deliveriesVisible.value = true
  try {
    const data = await api.get(`/webhooks/${row.id}/deliveries`)
    deliveries.value = Array.isArray(data) ? data : []
  } catch (e) {
    ElMessage.error(e.message || '读取投递记录失败')
  }
}

async function testHook(row) {
  try {
    await api.post(`/webhooks/${row.id}/test`)
    ElMessage.success('已加入投递队列，稍后可在投递记录查看结果')
  } catch (e) {
    ElMessage.error(e.message || '测试失败')
  }
}

async function removeHook(row) {
  try {
    await ElMessageBox.confirm(`确定删除 Webhook ${row.url}？`, '删除 Webhook', { type: 'warning' })
  } catch {
    return
  }
  try {
    await api.del(`/webhooks/${row.id}`)
    ElMessage.success('已删除')
    await loadAll()
  } catch (e) {
    ElMessage.error(e.message || '删除失败')
  }
}

async function copy(text) {
  try {
    await navigator.clipboard.writeText(text)
    ElMessage.success('已复制')
  } catch {
    ElMessage.warning('复制失败，请手动选择文本复制')
  }
}

onMounted(loadAll)
</script>

<style scoped>
.sec-view {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.sec-card :deep(.el-card__header) {
  padding: 16px 20px;
}
.sec-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}
.sec-head h3 {
  margin: 0 0 4px;
  font-size: 15px;
  font-weight: 600;
}
.sec-head p {
  margin: 0;
  font-size: 12px;
  color: var(--kp-text-3, #8a86a3);
  line-height: 1.6;
}
.sec-body {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 12px;
}
.sec-line {
  margin: 0;
  font-size: 13px;
  color: var(--kp-text-2, #55516e);
}
.sec-actions {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
}
.ev-tag {
  margin: 2px 4px 2px 0;
}
.secret-row {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 10px 12px;
  background: #f5f4fb;
  border-radius: 8px;
  margin: 8px 0;
}
.secret-row code {
  flex: 1;
  font-size: 14px;
  letter-spacing: 0.04em;
  word-break: break-all;
}
.otpauth {
  font-size: 11px;
  color: #8a86a3;
  word-break: break-all;
}
.codes {
  display: grid;
  grid-template-columns: repeat(2, 1fr);
  gap: 8px;
  margin: 12px 0;
}
.codes code {
  padding: 8px 10px;
  background: #f5f4fb;
  border-radius: 6px;
  text-align: center;
  font-size: 14px;
}
.warn {
  color: #b26a00;
  font-size: 13px;
}
.sec-body :deep(.el-button) {
  width: auto;
}

.ip-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 16px;
}

.ip-field {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.ip-label {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  font-weight: 600;
  color: #6b7280;
}

.ip-input :deep(.el-textarea__inner) {
  font-family: var(--kp-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 12px;
  line-height: 1.7;
}

.ip-help {
  margin: 12px 0 0;
  font-size: 11.5px;
  color: #8a86a3;
  line-height: 1.7;
}

.ip-help code,
.csp-alert code {
  font-family: var(--kp-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  background: rgba(79, 70, 229, 0.08);
  padding: 1px 4px;
  border-radius: 4px;
}

@media (max-width: 720px) {
  .sec-head {
    flex-wrap: wrap;
  }

  .ip-grid {
    grid-template-columns: 1fr;
  }
}
</style>
