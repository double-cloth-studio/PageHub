<script setup lang="ts">
import { onMounted, ref } from "vue";
import { appendPixelHeart } from "./effects";

const icon = ref<HTMLElement>();
onMounted(() => {
  appendPixelHeart(icon.value!, "left");
  appendPixelHeart(icon.value!, "right");
});
</script>

<template>
  <span ref="icon" class="broken-heart" aria-hidden="true"></span>
</template>
