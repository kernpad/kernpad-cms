<template>
  <div class="login-page" :style="pageStyle">
    <section class="login-art">
      <span class="login-orbit o2"></span>
      <span class="login-orbit o1"><span class="orb"></span></span>
      <span class="login-orbit o3"><span class="orb"></span></span>

      <div class="login-brand">
        <img v-if="brand.logo" :src="brand.logo" class="login-logo" alt="" />
        <BrandMark v-else :size="36" />
        <span>{{ brand.site_title || 'Kernpad' }}</span>
        <span class="login-brand-tag">{{ t('login.brandTag') }}</span>
      </div>

      <div class="login-art-main">
        <div class="login-eyebrow">Kernpad CMS · Admin</div>
        <h1>{{ t('login.artTitleA') }}<br /><span class="grad">{{ t('login.artTitleB') }}</span></h1>
        <p class="lead">{{ t('login.artLead') }}</p>
        <div class="login-features">
          <div class="login-feature"><el-icon><EditPen /></el-icon> {{ t('login.feature.markdown') }}</div>
          <div class="login-feature"><el-icon><Picture /></el-icon> {{ t('login.feature.media') }}</div>
          <div class="login-feature"><el-icon><MagicStick /></el-icon> {{ t('login.feature.themes') }}</div>
        </div>
      </div>

      <div class="login-art-foot">
        <span class="kp-dot"></span>
        <span>{{ t('login.localOnly') }}</span>
      </div>
    </section>

    <main class="login-panel">
      <div class="login-card">
        <div class="lc-head">
          <h2>{{ brand.title || t('login.welcome') }}</h2>
          <p class="lc-sub">{{ brand.subtitle || t('login.subtitle') }}</p>
        </div>

        <div v-if="session.loginError" class="login-error">
          <el-icon><WarningFilled /></el-icon>
          <span>{{ session.loginError }}</span>
        </div>

        <el-form
          ref="formRef"
          :model="form"
          :rules="rules"
          class="login-form"
          label-position="top"
          @submit.prevent="submit"
        >
          <el-form-item :label="t('login.username')" prop="username">
            <el-input
              v-model="form.username"
              :placeholder="t('login.usernamePlaceholder')"
              autocomplete="username"
              size="large"
              @keyup.enter="submit"
            >
              <template #prefix><el-icon><User /></el-icon></template>
            </el-input>
          </el-form-item>
          <el-form-item :label="t('login.password')" prop="password">
            <el-input
              v-model="form.password"
              type="password"
              :placeholder="t('login.passwordPlaceholder')"
              autocomplete="current-password"
              show-password
              size="large"
              @keyup.enter="submit"
            >
              <template #prefix><el-icon><Lock /></el-icon></template>
            </el-input>
          </el-form-item>

          <el-form-item v-if="session.twoFactorChallenge" :label="t('login.code')" prop="code">
            <el-input
              v-model="form.code"
              :placeholder="t('login.codePlaceholder')"
              autocomplete="one-time-code"
              size="large"
              @keyup.enter="submit"
            >
              <template #prefix><el-icon><Key /></el-icon></template>
            </el-input>
            <div class="lc-hint">{{ t('login.codeHint') }}</div>
          </el-form-item>

          <el-form-item v-if="captcha.required" label="图形验证码">
            <div class="captcha-row">
              <el-input
                v-model="captcha.code"
                placeholder="输入图中字符"
                maxlength="8"
                size="large"
                @keyup.enter="submit"
              />
              <span class="captcha-img" title="点击刷新" v-html="captcha.image" @click="loadCaptcha"></span>
            </div>
          </el-form-item>

          <el-button
            class="login-submit"
            type="primary"
            native-type="submit"
            :loading="loading"
            @click="submit"
          >
            {{ t('login.submit') }}
          </el-button>
        </el-form>

        <div class="login-links">
          <router-link to="/login" @click.prevent="forgot">{{ t('login.forgot') }}</router-link>
        </div>

        <el-button class="passkey-login" plain :loading="passkeyBusy" @click="loginWithPasskey">
          {{ lang === 'en' ? 'Sign in with Passkey' : '使用 Passkey 登录' }}
        </el-button>
        <el-button v-if="sso.enabled" class="sso-login" plain @click="startSSO">
          {{ sso.label || (lang === 'en' ? 'Sign in with SSO' : '使用企业 SSO 登录') }}
        </el-button>
        <el-button v-if="saml.enabled" class="sso-login" plain @click="startSAML">
          {{ saml.label || (lang === 'en' ? 'Sign in with SAML' : '使用 SAML 登录') }}
        </el-button>

        <div class="login-note">
          <el-icon><InfoFilled /></el-icon>
          <span>{{ t('login.note') }}</span>
        </div>

        <div class="login-foot">
          <span>{{ brand.footer || ('Kernpad ' + (session.version || '') + ' · ' + t('login.footer')) }}</span>
          <button type="button" class="login-lang" :title="t('topbar.language')" @click="toggleLang">
            {{ lang === 'en' ? '中文' : 'English' }}
          </button>
        </div>
      </div>
    </main>
  </div>
