<script setup lang="ts">
import { computed } from "vue";
const props = defineProps<{ ids: string[]; disabled?: boolean }>();
const selected = defineModel<Set<string>>({ required: true });
const checked = computed(() => props.ids.filter((id) => selected.value.has(id)).length);
function toggle() {
  const next = new Set(selected.value);
  for (const id of props.ids) {
    if (checked.value === props.ids.length) next.delete(id);
    else next.add(id);
  }
  selected.value = next;
}
</script>

<template>
  <div class="selection-bar">
    <label>
      <input
        class="select-row"
        type="checkbox"
        :checked="!!ids.length && checked === ids.length"
        :indeterminate="!!checked && checked < ids.length"
        :disabled="disabled || !ids.length"
        @change="toggle"
      />
      全选 {{ ids.length }} 项
    </label>
    <template v-if="selected.size">
      <span role="status">已选 {{ selected.size }}</span>
      <slot />
      <button class="text-button muted" :disabled="disabled" @click="selected = new Set()">取消选择</button>
    </template>
  </div>
</template>
