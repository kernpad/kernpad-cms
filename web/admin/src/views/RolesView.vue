<template>
  <div>
    <PageHeader :title="L('角色权限', 'Roles & permissions')" :description="L('按角色勾选权限，保存后立即生效。超级管理员始终拥有全部权限。', 'Tick permissions per role; changes apply immediately. Super admin always has everything.')">
      <el-button @click="resetAll" :disabled="saving">{{ L('恢复默认', 'Restore defaults') }}</el-button>
      <el-button @click="load" :disabled="saving">{{ L('重置', 'Reset') }}</el-button>
      <el-button type="primary" :loading="saving" @click="save">{{ L('保存权限', 'Save') }}</el-button>
    </PageHeader>

    <div class="kp-card roles-card">
      <div class="roles-head">
        <div>
          <h3 class="roles-title">{{ L('自定义角色', 'Custom roles') }}</h3>
          <p class="muted text-xs roles-desc">
            {{ L('内置角色不可删除；自定义角色可分配权限矩阵中的任意权限（超级权限除外），删除前需先调整占用该角色的用户。', 'Built-in roles cannot be deleted. Custom roles can hold any permission except superuser; reassign users before deleting one.') }}
          </p>
        </div>
        <el-button type="primary" plain @click="openRole()">
          <el-icon><Plus /></el-icon>{{ L('新建角色', 'New role') }}
        </el-button>
      </div>

      <el-table v-if="customRoles.length" :data="customRoles" style="width: 100%" size="small" border>
        <el-table-column :label="L('角色', 'Role')" min-width="180">
          <template #default="{ row }">
            <div class="perm-name">
              <strong>{{ row.name || roleNames[row.id] || row.id }}</strong>
              <code class="perm-key">{{ row.id }}</code>
            </div>
          </template>
        </el-table-column>
        <el-table-column :label="L('说明', 'Description')" min-width="220">
          <template #default="{ row }">
            <span v-if="row.description">{{ row.description }}</span>
            <span v-else class="faint">—</span>
          </template>
        </el-table-column>
        <el-table-column :label="L('权限数', 'Perms')" width="86" align="center">
          <template #default="{ row }">{{ permCount(row.id) }}</template>
        </el-table-column>
        <el-table-column :label="L('操作', 'Actions')" width="140" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="openRole(row)">{{ L('编辑', 'Edit') }}</el-button>
            <el-button link type="danger" size="small" @click="removeRole(row)">{{ L('删除', 'Delete') }}</el-button>
          </template>
        </el-table-column>
      </el-table>
      <div v-else class="roles-empty muted text-xs">
        {{ L('还没有自定义角色。点击右上角「新建角色」按需创建，例如「审稿人」「运营」。', 'No custom roles yet. Create one such as Reviewer or Operations.') }}
      </div>
    </div>

    <div class="kp-card matrix-card" v-loading="loading">
      <el-table :data="rows" style="width: 100%" size="small" border>
        <el-table-column :label="L('权限', 'Permission')" min-width="260" fixed>
          <template #default="{ row }">
            <div class="perm-name">
              <strong>{{ row.label }}</strong>
              <code class="perm-key">{{ row.perm }}</code>
            </div>
          </template>
        </el-table-column>
        <el-table-column v-for="role in roles" :key="role" :label="roleLabel(role)" width="110" align="center">
          <template #default="{ row }">
            <el-checkbox
              v-model="matrix[role][row.perm]"
              :disabled="role === 'super_admin'"
            />
          </template>
        </el-table-column>
      </el-table>
      <p class="muted text-xs matrix-hint">
        <span v-if="dirty" class="dirty-hint">{{ L('有未保存的修改', 'Unsaved changes') }}</span>
        {{ L('权限改动会写入 auth.role_perms，并立即影响接口校验；已登录用户无需重新登录。', 'Saved to auth.role_perms and enforced immediately, no re-login needed.') }}
      </p>
    </div>

    <el-dialog
      v-model="roleDialogVisible"
      :title="roleEditing ? L('编辑自定义角色', 'Edit custom role') : L('新建自定义角色', 'New custom role')"
      width="min(680px, 94vw)"
      @closed="resetRoleForm"
    >
      <el-form ref="roleFormRef" :model="roleForm" :rules="roleRules" label-position="top">
        <div class="role-form-two">
          <el-form-item :label="L('角色名称', 'Display name')" prop="name">
            <el-input
              v-model="roleForm.name"
              maxlength="60"
              show-word-limit
              :placeholder="L('例如：审稿人', 'e.g. Reviewer')"
            />
          </el-form-item>
          <el-form-item :label="L('角色标识', 'Role ID')" prop="id">
            <el-input
              v-model="roleForm.id"
              :disabled="roleEditing"
              maxlength="32"
              placeholder="reviewer"
            />
            <div class="kp-form-hint">
              {{ L('小写字母开头，仅含小写字母、数字、_、-，长度 2–32 位；留空自动生成 custom_ 前缀标识。', 'Starts with a lowercase letter; lowercase letters, digits, _ and -, 2–32 chars. Leave blank to auto-generate.') }}
            </div>
          </el-form-item>
        </div>
        <el-form-item :label="L('说明（可选）', 'Description (optional)')" prop="description">
          <el-input
            v-model="roleForm.description"
            maxlength="200"
            show-word-limit
            :placeholder="L('这个角色负责什么', 'What is this role for')"
          />
        </el-form-item>
        <el-form-item :label="L('权限', 'Permissions')">
          <div class="role-perms">
            <el-checkbox-group v-model="roleForm.perms">
              <el-checkbox v-for="row in assignableRows" :key="row.perm" :value="row.perm">
                {{ row.label }}
              </el-checkbox>
            </el-checkbox-group>
          </div>
          <div class="kp-form-hint">
            {{ L('「系统超级权限（system:super）」只能由内置超级管理员拥有，不在此处分配；其余权限之后也可在上方矩阵中微调。', 'system:super is reserved for the built-in super admin. Other permissions can also be fine-tuned in the matrix above.') }}
          </div>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="roleDialogVisible = false">{{ L('取消', 'Cancel') }}</el-button>
        <el-button type="primary" :loading="roleSaving" @click="saveRole">{{ L('保存角色', 'Save role') }}</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import api from '../api'
