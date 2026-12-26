<template>
  <img
    :src="src"
    :width="size"
    :height="size"
    class="kp-brand-mark"
    alt=""
    aria-hidden="true"
    draggable="false"
  />
</template>

<script setup>
defineProps({
  size: { type: [Number, String], default: 36 },
  src: { type: String, default: '/assets/brand/icon.svg' }
})
</script>

<style scoped>
.kp-brand-mark {
  display: block;
  border-radius: 22%;
  object-fit: contain;
}
</style>
