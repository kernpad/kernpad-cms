<template>
  <div class="hub-page">
    <div class="hub-head">
      <div>
        <h1>{{ t('hub.ecosystem.title') }}</h1>
        <p>{{ t('hub.ecosystem.subtitle') }}</p>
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
import AppearanceView from './AppearanceView.vue'
import PluginsView from './PluginsView.vue'
import PluginMarketView from './PluginMarketView.vue'
import MarketCenterView from './MarketCenterView.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const allTabs = [
  { key: 'themes', label: 'hub.tab.themes', icon: 'Brush', component: AppearanceView, perm: 'theme:manage' },
  { key: 'plugins', label: 'hub.tab.plugins', icon: 'Grid', component: PluginsView, perm: 'plugin:manage' },
  { key: 'market', label: 'hub.tab.market', icon: 'Shop', component: PluginMarketView, perm: 'plugin:install' },
  { key: 'center', label: 'hub.tab.center', icon: 'Goods', component: MarketCenterView, perm: 'settings:write' }
]

const tabs = computed(() => allTabs.filter((tab) => !tab.perm || can(tab.perm)))

const section = computed(() => {
  const s = String(route.query.section || '')
  const found = allTabs.find((tab) => tab.key === s)
  if (found && (!found.perm || can(found.perm))) return found.key
  return tabs.value[0]?.key || 'themes'
})

const currentTab = computed(() => allTabs.find((tab) => tab.key === section.value) || tabs.value[0] || allTabs[0])
const permitted = computed(() => !currentTab.value?.perm || can(currentTab.value.perm))

function setTab(tab) {
  router.push({ path: '/ecosystem', query: { section: tab.key } })
}
</script>
