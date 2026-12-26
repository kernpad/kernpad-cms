<template>
  <div class="page">
    <header class="page-head">
      <div>
        <h1>搜索分析</h1>
        <p class="page-sub">访客搜了什么、哪些词没有结果，按最近 {{ days }} 天统计。</p>
      </div>
      <div style="display: flex; gap: 8px">
        <el-button tag="a" :href="'/api/v1/stats/search/export?days=' + days">导出 CSV</el-button>
        <el-button :loading="loading" @click="load">刷新</el-button>
      </div>
    </header>

    <section class="kp-card">
      <div class="card-head"><span>热门搜索</span><el-tag round size="small">Top 50</el-tag></div>
      <el-table :data="report.top || []" size="small" empty-text="还没有搜索记录">
        <el-table-column prop="label" label="搜索词" min-width="220" />
        <el-table-column prop="count" label="次数" width="90" align="right" />
      </el-table>
    </section>

    <section class="kp-card" style="margin-top: 16px">
      <div class="card-head"><span>无结果搜索</span><el-tag round size="small" type="warning">值得补内容</el-tag></div>
      <el-table :data="report.zero_top || []" size="small" empty-text="没有无结果搜索，很好">
        <el-table-column prop="label" label="搜索词" min-width="220" />
        <el-table-column prop="count" label="次数" width="90" align="right" />
        <el-table-column label="操作" width="110">
          <template #default="{ row }">
            <el-button link type="primary" @click="createDraft(row.label)">建草稿</el-button>
          </template>
        </el-table-column>
      </el-table>
    </section>
  </div>
</template>

<script setup>
import { onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import api from '../api'

const days = ref(30)
const loading = ref(false)
const report = ref({ top: [], zero_top: [] })
const router = useRouter()

async function load() {
  loading.value = true
  try {
    report.value = await api.get('/stats/search', { days: days.value })
  } finally {
    loading.value = false
  }
}

async function createDraft(query) {
  try {
    const res = await api.post('/stats/search/draft', { query })
    router.push('/content/' + res.id)
  } catch (e) {
    ElMessage.error(e.message || '创建失败')
  }
}

onMounted(load)
</script>
