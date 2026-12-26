<template>
  <div>
    <PageHeader :title="t('page.appearance.title')" :description="t('page.appearance.subtitle')">
      <el-button @click="openSite">
        <el-icon><TopRight /></el-icon>
        {{ t('settings.visitSite') }}
      </el-button>
    </PageHeader>

    <section class="kp-section">
      <div class="section-head">
        <div>
          <h2>{{ t('appearance.theme') }}</h2>
          <p>{{ t('appearance.themeDesc') }}</p>
        </div>
        <div class="theme-head-actions">
          <el-button :loading="marketLoading" @click="openMarket">
            <el-icon><Shop /></el-icon>
            {{ t('appearance.market') }}
          </el-button>
          <el-button :loading="installingTheme" @click="pickThemePackage">
            <el-icon><Upload /></el-icon>
            {{ t('appearance.install') }}
          </el-button>
          <input
            ref="themeFileInput"
            type="file"
            accept=".zip"
            hidden
            @change="installTheme"
          />
        </div>
      </div>

      <div v-if="loading" class="theme-grid">
        <div v-for="n in 2" :key="n" class="theme-card theme-skeleton">
          <div class="sk-shot"></div>
          <div class="sk-body">
            <div class="sk-line"></div>
            <div class="sk-line short"></div>
          </div>
        </div>
      </div>

      <div v-else-if="themes.length" class="theme-grid">
        <article
          v-for="theme in themes"
          :key="theme.id"
          class="theme-card"
          :class="{ 'is-active': theme.active }"
        >
          <div class="theme-shot">
            <img
              v-if="theme.screenshot && !shotErrors[theme.id]"
              :src="theme.screenshot"
              :alt="theme.name"
              @error="shotErrors[theme.id] = true"
            />
            <div v-else class="fallback">
              <span>{{ (theme.name || 'K').slice(0, 1) }}</span>
            </div>
            <span v-if="theme.active" class="theme-badge-active">{{ t('appearance.inUse') }}</span>
          </div>
          <div class="theme-info">
            <h4>
              {{ theme.name }}
              <span class="ver">v{{ theme.version }}</span>
            </h4>
          <p>{{ theme.description || t('appearance.defaultDesc') }}</p>
          <div class="theme-rating">
            <el-rate
              :model-value="themeMine(theme.id)"
              size="small"
              @change="(value) => rateTheme(theme, value)"
            />
            <span class="rating-text">★ {{ themeRating(theme.id) }}</span>
          </div>
          <div class="theme-foot">
              <span class="author">{{ theme.author || 'Kernpad' }}</span>
              <div class="theme-foot-actions">
                <el-button size="small" plain @click="exportTheme(theme)">
                  <el-icon><Download /></el-icon>{{ t('common.export') }}</el-button>
                <el-button size="small" plain @click="previewTheme(theme)">{{ t('appearance.preview') }}</el-button>
                <el-button size="small" plain @click="checkThemeI18n(theme)">硬编码检查</el-button>
                <el-button size="small" plain @click="openThemeEditor(theme)">
                  <el-icon><EditPen /></el-icon>
                  {{ t('appearance.editFiles') }}
                </el-button>
                <el-button
                  v-if="!theme.active"
                  size="small"
                  type="primary"
                  plain
                  :loading="activating === theme.id"
                  @click="activate(theme)"
                >{{ t('common.enable') }}</el-button>
                <span v-else class="active-text">
                  <el-icon><CircleCheck /></el-icon>
                  {{ t('appearance.current') }}
                </span>
              </div>
            </div>
          </div>
        </article>
      </div>

      <EmptyState
        v-else
        :title="t('appearance.noThemes')"
        :description="t('appearance.noThemesDesc')"
      />
    </section>

    <section v-if="activeTheme" class="kp-section">
      <div class="section-head">
        <div>
          <h2>{{ t('appearance.settings') }}</h2>
          <p>{{ t('appearance.settingsDesc', { name: activeTheme.name }) }}</p>
        </div>
        <el-button
          v-if="activeTheme.settings && activeTheme.settings.length"
          type="primary"
          :loading="savingTheme"
          @click="saveThemeSettings"
        >
          {{ t('appearance.save') }}
        </el-button>
      </div>

      <div class="kp-card settings-card">
        <div v-if="!activeTheme.settings || !activeTheme.settings.length" class="settings-empty">
          <el-icon :size="26"><Brush /></el-icon>
          <p>{{ t('appearance.noOptions') }}</p>
        </div>
        <template v-else>
          <div
            v-for="field in activeTheme.settings"
            :key="field.key"
            class="settings-field"
          >
            <div class="sf-label">
              <label>{{ field.label || field.key }}</label>
              <span class="key">{{ field.key }}</span>
            </div>
            <div class="sf-control">
              <el-input
                v-if="field.type === 'text' || !field.type"
                v-model="themeValues[field.key]"
                :placeholder="field.default || ''"
                :aria-label="field.label || field.key"
              />

              <el-input
                v-else-if="field.type === 'textarea'"
                v-model="themeValues[field.key]"
                type="textarea"
                :rows="3"
                :placeholder="field.default || ''"
                :aria-label="field.label || field.key"
              />

              <div v-else-if="field.type === 'color'" class="color-control">
                <el-color-picker v-model="themeValues[field.key]" />
                <el-input v-model="themeValues[field.key]" placeholder="#4F46E5" :aria-label="field.label || field.key" />
              </div>

              <el-select
                v-else-if="field.type === 'select'"
                v-model="themeValues[field.key]"
                style="width: 100%"
                :aria-label="field.label || field.key"
              >
                <el-option
                  v-for="opt in field.options || []"
                  :key="opt.value"
                  :label="opt.label || opt.value"
                  :value="opt.value"
                />
              </el-select>

              <el-switch
                v-else-if="field.type === 'switch'"
                v-model="themeValues[field.key]"
                active-value="1"
                inactive-value="0"
                :aria-label="field.label || field.key"
              />

              <el-input-number
                v-else-if="field.type === 'number'"
                :model-value="Number(themeValues[field.key]) || 0"
                :min="0"
                :max="999999"
                :aria-label="field.label || field.key"
                @update:model-value="themeValues[field.key] = String($event ?? 0)"
              />

              <div v-else-if="field.type === 'image'" class="image-control">
                <el-input v-model="themeValues[field.key]" placeholder="/media/… 或 https://…" :aria-label="field.label || field.key" />
                <el-button @click="openImagePicker(field)">{{ t('appearance.pickImage') }}</el-button>
                <div v-if="themeValues[field.key]" class="image-preview">
                  <img :src="themeValues[field.key]" alt="" />
                </div>
              </div>

              <el-input
                v-else
                v-model="themeValues[field.key]"
                :placeholder="field.default || ''"
                :aria-label="field.label || field.key"
              />

              <div v-if="field.help" class="sf-hint">{{ field.help }}</div>
            </div>
          </div>
        </template>
      </div>

      <div v-if="themeSaveBlocked" class="theme-note">
        <el-icon><InfoFilled /></el-icon>
        当前后端版本尚未允许写入主题设置（<code>theme.*</code> 不在设置白名单中），修改暂未保存。请联系后端开放该前缀。
      </div>
    </section>

    <section class="kp-section">
      <div class="section-head">
        <div>
          <h2>自定义代码</h2>
          <p>追加到全站页面的 CSS 与 JavaScript，保存后立即生效。</p>
        </div>
        <el-button type="primary" :loading="savingCustom" @click="saveCustom">保存自定义代码</el-button>
      </div>

      <div class="kp-card custom-code-card">
        <el-alert type="warning" :closable="false" show-icon class="code-note" title="请只粘贴可信代码">
          CSS 作用于全站；JS 以 nonce 内联执行，请只粘贴可信代码。
        </el-alert>
        <div class="code-grid">
          <div class="code-field">
            <div class="sf-label">
              <label>自定义 CSS</label>
              <span class="key">theme.custom_css</span>
            </div>
            <el-input
              v-model="customCss"
              type="textarea"
              :rows="12"
              maxlength="60000"
              show-word-limit
              class="code-input"
              placeholder="/* 例如：:root { --kp-accent: #4f46e5; } */"
            />
          </div>
          <div class="code-field">
            <div class="sf-label">
              <label>自定义 JavaScript</label>
              <span class="key">theme.custom_js</span>
            </div>
            <el-input
              v-model="customJs"
              type="textarea"
              :rows="12"
              maxlength="60000"
              show-word-limit
              class="code-input"
              placeholder="// 例如：console.log('hello kernpad')"
            />
          </div>
        </div>
      </div>
    </section>

    <section class="kp-section">
      <div class="section-head">
        <div>
          <h2>导航菜单</h2>
          <p>主菜单显示在站点顶部，页脚菜单显示在页面底部。</p>
        </div>
        <el-button type="primary" :loading="savingMenus" @click="saveMenus">保存菜单</el-button>
      </div>

      <div class="menu-groups">
        <div class="kp-card menu-group">
          <div class="menu-group-head">
            <div>
              <h3>主菜单</h3>
              <p>顶部导航，建议 3–6 项。</p>
            </div>
            <el-button size="small" @click="addMenu('primary')">
              <el-icon><Plus /></el-icon>
              添加
            </el-button>
          </div>
          <div class="menu-list">
            <div v-for="(row, index) in menus.primary" :key="`p-${index}`" class="menu-row">
              <el-input v-model="row.label" placeholder="名称" maxlength="30" />
              <el-input v-model="row.url" placeholder="/ 或 https://" />
              <div class="m-actions">
                <el-button link :disabled="index === 0" title="上移" @click="moveMenu('primary', index, -1)">
                  <el-icon><ArrowUp /></el-icon>
                </el-button>
                <el-button
                  link
                  :disabled="index === menus.primary.length - 1"
                  title="下移"
                  @click="moveMenu('primary', index, 1)"
                >
                  <el-icon><ArrowDown /></el-icon>
                </el-button>
                <el-button link type="danger" :title="t('common.delete')" @click="menus.primary.splice(index, 1)">
                  <el-icon><Delete /></el-icon>
                </el-button>
              </div>
            </div>
            <div v-if="!menus.primary.length" class="menu-empty">还没有主菜单项。</div>
          </div>
        </div>

        <div class="kp-card menu-group">
          <div class="menu-group-head">
            <div>
              <h3>页脚菜单</h3>
              <p>版权信息、关于、友链等。</p>
            </div>
            <el-button size="small" @click="addMenu('footer')">
              <el-icon><Plus /></el-icon>
              添加
            </el-button>
          </div>
          <div class="menu-list">
            <div v-for="(row, index) in menus.footer" :key="`f-${index}`" class="menu-row">
              <el-input v-model="row.label" placeholder="名称" maxlength="30" />
              <el-input v-model="row.url" placeholder="/ 或 https://" />
              <div class="m-actions">
                <el-button link :disabled="index === 0" title="上移" @click="moveMenu('footer', index, -1)">
                  <el-icon><ArrowUp /></el-icon>
                </el-button>
                <el-button
                  link
                  :disabled="index === menus.footer.length - 1"
                  title="下移"
                  @click="moveMenu('footer', index, 1)"
                >
                  <el-icon><ArrowDown /></el-icon>
                </el-button>
                <el-button link type="danger" :title="t('common.delete')" @click="menus.footer.splice(index, 1)">
                  <el-icon><Delete /></el-icon>
                </el-button>
              </div>
            </div>
            <div v-if="!menus.footer.length" class="menu-empty">还没有页脚菜单项。</div>
          </div>
        </div>
      </div>
    </section>

    <section class="kp-section">
      <div class="section-head">
        <div>
          <h2>页脚与备案</h2>
          <p>快速前往设置页，修改版权文案与备案信息。</p>
        </div>
      </div>
      <div class="quick-links">
        <router-link to="/settings?tab=footer" class="quick-link kp-card">
          <span class="ql-icon"><el-icon><Document /></el-icon></span>
          <div>
            <strong>页脚文案</strong>
            <p>{{ settings['footer.text'] || settings['appearance.footer_text'] || '还没有设置页脚文案' }}</p>
          </div>
          <el-icon class="ql-arrow"><ArrowRight /></el-icon>
        </router-link>
        <router-link to="/settings?tab=beian" class="quick-link kp-card">
          <span class="ql-icon"><el-icon><Stamp /></el-icon></span>
          <div>
            <strong>备案信息</strong>
            <p>{{ settings['beian.icp'] || '还没有填写 ICP 备案号' }}</p>
          </div>
          <el-icon class="ql-arrow"><ArrowRight /></el-icon>
        </router-link>
      </div>
    </section>

    <section v-loading="widgetsLoading" class="kp-section">
      <div class="section-head">
        <div>
          <h2>页脚小工具</h2>
          <p>在页脚或侧栏放一段文字、一组链接、最近文章或标签云，保存后前台生效。</p>
        </div>
        <el-button type="primary" :loading="savingWidgets" @click="saveWidgets">
          保存小工具
        </el-button>
      </div>

      <div
        v-for="area in WIDGET_AREAS"
        :key="area.key"
        class="kp-card widget-area"
        :class="`widget-area--${area.key}`"
      >
        <div class="widget-area-head">
          <h3>{{ area.label }}</h3>
          <el-button size="small" @click="addWidget(area.key)">
            <el-icon><Plus /></el-icon>
            添加
          </el-button>
        </div>

        <div v-if="widgets[area.key].length" class="widget-list">
          <div v-for="(widget, index) in widgets[area.key]" :key="index" class="widget-item">
            <div class="widget-row">
              <el-select v-model="widget.type" class="widget-type" @change="onWidgetTypeChange(widget)">
                <el-option v-for="opt in WIDGET_TYPES" :key="opt.value" :label="opt.label" :value="opt.value" />
              </el-select>
              <el-input v-model="widget.title" class="widget-title" placeholder="标题（可选）" />
              <el-button link type="danger" :title="t('common.delete')" @click="removeWidget(area.key, index)">
                <el-icon><Delete /></el-icon>
              </el-button>
            </div>

            <el-input
              v-if="widget.type === 'text'"
              v-model="widget.text"
              type="textarea"
              :rows="2"
              placeholder="显示的文字，可包含简单 HTML"
            />

            <div v-if="widget.type === 'links'" class="widget-links">
              <div v-for="(link, linkIndex) in widget.links" :key="linkIndex" class="widget-link-row">
                <el-input v-model="link.label" placeholder="名称" />
                <el-input v-model="link.url" placeholder="/about 或 https://…" />
                <el-button link type="danger" title="删除链接" @click="widget.links.splice(linkIndex, 1)">
                  <el-icon><Delete /></el-icon>
                </el-button>
              </div>
              <el-button size="small" @click="widget.links.push({ label: '', url: '' })">添加链接</el-button>
            </div>

            <div v-if="widget.type === 'recent' || widget.type === 'tags'" class="widget-limit">
              <span>显示数量</span>
              <el-input-number v-model="widget.limit" :min="1" :max="20" size="small" />
            </div>
          </div>
        </div>

        <div v-else class="menu-empty">还没有{{ area.label }}小工具。</div>
      </div>
    </section>

    <ThemeEditor v-model="editorVisible" :theme="editingTheme" @changed="refreshThemes" />

    <MediaPicker ref="imagePicker" v-model="imagePickerId" title="选择主题图片" @selected="onImageSelected" />

    <el-drawer
      v-model="marketOpen"
      title="主题市场"
      :size="isNarrow ? '100%' : '560px'"
      class="theme-market-drawer"
    >
      <div class="market-head">
        <p class="muted">清单来自「主题市场清单 URL」设置；安装后即可在上方主题列表启用。</p>
        <el-button size="small" :loading="marketLoading" @click="loadMarket">{{ t('common.refresh') }}</el-button>
      </div>

      <div v-loading="marketLoading" class="market-list">
        <article v-for="item in marketItems" :key="item.id" class="market-item">
          <div class="market-top">
            <strong>{{ item.name }}</strong>
            <span class="market-ver">v{{ item.version }}</span>
            <span v-if="item.installed" class="market-tag">
              已安装{{ item.installed_version ? ` v${item.installed_version}` : '' }}
            </span>
            <span class="market-tag">★ {{ themeRating(item.id) }}</span>
            <span v-if="item.has_update" class="market-tag market-tag--warn">可更新</span>
          </div>
          <p class="market-author">作者：{{ item.author || '—' }}</p>
          <p class="market-desc">{{ item.description || '暂无描述' }}</p>
          <p class="market-sha">SHA-256：<code>{{ item.sha256 || '—' }}</code></p>
          <div class="market-actions">
            <el-button
              v-if="!item.installed"
              size="small"
              type="primary"
              :loading="marketBusy === item.id"
              @click="installMarketTheme(item)"
            >{{ t('common.install') }}</el-button>
            <el-button
              v-else-if="item.has_update"
              size="small"
              type="warning"
              :loading="marketBusy === item.id"
              @click="installMarketTheme(item)"
            >
              更新到 v{{ item.version }}
            </el-button>
            <span v-else class="muted">已是最新版本</span>
            <el-button
              v-if="item.installed && item.backups > 0"
              size="small"
              :loading="marketBusy === item.id"
              @click="rollbackMarketTheme(item)"
            >
              回滚到上一备份
            </el-button>
          </div>
        </article>

        <EmptyState
          v-if="!marketLoading && !marketItems.length"
          title="主题市场暂时为空"
          description="检查「主题市场清单 URL」设置，或稍后重试。"
        />
      </div>
    </el-drawer>
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onBeforeUnmount, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import MediaPicker from '../components/MediaPicker.vue'
import ThemeEditor from '../components/ThemeEditor.vue'
import api from '../api'
import { session } from '../session'

