<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { isExample, request, sessionExpired } from "../../api/client";
import type { Job } from "../../models/app";
import Modal from "../../ui/Modal.vue";
import Icon from "../../ui/Icon.vue";
import ToastStack from "../../ui/ToastStack.vue";

const demo = isExample || import.meta.env.MODE === "ui";
const props = defineProps<{ token: string; job: Job }>();
const emit = defineEmits<{ close: []; expired: [] }>();
interface Screen { state: Job["state"]; output?: string; ready: boolean; seq: number; private?: boolean }
const screen = ref<Screen>({ state: props.job.state, ready: false, seq: 0 });
const output = ref<HTMLElement>();
const field = ref<HTMLInputElement>();
const feedback = ref<InstanceType<typeof ToastStack>>();
const controller = new AbortController();
const { signal } = controller;
const url = "/admin/api/jobs/" + encodeURIComponent(props.job.id) + "/terminal";
const hidden = ref(true);
const full = ref(false);
const sending = ref(false);
const disconnected = ref(false);
const answer = ref("");
const done = computed(() => ["error", "succeeded"].includes(screen.value.state));
const enabled = computed(() => !done.value && !disconnected.value && screen.value.ready && !sending.value);
const status = computed(() => disconnected.value ? "重新连接中" : done.value ?
  screen.value.state === "succeeded" ? "部署完成" : "部署失败" :
  screen.value.ready ? "已连接" : screen.value.state === "queued" ? "排队中" : "正在部署");
let timer: ReturnType<typeof setTimeout>;
let generation = 0;
let polling = false;
async function refresh(payload?: { line: string } | { finish: true }) {
  if (!payload && (document.hidden || polling || sending.value || done.value)) return;
  clearTimeout(timer);
  const serial = ++generation;
  polling = !payload;
  if (payload) sending.value = true;
  try {
    const next = await request<Screen>(url, props.token, payload ? "POST" : "GET", signal,
      payload && { seq: screen.value.seq, ...payload });
    if (serial !== generation || signal.aborted) return;
    const el = output.value;
    const follow = !el || el.scrollTop + el.clientHeight >= el.scrollHeight - 30;
    const focus = !screen.value.ready || !!payload;
    disconnected.value = false;
    screen.value = { ...next, output: next.output || screen.value.output };
    if (done.value) answer.value = "";
    await nextTick();
    if (follow && el) el.scrollTop = el.scrollHeight;
    if (focus && next.ready && !done.value) nextTick(() => field.value?.focus({ preventScroll: true }));
  } catch (error) {
    if (signal.aborted || serial !== generation) return;
    if (sessionExpired(error)) return emit("expired");
    disconnected.value = true;
    if (payload) feedback.value?.show("未确认送达，请核对最新提示。不会自动重发。","error","reply");
  } finally {
    if (!signal.aborted && serial === generation) {
      polling = false;
      sending.value = false;
      if (!done.value && !document.hidden)
        timer = setTimeout(() => refresh(), disconnected.value ? 2500 : screen.value.ready ? 550 : 1100);
    }
  }
}
function send() {
  if (!enabled.value) return;
  if (new TextEncoder().encode(answer.value).length > 4095) {
    feedback.value?.show("单次输入不能超过 4095 字节","error","reply");
    return;
  }
  void refresh({ line: answer.value });
  answer.value = "";
  hidden.value = true;
}
function syncVisibility() {
  // 只暂停读取，已提交的回答仍等待原请求确认，回到前台时不重发。
  if (document.hidden) clearTimeout(timer);
  else void refresh();
}
onMounted(() => {
  document.addEventListener("visibilitychange", syncVisibility);
  syncVisibility();
});
onBeforeUnmount(() => {
  document.removeEventListener("visibilitychange", syncVisibility);
  controller.abort();
  clearTimeout(timer);
  answer.value = "";
});
</script>

