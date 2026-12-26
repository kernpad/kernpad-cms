<template>
  <div>
    <PageHeader :title="t('page.dashboard.title')" :description="t('page.dashboard.subtitle')">
      <el-button @click="load">
        <el-icon><Refresh /></el-icon>{{ t('common.refresh') }}</el-button>
      <el-button type="primary" @click="$router.push('/content/new?type=post')">
        <el-icon><EditPen /></el-icon>{{ t('topbar.write') }}</el-button>
    </PageHeader>

    <div v-if="loading && !data" class="stat-grid">
      <div v-for="i in 4" :key="i" class="kp-card skeleton-card">
        <el-skeleton :rows="2" animated />
      </div>
    </div>

    <template v-else>
      <div class="stat-grid">
        <router-link v-for="stat in stats" :key="stat.key" :to="stat.to" class="stat-card kp-card">
          <span class="stat-icon" :class="stat.tone">
            <el-icon><component :is="stat.icon" /></el-icon>
          </span>
          <div class="stat-meta">
            <div class="label">{{ stat.label }}</div>
            <div class="value">{{ stat.value }}</div>
            <div class="foot">{{ stat.foot }}</div>
          </div>
        </router-link>
      </div>

      <section class="kp-card pad traffic-card">
        <div class="kp-card-title traffic-head">
          <div class="traffic-heading">
            <h3>{{ t('dashboard.traffic.title') }}</h3>
            <span class="hint">{{ t('dashboard.traffic.hint', { days: traffic?.days || trafficDays }) }}</span>
          </div>
          <el-radio-group v-model="trafficDays" size="small" @change="loadTraffic">
            <el-radio-button :value="7">{{ t('dashboard.traffic.days7') }}</el-radio-button>
            <el-radio-button :value="14">{{ t('dashboard.traffic.days14') }}</el-radio-button>
            <el-radio-button :value="30">{{ t('dashboard.traffic.days30') }}</el-radio-button>
          </el-radio-group>
        </div>

        <div v-if="trafficLoading && !traffic" class="traffic-skeleton">
          <el-skeleton :rows="4" animated />
        </div>
        <div v-else-if="trafficError" class="traffic-error">
          <el-icon><WarningFilled /></el-icon>
          <span>{{ t('dashboard.traffic.unavailable') }}</span>
        </div>
        <template v-else-if="traffic">
          <div class="traffic-numbers">
            <div class="traffic-number">
              <span class="tn-label">{{ t('dashboard.traffic.viewsLabel', { days: traffic.days || trafficDays }) }}</span>
              <strong>{{ num(traffic.views) }}</strong>
              <span class="tn-foot">{{ t('dashboard.traffic.viewsFoot') }}</span>
            </div>
            <div class="traffic-number">
              <span class="tn-label">{{ t('dashboard.traffic.visitors') }}</span>
              <strong>{{ num(traffic.uniques) }}</strong>
              <span class="tn-foot">{{ t('dashboard.traffic.visitorsFoot') }}</span>
            </div>
            <div class="traffic-number">
              <span class="tn-label">{{ t('dashboard.traffic.today') }}</span>
              <strong>{{ num(traffic.today) }}</strong>
              <span class="tn-foot">{{ t('dashboard.traffic.todayFoot') }}</span>
            </div>
          </div>

          <div v-if="!hasTraffic" class="traffic-empty">
            <el-icon><DataLine /></el-icon>
            <span>{{ t('dashboard.traffic.empty') }}</span>
          </div>
          <div v-else v-loading="trafficLoading" class="traffic-body">
            <div class="traffic-chart-panel">
              <div class="traffic-chart">
                <div
                  v-for="point in trafficSeries"
                  :key="point.day"
                  class="bar-col"
                  :title="t('dashboard.traffic.tooltip', { day: point.day, count: num(point.views) })"
                >
                  <div class="bar" :style="{ height: barHeight(point) }"></div>
                </div>
              </div>
              <div class="chart-axis">
                <span>{{ trafficSeries[0]?.day || '' }}</span>
                <span>{{ trafficSeries[trafficSeries.length - 1]?.day || '' }}</span>
              </div>
              <p class="chart-note">{{ t('dashboard.traffic.note') }}</p>
            </div>

            <div class="traffic-lists">
              <div class="traffic-list">
                <h4>{{ t('dashboard.traffic.topContent') }} <span>Top 5</span></h4>
                <div v-if="topContents.length" class="traffic-rows">
                  <router-link
                    v-for="(item, index) in topContents"
                    :key="`${item.id}-${index}`"
                    :to="`/content/${item.id}`"
                    class="traffic-row"
                  >
                    <span class="tr-index">{{ index + 1 }}</span>
                    <span class="tr-name" :title="item.title || t('common.untitledTitle')">
                      {{ item.title || t('common.untitledTitle') }}
                    </span>
                    <span class="tr-count">{{ num(item.views) }}</span>
                  </router-link>
                </div>
                <p v-else class="traffic-none">{{ t('dashboard.traffic.noContentData') }}</p>
              </div>

              <div class="traffic-list">
                <h4>{{ t('dashboard.traffic.topSources') }} <span>Top 5</span></h4>
                <div v-if="topRefs.length" class="traffic-rows">
                  <div v-for="(item, index) in topRefs" :key="`${item.host}-${index}`" class="traffic-row">
                    <span class="tr-index">{{ index + 1 }}</span>
                    <span class="tr-name" :title="item.host">{{ item.host || t('dashboard.traffic.direct') }}</span>
                    <span class="tr-count">{{ num(item.views) }}</span>
                  </div>
                </div>
                <p v-else class="traffic-none">{{ t('dashboard.traffic.noSourceData') }}</p>
              </div>
            </div>
          </div>
        </template>
      </section>

      <div class="dash-grid">
        <section class="kp-card pad">
          <div class="kp-card-title">
            <h3>{{ t('dashboard.recent.title') }}</h3>
            <router-link class="hint" to="/content">{{ t('dashboard.recent.all') }}</router-link>
          </div>
          <div v-if="recent.length" class="recent-list">
            <router-link
              v-for="item in recent"
              :key="item.id"
              class="recent-row"
              :to="`/content/${item.id}`"
            >
              <span class="r-main">
                <span class="r-title">{{ item.title || t('common.untitledTitle') }}</span>
                <span class="r-meta">
                  {{ item.type === 'page' ? t('dashboard.type.page') : t('dashboard.type.post') }} · {{ t('dashboard.recent.updatedAt', { time: relativeTime(item.updated_at) }) }}
                </span>
              </span>
              <span class="status-pill" :class="statusClass(item.status)">
                <span class="kp-dot"></span>{{ statusLabel(item.status) }}
              </span>
            </router-link>
          </div>
          <EmptyState
            v-else
            compact
            :title="t('dashboard.empty.title')"
            :description="t('dashboard.empty.description')"
            :action-text="t('dashboard.empty.action')"
            @action="$router.push('/content/new?type=post')"
          />
        </section>

        <section class="kp-card pad">
          <div class="kp-card-title">
            <h3>{{ t('dashboard.quick.title') }}</h3>
          </div>
          <div class="quick-grid">
            <router-link class="quick-tile" to="/content/new?type=post">
              <span class="q-icon"><el-icon><EditPen /></el-icon></span>
              <strong>{{ t('topbar.write') }}</strong>
              <span>{{ t('dashboard.quick.newPost') }}</span>
            </router-link>
            <router-link class="quick-tile" to="/media?upload=1">
              <span class="q-icon"><el-icon><Upload /></el-icon></span>
              <strong>{{ t('dashboard.quick.media') }}</strong>
              <span>{{ t('dashboard.quick.mediaDesc') }}</span>
            </router-link>
            <router-link class="quick-tile" to="/plugins/market">
              <span class="q-icon"><el-icon><Grid /></el-icon></span>
              <strong>{{ t('dashboard.quick.plugin') }}</strong>
              <span>{{ t('dashboard.quick.pluginDesc') }}</span>
            </router-link>
            <router-link class="quick-tile" to="/ops?tab=backup">
              <span class="q-icon"><el-icon><FolderOpened /></el-icon></span>
              <strong>{{ t('dashboard.quick.backup') }}</strong>
              <span>{{ t('dashboard.quick.backupDesc') }}</span>
            </router-link>
          </div>
        </section>
      </div>

      <div class="dash-grid">
        <section class="kp-card pad">
          <div class="kp-card-title">
            <h3>{{ t('dashboard.activity.title') }}</h3>
            <span class="hint">{{ t('dashboard.activity.hint') }}</span>
          </div>
          <div v-if="activity.length" class="timeline">
            <div v-for="item in activity" :key="item.id" class="timeline-item">
              <div class="t-text">
                <b>{{ actorOf(item) }}</b> {{ humanAction(item.action) }}
                <template v-if="item.object_title">「{{ item.object_title }}」</template>
              </div>
              <div class="t-time">{{ relativeTime(item.created_at) }}</div>
            </div>
          </div>
          <p v-else class="muted" style="font-size: 12.5px">{{ t('dashboard.activity.empty') }}</p>
        </section>

        <section class="kp-card pad">
          <div class="kp-card-title">
            <h3>{{ t('dashboard.health.title') }}</h3>
            <span class="status-pill published"><span class="kp-dot"></span>{{ t('dashboard.health.running') }}</span>
          </div>
          <div v-if="health" class="health-list">
            <div class="health-row">
              <span>{{ t('dashboard.health.version') }}</span>
              <b>{{ health.version || session.version || '—' }}</b>
            </div>
            <div class="health-row">
              <span>{{ t('dashboard.health.go') }}</span>
              <b>{{ health.go_version || '—' }}</b>
            </div>
            <div class="health-row">
              <span>{{ t('dashboard.health.uptime') }}</span>
              <b>{{ formatUptime(health.uptime_seconds) }}</b>
            </div>
            <div class="health-row">
              <span>{{ t('dashboard.health.db') }}</span>
              <b>{{ formatBytes(health.db_size) }}</b>
            </div>
            <div class="health-row">
              <span>{{ t('dashboard.health.media') }}</span>
              <b>{{ formatBytes(health.media_size) }}</b>
            </div>
          </div>
          <div v-else class="health-strip">
            <span class="kp-dot"></span>
            <span>{{ t('dashboard.health.ok') }}</span>
            <b>{{ session.version }}</b>
          </div>
          <div class="dash-health-foot">
            <router-link to="/ops">{{ t('dashboard.health.detail') }}</router-link>
          </div>
        </section>
      </div>
    </template>
  </div>
