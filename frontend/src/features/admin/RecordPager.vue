<script setup lang="ts">
import { computed } from "vue";
import Icon from "../../ui/Icon.vue";
const props = defineProps<{ total: number; limit: number; loading?: boolean }>();
const page = defineModel<number>({ required: true });
const pages = computed(() => Math.max(1, Math.ceil(props.total / props.limit)));
function jump(event: Event) {
  const input = event.target as HTMLInputElement;
  const n = input.valueAsNumber;
  if (Number.isInteger(n)) page.value = Math.max(1, Math.min(pages.value, n));
  input.value = String(page.value);
}
</script>

<template>
  <div class="record-pager">
    <span role="status">{{ loading ? "正在读取…" : `共 ${total} 条` }}</span>
    <template v-if="pages > 1">
      <button class="icon-button" aria-label="上一页" :disabled="page <= 1" @click="page--">
        <Icon name="back" :size="16" />
      </button>
      <input type="number" :value="page" min="1" :max="pages" aria-label="跳转页码"
        @change="jump" @keydown.enter.prevent="jump" />
      <span>/ {{ pages }}</span>
      <button class="icon-button" aria-label="下一页" :disabled="page >= pages" @click="page++">
        <Icon name="arrow" :size="16" />
      </button>
    </template>
  </div>
</template>
<style scoped>
.record-pager {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--muted);
  min-height: 36px;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
}
.record-pager > :first-child { margin-right: auto; }
.record-pager input {
  appearance: textfield;
  width: 64px;
  min-height: 34px;
  padding: 4px;
  text-align: center;
  border-color: var(--edge);
  color: var(--fg);
}
.record-pager input::-webkit-inner-spin-button,
.record-pager input::-webkit-outer-spin-button {
  -webkit-appearance: none;
  margin: 0;
}
.record-pager input:hover:not(:focus) {
  background: var(--raised);
  border-color: var(--control);
}
.record-pager input:focus { border-color: var(--muted); }
</style>
