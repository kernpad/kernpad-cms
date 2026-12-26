<template>
  <div class="md-preview">
    <div v-if="!source" class="kp-md-placeholder">
      <el-icon><Document /></el-icon>
      <p>左侧输入 Markdown，这里会实时渲染预览。</p>
    </div>
    <div v-else class="md-body" v-html="html"></div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { renderMarkdown } from '../utils'

const props = defineProps({
  source: { type: String, default: '' }
})
const html = computed(() => renderMarkdown(props.source))
</script>
