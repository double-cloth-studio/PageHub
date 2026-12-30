<script setup lang="ts">
import { onBeforeUnmount, ref } from "vue";
import Icon from "./Icon.vue";

type Tone = "success" | "error" | "pending";
interface Toast {
  key: string;
  title: string;
  tone: Tone;
  detail?: string;
  retry?: () => void;
}
const messages = ref<Toast[]>([]);
const timers = new Map<string, ReturnType<typeof setTimeout>>();
let serial = 0;
function pause(key: string) {
  clearTimeout(timers.get(key));
  timers.delete(key);
}
function dismiss(key: string) {
  pause(key);
  messages.value = messages.value.filter(item => item.key !== key);
}
function start(item: Toast) {
  pause(item.key);
  if (item.tone !== "pending" && !item.retry)
    timers.set(item.key, setTimeout(() => dismiss(item.key), item.tone === "error" ? 9000 : 4200));
}
function show(title: string, tone: Tone = "success", key = "notice-" + serial++, detail?: string, retry?: () => void) {
  const next = { key, title, tone, detail, retry };
  const index = messages.value.findIndex(item => item.key === key);
  if (index >= 0) messages.value[index] = next;
  else messages.value.push(next);
  while (messages.value.length > 3) dismiss(messages.value[0]!.key);
  start(next);
}
onBeforeUnmount(() => timers.forEach(clearTimeout));
defineExpose({ show, dismiss });
</script>

<template>
  <TransitionGroup name="toast" tag="aside" class="feedback" aria-label="操作通知" aria-live="polite">
    <div v-for="item in messages" :key="item.key" class="toast" :data-tone="item.tone"
      :role="item.tone === 'error' ? 'alert' : 'status'"
      @mouseenter="pause(item.key)" @mouseleave="start(item)" @focusin="pause(item.key)" @focusout="start(item)">
      <Icon :name="item.tone === 'pending' ? 'reset' : item.tone === 'error' ? 'alert' : 'check'" :size="18" />
      <div>
        <strong>{{ item.title }}</strong>
        <p v-if="item.detail">{{ item.detail }}</p>
      </div>
      <button v-if="item.retry" class="text-button" @click="dismiss(item.key); item.retry()">重试</button>
      <button type="button" class="icon-button" aria-label="关闭通知" @click="dismiss(item.key)"><Icon name="close" :size="16" /></button>
    </div>
  </TransitionGroup>
</template>

<style scoped>
.feedback {
  position: fixed;
  z-index: 16;
  bottom: calc(env(safe-area-inset-bottom) + 24px);
  right: 24px;
  width: min(376px, 100vw - 32px);
  display: grid;
  gap: 10px;
  pointer-events: none;
}
.toast {
  display: flex;
  pointer-events: auto;
  align-items: center;
  gap: 12px;
  border: 1px solid var(--edge);
  box-shadow: var(--shadow);
  background: var(--raised);
  padding: 10px 8px 10px 16px;
  border-radius: 10px;
  overflow-wrap: anywhere;
}
.toast > div { flex: 1; max-height: 20dvh; overflow-y: auto; min-width: 0; }
.toast p { font-size: 13px; color: var(--muted); margin-top: 2px; white-space: pre-line; }
.toast > svg { color: var(--success); }
.toast[data-tone="error"] > svg { color: var(--error); }
.toast[data-tone="pending"] > svg { color: var(--muted); animation: turn 1s linear infinite; }
.toast .icon-button { width: 34px; min-height: 34px; }
.toast-enter-active, .toast-leave-active, .toast-move { transition: opacity var(--ease), transform var(--panel); }
.toast-enter-from, .toast-leave-to { opacity: 0; transform: translateY(8px); }
@media (max-width: 960px) {
  .feedback { top: calc(12px + env(safe-area-inset-top)); bottom: auto; right: 16px; }
}
</style>