</template>

<script setup>
import { useI18n } from '../i18n'

const { t } = useI18n()

import { computed, onMounted, ref } from 'vue'
import PageHeader from '../components/PageHeader.vue'
import EmptyState from '../components/EmptyState.vue'
import api from '../api'
import { session } from '../session'
import {
  formatBytes,
  formatUptime,
  humanAction,
  relativeTime,
  statusClass,
  statusLabel
} from '../utils'

const loading = ref(false)
const data = ref(null)

const trafficDays = ref(14)
const traffic = ref(null)
const trafficLoading = ref(false)
const trafficError = ref(false)
let trafficSeq = 0

const trafficSeries = computed(() => (traffic.value && traffic.value.series) || [])
const trafficMax = computed(() =>
  Math.max(1, ...trafficSeries.value.map((point) => Number(point.views) || 0))
)
const hasTraffic = computed(() => !!traffic.value && Number(traffic.value.views) > 0)
const topContents = computed(() => ((traffic.value && traffic.value.top) || []).slice(0, 5))
const topRefs = computed(() => ((traffic.value && traffic.value.refs) || []).slice(0, 5))

const num = (value) => (Number(value) || 0).toLocaleString('zh-CN')

function barHeight(point) {
  const views = Number(point.views) || 0
  if (!views) return '0%'
  return `${Math.max(4, Math.round((views / trafficMax.value) * 100))}%`
}

