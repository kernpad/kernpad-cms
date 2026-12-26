<template>
  <div>
    <PageHeader :title="t('page.users.title')" :description="t('page.users.subtitle')">
      <el-button v-if="can('user:manage')" type="primary" @click="openCreate">
        <el-icon><Plus /></el-icon>
        {{ t('users.newUser') }}
      </el-button>
    </PageHeader>

    <div class="toolbar">
      <el-input
        v-model="qInput"
        :placeholder="t('users.searchPlaceholder')"
        clearable
        style="width: 300px; max-width: 100%"
        @keyup.enter="applySearch"
        @clear="applySearch"
      >
        <template #prefix><el-icon><Search /></el-icon></template>
      </el-input>
      <el-button @click="applySearch">{{ t('common.search') }}</el-button>
      <el-button @click="load">
        <el-icon><Refresh /></el-icon>{{ t('common.refresh') }}</el-button>
      <span class="grow"></span>
      <span class="muted text-xs">{{ t('users.count', { count: items.length }) }}</span>
    </div>

    <div class="kp-card table-card">
      <el-table v-loading="loading" :data="items" row-key="id" style="width: 100%">
        <el-table-column :label="t('users.col.user')" min-width="230">
          <template #default="{ row }">
            <div class="user-cell">
              <img v-if="row.avatar_url" class="user-avatar" :src="row.avatar_url" alt="" />
              <div v-else class="user-avatar user-avatar-text">{{ initial(row) }}</div>
              <div class="user-names">
                <div class="un-display">
                  {{ row.display_name || row.username }}
                  <el-tag v-if="row.id === session.user?.id" size="small" effect="plain">{{ t('users.you') }}</el-tag>
                </div>
                <div class="un-username">@{{ row.username }}</div>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column :label="t('users.col.email')" min-width="200">
          <template #default="{ row }">
            <span v-if="row.email" class="text-sm muted">{{ row.email }}</span>
            <span v-else class="faint">—</span>
          </template>
        </el-table-column>
        <el-table-column :label="t('users.col.role')" width="120">
          <template #default="{ row }">
            <span class="role-badge" :class="ROLE_MAP[row.role] ? `role-${row.role}` : 'role-custom'">{{ roleDisplay(row.role) }}</span>
          </template>
        </el-table-column>
        <el-table-column :label="t('users.col.status')" width="96">
          <template #default="{ row }">
            <span class="status-pill" :class="row.status === 'active' ? 'approved' : 'trash'">
              <span class="kp-dot"></span>{{ row.status === 'active' ? t('users.active') : t('users.suspended') }}
            </span>
          </template>
        </el-table-column>
        <el-table-column :label="t('users.col.lastLogin')" width="150">
          <template #default="{ row }">
            <span class="text-xs mono">
              {{ row.last_login_at ? formatDate(row.last_login_at) : t('users.neverLoggedIn') }}
            </span>
          </template>
        </el-table-column>
        <el-table-column v-if="can('user:manage')" label="操作" width="170" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button link type="primary" @click="openEdit(row)">{{ t('common.edit') }}</el-button>
              <el-dropdown trigger="click" @command="(cmd) => onCommand(cmd, row)">
                <el-button link type="primary">{{ t('common.more') }}<el-icon class="el-icon--right"><ArrowDown /></el-icon>
                </el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item v-if="row.id !== session.user?.id" command="toggle">
                      {{ row.status === 'active' ? t('users.action.suspend') : t('users.action.activate') }}
                    </el-dropdown-item>
                    <el-dropdown-item v-if="row.id !== session.user?.id" command="password">
                      {{ t('users.action.resetPassword') }}
                    </el-dropdown-item>
                    <el-dropdown-item
                      v-if="row.id !== session.user?.id"
                      command="delete"
                      divided
                    >
                      <span style="color: var(--el-color-danger)">{{ t('users.action.delete') }}</span>
                    </el-dropdown-item>
                    <el-dropdown-item v-if="row.id === session.user?.id" disabled>
                      {{ t('users.currentAccount') }}
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <EmptyState
            v-if="!loading"
            :title="q ? t('users.empty.searchTitle') : t('users.empty.title')"
            :description="q ? t('users.empty.searchDesc') : t('users.empty.desc')"
            :action-text="!q && can('user:manage') ? t('users.newUser') : ''"
            @action="openCreate"
          />
        </template>
      </el-table>
    </div>

    <el-dialog
      v-model="createVisible"
      title="新建用户"
      width="min(560px, 92vw)"
      @closed="resetCreate"
    >
      <el-form ref="createFormRef" :model="createForm" :rules="createRules" label-position="top">
        <div class="form-two">
          <el-form-item label="用户名" prop="username">
            <el-input v-model="createForm.username" placeholder="3–32 位字母、数字或 _ . -" />
          </el-form-item>
          <el-form-item label="显示名" prop="display_name">
            <el-input v-model="createForm.display_name" placeholder="对外展示的名字" />
          </el-form-item>
        </div>
        <el-form-item label="邮箱" prop="email">
          <el-input v-model="createForm.email" placeholder="name@example.com" />
        </el-form-item>
        <div class="form-two">
          <el-form-item label="密码" prop="password">
            <el-input v-model="createForm.password" type="password" show-password placeholder="至少 8 位" />
          </el-form-item>
          <el-form-item label="确认密码" prop="confirm">
            <el-input v-model="createForm.confirm" type="password" show-password placeholder="再次输入密码" />
          </el-form-item>
        </div>
        <el-form-item label="角色" prop="role">
          <el-select v-model="createForm.role" style="width: 100%">
            <el-option
              v-for="role in roleOptions"
              :key="role.value"
              :label="role.label"
              :value="role.value"
            />
          </el-select>
          <div class="kp-form-hint">{{ roleHint(createForm.role) }}</div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="createVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="creating" @click="createUser">创建用户</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="editVisible" title="编辑用户" width="min(560px, 92vw)">
      <el-form v-if="editing" label-position="top">
        <div class="edit-user-head">
          <div class="user-avatar user-avatar-text">{{ initial(editing) }}</div>
          <div>
            <div class="un-display">{{ editing.display_name || editing.username }}</div>
            <div class="un-username">@{{ editing.username }}</div>
          </div>
        </div>
        <div class="form-two">
          <el-form-item label="显示名">
            <el-input v-model="editForm.display_name" />
          </el-form-item>
          <el-form-item label="邮箱">
            <el-input v-model="editForm.email" />
          </el-form-item>
        </div>
        <div class="form-two">
          <el-form-item label="角色">
            <el-select
              v-model="editForm.role"
              style="width: 100%"
              :disabled="editing.id === session.user?.id"
            >
              <el-option
                v-for="role in roleOptions"
                :key="role.value"
                :label="role.label"
                :value="role.value"
              />
            </el-select>
          </el-form-item>
          <el-form-item label="状态">
            <el-select
              v-model="editForm.status"
              style="width: 100%"
              :disabled="editing.id === session.user?.id"
            >
              <el-option label="正常" value="active" />
              <el-option :label="t('common.disabled')" value="suspended" />
            </el-select>
          </el-form-item>
        </div>
        <el-form-item label="简介">
          <el-input v-model="editForm.bio" type="textarea" :rows="3" maxlength="300" show-word-limit />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="editSaving" @click="saveEdit">保存修改</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="passwordVisible" title="重置密码" width="min(440px, 92vw)">
      <p class="reset-tip">
        为 <strong>{{ passwordUser?.display_name || passwordUser?.username }}</strong>
        设置新密码。重置后该用户的登录会话将失效。
      </p>
      <el-form label-position="top">
        <el-form-item label="新密码">
          <el-input v-model="newPassword" type="password" show-password placeholder="至少 8 位" />
        </el-form-item>
        <el-form-item label="确认新密码">
          <el-input v-model="newPassword2" type="password" show-password placeholder="再次输入" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="passwordVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="passwordSaving" @click="resetPassword">重置密码</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import api, { buildQuery } from '../api'
