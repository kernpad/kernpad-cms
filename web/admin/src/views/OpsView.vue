<template>
  <div>
    <PageHeader :title="t('page.ops.title')" :description="t('page.ops.subtitle')">
      <el-button :loading="healthLoading" @click="loadHealth">
        <el-icon><Refresh /></el-icon>
        {{ t('ops.refreshHealth') }}
      </el-button>
      <el-button @click="exportWXR">
        <el-icon><Download /></el-icon>
        导出 WXR
      </el-button>
      <el-button type="primary" :loading="creatingBackup" @click="createBackup">
        <el-icon><FolderAdd /></el-icon>
        {{ t('ops.createBackup') }}
      </el-button>
    </PageHeader>

    <div class="ops-tabs">
      <button
        v-for="tab in TABS"
        :key="tab.key"
        type="button"
        class="ops-tab"
        :class="{ active: activeTab === tab.key }"
        @click="selectTab(tab.key)"
      >
        <el-icon><component :is="tab.icon" /></el-icon>
        {{ tab.label }}
      </button>
    </div>

    <template v-if="activeTab === 'overview'">
      <div v-if="health" class="health-banner kp-card">
        <div class="health-ring" :class="{ warn: health.status !== 'ok' }">
          <el-icon><CircleCheckFilled /></el-icon>
        </div>
        <div class="health-main">
          <h3>{{ health.status === 'ok' ? t('ops.healthy') : t('ops.unhealthy') }}</h3>
          <p>
            数据库 {{ health.db || 'SQLite' }} · Schema v{{ health.schema_version || '—' }} ·
            {{ health.os || '—' }}/{{ health.arch || '—' }}
          </p>
        </div>
        <div class="health-meta">
          <span class="hm-label">{{ t('ops.uptime') }}</span>
          <strong>{{ formatUptime(health.uptime_seconds) }}</strong>
        </div>
      </div>

      <div v-if="health" class="ops-grid">
        <div class="ops-metric">
          <div class="label"><el-icon><Cpu /></el-icon>{{ t('ops.metric.go') }}</div>
          <div class="value version">{{ health.go_version || '—' }}</div>
          <div class="sub">{{ t('ops.metric.goSub') }}</div>
        </div>
        <div class="ops-metric">
          <div class="label"><el-icon><Odometer /></el-icon>{{ t('ops.metric.memory') }}</div>
          <div class="value">{{ health.memory_mb ? `${health.memory_mb} MB` : '—' }}</div>
          <div class="sub">{{ t('ops.metric.memorySub') }}</div>
        </div>
        <div class="ops-metric">
          <div class="label"><el-icon><Coin /></el-icon>{{ t('ops.metric.dbSize') }}</div>
          <div class="value">{{ formatBytes(health.db_size) }}</div>
          <div class="sub">{{ health.db || 'sqlite' }}</div>
        </div>
        <div class="ops-metric">
          <div class="label"><el-icon><Picture /></el-icon>{{ t('ops.metric.media') }}</div>
          <div class="value">{{ health.media_files ?? 0 }}</div>
          <div class="sub">{{ t('ops.metric.mediaSub', { size: formatBytes(health.media_size) }) }}</div>
        </div>
        <div class="ops-metric">
          <div class="label"><el-icon><Timer /></el-icon>{{ t('ops.metric.uptime') }}</div>
          <div class="value">{{ formatUptime(health.uptime_seconds) }}</div>
          <div class="sub">{{ t('ops.metric.uptimeSub') }}</div>
        </div>
        <div class="ops-metric">
          <div class="label"><el-icon><DataLine /></el-icon>{{ t('ops.metric.dbStatus') }}</div>
          <div class="value" :class="health.db === 'ok' || health.db ? 'ok' : ''">
            {{ health.db ? t('ops.db.connected') : t('ops.db.unknown') }}
          </div>
          <div class="sub">{{ t('ops.db.readWriteOk', { driver: health.db || 'sqlite' }) }}</div>
        </div>
      </div>

      <div v-else class="ops-skeleton kp-card">
        <el-skeleton :rows="4" animated />
      </div>

      <div class="overview-actions">
        <button type="button" class="ov-action kp-card" @click="selectTab('backups')">
          <el-icon><FolderOpened /></el-icon>
          <div><strong>{{ t('ops.card.backup.title') }}</strong><p>{{ t('ops.card.backup.desc') }}</p></div>
        </button>
        <button type="button" class="ov-action kp-card" @click="selectTab('audit')">
          <el-icon><DocumentChecked /></el-icon>
          <div><strong>{{ t('ops.card.audit.title') }}</strong><p>{{ t('ops.card.audit.desc') }}</p></div>
        </button>
        <button type="button" class="ov-action kp-card" @click="selectTab('logs')">
          <el-icon><Tickets /></el-icon>
          <div><strong>{{ t('ops.card.logs.title') }}</strong><p>{{ t('ops.card.logs.desc') }}</p></div>
        </button>
      </div>

      <div v-if="health && Array.isArray(health.dependencies) && health.dependencies.length" class="dep-section">
        <div class="ops-section-head">
          <div>
            <h2>环境依赖自检</h2>
            <p>内置能力开箱可用；外部服务未配置时会降级，不影响写作与发布。配置后重启保存即可生效。</p>
          </div>
        </div>
        <div class="dep-grid">
          <div
            v-for="dep in health.dependencies"
            :key="dep.key"
            class="dep-card"
            :class="dep.status === 'ok' ? 'is-ok' : dep.status === 'error' ? 'is-error' : 'is-optional'"
          >
            <div class="dep-top">
              <strong>{{ dep.name }}</strong>
              <span class="dep-badge">
                {{ dep.status === 'ok' ? (dep.configured ? '已配置' : '内置可用') : dep.status === 'error' ? '异常' : '可选未配置' }}
              </span>
            </div>
            <div class="dep-detail">{{ dep.detail }}</div>
            <div class="dep-impact">{{ dep.impact }}</div>
            <div class="dep-setup">{{ dep.setup }}</div>
          </div>
        </div>
      </div>
    </template>

    <template v-else-if="activeTab === 'backups'">
      <div class="kp-card pad">
        <div class="ops-section-head">
          <div>
            <h2>备份</h2>
            <p>默认生成整站备份包（数据库、媒体、主题、插件与加密密钥）；可在设置中关闭整站备份，仅保留数据库快照</p>
          </div>
          <div class="ops-head-actions">
            <el-button size="small" @click="openRemote">远端备份</el-button>
            <el-button type="primary" size="small" :loading="creatingBackup" @click="createBackup">
              创建备份
            </el-button>
          </div>
        </div>

        <el-table v-loading="backupsLoading" :data="backups" style="width: 100%">
          <el-table-column prop="file" label="备份文件" min-width="260">
            <template #default="{ row }">
              <span class="backup-file">
                <el-icon><Document /></el-icon>
                {{ row.file }}
                <el-tag v-if="row.site" size="small" type="success" effect="plain">整站</el-tag>
              </span>
            </template>
          </el-table-column>
          <el-table-column label="大小" width="120">
            <template #default="{ row }">{{ formatBytes(row.size) }}</template>
          </el-table-column>
          <el-table-column label="创建时间" width="180">
            <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="200" align="right">
            <template #default="{ row }">
              <div class="backup-actions">
                <el-button
                  size="small"
                  :loading="previewing === row.file"
                  @click="previewBackup(row)"
                >
                  演练
                </el-button>
                <el-button size="small" :loading="restoring === row.file" @click="restore(row)">
                  恢复
                </el-button>
              </div>
            </template>
          </el-table-column>
          <template #empty>
            <EmptyState compact title="还没有备份" description="创建第一份备份，防患于未然。" />
          </template>
        </el-table>
      </div>

      <div class="kp-card pad" style="margin-top: 14px">
        <div class="ops-section-head">
          <div>
            <h2>定时恢复点</h2>
            <p>自动/手动生成整站快照，支持快速恢复；恢复前会自动生成保护备份，可在右侧回滚。</p>
          </div>
          <div class="ops-head-actions">
            <el-button size="small" :loading="pointsLoading" @click="loadRestorePoints">刷新</el-button>
            <el-button size="small" :loading="pointsCleaning" @click="cleanupRestorePoints">清理过期</el-button>
            <el-button type="primary" size="small" :loading="pointCreating" @click="createRestorePoint">立即创建恢复点</el-button>
          </div>
        </div>
        <el-alert
          v-if="restoreStatus && restoreStatus.last && restoreStatus.last.status"
          :title="`最近恢复：${restoreStatus.last.source || '-'} · 状态 ${restoreStatus.last.status} · ${restoreStatus.last.message || ''}`"
          :type="restoreStatus.last.status === 'failed' ? 'error' : 'info'"
          :closable="false"
          show-icon
          style="margin-bottom: 10px"
        >
          <template v-if="restoreStatus.last.protect">
            <el-button size="small" type="warning" :loading="rollingBack" @click="rollbackRestore">
              回滚到恢复前（{{ restoreStatus.last.protect }}）
            </el-button>
          </template>
        </el-alert>
        <el-table v-loading="pointsLoading" :data="restorePoints" size="small" style="width: 100%">
          <el-table-column prop="file" label="恢复点文件" min-width="260" />
          <el-table-column label="大小" width="110">
            <template #default="{ row }">{{ formatBytes(row.size) }}</template>
          </el-table-column>
          <el-table-column label="创建时间" width="180">
            <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="170" align="right">
            <template #default="{ row }">
              <el-button size="small" :loading="restoring === 'rp:' + row.file" @click="restoreRestorePoint(row)">恢复</el-button>
              <el-button size="small" type="danger" @click="deleteRestorePoint(row)">删除</el-button>
            </template>
          </el-table-column>
          <template #empty>
            <EmptyState compact title="还没有恢复点" description="点击「立即创建恢复点」生成一份整站快照。" />
          </template>
        </el-table>
      </div>

      <div class="kp-card pad" style="margin-top: 14px">
        <div class="ops-section-head">
          <div>
            <h2>PITR 时间点快照</h2>
            <p>按固定间隔生成整站时间点快照；SQLite 额外每秒保存最近几分钟的数据库秒级快照。恢复在事务内热切换，无需重启服务。</p>
          </div>
          <div class="ops-head-actions">
            <el-button size="small" :loading="pitrLoading" @click="loadPITR">刷新</el-button>
            <el-button type="primary" size="small" :loading="pitrRunning" @click="runPITR">立即快照</el-button>
            <el-button size="small" @click="pitrTargetDialog = true">按时间恢复</el-button>
          </div>
        </div>
        <el-table v-loading="pitrLoading" :data="pitrItems" size="small" style="width: 100%">
          <el-table-column prop="file" label="快照文件" min-width="260" />
          <el-table-column label="大小" width="120">
            <template #default="{ row }">{{ formatBytes(row.size) }}</template>
          </el-table-column>
          <el-table-column label="创建时间" width="180">
            <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="130" align="right">
            <template #default="{ row }">
              <el-button size="small" :loading="restoring === 'pitr:' + row.file" @click="restorePITR(row)">恢复</el-button>
            </template>
          </el-table-column>
          <template #empty>
            <EmptyState compact title="还没有时间点快照" description="点击「立即快照」生成第一份 PITR 快照。" />
          </template>
        </el-table>
      </div>

            <div class="kp-card pad" style="margin-top: 14px">
        <div class="ops-section-head">
          <div>
            <h2>灾备编排（DR）</h2>
            <p>先创建并校验整站备份，再检查异地复制与灾备目标健康；RPO 超窗或失败会告警。</p>
          </div>
          <div class="ops-head-actions">
            <el-button size="small" :loading="drLoading" @click="loadDR">刷新</el-button>
            <el-button type="primary" size="small" :loading="drRunning" @click="runDR">立即编排</el-button>
          </div>
        </div>
        <div v-if="drStatus" class="dr-meta">
          <span>启用：{{ drStatus.enabled ? '是' : '否' }}</span>
          <span>上次状态：{{ drStatus.last_status || '—' }}</span>
          <span>上次时间：{{ drStatus.last_run || '—' }}</span>
          <span>RPO：{{ drStatus.rpo_ok ? '正常' : '超窗' }}</span>
          <span>灾备目标：{{ drStatus.target_name || '—' }}</span>
        </div>
        <p class="dr-msg">{{ (drStatus && drStatus.last_message) || '尚未执行灾备编排' }}</p>
        <el-table :data="(drStatus && drStatus.history) || []" size="small" style="width: 100%">
          <el-table-column prop="started_at" label="时间" width="180" />
          <el-table-column prop="status" label="状态" width="80" />
          <el-table-column prop="message" label="结果" min-width="260" show-overflow-tooltip />
          <template #empty><EmptyState compact title="还没有灾备编排记录" description="点击「立即编排」执行一次。" /></template>
        </el-table>
      </div>