async function loadTraffic() {
  const seq = ++trafficSeq
  trafficLoading.value = true
  trafficError.value = false
  try {
    const result = await api.get(`/stats/overview?days=${trafficDays.value}`, { silent: true })
    if (seq !== trafficSeq) return
    traffic.value = result || null
  } catch {
    if (seq !== trafficSeq) return
    traffic.value = null
    trafficError.value = true
  } finally {
    if (seq === trafficSeq) trafficLoading.value = false
  }
}

const counts = computed(() => (data.value && data.value.counts) || {})
const recent = computed(() => (data.value && data.value.recent) || [])
const activity = computed(() => (data.value && data.value.activity) || [])
const health = computed(() => data.value && data.value.health)

const stats = computed(() => [
  {
    key: 'posts',
    label: t('dashboard.stats.posts'),
    value: counts.value.posts ?? 0,
    foot: t('dashboard.stats.postsFoot', { count: counts.value.posts_published ?? 0 }),
    icon: 'Document',
    tone: 'indigo',
    to: '/content?type=post'
  },
  {
    key: 'pages',
    label: t('dashboard.stats.pages'),
    value: counts.value.pages ?? 0,
    foot: t('dashboard.stats.pagesFoot'),
    icon: 'Files',
    tone: 'purple',
    to: '/content?type=page'
  },
  {
    key: 'drafts',
    label: t('dashboard.stats.drafts'),
    value: counts.value.drafts ?? 0,
    foot: t('dashboard.stats.draftsFoot', { count: counts.value.scheduled ?? 0 }),
    icon: 'EditPen',
    tone: 'amber',
    to: '/content?status=draft'
  },
  {
    key: 'comments',
    label: t('dashboard.stats.pendingComments'),
    value: counts.value.comments_pending ?? 0,
    foot: t('dashboard.stats.pendingFoot'),
    icon: 'ChatDotRound',
    tone: 'emerald',
    to: '/comments'
  }
])

