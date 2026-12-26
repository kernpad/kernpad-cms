<template>
  <div class="editor-page" :class="{ 'is-focus': focusMode, 'editor-locked': !!lockOther }" v-loading="loading">
    <div v-if="tabs.length" class="editor-tabs">
      <div
        v-for="tab in tabs"
        :key="tab.id"
        class="editor-tab"
        :class="{ active: tab.id === currentTabKey }"
        @click="openTab(tab)"
      >
        <span class="editor-tab-title">{{ tab.title || '未命名内容' }}</span>
        <el-icon class="editor-tab-close" @click.stop="closeTab(tab)"><Close /></el-icon>
      </div>
      <el-button link size="small" class="editor-tab-add" title="新建编辑标签" @click="newTab">
        <el-icon><Plus /></el-icon>
      </el-button>
    </div>
    <div class="editor-topbar">
      <div class="e-title">
        <el-button link class="back-btn" title="返回内容列表" @click="goBack">
          <el-icon :size="18"><ArrowLeft /></el-icon>
        </el-button>
        <div class="e-title-main">
          <div class="e-title-line">
            <span class="doc-title">{{ form.title || '未命名内容' }}</span>
          </div>
          <div class="e-title-meta">
            <span class="status-pill" :class="statusClass(form.status)">
              <span class="kp-dot"></span>{{ statusLabel(form.status) }}
            </span>
            <span class="save-hint" :class="{ saved: !dirty && !saving }">
              <el-icon><CircleCheck v-if="!dirty" /><Clock v-else /></el-icon>
              <span class="save-text">{{ saveHint || (dirty ? '有未保存的更改' : '所有更改已保存') }}</span>
            </span>
            <span v-if="lastSavedLabel" class="last-saved" title="最近一次保存成功的时间">
              最后保存 {{ lastSavedLabel }}
            </span>
          </div>
        </div>
      </div>
      <div class="editor-actions">
        <el-button
          :type="focusMode ? 'primary' : undefined"
          :disabled="loading"
          :title="focusMode ? '退出专注模式（Esc）' : '专注模式：只留正文'"
          :aria-label="focusMode ? '退出专注模式' : '专注模式'"
          @click="toggleFocus"
        >
          <el-icon><FullScreen /></el-icon>
          <span class="btn-label">{{ focusMode ? '退出专注' : '专注' }}</span>
        </el-button>
        <el-dropdown
          v-if="isNew"
          trigger="click"
          :disabled="loading"
          popper-class="editor-type-popper"
          @command="switchNewType"
        >
          <el-button class="editor-type-trigger" :disabled="loading" title="切换内容类型">
            <el-icon>
              <Collection v-if="form.type === 'page'" />
              <Document v-else />
            </el-icon>
            <span class="editor-type-label">{{ form.type === 'page' ? '页面' : '文章' }}</span>
            <el-icon class="editor-type-arrow"><ArrowDown /></el-icon>
          </el-button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item command="post" :class="{ 'is-current': form.type === 'post' }">
                <span class="editor-type-item">
                  <el-icon><Document /></el-icon>
                  <span>文章</span>
                  <el-icon v-if="form.type === 'post'" class="editor-type-check"><Check /></el-icon>
                </span>
              </el-dropdown-item>
              <el-dropdown-item command="page" :class="{ 'is-current': form.type === 'page' }">
                <span class="editor-type-item">
                  <el-icon><Collection /></el-icon>
                  <span>页面</span>
                  <el-icon v-if="form.type === 'page'" class="editor-type-check"><Check /></el-icon>
                </span>
              </el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
        <el-button :disabled="loading" :title="t('contentedit.preview')" :aria-label="t('contentedit.preview')" @click="openPreview">
          <el-icon><View /></el-icon>
          <span class="btn-label btn-label--secondary">{{ t('contentedit.preview') }}</span>
        </el-button>
        <el-button
          v-if="form.id && form.status !== 'published'"
          :disabled="loading"
          :loading="previewLinkLoading"
          :title="t('contentedit.previewHint')"
          :aria-label="t('contentedit.copyPreview')"
          @click="copyPreviewLink"
        >
          <el-icon><Link /></el-icon>
          <span class="btn-label btn-label--secondary">{{ t('contentedit.copyPreview') }}</span>
        </el-button>
        <el-button
          :disabled="loading"
          :loading="dupLoading"
          :title="t('contentedit.duplicatesTitle')"
          :aria-label="t('contentedit.duplicates')"
          @click="checkDuplicates"
        >
          <el-icon><CopyDocument /></el-icon>
          <span class="btn-label btn-label--secondary">{{ t('contentedit.duplicates') }}</span>
        </el-button>
        <el-button v-if="form.id" :disabled="loading" title="修订历史" aria-label="修订历史" @click="openRevisions">
          <el-icon><Clock /></el-icon>
          <span class="btn-label btn-label--secondary">修订历史</span>
        </el-button>
        <el-button v-if="form.id" :disabled="loading" title="协作批注" aria-label="协作批注" @click="openNotes">
          <el-icon><ChatDotRound /></el-icon>
          <span class="btn-label btn-label--secondary">协作批注</span>
          <span v-if="notes.length" class="notes-count">{{ notes.length }}</span>
        </el-button>
        <el-button
          :disabled="loading"
          :loading="saving"
          :title="t('contentedit.saveDraft')"
          :aria-label="t('contentedit.saveDraft')"
          @click="saveDraft"
        >
          <el-icon><Document /></el-icon>
          <span class="btn-label btn-label--secondary">{{ t('contentedit.saveDraft') }}</span>
        </el-button>
        <el-button
          v-if="showSubmitReview"
          :disabled="loading"
          :loading="submittingReview"
          :title="t('contentedit.submitReview')"
          :aria-label="t('contentedit.submitReview')"
          @click="submitReview"
        >
          <el-icon><Stamp /></el-icon>
          <span class="btn-label">{{ t('contentedit.submitReview') }}</span>
        </el-button>
        <el-button
          type="primary"
          class="primary-action"
          :disabled="loading"
          title="打开发布设置"
          aria-label="打开发布设置"
          @click="openPublishDrawer"
        >
          <el-icon><Promotion /></el-icon>
          <span class="btn-label">{{ primaryLabel }}</span>
        </el-button>
      </div>
    </div>

    <div v-if="form.status === 'pending_review'" class="review-banner">
      <el-icon><Clock /></el-icon>
      <span class="grow">
        {{ t('contentedit.pendingNotice') }}
      </span>
      <el-button
        v-if="can('content:approve')"
        size="small"
        type="warning"
        :loading="approving"
        @click="approveContent"
      >
        {{ t('contentedit.approve') }}
      </el-button>
      <el-button
        v-if="can('content:approve')"
        size="small"
        type="danger"
        plain
        @click="rejectContent"
      >
        {{ t('contentedit.reject') }}
      </el-button>
    </div>

    <div v-if="lockOther" class="review-banner lock-banner">
      <el-icon><Lock /></el-icon>
      <span class="grow">
        {{ lockOther.user_name || lockOther.user_id }} 正在编辑这篇内容（{{ formatDate(lockOther.expires_at) }} 自动释放），当前为只读。请等待对方保存离开，或让有权限的成员强制接管。
      </span>
      <el-button v-if="can('content:update:any')" size="small" type="warning" :loading="lockBusy" @click="takeoverLock">强制接管</el-button>
      <el-button size="small" @click="refreshLock">刷新</el-button>
    </div>

    <div v-if="localDraftVisible" class="draft-banner">
      <el-icon><Document /></el-icon>
      <span class="grow">
        {{ t('contentedit.autosave', { time: formatDate(localDraftAt) }) }}
      </span>
      <el-button size="small" @click="discardLocalDraft">{{ t('contentedit.discard') }}</el-button>
      <el-button size="small" type="primary" @click="restoreLocalDraft">{{ t('contentedit.restoreDraft') }}</el-button>
    </div>

      <div v-if="staleNote" class="kp-card" style="margin: 12px 0; border-color: #f2c94c; background: #fff8e1">
        <div style="padding: 10px 14px; font-size: 13px; color: #8a6d00">⚠ {{ staleNote }}</div>
      </div>
    <div v-if="!loading" class="editor-grid">
      <div class="editor-main">
        <div class="kp-card editor-title-card">
          <input
            v-model="form.title"
            class="editor-title-input"
            aria-label="内容标题"
            :placeholder="t('contentedit.titlePlaceholder')"
            maxlength="200"
            @input="onTitleInput"
          />
          <div class="slug-row">
            <span class="slug-prefix">{{ slugPrefix }}</span>
            <el-input
              v-model="form.slug"
              class="slug-input"
              placeholder="your-slug"
              @input="onSlugInput"
            />
          </div>
        </div>

        <div class="kp-card editor-split">
          <div class="split-head">
            <div class="left">
              <span class="kp-label">{{ t('contentedit.body') }}</span>
              <span class="word-count">{{ t('contentedit.words', { count: words }) }}</span>
            </div>
            <div class="right">
              <el-button size="small" class="insert-link-btn" @click="openLinkPicker">
                <el-icon><Link /></el-icon>
                <span class="btn-label">{{ t('contentedit.insertLink') }}</span>
              </el-button>
              <el-button size="small" class="ai-open-btn" title="AI 助手" aria-label="AI 助手" @click="aiVisible = true">
                <el-icon><MagicStick /></el-icon>
                <span class="btn-label">AI 助手</span>
              </el-button>
              <el-radio-group v-model="mobileTab" size="small" class="mobile-switch">
                <el-radio-button value="write">{{ t('contentedit.write') }}</el-radio-button>
                <el-radio-button value="preview">{{ t('contentedit.preview') }}</el-radio-button>
              </el-radio-group>
              <span class="desktop-only faint">{{ t('contentedit.livePreview') }}</span>
            </div>
          </div>
          <div class="split-panes" :class="{ 'mobile-preview': mobileTab === 'preview' }">
            <div class="split-pane editor-pane">
              <textarea
                ref="contentInput"
                v-model="form.content_raw"
                class="md-editor"
                :placeholder="t('contentedit.editorPlaceholder')"
                spellcheck="false"
              ></textarea>
            </div>
            <div class="split-pane preview-pane">
              <div class="md-preview-pane">
                <MarkdownPreview :source="form.content_raw" />
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <el-drawer
      v-model="publishDrawer"
      title="发布设置"
      size="min(420px, 94vw)"
      class="publish-drawer"
    >
      <div class="publish-panel">
        <div v-if="outline.length" class="kp-card aside-card outline-card">
          <div class="aside-card-head">
            <span>{{ t('contentedit.outline') }}</span>
            <span class="faint text-xs">{{ t('contentedit.outlineCount', { count: outline.length }) }}</span>
          </div>
          <div class="outline-list">
            <button
              v-for="(item, index) in outline"
              :key="`${item.index}-${index}`"
              type="button"
              class="outline-item"
              :class="`lv${item.level}`"
              :title="item.text"
              @click="jumpToHeading(item)"
            >
              {{ item.text }}
            </button>
          </div>
        </div>
        <div class="kp-card aside-card">
          <div class="aside-card-head">
            <span>{{ t('common.publish') }}</span>
            <span class="faint text-xs">v{{ form.version || 0 }}</span>
          </div>
          <div class="aside-card-body">
            <div class="aside-field">
              <label class="f-label">{{ t('contentedit.status') }}</label>
              <el-select v-model="form.status" style="width: 100%">
                <el-option :label="t('common.draft')" value="draft" />
                <el-option :label="t('common.published')" value="published" />
                <el-option :label="t('contentedit.scheduled')" value="scheduled" />
                <el-option :label="t('status.archived')" value="archived" />
              </el-select>
            </div>
            <div v-if="form.status === 'scheduled'" class="aside-field">
              <label class="f-label">{{ t('contentedit.scheduledAt') }}</label>
              <el-date-picker
                v-model="form.scheduled_at"
                type="datetime"
                :placeholder="t('contentedit.scheduledPlaceholder')"
                format="YYYY-MM-DD HH:mm"
                value-format="YYYY-MM-DDTHH:mm:ssZ"
                style="width: 100%"
              />
            </div>
            <div class="aside-field">
              <label class="f-label">{{ t('contentedit.featuredBox') }}</label>
              <div class="flag-row">
                <span>{{ t('contentedit.pinned') }}</span>
                <el-switch v-model="form.pinned" />
              </div>
              <div class="flag-row">
                <span>{{ t('contentedit.featured') }}</span>
                <el-switch v-model="form.featured" />
              </div>
              <div class="flag-row">
                <span>仅会员可见</span>
                <el-switch v-model="form.access" active-value="members" inactive-value="public" />
              </div>
              <div class="kp-form-hint">{{ t('contentedit.featuredHint') }}</div>
            </div>
            <div class="aside-field">
              <label class="f-label">内容语言</label>
              <el-select v-model="form.lang" style="width: 100%">
                <el-option label="中文" value="zh-CN" />
                <el-option label="English" value="en" />
              </el-select>
              <el-button v-if="form.id" link type="primary" style="margin-top: 6px" @click="createTranslation">创建英文版</el-button>
              <el-button v-if="form.id && form.lang && form.lang !== 'zh-CN'" link type="primary" style="margin-top: 4px" @click="pullSource">用原文覆盖正文</el-button>
              <el-button v-if="form.id && form.lang && form.lang !== 'zh-CN'" link type="primary" style="margin-top: 4px" @click="openSegments">段落对照</el-button>
            </div>
            <div class="aside-meta">
              <div><span>{{ t('contentedit.createdAt') }}</span><span>{{ formatDate(form.created_at) || '—' }}</span></div>
              <div><span>{{ t('contentedit.updatedAt') }}</span><span>{{ formatDate(form.updated_at) || '—' }}</span></div>
              <div v-if="form.published_at">
                <span>{{ t('common.publish') }}</span><span>{{ formatDate(form.published_at) }}</span>
              </div>
            </div>
          </div>
        </div>

        <div v-if="form.type === 'page'" class="kp-card aside-card">
          <div class="aside-card-head"><span>{{ t('contentedit.template') }}</span></div>
          <div class="aside-card-body">
            <el-select v-model="form.template" :placeholder="t('contentedit.defaultTemplate')" style="width: 100%">
              <el-option v-for="t in pageTemplates" :key="t.id" :label="t.name" :value="t.id" />
            </el-select>
            <div class="kp-form-hint">{{ activeTemplateDesc }}</div>
          </div>
        </div>

        <div class="kp-card aside-card">
          <div class="aside-card-head"><span>内容类型 / 自定义字段</span></div>
          <div class="aside-card-body">
            <el-input v-model="form.custom_type" placeholder="内容类型标识（可留空）" style="margin-bottom: 8px" />
            <el-input v-model="form.custom_fields" type="textarea" :rows="5" placeholder='{"key":"value"} 自定义字段 JSON' />
            <div class="kp-form-hint">先在「社区与表单 → 内容类型」定义字段，这里按 JSON 填值；前台会自动渲染。</div>
          </div>
        </div>

        <div class="kp-card aside-card">
          <div class="aside-card-head"><span>{{ t('contentedit.taxonomies') }}</span></div>
          <div class="aside-card-body">
            <div v-if="form.type === 'post'" class="aside-field">
              <label class="f-label">{{ t('contentedit.category') }}</label>
              <el-select
                v-model="form.category_ids"
                multiple
                filterable
                allow-create
                default-first-option
                :reserve-keyword="false"
                collapse-tags
                collapse-tags-tooltip
                :placeholder="t('contentedit.categoryPlaceholder')"
                style="width: 100%"
              >
                <el-option
                  v-for="cat in categories"
                  :key="cat.id"
                  :label="cat.count != null ? `${cat.name} (${cat.count})` : cat.name"
                  :value="cat.id"
                />
              </el-select>
              <div class="kp-form-hint">{{ t('contentedit.categoryHint') }}</div>
            </div>
            <div v-if="form.type === 'post'" class="aside-field">
              <label class="f-label">{{ t('contentedit.tags') }}</label>
              <el-select
                v-model="form.tag_ids"
                multiple
                filterable
                allow-create
                default-first-option
                :reserve-keyword="false"
                collapse-tags
                collapse-tags-tooltip
                :placeholder="t('contentedit.tagsPlaceholder')"
                style="width: 100%"
              >
                <el-option v-for="tag in tags" :key="tag.id" :label="tag.name" :value="tag.id" />
              </el-select>
              <div class="kp-form-hint">{{ t('contentedit.tagsHint') }}</div>
            </div>
            <div v-if="form.type === 'page'" class="kp-form-hint">
              {{ t('contentedit.pageNoTaxonomy') }}
            </div>
          </div>
        </div>

        <div class="kp-card aside-card">
          <div class="aside-card-head"><span>{{ t('contentedit.cover') }}</span></div>
          <div class="aside-card-body">
            <div class="cover-box">
              <img v-if="form.cover_url" :src="mediaUrl(form.cover_url)" :alt="t('contentedit.coverAlt')" />
              <div v-else class="cover-empty">
                <el-icon :size="24"><Picture /></el-icon>
                <span>{{ t('contentedit.noCover') }}</span>
              </div>
              <div class="cover-actions">
                <el-button size="small" @click="mediaPicker?.open()">
                  {{ form.cover_url ? t('contentedit.changeCover') : t('contentedit.pickCover') }}
                </el-button>
                <el-button v-if="form.cover_url" size="small" link type="danger" @click="removeCover">
                  {{ t('contentedit.remove') }}
                </el-button>
              </div>
            </div>
          </div>
        </div>

        <div class="kp-card aside-card">
          <div class="aside-card-head"><span>{{ t('contentedit.excerpt') }}</span></div>
          <div class="aside-card-body">
            <el-input
              v-model="form.excerpt"
              type="textarea"
              :rows="3"
              maxlength="300"
              show-word-limit
              :placeholder="t('contentedit.excerptPlaceholder')"
            />
          </div>
        </div>

        <div class="kp-card aside-card">
          <div class="aside-card-head"><span>SEO</span></div>
          <div class="aside-card-body">
            <div class="aside-field">
              <label class="f-label">{{ t('contentedit.seoTitle') }}</label>
              <el-input
                v-model="form.seo_title"
                maxlength="60"
                show-word-limit
                :placeholder="t('contentedit.seoTitlePlaceholder')"
              />
            </div>
            <div class="aside-field">
              <label class="f-label">{{ t('contentedit.seoDesc') }}</label>
              <el-input
                v-model="form.seo_description"
                type="textarea"
                :rows="3"
                maxlength="160"
                show-word-limit
                :placeholder="t('contentedit.seoDescPlaceholder')"
              />
            </div>
          </div>
        </div>
      </div>
      <template #footer>
        <div class="publish-drawer-footer">
          <el-button :disabled="saving || publishing" @click="saveDraftFromDrawer">
            {{ t('contentedit.saveDraft') }}
          </el-button>
          <el-button
            v-if="showSubmitReview"
            :disabled="saving || publishing"
            :loading="submittingReview"
            @click="submitReview"
          >
            {{ t('contentedit.submitReview') }}
          </el-button>
          <el-button
            type="primary"
            class="publish-submit"
            :loading="publishing"
            @click="handlePrimary"
          >
            {{ primaryLabel }}
          </el-button>
        </div>
      </template>
    </el-drawer>

    <MediaPicker
      ref="mediaPicker"
      v-model="form.cover_media_id"
      :model-url="form.cover_url"
      :title="t('contentedit.pickCoverTitle')"
      @update:model-url="form.cover_url = $event"
      @selected="onCoverSelected"
    />

    <el-dialog
      v-model="previewVisible"
      width="min(860px, 92vw)"
      top="6vh"
      class="preview-dialog"
      destroy-on-close
    >
      <div class="preview-article">
        <div class="preview-kicker">{{ form.type === 'page' ? t('contentedit.pagePreview') : t('contentedit.postPreview') }}</div>
        <h2>{{ form.title || t('common.untitledTitle') }}</h2>
        <div class="preview-sub">
          {{ slugPrefix }}{{ form.slug || 'your-slug' }} · {{ statusLabel(form.status) }}
        </div>
        <div class="md-body" v-html="renderedPreview"></div>
        <div v-if="!form.content_raw" class="faint" style="padding: 24px 0">{{ t('contentedit.emptyBody') }}</div>
      </div>
      <template #footer>
        <el-button @click="previewVisible = false">{{ t('common.close') }}</el-button>
        <el-button v-if="form.status === 'published'" type="primary" @click="openFront">
          {{ t('contentedit.openSite') }}
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="conflictVisible" title="内容已在别处更新" width="min(540px, 92vw)">
      <div class="conflict-body">
        <p>保存时检测到版本冲突，服务器上的内容比你的编辑更新。请选择处理方式。</p>
        <div v-if="conflictCurrent" class="conflict-card">
          <div class="cc-title">{{ conflictCurrent.title || '（无标题）' }}</div>
          <div class="cc-meta">
            服务器版本 v{{ conflictCurrent.version }} ·
            {{ formatDate(conflictCurrent.updated_at) }}
            <template v-if="conflictCurrent.author_name"> · {{ conflictCurrent.author_name }}</template>
          </div>
          <div v-if="conflictCurrent.excerpt" class="cc-excerpt">{{ conflictCurrent.excerpt }}</div>
        </div>
        <p class="faint text-xs">
          「重新加载」会放弃你当前的修改并载入服务器版本；「覆盖保存」会用当前编辑内容覆盖服务器版本。
        </p>
      </div>
      <template #footer>
        <el-button @click="conflictVisible = false">继续编辑</el-button>
        <el-button @click="reloadConflict">重新加载</el-button>
        <el-button type="danger" :loading="saving" @click="overwriteConflict">覆盖保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="linkVisible" title="插入站内链接" width="min(580px, 92vw)" destroy-on-close>
      <div class="link-search-row">
        <el-input
          v-model="linkQuery"
          placeholder="搜索文章或页面标题…"
          clearable
          @keyup.enter="searchLinks"
        >
          <template #prefix><el-icon><Search /></el-icon></template>
        </el-input>
        <el-select v-model="linkType" style="width: 104px" @change="searchLinks">
          <el-option :label="t('common.all')" value="" />
          <el-option label="文章" value="post" />
          <el-option label="页面" value="page" />
        </el-select>
        <el-button type="primary" :loading="linkLoading" @click="searchLinks">{{ t('common.search') }}</el-button>
      </div>
      <div v-loading="linkLoading" class="link-results">
        <button v-for="item in linkResults" :key="item.id" type="button" class="link-result" @click="insertLink(item)">
          <div class="lr-title">{{ item.title || '（无标题）' }}</div>
          <div class="lr-meta">
            <el-tag size="small" :type="item.type === 'page' ? 'warning' : 'info'" effect="light">
              {{ item.type === 'page' ? '页面' : '文章' }}
            </el-tag>
            <span class="mono lr-path">/{{ item.type === 'page' ? '' : 'posts/' }}{{ item.slug }}</span>
            <el-tag size="small" effect="plain" :type="item.status === 'published' ? 'success' : 'info'">
              {{ statusLabel(item.status) }}
            </el-tag>
          </div>
        </button>
        <div v-if="!linkLoading && !linkResults.length" class="link-empty">没有找到匹配的内容</div>
      </div>
      <template #footer>
        <el-button @click="linkVisible = false">{{ t('common.cancel') }}</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="dupVisible" :title="t('contentedit.duplicatesTitle')" width="min(680px, 92vw)" destroy-on-close>
      <p class="dup-tip">{{ t('contentedit.duplicatesFound', { count: dupMatches.length }) }}</p>
      <div class="dup-list">
        <div v-for="item in dupMatches" :key="item.id" class="dup-row">
          <div class="dup-main">
            <div class="dup-title">{{ item.title || t('common.untitledTitle') }}</div>
            <div class="dup-meta">
              <el-tag size="small" :type="item.type === 'page' ? 'warning' : 'info'" effect="light">
                {{ item.type === 'page' ? t('contentedit.duplicatesTypePage') : t('contentedit.duplicatesTypePost') }}
              </el-tag>
              <span class="dup-score">{{ t('contentedit.duplicatesScore') }} {{ dupPercent(item.score) }}</span>
            </div>
          </div>
          <a class="dup-link" :href="`/admin/content/${item.id}`" target="_blank" rel="noopener">
            {{ t('contentedit.duplicatesOpen') }}
            <el-icon><TopRight /></el-icon>
          </a>
        </div>
      </div>
      <template #footer>
        <el-button @click="dupVisible = false">{{ t('common.close') }}</el-button>
      </template>
    </el-dialog>

    <el-drawer v-model="aiVisible" title="AI 写作助手" size="min(520px, 94vw)" :z-index="3000">
      <div class="ai-panel">
        <p class="faint ai-tip">由服务端调用你配置的 OpenAI 兼容接口；正文只发送给该接口。</p>
        <div class="ai-actions">
          <el-button :loading="aiBusy" @click="runAI('summary')">生成摘要</el-button>
          <el-button :loading="aiBusy" @click="runAI('titles')">候选标题</el-button>
          <el-button :loading="aiBusy" @click="runAI('seo_description')">生成 SEO 描述</el-button>
          <el-button :loading="aiBusy" @click="runAI('continue')">续写正文</el-button>
          <el-button :loading="aiBusy" @click="runAI('polish')">润色正文</el-button>
          <el-button :loading="aiBusy" @click="runAICover">自动配图</el-button>
        </div>
        <el-alert v-if="aiError" :title="aiError" type="error" :closable="false" show-icon />
        <div v-if="aiTitles.length" class="ai-titles">
          <div v-for="(item, idx) in aiTitles" :key="idx" class="ai-title-row">
            <span>{{ item }}</span>
            <el-button size="small" text type="primary" @click="pickTitle(item)">用这个</el-button>
          </div>
        </div>
        <el-input
          v-if="!aiTitles.length"
          v-model="aiResult"
          type="textarea"
          :rows="12"
          readonly
          placeholder="生成结果会显示在这里"
        />
        <div v-if="aiResult || aiTitles.length" class="ai-apply">
          <el-button
            v-if="aiAction === 'summary'"
            type="primary"
            @click="applySummary"
          >填入摘要</el-button>
          <el-button
            v-if="aiAction === 'seo_description'"
            type="primary"
            @click="applySEO"
          >填入 SEO 描述</el-button>
          <el-button
            v-if="aiAction === 'continue'"
            type="primary"
            @click="applyAppend"
          >追加到正文</el-button>
          <el-button
            v-if="aiAction === 'polish'"
            type="primary"
            @click="applyReplace"
          >替换正文</el-button>
          <el-button @click="aiResult = ''; aiTitles = []">清空</el-button>
        </div>
      </div>
    </el-drawer>
    <el-drawer v-model="notesVisible" title="协作批注" size="min(460px, 94vw)" :z-index="3000">
      <div class="notes-panel">
        <p class="faint notes-tip">给作者或协作者留修改建议；输入 @用户名 可以提醒对应的人。批注不会修改正文。</p>
        <div v-if="notesLoading" class="notes-empty">加载中…</div>
        <div v-else-if="!notes.length" class="notes-empty">还没有批注，写下第一条修改建议吧。</div>
        <div v-for="note in notes" :key="note.id" class="note-item">
          <div class="note-head">
            <strong>{{ note.author || '用户' }}</strong>
            <span class="faint">{{ formatDate(note.created_at) }}</span>
            <el-button v-if="canDeleteNote(note)" link type="danger" size="small" @click="deleteNote(note)">删除</el-button>
          </div>
          <div class="note-body">{{ note.body }}</div>
        </div>
        <div class="note-compose">
          <el-input
            v-model="noteBody"
            type="textarea"
            :rows="4"
            maxlength="2000"
            show-word-limit
            placeholder="写下修改建议，@用户名 可提醒对方…"
          />
          <div class="note-compose-actions">
            <el-button type="primary" :loading="noteSaving" :disabled="!noteBody.trim()" @click="addNote">发表批注</el-button>
          </div>
        </div>
      </div>
    </el-drawer>
    <el-drawer v-model="segVisible" title="段落对照" size="72%">
      <div v-if="segLoading" class="seg-empty">加载中…</div>
      <div v-else-if="!segPairs.length" class="seg-empty">没有可对照的段落。</div>
      <template v-else>
        <div class="seg-table">
          <div v-for="p in segPairs" :key="p.index" class="seg-row" :class="{ same: p.same }">
            <el-checkbox v-model="segChecked[p.index]" />
            <pre class="seg-col seg-src">{{ p.source }}</pre>
            <pre class="seg-col seg-dst">{{ p.target }}</pre>
          </div>
        </div>
        <div class="seg-actions">
          <el-button type="primary" :loading="segSaving" @click="syncSegments">同步选中段落</el-button>
          <span class="seg-hint">只覆盖勾选的段落，其余译文保持不变。</span>
        </div>
      </template>
    </el-drawer>
    <el-drawer v-model="revisionDrawer" title="修订历史" size="min(560px, 94vw)">
      <div class="rev-panel">
        <div class="rev-list" v-loading="revisionLoading">
          <div v-if="!revisionLoading && !revisions.length" class="rev-empty">还没有历史版本。</div>
          <div
            v-for="rev in revisions"
            :key="rev.id"
            class="rev-item"
            :class="{ active: selectedRevision && selectedRevision.id === rev.id }"
            @click="loadRevision(rev)"
          >
            <div class="rev-version">v{{ rev.version }}</div>
            <div class="rev-main">
              <div class="rev-title">{{ rev.title || '未命名内容' }}</div>
              <div class="rev-meta">
                {{ rev.change_summary || '保存' }} · {{ rev.author_name || '系统' }} · {{ formatDate(rev.created_at) }}
              </div>
            </div>
          </div>
        </div>
        <div v-if="selectedRevision" class="rev-detail">
          <div class="rev-detail-head">
            <strong>v{{ selectedRevision.version }} · {{ selectedRevision.title || '未命名内容' }}</strong>
            <div class="rev-detail-actions">
              <el-select
                v-model="revisionCompareTo"
                size="small"
                style="width: 128px"
                @change="refreshRevisionCompare"
              >
                <el-option label="对比当前版本" value="current" />
                <el-option
                  v-for="rev in revisions"
                  :key="'cmp-' + rev.id"
                  :label="'对比 v' + rev.version"
                  :value="rev.id"
                />
              </el-select>
              <el-radio-group v-model="revisionMode" size="small">
                <el-radio-button value="diff">差异</el-radio-button>
                <el-radio-button value="split">并排</el-radio-button>
                <el-radio-button value="raw">原文</el-radio-button>
              </el-radio-group>
              <el-button size="small" @click="downloadRevisionPatch(selectedRevision)">导出补丁</el-button>
              <el-button size="small" type="primary" :loading="revisionRestoring" @click="restoreRevision(selectedRevision)">
                恢复此版本
              </el-button>
            </div>
          </div>
          <div v-if="revisionMode === 'diff'" v-loading="revisionDiffLoading" class="rev-diff">
            <div v-if="revisionDiff" class="rev-diff-stats">
              相对 {{ revisionCompareTo === 'current' ? '当前版本' : ('v' + revisionDiff.to_version) }}：
              <span class="rev-add">+{{ revisionDiff.added }}</span>
              <span class="rev-del">-{{ revisionDiff.removed }}</span>
              <span class="rev-word-stats">字级 +{{ revisionDiff.word_added || 0 }} / -{{ revisionDiff.word_removed || 0 }}</span>
              <span v-if="revisionDiff.title_changed" class="rev-title-change">
                标题：{{ revisionDiff.old_title || '（空）' }} → {{ revisionDiff.new_title || '（空）' }}
              </span>
            </div>
            <template v-if="revisionDiff">
              <div
                v-for="(line, idx) in revisionDiff.lines"
                :key="idx"
                class="rev-line"
                :class="'rev-line--' + line.type"
              >
                <span class="rev-no">{{ line.old_no || '' }}</span>
                <span class="rev-no">{{ line.new_no || '' }}</span>
                <span class="rev-sign">{{ line.type === 'add' ? '+' : line.type === 'del' ? '-' : ' ' }}</span>
                <span class="rev-text">{{ line.text || ' ' }}</span>
              </div>
            </template>
          </div>
          <div v-else-if="revisionMode === 'split'" v-loading="revisionDiffLoading" class="rev-diff rev-split-wrap">
            <template v-if="revisionDiff">
              <div class="rev-diff-stats">
                并排字级对比：<span class="rev-add">+{{ revisionDiff.word_added || 0 }} 字</span>
                <span class="rev-del">-{{ revisionDiff.word_removed || 0 }} 字</span>
              </div>
              <div class="rev-split-head">
                <span>旧版本 v{{ revisionDiff.from_version || selectedRevision.version }}</span>
                <span>{{ revisionCompareTo === 'current' ? ('当前版本 v' + form.version) : ('新版本 v' + revisionDiff.to_version) }}</span>
              </div>
              <div
                v-for="(row, idx) in (revisionDiff.side_by_side || [])"
                :key="'side-' + idx"
                class="rev-split-row"
                :class="'rev-split--' + row.type"
              >
                <div class="rev-split-cell rev-split-old">
                  <span class="rev-no">{{ row.old_no || '' }}</span>
                  <span class="rev-text">
                    <template v-if="row.old_segments && row.old_segments.length">
                      <span
                        v-for="(seg, si) in row.old_segments"
                        :key="si"
                        :class="'w-' + seg.op"
                      >{{ seg.text }}</span>
                    </template>
                    <template v-else>{{ row.old_text || ' ' }}</template>
                  </span>
                </div>
                <div class="rev-split-cell rev-split-new">
                  <span class="rev-no">{{ row.new_no || '' }}</span>
                  <span class="rev-text">
                    <template v-if="row.new_segments && row.new_segments.length">
                      <span
                        v-for="(seg, si) in row.new_segments"
                        :key="si"
                        :class="'w-' + seg.op"
                      >{{ seg.text }}</span>
                    </template>
                    <template v-else>{{ row.new_text || ' ' }}</template>
                  </span>
                </div>
              </div>
              <div v-if="!(revisionDiff.side_by_side && revisionDiff.side_by_side.length)" class="rev-empty">
                两个版本内容相同。
              </div>
            </template>
          </div>
          <pre v-else class="rev-content">{{ selectedRevision.content_raw }}</pre>
        </div>
      </div>
    </el-drawer>

  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  watch
} from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import api, { buildQuery } from '../api'
import { can, session } from '../session'
import {
  absoluteUrl,
  copyText,
  formatDate,
  isSlugValid,
  mediaUrl,
  renderMarkdown,
  slugify,
  statusClass,
  statusLabel,
  wordCount
} from '../utils'
import MarkdownPreview from '../components/MarkdownPreview.vue'
import MediaPicker from '../components/MediaPicker.vue'

