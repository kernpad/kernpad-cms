<template>
  <div>
    <PageHeader title="市场中心" description="托管官方插件与主题目录，处理举报与下架。">
      <el-button @click="loadAll" :disabled="loading">刷新</el-button>
      <el-button type="primary" @click="openEntry()">新建条目</el-button>
    </PageHeader>

    <div class="kp-card mc-card" v-loading="loading">
      <div class="mc-head">
        <h3 class="mc-title">目录条目</h3>
        <div class="mc-filters">
          <el-select v-model="kindFilter" style="width: 140px" @change="loadEntries">
            <el-option label="全部类型" value="" />
            <el-option label="插件" value="plugin" />
            <el-option label="主题" value="theme" />
          </el-select>
        </div>
      </div>
      <el-table :data="entries" size="small" border style="width: 100%">
        <el-table-column prop="id" label="ID" min-width="150" />
        <el-table-column label="类型" width="80">
          <template #default="{ row }">{{ row.kind === 'theme' ? '主题' : '插件' }}</template>
        </el-table-column>
        <el-table-column prop="name" label="名称" min-width="140" />
        <el-table-column prop="version" label="版本" width="90" />
        <el-table-column prop="author" label="作者" width="120" />
        <el-table-column prop="downloads" label="下载" width="80" />
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 'active' ? 'success' : 'warning'">{{ statusLabel(row.status) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="170" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="openEntry(row)">编辑</el-button>
            <el-button link type="primary" size="small" @click="pickScreenshot(row)">截图</el-button>
            <el-button link type="danger" size="small" @click="removeEntry(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <p class="mc-hint">公开地址：<code>/api/v1/market/center/index.json</code>（插件目录）、<code>/api/v1/market/center/themes.json</code>（主题目录）。打包文件需放到服务器 <code>data/market-center/</code> 目录，条目中填写文件名即可通过 <code>/api/v1/market/center/files/&lt;文件名&gt;</code> 下载。</p>
    </div>

    <div class="kp-card mc-card" v-loading="loading">
      <h3 class="mc-title">举报处理</h3>
      <el-table :data="reports" size="small" border style="width: 100%">
        <el-table-column prop="id" label="ID" min-width="140" />
        <el-table-column prop="entry_id" label="条目" min-width="140" />
        <el-table-column prop="reason" label="原因" min-width="200" show-overflow-tooltip />
        <el-table-column prop="contact" label="联系方式" width="150" />
        <el-table-column label="状态" width="90">
          <template #default="{ row }">{{ row.status === 'resolved' ? '已处理' : '待处理' }}</template>
        </el-table-column>
        <el-table-column prop="created_at" label="时间" width="150" />
        <el-table-column label="操作" width="200" fixed="right">
          <template #default="{ row }">
            <template v-if="row.status !== 'resolved'">
              <el-button link type="primary" size="small" @click="resolveReport(row, false)">标记已处理</el-button>
              <el-button link type="danger" size="small" @click="resolveReport(row, true)">下架并处理</el-button>
            </template>
            <span v-else class="faint">—</span>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <div class="kp-card mc-card" v-loading="loading">
      <div class="mc-head">
        <h3 class="mc-title">发布者运营</h3>
        <el-button size="small" type="primary" @click="publisherDialog = true">新增发布者</el-button>
      </div>
      <el-table :data="publishers" size="small" border style="width: 100%">
        <el-table-column prop="name" label="名称" min-width="140" />
        <el-table-column prop="contact" label="联系" min-width="140" />
        <el-table-column prop="website" label="网站" min-width="160" show-overflow-tooltip />
        <el-table-column label="状态" width="100">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 'verified' ? 'success' : row.status === 'suspended' ? 'danger' : 'warning'">{{ publisherStatus(row.status) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="200" fixed="right">
          <template #default="{ row }">
            <el-button v-if="row.status !== 'verified'" link type="success" size="small" @click="verifyPublisher(row)">验证</el-button>
            <el-button link type="danger" size="small" @click="removePublisher(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <p class="mc-hint">验证后的发布者可绑定到市场条目；条目公开截图地址：<code>/api/v1/market/center/entries/&lt;id&gt;/screenshot.svg</code>。</p>
      <div class="mc-head" style="margin-top: 12px">
        <span class="mc-hint">条目录像绑定</span>
      </div>
      <el-table :data="entries" size="small" border style="width: 100%">
        <el-table-column prop="id" label="条目" min-width="140" />
        <el-table-column label="截图" width="120">
          <template #default="{ row }">
            <a :href="`/api/v1/market/center/entries/${encodeURIComponent(row.id)}/screenshot.svg`" target="_blank" class="mc-hint">查看截图</a>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <el-dialog v-model="publisherDialog" title="新增发布者" width="480px">
      <el-form label-width="90px">
        <el-form-item label="名称"><el-input v-model="publisherForm.name" /></el-form-item>
        <el-form-item label="联系"><el-input v-model="publisherForm.contact" /></el-form-item>
        <el-form-item label="网站"><el-input v-model="publisherForm.website" placeholder="https://" /></el-form-item>
        <el-form-item label="备注"><el-input v-model="publisherForm.notes" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="publisherDialog = false">取消</el-button>
        <el-button type="primary" @click="addPublisher">保存</el-button>
      </template>
    </el-dialog>

    <div class="kp-card mc-card" v-loading="loading">
      <h3 class="mc-title">待审核条目</h3>
      <el-table :data="reviewQueue" size="small" border style="width: 100%">
        <el-table-column prop="id" label="ID" min-width="140" />
        <el-table-column label="类型" width="80"><template #default="{ row }">{{ row.kind === 'theme' ? '主题' : '插件' }}</template></el-table-column>
        <el-table-column prop="name" label="名称" min-width="140" />
        <el-table-column prop="version" label="版本" width="90" />
        <el-table-column prop="author" label="作者" width="120" />
        <el-table-column prop="description" label="描述" min-width="200" show-overflow-tooltip />
        <el-table-column label="操作" width="160" fixed="right">
          <template #default="{ row }">
            <el-button link type="success" size="small" @click="reviewEntry(row, true)">通过</el-button>
            <el-button link type="danger" size="small" @click="reviewEntry(row, false)">驳回</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>


    <div class="kp-card mc-card" v-loading="loading">
      <div class="mc-head">
        <h3 class="mc-title">结算账单</h3>
        <div>
          <el-button size="small" @click="exportPayoutsCSV">导出 CSV</el-button>
          <el-button size="small" @click="reconcilePayouts">对账检查</el-button>
          <el-button size="small" type="primary" @click="openPayout()">新增账单</el-button>
        </div>
      </div>
      <el-table :data="payouts" size="small" border style="width: 100%">
        <el-table-column prop="entry_id" label="条目" min-width="130" />
        <el-table-column prop="publisher_id" label="发布者" min-width="120" />
        <el-table-column prop="period" label="账期" width="90" />
        <el-table-column label="毛收入" width="90"><template #default="{ row }">{{ (row.gross_cents / 100).toFixed(2) }}</template></el-table-column>
        <el-table-column label="平台费" width="90"><template #default="{ row }">{{ (row.fee_cents / 100).toFixed(2) }}</template></el-table-column>
        <el-table-column label="净收入" width="90"><template #default="{ row }">{{ (row.net_cents / 100).toFixed(2) }}</template></el-table-column>
        <el-table-column prop="currency" label="币种" width="70" />
        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag size="small" :type="row.status === 'settled' ? 'success' : 'warning'">{{ row.status === 'settled' ? '已结算' : '待结算' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="note" label="备注" min-width="120" show-overflow-tooltip />
        <el-table-column label="操作" width="130" fixed="right">
          <template #default="{ row }">
            <el-button v-if="row.status !== 'settled'" link type="success" size="small" @click="settlePayout(row)">结算</el-button>
            <el-button link type="danger" size="small" @click="removePayout(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
      <p class="mc-hint">金额单位为分；平台费不得超过毛收入；已结算账单不可删除。</p>
    </div>

    <input
      ref="shotInput"
      type="file"
      accept="image/png,image/jpeg,image/webp,image/gif"
      hidden
      @change="uploadScreenshot"
    />

    <el-dialog v-model="payoutDialog" title="新增结算账单" width="480px">
      <el-form label-width="90px">
        <el-form-item label="市场条目">
          <el-select v-model="payoutForm.entry_id" clearable filterable style="width: 100%" @change="onPayoutEntryChange">
            <el-option v-for="e in entries" :key="e.id" :label="`${e.name || e.id} (${e.id})`" :value="e.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="发布者">
          <el-select v-model="payoutForm.publisher_id" clearable filterable style="width: 100%">
            <el-option v-for="p in publishers" :key="p.id" :label="`${p.name} (${p.id})`" :value="p.id" />
          </el-select>
        </el-form-item>
        <el-form-item label="账期"><el-input v-model="payoutForm.period" placeholder="如 2026-12" /></el-form-item>
        <el-form-item label="毛收入(分)"><el-input-number v-model="payoutForm.gross_cents" :min="0" :step="100" /></el-form-item>
        <el-form-item label="平台费(分)"><el-input-number v-model="payoutForm.fee_cents" :min="0" :max="payoutForm.gross_cents" :step="10" /></el-form-item>
        <el-form-item label="币种"><el-input v-model="payoutForm.currency" placeholder="CNY" /></el-form-item>
        <el-form-item label="备注"><el-input v-model="payoutForm.note" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="payoutDialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="savePayout">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="dialog" :title="editing ? '编辑条目' : '新建条目'" width="560px">
      <el-form label-width="90px">
        <el-form-item label="ID">
          <el-input v-model="form.id" :disabled="!!editing" placeholder="例如 seo-jsonld" />
        </el-form-item>
        <el-form-item label="类型">
          <el-select v-model="form.kind" style="width: 100%">
            <el-option label="插件" value="plugin" />
            <el-option label="主题" value="theme" />
          </el-select>
        </el-form-item>
        <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
        <el-form-item label="版本"><el-input v-model="form.version" /></el-form-item>
        <el-form-item label="作者"><el-input v-model="form.author" /></el-form-item>
        <el-form-item label="描述"><el-input v-model="form.description" type="textarea" :rows="3" /></el-form-item>
        <el-form-item label="上传包">
          <div class="mc-upload-row">
            <input type="file" accept=".kpkg,.zip,.json,image/*" :disabled="uploading" @change="onUploadFile" />
            <span v-if="uploading" class="mc-hint">上传中…</span>
          </div>
        </el-form-item>
        <el-form-item label="包文件名"><el-input v-model="form.file" placeholder="可选，data/market-center/ 下的文件名" /></el-form-item>
        <el-form-item label="包地址"><el-input v-model="form.package_url" placeholder="可选，外部下载地址" /></el-form-item>
        <el-form-item label="SHA-256"><el-input v-model="form.sha256" /></el-form-item>
        <el-form-item label="状态">
          <el-select v-model="form.status" style="width: 100%">
            <el-option label="待审核" value="pending" />
            <el-option label="已驳回" value="rejected" />
            <el-option label="上架" value="active" />
            <el-option label="隐藏" value="hidden" />
            <el-option label="下架" value="takedown" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialog = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="saveEntry">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import api from '../api'

const loading = ref(false)
const saving = ref(false)
const uploading = ref(false)
const entries = ref([])
const reports = ref([])
const reviewQueue = ref([])
const publishers = ref([])
const publisherDialog = ref(false)
const publisherForm = reactive({ name: '', contact: '', website: '', notes: '' })
const kindFilter = ref('')
const dialog = ref(false)
const editing = ref(null)
const form = reactive({
  id: '', kind: 'plugin', name: '', version: '', author: '', description: '',
  file: '', package_url: '', sha256: '', status: 'active'
})
const payouts = ref([])
const payoutDialog = ref(false)
const payoutForm = reactive({ entry_id: '', publisher_id: '', period: '', gross_cents: 0, fee_cents: 0, currency: 'CNY', note: '' })
const shotInput = ref(null)
const screenshotTarget = ref(null)

async function loadPayouts() {
  try {
    const data = await api.get('/market/center/admin/payouts')
    payouts.value = data.items || []
  } catch {
    payouts.value = []
  }
}

function pickScreenshot(row) {
  screenshotTarget.value = row
  if (shotInput.value) shotInput.value.click()
}

async function uploadScreenshot(e) {
  const input = e?.target
  const file = input?.files?.[0]
  const row = screenshotTarget.value
  if (!file || !row) return
  try {
    const fd = new FormData()
    fd.append('file', file)
    const r = await api.upload(`/market/center/admin/entries/${encodeURIComponent(row.id)}/screenshot`, fd, { silent: true })
    ElMessage.success(`截图已上传（${r.size || 0} 字节）`)
    await loadEntries()
  } catch (err) {
    ElMessage.error((err && err.message) || '截图上传失败')
  } finally {
    if (input) input.value = ''
    screenshotTarget.value = null
  }
}

function openPayout() {
  Object.assign(payoutForm, { entry_id: '', publisher_id: '', period: '', gross_cents: 0, fee_cents: 0, currency: 'CNY', note: '' })
  payoutDialog.value = true
}

function onPayoutEntryChange(id) {
  const entry = entries.value.find((e) => e.id === id)
  if (entry && entry.publisher_id) payoutForm.publisher_id = entry.publisher_id
}

async function savePayout() {
  saving.value = true
  try {
    await api.post('/market/center/admin/payouts', { ...payoutForm })
    ElMessage.success('账单已创建')
    payoutDialog.value = false
    await loadPayouts()
  } catch (e) {
    ElMessage.error((e && e.message) || '保存失败')
  } finally {
    saving.value = false
  }
}

async function settlePayout(row) {
  try {
    await api.post(`/market/center/admin/payouts/${encodeURIComponent(row.id)}/settle`)
    ElMessage.success('已结算')
    await loadPayouts()
  } catch (e) {
    ElMessage.error((e && e.message) || '结算失败')
  }
}

async function removePayout(row) {
  try {
    await ElMessageBox.confirm('删除这条结算账单？', '删除账单', { type: 'warning' })
  } catch { return }
  try {
    await api.del(`/market/center/admin/payouts/${encodeURIComponent(row.id)}`)
    ElMessage.success('已删除')
    await loadPayouts()
  } catch (e) {
    ElMessage.error((e && e.message) || '删除失败')
  }
}

function exportPayoutsCSV() {
  window.open('/api/v1/market/center/admin/payouts/export.csv', '_blank')
}

async function reconcilePayouts() {
  try {
    const r = await api.get('/market/center/admin/payouts/reconcile')
    const lines = [
      `检查账单：${r.checked || 0} 条`,
      `净收入合计：${((r.total_net_cents || 0) / 100).toFixed(2)}（已结算 ${((r.settled_net_cents || 0) / 100).toFixed(2)} / 待结算 ${((r.unsettled_net_cents || 0) / 100).toFixed(2)}）`,
      `异常：${(r.anomalies || []).length} 条`
    ]
    for (const a of (r.anomalies || []).slice(0, 8)) lines.push(`· ${a.id}: ${a.reason}`)
    await ElMessageBox.alert(lines.join('\n'), r.ok ? '对账通过' : '对账发现异常', { type: r.ok ? 'success' : 'warning' })
  } catch (e) {
    ElMessage.error((e && e.message) || '对账失败')
  }
}

function statusLabel(s) {
  return s === 'active' ? '上架' : s === 'hidden' ? '隐藏' : '下架'
}

function publisherStatus(s) {
  return s === 'verified' ? '已验证' : s === 'suspended' ? '已暂停' : '待验证'
}

async function loadPublishers() {
  try {
    const data = await api.get('/market/center/admin/publishers')
    publishers.value = data.items || []
  } catch {
    publishers.value = []
  }
}

async function addPublisher() {
  try {
    await api.post('/market/center/admin/publishers', { ...publisherForm })
    ElMessage.success('发布者已创建')
    publisherDialog.value = false
    Object.assign(publisherForm, { name: '', contact: '', website: '', notes: '' })
    await loadPublishers()
  } catch (e) {
    ElMessage.error((e && e.message) || '创建失败')
  }
}

async function verifyPublisher(row) {
  try {
    await api.post(`/market/center/admin/publishers/${encodeURIComponent(row.id)}/verify`)
    ElMessage.success('已验证')
    await loadPublishers()
  } catch (e) {
    ElMessage.error((e && e.message) || '验证失败')
  }
}

async function removePublisher(row) {
  try {
    await ElMessageBox.confirm('删除发布者后关联条目将解除绑定，确认删除？', '删除发布者', { type: 'warning' })
    await api.del(`/market/center/admin/publishers/${encodeURIComponent(row.id)}`)
    ElMessage.success('已删除')
    await loadPublishers()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error((e && e.message) || '删除失败')
  }
}

async function onUploadFile(e) {
  const input = e?.target
  const file = input?.files?.[0]
  if (!file) return
  uploading.value = true
  try {
    const fd = new FormData()
    fd.append('file', file)
    const r = await api.upload('/market/center/upload', fd, { silent: true })
    form.file = r.file || ''
    form.sha256 = r.sha256 || ''
    ElMessage.success(`已上传 ${r.file}（${r.size} 字节）`)
  } catch (err) {
    ElMessage.error((err && err.message) || '上传失败')
  } finally {
    uploading.value = false
    if (input) input.value = ''
  }
}

async function loadEntries() {
  const q = kindFilter.value ? `?kind=${encodeURIComponent(kindFilter.value)}` : ''
  const data = await api.get(`/market/center/admin/entries${q}`)
  entries.value = data.items || data.entries || []
}

async function loadReports() {
  const data = await api.get('/market/center/reports')
  reports.value = data.items || data.reports || []
}

async function loadAll() {
  loading.value = true
  try {
    await Promise.all([loadEntries(), loadReports(), loadReview(), loadPublishers(), loadPayouts()])
  } catch (e) {
    ElMessage.error((e && e.message) || '加载失败')
  } finally {
    loading.value = false
  }
}

async function loadReview() {
  const data = await api.get('/market/center/admin/review')
  reviewQueue.value = data.items || []
}

async function reviewEntry(row, approve) {
  try {
    await api.post(`/market/center/entries/${encodeURIComponent(row.id)}/review`, { approve })
    ElMessage.success(approve ? '已通过并上架' : '已驳回')
    await loadAll()
  } catch (e) {
    ElMessage.error((e && e.message) || '审核失败')
  }
}

function openEntry(row) {
  editing.value = row || null
  Object.assign(form, {
    id: row ? row.id : '',
    kind: row ? row.kind : 'plugin',
    name: row ? row.name : '',
    version: row ? row.version : '',
    author: row ? row.author : '',
    description: row ? row.description : '',
    file: row ? row.file : '',
    package_url: row ? row.package_url : '',
    sha256: row ? row.sha256 : '',
    status: row ? row.status : 'active'
  })
  dialog.value = true
}

async function saveEntry() {
  saving.value = true
  try {
    const payload = { ...form }
    if (editing.value) {
      await api.put(`/market/center/entries/${encodeURIComponent(editing.value.id)}`, payload)
      ElMessage.success('条目已更新')
    } else {
      await api.post('/market/center/entries', payload)
      ElMessage.success('条目已创建')
    }
    dialog.value = false
    await loadEntries()
  } catch (e) {
    ElMessage.error((e && e.message) || '保存失败')
  } finally {
    saving.value = false
  }
}

async function removeEntry(row) {
  try {
    await ElMessageBox.confirm(`删除条目「${row.name || row.id}」？`, '删除条目', { type: 'warning' })
  } catch { return }
  try {
    await api.del(`/market/center/entries/${encodeURIComponent(row.id)}`)
    ElMessage.success('已删除')
    await loadEntries()
  } catch (e) {
    ElMessage.error((e && e.message) || '删除失败')
  }
}

async function resolveReport(row, takedown) {
  try {
    await api.post(`/market/center/reports/${encodeURIComponent(row.id)}/resolve`, { takedown })
    ElMessage.success(takedown ? '已下架并处理' : '已标记处理')
    await loadAll()
  } catch (e) {
    ElMessage.error((e && e.message) || '处理失败')
  }
}

onMounted(loadAll)
</script>

<style scoped>
.mc-card { padding: 16px; margin-bottom: 14px; }
.mc-head { display: flex; justify-content: space-between; align-items: center; margin-bottom: 10px; gap: 10px; }
.mc-title { margin: 0; font-size: 14px; font-weight: 600; }
.mc-hint { font-size: 12px; color: var(--kp-muted); margin: 10px 0 0; line-height: 1.7; }
@media (max-width: 640px) {
  .mc-head { flex-direction: column; align-items: stretch; }
}
</style>