const loading = ref(true)
const themes = ref([])
const settings = ref({})
const themeValues = reactive({})
const menus = reactive({ primary: [], footer: [] })
const activating = ref('')
const savingTheme = ref(false)
const savingMenus = ref(false)
const shotErrors = reactive({})
const themeSaveBlocked = ref(false)
const imagePicker = ref(null)
const imagePickerId = ref('')
const imageFieldKey = ref('')
const customCss = ref('')
const customJs = ref('')
const savingCustom = ref(false)
const installingTheme = ref(false)
const themeFileInput = ref(null)
const editingTheme = ref(null)
const editorVisible = ref(false)
const CUSTOM_LIMIT = 60000
const THEME_PACKAGE_LIMIT = 20 * 1024 * 1024

/* ---- 主题市场 ---- */
const isNarrow = ref(typeof window !== 'undefined' && window.innerWidth <= 720)
const marketOpen = ref(false)
const marketItems = ref([])
const marketLoading = ref(false)
const marketBusy = ref('')
const themeRatings = ref({})

function themeRating(id) {
  const r = themeRatings.value[id]
  return r && r.count ? r.average.toFixed(1) + ' (' + r.count + ')' : '暂无评分'
}

function themeMine(id) {
  const r = themeRatings.value[id]
  return (r && r.mine) || 0
}