const route = useRoute()
const router = useRouter()

const form = reactive({
  id: '',
  type: route.query.type === 'page' ? 'page' : 'post',
  title: '',
  slug: '',
  content_raw: '',
  excerpt: '',
  status: 'draft',
  scheduled_at: '',
  cover_media_id: '',
  cover_url: '',
  seo_title: '',
  seo_description: '',
  category_ids: [],
  tag_ids: [],
  pinned: false,
  featured: false,
  access: 'public',
  lang: 'zh-CN',
  version: 0,
  template: 'default',
  custom_type: '',
  custom_fields: '{}',
  author_name: '',
  created_at: '',
  updated_at: '',
  published_at: ''
})

const loading = ref(true)
const pageTemplates = ref([{ id: 'default', name: '默认页面', description: '使用当前主题渲染' }])

const activeTemplateDesc = computed(() => {
  const hit = pageTemplates.value.find((t) => t.id === form.template)
  return hit ? hit.description || '' : ''
})
const saving = ref(false)
const publishing = ref(false)
const previewLinkLoading = ref(false)
const approving = ref(false)
const submittingReview = ref(false)
const publishDrawer = ref(false)
const notesVisible = ref(false)
const notesLoading = ref(false)
const noteSaving = ref(false)
const notes = ref([])
const noteBody = ref('')
const revisionDrawer = ref(false)
const revisions = ref([])
const revisionLoading = ref(false)
const revisionDetailLoading = ref(false)
const revisionRestoring = ref(false)
const selectedRevision = ref(null)
const revisionDiff = ref(null)
const revisionMode = ref('diff')
const revisionCompareTo = ref('current')
const workflowEnabled = ref(false)
const showSubmitReview = computed(
  () =>
    workflowEnabled.value &&
    !can('content:approve') &&
    !!form.id &&
    form.status !== 'published' &&
    form.status !== 'pending_review'
)
const slugTouched = ref(false)
const categories = ref([])
const tags = ref([])
const mediaPicker = ref(null)
const previewVisible = ref(false)
const mobileTab = ref('write')
const saveHint = ref('')
const lastSavedSnapshot = ref('')
const lastSavedAt = ref('')
const focusMode = ref(false)
const localDraftVisible = ref(false)
const localDraftAt = ref('')
const localDraftData = ref(null)
const tabs = ref([])
const TABS_KEY = 'kp:editor-tabs'
const currentTabKey = computed(() =>
  route.params.id ? String(route.params.id) : `new:${route.query.type === 'page' ? 'page' : 'post'}`
)

