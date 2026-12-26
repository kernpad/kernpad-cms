<template>
  <el-drawer
    v-model="visible"
    class="theme-editor-drawer"
    :size="drawerSize"
    :before-close="beforeClose"
    append-to-body
    destroy-on-close
  >
    <template #header>
      <div class="te-head">
        <div class="te-title">
          <strong :title="themeName">{{ themeName }}</strong>
          <span v-if="themeVersion" class="te-ver">v{{ themeVersion }}</span>
          <span class="te-sub">编辑主题文件</span>
        </div>
        <el-button
          size="small"
          :loading="restoringAll"
          :disabled="!themeId || restoring || saving"
          @click="restoreAll"
        >
          <el-icon><RefreshLeft /></el-icon>
          全部恢复内置
        </el-button>
      </div>
    </template>

    <div class="te-wrap">
      <div v-if="filesLoading" class="te-loading">
        <el-skeleton :rows="5" animated />
      </div>

      <div v-else-if="filesError" class="te-empty">
        <el-icon :size="28"><WarningFilled /></el-icon>
        <p>{{ filesError }}</p>
        <el-button size="small" @click="bootstrap">重新加载</el-button>
      </div>

      <div v-else-if="!files.length" class="te-empty">
        <el-icon :size="28"><Document /></el-icon>
        <p>这套主题没有可编辑的文件。</p>
      </div>

      <div v-else class="te-body">
        <aside class="te-side">
          <div v-for="group in groups" :key="group.key" class="te-group">
            <div class="te-group-title">
              <span>{{ group.label }}</span>
              <span class="te-group-count">{{ group.files.length }}</span>
            </div>
            <button
              v-for="file in group.files"
              :key="file.path"
              type="button"
              class="te-file"
              :class="{ active: file.path === currentPath }"
              :title="file.path"
              @click="selectFile(file)"
            >
              <span class="te-file-name">{{ fileName(file.path) }}</span>
              <span class="te-file-size">{{ sizeKb(file.size) }}</span>
            </button>
          </div>
        </aside>

        <div class="te-chips">
          <button
            v-for="file in files"
            :key="`chip-${file.path}`"
            type="button"
            class="te-chip"
            :class="{ active: file.path === currentPath }"
            :title="file.path"
            @click="selectFile(file)"
          >
            {{ fileName(file.path) }}
          </button>
        </div>

        <section class="te-editor">
          <div class="te-file-head">
            <span class="te-path" :title="currentPath">{{ currentPath || '未选择文件' }}</span>
            <span v-if="currentFile" class="te-meta">
              {{ sizeKb(currentFile.size) }}
              <template v-if="modifiedLabel"> · 修改于 {{ modifiedLabel }}</template>
            </span>
          </div>

          <div v-loading="loadingFile" class="te-edit-area">
            <pre ref="gutterRef" class="te-gutter" aria-hidden="true">{{ lineNumbers }}</pre>
            <textarea
              ref="textareaRef"
              v-model="draft"
              class="te-textarea"
              spellcheck="false"
              wrap="off"
              aria-label="主题文件内容"
              :readonly="!currentFile || !currentFile.editable"
              :placeholder="currentFile ? '在这里编辑文件内容…' : '请选择左侧文件'"
              @scroll="syncGutter"
              @keydown.ctrl.s.prevent="saveFile"
              @keydown.meta.s.prevent="saveFile"
            ></textarea>
          </div>

          <div class="te-tools">
            <div class="te-tools-left">
              <el-button
                type="primary"
                :loading="saving"
                :disabled="!canSave"
                @click="saveFile"
              >
                保存并应用
              </el-button>
              <el-button
                :loading="restoring"
                :disabled="!currentFile || saving || restoringAll"
                @click="restoreCurrent"
              >
                恢复此文件
              </el-button>
            </div>
            <div class="te-tools-right">
              <span v-if="currentFile && !currentFile.editable" class="te-hint">此文件为只读</span>
              <span v-if="tooLarge" class="te-warn">超过 512 KB，无法保存</span>
              <span class="te-count">{{ charCount }} 字符 · {{ sizeLabel }}</span>
              <span class="te-status" :class="statusClass"><i></i>{{ statusText }}</span>
            </div>
          </div>
        </section>
      </div>
    </div>
  </el-drawer>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import api from '../api'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  theme: { type: Object, default: null }
})
const emit = defineEmits(['update:modelValue', 'changed'])