</template>

<script setup>
import { computed, onMounted, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import BrandMark from '../components/BrandMark.vue'
import { login, session, requestPasswordReset } from '../session'
import { useI18n } from '../i18n'

const router = useRouter()
const route = useRoute()
const formRef = ref(null)
const loading = ref(false)
const { t, lang, setLang } = useI18n()

// 登录页没有用户设置可读，语言切换只写本地缓存（登录后以 admin.language 为准）
function toggleLang() {
  setLang(lang.value === 'en' ? 'zh' : 'en')
}

const form = reactive({ username: '', password: '', code: '' })
const brand = reactive({ site_title: '', title: '', subtitle: '', logo: '', bg: '', footer: '', accent: '' })
const captcha = reactive({ required: false, id: '', image: '', code: '' })
const sso = reactive({ enabled: false, label: '' })
const saml = reactive({ enabled: false, label: '' })
const pageStyle = computed(() => (brand.accent ? { '--login-accent': brand.accent } : {}))

async function loadBranding() {
  try {
    const res = await fetch('/api/v1/login/branding')
    if (res.ok) Object.assign(brand, await res.json())
  } catch { /* ignore */ }
  if (brand.bg) {
    const art = document.querySelector('.login-art')
    if (art) {
      if (/^https?:|^\/|^data:/.test(brand.bg)) art.style.backgroundImage = `url(${brand.bg})`
      else art.style.background = brand.bg
    }
  }
  if (brand.accent) {
    const btn = document.querySelector('.login-submit')
    if (btn) btn.style.background = brand.accent
  }
}

async function loadCaptcha() {
  try {
    const res = await fetch('/api/v1/auth/captcha')
    const data = await res.json()
    captcha.id = data.id || ''
    captcha.image = data.image || ''
    captcha.code = ''
  } catch { /* ignore */ }
}

async function loadSSO() {
  try {
    const res = await fetch('/api/v1/sso/status')
    if (res.ok) Object.assign(sso, await res.json())
  } catch {
    /* ignore */
  }
}

function startSSO() {
  window.location.href = '/api/v1/sso/start'
}

async function loadSAML() {
  try {
    const res = await fetch('/api/v1/sso/saml/status')
    if (res.ok) Object.assign(saml, await res.json())
  } catch {
    /* ignore */
  }
}

function startSAML() {
  window.location.href = '/api/v1/sso/saml/start'
}

const rules = computed(() => ({
  username: [{ required: true, message: t('login.usernameRequired'), trigger: 'blur' }],
  password: [{ required: true, message: t('login.passwordRequired'), trigger: 'blur' }]
}))

function safeNext() {
  const next = typeof route.query.next === 'string' ? route.query.next : ''
  if (!next || !next.startsWith('/') || next.startsWith('//') || next.startsWith('/login')) return '/'
  return next
}

async function submit() {
  if (loading.value) return
  if (formRef.value) {
    const ok = await formRef.value.validate().catch(() => false)
    if (!ok) return
  }
  loading.value = true
  try {
    await login(form.username.trim(), form.password, form.code.trim(), { id: captcha.id, code: captcha.code.trim() })
    ElMessage.success(t('login.success'))
    router.replace(safeNext())
  } catch (e) {
    if (e && (e.code === 'captcha_required' || e.code === 'captcha_invalid')) {
      captcha.required = true
      await loadCaptcha()
    }
    /* 错误已写入 session.loginError */
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  session.loginError = ''
  loadBranding()
  loadSSO()
  loadSAML()
})

async function forgot() {
  const name = form.username.trim()
  if (!name) { ElMessage.warning(t('login.forgotNeedName')) ; return }
  try {
    const data = await requestPasswordReset(name)
    if (data && data.hint) ElMessage.success(data.hint)
    else ElMessage.success(t('login.forgotSent'))
  } catch (e) { ElMessage.error((e && e.message) || t('login.forgotFailed')) }
}

const passkeyBusy = ref(false)
function b64uToBuf(v) {
  const s = String(v).replace(/-/g, '+').replace(/_/g, '/')
  return Uint8Array.from(atob(s), (c) => c.charCodeAt(0))
}
function bufToB64u(buf) {
  const bytes = new Uint8Array(buf)
  let str = ''
  for (const b of bytes) str += String.fromCharCode(b)
  return btoa(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

async function loginWithPasskey() {
  if (!window.PublicKeyCredential) {
    ElMessage.error(lang.value === 'en' ? 'This browser does not support Passkeys' : '当前浏览器不支持 Passkey')
    return
  }
  passkeyBusy.value = true
  try {
    const begin = await fetch('/api/v1/auth/passkey/login/begin', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: '{}'
    })
    if (!begin.ok) throw new Error((await begin.json()).error?.message || 'begin failed')
    const data = await begin.json()
    const opts = data.publicKey
    opts.challenge = b64uToBuf(opts.challenge)
    if (opts.allowCredentials) {
      opts.allowCredentials = opts.allowCredentials.map((c) => ({ ...c, id: b64uToBuf(c.id) }))
    }
    const cred = await navigator.credentials.get({ publicKey: opts })
    const payload = {
      id: cred.id,
      rawId: bufToB64u(cred.rawId),
      type: cred.type,
      response: {
        clientDataJSON: bufToB64u(cred.response.clientDataJSON),
        authenticatorData: bufToB64u(cred.response.authenticatorData),
        signature: bufToB64u(cred.response.signature),
        userHandle: cred.response.userHandle ? bufToB64u(cred.response.userHandle) : null
      }
    }
    const finish = await fetch('/api/v1/auth/passkey/login/finish', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Passkey-Flow': data.flow },
      body: JSON.stringify(payload)
    })
    if (!finish.ok) throw new Error((await finish.json()).error?.message || 'finish failed')
    router.replace(safeNext())
  } catch (e) {
    ElMessage.error(e.message || 'Passkey 登录失败')
  } finally {
    passkeyBusy.value = false
  }
}
</script>

<style scoped>
.login-logo {
  width: 36px;
  height: 36px;
  border-radius: 10px;
  object-fit: cover;
}
.captcha-row {
  display: flex;
  gap: 10px;
  width: 100%;
  align-items: center;
}
.captcha-img {
  flex: 0 0 132px;
  height: 46px;
  border-radius: 8px;
  overflow: hidden;
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}
.captcha-img :deep(svg) {
  width: 132px;
  height: 46px;
  display: block;
}
.login-brand-tag {
  font-size: 10px;
  letter-spacing: 0.12em;
  padding: 3px 7px;
  border-radius: 5px;
  background: rgba(255, 255, 255, 0.08);
  color: #dedaf5;
  font-weight: 500;
}
.lc-hint {
  margin-top: 6px;
  font-size: 12px;
  line-height: 1.5;
  color: #4b5563;
}
.login-links {
  display: flex;
  justify-content: flex-end;
  margin: 10px 2px 14px;
  font-size: 13px;
}
.login-links a {
  color: #4338ca;
  text-decoration: none;
}
.login-links a:hover {
  text-decoration: underline;
}
.login-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.login-lang {
  border: 0;
  background: none;
  padding: 0;
  font: inherit;
  font-size: 12px;
  color: #4338ca;
  cursor: pointer;
}
.login-lang:hover {
  text-decoration: underline;
}</style>
