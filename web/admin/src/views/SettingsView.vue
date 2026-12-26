<template>
  <div>
    <PageHeader :title="t('page.settings.title')" :description="t('page.settings.subtitle')">
      <el-button @click="openSite">
        <el-icon><TopRight /></el-icon>
        {{ t('settings.visitSite') }}
      </el-button>
    </PageHeader>

    <div v-if="loading" class="settings-layout">
      <div class="settings-nav kp-card">
        <div v-for="n in 7" :key="n" class="nav-skeleton"></div>
      </div>
      <div class="settings-section kp-card">
        <div class="head-skeleton"></div>
        <div v-for="n in 5" :key="n" class="field-skeleton">
          <div class="fs-label"></div>
          <div class="fs-input"></div>
        </div>
      </div>
    </div>

    <div v-else class="settings-layout">
      <aside class="settings-nav kp-card">
        <button
          v-for="group in GROUPS"
          :key="group.key"
          type="button"
          class="settings-nav-item"
          :class="{ active: activeTab === group.key }"
          @click="selectTab(group.key)"
        >
          <el-icon><component :is="group.icon" /></el-icon>
          <span class="nav-label">{{ t(group.labelKey) }}</span>
          <span v-if="groupDirtyCount(group)" class="dirty-count">
            {{ groupDirtyCount(group) }}
          </span>
        </button>
      </aside>

      <div class="settings-pane">
        <section class="settings-section kp-card">
          <div class="settings-section-head">
            <h2>{{ t(currentGroup.labelKey) }}</h2>
            <p>{{ t(currentGroup.descKey) }}</p>
          </div>

          <div v-if="activeTab === 'footer'" class="footer-preview-wrap">
            <div class="preview-label">
              <span>页脚实时预览</span>
              <small>保存后应用到前台</small>
            </div>
            <div class="footer-preview">
              <div class="fp-bar">
                <i></i><i></i><i></i>
                <span class="fp-url">{{ previewHost }}</span>
              </div>
              <div class="fp-body">
                <div class="fp-site">{{ form['site.title'] || 'Kernpad' }}</div>
                <div class="fp-line">{{ previewFooterText }}</div>
                <div v-if="previewBeian" class="fp-line beian">{{ previewBeian }}</div>
                <div class="fp-links">
                  <span>隐私政策</span>
                  <span>RSS</span>
                </div>
              </div>
            </div>
          </div>

          <div class="settings-fields">
            <SettingsField
              v-for="field in visibleFields"
              :key="field.key"
              :field="field"
              v-model="form[field.key]"
              @pick-image="pickImage(field)"
            />
          </div>

          <WorkflowBuilder
            v-if="activeTab === 'workflow'"
            v-model="form['workflow.steps']"
          />

          <div v-if="activeTab === 'seo'" class="settings-extra redirects-block">
            <div class="extra-head">
              <div>
                <h3>重定向规则</h3>
                <p>把旧链接永久跳转到新地址；支持站内路径与完整 URL。</p>
              </div>
              <el-button size="small" @click="addRedirect">
                <el-icon><Plus /></el-icon>
                添加规则
              </el-button>
            </div>
            <div v-if="redirects.length" class="redirect-list">
              <div v-for="(row, index) in redirects" :key="index" class="redirect-row">
                <el-input v-model="row.from" placeholder="旧路径，如 /old-post" />
                <el-icon class="arrow"><Right /></el-icon>
                <el-input v-model="row.to" placeholder="新地址，如 /posts/new-post" />
                <el-button link type="danger" :title="t('common.delete')" @click="redirects.splice(index, 1)">
                  <el-icon><Delete /></el-icon>
                </el-button>
              </div>
            </div>
            <div v-else class="redirect-empty">还没有重定向规则。</div>
            <div class="sf-hint">
              规则以 JSON 保存在 <code>seo.redirects</code>，最多建议 200 条。
            </div>
          </div>

          <div v-if="activeTab === 'performance'" class="settings-extra cache-action">
            <div>
              <h3>清理缓存</h3>
              <p>清空页面 HTML 与对象缓存；不会删除文章或媒体文件。</p>
            </div>
            <el-button :loading="clearingCache" @click="clearCache">清理缓存</el-button>
          </div>

          <div v-if="activeTab === 'mail'" class="settings-extra note-extra">
            <el-icon><InfoFilled /></el-icon>
            <p>
              邮件功能依赖站点服务器的 SMTP 出口。保存后可到「通知与邮件」发一封测试邮件；
              若服务器限制 25 端口，建议使用 465（SSL）或 587（STARTTLS）。
            </p>
          </div>

          <div v-if="activeTab === 'privacy'" class="settings-extra note-extra">
            <el-icon><InfoFilled /></el-icon>
            <p>
              隐私政策页面位于 <code>/privacy</code>。正文留空时使用内置默认隐私政策；
              开启 Cookie 同意提示条后，前台会在访客首次访问时展示提示条，访客接受后不再重复提示。
            </p>
          </div>

          <div v-if="activeTab === 'integrations'" class="settings-extra note-extra">
            <el-icon><InfoFilled /></el-icon>
            <p>
              统计脚本会注入前台页面底部。若使用自建统计，建议填写完整脚本地址，
              不要粘贴来源不明的第三方脚本。
            </p>
          </div>

          <section v-if="activeTab === 'integrations'" class="storage-card">
            <div class="storage-head">
              <div>
                <h3>对象存储（S3 兼容直传）</h3>
                <p>
                  浏览器用预签名 URL 直接 PUT 到桶，服务端不过流量；桶需允许公开读或配置 CDN 前缀；
                  secret 只存服务端设置。私有桶会关闭浏览器直传后的公开 URL，改由站点代理签名跳转。
                </p>
              </div>
              <div class="storage-head-actions">
                <el-tag :type="storageTag.type" round effect="light">{{ storageTag.text }}</el-tag>
                <el-button size="small" @click="openStorageGuide">
                  <el-icon><Guide /></el-icon>
                  回源配置向导
                </el-button>
              </div>
            </div>

            <div class="settings-fields">
              <SettingsField
                v-for="field in STORAGE_FIELDS"
                :key="field.key"
                :field="field"
                v-model="form[field.key]"
              />
            </div>

            <div class="sf-hint storage-hint">
              保存后到「媒体库」上传即走直传。预签名只对单个文件、单次上传有效，过期需重新发起。
            </div>
          </section>

          <div v-if="activeTab === 'admin'" class="settings-extra note-extra">
            <el-icon><InfoFilled /></el-icon>
            <p>
              后台偏好保存在站点设置中，换一台电脑登录也会保留；浏览器本地还会记住侧栏折叠状态。
            </p>
          </div>
        </section>

        <div class="save-bar settings-save-bar">
          <span v-if="dirty" class="dirty-dot"></span>
          <div class="sb-text">
            <strong>{{ dirty ? t('settings.dirty') : t('settings.synced') }}</strong>
            <span>{{ dirty ? t('settings.pending', { count: changedCount }) : t('settings.allSaved') }}</span>
          </div>
          <div class="sb-actions">
            <el-button :disabled="!dirty || saving" @click="reset">{{ t('settings.discard') }}</el-button>
            <el-button :disabled="!canWrite" @click="rotateSettingsKey">轮换加密密钥</el-button>
            <el-button
              type="primary"
              :loading="saving"
              :disabled="!dirty || !canWrite"
              @click="save"
            >
              {{ t('settings.save') }}
            </el-button>
          </div>
        </div>
      </div>
    </div>

    <el-dialog
      v-model="guideVisible"
      title="回源配置向导"
      width="min(680px, 94vw)"
      @closed="resetGuide"
    >
      <div v-loading="guideLoading" class="guide-body">
        <template v-if="guide">
          <div class="guide-meta">
            <div class="guide-meta-row">
              <span class="guide-key">存储模式</span>
              <el-tag :type="guideModeTag" round effect="light">{{ guideModeText }}</el-tag>
            </div>
            <div class="guide-meta-row">
              <span class="guide-key">回源地址</span>
              <code class="guide-origin">{{ guide.origin || '—' }}</code>
            </div>
          </div>

          <section v-if="guideNotes.length" class="guide-section">
            <h4>部署说明</h4>
            <ul class="guide-list">
              <li v-for="(note, index) in guideNotes" :key="index">{{ note }}</li>
            </ul>
          </section>

          <section v-if="guide.nginx" class="guide-section">
            <h4>Nginx 配置</h4>
            <pre class="guide-pre">{{ guide.nginx }}</pre>
          </section>

          <section v-if="guideCacheRules.length" class="guide-section">
            <h4>缓存规则</h4>
            <ul class="guide-list">
              <li v-for="(rule, index) in guideCacheRules" :key="index">{{ rule }}</li>
            </ul>
          </section>

          <div v-if="!guideNotes.length && !guide.nginx && !guideCacheRules.length" class="guide-empty">
            暂无可用的回源配置。
          </div>
        </template>

        <div v-else-if="!guideLoading" class="guide-empty">
          未能加载回源配置，请稍后重试。
        </div>
      </div>

      <template #footer>
        <el-button @click="guideVisible = false">{{ t('common.close') }}</el-button>
        <el-button type="primary" :disabled="!guide || !guide.nginx" @click="copyGuideNginx">
          复制配置
        </el-button>
      </template>
    </el-dialog>

    <MediaPicker ref="mediaPicker" v-model="mediaId" title="选择图片" @selected="onMediaSelected" />
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import MediaPicker from '../components/MediaPicker.vue'
import SettingsField from '../components/SettingsField.vue'
import WorkflowBuilder from '../components/WorkflowBuilder.vue'
import api from '../api'
import { resetStorageDriver } from '../media-upload'
import { can, session } from '../session'

