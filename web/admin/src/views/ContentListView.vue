<template>
  <div>
    <PageHeader :title="t('page.content.title')" :description="t('page.content.subtitle')">
      <el-button v-if="can('content:create')" @click="openAIJobs">
        <el-icon><MagicStick /></el-icon>
        <span class="btn-label--secondary">AI 任务</span>
      </el-button>
      <el-button v-if="can('content:create')" :loading="importing" @click="triggerImport">
        <el-icon><Upload /></el-icon>
        <span class="btn-label--secondary">{{ t('common.import') }}</span>
      </el-button>
      <el-button v-if="can('content:create')" @click="$router.push('/content/new?type=page')">
        <el-icon><Files /></el-icon>
        <span class="btn-label--secondary">{{ t('content.newPage') }}</span>
      </el-button>
      <el-button v-if="can('content:create')" type="primary" @click="$router.push('/content/new?type=post')">
        <el-icon><EditPen /></el-icon>{{ t('topbar.write') }}</el-button>
    </PageHeader>

    <input
      ref="importInput"
      type="file"
      class="visually-hidden-file"
      aria-label="选择要导入的内容文件"
      :accept="importAccept"
      :multiple="importMultiple"
      @change="onImportFiles"
    />

    <el-dialog v-model="importFormatOpen" title="选择导入格式" width="520px" class="import-format-dialog">
      <p class="import-format-tip">先选格式，再选文件；导入的内容都会先存为草稿。</p>
      <div class="import-format-list">
        <label
          v-for="opt in IMPORT_FORMATS"
          :key="opt.value"
          class="import-format-item"
          :class="{ active: importFormat === opt.value }"
        >
          <input v-model="importFormat" type="radio" :value="opt.value" />
          <div>
            <strong>{{ opt.label }}</strong>
            <p>{{ opt.desc }}</p>
          </div>
        </label>
      </div>
      <template #footer>
        <el-button @click="importFormatOpen = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" @click="pickImportFile">选择文件</el-button>
      </template>
    </el-dialog>

    <div v-if="selection.length && viewMode === 'list'" class="batch-bar">
      <div class="batch-summary">
        <span class="batch-count">已选 {{ selection.length }} 项</span>
        <span v-if="bulkProgress" class="batch-progress">{{ bulkProgress }}</span>
        <el-button link size="small" @click="clearSelection">取消选择</el-button>
      </div>
      <div class="batch-actions">
        <template v-if="activeTab === 'trash'">
          <el-button size="small" type="primary" plain @click="runBulk('restore')">恢复</el-button>
          <el-button size="small" type="danger" plain @click="runBulk('delete')">彻底删除</el-button>
        </template>
        <template v-else>
          <el-button
            v-if="can('content:publish')"
            size="small"
            type="success"
            plain
            @click="runBulk('publish')"
          >{{ t('common.publish') }}</el-button>
          <el-button v-if="can('content:publish')" size="small" plain @click="runBulk('unpublish')">{{ t('common.unpublish') }}</el-button>
          <el-button v-if="can('content:delete')" size="small" type="danger" plain @click="runBulk('trash')">
            移入回收站
          </el-button>
          <el-button size="small" plain @click="runBulk('pin')">置顶</el-button>
          <el-button size="small" plain @click="runBulk('unpin')">取消置顶</el-button>
          <el-button size="small" plain @click="runBulk('feature')">设为推荐</el-button>
          <el-button size="small" plain @click="runBulk('unfeature')">取消推荐</el-button>
          <el-dropdown v-if="categories.length" trigger="click" @command="runMoveCategory">
            <el-button size="small" plain>
              移到分类
              <el-icon class="el-icon--right"><ArrowDown /></el-icon>
            </el-button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item v-for="cat in categories" :key="cat.id" :command="cat.id">
                  {{ cat.name }}
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
          <el-popover v-model:visible="tagPopOpen" placement="bottom" :width="268" trigger="click">
            <template #reference>
              <el-button size="small" plain>加标签</el-button>
            </template>
            <div class="bulk-tag-pop">
              <el-select
                v-model="bulkTagIds"
                multiple
                collapse-tags
                collapse-tags-tooltip
                placeholder="选择要添加的标签"
                style="width: 100%"
              >
                <el-option v-for="tag in tags" :key="tag.id" :label="tag.name" :value="tag.id" />
              </el-select>
              <div class="bulk-tag-actions">
                <el-button size="small" @click="tagPopOpen = false">{{ t('common.cancel') }}</el-button>
                <el-button
                  size="small"
                  type="primary"
                  :disabled="!bulkTagIds.length"
                  :loading="bulkBusy === 'tags'"
                  @click="runAddTags"
                >
                  添加
                </el-button>
              </div>
            </div>
          </el-popover>
          <el-button size="small" plain @click="openSeoBatch">批量 SEO</el-button>
          <el-popover v-model:visible="untagPopOpen" placement="bottom" :width="268" trigger="click">
            <template #reference>
              <el-button size="small" plain>移除标签</el-button>
            </template>
            <div class="bulk-tag-pop">
              <el-select
                v-model="bulkUntagIds"
                multiple
                collapse-tags
                collapse-tags-tooltip
                placeholder="选择要移除的标签"
                style="width: 100%"
              >
                <el-option v-for="tag in tags" :key="tag.id" :label="tag.name" :value="tag.id" />
              </el-select>
              <div class="bulk-tag-actions">
                <el-button size="small" @click="untagPopOpen = false">{{ t('common.cancel') }}</el-button>
                <el-button
                  size="small"
                  type="primary"
                  :disabled="!bulkUntagIds.length"
                  :loading="bulkBusy === 'untag'"
                  @click="runRemoveTags"
                >
                  移除
                </el-button>
              </div>
            </div>
          </el-popover>
          <el-dropdown trigger="click" @command="runAIBatch">
            <el-button size="small" plain :loading="bulkBusy === 'ai'">
              AI 批量
              <el-icon class="el-icon--right"><ArrowDown /></el-icon>
            </el-button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="summary">生成摘要</el-dropdown-item>
                <el-dropdown-item command="seo_description">生成 SEO 描述</el-dropdown-item>
                <el-dropdown-item command="cover">自动生成配图</el-dropdown-item>
                <el-dropdown-item command="all" divided>一键生成摘要 / SEO / 配图</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
          <el-button size="small" plain @click="openAIJobs">AI 任务</el-button>
          <el-dropdown trigger="click" @command="exportContent">
            <el-button size="small" plain>{{ t('common.export') }}<el-icon class="el-icon--right"><ArrowDown /></el-icon>
            </el-button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="csv">{{ t('content.export.csv') }}</el-dropdown-item>
                <el-dropdown-item command="md">{{ t('content.export.markdown') }}</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </template>
      </div>
    </div>

    <div v-if="activeTab === 'trash' && viewMode === 'list' && can('content:delete')" class="trash-toolbar">
      <span class="muted text-xs">回收站内容超过保留天数会自动清理；也可以立即清理已过期内容或清空回收站。</span>
      <span class="grow"></span>
      <el-button size="small" plain :loading="bulkBusy === 'purge'" @click="purgeTrash('purge_expired')">清理已过期</el-button>
      <el-button size="small" type="danger" plain :loading="bulkBusy === 'empty'" @click="purgeTrash('empty_trash')">清空回收站</el-button>
    </div>

    <el-dialog
      v-model="importDialogOpen"
      title="导入结果"
      width="600px"
      class="import-dialog"
      :close-on-click-modal="true"
    >
      <div class="import-stats">
        <span class="import-stat ok">成功 {{ importResult.imported }}</span>
        <span class="import-stat skip">跳过 {{ importResult.skipped }}</span>
        <span class="import-stat fail">失败 {{ importResult.errors.length }}</span>
      </div>

      <el-table
        v-if="importResult.errors.length"
        :data="importErrorsShown"
        size="small"
        max-height="320"
        class="import-error-table"
      >
        <el-table-column label="行 / 文件" width="150">
          <template #default="{ row }">{{ row.line || row.row || row.filename || '—' }}</template>
        </el-table-column>
        <el-table-column label="错误信息">
          <template #default="{ row }">{{ row.message }}</template>
        </el-table-column>
      </el-table>
      <div v-else class="import-empty">没有错误</div>

      <template v-if="importResult.errors.length > importErrorLimit" #footer>
        <span class="import-more">
          仅显示前 {{ importErrorLimit }} 条，另有 {{ importResult.errors.length - importErrorLimit }} 条未显示
        </span>
      </template>
    </el-dialog>

    <el-dialog v-model="dayDialogOpen" :title="dayDialogTitle" width="520px" class="day-dialog">
      <div v-if="dayDialogItems.length" class="day-list">
        <button
          v-for="item in dayDialogItems"
          :key="item.id"
          type="button"
          class="day-row"
          @click="openCalendarItem(item); dayDialogOpen = false"
        >
          <span class="status-pill" :class="statusClass(item.status)">
            <span class="kp-dot"></span>{{ statusLabel(item.status) }}
          </span>
          <span class="day-row-title">{{ item.title || t('common.untitledTitle') }}</span>
          <span class="day-row-author">{{ item.author || '—' }}</span>
        </button>
      </div>
      <div v-else class="import-empty">{{ t('content.calendar.emptyDay') }}</div>
    </el-dialog>

    <el-dialog v-model="seoOpen" title="批量编辑 SEO" width="560px" class="bulk-seo-dialog">
      <p class="import-format-tip">留空的字段不会修改。标题与描述支持占位符 <code>{title}</code>、<code>{excerpt}</code>，会按每篇内容替换。</p>
      <el-form label-position="top">
        <el-form-item label="SEO 标题">
          <el-input v-model="seoForm.title" maxlength="120" show-word-limit placeholder="例如：{title} - Kernpad" />
        </el-form-item>
        <el-form-item label="SEO 描述">
          <el-input v-model="seoForm.description" type="textarea" :rows="4" maxlength="320" show-word-limit placeholder="例如：{excerpt}" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="seoOpen = false">{{ t('common.cancel') }}</el-button>
        <el-button type="primary" :loading="bulkBusy === 'seo'" @click="submitSeoBatch">应用到所选内容</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="aiJobsOpen" title="AI 批量任务" width="min(640px, 94vw)" class="ai-jobs-dialog" @closed="stopAIPoll">
      <div class="ai-jobs-budget">
        本月已使用 AI 批量额度：<strong>{{ aiBudget.used }} 条</strong>
        <span v-if="aiBudget.limit"> / {{ aiBudget.limit }} 条</span>
        <span v-else>（未设置上限）</span>
      </div>
      <div v-if="!aiJobs.length" class="ai-jobs-empty">还没有 AI 批量任务。选中内容后通过「AI 批量」发起，任务会在后台执行。</div>
      <div v-for="job in aiJobs" :key="job.id" class="ai-job-row">
        <div class="ai-job-head">
          <strong>{{ aiActionLabel(job.action) }}</strong>
          <el-tag :type="aiJobTagType(job.status)" size="small">{{ aiJobStatusLabel(job.status) }}</el-tag>
        </div>
        <div class="ai-job-progress">
          已处理 {{ (job.progress && job.progress.done) || 0 }} / {{ (job.progress && job.progress.total) || 0 }} 条
          <span v-if="job.progress && job.progress.failed" class="ai-job-failed">失败 {{ job.progress.failed }} 条</span>
        </div>
        <el-progress :percentage="aiJobPercent(job)" :stroke-width="6" :status="job.status === 'failed' ? 'exception' : (job.status === 'done' ? 'success' : '')" />
        <div v-if="job.error" class="ai-job-error">{{ job.error }}</div>
        <div class="ai-job-meta">
          {{ formatDate(job.created_at) }} · 第 {{ job.attempts || 0 }} 次执行
        </div>
        <div class="ai-job-actions">
          <el-button v-if="job.status === 'pending'" size="small" @click="cancelAIJob(job)">取消</el-button>
          <el-button v-if="job.status === 'failed' || job.status === 'done'" size="small" type="primary" plain @click="retryAIJob(job)">重新执行</el-button>
        </div>
      </div>
      <template #footer>
        <el-button @click="aiJobsOpen = false">关闭</el-button>
        <el-button :loading="aiLoading" @click="loadAIJobs">刷新</el-button>
      </template>
    </el-dialog>

    <div class="list-head">
      <el-tabs v-model="activeTab" class="list-tabs" @tab-change="onTabChange">
        <el-tab-pane :label="t('content.tab.posts')" name="post" />
        <el-tab-pane :label="t('content.tab.pages')" name="page" />
        <el-tab-pane :label="t('common.trash')" name="trash" />
      </el-tabs>
      <div class="view-switch" role="group" :aria-label="t('content.view.switch')">
        <button
          type="button"
          class="view-btn"
          :class="{ active: viewMode === 'list' }"
          @click="setView('list')"
        >
          <el-icon><List /></el-icon>
          {{ t('content.view.list') }}
        </button>
        <button
          type="button"
          class="view-btn"
          :class="{ active: viewMode === 'calendar' }"
          @click="setView('calendar')"
        >
          <el-icon><Calendar /></el-icon>
          {{ t('content.view.calendar') }}
        </button>
      </div>
    </div>

    <div v-if="viewMode === 'list'" class="toolbar">
      <el-input
        v-model="qInput"
        class="kp-search-input"
        :aria-label="t('content.searchPlaceholder')"
        :placeholder="t('content.searchPlaceholder')"
        clearable
        @keyup.enter="applyFilters"
        @clear="applyFilters"
      >
        <template #prefix><el-icon><Search /></el-icon></template>
      </el-input>
      <el-tag
        v-if="taxonomyFilter"
        closable
        type="info"
        class="tax-filter-chip"
        @close="clearTaxonomy"
      >
        {{ taxonomyChipLabel }}
      </el-tag>

      <el-select
        v-if="activeTab !== 'trash'"
        v-model="statusInput"
        :aria-label="t('content.status.all')"
        :placeholder="t('content.status.all')"
        clearable
        style="width: 138px"
        @change="applyFilters"
      >
        <el-option :label="t('content.status.all')" value="" />
        <el-option :label="t('common.published')" value="published" />
        <el-option :label="t('status.pendingReview')" value="pending_review" />
        <el-option :label="t('common.draft')" value="draft" />
        <el-option :label="t('content.sort.scheduled')" value="scheduled" />
        <el-option :label="t('status.archived')" value="archived" />
      </el-select>

      <el-select v-model="sortInput" aria-label="内容排序" style="width: 132px" @change="applyFilters">
        <el-option :label="t('content.sort.pinned')" value="pinned" />
        <el-option :label="t('content.sort.updated')" value="updated" />
        <el-option :label="t('content.sort.published')" value="published" />
        <el-option :label="t('content.sort.created')" value="created" />
      </el-select>

      <el-button @click="load">
        <el-icon><Refresh /></el-icon>{{ t('common.refresh') }}</el-button>
      <span class="grow"></span>
      <span class="muted" style="font-size: 12px">{{ t('content.count', { count: total }) }}</span>
    </div>

    <div v-else class="kp-card calendar-card">
      <div class="cal-head">
        <div>
          <h3>{{ calendarTitle }}</h3>
          <p class="muted">{{ t('content.calendar.hint') }}</p>
        </div>
        <div class="cal-actions">
          <el-button size="small" :aria-label="t('content.calendar.prevMonth')" @click="shiftMonth(-1)">
            <el-icon><ArrowLeft /></el-icon>
          </el-button>
          <el-button size="small" @click="goToday">{{ t('content.calendar.today') }}</el-button>
          <el-button size="small" :aria-label="t('content.calendar.nextMonth')" @click="shiftMonth(1)">
            <el-icon><ArrowRight /></el-icon>
          </el-button>
        </div>
      </div>

      <div class="cal-scroll">
        <div class="cal-weekdays">
          <span v-for="w in WEEKDAYS" :key="w">{{ w }}</span>
        </div>

        <div v-loading="calendarLoading" class="cal-grid">
          <div
            v-for="day in calendarDays"
            :key="day.key"
            class="cal-cell"
            :class="{ 'is-out': !day.inMonth, 'is-today': day.today }"
          >
            <div class="cal-daynum">{{ day.day }}</div>
            <button
              v-for="item in day.items"
              :key="item.id"
              type="button"
              class="cal-item"
              :class="statusClass(item.status)"
              :title="`${statusLabel(item.status)} · ${item.title || t('common.untitledTitle')}`"
              @click="openCalendarItem(item)"
            >
              <span class="cal-item-title">{{ item.title || t('common.untitledTitle') }}</span>
            </button>
            <button v-if="day.more" type="button" class="cal-more" @click="openDay(day)">
              +{{ day.more }}
            </button>
          </div>
        </div>
      </div>
    </div>

    <div v-if="viewMode === 'list'" class="kp-card table-card">
      <el-table
        ref="tableRef"
        v-loading="loading"
        :data="items"
        row-key="id"
        style="width: 100%"
        @row-dblclick="onRowDblClick"
        @selection-change="onSelectionChange"
      >
        <el-table-column type="selection" :width="narrow ? 42 : 46" :selectable="() => true" />
        <el-table-column :label="t('content.col.title')" :min-width="narrow ? 150 : 220">
          <template #default="{ row }">
            <div class="ct-title">
              <div class="ct-head">
                <router-link v-if="activeTab !== 'trash'" :to="`/content/${row.id}`">
                  {{ row.title || t('common.untitledTitle') }}
                </router-link>
                <span v-else class="ct-title-text">{{ row.title || t('common.untitledTitle') }}</span>
                <span v-if="row.pinned" class="ct-badge pinned">{{ t('content.badge.pinned') }}</span>
                <span v-if="row.featured" class="ct-badge featured">{{ t('content.badge.featured') }}</span>
                <el-dropdown
                  v-if="narrow && canSwitchStatus(row)"
                  trigger="click"
                  :disabled="busyId === row.id"
                  @command="(cmd) => onStatusCommand(cmd, row)"
                >
                  <button
                    type="button"
                    class="ct-badge ct-status-btn"
                    :class="statusClass(row.status)"
                    :aria-label="statusSwitchHint(row)"
                    :title="statusSwitchHint(row)"
                    @click.stop
                  >
                    {{ statusLabel(row.status) }}
                    <el-icon class="status-switch-caret"><ArrowDown /></el-icon>
                  </button>
                  <template #dropdown>
                    <el-dropdown-menu>
                      <el-dropdown-item command="publish" :disabled="row.status === 'published' || !can('content:publish')">
                        <span class="status-menu-dot published"></span>{{ t('status.published') }}
                        <el-icon v-if="row.status === 'published'" class="status-menu-check"><Check /></el-icon>
                      </el-dropdown-item>
                      <el-dropdown-item command="unpublish" :disabled="row.status === 'draft'">
                        <span class="status-menu-dot draft"></span>{{ t('status.draft') }}
                        <el-icon v-if="row.status === 'draft'" class="status-menu-check"><Check /></el-icon>
                      </el-dropdown-item>
                    </el-dropdown-menu>
                  </template>
                </el-dropdown>
                <span v-else-if="narrow" class="ct-badge">{{ statusLabel(row.status) }}</span>
              </div>
              <div class="ct-sub">
                <span v-if="row.excerpt">{{ row.excerpt }}</span>
                <span v-else class="faint">{{ t('content.noExcerpt') }}</span>
              </div>
            </div>
          </template>
        </el-table-column>
        <el-table-column :label="t('content.col.author')" v-if="!narrow" width="96">
          <template #default="{ row }">
            <span class="text-sm">{{ row.author_name || '—' }}</span>
          </template>
        </el-table-column>
        <el-table-column :label="t('content.col.category')" v-if="!narrow" width="120">
          <template #default="{ row }">
            <template v-if="row.categories && row.categories.length">
              <el-tag v-for="cat in row.categories.slice(0, 2)" :key="cat.id" size="small" effect="plain">
                {{ cat.name }}
              </el-tag>
              <el-tag v-if="row.categories.length > 2" size="small" effect="plain">
                +{{ row.categories.length - 2 }}
              </el-tag>
            </template>
            <span v-else class="faint">—</span>
          </template>
        </el-table-column>
        <el-table-column :label="t('content.col.status')" v-if="!narrow" width="124">
          <template #default="{ row }">
            <el-dropdown
              v-if="canSwitchStatus(row)"
              trigger="click"
              :disabled="busyId === row.id"
              @command="(cmd) => onStatusCommand(cmd, row)"
            >
              <button
                type="button"
                class="status-pill status-switch-btn"
                :class="[statusClass(row.status), { 'is-busy': busyId === row.id }]"
                :aria-label="statusSwitchHint(row)"
                :title="statusSwitchHint(row)"
              >
                <span class="kp-dot"></span>{{ statusLabel(row.status) }}
                <el-icon class="status-switch-caret"><ArrowDown /></el-icon>
              </button>
              <template #dropdown>
                <el-dropdown-menu class="status-switch-menu">
                  <el-dropdown-item command="publish" :disabled="row.status === 'published' || !can('content:publish')">
                    <span class="status-menu-dot published"></span>{{ t('status.published') }}
                    <el-icon v-if="row.status === 'published'" class="status-menu-check"><Check /></el-icon>
                  </el-dropdown-item>
                  <el-dropdown-item command="unpublish" :disabled="row.status === 'draft'">
                    <span class="status-menu-dot draft"></span>{{ t('status.draft') }}
                    <el-icon v-if="row.status === 'draft'" class="status-menu-check"><Check /></el-icon>
                  </el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
            <span v-else class="status-pill" :class="statusClass(row.status)">
              <span class="kp-dot"></span>{{ statusLabel(row.status) }}
            </span>
          </template>
        </el-table-column>
        <el-table-column :label="t('content.col.updated')" v-if="!narrow" width="132">
          <template #default="{ row }">
            <span class="text-xs mono">{{ shortTime(row.updated_at) }}</span>
          </template>
        </el-table-column>
        <el-table-column v-if="activeTab === 'trash' && !narrow" label="自动清理" width="130">
          <template #default="{ row }">
            <span class="text-xs mono">{{ row.trash_expires_at ? formatDate(row.trash_expires_at) : '按站点设置' }}</span>
          </template>
        </el-table-column>
        <el-table-column :label="t('content.col.actions')" :width="narrow ? 128 : 210" fixed="right">
          <template #default="{ row }">
            <div class="table-actions">
              <el-button v-if="activeTab !== 'trash'" link type="primary" @click="edit(row)">{{ t('common.edit') }}</el-button>
              <el-button
                v-if="row.status === 'published'"
                link
                type="primary"
                @click="openPreview(row)"
              >
                {{ t('content.action.preview') }}
              </el-button>
              <el-button
                v-if="activeTab !== 'trash' && row.status === 'pending_review' && can('content:approve')"
                link
                type="warning"
                :loading="busyId === row.id"
                @click="approve(row)"
              >
                {{ t('content.action.approve') }}
              </el-button>
              <el-button
                v-if="
                  activeTab !== 'trash' &&
                  row.status !== 'published' &&
                  row.status !== 'pending_review' &&
                  can('content:publish')
                "
                link
                type="success"
                :loading="busyId === row.id"
                @click="publish(row)"
              >{{ t('common.publish') }}</el-button>

              <el-dropdown v-if="activeTab === 'trash'" trigger="click" @command="(cmd) => onTrashCommand(cmd, row)">
                <el-button link type="primary">{{ t('common.more') }}<el-icon class="el-icon--right"><ArrowDown /></el-icon>
                </el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="restore">{{ t('content.action.restoreDraft') }}</el-dropdown-item>
                    <el-dropdown-item command="purge" divided>
                      <span style="color: var(--el-color-danger)">{{ t('content.action.deleteForever') }}</span>
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>

              <el-dropdown v-else trigger="click" @command="(cmd) => onCommand(cmd, row)">
                <el-button link type="primary">{{ t('common.more') }}<el-icon class="el-icon--right"><ArrowDown /></el-icon>
                </el-button>
                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="pin">{{ row.pinned ? t('content.action.unpin') : t('content.action.pin') }}</el-dropdown-item>
                    <el-dropdown-item command="feature">
                      {{ row.featured ? t('content.action.unfeature') : t('content.action.feature') }}
                    </el-dropdown-item>
                    <el-dropdown-item v-if="can('content:create')" command="duplicate" divided>
                      {{ t('content.action.duplicateDraft') }}
                    </el-dropdown-item>
                    <el-dropdown-item v-if="row.status === 'published'" command="unpublish" divided>{{ t('common.unpublish') }}</el-dropdown-item>
                    <el-dropdown-item command="trash" divided>
                      <span style="color: var(--el-color-danger)">移入回收站</span>
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>

        <template #empty>
          <EmptyState
            v-if="!loading"
            :title="activeTab === 'trash' ? t('content.empty.trashTitle') : t('content.empty.title')"
            :description="
              activeTab === 'trash'
                ? t('content.empty.trashDesc')
                : t('content.empty.desc')
            "
            :action-text="emptyActionText"
            @action="onEmptyAction"
          />
        </template>
      </el-table>

      <div v-if="total > pageSize" class="pager">
        <span class="total">{{ t('content.pageInfo', { page, total }) }}</span>
        <el-pagination
          layout="prev, pager, next"
          :total="total"
          :page-size="pageSize"
          :current-page="page"
          background
          @current-change="onPage"
        />
      </div>
    </div>

    <el-drawer
      v-model="previewOpen"
      :title="t('hub.preview.title')"
      size="360px"
      class="hub-preview-drawer"
      append-to-body
    >
      <div v-if="previewRow" class="hub-preview-body">
        <div class="hub-preview-cover" :class="{ 'is-gradient': !previewRow.cover_url }">
          <img v-if="previewRow.cover_url" :src="mediaUrl(previewRow.cover_url)" :alt="previewRow.title || ''" />
        </div>
        <h3 class="hub-preview-title">{{ previewRow.title || t('common.untitledTitle') }}</h3>
        <p class="hub-preview-excerpt">
          {{ previewRow.excerpt || t('content.noExcerpt') }}
        </p>
        <dl class="hub-preview-meta">
          <div><dt>{{ t('content.col.status') }}</dt><dd>{{ statusLabel(previewRow.status) }}</dd></div>
          <div><dt>{{ t('content.col.author') }}</dt><dd>{{ previewRow.author_name || '—' }}</dd></div>
          <div>
            <dt>{{ t('content.col.category') }}</dt>
            <dd>
              {{ (previewRow.categories || []).map((c) => c.name).join(' / ') || '—' }}
            </dd>
          </div>
          <div><dt>{{ t('content.col.updated') }}</dt><dd>{{ formatDate(previewRow.updated_at) }}</dd></div>
        </dl>
      </div>
      <template #footer>
        <div class="hub-preview-foot">
          <el-button @click="openExternal(previewRow)">{{ t('hub.preview.openSite') }}</el-button>
          <el-button type="primary" @click="previewOpen = false; edit(previewRow)">
            {{ t('hub.preview.edit') }} →
          </el-button>
        </div>
      </template>
    </el-drawer>
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import api, { buildQuery } from '../api'
import { can, session } from '../session'
import {
  absoluteUrl,
  formatDate,
  mediaUrl,
  statusClass,
  statusLabel
} from '../utils'