const MAX_FILE_BYTES = 512 * 1024

const visible = computed({
  get: () => props.modelValue,
  set: (value) => emit('update:modelValue', value)
})

const files = ref([])
const filesLoading = ref(false)
const filesError = ref('')
const currentPath = ref('')
const content = ref('')
const draft = ref('')
const loadingFile = ref(false)
const saving = ref(false)
const restoring = ref(false)
const restoringAll = ref(false)
const isMobile = ref(false)
const textareaRef = ref(null)
const gutterRef = ref(null)

const lineNumbers = computed(() => {
  const n = draft.value.split('\n').length
  let out = ''
  for (let i = 1; i <= n; i++) out += i + (i < n ? '\n' : '')
  return out
})

function syncGutter(e) {
  if (gutterRef.value) gutterRef.value.scrollTop = e.target.scrollTop
}

const themeId = computed(() => (props.theme && props.theme.id) || '')
const themeName = computed(() => (props.theme && props.theme.name) || '主题文件')
const themeVersion = computed(() => (props.theme && props.theme.version) || '')

const currentFile = computed(
  () => files.value.find((file) => file.path === currentPath.value) || null
)
const dirty = computed(() => draft.value !== content.value)
const byteSize = computed(() => new TextEncoder().encode(draft.value).length)
const tooLarge = computed(() => byteSize.value > MAX_FILE_BYTES)
const charCount = computed(() => draft.value.length)
const sizeLabel = computed(() => `${(byteSize.value / 1024).toFixed(1)} KB`)
const canSave = computed(
  () =>
    !!currentPath.value &&
    !!currentFile.value &&
    currentFile.value.editable !== false &&
    dirty.value &&
    !saving.value &&
    !loadingFile.value &&
    !restoring.value &&
    !tooLarge.value
)

const statusClass = computed(() => {
  if (saving.value) return 'saving'
  if (dirty.value) return 'dirty'
  return 'saved'
})
const statusText = computed(() => {
  if (saving.value) return '保存中…'
  if (dirty.value) return '未保存'
  return '已保存'
})

const modifiedLabel = computed(() => formatTime(currentFile.value && currentFile.value.modified))

const GROUP_DEFS = [
  { key: 'templates', label: '模板' },
  { key: 'partials', label: '局部模板' },
  { key: 'styles', label: '样式' },
  { key: 'scripts', label: '脚本' },
  { key: 'config', label: '配置' },
  { key: 'other', label: '其他' }
]

const groups = computed(() =>
  GROUP_DEFS.map((group) => ({
    ...group,
    files: files.value.filter((file) => groupOf(file.path) === group.key)
  })).filter((group) => group.files.length)
)

const drawerSize = computed(() => (isMobile.value ? '100%' : '960px'))

function groupOf(path) {
  const value = String(path || '').toLowerCase()
  if (value.startsWith('templates/')) return 'templates'
  if (value.startsWith('partials/')) return 'partials'
  if (value.endsWith('.css')) return 'styles'
  if (value.endsWith('.js')) return 'scripts'
  if (value.endsWith('.yaml') || value.endsWith('.yml')) return 'config'
  return 'other'
}

function fileName(path) {
  const parts = String(path || '').split('/')
  return parts[parts.length - 1] || path
}

function sizeKb(size) {
  return `${((Number(size) || 0) / 1024).toFixed(1)} KB`
}