const GROUPS = [
  {
    key: 'general',
    labelKey: 'settings.group.general',
    icon: 'Setting',
    descKey: 'settings.group.general.desc',
    fields: [
      {
        key: 'site.title',
        label: '站点名称',
        type: 'text',
        required: true,
        placeholder: 'Kernpad',
        hint: '显示在浏览器标题、页头与分享卡片中。'
      },
      { key: 'site.tagline', label: '副标题', type: 'text', placeholder: '把想法，写成世界。' },
      { key: 'site.url', label: '站点地址', type: 'text', placeholder: 'https://example.com', hint: '用于生成绝对链接与 RSS；留空则使用当前访问域名。' },
      {
        key: 'site.description',
        label: '站点描述',
        type: 'textarea',
        placeholder: '一句话介绍这个站点，会用于 SEO 描述。'
      },
      { key: 'site.logo', label: '站点标志', type: 'image', hint: '建议使用透明背景的 PNG 或 SVG，高度 64–128px。' },
      { key: 'site.favicon', label: '浏览器图标', type: 'image', hint: '建议 32×32 或 180×180 的 PNG / ICO。' },
      {
        key: 'site.language',
        label: '站点语言',
        type: 'select',
        default: 'zh-CN',
        options: [
          { label: '简体中文', value: 'zh-CN' },
          { label: '繁體中文', value: 'zh-TW' },
          { label: 'English', value: 'en-US' },
          { label: '日本語', value: 'ja-JP' },
          { label: '한국어', value: 'ko-KR' }
        ]
      },
      {
        key: 'site.timezone',
        label: '时区',
        type: 'select',
        default: 'Asia/Shanghai',
        options: [
          { label: '中国标准时间 (Asia/Shanghai)', value: 'Asia/Shanghai' },
          { label: '日本标准时间 (Asia/Tokyo)', value: 'Asia/Tokyo' },
          { label: '新加坡时间 (Asia/Singapore)', value: 'Asia/Singapore' },
          { label: 'UTC', value: 'UTC' },
          { label: '伦敦 (Europe/London)', value: 'Europe/London' },
          { label: '纽约 (America/New_York)', value: 'America/New_York' }
        ]
      },
      {
        key: 'site.posts_per_page',
        label: '每页文章数',
        type: 'number',
        default: '10',
        min: 1,
        max: 100
      }
    ]
  },
  {
    key: 'seo',
    labelKey: 'settings.group.seo',
    icon: 'Search',
    descKey: 'settings.group.seo.desc',
    fields: [
      {
        key: 'seo.title_template',
        label: '标题模板',
        type: 'text',
        default: '{title} · {site}',
        hint: '可用占位符：<code>{title}</code> 文章标题、<code>{site}</code> 站点名称。'
      },
      {
        key: 'seo.description',
        label: '默认描述',
        type: 'textarea',
        placeholder: '当一个页面没有单独填写描述时使用。'
      },
      {
        key: 'seo.keywords',
        label: '关键词',
        type: 'text',
        placeholder: '写作, 博客, 独立站点'
      },
      {
        key: 'seo.robots',
        label: 'Robots',
        type: 'select',
        default: 'index,follow',
        options: [
          { label: '允许索引、跟随链接', value: 'index,follow' },
          { label: '禁止索引、跟随链接', value: 'noindex,follow' },
          { label: '允许索引、不跟随链接', value: 'index,nofollow' },
          { label: '禁止索引、不跟随链接', value: 'noindex,nofollow' }
        ]
      },
      { key: 'seo.canonical_url', label: 'Canonical 基础地址', type: 'text', placeholder: 'https://example.com' },
      { key: 'seo.sitemap_enabled', label: '生成 Sitemap', type: 'switch', default: '1', hint: '关闭后 /sitemap.xml 将返回 404。' }
    ]
  },
  {
    key: 'mail',
    labelKey: 'settings.group.email',
    icon: 'Message',
    descKey: 'settings.group.email.desc',
    fields: [
      { key: 'mail.enabled', label: '启用邮件', type: 'switch', default: '0' },
      { key: 'mail.host', label: 'SMTP 主机', type: 'text', placeholder: 'smtp.example.com' },
      { key: 'mail.port', label: '端口', type: 'number', default: '587', min: 1, max: 65535 },
      { key: 'mail.username', label: '用户名', type: 'text', placeholder: 'no-reply@example.com' },
      { key: 'mail.password', label: '密码 / 授权码', type: 'password', placeholder: '留空表示不修改' },
      {
        key: 'mail.encryption',
        label: '加密方式',
        type: 'select',
        default: 'starttls',
        options: [
          { label: '不加密', value: 'none' },
          { label: 'STARTTLS', value: 'starttls' },
          { label: 'SSL / TLS', value: 'ssl' }
        ]
      },
      { key: 'mail.from', label: '发件地址', type: 'text', placeholder: 'no-reply@example.com' },
      { key: 'mail.from_name', label: '发件人名称', type: 'text', placeholder: 'Kernpad' },
      { key: 'mail.queue', label: '启用邮件队列', type: 'switch', default: '1', hint: '开启后通知类邮件进入队列异步发送，失败按 1 分钟、5 分钟、15 分钟、1 小时退避重试 5 次。' },
      { key: 'mail.bounce_token', label: '退信/退订回调令牌', type: 'text', default: '', placeholder: '留空则关闭回调接口', hint: '退信地址：/api/v1/mail/bounce/{令牌}?email=用户邮箱；可将邮件服务器退信规则指向该地址。' },
      { key: 'mail.bounce_imap', label: 'IMAP 自动处理退信', type: 'switch', default: '0', hint: '开启后每 3 分钟读取下方 IMAP 收件箱中的退信通知，自动把对应订阅者标记为退信。' },
      { key: 'mail.dkim_domain', label: 'DKIM 域名', type: 'text', default: '', placeholder: 'example.com' },
      { key: 'mail.dkim_selector', label: 'DKIM Selector', type: 'text', default: '', placeholder: 'kernpad' },
      { key: 'mail.dkim_private_key', label: 'DKIM 私钥（PEM）', type: 'textarea', default: '', rows: 3, placeholder: '-----BEGIN PRIVATE KEY-----' },
      { key: 'mailin.enabled', label: '收信转草稿', type: 'switch', default: '0', hint: '开启后每 3 分钟收取未读邮件，导入为草稿。' },
      { key: 'mailin.host', label: 'IMAP 主机', type: 'text', placeholder: 'imap.example.com' },
      { key: 'mailin.port', label: 'IMAP 端口', type: 'number', default: '993', min: 1, max: 65535 },
      { key: 'mailin.username', label: 'IMAP 用户名', type: 'text', placeholder: 'you@example.com' },
      { key: 'mailin.password', label: 'IMAP 密码', type: 'password', placeholder: '留空表示不修改' },
      { key: 'mailin.mailbox', label: '收件箱', type: 'text', default: 'INBOX' },
      { key: 'mailin.tls', label: 'IMAP 使用 TLS', type: 'switch', default: '1' },
      { key: 'comments.notify', label: '新评论邮件提醒', type: 'switch', default: '1', hint: '有新评论时通知站点管理员。' },
      {
        key: 'comments.notify_email',
        label: '新评论邮件提醒',
        type: 'select',
        default: 'off',
        options: [
          { label: '开启', value: 'on' },
          { label: '关闭', value: 'off' }
        ],
        hint: '有评论待审时发邮件给管理员，需要先配置 SMTP。'
      },
      { key: 'comments.moderation', label: '评论先审后发', type: 'switch', default: '1' },
{ key: 'comments.allow_guest', label: '允许游客评论', type: 'switch', default: '1' },
{ key: 'comments.like_require_login', label: '仅登录读者可点赞', type: 'switch', default: '0', hint: '开启后游客点赞/取消点赞需先登录读者账号，防止刷新 IP 刷赞。' },
      { key: 'comments.like_captcha', label: '点赞算术验证码', type: 'switch', default: '1', hint: '开启后点赞/取消点赞会要求回答一道算术题；游客更换 IP 刷赞也会被验证码拦截。关闭后仅保留频率限制。' },
      {
        key: 'comments.captcha',
        label: '评论算术验证码',
        type: 'select',
        default: 'off',
        options: [
          { label: '开启', value: 'on' },
          { label: '关闭', value: 'off' }
        ],
        hint: '开启后访客提交评论需回答一道算术题。'
      },
      { key: 'comments.close_after_days', label: '自动关闭评论', type: 'number', default: '0', min: 0, max: 3650, hint: '文章发布多少天后关闭评论；0 表示永不关闭。' }
    ]
  },
  {
    key: 'performance',
    labelKey: 'settings.group.performance',
    icon: 'Lightning',
    descKey: 'settings.group.performance.desc',
    fields: [
      { key: 'cache.enabled', label: '启用缓存', type: 'switch', default: '1' },
      { key: 'cache.ttl', label: '默认缓存时间', type: 'number', default: '300', min: 0, max: 86400, hint: '单位秒。0 表示不缓存。' },
      { key: 'cache.home_ttl', label: '首页缓存时间', type: 'number', default: '60', min: 0, max: 86400, hint: '单位秒。' },
      { key: 'cache.media_ttl', label: '媒体缓存时间', type: 'number', default: '86400', min: 0, max: 31536000, hint: '单位秒，建议 7 天以上。' },
      { key: 'cache.minify', label: '压缩 HTML', type: 'switch', default: '1' },
{ key: 'cache.gzip', label: '启用 Gzip', type: 'switch', default: '1' },
{ key: 'cache.shared', label: '共享页面缓存（多实例）', type: 'switch', default: '0', hint: '开启后页面缓存存入数据库，多实例共享，需配合共享数据目录/数据库；单实例无需开启。' },
      { key: 'cache.backend', label: '页面缓存后端', type: 'select', default: 'memory', options: [{ label: '内存 / 数据库', value: 'memory' }, { label: 'Redis', value: 'redis' }], hint: '可选 Redis（需开启共享页面缓存并配置地址）。' },
      { key: 'cache.redis_addr', label: 'Redis 地址', type: 'text', default: '', placeholder: '127.0.0.1:6379' },
      { key: 'cache.redis_password', label: 'Redis 密码', type: 'password', default: '' },
      { key: 'cache.redis_db', label: 'Redis DB', type: 'number', default: '0', min: 0, max: 15 },
      { key: 'cache.redis_prefix', label: 'Redis Key 前缀', type: 'text', default: 'kernpad' },
      { key: 'cache.redis_tls', label: 'Redis TLS', type: 'switch', default: '0' },
      { key: 'cache.redis_mode', label: 'Redis 模式', type: 'select', default: 'single', options: [{ label: '单机', value: 'single' }, { label: 'Sentinel 哨兵', value: 'sentinel' }, { label: 'Cluster 集群', value: 'cluster' }], hint: 'Redis Cluster/Sentinel 用于高可用；哨兵模式需填 master 名称和哨兵地址。' },
      { key: 'cache.redis_master_name', label: 'Redis Master 名称', type: 'text', default: '', placeholder: 'mymaster' },
      { key: 'cache.redis_sentinels', label: 'Redis Sentinel 地址', type: 'text', default: '', placeholder: '10.0.0.1:26379,10.0.0.2:26379', hint: '逗号分隔的 sentinel 地址。' },
      { key: 'session.backend', label: '会话缓存后端', type: 'select', default: 'db', options: [{ label: '数据库', value: 'db' }, { label: 'Redis', value: 'redis' }], hint: 'Redis 会话缓存 TTL 最长 60 秒，用于降低数据库压力。' },
    {
      key: 'media.transcode',
      label: '视频转码 720p',
      type: 'switch',
      default: '0',
      hint: '上传视频后调用 ffmpeg 转成 720p H.264 并生成封面；需要服务器已安装 ffmpeg，失败会写入任务错误。'
    }
    ]
  },
  {
    key: 'integrations',
    labelKey: 'settings.group.integrations',
    icon: 'Connection',
    descKey: 'settings.group.integrations.desc',
    fields: [
      {
        key: 'integrations.analytics',
        label: '统计服务',
        type: 'select',
        default: 'none',
        options: [
          { label: '不使用', value: 'none' },
          { label: 'Plausible', value: 'plausible' },
          { label: 'Umami', value: 'umami' },
          { label: 'Google Analytics 4', value: 'ga4' }
        ]
      },
      { key: 'integrations.analytics_id', label: '统计站点 ID', type: 'text', placeholder: 'example.com / G-XXXXXXX' },
      {
        key: 'integrations.analytics_script',
        label: '自定义统计脚本',
        type: 'textarea',
        placeholder: 'https://analytics.example.com/script.js',
        hint: '填写脚本地址，会以 defer 方式注入前台。'
      },
      { key: 'integrations.webhook_url', label: 'Webhook 地址', type: 'text', placeholder: 'https://hooks.example.com/kernpad' },
      { key: 'integrations.webhook_secret', label: 'Webhook 密钥', type: 'password', placeholder: '用于签名请求体' },
      { key: 'integrations.search_console', label: '搜索平台验证码', type: 'text', placeholder: 'google-site-verification 的值' },
    { key: 'notifications.im_channels', label: 'IM 通道（JSON）', type: 'textarea', default: '', rows: 3, placeholder: '[{"type":"wecom","url":"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=..."}]', hint: '支持 wecom / feishu / dingtalk 群机器人；用于新评论待审、安全告警等通知。' },
    { key: 'notifications.im_events', label: 'IM 通知事件', type: 'text', default: 'publish,comment,review,security,backup', hint: '逗号分隔：publish 发布 / comment 新评论 / review 待审核 / security 安全 / backup 备份异常；填 all 表示全部。' },
      { key: 'plugins.auto_update', label: '自动更新插件', type: 'switch', default: '0', hint: '仅更新来自已信任源的插件。' },
      { key: 'plugins.auto_update_hours', label: '更新检查间隔（小时）', type: 'number', default: '6', min: 1, max: 168, hint: '默认 6 小时；范围 1–168。' },
      {
        key: 'ai.enabled',
        label: '启用 AI 写作助手',
        type: 'switch',
        default: '1',
        hint: '启用后文章编辑器出现「AI 助手」，可生成摘要、候选标题、续写与润色；未配置外部模型时自动使用内置离线引擎。'
      },
      {
        key: 'ai.base_url',
        label: 'AI 接口地址',
        type: 'text',
        placeholder: 'https://api.openai.com/v1 或 http://127.0.0.1:11434/v1',
        hint: 'OpenAI 兼容接口的 base（不要带 /chat/completions）。'
      },
      { key: 'ai.api_key', label: 'API Key', type: 'password', placeholder: 'sk-...', hint: '只保存在服务端，接口不会回传。' },
      { key: 'ai.model', label: '模型', type: 'text', placeholder: 'gpt-4o-mini / qwen2.5:7b' },
      {
        key: 'ai.local_fallback',
        label: '无外部模型时使用内置离线引擎',
        type: 'switch',
        default: '1',
        hint: '内置引擎不联网、不需要密钥：可完成摘要、SEO 描述、候选标题、续写与基础润色；智能配图始终由内置封面生成器完成。'
      },
      { key: 'ai.max_tokens', label: '最大返回 tokens', type: 'number', default: '800', min: 64, max: 4000 },
      { key: 'ai.temperature', label: '温度', type: 'text', default: '0.7', placeholder: '0.7', hint: '0–2，越大越发散；摘要建议 0.5。' },
      { key: 'ai.budget_items', label: '每月 AI 批量条数额度', type: 'number', default: '0', min: 0, max: 100000, hint: '0 表示不限制；只统计内容中心的异步 AI 批量任务。' },
      { key: 'oauth.github_client_id', label: 'GitHub OAuth Client ID', type: 'text', default: '' },
      { key: 'oauth.github_secret', label: 'GitHub OAuth Secret', type: 'password', default: '' },
      { key: 'oauth.wechat_appid', label: '微信开放平台 AppID', type: 'text', default: '', hint: '用于前台「微信登录」（扫码授权）。' },
      { key: 'oauth.wechat_secret', label: '微信开放平台 AppSecret', type: 'password', default: '' },
      { key: 'oauth.google_client_id', label: 'Google OAuth Client ID', type: 'text', default: '' },
      { key: 'oauth.google_secret', label: 'Google OAuth Secret', type: 'password', default: '' },
      { key: 'oauth.oidc_issuer', label: 'OIDC Issuer', type: 'text', default: '', placeholder: 'https://accounts.example.com' },
      { key: 'oauth.oidc_client_id', label: 'OIDC Client ID', type: 'text', default: '' },
      { key: 'oauth.oidc_secret', label: 'OIDC Client Secret', type: 'password', default: '' },
      { key: 'mailin.imap_host', label: '收信 IMAP 主机', type: 'text', default: '', hint: '填写后由后台任务定时收取未读邮件并转为草稿。' },
      { key: 'mailin.imap_user', label: '收信邮箱账号', type: 'text', default: '' },
      { key: 'mailin.imap_pass', label: '收信邮箱密码', type: 'password', default: '' },
      { key: 'search.meili_host', label: 'Meilisearch 地址', type: 'text', default: '', placeholder: 'http://127.0.0.1:7700', hint: '可选：配置后内容保存会异步同步到 Meilisearch。' },
      { key: 'search.meili_key', label: 'Meilisearch Key', type: 'password', default: '' },
      { key: 'search.meili_index', label: '索引名称', type: 'text', default: 'kernpad', placeholder: 'kernpad', hint: '留空默认 kernpad；更改后请在运维中执行一次重建索引。' },
      { key: 'search.meili_auto', label: '自动同步', type: 'switch', default: '1', hint: '发布、更新、下线或删除内容时自动同步到 Meilisearch。' }
,{ key: 'search.meili_synonyms', label: '同义词', type: 'textarea', default: '', rows: 3, placeholder: 'kernpad,克恩便笺,keren', hint: '每行一组，逗号分隔；重建索引时同步到 Meilisearch。' }
      ,{ key: 'search.meili_timeout', label: 'Meilisearch 超时（秒）', type: 'number', default: '3', min: 1, max: 120, hint: '请求超时后自动回退到内置搜索。' }
      ,{ key: 'search.mysql_ngram', label: 'MySQL 中文 token 检索', type: 'switch', default: '0', hint: '在 MySQL 下启用可移植 token 倒排索引路径（kp_search_tokens），提升 CJK 召回。' }
      ,{ key: 'search.pg_trgm', label: 'PostgreSQL 中文 token 检索', type: 'switch', default: '0', hint: '在 PostgreSQL 下启用可移植 token 倒排索引路径（kp_search_tokens），提升 CJK 召回。' }
      ,{ key: 'search.cjk_dict', label: '中文自定义词典', type: 'textarea', default: '', rows: 4, placeholder: '每行或逗号分隔一个词，如：克恩便笺,内容系统', hint: '使用内置中文分词词典 + 自定义词典进行检索分词；修改后重建索引生效。' }
    ]
  },
  {
    key: 'footer',
    labelKey: 'settings.group.footer',
    icon: 'Document',
    descKey: 'settings.group.footer.desc',
    fields: [
      { key: 'footer.text', label: '页脚文案', type: 'text', placeholder: '© 2026 Kernpad' },
      { key: 'footer.copyright', label: '版权署名', type: 'text', placeholder: '由 Kernpad 驱动' },
      { key: 'beian.icp', label: 'ICP 备案号', type: 'text', placeholder: '京ICP备2026000000号' },
      { key: 'beian.icp_icon', label: 'ICP 备案图标', type: 'image', uploadOnly: true, pickLabel: '上传图标', replaceLabel: '更换图标', hint: '显示在页脚 ICP 备案号前；留空时使用默认图标。建议 32×32 或 64×64 的透明 PNG / SVG。' },
      { key: 'beian.police', label: '公安备案号', type: 'text', placeholder: '京公网安备 11000000000000号' },
      { key: 'beian.police_icon', label: '公安备案图标', type: 'image', uploadOnly: true, pickLabel: '上传图标', replaceLabel: '更换图标', hint: '显示在页脚公安备案号前；留空时使用默认图标。建议 32×32 或 64×64 的透明 PNG / SVG。' }
    ]
  },
  {
    key: 'admin',
    labelKey: 'settings.group.backend',
    icon: 'Monitor',
    descKey: 'settings.group.backend.desc',
    fields: [
      {
        key: 'admin.theme',
        label: '后台主题',
        type: 'select',
        default: 'system',
        options: [
          { label: '跟随系统', value: 'system' },
          { label: '浅色', value: 'light' },
          { label: '深色', value: 'dark' }
        ]
      },
      { key: 'admin.items_per_page', label: '列表每页条数', type: 'number', default: '20', min: 5, max: 100 },
      {
        key: 'admin.default_content_type',
        label: '默认新建类型',
        type: 'select',
        default: 'post',
        options: [
          { label: '文章', value: 'post' },
          { label: '页面', value: 'page' }
        ]
      },
      { key: 'admin.autosave_interval', label: '自动保存间隔', type: 'number', default: '30', min: 10, max: 300, hint: '单位秒。仅保存在浏览器本地。' },
      { key: 'admin.show_quick_actions', label: '显示快捷操作', type: 'switch', default: '1' },
      { key: 'admin.welcome_message', label: '仪表盘欢迎语', type: 'text', placeholder: '今天想写点什么？' }
    ]
  }
]

