<template>
  <div class="hub-page">
    <div class="hub-head">
      <div>
        <h1>{{ t('hub.system.title') }}</h1>
        <p>{{ t('hub.system.subtitle') }}</p>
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
import SettingsView from './SettingsView.vue'
import UsersView from './UsersView.vue'
import RolesView from './RolesView.vue'
import PasskeyView from './PasskeyView.vue'
import OpsView from './OpsView.vue'
import EmailTemplatesView from './EmailTemplatesView.vue'
import SecurityView from './SecurityView.vue'
import ApiDocsView from './ApiDocsView.vue'
import AutomationToolsView from './AutomationToolsView.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const allTabs = [
  { key: 'settings', label: 'hub.tab.settings', icon: 'Setting', component: SettingsView, perm: 'settings:write' },
  { key: 'users', label: 'hub.tab.users', icon: 'User', component: UsersView, perm: 'user:manage' },
  { key: 'tools', label: 'hub.tab.tools', icon: 'MagicStick', component: AutomationToolsView },
  { key: 'roles', label: 'hub.tab.roles', icon: 'Key', component: RolesView, perm: 'user:manage' },
  { key: 'passkeys', label: 'hub.tab.passkeys', icon: 'Lock', component: PasskeyView },
  { key: 'ops', label: 'hub.tab.ops', icon: 'Monitor', component: OpsView, perm: 'audit:read' },
  { key: 'email', label: 'hub.tab.email', icon: 'Message', component: EmailTemplatesView, perm: 'settings:write' },
  { key: 'security', label: 'hub.tab.security', icon: 'Lock', component: SecurityView },
  { key: 'api', label: 'hub.tab.api', icon: 'Document', component: ApiDocsView, perm: 'settings:write' }
]

const tabs = computed(() => allTabs.filter((tab) => !tab.perm || can(tab.perm)))

const section = computed(() => {
  const s = String(route.query.section || '')
  const found = allTabs.find((tab) => tab.key === s)
  if (found && (!found.perm || can(found.perm))) return found.key
  return tabs.value[0]?.key || 'settings'
})

const currentTab = computed(() => allTabs.find((tab) => tab.key === section.value) || tabs.value[0] || allTabs[0])
const permitted = computed(() => !currentTab.value?.perm || can(currentTab.value.perm))

function setTab(tab) {
  router.push({ path: '/system', query: { section: tab.key } })
}
</script>