import { getLang } from '../i18n'

const L = (zh, en) => (getLang() === 'en' ? en : zh)
const loading = ref(true)
const saving = ref(false)
const roles = ref([])
const roleNames = ref({})
const customRoles = ref([])
const matrix = ref({})
const perms = ref([])
const savedMatrix = ref('')

const roleDialogVisible = ref(false)
const roleEditing = ref(false)
const roleSaving = ref(false)
const roleFormRef = ref(null)
const roleForm = reactive({ id: '', name: '', description: '', perms: [] })

const BUILTIN_ROLE_IDS = ['super_admin', 'admin', 'editor', 'author', 'contributor', 'subscriber']

const ROLE_LABELS = {
  super_admin: L('超级管理员', 'Super admin'),
  admin: L('管理员', 'Admin'),
  editor: L('编辑', 'Editor'),
  author: L('作者', 'Author'),
  contributor: L('投稿者', 'Contributor'),
  subscriber: L('订阅者', 'Subscriber')
}

const LABELS = {
  'content:create': L('创建内容', 'Create content'),
  'content:update:own': L('编辑自己的', 'Edit own'),
  'content:update:any': L('编辑任意', 'Edit any'),
  'content:publish': L('发布', 'Publish'),
  'content:approve': L('审核通过', 'Approve'),
  'content:delete': L('删除', 'Delete'),
  'content:purge': L('彻底删除', 'Purge'),
  'content:read:draft': L('查看草稿', 'Read drafts'),
  'media:manage': L('媒体管理', 'Media'),
  'taxonomy:manage': L('分类标签', 'Taxonomy'),
  'comment:moderate': L('评论审核', 'Comments'),
  'user:manage': L('用户管理', 'Users'),
  'settings:write': L('站点设置', 'Settings'),
  'theme:manage': L('主题管理', 'Themes'),
  'plugin:manage': L('插件管理', 'Plugins'),
  'plugin:install': L('安装插件', 'Install plugins'),
  'backup:run': L('备份', 'Backups'),
  'audit:read': L('审计日志', 'Audit log'),
  'content:submit': L('提交审核', 'Submit for review'),
  'stats:read': L('查看统计', 'Read stats'),
  'system:super': L('系统超级权限', 'System superuser')
}

const GROUPS = {
  content: L('内容', 'Content'),
  media: L('媒体', 'Media'),
  taxonomy: L('分类与标签', 'Taxonomy'),
  comment: L('评论', 'Comments'),
  user: L('用户', 'Users'),
  settings: L('设置', 'Settings'),
  theme: L('主题', 'Themes'),
  plugin: L('插件', 'Plugins'),
  backup: L('备份', 'Backups'),
  audit: L('审计', 'Audit'),
  stats: L('统计', 'Stats'),
  system: L('系统', 'System')
}

function roleLabel(r) {
  if (ROLE_LABELS[r]) return ROLE_LABELS[r]
  return roleNames.value[r] || r
}

const rows = computed(() => {
  const out = []
  const seen = new Set()
  for (const perm of perms.value) {
    if (seen.has(perm)) continue
    seen.add(perm)
    const group = perm.split(':')[0]
    out.push({ perm, label: `${GROUPS[group] || group} · ${LABELS[perm] || perm}` })
  }
  return out
})