function loadTabs() {
  try {
    const raw = JSON.parse(localStorage.getItem(TABS_KEY) || '[]')
    if (Array.isArray(raw)) tabs.value = raw.filter((it) => it && it.id)
  } catch { tabs.value = [] }
}
function persistTabs() {
  try { localStorage.setItem(TABS_KEY, JSON.stringify(tabs.value)) } catch { /* ignore */ }
}
function upsertTab(id, title) {
  if (!id) return
  const key = String(id)
  const existing = tabs.value.find((it) => it.id === key)
  if (existing) {
    if (title) existing.title = title
  } else {
    tabs.value.push({ id: key, title: title || '未命名内容' })
    if (tabs.value.length > 12) {
      const idx = tabs.value.findIndex((it) => it.id !== key)
      if (idx >= 0) tabs.value.splice(idx, 1)
    }
  }
  persistTabs()
}
function removeTab(id) {
  tabs.value = tabs.value.filter((it) => it.id !== id)
  persistTabs()
}
function openTab(tab) {
  if (tab.id === currentTabKey.value) return
  if (String(tab.id).startsWith('new:')) {
    router.push({ path: '/content/new', query: { type: String(tab.id).slice(4) === 'page' ? 'page' : 'post' } })
  } else {
    router.push(`/content/${tab.id}`)
  }
}
function closeTab(tab) {
  const wasActive = tab.id === currentTabKey.value
  const idx = tabs.value.findIndex((it) => it.id === tab.id)
  removeTab(tab.id)
  if (!wasActive) return
  const next = tabs.value[idx] || tabs.value[idx - 1] || null
  if (next) openTab(next)
  else router.push('/content')
}
function newTab() {
  if (String(currentTabKey.value).startsWith('new:')) return
  router.push({ path: '/content/new', query: { type: 'post' } })
}
const conflictVisible = ref(false)
const conflictCurrent = ref(null)
const contentInput = ref(null)
const linkVisible = ref(false)
const aiVisible = ref(false)
const aiBusy = ref(false)
const aiAction = ref('')
const aiResult = ref('')
const aiTitles = ref([])
const aiError = ref('')
const lockOther = ref(null)
const lockBusy = ref(false)
let lockTimer = null
let lockRenewTimer = null
const dupVisible = ref(false)
const dupLoading = ref(false)
const dupMatches = ref([])