import { can, isSuperAdmin, session } from '../session'
import { formatDate, roleLabel, ROLE_MAP } from '../utils'

const items = ref([])
const loading = ref(false)
const q = ref('')
const qInput = ref('')
const createVisible = ref(false)
const creating = ref(false)
const editVisible = ref(false)
const editSaving = ref(false)
const editing = ref(null)
const passwordVisible = ref(false)
const passwordSaving = ref(false)
const passwordUser = ref(null)
const newPassword = ref('')
const newPassword2 = ref('')
const createFormRef = ref(null)

const createForm = reactive({
  username: '',
  email: '',
  display_name: '',
  password: '',
  confirm: '',
  role: 'author'
})

const editForm = reactive({
  display_name: '',
  email: '',
  role: 'author',
  status: 'active',
  bio: ''
})

const ROLE_IDS = ['super_admin', 'admin', 'editor', 'author', 'contributor', 'subscriber']
const roleList = ref([])
const roleNames = ref({})
const customRoles = ref([])

// 内置角色走 i18n，自定义角色使用 /roles 返回的 role_names（中文名称）。
function roleDisplay(role) {
  if (ROLE_MAP[role]) return roleLabel(role)
  return roleNames.value[role] || role || '—'
}

const roleOptions = computed(() => {
  const ids = (roleList.value.length ? roleList.value : ROLE_IDS).filter(
    (id) => id !== 'super_admin' || isSuperAdmin()
  )
  // 当前表单已选中的角色即使不在列表中也要保留，避免下拉显示成原始 id。
  for (const current of [createForm.role, editForm.role]) {
    if (current && !ids.includes(current)) ids.push(current)
  }
  return ids.map((id) => ({ value: id, label: roleDisplay(id) }))
})

