<template>
  <div class="hub-page">
    <div class="hub-head">
      <div>
        <h1>{{ t('hub.workbench.title') }}</h1>
        <p>{{ t('hub.workbench.subtitle') }}</p>
      </div>
      <div class="hub-head-actions">
        <el-button @click="inboxOpen = true">
          <el-icon><Bell /></el-icon>
          {{ t('hub.inbox.title') }}
          <span v-if="pendingCount" class="hub-count">{{ pendingCount }}</span>
        </el-button>
        <el-button type="primary" @click="router.push('/content/new?type=post')">
          <el-icon><EditPen /></el-icon>
          {{ t('topbar.write') }}
        </el-button>
      </div>
    </div>

    <div class="hub-tabs">
      <button
        v-for="tab in tabs"
        :key="tab.key"
        type="button"
        class="hub-tab"
        :class="{ active: section === tab.key }"
        @click="setSection(tab.key)"
      >
        <el-icon><component :is="tab.icon" /></el-icon>
        {{ t(tab.label) }}
      </button>
    </div>

    <div v-if="!permitted" class="hub-embed workbench-embed">
      <ForbiddenPanel :perm="currentTab?.perm || ''" />
    </div>
    <div v-else class="hub-embed workbench-embed">
      <component :is="currentTab.component" />
    </div>

    <InboxDrawer v-model="inboxOpen" @changed="loadPending" />
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import api from '../api'
import { can } from '../session'
import { useI18n } from '../i18n'
import ForbiddenPanel from '../components/ForbiddenPanel.vue'
import InboxDrawer from '../components/InboxDrawer.vue'
import DashboardView from './DashboardView.vue'
import AnalyticsView from './AnalyticsView.vue'
import SearchStatsView from './SearchStatsView.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const inboxOpen = ref(false)
const pendingCount = ref(0)

const allTabs = [
  { key: 'overview', label: 'hub.tab.overview', icon: 'Odometer', component: DashboardView },
  { key: 'analytics', label: 'hub.tab.analytics', icon: 'DataLine', component: AnalyticsView, perm: 'stats:read' },
  { key: 'search', label: 'hub.tab.search', icon: 'Search', component: SearchStatsView, perm: 'stats:read' }
]

const tabs = computed(() => allTabs.filter((tab) => !tab.perm || can(tab.perm)))

const section = computed(() => {
  const s = String(route.query.section || '')
  return allTabs.some((tab) => tab.key === s) ? s : 'overview'
})

const currentTab = computed(() => tabs.value.find((tab) => tab.key === section.value) || tabs.value[0] || allTabs[0])
const permitted = computed(() => !currentTab.value?.perm || can(currentTab.value.perm))

function setSection(key) {
  router.push({ path: '/', query: key === 'overview' ? {} : { section: key } })
}

async function loadPending() {
  try {
    const [dash, review] = await Promise.allSettled([
      api.get('/dashboard', { silent: true }),
      can('content:approve') ? api.get('/content/review?limit=1', { silent: true }) : Promise.resolve(null)
    ])
    const c = (dash.status === 'fulfilled' && dash.value && dash.value.counts) || {}
    const reviewTotal = review.status === 'fulfilled' && review.value ? Number(review.value.total || 0) : 0
    pendingCount.value = Number(c.comments_pending || 0) + reviewTotal
  } catch {
    pendingCount.value = 0
  }
}

onMounted(loadPending)
</script>