GROUPS.push({
  key: 'automation',
  labelKey: 'settings.group.backup',
  icon: 'Files',
  descKey: 'settings.group.backup.desc',
  fields: [
    {
      key: 'ops.backup_interval_hours',
      label: '自动备份间隔（小时）',
      type: 'number',
      default: '0',
      min: 0,
      max: 168,
      hint: '0 表示关闭自动备份；建议 24。备份写入站点 data/backups 目录，保留最近若干份。'
    },
    { key: 'ops.backup_keep', label: '保留备份份数', type: 'number', default: '7', min: 1, max: 90 },
    { key: 'ops.backup_site', label: '整站备份', type: 'switch', default: '1', hint: '开启后每次备份生成包含数据库、媒体库、主题与插件的整站包（.tar.gz）；关闭则只备份数据库。' },
{ key: 'ops.backup_keep_days', label: '最长保留天数', type: 'number', default: '0', min: 0, max: 3650, hint: '0 表示只按份数保留；大于 0 时超过天数的备份也会被清理（含异地镜像）。' },
{ key: 'ops.restore_points_enabled', label: '定时恢复点', type: 'switch', default: '1', hint: '按间隔自动在恢复点目录生成整站快照，恢复前会额外生成保护备份。' },
{ key: 'ops.restore_points_interval_minutes', label: '恢复点间隔（分钟）', type: 'number', default: '60', min: 5, max: 1440, hint: '每隔多少分钟生成一份自动恢复点。' },
{ key: 'ops.restore_points_keep', label: '保留恢复点份数', type: 'number', default: '24', min: 1, max: 200 },
{ key: 'ops.restore_points_keep_days', label: '恢复点保留天数', type: 'number', default: '30', min: 0, max: 3650, hint: '超过天数的自动恢复点会被清理；0 表示只按份数保留。' },
    { key: 'ops.drill_interval_hours', label: '恢复演练间隔（小时）', type: 'number', default: '0', min: 0, max: 720, hint: '大于 0 时按间隔自动校验最新备份（只读演练，不会恢复数据）；结果见下方状态。' },
{ key: 'ops.drill_alert_fail', label: '演练失败时 IM 告警', type: 'switch', default: '1', hint: '失败时通过已配置的 IM 通道发送通知。' },
      { key: 'ops.alert_job_failed', label: '失败任务告警阈值', type: 'number', default: '3', min: 0, hint: '失败后台任务数达到该值时产生告警；0 表示关闭该项。' },
      { key: 'ops.alert_compensation_backlog', label: '补偿积压告警阈值', type: 'number', default: '5', min: 0, hint: '待重试补偿任务达到该值时产生告警；0 表示关闭该项。' },
      { key: 'ops.alert_im', label: '可观测性告警推送 IM', type: 'switch', default: '1', hint: '新的告警状态出现时通过已配置的 IM 通道发送通知。' },
    { key: 'ops.pitr_enabled', label: 'PITR 时间点快照', type: 'switch', default: '1', hint: '按间隔在 backups/pitr 生成整站时间点快照（数据库+媒体+主题+插件+密钥）。' },
    { key: 'ops.pitr_interval_minutes', label: 'PITR 间隔（分钟）', type: 'number', default: '15', min: 5, max: 1440 },
    { key: 'ops.pitr_keep', label: 'PITR 保留份数', type: 'number', default: '96', min: 1, max: 2000 },
    { key: 'ops.pitr_keep_days', label: 'PITR 保留天数', type: 'number', default: '7', min: 0, max: 3650 },
    { key: 'ops.pitr_second_enabled', label: '秒级 PITR（SQLite 热恢复）', type: 'switch', default: '1', hint: '每秒生成一个数据库原子快照，用于最近几分钟的秒级时间点恢复；秒级快照只含数据库，媒体仍回退整站 PITR。' },
    { key: 'ops.pitr_second_interval_seconds', label: '秒级快照间隔（秒）', type: 'number', default: '1', min: 1, max: 60 },
    { key: 'ops.pitr_second_keep', label: '秒级快照保留份数', type: 'number', default: '90', min: 5, max: 3600 },
    { key: 'ops.pitr_second_keep_minutes', label: '秒级快照保留分钟', type: 'number', default: '5', min: 1, max: 1440 },
    { key: 'ops.pitr_wal_mirror_seconds', label: 'WAL 异地镜像间隔（秒）', type: 'number', default: '30', min: 5, max: 3600, hint: '配合下面的“异地备份目录”或对象存储远端备份，把 data/backups/pitr/wal 的基准快照、WAL 归档和提交索引复制到站外，用于整机故障恢复。' },
    { key: 'ops.backup_media_max_file_mb', label: '整站备份单文件上限（MB）', type: 'number', default: '100', min: 1, max: 4096, hint: '媒体对象大于该值时整站备份会跳过并提示，避免内存耗尽。' },
    { key: 'ops.backup_media_max_objects', label: '整站备份媒体对象上限', type: 'number', default: '50000', min: 1, max: 1000000 },
    { key: 'ops.backup_media_max_total_gb', label: '整站备份媒体总量上限（GB）', type: 'number', default: '32', min: 1, max: 1024 },
    { key: 'storage.delete_max_retries', label: '对象存储删除最大重试次数', type: 'number', default: '20', min: 1, max: 100, hint: '失败后按指数退避重试（1 分钟起，最长 6 小时）；超过次数后进入人工补偿队列。' },
    { key: 'dr.enabled', label: '启用灾备编排', type: 'switch', default: '0', hint: '按间隔自动执行：创建整站备份、校验、异地复制检查与灾备目标健康检查。' },
    { key: 'dr.target_name', label: '灾备目标名称', type: 'text', default: '灾备站点', placeholder: '如：备用服务器' },
    { key: 'dr.target_url', label: '灾备目标健康检查地址', type: 'text', placeholder: 'https://backup.example.com/healthz' },
    { key: 'dr.failover_webhook', label: '灾备故障切换 Webhook', type: 'text', placeholder: 'https://hooks.example.com/failover', hint: '灾备编排首次失败时 POST {event:"failover",...}，恢复时 POST {event:"recovered",...}；可由你的 DNS / 负载均衡自动化执行切流量。留空只保留站内告警。' },
    { key: 'dr.schedule_hours', label: '灾备编排间隔（小时）', type: 'number', default: '6', min: 1, max: 168 },
    { key: 'dr.rpo_minutes', label: 'RPO 窗口（分钟）', type: 'number', default: '1440', min: 5, max: 10080, hint: '最近备份早于该时间视为超窗。' },
    { key: 'dr.alert_fail', label: '灾备失败时 IM 告警', type: 'switch', default: '1' },
    { key: 'ops.incremental_site_enabled', label: '整站增量备份', type: 'switch', default: '0', hint: '内容寻址去重，按间隔在 backups/site-incremental 生成整站增量快照。' },
    { key: 'ops.incremental_site_interval_hours', label: '整站增量间隔（小时）', type: 'number', default: '24', min: 1, max: 168 },
    { key: 'ops.incremental_site_keep', label: '整站增量保留份数', type: 'number', default: '14', min: 1, max: 500 },
    { key: 'ops.incremental_site_dir', label: '整站增量目录', type: 'text', default: '', placeholder: '留空使用 data/backups/site-incremental' },
    {
      key: 'ops.backup_mirror',
      label: '异地备份目录',
      type: 'text',
      placeholder: 'D:\\Backup\\kernpad 或 NAS 挂载路径',
      hint: '每次备份完成后复制一份到这里，并校验 SHA-256；留空表示不镜像'
    },
    {
      key: 'ops.backup_passphrase',
      label: '备份加密口令',
      type: 'password',
      placeholder: '留空表示不加密',
      hint: '设置后备份为 AES-256-GCM 加密的 .db.enc；恢复时必须输入同一口令。口令不会写入备份本身。'
    },
    {
      key: 'backup.webdav_url',
      label: 'WebDAV 备份地址',
      type: 'text',
      placeholder: 'https://dav.jianguoyun.com/dav/Kernpad',
      hint: '每次备份后把归档上传到这个 WebDAV 目录（坚果云/Nextcloud/群晖）。留空表示不启用。'
    },
    {
      key: 'backup.webdav_dir',
      label: 'WebDAV 子目录',
      type: 'text',
      placeholder: 'kernpad',
      hint: '相对上面地址的子目录，留空默认 kernpad；不存在会自动创建。'
    },
    { key: 'backup.webdav_user', label: 'WebDAV 用户名', type: 'text', placeholder: '邮箱或账号' },
    { key: 'backup.webdav_pass', label: 'WebDAV 密码', type: 'password', placeholder: '应用密码，不是登录密码' },
    {
      key: 'backup.remote',
      label: '上传到对象存储',
      type: 'switch',
      default: '0',
      hint: '使用「集成 → 对象存储」里配置的 S3 兼容桶保存备份；需先启用对象存储。'
    },
    {
      key: 'backup.prefix',
      label: '备份对象前缀',
      type: 'text',
      default: 'backups/kernpad',
      placeholder: 'backups/kernpad',
      hint: '桶内路径前缀，按站点区分时可写 sites/<域名>/。'
    },
    {
      key: 'backup.keep_remote',
      label: '远端保留份数',
      type: 'number',
      default: '7',
      min: 1,
      max: 90,
      hint: '超过份数时按上传时间删除最旧的对象（S3 与 WebDAV 通用）。'
    },
    { key: 'backup.keep_remote_days', label: '远端最长保留天数', type: 'number', default: '0', min: 0, max: 3650, hint: '0 表示只按份数；大于 0 时超过天数的远端备份也会被删除。' },
    {
      key: 'backup.webdav_verify_hash',
      label: 'WebDAV 完整性校验',
      type: 'switch',
      default: '0',
      hint: '上传后下载回读并比对 SHA-256；开启会多占一倍流量，默认只校验文件大小。'
    },
    { key: 'ops.scheduler_token', label: '外部调度令牌', type: 'password', default: '', hint: '设置后外部 cron 可调用 POST /api/v1/cron/{backup|pitr|incremental|drill|restore-point|cache-cleanup}（Header X-Kernpad-Cron-Token）。' },
    { key: 'ops.backup_s3_media', label: '整站备份包含对象存储媒体', type: 'switch', default: '0', hint: '开启后整站备份会下载对象存储中的媒体并打包到 s3-media/，恢复时上传回对象存储（单对象上限 40MB）。' },
    {
      key: 'log.level',
      label: '日志级别',
      type: 'select',
      default: 'info',
      options: [
        { label: 'debug', value: 'debug' },
        { label: 'info', value: 'info' },
        { label: 'warn', value: 'warn' },
        { label: 'error', value: 'error' }
      ]
    },
    { key: 'log.file', label: '日志文件', type: 'text', placeholder: 'data/logs/kernpad.log' },
    { key: 'log.max_mb', label: '单文件上限（MB）', type: 'number', default: '32', min: 1, max: 1024 },
    { key: 'log.keep', label: '保留历史文件数', type: 'number', default: '5', min: 0, max: 50 },
    {
      key: 'acme.domain',
      label: 'ACME 域名',
      type: 'text',
      placeholder: '例如 blog.example.com',
      hint: '填写后启动时自动申请 Let’s Encrypt 证书并监听 443；需要 80/443 端口可从公网访问。'
    },
    { key: 'acme.email', label: 'ACME 联系邮箱', type: 'text', placeholder: 'ops@example.com' }
  ]
})

