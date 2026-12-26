<template>
  <div class="kp-forbidden">
    <EmptyState
      title="没有访问权限"
      :description="`当前账号缺少 ${perm || '所需'} 权限。如需访问，请联系站点管理员调整角色。`"
    >
      <el-button type="primary" plain @click="$router.replace('/')">返回仪表盘</el-button>
    </EmptyState>
  </div>
</template>

<script setup>
import EmptyState from './EmptyState.vue'
defineProps({
  perm: { type: String, default: '' }
})
</script>
