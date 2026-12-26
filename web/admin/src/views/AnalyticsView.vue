<template>
  <div>
    <PageHeader title="统计" description="按天汇总站点的浏览量、访客与内容表现；数据来自访问日志，可导出为 CSV。">
      <el-button :loading="loading" @click="load">
        <el-icon><Refresh /></el-icon>
        刷新
      </el-button>
      <el-button type="primary" @click="exportCsv">
        <el-icon><Download /></el-icon>
        导出 CSV
      </el-button>
    </PageHeader>

    <section class="analytics-toolbar kp-card">
      <div class="toolbar-left">
        <span class="toolbar-label">统计区间</span>
        <el-radio-group v-model="days" size="small" :disabled="loading" @change="load">
          <el-radio-button v-for="option in DAY_OPTIONS" :key="option" :value="option">
            近 {{ option }} 天
          </el-radio-button>
        </el-radio-group>
        <span v-if="rangeText" class="range-text">{{ rangeText }}</span>
      </div>
      <span class="toolbar-hint">切换区间会重新请求；导出使用当前区间</span>
    </section>

    <!-- 首次加载：骨架屏 -->
    <div v-if="loading && !report && !error" class="analytics-skeleton">
      <div class="analytics-stats">
        <div v-for="i in 4" :key="i" class="kp-card skeleton-card">
          <el-skeleton :rows="2" animated />
        </div>
      </div>
      <div class="kp-card pad">
        <el-skeleton :rows="6" animated />
      </div>
    </div>

    <!-- 首次加载失败：整页错误 + 重试 -->
    <div v-else-if="error && !report" class="error-panel kp-card">
      <el-icon class="error-icon"><WarningFilled /></el-icon>
      <h3>统计报表加载失败</h3>
      <p>{{ error }}</p>
      <el-button type="primary" :loading="loading" @click="load">
        <el-icon><Refresh /></el-icon>
        重试
      </el-button>
    </div>

    <template v-else-if="report">
      <!-- 刷新失败但已有数据：保留旧数据，顶部提示并可重试 -->
      <div v-if="error" class="inline-error">
        <el-icon><WarningFilled /></el-icon>
        <span>{{ error }}</span>
        <el-button link type="primary" size="small" @click="load">重试</el-button>
      </div>

      <div class="analytics-stats">
        <div v-for="metric in metrics" :key="metric.key" class="stat-card metric-card">
          <span class="stat-icon" :class="metric.tone">
            <el-icon><component :is="metric.icon" /></el-icon>
          </span>
          <div class="stat-meta">
            <div class="label">{{ metric.label }}</div>
            <div class="value">{{ metric.value }}</div>
            <div class="foot">{{ metric.foot }}</div>
          </div>
        </div>
      </div>

      <section class="kp-card pad trend-card">
        <div class="kp-card-title">
          <h3>访问趋势</h3>
          <span class="hint">柱高按区间内单日最高浏览量归一 · 悬停查看明细</span>
        </div>

        <el-empty
          v-if="!trend.length"
          description="所选区间内还没有访问数据"
          :image-size="72"
        />
        <template v-else>
          <div
            v-loading="loading"
            class="trend-chart"
            :style="{ '--cols': String(trend.length) }"
            role="img"
            aria-label="按天浏览趋势"
          >
            <div
              v-for="point in trend"
              :key="point.date"
              class="trend-col"
              :title="`${point.date} · 浏览 ${fmt(point.views)} / 访客 ${fmt(point.visitors)}`"
            >
              <div class="trend-bar" :style="{ height: barHeight(point) }"></div>
            </div>
          </div>
          <div class="trend-axis" :style="{ '--cols': String(trend.length) }">
            <span
              v-for="(point, index) in trend"
              v-show="index % 5 === 0"
              :key="point.date"
              :style="{ gridColumn: `${index + 1} / span ${labelSpan(index)}` }"
            >{{ shortDate(point.date) }}</span>
          </div>
          <p class="chart-note">横轴每 5 天一个标签；空白天没有访问记录。</p>
        </template>
      </section>

      <div class="analytics-grid">
        <section class="kp-card pad">
          <div class="kp-card-title">
            <h3>热门内容</h3>
            <span class="hint">按浏览量降序 · Top 10</span>
          </div>
          <div class="table-scroll">
            <el-table :data="topRows" style="width: 100%; min-width: 460px">
              <el-table-column label="标题" min-width="240">
                <template #default="{ row }">
                  <!-- 目标地址即 /admin/content/{id}（router base 为 /admin/） -->
                  <router-link v-if="row.id" class="top-link" :to="`/content/${row.id}`">
                    {{ row.title || '（无标题）' }}
                  </router-link>
                  <span v-else>{{ row.title || '（无标题）' }}</span>
                </template>
              </el-table-column>
              <el-table-column label="浏览量" width="110" align="right">
                <template #default="{ row }">
                  <span class="view-count">{{ fmt(row.views) }}</span>
                </template>
              </el-table-column>
              <template #empty>
                <el-empty description="所选区间内还没有内容访问" :image-size="64" />
              </template>
            </el-table>
          </div>
        </section>

        <section class="kp-card pad">
          <div class="kp-card-title">
            <h3>访问来源</h3>
            <span class="hint">前 8 个 · 条形为占比</span>
          </div>
          <div v-if="sources.length" class="source-list">
            <div v-for="item in sources" :key="item.source || 'direct'" class="source-row">
              <div class="source-top">
                <span class="source-name" :title="item.source || '直接访问'">
                  {{ item.source || '直接访问' }}
                </span>
                <span class="source-views">{{ fmt(item.views) }}</span>
              </div>
              <div class="source-track">
                <div class="source-fill" :style="{ width: sourcePercent(item) }"></div>
              </div>
            </div>
          </div>
          <el-empty v-else description="所选区间内还没有来源数据" :image-size="64" />
        </section>
      </div>
    </template>
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import PageHeader from '../components/PageHeader.vue'
import api from '../api'

