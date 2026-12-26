<template>
  <div class="hub-page">
    <div class="hub-head">
      <div>
        <h1>{{ t('hub.community.title') }}</h1>
        <p>{{ t('hub.community.subtitle') }}</p>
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
import { computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { can } from '../session'
import { useI18n } from '../i18n'
import ForbiddenPanel from '../components/ForbiddenPanel.vue'
import CommunityView from './CommunityView.vue'
import CommentsView from './CommentsView.vue'
import ReviewView from './ReviewView.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const allTabs = [
  { key: 'members', label: 'hub.tab.members', icon: 'User', component: CommunityView },
  { key: 'comments', label: 'hub.tab.comments', icon: 'ChatDotRound', component: CommentsView, perm: 'comment:moderate' },
  { key: 'review', label: 'hub.tab.review', icon: 'Stamp', component: ReviewView, perm: 'content:approve' }
]

const tabs = computed(() => allTabs.filter((tab) => !tab.perm || can(tab.perm)))

const section = computed(() => {
  const s = String(route.query.section || '')
  if ((s === 'comments' && can('comment:moderate')) || (s === 'review' && can('content:approve'))) return s
  return 'members'
})

const currentTab = computed(() => allTabs.find((tab) => tab.key === section.value) || tabs.value[0] || allTabs[0])
const permitted = computed(() => !currentTab.value?.perm || can(currentTab.value.perm))

function setTab(tab) {
  router.push({ path: '/community', query: { section: tab.key } })
}
</script>
