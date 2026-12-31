<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import Icon from "./Icon.vue";
import { highlightCode, type CodeLanguage } from "./code-highlight";

const props = defineProps<{
  title: string; label?: string; placeholder?: string; help?: string; rows?: number;
  maxlength?: number; code?: CodeLanguage; invalid?: boolean; readonly?: boolean;
}>();
const value = defineModel<string>();
const editor = ref<HTMLTextAreaElement>();
const expanded = ref(false);
const screen = ref<HTMLDialogElement>();
const target = ref<HTMLElement>();
const top = ref(0);
const left = ref(0);
const height = ref(0);
const width = ref(0);
const composing = ref(false);
const length = computed(() => value.value?.length || 0);
const count = computed(() => {
  if (!props.code) return 0;
  const text = value.value || "";
  let n = 1;
  for (let i = 0; i < text.length; i++) if (text.charCodeAt(i) === 10) n++;
  return n;
});
// 行号和高亮共用可见行范围，上方多留一行以覆盖内边距。
const start = computed(() => Math.max(0, Math.floor(top.value / 22) - 1));
const offset = computed(() => start.value * 22 - top.value);
const visible = computed(() => Math.ceil(height.value / 22) + 2);
const gutter = computed(() => Array.from({ length: Math.min(visible.value, count.value - start.value) },
  (_, i) => i + start.value + 1).join("\n"));
const tokens = computed(() => {
  if (!props.code || !value.value || composing.value) return;
  return highlightCode(value.value, props.code, start.value, visible.value);
});
function syncScroll() {
  const area = editor.value!;
  top.value = area.scrollTop;
  left.value = area.scrollLeft;
}
function measure() {
  const area = editor.value!;
  height.value = area.clientHeight;
  width.value = area.clientWidth;
  syncScroll();
}
let observer: ResizeObserver | undefined;
onMounted(() => {
  if (!props.code) return;
  observer = new ResizeObserver(measure);
  observer.observe(editor.value!);
  measure();
});
onBeforeUnmount(() => observer?.disconnect());

async function toggle(open: boolean) {
  const area = editor.value!;
  const { selectionStart, selectionEnd, scrollTop, scrollLeft } = area;
  if (open) screen.value?.showModal();
  else screen.value?.close();
  expanded.value = open;
  await nextTick();
  area.focus({ preventScroll: true });
  area.setSelectionRange(selectionStart, selectionEnd);
  area.scrollTo(scrollLeft, scrollTop);
  measure();
}
</script>

<template>
  <div class="text-editor">
    <div class="editor-title">
      <span>{{ title }}</span>
      <small v-if="maxlength">{{ length }} / {{ maxlength }}</small>
      <small v-if="help">{{ help }}</small>
      <button type="button" class="icon-button" :aria-label="'全屏编辑' + title" title="全屏编辑" @click="toggle(true)">
        <Icon name="expand" :size="16" />
      </button>
    </div>
    <Teleport to="body">
      <dialog ref="screen" class="editor-screen" :aria-label="title" @cancel.prevent="toggle(false)">
        <div class="editor-title">
          <Icon :name="code ? 'code' : 'edit'" :size="18" />
          <h2>{{ title }}</h2>
          <small v-if="code">{{ count.toLocaleString() }} 行</small>
          <small v-else>{{ length }} {{ maxlength ? '/ ' + maxlength : '' }} 字符</small>
          <button type="button" class="button" @click="toggle(false)">
            <Icon name="shrink" :size="16" />退出全屏
          </button>
        </div>
        <div ref="target" class="editor-body"></div>
        <div class="editor-note"><span>{{ help || "内容与原输入框同步" }}</span><kbd>Esc</kbd></div>
      </dialog>
    </Teleport>
    <Teleport :to="target || 'body'" :disabled="!expanded">
      <div class="editing-area" :class="{ numbered: code, highlighted: tokens }"
        :style="{ '--digits': Math.max(2, String(count).length) }">
        <div v-if="code" class="gutter" aria-hidden="true">
          <pre :style="{ transform: 'translateY(' + offset + 'px)' }">{{ gutter }}</pre>
        </div>
        <div v-if="tokens" class="syntax" aria-hidden="true" :style="{ width: width + 'px', height: height + 'px' }">
          <pre :style="{ transform: 'translate(' + -left + 'px,' + offset + 'px)' }"><span
            v-for="(token, i) in tokens" :key="i" :class="token.kind">{{ token.text }}</span></pre>
        </div>
        <textarea ref="editor" v-model="value" :rows="rows || 3" :maxlength="maxlength" :readonly="readonly"
          :aria-label="label || title" :aria-invalid="invalid || undefined" :placeholder="placeholder"
          :wrap="code ? 'off' : 'soft'" :spellcheck="!code" :autocapitalize="code ? 'off' : undefined"
          @compositionstart="composing = true" @compositionend="composing = false"
          @scroll="syncScroll" @keydown.ctrl.enter.prevent="expanded && toggle(false)"
        />
      </div>
    </Teleport>
  </div>
