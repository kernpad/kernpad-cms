<template>
  <div class="profile-page">
    <PageHeader :title="t('page.profile.title')" :description="t('page.profile.subtitle')">
      <el-button @click="openSite">
        <el-icon><TopRight /></el-icon>{{ t('topbar.site') }}
      </el-button>
    </PageHeader>

    <!-- 账号概览 -->
    <div class="kp-card profile-hero">
      <div class="hero-main">
        <div class="hero-avatar-wrap">
          <img v-if="avatarSrc" class="hero-avatar" :src="avatarSrc" :alt="t('profile.avatar')" />
          <div v-else class="hero-avatar hero-avatar-fallback">{{ initial }}</div>
          <span class="hero-status" :class="{ on: user?.status === 'active' }"></span>
        </div>
        <div class="hero-info">
          <div class="hero-name-row">
            <h2>{{ form.display_name || user?.username || '—' }}</h2>
            <span class="hero-role">{{ roleLabel(user?.role) }}</span>
            <span class="hero-state" :class="{ on: user?.status === 'active' }">
              <span class="hero-state-dot"></span>{{ user?.status === 'active' ? '正常' : '已停用' }}
            </span>
          </div>
          <div class="hero-username">
            @{{ user?.username || '—' }}
            <span class="hero-sep">·</span>
            {{ user?.email || '未设置邮箱' }}
          </div>
          <p class="hero-bio" :class="{ faint: !form.bio }">{{ form.bio || '还没有填写个人简介。' }}</p>
          <div class="hero-meta">
            <span><el-icon><Calendar /></el-icon>加入于 {{ formatDate(user?.created_at) || '—' }}</span>
            <span><el-icon><Clock /></el-icon>最近登录 {{ formatDate(user?.last_login_at) || '—' }}</span>
            <span><el-icon><Monitor /></el-icon>{{ sessions.length }} 台登录设备</span>
          </div>
        </div>
      </div>
      <div class="hero-actions">
        <el-button type="primary" @click="mediaPicker?.open()">
          <el-icon><Picture /></el-icon>{{ t('profile.changeAvatar') }}
        </el-button>
        <el-button v-if="form.avatar_media_id || avatarSrc" :loading="savingProfile" @click="removeAvatar">
          {{ t('profile.removeAvatar') }}
        </el-button>
      </div>
    </div>

    <!-- 页内 Tab -->
    <div class="profile-tabs-row">
      <div class="hub-tabs">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          class="hub-tab"
          :class="{ active: activeTab === tab.id }"
          @click="setTab(tab.id)"
        >
          <el-icon><component :is="tab.icon" /></el-icon>{{ tab.label }}
        </button>
      </div>
      <el-button
        v-if="activeTab === 'profile'"
        type="primary"
        :loading="savingProfile"
        @click="saveProfile"
      >
        {{ t('profile.saveProfile') }}
      </el-button>
    </div>

    <!-- 基本资料 -->
    <section v-show="activeTab === 'profile'" class="kp-card profile-panel">
      <div class="profile-form-grid">
        <div class="profile-form-main">
          <div class="panel-head">
            <div>
              <h3>{{ t('profile.formTitle') }}</h3>
              <p>{{ t('profile.formHint') }}</p>
            </div>
          </div>
          <el-form label-position="top" class="profile-form">
            <el-form-item :label="t('profile.displayName')" required>
              <el-input
                v-model="form.display_name"
                maxlength="60"
                :placeholder="t('profile.displayNamePlaceholder')"
              />
            </el-form-item>
            <el-form-item :label="t('profile.email')">
              <el-input
                v-model="form.email"
                type="email"
                autocomplete="email"
                :placeholder="t('profile.emailPlaceholder')"
              />
              <div class="field-hint">{{ t('profile.emailHint') }}</div>
            </el-form-item>
            <el-form-item :label="t('profile.bio')">
              <el-input
                v-model="form.bio"
                type="textarea"
                :rows="5"
                maxlength="300"
                show-word-limit
                :placeholder="t('profile.bioPlaceholder')"
              />
            </el-form-item>
          </el-form>
        </div>

        <aside class="profile-preview-box">
          <div class="preview-label">{{ t('profile.profileCardTitle') }}</div>
          <div class="author-card">
            <div class="author-avatar">
              <img v-if="avatarSrc" :src="avatarSrc" :alt="t('profile.avatar')" />
              <template v-else>{{ initial }}</template>
            </div>
            <div class="author-body">
              <strong>{{ form.display_name || user?.username }}</strong>
              <span>{{ roleLabel(user?.role) }} · @{{ user?.username }}</span>
              <p :class="{ faint: !form.bio }">{{ form.bio || t('profile.bioPlaceholder') }}</p>
            </div>
          </div>
          <p class="preview-hint">{{ t('profile.profileCardHint') }}</p>
        </aside>
      </div>
    </section>

    <!-- 账号安全 -->
    <section v-show="activeTab === 'security'" class="profile-security">
      <div class="profile-security-grid">
        <div class="kp-card profile-panel">
          <div class="panel-head">
            <div>
              <h3>{{ t('profile.passwordTitle') }}</h3>
              <p>{{ t('profile.passwordHint') }}</p>
            </div>
          </div>
          <el-form label-position="top" class="profile-form">
            <el-form-item :label="t('profile.currentPassword')" required>
              <el-input
                v-model="passwordForm.old_password"
                type="password"
                show-password
                autocomplete="current-password"
              />
            </el-form-item>
            <div class="form-two">
              <el-form-item :label="t('profile.newPassword')" required>
                <el-input
                  v-model="passwordForm.password"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  :placeholder="t('profile.newPasswordPlaceholder')"
                />
              </el-form-item>
              <el-form-item :label="t('profile.confirmPassword')" required>
                <el-input
                  v-model="passwordForm.confirm"
                  type="password"
                  show-password
                  autocomplete="new-password"
                />
              </el-form-item>
            </div>
            <div class="form-actions">
              <el-button type="primary" :loading="savingPassword" @click="savePassword">
                {{ t('profile.updatePassword') }}
              </el-button>
            </div>
          </el-form>
        </div>

        <div class="security-side">
          <div class="kp-card security-card">
            <div class="security-card-head">
              <span class="security-icon">
                <el-icon><Key /></el-icon>
              </span>
              <div>
                <h3>{{ t('profile.twofaTitle') }}</h3>
                <p>{{ t('profile.twofaHint') }}</p>
              </div>
              <span class="status-pill" :class="{ approved: twofa.enabled }">
                <span class="kp-dot"></span>{{ twofa.enabled ? t('profile.twofaOn') : t('profile.twofaOff') }}
              </span>
            </div>
            <div class="security-meta">
              <span v-if="twofa.enabled">{{ t('profile.twofaCodes', { count: twofa.recovery_codes }) }}</span>
              <span v-else>{{ t('profile.twofaHint') }}</span>
            </div>
            <div class="security-actions">
              <el-button
                v-if="!twofa.enabled"
                class="security-btn"
                type="primary"
                :loading="twofaBusy"
                @click="startTwofaSetup"
              >
                {{ t('profile.twofaEnable') }}
              </el-button>
              <template v-else>
                <el-button class="security-btn" :loading="twofaBusy" @click="openRegenerate">
                  {{ t('profile.twofaRegenerate') }}
                </el-button>
                <el-button class="security-btn" @click="openTwofaDisable">
                  {{ t('profile.twofaDisable') }}
                </el-button>
              </template>
            </div>
          </div>

          <div class="kp-card security-card">
            <div class="security-card-head">
              <span class="security-icon">
                <el-icon><Unlock /></el-icon>
              </span>
              <div>
                <h3>{{ t('profile.passkeyTitle') }}</h3>
                <p>{{ t('profile.passkeyHint') }}</p>
              </div>
              <span class="status-pill" :class="{ approved: passkeys.length > 0 }">
                <span class="kp-dot"></span>{{ passkeys.length ? t('profile.passkeyCount', { count: passkeys.length }) : t('profile.passkeyNone') }}
              </span>
            </div>
            <div v-if="passkeys.length" class="passkey-list">
              <div v-for="pk in passkeys" :key="pk.id" class="passkey-item">
                <div class="passkey-info">
                  <strong>{{ pk.name || 'Passkey' }}</strong>
                  <span>{{ t('profile.passkeyLastUsed', { date: pk.last_used_at ? formatDate(pk.last_used_at) : '—' }) }}</span>
                </div>
                <el-button link type="danger" @click="removePasskey(pk)">{{ t('common.delete') }}</el-button>
              </div>
            </div>
            <div v-else class="security-meta">
              <span>{{ t('profile.passkeyHint') }}</span>
            </div>
            <el-button class="security-btn" :loading="passkeyBusy" @click="addPasskey">
              <el-icon><Plus /></el-icon>{{ t('profile.passkeyAdd') }}
            </el-button>
          </div>
        </div>
      </div>
    </section>

    <!-- 登录设备 -->
    <section v-show="activeTab === 'devices'" class="kp-card profile-panel sessions-card">
      <div class="panel-head sessions-head">
        <div>
          <h3>{{ t('profile.devicesTitle') }}</h3>
          <p>{{ t('profile.devicesHint') }}</p>
        </div>
        <el-button
          :disabled="!otherSessions.length || revokingOthers"
          :loading="revokingOthers"
          @click="revokeOthers"
        >
          {{ t('profile.logoutOthers') }}
        </el-button>
      </div>
      <div v-if="sessionsLoading" class="session-hint">{{ t('profile.devicesBusy') }}</div>
      <div v-else-if="!sessions.length" class="session-hint">{{ t('profile.noDevices') }}</div>
      <ul v-else class="session-list">
        <li
          v-for="row in sessions"
          :key="row.id"
          class="kp-session-row"
          :class="{ 'is-current': row.current }"
        >
          <span class="session-icon">
            <el-icon><component :is="row.icon" /></el-icon>
          </span>
          <div class="session-main">
            <div class="session-line">
              <strong>{{ row.browser }}</strong>
              <span class="session-os">{{ row.os }}</span>
              <span v-if="row.current" class="session-tag">{{ t('profile.currentDevice') }}</span>
            </div>
            <div class="session-meta">
              <span class="mono">{{ row.ip || '未知 IP' }}</span>
              <span class="sep">·</span>
              <span>最近活跃 {{ relativeTime(row.lastSeenAt) }}</span>
              <span class="sep">·</span>
              <span>登录于 {{ formatDate(row.createdAt) }}</span>
            </div>
          </div>
          <el-button
            link
            type="danger"
            :disabled="row.current || revoking === row.id"
            :loading="revoking === row.id"
            @click="revokeOne(row)"
          >
            退出
          </el-button>
        </li>
      </ul>
    </section>

    <!-- 通知推送 -->
    <section v-show="activeTab === 'notify'" class="profile-notify">
      <div class="kp-card profile-panel">
        <div class="panel-head sessions-head">
          <div>
            <h3>{{ t('profile.notifyTitle') }}</h3>
            <p>{{ pushEnabled ? t('profile.notifyHint') : t('profile.notifyDisabled') }}</p>
          </div>
          <div class="push-actions">
            <el-button
              v-if="pushEnabled"
              type="primary"
              :loading="pushBusy"
              @click="subscribePush"
            >
              {{ t('profile.enablePush') }}
            </el-button>
            <el-button v-if="pushEnabled" :disabled="pushBusy || !pushSubs.length" @click="testPush">
              {{ t('profile.testPush') }}
            </el-button>
          </div>
        </div>

        <div class="push-summary">
          <span class="push-badge" :class="{ on: pushEnabled }">
            <span class="kp-dot"></span>{{ pushEnabled ? 'Web Push 已开启' : 'Web Push 未开启' }}
          </span>
          <span class="muted text-xs">{{ t('profile.pushSubscriptions', { count: pushSubs.length }) }}</span>
        </div>

        <div v-if="!pushSubs.length" class="session-hint">{{ t('profile.noPushSubscriptions') }}</div>
        <ul v-else class="push-list">
          <li v-for="sub in pushSubs" :key="sub.id" class="push-row">
            <span class="session-icon">
              <el-icon><Bell /></el-icon>
            </span>
            <div class="session-main">
              <div class="session-line">
                <strong>{{ describeDevice(sub.user_agent).browser }} · {{ describeDevice(sub.user_agent).os || '未知系统' }}</strong>
              </div>
              <div class="session-meta">
                <span class="push-endpoint">{{ sub.endpoint }}</span>
              </div>
              <div class="session-meta">
                <span>{{ t('profile.boundAt', { date: formatDate(sub.created_at) }) }}</span>
              </div>
            </div>
            <el-button link type="danger" @click="unsubscribePush(sub)">
              {{ t('profile.unsubscribe') }}
            </el-button>
          </li>
        </ul>
      </div>
    </section>

    <MediaPicker
      ref="mediaPicker"
      v-model="form.avatar_media_id"
      :title="t('profile.changeAvatar')"
      @selected="onAvatarSelected"
    />

    <el-dialog v-model="setupVisible" :title="t('profile.twofaSetupTitle')" width="460px" destroy-on-close>
      <div v-if="setupData" class="twofa-setup">
        <p>{{ t('profile.twofaSetupStep1') }}</p>
        <div class="twofa-secret">
          <code>{{ setupData.secret }}</code>
          <el-button size="small" @click="copyText(setupData.secret)">{{ t('common.copy') }}</el-button>
        </div>
        <p class="twofa-uri">{{ setupData.otpauth_url }}</p>
        <p>{{ t('profile.twofaSetupStep2') }}</p>
        <el-input
          v-model="confirmCode"
          :placeholder="t('profile.twofaCodePlaceholder')"
          maxlength="6"
          size="large"
          @keyup.enter="confirmTwofaSetup"
        />
      </div>
      <template #footer>
        <el-button @click="setupVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="twofaBusy" @click="confirmTwofaSetup">
          {{ t('profile.twofaConfirm') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="codesVisible" :title="t('profile.twofaCodesTitle')" width="480px">
      <p class="twofa-warn">{{ t('profile.twofaCodesWarn') }}</p>
      <div class="recovery-codes">
        <code v-for="code in recoveryCodes" :key="code">{{ code }}</code>
      </div>
      <template #footer>
        <el-button @click="copyText(recoveryCodes.join('\n'))">{{ t('profile.twofaCopyAll') }}</el-button>
        <el-button type="primary" @click="codesVisible = false">{{ t('profile.twofaSaved') }}</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="disableVisible" :title="t('profile.twofaDisableTitle')" width="420px">
      <p>{{ t('profile.twofaDisableHint') }}</p>
      <el-input
        v-model="disablePassword"
        type="password"
        show-password
        :placeholder="t('profile.currentPassword')"
        size="large"
      />
      <template #footer>
        <el-button @click="disableVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="danger" :loading="twofaBusy" @click="disableTwofa">
          {{ t('profile.twofaDisable') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="regenerateVisible" :title="t('profile.twofaRegenerateTitle')" width="440px">
      <p>{{ t('profile.twofaRegenerateHint') }}</p>
      <el-input
        v-model="regeneratePassword"
        type="password"
        show-password
        :placeholder="t('profile.currentPassword')"
        size="large"
        class="twofa-field"
      />
      <el-input
        v-model="regenerateCode"
        :placeholder="t('profile.twofaCodeOrRecovery')"
        size="large"
      />
      <template #footer>
        <el-button @click="regenerateVisible = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="twofaBusy" @click="regenerateRecovery">
          {{ t('profile.twofaRegenerate') }}
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { useI18n } from '../i18n'
import PageHeader from '../components/PageHeader.vue'
import MediaPicker from '../components/MediaPicker.vue'
import api from '../api'
import { initSession, session } from '../session'
import { formatDate, relativeTime, roleLabel } from '../utils'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()

const mediaPicker = ref(null)
const savingProfile = ref(false)
const savingPassword = ref(false)
const avatarPreview = ref('')

const sessions = ref([])
const sessionsLoading = ref(false)
const revoking = ref('')
const revokingOthers = ref(false)

const twofa = reactive({ enabled: false, recovery_codes: 0 })
const passkeys = ref([])
const twofaBusy = ref(false)
const passkeyBusy = ref(false)
const setupVisible = ref(false)
const setupData = ref(null)
const confirmCode = ref('')
const codesVisible = ref(false)
const recoveryCodes = ref([])
const disableVisible = ref(false)
const disablePassword = ref('')
const regenerateVisible = ref(false)
const regeneratePassword = ref('')
const regenerateCode = ref('')

const pushEnabled = ref(false)
const pushKey = ref('')
const pushBusy = ref(false)
const pushSubs = ref([])

const tabIds = ['profile', 'security', 'devices', 'notify']
const activeTab = ref(tabIds.includes(String(route.query.tab || '')) ? String(route.query.tab) : 'profile')

const tabs = computed(() => [
  { id: 'profile', label: t('profile.tab.profile'), icon: 'User' },
  { id: 'security', label: t('profile.tab.security'), icon: 'Lock' },
  { id: 'devices', label: t('profile.tab.devices'), icon: 'Monitor' },
  { id: 'notify', label: t('profile.tab.notify'), icon: 'Bell' }
])

watch(
  () => route.query.tab,
  (value) => {
    const next = String(value || '')
    if (tabIds.includes(next)) activeTab.value = next
  }
)

function setTab(id) {
  activeTab.value = id
  router.replace({ path: route.path, query: { ...route.query, tab: id } })
}

const user = computed(() => session.user)
const avatarSrc = computed(() => avatarPreview.value || user.value?.avatar_url || '')

const form = reactive({
  display_name: '',
  email: '',
  bio: '',
  avatar_media_id: ''
})

const passwordForm = reactive({
  old_password: '',
  password: '',
  confirm: ''
})

const initial = computed(() => {
  const text = (form.display_name || user.value?.username || '?').trim()
  return text.slice(0, 1).toUpperCase()
})

const otherSessions = computed(() => sessions.value.filter((row) => !row.current))

function fillForm() {
  const u = session.user || {}
  form.display_name = u.display_name || ''
  form.email = u.email || ''
  form.bio = u.bio || ''
  form.avatar_media_id = u.avatar_media_id || ''
  avatarPreview.value = u.avatar_url || ''
}

function onAvatarSelected(media) {
  if (!media) return
  form.avatar_media_id = media.id
  avatarPreview.value = media.url || user.value?.avatar_url || ''
  ElMessage.info('头像已选择，点击「保存资料」后生效')
}

function openSite() {
  const url = session.site.url || location.origin
  window.open(url, '_blank', 'noopener')
}

async function saveProfile() {
  if (!form.display_name.trim()) {
    ElMessage.warning(t('profile.displayNameRequired'))
    return
  }
  if (form.email && !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(form.email.trim())) {
    ElMessage.warning(t('profile.emailInvalid'))
    return
  }
  savingProfile.value = true
  try {
    await api.put('/profile', {
      display_name: form.display_name.trim(),
      email: form.email.trim(),
      bio: form.bio,
      avatar_media_id: form.avatar_media_id ? String(form.avatar_media_id) : ''
    })
    await initSession(true)
    fillForm()
    ElMessage.success(t('profile.profileSaved'))
  } catch {
    /* api 已提示 */
  } finally {
    savingProfile.value = false
  }
}

async function removeAvatar() {
  if (!form.avatar_media_id && !avatarSrc.value) return
  try {
    await ElMessageBox.confirm(t('profile.removeConfirm'), t('profile.removeTitle'), {
      confirmButtonText: t('common.confirm'),
      cancelButtonText: t('common.cancel'),
      type: 'warning'
    })
  } catch {
    return
  }
  form.avatar_media_id = ''
  avatarPreview.value = ''
  await saveProfile()
}

async function savePassword() {
  if (!passwordForm.old_password) {
    ElMessage.warning(t('profile.currentPasswordRequired'))
    return
  }
  if (passwordForm.password.length < 8) {
    ElMessage.warning(t('profile.passwordMin'))
    return
  }
  if (passwordForm.password !== passwordForm.confirm) {
    ElMessage.warning(t('profile.passwordMismatch'))
    return
  }
  savingPassword.value = true
  try {
    await api.put('/profile/password', {
      old_password: passwordForm.old_password,
      password: passwordForm.password
    })
    passwordForm.old_password = ''
    passwordForm.password = ''
    passwordForm.confirm = ''
    ElMessage.success(t('profile.passwordUpdated'))
    await loadSessions()
  } catch {
    /* api 已提示 */
  } finally {
    savingPassword.value = false
  }
}

/** 从 User-Agent 粗略识别浏览器与系统，只用于展示，不做指纹。 */
function describeDevice(ua) {
  const text = String(ua || '')
  const browser = /Edg\//i.test(text)
    ? 'Edge'
    : /Firefox\//i.test(text)
      ? 'Firefox'
      : /Chrome\//i.test(text)
        ? 'Chrome'
        : /Safari\//i.test(text)
          ? 'Safari'
          : /curl|wget|python|go-http|postman/i.test(text)
            ? '命令行'
            : text
              ? '浏览器'
              : '未知设备'
  const os = /Windows/i.test(text)
    ? 'Windows'
    : /iPhone|iPad|iPod/i.test(text)
      ? 'iOS'
      : /Android/i.test(text)
        ? 'Android'
        : /Mac OS X|Macintosh/i.test(text)
          ? 'macOS'
          : /Linux/i.test(text)
            ? 'Linux'
            : ''
  const mobile = /iPhone|iPad|iPod|Android|Mobile/i.test(text)
  return { browser, os, icon: mobile ? 'Cellphone' : 'Monitor' }
}

async function loadSessions() {
  sessionsLoading.value = true
  try {
    const data = await api.get('/auth/sessions')
    const raw = Array.isArray(data?.items) ? data.items : Array.isArray(data) ? data : []
    sessions.value = raw.map((row) => ({
      id: String(row.id),
      ip: row.ip || '',
      lastSeenAt: row.last_seen_at || row.lastSeenAt || row.created_at || '',
      createdAt: row.created_at || row.createdAt || '',
      current: Boolean(row.current),
      ...describeDevice(row.user_agent || row.ua || '')
    }))
  } catch {
    /* api 已提示 */
  } finally {
    sessionsLoading.value = false
  }
}

async function revokeOne(row) {
  if (row.current) return
  try {
    await ElMessageBox.confirm('退出后，这台设备需要重新登录。', '退出该设备', {
      confirmButtonText: '退出',
      cancelButtonText: '取消',
      type: 'warning'
    })
  } catch {
    return
  }
  revoking.value = row.id
  try {
    await api.del(`/auth/sessions/${row.id}`)
    ElMessage.success('该设备已退出')
    await loadSessions()
  } catch {
    /* api 已提示 */
  } finally {
    revoking.value = ''
  }
}

async function revokeOthers() {
  if (!otherSessions.value.length) return
  try {
    await ElMessageBox.confirm(
      `将退出另外 ${otherSessions.value.length} 台设备，仅保留当前设备。`,
      t('profile.logoutOthers'),
      { confirmButtonText: t('profile.logoutOthers'), cancelButtonText: t('common.cancel'), type: 'warning' }
    )
  } catch {
    return
  }
  revokingOthers.value = true
  try {
    await api.post('/auth/sessions/revoke-others', undefined)
    ElMessage.success('其他设备已退出')
    await loadSessions()
  } catch {
    /* api 已提示 */
  } finally {
    revokingOthers.value = false
  }
}

async function loadSecurity() {
  try {
    const data = await api.get('/2fa/status', { silent: true })
    twofa.enabled = Boolean(data?.enabled)
    twofa.recovery_codes = Number(data?.recovery_codes || 0)
  } catch {
    /* ignore */
  }
  try {
    const data = await api.get('/auth/passkeys', { silent: true })
    passkeys.value = Array.isArray(data?.items) ? data.items : []
  } catch {
    /* ignore */
  }
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(String(text || ''))
    ElMessage.success(t('common.copied'))
  } catch {
    ElMessage.warning(t('profile.copyUnavailable'))
  }
}

async function startTwofaSetup() {
  twofaBusy.value = true
  try {
    setupData.value = await api.post('/2fa/setup', {})
    confirmCode.value = ''
    setupVisible.value = true
  } catch {
    /* api 已提示 */
  } finally {
    twofaBusy.value = false
  }
}

async function confirmTwofaSetup() {
  if (!/^\d{6}$/.test(confirmCode.value.trim())) {
    ElMessage.warning(t('profile.twofaCodeInvalid'))
    return
  }
  twofaBusy.value = true
  try {
    const data = await api.post('/2fa/confirm', { code: confirmCode.value.trim() })
    setupVisible.value = false
    recoveryCodes.value = Array.isArray(data?.recovery_codes) ? data.recovery_codes : []
    codesVisible.value = recoveryCodes.value.length > 0
    ElMessage.success(t('profile.twofaEnabledToast'))
    await loadSecurity()
  } catch {
    /* api 已提示 */
  } finally {
    twofaBusy.value = false
  }
}

function openTwofaDisable() {
  disablePassword.value = ''
  disableVisible.value = true
}

async function disableTwofa() {
  if (!disablePassword.value) {
    ElMessage.warning(t('profile.currentPasswordRequired'))
    return
  }
  twofaBusy.value = true
  try {
    await api.post('/2fa/disable', { password: disablePassword.value })
    disableVisible.value = false
    ElMessage.success(t('profile.twofaDisabledToast'))
    await loadSecurity()
  } catch {
    /* api 已提示 */
  } finally {
    twofaBusy.value = false
  }
}

function openRegenerate() {
  regeneratePassword.value = ''
  regenerateCode.value = ''
  regenerateVisible.value = true
}

async function regenerateRecovery() {
  if (!regeneratePassword.value || !regenerateCode.value.trim()) {
    ElMessage.warning(t('profile.twofaRegenerateRequired'))
    return
  }
  twofaBusy.value = true
  try {
    const data = await api.post('/2fa/recovery/regenerate', {
      password: regeneratePassword.value,
      code: regenerateCode.value.trim()
    })
    regenerateVisible.value = false
    recoveryCodes.value = Array.isArray(data?.recovery_codes) ? data.recovery_codes : []
    codesVisible.value = recoveryCodes.value.length > 0
    ElMessage.success(t('profile.twofaRegeneratedToast'))
    await loadSecurity()
  } catch {
    /* api 已提示 */
  } finally {
    twofaBusy.value = false
  }
}

function b64uToBuf(value) {
  const s = String(value).replace(/-/g, '+').replace(/_/g, '/')
  return Uint8Array.from(atob(s), (c) => c.charCodeAt(0))
}

function bufToB64u(buf) {
  const bytes = new Uint8Array(buf)
  let str = ''
  for (const b of bytes) str += String.fromCharCode(b)
  return btoa(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

async function addPasskey() {
  if (!window.PublicKeyCredential || !navigator.credentials) {
    ElMessage.warning(t('profile.passkeyUnsupported'))
    return
  }
  passkeyBusy.value = true
  try {
    const csrf = (() => {
      try {
        return localStorage.getItem('kp_csrf') || ''
      } catch {
        return ''
      }
    })()
    const begin = await fetch('/api/v1/auth/passkey/register/begin', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', 'X-CSRF-Token': csrf },
      body: '{}'
    })
    const beginData = await begin.json().catch(() => ({}))
    if (!begin.ok) throw new Error(beginData?.error?.message || t('profile.passkeyAddFailed'))
    const opts = beginData.publicKey
    opts.challenge = b64uToBuf(opts.challenge)
    opts.user.id = b64uToBuf(opts.user.id)
    if (Array.isArray(opts.excludeCredentials)) {
      opts.excludeCredentials = opts.excludeCredentials.map((c) => ({ ...c, id: b64uToBuf(c.id) }))
    }
    const credential = await navigator.credentials.create({ publicKey: opts })
    const now = new Date()
    const name = `Passkey ${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`
    const payload = {
      id: credential.id,
      rawId: bufToB64u(credential.rawId),
      type: credential.type,
      name,
      response: {
        clientDataJSON: bufToB64u(credential.response.clientDataJSON),
        attestationObject: bufToB64u(credential.response.attestationObject)
      }
    }
    const finish = await fetch('/api/v1/auth/passkey/register/finish?name=' + encodeURIComponent(name), {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        'Content-Type': 'application/json',
        'X-CSRF-Token': csrf,
        'X-Passkey-Flow': beginData.flow
      },
      body: JSON.stringify(payload)
    })
    const finishData = await finish.json().catch(() => ({}))
    if (!finish.ok) throw new Error(finishData?.error?.message || t('profile.passkeyAddFailed'))
    ElMessage.success(t('profile.passkeyAdded'))
    await loadSecurity()
  } catch (err) {
    if (err && err.name === 'NotAllowedError') {
      ElMessage.info(t('profile.passkeyCancelled'))
    } else {
      ElMessage.error(err?.message || t('profile.passkeyAddFailed'))
    }
  } finally {
    passkeyBusy.value = false
  }
}

async function removePasskey(pk) {
  try {
    await ElMessageBox.confirm(
      t('profile.passkeyDeleteConfirm', { name: pk.name || 'Passkey' }),
      t('profile.passkeyDeleteTitle'),
      { type: 'warning', confirmButtonText: t('common.delete'), cancelButtonText: t('common.cancel') }
    )
  } catch {
    return
  }
  try {
    await api.del('/auth/passkeys/' + pk.id)
    ElMessage.success(t('profile.passkeyDeleted'))
    await loadSecurity()
  } catch {
    /* api 已提示 */
  }
}

function urlBase64ToUint8Array(base64String) {
  const padding = '='.repeat((4 - (base64String.length % 4)) % 4)
  const base64 = (base64String + padding).replace(/-/g, '+').replace(/_/g, '/')
  const raw = atob(base64)
  const output = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) output[i] = raw.charCodeAt(i)
  return output
}

async function loadPush() {
  try {
    const data = await api.get('/push/key', { silent: true })
    pushEnabled.value = Boolean(data?.enabled)
    pushKey.value = data?.public_key || ''
  } catch {
    pushEnabled.value = false
  }
  try {
    const data = await api.get('/push/subscriptions', { silent: true })
    pushSubs.value = Array.isArray(data?.items) ? data.items : []
    if (data && typeof data.enabled === 'boolean') pushEnabled.value = data.enabled
  } catch {
    pushSubs.value = []
  }
}

async function subscribePush() {
  if (!pushEnabled.value) {
    ElMessage.warning(t('profile.notifyDisabled'))
    return
  }
  if (!('serviceWorker' in navigator) || !('PushManager' in window)) {
    ElMessage.warning(t('profile.pushUnsupported'))
    return
  }
  pushBusy.value = true
  try {
    const reg = (await navigator.serviceWorker.getRegistration()) || (await navigator.serviceWorker.register('/sw.js'))
    await navigator.serviceWorker.ready
    const permission = await Notification.requestPermission()
    if (permission !== 'granted') {
      ElMessage.warning(t('profile.pushPermissionDenied'))
      return
    }
    let sub = await reg.pushManager.getSubscription()
    if (!sub) {
      sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(pushKey.value)
      })
    }
    const j = sub.toJSON()
    await api.post('/push/subscribe', {
      endpoint: j.endpoint,
      p256dh: j.keys.p256dh,
      auth: j.keys.auth
    })
    ElMessage.success(t('profile.pushSubscribed'))
    await loadPush()
  } catch (e) {
    ElMessage.error((e && e.message) || '开启推送失败')
  } finally {
    pushBusy.value = false
  }
}

