<script setup lang="ts">
import Icon from "../../ui/Icon.vue";
import { computed } from "vue";
const props = defineProps<{ ids: string[]; disabled?: boolean; paged?: boolean }>();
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
  <div class="selection-bar" :class="{ picking: selected.size }">
    <label>
      <input
        class="select-row"
        type="checkbox"
        :checked="!!ids.length && checked === ids.length"
        :indeterminate="!!checked && checked < ids.length"
        :disabled="disabled || !ids.length"
        @change="toggle"
      />
      {{ paged ? "全选本页" : "全选" }}<span v-if="!paged && !selected.size" class="muted">{{ ids.length }} 项</span>
    </label>
    <Teleport v-if="selected.size" to=".admin-dashboard" :disabled="!paged" defer>
      <div class="selection-actions" :class="{ floating: paged }">
      <span role="status">已选 <b>{{ selected.size }}</b> 项</span>
      <div class="batch-actions" role="group" aria-label="批量操作"><slot /></div>
      <button class="icon-button" title="取消选择" aria-label="取消选择" :disabled="disabled" @click="selected = new Set()"><Icon name="close" :size="16" /></button>
      </div>
    </Teleport>
  </div>
</template>
