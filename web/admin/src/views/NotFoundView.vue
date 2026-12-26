<template>
  <div class="notfound-wrap">
    <div class="notfound-code">404</div>
    <EmptyState
      :title="t('page.notFound.title')"
      :description="t('page.notFound.subtitle')"
    >
      <el-button type="primary" @click="$router.replace('/')">{{ t('page.notFound.backHome') }}</el-button>
      <el-button @click="$router.back()">{{ t('page.notFound.backPrev') }}</el-button>
    </EmptyState>
  </div>
</template>

<script setup>
import EmptyState from '../components/EmptyState.vue'
import { useI18n } from '../i18n'

const { t } = useI18n()
</script>

<style scoped>
.notfound-wrap {
  padding-top: 6vh;
  text-align: center;
}

.notfound-code {
  font-size: 92px;
  line-height: 1;
  font-weight: 800;
  letter-spacing: -0.05em;
  background: linear-gradient(120deg, #4f46e5, #a855f7);
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
  opacity: 0.9;
}
</style>