async function unsubscribePush(sub) {
  try {
    await ElMessageBox.confirm(t('profile.unsubscribeConfirm'), t('profile.unsubscribe'), {
      confirmButtonText: t('profile.unsubscribe'),
      cancelButtonText: t('common.cancel'),
      type: 'warning'
    })
  } catch {
    return
  }
  try {
    if ('serviceWorker' in navigator) {
      const reg = await navigator.serviceWorker.getRegistration()
      const localSub = reg && reg.pushManager ? await reg.pushManager.getSubscription() : null
      if (localSub && localSub.endpoint === sub.endpoint) await localSub.unsubscribe()
    }
  } catch {
    /* ignore local unsubscribe errors */
  }
  try {
    await api.delBody('/push/unsubscribe', { id: sub.id, endpoint: sub.endpoint })
    ElMessage.success('已取消订阅')
    await loadPush()
  } catch {
    /* api 已提示 */
  }
}

async function testPush() {
  try {
    const data = await api.post('/push/test', {})
    const sent = Number(data?.sent ?? data?.subscriptions ?? 0)
    if (sent > 0) ElMessage.success(t('profile.testPush') + `：${sent}`)
    else ElMessage.warning(t('profile.noPushSubscriptions'))
  } catch {
    /* api 已提示 */
  }
}