async function rateTheme(theme, score) {
  if (!score) return
  try {
    const data = await api.post('/market/ratings', { kind: 'theme', target_id: theme.id, score })
    if (data && data.summary) {
      themeRatings.value = { ...themeRatings.value, [theme.id]: data.summary }
    }
    ElMessage.success('评分已保存')
  } catch {
    /* api 已提示 */
  }
}

async function loadThemeRatings() {
  try {
    const d = await api.get('/market/ratings?kind=theme')
    themeRatings.value = (d && d.items) || {}
  } catch (e) { /* ignore */ }
}
const marketLoaded = ref(false)

/* ---- 页脚 / 侧栏小工具 ---- */
const WIDGET_AREAS = [
  { key: 'footer', label: '页脚' },
  { key: 'sidebar', label: '侧栏' }
]
const WIDGET_TYPES = [
  { value: 'text', label: '文字' },
  { value: 'links', label: '链接' },
  { value: 'recent', label: '最近文章' },
  { value: 'tags', label: '标签云' }
]
const widgets = reactive({ footer: [], sidebar: [] })
const widgetsLoading = ref(false)
const savingWidgets = ref(false)

const activeTheme = computed(() => themes.value.find((t) => t.active) || null)

function openSite() {
  window.open(session.site.url || location.origin, '_blank', 'noopener')
}