<template>
  <Modal class="deployment-terminal" :class="{ full }" label="部署终端" @close="full ? full = false : emit('close')">
    <div class="heading">
      <Icon name="terminal" /><h2>部署终端</h2>
      <button class="icon-button" :aria-label="full ? '退出全屏' : '全屏终端'" @click="full = !full">
        <Icon :name="full ? 'shrink' : 'expand'" :size="17" />
      </button>
      <button class="icon-button" :aria-label="done ? '关闭终端' : '收起终端'" @click="emit('close')"><Icon name="close" /></button>
    </div>
    <div class="session"><code>{{ job.app_id }}</code>
      <span :class="{ active: enabled || screen.state === 'succeeded', error: screen.state === 'error' }">{{ status }}</span>
    </div>
    <pre ref="output" tabindex="0" aria-label="进程输出" aria-live="polite">{{ screen.output || (done ? '进程已结束' : '等待启动进程输出…') }}</pre>
    <form v-if="!done" @submit.prevent="send" autocomplete="off">
      <span aria-hidden="true">›</span>
      <input ref="field" v-model="answer" :disabled="!enabled" :type="hidden ? 'password' : 'text'"
        aria-label="终端输入" spellcheck="false" autocomplete="off" autocapitalize="off"
        :placeholder="enabled ? '按提示输入，回车发送' : '等待连接…'" />
      <button type="button" class="icon-button" @click="hidden = !hidden" :aria-label="hidden ? '显示输入' : '隐藏输入'">
        <Icon :name="hidden ? 'eye' : 'hidden'" :size="17" />
      </button>
      <button class="button primary" type="submit" :disabled="!enabled">发送<Icon name="arrow" :size="15" /></button>
    </form>
    <div class="foot">
      <p v-if="done">{{ screen.state === 'succeeded' ? '部署任务已完成。' : '请在任务与审计中查看失败原因。' }}</p>
      <p v-else>
        <strong v-if="demo">模拟进程，请勿输入真实凭据。</strong>
        <span v-else>仅回答可信程序的提示。请勿输入平台管理员密码。</span>
        可从「任务与审计」重新连接。
      </p>
      <button v-if="!done && screen.private" class="button" :disabled="!enabled" @click="refresh({ finish: true })">完成交互</button>
      <button class="button" @click="emit('close')">{{ done ? '完成' : '收起' }}</button>
    </div>
    <ToastStack ref="feedback" />
  </Modal>
</template>

<style scoped>
dialog.deployment-terminal { width: min(770px, 100vw - 32px); background: var(--surface); overflow: hidden; }
.deployment-terminal :deep(.dialog-body) { padding: 0; display: flex; flex-direction: column; max-height: calc(100dvh - 36px); }
.heading, .session, form, .foot { display: flex; align-items: center; gap: 10px; padding: 12px 22px; }
.heading h2 { margin-right: auto; font-size: 18px; }
.session, pre, form { background: var(--page); }
.session { border-block: 1px solid var(--line); font-size: 13px; color: var(--muted); }
.session code { min-width: 0; overflow: hidden; text-overflow: ellipsis; }
.session span { white-space: nowrap; margin-left: auto; }
.active { color: var(--success); }
pre { margin: 0; padding: 18px 22px; white-space: pre-wrap; overflow-wrap: anywhere; overflow: auto; height: 36dvh; font: 14px/1.75 var(--mono),var(--chinese); }
form { border-block: 1px solid var(--line); }
form span { font: 22px var(--mono); color: var(--success); }
form input { flex: 1; min-width: 0; font-family: var(--mono),var(--chinese); }
.foot { font-size: 13px; color: var(--muted); flex-wrap: wrap; }
.foot p { flex: 1 1 180px; }
.foot strong { color: var(--warning); }
.foot button { margin-left: auto; }
dialog.full { width: 100vw; height: 100dvh; margin: 0; max-height: none; border: none; border-radius: 0; }
.full :deep(.dialog-body) { height: 100%; max-height: none; }
.full pre { flex: 1; }
@media (max-width: 560px) {
  dialog.deployment-terminal { width: 100vw; height: 100dvh; margin: 0; max-height: none; border: none; border-radius: 0; }
  .deployment-terminal :deep(.dialog-body) { height: 100%; max-height: none; }
  pre { flex: 1; padding: 14px; }
  .heading, .session, form, .foot { padding: 10px 14px; gap: 6px; }
  form .button { padding-inline: 10px; }
  form .button svg { display: none; }
  .foot { padding-bottom: calc(12px + env(safe-area-inset-bottom)); }
}
</style>
