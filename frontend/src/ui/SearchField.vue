<script setup lang="ts">
import { ref } from "vue";
import Icon from "./Icon.vue";
defineProps<{ label: string; shortcut?: boolean }>();
const query = defineModel<string>({ required: true });
const input = ref<HTMLInputElement>();
function focus() {
  input.value?.focus({ preventScroll: true });
}
function clear() {
  query.value = "";
  focus();
}
defineExpose({ focus });
</script>
<template>
  <div class="search">
    <Icon name="search" :size="18" />
    <input
      ref="input"
      v-model="query"
      type="search"
      maxlength="200"
      :placeholder="label"
      :aria-label="label"
      autocomplete="off"
      spellcheck="false"
    />
    <button v-if="query" class="icon-button" aria-label="清空搜索" @click="clear">
      <Icon name="close" :size="18" />
    </button>
    <kbd v-else-if="shortcut">/</kbd>
  </div>
</template>