const assignableRows = computed(() => rows.value.filter((row) => row.perm !== 'system:super'))

function permCount(roleId) {
  const row = matrix.value[roleId] || {}
  return perms.value.filter((perm) => row[perm]).length
}

function serializeMatrix(src, roleList) {
  const list = roleList || roles.value
  const out = {}
  for (const role of list) {
    const row = {}
    for (const perm of perms.value) {
      row[perm] = !!(src && src[role] && src[role][perm])
    }
    out[role] = row
  }
  return JSON.stringify(out)
}

const dirty = computed(() => serializeMatrix(matrix.value) !== savedMatrix.value)

function validateRoleId(rule, value, callback) {
  const id = (value || '').trim().toLowerCase()
  if (!id) {
    callback()
    return
  }
  if (BUILTIN_ROLE_IDS.includes(id)) {
    callback(new Error(L('不能使用内置角色标识', 'Built-in role IDs are reserved')))
    return
  }
  if (!/^[a-z][a-z0-9_-]{1,31}$/.test(id)) {
    callback(new Error(L('以小写字母开头，仅含小写字母、数字、_、-，长度 2–32 位', 'Lowercase letter first; lowercase letters, digits, _ and -; 2–32 chars')))
    return
  }
  callback()
}

const roleRules = {
  name: [
    { required: true, message: L('请填写角色名称', 'Role name is required'), trigger: 'blur' }
  ],
  id: [{ validator: validateRoleId, trigger: 'blur' }]
}

async function load() {
  loading.value = true
  try {
    const data = await api.get('/roles', { silent: true })
    roles.value = data.roles || []
    perms.value = data.permissions || []
    roleNames.value = data.role_names || {}
    customRoles.value = data.custom_roles || []
    const next = {}
    for (const role of roles.value) {
      next[role] = { ...(data.matrix && data.matrix[role] ? data.matrix[role] : {}) }
    }
    matrix.value = next
    savedMatrix.value = serializeMatrix(next, roles.value)
  } catch (e) {
    ElMessage.error((e && e.message) || L('加载角色权限失败', 'Failed to load roles'))
  } finally {
    loading.value = false
  }
}

async function save() {
  saving.value = true
  try {
    await api.put('/roles', { matrix: matrix.value }, { silent: true })
    ElMessage.success(L('权限已保存', 'Permissions saved'))
    await load()
  } catch (e) {
    ElMessage.error((e && e.message) || L('保存权限失败', 'Failed to save permissions'))
  } finally {
    saving.value = false
  }
}

async function resetAll() {
  try {
    await ElMessageBox.confirm(
      L('恢复为内置默认权限矩阵？当前自定义会丢失。', 'Restore the built-in permission matrix? Custom changes will be lost.'),
      L('恢复默认', 'Restore defaults'),
      { type: 'warning', confirmButtonText: L('恢复', 'Restore'), cancelButtonText: L('取消', 'Cancel') }
    )
  } catch {
    return
  }
  saving.value = true
  try {
    await api.post('/roles/reset', {}, { silent: true })
    ElMessage.success(L('已恢复默认权限', 'Defaults restored'))
    await load()
  } catch (e) {
    ElMessage.error((e && e.message) || L('恢复默认失败', 'Failed to restore defaults'))
  } finally {
    saving.value = false
  }
}

function openRole(row) {
  roleEditing.value = !!row
  const effective = row && matrix.value[row.id] ? matrix.value[row.id] : {}
  Object.assign(roleForm, {
    id: row ? row.id : '',
    name: row ? row.name || '' : '',
    description: row ? row.description || '' : '',
    perms: perms.value.filter((perm) => perm !== 'system:super' && effective[perm])
  })
  roleDialogVisible.value = true
  nextTick(() => roleFormRef.value?.clearValidate())
}

function resetRoleForm() {
  Object.assign(roleForm, { id: '', name: '', description: '', perms: [] })
  roleFormRef.value?.clearValidate()
}

// 合并保存/删除角色后的响应：保留其他角色尚未保存的矩阵勾选，仅以服务端为准更新受影响角色。
function applySavedRole(data, roleId, selectedPerms) {
  const serverRoles = Array.isArray(data.roles) ? data.roles : roles.value
  const nextRoles = serverRoles.includes(roleId) ? serverRoles : [...serverRoles, roleId]
  const current = { ...matrix.value }
  for (const role of nextRoles) {
    if (!current[role]) current[role] = {}
  }
  const serverRow = data.matrix && data.matrix[roleId] ? data.matrix[roleId] : null
  const row = {}
  for (const perm of perms.value) {
    row[perm] = serverRow ? !!serverRow[perm] : selectedPerms.includes(perm)
  }
  current[roleId] = row
  roles.value = nextRoles
  roleNames.value = data.role_names || roleNames.value
  matrix.value = current
  savedMatrix.value = serializeMatrix(data.matrix || {}, nextRoles)
}

