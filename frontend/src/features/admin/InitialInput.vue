<script setup lang="ts">
import { computed, ref, watch } from "vue";
import Icon from "../../ui/Icon.vue";
import SelectMenu from "../../ui/SelectMenu.vue";

defineProps<{ pending: boolean }>();
const lines = defineModel<string[]>({ required: true });
const choices = [
  { value: "username", title: "初始用户名", icon: "edit" },
  { value: "password", title: "初始密码", icon: "key" },
  { value: "repeat", title: "重复密码", icon: "lock" },
  { value: "answer", title: "其他回答", icon: "tasks" },
  { value: "enter", title: "直接回车", icon: "arrow" },
];
let number = 0;
const rows = ref<{ key: number; kind: string }[]>([]);
const bytes = computed(() => new TextEncoder().encode(lines.value.join("\n")).length + 1);
function add(kind: string) {
  rows.value.push({ key: ++number, kind });
  lines.value.push("");
}
function remove(index: number) {
  rows.value.splice(index, 1);
  lines.value.splice(index, 1);
}
function change(index: number, kind: string) {
  rows.value[index]!.kind = kind;
  lines.value[index] = "";
}
function previousPassword(index: number) {
  const n = rows.value.slice(0, index).map(row => row.kind).lastIndexOf("password");
  return n < 0 ? "" : lines.value[n] ?? "";
}
watch([rows, lines], () => {
  rows.value.forEach((row, i) => {
    if (row.kind === "repeat") lines.value[i] = previousPassword(i);
  });
}, { deep: true });
watch(lines, (value) => { if (!value.length) rows.value = []; });
const problem = computed(() => {
  if (bytes.value > 4096) return "回答合计不能超过 4096 字节";
  for (const [i, row] of rows.value.entries()) {
    if (row.kind === "repeat" && !previousPassword(i)) return "重复密码前需先设置初始密码";
    if (row.kind !== "enter" && !lines.value[i]) return "请补全回答，空行请选“直接回车”";
  }
});
defineExpose({ problem });
</script>

<template>
  <section class="initial-input">
    <button type="button" :aria-expanded="!!rows.length" :disabled="pending"
      @click="rows.length ? (lines = []) : (add('username'), add('password'))">
      <Icon name="terminal" :size="18" />首次启动输入
      <span>{{ rows.length ? '取消输入' : '选填' }}</span>
      <Icon :name="rows.length ? 'up' : 'down'" :size="16" />
    </button>
    <div v-if="rows.length" class="answers">
      <p>按提问顺序填写，每行以回车结束。只发送给新建 Web 容器的标准输入。</p>
      <div v-for="(row, i) in rows" :key="row.key" class="answer">
        <code>{{ i + 1 }}</code>
        <SelectMenu :label="'第 ' + (i + 1) + ' 行用途'" :model-value="row.kind" :options="choices"
          :disabled="pending" @update:model-value="change(i, $event)" />
        <span v-if="row.kind === 'repeat'">沿用上方密码</span>
        <span v-else-if="row.kind === 'enter'">发送空行</span>
        <input v-else v-model="lines[i]" :type="row.kind === 'username' ? 'text' : 'password'"
          :disabled="pending" :aria-label="'第 ' + (i + 1) + ' 行回答'" :placeholder="row.kind === 'username' ? '输入用户名' : '输入内容'"
          autocomplete="off" autocapitalize="off" spellcheck="false" />
        <button class="icon-button" type="button" :disabled="pending" :aria-label="'删除第 ' + (i + 1) + ' 行'" @click="remove(i)">
          <Icon name="close" :size="16" />
        </button>
      </div>
      <button class="text-button" type="button" :disabled="pending || rows.length >= 16" @click="add('answer')">
        <Icon name="plus" :size="15" />添加一行
      </button>
      <small :class="{ error: problem }">{{ problem || '提交或返回后清空。请确认应用可信，且不会将回答写入日志。' }}</small>
    </div>
  </section>
</template>

<style scoped>
.initial-input { border-block: 1px solid var(--line); margin: 16px 0; }
.initial-input > button, .answer { display: flex; align-items: center; gap: 9px; }
.initial-input > button { font-size: 14px; width: 100%; padding: 13px 0; }
.initial-input > button span { margin-left: auto; }
.initial-input > button:hover, .answers .text-button { color: var(--strong); }
.initial-input span, .answers p, .answers code, .answers small:not(.error) { color: var(--muted); }
.answers { font-size: 13px; padding-bottom: 14px; }
.answers small { display: block; font-size: 12px; }
.answer { margin-top: 8px; }
.answer code { width: 18px; text-align: center; }
.answer .select-field { width: 154px; flex-shrink: 0; }
.answer :is(span,input) { flex: 1; min-width: 0; }
.answer .icon-button { margin-right: -6px; }
.answers .text-button { margin-left: -9px; }
@media (max-width: 550px) {
  .answer { display: grid; grid-template-columns: 18px minmax(0,1fr) 36px; gap: 6px; }
  .answer .select-field { width: 100%; }
  .answer :is(span,input) { grid-area: 2/2/3/4; }
}
</style>