onMounted(() => {
  fillForm()
  loadSessions()
  loadSecurity()
  loadPush()
})
</script>

<style scoped>
.profile-page {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
}

/* 账号概览 */
.profile-hero {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 18px;
  padding: 20px 22px;
  flex-wrap: wrap;
  background:
    radial-gradient(circle at 100% 0%, rgba(168, 85, 247, 0.12), transparent 42%),
    var(--kp-card);
}
.hero-main {
  display: flex;
  align-items: center;
  gap: 18px;
  min-width: 0;
}
.hero-avatar-wrap {
  position: relative;
  width: 88px;
  height: 88px;
  flex-shrink: 0;
}
.hero-avatar {
  width: 88px;
  height: 88px;
  border-radius: 24px;
  object-fit: cover;
  box-shadow: 0 12px 26px rgba(30, 27, 75, 0.16);
}
.hero-avatar-fallback {
  display: grid;
  place-items: center;
  font-size: 32px;
  font-weight: 700;
  color: #fff;
  background: var(--kp-gradient);
}
.hero-status {
  position: absolute;
  right: -3px;
  bottom: 5px;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  border: 3px solid var(--kp-card);
  background: #9ca3af;
}
.hero-status.on {
  background: #10b981;
}
.hero-info {
  min-width: 0;
}
.hero-name-row {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.hero-name-row h2 {
  margin: 0;
  font-size: 20px;
  line-height: 1.3;
  color: var(--kp-ink);
  letter-spacing: -0.01em;
}
.hero-role {
  display: inline-flex;
  padding: 2px 9px;
  border-radius: 999px;
  background: var(--kp-gradient-soft);
  color: var(--kp-primary);
  font-size: 11px;
  font-weight: 650;
}
.hero-state {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  font-size: 11.5px;
  color: var(--kp-muted);
}
.hero-state-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #9ca3af;
}
.hero-state.on {
  color: #059669;
}
.hero-state.on .hero-state-dot {
  background: #10b981;
}
.hero-username {
  margin-top: 3px;
  font-size: 12.5px;
  color: var(--kp-muted);
}
.hero-sep {
  margin: 0 4px;
  color: var(--kp-line);
}
.hero-bio {
  margin: 8px 0 0;
  max-width: 680px;
  font-size: 12.5px;
  line-height: 1.65;
  color: var(--kp-ink-soft);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.hero-meta {
  display: flex;
  align-items: center;
  gap: 8px 16px;
  flex-wrap: wrap;
  margin-top: 10px;
  font-size: 11.5px;
  color: var(--kp-muted);
}
.hero-meta span {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.hero-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.profile-tabs-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.profile-panel {
  padding: 20px 22px;
}
.panel-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}
.panel-head h3 {
  margin: 0;
  font-size: 15px;
  color: var(--kp-ink);
}
.panel-head p {
  margin: 4px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--kp-muted);
}