GROUPS.push({
  key: 'copy',
  labelKey: 'settings.group.copy',
  icon: 'ChatDotRound',
  descKey: 'settings.group.copy.desc',
  fields: [
    {
      key: 'appearance.announcement_enabled',
      label: '启用公告条',
      type: 'switch',
      default: '0',
      hint: '开启后在站点顶部显示一条细公告，可关闭。'
    },
    {
      key: 'appearance.announcement_text',
      label: '公告文字',
      type: 'text',
      placeholder: '例如：本站已迁移到新域名，旧链接仍然可用。',
      hint: '建议不超过 40 个字，过长会在窄屏折行。'
    },
    {
      key: 'appearance.announcement_link',
      label: '公告链接',
      type: 'text',
      placeholder: '/posts/hello 或 https://…',
      hint: '留空则公告不可点击。'
    },
    {
      key: 'site.not_found_text',
      label: '404 文案',
      type: 'textarea',
      rows: 3,
      placeholder: '页面不存在，或者已经被移动。',
      hint: '访问不存在的地址时显示这段文字。'
    },
    {
      key: 'forms.captcha',
      label: '公开表单人机验证',
      type: 'switch',
      default: '1',
      hint: '开启后 /forms/{slug} 公开表单需要回答算术题，并限制同一 IP 的提交频率。'
    },

    {
      key: 'seo.hot_words',
      label: '搜索热词',
      type: 'text',
      default: '',
      placeholder: 'Kernpad, 独立写作, 自托管',
      hint: '逗号分隔，中英文逗号均可；展示在搜索框下方。'
    },
    {
      key: 'seo.permalink_mode',
      label: '文章永久链接',
      type: 'select',
      default: 'slug',
      options: [
        { label: '标题别名 /posts/slug（推荐）', value: 'slug' },
        { label: '稳定 ID /posts/id', value: 'id' }
      ],
      hint: '切换后旧链接会 301 到新地址；搜索引擎需要重新收录。'
    },
    {
      key: 'site.trash_retention_days',
      label: '回收站保留天数',
      type: 'number',
      default: '30',
      min: 1,
      max: 365,
      hint: '超过天数的回收站内容会被定时清理。'
    }
  ]
})