async function checkDuplicates() {
  const title = (form.title || '').trim()
  const raw = (form.content_raw || '').trim()
  if (!title && !raw) {
    ElMessage.warning(t('contentedit.duplicatesEmpty'))
    return
  }
  dupLoading.value = true
  try {
    const data = await api.post('/content/duplicates', {
      id: form.id || '',
      title: form.title || '',
      content_raw: form.content_raw || ''
    })
    const matches = Array.isArray(data && data.matches) ? data.matches : []
    if (!matches.length) {
      ElMessage.info(t('contentedit.duplicatesNone'))
      return
    }
    dupMatches.value = matches
    dupVisible.value = true
  } catch {
    /* api 已提示 */
  } finally {
    dupLoading.value = false
  }
}

function dupPercent(score) {
  const n = Number(score) || 0
  const pct = n > 1 ? n : n * 100
  return Math.round(pct) + '%'
}

async function runAI(action) {
  aiAction.value = action
  aiBusy.value = true
  aiError.value = ''
  aiTitles.value = []
  aiResult.value = ''
  try {
    const data = await api.post('/ai/assist', {
      action,
      title: form.title,
      content: form.content_raw.slice(0, 20000)
    })
    const text = data.text || ''
    if (action === 'titles') {
      aiTitles.value = text.split('\n').map((s) => s.replace(/^\s*\d+[.、)]\s*/, '').trim()).filter(Boolean).slice(0, 5)
    } else {
      aiResult.value = text
    }
  } catch (err) {
    aiError.value = err?.message || 'AI 调用失败'
  } finally {
    aiBusy.value = false
  }
}

function pickTitle(title) {
  form.title = title
  ElMessage.success('已替换标题')
}

function applySummary() {
  form.excerpt = aiResult.value.trim()
  ElMessage.success('已填入摘要')
}

function applySEO() {
  form.seo_description = aiResult.value.trim()
  ElMessage.success('已填入 SEO 描述')
}

async function runAICover() {
  if (lockOther.value) {
    ElMessage.warning('内容正被其他成员编辑，暂时无法操作')
    return
  }
  if (!form.id) {
    ElMessage.warning('请先保存草稿，再自动配图')
    return
  }
  aiBusy.value = true
  aiError.value = ''
  try {
    if (dirty.value) {
      const ok = await persist(form.status || 'draft', { notify: false })
      if (!ok) return
    }
    const data = await api.post('/content/ai-batch', { ids: [form.id], action: 'cover' })
    if (Array.isArray(data.failed) && data.failed.length) {
      aiError.value = '自动配图失败：' + (data.failed[0].error || '未知错误')
      return
    }
    const fresh = await api.get(`/content/${form.id}`)
    const c = fresh.item || fresh.content || fresh || {}
    form.cover_media_id = c.cover_media_id || form.cover_media_id
    form.cover_url = c.cover_url || form.cover_url
    if (c.version != null) form.version = c.version
    form.updated_at = c.updated_at || form.updated_at
    markBaseline(form.updated_at || '')
    ElMessage.success('已自动生成并设置封面')
    aiVisible.value = false
  } catch (err) {
    aiError.value = err?.message || '自动配图失败'
  } finally {
    aiBusy.value = false
  }
}

function applyLockState(lock) {
  lockOther.value = lock && lock.user_id && lock.user_id !== session.user?.id ? lock : null
}

async function refreshLock() {
  if (!form.id) {
    applyLockState(null)
    return
  }
  try {
    const data = await api.get(`/content/${form.id}/lock`, { silent: true })
    applyLockState(data && data.lock)
  } catch {
    /* 锁查询失败不阻塞编辑 */
  }
}

async function acquireLock(force = false) {
  if (!form.id) return
  try {
    const data = await api.post(`/content/${form.id}/lock${force ? '?force=1' : ''}`, {}, { silent: true })
    applyLockState(data && data.lock)
    if (force) ElMessage.success('已接管编辑权')
  } catch (err) {
    if (err && err.status === 409 && err.data && err.data.lock) {
      applyLockState(err.data.lock)
      ElMessage.warning('内容正由其他成员编辑，已切换为只读')
    }
  }
}

async function releaseLock() {
  if (!form.id) return
  try {
    await api.del(`/content/${form.id}/lock`, { silent: true })
  } catch {
    /* 离开时释放失败由过期回收 */
  }
}

async function takeoverLock() {
  lockBusy.value = true
  try {
    await acquireLock(true)
  } finally {
    lockBusy.value = false
  }
}

function applyAppend() {
  form.content_raw = `${form.content_raw.trimEnd()}\n\n${aiResult.value.trim()}\n`
  ElMessage.success('已追加到正文')
}

function applyReplace() {
  form.content_raw = aiResult.value.trim()
  ElMessage.success('已替换正文')
}
const linkQuery = ref('')
const linkType = ref('')
const linkResults = ref([])
const linkLoading = ref(false)
let autoTimer = null

const staleNote = ref('')
const isNew = computed(() => !form.id)

async function checkStale(c) {
  staleNote.value = ''
  if (!c || !c.id || !c.lang || c.lang === 'zh-CN') return
  try {
    const res = await api.get('/content/' + c.id + '/translations')
    const src = (res.items || []).find((x) => x.lang === 'zh-CN')
    if (!src) return
    const srcAt = new Date(src.updated_at || 0).getTime()
    const myAt = new Date(c.updated_at || 0).getTime()
    if (srcAt > myAt) {
      staleNote.value = '原文已更新，当前译文可能过期；建议对照原文更新后再发布。'
    }
  } catch (e) { /* ignore */ }
}