function shortTime(value) {
  const s = formatDate(value)
  return s.length >= 16 ? s.slice(5, 16) : s
}

const route = useRoute()
const router = useRouter()

const items = ref([])
const total = ref(0)
const loading = ref(false)
const busyId = ref('')
const tableRef = ref(null)
const selection = ref([])
const page = ref(1)
const pageSize = 20
const qInput = ref('')
const statusInput = ref('')
const sortInput = ref('updated')

/** 批量操作上限，与后端保持一致。 */
const MAX_BULK = 200

const categories = ref([])
const tags = ref([])
const taxonomyFilter = computed(() =>
  typeof route.query.taxonomy === 'string' ? route.query.taxonomy : ''
)
const taxonomyName = computed(() =>
  typeof route.query.taxonomy_name === 'string' && route.query.taxonomy_name
    ? route.query.taxonomy_name
    : taxonomyFilter.value
)
const taxonomyChipLabel = computed(() => {
  const kinds = {
    category: t('taxonomy.kind.category'),
    tag: t('taxonomy.kind.tag'),
    series: t('taxonomy.kind.series')
  }
  const kind = kinds[route.query.taxonomy_kind] || ''
  return t('content.taxonomyFilter', { label: kind, name: taxonomyName.value })
})
const emptyActionText = computed(() =>
  activeTab.value === 'trash' ? '' : activeTab.value === 'page' ? t('content.newPage') : t('content.empty.action')
)
const bulkTagIds = ref([])
const tagPopOpen = ref(false)
const untagPopOpen = ref(false)
const bulkUntagIds = ref([])
const seoOpen = ref(false)
const seoForm = reactive({ title: '', description: '' })
const bulkBusy = ref('')
const aiJobsOpen = ref(false)
const aiJobs = ref([])
const aiLoading = ref(false)
const aiBudget = reactive({ limit: 0, used: 0 })
let aiPollTimer = null
/** 分批执行时的进度文案，例如「已处理 200/450」。 */
const bulkProgress = ref('')
const importing = ref(false)
const importInput = ref(null)
/** 导入结果对话框：后端逐行返回的 errors 最多展示这么多条。 */
const importErrorLimit = 50
const importDialogOpen = ref(false)
const importResult = reactive({ imported: 0, skipped: 0, errors: [] })
const importErrorsShown = computed(() => importResult.errors.slice(0, importErrorLimit))