// 内容与评论：投稿审核开关（无审核权限的用户发布会进入待审核）
GROUPS.push({
  key: 'workflow',
  labelKey: 'settings.group.ops',
  icon: 'ChatLineSquare',
  descKey: 'settings.group.ops.desc',
  fields: [
    {
      key: 'workflow.enabled',
      label: '启用投稿审核',
      type: 'switch',
      default: '0',
      hint: '启用投稿审核：无审核权限的用户发布时进入待审核。'
    },
    {
      key: 'workflow.sla_hours',
      label: '审核超时（小时）',
      type: 'number',
      default: '24',
      hint: '待审超过该小时数视为超时；0 表示不提醒。'
    },
    {
      key: 'workflow.sla_remind',
      label: '超时邮件提醒',
      type: 'switch',
      default: '1',
      hint: '每 6 小时最多发送一次，收件人为有审核权限的用户。'
    },
    {
      key: 'workflow.auto_route',
      label: '新内容自动分派审核',
      type: 'switch',
      default: '0',
      hint: '开启后，新提交的审核会按当前步骤角色与待审量自动分派给最空闲的审核人。'
    },
    {
      key: 'workflow.sensitive_words',
      label: '审核风险词',
      type: 'textarea',
      rows: 3,
      default: '',
      hint: '每行或用逗号分隔。标题/正文命中风险词时，审核队列会提高该条目的优先级。'
    },
    {
      key: 'workflow.reject_presets',
      label: '驳回快捷短语',
      type: 'textarea',
      rows: 4,
      default: '请补充来源与引用',
      hint: '每行一条，驳回弹窗里会显示为可点击的标签。'
    },
    {
      key: 'workflow.steps',
      label: '多级审核流程（JSON）',
      type: 'textarea',
      rows: 8,
      default: '',
      placeholder: '[]',
      hint: 'JSON 数组，每级一个对象：{"name":"编辑审核","approver_ids":["用户ID"],"roles":["editor"],"sla_hours":24}。approver_ids 与 roles 留空表示所有有审核权限的成员；留空则使用单级默认审核。'
    },
    {
      key: 'webmention.send_enabled',
      label: '文章发布时自动外发 Webmention',
      type: 'switch',
      default: '1',
      hint: '发布文章后异步扫描正文外链，发现对方支持 Webmention 时自动通知；需要先在常规里填写站点地址。'
    },
    {
      key: 'webmention.max_targets',
      label: '每条内容最多外发外链数',
      type: 'number',
      default: '10',
      min: 1,
      max: 50,
      hint: '避免一次发布对过多外链发起请求。'
    },
    {
      key: 'content.revision_limit',
      label: '每个内容保留的修订版本数',
      type: 'number',
      default: '50',
      min: 1,
      max: 500,
      hint: '超出数量或超过保留天数的旧版本会在保存时自动清理。'
    },
    {
      key: 'content.revision_days',
      label: '修订历史保留天数',
      type: 'number',
      default: '90',
      min: 1,
      max: 3650,
      hint: '早于该天数的修订历史会在保存内容时清理。'
    }
  ]
})

// 外观：主题市场清单地址
GROUPS.push({
  key: 'market',
  labelKey: 'settings.group.appearance',
  icon: 'Brush',
  descKey: 'settings.group.appearance.desc',
  fields: [
    {
      key: 'market.theme_index',
      label: '主题市场清单 URL',
      type: 'text',
      placeholder: 'https://example.com/themes/index.json',
      hint: '返回主题清单的 JSON 地址；留空时后端使用默认清单。'
    },
    {
      key: 'theme.auto_update',
      label: '主题自动升级',
      type: 'switch',
      default: '0',
      hint: '每 6 小时检查主题市场，有更新的已安装主题会自动备份旧版本后再升级。'
    },
    {
      key: 'theme.auto_update_keep',
      label: '主题回滚备份保留份数',
      type: 'number',
      default: '3',
      min: 1,
      max: 20
    }
  ]
})

// 隐私与数据
GROUPS.push({
  key: 'privacy',
  labelKey: 'settings.group.privacy',
  icon: 'Lock',
  descKey: 'settings.group.privacy.desc',
  fields: [
    {
      key: 'privacy.policy_markdown',
      label: '隐私政策正文（Markdown）',
      type: 'textarea',
      default: '',
      rows: 10,
      placeholder: '留空使用内置默认隐私政策',
      hint: '留空时使用内置默认隐私政策；填写后展示在 <code>/privacy</code> 页面，支持 Markdown 语法。'
    },
    {
      key: 'privacy.cookie_consent',
      label: '启用 Cookie 同意提示条',
      type: 'switch',
      default: '0',
      hint: '开启后前台首次访问会显示 Cookie 同意提示条，访客接受后不再重复提示。'
    },
    {
      key: 'privacy.cookie_text',
      label: 'Cookie 提示文案',
      type: 'textarea',
      default: '',
      rows: 3,
      placeholder: '可选：留空使用内置提示文案',
      hint: '可选；填写后替换前台 Cookie 同意提示条中的默认文案。'
    },
    {
      key: 'privacy.contact_email',
      label: '隐私联系邮箱',
      type: 'text',
      default: '',
      placeholder: 'privacy@example.com',
      hint: '用于隐私政策中的联系方式；留空使用内置默认政策时也会引用该邮箱。'
    }
  ]
})

// 读者与社区
GROUPS.push({
  key: 'readers',
  labelKey: 'settings.group.readers',
  icon: 'User',
  descKey: 'settings.group.readers.desc',
  fields: [
    {
      key: 'readers.enabled',
      label: '启用读者账号',
      type: 'switch',
      default: '1',
      hint: '前台开放注册/登录与会员内容门禁；关闭后注册接口返回 403。'
    },
    {
      key: 'readers.submissions',
      label: '开启读者投稿',
      type: 'switch',
      default: '1',
      hint: '开启后读者可在前台提交投稿，由后台「社区与表单 → 读者投稿」审核；需先启用读者账号（readers.enabled），关闭后投稿接口返回 403。'
    },
    {
      key: 'readers.captcha',
      label: '注册需要图形验证码',
      type: 'switch',
      default: '1',
      hint: '开启后前台注册需填写图形验证码，防止批量注册。'
    },
    {
      key: 'readers.verify_email',
      label: '注册需验证邮箱',
      type: 'switch',
      default: '0',
      hint: '开启且已配置 SMTP 时，注册后发送验证链接，验证前不能登录。'
    }
  ]
})