const segVisible = ref(false)
const segLoading = ref(false)
const segSaving = ref(false)
const segPairs = ref([])
const segChecked = ref({})

async function openSegments() {
  if (!form.id) return
  segVisible.value = true
  segLoading.value = true
  try {
    const r = await api.get('/content/' + form.id + '/segments')
    segPairs.value = r.pairs || []
    const checked = {}
    segPairs.value.forEach((p) => { if (!p.same) checked[p.index] = true })
    segChecked.value = checked
  } catch (e) {
    ElMessage.error(e.message || '加载段落失败')
  } finally {
    segLoading.value = false
  }
}

async function syncSegments() {
  const indexes = Object.keys(segChecked.value).filter((k) => segChecked.value[k]).map((k) => Number(k))
  if (!indexes.length) { ElMessage.info('先勾选要同步的段落'); return }
  segSaving.value = true
  try {
    const r = await api.post('/content/' + form.id + '/segments/sync', { indexes })
    ElMessage.success('已同步 ' + (r.changed || 0) + ' 段')
    segVisible.value = false
    staleNote.value = ''
    await loadContent()
  } catch (e) {
    ElMessage.error(e.message || '同步失败')
  } finally {
    segSaving.value = false
  }
}

async function pullSource() {
  try {
    await api.post('/content/' + form.id + '/pull-source')
    const c = await api.get('/content/' + form.id)
    form.content_raw = c.content_raw || ''
    form.version = c.version
    ElMessage.success('已同步原文正文')
  } catch (e) {
    ElMessage.error(e.message || '同步失败')
  }
}

async function createTranslation() {
  try {
    const res = await api.post('/content/' + form.id + '/translate', { lang: 'en' })
    ElMessage.success('已创建翻译草稿')
    router.push('/content/' + res.id)
  } catch (e) {
    ElMessage.error(e.message || '创建失败')
  }
}
const siteUrl = computed(() => (session.site.url || location.origin).replace(/\/+$/, ''))
const slugPrefix = computed(() =>
  form.type === 'page' ? `${siteUrl.value}/` : `${siteUrl.value}/posts/`
)
const words = computed(() => wordCount(form.content_raw))
const renderedPreview = computed(() => renderMarkdown(form.content_raw))
const primaryLabel = computed(() => {
  if (form.status === 'scheduled') return '定时发布'
  if (!form.id) return '发布'
  return form.status === 'published' ? '更新发布' : '发布'
})

function snapshotOf() {
  return JSON.stringify({
    type: form.type,
    template: form.template,
    title: form.title,
    slug: form.slug,
    content_raw: form.content_raw,
    excerpt: form.excerpt,
    status: form.status,
    scheduled_at: form.scheduled_at || '',
    cover_media_id: String(form.cover_media_id || ''),
    seo_title: form.seo_title,
    seo_description: form.seo_description,
    category_ids: [...form.category_ids].map(Number).sort((a, b) => a - b),
    tag_ids: [...form.tag_ids].map(String).sort(),
    pinned: !!form.pinned,
    featured: !!form.featured,
    access: form.access || 'public',
    lang: form.lang || 'zh-CN',
    custom_type: form.custom_type,
    custom_fields: form.custom_fields
  })
}

const dirty = computed(() => Boolean(lastSavedSnapshot.value) && snapshotOf() !== lastSavedSnapshot.value)

const lastSavedLabel = computed(() => {
  if (!lastSavedAt.value) return ''
  const date = new Date(lastSavedAt.value)
  if (Number.isNaN(date.getTime())) return ''
  return `${String(date.getHours()).padStart(2, '0')}:${String(date.getMinutes()).padStart(2, '0')}`
})