/** 导入格式：markdown 走后端多文件接口，wxr / csv 走带格式的单项接口。 */
const IMPORT_FORMATS = [
  {
    value: 'markdown',
    label: 'Markdown',
    desc: '支持 .md / .markdown / .txt，可一次选择多个文件，每个文件生成一篇草稿。'
  },
  {
    value: 'wxr',
    label: 'WXR',
    desc: 'WordPress 导出的 XML，保留标题、正文、摘要与分类标签。'
  },
  {
    value: 'csv',
    label: 'CSV',
    desc: '一行一篇内容，列名对应标题、正文、摘要等字段。'
  }
]
const importFormat = ref('markdown')
const importFormatOpen = ref(false)
const importAccept = computed(() =>
  importFormat.value === 'wxr' ? '.xml' : importFormat.value === 'csv' ? '.csv' : '.md,.markdown,.txt'
)
const importMultiple = computed(() => importFormat.value === 'markdown')

const viewMode = ref('list')
const WEEKDAYS = ['一', '二', '三', '四', '五', '六', '日']
const calendarCursor = ref(new Date(new Date().getFullYear(), new Date().getMonth(), 1))
const calendarItems = ref([])
const calendarLoading = ref(false)
const previewOpen = ref(false)
const previewRow = ref(null)
const dayDialogOpen = ref(false)
const dayDialogTitle = ref('')
const dayDialogItems = ref([])