async function saveRole() {
  try {
    await roleFormRef.value.validate()
  } catch {
    return
  }
  const id = roleForm.id.trim().toLowerCase()
  const selected = roleForm.perms.filter((perm) => perms.value.includes(perm) && perm !== 'system:super')
  roleSaving.value = true
  try {
    const payload = {
      name: roleForm.name.trim(),
      description: roleForm.description.trim(),
      perms: selected
    }
    if (id) payload.id = id
    const data = await api.post('/roles', payload, { silent: true })
    const saved = (data && data.role) || {}
    const savedId = saved.id || id
    if (!savedId) throw new Error(L('保存失败：接口未返回角色标识', 'Save failed: no role id returned'))
    const entry = {
      id: savedId,
      name: saved.name || payload.name,
      description: saved.description != null ? saved.description : payload.description
    }
    const existing = customRoles.value.findIndex((item) => item.id === savedId)
    customRoles.value = existing >= 0
      ? customRoles.value.map((item, idx) => (idx === existing ? { ...item, ...entry } : item))
      : [...customRoles.value, entry]
    applySavedRole(data, savedId, selected)
    roleDialogVisible.value = false
    ElMessage.success(roleEditing.value ? L('自定义角色已更新', 'Custom role updated') : L('自定义角色已创建', 'Custom role created'))
  } catch (e) {
    ElMessage.error((e && e.message) || L('保存角色失败', 'Failed to save role'))
  } finally {
    roleSaving.value = false
  }
}

async function removeRole(row) {
  try {
    await ElMessageBox.confirm(
      L(`删除自定义角色「${row.name || row.id}」？仍有用户使用该角色时无法删除。`, `Delete custom role "${row.name || row.id}"? Roles still assigned to users cannot be deleted.`),
      L('删除角色', 'Delete role'),
      { type: 'warning', confirmButtonText: L('删除', 'Delete'), cancelButtonText: L('取消', 'Cancel') }
    )
  } catch {
    return
  }
  try {
    const data = await api.del(`/roles/${encodeURIComponent(row.id)}`, { silent: true })
    const nextRoles = Array.isArray(data.roles) ? data.roles : roles.value.filter((role) => role !== row.id)
    const current = {}
    for (const role of nextRoles) {
      current[role] = matrix.value[role] || {}
    }
    roles.value = nextRoles
    roleNames.value = data.role_names || roleNames.value
    customRoles.value = customRoles.value.filter((item) => item.id !== row.id)
    matrix.value = current
    savedMatrix.value = serializeMatrix(data.matrix || {}, nextRoles)
    ElMessage.success(L('自定义角色已删除', 'Custom role deleted'))
  } catch (e) {
    if (e && e.code === 'role_in_use') {
      ElMessage.warning(e.message || L('仍有用户使用该角色，请先调整这些用户的角色', 'Role is still assigned to users'))
    } else {
      ElMessage.error((e && e.message) || L('删除角色失败', 'Failed to delete role'))
    }
  }
}

onMounted(load)
</script>

<style scoped>
.roles-card { padding: 14px 16px 16px; margin-bottom: 14px; }
.roles-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 14px; margin-bottom: 12px; }
.roles-title { margin: 0; font-size: 14px; font-weight: 600; color: var(--kp-ink, #1f2340); }
.roles-desc { margin: 4px 0 0; }
.roles-empty { padding: 14px 4px 6px; }
.matrix-card { padding: 8px 12px 12px; overflow-x: auto; }
.perm-name { display: flex; flex-direction: column; gap: 2px; }
.perm-key { font-size: 11px; color: var(--kp-muted); }
.matrix-hint { margin: 10px 4px 0; }
.dirty-hint { display: inline-block; margin-right: 8px; padding: 1px 7px; border-radius: 6px; font-size: 11px; font-weight: 600; color: var(--el-color-warning, #b45309); background: var(--el-color-warning-light-9, #fef3c7); }
.role-form-two { display: grid; grid-template-columns: 1fr 1fr; gap: 0 14px; }
.role-perms { width: 100%; max-height: 300px; overflow-y: auto; padding: 8px 10px; border: 1px solid var(--kp-line-soft, #eef0f7); border-radius: 10px; background: var(--el-fill-color-lighter, #fafbfc); }
.role-perms :deep(.el-checkbox-group) { display: grid; grid-template-columns: 1fr 1fr; gap: 2px 12px; }
.role-perms :deep(.el-checkbox) { margin-right: 0; height: 28px; }
@media (max-width: 640px) {
  .roles-head { flex-direction: column; align-items: stretch; }
  .role-form-two { grid-template-columns: 1fr; }
  .role-perms :deep(.el-checkbox-group) { grid-template-columns: 1fr; }
}
</style>