function inlineText(markdown) {
  return String(markdown || '')
    .replace(/`([^`]*)`/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .replace(/\*\*([^*]+)\*\*/g, '$1')
    .replace(/\*([^*]+)\*/g, '$1')
    .replace(/~~([^~]+)~~/g, '$1')
    .trim()
}

/** 从正文提取 h2/h3 生成大纲，index 为标题在正文中的字符偏移。 */
const outline = computed(() => {
  const raw = form.content_raw || ''
  const result = []
  const pattern = /^(#{2,3})[ \t]+(.+?)[ \t#]*$/gm
  let match = pattern.exec(raw)
  while (match) {
    result.push({
      level: match[1].length,
      text: inlineText(match[2]) || '未命名标题',
      index: match.index
    })
    match = pattern.exec(raw)
  }
  return result
})

function jumpToHeading(item) {
  if (mobileTab.value !== 'write') mobileTab.value = 'write'
  nextTick(() => {
    const el = contentInput.value
    if (!el) return
    const raw = form.content_raw || ''
    const offset = Math.max(0, Math.min(item.index, raw.length))
    el.focus()
    try {
      el.setSelectionRange(offset, offset)
    } catch {
      /* 部分浏览器在隐藏状态下会抛错，忽略 */
    }
    const ratio = raw.length ? offset / raw.length : 0
    el.scrollTop = Math.max(0, el.scrollHeight * ratio - el.clientHeight / 3)
  })
}

function toggleFocus() {
  focusMode.value = !focusMode.value
  if (focusMode.value) {
    nextTick(() => contentInput.value?.focus())
  }
}

function onFocusKeydown(event) {
  if (event.key === 'Escape' && focusMode.value) {
    event.preventDefault()
    focusMode.value = false
  }
}

// 专注模式下连全局侧栏与顶栏一起收起，正文占满整屏
watch(focusMode, (on) => {
  document.body.classList.toggle('kp-focus-mode', on)
})

function draftKey() {
  return `kp_draft_${form.id ? `id_${form.id}` : `new_${form.type}`}`
}

function markBaseline(savedAt = '') {
  lastSavedSnapshot.value = snapshotOf()
  lastSavedAt.value = savedAt || new Date().toISOString()
}

function onTitleInput() {
  if (!slugTouched.value) form.slug = slugify(form.title)
}

function onSlugInput() {
  slugTouched.value = !!form.slug.trim()
}

async function loadTaxonomies() {
  try {
    const [catRes, tagRes] = await Promise.all([
      api.get(`/taxonomy${buildQuery({ kind: 'category' })}`),
      api.get(`/taxonomy${buildQuery({ kind: 'tag' })}`)
    ])
    categories.value = (catRes && catRes.items) || []
    tags.value = (tagRes && tagRes.items) || []
  } catch {
    /* api 已提示 */
  }
}

function applyContent(data) {
  const c = data.item || data.content || data || {}
  form.id = c.id || form.id
  form.type = c.type || form.type
  form.template = c.template || 'default'
  form.custom_type = c.custom_type || ''
  form.custom_fields = c.custom_fields && Object.keys(c.custom_fields).length ? JSON.stringify(c.custom_fields, null, 2) : '{}'
  form.lang = c.lang || 'zh-CN'
  form.access = c.access === 'members' ? 'members' : 'public'
    checkStale(c)
    form.title = c.title || ''
  form.slug = c.slug || ''
  form.content_raw = c.content_raw || ''
  form.excerpt = c.excerpt || ''
  form.status = c.status || 'draft'
  form.scheduled_at = c.scheduled_at || ''
  form.cover_media_id = c.cover_media_id || ''
  form.cover_url = c.cover_url || ''
  form.seo_title = c.seo_title || ''
  form.seo_description = c.seo_description || ''
  form.category_ids = (c.categories || []).map((x) => x.id)
  form.tag_ids = (c.tags || []).map((x) => x.id)
  form.pinned = !!c.pinned
  form.featured = !!c.featured
  form.version = c.version || 0
  form.author_name = c.author_name || ''
  form.created_at = c.created_at || ''
  form.updated_at = c.updated_at || ''
  form.published_at = c.published_at || ''
  slugTouched.value = true
  markBaseline(form.updated_at || '')
}

async function loadPageTemplates() {
  try {
    const data = await api.get('/pages/templates')
    if (data.items && data.items.length) pageTemplates.value = data.items
  } catch {
    /* 保持默认 */
  }
}

async function loadContent() {
  loading.value = true
  try {
    const data = await api.get(`/content/${route.params.id}`)
    applyContent(data)
    lockOther.value = null
    await acquireLock()
    upsertTab(String(route.params.id), form.title || '未命名内容')
    await checkLocalDraft()
  } catch {
    /* api 已提示 */
  } finally {
    loading.value = false
  }
}

async function openRevisions() {
  if (!form.id) return
  revisionDrawer.value = true
  selectedRevision.value = null
  revisionDiff.value = null
  revisionMode.value = 'diff'
  revisionCompareTo.value = 'current'
  revisionLoading.value = true
  try {
    const data = await api.get(`/content/${form.id}/revisions`)
    revisions.value = (data && data.items) || []
  } catch {
    revisions.value = []
  } finally {
    revisionLoading.value = false
  }
}

async function loadRevision(rev) {
  revisionDetailLoading.value = true
  revisionDiff.value = null
  try {
    const target = revisionCompareTo.value || 'current'
    const [detail, diff] = await Promise.all([
      api.get(`/content/${form.id}/revisions/${rev.id}`),
      api.get(`/content/${form.id}/revisions/compare?from=${encodeURIComponent(rev.id)}&to=${encodeURIComponent(target)}`).catch(() => null)
    ])
    selectedRevision.value = detail
    revisionDiff.value = diff
    revisionMode.value = diff && Array.isArray(diff.lines) ? 'diff' : 'raw'
  } catch {
    selectedRevision.value = null
    revisionDiff.value = null
  } finally {
    revisionDetailLoading.value = false
  }
}

async function refreshRevisionCompare() {
  if (!selectedRevision.value || !form.id) return
  revisionDiffLoading.value = true
  try {
    const target = revisionCompareTo.value || 'current'
    const diff = await api.get(`/content/${form.id}/revisions/compare?from=${encodeURIComponent(selectedRevision.value.id)}&to=${encodeURIComponent(target)}`)
    revisionDiff.value = diff
  } catch {
    /* api 已提示 */
  } finally {
    revisionDiffLoading.value = false
  }
}

function downloadRevisionPatch(rev) {
  if (!form.id || !rev) return
  const target = revisionCompareTo.value || 'current'
  const url = `/api/v1/content/${form.id}/revisions/compare?from=${encodeURIComponent(rev.id)}&to=${encodeURIComponent(target)}&format=patch`
  window.open(url, '_blank')
}

async function restoreRevision(rev) {
  try {
    await ElMessageBox.confirm(
      `确定把内容恢复到版本 v${rev.version}？当前内容会先保存为一个新版本。`,
      '恢复历史版本',
      { confirmButtonText: '恢复', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  revisionRestoring.value = true
  try {
    const saved = await api.post(`/content/${form.id}/revisions/${rev.id}/restore`)
    applyContent(saved)
    revisionDrawer.value = false
    selectedRevision.value = null
    ElMessage.success(`已恢复到 v${rev.version}`)
  } catch {
    /* api 已提示 */
  } finally {
    revisionRestoring.value = false
  }
}

function resetNewForm(type) {
  Object.assign(form, {
    id: '',
    type: type === 'page' ? 'page' : 'post',
    title: '',
    slug: '',
    content_raw: '',
    excerpt: '',
    status: 'draft',
    scheduled_at: '',
    cover_media_id: '',
    cover_url: '',
    seo_title: '',
    seo_description: '',
    category_ids: [],
    tag_ids: [],
    pinned: false,
    featured: false,
    access: 'public',
    lang: 'zh-CN',
    version: 0,
    template: 'default',
    custom_type: '',
    custom_fields: '{}',
    author_name: '',
    created_at: '',
    updated_at: '',
    published_at: ''
  })
  slugTouched.value = false
  staleNote.value = ''
  previewVisible.value = false
  dupVisible.value = false
  linkVisible.value = false
  aiVisible.value = false
  segVisible.value = false
  revisionDrawer.value = false
  conflictVisible.value = false
  localDraftVisible.value = false
  localDraftData.value = null
  localDraftAt.value = ''
  mobileTab.value = 'write'
  saveHint.value = ''
}

async function initNew() {
  releaseLock()
  lockOther.value = null
  resetNewForm(route.query.type === 'page' ? 'page' : 'post')
  markBaseline()
  upsertTab(`new:${form.type}`, '未命名内容')
  await checkLocalDraft()
  loading.value = false
}

let skipTypeGuard = false
async function switchNewType(type) {
  const next = type === 'page' ? 'page' : 'post'
  if (!isNew.value || form.type === next) return
  autoSaveLocal()
  const oldTab = `new:${form.type}`
  skipTypeGuard = true
  form.type = next
  if (next === 'page') form.template = 'default'
  localDraftVisible.value = false
  localDraftData.value = null
  upsertTab(`new:${next}`, form.title || '未命名内容')
  removeTab(oldTab)
  saveHint.value = '类型已切换，记得保存'
  try {
    await router.replace({ path: route.path, query: { ...route.query, type: next } })
  } finally {
    skipTypeGuard = false
  }
}

function checkLocalDraft() {
  try {
    const raw = localStorage.getItem(draftKey())
    if (!raw) return
    const saved = JSON.parse(raw)
    if (!saved || !saved.savedAt || !saved.form) return
    const serverTime = form.updated_at ? new Date(form.updated_at).getTime() : 0
    if (new Date(saved.savedAt).getTime() > serverTime + 1000) {
      localDraftData.value = saved
      localDraftAt.value = saved.savedAt
      localDraftVisible.value = true
    }
  } catch {
    /* 忽略损坏的本地缓存 */
  }
}

function restoreLocalDraft() {
  if (!localDraftData.value) return
  const saved = localDraftData.value.form
  Object.keys(saved).forEach((key) => {
    if (key in form) form[key] = saved[key]
  })
  if (typeof localDraftData.value.slugTouched === 'boolean') {
    slugTouched.value = localDraftData.value.slugTouched
  } else {
    slugTouched.value = !!form.slug
  }
  localDraftVisible.value = false
  saveHint.value = '已恢复本地草稿，记得保存'
  ElMessage.success('已恢复本地草稿')
}

function discardLocalDraft() {
  localStorage.removeItem(draftKey())
  localDraftVisible.value = false
  localDraftData.value = null
}

function autoSaveLocal() {
  if (!dirty.value) return
  if (!form.title && !form.content_raw) return
  const payload = {
    savedAt: new Date().toISOString(),
    slugTouched: slugTouched.value,
    form: {
      type: form.type,
      template: form.template,
      title: form.title,
      slug: form.slug,
      content_raw: form.content_raw,
      excerpt: form.excerpt,
      status: form.status,
      scheduled_at: form.scheduled_at,
      cover_media_id: form.cover_media_id,
      cover_url: form.cover_url,
      seo_title: form.seo_title,
      seo_description: form.seo_description,
      category_ids: [...form.category_ids],
      tag_ids: [...form.tag_ids],
      pinned: !!form.pinned,
      featured: !!form.featured,
      access: form.access || 'public',
      lang: form.lang || 'zh-CN',
      custom_type: form.custom_type || '',
      custom_fields: form.custom_fields || '{}'
    }
  }
  try {
    localStorage.setItem(draftKey(), JSON.stringify(payload))
    saveHint.value = `本地草稿已自动保存 · ${formatDate(payload.savedAt, true)}`
  } catch {
    /* 配额不足等忽略 */
  }
}

function clearLocalDraft() {
  localStorage.removeItem(draftKey())
  localDraftVisible.value = false
  localDraftData.value = null
}

function validate() {
  if (!form.title.trim()) {
    ElMessage.warning('请先填写标题')
    return false
  }
  if (form.slug.trim() && !isSlugValid(form.slug.trim())) {
    ElMessage.warning('slug 只能包含小写字母、数字与连字符，例如 hello-kernpad')
    return false
  }
  if (form.status === 'scheduled' && !form.scheduled_at) {
    ElMessage.warning('定时发布需要选择发布时间')
    return false
  }
  return true
}

async function ensureTaxonomies(kind, rawValues, listRef, label) {
  if (!rawValues.length) return true
  const known = new Map(listRef.value.map((t) => [String(t.id), t]))
  const resolved = []
  const seen = new Set()
  for (const raw of rawValues) {
    const key = String(raw ?? '').trim()
    if (!key) continue
    if (known.has(key)) {
      if (!seen.has(key)) {
        seen.add(key)
        resolved.push(key)
      }
      continue
    }
    const existing = listRef.value.find((t) => t.name === key)
    if (existing) {
      const id = String(existing.id)
      if (!seen.has(id)) {
        seen.add(id)
        resolved.push(id)
      }
      continue
    }
    try {
      const created = await api.post('/taxonomy', {
        kind,
        name: key,
        slug: slugify(key) || `${kind}-${Date.now()}`
      })
      const item = created.item || created
      listRef.value.push(item)
      const id = String(item.id)
      known.set(id, item)
      if (!seen.has(id)) {
        seen.add(id)
        resolved.push(id)
      }
    } catch (err) {
      if (err && err.status === 409) {
        const list = await api.get(`/taxonomy${buildQuery({ kind })}`)
        listRef.value = (list && list.items) || []
        const found = listRef.value.find((t) => t.name === key)
        if (found) {
          const id = String(found.id)
          if (!seen.has(id)) {
            seen.add(id)
            resolved.push(id)
          }
          continue
        }
      }
      ElMessage.error(`${label}「${key}」创建失败`)
      return false
    }
  }
  rawValues.splice(0, rawValues.length, ...resolved)
  return true
}

function ensureCategories() {
  if (form.type !== 'post') return Promise.resolve(true)
  return ensureTaxonomies('category', form.category_ids, categories, '分类')
}

function ensureTags() {
  if (form.type !== 'post') return Promise.resolve(true)
  return ensureTaxonomies('tag', form.tag_ids, tags, '标签')
}

async function persist(status, { notify = true } = {}) {
  if (lockOther.value) {
    ElMessage.warning('内容正被其他成员编辑，当前为只读')
    return false
  }
  if (!validate()) return false
  if (!(await ensureCategories())) return false
  if (!(await ensureTags())) return false
  const target = status || form.status
  let customFields = {}
  if (form.custom_fields && form.custom_fields.trim()) {
    try {
      customFields = JSON.parse(form.custom_fields)
    } catch (e) {
      ElMessage.error('自定义字段不是合法 JSON')
      return false
    }
    if (customFields === null || typeof customFields !== 'object' || Array.isArray(customFields)) {
      ElMessage.error('自定义字段需要是 JSON 对象，例如 {"key":"value"}')
      return false
    }
  }
  saving.value = true
  const payload = {
    type: form.type,
    custom_type: form.custom_type || '',
    custom_fields: customFields,
    template: form.type === 'page' ? form.template : '',
    lang: form.lang || 'zh-CN',
    access: form.access || 'public',
    title: form.title.trim(),
    slug: form.slug.trim(),
    content_raw: form.content_raw,
    excerpt: form.excerpt,
    status: target,
    cover_media_id: String(form.cover_media_id || ''),
    seo_title: form.seo_title,
    seo_description: form.seo_description,
    category_ids: form.type === 'post' ? form.category_ids.map(String) : [],
    tag_ids: form.type === 'post' ? form.tag_ids.map(String) : [],
    pinned: !!form.pinned,
    featured: !!form.featured
  }
  if (target === 'scheduled') payload.scheduled_at = form.scheduled_at
  const oldKey = draftKey()
  try {
    let data
    if (form.id) {
      data = await api.put(`/content/${form.id}`, { ...payload, version: form.version })
    } else {
      data = await api.post('/content', payload)
    }
    const item = data.item || data.content || data || {}
    if (!form.id && item.id) {
      form.id = item.id
      await acquireLock()
    }
    if (item.version != null) form.version = item.version
    if (item.slug) form.slug = item.slug
    if (item.lang) form.lang = item.lang
    if (item.access) form.access = item.access
    if (item.template) form.template = item.template
    form.status = item.status || target
    form.updated_at = item.updated_at || new Date().toISOString()
    form.published_at = item.published_at || form.published_at
    localStorage.removeItem(oldKey)
    localStorage.removeItem(draftKey())
    markBaseline()
    saveHint.value = `已保存 · ${formatDate(new Date().toISOString(), true)}`
    if (notify) ElMessage.success(target === 'draft' ? '草稿已保存' : '已保存')
    if (!route.params.id && form.id) {
      removeTab(`new:${form.type}`)
      upsertTab(String(form.id), form.title || '未命名内容')
      await router.replace({ path: `/content/${form.id}` })
    }
    return true
  } catch (err) {
    if (err && (err.status === 409 || err.code === 'version_conflict')) {
      conflictCurrent.value =
        (err.data && err.data.current) ||
        (err.data && err.data.error && err.data.error.current) ||
        null
      conflictVisible.value = true
    }
    return false
  } finally {
    saving.value = false
  }
}

async function saveDraft() {
  const target =
    form.status === 'published' ? 'published' : form.status === 'scheduled' ? 'scheduled' : 'draft'
  return await persist(target)
}

function openPublishDrawer() {
  if (loading.value) return
  publishDrawer.value = true
}

async function saveDraftFromDrawer() {
  const ok = await saveDraft()
  if (ok) publishDrawer.value = false
}

async function handlePrimary() {
  if (form.status === 'scheduled') {
    if (!validate()) return
    if (!can('content:publish')) {
      ElMessage.warning('当前账号没有发布权限，请先保存草稿并提交审核')
      return
    }
    publishing.value = true
    try {
      const ok = await persist('scheduled', { notify: false })
      if (!ok) return
      try {
        await api.post(`/content/${form.id}/schedule`, { scheduled_at: form.scheduled_at })
      } catch {
        /* 状态已保存，忽略重复调度错误 */
      }
      ElMessage.success(`已安排定时发布 · ${formatDate(form.scheduled_at)}`)
      publishDrawer.value = false
    } finally {
      publishing.value = false
    }
    return
  }

  if (!validate()) return
  publishing.value = true
  try {
    const wasNew = !form.id
    const ok = await persist(
      wasNew ? 'draft' : form.status === 'published' ? 'published' : 'draft',
      { notify: false }
    )
    if (!ok) return
    if (!wasNew && !can('content:publish')) {
      ElMessage.success('已保存')
      publishDrawer.value = false
      return
    }
    if (!can('content:publish')) {
      if (workflowEnabled.value) {
        await api.post(`/content/${form.id}/submit-review`, { note: '' })
        ElMessage.success('已保存草稿并提交审核')
        await loadContent()
        publishDrawer.value = false
      } else {
        ElMessage.success('已保存为草稿（当前账号没有发布权限）')
        publishDrawer.value = false
      }
      return
    }
    const data = await api.post(`/content/${form.id}/publish`)
    const item = data.item || data.content || data || {}
    form.status = 'published'
    form.published_at = item.published_at || new Date().toISOString()
    form.updated_at = item.updated_at || form.updated_at
    if (item.version != null) form.version = item.version
    markBaseline()
    clearLocalDraft()
    saveHint.value = `已发布 · ${formatDate(new Date().toISOString(), true)}`
    ElMessage.success('已发布')
    publishDrawer.value = false
  } catch {
    /* api 已提示 */
  } finally {
    publishing.value = false
  }
}

async function reloadConflict() {
  conflictVisible.value = false
  conflictCurrent.value = null
  await loadContent()
}

async function overwriteConflict() {
  if (!conflictCurrent.value) {
    conflictVisible.value = false
    return
  }
  form.version = conflictCurrent.value.version
  conflictVisible.value = false
  await persist(form.status)
}

function onCoverSelected(media) {
  if (!media) return
  form.cover_media_id = media.id
  form.cover_url = media.url
}

function removeCover() {
  form.cover_media_id = ''
  form.cover_url = ''
}

function openPreview() {
  if (!form.title && !form.content_raw) {
    ElMessage.warning('先写点内容再预览吧')
    return
  }
  previewVisible.value = true
}

function openFront() {
  const path = form.type === 'page' ? `/${form.slug}` : `/posts/${form.slug}`
  window.open(absoluteUrl(siteUrl.value, path), '_blank', 'noopener')
}

/** 生成带有效期的预览链接并复制到剪贴板。 */
async function copyPreviewLink() {
  if (!form.id) {
    ElMessage.warning('请先保存内容，再生成预览链接')
    return
  }
  let days = 7
  try {
    const res = await ElMessageBox.prompt('预览链接有效期（1–90 天）', '生成预览链接', {
      inputValue: '7',
      inputPattern: /^(?:[1-9]|[1-8][0-9]|90)$/,
      inputErrorMessage: '请输入 1–90 之间的整数天数',
      confirmButtonText: '生成并复制',
      cancelButtonText: '取消'
    })
    days = Number(res.value)
  } catch {
    return
  }
  previewLinkLoading.value = true
  try {
    const data = await api.post(`/content/${form.id}/preview-link`, { days })
    const url = (data && data.url) || ''
    if (!url) {
      ElMessage.warning('后端没有返回预览链接')
      return
    }
    await copyText(url)
    const expires = data && data.expires_at ? formatDate(data.expires_at) : ''
    ElMessage.success(expires ? `预览链接已复制，有效期至 ${expires}` : '预览链接已复制')
  } catch {
    /* api 已提示 */
  } finally {
    previewLinkLoading.value = false
  }
}

async function loadNotes() {
  if (!form.id) return
  notesLoading.value = true
  try {
    const data = await api.get(`/content/${form.id}/notes`)
    notes.value = (data && data.items) || []
  } catch {
    /* api 已提示 */
  } finally {
    notesLoading.value = false
  }
}
function openNotes() {
  if (!form.id) {
    ElMessage.warning('请先保存内容后再添加协作批注')
    return
  }
  notesVisible.value = true
  loadNotes()
}
async function addNote() {
  const body = noteBody.value.trim()
  if (!body || !form.id) return
  noteSaving.value = true
  try {
    await api.post(`/content/${form.id}/notes`, { body })
    noteBody.value = ''
    ElMessage.success('批注已发表')
    await loadNotes()
  } catch {
    /* api 已提示 */
  } finally {
    noteSaving.value = false
  }
}
function canDeleteNote(note) {
  return note.user_id === (session.user && session.user.id) || can('content:update:any')
}
async function deleteNote(note) {
  try {
    await ElMessageBox.confirm('确定删除这条批注？', '删除批注', { confirmButtonText: '删除', cancelButtonText: '取消', type: 'warning' })
  } catch {
    return
  }
  try {
    await api.delete(`/content/notes/${note.id}`)
    await loadNotes()
  } catch {
    /* api 已提示 */
  }
}

async function approveContent() {
  if (!form.id) return
  if (dirty.value) {
    try {
      await ElMessageBox.confirm(
        '有未保存的修改，审核通过的是最后一次保存的版本。继续？',
        '通过审核',
        { confirmButtonText: '继续审核', cancelButtonText: '取消', type: 'warning' }
      )
    } catch {
      return
    }
  }
  approving.value = true
  try {
    await api.post(`/content/${form.id}/approve`)
    ElMessage.success('已通过审核')
    await loadContent()
  } catch {
    /* api 已提示 */
  } finally {
    approving.value = false
  }
}

async function submitReview() {  if (!form.id) return
  submittingReview.value = true
  try {
    if (dirty.value) await persist('draft', { notify: false })
    await api.post(`/content/${form.id}/submit-review`, { note: '' })
    ElMessage.success('已提交审核')
    publishDrawer.value = false
    await loadContent()
  } catch {
    /* api 已提示 */
  } finally {
    submittingReview.value = false
  }
}

async function rejectContent() {
  if (!form.id) return
  let note = ''
  try {
    const res = await ElMessageBox.prompt('给作者一句修改建议（可选）', '驳回内容', {
      confirmButtonText: '确认驳回',
      cancelButtonText: '取消',
      inputType: 'textarea',
      inputPlaceholder: '例如：第二节需要补充数据来源',
      inputValidator: (v) => (!v || v.length <= 300) || '最多 300 字'
    })
    note = (res && res.value) || ''
  } catch {
    return
  }
  try {
    await api.post(`/content/${form.id}/reject`, { note })
    ElMessage.success('已驳回')
    await loadContent()
  } catch {
    /* api 已提示 */
  }
}

function openLinkPicker() {
  linkQuery.value = ''
  linkType.value = ''
  linkResults.value = []
  linkVisible.value = true
  searchLinks()
}

async function searchLinks() {
  linkLoading.value = true
  try {
    const params = { q: linkQuery.value.trim(), size: 10 }
    if (linkType.value) params.type = linkType.value
    const data = await api.get(`/content${buildQuery(params)}`)
    linkResults.value = (data && data.items) || []
  } catch {
    linkResults.value = []
  } finally {
    linkLoading.value = false
  }
}

function insertLink(item) {
  if (!item) return
  const path = item.type === 'page' ? `/${item.slug || ''}` : `/posts/${item.slug || ''}`
  const title = (item.title || '未命名内容').replace(/([\\\[\]])/g, '\\$1')
  const snippet = `[${title}](${path})`
  const el = contentInput.value
  if (!el) {
    form.content_raw += snippet
  } else {
    const start = el.selectionStart == null ? form.content_raw.length : el.selectionStart
    const end = el.selectionEnd == null ? start : el.selectionEnd
    form.content_raw = form.content_raw.slice(0, start) + snippet + form.content_raw.slice(end)
    nextTick(() => {
      el.focus()
      const pos = start + snippet.length
      el.setSelectionRange(pos, pos)
    })
  }
  linkVisible.value = false
  ElMessage.success('链接已插入')
}

function goBack() {
  router.push('/content')
}

function onBeforeUnload(e) {
  if (!dirty.value) return
  autoSaveLocal()
  e.preventDefault()
  e.returnValue = ''
}

async function confirmLeaveEditor() {
  if (skipTypeGuard) return true
  if (!dirty.value) return true
  autoSaveLocal()
  try {
    await ElMessageBox.confirm('有尚未保存到服务器的更改，已自动保存为本地草稿。确定离开？', '离开编辑器', {
      confirmButtonText: '离开',
      cancelButtonText: '继续编辑',
      type: 'warning'
    })
    return true
  } catch {
    return false
  }
}
onBeforeRouteLeave(async () => {
  const ok = await confirmLeaveEditor()
  if (ok) await releaseLock()
  return ok
})
onBeforeRouteUpdate(async (to, from) => {
  const ok = await confirmLeaveEditor()
  if (ok && String(to.params.id || '') !== String(from.params.id || '')) await releaseLock()
  return ok
})

watch(
  () => [route.params.id, route.query.type],
  async ([id, type]) => {
    if (id) {
      if (String(form.id) !== String(id)) await loadContent()
      return
    }
    const nextType = type === 'page' ? 'page' : 'post'
    if (form.id || form.type !== nextType) {
      await initNew()
    } else {
      upsertTab(`new:${nextType}`, form.title || '未命名内容')
    }
  }
)

watch(
  () => form.title,
  (title) => {
    const key = currentTabKey.value
    const tab = tabs.value.find((it) => it.id === key)
    if (tab && title && tab.title !== title) {
      tab.title = title
      persistTabs()
    }
  }
)

async function loadWorkflow() {
  try {
    const s = await api.get('/settings')
    workflowEnabled.value = (s.settings && s.settings['workflow.enabled']) === '1'
  } catch {
    workflowEnabled.value = false
  }
}

onMounted(async () => {
  loadTabs()
  await Promise.all([loadPageTemplates(), loadWorkflow(), loadTaxonomies()])
  if (route.params.id) await loadContent()
  else await initNew()
  autoTimer = setInterval(autoSaveLocal, 30000)
  lockTimer = setInterval(refreshLock, 20000)
  lockRenewTimer = setInterval(() => { if (form.id && !lockOther.value) acquireLock() }, 5 * 60 * 1000)
  window.addEventListener('beforeunload', onBeforeUnload)
  window.addEventListener('keydown', onFocusKeydown)
})

onBeforeUnmount(() => {
  if (autoTimer) clearInterval(autoTimer)
  if (lockTimer) clearInterval(lockTimer)
  if (lockRenewTimer) clearInterval(lockRenewTimer)
  releaseLock()
  window.removeEventListener('beforeunload', onBeforeUnload)
  window.removeEventListener('keydown', onFocusKeydown)
  document.body.classList.remove('kp-focus-mode')
})
</script>

<style scoped>
.rev-panel {
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.rev-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 42vh;
  overflow: auto;
}
.rev-empty {
  color: var(--el-text-color-secondary);
  padding: 18px 0;
  text-align: center;
}
.rev-item {
  display: flex;
  gap: 10px;
  padding: 10px 12px;
  border: 1px solid var(--el-border-color);
  border-radius: 8px;
  cursor: pointer;
}
.rev-item.active {
  border-color: var(--el-color-primary);
  background: var(--el-color-primary-light-9);
}
.rev-version {
  font-weight: 600;
  color: var(--el-color-primary);
}
.rev-main {
  min-width: 0;
  flex: 1;
}
.rev-title {
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.rev-meta {
  margin-top: 3px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.rev-detail {
  border: 1px solid var(--el-border-color);
  border-radius: 8px;
  padding: 12px;
}
.rev-detail-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 10px;
}
.rev-detail-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
.rev-diff {
  max-height: 46vh;
  overflow: auto;
  border-radius: 6px;
  background: var(--el-fill-color-light);
  font-size: 12px;
  line-height: 1.6;
  padding: 8px 0;
}
.rev-diff-stats {
  padding: 0 10px 8px;
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  border-bottom: 1px solid var(--el-border-color-lighter);
  margin-bottom: 6px;
}
.rev-add {
  color: var(--el-color-success);
  font-weight: 600;
}
.rev-del {
  color: var(--el-color-danger);
  font-weight: 600;
}
.rev-title-change {
  color: var(--el-text-color-secondary);
}
.rev-word-stats {
  color: var(--el-text-color-secondary);
  font-size: 12px;
}
.rev-split-head {
  display: flex;
  justify-content: space-between;
  padding: 4px 10px 8px;
  color: var(--el-text-color-secondary);
  font-size: 12px;
  border-bottom: 1px solid var(--el-border-color-lighter);
  margin-bottom: 6px;
}
.rev-split-row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  border-bottom: 1px solid var(--el-border-color-extra-light);
}
.rev-split-cell {
  display: flex;
  gap: 6px;
  padding: 2px 8px;
  min-width: 0;
  white-space: pre-wrap;
  word-break: break-word;
}
.rev-split-old {
  border-right: 1px solid var(--el-border-color-lighter);
}
.rev-split--add .rev-split-new {
  background: rgba(103, 194, 58, 0.1);
}
.rev-split--del .rev-split-old {
  background: rgba(245, 108, 108, 0.1);
}
.rev-split-cell .w-add {
  background: rgba(103, 194, 58, 0.25);
  border-radius: 2px;
}
.rev-split-cell .w-del {
  background: rgba(245, 108, 108, 0.25);
  border-radius: 2px;
}
.rev-split-cell .w-same {
  color: var(--el-text-color-regular);
}
.rev-line {
  display: flex;
  gap: 6px;
  padding: 0 10px;
  white-space: pre-wrap;
  word-break: break-word;
}
.rev-line--add {
  background: rgba(103, 194, 58, 0.12);
}
.rev-line--del {
  background: rgba(245, 108, 108, 0.12);
}
.rev-no {
  width: 28px;
  flex: 0 0 28px;
  text-align: right;
  color: var(--el-text-color-placeholder);
  user-select: none;
}
.rev-sign {
  width: 12px;
  flex: 0 0 12px;
  user-select: none;
}
.rev-line--add .rev-sign {
  color: var(--el-color-success);
}
.rev-line--del .rev-sign {
  color: var(--el-color-danger);
}
.rev-text {
  flex: 1;
  min-width: 0;
}
.rev-content {
  margin: 0;
  max-height: 46vh;
  overflow: auto;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 12px;
  line-height: 1.6;
  background: var(--el-fill-color-light);
  padding: 10px;
  border-radius: 6px;
}
.editor-tabs {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px 14px 0;
  overflow-x: auto;
  white-space: nowrap;
}
.editor-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  max-width: 220px;
  padding: 5px 10px;
  border: 1px solid var(--kp-line-soft, #e5e7eb);
  border-bottom: none;
  border-radius: 8px 8px 0 0;
  font-size: 12px;
  color: var(--kp-muted);
  cursor: pointer;
  background: var(--el-fill-color-light, #f6f7fb);
}
.editor-tab.active {
  color: var(--el-color-primary, #4f46e5);
  background: var(--el-bg-color, #fff);
  font-weight: 600;
}
.editor-tab-title {
  overflow: hidden;
  text-overflow: ellipsis;
}
.editor-tab-close {
  font-size: 12px;
  border-radius: 50%;
}
.editor-tab-close:hover {
  background: rgba(0, 0, 0, 0.08);
}
.editor-tab-add {
  margin-left: 4px;
}
.review-banner {
  display: flex;
  align-items: center;
  gap: 10px;
  margin: 0 0 12px;
  padding: 10px 14px;
  border: 1px solid rgba(249, 115, 22, 0.35);
  border-radius: var(--kp-radius-sm);
  background: #fff7ed;
  color: #9a3412;
  font-size: 13px;
}

.review-banner .el-icon {
  flex: 0 0 auto;
  color: #f97316;
  font-size: 16px;
}

.review-banner .grow {
  flex: 1;
  min-width: 0;
}

.editor-locked .editor-grid {
  pointer-events: none;
  user-select: none;
  opacity: 0.68;
}

.lock-banner {
  border-color: rgba(239, 68, 68, 0.38);
  background: #fef2f2;
  color: #991b1b;
}

.lock-banner .el-icon {
  color: #ef4444;
}

html.dark .lock-banner {
  background: rgba(239, 68, 68, 0.13);
  color: #fca5a5;
}

html.dark .review-banner {
  background: rgba(249, 115, 22, 0.14);
  border-color: rgba(249, 115, 22, 0.35);
  color: #fdba74;
}

@media (max-width: 720px) {
  .review-banner {
    flex-wrap: wrap;
  }

  .review-banner .grow {
    flex: 1 1 100%;
    order: 2;
  }
}

.back-btn {
  margin-right: 0;
  flex: none;
}

.doc-title {
  min-width: 0;
}

.slug-prefix {
  flex: 0 1 auto;
  min-width: 0;
  max-width: 45%;
  color: var(--kp-muted, #6b7280);
  font-size: 11.5px;
  font-family: var(--kp-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.slug-input {
  flex: 1;
  min-width: 0;
  max-width: none;
}

.slug-input :deep(.el-input__wrapper) {
  box-shadow: none;
  padding-left: 4px;
  background: transparent;
}

.slug-input :deep(.el-input__inner) {
  font-family: var(--kp-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-size: 12px;
  color: var(--kp-ink, #1f2340);
}

.f-label {
  display: block;
  font-size: 12px;
  font-weight: 600;
  color: var(--kp-ink-soft, #6b7280);
  margin-bottom: 6px;
}

.flag-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  padding: 4px 0;
  font-size: 12.5px;
  color: var(--kp-ink-soft, #4b5563);
}

.insert-link-btn {
  margin-right: 2px;
}

.insert-link-btn .btn-label {
  margin-left: 2px;
}

.link-search-row {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
}

.link-results {
  min-height: 120px;
  max-height: 52vh;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.link-result {
  display: block;
  width: 100%;
  text-align: left;
  border: 1px solid #eef0f7;
  background: #fff;
  border-radius: 10px;
  padding: 9px 12px;
  cursor: pointer;
  font-family: inherit;
}

.link-result:hover {
  border-color: #c7d2fe;
  background: #f8f9ff;
}

.lr-title {
  font-size: 13px;
  font-weight: 600;
  color: #1f2340;
}

.lr-meta {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 5px;
  flex-wrap: wrap;
}

.lr-path {
  font-size: 11px;
  color: var(--kp-muted, #6b7280);
}

.link-empty {
  text-align: center;
  color: var(--kp-muted, #6b7280);
  font-size: 12.5px;
  padding: 26px 0;
}

.aside-meta {
  display: grid;
  gap: 6px;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
  padding-top: 10px;
  border-top: 1px dashed var(--kp-line, #e6e8f0);
}

.aside-meta > div {
  display: flex;
  justify-content: space-between;
  gap: 12px;
}

.cover-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 132px;
  border-radius: 12px;
  background: #f7f7fc;
  color: #a5a9bd;
  font-size: 12px;
}

.desktop-only {
  font-size: 11.5px;
}

.mobile-switch {
  display: none;
}

.preview-article {
  padding: 4px 6px 10px;
}

.preview-kicker {
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.12em;
  text-transform: uppercase;
  color: #a855f7;
}

.preview-article h2 {
  margin: 8px 0 5px;
  font-size: 27px;
  letter-spacing: -0.02em;
  color: #1f2340;
  line-height: 1.3;
}

.preview-sub {
  font-size: 12px;
  color: var(--kp-muted, #6b7280);
  padding-bottom: 18px;
  border-bottom: 1px solid #eef0f7;
  margin-bottom: 20px;
  font-family: var(--kp-mono, ui-monospace, monospace);
}

.conflict-body p {
  margin: 0 0 12px;
  font-size: 13px;
  color: #4b5563;
  line-height: 1.7;
}

.conflict-card {
  border: 1px solid #f0d9d9;
  background: #fdf7f7;
  border-radius: 12px;
  padding: 12px 14px;
  margin-bottom: 14px;
}

.cc-title {
  font-weight: 700;
  font-size: 14px;
  color: #1f2340;
}

.cc-meta {
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
  margin-top: 4px;
}

.cc-excerpt {
  font-size: 12px;
  color: #6b7280;
  margin-top: 8px;
  line-height: 1.6;
}

@media (max-width: 900px) {
  .desktop-only {
    display: none;
  }
  .mobile-switch {
    display: inline-flex;
  }
  .doc-title {
    max-width: 120px;
    font-size: 13px;
  }
}

@media (max-width: 720px) {
  .insert-link-btn .btn-label {
    display: none;
  }

  .link-search-row {
    flex-wrap: wrap;
  }

  .link-search-row .el-input {
    flex: 1 1 100%;
  }
}

@media (max-width: 520px) {
  .ai-open-btn .btn-label {
    display: none;
  }

  .editor-title-card {
    padding: 16px;
  }

  .editor-title-input {
    font-size: 22px;
    line-height: 1.4;
  }

  .slug-row {
    margin-top: 10px;
    padding: 6px 8px;
  }

}

/* ≤360px：工具栏换行，次要按钮只留图标，避免横向溢出 */
@media (max-width: 360px) {
  .editor-actions .btn-label--secondary {
    display: none;
  }

  .editor-actions .el-button + .el-button {
    margin-left: 0;
  }

  .editor-actions .el-button {
    padding-left: 8px;
    padding-right: 8px;
  }
}
</style>

<style scoped>
.seg-table { display: flex; flex-direction: column; gap: 10px; }
.seg-row { display: grid; grid-template-columns: 28px 1fr 1fr; gap: 12px; align-items: start; padding: 10px; border: 1px solid var(--kp-line-soft); border-radius: 10px; }
.seg-row.same { opacity: .62; }
.seg-col { margin: 0; white-space: pre-wrap; word-break: break-word; font-size: 13px; line-height: 1.7; background: var(--kp-line-soft); border-radius: 8px; padding: 10px; max-height: 220px; overflow: auto; }
.seg-src { color: var(--kp-ink-soft); }
.seg-actions { display: flex; align-items: center; gap: 12px; margin-top: 16px; }
.seg-hint { color: var(--kp-muted); font-size: 12px; }
.seg-empty { color: var(--kp-muted); padding: 24px 0; text-align: center; }

.dup-tip { margin: 0 0 12px; font-size: 13px; line-height: 1.7; color: var(--kp-ink-soft, #4b5563); }
.dup-list { display: flex; flex-direction: column; gap: 8px; max-height: 52vh; overflow-y: auto; }
.dup-row { display: flex; align-items: center; justify-content: space-between; gap: 14px; padding: 10px 12px; border: 1px solid var(--kp-line-soft, #edeef5); border-radius: 10px; }
.dup-main { min-width: 0; }
.dup-title { font-size: 13px; font-weight: 600; color: var(--kp-ink, #1f2340); word-break: break-word; }
.dup-meta { display: flex; align-items: center; flex-wrap: wrap; gap: 8px; margin-top: 5px; }
.dup-score { font-size: 12px; color: var(--kp-muted); }
.dup-link { display: inline-flex; align-items: center; gap: 3px; flex: none; font-size: 12px; font-weight: 600; color: var(--el-color-primary); text-decoration: none; }
.dup-link:hover { text-decoration: underline; }
@media (max-width: 520px) {
  .dup-row { flex-direction: column; align-items: flex-start; gap: 6px; }
}
</style>