function formatTime(value) {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  const pad = (n) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(
    date.getHours()
  )}:${pad(date.getMinutes())}`
}

function themeError(err, fallback) {
  return (err && err.message) || fallback
}

function preferredPath(list) {
  const paths = new Set((list || []).map((file) => file.path))
  for (const candidate of ['templates/index.html', 'templates/layout.html', 'index.html']) {
    if (paths.has(candidate)) return candidate
  }
  return (list && list[0] && list[0].path) || ''
}

// 请求序号：抽屉快速关闭 / 切换主题时，丢弃过期响应，避免旧数据覆盖新状态。
let filesSeq = 0
let fileSeq = 0

async function loadFiles() {
  if (!themeId.value) {
    files.value = []
    return
  }
  const ticket = ++filesSeq
  const id = themeId.value
  filesLoading.value = true
  filesError.value = ''
  try {
    const data = await api.get(`/themes/${encodeURIComponent(id)}/files`, {
      silent: true
    })
    if (ticket !== filesSeq) return
    files.value = (data && data.files) || []
  } catch (err) {
    if (ticket !== filesSeq) return
    files.value = []
    filesError.value = themeError(err, '无法读取主题文件列表')
    ElMessage.error(filesError.value)
  } finally {
    if (ticket === filesSeq) filesLoading.value = false
  }
}

async function loadFile(path) {
  if (!path || !themeId.value) {
    currentPath.value = ''
    content.value = ''
    draft.value = ''
    return
  }
  const ticket = ++fileSeq
  const id = themeId.value
  currentPath.value = path
  content.value = ''
  draft.value = ''
  loadingFile.value = true
  try {
    const data = await api.get(
      `/themes/${encodeURIComponent(id)}/file?path=${encodeURIComponent(path)}`,
      { silent: true }
    )
    if (ticket !== fileSeq) return
    const text = data && typeof data.content === 'string' ? data.content : ''
    content.value = text
    draft.value = text
  } catch (err) {
    if (ticket !== fileSeq) return
    content.value = ''
    draft.value = ''
    ElMessage.error(themeError(err, '无法读取主题文件'))
  } finally {
    if (ticket === fileSeq) loadingFile.value = false
  }
}

async function bootstrap() {
  files.value = []
  currentPath.value = ''
  content.value = ''
  draft.value = ''
  filesError.value = ''
  await loadFiles()
  if (files.value.length) await loadFile(preferredPath(files.value))
}

async function reloadFilesAndCurrent() {
  const keep = currentPath.value
  await loadFiles()
  const exists = files.value.some((file) => file.path === keep)
  const next = exists ? keep : preferredPath(files.value)
  if (next) await loadFile(next)
  else {
    currentPath.value = ''
    content.value = ''
    draft.value = ''
  }
}

async function selectFile(file) {
  if (!file || file.path === currentPath.value) return
  if (dirty.value) {
    try {
      await ElMessageBox.confirm(
        `「${fileName(currentPath.value)}」还有未保存的修改，切换文件后这些修改会丢失。`,
        '未保存的修改',
        {
          confirmButtonText: '放弃修改并切换',
          cancelButtonText: '继续编辑',
          type: 'warning'
        }
      )
    } catch {
      return
    }
  }
  await loadFile(file.path)
}

async function saveFile() {
  if (!canSave.value) return
  saving.value = true
  try {
    await api.put(
      `/themes/${encodeURIComponent(themeId.value)}/file`,
      { path: currentPath.value, content: draft.value },
      { silent: true }
    )
    content.value = draft.value
    const file = files.value.find((item) => item.path === currentPath.value)
    if (file) {
      file.size = byteSize.value
      file.modified = new Date().toISOString()
    }
    ElMessage.success('模板已保存并重新加载')
    emit('changed')
  } catch (err) {
    ElMessage.error(themeError(err, '保存失败，请稍后重试'))
  } finally {
    saving.value = false
  }
}

async function restoreCurrent() {
  if (!currentFile.value || !themeId.value) return
  const path = currentPath.value
  try {
    await ElMessageBox.confirm(
      `恢复「${fileName(path)}」为内置版本？当前文件未保存的修改会丢失。`,
      '恢复此文件',
      {
        confirmButtonText: '恢复',
        cancelButtonText: '取消',
        type: 'warning'
      }
    )
  } catch {
    return
  }
  restoring.value = true
  try {
    await api.post(
      `/themes/${encodeURIComponent(themeId.value)}/file/restore`,
      { path },
      { silent: true }
    )
    ElMessage.success('已恢复此文件为内置版本')
    await reloadFilesAndCurrent()
    emit('changed')
  } catch (err) {
    ElMessage.error(restoreError(err))
  } finally {
    restoring.value = false
  }
}

async function restoreAll() {
  if (!themeId.value) return
  try {
    await ElMessageBox.confirm(
      '将把整套主题的所有文件恢复为内置版本，本主题上已有的修改都会丢失。确定继续？',
      '全部恢复内置',
      {
        confirmButtonText: '全部恢复',
        cancelButtonText: '取消',
        type: 'warning'
      }
    )
  } catch {
    return
  }
  restoringAll.value = true
  try {
    await api.post(
      `/themes/${encodeURIComponent(themeId.value)}/file/restore`,
      { path: '' },
      { silent: true }
    )
    ElMessage.success('已恢复全部内置文件')
    await reloadFilesAndCurrent()
    emit('changed')
  } catch (err) {
    ElMessage.error(restoreError(err))
  } finally {
    restoringAll.value = false
  }
}

function restoreError(err) {
  const message = (err && err.message) || ''
  if (/no built-in|has no built-in/i.test(message)) return '这套主题没有内置副本，无法恢复'
  if (/not part of the built-in theme/i.test(message)) return '内置主题里没有这个文件，无法恢复'
  return message || '恢复失败，请稍后重试'
}

async function beforeClose(done) {
  if (saving.value) {
    ElMessage.warning('正在保存，请稍候')
    return
  }
  if (!dirty.value) {
    done()
    return
  }
  try {
    await ElMessageBox.confirm('当前文件还有未保存的修改，关闭后将丢失。', '放弃修改？', {
      confirmButtonText: '放弃修改',
      cancelButtonText: '继续编辑',
      type: 'warning'
    })
    done()
  } catch {
    /* 继续编辑 */
  }
}

function syncMobile(event) {
  isMobile.value = !!event.matches
}

let mediaQuery = null

watch(
  () => props.modelValue,
  (open) => {
    if (open) bootstrap()
  }
)

onMounted(() => {
  if (typeof window === 'undefined' || !window.matchMedia) return
  mediaQuery = window.matchMedia('(max-width: 720px)')
  isMobile.value = mediaQuery.matches
  if (mediaQuery.addEventListener) mediaQuery.addEventListener('change', syncMobile)
  else if (mediaQuery.addListener) mediaQuery.addListener(syncMobile)
})

onBeforeUnmount(() => {
  if (!mediaQuery) return
  if (mediaQuery.removeEventListener) mediaQuery.removeEventListener('change', syncMobile)
  else if (mediaQuery.removeListener) mediaQuery.removeListener(syncMobile)
})
</script>

<style>
/* 抽屉外壳：内容区铺满，交给内部自行滚动 */
.theme-editor-drawer .el-drawer__body {
  padding: 0;
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.theme-editor-drawer .el-drawer__header {
  margin-bottom: 0;
  padding: 14px 20px;
  border-bottom: 1px solid var(--kp-line-soft);
}
</style>

<style scoped>
.te-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-width: 0;
  padding-right: 10px;
}

.te-title {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1 1 auto;
  min-width: 0;
}

.te-title strong {
  min-width: 0;
  font-size: 15px;
  font-weight: 650;
  color: var(--kp-ink);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.te-ver {
  flex: none;
  font-family: var(--kp-mono);
  font-size: 11px;
  color: var(--kp-muted);
}

.te-sub {
  flex: none;
  font-size: 11.5px;
  font-weight: 400;
  color: var(--kp-muted);
  padding-left: 9px;
  border-left: 1px solid var(--kp-line);
}

.te-wrap {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
}

.te-loading {
  padding: 20px;
}

.te-empty {
  flex: 1;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 10px;
  padding: 48px 24px;
  color: var(--kp-muted);
  font-size: 12.5px;
  text-align: center;
}

.te-empty p {
  max-width: 420px;
  line-height: 1.7;
  margin: 0;
}

.te-body {
  flex: 1;
  min-height: 0;
  display: grid;
  grid-template-columns: 236px minmax(0, 1fr);
}

/* ---------- 左侧文件列表 ---------- */
.te-side {
  min-height: 0;
  overflow-y: auto;
  padding: 14px 8px 18px 12px;
  border-right: 1px solid var(--kp-line-soft);
}

.te-group + .te-group {
  margin-top: 14px;
}

.te-group-title {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 8px 6px;
  font-size: 10.5px;
  font-weight: 600;
  letter-spacing: 0.08em;
  color: var(--kp-muted);
}

.te-group-count {
  font-family: var(--kp-mono);
  font-size: 10px;
  opacity: 0.8;
}

.te-file {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
  padding: 7px 9px;
  border: none;
  border-radius: 8px;
  background: transparent;
  color: var(--el-text-color-regular);
  font-family: inherit;
  font-size: 12.5px;
  text-align: left;
  cursor: pointer;
  transition: background 0.14s ease, color 0.14s ease;
}

.te-file:hover {
  background: var(--el-fill-color-light);
}

.te-file.active {
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
  font-weight: 600;
}

.te-file-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.te-file-size {
  flex: none;
  font-family: var(--kp-mono);
  font-size: 10.5px;
  color: var(--kp-muted);
}

.te-file.active .te-file-size {
  color: inherit;
  opacity: 0.75;
}

/* ---------- 移动端 chip 列表 ---------- */
.te-chips {
  display: none;
  align-items: center;
  gap: 8px;
  padding: 10px 14px;
  overflow-x: auto;
  border-bottom: 1px solid var(--kp-line-soft);
  -webkit-overflow-scrolling: touch;
}

.te-chip {
  flex: none;
  padding: 6px 11px;
  border: 1px solid var(--kp-line);
  border-radius: 999px;
  background: var(--el-fill-color-light);
  color: var(--el-text-color-regular);
  font-family: inherit;
  font-size: 12px;
  white-space: nowrap;
  cursor: pointer;
}

.te-chip.active {
  border-color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
  color: var(--el-color-primary);
  font-weight: 600;
}

/* ---------- 右侧编辑器 ---------- */
.te-editor {
  min-width: 0;
  min-height: 0;
  display: flex;
  flex-direction: column;
  padding: 12px 16px 14px;
}

.te-file-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  padding-bottom: 9px;
}

.te-path {
  min-width: 0;
  font-family: var(--kp-mono);
  font-size: 12px;
  font-weight: 600;
  color: var(--el-text-color-primary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.te-meta {
  flex: none;
  font-size: 11px;
  color: var(--kp-muted);
}

.te-edit-area {
  flex: 1;
  min-height: 0;
  display: flex;
  gap: 0;
}

.te-gutter {
  flex: none;
  margin: 0;
  height: 68vh;
  min-height: 460px;
  overflow: hidden;
  padding: 14px 8px 14px 12px;
  border: 1px solid var(--kp-line);
  border-right: none;
  border-radius: 10px 0 0 10px;
  background: var(--kp-line-soft);
  color: var(--kp-muted);
  font-family: var(--kp-mono);
  font-size: 12.5px;
  line-height: 1.7;
  text-align: right;
  user-select: none;
  white-space: pre;
}

.te-textarea {
  flex: 1;
  width: 100%;
  height: 68vh;
  min-height: 460px;
  padding: 14px 16px;
  border: 1px solid var(--kp-line);
  border-radius: 0 10px 10px 0;
  background: var(--el-fill-color-blank);
  color: var(--el-text-color-primary);
  font-family: var(--kp-mono);
  font-size: 12.5px;
  line-height: 1.7;
  tab-size: 2;
  white-space: pre;
  overflow: auto;
  resize: none;
  outline: none;
  box-shadow: none;
}

.te-textarea:focus {
  border-color: var(--el-color-primary);
}

.te-textarea[readonly] {
  color: var(--el-text-color-regular);
  opacity: 0.85;
}

.te-tools {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding-top: 12px;
}

.te-tools-left,
.te-tools-right {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.te-count {
  font-family: var(--kp-mono);
  font-size: 11px;
  color: var(--kp-muted);
}

.te-hint {
  font-size: 11px;
  color: var(--kp-muted);
}

.te-warn {
  font-size: 11px;
  font-weight: 600;
  color: var(--el-color-danger);
}

.te-status {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  white-space: nowrap;
}

.te-status i {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: currentColor;
  display: inline-block;
}

.te-status.saved {
  color: var(--el-color-success);
}

.te-status.dirty {
  color: var(--el-color-warning);
}

.te-status.saving {
  color: var(--el-color-primary);
}

@media (max-width: 720px) {
  .te-body {
    grid-template-columns: minmax(0, 1fr);
  }

  .te-side {
    display: none;
  }

  .te-chips {
    display: flex;
  }

  .te-editor {
    padding: 10px 14px 14px;
  }

  .te-textarea {
    min-height: 460px;
    resize: none;
  }

  .te-sub {
    display: none;
  }

  .te-head {
    flex-wrap: wrap;
  }

  .te-tools {
    align-items: flex-start;
  }
}
</style>