const actorOf = (item) =>
  item.user_name || item.actor || item.username || (item.user && (item.user.display_name || item.user.username)) || t('dashboard.activity.system')

async function load() {
  loading.value = true
  loadTraffic()
  try {
    data.value = await api.get('/dashboard')
  } catch {
    /* api 已提示 */
  } finally {
    loading.value = false
  }
}

onMounted(load)
</script>

<style scoped>
.dash-grid {
  display: grid;
  grid-template-columns: minmax(0, 1.35fr) minmax(0, 1fr);
  gap: 16px;
  margin-top: 16px;
}

.dash-grid + .dash-grid {
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
}

.traffic-card {
  margin-top: 16px;
}

.traffic-head {
  align-items: flex-start;
  gap: 12px;
}

.traffic-heading {
  display: flex;
  align-items: baseline;
  gap: 10px;
  flex-wrap: wrap;
}

.traffic-numbers {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 16px;
}

.traffic-number {
  display: flex;
  flex-direction: column;
  gap: 2px;
  padding: 12px 14px;
  border: 1px solid var(--kp-line-soft);
  border-radius: 11px;
  background: var(--kp-page);
}

.tn-label {
  font-size: 11.5px;
  color: var(--kp-muted);
}

.traffic-number strong {
  font-size: 24px;
  font-weight: 650;
  line-height: 1.15;
  letter-spacing: -0.02em;
  color: var(--kp-ink);
  font-variant-numeric: tabular-nums;
}

.tn-foot {
  font-size: 10.5px;
  color: var(--kp-muted);
}

.traffic-body {
  position: relative;
  display: grid;
  grid-template-columns: minmax(0, 1.55fr) minmax(0, 1fr);
  gap: 18px;
  align-items: stretch;
}

