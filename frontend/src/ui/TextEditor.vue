<script setup lang="ts">
import { computed, nextTick, ref } from "vue";
import Icon from "./Icon.vue";

const props = defineProps<{
  title: string; label?: string; placeholder?: string; help?: string; rows?: number;
  maxlength?: number; code?: boolean; invalid?: boolean; readonly?: boolean;
}>();
const value = defineModel<string>();
const editor = ref<HTMLTextAreaElement>();
const expanded = ref(false);
const screen = ref<HTMLDialogElement>();
const target = ref<HTMLElement>();
const top = ref(0);
const length = computed(() => value.value?.length || 0);
const count = computed(() => {
  if (!props.code) return 0;
  const text = value.value || "";
  let n = 1;
  for (let i = 0; i < text.length; i++) if (text.charCodeAt(i) === 10) n++;
  return n;
});
// 只排版当前屏幕附近的行号，避免长配置为每一行生成节点。
const start = computed(() => Math.floor(top.value / 22));
const gutter = computed(() => Array.from({ length: Math.min(220, count.value - start.value) },
  (_, i) => i + start.value + 1).join("\n"));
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
  top.value = area.scrollTop;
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
      <div class="editing-area" :class="{ numbered: code }" :style="{ '--digits': Math.max(2, String(count).length) }">
        <div v-if="code" class="gutter" aria-hidden="true">
          <pre :style="{ transform: 'translateY(-' + top % 22 + 'px)' }">{{ gutter }}</pre>
        </div>
        <textarea ref="editor" v-model="value" :rows="rows || 3" :maxlength="maxlength" :readonly="readonly"
          :aria-label="label || title" :aria-invalid="invalid || undefined" :placeholder="placeholder"
          :wrap="code ? 'off' : 'soft'" :spellcheck="!code" :autocapitalize="code ? 'off' : undefined"
          @scroll="top = editor!.scrollTop" @keydown.ctrl.enter.prevent="expanded && toggle(false)"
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
.numbered { --offset: calc(24px + var(--digits) * 1ch); }
.gutter, .gutter pre, .numbered textarea { font: 400 14px/22px var(--mono), var(--chinese); }
.numbered textarea { tab-size: 2; padding: 12px 16px 12px calc(var(--offset) + 14px); min-height: 132px; white-space: pre; }
.gutter {
  position: absolute; inset: 1px auto 1px 1px; width: var(--offset); overflow: hidden;
  pointer-events: none; color: var(--muted); text-align: right; border-right: 1px solid var(--line);
}
.gutter pre { margin: 0; padding: 12px 10px 0 0; }
dialog.editor-screen {
  margin: 0; width: 100vw; height: 100dvh; max-height: none; background: var(--sheet);
  border: none; border-radius: 0; padding: env(safe-area-inset-top) 0 env(safe-area-inset-bottom);
}
.editor-screen[open] { display: flex; flex-direction: column; }
.editor-screen .editor-title, .editor-note { padding: 12px clamp(16px, 3vw, 54px); background: var(--surface); }
.editor-screen .editor-title { border-bottom: 1px solid var(--line); }
.editor-screen h2 { font-size: 16px; }
.editor-body { flex: 1; min-height: 0; display: grid; grid-template: minmax(0, 1fr) / minmax(0, 1fr); }
.editor-body textarea { background: var(--sheet); resize: none; height: 100%; border: 1px solid transparent; border-radius: 0; }
.editor-body textarea:focus-visible { outline: none; box-shadow: none; }
.editor-body .editing-area:not(.numbered) textarea { padding: clamp(18px, 4vw, 64px) max(18px, (100vw - 780px) / 2); font-size: 18px; line-height: 1.8; }
.editor-note { border-top: 1px solid var(--line); }
.editor-note kbd { margin-left: auto; }
@media (max-width: 680px) {
  .editor-title .icon-button { min-height: 42px; width: 42px; margin-block: -4px; }
  .gutter, .gutter pre, .numbered textarea { font-size: 16px; }
  .editor-screen .editor-title small, .editor-note kbd { display: none; }
}
</style>
