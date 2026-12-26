<template>
  <section class="wf-builder">
    <div class="wf-head">
      <div>
        <h3>多级审核流程</h3>
        <p>按顺序逐级审核：前一级通过后进入下一级，最后一级通过后自动发布。审核人与角色都留空时，拥有审核权限的成员都可以处理。</p>
      </div>
      <div class="wf-head-actions">
        <el-button size="small" @click="jsonOpen = !jsonOpen">{{ jsonOpen ? '收起 JSON' : '查看 JSON' }}</el-button>
        <el-button size="small" type="primary" plain @click="addStep"><el-icon><Plus /></el-icon>添加审核步骤</el-button>
      </div>
    </div>

    <div v-if="!steps.length" class="wf-empty">
      <el-icon><Stamp /></el-icon>
      <div>
        <strong>当前使用单级默认审核</strong>
        <span>所有拥有审核权限的成员都可以通过或驳回投稿。添加步骤即可改为多级审核。</span>
      </div>
    </div>

    <div v-else class="wf-steps">
      <article v-for="(step, index) in steps" :key="step._key" class="wf-step">
        <div class="wf-step-index">{{ index + 1 }}</div>
        <div class="wf-step-main">
          <div class="wf-step-line">
            <el-input v-model="step.name" maxlength="40" placeholder="步骤名称，例如：编辑初审" class="wf-name" />
            <div class="wf-sla">
              <span>SLA 超时</span>
              <el-input-number v-model="step.sla_hours" :min="0" :max="720" :step="1" controls-position="right" />
              <span>小时</span>
            </div>
            <div class="wf-move">
              <el-button circle size="small" :disabled="index === 0" title="上移" @click="move(index, -1)"><el-icon><ArrowUp /></el-icon></el-button>
              <el-button circle size="small" :disabled="index === steps.length - 1" title="下移" @click="move(index, 1)"><el-icon><ArrowDown /></el-icon></el-button>
              <el-button circle size="small" type="danger" plain title="删除步骤" @click="removeStep(index)"><el-icon><Delete /></el-icon></el-button>
            </div>
          </div>
          <div class="wf-step-grid">
            <div class="wf-field">
              <label>指定审核人（可选）</label>
              <el-select v-model="step.approver_ids" multiple filterable collapse-tags collapse-tags-tooltip placeholder="不选则按角色/权限匹配" class="wf-select">
                <el-option v-for="u in users" :key="u.id" :label="u.display_name || u.username" :value="u.id" />
              </el-select>
            </div>
            <div class="wf-field">
              <label>指定角色（可选）</label>
              <el-select v-model="step.roles" multiple filterable collapse-tags collapse-tags-tooltip placeholder="不选则看审核权限" class="wf-select">
                <el-option v-for="r in roleOptions" :key="r.id" :label="r.name" :value="r.id" />
              </el-select>
            </div>
          </div>
          <div class="wf-step-hint">
            {{ stepSummary(step) }}
          </div>
        </div>
      </article>
    </div>

    <div v-if="jsonOpen" class="wf-json">
      <div class="wf-json-title">保存到设置项 <code>workflow.steps</code> 的 JSON</div>
      <pre>{{ prettyJSON }}</pre>
    </div>
    <div class="wf-foot">
      流程保存后立即生效，只影响新提交或正在流转的审核；历史已通过的审核记录保持不变。
    </div>
  </section>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import api from '../api'
import { ElMessage } from 'element-plus'

const props = defineProps({ modelValue: { type: String, default: '' } })
const emit = defineEmits(['update:modelValue'])

const users = ref([])
const roles = ref([])
const roleNames = ref({})
const jsonOpen = ref(false)
let internal = false
let keySeed = 0

function parseSteps(raw) {
  let list = []
  try {
    const parsed = JSON.parse(String(raw || '[]'))
    if (Array.isArray(parsed)) list = parsed
  } catch {
    list = []
  }
  return list.map((s) => ({
    _key: ++keySeed,
    name: String((s && s.name) || ''),
    approver_ids: Array.isArray(s && s.approver_ids) ? s.approver_ids.map(String) : [],
    roles: Array.isArray(s && s.roles) ? s.roles.map(String) : [],
    sla_hours: Number((s && s.sla_hours) || 0)
  }))
}

const steps = ref(parseSteps(props.modelValue))

const roleOptions = computed(() => {
  const builtin = {
    super_admin: '超级管理员',
    admin: '管理员',
    editor: '编辑',
    author: '作者',
    contributor: '投稿者',
    subscriber: '订阅者'
  }
  const ids = roles.value.length ? roles.value.slice() : Object.keys(builtin)
  const out = ids.map((id) => ({ id, name: roleNames.value[id] || builtin[id] || id }))
  steps.value.forEach((s) => s.roles.forEach((id) => {
    if (id && !out.some((r) => r.id === id)) out.push({ id, name: roleNames.value[id] || id })
  }))
  return out
})

function cleanSteps() {
  return steps.value.map((s) => {
    const out = { name: String(s.name || '').trim() }
    if (s.approver_ids && s.approver_ids.length) out.approver_ids = s.approver_ids
    if (s.roles && s.roles.length) out.roles = s.roles
    out.sla_hours = Number(s.sla_hours) || 0
    return out
  })
}