async function loadRoles() {
  try {
    const data = await api.get('/roles', { silent: true })
    roleList.value = Array.isArray(data.roles) ? data.roles : []
    roleNames.value = (data && data.role_names) || {}
    customRoles.value = Array.isArray(data.custom_roles) ? data.custom_roles : []
  } catch {
    /* 没有 /roles 权限时回退到内置角色列表 */
  }
}

function roleHint(role) {
  const map = {
    super_admin: '拥有全部权限，包括系统设置与插件管理。',
    admin: '可以管理内容、用户与设置，但不能修改超级管理员。',
    editor: '可以编辑、发布所有内容并审核评论。',
    author: '可以创建并发布自己的内容。',
    contributor: '可以撰写草稿，但需要他人审核发布。',
    subscriber: '只能登录并管理个人资料。'
  }
  if (map[role]) return map[role]
  const custom = customRoles.value.find((item) => item.id === role)
  if (custom) return custom.description || '自定义角色，权限可在「角色权限」页调整。'
  if (roleNames.value[role]) return '自定义角色，权限可在「角色权限」页调整。'
  return ''
}

const createRules = {
  username: [
    { required: true, message: '请填写用户名', trigger: 'blur' },
    {
      pattern: /^[a-zA-Z0-9_.-]{3,32}$/,
      message: '用户名为 3–32 位字母、数字或 _ . -',
      trigger: 'blur'
    }
  ],
  display_name: [{ required: true, message: '请填写显示名', trigger: 'blur' }],
  email: [
    { required: true, message: '请填写邮箱', trigger: 'blur' },
    { type: 'email', message: '邮箱格式不正确', trigger: 'blur' }
  ],
  password: [
    { required: true, message: '请设置密码', trigger: 'blur' },
    { min: 8, message: '密码至少 8 位', trigger: 'blur' }
  ],
  confirm: [
    { required: true, message: '请再次输入密码', trigger: 'blur' },
    {
      validator: (rule, value, callback) => {
        if (value !== createForm.password) callback(new Error('两次输入的密码不一致'))
        else callback()
      },
      trigger: 'blur'
    }
  ],
  role: [{ required: true, message: '请选择角色', trigger: 'change' }]
}

function initial(row) {
  const text = (row.display_name || row.username || '?').trim()
  return text.slice(0, 1).toUpperCase()
}

async function load() {
  loading.value = true
  try {
    const data = await api.get(`/users${buildQuery({ q: q.value })}`)
    items.value = (data && data.items) || []
  } catch {
    items.value = []
  } finally {
    loading.value = false
  }
}

function applySearch() {
  q.value = qInput.value.trim()
  load()
}

function resetCreate() {
  Object.assign(createForm, {
    username: '',
    email: '',
    display_name: '',
    password: '',
    confirm: '',
    role: 'author'
  })
  createFormRef.value?.clearValidate()
}

function openCreate() {
  resetCreate()
  createVisible.value = true
}

async function createUser() {
  try {
    await createFormRef.value.validate()
  } catch {
    return
  }
  creating.value = true
  try {
    await api.post('/users', {
      username: createForm.username.trim(),
      email: createForm.email.trim(),
      display_name: createForm.display_name.trim(),
      password: createForm.password,
      role: createForm.role
    })
    ElMessage.success('用户已创建')
    createVisible.value = false
    load()
  } catch {
    /* api 已提示 */
  } finally {
    creating.value = false
  }
}

