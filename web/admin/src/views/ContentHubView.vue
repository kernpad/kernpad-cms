<template>
  <div class="hub-page">
    <div class="hub-head">
      <div>
        <h1>{{ t('hub.content.title') }}</h1>
        <p>{{ t('hub.content.subtitle') }}</p>
      </div>
    </div>

    <div class="hub-tabs">
      <button
        v-for="tab in tabs"
        :key="tab.key"
        type="button"
        class="hub-tab"
        :class="{ active: section === tab.key }"
        @click="setTab(tab)"
      >
        <el-icon><component :is="tab.icon" /></el-icon>
        {{ t(tab.label) }}
        <span v-if="tabCount(tab) !== ''" class="hub-tab-count">{{ tabCount(tab) }}</span>
      </button>
    </div>

    <div v-if="!permitted" class="hub-embed">
      <ForbiddenPanel :perm="currentTab?.perm || ''" />
    </div>
    <div v-else class="hub-embed">
      <component :is="currentTab.component" />
    </div>
  </div>
</template>

<script setup>
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import api from '../api'
import { can } from '../session'
import { useI18n } from '../i18n'
import ForbiddenPanel from '../components/ForbiddenPanel.vue'
import ContentListView from './ContentListView.vue'
import MediaView from './MediaView.vue'
import TaxonomyView from './TaxonomyView.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const allTabs = [
  { key: 'posts', label: 'hub.tab.posts', icon: 'Document', component: ContentListView, query: { type: 'post' } },
  { key: 'pages', label: 'hub.tab.pages', icon: 'Files', component: ContentListView, query: { type: 'page' } },
  { key: 'media', label: 'hub.tab.media', icon: 'Picture', component: MediaView, query: {}, perm: 'media:manage' },
  { key: 'taxonomy', label: 'hub.tab.taxonomy', icon: 'CollectionTag', component: TaxonomyView, query: {}, perm: 'taxonomy:manage' },
  { key: 'trash', label: 'hub.tab.trash', icon: 'Delete', component: ContentListView, query: { trash: '1' } }
]

const tabs = computed(() => allTabs.filter((tab) => !tab.perm || can(tab.perm)))

const section = computed(() => {
  const s = String(route.query.section || '')
  if (s === 'media' && can('media:manage')) return 'media'
  if (s === 'taxonomy' && can('taxonomy:manage')) return 'taxonomy'
  if (s === 'trash' || route.query.trash === '1') return 'trash'
  if (s === 'pages' || route.query.type === 'page') return 'pages'
  if (s === 'posts' || s === '') return 'posts'
  return allTabs.some((tab) => tab.key === s) ? s : 'posts'
})

const currentTab = computed(() => allTabs.find((tab) => tab.key === section.value) || tabs.value[0] || allTabs[0])
const permitted = computed(() => !currentTab.value?.perm || can(currentTab.value.perm))

const counts = ref({})
const countsReady = ref(false)
let countTimer = 0

async function loadCounts() {
  try {
    counts.value = (await api.get('/content/summary', { silent: true })) || {}
  } catch {
    /* 计数失败不影响内容管理 */
  }
}

function scheduleCounts() {
  window.clearTimeout(countTimer)
  countTimer = window.setTimeout(loadCounts, 120)
}

function tabCount(tab) {
  if (!countsReady.value) return ''
  const source = counts.value || {}
  const key = {
    posts: 'posts',
    pages: 'pages',
    media: 'media',
    taxonomy: 'taxonomy',
    trash: 'trash'
  }[tab.key]
  if (key === undefined) return ''
  return Number(source[key]) || 0
}

function setTab(tab) {
  router.push({ path: '/content', query: { section: tab.key, ...tab.query } })
}

onMounted(() => {
  loadCounts().finally(() => { countsReady.value = true })
  window.addEventListener('kp:content-changed', scheduleCounts)
})

onBeforeUnmount(() => {
  window.clearTimeout(countTimer)
  window.removeEventListener('kp:content-changed', scheduleCounts)
})
</script>
