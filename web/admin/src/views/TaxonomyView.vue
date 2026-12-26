<template>
  <div>
    <PageHeader :title="t('page.taxonomy.title')" :description="t('page.taxonomy.subtitle')">
      <el-button v-if="can('taxonomy:manage')" type="primary" @click="openCreate">
        <el-icon><Plus /></el-icon>
        {{ t('taxonomy.newKind', { kind: kindLabel }) }}
      </el-button>
    </PageHeader>

    <el-tabs v-model="activeKind" class="tax-tabs" @tab-change="onTabChange">
      <el-tab-pane :label="t('taxonomy.kind.category')" name="category" />
      <el-tab-pane :label="t('taxonomy.kind.tag')" name="tag" />
      <el-tab-pane :label="t('taxonomy.kind.series')" name="series" />
    </el-tabs>

    <div class="toolbar">
      <el-input v-model="keyword" :placeholder="t('taxonomy.searchPlaceholder')" clearable style="width: 260px">
        <template #prefix><el-icon><Search /></el-icon></template>
      </el-input>
      <span class="grow"></span>
      <span class="muted text-xs">{{ t('taxonomy.count', { count: items.length, kind: kindLabel }) }}</span>
    </div>

    <div class="kp-card table-card">
      <el-table v-loading="loading" :data="filtered" row-key="id" style="width: 100%">
        <el-table-column :label="t('taxonomy.col.name', { kind: kindLabel })" min-width="220">
          <template #default="{ row }">
            <div class="tax-name">
              <span class="tax-dot" :class="`is-${activeKind}`"></span>
              <span class="tn-text">{{ row.name }}</span>
              <el-tag v-if="row.parent_id" size="small" effect="plain" type="info">
                子级
              </el-tag>
            </div>
            <div v-if="row.parent_id" class="tax-parent">
              上级：{{ parentName(row.parent_id) }}
            </div>
          </template>
        </el-table-column>
        <el-table-column label="Slug" width="200">
          <template #default="{ row }">
            <code class="tax-slug">{{ row.slug }}</code>
          </template>
        </el-table-column>
        <el-table-column label="描述" min-width="220">
          <template #default="{ row }">
            <span v-if="row.description" class="text-sm muted">{{ row.description }}</span>
            <span v-else class="faint">—</span>
          </template>
        </el-table-column>
        <el-table-column label="文章数" width="96" align="center">
          <template #default="{ row }">
            <button
              v-if="row.count"
              type="button"
              class="count-link"
              :title="t('taxonomy.viewPosts', { kind: kindLabel })"
              @click.stop="viewContent(row)"
            >
              {{ row.count }}
            </button>
            <span v-else class="faint">0</span>
          </template>
        </el-table-column>
        <el-table-column label="排序" width="80" align="center">
          <template #default="{ row }">
            <span class="muted text-xs">{{ row.sort_order || 0 }}</span>
          </template>
        </el-table-column>
        <el-table-column v-if="can('taxonomy:manage')" label="操作" width="150" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button link type="primary" @click="openEdit(row)">{{ t('common.edit') }}</el-button>
              <el-button link type="danger" @click="remove(row)">{{ t('common.delete') }}</el-button>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <EmptyState
            v-if="!loading"
            :title="keyword ? t('taxonomy.empty.searchTitle') : t('taxonomy.empty.title', { kind: kindLabel })"
            :description="
              keyword
                ? t('taxonomy.empty.searchDesc')
                : t('taxonomy.empty.desc', { kind: kindLabel })
            "
            :action-text="keyword || !can('taxonomy:manage') ? '' : t('taxonomy.newKind', { kind: kindLabel })"
            @action="openCreate"
          />
        </template>
      </el-table>
    </div>

    <el-dialog
      v-model="dialogVisible"
      :title="editId ? t('taxonomy.editKind', { kind: kindLabel }) : t('taxonomy.newKind', { kind: kindLabel })"
      width="min(540px, 92vw)"
      @closed="resetForm"
    >
      <el-form label-position="top">
        <el-form-item :label="t('taxonomy.col.name', { kind: kindLabel })" required>
          <el-input v-model="form.name" maxlength="60" placeholder="例如：技术随笔" @input="onNameInput" />
        </el-form-item>
        <el-form-item label="Slug">
          <el-input v-model="form.slug" placeholder="tech-notes" @input="slugTouched = true" />
          <div class="kp-form-hint">用于 URL，只能包含小写字母、数字与连字符。留空会自动生成。</div>
        </el-form-item>
        <el-form-item v-if="activeKind === 'category'" label="上级分类">
          <el-select v-model="form.parent_id" clearable placeholder="无（顶级分类）" style="width: 100%">
            <el-option
              v-for="cat in parentOptions"
              :key="cat.id"
              :label="cat.name"
              :value="cat.id"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="描述">
          <el-input
            v-model="form.description"
            type="textarea"
            :rows="3"
            maxlength="200"
            show-word-limit
            placeholder="这个分类主要收录什么内容？"
          />
        </el-form-item>
        <el-form-item label="排序">
          <el-input-number v-model="form.sort_order" :min="0" :max="9999" style="width: 160px" />
          <span class="kp-form-hint" style="display: inline-block; margin-left: 10px">
            数字越小越靠前
          </span>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="saving" @click="save">
          {{ editId ? '保存修改' : '创建' }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()
const router = useRouter()

import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import api, { buildQuery } from '../api'
import { can } from '../session'
import { isSlugValid, slugify } from '../utils'

const KINDS = {
  category: '分类',
  tag: '标签',
  series: '系列'
}

const activeKind = ref('category')
const items = ref([])
const loading = ref(false)
const keyword = ref('')
const dialogVisible = ref(false)
const saving = ref(false)
const editId = ref('')
const slugTouched = ref(false)
const form = reactive({
  name: '',
  slug: '',
  description: '',
  parent_id: '',
  sort_order: 0
})

const KIND_KEYS = { category: 'taxonomy.kind.category', tag: 'taxonomy.kind.tag', series: 'taxonomy.kind.series' }
const kindLabel = computed(() => t(KIND_KEYS[activeKind.value] || 'taxonomy.kind.category'))
const parentOptions = computed(() =>
  items.value.filter((item) => !editId.value || item.id !== editId.value)
)
const filtered = computed(() => {
  const k = keyword.value.trim().toLowerCase()
  if (!k) return items.value
  return items.value.filter(
    (item) =>
      (item.name || '').toLowerCase().includes(k) || (item.slug || '').toLowerCase().includes(k)
  )
})

function parentName(id) {
  const found = items.value.find((item) => item.id === id)
  return found ? found.name : `#${id}`
}

async function load() {
  loading.value = true
  try {
    const data = await api.get(`/taxonomy${buildQuery({ kind: activeKind.value })}`)
    items.value = (data && data.items) || []
    window.dispatchEvent(new CustomEvent('kp:content-changed'))
  } catch {
    items.value = []
  } finally {
    loading.value = false
  }
}

function viewContent(row) {
  router.push({
    path: '/content',
    query: {
      section: 'posts',
      taxonomy: row.id,
      taxonomy_name: row.name,
      taxonomy_kind: activeKind.value
    }
  })
}

function onTabChange() {
  keyword.value = ''
  load()
}

function resetForm() {
  form.name = ''
  form.slug = ''
  form.description = ''
  form.parent_id = ''
  form.sort_order = 0
  editId.value = ''
  slugTouched.value = false
}

function openCreate() {
  resetForm()
  dialogVisible.value = true
}

function openEdit(row) {
  resetForm()
  editId.value = row.id
  form.name = row.name || ''
  form.slug = row.slug || ''
  form.description = row.description || ''
  form.parent_id = row.parent_id || ''
  form.sort_order = row.sort_order || 0
  slugTouched.value = true
  dialogVisible.value = true
}

function onNameInput() {
  if (!slugTouched.value && !form.slug) form.slug = slugify(form.name)
}

function validate() {
  if (!form.name.trim()) {
    ElMessage.warning(`请填写${kindLabel.value}名称`)
    return false
  }
  if (form.slug && !isSlugValid(form.slug.trim())) {
    ElMessage.warning('slug 只能包含小写字母、数字与连字符')
    return false
  }
  return true
}

async function save() {
  if (!validate()) return
  const slug = form.slug.trim() || slugify(form.name) || `item-${Date.now().toString(36)}`
  const payload = {
    kind: activeKind.value,
    name: form.name.trim(),
    slug,
    description: form.description,
    sort_order: Number(form.sort_order) || 0
  }
  if (activeKind.value === 'category') payload.parent_id = Number(form.parent_id) || 0

  saving.value = true
  try {
    if (editId.value) {
      await api.put(`/taxonomy/${editId.value}`, payload)
      ElMessage.success('已保存')
    } else {
      await api.post('/taxonomy', payload)
      ElMessage.success(`${kindLabel.value}已创建`)
    }
    dialogVisible.value = false
    load()
  } catch {
    /* api 已提示 */
  } finally {
    saving.value = false
  }
}

async function remove(row) {
  try {
    await ElMessageBox.confirm(
      `删除${kindLabel.value}「${row.name}」？相关内容不会被删除，但会失去这个${kindLabel.value}的关联。`,
      `删除${kindLabel.value}`,
      { confirmButtonText: '删除', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  try {
    await api.del(`/taxonomy/${row.id}`)
    ElMessage.success('已删除')
    load()
  } catch {
    /* api 已提示 */
  }
}

onMounted(load)
</script>

<style scoped>
.tax-tabs {
  margin-bottom: 6px;
}

.tax-name {
  display: flex;
  align-items: center;
  gap: 8px;
}

.tax-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #4f46e5;
  flex: none;
}

.tax-dot.is-tag {
  background: #a855f7;
}

.tax-dot.is-series {
  background: #0ea5e9;
}

.tn-text {
  font-weight: 600;
  font-size: 13px;
  color: var(--kp-ink, #1f2340);
}

.tax-parent {
  font-size: 11px;
  color: var(--kp-muted, #6b7280);
  margin-top: 3px;
  padding-left: 16px;
}

.tax-slug {
  font-family: var(--kp-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 11.5px;
  color: #6b7280;
  background: #f6f7fb;
  border-radius: 6px;
  padding: 2px 6px;
}

.count-link {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-width: 24px;
  height: 22px;
  padding: 0 7px;
  border-radius: 999px;
  background: #eef2ff;
  color: #4338ca;
  font-size: 11.5px;
  font-weight: 700;
  line-height: 1;
  border: 0;
  cursor: pointer;
}

.count-link:hover {
  background: #e0e7ff;
}
</style>