function normalizeValue(value) {
  if (value === true) return '1'
  if (value === false) return '0'
  return value == null ? '' : String(value)
}

function buildThemeValues(theme) {
  Object.keys(themeValues).forEach((key) => delete themeValues[key])
  if (!theme) return
  let stored = {}
  try {
    const raw = settings.value[`theme.${theme.id}.settings`]
    if (raw) stored = JSON.parse(raw)
  } catch {
    stored = {}
  }
  ;(theme.settings || []).forEach((field) => {
    themeValues[field.key] = normalizeValue(
      Object.prototype.hasOwnProperty.call(stored, field.key) ? stored[field.key] : field.default
    )
  })
}

async function load() {
  loading.value = true
  try {
    const data = await api.get('/settings')
    settings.value = (data && data.settings) || {}
    themes.value = (data && data.themes) || []
    const dataMenus = (data && data.menus) || {}
    menus.primary = Array.isArray(dataMenus.primary) ? dataMenus.primary.map((m) => ({ ...m })) : []
    menus.footer = Array.isArray(dataMenus.footer) ? dataMenus.footer.map((m) => ({ ...m })) : []
    customCss.value = settings.value['theme.custom_css'] || ''
    customJs.value = settings.value['theme.custom_js'] || ''
    buildThemeValues(activeTheme.value)
  } catch {
    themes.value = []
  } finally {
    loading.value = false
  }
}

