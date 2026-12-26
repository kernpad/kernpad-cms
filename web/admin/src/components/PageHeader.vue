<template>
  <div class="page-head">
    <div>
      <h1>{{ title }}</h1>
      <p v-if="description" class="sub">{{ description }}</p>
    </div>
    <div v-if="$slots.default" class="actions">
      <slot />
    </div>
  </div>
</template>

<script setup>
defineProps({
  title: { type: String, required: true },
  description: { type: String, default: '' }
})
</script>
