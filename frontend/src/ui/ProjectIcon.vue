<script setup lang="ts">
import { ref } from "vue";

defineProps<{ src?: string }>();
const failed = ref("");
</script>

<template>
  <img
    v-if="src && failed !== src"
    :key="src"
    :src="src"
    alt=""
    width="28"
    height="28"
    @error="failed = src"
  />
  <slot v-else />
</template>

<style scoped>
img {
  display: block;
  object-fit: contain;
}
</style>