// 系统安全
GROUPS.push({
  key: 'security',
  labelKey: 'settings.group.security',
  icon: 'Key',
  descKey: 'settings.group.security.desc',
  fields: [
    {
      key: 'security.clamav_addr',
      label: 'ClamAV 地址',
      type: 'text',
      default: '',
      placeholder: '127.0.0.1:3310',
      hint: '例如 <code>127.0.0.1:3310</code>；留空关闭上传文件的病毒扫描。开启后媒体上传会先送 ClamAV 扫描，扫描失败会拒绝上传。'
    },
    {
      key: 'security.clamav_timeout_seconds',
      label: 'ClamAV 超时（秒）',
      type: 'number',
      default: '10',
      min: 1,
      max: 120,
      hint: '范围 1–120 秒；超过该时间视为扫描失败，上传会被拒绝。'
    },
    {
      key: 'security.captcha_login',
      label: '后台登录始终需要图形验证码',
      type: 'switch',
      default: '0',
      hint: '关闭时登录连续失败 3 次后自动要求验证码；开启后每次登录都需要验证码。'
    },
    { key: 'security.waf_enabled', label: '启用轻量 WAF / CC 防护', type: 'switch', default: '0', hint: '拦截常见 SQL 注入、XSS、路径遍历特征并限制单 IP 每分钟请求数。' },
    { key: 'security.rate_limit_rpm', label: '单 IP 每分钟请求上限', type: 'number', default: '240', min: 10, max: 100000, hint: '仅在 WAF 开启时生效。' },
    { key: 'security.waf_ban_minutes', label: '触发 WAF 后封禁分钟数', type: 'number', default: '10', min: 1, max: 1440 },
    { key: 'security.kms_url', label: '外部 KMS 地址', type: 'text', default: '', placeholder: 'https://kms.example.com/v1/keys' },
    { key: 'security.require_2fa', label: '强制两步验证', type: 'select', default: 'off', options: [{ label: '关闭', value: 'off' }, { label: '仅管理员', value: 'admins' }, { label: '全部后台账号', value: 'all' }], hint: '开启后未绑定 TOTP 的后台账号登录会被拒绝。' },
    { key: 'security.ldap_enabled', label: '启用 LDAP 登录', type: 'switch', default: '0', hint: '本地密码校验失败后尝试 LDAP 认证；本地账号仍可用。' },
    { key: 'security.ldap_url', label: 'LDAP 地址', type: 'text', default: '', placeholder: 'ldap://ldap.example.com:389' },
    { key: 'security.ldap_base_dn', label: 'Base DN', type: 'text', default: '', placeholder: 'dc=example,dc=com' },
    { key: 'security.ldap_bind_dn', label: 'Bind DN（服务账号）', type: 'text', default: '', placeholder: 'cn=readonly,dc=example,dc=com' },
    { key: 'security.ldap_bind_password', label: 'Bind 密码', type: 'password', default: '' },
    { key: 'security.ldap_user_filter', label: '用户过滤器', type: 'text', default: '(uid={username})', hint: '使用 {username} 占位符；默认 (|(uid={username})(mail={username})(sAMAccountName={username}))。' },
    { key: 'security.ldap_auto_create', label: '首次登录自动创建账号', type: 'switch', default: '0' },
    { key: 'security.ldap_default_role', label: 'LDAP 默认角色', type: 'text', default: 'author' },
    { key: 'security.ldap_tls_insecure', label: '忽略 LDAP TLS 证书校验', type: 'switch', default: '0' },
    { key: 'security.kms_token', label: 'KMS Token', type: 'password', default: '' },
    { key: 'security.kms_key_id', label: 'KMS Key ID', type: 'text', default: '' },
    { key: 'sso.enabled', label: '启用企业 SSO 登录', type: 'switch', default: '0', hint: '开启后在后台登录页显示 SSO 按钮，使用标准 OpenID Connect 授权码流程。' },
    { key: 'sso.issuer', label: 'OIDC Issuer', type: 'text', placeholder: 'https://accounts.example.com', hint: '服务需可访问 Issuer + /.well-known/openid-configuration。' },
    { key: 'sso.client_id', label: 'Client ID', type: 'text', placeholder: 'kernpad' },
    { key: 'sso.client_secret', label: 'Client Secret', type: 'password', placeholder: '留空表示不修改' },
    { key: 'sso.scopes', label: 'Scopes', type: 'text', default: 'openid email profile' },
    { key: 'sso.button_label', label: '登录按钮文字', type: 'text', default: '使用企业 SSO 登录' },
    { key: 'sso.auto_create', label: '首次登录自动创建账号', type: 'switch', default: '0', hint: '关闭时只允许邮箱已存在的本地账号登录；开启后自动创建指定角色的账号。' },
    {
      key: 'sso.default_role',
      label: '自动创建的角色',
      type: 'select',
      default: 'editor',
      options: [
        { label: '编辑', value: 'editor' },
        { label: '作者', value: 'author' },
        { label: '管理员', value: 'admin' }
      ]
    },
    { key: 'sso.allowed_domains', label: '允许的邮箱域名', type: 'text', default: '', placeholder: 'example.com, company.com', hint: '逗号分隔；留空允许任何邮箱域名。' }
    ,{ key: 'sso.scim_enabled', label: '启用 SCIM 用户同步', type: 'switch', default: '0', hint: '开启后 IdP 可通过 /api/v1/scim/v2 创建/停用后台账号。' },
    { key: 'sso.scim_token', label: 'SCIM Bearer 令牌', type: 'password', default: '', hint: '在 IdP 中配置的静态令牌；请使用长随机字符串。' }
    ,{ key: 'saml.enabled', label: '启用 SAML 2.0 登录', type: 'switch', default: '0', hint: '使用企业 IdP 通过 SAML 2.0 单点登录后台。' }
    ,{ key: 'saml.idp_entity_id', label: 'SAML IdP EntityID', type: 'text', placeholder: 'https://idp.example.com/entity' }
    ,{ key: 'saml.idp_sso_url', label: 'SAML IdP SSO URL', type: 'text', placeholder: 'https://idp.example.com/sso/saml' }
    ,{ key: 'saml.idp_cert', label: 'SAML IdP 签名证书', type: 'textarea', rows: 3, placeholder: '-----BEGIN CERTIFICATE----- 或 base64 DER' }
    ,{ key: 'saml.sp_entity_id', label: 'SAML SP EntityID', type: 'text', placeholder: '留空自动使用站点地址' }
    ,{ key: 'saml.acs_url', label: 'SAML ACS URL', type: 'text', placeholder: '留空自动使用站点地址' }
    ,{ key: 'saml.email_attr', label: '邮箱属性名', type: 'text', default: 'email' }
    ,{ key: 'saml.name_attr', label: '姓名属性名', type: 'text', default: 'displayName' }
    ,{ key: 'saml.username_attr', label: '用户名属性名', type: 'text', default: 'uid' }
    ,{ key: 'saml.auto_create', label: 'SAML 首次登录自动创建账号', type: 'switch', default: '0' }
    ,{ key: 'saml.default_role', label: 'SAML 自动创建角色', type: 'select', default: 'editor', options: [ { label: '编辑', value: 'editor' }, { label: '作者', value: 'author' }, { label: '管理员', value: 'admin' } ] }
    ,{ key: 'saml.allowed_domains', label: 'SAML 允许的邮箱域名', type: 'text', placeholder: 'example.com, company.com' }
    ,{ key: 'saml.button_label', label: 'SAML 登录按钮文字', type: 'text', default: '使用 SAML 登录' }
  ]
})

// 系统：自动更新
GROUPS.push({
  key: 'system',
  labelKey: 'settings.group.system',
  icon: 'Cpu',
  descKey: 'settings.group.system.desc',
  fields: [
    {
      key: 'update.channel',
      label: '发布通道',
      type: 'select',
      default: 'stable',
      options: [
        { label: '稳定版 stable', value: 'stable' },
        { label: '测试版 beta', value: 'beta' }
      ],
      hint: '清单地址里写 {channel} 时会替换为所选通道；不写占位符则始终用同一份清单。'
    },
    {
      key: 'update.manifest_url',
      label: '更新清单 URL',
      type: 'text',
      placeholder: 'https://example.com/kernpad/update.json',
      hint: '检查更新时读取的版本清单地址。'
    },
    {
      key: 'update.pubkey',
      label: '清单签名公钥（Ed25519，Base64）',
      type: 'text',
      placeholder: '强制签名校验时必填',
      hint: '填写后，latest.json 必须带 signature（对 version+sha256+size 的 Ed25519 签名），否则拒绝更新。'
    },
    {
      key: 'update.prev_pubkey',
      label: '旧清单签名公钥（轮换期保留）',
      type: 'text',
      placeholder: '可选：上一把 Ed25519 公钥',
      hint: '密钥轮换期间旧公钥仍可验签；新清单全部由新密钥签名并稳定后再清空此项。'
    },
    {
      key: 'update.pubkeys',
      label: '额外信任公钥（可多行）',
      type: 'textarea',
      placeholder: '每行一个 Base64 Ed25519 公钥',
      hint: '每行、逗号或分号分隔；清单签名必须能被任一已配置公钥验证。'
    },
    {
      key: 'update.require_signature',
      label: '强制更新签名校验',
      type: 'select',
      default: '1',
      options: [
        { label: '开启（必须配置公钥且清单使用 HTTPS）', value: '1' },
        { label: '关闭（仅网页手动配置时临时使用）', value: '0' }
      ],
      hint: '默认开启。开启后未配置 Ed25519 公钥或清单不是 HTTPS 时拒绝检查/下载/安装更新。'
    },
    {
      key: 'update.allow_apply',
      label: '允许一键替换并重启',
      type: 'switch',
      default: '0',
      hint: '开启后「立即替换并重启」才会执行；替换期间站点会短暂离线。'
    },
    { key: 'leader.backend', label: '多实例主节点选举', type: 'select', default: '', options: [{ label: '关闭（使用数据库锁）', value: '' }, { label: 'Consul', value: 'consul' }, { label: 'etcd', value: 'etcd' }], hint: '启用后只有选主成功的实例执行周期任务；未启用时每个实例使用数据库租约互斥。' },
    { key: 'leader.url', label: '选举服务地址', type: 'text', default: '', placeholder: 'http://127.0.0.1:8500 或 http://127.0.0.1:2379' },
    { key: 'leader.key', label: '选举 KV 路径', type: 'text', default: 'kernpad/leader' },
    { key: 'leader.token', label: '选举服务 Token', type: 'password', default: '' },
    { key: 'leader.ttl_seconds', label: '租约 TTL（秒）', type: 'number', default: '15', min: 5, max: 300 }
  ]
})

// 对象存储（S3 兼容直传）：设置项是扁平 key→value，独立成卡但仍是 settings 的一部分
const STORAGE_FIELDS = [
  {
    key: 'storage.driver',
    label: '存储方式',
    type: 'select',
    default: 'local',
    options: [
      { label: '本地存储', value: 'local' },
      { label: 'S3 兼容（直传）', value: 's3' }
    ],
    hint: '选择「S3 兼容」后，媒体上传改为浏览器直传对象存储。'
  },
  {
    key: 'storage.endpoint',
    label: 'Endpoint',
    type: 'text',
    placeholder: 'https://oss-cn-hangzhou.aliyuncs.com',
    hint: 'S3 兼容服务的访问地址；本地 MinIO 可填 http://127.0.0.1:9099。'
  },
  {
    key: 'storage.region',
    label: 'Region',
    type: 'text',
    placeholder: 'cn-hangzhou / us-east-1',
    hint: '可留空，由服务端按需补全。'
  },
  { key: 'storage.bucket', label: 'Bucket', type: 'text', placeholder: 'my-bucket' },
  { key: 'storage.access_key', label: 'Access Key', type: 'text', placeholder: 'AKIA…' },
  {
    key: 'storage.secret_key',
    label: 'Secret Key',
    type: 'password',
    placeholder: '••••••••',
    hint: '只保存在服务端设置中，不会下发到浏览器。'
  },
  {
    key: 'storage.public_base',
    label: '公开访问前缀',
    type: 'text',
    placeholder: 'https://cdn.example.com',
    hint: '桶允许公开读时可留空用桶域名；配置 CDN 时填 CDN 域名前缀。'
  },
  {
    key: 'storage.private',
    label: '私有桶（签名代理）',
    type: 'switch',
    default: '0',
    hint: '桶不允许公开读时开启；媒体 URL 走 /media/proxy，由服务端签发短时链接。公开桶保持关闭，直接用 CDN/桶域名。'
  },
  {
    key: 'storage.path_prefix',
    label: '路径前缀',
    type: 'text',
    placeholder: 'media',
    hint: '对象键的目录前缀，可留空。'
  },
  {
    key: 'storage.force_path_style',
    label: '强制 Path-Style',
    type: 'switch',
    default: '0',
    hint: 'MinIO 等自建服务通常需要开启。'
  }
]