const DAY_OPTIONS = [7, 30, 90]

const days = ref(30)
const report = ref(null)
const loading = ref(false)
const error = ref('')

/** 只采用最后一次请求的结果，避免快速切换区间时旧响应覆盖新数据。 */
let seq = 0

const fmt = (value) => (Number(value) || 0).toLocaleString('zh-CN')

const summary = computed(() => (report.value && report.value.summary) || {})

const metrics = computed(() => [
  {
    key: 'views',
    label: '浏览量',
    value: fmt(summary.value.views),
    icon: 'View',
    tone: 'indigo',
    foot: '区间内浏览总量'
  },
  {
    key: 'visitors',
    label: '访客数',
    value: fmt(summary.value.visitors),
    icon: 'User',
    tone: 'purple',
    foot: '按天去重后累计'
  },
  {
    key: 'comments',
    label: '评论数',
    value: fmt(summary.value.comments),
    icon: 'ChatDotRound',
    tone: 'amber',
    foot: '区间内新增评论'
  },
  {
    key: 'content',
    label: '内容数',
    value: fmt(summary.value.content),
    icon: 'Document',
    tone: 'emerald',
    foot: '区间内新增内容'
  }
])

const trend = computed(() =>
  ((report.value && report.value.trend) || []).filter((point) => point && point.date)
)

const trendMax = computed(() =>
  Math.max(1, ...trend.value.map((point) => Number(point.views) || 0))
)

const topRows = computed(() =>
  [...((report.value && report.value.top) || [])]
    .filter((row) => row)
    .sort((a, b) => (Number(b.views) || 0) - (Number(a.views) || 0))
    .slice(0, 10)
)

const sources = computed(() =>
  [...((report.value && report.value.sources) || [])]
    .filter((row) => row)
    .sort((a, b) => (Number(b.views) || 0) - (Number(a.views) || 0))
    .slice(0, 8)
)

const sourceMax = computed(() =>
  Math.max(1, ...sources.value.map((item) => Number(item.views) || 0))
)

const rangeText = computed(() => {
  const data = report.value
  if (!data || !data.from || !data.to) return ''
  return `${data.from} 至 ${data.to}`
})

/** 高度按区间内单日最高浏览量归一；非零数据至少保留 3% 以便看见。 */
function barHeight(point) {
  const views = Number(point.views) || 0
  if (!views) return '0%'
  return `${Math.max(3, Math.round((views / trendMax.value) * 100))}%`
}

/** 日期标签跨 5 列（与每 5 天一个标签一致），末尾不足 5 列时收窄。 */
function labelSpan(index) {
  return Math.min(5, trend.value.length - index)
}

function shortDate(date) {
  const text = String(date || '')
  return text.length >= 10 ? text.slice(5) : text
}

function sourcePercent(item) {
  const views = Number(item.views) || 0
  if (!views) return '0%'
  return `${Math.max(2, Math.round((views / sourceMax.value) * 100))}%`
}

async function load() {
  const current = ++seq
  loading.value = true
  error.value = ''
  try {
    const data = await api.get(`/stats/report?days=${days.value}`, { silent: true })
    if (current !== seq) return
    if (!data) throw new Error('统计数据为空')
    report.value = data
  } catch (err) {
    if (current !== seq) return
    // 保留上一次成功的数据：首次失败走整页错误面板，刷新失败走内联提示。
    error.value = (err && err.message) || '统计报表加载失败，请稍后重试'
    ElMessage.error(error.value)
  } finally {
    if (current === seq) loading.value = false
  }
}

/** 后端返回 text/csv 附件，Cookie 鉴权；直接打开链接即触发下载。 */
function exportCsv() {
  window.open('/api/v1/stats/export?days=' + days.value)
}