const prettyJSON = computed(() => JSON.stringify(cleanSteps(), null, 2))

function stepSummary(step) {
  const who = []
  if (step.approver_ids && step.approver_ids.length) who.push(`${step.approver_ids.length} 位指定审核人`)
  if (step.roles && step.roles.length) who.push(`${step.roles.length} 个角色`)
  const scope = who.length ? who.join(' / ') : '所有有审核权限的成员'
  return `由 ${scope} 处理${step.sla_hours > 0 ? `，超过 ${step.sla_hours} 小时未处理会提醒` : ''}。`
}

function addStep() {
  steps.value.push({ _key: ++keySeed, name: `第 ${steps.value.length + 1} 级审核`, approver_ids: [], roles: [], sla_hours: 24 })
}

function removeStep(index) {
  steps.value.splice(index, 1)
}

function move(index, offset) {
  const target = index + offset
  if (target < 0 || target >= steps.value.length) return
  const [row] = steps.value.splice(index, 1)
  steps.value.splice(target, 0, row)
}

watch(steps, () => {
  if (internal) return
  emit('update:modelValue', steps.value.length ? JSON.stringify(cleanSteps()) : '')
}, { deep: true })

watch(() => props.modelValue, (val) => {
  const next = parseSteps(val)
  const cur = JSON.stringify(cleanSteps())
  if (cur === JSON.stringify(next.map(({ _key, ...rest }) => rest))) return
  internal = true
  steps.value = next
  internal = false
})

async function loadOptions() {
  try {
    const data = await api.get('/users', { silent: true })
    users.value = Array.isArray(data && data.items) ? data.items : (Array.isArray(data) ? data : [])
  } catch { users.value = [] }
  try {
    const data = await api.get('/roles', { silent: true })
    roleNames.value = (data && data.role_names) || {}
    const ids = (data && Array.isArray(data.roles)) ? data.roles : []
    const extras = []
    steps.value.forEach((s) => s.roles.forEach((id) => { if (id && !ids.includes(id)) extras.push(id) }))
    roles.value = [...new Set([...ids, ...extras])]
  } catch { roles.value = [] }
}
loadOptions()
</script>

<style scoped>
.wf-builder { margin-top: 22px; padding-top: 20px; border-top: 1px solid var(--kp-line-soft); }
.wf-head { display: flex; gap: 16px; justify-content: space-between; align-items: flex-start; flex-wrap: wrap; }
.wf-head h3 { margin: 0 0 6px; font-size: 15px; color: var(--kp-ink); }
.wf-head p { margin: 0; max-width: 720px; font-size: 13px; line-height: 1.65; color: var(--kp-muted); }
.wf-head-actions { display: flex; gap: 8px; flex-wrap: wrap; }
.wf-empty { margin-top: 14px; display: flex; gap: 12px; align-items: flex-start; padding: 16px; border: 1px dashed var(--kp-line-soft); border-radius: 12px; background: var(--el-fill-color-lighter, #f7f7fb); }
.wf-empty .el-icon { font-size: 22px; color: var(--kp-primary, #4f46e5); margin-top: 2px; }
.wf-empty strong { display: block; font-size: 13px; color: var(--kp-ink); margin-bottom: 4px; }
.wf-empty span { font-size: 12.5px; color: var(--kp-muted); }
.wf-steps { margin-top: 14px; display: grid; gap: 12px; }
.wf-step { display: flex; gap: 12px; padding: 14px; border: 1px solid var(--kp-line-soft); border-radius: 14px; background: var(--el-bg-color, #fff); }
.wf-step-index { flex: none; width: 28px; height: 28px; border-radius: 9px; display: grid; place-items: center; background: var(--el-color-primary-light-9); color: var(--el-color-primary); font-weight: 700; font-size: 13px; }
.wf-step-main { flex: 1; min-width: 0; }
.wf-step-line { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.wf-name { width: 260px; max-width: 100%; }
.wf-sla { display: flex; align-items: center; gap: 6px; font-size: 12px; color: var(--kp-muted); }
.wf-sla :deep(.el-input-number) { width: 96px; }
.wf-move { display: flex; gap: 4px; margin-left: auto; }
.wf-step-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; margin-top: 12px; }
.wf-field label { display: block; font-size: 12px; color: var(--kp-muted); margin-bottom: 5px; }
.wf-select { width: 100%; }
.wf-step-hint { margin-top: 8px; font-size: 12px; color: var(--kp-muted); }
.wf-json { margin-top: 12px; padding: 12px; border-radius: 12px; background: var(--el-fill-color-light, #f5f5fa); }
.wf-json-title { font-size: 12px; color: var(--kp-muted); margin-bottom: 6px; }
.wf-json pre { margin: 0; font-size: 12px; line-height: 1.5; overflow: auto; color: var(--kp-ink); }
.wf-foot { margin-top: 12px; font-size: 12px; line-height: 1.6; color: var(--kp-muted); }
@media (max-width: 720px) {
  .wf-step-grid { grid-template-columns: 1fr; }
  .wf-name { width: 100%; }
  .wf-move { margin-left: 0; }
}
</style>