function pickThemePackage() {
  if (installingTheme.value) return
  themeFileInput.value?.click()
}

/** 优先后端返回的 message（兼容 {error, message} 与 {error:{message}} 两种形状）。 */
function themeInstallError(err) {
  if (err && err.status === 409) return '主题已安装，请先删除同名主题'
  const data = err && err.data
  const message =
    data && typeof data === 'object'
      ? (typeof data.message === 'string' && data.message) ||
        (data.error && typeof data.error === 'object' && data.error.message)
      : ''
  return message || (err && err.message) || '主题安装失败'
}

async function installTheme(event) {
  const file = event.target.files && event.target.files[0]
  event.target.value = ''
  if (!file) return
  if (!file.name.toLowerCase().endsWith('.zip')) {
    ElMessage.warning('请选择 .zip 格式的主题包')
    return
  }
  if (file.size > THEME_PACKAGE_LIMIT) {
    ElMessage.warning('主题包不能超过 20 MB')
    return
  }
  installingTheme.value = true
  try {
    const form = new FormData()
    form.append('file', file)
    const data = await api.upload('/themes/install', form, { silent: true })
    const installed = data && data.installed
    ElMessage.success(installed ? `已安装主题 ${installed}` : '主题已安装')
    await load()
  } catch (err) {
    ElMessage.error(themeInstallError(err))
  } finally {
    installingTheme.value = false
  }
}

async function activate(theme) {
  try {
    await ElMessageBox.confirm(
      `启用主题「${theme.name}」？前台会立即使用这套主题，原主题的设置不会丢失。`,
      '启用主题',
      { confirmButtonText: '启用', cancelButtonText: '取消', type: 'info' }
    )
  } catch {
    return
  }
  activating.value = theme.id
  try {
    await api.post(`/themes/${theme.id}/activate`)
    ElMessage.success('主题已启用')
    await load()
  } catch {
    /* api 已提示 */
  } finally {
    activating.value = ''
  }
}

/** 打开主题文件抽屉：当前主题与未启用主题都可编辑。 */
function exportTheme(theme) {
  window.open(`/api/v1/themes/${theme.id}/export`, '_blank')
}

async function previewTheme(theme) {
  try {
    await api.get(`/themes/${theme.id}/preview`, { silent: true })
    window.open('/?preview=1', '_blank')
  } catch (e) {
    ElMessage.error(e && e.message ? e.message : '预览失败')
  }
}

async function checkThemeI18n(theme) {
  try {
    const data = await api.get(`/themes/${theme.id}/i18n-check`, { silent: true })
    if (!data || !data.total_cjk) {
      ElMessage.success('未发现硬编码中文文案')
      return
    }
    const lines = []
    ;(data.files || []).slice(0, 8).forEach((f) => {
      lines.push(`[${f.path}] ${f.count} 处`)
      ;(f.lines || []).slice(0, 4).forEach((l) => {
        lines.push(`  第 ${l.line} 行: ${String(l.text || '').slice(0, 90)}`)
      })
    })
    if ((data.files || []).length > 8) lines.push(`…共 ${data.files.length} 个文件`)
    await ElMessageBox.alert(
      `发现 ${data.total_cjk} 处可见中文文案（检查了 ${data.checked_files} 个模板文件）：\n${lines.join('\n')}\n\n提示：品牌名/必要文案可保留，其余建议改用 {{ .T }} 字典键，站点语言切换时即可翻译。`,
      '主题文案国际化检查',
      { confirmButtonText: '知道了' }
    )
  } catch (e) {
    ElMessage.error(e && e.message ? e.message : '检查失败')
  }
}

function openThemeEditor(theme) {
  editingTheme.value = theme
  editorVisible.value = true
}

/** 只刷新主题列表，避免覆盖页面上尚未保存的菜单 / 设置编辑。 */
async function refreshThemes() {
  try {
    const data = await api.get('/settings', { silent: true })
    if (data && Array.isArray(data.themes)) themes.value = data.themes
  } catch {
    /* 静默：保存主题文件本身已经提示过结果 */
  }
}

