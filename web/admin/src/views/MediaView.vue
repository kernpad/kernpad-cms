<template>
  <div>
    <PageHeader :title="t('page.media.title')" :description="t('page.media.subtitle')">
      <el-button v-if="can('media:manage')" type="primary" @click="pickFiles">
        <el-icon><UploadFilled /></el-icon>
        {{ t('media.upload') }}
      </el-button>
    </PageHeader>

    <div class="kp-card pad media-toolbar">
      <div class="folder-chips" role="group" :aria-label="t('media.foldersLabel')">
        <button
          type="button"
          class="folder-chip"
          :class="{ active: activeFolder === '' }"
          @click="selectFolder('')"
        >{{ t('common.all') }}</button>
        <button
          v-for="folder in folders"
          :key="folder.name"
          type="button"
          class="folder-chip"
          :class="{ active: activeFolder === folder.name }"
          :title="t('media.folderTitle', { name: folder.name, count: folder.count })"
          @click="selectFolder(folder.name)"
        >
          <el-icon><FolderOpened /></el-icon>
          <span class="fc-name">{{ folder.name }}</span>
          <span class="fc-count">{{ folder.count }}</span>
        </button>
        <span
          v-for="name in pendingFolders"
          :key="`pending-${name}`"
          class="folder-chip pending"
          :title="t('media.pendingFolder', { name })"
        >
          <el-icon><FolderOpened /></el-icon>
          <span class="fc-name">{{ name }}</span>
          <span class="fc-count">0</span>
        </span>
        <button
          v-if="can('media:manage')"
          type="button"
          class="folder-chip folder-new"
          @click="promptNewFolder"
        >
          <el-icon><Plus /></el-icon>
          {{ t('media.newFolder') }}
        </button>
      </div>

      <div class="media-toolbar-main">
        <el-input
          v-model="qInput"
          :placeholder="t('media.searchPlaceholder')"
          clearable
          class="media-search"
          @keyup.enter="applySearch"
          @clear="applySearch"
        >
          <template #prefix><el-icon><Search /></el-icon></template>
        </el-input>
        <el-button @click="applySearch">{{ t('common.search') }}</el-button>
        <el-button @click="refreshAll">
          <el-icon><Refresh /></el-icon>{{ t('common.refresh') }}</el-button>
        <el-checkbox v-model="unusedOnly" @change="applyFilters">仅看未引用</el-checkbox>
        <span class="grow"></span>
        <el-radio-group v-model="viewMode" size="small" class="view-switch" @change="saveViewMode">
          <el-radio-button value="grid" title="网格视图">
            <el-icon><Grid /></el-icon>
          </el-radio-button>
          <el-radio-button value="list" title="列表视图">
            <el-icon><List /></el-icon>
          </el-radio-button>
        </el-radio-group>
        <span class="muted text-xs">共 {{ total }} 个文件</span>
      </div>
    </div>

    <div
      v-if="can('media:manage')"
      class="upload-dropzone"
      :class="{ dragover: dragOver, busy: uploading }"
      @click="pickFiles"
      @dragover.prevent="dragOver = true"
      @dragenter.prevent="dragOver = true"
      @dragleave.prevent="dragOver = false"
      @drop.prevent="onDrop"
    >
      <div class="u-icon"><el-icon><UploadFilled /></el-icon></div>
      <strong>{{ uploading ? uploadStatusText : '拖拽文件到这里，或点击选择' }}</strong>
      <div class="u-hint">{{ uploadHint }}</div>
      <input ref="fileInput" type="file" multiple :accept="mediaAccept" hidden @change="onFileChange" />
    </div>

    <div v-if="uploadFailures.length" class="upload-failures">
      <div class="uf-head">
        <div>
          <strong>{{ uploadFailures.length }} 个文件未上传成功</strong>
          <span class="muted text-xs">
            {{
              storageDriver === 's3'
                ? '直传失败通常是桶权限或跨域（CORS）未放开。'
                : '请检查文件类型与大小。'
            }}
          </span>
        </div>
        <div class="uf-actions">
          <el-button
            size="small"
            :disabled="uploading || !hasRetryable"
            @click="retryFailed"
          >
            重试失败文件
          </el-button>
          <el-button size="small" link :disabled="uploading" @click="uploadFailures = []">{{ t('common.close') }}</el-button>
        </div>
      </div>
      <ul class="uf-list">
        <li v-for="(row, index) in uploadFailures" :key="`${row.name}-${index}`">
          <span class="uf-name" :title="row.name">{{ row.name }}</span>
          <span class="uf-msg">{{ row.message }}</span>
          <el-button
            v-if="row.retryable"
            size="small"
            link
            type="primary"
            :disabled="uploading"
            @click="retryOne(index)"
          >{{ t('common.retry') }}</el-button>
        </li>
      </ul>
    </div>

    <input ref="replaceInput" type="file" :accept="mediaAccept" hidden @change="onReplaceChange" />

    <div v-if="can('media:manage') && selectedIds.length" class="kp-card pad media-batch">
      <strong>已选 {{ selectedIds.length }} 项</strong>
      <el-button type="primary" plain :loading="batchBusy" @click="batchAction('optimize')">批量优化为 WebP</el-button>
      <el-button type="danger" plain :loading="batchBusy" @click="batchAction('delete')">批量删除</el-button>
      <el-button link @click="selectedIds = []">取消选择</el-button>
    </div>

    <div v-if="viewMode === 'grid' && loading && !items.length" class="media-grid">
      <div v-for="n in 8" :key="n" class="media-card media-skeleton">
        <div class="sk-thumb"></div>
        <div class="sk-line"></div>
        <div class="sk-line short"></div>
      </div>
    </div>

    <div v-else class="media-wrap">
      <div v-if="viewMode === 'grid'" v-loading="loading" class="media-grid">
        <div v-for="item in items" :key="item.id" class="media-card">
          <div class="media-thumb">
            <el-checkbox
              v-if="can('media:manage')"
              class="media-pick"
              :model-value="selectedIds.includes(item.id)"
              aria-label="选择文件"
              @change="toggleSelect(item, $event)"
              @click.stop
            />
            <img v-if="isImage(item)" :src="mediaSrc(item)" :alt="item.alt || item.name" loading="lazy" />
            <div v-else class="file-ph">
              <el-icon :size="34"><Document /></el-icon>
              <span>{{ fileExt(item.name) }}</span>
            </div>
            <div v-if="can('media:manage')" class="media-overlay">
              <el-button circle size="small" :title="t('common.copyLink')" @click.stop="copyUrl(item)">
                <el-icon><CopyDocument /></el-icon>
              </el-button>
              <el-button circle size="small" title="编辑信息" @click.stop="openEdit(item)">
                <el-icon><EditPen /></el-icon>
              </el-button>
              <el-button v-if="isImage(item)" circle size="small" title="编辑图片（裁剪 / 水印）" @click.stop="openImageEditor(item)">
                <el-icon><Crop /></el-icon>
              </el-button>
              <el-button circle size="small" title="移动到文件夹" @click.stop="openMove(item)">
                <el-icon><FolderOpened /></el-icon>
              </el-button>
              <el-button circle size="small" title="替换文件" @click.stop="pickReplace(item)">
                <el-icon><Upload /></el-icon>
              </el-button>
              <el-button circle size="small" :title="t('common.delete')" @click.stop="remove(item)">
                <el-icon><Delete /></el-icon>
              </el-button>
            </div>
          </div>
          <div class="media-info">
            <div class="m-name" :title="item.name">{{ item.name }}</div>
            <div class="m-meta-row">
              <div class="m-meta">
                {{ formatBytes(item.size) }}
                <template v-if="item.width"> · {{ item.width }}×{{ item.height }}</template>
                <template v-if="item.alt"> · alt</template>
              </div>
              <button class="ref-badge" :class="{ zero: !refCount(item) }" @click.stop="openRefs(item)">
                <el-icon><Link /></el-icon>
                {{ refCount(item) }}
              </button>
            </div>
            <div v-if="item.folder" class="m-folder" :title="item.folder">
              <el-icon><FolderOpened /></el-icon>
              <span>{{ item.folder }}</span>
            </div>
          </div>
        </div>
      </div>

      <el-table v-else v-loading="loading" :data="items" class="media-table" empty-text="没有符合条件的文件">
        <el-table-column v-if="can('media:manage')" label="选择" width="64">
          <template #default="{ row }">
            <el-checkbox :model-value="selectedIds.includes(row.id)" @change="toggleSelect(row, $event)" />
          </template>
        </el-table-column>
        <el-table-column label="文件名" min-width="260">
          <template #default="{ row }">
            <div class="row-file">
              <img v-if="isImage(row)" class="row-thumb" :src="row.url" :alt="row.alt || row.name" loading="lazy" />
              <div v-else class="row-thumb row-thumb-file">
                <el-icon><Document /></el-icon>
              </div>
              <div class="row-name" :title="row.name">{{ row.name }}</div>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="120">
          <template #default="{ row }">{{ typeLabel(row) }}</template>
        </el-table-column>
        <el-table-column label="大小" width="110">
          <template #default="{ row }">{{ formatBytes(row.size) }}</template>
        </el-table-column>
        <el-table-column label="文件夹" width="140">
          <template #default="{ row }">
            <span v-if="row.folder" class="row-folder" :title="row.folder">{{ row.folder }}</span>
            <span v-else class="faint">—</span>
          </template>
        </el-table-column>
        <el-table-column label="引用" width="90">
          <template #default="{ row }">
            <el-button link type="primary" @click="openRefs(row)">
              {{ refCount(row) }} 处
            </el-button>
          </template>
        </el-table-column>
        <el-table-column label="上传时间" width="170">
          <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
        </el-table-column>
        <el-table-column v-if="can('media:manage')" label="操作" width="380" fixed="right">
          <template #default="{ row }">
            <el-button link @click="copyUrl(row)">{{ t('common.copyLink') }}</el-button>
            <el-button link @click="openEdit(row)">{{ t('common.edit') }}</el-button>
            <el-button v-if="isImage(row)" link @click="openImageEditor(row)">裁剪水印</el-button>
            <el-button link @click="openMove(row)">移动</el-button>
            <el-button link @click="pickReplace(row)">替换</el-button>
            <el-button link type="danger" @click="remove(row)">{{ t('common.delete') }}</el-button>
          </template>
        </el-table-column>
      </el-table>

      <EmptyState
        v-if="viewMode === 'grid' && !loading && !items.length"
        :title="emptyTitle"
        :description="emptyDescription"
        :action-text="emptyActionText"
        @action="pickFiles"
      />

      <div v-if="total > pageSize" class="pager">
        <span class="total">第 {{ page }} 页 · 共 {{ total }} 个文件</span>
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

    <el-dialog v-model="editVisible" title="编辑媒体信息" width="min(500px, 92vw)">
      <div v-if="editing" class="edit-preview">
        <img v-if="isImage(editing)" :src="editing.url" :alt="editing.name" />
        <div v-else class="edit-file-icon"><el-icon :size="30"><Document /></el-icon></div>
        <div class="edit-preview-meta">
          <div class="mono text-xs">{{ editing.path || editing.url }}</div>
          <div class="faint text-xs">
            {{ formatBytes(editing.size) }}
            <template v-if="editing.width"> · {{ editing.width }}×{{ editing.height }}</template>
          </div>
        </div>
      </div>
      <el-form label-position="top" style="margin-top: 14px">
        <el-form-item label="文件名">
          <el-input v-model="editForm.name" maxlength="200" />
        </el-form-item>
        <el-form-item label="替代文本（alt）">
          <el-input
            v-model="editForm.alt"
            type="textarea"
            :rows="2"
            maxlength="200"
            placeholder="描述图片内容，有助于无障碍访问与 SEO。"
          />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="editVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="editSaving" @click="saveEdit">{{ t('common.save') }}</el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="editorVisible"
      title="图片编辑 · 裁剪与文字水印"
      width="min(1080px, 96vw)"
      destroy-on-close
      @closed="editorItem = null"
    >
      <ImageEditor
        v-if="editorItem"
        :src="mediaSrc(editorItem)"
        :filename="editorItem.name"
        @saved="onImageSaved"
        @cancel="editorVisible = false"
      />
    </el-dialog>

    <el-dialog
      v-model="moveVisible"
      title="移动到文件夹"
      width="min(480px, 92vw)"
      @closed="resetMove"
    >
      <div v-if="moveTarget" class="move-target">
        <el-icon><Document /></el-icon>
        <span class="move-target-name" :title="moveTarget.name">{{ moveTarget.name }}</span>
        <span class="move-target-folder" :title="moveTarget.folder || '根目录'">
          当前：{{ moveTarget.folder || '根目录' }}
        </span>
      </div>

      <el-radio-group v-model="moveMode" class="move-modes">
        <el-radio value="existing" :disabled="!moveCandidates.length">已有文件夹</el-radio>
        <el-radio value="new">新建文件夹</el-radio>
        <el-radio value="root">移回根目录</el-radio>
      </el-radio-group>

      <el-select
        v-if="moveMode === 'existing'"
        v-model="moveFolder"
        placeholder="选择文件夹"
        class="move-control"
      >
        <el-option v-for="name in moveCandidates" :key="name" :label="name" :value="name" />
      </el-select>
      <el-input
        v-else-if="moveMode === 'new'"
        v-model="moveNewName"
        class="move-control"
        maxlength="60"
        show-word-limit
        placeholder="输入新文件夹名称"
        @keyup.enter="confirmMove"
      />
      <p v-else class="move-hint">文件会回到媒体库根目录，不再属于任何文件夹。</p>

      <template #footer>
        <el-button @click="moveVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="moveSaving" @click="confirmMove">移动</el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="refsVisible" title="引用情况" size="min(520px, 92vw)">
      <div v-loading="refsLoading" class="refs-body">
        <div class="refs-head">
          <div class="refs-file" :title="refsItem?.name">{{ refsItem?.name }}</div>
          <el-tag size="small" type="info" round>{{ refsList.length }} 处引用</el-tag>
        </div>
        <el-table :data="refsList" size="small" empty-text="还没有内容引用这个文件" @row-click="gotoContent">
          <el-table-column label="标题" min-width="160">
            <template #default="{ row }">
              <span class="ref-link">{{ row.title || '（无标题）' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="类型" width="76">
            <template #default="{ row }">{{ row.type === 'page' ? '页面' : '文章' }}</template>
          </el-table-column>
          <el-table-column label="状态" width="88">
            <template #default="{ row }">
              <el-tag size="small" :type="statusTagType(row.status)" effect="light">
                {{ statusLabel(row.status) }}
              </el-tag>
            </template>
          </el-table-column>
        </el-table>
        <p class="faint text-xs refs-tip">点击一行可打开对应内容的编辑页。</p>
      </div>
    </el-drawer>

    <el-dialog v-model="inUseVisible" title="文件正在被使用" width="min(560px, 92vw)">
      <p class="in-use-desc">
        「{{ inUseItem?.name }}」仍被以下内容引用，无法删除。请先在对应内容中移除引用。
      </p>
      <el-table :data="inUseRefs" size="small" empty-text="没有读取到引用详情">
        <el-table-column label="标题" min-width="170">
          <template #default="{ row }">
            <el-button link type="primary" @click="gotoContent(row)">
              {{ row.title || '（无标题）' }}
            </el-button>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="76">
          <template #default="{ row }">{{ row.type === 'page' ? '页面' : '文章' }}</template>
        </el-table-column>
        <el-table-column label="状态" width="90">
          <template #default="{ row }">{{ statusLabel(row.status) }}</template>
        </el-table-column>
      </el-table>
      <template #footer>
        <el-button @click="inUseVisible = false">知道了</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import api, { buildQuery } from '../api'
import { getStorageDriver, uploadMediaFile } from '../media-upload'
import ImageEditor from '../components/ImageEditor.vue'
import { can, session } from '../session'
import { absoluteUrl, copyText, formatBytes, formatDate, statusLabel } from '../utils'

const MAX_SIZE = 20 * 1024 * 1024
const mediaAccept = 'image/*,video/*,audio/*,.pdf,.doc,.docx,.xls,.xlsx,.ppt,.pptx,.zip,.txt,.csv,.md'

const router = useRouter()

const items = ref([])
const total = ref(0)
const page = ref(1)
const pageSize = 24
const qInput = ref('')
const q = ref('')
const loading = ref(false)
const uploading = ref(false)
const dragOver = ref(false)
const fileInput = ref(null)
const editVisible = ref(false)
const editorVisible = ref(false)
const editorItem = ref(null)
const editSaving = ref(false)
const editing = ref(null)
const editForm = reactive({ name: '', alt: '' })
const replaceInput = ref(null)
const replaceTarget = ref(null)
const replacing = ref(false)

const viewMode = ref('grid')
const selectedIds = ref([])
const batchBusy = ref(false)
const unusedOnly = ref(false)
const refs = ref({})
const refsVisible = ref(false)
const refsLoading = ref(false)
const refsItem = ref(null)
const refsList = ref([])
const inUseVisible = ref(false)
const inUseItem = ref(null)
const inUseRefs = ref([])

const folders = ref([])
const pendingFolders = ref([])
const activeFolder = ref('')
const moveVisible = ref(false)
const moveTarget = ref(null)
const moveMode = ref('existing')
const moveFolder = ref('')
const moveNewName = ref('')
const moveSaving = ref(false)

const folderNames = computed(() => {
  const names = folders.value.map((folder) => folder.name)
  for (const name of pendingFolders.value) {
    if (!names.includes(name)) names.push(name)
  }
  return names
})

/** 移动目标里排除文件当前所在文件夹，避免“移动”后没有变化。 */
const moveCandidates = computed(() => {
  const current = (moveTarget.value && moveTarget.value.folder) || ''
  return folderNames.value.filter((name) => name !== current)
})

const emptyTitle = computed(() => {
  if (unusedOnly.value) return '没有未被引用的文件'
  if (activeFolder.value) return `「${activeFolder.value}」里还没有文件`
  return '媒体库还是空的'
})

const emptyDescription = computed(() => {
  if (unusedOnly.value) return '所有文件都已被内容引用，或者可以换个关键词再试。'
  if (activeFolder.value) return '可以从其他文件夹移动文件进来，或在卡片操作里选择「移动到文件夹」。'
  return '上传一张图片作为文章封面，或者拖入整个素材文件夹。'
})

const emptyActionText = computed(() =>
  !unusedOnly.value && !activeFolder.value && can('media:manage') ? '上传第一个文件' : ''
)

// 直传相关：driver 决定走 presign 直传还是本地 multipart
const storageDriver = ref('')
const uploadFailures = ref([])
const uploadProgress = ref({ index: 0, total: 0 })

const uploadHint = computed(() =>
  storageDriver.value === 's3'
    ? 'S3 直传：文件由浏览器直接写入对象存储，单个文件不超过 20 MB'
    : '支持图片、音视频与常用文档，单个文件不超过 20 MB'
)

const uploadStatusText = computed(() => {
  const { index, total } = uploadProgress.value
  return total ? `正在上传（第 ${index}/${total} 个），请稍候…` : '正在上传，请稍候…'
})

const hasRetryable = computed(() => uploadFailures.value.some((row) => row.retryable))

function restoreViewMode() {
  try {
    viewMode.value = localStorage.getItem('kp_media_view') === 'list' ? 'list' : 'grid'
  } catch {
    viewMode.value = 'grid'
  }
}

function saveViewMode() {
  try {
    localStorage.setItem('kp_media_view', viewMode.value)
  } catch {
    /* 忽略存储失败 */
  }
}

const FOLDER_KEY = 'kp_media_folder'
const PENDING_FOLDER_KEY = 'kp_media_pending_folders'

function persistActiveFolder() {
  try {
    if (activeFolder.value) localStorage.setItem(FOLDER_KEY, activeFolder.value)
    else localStorage.removeItem(FOLDER_KEY)
  } catch {
    /* 忽略存储失败 */
  }
}

function persistPendingFolders() {
  try {
    localStorage.setItem(PENDING_FOLDER_KEY, JSON.stringify(pendingFolders.value))
  } catch {
    /* 忽略存储失败 */
  }
}

function restoreFolderState() {
  try {
    activeFolder.value = localStorage.getItem(FOLDER_KEY) || ''
    const raw = JSON.parse(localStorage.getItem(PENDING_FOLDER_KEY) || '[]')
    if (Array.isArray(raw)) {
      pendingFolders.value = [
        ...new Set(
          raw
            .filter((name) => typeof name === 'string')
            .map((name) => name.trim())
            .filter(Boolean)
        )
      ].slice(0, 50)
    }
  } catch {
    activeFolder.value = ''
    pendingFolders.value = []
  }
}

/** 拉取真实文件夹（后端只返回非空文件夹），并清理已失效的本地状态。 */
async function loadFolders() {
  try {
    const data = await api.get('/media/folders', { silent: true })
    const list = ((data && data.items) || []).filter((folder) => folder && folder.name)
    folders.value = list
    const names = new Set(list.map((folder) => folder.name))
    if (activeFolder.value && !names.has(activeFolder.value)) {
      activeFolder.value = ''
      page.value = 1
      persistActiveFolder()
    }
    const nextPending = pendingFolders.value.filter((name) => !names.has(name))
    if (nextPending.length !== pendingFolders.value.length) {
      pendingFolders.value = nextPending
      persistPendingFolders()
    }
  } catch {
    /* 文件夹接口失败时保留现有 chips，不影响媒体列表 */
  }
}

async function refreshAll() {
  await loadFolders()
  await load()
}

function selectFolder(name) {
  if (name === activeFolder.value) return
  activeFolder.value = name
  persistActiveFolder()
  page.value = 1
  load()
}

async function promptNewFolder() {
  let name = ''
  try {
    const result = await ElMessageBox.prompt(
      '输入文件夹名称，它会作为移动目标保留；移入文件后才会真正保存。',
      '新建文件夹',
      {
        confirmButtonText: '添加',
        cancelButtonText: '取消',
        inputPlaceholder: '例如：文章封面',
        inputValidator: (input) => {
          const value = String(input || '').trim()
          if (!value) return '请输入文件夹名称'
          if ([...value].length > 60) return '文件夹名称不能超过 60 个字符'
          if (folderNames.value.includes(value)) return '这个文件夹已经存在'
          return true
        }
      }
    )
    name = String(result.value || '').trim()
  } catch {
    return
  }
  if (!name) return
  pendingFolders.value = [...pendingFolders.value, name]
  persistPendingFolders()
  ElMessage.success(`已添加「${name}」，移动文件时可以选择`)
}

function openMove(item) {
  if (!can('media:manage') || !item) return
  moveTarget.value = item
  moveNewName.value = ''
  const candidates = moveCandidates.value
  if (candidates.length) {
    moveMode.value = 'existing'
    moveFolder.value =
      activeFolder.value && candidates.includes(activeFolder.value)
        ? activeFolder.value
        : candidates[0]
  } else {
    moveMode.value = 'new'
    moveFolder.value = ''
  }
  moveVisible.value = true
}

function resetMove() {
  moveTarget.value = null
  moveMode.value = 'existing'
  moveFolder.value = ''
  moveNewName.value = ''
}

async function confirmMove() {
  const item = moveTarget.value
  if (!item || moveSaving.value) return
  let folder = ''
  if (moveMode.value === 'existing') {
    if (!moveFolder.value) {
      ElMessage.warning('请选择文件夹')
      return
    }
    folder = moveFolder.value
  } else if (moveMode.value === 'new') {
    folder = moveNewName.value.trim()
    if (!folder) {
      ElMessage.warning('请输入文件夹名称')
      return
    }
    if ([...folder].length > 60) {
      ElMessage.warning('文件夹名称不能超过 60 个字符')
      return
    }
  }

  moveSaving.value = true
  try {
    // 同时带上 alt：避免旧后端把未传的 alt 当作空值覆盖
    await api.put(`/media/${item.id}`, { alt: item.alt || '', folder })
    ElMessage.success(folder ? `已移动到「${folder}」` : '已移回根目录')
    moveVisible.value = false
    await refreshAll()
  } catch {
    /* api 已提示 */
  } finally {
    moveSaving.value = false
  }
}

function refCount(item) {
  return (refs.value && refs.value[item.id]) || 0
}

function typeLabel(item) {
  const mime = item.mime || ''
  if (mime.startsWith('image/')) return `${mime.slice(6).toUpperCase()} 图片`
  return fileExt(item.name)
}

function statusTagType(status) {
  if (status === 'published') return 'success'
  if (status === 'scheduled') return 'warning'
  if (status === 'trashed') return 'danger'
  return 'info'
}

const siteUrl = () => (session.site.url || location.origin).replace(/\/+$/, '')

function isImage(item) {
  if (!item) return false
  if (item.mime && item.mime.startsWith('image/')) return true
  return /\.(png|jpe?g|gif|webp|svg|avif)$/i.test(item.url || item.name || '')
}

function fileExt(name) {
  const m = /\.([a-z0-9]+)$/i.exec(name || '')
  return m ? m[1].toUpperCase() : 'FILE'
}

let loadSeq = 0

async function load() {
  const seq = ++loadSeq
  loading.value = true
  try {
    const params = { q: q.value, page: page.value, size: pageSize }
    if (unusedOnly.value) params.unused = 1
    if (activeFolder.value) params.folder = activeFolder.value
    const data = await api.get(`/media${buildQuery(params)}`)
    if (seq !== loadSeq) return
    items.value = (data && data.items) || []
    total.value = (data && data.total) || 0
    refs.value = (data && data.refs) || {}
    const visible = new Set(items.value.map((x) => x.id))
    selectedIds.value = selectedIds.value.filter((id) => visible.has(id))
    window.dispatchEvent(new CustomEvent('kp:content-changed'))
  } catch {
    if (seq !== loadSeq) return
    items.value = []
    total.value = 0
    refs.value = {}
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function applyFilters() {
  q.value = qInput.value.trim()
  page.value = 1
  load()
}

function toggleSelect(item, checked) {
  const id = item.id
  if (checked) {
    if (!selectedIds.value.includes(id)) selectedIds.value.push(id)
  } else {
    selectedIds.value = selectedIds.value.filter((x) => x !== id)
  }
}

async function batchAction(action) {
  if (!selectedIds.value.length || batchBusy.value) return
  const isDelete = action === 'delete'
  try {
    await ElMessageBox.confirm(
      isDelete
        ? `删除选中的 ${selectedIds.value.length} 个文件？正在被内容引用的文件会被跳过。`
        : `为选中的 ${selectedIds.value.length} 个图片生成 WebP 压缩缓存？不会覆盖原图。`,
      isDelete ? '批量删除' : '批量优化',
      { type: isDelete ? 'warning' : 'info', confirmButtonText: '确认', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  batchBusy.value = true
  try {
    const data = await api.post('/media/batch', { ids: selectedIds.value, action })
    const skipped = (data.skipped || []).length
    const saved = data.saved_bytes ? `，节省 ${formatBytes(data.saved_bytes)}` : ''
    ElMessage.success(`已处理 ${data.affected || 0} 项${saved}${skipped ? `，跳过 ${skipped} 项` : ''}`)
    selectedIds.value = []
    await refreshAll()
  } catch (e) {
    ElMessage.error(e.message)
  } finally {
    batchBusy.value = false
  }
}

function applySearch() {
  applyFilters()
}

function onPage(p) {
  page.value = p
  load()
}

function pickFiles() {
  if (uploading.value) return
  fileInput.value?.click()
}

function onFileChange(e) {
  const files = Array.from(e.target.files || [])
  e.target.value = ''
  if (files.length) uploadFiles(files)
}

function onDrop(e) {
  dragOver.value = false
  const files = Array.from(e.dataTransfer?.files || [])
  if (files.length) uploadFiles(files)
}

async function uploadFiles(files) {
  if (!can('media:manage') || uploading.value) return
  uploading.value = true
  uploadFailures.value = []
  uploadProgress.value = { index: 0, total: files.length }
  let success = 0

  for (let i = 0; i < files.length; i += 1) {
    const file = files[i]
    uploadProgress.value = { index: i + 1, total: files.length }
    if (file.size > MAX_SIZE) {
      uploadFailures.value.push({ file, name: file.name, message: '文件超过 20 MB', retryable: false })
      continue
    }
    try {
      await uploadMediaFile(file)
      success += 1
    } catch (err) {
      uploadFailures.value.push({ file, name: file.name, message: messageOf(err), retryable: true })
    }
  }

  uploading.value = false
  uploadProgress.value = { index: 0, total: 0 }
  if (success) {
    ElMessage.success(`已上传 ${success} 个文件`)
    page.value = 1
    await load()
  }
  if (uploadFailures.value.length && !success) {
    ElMessage.error(uploadFailures.value[0].message)
  }
}

function messageOf(err) {
  return (err && err.message) || '上传失败，请稍后重试'
}

/** 只重试单个失败文件，保留其余失败记录。 */
async function retryOne(index) {
  const row = uploadFailures.value[index]
  if (!row || !row.file || uploading.value) return
  uploading.value = true
  uploadProgress.value = { index: 1, total: 1 }
  try {
    await uploadMediaFile(row.file)
    uploadFailures.value.splice(index, 1)
    ElMessage.success(`「${row.name}」上传成功`)
    page.value = 1
    await load()
  } catch (err) {
    row.message = messageOf(err)
  } finally {
    uploading.value = false
    uploadProgress.value = { index: 0, total: 0 }
  }
}

function retryFailed() {
  const files = uploadFailures.value.filter((row) => row.retryable && row.file).map((row) => row.file)
  if (files.length) uploadFiles(files)
}

async function copyUrl(item) {
  await copyText(absoluteUrl(siteUrl(), item.url))
  ElMessage.success('链接已复制')
}

/** 缩略图地址：替换文件后加一次版本号，避免浏览器缓存旧图。 */
function mediaSrc(item) {
  if (!item || !item.url) return ''
  if (!item.bust) return item.url
  return `${item.url}${item.url.includes('?') ? '&' : '?'}v=${item.bust}`
}

function pickReplace(item) {
  if (!can('media:manage')) return
  replaceTarget.value = item
  replaceInput.value?.click()
}

async function onReplaceChange(e) {
  const file = (e.target.files || [])[0]
  e.target.value = ''
  const target = replaceTarget.value
  if (!file || !target) return
  if (file.size > 20 * 1024 * 1024) {
    ElMessage.warning('文件超过 20 MB，未替换')
    return
  }
  try {
    await ElMessageBox.confirm(
      `用「${file.name}」替换「${target.name}」？原文件地址保持不变，引用会自动指向新内容。`,
      '替换文件',
      { confirmButtonText: '替换', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  replacing.value = true
  try {
    const payload = new FormData()
    payload.append('file', file)
    const data = await api.upload(`/media/${target.id}/replace`, payload)
    const updated = data && typeof data === 'object' ? data : {}
    const row = items.value.find((it) => it.id === target.id)
    if (row) {
      if (updated.url) row.url = updated.url
      if (updated.name) row.name = updated.name
      if (updated.size != null) row.size = updated.size
      if (updated.width != null) row.width = updated.width
      if (updated.height != null) row.height = updated.height
      if (updated.mime) row.mime = updated.mime
      row.bust = Date.now()
    }
    ElMessage.success('已替换，引用该地址的内容会显示新文件')
  } catch {
    /* api 已提示 */
  } finally {
    replacing.value = false
    replaceTarget.value = null
  }
}

function openImageEditor(item) {
  if (!item || !isImage(item)) return
  editorItem.value = item
  editorVisible.value = true
}

function onImageSaved() {
  editorVisible.value = false
  load()
}

function openEdit(item) {
  editing.value = item
  editForm.name = item.name || ''
  editForm.alt = item.alt || ''
  editVisible.value = true
}

async function saveEdit() {
  if (!editing.value) return
  if (!editForm.name.trim()) {
    ElMessage.warning('文件名不能为空')
    return
  }
  editSaving.value = true
  try {
    await api.put(`/media/${editing.value.id}`, {
      name: editForm.name.trim(),
      alt: editForm.alt
    })
    ElMessage.success('媒体信息已更新')
    editVisible.value = false
    load()
  } catch {
    /* api 已提示 */
  } finally {
    editSaving.value = false
  }
}

async function openRefs(item) {
  refsItem.value = item
  refsList.value = []
  refsVisible.value = true
  refsLoading.value = true
  try {
    const data = await api.get(`/media/${item.id}`, { silent: true })
    refsList.value = (data && data.references) || []
  } catch (err) {
    ElMessage.error((err && err.message) || '读取引用信息失败')
  } finally {
    refsLoading.value = false
  }
}

function gotoContent(row) {
  if (!row || !row.content_id) return
  refsVisible.value = false
  inUseVisible.value = false
  router.push(`/content/${row.content_id}`)
}

async function remove(item) {
  try {
    await ElMessageBox.confirm(
      `删除「${item.name}」？删除后不可恢复；如果文件仍被内容引用，需要先解除引用。`,
      '删除媒体',
      { confirmButtonText: '删除', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  try {
    await api.del(`/media/${item.id}`, { silent: true })
    ElMessage.success('已删除')
    if (items.value.length === 1 && page.value > 1) page.value -= 1
    await refreshAll()
  } catch (err) {
    if (err && err.status === 409) {
      const data = (err && err.data) || {}
      inUseItem.value = item
      inUseRefs.value = (data.references || []).slice()
      inUseVisible.value = true
      if (!inUseRefs.value.length) {
        try {
          const detail = await api.get(`/media/${item.id}`, { silent: true })
          inUseRefs.value = (detail && detail.references) || []
        } catch {
          /* 保留空列表 */
        }
      }
      return
    }
    ElMessage.error((err && err.message) || '删除失败')
  }
}

onMounted(() => {
  restoreViewMode()
  restoreFolderState()
  getStorageDriver().then((driver) => {
    storageDriver.value = driver
  })
  loading.value = true
  loadFolders().finally(load)
})
</script>

<style scoped>
.media-batch {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 14px;
}
.media-pick {
  position: absolute;
  top: 8px;
  left: 8px;
  z-index: 3;
  height: 24px;
  padding: 0 5px;
  border-radius: 6px;
  background: var(--kp-card);
  box-shadow: 0 2px 8px rgba(15, 23, 42, 0.16);
}
.media-thumb {
  position: relative;
}
.media-toolbar {
  margin-bottom: 16px;
}

.folder-chips {
  display: flex;
  align-items: center;
  gap: 7px;
  flex-wrap: wrap;
  padding-bottom: 12px;
  margin-bottom: 12px;
  border-bottom: 1px solid var(--kp-line-soft);
}

.folder-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 220px;
  padding: 4px 10px;
  border: 1px solid var(--kp-line);
  border-radius: 999px;
  background: var(--kp-card);
  color: var(--kp-muted);
  font-family: inherit;
  font-size: 11.5px;
  line-height: 1.5;
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s, color 0.15s;
}

.folder-chip:hover {
  border-color: var(--kp-primary);
  color: var(--kp-primary);
}

.folder-chip.active {
  border-color: var(--kp-primary);
  background: var(--kp-gradient-soft);
  color: var(--kp-primary);
  font-weight: 600;
}

.folder-chip .el-icon {
  flex: none;
  font-size: 12px;
}

.fc-name {
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.fc-count {
  flex: none;
  min-width: 16px;
  padding: 0 4px;
  border-radius: 999px;
  background: var(--el-fill-color);
  color: var(--kp-muted);
  font-size: 10px;
  line-height: 15px;
  text-align: center;
}

.folder-chip.active .fc-count {
  background: var(--kp-primary);
  color: #fff;
}

.folder-chip.pending {
  border-style: dashed;
  cursor: default;
  opacity: 0.78;
}

.folder-chip.pending:hover {
  border-color: var(--kp-line);
  color: var(--kp-muted);
}

.folder-chip.folder-new {
  border-style: dashed;
  background: transparent;
}

/* 五个操作按钮在窄卡片里排成一行，收紧间距避免溢出 */
.media-overlay {
  gap: 2px;
  padding: 7px;
}

.media-toolbar-main {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.media-search {
  width: 300px;
  max-width: 100%;
}

.view-switch :deep(.el-radio-button__inner) {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  padding: 7px 10px;
}

.m-meta-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}

.m-folder {
  display: flex;
  align-items: center;
  gap: 4px;
  margin-top: 4px;
  font-size: 10.5px;
  color: var(--kp-muted);
}

.m-folder span {
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.row-folder {
  display: inline-block;
  max-width: 124px;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  vertical-align: middle;
  font-size: 12px;
  color: var(--kp-muted);
}

.move-target {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--kp-line-soft);
  border-radius: 10px;
  background: var(--kp-page);
  font-size: 12.5px;
  color: var(--kp-ink);
}

.move-target-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-weight: 550;
}

.move-target-folder {
  flex: none;
  max-width: 45%;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  font-size: 10.5px;
  color: var(--kp-muted);
}

.move-modes {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 14px;
  margin: 16px 0 12px;
}

.move-control {
  width: 100%;
}

.move-hint {
  margin: 0;
  font-size: 11.5px;
  color: var(--kp-muted);
}

.ref-badge {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  flex: none;
  border: 1px solid #e0e2ee;
  background: #f7f8fd;
  color: #4f46e5;
  border-radius: 999px;
  padding: 1px 8px;
  font-size: 10.5px;
  line-height: 18px;
  cursor: pointer;
  font-family: inherit;
}

.ref-badge:hover {
  border-color: #c7d2fe;
  background: #eef2ff;
}

.ref-badge.zero {
  color: var(--kp-muted, #6b7280);
  cursor: default;
}

.ref-badge.zero:hover {
  border-color: #e0e2ee;
  background: #f7f8fd;
}

.media-table {
  width: 100%;
}

.row-file {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}

.row-thumb {
  width: 38px;
  height: 38px;
  border-radius: 8px;
  object-fit: cover;
  background: #f5f5fa;
  flex: none;
}

.row-thumb-file {
  display: grid;
  place-items: center;
  color: #a5a9bd;
}

.row-name {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.refs-body {
  min-height: 160px;
}

.refs-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 10px;
}

.refs-file {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12.5px;
  color: #4b5563;
}

.ref-link {
  color: #4338ca;
  font-size: 12.5px;
}

.refs-tip {
  margin: 10px 0 0;
}

.in-use-desc {
  margin: 0 0 12px;
  font-size: 13px;
  color: #4b5563;
  line-height: 1.7;
}

.upload-dropzone {
  margin-bottom: 18px;
}

.upload-dropzone.busy {
  cursor: progress;
  opacity: 0.86;
}

.upload-failures {
  margin-bottom: 16px;
  padding: 14px 16px;
  border: 1px solid var(--el-color-danger-light-8, #fbe4e4);
  border-radius: 13px;
  background: var(--el-color-danger-light-9, #fdf6f7);
}

.uf-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.uf-head strong {
  display: block;
  font-size: 12.5px;
  font-weight: 650;
  color: var(--el-color-danger, #b91c1c);
}

.uf-head .muted {
  display: block;
  margin-top: 3px;
}

.uf-actions {
  display: flex;
  align-items: center;
  gap: 4px;
  flex: none;
}

.uf-list {
  list-style: none;
  margin: 10px 0 0;
  padding: 0;
  display: grid;
  gap: 6px;
  max-height: 180px;
  overflow: auto;
}

.uf-list li {
  display: flex;
  align-items: baseline;
  gap: 10px;
  font-size: 12px;
  line-height: 1.6;
}

.uf-name {
  flex: none;
  max-width: 42%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: var(--kp-ink, #374151);
}

.uf-msg {
  flex: 1;
  min-width: 0;
  color: var(--el-text-color-regular, #6b7280);
  word-break: break-word;
}

.media-wrap {
  position: relative;
  min-height: 160px;
}

.media-skeleton {
  overflow: hidden;
}

.sk-thumb {
  aspect-ratio: 4 / 3;
  background: linear-gradient(90deg, #f2f3f9 25%, #fafaff 37%, #f2f3f9 63%);
  background-size: 400% 100%;
  animation: sk 1.4s ease infinite;
}

.sk-line {
  height: 10px;
  margin: 10px 12px 0;
  border-radius: 6px;
  background: linear-gradient(90deg, #f2f3f9 25%, #fafaff 37%, #f2f3f9 63%);
  background-size: 400% 100%;
  animation: sk 1.4s ease infinite;
}

.sk-line.short {
  width: 52%;
  margin-bottom: 12px;
  margin-top: 6px;
}

@keyframes sk {
  0% {
    background-position: 100% 50%;
  }
  100% {
    background-position: 0 50%;
  }
}

.file-ph {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  width: 100%;
  height: 100%;
  background: #f7f7fc;
  color: var(--kp-muted, #6b7280);
  font-size: 11px;
  letter-spacing: 0.08em;
}

.edit-preview {
  display: flex;
  align-items: center;
  gap: 14px;
  border: 1px solid var(--kp-line, #e6e8f0);
  border-radius: 12px;
  padding: 10px;
}

.edit-preview img {
  width: 86px;
  height: 66px;
  object-fit: cover;
  border-radius: 8px;
  background: #f5f5fa;
}

.edit-file-icon {
  width: 86px;
  height: 66px;
  display: grid;
  place-items: center;
  border-radius: 8px;
  background: #f5f5fa;
  color: var(--kp-muted, #6b7280);
}

.edit-preview-meta {
  min-width: 0;
  display: grid;
  gap: 4px;
}

.edit-preview-meta .mono {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

@media (max-width: 720px) {
  .folder-chips {
    flex-wrap: nowrap;
    overflow-x: auto;
    -webkit-overflow-scrolling: touch;
    padding-bottom: 10px;
    scrollbar-width: thin;
  }

  .folder-chip {
    flex: none;
  }
}

@media (max-width: 640px) {
  .media-search {
    width: 100%;
  }
}
</style>
