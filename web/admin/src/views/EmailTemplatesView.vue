<template>
  <div>
    <PageHeader title="邮件模板" description="自定义评论与审核邮件的内容，支持变量与实时预览。" />

    <div class="kp-card mail-card" v-loading="loading">
      <div class="mail-tabs">
        <button
          v-for="k in kinds"
          :key="k.key"
          type="button"
          class="mail-tab"
          :class="{ active: kind === k.key }"
          @click="kind = k.key"
        >
          {{ k.label }}
        </button>
      </div>

      <el-form label-position="top" class="mail-form">
        <el-form-item label="邮件主题">
          <el-input v-model="current.subject" placeholder="支持变量：site、title、author、body、link、note" />
        </el-form-item>
        <el-form-item label="HTML 正文">
          <el-input v-model="current.html" type="textarea" :rows="12" placeholder="支持 HTML 与变量：site、title、author、body、link、note，用双花括号包裹即可" />
        </el-form-item>
        <div class="mail-vars">
          可用变量：
          <code v-for="v in vars" :key="v" class="var-chip" v-text="'{' + '{' + v + '}' + '}'"></code>
        </div>
      </el-form>

      <div class="mail-preview-head">实时预览</div>
      <div class="mail-preview">
        <div class="pv-subject">{{ previewSubject }}</div>
        <iframe :srcdoc="previewHtml" sandbox="" title="邮件预览" />
      </div>

      <div class="mail-actions">
        <el-button @click="resetCurrent">恢复默认</el-button>
        <el-button @click="load" :disabled="saving">重新加载</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存模板</el-button>
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import api from '../api'

const kinds = [
  { key: 'comment', label: '新评论通知' },
  { key: 'review', label: '投稿待审核' },
  { key: 'rejected', label: '投稿被驳回' },
  { key: 'reply', label: '评论回复通知' },
  { key: 'approved', label: '评论通过通知' },
  { key: 'magic', label: '读者登录链接' },
  { key: 'verify', label: '邮箱验证' },
  { key: 'newsletter', label: '订阅确认' },
  { key: 'form', label: '表单结果通知' },
  { key: 'password', label: '重置密码' }
]
const vars = ['site', 'title', 'author', 'body', 'link', 'note']
const sample = {
  site: 'Kernpad',
  title: '示例文章标题',
  author: '测试读者',
  body: '这是一条示例评论内容。',
  link: 'https://example.com/posts/demo',
  note: '请补充来源与引用'
}

const loading = ref(true)
const saving = ref(false)
const kind = ref('comment')
const templates = reactive({})
const defaults = ref({})

const current = computed({
  get: () => templates[kind.value] || { subject: '', html: '' },
  set: () => {}
})

function applyDefaults() {
  for (const k of kinds) {
    templates[k.key] = {
      subject: defaults.value[k.key + '.subject'] || '',
      html: defaults.value[k.key + '.html'] || ''
    }
  }
}

function render(text) {
  return String(text || '').replace(/\{\{(\w+)\}\}/g, (_, name) => (sample[name] !== undefined ? sample[name] : ''))
}
const previewSubject = computed(() => render(current.value.subject))
const previewHtml = computed(() => render(current.value.html))

async function load() {
  loading.value = true
  try {
    const data = await api.get('/mail/templates')
    defaults.value = data.defaults || {}
    applyDefaults()
    const saved = data.templates || {}
    for (const k of kinds) {
      const subject = saved[k.key + '.subject']
      const html = saved[k.key + '.html']
      if (subject !== undefined || html !== undefined) {
        templates[k.key] = { subject: subject ?? '', html: html ?? '' }
      }
    }
  } catch (e) {
    ElMessage.error((e && e.message) || '加载邮件模板失败')
  } finally {
    loading.value = false
  }
}

function resetCurrent() {
  templates[kind.value] = {
    subject: defaults.value[kind.value + '.subject'] || '',
    html: defaults.value[kind.value + '.html'] || ''
  }
}

async function save() {
  saving.value = true
  try {
    const payload = {}
    for (const k of kinds) {
      const t = templates[k.key] || { subject: '', html: '' }
      payload[k.key + '.subject'] = t.subject
      payload[k.key + '.html'] = t.html
    }
    await api.put('/mail/templates', { templates: payload })
    ElMessage.success('邮件模板已保存')
  } catch (e) {
    ElMessage.error((e && e.message) || '保存失败')
  } finally {
    saving.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.mail-card { padding: 16px; }
.mail-tabs { display: flex; flex-wrap: wrap; gap: 8px; margin-bottom: 14px; }
.mail-tab { border: 1px solid var(--kp-line-soft, #e5e7eb); background: transparent; color: inherit; padding: 6px 12px; border-radius: 8px; cursor: pointer; font-size: 13px; }
.mail-tab.active { background: var(--el-color-primary, #4f46e5); border-color: var(--el-color-primary, #4f46e5); color: #fff; }
.mail-vars { font-size: 12px; color: var(--kp-muted); margin: -6px 0 12px; display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
.var-chip { background: var(--el-fill-color-light, #f3f4f6); padding: 1px 6px; border-radius: 5px; }
.mail-preview-head { font-weight: 600; margin: 12px 0 6px; }
.mail-preview { border: 1px solid var(--kp-line-soft, #e5e7eb); border-radius: 10px; overflow: hidden; background: #fff; }
.pv-subject { padding: 8px 12px; font-size: 13px; color: #111; background: #f8fafc; border-bottom: 1px solid #eef0f7; }
.mail-preview iframe { width: 100%; height: 260px; border: 0; background: #fff; }
.mail-actions { display: flex; justify-content: flex-end; gap: 8px; margin-top: 14px; }
</style>
