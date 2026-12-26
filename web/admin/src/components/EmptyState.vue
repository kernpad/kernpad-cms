<template>
  <div class="empty-state" :class="{ compact }">
    <svg class="empty-art" viewBox="0 0 220 160" fill="none" aria-hidden="true">
      <rect x="22" y="118" width="176" height="1.6" rx="0.8" fill="#E6E8F0" />
      <circle cx="176" cy="46" r="21" fill="#F1EEFE" />
      <circle cx="56" cy="56" r="9" fill="#EEE9FD" />
      <path d="M40 104h140" stroke="#E6E8F0" stroke-width="2" stroke-linecap="round" />
      <rect x="60" y="34" width="94" height="72" rx="12" fill="#FFFFFF" stroke="#E6E8F0" />
      <rect x="72" y="48" width="52" height="6" rx="3" fill="#DDD8FB" />
      <rect x="72" y="62" width="70" height="5" rx="2.5" fill="#EEEFF6" />
      <rect x="72" y="73" width="60" height="5" rx="2.5" fill="#EEEFF6" />
      <rect x="72" y="84" width="40" height="5" rx="2.5" fill="#EEEFF6" />
      <circle cx="151" cy="97" r="17" fill="#4F46E5" />
      <path d="M151 90v14M144 97h14" stroke="#FFFFFF" stroke-width="2.4" stroke-linecap="round" />
    </svg>
    <h3>{{ title }}</h3>
    <p v-if="description">{{ description }}</p>
    <div v-if="$slots.default || actionText" class="empty-actions">
      <slot>
        <el-button v-if="actionText" type="primary" @click="$emit('action')">{{ actionText }}</el-button>
      </slot>
    </div>
  </div>
</template>

<script setup>
defineProps({
  title: { type: String, default: '这里还没有内容' },
  description: { type: String, default: '' },
  actionText: { type: String, default: '' },
  compact: { type: Boolean, default: false }
})
defineEmits(['action'])
</script>
