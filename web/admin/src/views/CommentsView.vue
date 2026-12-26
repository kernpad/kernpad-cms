<template>
  <div>
    <PageHeader :title="t('page.comments.title')" :description="t('page.comments.subtitle')">
      <el-button @click="refresh">
        <el-icon><Refresh /></el-icon>{{ t('common.refresh') }}</el-button>
    </PageHeader>

    <el-tabs v-model="activeStatus" class="comment-tabs" @tab-change="onTabChange">
      <el-tab-pane :label="t('comments.tab.pending')" name="pending" />
      <el-tab-pane :label="t('status.approved')" name="approved" />
      <el-tab-pane :label="t('comments.tab.spam')" name="spam" />
      <el-tab-pane :label="t('common.trash')" name="trash" />
      <el-tab-pane name="reports">
        <template #label>
          <span class="report-tab-label">
            举报
            <span v-if="openReports > 0" class="report-tab-count">{{ reportBadge }}</span>
          </span>
        </template>
      </el-tab-pane>
      <el-tab-pane :label="t('comments.tab.replies')" name="replies" />
    </el-tabs>

    <div v-if="activeStatus !== 'reports'" class="comment-summary">
      <span class="muted text-xs">{{ t('comments.summary', { label: currentLabel, count: total }) }}</span>
    </div>

    <div v-if="activeStatus === 'reports'" class="report-panel">
      <div class="report-toolbar">
        <el-radio-group v-model="reportFilter" size="small" @change="reportPage = 1; loadReports()">
          <el-radio-button value="open">待处理</el-radio-button>
          <el-radio-button value="all">全部</el-radio-button>
        </el-radio-group>
        <span class="muted text-xs">
          待处理 {{ openReports }} 条<template v-if="reportFilter === 'all'">
            · 共 {{ reportItems.length }} 条</template
          >
        </span>
        <span class="grow"></span>
        <el-button size="small" @click="loadReports">
          <el-icon><Refresh /></el-icon>刷新
        </el-button>
      </div>

      <div class="kp-card table-card report-card">
        <el-table
          v-loading="reportLoading"
          :data="reportItems"
          row-key="id"
          class="report-table"
          style="width: 100%"
        >
          <el-table-column label="评论内容" min-width="250" show-overflow-tooltip>
            <template #default="{ row }">
              <span class="rp-body">{{ plain(row.comment_body) || '（评论内容为空）' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="作者" width="120" show-overflow-tooltip>
            <template #default="{ row }">{{ row.comment_author || '匿名读者' }}</template>
          </el-table-column>
          <el-table-column label="所属内容" min-width="170" show-overflow-tooltip>
            <template #default="{ row }">{{ row.content_title || '（内容已删除）' }}</template>
          </el-table-column>
          <el-table-column label="原因" width="132">
            <template #default="{ row }">
              <el-tag size="small" effect="plain" :type="reasonTagType(row.reason)">
                {{ reasonText(row.reason) }}
              </el-tag>
              <div v-if="row.status !== 'open'" class="rp-handled">
                {{ reportStatusText(row.status) }}
                <span v-if="row.handled_at" class="rp-sub"> · {{ formatDate(row.handled_at) }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="时间" width="150">
            <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="200" fixed="right">
            <template #default="{ row }">
              <template v-if="row.status === 'open'">
                <el-button
                  size="small"
                  :loading="reportBusyId === row.id && reportBusyAction === 'dismiss'"
                  :disabled="reportBusyId === row.id && reportBusyAction !== 'dismiss'"
                  @click="resolveReport(row, 'dismiss')"
                >
                  驳回
                </el-button>
                <el-button
                  size="small"
                  type="danger"
                  plain
                  :loading="reportBusyId === row.id && reportBusyAction === 'remove'"
                  :disabled="reportBusyId === row.id && reportBusyAction !== 'remove'"
                  @click="resolveReport(row, 'remove')"
                >
                  删除评论
                </el-button>
              </template>
              <span v-else class="muted text-xs">已处理</span>
            </template>
          </el-table-column>
          <template #empty>
            <el-empty :description="reportEmptyText" :image-size="90" />
          </template>
        </el-table>
        <div class="report-pager">
          <el-pagination
            v-model:current-page="reportPage"
            :page-size="REPORT_PAGE_SIZE"
            :total="reportTotal"
            layout="prev, pager, next"
            background
            small
            @current-change="loadReports"
          />
        </div>
      </div>
    </div>

    <div v-else-if="loading && !items.length" class="comment-list">
      <div v-for="n in 3" :key="n" class="kp-card comment-card comment-skeleton">
        <div class="sk-avatar"></div>
        <div class="sk-body">
          <div class="sk-line w40"></div>
          <div class="sk-line w80"></div>
          <div class="sk-line w60"></div>
        </div>
      </div>
    </div>

    <div v-else v-loading="loading" class="comment-list">
      <div v-for="row in items" :key="row.id" class="kp-card comment-card">
        <div class="comment-avatar">{{ initial(row.author) }}</div>
        <div class="comment-main">
          <div class="comment-head">
            <strong>{{ row.author || t('comments.anonymous') }}</strong>
            <span v-if="row.parent_author" class="reply-badge" :title="t('comments.replyTitle', { author: row.parent_author })">
              回复 @{{ row.parent_author }}
            </span>
            <a v-if="row.email" :href="`mailto:${row.email}`" class="comment-email">{{ row.email }}</a>
            <span class="comment-time">{{ formatDate(row.created_at) }}</span>
            <span class="status-pill" :class="row.status">
              <span class="kp-dot"></span>{{ statusText(row.status) }}
            </span>
          </div>

          <div class="comment-on">
            {{ t('comments.on') }}
            <router-link v-if="row.content_id" :to="`/content/${row.content_id}`">
              {{ row.post_title || t('comments.untitledPost') }}
            </router-link>
            <span v-else>{{ row.post_title || t('comments.deletedPost') }}</span>
          </div>

          <div class="comment-body">{{ plain(row.body) }}</div>

          <div v-if="can('comment:moderate')" class="comment-actions">
            <template v-if="activeStatus === 'pending'">
              <el-button
                size="small"
                type="primary"
                :loading="busyId === row.id"
                @click="setStatus(row, 'approved')"
              >
                {{ t('comments.approve') }}
              </el-button>
              <el-button size="small" @click="setStatus(row, 'spam')">{{ t('comments.markSpam') }}</el-button>
              <el-button size="small" text @click="setStatus(row, 'trash')">{{ t('comments.moveToTrash') }}</el-button>
            </template>
            <template v-else-if="activeStatus === 'approved'">
              <el-button size="small" @click="setStatus(row, 'spam')">{{ t('comments.markSpam') }}</el-button>
              <el-button size="small" text @click="setStatus(row, 'trash')">移入回收站</el-button>
            </template>
            <template v-else-if="activeStatus === 'spam'">
              <el-button size="small" type="primary" @click="setStatus(row, 'approved')">不是垃圾</el-button>
              <el-button size="small" text @click="setStatus(row, 'trash')">移入回收站</el-button>
            </template>
            <template v-else-if="activeStatus === 'replies'">
              <el-button
                v-if="row.status !== 'approved'"
                size="small"
                type="primary"
                :loading="busyId === row.id"
                @click="setStatus(row, 'approved')"
              >
                {{ t('comments.approve') }}
              </el-button>
              <el-button v-if="row.status !== 'spam'" size="small" @click="setStatus(row, 'spam')">
                {{ t('comments.markSpam') }}
              </el-button>
              <el-button
                v-if="row.status !== 'trash'"
                size="small"
                text
                @click="setStatus(row, 'trash')"
              >
                移入回收站
              </el-button>
            </template>
            <template v-else>
              <el-button size="small" type="primary" @click="setStatus(row, 'approved')">恢复评论</el-button>
            </template>
            <el-button size="small" @click="openReply(row)">回复</el-button>
            <template v-if="activeStatus === 'replies' && canManageReply(row)">
              <el-button size="small" @click="openEdit(row)">{{ t('common.edit') }}</el-button>
              <el-button size="small" text type="warning" @click="withdraw(row)">撤回</el-button>
            </template>
            <span class="grow"></span>
            <el-button link type="danger" @click="remove(row)">彻底删除</el-button>
          </div>
        </div>
      </div>

      <EmptyState
        v-if="!loading && !items.length"
        :title="emptyText.title"
        :description="emptyText.description"
      />

      <div v-if="total > pageSize" class="pager">
        <span class="total">第 {{ page }} 页 · 共 {{ total }} 条</span>
        <el-pagination
          layout="prev, pager, next"
          :total="total"
          :page-size="pageSize"
          :current-page="page"
          background
          @current-change="onPage"
        />
      </div>
    </div>

    <el-dialog
      v-model="replyVisible"
      title="回复评论"
      width="min(520px, 92vw)"
      @closed="resetReply"
    >
      <div v-if="replyTarget" class="reply-quote">
        <div class="reply-quote-head">
          <strong>{{ replyTarget.author || '匿名读者' }}</strong>
          <span
            v-if="replyTarget.parent_author"
            class="reply-badge"
            :title="`回复 @${replyTarget.parent_author}`"
          >
            回复 @{{ replyTarget.parent_author }}
          </span>
          <span class="comment-time">{{ formatDate(replyTarget.created_at) }}</span>
        </div>
        <p class="reply-quote-body">{{ replyExcerpt }}</p>
      </div>

      <el-form label-position="top" @submit.prevent>
        <el-form-item label="回复内容" required>
          <el-input
            v-model="replyBody"
            type="textarea"
            :rows="4"
            maxlength="2000"
            show-word-limit
            placeholder="写下你的回复，会以邮件通知给对方…"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="replyVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button
          type="primary"
          :loading="replySaving"
          :disabled="!replyBody.trim()"
          @click="sendReply"
        >
          发送回复
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="editVisible"
      title="编辑回复"
      width="min(520px, 92vw)"
      @closed="resetEdit"
    >
      <div v-if="editTarget" class="reply-quote">
        <div class="reply-quote-head">
          <strong>{{ editTarget.author || '匿名读者' }}</strong>
          <span
            v-if="editTarget.parent_author"
            class="reply-badge"
            :title="`回复 @${editTarget.parent_author}`"
          >
            回复 @{{ editTarget.parent_author }}
          </span>
          <span class="comment-time">{{ formatDate(editTarget.created_at) }}</span>
        </div>
        <p class="reply-quote-body">
          回复于 {{ editTarget.post_title || '未命名内容' }}
        </p>
      </div>

      <el-form label-position="top" @submit.prevent>
        <el-form-item label="回复内容" required>
          <el-input
            v-model="editBody"
            type="textarea"
            :rows="5"
            maxlength="2000"
            show-word-limit
            placeholder="修改这条回复的内容…"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="editVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button
          type="primary"
          :loading="editSaving"
          :disabled="!editBody.trim()"
          @click="saveEdit"
        >
          保存修改
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onMounted, onUnmounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import api, { buildQuery } from '../api'
import { can, session } from '../session'
import { formatDate } from '../utils'

const LABELS = {
  pending: '待审',
  approved: '已通过',
  spam: '垃圾',
  trash: '回收站',
  reports: '举报',
  replies: '回复'
}

const REPORT_REASONS = {
  spam: '垃圾信息',
  abuse: '辱骂攻击',
  ad: '广告推广',
  other: '其他'
}

const REPORT_STATUS = {
  open: '待处理',
  dismissed: '已驳回',
  removed: '已删除评论'
}

const activeStatus = ref('pending')
const items = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = 20
const loading = ref(false)
const busyId = ref('')
const replyVisible = ref(false)
const replyTarget = ref(null)
const replyBody = ref('')
const replySaving = ref(false)
const editVisible = ref(false)
const editTarget = ref(null)
const editBody = ref('')
const editSaving = ref(false)
const reportItems = ref([])
const openReports = ref(0)
const reportFilter = ref('open')
const reportLoading = ref(false)
const reportPage = ref(1)
const reportTotal = ref(0)
const REPORT_PAGE_SIZE = 20
const reportBusyId = ref('')
const reportBusyAction = ref('')

const currentLabel = computed(() => LABELS[activeStatus.value] || '评论')

const reportBadge = computed(() => (openReports.value > 99 ? '99+' : String(openReports.value)))

const reportEmptyText = computed(() =>
  reportFilter.value === 'all' ? '还没有任何举报' : '没有待处理举报'
)

const emptyText = computed(() => {
  switch (activeStatus.value) {
    case 'pending':
      return { title: '没有待审评论', description: '所有评论都处理完了，世界暂时很清净。' }
    case 'approved':
      return { title: '还没有通过的评论', description: '通过读者留言后，它们会出现在这里。' }
    case 'spam':
      return { title: '垃圾箱是空的', description: '被标记为垃圾的评论会集中在这里。' }
    case 'replies':
      return { title: '还没有回复', description: '在评论上回复读者后，对话会出现在这里。' }
    default:
      return { title: '回收站是空的', description: '移入回收站的评论会保留在这里，直到被彻底删除。' }
  }
})

// 只有回复作者本人或超管能编辑/撤回；拿不到登录态时交给后端拦截
function canManageReply(row) {
  const user = session.user
  if (!user) return true
  if (user.role === 'super_admin') return true
  const author = String(row.author || '')
  return (
    (!!user.display_name && author === user.display_name) ||
    (!!user.username && author === user.username)
  )
}

// 回复对话框里只读展示原评论，最多 200 字
const replyExcerpt = computed(() => {
  const text = plain(replyTarget.value?.body)
  return text.length > 200 ? `${text.slice(0, 200)}…` : text
})

function plain(html) {
  return String(html || "").replace(/<[^>]+>/g, " ").replace(/&[a-z#0-9]+;/g, " ").replace(/\\s+/g, " ").trim();
}

function initial(name) {
  const text = (name || '匿').trim()
  return text.slice(0, 1).toUpperCase()
}

function statusText(status) {
  return LABELS[status] || status
}

function reasonText(reason) {
  return REPORT_REASONS[reason] || REPORT_REASONS.other
}

function reportStatusText(status) {
  return REPORT_STATUS[status] || status
}

function reasonTagType(reason) {
  if (reason === 'abuse') return 'danger'
  if (reason === 'spam' || reason === 'ad') return 'warning'
  return 'info'
}

async function load() {
  loading.value = true
  try {
    const path =
      activeStatus.value === 'replies'
        ? `/comments/replies${buildQuery({ page: page.value, size: pageSize })}`
        : `/comments${buildQuery({ status: activeStatus.value, page: page.value, size: pageSize })}`
    const data = await api.get(path)
    items.value = (data && data.items) || []
    total.value = (data && data.total) || 0
  } catch {
    items.value = []
    total.value = 0
  } finally {
    loading.value = false
  }
}

// 页签角标只需要数量：打开页面时静默拉一次，不弹窗、不切换页签。
async function loadReportCount() {
  try {
    const data = await api.get('/comments/reports?status=open', { silent: true })
    openReports.value = Number((data && data.open) || 0)
  } catch {
    openReports.value = 0
  }
}

async function loadReports() {
  reportLoading.value = true
  try {
    const data = await api.get(`/comments/reports${buildQuery({ status: reportFilter.value, page: reportPage.value, size: REPORT_PAGE_SIZE })}`)
    reportItems.value = (data && data.items) || []
    if (data && typeof data.open === 'number') openReports.value = data.open
    if (data && typeof data.total === 'number') reportTotal.value = data.total
  } catch {
    reportItems.value = []
  } finally {
    reportLoading.value = false
  }
}

async function resolveReport(row, action) {
  const remove = action === 'remove'
  const author = row.comment_author || '匿名读者'
  try {
    await ElMessageBox.confirm(
      remove
        ? `举报成立后会删除「${author}」的这条评论，评论将移入回收站。`
        : `驳回对「${author}」这条评论的举报？评论会继续保留。`,
      remove ? '删除评论' : '驳回举报',
      {
        confirmButtonText: remove ? '删除评论' : '驳回',
        cancelButtonText: '取消',
        type: 'warning'
      }
    )
  } catch {
    return
  }
  reportBusyId.value = row.id
  reportBusyAction.value = action
  try {
    await api.post(`/comments/reports/${row.id}/resolve`, { action })
    ElMessage.success(remove ? '举报成立，评论已移入回收站' : '举报已驳回')
    await loadReports()
  } catch {
    /* api 已提示 */
  } finally {
    reportBusyId.value = ''
    reportBusyAction.value = ''
  }
}

function onTabChange() {
  if (activeStatus.value === 'reports') {
    loadReports()
    return
  }
  page.value = 1
  load()
}

function refresh() {
  if (activeStatus.value === 'reports') {
    loadReports()
    return
  }
  load()
  loadReportCount()
}

function onPage(p) {
  page.value = p
  load()
}

async function setStatus(row, status) {
  busyId.value = row.id
  try {
    await api.post(`/comments/${row.id}/status`, { status })
    ElMessage.success(
      status === 'approved' ? '评论已通过' : status === 'spam' ? '已标记为垃圾' : '已移入回收站'
    )
    if (items.value.length === 1 && page.value > 1) page.value -= 1
    load()
  } catch {
    /* api 已提示 */
  } finally {
    busyId.value = ''
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(
      `彻底删除「${row.author || '匿名读者'}」的评论？此操作不可撤销。`,
      '删除评论',
      { confirmButtonText: '彻底删除', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  try {
    await api.del(`/comments/${row.id}`)
    ElMessage.success('评论已删除')
    if (items.value.length === 1 && page.value > 1) page.value -= 1
    load()
  } catch {
    /* api 已提示 */
  }
}

function openReply(row) {
  replyTarget.value = row
  replyBody.value = ''
  replyVisible.value = true
}

function resetReply() {
  replyTarget.value = null
  replyBody.value = ''
}

async function sendReply() {
  if (!replyTarget.value) return
  const body = replyBody.value.trim()
  if (!body) {
    ElMessage.warning('回复内容不能为空')
    return
  }
  replySaving.value = true
  try {
    await api.post(`/comments/${replyTarget.value.id}/reply`, { body })
    replyVisible.value = false
    ElMessage.success('回复已发送')
    load()
  } catch {
    /* api 已提示 */
  } finally {
    replySaving.value = false
  }
}

function openEdit(row) {
  editTarget.value = row
  editBody.value = String(row.body || '')
  editVisible.value = true
}

function resetEdit() {
  editTarget.value = null
  editBody.value = ''
}

async function saveEdit() {
  if (!editTarget.value) return
  const body = editBody.value.trim()
  if (!body) {
    ElMessage.warning('回复内容不能为空')
    return
  }
  editSaving.value = true
  try {
    await api.put(`/comments/${editTarget.value.id}/reply`, { body })
    editVisible.value = false
    ElMessage.success('回复已更新')
    load()
  } catch {
    /* api 已提示 */
  } finally {
    editSaving.value = false
  }
}

async function withdraw(row) {
  try {
    await ElMessageBox.confirm(
      `撤回「${row.author || '匿名读者'}」的这条回复？撤回后会移入回收站，前台不再展示。`,
      '撤回回复',
      { confirmButtonText: '撤回', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  try {
    await api.post(`/comments/${row.id}/withdraw`)
    ElMessage.success('回复已撤回')
    items.value = items.value.filter((item) => item.id !== row.id)
    total.value = Math.max(0, total.value - 1)
    if (!items.value.length && page.value > 1) {
      page.value -= 1
      load()
    }
  } catch {
    /* api 已提示 */
  }
}

onMounted(() => {
  load()
  loadReportCount()
})
</script>

<style scoped>
.comment-tabs {
  margin-bottom: 4px;
}

.comment-summary {
  margin-bottom: 12px;
}

.comment-list {
  display: flex;
  flex-direction: column;
  gap: 12px;
  position: relative;
}

.comment-card {
  display: flex;
  gap: 14px;
  padding: 18px 20px;
}

.comment-avatar {
  flex: none;
  width: 38px;
  height: 38px;
  border-radius: 50%;
  display: grid;
  place-items: center;
  font-size: 14px;
  font-weight: 700;
  color: #fff;
  background: linear-gradient(135deg, #4f46e5, #a855f7);
  box-shadow: 0 4px 10px rgba(79, 70, 229, 0.22);
}

.comment-main {
  min-width: 0;
  flex: 1;
}

.comment-head {
  display: flex;
  align-items: center;
  gap: 9px;
  flex-wrap: wrap;
}

.comment-head strong {
  font-size: 13px;
  color: #1f2340;
}

.comment-email {
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
}

.comment-email:hover {
  color: #4f46e5;
}

.comment-time {
  font-size: 11px;
  color: #b0b4c4;
}

.reply-badge {
  display: inline-block;
  max-width: 180px;
  padding: 1px 7px;
  border: 1px solid var(--kp-line-soft, #eef0f7);
  border-radius: 999px;
  background: var(--el-fill-color-light, #f5f6fa);
  color: var(--kp-muted, #6b7280);
  font-size: 10.5px;
  line-height: 1.5;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  vertical-align: 1px;
}

.comment-on {
  margin-top: 5px;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
}

.comment-on a {
  color: #4f46e5;
  font-weight: 500;
}

.comment-body {
  margin-top: 9px;
  font-size: 13px;
  line-height: 1.75;
  color: #374151;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.comment-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 12px;
  padding-top: 10px;
  border-top: 1px dashed #eef0f7;
  flex-wrap: wrap;
}

.reply-quote {
  padding: 11px 14px;
  border: 1px solid var(--kp-line-soft, #eef0f7);
  border-radius: 10px;
  background: var(--kp-page, #f7f8fc);
  margin-bottom: 16px;
}

.reply-quote-head {
  display: flex;
  align-items: baseline;
  gap: 8px;
  flex-wrap: wrap;
}

.reply-quote-head strong {
  font-size: 12.5px;
  color: var(--kp-ink, #1f2340);
}

.reply-quote-body {
  margin: 6px 0 0;
  font-size: 12.5px;
  line-height: 1.7;
  color: var(--kp-muted, #6b7280);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.comment-skeleton {
  align-items: flex-start;
}

.sk-avatar {
  width: 38px;
  height: 38px;
  border-radius: 50%;
  background: #f0f1f7;
  flex: none;
}

.sk-body {
  flex: 1;
  display: grid;
  gap: 9px;
  padding-top: 4px;
}

.sk-line {
  height: 10px;
  border-radius: 6px;
  background: linear-gradient(90deg, #f2f3f9 25%, #fafaff 37%, #f2f3f9 63%);
  background-size: 400% 100%;
  animation: csk 1.4s ease infinite;
}

.sk-line.w40 {
  width: 40%;
}
.sk-line.w80 {
  width: 80%;
}
.sk-line.w60 {
  width: 60%;
}

@keyframes csk {
  0% {
    background-position: 100% 50%;
  }
  100% {
    background-position: 0 50%;
  }
}

.report-tab-label {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.report-tab-count {
  min-width: 18px;
  height: 18px;
  padding: 0 6px;
  border-radius: 999px;
  background: var(--el-color-danger);
  color: #fff;
  font-size: 11px;
  font-weight: 600;
  line-height: 18px;
  text-align: center;
}

.report-panel {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.report-toolbar {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.report-toolbar .grow {
  flex: 1;
}

.report-card {
  overflow: hidden;
}

.rp-body {
  color: var(--kp-ink-soft);
  overflow-wrap: anywhere;
}

.rp-handled {
  margin-top: 4px;
  font-size: 11px;
  color: var(--kp-muted);
}

.rp-sub {
  color: var(--kp-muted);
}

@media (max-width: 640px) {
  .comment-card {
    padding: 14px;
    gap: 10px;
  }
  .comment-avatar {
    width: 32px;
    height: 32px;
    font-size: 12px;
  }
}

@media (max-width: 720px) {
  .report-toolbar {
    gap: 8px;
  }
  .report-toolbar .grow {
    display: none;
  }
}
</style>

onUnmounted(() => {
  if (reportTimer) window.clearInterval(reportTimer)
})