function openEdit(row) {
  editing.value = row
  editForm.display_name = row.display_name || ''
  editForm.email = row.email || ''
  editForm.role = row.role || 'author'
  editForm.status = row.status || 'active'
  editForm.bio = row.bio || ''
  editVisible.value = true
}

async function saveEdit() {
  if (!editing.value) return
  if (!editForm.display_name.trim()) {
    ElMessage.warning('显示名不能为空')
    return
  }
  if (editForm.email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(editForm.email.trim())) {
    ElMessage.warning('邮箱格式不正确')
    return
  }
  editSaving.value = true
  try {
    await api.put(`/users/${editing.value.id}`, {
      email: editForm.email.trim(),
      display_name: editForm.display_name.trim(),
      role: editForm.role,
      status: editForm.status,
      bio: editForm.bio
    })
    ElMessage.success('用户信息已更新')
    editVisible.value = false
    load()
  } catch {
    /* api 已提示 */
  } finally {
    editSaving.value = false
  }
}

async function onCommand(cmd, row) {
  if (cmd === 'toggle') await toggleStatus(row)
  else if (cmd === 'password') openPassword(row)
  else if (cmd === 'delete') await removeUser(row)
}

async function toggleStatus(row) {
  const next = row.status === 'active' ? 'suspended' : 'active'
  try {
    await api.put(`/users/${row.id}`, {
      email: row.email || '',
      display_name: row.display_name || '',
      role: row.role,
      status: next,
      bio: row.bio || ''
    })
    row.status = next
    ElMessage.success(next === 'active' ? '账号已启用' : '账号已停用')
  } catch {
    /* api 已提示 */
  }
}

function openPassword(row) {
  passwordUser.value = row
  newPassword.value = ''
  newPassword2.value = ''
  passwordVisible.value = true
}

async function resetPassword() {
  if (newPassword.value.length < 8) {
    ElMessage.warning('密码至少 8 位')
    return
  }
  if (newPassword.value !== newPassword2.value) {
    ElMessage.warning('两次输入的密码不一致')
    return
  }
  passwordSaving.value = true
  try {
    await api.put(`/users/${passwordUser.value.id}/password`, { password: newPassword.value })
    ElMessage.success('密码已重置')
    passwordVisible.value = false
  } catch {
    /* api 已提示 */
  } finally {
    passwordSaving.value = false
  }
}

async function removeUser(row) {
  try {
    await ElMessageBox.confirm(
      `删除用户「${row.display_name || row.username}」？其内容会保留，但账号将无法再登录。`,
      '删除用户',
      { confirmButtonText: '删除', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  try {
    await api.del(`/users/${row.id}`)
    ElMessage.success('用户已删除')
    load()
  } catch {
    /* api 已提示 */
  }
}

onMounted(() => {
  load()
  loadRoles()
})
</script>

<style scoped>
.form-two {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0 14px;
}

.user-cell {
  display: flex;
  align-items: center;
  gap: 10px;
}

.user-avatar {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  object-fit: cover;
  flex: none;
  background: #eef2ff;
}

.user-avatar-text {
  display: grid;
  place-items: center;
  color: #4f46e5;
  font-weight: 700;
  font-size: 13px;
}

.user-names {
  min-width: 0;
}

.un-display {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 600;
  color: #1f2340;
}

.un-username {
  font-size: 11px;
  color: var(--kp-muted, #6b7280);
  margin-top: 1px;
}

.role-badge {
  display: inline-flex;
  align-items: center;
  height: 22px;
  padding: 0 8px;
  border-radius: 7px;
  font-size: 11px;
  font-weight: 600;
  background: #f1f2f8;
  color: #4b5563;
}

.role-super_admin {
  background: #fef2f2;
  color: #b91c1c;
}

.role-admin {
  background: #fff7ed;
  color: #c2410c;
}

.role-editor {
  background: #eef2ff;
  color: #4338ca;
}

.role-author {
  background: #ecfdf5;
  color: #047857;
}

.role-contributor {
  background: #f5f3ff;
  color: #6d28d9;
}

.role-custom {
  background: #f0fdfa;
  color: #0f766e;
}

.edit-user-head {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 2px 0 16px;
  margin-bottom: 4px;
  border-bottom: 1px dashed #eef0f7;
}

.reset-tip {
  margin: 0 0 14px;
  font-size: 13px;
  line-height: 1.7;
  color: #4b5563;
}

@media (max-width: 640px) {
  .form-two {
    grid-template-columns: 1fr;
  }
}
</style>