async function saveThemeSettings() {
  if (!activeTheme.value) return
  const payload = {}
  ;(activeTheme.value.settings || []).forEach((field) => {
    payload[field.key] = normalizeValue(themeValues[field.key])
  })
  savingTheme.value = true
  themeSaveBlocked.value = false
  try {
    await api.put(
      '/settings',
      { settings: { [`theme.${activeTheme.value.id}.settings`]: JSON.stringify(payload) } },
      { silent: true }
    )
    ElMessage.success('主题设置已保存')
  } catch (err) {
    if (err && (err.code === 'no_valid_settings' || err.status === 400)) {
      themeSaveBlocked.value = true
      ElMessage.warning('后端暂未允许写入主题设置，本次修改未保存')
    } else {
      ElMessage.error((err && err.message) || '主题设置保存失败')
    }
  } finally {
    savingTheme.value = false
  }
}

async function saveCustom() {
  if (customCss.value.length > CUSTOM_LIMIT || customJs.value.length > CUSTOM_LIMIT) {
    ElMessage.warning(`CSS 与 JS 都不能超过 ${CUSTOM_LIMIT} 个字符`)
    return
  }
  savingCustom.value = true
  try {
    await api.put('/settings', {
      settings: {
        'theme.custom_css': customCss.value,
        'theme.custom_js': customJs.value
      }
    })
    ElMessage.success('自定义代码已保存')
  } catch {
    /* api 已提示 */
  } finally {
    savingCustom.value = false
  }
}

function addMenu(group) {
  menus[group].push({ label: '', url: '/' })
}

function moveMenu(group, index, delta) {
  const list = menus[group]
  const target = index + delta
  if (target < 0 || target >= list.length) return
  const [item] = list.splice(index, 1)
  list.splice(target, 0, item)
}

function validUrl(url) {
  const u = (url || '').trim()
  return (
    (u.startsWith('/') && !u.startsWith('//')) ||
    u.startsWith('https://') ||
    u.startsWith('http://') ||
    u.startsWith('mailto:')
  )
}

async function saveMenus() {
  for (const group of ['primary', 'footer']) {
    for (const row of menus[group]) {
      if (!row.label.trim() || !row.url.trim()) {
        ElMessage.warning('菜单项的名称与链接都不能为空')
        return
      }
      if (!validUrl(row.url)) {
        ElMessage.warning(`链接「${row.url}」格式不正确，需以 /、http(s):// 或 mailto: 开头`)
        return
      }
    }
  }
  savingMenus.value = true
  try {
    await api.put('/menus', {
      primary: menus.primary.map((m) => ({ label: m.label.trim(), url: m.url.trim() })),
      footer: menus.footer.map((m) => ({ label: m.label.trim(), url: m.url.trim() }))
    })
    ElMessage.success('导航菜单已保存')
  } catch {
    /* api 已提示 */
  } finally {
    savingMenus.value = false
  }
}

function openImagePicker(field) {
  imageFieldKey.value = field.key
  imagePicker.value?.open()
}

function onImageSelected(media) {
  if (!media || !imageFieldKey.value) return
  themeValues[imageFieldKey.value] = media.url
}

/* ---------------- 主题市场 ---------------- */
function openMarket() {
  marketOpen.value = true
  if (!marketLoaded.value) loadMarket()
}

async function loadMarket() {
  loadThemeRatings()
  marketLoading.value = true
  try {
    const data = await api.get('/themes/market')
    marketItems.value = Array.isArray(data && data.items) ? data.items : []
    marketLoaded.value = true
  } catch {
    marketItems.value = []
  } finally {
    marketLoading.value = false
  }
}

async function installMarketTheme(item) {
  if (!item || !item.id || marketBusy.value) return
  marketBusy.value = item.id
  try {
    const data = await api.post(`/themes/market/${item.id}`)
    const version = data && data.version ? ` v${data.version}` : ''
    const verb = data && data.mode === 'update' ? '已更新' : '已安装'
    ElMessage.success(`${verb}主题「${item.name}」${version}`)
    await refreshThemes()
    await loadMarket()
  } catch {
    /* api 已提示 */
  } finally {
    marketBusy.value = ''
  }
}