GROUPS.push({
  key: 'loginBrand',
  labelKey: '登录页品牌',
  descKey: '自定义登录页的标题、标识与页脚，保存后立即生效。',
  icon: 'Key',
  fields: [
    { key: 'appearance.login_title', label: '欢迎标题', type: 'text', placeholder: '欢迎回来' },
    { key: 'appearance.login_subtitle', label: '副标题', type: 'text', placeholder: '登录后继续管理你的站点内容。' },
    { key: 'appearance.login_logo', label: '标识图片地址', type: 'text', placeholder: '/media/logo.png 或 https://…' },
    { key: 'appearance.login_bg', label: '背景', type: 'text', placeholder: 'https://… 图片地址，或留空使用默认渐变' },
    { key: 'appearance.login_accent', label: '主色', type: 'text', placeholder: '#4F46E5' },
    { key: 'appearance.login_footer', label: '页脚文字', type: 'text', placeholder: '留空使用默认版权文字' }
  ]
})

GROUPS.push({
  key: 'cachePush',
  labelKey: '缓存与推送',
  descKey: '首页/文章页缓存、网页压缩，以及浏览器 Web Push 推送。',
  icon: 'Odometer',
  fields: [
    { key: 'cache.page_ttl', label: '页面缓存时间（秒）', type: 'number', default: '60', min: 0, max: 3600, hint: '0 表示关闭缓存；内容/设置/评论变化时会自动清除。' },
    { key: 'cache.gzip', label: '启用 Gzip 压缩', type: 'switch', default: '1' },
    { key: 'push.enabled', label: '启用 Web Push', type: 'switch', default: '0', hint: '开启后管理员可在个人中心订阅浏览器通知。' },
    { key: 'push.subject', label: '推送联系人（mailto: 或 https:）', type: 'text', placeholder: 'mailto:admin@example.com' }
  ]
})

const ALL_FIELDS = [...GROUPS.flatMap((group) => group.fields), ...STORAGE_FIELDS]
const FIELD_MAP = Object.fromEntries(ALL_FIELDS.map((field) => [field.key, field]))

const route = useRoute()
const router = useRouter()

const loading = ref(true)
const saving = ref(false)
const clearingCache = ref(false)
const activeTab = ref('general')
const form = reactive({})
const redirects = ref([])
const savedSnapshot = ref('{}')
const mediaPicker = ref(null)
const mediaId = ref('')
const imageField = ref('')
const guideVisible = ref(false)
const guideLoading = ref(false)
const guide = ref(null)

const canWrite = computed(() => can('settings:write'))
const currentGroup = computed(() => GROUPS.find((g) => g.key === activeTab.value) || GROUPS[0])
const visibleFields = computed(() =>
  currentGroup.value.fields.filter((field) => field.key !== 'workflow.steps')
)

const currentPayload = computed(() => JSON.stringify(buildPayload()))
const dirty = computed(() => currentPayload.value !== savedSnapshot.value)

const changedCount = computed(() => {
  const base = safeParse(savedSnapshot.value)
  const cur = buildPayload()
  let n = 0
  Object.keys(cur).forEach((key) => {
    if (cur[key] !== base[key]) n += 1
  })
  return n
})

const storageTag = computed(() => {
  if (form['storage.driver'] !== 's3') return { type: 'info', text: '本地存储' }
  const ready =
    String(form['storage.endpoint'] || '').trim() && String(form['storage.bucket'] || '').trim()
  return ready
    ? { type: 'success', text: 'S3 直传已启用' }
    : { type: 'warning', text: 'S3 配置不完整' }
})

const STORAGE_MODE_LABELS = { private: '私有桶', public: '公开桶', local: '本地存储' }

const guideModeText = computed(() => {
  const mode = guide.value && guide.value.mode
  return STORAGE_MODE_LABELS[mode] || mode || '未知模式'
})

const guideModeTag = computed(() => {
  const mode = guide.value && guide.value.mode
  if (mode === 'private') return 'warning'
  if (mode === 'public') return 'success'
  return 'info'
})

const guideNotes = computed(() => cleanList(guide.value && guide.value.notes))
const guideCacheRules = computed(() => cleanList(guide.value && guide.value.cache_rules))

function cleanList(value) {
  if (!Array.isArray(value)) return []
  return value.map((item) => String(item || '')).filter((item) => item.trim())
}

async function openStorageGuide() {
  guideVisible.value = true
  guideLoading.value = true
  guide.value = null
  try {
    const data = await api.get('/ops/storage/guide')
    guide.value = data || null
  } catch {
    guide.value = null
  } finally {
    guideLoading.value = false
  }
}

function resetGuide() {
  guide.value = null
  guideLoading.value = false
}

function fallbackCopy(text) {
  const area = document.createElement('textarea')
  area.value = text
  area.setAttribute('readonly', '')
  area.style.position = 'fixed'
  area.style.top = '-9999px'
  area.style.left = '-9999px'
  document.body.appendChild(area)
  area.select()
  let copied = false
  try {
    copied = document.execCommand('copy')
  } finally {
    document.body.removeChild(area)
  }
  if (!copied) throw new Error('copy failed')
}

async function copyGuideNginx() {
  const text = (guide.value && guide.value.nginx) || ''
  if (!text) return
  try {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      try {
        await navigator.clipboard.writeText(text)
      } catch {
        fallbackCopy(text)
      }
    } else {
      fallbackCopy(text)
    }
    ElMessage.success('配置已复制')
  } catch {
    ElMessage.warning('复制失败，请手动选中配置文本')
  }
}

