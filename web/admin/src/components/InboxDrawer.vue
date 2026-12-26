<template>
  <el-drawer
    :model-value="modelValue"
    size="420px"
    class="inbox-drawer"
    :title="t('hub.inbox.title')"
    @update:model-value="$emit('update:modelValue', $event)"
  >
    <div class="inbox-body">
      <div class="inbox-summary">
        <button type="button" class="inbox-stat" @click="go('/community?section=comments')">
          <strong>{{ counts.comments_pending ?? 0 }}</strong>
          <span>{{ t('hub.inbox.comments') }}</span>
        </button>
        <button type="button" class="inbox-stat" @click="go('/community?section=review')">
          <strong>{{ reviewTotal }}</strong>
          <span>{{ t('hub.inbox.review') }}</span>
        </button>
        <button type="button" class="inbox-stat" @click="go('/content?section=posts&status=draft')">
          <strong>{{ counts.drafts ?? 0 }}</strong>
          <span>{{ t('hub.inbox.drafts') }}</span>
        </button>
      </div>

      <div class="inbox-section">
        <div class="inbox-section-head">
          <strong>{{ t('hub.inbox.pendingReview') }}</strong>
          <router-link to="/community?section=review" @click="close">{{ t('hub.inbox.reviewLink') }} →</router-link>
        </div>
        <div v-if="loading" class="inbox-empty">…</div>
        <div v-else-if="!reviewItems.length" class="inbox-empty">{{ t('hub.inbox.empty') }}</div>
        <template v-else>
          <div v-for="item in reviewItems" :key="item.content_id" class="inbox-review-item">
            <div class="inbox-review-main">
              <strong>{{ item.title || t('common.untitledTitle') }}</strong>
              <span>{{ item.author_name || item.author_id || '—' }} · {{ fmt(item.requested_at) }}</span>
            </div>
            <el-button
              v-if="canApprove"
              size="small"
              type="primary"
              plain
              :loading="busyId === item.content_id"
              @click="approve(item)"
            >{{ t('hub.inbox.approve') }}</el-button>
          </div>
        </template>
      </div>

    </div>
  </el-drawer>
</template>

<script setup>
import { computed, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import api from '../api'
import { can } from '../session'
import { useI18n } from '../i18n'
import { formatDate } from '../utils'

const props = defineProps({
  modelValue: { type: Boolean, default: false }
})
const emit = defineEmits(['update:modelValue', 'changed'])

const { t } = useI18n()
const router = useRouter()

const loading = ref(false)
const busyId = ref('')
const counts = ref({})
const reviewItems = ref([])
const reviewTotal = ref(0)
const canApprove = computed(() => can('content:approve'))

function fmt(value) {
  const s = formatDate(value)
  return s ? s.slice(0, 16) : '—'
}

function close() {
  emit('update:modelValue', false)
}

function go(path) {
  close()
  router.push(path)
}

async function load() {
  loading.value = true
  try {
    const [dash, review] = await Promise.allSettled([
      api.get('/dashboard', { silent: true }),
      canApprove.value ? api.get('/content/review?limit=5', { silent: true }) : Promise.resolve(null)
    ])
    if (dash.status === 'fulfilled' && dash.value) {
      counts.value = dash.value.counts || {}
    }
    if (review.status === 'fulfilled' && review.value) {
      reviewItems.value = review.value.items || []
      reviewTotal.value = review.value.total ?? reviewItems.value.length
    }
  } catch (e) {
    ElMessage.error(t('hub.inbox.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function approve(item) {
  busyId.value = item.content_id
  try {
    await api.post(`/content/${item.content_id}/approve`)
    ElMessage.success(t('hub.inbox.approve') + ' ✓')
    await load()
    emit('changed')
  } catch (e) {
    ElMessage.error(e?.message || t('hub.inbox.loadFailed'))
  } finally {
    busyId.value = ''
  }
}

watch(
  () => props.modelValue,
  (open) => {
    if (open) load()
  },
  { immediate: true }
)
</script>