onMounted(load)
</script>

<style scoped>
.analytics-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
  padding: 12px 16px;
  margin-bottom: 16px;
}

.toolbar-left {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.toolbar-label {
  font-size: 11.5px;
  color: var(--kp-muted);
}

.range-text {
  font-size: 11.5px;
  color: var(--kp-muted);
  font-variant-numeric: tabular-nums;
}

.toolbar-hint {
  font-size: 11px;
  color: var(--kp-muted);
  opacity: 0.85;
}

/* ---------- 指标卡 ---------- */

.analytics-stats {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 16px;
  margin-bottom: 16px;
}

.metric-card {
  padding: 18px;
}

.metric-card .stat-meta {
  min-width: 0;
}

.metric-card .stat-meta .value {
  font-size: 24px;
  letter-spacing: -0.02em;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}

.skeleton-card {
  padding: 18px;
}

/* ---------- 趋势图 ---------- */

.trend-card {
  margin-bottom: 16px;
}

.trend-chart {
  display: grid;
  grid-template-columns: repeat(var(--cols, 1), minmax(0, 1fr));
  align-items: end;
  gap: 2px;
  height: 170px;
  padding-top: 8px;
  background-image: linear-gradient(var(--kp-line-soft) 1px, transparent 1px);
  background-size: 100% 25%;
}

.trend-col {
  height: 100%;
  min-width: 0;
  display: flex;
  align-items: flex-end;
  justify-content: center;
  cursor: default;
}

.trend-bar {
  width: 100%;
  max-width: 44px;
  min-height: 2px;
  border-radius: 4px 4px 2px 2px;
  background: linear-gradient(180deg, var(--kp-primary), var(--kp-accent));
  opacity: 0.85;
  transition: opacity 0.15s ease, filter 0.15s ease;
}

.trend-col:hover .trend-bar {
  opacity: 1;
  filter: saturate(1.15);
}

.trend-axis {
  display: grid;
  grid-template-columns: repeat(var(--cols, 1), minmax(0, 1fr));
  gap: 2px;
  margin-top: 8px;
  font-size: 10.5px;
  color: var(--kp-muted);
  font-variant-numeric: tabular-nums;
}

.trend-axis span {
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.chart-note {
  margin: 8px 0 0;
  font-size: 10.5px;
  color: var(--kp-muted);
}

/* ---------- 表格 / 来源 ---------- */

.analytics-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.35fr) minmax(0, 1fr);
  gap: 16px;
}

.table-scroll {
  overflow-x: auto;
  -webkit-overflow-scrolling: touch;
}

.top-link {
  color: var(--kp-primary);
  text-decoration: none;
  font-weight: 500;
}

.top-link:hover {
  text-decoration: underline;
}

.view-count {
  color: var(--kp-ink-soft);
  font-variant-numeric: tabular-nums;
}

.source-list {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.source-row {
  display: flex;
  flex-direction: column;
  gap: 5px;
  min-width: 0;
}

.source-top {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
  font-size: 12px;
}

.source-name {
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
  color: var(--kp-ink);
}

.source-views {
  flex: none;
  color: var(--kp-muted);
  font-variant-numeric: tabular-nums;
}

.source-track {
  height: 6px;
  border-radius: 999px;
  background: var(--kp-line-soft);
  overflow: hidden;
}

.source-fill {
  height: 100%;
  min-width: 2px;
  border-radius: 999px;
  background: var(--kp-gradient);
}

/* ---------- 错误 / 加载 ---------- */

.error-panel {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 10px;
  padding: 44px 20px;
  text-align: center;
}

.error-icon {
  font-size: 30px;
  color: var(--el-color-danger);
}

.error-panel h3 {
  margin: 0;
  font-size: 15px;
  color: var(--kp-ink);
}

.error-panel p {
  margin: 0;
  max-width: 460px;
  font-size: 12.5px;
  line-height: 1.6;
  color: var(--kp-muted);
}

.inline-error {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 12px;
  padding: 10px 14px;
  border: 1px solid rgba(239, 68, 68, 0.3);
  border-radius: 10px;
  background: rgba(239, 68, 68, 0.08);
  font-size: 12.5px;
  color: var(--el-color-danger);
}

/* ---------- 响应式 ---------- */

@media (max-width: 1100px) {
  .analytics-grid {
    grid-template-columns: minmax(0, 1fr);
  }
}

@media (max-width: 720px) {
  .analytics-stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 10px;
  }

  .metric-card {
    padding: 14px;
    gap: 11px;
  }

  .metric-card .stat-meta .value {
    font-size: 19px;
  }

  .analytics-toolbar {
    padding: 10px 12px;
  }

  .toolbar-hint {
    display: none;
  }

  .trend-chart {
    height: 130px;
    gap: 1px;
  }

  .trend-axis {
    gap: 1px;
    font-size: 10px;
  }
}
</style>