<div class="kp-card pad" style="margin-top: 14px">
        <div class="ops-section-head">
          <div>
            <h2>整站增量备份</h2>
            <p>内容寻址去重，只保存新变化的文件；快照清单在 backups/site-incremental，可随时还原为整站包。</p>
          </div>
          <div class="ops-head-actions">
            <el-button size="small" :loading="incLoading" @click="loadInc">刷新</el-button>
            <el-button type="primary" size="small" :loading="incSnapRunning" @click="runInc">创建增量快照</el-button>
          </div>
        </div>
        <el-table v-loading="incLoading" :data="incItems" size="small" style="width: 100%">
          <el-table-column prop="id" label="快照 ID" min-width="210" />
          <el-table-column label="文件数" width="100">
            <template #default="{ row }">{{ (row.files || []).length }}</template>
          </el-table-column>
          <el-table-column label="总大小" width="120">
            <template #default="{ row }">{{ formatBytes(row.total_bytes) }}</template>
          </el-table-column>
          <el-table-column label="新增对象" width="100">
            <template #default="{ row }">{{ row.new_objects ?? 0 }}</template>
          </el-table-column>
          <el-table-column label="创建时间" width="180">
            <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="130" align="right">
            <template #default="{ row }">
              <el-button size="small" :loading="incRestoring === row.id" @click="restoreInc(row)">恢复</el-button>
            </template>
          </el-table-column>
          <template #empty>
            <EmptyState compact title="还没有整站增量快照" description="在「设置 → 备份」中开启自动增量，或点击上方按钮手动创建。" />
          </template>
        </el-table>
      </div>

      <div class="kp-card pad" style="margin-top: 14px">
        <div class="ops-section-head">
          <div>
            <h2>恢复演练记录</h2>
            <p>记录每次定时/手动恢复演练的结果与耗时，失败时会按设置发送 IM 告警。</p>
          </div>
          <div class="ops-head-actions">
            <el-button size="small" :loading="drillLoading" @click="loadDrill">刷新</el-button>
            <el-button size="small" :loading="drillRunning" @click="runDrill">立即演练</el-button>
          </div>
        </div>
        <el-table v-loading="drillLoading" :data="drillRuns" size="small" style="width: 100%">
          <el-table-column prop="created_at" label="时间" width="180">
            <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
          </el-table-column>
          <el-table-column prop="trigger_source" label="触发" width="100" />
          <el-table-column prop="backup" label="备份文件" min-width="220" />
          <el-table-column label="状态" width="120">
            <template #default="{ row }">
              <el-tag size="small" :type="row.status === 'ok' ? 'success' : 'danger'">{{ row.status }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="耗时" width="100">
            <template #default="{ row }">{{ row.duration_ms ?? 0 }} ms</template>
          </el-table-column>
          <el-table-column prop="summary" label="说明" min-width="240" show-overflow-tooltip />
          <template #empty>
            <EmptyState compact title="还没有演练记录" description="设置演练间隔后自动记录，或点击「立即演练」。" />
          </template>
        </el-table>
      </div>

    <el-dialog v-model="pitrTargetDialog" title="按目标时间恢复（PITR）" width="min(520px, calc(100vw - 32px))">
      <p>选择一个目标时间，系统会恢复不晚于该时间的最新快照：优先使用最近几分钟的 SQLite 秒级数据库快照（秒级粒度，仅数据库），否则回退整站 PITR 快照。</p>
      <el-input v-model="pitrTarget" placeholder="YYYY-MM-DD HH:MM:SS" />
      <template #footer>
        <el-button @click="pitrTargetDialog = false">取消</el-button>
        <el-button type="primary" :loading="pitrRestoreBusy" @click="submitPITRTargetRestore">确认按时间恢复</el-button>
      </template>
    </el-dialog>

<el-dialog
        v-model="remoteOpen"
        title="对象存储中的备份"
        width="min(760px, calc(100vw - 32px))"
        destroy-on-close
      >
        <el-alert v-if="remoteError" :title="remoteError" type="warning" :closable="false" show-icon style="margin-bottom: 10px" />
        <div class="remote-head">
          <span class="muted">前缀 <code>{{ remotePrefix || 'backups/kernpad' }}</code></span>
          <el-button size="small" :loading="remoteLoading" @click="loadRemote">刷新</el-button>
          <el-button size="small" type="primary" :loading="incRunning" @click="runIncremental">增量备份</el-button>
        </div>
        <el-table v-loading="remoteLoading" :data="remoteItems" size="small" style="width: 100%">
          <el-table-column prop="name" label="文件" min-width="240" />
          <el-table-column label="大小" width="96">
            <template #default="{ row }">{{ formatBytes(row.size) }}</template>
          </el-table-column>
          <el-table-column label="修改时间" width="170">
            <template #default="{ row }">{{ formatDate(row.last_modified) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="170" align="right">
            <template #default="{ row }">
              <el-button size="small" :loading="remoteDrilling === row.key" @click="drillRemote(row)">演练</el-button>
              <el-button size="small" type="primary" :loading="remoteFetching === row.key" @click="fetchRemote(row)">载入</el-button>
                <el-button size="small" type="danger" :loading="remoteRestoring === row.key" @click="restoreRemote(row)">恢复</el-button>
            </template>
          </el-table-column>
          <template #empty>
            <EmptyState compact title="远端还没有备份" description="开启「上传到对象存储」并创建备份后会出现在这里。" />
          </template>
        </el-table>
        <p class="remote-hint">「载入」只下载到本地备份目录，随后在下方列表点「恢复」才会真正替换数据库。</p>
      </el-dialog>

      <el-dialog
        v-model="previewOpen"
        title="备份恢复演练"
        width="min(580px, calc(100vw - 32px))"
        class="preview-dialog"
        destroy-on-close
      >
        <div v-loading="previewLoading" class="preview-body">
          <el-alert
            v-if="previewError"
            type="error"
            :title="previewError"
            :closable="false"
            show-icon
          />
          <template v-else-if="previewReport">
            <p class="preview-note">
              演练只读取备份内容并比对当前数据库，不会恢复或修改任何数据。
            </p>
            <div class="preview-file">
              <el-icon><Document /></el-icon>
              <span>{{ previewFile }}</span>
            </div>
            <div class="preview-meta">
              <div class="pm-item">
                <span class="pm-label">数据库驱动</span>
                <strong>{{ previewReport.driver || '—' }}</strong>
              </div>
              <div class="pm-item">
                <span class="pm-label">Schema 版本</span>
                <strong>{{ previewReport.schema ?? '—' }}</strong>
              </div>
              <div class="pm-item">
                <span class="pm-label">创建时间</span>
                <strong>{{ formatDate(previewReport.created_at) }}</strong>
              </div>
              <div class="pm-item">
                <span class="pm-label">总行数</span>
                <strong>{{ previewReport.total_rows ?? '—' }}</strong>
              </div>
              <div class="pm-item">
                <span class="pm-label">与当前数据库兼容</span>
                <el-tag
                  :type="previewReport.compatible ? 'success' : 'danger'"
                  size="small"
                  effect="light"
                >
                  {{ previewReport.compatible ? '是' : '否' }}
                </el-tag>
              </div>
            </div>

            <p v-if="previewReport.will_convert" class="preview-note convert-note">
              备份来自 {{ previewReport.driver || '其他' }} 数据库，恢复时会自动转换为当前数据库。
            </p>
            <div v-if="!previewReport.compatible" class="preview-incompatible">
              <p class="pi-warn">
                <el-icon><WarningFilled /></el-icon>
                该备份与当前数据库不兼容，不能直接恢复
              </p>
              <p v-if="previewReport.reason" class="pi-reason">原因：{{ previewReport.reason }}</p>
            </div>

            <div class="preview-tables">
              <div class="pt-head">
                <span>数据表</span>
                <span class="pt-count">{{ (previewReport.tables || []).length }} 张</span>
              </div>
              <el-table
                :data="previewReport.tables || []"
                size="small"
                max-height="260"
                style="width: 100%"
              >
                <el-table-column prop="name" label="表名" min-width="200">
                  <template #default="{ row }">
                    <span class="mono">{{ row.name }}</span>
                  </template>
                </el-table-column>
                <el-table-column prop="rows" label="行数" width="100" align="right" />
                <template #empty>
                  <span class="preview-empty">备份中没有可展示的表信息</span>
                </template>
              </el-table>
            </div>
          </template>
          <div v-else class="preview-placeholder">正在读取备份报告…</div>
        </div>
        <template #footer>
          <el-button @click="previewOpen = false">{{ t('common.close') }}</el-button>
        </template>
      </el-dialog>
    </template>

    <template v-else-if="activeTab === 'jobs'">
      <div class="kp-card pad">
        <div class="ops-section-head">
          <div>
            <h2>计划任务</h2>
            <p>发布、备份等后台任务会按计划执行；失败的任务可以重试，正在执行的任务请勿重复触发。</p>
          </div>
          <div class="jobs-head-actions">
            <el-button size="small" :loading="jobsLoading" @click="loadJobs">{{ t('common.refresh') }}</el-button>
            <el-button size="small" type="primary" @click="openJobDialog">
              <el-icon><Plus /></el-icon>
              新建任务
            </el-button>
          </div>
        </div>

        <el-table v-loading="jobsLoading" :data="jobs" style="width: 100%">
          <el-table-column prop="id" label="ID" width="92">
            <template #default="{ row }"><span class="mono job-id" :title="row.id">#{{ row.id }}</span></template>
          </el-table-column>
          <el-table-column label="类型" min-width="118">
            <template #default="{ row }">
              <span class="job-kind mono">{{ jobKind(row) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="状态" width="86">
            <template #default="{ row }">
              <span class="job-status" :class="jobClass(row.status)">{{ jobLabel(row.status) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="尝试" width="62">
            <template #default="{ row }">{{ row.attempts ?? 0 }}</template>
          </el-table-column>
          <el-table-column label="计划时间" width="152">
            <template #default="{ row }">
              <span v-if="jobRunAt(row)">{{ formatDate(jobRunAt(row)) }}</span>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="创建时间" width="152">
            <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="最近错误" min-width="86">
            <template #default="{ row }">
              <span v-if="jobError(row)" class="job-error" :title="jobError(row)">{{ jobError(row) }}</span>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="164" align="right">
            <template #default="{ row }">
              <div class="job-actions">
                <el-button
                  link
                  type="primary"
                  size="small"
                  :disabled="isJobRunning(row)"
                  :loading="runningJob === row.id"
                  @click="runJob(row)"
                >
                  立即执行
                </el-button>
                <el-button
                  v-if="row.status === 'failed'"
                  link
                  type="primary"
                  size="small"
                  :loading="retrying === row.id"
                  @click="retryJob(row)"
                >{{ t('common.retry') }}</el-button>
                <el-button
                  link
                  type="danger"
                  size="small"
                  :disabled="isJobRunning(row)"
                  :loading="deletingJob === row.id"
                  @click="removeJob(row)"
                >{{ t('common.delete') }}</el-button>
              </div>
            </template>
          </el-table-column>
          <template #empty>
            <EmptyState compact title="暂无计划任务" description="发布、备份等后台任务执行后会出现在这里。" />
          </template>
        </el-table>
      </div>

      <el-dialog
        v-model="jobDialogOpen"
        title="新建计划任务"
        width="480px"
        class="job-dialog"
        :close-on-click-modal="false"
      >
        <el-form label-position="top" @submit.prevent>
          <el-form-item label="任务类型" required>
            <el-select
              v-model="jobForm.kind"
              placeholder="选择要执行的任务"
              popper-class="job-kind-popper"
              class="job-kind-select"
            >
              <el-option
                v-for="item in JOB_KINDS"
                :key="item.value"
                :value="item.value"
                :label="item.label"
              >
                <div class="job-opt">
                  <span class="job-opt-label">{{ item.label }}</span>
                  <span class="job-opt-desc">{{ item.desc }}</span>
                </div>
              </el-option>
            </el-select>
          </el-form-item>

          <el-form-item v-if="jobForm.kind === 'content.publish'" label="内容 ID" required>
            <el-input v-model="jobForm.contentId" placeholder="要发布的内容 ID，例如 42" clearable />
            <div class="job-form-hint">发布任务必须指定一条内容，可手填内容 ID。</div>
          </el-form-item>

          <el-form-item label="执行时间">
            <div class="job-time-row">
              <el-date-picker
                v-model="jobForm.runAt"
                type="datetime"
                placeholder="默认立即执行"
                class="job-time-picker"
              />
              <el-button @click="jobForm.runAt = new Date()">现在</el-button>
            </div>
            <div class="job-form-hint">不选则立即执行；选择将来时间后由后台调度到点执行。</div>
          </el-form-item>
        </el-form>
        <template #footer>
          <el-button @click="jobDialogOpen = false">{{ t('common.cancel') }}</el-button>
          <el-button type="primary" :loading="creatingJob" @click="createJob">创建任务</el-button>
        </template>
      </el-dialog>
    </template>

    <template v-else-if="activeTab === 'cache'">
      <div class="kp-card pad">
        <div class="ops-section-head">
          <div>
            <h2>页面缓存</h2>
            <p>整页 HTML 缓存、预热与压缩。内容、设置、评论变化时会自动清空缓存并递增缓存代际。</p>
          </div>
          <div class="jobs-head-actions">
            <el-button size="small" :loading="cacheLoading" @click="loadCacheStats">{{ t('common.refresh') }}</el-button>
            <el-button size="small" type="primary" :loading="cachePrewarming" @click="prewarmCache">预热全站缓存</el-button>
          </div>
        </div>
        <div v-if="cacheStats && cacheStats.enabled === false" class="muted">页面缓存未启用（缓存时间设为 0 或关闭缓存）。</div>
        <div v-else-if="cacheStats" class="ops-grid">
          <div class="ops-metric">
            <div class="label">缓存条目</div>
            <div class="value">{{ cacheStats.items ?? 0 }}</div>
            <div class="sub">占用 {{ formatBytes(cacheStats.bytes || 0) }}</div>
          </div>
          <div class="ops-metric">
            <div class="label">命中 / 未命中</div>
            <div class="value">{{ cacheStats.hits ?? 0 }} / {{ cacheStats.misses ?? 0 }}</div>
            <div class="sub">TTL {{ cacheStats.ttl_seconds ?? 0 }} 秒</div>
          </div>
          <div class="ops-metric">
            <div class="label">Gzip 压缩</div>
            <div class="value">{{ cacheStats.gzip ? '已启用' : '未启用' }}</div>
            <div class="sub">预热状态：{{ cacheStats.prewarm?.running ? '进行中' : '空闲' }}</div>
          </div>
        </div>
        <el-skeleton v-else :rows="2" animated />
      </div>
      <div class="kp-card pad" style="margin-top: 14px">
        <div class="ops-section-head">
          <div>
            <h2>Redis 状态</h2>
            <p>可选：页面缓存与会话缓存使用 Redis 后端，需先在设置 → 性能/安全中填写地址并选择后端。</p>
          </div>
          <div class="ops-head-actions">
            <el-button size="small" :loading="redisTesting" @click="loadRedisStatus">刷新</el-button>
            <el-button size="small" type="primary" :loading="redisTesting" @click="testRedis">测试连接</el-button>
          </div>
        </div>
        <div v-if="redisInfo" class="ops-grid">
          <div class="ops-metric"><div class="label">缓存后端</div><div class="value">{{ redisInfo.cache_backend || '—' }}</div></div>
          <div class="ops-metric"><div class="label">会话后端</div><div class="value">{{ redisInfo.session_backend || 'db' }}</div></div>
          <div class="ops-metric"><div class="label">连接状态</div><div class="value">{{ redisInfo.connected ? '已连接' : '未连接' }}</div><div class="sub">{{ redisInfo.addr || redisInfo.error || '' }}</div></div>
        </div>
        <el-skeleton v-else :rows="1" animated />
      </div>
      <div class="kp-card pad" style="margin-top: 14px">
        <div class="ops-section-head">
          <div>
            <h2>外部 KMS 主密钥</h2>
            <p>启用后设置主密钥由外部 KMS 加密托管；轮换密钥时会自动更新包裹密文。需先在设置 → 安全中填写 KMS 地址、Token 与 Key ID。</p>
          </div>
          <div class="ops-head-actions">
            <el-button size="small" :loading="kmsLoading" @click="loadKMS">刷新</el-button>
            <el-button size="small" type="primary" :loading="kmsBusy" @click="enableKMS">启用/重新包裹</el-button>
            <el-button size="small" :loading="kmsBusy" @click="disableKMS">停用</el-button>
          </div>
        </div>
        <div v-if="kmsInfo" class="ops-grid">
          <div class="ops-metric"><div class="label">状态</div><div class="value">{{ kmsInfo.enabled ? '已启用' : '未启用' }}</div><div class="sub">来源：{{ kmsInfo.source || 'file' }}</div></div>
          <div class="ops-metric"><div class="label">主密钥版本</div><div class="value">v{{ kmsInfo.version ?? 1 }}</div></div>
          <div class="ops-metric"><div class="label">KMS Key</div><div class="value">{{ kmsInfo.key_id || '—' }}</div><div class="sub">{{ kmsInfo.url || '' }}</div></div>
        </div>
        <el-skeleton v-else :rows="1" animated />
      </div>
    </template>

    <template v-else-if="activeTab === 'mailq'">
      <div class="kp-card pad">
        <div class="ops-section-head">
          <div>
            <h2>邮件队列</h2>
            <p>异步邮件与失败重试。退信回调地址：<code>/api/v1/mail/bounce/{令牌}?email=邮箱</code>（令牌在设置 → 邮件中配置）。</p>
          </div>
          <div class="jobs-head-actions">
            <el-button size="small" :loading="mailQueueLoading" @click="loadMailQueue">{{ t('common.refresh') }}</el-button>
          </div>
        </div>
        <el-table v-loading="mailQueueLoading" :data="mailQueue" style="width: 100%">
          <el-table-column prop="to" label="收件人" min-width="160" show-overflow-tooltip />
          <el-table-column prop="subject" label="主题" min-width="200" show-overflow-tooltip />
          <el-table-column label="状态" width="96">
            <template #default="{ row }">
              <el-tag size="small" :type="row.status === 'sent' ? 'success' : row.status === 'failed' ? 'danger' : 'info'">{{ row.status }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="attempts" label="尝试" width="64" />
          <el-table-column label="最近错误" min-width="160">
            <template #default="{ row }">
              <span v-if="row.last_error" class="job-error" :title="row.last_error">{{ row.last_error }}</span>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="130" align="right">
            <template #default="{ row }">
              <el-button link type="primary" size="small" @click="retryMailQueue(row)">重试</el-button>
              <el-button link type="danger" size="small" @click="deleteMailQueue(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </template>

    <template v-else-if="activeTab === 'reliability'">
      <div class="kp-card pad">
        <div class="ops-section-head">
          <div>
            <h2>可观测性与可靠性</h2>
            <p>服务状态、活跃告警、失败补偿任务与恢复自愈；告警状态变化会自动推送到已配置的 IM 通道。</p>
          </div>
          <div class="jobs-head-actions">
            <el-button size="small" :loading="obsLoading" @click="loadReliability">刷新</el-button>
            <el-button size="small" plain @click="testAlert">测试告警</el-button>
            <el-button size="small" plain @click="selfHeal">清理临时文件</el-button>
          </div>
        </div>

        <div v-if="obs" class="rel-summary">
          <div class="rel-metric">
            <span class="rel-label">数据库</span>
            <strong :class="dbOk ? 'rel-ok' : 'rel-bad'">{{ dbOk ? '正常' : '异常' }}</strong>
          </div>
          <div class="rel-metric">
            <span class="rel-label">运行时长</span>
            <strong>{{ formatUptime(obs.uptime_seconds || 0) }}</strong>
          </div>
          <div class="rel-metric">
            <span class="rel-label">最近备份</span>
            <strong>{{ obs.has_backup ? (obs.last_backup_age_seconds ? Math.round(obs.last_backup_age_seconds / 60) + ' 分钟前' : '刚刚') : '无' }}</strong>
          </div>
          <div class="rel-metric">
            <span class="rel-label">失败任务</span>
            <strong>{{ (obs.job_counts && obs.job_counts.failed) || 0 }}</strong>
          </div>
          <div class="rel-metric">
            <span class="rel-label">补偿待重试</span>
            <strong>{{ (obs.compensation_counts && obs.compensation_counts.pending) || 0 }}</strong>
          </div>
          <div class="rel-metric">
            <span class="rel-label">活跃告警</span>
            <strong :class="(obs.alerts || []).length ? 'rel-bad' : 'rel-ok'">{{ (obs.alerts || []).length }}</strong>
          </div>
        </div>

        <div v-if="obs && (obs.alerts || []).length" class="rel-alerts">
          <div v-for="a in obs.alerts" :key="a.key" class="rel-alert" :class="a.severity">
            <strong>{{ a.severity === 'critical' ? '严重' : '警告' }}</strong>
            <span>{{ a.message }}</span>
            <small>持续自 {{ a.since || '刚刚' }}</small>
          </div>
        </div>
        <div v-else-if="obs" class="rel-empty-ok">当前没有活跃告警。</div>

        <h3 class="rel-sub">性能指标与慢查询</h3>
        <div v-if="obs && obs.metrics" class="obs-grid">
          <div class="obs-metric"><span>P50 延迟</span><strong>{{ obs.metrics.p50_ms || 0 }} ms</strong></div>
          <div class="obs-metric"><span>P95 延迟</span><strong>{{ obs.metrics.p95_ms || 0 }} ms</strong></div>
          <div class="obs-metric"><span>P99 延迟</span><strong>{{ obs.metrics.p99_ms || 0 }} ms</strong></div>
          <div class="obs-metric"><span>最大延迟</span><strong>{{ obs.metrics.max_ms || 0 }} ms</strong></div>
          <div class="obs-metric"><span>慢请求</span><strong>{{ obs.metrics.slow_requests_total || 0 }}</strong></div>
          <div class="obs-metric"><span>慢查询</span><strong>{{ obs.metrics.slow_queries_total || 0 }}</strong><small>/ {{ obs.metrics.db_queries_total || 0 }} 次查询</small></div>
        </div>
        <p v-if="obs && obs.metrics" class="obs-note">
          阈值：请求 ≥ {{ obs.metrics.slow_request_threshold_ms }} ms、查询 ≥ {{ obs.metrics.slow_query_threshold_ms }} ms；
          延迟统计窗口 {{ obs.metrics.latency_samples || 0 }} 个请求。可用 KERNPAD_SLOW_REQUEST_MS / KERNPAD_SLOW_QUERY_MS 调整。
        </p>
        <div v-if="obs" class="obs-cols">
          <div class="obs-card">
            <h4>最近慢请求</h4>
            <div v-if="(obs.metrics?.slow_requests || []).length" class="obs-list">
              <div v-for="(s, i) in obs.metrics.slow_requests.slice(-8).reverse()" :key="'sr' + i" class="obs-row">
                <code>{{ s.method }} {{ s.path }}</code>
                <span>{{ s.status }} · {{ s.duration_ms }} ms</span>
              </div>
            </div>
            <p v-else class="obs-empty">暂无慢请求</p>
          </div>
          <div class="obs-card">
            <h4>最近慢查询</h4>
            <div v-if="(obs.metrics?.slow_queries || []).length" class="obs-list">
              <div v-for="(q, i) in obs.metrics.slow_queries.slice(-8).reverse()" :key="'sq' + i" class="obs-row">
                <code :title="q.query">{{ q.op }} · {{ q.driver }}</code>
                <span>{{ q.duration_ms }} ms</span>
              </div>
            </div>
            <p v-else class="obs-empty">暂无慢查询</p>
          </div>
          <div class="obs-card">
            <h4>告警通道健康</h4>
            <div v-if="(obs.alert_channels || []).length" class="obs-list">
              <div v-for="(c, i) in obs.alert_channels" :key="'ac' + i" class="obs-row">
                <code>{{ c.type }} · {{ c.endpoint }}</code>
                <span v-if="!c.checked" class="obs-muted">未测试</span>
                <span v-else :class="c.ok ? 'obs-ok' : 'obs-bad'">{{ c.ok ? '正常' : (c.error || '异常') }}</span>
              </div>
            </div>
            <p v-else class="obs-empty">未配置 IM 告警通道，告警仅写入日志与运维面板</p>
          </div>
        </div>

        <h3 class="rel-sub">队列积压趋势</h3>
        <div v-if="obs && (obs.backlog_history || []).length" class="obs-trend-wrap">
          <el-table :data="obs.backlog_history.slice(-12).reverse()" size="small" style="width: 100%">
            <el-table-column prop="at" label="采样时间" min-width="180" />
            <el-table-column prop="jobs_pending" label="待处理任务" width="100" />
            <el-table-column prop="jobs_failed" label="失败任务" width="90" />
            <el-table-column prop="compensation_pending" label="补偿待重试" width="105" />
            <el-table-column prop="alerts_active" label="活跃告警" width="90" />
            <el-table-column prop="p95_ms" label="P95" width="90">
              <template #default="{ row }">{{ row.p95_ms }} ms</template>
            </el-table-column>
          </el-table>
        </div>
        <p v-else-if="obs" class="obs-empty">趋势采样从首次刷新开始，每 30 秒记录一次，最多保留 24 小时。</p>

        <h3 class="rel-sub">补偿队列</h3>
        <el-table :data="compItems" style="width: 100%" size="small">
          <el-table-column prop="kind" label="类型" min-width="140" />
          <el-table-column prop="status" label="状态" width="90" />
          <el-table-column prop="attempts" label="尝试" width="70" />
          <el-table-column prop="last_error" label="最近错误" min-width="220" show-overflow-tooltip />
          <el-table-column label="操作" width="150">
            <template #default="{ row }">
              <el-button size="small" link type="primary" @click="retryComp(row)">重试</el-button>
              <el-button size="small" link type="danger" @click="deleteComp(row)">删除</el-button>
            </template>
          </el-table-column>
        </el-table>

        <h3 class="rel-sub">恢复自愈</h3>
        <div v-if="reliability" class="rel-recovery">
          <p>恢复前保护目录：{{ (reliability.before_restore_dirs || []).length ? reliability.before_restore_dirs.join('、') : '无' }}；残留临时备份文件：{{ reliability.stale_part_files || 0 }} 个</p>
          <p>最近恢复记录：{{ (reliability.restore && reliability.restore.record && reliability.restore.record.status) || '无' }}
            <span v-if="reliability.restore && reliability.restore.pending_marker">（存在待重启恢复任务）</span>
          </p>
          <p v-if="obs && obs.update_recovery">
            升级中断自动判定：{{ obs.update_recovery.status }} · {{ obs.update_recovery.message }}（{{ obs.update_recovery.completed_at }}）
          </p>
        </div>
      </div>
    </template>

    <template v-else-if="activeTab === 'audit'">
      <div v-if="!can('audit:read')" class="kp-card pad">
        <ForbiddenPanel perm="audit:read" />
      </div>
      <div v-else class="kp-card pad">
        <div class="ops-section-head">
          <div>
            <h2>审计日志</h2>
            <p>记录关键操作，用于回溯内容与设置的变更。</p>
          </div>
          <el-button size="small" :loading="auditLoading" @click="loadAudit(auditPage)">{{ t('common.refresh') }}</el-button>
          <el-button size="small" plain @click="verifyAudit">校验链</el-button>
          <el-button size="small" plain @click="writeAnchor">生成锚定</el-button>
          <el-button size="small" plain @click="openCompliance">合规报告</el-button>
        </div>

        <div class="audit-toolbar">
          <el-input
            v-model="auditQ"
            placeholder="搜索操作者、动作或对象"
            clearable
            class="audit-search"
            @keyup.enter="loadAudit(1)"
            @clear="loadAudit(1)"
          >
            <template #prefix><el-icon><Search /></el-icon></template>
          </el-input>
          <el-select v-model="auditAction" placeholder="全部动作" clearable class="audit-action" @change="loadAudit(1)">
            <el-option label="登录" value="user.login" />
            <el-option label="内容创建" value="content.create" />
            <el-option label="内容更新" value="content.update" />
            <el-option label="内容发布" value="content.publish" />
            <el-option label="内容删除" value="content.delete" />
            <el-option label="设置更新" value="settings.update" />
            <el-option label="插件安装" value="plugin.install" />
            <el-option label="创建备份" value="backup.run" />
            <el-option label="用户管理" value="user.manage" />
          </el-select>
          <el-button @click="loadAudit(1)">筛选</el-button>
        </div>

        <el-table v-loading="auditLoading" :data="auditItems" style="width: 100%">
          <el-table-column label="时间" width="165">
            <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
          </el-table-column>
          <el-table-column label="操作者" min-width="130">
            <template #default="{ row }">{{ actorName(row) }}</template>
          </el-table-column>
          <el-table-column label="动作" min-width="140">
            <template #default="{ row }">
              <span class="audit-action-tag">{{ humanAction(row.action) }}</span>
            </template>
          </el-table-column>
          <el-table-column label="对象" min-width="180">
            <template #default="{ row }">
              <span v-if="row.object_type || row.object_id" class="mono">
                {{ row.object_type || 'object' }}{{ row.object_id ? ` #${row.object_id}` : '' }}
              </span>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="详情" min-width="200">
            <template #default="{ row }">
              <span v-if="row.detail" class="audit-detail" :title="detailText(row.detail)">
                {{ detailText(row.detail) }}
              </span>
              <span v-else class="muted">—</span>
            </template>
          </el-table-column>
          <el-table-column label="IP" width="140">
            <template #default="{ row }"><span class="mono">{{ row.ip || '—' }}</span></template>
          </el-table-column>
          <template #empty>
            <EmptyState compact title="没有符合条件的记录" description="换个关键词或动作筛选试试。" />
          </template>
        </el-table>

        <div class="pager">
          <span class="pager-total">共 {{ auditTotal }} 条</span>
          <el-pagination
            v-model:current-page="auditPage"
            :page-size="20"
            :total="auditTotal"
            layout="prev, pager, next"
            background
            small
            @current-change="loadAudit"
          />
        </div>
      </div>
    </template>

    <template v-else-if="activeTab === 'logs'">
      <div class="kp-card pad">
        <div class="ops-section-head">
          <div>
            <h2>运行日志</h2>
            <p>最近的应用输出，按行倒序或正序显示由服务端决定。</p>
          </div>
          <div class="logs-actions">
            <el-select v-model="logLines" style="width: 110px" @change="loadLogs">
              <el-option :value="100" label="100 行" />
              <el-option :value="200" label="200 行" />
              <el-option :value="500" label="500 行" />
              <el-option :value="1000" label="1000 行" />
            </el-select>
            <el-button size="small" :loading="logsLoading" @click="loadLogs">{{ t('common.refresh') }}</el-button>
          </div>
        </div>

        <div v-if="logsLoading" class="logs-loading"><el-skeleton :rows="8" animated /></div>
        <div v-else-if="logs.length" class="log-view">
          <div v-for="(line, index) in logs" :key="index" class="log-line">
            <span class="ln">{{ index + 1 }}</span>
            <span class="lt">{{ line }}</span>
          </div>
        </div>
        <EmptyState v-else compact title="日志是空的" description="站点运行后，应用日志会显示在这里。" />
      </div>
    </template>

    <template v-else-if="activeTab === 'db'">
      <div class="kp-card pad">
        <div class="ops-section-head">
          <div>
            <h2>数据库</h2>
            <p>SQLite 文件位置、表行数与维护操作。</p>
          </div>
          <div class="db-actions">
            <el-button size="small" :loading="dbLoading" @click="loadDb">{{ t('common.refresh') }}</el-button>
            <el-button size="small" :loading="optimizing" :disabled="!can('system:super')" @click="optimize">
              优化数据库
            </el-button>
          </div>
        </div>

        <div v-if="db" class="db-overview">
          <div class="db-path">
            <span>数据库文件</span>
            <code>{{ db.path || '—' }}</code>
          </div>
          <div class="db-tags">
            <span>大小 {{ formatBytes(db.size) }}</span>
            <span>Schema v{{ db.schema_version || '—' }}</span>
            <span>{{ (db.tables || []).length }} 张表</span>
          </div>
        </div>

        <div v-if="db && db.tables && db.tables.length" class="db-tables">
          <div v-for="table in db.tables" :key="table.name" class="db-table-row">
            <span class="table-name">{{ table.name }}</span>
            <span class="rows">{{ table.rows }} 行</span>
          </div>
        </div>
        <EmptyState v-else compact title="没有表信息" description="数据库可能尚未初始化，或当前账号无权限查看。" />
      </div>
    </template>
    <template v-else-if="activeTab === 'update'">
      <div v-loading="updateChecking" class="kp-card pad update-card">
        <div class="ops-section-head">
          <div>
            <h2>自动更新</h2>
            <p>检查新版本、下载更新包，确认后替换并重启。替换期间站点会短暂离线。</p>
          </div>
          <el-button size="small" :loading="updateChecking" @click="loadUpdate">检查更新</el-button>
          <el-button size="small" :loading="updateApplying" @click="rollbackUpdate">
            回滚上一版本
          </el-button>
        </div>

        <div v-if="update" class="update-info">
          <div class="update-versions">
            <span>当前 <strong>v{{ update.current || '—' }}</strong></span>
            <el-icon><ArrowRight /></el-icon>
            <span>最新 <strong>v{{ update.latest || '—' }}</strong></span>
            <span class="update-badge" :class="{ 'update-badge--ok': !update.available }">
              {{ update.available ? '有新版本' : '已是最新' }}
            </span>
          </div>
          <p v-if="update.notes" class="update-notes">{{ update.notes }}</p>
          <div v-if="update.available" class="update-actions">
            <el-button type="primary" :loading="updateStaging" @click="stageUpdate">
              <el-icon><Download /></el-icon>
              下载更新
            </el-button>
          </div>
        </div>
        <EmptyState
          v-else-if="!updateChecking"
          compact
          title="还没有检查更新"
          description="点击「检查更新」读取 update.manifest_url 指向的版本清单。"
        />

        <div v-if="staged" class="update-staged">
          <h3>更新包已就绪</h3>
          <dl class="update-meta">
            <div>
              <dt>文件</dt>
              <dd>{{ staged.file }}</dd>
            </div>
            <div>
              <dt>版本</dt>
              <dd>v{{ staged.version }}</dd>
            </div>
            <div>
              <dt>大小</dt>
              <dd>{{ formatBytes(staged.size) }}</dd>
            </div>
            <div>
              <dt>SHA-256</dt>
              <dd><code>{{ staged.sha256 }}</code></dd>
            </div>
          </dl>
          <el-button type="danger" @click="openApplyDialog">
            <el-icon><RefreshRight /></el-icon>
            立即替换并重启
          </el-button>
          <p class="update-warn">
            执行后进程会退出并由启动脚本替换二进制，站点会短暂离线；请确认已有可用备份。
          </p>
        </div>
      </div>
    </template>

    <el-dialog v-model="applyDialogOpen" title="确认替换并重启" width="480px" class="update-apply-dialog">
      <p class="apply-warn">
        此操作会停止当前进程、替换可执行文件并重启，站点将短暂离线。输入
        <strong>REPLACE</strong> 确认。
      </p>
      <el-input v-model="applyConfirm" placeholder="REPLACE" @keyup.enter="applyUpdate" />
      <template #footer>
        <el-button @click="applyDialogOpen = false">{{ t('common.cancel') }}</el-button>
        <el-button
          type="danger"
          :disabled="applyConfirm.trim() !== 'REPLACE'"
          :loading="updateApplying"
          @click="applyUpdate"
        >
          替换并重启
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import ForbiddenPanel from '../components/ForbiddenPanel.vue'
import api, { buildQuery } from '../api'
import { can } from '../session'
import { formatBytes, formatDate, formatUptime, humanAction } from '../utils'

const TABS = [
  { key: 'overview', label: '概览', icon: 'Monitor' },
  { key: 'backups', label: '备份', icon: 'FolderOpened' },
  { key: 'reliability', label: '可观测性', icon: 'DataLine' },
  { key: 'jobs', label: '计划任务', icon: 'List' },
  { key: 'cache', label: '页面缓存', icon: 'Lightning' },
  { key: 'mailq', label: '邮件队列', icon: 'Message' },
  { key: 'audit', label: '审计日志', icon: 'DocumentChecked' },
  { key: 'logs', label: '运行日志', icon: 'Tickets' },
  { key: 'db', label: '数据库', icon: 'Coin' },
  { key: 'update', label: '更新', icon: 'Download' }
]

const route = useRoute()
const router = useRouter()

const activeTab = ref('overview')
const loaded = reactive({})

const health = ref(null)
const healthLoading = ref(false)

const update = ref(null)
const updateChecking = ref(false)
const updateStaging = ref(false)
const updateApplying = ref(false)
const staged = ref(null)
const applyDialogOpen = ref(false)
const applyConfirm = ref('')

const backups = ref([])
const backupsLoading = ref(false)
const creatingBackup = ref(false)
const restoring = ref('')
const restorePoints = ref([])
const restoreStatus = ref(null)
const pointsLoading = ref(false)
const pointCreating = ref(false)
const pointsCleaning = ref(false)
const rollingBack = ref(false)
const pitrItems = ref([])
const pitrLoading = ref(false)
const pitrRunning = ref(false)
const pitrTargetDialog = ref(false)
const pitrTarget = ref('')
const pitrRestoreBusy = ref(false)
const drStatus = ref(null)
const drLoading = ref(false)
const drRunning = ref(false)
const incItems = ref([])
const incLoading = ref(false)
const incSnapRunning = ref(false)
const incRestoring = ref('')
const drillRuns = ref([])
const drillLoading = ref(false)
const drillRunning = ref(false)

const previewing = ref('')
const remoteOpen = ref(false)
const remoteItems = ref([])
const remotePrefix = ref('')
const remoteLoading = ref(false)
const remoteDrilling = ref('')
const remoteFetching = ref('')
const incRunning = ref(false)
const remoteRestoring = ref('')
const remoteError = ref('')
const previewOpen = ref(false)
const previewLoading = ref(false)
const previewFile = ref('')
const previewReport = ref(null)
const previewError = ref('')

const jobs = ref([])
const jobsLoading = ref(false)
const obs = ref(null)
const obsLoading = ref(false)
const compItems = ref([])
const reliability = ref(null)
const dbOk = computed(() => {
  if (!obs.value) return true
  const db = obs.value.db || {}
  return db.ok !== false
})
const retrying = ref('')
const runningJob = ref('')
const deletingJob = ref('')
const creatingJob = ref(false)
const jobDialogOpen = ref(false)

/** 后端允许创建的任务类型（kind 为契约值，label/desc 仅用于展示）。 */
const JOB_KINDS = [
  { value: 'backup.create', label: '创建备份', desc: '立即生成一份数据库备份' },
  { value: 'search.reindex', label: '重建搜索索引', desc: '重建全站搜索索引，内容变更后可用' },
  { value: 'content.publish', label: '发布内容', desc: '按内容 ID 发布一条内容（需填 ID）' },
  { value: 'plugin.autoupdate', label: '插件自动更新', desc: '立即执行一次已启用插件的自动更新' }
]

const jobForm = reactive({
  kind: 'backup.create',
  contentId: '',
  runAt: new Date()
})

const auditItems = ref([])
const auditTotal = ref(0)
const auditPage = ref(1)
const auditQ = ref('')
const auditAction = ref('')
const auditLoading = ref(false)

const logs = ref([])
const logsLoading = ref(false)
const logLines = ref(200)

const db = ref(null)
const dbLoading = ref(false)
const optimizing = ref(false)

const cacheStats = ref(null)
const cacheLoading = ref(false)
const cachePrewarming = ref(false)
const redisInfo = ref(null)
const kmsInfo = ref(null)
const redisTesting = ref(false)
const kmsLoading = ref(false)
const kmsBusy = ref(false)
const mailQueue = ref([])
const mailQueueLoading = ref(false)

function readTab() {
  const raw = route.query.tab
  const tab = Array.isArray(raw) ? raw[0] : raw
  if (TABS.some((t) => t.key === tab)) activeTab.value = tab
}

function selectTab(key) {
  activeTab.value = key
  router.replace({ query: { ...route.query, tab: key } })
}

async function ensure(tab) {
  if (loaded[tab]) return
  loaded[tab] = true
    if (tab === 'backups') {
      await loadBackups()
      await loadRestorePoints()
      await loadPITR()
      await loadInc()
      await loadDrill()
      await loadDR()
    }
  else if (tab === 'jobs') await loadJobs()
  else if (tab === 'reliability') await loadReliability()
  else if (tab === 'cache') {
    await loadCacheStats()
    await loadRedisStatus()
    await loadKMS()
  }
  else if (tab === 'mailq') await loadMailQueue()
  else if (tab === 'audit') await loadAudit(1)
  else if (tab === 'logs') await loadLogs()
  else if (tab === 'db') await loadDb()
  else if (tab === 'update') await loadUpdate()
}

async function loadCacheStats() {
  cacheLoading.value = true
  try {
    cacheStats.value = await api.get('/ops/cache/stats')
  } catch {
    cacheStats.value = null
  } finally {
    cacheLoading.value = false
  }
}

async function prewarmCache() {
  cachePrewarming.value = true
  try {
    await api.post('/ops/cache/prewarm')
    ElMessage.success('已开始预热全站缓存')
    setTimeout(loadCacheStats, 1500)
  } catch {
    /* api 已提示 */
  } finally {
    cachePrewarming.value = false
  }
}

async function loadRedisStatus() {
  try {
    redisInfo.value = await api.get('/ops/redis/status')
  } catch {
    redisInfo.value = null
  }
}

async function testRedis() {
  redisTesting.value = true
  try {
    redisInfo.value = await api.post('/ops/redis/test')
    ElMessage.success('Redis 连接成功')
  } catch {
    /* api 已提示 */
  } finally {
    redisTesting.value = false
  }
}

async function loadKMS() {
  kmsLoading.value = true
  try {
    kmsInfo.value = await api.get('/ops/kms/status')
  } catch {
    kmsInfo.value = null
  } finally {
    kmsLoading.value = false
  }
}

async function enableKMS() {
  try {
    await ElMessageBox.confirm(
      '启用后设置主密钥将由外部 KMS 包裹保管，请确认设置 → 安全中已填写 KMS 地址、Token 与 Key ID，并确保 KMS 可访问。',
      '启用 KMS',
      { type: 'warning', confirmButtonText: '启用', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  kmsBusy.value = true
  try {
    const r = await api.post('/ops/kms/enable', {})
    kmsInfo.value = r.status || await api.get('/ops/kms/status')
    ElMessage.success('KMS 已启用')
  } catch {
    /* api 已提示 */
  } finally {
    kmsBusy.value = false
  }
}

async function disableKMS() {
  try {
    await ElMessageBox.confirm(
      '停用 KMS 后主密钥将只保存在本地 settings.key 文件；请确认本地密钥文件安全。',
      '停用 KMS',
      { type: 'warning', confirmButtonText: '停用', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  kmsBusy.value = true
  try {
    const r = await api.post('/ops/kms/disable', {})
    kmsInfo.value = r.status || await api.get('/ops/kms/status')
    ElMessage.success('KMS 已停用')
  } catch {
    /* api 已提示 */
  } finally {
    kmsBusy.value = false
  }
}

async function loadMailQueue() {
  mailQueueLoading.value = true
  try {
    const data = await api.get('/ops/mail-queue')
    mailQueue.value = data?.items || []
  } catch {
    mailQueue.value = []
  } finally {
    mailQueueLoading.value = false
  }
}

async function retryMailQueue(row) {
  try {
    await api.post(`/ops/mail-queue/${row.id}/retry`)
    ElMessage.success('已重新加入队列')
    await loadMailQueue()
  } catch {
    /* api 已提示 */
  }
}

async function deleteMailQueue(row) {
  try {
    await api.delete(`/ops/mail-queue/${row.id}`)
    ElMessage.success('已删除')
    await loadMailQueue()
  } catch {
    /* api 已提示 */
  }
}

async function loadHealth() {
  healthLoading.value = true
  try {
    health.value = await api.get('/ops/health')
  } catch {
    health.value = null
  } finally {
    healthLoading.value = false
  }
}

/* ---------------- 自动更新 ---------------- */
async function loadUpdate() {
  updateChecking.value = true
  try {
    update.value = await api.get('/ops/update/check')
  } catch {
    update.value = null
  } finally {
    updateChecking.value = false
  }
}

async function stageUpdate() {
  updateStaging.value = true
  try {
    const data = await api.post('/ops/update/stage')
    staged.value = data || null
    if (staged.value) ElMessage.success('更新包已下载并通过校验')
  } catch {
    /* api 已提示 */
  } finally {
    updateStaging.value = false
  }
}

function openApplyDialog() {
  if (!staged.value) return
  applyConfirm.value = ''
  applyDialogOpen.value = true
}

async function applyUpdate() {
  if (!staged.value || applyConfirm.value.trim() !== 'REPLACE') return
  updateApplying.value = true
  try {
    await api.post('/ops/update/apply', {
      file: staged.value.file,
      version: staged.value.version
    })
    applyDialogOpen.value = false
    ElMessage.success('替换已开始，站点稍后会短暂离线')
  } catch {
    /* api 已提示 */
  } finally {
    updateApplying.value = false
  }
}

async function rollbackUpdate() {
  try {
    await ElMessageBox.confirm(
      '将用上一版本（.bak）替换当前二进制并重启，期间站点会短暂离线。',
      '回滚上一版本',
      { type: 'warning', confirmButtonText: '回滚并重启', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  updateApplying.value = true
  try {
    await api.post('/ops/update/rollback')
    ElMessage.success('已开始回滚，进程退出后由脚本替换并重启')
  } catch {
    /* api 已提示 */
  } finally {
    updateApplying.value = false
  }
}

async function loadBackups() {
  backupsLoading.value = true
  try {
    const data = await api.get('/ops/backups')
    backups.value = Array.isArray(data) ? data : (data && data.items) || []
  } catch {
    backups.value = []
  } finally {
    backupsLoading.value = false
  }
}

async function loadRestorePoints() {
  pointsLoading.value = true
  try {
    const data = await api.get('/ops/restore-points')
    restorePoints.value = (data && data.items) || []
    const st = await api.get('/ops/restore/status')
    restoreStatus.value = st || null
  } catch {
    restorePoints.value = []
  } finally {
    pointsLoading.value = false
  }
}

async function loadPITR() {
  pitrLoading.value = true
  try {
    const data = await api.get('/ops/pitr')
    pitrItems.value = (data && data.items) || []
  } catch {
    pitrItems.value = []
  } finally {
    pitrLoading.value = false
  }
}

async function runPITR() {
  pitrRunning.value = true
  try {
    const r = await api.post('/ops/pitr/run')
    ElMessage.success('PITR 快照已创建：' + (r.file || ''))
    await loadPITR()
  } catch {
    /* api 已提示 */
  } finally {
    pitrRunning.value = false
  }
}

async function restorePITR(row) {
  try {
    await ElMessageBox.confirm(
      `使用时间点快照「${row.file}」覆盖当前整站？系统会先生成恢复前保护备份，并在单事务内热恢复数据库与目录，服务不中断。`,
      '从 PITR 快照恢复',
      { type: 'warning', confirmButtonText: '确认恢复', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  restoring.value = 'pitr:' + row.file
  try {
    const r = await api.post('/ops/restore', { file: 'pitr/' + row.file })
    ElMessage.success(r.message || 'PITR 已热恢复完成')
    await loadPITR()
  } catch {
    /* api 已提示 */
  } finally {
    restoring.value = ''
  }
}


async function loadDR() {
  drLoading.value = true
  try {
    drStatus.value = await api.get('/ops/dr')
  } catch {
    drStatus.value = null
  } finally {
    drLoading.value = false
  }
}

async function runDR() {
  drRunning.value = true
  try {
    const r = await api.post('/ops/dr/run')
    const run = r && r.run
    ElMessage[r && r.ok ? 'success' : 'warning']((run && run.message) || '灾备编排已执行')
    await loadDR()
  } catch {
    /* api 已提示 */
  } finally {
    drRunning.value = false
  }
}

async function submitPITRTargetRestore() {
  if (!pitrTarget.value.trim()) { ElMessage.warning('请输入目标时间'); return }
  try {
      await ElMessageBox.confirm('将使用不晚于目标时间的最新快照热恢复数据，恢复前会自动生成保护备份且服务不重启。确定继续？', '按目标时间恢复', { type: 'warning' })
  } catch { return }
  pitrRestoreBusy.value = true
  try {
    const r = await api.post('/ops/pitr/restore', { time: pitrTarget.value.trim() })
    ElMessage.success(r.message || 'PITR 按时间已热恢复完成')
    pitrTargetDialog.value = false
  } catch {
    /* api 已提示 */
  } finally {
    pitrRestoreBusy.value = false
  }
}

async function loadInc() {
  incLoading.value = true
  try {
    const data = await api.get('/ops/site-incremental')
    incItems.value = (data && data.items) || []
  } catch {
    incItems.value = []
  } finally {
    incLoading.value = false
  }
}

async function runInc() {
  incSnapRunning.value = true
  try {
    const r = await api.post('/ops/site-incremental/run')
    const snap = r && r.snapshot
    ElMessage.success(`增量快照已创建：${snap ? snap.id : ''}（新对象 ${snap ? snap.new_objects : 0}）`)
    await loadInc()
  } catch {
    /* api 已提示 */
  } finally {
    incSnapRunning.value = false
  }
}

async function restoreInc(row) {
  try {
    await ElMessageBox.confirm(
      `使用整站增量快照「${row.id}」还原整站？系统会先生成恢复前保护备份，并在单事务内热恢复，服务不中断。`,
      '从整站增量快照恢复',
      { type: 'warning', confirmButtonText: '确认恢复', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  incRestoring.value = row.id
  try {
    const r = await api.post('/ops/site-incremental/restore', { snapshot: row.id })
    ElMessage.success(r.message || '整站增量已热恢复完成')
    await loadInc()
  } catch {
    /* api 已提示 */
  } finally {
    incRestoring.value = ''
  }
}

async function loadDrill() {
  drillLoading.value = true
  try {
    const data = await api.get('/ops/drill-runs')
    drillRuns.value = (data && data.items) || []
  } catch {
    drillRuns.value = []
  } finally {
    drillLoading.value = false
  }
}

async function runDrill() {
  drillRunning.value = true
  try {
    const r = await api.post('/ops/drill/run')
    if (r && r.ok) ElMessage.success('恢复演练通过')
    else ElMessage.error('恢复演练失败：' + ((r && r.error) || '未知错误'))
    await loadDrill()
  } catch {
    /* api 已提示 */
  } finally {
    drillRunning.value = false
  }
}

async function createRestorePoint() {
  pointCreating.value = true
  try {
    const r = await api.post('/ops/restore-points')
    ElMessage.success('恢复点已创建：' + (r.file || ''))
    await loadRestorePoints()
  } catch {
    /* api 已提示 */
  } finally {
    pointCreating.value = false
  }
}

async function cleanupRestorePoints() {
  pointsCleaning.value = true
  try {
    const r = await api.post('/ops/restore-points/cleanup')
    ElMessage.success(`已清理 ${r.removed ?? 0} 个过期恢复点`)
    await loadRestorePoints()
  } catch {
    /* api 已提示 */
  } finally {
    pointsCleaning.value = false
  }
}

async function deleteRestorePoint(row) {
  try {
    await ElMessageBox.confirm(`删除恢复点「${row.file}」？`, '删除恢复点', { type: 'warning' })
  } catch {
    return
  }
  try {
    await api.delete('/ops/restore-points/' + encodeURIComponent(row.file))
    ElMessage.success('已删除恢复点')
    await loadRestorePoints()
  } catch {
    /* api 已提示 */
  }
}

async function restoreRestorePoint(row) {
  try {
    await ElMessageBox.confirm(
      `使用恢复点「${row.file}」覆盖当前站点？系统会先生成恢复前保护备份，并在单事务内热恢复，服务不中断。`,
      '从恢复点恢复',
      { type: 'warning', confirmButtonText: '确认恢复', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  restoring.value = 'rp:' + row.file
  try {
    const r = await api.post('/ops/restore', { file: 'restore-points/' + row.file })
    ElMessage.success(r.message || '恢复点已热恢复完成')
    await loadRestorePoints()
  } catch {
    /* api 已提示 */
  } finally {
    restoring.value = ''
  }
}

async function rollbackRestore() {
  try {
    await ElMessageBox.confirm('回滚到上一次恢复前的保护备份？当前数据将被替换。', '回滚恢复', { type: 'warning' })
  } catch {
    return
  }
  rollingBack.value = true
  try {
    const r = await api.post('/ops/restore/rollback')
    ElMessage.success(r.message || '回滚已提交')
    await loadRestorePoints()
  } catch {
    /* api 已提示 */
  } finally {
    rollingBack.value = false
  }
}

function exportWXR() {
  window.open('/api/v1/export/wxr', '_blank')
}
async function createBackup() {
  creatingBackup.value = true
  try {
    await api.post('/ops/backup')
    ElMessage.success('备份已创建')
    loaded.backups = true
    if (activeTab.value !== 'backups') selectTab('backups')
    await loadBackups()
  } catch {
    /* api 已提示 */
  } finally {
    creatingBackup.value = false
  }
}


async function loadRemote() {
  remoteError.value = ''
  remoteLoading.value = true
  try {
    const data = await api.get('/ops/backups/remote')
    remoteItems.value = (data && data.items) || (Array.isArray(data) ? data : [])
    remotePrefix.value = (data && data.prefix) || ''
  } catch (err) {
    remoteItems.value = []
    remoteError.value = (err && (err.message || (err.data && err.data.message))) || '读取远端备份失败'
  } finally {
    remoteLoading.value = false
  }
}

function openRemote() {
  remoteOpen.value = true
  loadRemote()
}

async function restoreRemote(row) {
  remoteRestoring.value = row.key
  try {
    await ElMessageBox.confirm(
      `用远端备份「${row.name}」覆盖当前数据库？\n\n会先下载到本地备份目录，再执行恢复；当前数据会丢失，操作不可撤销。`,
      '从对象存储恢复',
      { type: 'warning', confirmButtonText: '下载并恢复', cancelButtonText: '取消' }
    )
    let passphrase = ''
    if (row.name.endsWith('.enc')) {
      const r = await ElMessageBox.prompt('该备份已加密，请输入备份口令', '备份口令', {
        inputType: 'password',
        confirmButtonText: '继续',
        cancelButtonText: '取消'
      })
      passphrase = r.value || ''
    }
    await api.post('/ops/backups/remote/fetch', { key: row.key })
    await api.post('/ops/restore', { file: row.name, passphrase })
    ElMessage.success('已从远端备份恢复，建议重新登录并重启进程')
    remoteOpen.value = false
    await loadBackups()
  } catch {
    /* api 已提示；取消不提示 */
  } finally {
    remoteRestoring.value = ''
  }
}

async function drillRemote(row) {
  remoteDrilling.value = row.key
  previewFile.value = row.name
  previewOpen.value = true
  previewLoading.value = true
  previewError.value = ''
  previewReport.value = null
  try {
    previewReport.value = await api.post('/ops/backups/drill?key=' + encodeURIComponent(row.key))
  } catch (err) {
    previewError.value = previewErrorMessage(err)
  } finally {
    previewLoading.value = false
    remoteDrilling.value = ''
  }
}

async function runIncremental() {
  incRunning.value = true
  try {
    const r = await api.post('/ops/backups/remote/incremental')
    ElMessage.success(`增量备份完成：${r.chunks} 个分片，新上传 ${r.uploaded}，复用 ${r.skipped}`)
    await loadRemote()
  } catch {
    /* api 已提示 */
  } finally {
    incRunning.value = false
  }
}

async function fetchRemote(row) {
  remoteFetching.value = row.key
  try {
    await api.post('/ops/backups/remote/fetch', { key: row.key })
    ElMessage.success('已载入本地备份：' + row.name)
    await loadBackups()
  } catch {
    /* api 已提示 */
  } finally {
    remoteFetching.value = ''
  }
}

/** 优先后端返回的 message（兼容 {error, message} 与 {error:{message}} 两种形状）。 */
function previewErrorMessage(err) {
  const data = err && err.data
  const message =
    data && typeof data === 'object'
      ? (typeof data.message === 'string' && data.message) ||
        (data.error && typeof data.error === 'object' && data.error.message)
      : ''
  return message || (err && err.message) || '无法读取备份演练报告'
}

/** 只读演练：只请求预览接口，绝不触发恢复。 */
let previewSeq = 0

async function previewBackup(row) {
  const seq = ++previewSeq
  previewFile.value = row.file
  previewReport.value = null
  previewError.value = ''
  previewOpen.value = true
  previewLoading.value = true
  previewing.value = row.file
  try {
    const data = await api.get(`/ops/backups/preview?file=${encodeURIComponent(row.file)}`, {
      silent: true
    })
    if (seq === previewSeq) previewReport.value = data
  } catch (err) {
    if (seq === previewSeq) previewError.value = previewErrorMessage(err)
  } finally {
    if (seq === previewSeq) {
      previewLoading.value = false
      previewing.value = ''
    }
  }
}

async function restore(row) {
  try {
    await ElMessageBox.confirm(
      `用备份「${row.file}」覆盖当前数据库？\n\n当前数据会丢失，且所有登录会话可能失效。操作不可撤销，请确认已另存一份最新备份。`,
      '恢复数据库',
      {
        confirmButtonText: '确认恢复',
        cancelButtonText: '取消',
        type: 'warning',
        confirmButtonClass: 'el-button--danger'
      }
    )
  } catch {
    return
  }
  restoring.value = row.file
  try {
    await api.post('/ops/restore', { file: row.file })
    ElMessage.success('数据库已恢复，建议重新登录以刷新会话')
  } catch {
    /* api 已提示 */
  } finally {
    restoring.value = ''
  }
}

async function loadJobs() {
  jobsLoading.value = true
  try {
    const data = await api.get('/ops/jobs')
    jobs.value = Array.isArray(data) ? data : (data && data.items) || []
  } catch {
    jobs.value = []
  } finally {
    jobsLoading.value = false
  }
}

async function loadReliability() {
  obsLoading.value = true
  try {
    const [o, c, r] = await Promise.all([
      api.get('/ops/observability'),
      api.get('/ops/compensation').catch(() => ({ items: [] })),
      api.get('/ops/reliability').catch(() => null)
    ])
    obs.value = o
    compItems.value = Array.isArray(c) ? c : (c && c.items) || []
    reliability.value = r
  } catch (e) {
    ElMessage.error(e.message || '加载可观测性数据失败')
  } finally {
    obsLoading.value = false
  }
}

function openCompliance() {
  window.open('/api/v1/ops/audit/compliance?download=1', '_blank')
}

async function retryComp(row) {
  try {
    await api.post(`/ops/compensation/${row.id}/retry`)
    ElMessage.success('已重新排队')
    await loadReliability()
  } catch (e) {
    ElMessage.error(e.message || '重试失败')
  }
}

async function deleteComp(row) {
  try {
    await ElMessageBox.confirm('删除后该补偿任务不再自动执行，确认删除？', '删除补偿任务', { type: 'warning' })
    await api.del(`/ops/compensation/${row.id}`)
    ElMessage.success('已删除')
    await loadReliability()
  } catch (e) {
    if (e !== 'cancel') ElMessage.error(e.message || '删除失败')
  }
}

async function testAlert() {
  try {
    const r = await api.post('/ops/observability/alerts/test')
    if (r && r.configured === false) ElMessage.info('未配置 IM 告警通道，未发送测试消息')
    else if (r && r.ok) ElMessage.success('测试告警已发送，所有通道正常')
    else ElMessage.error('部分告警通道异常：' + ((r && r.error) || '请查看通道健康列表'))
    await loadReliability()
  } catch (e) {
    ElMessage.error(e.message || '测试失败')
  }
}

async function selfHeal() {
  try {
    const r = await api.post('/ops/reliability/self-heal')
    ElMessage.success(`已清理 ${r.removed || 0} 个过期临时文件`)
    await loadReliability()
  } catch (e) {
    ElMessage.error(e.message || '清理失败')
  }
}

async function retryJob(row) {
  retrying.value = row.id
  try {
    await api.post(`/ops/jobs/${row.id}/retry`)
    ElMessage.success('任务已重新入队')
    await loadJobs()
  } catch {
    /* api 已提示 */
  } finally {
    retrying.value = ''
  }
}

/** 任务是否正在执行：执行中禁止再次触发与删除。 */
function isJobRunning(row) {
  return String(row.status || '').toLowerCase() === 'running'
}

function jobKindLabel(kind) {
  const hit = JOB_KINDS.find((item) => item.value === kind)
  return hit ? hit.label : kind
}

/** Date / 时间戳 → RFC3339（UTC，秒级）。 */
function toRFC3339(value) {
  const date = value instanceof Date ? value : new Date(value)
  if (Number.isNaN(date.getTime())) return ''
  return date.toISOString().replace(/\.\d{3}Z$/, 'Z')
}

function openJobDialog() {
  jobForm.kind = 'backup.create'
  jobForm.contentId = ''
  jobForm.runAt = new Date()
  jobDialogOpen.value = true
}

async function createJob() {
  const kind = jobForm.kind
  if (!kind) {
    ElMessage.warning('请选择任务类型')
    return
  }
  const body = { kind }
  if (kind === 'content.publish') {
    const id = String(jobForm.contentId || '').trim()
    if (!id) {
      ElMessage.warning('发布内容需要填写内容 ID')
      return
    }
    body.payload = { id }
  }
  const runAt = toRFC3339(jobForm.runAt)
  if (runAt) body.run_at = runAt
  creatingJob.value = true
  try {
    const data = await api.post('/ops/jobs', body)
    const created = data && data.job
    ElMessage.success(created && created.id ? `任务 #${created.id} 已创建` : '任务已创建')
    jobDialogOpen.value = false
    await loadJobs()
  } catch {
    /* api 已提示 */
  } finally {
    creatingJob.value = false
  }
}

async function runJob(row) {
  if (isJobRunning(row)) return
  runningJob.value = row.id
  try {
    await api.post(`/ops/jobs/${row.id}/run`)
    ElMessage.success(`任务 #${row.id} 已开始执行`)
    await loadJobs()
  } catch {
    /* api 已提示 */
  } finally {
    runningJob.value = ''
  }
}

async function removeJob(row) {
  try {
    await ElMessageBox.confirm(
      `删除任务 #${row.id}（${jobKindLabel(jobKind(row))}）？删除后不会再执行，正在执行的任务需等待结束。`,
      '删除任务',
      { confirmButtonText: '删除', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  deletingJob.value = row.id
  try {
    await api.del(`/ops/jobs/${row.id}`)
    ElMessage.success('任务已删除')
    await loadJobs()
  } catch {
    /* api 已提示 */
  } finally {
    deletingJob.value = ''
  }
}

async function writeAnchor() {
  try {
    const r = await api.post('/ops/audit/anchor', { note: 'manual' })
    ElMessageBox.alert('已生成锚定，链头 ' + String((r.anchor && r.anchor.head) || '').slice(0, 12) + '…；锚定文件同时写入数据目录与异地镜像目录（若已配置）。', '审计链锚定', { confirmButtonText: '知道了' })
  } catch (e) {
    ElMessage.error((e && e.message) || '锚定失败')
  }
}

async function verifyAudit() {
  try {
    const r = await api.get('/ops/audit/verify')
    const parts = []
    parts.push(r && r.ok ? '链完整' : '链断裂')
    parts.push('已校验 ' + ((r && r.checked) || 0) + ' 条')
    if (r && r.legacy) parts.push('历史未哈希 ' + r.legacy + ' 条')
    if (r && r.broken_at) parts.push('断点 ' + r.broken_at)
    if (r && r.anchor) parts.push(r.anchor_ok ? '锚定一致' : '锚定不一致（需核对）')
    else parts.push('未生成过锚定')
    ElMessageBox.alert(parts.join('；'), '审计链校验', { confirmButtonText: '知道了' })
  } catch (e) {
    ElMessage.error((e && e.message) || '校验失败')
  }
}

async function loadAudit(page = 1) {
  auditLoading.value = true
  auditPage.value = page
  try {
    const query = buildQuery({
      q: auditQ.value.trim(),
      action: auditAction.value,
      page,
      size: 20
    })
    const data = await api.get(`/ops/audit${query ? `?${query}` : ''}`)
    auditItems.value = (data && data.items) || []
    auditTotal.value = (data && data.total) || auditItems.value.length
  } catch {
    auditItems.value = []
    auditTotal.value = 0
  } finally {
    auditLoading.value = false
  }
}

async function loadLogs() {
  logsLoading.value = true
  try {
    const data = await api.get(`/ops/logs?lines=${logLines.value}`)
    logs.value = (data && data.items) || []
  } catch {
    logs.value = []
  } finally {
    logsLoading.value = false
  }
}

async function loadDb() {
  dbLoading.value = true
  try {
    db.value = await api.get('/ops/db')
  } catch {
    db.value = null
  } finally {
    dbLoading.value = false
  }
}

async function optimize() {
  try {
    await ElMessageBox.confirm('执行 VACUUM / 优化索引？期间数据库会短暂只读。', '优化数据库', {
      confirmButtonText: '开始优化',
      cancelButtonText: '取消',
      type: 'info'
    })
  } catch {
    return
  }
  optimizing.value = true
  try {
    await api.post('/ops/optimize')
    ElMessage.success('数据库优化完成')
    await loadDb()
  } catch {
    /* api 已提示 */
  } finally {
    optimizing.value = false
  }
}

/** 任务类型：后端新字段为 kind，旧字段为 type。 */
function jobKind(row) {
  return row.kind || row.type || 'unknown'
}

/** 最近一次错误：兼容 last_error / lastError / error。 */
function jobError(row) {
  return row.last_error || row.lastError || row.error || ''
}

/** 计划执行时间：兼容 run_at / runAt。 */
function jobRunAt(row) {
  return row.run_at || row.runAt || ''
}

function jobLabel(status) {
  return (
    {
      queued: '等待中',
      pending: '等待中',
      running: '运行中',
      done: '已完成',
      succeeded: '已完成',
      failed: '失败',
      cancelled: '已取消'
    }[status] || status || '未知'
  )
}

function jobClass(status) {
  if (status === 'failed') return 'failed'
  if (status === 'running') return 'running'
  if (status === 'done' || status === 'succeeded') return 'done'
  return 'queued'
}

function actorName(row) {
  return row.username || row.user_name || row.display_name || (row.user_id ? `用户 #${row.user_id}` : '系统')
}

function detailText(detail) {
  if (!detail) return ''
  if (typeof detail === 'string') return detail
  try {
    return JSON.stringify(detail)
  } catch {
    return String(detail)
  }
}

onMounted(async () => {
  readTab()
  await loadHealth()
  await ensure(activeTab.value)
})

watch(activeTab, (tab) => {
  ensure(tab)
})
</script>

<style scoped>
.ops-tabs {
  display: flex;
  gap: 4px;
  background: #fff;
  border: 1px solid #e6e8f0;
  border-radius: 11px;
  padding: 5px;
  margin-bottom: 16px;
  overflow-x: auto;
}

.ops-tab {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  border: none;
  background: none;
  padding: 8px 13px;
  border-radius: 8px;
  font-size: 12px;
  color: #6b7280;
  cursor: pointer;
  white-space: nowrap;
  transition: all 0.14s ease;
}

.ops-tab:hover {
  background: #f7f7fc;
  color: #1f2340;
}

.ops-tab.active {
  background: #eef0fe;
  color: #4f46e5;
  font-weight: 600;
}

.health-banner {
  display: flex;
  align-items: center;
  gap: 18px;
  padding: 20px 22px;
  margin-bottom: 14px;
}

.health-ring.warn {
  background: conic-gradient(#f59e0b 0deg 300deg, #fef3c7 300deg 360deg);
}

.health-ring.warn .el-icon {
  color: #f59e0b;
}

.health-main {
  flex: 1;
  min-width: 0;
}

.health-main h3 {
  margin: 0;
  font-size: 16px;
  font-weight: 650;
  color: #1f2340;
}

.health-main p {
  margin: 5px 0 0;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
}

.health-meta {
  text-align: right;
}

.hm-label {
  display: block;
  font-size: 10.5px;
  color: var(--kp-muted, #6b7280);
}

.health-meta strong {
  font-size: 18px;
  letter-spacing: -0.02em;
  color: #1f2340;
}

.ops-grid {
  margin-bottom: 14px;
}

.ops-metric .value.version {
  font-size: 16px;
  font-family: var(--kp-mono, ui-monospace, monospace);
}

.ops-metric .value.ok {
  color: #059669;
}

.ops-skeleton {
  padding: 24px;
  margin-bottom: 14px;
}

.overview-actions {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 14px;
}

.ov-action {
  text-align: left;
  display: flex;
  gap: 12px;
  align-items: flex-start;
  padding: 16px 18px;
  cursor: pointer;
  transition: border-color 0.15s ease, transform 0.15s ease;
}

.ov-action:hover {
  border-color: #c7d2fe;
  transform: translateY(-1px);
}

.ov-action .el-icon {
  color: #4f46e5;
  background: #eef2ff;
  border-radius: 9px;
  padding: 8px;
  font-size: 16px;
  flex: none;
}

.ov-action strong {
  font-size: 12.5px;
  color: #1f2340;
}

.ov-action p {
  margin: 4px 0 0;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
  line-height: 1.55;
}

.ops-section-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 16px;
  flex-wrap: wrap;
}

.ops-section-head h2 {
  margin: 0;
  font-size: 15px;
  color: var(--kp-ink, #1f2340);
}

.ops-section-head p {
  margin: 4px 0 0;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
}

.backup-file {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-family: var(--kp-mono, ui-monospace, monospace);
  font-size: 11.5px;
}

.backup-actions {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 6px;
  flex-wrap: wrap;
}

.backup-actions .el-button + .el-button {
  margin-left: 0;
}

.preview-body {
  min-height: 140px;
}

.preview-note {
  margin: 0 0 12px;
  font-size: 11.5px;
  line-height: 1.6;
  color: var(--kp-muted, #6b7280);
}

.preview-file {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 10px 12px;
  border-radius: 9px;
  border: 1px solid var(--kp-line-soft, #eef0f7);
  background: var(--el-fill-color-extra-light, #fafaff);
  font-family: var(--kp-mono, ui-monospace, monospace);
  font-size: 11.5px;
  color: var(--kp-ink, #1f2340);
  word-break: break-all;
}

.preview-meta {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 16px;
  margin: 12px 0;
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px solid var(--kp-line-soft, #eef0f7);
  background: var(--el-fill-color-lighter, #f7f8fc);
}

.pm-item {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.pm-label {
  font-size: 11px;
  color: var(--kp-muted, #6b7280);
}

.pm-item strong {
  font-size: 12.5px;
  color: var(--kp-ink, #1f2340);
  word-break: break-all;
}

.preview-incompatible {
  margin: 12px 0;
  padding: 12px 14px;
  border-radius: 10px;
  border: 1px solid rgba(239, 68, 68, 0.3);
  background: rgba(239, 68, 68, 0.08);
}

.pi-warn {
  display: flex;
  align-items: center;
  gap: 6px;
  margin: 0;
  font-size: 12.5px;
  font-weight: 600;
  color: var(--el-color-danger, #dc2626);
}

.pi-reason {
  margin: 6px 0 0;
  font-size: 11.5px;
  line-height: 1.6;
  color: var(--kp-muted, #6b7280);
  word-break: break-word;
}

.preview-tables {
  margin-top: 14px;
}

.pt-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
  font-size: 12px;
  font-weight: 600;
  color: var(--kp-ink, #1f2340);
}

.pt-count {
  font-size: 11px;
  font-weight: 400;
  color: var(--kp-muted, #6b7280);
}

.preview-empty,
.preview-placeholder {
  display: block;
  padding: 18px 0;
  text-align: center;
  font-size: 11.5px;
  color: var(--kp-muted, #6b7280);
}

.mono {
  font-family: var(--kp-mono, ui-monospace, monospace);
  font-size: 11px;
  color: #6b7280;
}

.muted {
  color: #b0b4c4;
}

.job-status {
  display: inline-flex;
  align-items: center;
  border-radius: 999px;
  padding: 2px 8px;
  font-size: 10.5px;
  font-weight: 600;
}

.job-status.queued {
  background: #f3f4f6;
  color: #6b7280;
}

.job-status.running {
  background: #eff6ff;
  color: #2563eb;
}

.job-status.done {
  background: #ecfdf5;
  color: #059669;
}

.job-status.failed {
  background: #fef2f2;
  color: #dc2626;
}

.job-error {
  display: block;
  max-width: 320px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  color: #dc2626;
  font-size: 11px;
}

.jobs-head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}

.job-actions {
  display: inline-flex;
  align-items: center;
  justify-content: flex-end;
  gap: 2px;
  flex-wrap: wrap;
}

.job-actions .el-button + .el-button {
  margin-left: 0;
}

.job-kind-select {
  width: 100%;
}

.job-time-row {
  display: flex;
  gap: 8px;
  width: 100%;
}

.job-time-picker {
  flex: 1 1 auto;
  min-width: 0;
}

.job-form-hint {
  margin-top: 6px;
  font-size: 11.5px;
  line-height: 1.5;
  color: var(--kp-muted, #6b7280);
}

.job-opt {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 4px 0;
  line-height: 1.4;
}

.job-opt-label {
  font-size: 13px;
  color: #1f2340;
}

.job-opt-desc {
  font-size: 11px;
  color: var(--kp-muted, #6b7280);
}

.audit-toolbar {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}

.audit-search {
  width: 290px;
  max-width: 100%;
}

.audit-action {
  width: 150px;
}

.audit-action-tag {
  font-size: 11px;
  background: #f6f7fb;
  color: #4b5069;
  border-radius: 5px;
  padding: 2px 7px;
  font-family: var(--kp-mono, ui-monospace, monospace);
}

.audit-detail {
  display: block;
  max-width: 320px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 11.5px;
  color: #6b7280;
}

.pager {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-top: 14px;
}

.pager-total {
  font-size: 11px;
  color: var(--kp-muted, #6b7280);
}

.logs-actions {
  display: flex;
  gap: 8px;
  align-items: center;
}

.logs-loading {
  padding: 8px 0;
}

.db-overview {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
  background: #fafaff;
  border: 1px solid #eef0f7;
  border-radius: 10px;
  padding: 12px 14px;
  margin-bottom: 14px;
}

.db-path {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.db-path span {
  font-size: 10.5px;
  color: var(--kp-muted, #6b7280);
}

.db-path code {
  font-family: var(--kp-mono, ui-monospace, monospace);
  font-size: 11px;
  color: #4b5069;
  word-break: break-all;
}

.db-tags {
  display: flex;
  gap: 7px;
  flex-wrap: wrap;
}

.db-tags span {
  font-size: 10.5px;
  color: #6b7280;
  background: #fff;
  border: 1px solid #e6e8f0;
  border-radius: 6px;
  padding: 3px 8px;
}

.db-tables {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 0 26px;
}

.table-name {
  font-family: var(--kp-mono, ui-monospace, monospace);
  font-size: 11.5px;
  color: #4b5069;
}

.db-actions {
  display: flex;
  gap: 8px;
}

.update-versions {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  font-size: 13px;
  color: var(--kp-muted);
}

.update-versions strong {
  font-size: 14px;
  color: var(--kp-ink);
}

.update-badge {
  margin-left: auto;
  padding: 2px 10px;
  border-radius: 999px;
  background: #fff1e6;
  color: #c2410c;
  font-size: 11.5px;
  font-weight: 600;
}

.update-badge--ok {
  background: #ecfdf5;
  color: #047857;
}

.update-notes {
  max-height: 220px;
  margin: 12px 0 0;
  padding: 10px 12px;
  border-radius: 9px;
  background: var(--kp-page);
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--kp-ink-soft);
  white-space: pre-wrap;
  overflow: auto;
}

.update-actions {
  margin-top: 12px;
}

.update-staged {
  margin-top: 18px;
  padding-top: 14px;
  border-top: 1px solid var(--kp-line-soft);
}

.update-staged h3 {
  margin: 0 0 10px;
  font-size: 14px;
  color: var(--kp-ink);
}

.update-meta {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px 18px;
  margin: 0 0 12px;
}

.update-meta div {
  min-width: 0;
}

.update-meta dt {
  font-size: 11px;
  color: var(--kp-muted);
}

.update-meta dd {
  margin: 2px 0 0;
  font-size: 12.5px;
  color: var(--kp-ink);
  overflow-wrap: anywhere;
}

.update-meta code {
  font-family: var(--kp-mono);
  font-size: 11px;
}

.update-warn {
  margin: 10px 0 0;
  font-size: 11.5px;
  line-height: 1.6;
  color: #b45309;
}

html.dark .update-warn {
  color: #fdba74;
}

.apply-warn {
  margin: 0 0 10px;
  font-size: 13px;
  line-height: 1.6;
  color: var(--kp-ink-soft);
}

.apply-warn strong {
  color: #b91c1c;
}

@media (max-width: 1100px) {
  .ops-grid {
    grid-template-columns: 1fr 1fr;
  }

  .overview-actions {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 760px) {
  .ops-grid {
    grid-template-columns: 1fr;
  }

  .health-banner {
    align-items: flex-start;
    flex-wrap: wrap;
  }

  .health-meta {
    text-align: left;
  }

  .db-tables {
    grid-template-columns: 1fr;
  }

  .audit-search {
    width: 100%;
  }

  .pager {
    flex-direction: column;
    align-items: flex-start;
  }
}

@media (max-width: 720px) {
  .update-meta {
    grid-template-columns: 1fr;
  }

  .backup-actions {
    justify-content: flex-start;
  }

  .preview-meta {
    grid-template-columns: 1fr;
  }
}
.ops-head-actions { display: flex; gap: 8px; }
.remote-head { display: flex; align-items: center; justify-content: space-between; margin-bottom: 10px; }
.remote-hint { margin: 10px 0 0; font-size: 12px; color: var(--kp-muted); }
.rel-summary { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; margin-bottom: 14px; }
.rel-metric { display: flex; flex-direction: column; gap: 4px; padding: 12px 14px; border: 1px solid var(--kp-border); border-radius: 10px; background: var(--kp-surface); }
.rel-label { font-size: 12px; color: var(--kp-muted); }
.rel-metric strong { font-size: 18px; }
.rel-ok { color: #16a34a; }
.rel-bad { color: #dc2626; }
.rel-alerts { display: flex; flex-direction: column; gap: 8px; margin-bottom: 12px; }
.rel-alert { display: flex; align-items: center; gap: 10px; padding: 10px 14px; border-radius: 8px; font-size: 13px; }
.rel-alert.critical { background: rgba(220, 38, 38, 0.12); color: #b91c1c; }
.rel-alert.warning { background: rgba(217, 119, 6, 0.12); color: #b45309; }
.rel-alert small { margin-left: auto; color: var(--kp-muted); }
.rel-empty-ok { margin-bottom: 12px; color: #16a34a; font-size: 13px; }
.rel-sub { margin: 18px 0 8px; font-size: 15px; }
.rel-recovery { font-size: 13px; color: var(--kp-muted); line-height: 1.9; }
.obs-grid { display: grid; grid-template-columns: repeat(6, minmax(0, 1fr)); gap: 10px; margin-bottom: 8px; }
.obs-metric { display: flex; flex-direction: column; gap: 3px; padding: 10px 12px; border: 1px solid var(--kp-border); border-radius: 10px; background: var(--kp-surface); min-width: 0; }
.obs-metric span { font-size: 11px; color: var(--kp-muted); }
.obs-metric strong { font-size: 16px; }
.obs-metric small { font-size: 10px; color: var(--kp-muted); }
.obs-note { margin: 0 0 10px; font-size: 11.5px; color: var(--kp-muted); line-height: 1.6; }
.obs-cols { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; }
.obs-card { border: 1px solid var(--kp-border); border-radius: 10px; background: var(--kp-surface); padding: 10px 12px; min-width: 0; }
.obs-card h4 { margin: 0 0 8px; font-size: 13px; }
.obs-list { display: flex; flex-direction: column; gap: 6px; }
.obs-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; font-size: 11.5px; min-width: 0; }
.obs-row code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: var(--kp-mono); color: var(--kp-ink-soft); }
.obs-row span { flex: none; color: var(--kp-muted); }
.obs-ok { color: #15803d !important; }
.obs-bad { color: #dc2626 !important; }
.obs-muted { color: var(--kp-muted) !important; }
.obs-empty { margin: 0; font-size: 12px; color: var(--kp-muted); line-height: 1.6; }
.obs-trend-wrap { max-height: 340px; overflow: auto; }
@media (max-width: 1100px) { .obs-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); } .obs-cols { grid-template-columns: 1fr; } }
@media (max-width: 720px) { .rel-summary { grid-template-columns: 1fr 1fr; } }

.dep-section { margin-top: 18px; }
.dep-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
.dep-card { border: 1px solid var(--kp-border); border-radius: 12px; padding: 14px; background: var(--kp-card); display: flex; flex-direction: column; gap: 7px; min-width: 0; }
.dep-top { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.dep-top strong { font-size: 13.5px; color: var(--kp-ink); }
.dep-badge { flex: 0 0 auto; padding: 2px 8px; border-radius: 999px; font-size: 11px; font-weight: 600; white-space: nowrap; }
.dep-card.is-ok .dep-badge { background: rgba(16, 185, 129, 0.14); color: #047857; }
.dep-card.is-error .dep-badge { background: rgba(220, 38, 38, 0.14); color: #b91c1c; }
.dep-card.is-optional .dep-badge { background: rgba(107, 114, 128, 0.14); color: #4b5563; }
.dep-detail { font-size: 12.5px; color: var(--kp-ink-soft); line-height: 1.55; }
.dep-impact, .dep-setup { font-size: 12px; color: var(--kp-muted); line-height: 1.6; }
.dep-setup { border-top: 1px dashed var(--kp-border); padding-top: 7px; }
html.dark .dep-card.is-ok .dep-badge { color: #6ee7b7; }
html.dark .dep-card.is-error .dep-badge { color: #fca5a5; }
html.dark .dep-card.is-optional .dep-badge { color: #c3c8dc; }
@media (max-width: 1000px) { .dep-grid { grid-template-columns: 1fr 1fr; } }
@media (max-width: 640px) { .dep-grid { grid-template-columns: 1fr; } }
</style>