.traffic-chart-panel {
  min-width: 0;
  padding: 14px 14px 10px;
  border: 1px solid var(--kp-line-soft);
  border-radius: 12px;
  background: var(--kp-page);
}

.traffic-chart {
  display: flex;
  align-items: flex-end;
  gap: 6px;
  height: 140px;
  padding-top: 6px;
  background-image: linear-gradient(var(--kp-line-soft) 1px, transparent 1px);
  background-size: 100% 25%;
}

.bar-col {
  flex: 1;
  min-width: 0;
  height: 100%;
  display: flex;
  align-items: flex-end;
  cursor: default;
}

.bar {
  width: 100%;
  max-width: 30px;
  margin: 0 auto;
  border-radius: 4px 4px 2px 2px;
  background: linear-gradient(180deg, var(--kp-primary), var(--kp-accent));
  opacity: 0.85;
  transition: opacity 0.15s, filter 0.15s;
}

.bar-col:hover .bar {
  opacity: 1;
  filter: saturate(1.15);
}

.chart-axis {
  display: flex;
  justify-content: space-between;
  margin-top: 8px;
  font-size: 10.5px;
  color: var(--kp-muted);
  font-variant-numeric: tabular-nums;
}

.chart-note {
  margin: 8px 0 0;
  font-size: 10.5px;
  color: var(--kp-muted);
}

.traffic-lists {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
}

.traffic-list h4 {
  display: flex;
  align-items: baseline;
  gap: 6px;
  margin: 0 0 6px;
  font-size: 12px;
  color: var(--kp-ink);
}

.traffic-list h4 span {
  font-size: 10px;
  font-weight: 500;
  letter-spacing: 0.04em;
  color: var(--kp-muted);
}

.traffic-rows {
  display: flex;
  flex-direction: column;
}

.traffic-row {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
  padding: 5px 6px;
  border-radius: 7px;
  font-size: 12px;
  color: var(--kp-ink);
  text-decoration: none;
}

a.traffic-row:hover {
  background: var(--el-fill-color-light);
}

.tr-index {
  flex: none;
  width: 15px;
  text-align: right;
  font-size: 10px;
  color: var(--kp-muted);
  font-variant-numeric: tabular-nums;
}

.tr-name {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  white-space: nowrap;
  text-overflow: ellipsis;
}

.tr-count {
  flex: none;
  font-size: 11px;
  color: var(--kp-muted);
  font-variant-numeric: tabular-nums;
}

.traffic-none {
  margin: 0;
  padding: 4px 6px;
  font-size: 11.5px;
  color: var(--kp-muted);
}

.traffic-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  min-height: 120px;
  border: 1px dashed var(--kp-line);
  border-radius: 12px;
  background: var(--kp-page);
  color: var(--kp-muted);
  font-size: 12.5px;
}

.traffic-error {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 18px 2px;
  color: var(--kp-muted);
  font-size: 12.5px;
}

.traffic-skeleton {
  padding: 4px 0;
}

.health-list {
  display: flex;
  flex-direction: column;
}

.health-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 9px 0;
  border-bottom: 1px solid #f3f3f9;
  font-size: 12.5px;
  color: var(--kp-muted);
}

.health-row:last-child {
  border-bottom: none;
}

.health-row b {
  color: var(--kp-ink);
  font-weight: 600;
  font-family: var(--kp-mono);
  font-size: 11.5px;
}

.dash-health-foot {
  margin-top: 12px;
  padding-top: 12px;
  border-top: 1px solid #f3f3f9;
  font-size: 12px;
}

@media (max-width: 1100px) {
  .dash-grid,
  .dash-grid + .dash-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .traffic-body {
    grid-template-columns: minmax(0, 1fr);
  }

  .traffic-lists {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 640px) {
  .traffic-numbers {
    grid-template-columns: minmax(0, 1fr);
  }

  .traffic-lists {
    grid-template-columns: minmax(0, 1fr);
  }

  .traffic-chart {
    gap: 3px;
  }
}
</style>
