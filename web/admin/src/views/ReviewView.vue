<template>
  <div>
    <PageHeader :title="L('审核队列', 'Review queue')" :description="L('编辑提交的内容在这里集中处理：通过即发布，驳回会退回作者草稿。', 'Review submitted drafts: approve publishes, reject sends it back as a draft.')">
      <el-button @click="load">
        <el-icon><Refresh /></el-icon>
        {{ L('刷新', 'Refresh') }}
      </el-button>
      <el-button @click="openActivity">{{ L('审核动态', 'Activity') }}</el-button>
    </PageHeader>

    <div class="toolbar">
      <el-input v-model="q" clearable :placeholder="L('按标题搜索', 'Search by title')" style="width: 220px" @keyup.enter="load" @clear="load" />
      <el-select v-model="author" clearable :placeholder="L('全部作者', 'All authors')" style="width: 170px" @change="load">
        <el-option v-for="a in authors" :key="a.id" :label="`${a.name || a.id} (${a.count})`" :value="a.id" />
      </el-select>
      <el-select v-model="type" clearable :placeholder="L('全部类型', 'All types')" style="width: 120px" @change="load">
        <el-option :label="L('文章', 'Post')" value="post" />
        <el-option :label="L('页面', 'Page')" value="page" />
      </el-select>
      <el-checkbox v-model="overdueOnly" @change="load">{{ L('仅看超时', 'Overdue only') }}</el-checkbox>
      <el-button @click="load">{{ L('筛选', 'Filter') }}</el-button>
      <span class="muted text-xs">{{ L('待审核', 'Pending') }} · {{ total }}</span>
      <span class="grow"></span>
      <el-button v-if="selected.length" plain :loading="batchBusy" @click="smartRoute">
        {{ L('智能分派', 'Smart assign') }} ({{ selected.length }})
      </el-button>
      <el-button v-if="selected.length" type="primary" :loading="batchBusy" @click="batchApprove">
        {{ L('批量通过', 'Approve selected') }} ({{ selected.length }})
      </el-button>
      <el-button v-if="selected.length" type="danger" plain :loading="batchBusy" @click="openBatchReject">
        {{ L('批量驳回', 'Reject selected') }} ({{ selected.length }})
      </el-button>
      <el-switch v-model="workflowOn" :active-text="L('审核开关', 'Workflow')" disabled />
    </div>

    <div class="kp-card table-card">
      <el-table v-loading="loading" :data="items" row-key="content_id" style="width: 100%" @selection-change="onSelect">
        <el-table-column type="selection" width="46" />
        <el-table-column :label="L('标题', 'Title')" min-width="240">
          <template #default="{ row }">
            <div class="rv-title">
              <router-link :to="`/content/${row.content_id}`" class="rv-link">{{ row.title || L('未命名', 'Untitled') }}</router-link>
              <el-tag size="small" effect="plain">{{ row.type }}</el-tag>
              <el-tag v-if="row.note" size="small" type="info" effect="plain">{{ L('附言', 'Note') }}</el-tag>
            </div>
            <div class="muted text-xs">{{ row.slug }}</div>
          </template>
        </el-table-column>
        <el-table-column :label="L('作者', 'Author')" width="130">
          <template #default="{ row }">{{ row.author_name || row.author_id || '—' }}</template>
        </el-table-column>
        <el-table-column :label="L('提交人', 'Requested by')" width="130">
          <template #default="{ row }">{{ row.requested_by_name || row.requested_by || '—' }}</template>
        </el-table-column>
        <el-table-column :label="L('优先级', 'Priority')" width="170">
          <template #default="{ row }">
            <el-tag
              v-if="row.priority_level"
              size="small"
              effect="plain"
              :type="row.priority_level === 'urgent' ? 'danger' : row.priority_level === 'high' ? 'warning' : 'info'"
            >{{ row.priority_label || row.priority_level }}</el-tag>
            <span v-else class="muted text-xs">—</span>
            <div v-if="row.suggested_user_id || row.suggested_assignee" class="muted text-xs">
              {{ L('建议', 'Suggest') }}：{{ row.suggested_assignee || row.assignee_name || row.suggested_user_id }}
            </div>
            <div v-if="row.priority_reason" class="muted text-xs">{{ row.priority_reason }}</div>
          </template>
        </el-table-column>
        <el-table-column :label="L('审核步骤', 'Step')" width="210">
          <template #default="{ row }">
            <div>
              <el-tag size="small" effect="plain">{{ row.step_name || L('编辑审核', 'Editorial') }}</el-tag>
              <span v-if="row.total_steps > 1" class="muted text-xs"> {{ (row.current_step || 0) + 1 }}/{{ row.total_steps }}</span>
            </div>
            <div class="muted text-xs">{{ L('审核人', 'Assignee') }}：{{ row.assigned_to || (row.roles && row.roles.length ? row.roles.join(', ') : L('有审核权限的成员', 'Approvers')) }}</div>
          </template>
        </el-table-column>
        <el-table-column :label="L('截止时间', 'Deadline')" width="190">
          <template #default="{ row }">
            <div>{{ fmt(row.deadline_at) }}</div>
            <el-tag v-if="isOverdue(row)" size="small" type="danger" effect="plain">
              {{ L('超时', 'Overdue') }} {{ waitedHours(row) }}h
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column :label="L('提交时间', 'Requested at')" width="190">
          <template #default="{ row }">
            <div>{{ fmt(row.requested_at) }}</div>
          </template>
        </el-table-column>
        <el-table-column :label="L('操作', 'Actions')" width="190" fixed="right">
          <template #default="{ row }">
            <el-button size="small" type="primary" :loading="busy === row.content_id" @click="approve(row)">
              {{ L('通过', 'Approve') }}
            </el-button>
            <el-button size="small" type="danger" plain @click="openReject(row)">
              {{ L('驳回', 'Reject') }}
            </el-button>
          </template>
        </el-table-column>
      </el-table>
      <el-empty v-if="!loading && !items.length" :description="L('队列是空的，暂时没有待审核内容。', 'Nothing waiting for review.')" />
    </div>

    <el-dialog v-model="rejectOpen" :title="rejectTitle" width="480px">
      <p class="muted text-sm">{{ L('驳回后内容回到草稿，作者会收到通知。', 'The draft goes back to the author, who gets a notification.') }}</p>
      <div v-if="presets.length" class="rv-presets">
        <el-tag v-for="p in presets" :key="p" class="rv-preset" effect="plain" @click="rejectNote = p">{{ p }}</el-tag>
      </div>
      <el-input v-model="rejectNote" type="textarea" :rows="4" maxlength="300" show-word-limit
        :placeholder="L('给作者一句修改建议（可选）', 'Optional note for the author')" />
      <template #footer>
        <el-button @click="rejectOpen = false">{{ L('取消', 'Cancel') }}</el-button>
        <el-button type="danger" :loading="!!busy" @click="confirmReject">
          {{ L('确认驳回', 'Reject') }}
        </el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="activityOpen" :title="L('审核动态', 'Review activity')" size="520px">
      <div class="rv-activity-head">
        <el-select v-model="activityAction" clearable :placeholder="L('全部动作', 'All actions')" style="width: 180px" @change="loadActivity">
          <el-option :label="L('提交审核', 'Submitted')" value="content.submit_review" />
          <el-option :label="L('通过', 'Approved')" value="content.approve" />
          <el-option :label="L('驳回', 'Rejected')" value="content.reject" />
        </el-select>
        <el-button @click="loadActivity">{{ L('刷新', 'Refresh') }}</el-button>
      </div>
      <el-empty v-if="!activityLoading && !activity.length" :description="L('还没有审核记录。', 'No review activity yet.')" />
      <div v-for="a in activity" :key="a.id" class="rv-activity-row">
        <div class="rv-activity-main">
          <el-tag size="small" :type="activityTagType(a.action)" effect="plain">{{ activityLabel(a.action) }}</el-tag>
          <span class="rv-activity-detail">{{ a.detail }}</span>
        </div>
        <div class="muted text-xs">{{ a.username || '—' }} · {{ fmt(a.created_at) }}</div>
      </div>
    </el-drawer>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import PageHeader from '../components/PageHeader.vue'
