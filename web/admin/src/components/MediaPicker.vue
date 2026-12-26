<template>
  <el-dialog
    v-model="visible"
    :title="title"
    width="860px"
    class="media-picker-dialog"
    append-to-body
    destroy-on-close
  >
    <div class="media-picker-toolbar">
      <el-input
        v-model="query"
        placeholder="搜索文件名或 alt 文本"
        clearable
        @keyup.enter="reload"
        @clear="reload"
      >
        <template #prefix><el-icon><Search /></el-icon></template>
      </el-input>
      <el-button :loading="uploading" @click="pickFile">
        <el-icon><Upload /></el-icon>
        <span>上传图片</span>
      </el-button>
      <input ref="fileInput" type="file" accept="image/*" hidden @change="onFileChange" />
    </div>

    <div v-loading="loading" class="media-picker-body">
      <div v-if="items.length" class="media-picker-grid">
        <div
          v-for="item in items"
          :key="item.id"
          class="media-picker-item"
          :class="{ selected: item.id === modelValue }"
          :title="item.name"
          role="button"
          tabindex="0"
          @click="choose(item)"
          @keydown.enter="choose(item)"
        >
          <div class="thumb">
            <img :src="mediaUrl(item.url)" :alt="item.alt || item.name" loading="lazy" />
          </div>
          <div class="name">{{ item.name }}</div>
          <span v-if="item.id === modelValue" class="check">
            <el-icon><Check /></el-icon>
          </span>
        </div>
      </div>
      <EmptyState
        v-else-if="!loading"
        compact
        title="媒体库还是空的"
        description="上传第一张图片，之后写文章时就能直接选用。"
        action-text="上传图片"
        @action="pickFile"
      />
    </div>

    <template #footer>
      <div class="media-picker-footer">
        <span class="muted">共 {{ total }} 个文件 · 单张不超过 20MB</span>
        <el-pagination
          small
          layout="prev, pager, next"
          :total="total"
          :page-size="size"
          :current-page="page"
          @current-change="onPage"
        />
      </div>
    </template>
  </el-dialog>
</template>

<script setup>
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import api, { buildQuery } from '../api'
import { uploadMediaFile } from '../media-upload'
import { mediaUrl } from '../utils'
import EmptyState from './EmptyState.vue'

defineProps({
  modelValue: { type: [Number, String], default: null },
  modelUrl: { type: String, default: '' },
  title: { type: String, default: '从媒体库选择' }
})
const emit = defineEmits(['update:modelValue', 'update:modelUrl', 'selected'])

const visible = ref(false)
const loading = ref(false)
const uploading = ref(false)
const items = ref([])
const total = ref(0)
const page = ref(1)
const size = 18
const query = ref('')
const fileInput = ref(null)

async function load() {
  loading.value = true
  try {
    const data = await api.get(
      `/media${buildQuery({ q: query.value.trim(), kind: 'image', page: page.value, size })}`
    )
    items.value = (data && data.items) || []
    total.value = (data && data.total) || 0
  } catch {
    items.value = []
  } finally {
    loading.value = false
  }
}

function open() {
  visible.value = true
  page.value = 1
  query.value = ''
  load()
}

function reload() {
  page.value = 1
  load()
}

function onPage(p) {
  page.value = p
  load()
}

function choose(item) {
  emit('update:modelValue', item.id)
  emit('update:modelUrl', mediaUrl(item.url))
  emit('selected', item)
  visible.value = false
  ElMessage.success(`已选择「${item.name}」`)
}

function pickFile() {
  if (fileInput.value) fileInput.value.click()
}

async function onFileChange(e) {
  const file = e.target.files && e.target.files[0]
  e.target.value = ''
  if (!file) return
  if (file.size > 20 * 1024 * 1024) {
    ElMessage.error('单张图片不能超过 20MB')
    return
  }
  uploading.value = true
  try {
    const created = await uploadMediaFile(file)
    ElMessage.success('上传成功')
    await load()
    if (created && created.id) choose(created)
  } catch (err) {
    ElMessage.error((err && err.message) || '上传失败')
  } finally {
    uploading.value = false
  }
}

defineExpose({ open, load })
</script>