const previewHost = computed(() => {
  const url = (form['site.url'] || '').trim()
  if (url) {
    try {
      return new URL(url).host
    } catch {
      return url.replace(/^https?:\/\//, '').replace(/\/.*$/, '')
    }
  }
  return session.site.url ? session.site.url.replace(/^https?:\/\//, '').replace(/\/.*$/, '') : location.host
})

const previewFooterText = computed(() => {
  return (
    form['footer.text'] ||
    form['footer.copyright'] ||
    `© ${new Date().getFullYear()} ${form['site.title'] || 'Kernpad'}`
  )
})

const previewBeian = computed(() => {
  return [form['beian.icp'], form['beian.police']].filter(Boolean).join(' · ')
})

function safeParse(value) {
  try {
    return JSON.parse(value || '{}')
  } catch {
    return {}
  }
}

function normalize(field, value) {
  if (field.type === 'switch') {
    return value === true || value === 1 || value === '1' ? '1' : '0'
  }
  if (field.key === 'storage.driver') {
    // 后端可能存 ""（未设置），选择器统一落到「本地存储」
    return String(value || '').toLowerCase() === 's3' ? 's3' : 'local'
  }
  if (value == null) return field.default != null ? String(field.default) : ''
  return String(value)
}

function initForm() {
  Object.keys(form).forEach((key) => delete form[key])
  ALL_FIELDS.forEach((field) => {
    const fallback =
      field.default != null
        ? field.default
        : field.type === 'select' && field.options && field.options.length
          ? field.options[0].value
          : field.type === 'switch'
            ? '0'
            : ''
    form[field.key] = normalize(field, fallback)
  })
}

function parseRedirects(raw) {
  if (!raw) return []
  try {
    const parsed = typeof raw === 'string' ? JSON.parse(raw) : raw
    if (!Array.isArray(parsed)) return []
    return parsed
      .map((row) => ({ from: String(row.from || ''), to: String(row.to || '') }))
      .filter((row) => row.from || row.to)
  } catch {
    return []
  }
}

function buildPayload() {
  const payload = {}
  ALL_FIELDS.forEach((field) => {
    payload[field.key] = normalize(field, form[field.key])
  })
  payload['seo.redirects'] = JSON.stringify(
    redirects.value
      .map((row) => ({ from: row.from.trim(), to: row.to.trim() }))
      .filter((row) => row.from || row.to)
  )
  return payload
}

function groupDirtyCount(group) {
  const cur = buildPayload()
  const base = safeParse(savedSnapshot.value)
  let n = 0
  group.fields.forEach((field) => {
    if (cur[field.key] !== base[field.key]) n += 1
  })
  if (group.key === 'integrations') {
    STORAGE_FIELDS.forEach((field) => {
      if (cur[field.key] !== base[field.key]) n += 1
    })
  }
  if (group.key === 'seo' && cur['seo.redirects'] !== base['seo.redirects']) n += 1
  return n
}

function readTab() {
  const raw = route.query.tab
  const tab = Array.isArray(raw) ? raw[0] : raw
  const normalized = tab === 'beian' ? 'footer' : tab
  if (GROUPS.some((g) => g.key === normalized)) activeTab.value = normalized
}

function selectTab(key) {
  activeTab.value = key
  const query = { ...route.query, tab: key }
  router.replace({ query })
}

async function load() {
  loading.value = true
  initForm()
  redirects.value = []
  try {
    const data = await api.get('/settings')
    const settings = (data && data.settings) || {}
    ALL_FIELDS.forEach((field) => {
      if (Object.prototype.hasOwnProperty.call(settings, field.key)) {
        form[field.key] = normalize(field, settings[field.key])
      }
    })
    redirects.value = parseRedirects(settings['seo.redirects'])
    savedSnapshot.value = JSON.stringify(buildPayload())
  } catch {
    savedSnapshot.value = JSON.stringify(buildPayload())
  } finally {
    loading.value = false
  }
}

function addRedirect() {
  redirects.value.push({ from: '', to: '' })
}

function validRedirectUrl(value) {
  return (
    (value.startsWith('/') && !value.startsWith('//')) ||
    /^https?:\/\/\S+$/i.test(value)
  )
}

function validate() {
  for (const group of GROUPS) {
    for (const field of group.fields) {
      const value = String(form[field.key] || '').trim()
      if (field.required && !value) {
        activeTab.value = group.key
        selectTab(group.key)
        ElMessage.warning(`请填写「${field.label}」`)
        return false
      }
      if (field.key === 'site.url' && value && !/^https?:\/\/\S+$/i.test(value)) {
        activeTab.value = 'general'
        selectTab('general')
        ElMessage.warning('站点地址需以 http:// 或 https:// 开头')
        return false
      }
    }
  }

  if (String(form['storage.driver'] || '') === 's3') {
    const missing = STORAGE_FIELDS.find(
      (field) =>
        (field.key === 'storage.endpoint' || field.key === 'storage.bucket') &&
        !String(form[field.key] || '').trim()
    )
    if (missing) {
      selectTab('integrations')
      ElMessage.warning(`S3 直传需要填写「${missing.label}」`)
      return false
    }
  }

  for (const row of redirects.value) {
    if (!row.from.trim() && !row.to.trim()) continue
    if (!row.from.trim() || !row.to.trim()) {
      selectTab('seo')
      ElMessage.warning('重定向规则的旧路径与新地址都不能为空')
      return false
    }
    if (!validRedirectUrl(row.from.trim()) || !validRedirectUrl(row.to.trim())) {
      selectTab('seo')
      ElMessage.warning('重定向地址需以 /、http:// 或 https:// 开头')
      return false
    }
  }
  return true
}

async function save() {
  if (!canWrite.value) {
    ElMessage.warning('当前账号没有修改设置的权限')
    return
  }
  if (!validate()) return
  saving.value = true
  try {
    const payload = buildPayload()
    await api.put('/settings', { settings: payload })
    savedSnapshot.value = JSON.stringify(payload)
    // 上传分支依赖 storage.driver，保存后让媒体库缓存失效
    resetStorageDriver()
    ElMessage.success('设置已保存')
    if (session.site) {
      if (payload['site.title']) session.site.title = payload['site.title']
      if (payload['site.url']) session.site.url = payload['site.url']
    }
  } catch {
    /* api 已提示 */
  } finally {
    saving.value = false
  }
}

async function rotateSettingsKey() {
  try {
    await ElMessageBox.confirm(
      '轮换设置加密密钥会重新加密所有含密钥/密码的设置项，并生成新的 data/settings.key。旧密钥将无法解密新数据，请确认后继续（若使用环境变量 KERNPAD_SETTINGS_KEY，请在环境变量中轮换）。',
      '轮换设置加密密钥',
      { confirmButtonText: '确认轮换', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  try {
    const r = await api.post('/ops/settings/rotate-key')
    ElMessage.success(`已轮换设置加密密钥（${r.rotated ?? 0} 项）`)
  } catch {
    /* api 已提示 */
  }
}

async function reset() {
  try {
    await ElMessageBox.confirm('放弃所有未保存的修改，恢复为服务器上的设置？', '放弃更改', {
      confirmButtonText: '放弃更改',
      cancelButtonText: '继续编辑',
      type: 'warning'
    })
  } catch {
    return
  }
  await load()
}

async function clearCache() {
  try {
    await ElMessageBox.confirm('清理页面与对象缓存？清理后首次访问会稍慢，但不会删除内容。', '清理缓存', {
      confirmButtonText: '清理',
      cancelButtonText: '取消',
      type: 'info'
    })
  } catch {
    return
  }
  clearingCache.value = true
  try {
    await api.post('/ops/cache/clear')
    ElMessage.success('缓存已清理')
  } catch {
    /* api 已提示 */
  } finally {
    clearingCache.value = false
  }
}

function pickImage(field) {
  imageField.value = field.key
  mediaPicker.value?.open()
}

function onMediaSelected(media) {
  if (media && imageField.value) form[imageField.value] = media.url
}

function openSite() {
  window.open(session.site.url || location.origin, '_blank', 'noopener')
}

onMounted(() => {
  readTab()
  load()
})

watch(
  () => route.query.tab,
  () => readTab()
)
</script>

<style scoped>
.settings-pane {
  min-width: 0;
  padding-bottom: 92px;
}

.nav-label {
  flex: 1;
  text-align: left;
}

.dirty-count {
  min-width: 17px;
  height: 17px;
  padding: 0 4px;
  border-radius: 6px;
  background: #eef0fe;
  color: #4f46e5;
  font-size: 10px;
  font-weight: 700;
  display: inline-flex;
  align-items: center;
  justify-content: center;
}

.settings-nav-item.active .dirty-count {
  background: #4f46e5;
  color: #fff;
}

.settings-fields .settings-field:last-child {
  border-bottom: none;
}

.storage-card {
  margin-top: 22px;
  padding: 18px 20px 8px;
  border-radius: 16px;
  border: 1px solid var(--kp-line-soft, #eef0f7);
  background: var(--el-fill-color-extra-light, #fafafc);
}

.storage-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.storage-head h3 {
  margin: 0;
  font-size: 14px;
  font-weight: 650;
  color: var(--kp-ink, #171a2e);
}

.storage-head p {
  margin: 6px 0 0;
  max-width: 560px;
  font-size: 12.5px;
  line-height: 1.7;
  color: var(--kp-muted, #6b7280);
}

.storage-head .el-tag {
  flex: none;
  margin-top: 2px;
}

.storage-head-actions {
  flex: none;
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.storage-head-actions .el-tag {
  margin-top: 0;
}

.guide-body {
  min-height: 120px;
}

.guide-meta {
  display: grid;
  gap: 8px;
  padding: 12px 14px;
  border: 1px solid #eef0f7;
  border-radius: 10px;
  background: #fafaff;
}

.guide-meta-row {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.guide-key {
  flex: none;
  width: 64px;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
}

.guide-origin {
  font-family: var(--kp-mono, ui-monospace, monospace);
  font-size: 11.5px;
  color: #4b5069;
  background: #fff;
  border: 1px solid #eef0f7;
  border-radius: 6px;
  padding: 2px 8px;
  overflow-wrap: anywhere;
}

.guide-section {
  margin-top: 18px;
}

.guide-section h4 {
  margin: 0 0 8px;
  font-size: 12.5px;
  font-weight: 650;
  color: #1f2340;
}

.guide-list {
  margin: 0;
  padding-left: 18px;
  display: grid;
  gap: 6px;
  font-size: 12px;
  line-height: 1.7;
  color: #4b5069;
  overflow-wrap: anywhere;
}

.guide-list li::marker {
  color: #a5b4fc;
}

.guide-pre {
  margin: 0;
  padding: 12px 14px;
  max-height: 340px;
  overflow: auto;
  border: 1px solid #eef0f7;
  border-radius: 10px;
  background: #f7f8fc;
  font-family: var(--kp-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 11.5px;
  line-height: 1.7;
  color: #374151;
  white-space: pre;
  tab-size: 2;
}

.guide-empty {
  padding: 28px 0;
  text-align: center;
  font-size: 12px;
  color: var(--kp-muted, #6b7280);
}

.storage-card .settings-field {
  border-bottom-color: var(--kp-line-soft, #f5f5fa);
}

.storage-hint {
  margin-top: 12px;
}

.settings-extra {
  margin-top: 20px;
  padding-top: 18px;
  border-top: 1px dashed #e9eaf3;
}

.extra-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 12px;
}

.extra-head h3,
.cache-action h3 {
  margin: 0;
  font-size: 13px;
  color: #1f2340;
}

.extra-head p,
.cache-action p {
  margin: 4px 0 0;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
}

.redirect-list {
  display: grid;
  gap: 8px;
}

.redirect-row {
  display: grid;
  grid-template-columns: 1fr 18px 1fr 28px;
  gap: 8px;
  align-items: center;
}

.redirect-row .arrow {
  color: #b0b4c4;
  justify-self: center;
}

.redirect-empty {
  border: 1px dashed #e6e8f0;
  border-radius: 10px;
  padding: 18px;
  text-align: center;
  font-size: 11.5px;
  color: #b0b4c4;
}

.redirects-block .sf-hint {
  margin-top: 8px;
}

.redirects-block code {
  font-family: var(--kp-mono, ui-monospace, monospace);
  background: #f6f7fb;
  border-radius: 4px;
  padding: 1px 4px;
}

.cache-action {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 20px;
}

.note-extra {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  background: #f8f9ff;
  border: 1px solid #e8eaff;
  border-radius: 10px;
  padding: 12px 14px;
  color: #4b5069;
}

.note-extra .el-icon {
  color: #6366f1;
  margin-top: 2px;
  flex: none;
}

.note-extra p {
  margin: 0;
  font-size: 11.5px;
  line-height: 1.7;
}

.footer-preview-wrap {
  margin-bottom: 6px;
  padding: 14px;
  border-radius: 12px;
  background: #fafaff;
  border: 1px solid #eef0f7;
}

.preview-label {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  margin-bottom: 9px;
}

.preview-label span {
  font-size: 12px;
  font-weight: 650;
  color: #1f2340;
}

.preview-label small {
  font-size: 10.5px;
  color: var(--kp-muted, #6b7280);
}

.footer-preview .fp-url {
  margin-left: auto;
  font-family: var(--kp-mono, ui-monospace, monospace);
  font-size: 9.5px;
  color: var(--kp-muted, #6b7280);
  background: #fff;
  border-radius: 4px;
  padding: 1px 7px;
}

.footer-preview .fp-links {
  display: flex;
  justify-content: center;
  gap: 14px;
  flex-wrap: wrap;
  margin-top: 10px;
  padding-top: 9px;
  border-top: 1px solid #f1f2f8;
  font-size: 9.5px;
  color: #b0b4c4;
}

.footer-preview .fp-line.beian {
  font-family: var(--kp-mono, ui-monospace, monospace);
  font-size: 9.5px;
}

.sb-text {
  flex: 1;
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.sb-text strong {
  font-size: 12px;
  color: #1f2340;
}

.sb-text span {
  font-size: 10.5px;
  color: var(--kp-muted, #6b7280);
}

.sb-actions {
  display: flex;
  gap: 8px;
}

.nav-skeleton {
  height: 36px;
  margin: 4px;
  border-radius: 8px;
  background: #f2f3f9;
}

.head-skeleton {
  height: 44px;
  border-radius: 8px;
  background: #f2f3f9;
  margin-bottom: 20px;
}

.field-skeleton {
  display: grid;
  grid-template-columns: 190px 1fr;
  gap: 24px;
  padding: 16px 0;
  border-bottom: 1px solid #f5f5fa;
}

.fs-label {
  height: 12px;
  width: 60%;
  border-radius: 5px;
  background: #f2f3f9;
}

.fs-input {
  height: 32px;
  border-radius: 8px;
  background: #f7f7fc;
}

@media (max-width: 900px) {
  .settings-pane {
    padding-bottom: 84px;
  }

  .settings-nav {
    position: static;
    display: flex;
    gap: 4px;
    overflow-x: auto;
    padding: 6px;
  }

  .settings-nav-item {
    flex: none;
    margin-bottom: 0;
  }

  .settings-nav-item .nav-label {
    white-space: nowrap;
  }

  .settings-field {
    grid-template-columns: 1fr;
    gap: 8px;
    padding: 12px 0;
  }

  .settings-field .sf-label {
    padding-top: 0;
  }

  .settings-field .sf-control {
    max-width: none;
  }

  .redirect-row {
    grid-template-columns: 1fr 16px 1fr 26px;
  }

  .field-skeleton {
    grid-template-columns: 1fr;
    gap: 8px;
  }
}

@media (max-width: 560px) {
  .redirect-row {
    grid-template-columns: 1fr;
  }

  .redirect-row .arrow {
    display: none;
  }

  .cache-action {
    flex-direction: column;
    align-items: flex-start;
  }

  .storage-head {
    flex-direction: column;
    gap: 10px;
  }

  .storage-head-actions {
    width: 100%;
  }

  .sb-text {
    display: none;
  }
}
</style>
