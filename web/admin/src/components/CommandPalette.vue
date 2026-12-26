<template>
  <el-dialog
    v-model="visible"
    width="620px"
    top="10vh"
    class="cmd-dialog"
    :show-close="false"
    append-to-body
    @opened="focusInput"
    @closed="onClosed"
  >
    <div class="cmd-wrap">
      <div class="cmd-input">
        <el-icon><Search /></el-icon>
        <input
          ref="inputRef"
          v-model="query"
          type="text"
          :placeholder="t('command.placeholder')"
          autocomplete="off"
          @keydown.down.prevent="move(1)"
          @keydown.up.prevent="move(-1)"
          @keydown.enter.prevent="runActive"
          @keydown.esc.prevent="visible = false"
        />
        <kbd class="kp-kbd">ESC</kbd>
      </div>

      <div class="cmd-list" role="listbox">
        <template v-for="group in groups" :key="group.label">
          <div v-if="group.items.length" class="cmd-group-label">{{ t(group.label) }}</div>
          <div
            v-for="item in group.items"
            :key="item.key"
            class="cmd-item"
            :class="{ active: item.index === active }"
            role="option"
            :aria-selected="item.index === active"
            @mouseenter="active = item.index"
            @click="run(item)"
          >
            <el-icon><component :is="item.icon" /></el-icon>
            <span>{{ t(item.label) }}</span>
            <span v-if="item.hint" class="shortcut"><kbd class="kp-kbd">{{ t(item.hint) }}</kbd></span>
          </div>
        </template>
        <div v-if="!flat.length" class="cmd-empty">{{ t('command.empty') }}</div>
      </div>

      <div class="cmd-foot">
        <span><kbd class="kp-kbd">↑</kbd><kbd class="kp-kbd">↓</kbd> {{ t('command.select') }}</span>
        <span><kbd class="kp-kbd">↵</kbd> {{ t('command.open') }}</span>
        <span><kbd class="kp-kbd">Esc</kbd> {{ t('command.close') }}</span>
      </div>
    </div>
  </el-dialog>
</template>

<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { can } from '../session'
import { useI18n } from '../i18n'

const { t } = useI18n()

const props = defineProps({
  modelValue: { type: Boolean, default: false }
})
const emit = defineEmits(['update:modelValue'])
const router = useRouter()

const visible = computed({
  get: () => props.modelValue,
  set: (v) => emit('update:modelValue', v)
})

const inputRef = ref(null)
const query = ref('')
const active = ref(0)

const items = [
  { label: 'nav.dashboard', to: '/', icon: 'Odometer', group: 'command.group.page', hint: 'command.hint.overview', keywords: 'home dashboard 概览 首页 overview' },
  { label: 'nav.content', to: '/content', icon: 'Document', group: 'command.group.page', hint: 'command.hint.content', keywords: '文章 页面 content posts pages' },
  { label: 'nav.media', to: '/media', icon: 'Picture', group: 'command.group.page', perm: 'media:manage', keywords: '图片 上传 media images' },
  { label: 'nav.taxonomy', to: '/taxonomy', icon: 'CollectionTag', group: 'command.group.page', perm: 'taxonomy:manage', keywords: '分类 标签 系列 taxonomy categories tags' },
  { label: 'nav.comments', to: '/comments', icon: 'ChatDotRound', group: 'command.group.page', perm: 'comment:moderate', keywords: '评论 comment moderation' },
  { label: 'nav.appearance', to: '/appearance', icon: 'Brush', group: 'command.group.page', perm: 'theme:manage', keywords: '主题 菜单 appearance theme menus' },
  { label: 'nav.users', to: '/users', icon: 'User', group: 'command.group.page', perm: 'user:manage', keywords: '账号 用户 users accounts' },
  { label: 'nav.plugins', to: '/plugins', icon: 'Grid', group: 'command.group.page', perm: 'plugin:manage', keywords: 'plugin 插件' },
  { label: 'nav.pluginMarket', to: '/plugins/market', icon: 'Shop', group: 'command.group.page', perm: 'plugin:install', keywords: 'market 市场 插件' },
  { label: 'nav.settings', to: '/settings', icon: 'Setting', group: 'command.group.page', perm: 'settings:write', keywords: 'settings 配置 设置' },
  { label: 'nav.ops', to: '/ops', icon: 'Monitor', group: 'command.group.page', perm: 'audit:read', keywords: '备份 日志 审计 ops backup logs audit' },
  { label: 'nav.profile', to: '/profile', icon: 'UserFilled', group: 'command.group.page', keywords: '资料 密码 profile 头像 avatar password' },
  { label: 'command.item.newPost', to: '/content/new?type=post', icon: 'EditPen', group: 'command.group.action', hint: 'command.hint.new', keywords: '新建 写 post new write' },
  { label: 'command.item.newPage', to: '/content/new?type=page', icon: 'Files', group: 'command.group.action', hint: 'command.hint.new', keywords: '新建 page new 页面' },
  { label: 'command.item.uploadMedia', to: '/media?upload=1', icon: 'Upload', group: 'command.group.action', perm: 'media:manage', hint: 'command.hint.media', keywords: '上传 图片 upload media' }
]

const filtered = computed(() => {
  const q = query.value.trim().toLowerCase()
  return items.filter((it) => {
    if (it.perm && !can(it.perm)) return false
    if (!q) return true
    return `${t(it.label)} ${it.keywords || ''}`.toLowerCase().includes(q)
  })
})

const flat = computed(() => filtered.value.map((item, index) => ({ ...item, index })))

const groups = computed(() => {
  const map = {}
  flat.value.forEach((item) => {
    if (!map[item.group]) map[item.group] = []
    map[item.group].push(item)
  })
  return Object.keys(map).map((label) => ({ label, items: map[label] }))
})

watch(query, () => {
  active.value = 0
})

watch(visible, (v) => {
  if (v) {
    query.value = ''
    active.value = 0
  }
})

function focusInput() {
  nextTick(() => {
    if (inputRef.value) inputRef.value.focus()
  })
}

function move(delta) {
  if (!flat.value.length) return
  active.value = (active.value + delta + flat.value.length) % flat.value.length
  nextTick(() => {
    const el = document.querySelector('.cmd-item.active')
    if (el && el.scrollIntoView) el.scrollIntoView({ block: 'nearest' })
  })
}

function runActive() {
  const item = flat.value[active.value]
  if (item) run(item)
}

function run(item) {
  visible.value = false
  if (item && item.to) router.push(item.to)
}

function onClosed() {
  query.value = ''
  active.value = 0
}
</script>