/* 基本资料 */
.profile-form-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 280px;
  gap: 24px;
  align-items: start;
}
.profile-form {
  max-width: 640px;
}
.profile-form :deep(.el-form-item) {
  margin-bottom: 16px;
}
.field-hint {
  margin-top: 5px;
  font-size: 11.5px;
  line-height: 1.55;
  color: var(--kp-muted);
}
.form-two {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0 14px;
}
.form-actions {
  padding-top: 2px;
}
.profile-preview-box {
  padding: 16px;
  border-radius: 14px;
  border: 1px dashed var(--kp-line);
  background: var(--kp-gradient-soft);
}
.preview-label {
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.06em;
  text-transform: uppercase;
  color: var(--kp-muted);
  margin-bottom: 10px;
}
.author-card {
  display: flex;
  gap: 12px;
  padding: 14px;
  border-radius: 12px;
  background: var(--kp-card);
  border: 1px solid var(--kp-line-soft);
  box-shadow: var(--kp-shadow);
}
.author-avatar {
  width: 44px;
  height: 44px;
  border-radius: 14px;
  overflow: hidden;
  flex-shrink: 0;
  display: grid;
  place-items: center;
  color: #fff;
  font-weight: 700;
  font-size: 17px;
  background: var(--kp-gradient);
}
.author-avatar img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
.author-body {
  min-width: 0;
}
.author-body strong {
  display: block;
  font-size: 13px;
  color: var(--kp-ink);
}
.author-body > span {
  display: block;
  margin-top: 2px;
  font-size: 11px;
  color: var(--kp-muted);
}
.author-body p {
  margin: 8px 0 0;
  font-size: 12px;
  line-height: 1.6;
  color: var(--kp-ink-soft);
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.preview-hint {
  margin: 12px 2px 0;
  font-size: 11.5px;
  line-height: 1.6;
  color: var(--kp-muted);
}

/* 账号安全 */
.profile-security-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.15fr) minmax(0, 0.85fr);
  gap: 14px;
  align-items: start;
}
.security-side {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.security-card {
  padding: 18px;
}
.security-card-head {
  display: flex;
  align-items: flex-start;
  gap: 12px;
}
.security-card-head h3 {
  margin: 0;
  font-size: 14px;
  color: var(--kp-ink);
}
.security-card-head p {
  margin: 3px 0 0;
  font-size: 12px;
  line-height: 1.55;
  color: var(--kp-muted);
}
.security-icon {
  width: 38px;
  height: 38px;
  border-radius: 12px;
  display: grid;
  place-items: center;
  flex-shrink: 0;
  color: var(--kp-primary);
  background: var(--kp-gradient-soft);
  font-size: 17px;
}
.security-card-head .status-pill {
  margin-left: auto;
  flex-shrink: 0;
}
.security-meta {
  margin: 12px 0;
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  font-size: 12px;
  color: var(--kp-muted);
  line-height: 1.6;
}
.passkey-chip {
  padding: 2px 8px;
  border-radius: 999px;
  background: var(--kp-page);
  border: 1px solid var(--kp-line-soft);
  font-size: 11px;
  color: var(--kp-ink-soft);
}
.security-btn {
  width: 100%;
}
.security-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.security-actions .security-btn {
  flex: 1;
  min-width: 120px;
  width: auto;
}
.passkey-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 12px 0;
}
.passkey-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 8px 10px;
  border-radius: 10px;
  border: 1px solid var(--kp-line-soft);
  background: var(--kp-page);
}
.passkey-info {
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.passkey-info strong {
  font-size: 12.5px;
  color: var(--kp-ink);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.passkey-info span {
  font-size: 11px;
  color: var(--kp-muted);
}
.twofa-setup p {
  margin: 0 0 10px;
  font-size: 12.5px;
  line-height: 1.65;
  color: var(--kp-ink-soft);
}
.twofa-secret {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 10px 12px;
  margin-bottom: 10px;
  border-radius: 10px;
  border: 1px solid var(--kp-line-soft);
  background: var(--kp-page);
}
.twofa-secret code {
  font-family: var(--kp-mono);
  font-size: 12.5px;
  color: var(--kp-ink);
  overflow-wrap: anywhere;
}
.twofa-uri {
  font-family: var(--kp-mono);
  font-size: 10.5px;
  color: var(--kp-muted);
  overflow-wrap: anywhere;
}
.twofa-warn {
  margin: 0 0 12px;
  padding: 9px 12px;
  border-radius: 10px;
  background: rgba(245, 158, 11, 0.12);
  color: #b45309;
  font-size: 12px;
  line-height: 1.6;
}
.recovery-codes {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}
.recovery-codes code {
  padding: 8px 10px;
  border-radius: 8px;
  border: 1px dashed var(--kp-line);
  background: var(--kp-page);
  font-family: var(--kp-mono);
  font-size: 13px;
  letter-spacing: 0.04em;
  text-align: center;
  color: var(--kp-ink);
}
.twofa-field {
  margin-bottom: 10px;
}

/* 登录设备 / 推送 */
.sessions-head {
  align-items: flex-start;
}
.sessions-card {
  padding-bottom: 16px;
}
.session-list,
.push-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.kp-session-row,
.push-row {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 14px;
  border: 1px solid var(--kp-line-soft);
  border-radius: 12px;
  background: var(--kp-card);
}
.kp-session-row.is-current {
  border-color: rgba(79, 70, 229, 0.32);
  background: rgba(79, 70, 229, 0.045);
}
.session-icon {
  width: 34px;
  height: 34px;
  border-radius: 10px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: var(--kp-gradient-soft);
  color: var(--kp-primary);
  font-size: 16px;
  flex-shrink: 0;
}
.session-main {
  min-width: 0;
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.session-line {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.session-line strong {
  font-size: 13px;
  color: var(--kp-ink);
  font-weight: 600;
}
.session-os {
  font-size: 11.5px;
  color: var(--kp-muted);
}
.session-tag {
  font-size: 10.5px;
  padding: 1px 7px;
  border-radius: 999px;
  background: rgba(79, 70, 229, 0.12);
  color: var(--kp-primary);
  font-weight: 550;
}
.session-meta {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
  font-size: 11.5px;
  color: var(--kp-muted);
}
.session-meta .sep {
  color: var(--kp-line);
}
.session-hint {
  padding: 16px 2px 4px;
  font-size: 12.5px;
  color: var(--kp-muted);
}

.push-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.push-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}
.push-badge {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 4px 10px;
  border-radius: 999px;
  font-size: 11.5px;
  font-weight: 600;
  background: var(--kp-page);
  color: var(--kp-muted);
}
.push-badge .kp-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #9ca3af;
}
.push-badge.on {
  background: rgba(16, 185, 129, 0.12);
  color: #059669;
}
.push-badge.on .kp-dot {
  background: #10b981;
}
.push-endpoint {
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-family: var(--kp-mono);
  font-size: 10.5px;
}

@media (max-width: 1000px) {
  .profile-form-grid,
  .profile-security-grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 720px) {
  .profile-hero {
    padding: 16px;
    align-items: flex-start;
  }
  .hero-main {
    align-items: flex-start;
    gap: 12px;
  }
  .hero-avatar-wrap,
  .hero-avatar {
    width: 68px;
    height: 68px;
    border-radius: 18px;
  }
  .hero-avatar-fallback {
    font-size: 24px;
  }
  .hero-name-row h2 {
    font-size: 17px;
  }
  .hero-actions {
    width: 100%;
  }
  .profile-panel {
    padding: 16px;
  }
  .form-two {
    grid-template-columns: 1fr;
    gap: 0;
  }
  .sessions-head {
    flex-direction: column;
    align-items: stretch;
  }
  .kp-session-row,
  .push-row {
    align-items: flex-start;
    flex-wrap: wrap;
  }
  .kp-session-row .el-button,
  .push-row .el-button {
    margin-left: auto;
  }
  .profile-tabs-row {
    align-items: flex-start;
  }
  .profile-tabs-row > .el-button {
    width: 100%;
  }
}
</style>