async function rollbackMarketTheme(item) {
  if (!item || !item.id || marketBusy.value) return
  try {
    await ElMessageBox.confirm(
      `确定把主题「${item.name}」回滚到最近一次备份？当前主题文件会被替换。`,
      '回滚主题',
      { confirmButtonText: '回滚', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  marketBusy.value = item.id
  try {
    const data = await api.post(`/themes/market/${item.id}/rollback`, {})
    ElMessage.success(`已回滚到备份 ${data && data.backup ? data.backup : ''}`.trim())
    await refreshThemes()
    await loadMarket()
  } catch {
    /* api 已提示 */
  } finally {
    marketBusy.value = ''
  }
}

/* ---------------- 小工具 ---------------- */
function blankWidget(type = 'text') {
  return { type, title: '', text: '', links: [], limit: 5 }
}

function normalizeWidget(raw) {
  const type = ['text', 'links', 'recent', 'tags'].includes(raw && raw.type) ? raw.type : 'text'
  const limit = Number(raw && raw.limit)
  return {
    type,
    title: String((raw && raw.title) || ''),
    text: String((raw && raw.text) || ''),
    links: Array.isArray(raw && raw.links)
      ? raw.links.map((link) => ({
          label: String((link && link.label) || ''),
          url: String((link && link.url) || '')
        }))
      : [],
    limit: Number.isFinite(limit) ? Math.min(20, Math.max(1, limit)) : 5
  }
}

async function loadWidgets() {
  widgetsLoading.value = true
  try {
    const data = await api.get('/widgets')
    ;['footer', 'sidebar'].forEach((key) => {
      const list = data && Array.isArray(data[key]) ? data[key] : []
      widgets[key] = list.map(normalizeWidget)
    })
  } catch {
    /* api 已提示；保留空列表 */
  } finally {
    widgetsLoading.value = false
  }
}

function addWidget(area) {
  widgets[area].push(blankWidget())
}

function removeWidget(area, index) {
  widgets[area].splice(index, 1)
}

function onWidgetTypeChange(widget) {
  if (widget.type === 'links' && !widget.links.length) {
    widget.links.push({ label: '', url: '' })
  }
  if ((widget.type === 'recent' || widget.type === 'tags') && !widget.limit) {
    widget.limit = 5
  }
}

function cleanWidget(widget) {
  const base = { type: widget.type, title: (widget.title || '').trim() }
  if (widget.type === 'text') base.text = widget.text || ''
  if (widget.type === 'links') {
    base.links = (widget.links || [])
      .map((link) => ({ label: (link.label || '').trim(), url: (link.url || '').trim() }))
      .filter((link) => link.label && link.url)
  }
  if (widget.type === 'recent' || widget.type === 'tags') {
    base.limit = Number(widget.limit) || 5
  }
  return base
}

async function saveWidgets() {
  for (const area of ['footer', 'sidebar']) {
    for (const widget of widgets[area]) {
      if (widget.type === 'links') {
        const bad = (widget.links || []).some(
          (link) => (link.label && !link.url) || (!link.label && link.url)
        )
        if (bad) {
          ElMessage.warning('链接需要同时填写名称和地址')
          return
        }
      }
    }
  }
  savingWidgets.value = true
  try {
    const payload = {
      footer: widgets.footer.map(cleanWidget),
      sidebar: widgets.sidebar.map(cleanWidget)
    }
    await api.put('/widgets', payload)
    ElMessage.success('小工具已保存')
  } catch {
    /* api 已提示 */
  } finally {
    savingWidgets.value = false
  }
}

function updateNarrow() {
  isNarrow.value = window.innerWidth <= 720
}

onMounted(() => {
  load()
  loadThemeRatings()
  loadWidgets()
  updateNarrow()
  window.addEventListener('resize', updateNarrow)
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', updateNarrow)
})
</script>

<style scoped>
.kp-section {
  margin-bottom: 30px;
}

.theme-rating {
  display: flex;
  align-items: center;
  gap: 8px;
  margin: 6px 0;
}

.rating-text {
  font-size: 12px;
  color: var(--kp-muted, #6b7280);
}

.section-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 12px;
  flex-wrap: wrap;
}

.section-head h2 {
  margin: 0;
  font-size: 15px;
  color: #1f2340;
}

.section-head p {
  margin: 4px 0 0;
  font-size: 12px;
  color: var(--kp-muted, #6b7280);
}

.theme-head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.theme-skeleton {
  overflow: hidden;
}

.sk-shot {
  aspect-ratio: 16 / 10;
  background: linear-gradient(90deg, #f2f3f9 25%, #fafaff 37%, #f2f3f9 63%);
  background-size: 400% 100%;
  animation: tsk 1.4s ease infinite;
}

.sk-body {
  padding: 12px;
  display: grid;
  gap: 8px;
}

.sk-line {
  height: 10px;
  border-radius: 6px;
  background: #f2f3f9;
}

.sk-line.short {
  width: 55%;
}

@keyframes tsk {
  0% {
    background-position: 100% 50%;
  }
  100% {
    background-position: 0 50%;
  }
}

.theme-card.is-active {
  border-color: rgba(79, 70, 229, 0.45);
  box-shadow: 0 0 0 3px rgba(79, 70, 229, 0.08);
}

.theme-foot-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  flex-wrap: wrap;
}

.active-text {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11.5px;
  font-weight: 600;
  color: #4f46e5;
}

.settings-card {
  padding: 4px 22px;
}

.settings-empty {
  padding: 30px 0;
  text-align: center;
  color: var(--kp-muted, #6b7280);
  font-size: 12.5px;
}

.settings-empty .el-icon {
  color: #c7c9d9;
  margin-bottom: 8px;
}

.settings-empty p {
  margin: 0;
}

.color-control {
  display: flex;
  align-items: center;
  gap: 10px;
}

.image-control {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  align-items: center;
}

.image-control .el-input {
  flex: 1;
  min-width: 200px;
}

.image-preview {
  width: 100%;
  margin-top: 4px;
}

.image-preview img {
  max-height: 120px;
  max-width: 220px;
  border-radius: 10px;
  border: 1px solid #eef0f7;
  object-fit: cover;
}

.theme-note {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-top: 10px;
  padding: 10px 14px;
  border-radius: 10px;
  background: #fffbeb;
  border: 1px solid #fde68a;
  color: #92400e;
  font-size: 12px;
  line-height: 1.6;
}

.theme-note code {
  font-family: var(--kp-mono, ui-monospace, monospace);
  background: rgba(146, 64, 14, 0.08);
  padding: 1px 4px;
  border-radius: 4px;
}

.custom-code-card {
  padding: 16px 18px;
}

.code-note {
  margin-bottom: 14px;
}

.code-note :deep(.el-alert__title),
.code-note :deep(.el-alert__description) {
  color: #92400e;
}

.code-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 16px;
}

.code-field {
  min-width: 0;
}

.code-input :deep(.el-textarea__inner) {
  font-family: var(--kp-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 12px;
  line-height: 1.65;
}

.menu-groups {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 16px;
}

.menu-group {
  padding: 18px;
}

.menu-group-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 12px;
}

.menu-group-head h3 {
  margin: 0;
  font-size: 13.5px;
  color: #1f2340;
}

.menu-group-head p {
  margin: 3px 0 0;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
}

.menu-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.menu-empty {
  padding: 18px 0;
  text-align: center;
  font-size: 12px;
  color: var(--kp-muted, #6b7280);
  border: 1px dashed #e6e8f0;
  border-radius: 10px;
}

.quick-links {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 14px;
}

.quick-link {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 16px 18px;
  transition: border-color 0.15s ease, transform 0.15s ease;
}

.quick-link:hover {
  border-color: #c7d2fe;
  transform: translateY(-1px);
}

.ql-icon {
  width: 38px;
  height: 38px;
  border-radius: 11px;
  display: grid;
  place-items: center;
  background: #eef2ff;
  color: #4338ca;
  flex: none;
}

.quick-link > div {
  min-width: 0;
  flex: 1;
}

.quick-link strong {
  font-size: 12.5px;
  color: #1f2340;
}

.quick-link p {
  margin: 3px 0 0;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ql-arrow {
  color: #c7c9d9;
  flex: none;
}

/* ---- 主题市场 ---- */
.theme-market-drawer :deep(.el-drawer__body) {
  padding: 16px 18px;
}

.market-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 12px;
}

.market-head p {
  margin: 0;
  font-size: 12px;
  line-height: 1.5;
}

.market-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
  min-height: 140px;
}

.market-item {
  border: 1px solid var(--kp-line);
  border-radius: 12px;
  padding: 12px 14px;
  background: var(--kp-card);
}

.market-top {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.market-top strong {
  font-size: 13.5px;
  color: var(--kp-ink);
}

.market-ver {
  font-family: var(--kp-mono);
  font-size: 11.5px;
  color: var(--kp-muted);
}

.market-tag {
  padding: 1px 7px;
  border-radius: 999px;
  background: #eef2ff;
  color: #4338ca;
  font-size: 11px;
}

.market-tag--warn {
  background: #fff1e6;
  color: #c2410c;
}

.market-author {
  margin: 6px 0 0;
  font-size: 12px;
  color: var(--kp-muted);
}

.market-desc {
  margin: 4px 0 0;
  font-size: 12.5px;
  line-height: 1.55;
  color: var(--kp-ink-soft);
}

.market-sha {
  margin: 6px 0 0;
  font-size: 11px;
  color: var(--kp-muted);
  overflow-wrap: anywhere;
}

.market-sha code {
  font-family: var(--kp-mono);
  font-size: 10.5px;
}

.market-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 10px;
}

/* ---- 页脚小工具 ---- */
.widget-area {
  padding: 14px 16px;
  margin-bottom: 14px;
}

.widget-area-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 10px;
}

.widget-area-head h3 {
  margin: 0;
  font-size: 14px;
  color: var(--kp-ink);
}

.widget-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.widget-item {
  display: flex;
  flex-direction: column;
  gap: 8px;
  padding: 10px 12px;
  border: 1px solid var(--kp-line-soft);
  border-radius: 10px;
  background: var(--kp-page);
}

.widget-row {
  display: flex;
  align-items: center;
  gap: 8px;
}

.widget-type {
  width: 120px;
  flex: none;
}

.widget-title {
  flex: 1;
  min-width: 0;
}

.widget-links {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.widget-link-row {
  display: flex;
  align-items: center;
  gap: 6px;
}

.widget-link-row .el-input {
  flex: 1;
  min-width: 0;
}

.widget-limit {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12px;
  color: var(--kp-muted);
}

@media (max-width: 900px) {
  .menu-groups,
  .quick-links,
  .code-grid {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 720px) {
  .widget-row {
    flex-wrap: wrap;
  }

  .widget-type {
    width: 100%;
  }

  .widget-title {
    flex: 1 1 100%;
  }

  .widget-link-row {
    flex-wrap: wrap;
  }

  .widget-link-row .el-input {
    flex: 1 1 100%;
  }

  .theme-market-drawer :deep(.el-drawer__body) {
    padding: 12px;
  }

  .theme-head-actions {
    width: 100%;
    justify-content: flex-start;
  }
}
</style>