const calendarTitle = computed(
  () => `${calendarCursor.value.getFullYear()} 年 ${calendarCursor.value.getMonth() + 1} 月`
)

function pad2(n) {
  return String(n).padStart(2, '0')
}

function dateStamp(date) {
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`
}

function itemDateKey(value) {
  if (!value) return ''
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return dateStamp(date)
}

/** 周一开头的 6×7 月视图；每格最多 3 条，其余折叠为 +N。 */
const calendarDays = computed(() => {
  const year = calendarCursor.value.getFullYear()
  const month = calendarCursor.value.getMonth()
  const first = new Date(year, month, 1)
  const offset = (first.getDay() + 6) % 7
  const todayKey = dateStamp(new Date())
  const bucket = {}
  calendarItems.value.forEach((item) => {
    const key = itemDateKey(item.publish_at)
    if (!key) return
    if (!bucket[key]) bucket[key] = []
    bucket[key].push(item)
  })
  Object.values(bucket).forEach((list) => {
    list.sort((a, b) => new Date(a.publish_at) - new Date(b.publish_at))
  })
  return Array.from({ length: 42 }, (_, index) => {
    const date = new Date(year, month, 1 - offset + index)
    const key = dateStamp(date)
    const list = bucket[key] || []
    return {
      key,
      day: date.getDate(),
      inMonth: date.getMonth() === month,
      today: key === todayKey,
      items: list.slice(0, 3),
      more: Math.max(0, list.length - 3),
      all: list
    }
  })
})

const narrow = ref(typeof window !== 'undefined' && window.innerWidth < 720)

const activeTab = computed({
  get() {
    if (route.query.trash === '1' || route.query.section === 'trash') return 'trash'
    if (route.query.type === 'page' || route.query.section === 'pages') return 'page'
    return 'post'
  },
  set(value) {
    const query = { ...route.query }
    delete query.trash
    delete query.type
    delete query.status
    delete query.q
    delete query.page
    if (value === 'trash') {
      query.section = 'trash'
      query.trash = '1'
      delete query.taxonomy
      delete query.taxonomy_name
      delete query.taxonomy_kind
    } else if (value === 'page') {
      query.section = 'pages'
      query.type = 'page'
    } else {
      query.section = 'posts'
    }
    router.replace({ path: '/content', query })
  }
})

function clearTaxonomy() {
  const query = { ...route.query }
  delete query.taxonomy
  delete query.taxonomy_name
  delete query.taxonomy_kind
  delete query.page
  router.replace({ path: '/content', query })
}

function previewPath(row) {
  return row.type === 'page' ? `/${row.slug}` : `/posts/${row.slug}`
}

function openPreview(row) {
  previewRow.value = row
  previewOpen.value = true
}

function openExternal(row) {
  if (!row) return
  const url = absoluteUrl(session.site.url, previewPath(row))
  window.open(url, '_blank', 'noopener')
}

function syncFromRoute() {
  qInput.value = typeof route.query.q === 'string' ? route.query.q : ''
  statusInput.value = typeof route.query.status === 'string' ? route.query.status : ''
  sortInput.value = typeof route.query.sort === 'string' ? route.query.sort : 'updated'
  page.value = Math.max(1, Number(route.query.page) || 1)
}

async function load() {
  syncFromRoute()
  loading.value = true
  const isTrash = activeTab.value === 'trash'
  const params = {
    page: page.value,
    size: pageSize,
    sort: sortInput.value,
    q: qInput.value.trim(),
    status: isTrash ? 'trash' : statusInput.value,
    type: isTrash ? '' : activeTab.value,
    trash: isTrash ? 1 : '',
    taxonomy: isTrash ? '' : taxonomyFilter.value
  }
  try {
    const data = await api.get(`/content${buildQuery(params)}`)
    items.value = (data && data.items) || []
    total.value = (data && data.total) || 0
    window.dispatchEvent(new CustomEvent('kp:content-changed'))
  } catch {
    items.value = []
    total.value = 0
  } finally {
    loading.value = false
  }
}

function applyFilters() {
  const query = { ...route.query }
  if (qInput.value.trim()) query.q = qInput.value.trim()
  else delete query.q
  if (statusInput.value) query.status = statusInput.value
  else delete query.status
  if (sortInput.value && sortInput.value !== 'updated') query.sort = sortInput.value
  else delete query.sort
  delete query.page
  router.replace({ path: '/content', query })
}

function onPage(p) {
  router.replace({ path: '/content', query: { ...route.query, page: p } })
}

function onTabChange() {
  qInput.value = ''
  statusInput.value = ''
}

function edit(row) {
  router.push(`/content/${row.id}`)
}

function onRowDblClick(row) {
  if (activeTab.value === 'trash') return
  edit(row)
}

function onEmptyAction() {
  if (activeTab.value === 'trash') return
  router.push(`/content/new?type=${activeTab.value === 'page' ? 'page' : 'post'}`)
}

const BULK_CONFIRM = {
  publish: { text: '发布选中的内容？', title: '批量发布' },
  unpublish: { text: '取消发布选中的内容？它们会回到草稿状态。', title: '批量取消发布' },
  trash: { text: '将选中的内容移入回收站？之后仍可以恢复。', title: '批量移入回收站', type: 'warning' },
  restore: { text: '将选中的内容恢复到草稿？', title: '批量恢复' },
  delete: { text: '彻底删除选中的内容？此操作不可撤销。', title: '批量彻底删除', type: 'error' },
  pin: { text: '将选中的内容置顶？', title: '批量置顶' },
  unpin: { text: '取消选中内容的置顶？', title: '批量取消置顶' },
  feature: { text: '将选中的内容设为推荐？', title: '批量设为推荐' },
  unfeature: { text: '取消选中内容的推荐？', title: '批量取消推荐' }
}

const BULK_SUCCESS = {
  publish: '已发布',
  unpublish: '已取消发布',
  trash: '已移入回收站',
  restore: '已恢复',
  delete: '已彻底删除',
  pin: '已置顶',
  unpin: '已取消置顶',
  feature: '已设为推荐',
  unfeature: '已取消推荐',
  move_category: '已移动分类',
  add_tags: '已添加标签',
  remove_tags: '已移除标签',
  set_seo: '已更新 SEO'
}

const BULK_ERRORS = {
  not_found: '内容不存在或已被删除',
  forbidden: '没有权限',
  version_conflict: '版本冲突',
  conflict: '当前状态不允许该操作'
}

function onSelectionChange(rows) {
  selection.value = rows
}

function clearSelection() {
  selection.value = []
  tableRef.value?.clearSelection()
}

function bulkErrorText(failed) {
  if (!failed || !failed.length) return ''
  const first = failed[0] || {}
  const reason = BULK_ERRORS[first.error] || first.error || '未知错误'
  return failed.length > 1 ? `${failed.length} 项失败，例如：${reason}` : reason
}

async function runBulk(action) {
  if (!selection.value.length) return
  const confirm = BULK_CONFIRM[action]
  if (confirm) {
    try {
      await ElMessageBox.confirm(confirm.text, confirm.title, {
        confirmButtonText: '确定',
        cancelButtonText: '取消',
        type: confirm.type || 'info'
      })
    } catch {
      return
    }
  }
  await postBulk(
    selection.value.map((row) => row.id),
    action,
    () => {
      clearSelection()
      load()
    }
  )
}

/**
 * 所有批量动作的统一入口：后端单次最多 200 条，前端按 MAX_BULK 顺序切片，
 * 逐片上报进度「已处理 X/Y」，全部结束后汇总 affected/failed 并刷新列表。
 */
async function postBulk(ids, action, onDone, extra = {}) {
  if (!ids.length) return
  const total = ids.length
  const chunks = []
  for (let i = 0; i < total; i += MAX_BULK) chunks.push(ids.slice(i, i + MAX_BULK))

  let affected = 0
  let finished = 0
  const failed = []
  let aborted = false
  bulkProgress.value = chunks.length > 1 ? `已处理 0/${total}` : ''
  try {
    for (const chunk of chunks) {
      const data = await api.post('/content/bulk', { ids: chunk, action, ...extra })
      affected += Number((data && data.affected) || 0)
      const chunkFailed = (data && data.failed) || []
      if (Array.isArray(chunkFailed)) failed.push(...chunkFailed)
      finished += chunk.length
      if (chunks.length > 1) bulkProgress.value = `已处理 ${Math.min(finished, total)}/${total}`
    }
  } catch {
    aborted = true
  } finally {
    bulkProgress.value = ''
  }

  if (finished === 0 && aborted) return
  const label = BULK_SUCCESS[action] || '已完成'
  if (failed.length) {
    ElMessage.warning(`${label} ${affected} 项（共 ${total} 项）；${bulkErrorText(failed)}`)
  } else {
    ElMessage.success(`${label} ${affected} 项（共 ${total} 项）`)
  }
  if (onDone) onDone()
  else load()
}

async function loadTaxonomy() {
  try {
    const [catData, tagData] = await Promise.all([
      api.get('/taxonomy?kind=category', { silent: true }),
      api.get('/taxonomy?kind=tag', { silent: true })
    ])
    categories.value = Array.isArray(catData?.items) ? catData.items : []
    tags.value = Array.isArray(tagData?.items) ? tagData.items : []
  } catch {
    /* 分类/标签拉取失败时只隐藏对应入口，不影响列表 */
  }
}

async function runMoveCategory(categoryId) {
  const ids = selection.value.map((row) => row.id)
  if (!ids.length) return
  const target = categories.value.find((cat) => cat.id === categoryId)
  try {
    await ElMessageBox.confirm(
      `把选中的 ${ids.length} 项移到「${target ? target.name : '该分类'}」？`,
      '批量移动分类',
      { confirmButtonText: '移动', cancelButtonText: '取消', type: 'info' }
    )
  } catch {
    return
  }
  bulkBusy.value = 'category'
  try {
    await postBulk(ids, 'move_category', () => {
      clearSelection()
      load()
    }, { categoryId })
  } finally {
    bulkBusy.value = ''
  }
}

async function runAddTags() {
  const ids = selection.value.map((row) => row.id)
  if (!ids.length || !bulkTagIds.value.length) return
  bulkBusy.value = 'tags'
  try {
    await postBulk(ids, 'add_tags', () => {
      bulkTagIds.value = []
      tagPopOpen.value = false
      clearSelection()
      load()
    }, { tag_ids: bulkTagIds.value })
  } finally {
    bulkBusy.value = ''
  }
}

function openSeoBatch() {
  seoForm.title = ''
  seoForm.description = ''
  seoOpen.value = true
}

async function submitSeoBatch() {
  const ids = selection.value.map((row) => row.id)
  if (!ids.length) return
  if (!seoForm.title.trim() && !seoForm.description.trim()) {
    ElMessage.warning('请至少填写 SEO 标题或描述')
    return
  }
  const extra = {}
  if (seoForm.title.trim()) extra.seo_title = seoForm.title.trim()
  if (seoForm.description.trim()) extra.seo_description = seoForm.description.trim()
  bulkBusy.value = 'seo'
  try {
    await postBulk(ids, 'set_seo', () => {
      seoOpen.value = false
      clearSelection()
      load()
    }, extra)
  } finally {
    bulkBusy.value = ''
  }
}

async function runRemoveTags() {
  const ids = selection.value.map((row) => row.id)
  if (!ids.length || !bulkUntagIds.value.length) return
  bulkBusy.value = 'untag'
  try {
    await postBulk(ids, 'remove_tags', () => {
      bulkUntagIds.value = []
      untagPopOpen.value = false
      clearSelection()
      load()
    }, { tag_ids: bulkUntagIds.value })
  } finally {
    bulkBusy.value = ''
  }
}

async function runAIBatch(action) {
  const ids = selection.value.map((row) => row.id)
  if (!ids.length) return
  const labels = {
    summary: '生成摘要',
    seo_description: '生成 SEO 描述',
    cover: '自动生成配图',
    all: '生成摘要 / SEO 描述 / 配图'
  }
  try {
    await ElMessageBox.confirm(
      `对选中的 ${ids.length} 项内容创建「${labels[action] || action}」后台任务？每批最多 50 项，任务会在服务器后台执行，生成结果会直接保存为新版本。`,
      'AI 批量任务',
      { confirmButtonText: '创建任务', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  const chunks = []
  for (let i = 0; i < ids.length; i += 50) chunks.push(ids.slice(i, i + 50))
  bulkBusy.value = 'ai'
  try {
    for (const chunk of chunks) {
      await api.post('/content/ai-jobs', { ids: chunk, action })
    }
    ElMessage.success(`已创建 ${chunks.length} 个 AI 后台任务`)
    openAIJobs()
  } finally {
    bulkBusy.value = ''
  }
}

const AI_ACTIONS = {
  summary: '生成摘要',
  seo_description: '生成 SEO 描述',
  cover: '自动配图',
  all: '摘要 / SEO / 配图'
}
function aiActionLabel(action) { return AI_ACTIONS[action] || action }
function aiJobStatusLabel(status) {
  return { pending: '排队中', running: '运行中', done: '已完成', failed: '失败' }[status] || status
}
function aiJobTagType(status) {
  return { pending: 'info', running: 'warning', done: 'success', failed: 'danger' }[status] || 'info'
}
function aiJobPercent(job) {
  const total = Number((job.progress && job.progress.total) || 0)
  const done = Number((job.progress && job.progress.done) || 0)
  if (!total) return job.status === 'done' ? 100 : 0
  return Math.min(100, Math.round((done / total) * 100))
}
async function loadAIJobs(silent = false) {
  if (!silent) aiLoading.value = true
  try {
    const data = await api.get('/content/ai-jobs')
    aiJobs.value = (data && data.items) || []
    if (data && data.budget) {
      aiBudget.limit = Number(data.budget.limit || 0)
      aiBudget.used = Number(data.budget.used || 0)
    }
    if (aiJobs.value.some((j) => j.status === 'pending' || j.status === 'running')) startAIPoll()
    else stopAIPoll()
  } finally {
    aiLoading.value = false
  }
}
function startAIPoll() {
  if (aiPollTimer) return
  aiPollTimer = setInterval(async () => {
    if (!aiJobsOpen.value) { stopAIPoll(); return }
    try {
      const before = aiJobs.value.filter((j) => j.status === 'pending' || j.status === 'running').map((j) => j.id)
      const data = await api.get('/content/ai-jobs', { silent: true })
      aiJobs.value = (data && data.items) || []
      if (data && data.budget) {
        aiBudget.limit = Number(data.budget.limit || 0)
        aiBudget.used = Number(data.budget.used || 0)
      }
      const active = aiJobs.value.filter((j) => j.status === 'pending' || j.status === 'running').map((j) => j.id)
      if (before.some((id) => !active.includes(id))) load()
      if (!active.length) stopAIPoll()
    } catch { /* 下次轮询重试 */ }
  }, 2000)
}
function stopAIPoll() {
  if (aiPollTimer) { clearInterval(aiPollTimer); aiPollTimer = null }
}
function openAIJobs() {
  aiJobsOpen.value = true
  loadAIJobs()
}
async function cancelAIJob(job) {
  try {
    await api.post(`/content/ai-jobs/${job.id}/cancel`)
    ElMessage.success('任务已取消')
    await loadAIJobs(true)
  } catch { /* api 已提示 */ }
}
async function retryAIJob(job) {
  try {
    await api.post(`/content/ai-jobs/${job.id}/retry`)
    ElMessage.success('任务已重新排队')
    await loadAIJobs(true)
  } catch { /* api 已提示 */ }
}

async function purgeTrash(action) {
  const expired = action === 'purge_expired'
  try {
    await ElMessageBox.confirm(
      expired ? '立即清理回收站中已超过保留天数的内容？' : '清空整个回收站？其中的内容会被彻底删除，此操作不可撤销。',
      expired ? '清理已过期内容' : '清空回收站',
      { confirmButtonText: '确认清理', cancelButtonText: '取消', type: 'error' }
    )
  } catch {
    return
  }
  bulkBusy.value = expired ? 'purge' : 'empty'
  try {
    const data = await api.post('/content/bulk', { ids: [], action })
    const removed = Number((data && data.removed) || (data && data.affected) || 0)
    ElMessage.success(expired ? `已清理 ${removed} 项过期内容` : `已清空回收站，共 ${removed} 项`)
    clearSelection()
    await load()
  } finally {
    bulkBusy.value = ''
  }
}

/** 导出选中项；未选中时导出当前列表。 */
function exportContent(format) {
  const ids = selection.value.map((row) => row.id)
  if (ids.length > 1000) {
    ElMessage.warning('一次最多导出 1000 项，请分批导出。')
    return
  }
  const params = {
    format,
    type: activeTab.value === 'trash' ? '' : activeTab.value,
    ids: ids.length ? ids.join(',') : ''
  }
  window.open(`/api/v1/content/export${buildQuery(params)}`, '_blank', 'noopener')
  ElMessage.success(ids.length ? `正在导出选中的 ${ids.length} 项` : '正在导出当前列表')
}

function triggerImport() {
  importFormatOpen.value = true
}

function pickImportFile() {
  importFormatOpen.value = false
  nextTick(() => importInput.value?.click())
}

/** 后端可能返回 `{line|row|filename, message|error}` 或纯字符串，统一成表格行。 */
function normalizeImportError(err, index) {
  if (typeof err === 'string') return { line: index + 1, message: err }
  const source = err || {}
  const at = source.line ?? source.row ?? source.filename ?? index + 1
  const message = source.message ?? source.error ?? source.detail ?? '未知错误'
  return { line: at, message: String(message) }
}

async function onImportFiles(event) {
  const files = Array.from(event.target.files || [])
  event.target.value = ''
  if (!files.length) return
  const format = importFormat.value
  if (format === 'markdown' && files.length > 100) {
    ElMessage.warning('一次最多导入 100 个文件，请分批操作。')
    return
  }
  if (format !== 'markdown' && files.length > 1) {
    ElMessage.warning('该格式一次只能导入一个文件')
    return
  }

  importing.value = true
  try {
    let data
    if (format === 'markdown') {
      const form = new FormData()
      files.forEach((file) => form.append('files', file))
      data = await api.upload('/content/import', form)
      importResult.imported = Number(data?.imported || 0)
      importResult.skipped = Number(data?.skipped || 0)
      importResult.errors = Array.isArray(data?.errors)
        ? data.errors.map(normalizeImportError)
        : []
    } else {
      const form = new FormData()
      form.append('file', files[0])
      data = await api.upload(`/content/import/${format}`, form)
      const failed = Array.isArray(data?.failed) ? data.failed : []
      const created = Number(data?.created || 0)
      const total = Number(data?.total || 0)
      importResult.imported = created
      importResult.skipped = Math.max(0, total - created - failed.length)
      importResult.errors = failed.map((item, index) =>
        normalizeImportError({ filename: item.title, message: item.error }, index)
      )
    }
    if (importResult.imported) ElMessage.success(`已导入 ${importResult.imported} 篇内容`)
    else ElMessage.warning('没有可导入的内容，请检查文件格式。')
    if (importResult.skipped) ElMessage.warning(`另有 ${importResult.skipped} 个条目被跳过`)
    importDialogOpen.value = true
    load()
  } catch {
    /* api 已提示 */
  } finally {
    importing.value = false
  }
}

function setView(mode) {
  if (viewMode.value === mode) return
  viewMode.value = mode
  if (mode === 'calendar') loadCalendar()
}

async function loadCalendar() {
  calendarLoading.value = true
  try {
    const year = calendarCursor.value.getFullYear()
    const month = calendarCursor.value.getMonth()
    const first = new Date(year, month, 1)
    const offset = (first.getDay() + 6) % 7
    const gridStart = new Date(year, month, 1 - offset)
    const gridEnd = new Date(year, month, 1 - offset + 41)
    const params = { from: dateStamp(gridStart), to: dateStamp(gridEnd) }
    const data = await api.get(`/content/calendar${buildQuery(params)}`)
    calendarItems.value = Array.isArray(data?.items) ? data.items : []
  } catch {
    calendarItems.value = []
  } finally {
    calendarLoading.value = false
  }
}

function shiftMonth(delta) {
  calendarCursor.value = new Date(
    calendarCursor.value.getFullYear(),
    calendarCursor.value.getMonth() + delta,
    1
  )
  loadCalendar()
}

function goToday() {
  const now = new Date()
  calendarCursor.value = new Date(now.getFullYear(), now.getMonth(), 1)
  loadCalendar()
}

function openCalendarItem(item) {
  if (!item || !item.id) return
  router.push(`/content/${item.id}`)
}

function openDay(day) {
  dayDialogTitle.value = `${day.key} · ${day.all.length} 条内容`
  dayDialogItems.value = day.all
  dayDialogOpen.value = true
}

async function approve(row) {
  busyId.value = row.id
  try {
    await api.post(`/content/${row.id}/approve`)
    ElMessage.success('已通过审核')
    load()
  } catch {
    /* api 已提示 */
  } finally {
    busyId.value = ''
  }
}

async function publish(row) {
  busyId.value = row.id
  try {
    await api.post(`/content/${row.id}/publish`)
    ElMessage.success('已发布')
    load()
  } catch {
    /* api 已提示 */
  } finally {
    busyId.value = ''
  }
}

function canSwitchStatus(row) {
  if (activeTab.value === 'trash' || row.status === 'pending_review') return false
  if (row.status === 'published') return true
  return can('content:publish')
}

function statusSwitchHint(row) {
  return t('content.status.switchHint', { status: statusLabel(row.status) })
}

async function onStatusCommand(command, row) {
  if (command === 'publish') {
    await publish(row)
    return
  }
  if (command === 'unpublish') {
    busyId.value = row.id
    try {
      await api.post(`/content/${row.id}/unpublish`)
      ElMessage.success(t('content.status.turnedDraft'))
      load()
    } catch {
      /* api 已提示 */
    } finally {
      busyId.value = ''
    }
  }
}

async function onCommand(command, row) {
  if (command === 'duplicate') {
    await duplicate(row)
    return
  }
  if (command === 'pin') {
    const action = row.pinned ? 'unpin' : 'pin'
    await postBulk([row.id], action)
    return
  }
  if (command === 'feature') {
    const action = row.featured ? 'unfeature' : 'feature'
    await postBulk([row.id], action)
    return
  }
  if (command === 'trash') {
    try {
      await ElMessageBox.confirm(
        `将「${row.title || '未命名内容'}」移入回收站？之后仍可以恢复。`,
        '移入回收站',
        { confirmButtonText: '移入回收站', cancelButtonText: '取消', type: 'warning' }
      )
    } catch {
      return
    }
    await doAction(() => api.del(`/content/${row.id}`), '已移入回收站')
  } else if (command === 'unpublish') {
    await doAction(() => api.post(`/content/${row.id}/unpublish`), '已取消发布')
  }
}

async function duplicate(row) {
  busyId.value = row.id
  try {
    const source = (await api.get(`/content/${row.id}`)) || row
    const ids = (list) => (Array.isArray(list) ? list.map((item) => item.id).filter(Boolean) : [])
    const payload = {
      type: source.type || row.type || 'post',
      title: `${source.title || row.title || '未命名内容'}（副本）`,
      content_raw: source.content_raw || '',
      excerpt: source.excerpt || '',
      status: 'draft',
      template: source.template || '',
      parent_id: source.parent_id || '',
      cover_media_id: source.cover_media_id || '',
      seo_title: source.seo_title || '',
      seo_description: source.seo_description || '',
      canonical_url: source.canonical_url || '',
      access: source.access || '',
      custom_type: source.custom_type || '',
      custom_fields: source.custom_fields || null,
      category_ids: ids(source.categories || row.categories),
      tag_ids: ids(source.tags || row.tags)
    }
    const created = await api.post('/content', payload)
    ElMessage.success(t('content.duplicate.success'))
    if (created && created.id) router.push(`/content/${created.id}`)
    else load()
  } catch {
    /* api 已提示 */
  } finally {
    busyId.value = ''
  }
}

async function onTrashCommand(command, row) {
  if (command === 'restore') {
    await doAction(() => api.post(`/content/${row.id}/restore`), '已恢复')
    return
  }
  if (command === 'purge') {
    try {
      await ElMessageBox.confirm(
        `彻底删除「${row.title || '未命名内容'}」？此操作不可撤销，关联评论也会一并删除。`,
        '彻底删除',
        { confirmButtonText: '彻底删除', cancelButtonText: '取消', type: 'error' }
      )
    } catch {
      return
    }
    await doAction(() => api.del(`/content/${row.id}?purge=true`), '已彻底删除')
  }
}

async function doAction(fn, successText) {
  try {
    await fn()
    ElMessage.success(successText)
    load()
  } catch {
    /* api 已提示 */
  }
}

onMounted(() => {
  const onResize = () => { narrow.value = window.innerWidth < 720 }
  window.addEventListener('resize', onResize, { passive: true })
  onResize()
  loadTaxonomy()
  if (route.query.ai_jobs === '1') openAIJobs()
})

onBeforeUnmount(() => stopAIPoll())

watch(
  () => route.fullPath,
  () => load(),
  { immediate: true }
)
</script>

<style scoped>
.ai-jobs-budget {
  font-size: 13px;
  color: var(--el-text-color-secondary);
  margin-bottom: 14px;
  padding: 10px 12px;
  border-radius: 10px;
  background: var(--el-fill-color-light);
}
.ai-jobs-empty {
  padding: 26px 12px;
  text-align: center;
  color: var(--el-text-color-secondary);
  font-size: 13px;
}
.ai-job-row {
  padding: 12px 14px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 12px;
  margin-bottom: 10px;
}
.ai-job-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 6px;
}
.ai-job-progress {
  font-size: 12.5px;
  color: var(--el-text-color-regular);
  margin-bottom: 8px;
}
.ai-job-failed { color: var(--el-color-danger); margin-left: 8px; }
.ai-job-error {
  margin-top: 8px;
  font-size: 12px;
  color: var(--el-color-danger);
  word-break: break-word;
}
.ai-job-meta {
  margin-top: 8px;
  font-size: 12px;
  color: var(--el-text-color-secondary);
}
.ai-job-actions {
  margin-top: 8px;
  display: flex;
  gap: 8px;
}
.list-tabs {
  margin-bottom: 6px;
}

.batch-bar {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
  padding: 10px 14px;
  margin-bottom: 14px;
  border: 1px solid #c7d2fe;
  background: #eef2ff;
  border-radius: 12px;
}

.trash-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 10px 14px;
  margin-bottom: 14px;
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 12px;
  background: var(--el-fill-color-lighter);
}

.batch-summary {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: none;
}

.batch-count {
  font-size: 12.5px;
  font-weight: 600;
  color: var(--kp-primary);
}

.batch-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.batch-actions .el-button + .el-button {
  margin-left: 0;
}

.ct-head {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-wrap: wrap;
}

.ct-head a {
  min-width: 0;
}

.ct-badge {
  flex: none;
  display: inline-flex;
  align-items: center;
  height: 18px;
  padding: 0 6px;
  border-radius: 5px;
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1;
}

.ct-badge.pinned {
  background: #fef3c7;
  color: #92400e;
}

.ct-badge.featured {
  background: #ede9fe;
  color: #5b21b6;
}

@media (max-width: 720px) {
  .batch-bar {
    align-items: stretch;
    flex-direction: column;
    gap: 8px;
  }

  .batch-actions {
    flex-wrap: nowrap;
    overflow-x: auto;
    padding-bottom: 4px;
    -webkit-overflow-scrolling: touch;
  }

  .batch-actions .el-button {
    flex: none;
  }

  .ct-sub {
    max-width: 220px;
  }
}

.ct-title a {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--kp-ink);
  display: block;
  line-height: 1.45;
}

.ct-title a:hover {
  color: var(--kp-primary);
}

.ct-title-text {
  font-size: 13.5px;
  font-weight: 600;
  color: var(--kp-ink);
  display: block;
  line-height: 1.45;
}

.tax-filter-chip {
  max-width: 220px;
}

.tax-filter-chip :deep(.el-tag__content) {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ct-sub {
  margin-top: 3px;
  font-size: 11.5px;
  color: var(--kp-muted);
  max-width: 420px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.visually-hidden-file {
  position: absolute;
  width: 1px;
  height: 1px;
  padding: 0;
  margin: -1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
  white-space: nowrap;
  border: 0;
}

.bulk-tag-pop {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.bulk-tag-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.batch-progress {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--kp-primary-deep);
  font-variant-numeric: tabular-nums;
}

.import-stats {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  margin-bottom: 14px;
}

.import-stat {
  padding: 3px 12px;
  border-radius: 999px;
  font-size: 12px;
  font-weight: 600;
}

.import-stat.ok {
  background: #ecfdf5;
  color: #047857;
}

.import-stat.skip {
  background: #fffbeb;
  color: #b45309;
}

.import-stat.fail {
  background: #fef2f2;
  color: #b91c1c;
}

.import-empty {
  padding: 22px 0;
  text-align: center;
  font-size: 13px;
  color: var(--kp-muted);
}

.import-more {
  font-size: 12px;
  color: var(--kp-muted);
}

.import-error-table :deep(.el-table__cell) {
  vertical-align: top;
}

.import-format-tip {
  margin: 0 0 12px;
  font-size: 12.5px;
  color: var(--kp-muted);
}

.import-format-list {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.import-format-item {
  display: flex;
  gap: 10px;
  align-items: flex-start;
  border: 1px solid var(--kp-line);
  border-radius: 10px;
  padding: 10px 12px;
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s;
}

.import-format-item.active {
  border-color: var(--kp-primary);
  background: rgba(79, 70, 229, 0.06);
}

.import-format-item input {
  margin-top: 3px;
  accent-color: var(--kp-primary);
}

.import-format-item strong {
  display: block;
  font-size: 13px;
  color: var(--kp-ink);
}

.import-format-item p {
  margin: 3px 0 0;
  font-size: 12px;
  line-height: 1.5;
  color: var(--kp-muted);
}

.list-head {
  display: flex;
  align-items: center;
  gap: 12px;
  flex-wrap: wrap;
}

.list-head .list-tabs {
  flex: 1 1 auto;
  min-width: 220px;
}

.view-switch {
  display: inline-flex;
  gap: 2px;
  padding: 3px;
  border: 1px solid var(--kp-line);
  border-radius: 9px;
  background: var(--kp-page);
}

.view-btn {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 0;
  border-radius: 7px;
  background: transparent;
  padding: 5px 12px;
  font: inherit;
  font-size: 12.5px;
  color: var(--kp-muted);
  cursor: pointer;
  transition: background 0.15s, color 0.15s;
}

.view-btn:hover {
  color: var(--kp-ink);
}

.view-btn.active {
  background: var(--kp-card);
  color: var(--kp-ink);
  box-shadow: var(--kp-shadow);
}

.calendar-card {
  padding: 16px;
  margin-bottom: 16px;
}

.cal-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 12px;
}

.cal-head h3 {
  margin: 0 0 4px;
  font-size: 15px;
  color: var(--kp-ink);
}

.cal-head p {
  margin: 0;
  font-size: 12px;
}

.cal-actions {
  display: flex;
  gap: 6px;
  flex: 0 0 auto;
}

.cal-scroll {
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
}

.cal-weekdays,
.cal-grid {
  min-width: 640px;
}

.cal-weekdays {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 6px;
  margin-bottom: 6px;
  text-align: center;
  font-size: 11.5px;
  color: var(--kp-muted);
}

.cal-grid {
  display: grid;
  grid-template-columns: repeat(7, minmax(0, 1fr));
  gap: 6px;
  min-height: 420px;
}

.cal-cell {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-height: 96px;
  padding: 6px;
  border: 1px solid var(--kp-line-soft);
  border-radius: 9px;
  background: var(--kp-card);
  overflow: hidden;
}

.cal-cell.is-out {
  background: var(--kp-page);
  opacity: 0.5;
}

.cal-cell.is-today {
  border-color: var(--kp-primary);
  box-shadow: 0 0 0 2px rgba(79, 70, 229, 0.12);
}

.cal-daynum {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--kp-muted);
}

.cal-cell.is-today .cal-daynum {
  color: var(--kp-primary);
}

.cal-item {
  width: 100%;
  border: 0;
  border-left: 3px solid #9ca3af;
  border-radius: 5px;
  background: #f1f2f7;
  color: #3b415c;
  padding: 2px 5px;
  font-size: 11px;
  font-family: inherit;
  line-height: 1.35;
  text-align: left;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
  cursor: pointer;
}

.cal-item.published {
  border-left-color: #10b981;
  background: #e9f9f2;
  color: #047857;
}

.cal-item.draft {
  border-left-color: var(--kp-muted, #6b7280);
  background: #f1f2f7;
  color: #5b6078;
}

.cal-item.pending_review {
  border-left-color: #f97316;
  background: #fff1e6;
  color: #c2410c;
}

.cal-item.scheduled {
  border-left-color: #f59e0b;
  background: #fef5e7;
  color: #b45309;
}

.cal-item.archived {
  border-left-color: #8b5cf6;
  background: #f3f0ff;
  color: #6d28d9;
}

.cal-more {
  border: 0;
  background: transparent;
  padding: 0 2px;
  text-align: left;
  font-size: 11px;
  font-family: inherit;
  color: var(--kp-primary);
  cursor: pointer;
}

.day-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  max-height: 360px;
  overflow: auto;
}

.day-row {
  display: flex;
  align-items: center;
  gap: 8px;
  border: 0;
  background: transparent;
  border-radius: 7px;
  padding: 7px 4px;
  font: inherit;
  text-align: left;
  cursor: pointer;
}

.day-row:hover {
  background: var(--kp-page);
}

.day-row-title {
  flex: 1;
  color: var(--kp-ink);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.day-row-author {
  font-size: 12px;
  color: var(--kp-muted);
}

@media (max-width: 720px) {
  .list-head {
    align-items: flex-start;
  }

  .view-switch {
    align-self: flex-end;
  }

  .calendar-card {
    padding: 12px;
  }

  .cal-head {
    flex-direction: column;
  }

  .batch-bar {
    flex-direction: column;
    align-items: stretch;
    gap: 8px;
  }

  .batch-actions {
    flex-wrap: nowrap;
    overflow-x: auto;
    padding-bottom: 4px;
    -webkit-overflow-scrolling: touch;
  }

  .batch-actions .el-button {
    flex: 0 0 auto;
  }
}</style>