import api from '../api'
import { getLang } from '../i18n'

const L = (zh, en) => (getLang() === 'en' ? en : zh)
const items = ref([])
const total = ref(0)
const loading = ref(false)
const busy = ref('')
const q = ref('')
const author = ref('')
const type = ref('')
const overdueOnly = ref(false)
const authors = ref([])
const slaHours = ref(24)
const selected = ref([])
const batchBusy = ref(false)
const workflowOn = ref(false)
const rejectOpen = ref(false)
const rejectNote = ref('')
const rejectTargets = ref([])
const presets = ref([])
const activityOpen = ref(false)
const activity = ref([])
const activityLoading = ref(false)
const activityAction = ref('')

const rejectTitle = computed(() =>
  rejectTargets.value.length > 1
    ? L(`驳回 ${rejectTargets.value.length} 条内容`, `Reject ${rejectTargets.value.length} items`)
    : L('驳回内容', 'Reject content')
)

function fmt(v) {
  if (!v) return '—'
  const d = new Date(v)
  if (Number.isNaN(d.getTime())) return v
  return d.toLocaleString('zh-CN', { hour12: false })
}

function waitedHours(row) {
  const t = new Date(row.deadline_at || row.requested_at).getTime()
  if (Number.isNaN(t)) return 0
  return Math.max(0, Math.floor((Date.now() - t) / 3600000))
}

function isOverdue(row) {
  if (row.deadline_at) {
    const d = new Date(row.deadline_at).getTime()
    return Number.isFinite(d) && Date.now() > d
  }
  return slaHours.value > 0 && waitedHours(row) >= slaHours.value
}

function activityLabel(action) {
  return {
    'content.submit_review': L('提交审核', 'Submitted'),
    'content.approve': L('通过', 'Approved'),
    'content.reject': L('驳回', 'Rejected')
  }[action] || action
}

function activityTagType(action) {
  if (action === 'content.approve') return 'success'
  if (action === 'content.reject') return 'danger'
  return 'info'
}

