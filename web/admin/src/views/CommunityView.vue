<template>
  <div class="community-page">
    <div class="page-head">
      <div>
        <h1>社区与表单</h1>
        <p class="muted">读者会员、邮件订阅、表单收集、Webmention 与内容类型，都在这里管理。</p>
      </div>
      <el-button @click="loadAll">刷新</el-button>
    </div>

    <el-tabs v-model="tab" @tab-change="loadTab">
      <el-tab-pane label="读者会员" name="readers">
        <div class="tool-row">
          <span>共 {{ readers.length }} 位读者<span v-if="selectedReaders.length">，已选 {{ selectedReaders.length }} 位</span></span>
          <div v-if="can('user:manage')" class="reader-batch-actions">
            <el-button :disabled="!selectedReaders.length" :loading="readerBatchBusy" @click="batchReaderPlan('member', 365)">批量设为会员</el-button>
            <el-button :disabled="!selectedReaders.length" :loading="readerBatchBusy" @click="batchReaderPlan('member', 30)">延长 30 天</el-button>
            <el-button :disabled="!selectedReaders.length" :loading="readerBatchBusy" @click="batchReaderPlan('free')">批量设为免费</el-button>
            <el-button @click="exportReaders">导出 CSV</el-button>
          </div>
        </div>
        <el-table :data="readers" v-loading="loading" empty-text="还没有读者账号" @selection-change="onReaderSelection">
          <el-table-column type="selection" width="44" />
          <el-table-column prop="name" label="名称" min-width="120" />
          <el-table-column prop="email" label="邮箱" min-width="200" />
          <el-table-column label="套餐" width="120">
            <template #default="{ row }">
              <el-tag :type="row.plan === 'member' ? 'success' : 'info'">{{ row.plan === 'member' ? '会员' : '免费' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="status" label="状态" width="100" />
          <el-table-column label="到期" width="160">
            <template #default="{ row }">{{ row.plan_expires_at ? row.plan_expires_at.slice(0, 10) : '—' }}</template>
          </el-table-column>
          <el-table-column label="操作" width="200">
            <template #default="{ row }">
              <el-button size="small" @click="setPlan(row, 'free')">设为免费</el-button>
              <el-button size="small" type="primary" @click="setPlan(row, 'member')">设为会员</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="邮件订阅" name="newsletter">
        <div class="tool-row">
          <span>共 {{ newsletter.length }} 条订阅</span>
          <el-button type="primary" @click="broadcastVisible = true">群发邮件</el-button>
        </div>
        <el-table :data="newsletter" empty-text="还没有订阅">
          <el-table-column prop="email" label="邮箱" min-width="220" />
          <el-table-column prop="status" label="状态" width="130" />
          <el-table-column label="订阅时间" width="170">
            <template #default="{ row }">{{ (row.created_at || '').slice(0, 16).replace('T', ' ') }}</template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="表单" name="forms">
        <div class="tool-row">
          <span>共 {{ forms.length }} 个表单</span>
          <el-button type="primary" @click="openForm()">新建表单</el-button>
        </div>
        <el-table :data="forms" empty-text="还没有表单">
          <el-table-column prop="slug" label="标识" width="160" />
          <el-table-column prop="name" label="名称" min-width="160" />
          <el-table-column prop="enabled" label="启用" width="90">
            <template #default="{ row }">{{ row.enabled ? '是' : '否' }}</template>
          </el-table-column>
          <el-table-column link label="操作" width="230">
            <template #default="{ row }">
              <el-button size="small" @click="viewSubmissions(row)">提交记录</el-button>
              <el-button size="small" @click="openForm(row)">编辑</el-button>
              <el-button size="small" type="danger" @click="removeForm(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="Webmention" name="webmentions">
        <el-table :data="webmentions" empty-text="还没有 Webmention">
          <el-table-column prop="source" label="来源" min-width="200" show-overflow-tooltip />
          <el-table-column prop="target" label="目标" min-width="160" show-overflow-tooltip />
          <el-table-column prop="status" label="状态" width="100" />
          <el-table-column label="操作" width="220">
            <template #default="{ row }">
              <el-button size="small" type="success" @click="setWm(row, 'approved')">通过</el-button>
              <el-button size="small" @click="setWm(row, 'spam')">垃圾</el-button>
              <el-button size="small" type="danger" @click="setWm(row, 'rejected')">拒绝</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="内容类型" name="types">
        <div class="tool-row">
          <span>共 {{ types.length }} 个内容类型</span>
          <el-button type="primary" @click="openType()">新建类型</el-button>
        </div>
        <el-table :data="types" empty-text="还没有内容类型">
          <el-table-column prop="slug" label="标识" width="160" />
          <el-table-column prop="name" label="名称" min-width="160" />
          <el-table-column prop="fields" label="字段" min-width="220" show-overflow-tooltip />
          <el-table-column label="操作" width="160">
            <template #default="{ row }">
              <el-button size="small" @click="openType(row)">编辑</el-button>
              <el-button size="small" type="danger" @click="removeType(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane v-if="can('content:approve')" label="读者投稿" name="submissions">
        <div class="tool-row sub-toolbar">
          <div class="sub-filters">
            <el-select v-model="subsStatus" style="width: 140px" @change="onSubsStatusChange">
              <el-option label="全部状态" value="" />
              <el-option label="待审核" value="pending" />
              <el-option label="已通过" value="approved" />
              <el-option label="已驳回" value="rejected" />
            </el-select>
            <span class="sub-count">共 {{ subsTotal }} 篇投稿</span>
          </div>
          <el-button :loading="subsLoading" @click="loadSubmissions">刷新</el-button>
        </div>
        <el-table :data="subs" v-loading="subsLoading" empty-text="还没有读者投稿">
          <el-table-column label="标题" min-width="220">
            <template #default="{ row }">
              <button type="button" class="sub-title-link" @click="openSubPreview(row)">
                {{ row.title || '（无标题）' }}
              </button>
            </template>
          </el-table-column>
          <el-table-column label="读者" min-width="170">
            <template #default="{ row }">
              <div class="sub-reader">
                <span>{{ row.reader_name || row.reader_email || '—' }}</span>
                <small v-if="row.reader_name && row.reader_email" class="sub-email">{{ row.reader_email }}</small>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="投稿时间" width="160">
            <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="状态" width="96">
            <template #default="{ row }">
              <el-tag :type="subStatusType(row.status)" effect="light">{{ subStatusLabel(row.status) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="236" fixed="right">
            <template #default="{ row }">
              <el-button size="small" @click="openSubPreview(row)">查看</el-button>
              <template v-if="row.status === 'pending'">
                <el-button
                  size="small"
                  type="success"
                  :loading="subBusy === row.id"
                  @click="approveSubmission(row)"
                >通过</el-button>
                <el-button size="small" type="danger" @click="openReject(row)">驳回</el-button>
              </template>
            </template>
          </el-table-column>
        </el-table>
        <div v-if="subsTotal > SUBS_LIMIT" class="sub-pager">
          <el-pagination
            layout="prev, pager, next"
            :total="subsTotal"
            :page-size="SUBS_LIMIT"
            :current-page="subsPage"
            background
            @current-change="onSubsPageChange"
          />
        </div>
      </el-tab-pane>
    </el-tabs>

    <el-dialog v-model="formVisible" :title="form.id ? '编辑表单' : '新建表单'" width="520px">
      <el-form label-position="top">
        <el-form-item label="标识（slug）"><el-input v-model="form.slug" /></el-form-item>
        <el-form-item label="名称"><el-input v-model="form.name" /></el-form-item>
        <el-form-item label="字段定义（JSON 数组）"><el-input v-model="form.fieldsText" type="textarea" :rows="6" /></el-form-item>
        <el-form-item label="成功提示"><el-input v-model="form.success_text" /></el-form-item>
        <el-form-item label="通知邮箱（可选）"><el-input v-model="form.notify_email" /></el-form-item>
        <el-form-item label="启用"><el-switch v-model="form.enabled" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="formVisible = false">取消</el-button>
        <el-button type="primary" @click="saveForm">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="typeVisible" :title="type.id ? '编辑内容类型' : '新建内容类型'" width="520px">
      <el-form label-position="top">
        <el-form-item label="标识（slug）"><el-input v-model="type.slug" /></el-form-item>
        <el-form-item label="名称"><el-input v-model="type.name" /></el-form-item>
        <el-form-item label="字段定义（JSON 数组）"><el-input v-model="type.fieldsText" type="textarea" :rows="6" /></el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="typeVisible = false">取消</el-button>
        <el-button type="primary" @click="saveType">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="broadcastVisible" title="群发邮件" width="520px">
      <el-form label-position="top">
        <el-form-item label="标题"><el-input v-model="broadcast.subject" /></el-form-item>
        <el-form-item label="正文"><el-input v-model="broadcast.content" type="textarea" :rows="7" /></el-form-item>
        <el-form-item label="收件人分组">
          <el-select v-model="broadcast.segment" style="width: 100%">
            <el-option label="全部订阅者" value="all" />
            <el-option label="仅会员读者" value="member" />
            <el-option label="仅免费读者" value="free" />
          </el-select>
        </el-form-item>
        <el-form-item label="定时发送（可留空）">
          <el-input v-model="broadcast.scheduled_at" placeholder="2026-12-20T09:00:00+08:00" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="broadcastVisible = false">取消</el-button>
        <el-button type="primary" @click="sendBroadcast">发送</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="subsVisible" :title="'提交记录 · ' + (subsForm?.name || '')" width="680px">
      <el-table :data="submissions" empty-text="还没有提交">
        <el-table-column prop="data" label="内容" min-width="300" show-overflow-tooltip />
        <el-table-column prop="created_at" label="时间" width="160" />
      </el-table>
    </el-dialog>

    <el-dialog v-model="subPreviewVisible" :title="'投稿正文 · ' + (subPreview?.title || '')" width="min(720px, 94vw)">
      <template v-if="subPreview">
        <div class="sub-meta">
          <span>读者：{{ subPreview.reader_name || '—' }}<template v-if="subPreview.reader_email">（{{ subPreview.reader_email }}）</template></span>
          <span>投稿时间：{{ formatDate(subPreview.created_at) }}</span>
          <span>状态：{{ subStatusLabel(subPreview.status) }}</span>
        </div>
        <div v-if="subPreview.note" class="sub-note">审核备注：{{ subPreview.note }}</div>
        <pre class="sub-body">{{ subPreview.content_raw || '（无正文）' }}</pre>
      </template>
      <template #footer>
        <el-button @click="subPreviewVisible = false">关闭</el-button>
        <template v-if="subPreview && subPreview.status === 'pending'">
          <el-button type="danger" @click="openReject(subPreview)">驳回</el-button>
          <el-button
            type="success"
            :loading="subBusy === subPreview.id"
            @click="approveSubmission(subPreview)"
          >通过</el-button>
        </template>
      </template>
    </el-dialog>

    <el-dialog v-model="rejectVisible" :title="'驳回投稿 · ' + (rejectTarget?.title || '')" width="min(520px, 92vw)">
      <el-form label-position="top">
        <el-form-item label="驳回原因（可选，300 字内）">
          <el-input
            v-model="rejectNote"
            type="textarea"
            :rows="4"
            maxlength="300"
            show-word-limit
            placeholder="告诉读者为什么未通过，便于修改后重新投稿"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="rejectVisible = false">取消</el-button>
        <el-button type="danger" :loading="rejecting" @click="submitReject">确认驳回</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import api, { buildQuery } from '../api'
import { can } from '../session'
import { formatDate } from '../utils'

const route = useRoute()

const tab = ref('readers')
const loading = ref(false)
const readers = ref([])
const newsletter = ref([])
const forms = ref([])
const webmentions = ref([])
const types = ref([])
const formVisible = ref(false)
const typeVisible = ref(false)
const broadcastVisible = ref(false)
const subsVisible = ref(false)
const subsForm = ref(null)
const submissions = ref([])
const form = reactive({ id: '', slug: '', name: '', fieldsText: '[]', success_text: '提交成功，感谢反馈。', notify_email: '', enabled: true })
const type = reactive({ id: '', slug: '', name: '', fieldsText: '[]' })
const broadcast = reactive({ subject: '', content: '', segment: 'all', scheduled_at: '' })

const TABS = ['readers', 'newsletter', 'forms', 'webmentions', 'types', 'submissions']
const SUBS_LIMIT = 20
const subs = ref([])
const subsTotal = ref(0)
const subsStatus = ref('')
const subsPage = ref(1)
const subsLoading = ref(false)
const subBusy = ref('')
const subPreviewVisible = ref(false)
const subPreview = ref(null)
const rejectVisible = ref(false)
const rejectTarget = ref(null)
const rejectNote = ref('')
const rejecting = ref(false)
const selectedReaders = ref([])
const readerBatchBusy = ref(false)

function onReaderSelection(rows) {
  selectedReaders.value = rows || []
}

async function batchReaderPlan(plan, extendDays = 0) {
  if (!selectedReaders.value.length) return
  const count = selectedReaders.value.length
  const actionLabel = plan === 'free' ? '设为免费' : (extendDays === 30 ? '延长 30 天' : '设为会员（365 天）')
  try {
    await ElMessageBox.confirm(`将选中的 ${count} 位读者${actionLabel}？`, '批量调整读者', { type: 'warning' })
  } catch {
    return
  }
  readerBatchBusy.value = true
  try {
    const payload = plan === 'member'
      ? { ids: selectedReaders.value.map(r => r.id), plan, extend_days: extendDays || 0 }
      : { ids: selectedReaders.value.map(r => r.id), plan, clear_expiry: true }
    const data = await api.post('/readers/batch', payload)
    ElMessage.success(`已更新 ${data.affected || 0} 位读者${data.failed && data.failed.length ? '，' + data.failed.length + ' 位失败' : ''}`)
    await loadTab()
  } catch (e) {
    ElMessage.error(e?.message || '批量调整失败')
  } finally {
    readerBatchBusy.value = false
  }
}

function exportReaders() {
  window.open('/api/v1/readers/export', '_blank')
}

async function loadTab() {
  loading.value = true
  try {
    if (tab.value === 'readers') {
      const r = await api.get('/readers'); readers.value = r.items || []
    } else if (tab.value === 'newsletter') {
      const r = await api.get('/newsletter'); newsletter.value = r.items || []
    } else if (tab.value === 'forms') {
      const r = await api.get('/forms'); forms.value = r.items || []
    } else if (tab.value === 'webmentions') {
      const r = await api.get('/webmentions'); webmentions.value = r.items || []
    } else if (tab.value === 'types') {
      const r = await api.get('/content-types'); types.value = r.items || []
    } else if (tab.value === 'submissions') {
      await loadSubmissions()
    }
  } catch (e) {
    ElMessage.error(e?.message || '加载失败')
  } finally { loading.value = false }
}
function loadAll() { loadTab() }

function subStatusLabel(status) {
  if (status === 'approved') return '已通过'
  if (status === 'rejected') return '已驳回'
  if (status === 'pending') return '待审核'
  return status || '—'
}

function subStatusType(status) {
  if (status === 'approved') return 'success'
  if (status === 'rejected') return 'danger'
  if (status === 'pending') return 'warning'
  return 'info'
}

async function loadSubmissions() {
  if (!can('content:approve')) return
  subsLoading.value = true
  try {
    const r = await api.get('/submissions' + buildQuery({
      status: subsStatus.value,
      limit: SUBS_LIMIT,
      offset: (subsPage.value - 1) * SUBS_LIMIT
    }))
    subs.value = r.items || []
    subsTotal.value = r.total || 0
  } catch {
    subs.value = []
    subsTotal.value = 0
  } finally {
    subsLoading.value = false
  }
}

function onSubsStatusChange() {
  subsPage.value = 1
  loadSubmissions()
}

function onSubsPageChange(page) {
  subsPage.value = page
  loadSubmissions()
}

function openSubPreview(row) {
  subPreview.value = row
  subPreviewVisible.value = true
}

async function approveSubmission(row) {
  try {
    await ElMessageBox.confirm(
      '通过投稿「' + (row.title || '（无标题）') + '」将生成一篇已发布文章，确认通过？',
      '通过投稿',
      { type: 'info', confirmButtonText: '通过并发布', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  subBusy.value = row.id
  try {
    await api.post('/submissions/' + encodeURIComponent(row.id) + '/approve', {})
    ElMessage.success('已通过投稿并生成文章')
    if (subPreview.value && subPreview.value.id === row.id) subPreviewVisible.value = false
    await loadSubmissions()
  } catch {
    /* api 已提示 */
  } finally {
    subBusy.value = ''
  }
}

function openReject(row) {
  rejectTarget.value = row
  rejectNote.value = ''
  subPreviewVisible.value = false
  rejectVisible.value = true
}

async function submitReject() {
  if (!rejectTarget.value) return
  const note = rejectNote.value.trim()
  if (note.length > 300) {
    ElMessage.warning('驳回原因不能超过 300 字')
    return
  }
  rejecting.value = true
  try {
    await api.post('/submissions/' + encodeURIComponent(rejectTarget.value.id) + '/reject', { note })
    ElMessage.success('已驳回投稿')
    rejectVisible.value = false
    rejectTarget.value = null
    await loadSubmissions()
  } catch {
    /* api 已提示 */
  } finally {
    rejecting.value = false
  }
}

async function setPlan(row, plan) {
  try {
    await api.put('/readers/' + row.id, { plan, plan_expires_at: plan === 'member' ? new Date(Date.now() + 365 * 86400e3).toISOString() : '' })
    ElMessage.success('已更新')
    loadTab()
  } catch (e) { ElMessage.error(e?.message || '更新失败') }
}

function openForm(row) {
  Object.assign(form, { id: row?.id || '', slug: row?.slug || '', name: row?.name || '', fieldsText: row?.fields || '[]', success_text: row?.success_text || '提交成功，感谢反馈。', notify_email: row?.notify_email || '', enabled: row ? !!row.enabled : true })
  formVisible.value = true
}
async function saveForm() {
  try {
    const fields = JSON.parse(form.fieldsText || '[]')
    if (!Array.isArray(fields)) throw new Error('字段定义必须是 JSON 数组')
    await api.post('/forms', { id: form.id, slug: form.slug, name: form.name, fields, success_text: form.success_text, notify_email: form.notify_email, enabled: form.enabled })
    formVisible.value = false
    ElMessage.success('已保存')
    loadTab()
  } catch (e) { ElMessage.error(e?.message || '保存失败') }
}
async function removeForm(row) {
  try {
    await ElMessageBox.confirm('确定删除表单「' + row.name + '」？', '删除表单', { type: 'warning' })
    await api.del('/forms/' + row.id)
    ElMessage.success('已删除')
    loadTab()
  } catch (e) { if (e !== 'cancel') ElMessage.error(e?.message || '删除失败') }
}
async function viewSubmissions(row) {
  subsForm.value = row
  subsVisible.value = true
  try {
    const r = await api.get('/forms/' + row.id + '/submissions')
    submissions.value = (r.items || []).map(x => ({ ...x, data: typeof x.data === 'string' ? x.data : JSON.stringify(x.data) }))
  } catch (e) { ElMessage.error(e?.message || '加载失败') }
}

async function setWm(row, status) {
  try {
    await api.post('/webmentions/' + row.id + '/status', { status })
    ElMessage.success('已更新')
    loadTab()
  } catch (e) { ElMessage.error(e?.message || '更新失败') }
}

function openType(row) {
  Object.assign(type, { id: row?.id || '', slug: row?.slug || '', name: row?.name || '', fieldsText: row?.fields || '[]' })
  typeVisible.value = true
}
async function saveType() {
  try {
    const fields = JSON.parse(type.fieldsText || '[]')
    if (!Array.isArray(fields)) throw new Error('字段定义必须是 JSON 数组')
    await api.post('/content-types', { id: type.id, slug: type.slug, name: type.name, fields })
    typeVisible.value = false
    ElMessage.success('已保存')
    loadTab()
  } catch (e) { ElMessage.error(e?.message || '保存失败') }
}
async function removeType(row) {
  try {
    await ElMessageBox.confirm('确定删除内容类型「' + row.name + '」？', '删除类型', { type: 'warning' })
    await api.del('/content-types/' + row.id)
    ElMessage.success('已删除')
    loadTab()
  } catch (e) { if (e !== 'cancel') ElMessage.error(e?.message || '删除失败') }
}

async function sendBroadcast() {
  try {
    const r = await api.post('/newsletter/broadcast', { subject: broadcast.subject, content: broadcast.content, segment: broadcast.segment, scheduled_at: broadcast.scheduled_at })
    if (r && r.queued) ElMessage.success('已加入定时队列，将于 ' + r.run_at + ' 发送')
    else ElMessage.success('已发送 ' + r.sent + ' / ' + r.total)
    broadcastVisible.value = false
  } catch (e) { ElMessage.error(e?.message || '发送失败') }
}

function tabFromQuery() {
  const raw = route.query.tab
  const value = Array.isArray(raw) ? raw[0] : raw
  if (value && TABS.includes(value) && (value !== 'submissions' || can('content:approve'))) return value
  return 'readers'
}

onMounted(() => {
  tab.value = tabFromQuery()
  loadTab()
})

watch(
  () => route.query.tab,
  () => {
    const next = tabFromQuery()
    if (next !== tab.value) {
      tab.value = next
      loadTab()
    }
  }
)
</script>

<style scoped>
.page-head { display: flex; justify-content: space-between; align-items: flex-start; gap: 16px; margin-bottom: 16px; }
.muted { color: var(--el-text-color-secondary); font-size: 13px; margin: 6px 0 0; }
.tool-row { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: 10px; margin-bottom: 10px; }
.reader-batch-actions { display: flex; gap: 8px; flex-wrap: wrap; }
.sub-toolbar { flex-wrap: wrap; gap: 10px; }
.sub-filters { display: flex; align-items: center; gap: 10px; flex-wrap: wrap; }
.sub-count { color: var(--el-text-color-secondary); font-size: 13px; }
.sub-reader { display: flex; flex-direction: column; gap: 1px; min-width: 0; }
.sub-email { color: var(--el-text-color-secondary); font-size: 11px; }
.sub-title-link { padding: 0; border: 0; background: none; color: var(--el-color-primary); font: inherit; font-weight: 600; text-align: left; cursor: pointer; word-break: break-word; }
.sub-title-link:hover { text-decoration: underline; }
.sub-pager { display: flex; justify-content: flex-end; margin-top: 14px; }
.sub-meta { display: flex; flex-wrap: wrap; gap: 6px 18px; margin-bottom: 10px; font-size: 12px; color: var(--el-text-color-secondary); }
.sub-note { margin-bottom: 10px; padding: 8px 12px; border-radius: 8px; font-size: 13px; color: var(--el-text-color-regular); background: var(--el-fill-color-light); }
.sub-body { margin: 0; padding: 12px 14px; max-height: 55vh; overflow: auto; white-space: pre-wrap; word-break: break-word; font-family: inherit; font-size: 13px; line-height: 1.75; color: var(--el-text-color-primary); background: var(--el-fill-color-light); border: 1px solid var(--el-border-color-lighter); border-radius: 10px; }
@media (max-width: 720px) {
  .page-head { flex-direction: column; }
  .sub-toolbar { flex-direction: column; align-items: stretch; }
}
</style>