</template>

<style scoped>
.text-editor { display: grid; min-width: 0; align-content: start; gap: 6px; }
.editor-title, .editor-note { display: flex; align-items: center; gap: 10px; font-size: 13px; }
.editor-title > span { flex-shrink: 0; }
.editor-title small, .editor-note { color: var(--muted); font-size: 12px; font-weight: 400; }
.editor-title button { margin-left: auto; flex: none; }
.editor-title .icon-button { min-height: 30px; width: 32px; margin-right: -6px; margin-block: -5px; }
.editing-area { position: relative; display: grid; min-width: 0; min-height: 0; }
.editing-area textarea { min-width: 0; width: 100%; }
.numbered, .numbered pre, .numbered textarea {
  font: 400 14px/22px var(--mono), var(--chinese); tab-size: 2; white-space: pre;
}
.numbered {
  grid-template: minmax(0, 1fr) / calc(24px + var(--digits) * 1ch) minmax(0, 1fr);
  border: 1px solid var(--edge); border-radius: var(--radius); background: var(--sheet);
  transition: border-color var(--ease);
}
.numbered:hover { border-color: var(--control); }
.numbered:focus-within { border-color: var(--muted); }
.numbered:has([aria-invalid="true"]) { border-color: var(--error); }
.editor-body .numbered { border-color: transparent; border-radius: 0; box-shadow: none; }
.gutter, .syntax { overflow: hidden; pointer-events: none; user-select: none; }
.gutter {
  position: relative; grid-area: 1 / 1; border-right: 1px solid var(--line);
  color: var(--muted); text-align: right;
}
.numbered pre { margin: 0; padding-top: 12px; }
.gutter pre { position: absolute; right: 10px; }
.syntax { position: absolute; grid-area: 1 / 2; }
.syntax pre { padding-left: 14px; }
.syntax .key { color: #84caff; }
.syntax .string { color: var(--success); }
.syntax .number { color: var(--warning); }
.syntax .literal, .syntax .anchor, .syntax .keyword { color: #d4adff; }
.syntax .variable { color: #79dacf; }
.syntax .comment { color: var(--muted); }
/* 原生输入框保留光标、选区和撤销栈，输入法组词及强制配色时直接显示原文。 */
.editing-area.numbered textarea[wrap="off"] {
  position: relative; grid-area: 1 / 2; padding: 12px 16px 12px 14px; min-height: 130px;
  border: none; border-radius: 0; outline: none; box-shadow: none; background: transparent;
  transition: none; caret-color: var(--fg);
}
.editing-area.numbered.highlighted textarea { color: transparent; }
@media (forced-colors: active) {
  .syntax { display: none; }
  .editing-area.numbered.highlighted textarea { color: CanvasText; }
  .numbered:focus-within { outline: 2px solid Highlight; }
}
dialog.editor-screen {
  margin: 0; width: 100vw; height: 100dvh; max-height: none; background: var(--sheet);
  border: none; border-radius: 0; padding: env(safe-area-inset-top) 0 env(safe-area-inset-bottom);
}
.editor-screen[open] { display: flex; flex-direction: column; }
.editor-screen .editor-title, .editor-note { padding: 12px clamp(16px, 3vw, 54px); background: var(--surface); }
.editor-screen .editor-title { border-bottom: 1px solid var(--line); }
.editor-screen h2 { font-size: 16px; }
.editor-body { flex: 1; min-height: 0; display: grid; grid-template: minmax(0, 1fr) / minmax(0, 1fr); }
/* 全屏时覆盖手动拖动写入的行内高度，返回表单后继续沿用原尺寸。 */
.editor-body textarea { background: var(--sheet); resize: none; height: 100% !important; border: 1px solid transparent; border-radius: 0; }
.editor-body textarea:focus-visible { outline: none; box-shadow: none; }
.editor-body .editing-area:not(.numbered) textarea { padding: clamp(18px, 4vw, 64px) max(18px, (100vw - 780px) / 2); font-size: 18px; line-height: 1.8; }
.editor-note { border-top: 1px solid var(--line); }
.editor-note kbd { margin-left: auto; }
@media (max-width: 680px) {
  .editor-title .icon-button { min-height: 42px; width: 42px; margin-block: -4px; }
  .numbered, .numbered pre, .numbered textarea { font-size: 16px; }
  .editor-screen .editor-title small, .editor-note kbd { display: none; }
}
</style>