async function load() {
  loading.value = true
  try {
    const params = new URLSearchParams({ limit: '100' })
    if (q.value) params.set('q', q.value)
    if (author.value) params.set('author', author.value)
    if (type.value) params.set('type', type.value)
    if (overdueOnly.value) params.set('overdue', String(slaHours.value || 24))
    const data = await api.get('/content/review?' + params.toString())
    items.value = data.items || []
    total.value = data.total || 0
    authors.value = data.authors || []
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    loading.value = false
  }
  try {
    const s = await api.get('/settings')
    const st = s.settings || {}
    workflowOn.value = st['workflow.enabled'] === '1'
    const h = parseInt(st['workflow.sla_hours'] || '24', 10)
    slaHours.value = Number.isFinite(h) && h > 0 ? h : 24
    presets.value = String(st['workflow.reject_presets'] || '')
      .split('\n')
      .map((x) => x.trim())
      .filter(Boolean)
  } catch { /* 设置读取失败不影响队列 */ }
}

async function approve(row) {
  busy.value = row.content_id
  try {
    await api.post(`/content/${row.content_id}/approve`)
    ElMessage.success(L('已通过并发布', 'Approved and published'))
    await load()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    busy.value = ''
  }
}

function onSelect(rows) {
  selected.value = rows || []
}

async function batchApprove() {
  if (!selected.value.length) return
  try {
    await ElMessageBox.confirm(
      L(`将发布 ${selected.value.length} 条内容，继续？`, `Publish ${selected.value.length} items?`),
      L('批量通过', 'Batch approve'),
      { type: 'warning', confirmButtonText: L('确认通过', 'Approve'), cancelButtonText: L('取消', 'Cancel') }
    )
  } catch {
    return
  }
  batchBusy.value = true
  try {
    const data = await api.post('/content/review/approve', { ids: selected.value.map((x) => x.content_id) })
    const ok = (data.approved || []).length
    const bad = (data.failed || []).length
    if (bad) ElMessage.warning(L(`通过 ${ok} 条，失败 ${bad} 条`, `${ok} approved, ${bad} failed`))
    else ElMessage.success(L(`已通过 ${ok} 条`, `${ok} approved`))
    await load()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    batchBusy.value = false
  }
}

async function smartRoute() {
  if (!selected.value.length) return
  try {
    await ElMessageBox.confirm(
      L(`按角色和当前待审量分派 ${selected.value.length} 条审核，继续？`, `Assign ${selected.value.length} items to the least-loaded approvers?`),
      L('智能分派', 'Smart assign'),
      { type: 'info', confirmButtonText: L('确认分派', 'Assign'), cancelButtonText: L('取消', 'Cancel') }
    )
  } catch {
    return
  }
  batchBusy.value = true
  try {
    const data = await api.post('/content/review/route', { ids: selected.value.map((x) => x.content_id), apply: true })
    ElMessage.success(L(`已分派 ${data.routed || 0} 条`, `${data.routed || 0} assigned`))
    await load()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    batchBusy.value = false
  }
}

function openReject(row) {
  rejectTargets.value = [row.content_id]
  rejectNote.value = ''
  rejectOpen.value = true
}

function openBatchReject() {
  if (!selected.value.length) return
  rejectTargets.value = selected.value.map((x) => x.content_id)
  rejectNote.value = ''
  rejectOpen.value = true
}

async function confirmReject() {
  if (!rejectTargets.value.length) return
  busy.value = rejectTargets.value[0]
  try {
    if (rejectTargets.value.length === 1) {
      await api.post(`/content/${rejectTargets.value[0]}/reject`, { note: rejectNote.value })
      ElMessage.success(L('已驳回', 'Rejected'))
    } else {
      const data = await api.post('/content/review/reject', { ids: rejectTargets.value, note: rejectNote.value })
      const ok = (data.rejected || []).length
      const bad = (data.failed || []).length
      if (bad) ElMessage.warning(L(`驳回 ${ok} 条，失败 ${bad} 条`, `${ok} rejected, ${bad} failed`))
      else ElMessage.success(L(`已驳回 ${ok} 条`, `${ok} rejected`))
    }
    rejectOpen.value = false
    await load()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    busy.value = ''
  }
}

async function openActivity() {
  activityOpen.value = true
  await loadActivity()
}

async function loadActivity() {
  activityLoading.value = true
  try {
    const params = new URLSearchParams({ size: '100' })
    if (activityAction.value) params.set('action', activityAction.value)
    const data = await api.get('/review/activity?' + params.toString())
    activity.value = data.items || []
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    activityLoading.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.rv-title { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
.rv-link { color: var(--kp-ink); font-weight: 600; text-decoration: none; }
.rv-link:hover { color: var(--kp-primary); }
.rv-presets { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 8px; }
.rv-preset { cursor: pointer; }
.rv-activity-head { display: flex; gap: 8px; margin-bottom: 12px; }
.rv-activity-row { padding: 10px 0; border-bottom: 1px solid var(--kp-line-soft); }
.rv-activity-main { display: flex; align-items: flex-start; gap: 8px; }
.rv-activity-detail { font-size: 13px; line-height: 1.5; }
</style>
