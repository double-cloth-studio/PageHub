<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { ApiError, isExample, request, sessionExpired } from "../../api/client";
import Modal from "../../ui/Modal.vue";
import ConfirmDialog from "../../ui/ConfirmDialog.vue";
import Icon from "../../ui/Icon.vue";
import { insertMessage, mergeHistory, type Message } from "./messages";
const confirmation = ref<InstanceType<typeof ConfirmDialog>>();
const props = defineProps<{ open: boolean; token: string }>();
const emit = defineEmits<{ close: []; expired: []; message: [message: Message] }>();
const flying = defineModel<boolean>("flying", { default: false });
const reconnecting = ref(false);
const deleting = ref("");
const messages = ref<Message[]>([]);
const recent = computed(() => props.token ? messages.value : messages.value.slice(0, 5));
const content = ref("");
const error = ref("");
const available = ref(false);
const sending = ref(false);
const cooldown = ref(0);
const enabled = ref(true);
const length = computed(() => Array.from(content.value.trim()).length);
const connection = computed(() => {
  if (reconnecting.value) return "实时连接中断，正在重连…";
  if (!available.value) return error.value ? "暂时无法加载历史消息" : "正在连接…";
  if (!enabled.value) return "已暂停发布，仍可阅读历史消息。";
  return props.token ? "允许访客发布弹幕" : "写一句话，和路过的人打个招呼。";
});
let sentId = "";
watch(
  () => props.open,
  (open) => {
    if (open || !sentId) return;
    const message = messages.value.find((item) => item.id === sentId);
    if (message && flying.value) emit("message", message);
    sentId = "";
  },
  { flush: "post" },
);
const changing = ref(false);
const controller = new AbortController();
const { signal } = controller;
let historyRequest: AbortController | undefined;
let initialLoad: ReturnType<typeof setTimeout>;
let source: EventSource | undefined;
const deletedWhileSending = new Set<string>();
// 回放拉取历史期间到达的事件，不依赖客户端和服务器时钟一致。
let pending: Map<string, Message | null> | undefined;
let settingsVersion = 0;
function setEnabled(value: boolean) {
  settingsVersion++;
  enabled.value = value;
}
function discard(id: string) {
  if (sending.value) deletedWhileSending.add(id);
  pending?.set(id, null);
  messages.value = messages.value.filter((item) => item.id !== id);
}
let clock: ReturnType<typeof setInterval>;
let replay = 0;
let reconnect: ReturnType<typeof setTimeout>;
let retry = 0;
function receive(message: Message) {
  if (signal.aborted || deletedWhileSending.has(message.id)) return;
  pending?.set(message.id, message);
  const next = insertMessage(messages.value, message);
  if (next === messages.value) return;
  messages.value = next;
  emit("message", message);
}
async function load() {
  if (signal.aborted) return;
  historyRequest?.abort();
  historyRequest = new AbortController();
  const requestSignal = historyRequest.signal;
  const version = settingsVersion;
  const updates = new Map<string, Message | null>();
  pending = updates;
  try {
    const data = await request<{ messages: Message[]; enabled: boolean }>(
      "/_pagehub/social/messages",
      "",
      "GET",
      requestSignal,
    );
    if (requestSignal.aborted) return;
    messages.value = mergeHistory(data.messages, updates);
    if (version === settingsVersion) enabled.value = data.enabled;
    available.value = true;
    error.value = "";
  } catch {
    if (requestSignal.aborted) return;
    available.value = false;
    error.value = "弹幕服务暂不可用，请稍后重试。";
  } finally {
    if (pending === updates) pending = undefined;
  }
}
async function send() {
  if (
    sending.value ||
    cooldown.value ||
    !available.value ||
    !enabled.value ||
    !length.value ||
    length.value > 100
  )
    return;
  const sent = content.value;
  sending.value = true;
  error.value = "";
  try {
    const message = await request<Message>("/_pagehub/social/messages", "", "POST", signal, {
      content: sent.trim(),
    });
    if (signal.aborted) return;
    receive(message);
    if (props.open && !props.token && flying.value) sentId = message.id;
    if (content.value === sent) content.value = "";
    cooldown.value = 15;
  } catch (cause) {
    if (signal.aborted) return;
    if (cause instanceof ApiError && cause.status === 429) cooldown.value = cause.retryAfter || 15;
    error.value = cause instanceof Error ? cause.message : "发送失败";
  } finally {
    deletedWhileSending.clear();
    sending.value = false;
  }
}
async function remove(message: Message) {
  if (
    deleting.value ||
    !(await confirmation.value?.ask(
      "删除这条弹幕？",
      `“${message.content}” 将从访客的消息列表移除。`,
      "确认删除",
    )) ||
    signal.aborted
  )
    return;
  deleting.value = message.id;
  error.value = "";
  try {
    await request(
      `/admin/api/social/messages/${encodeURIComponent(message.id)}/delete`,
      props.token,
      "POST",
      signal,
    );
    if (!signal.aborted) discard(message.id);
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    error.value = cause instanceof Error ? cause.message : "删除失败";
  } finally {
    deleting.value = "";
  }
}
async function toggle() {
  if (changing.value) return;
  changing.value = true;
  error.value = "";
  const version = settingsVersion;
  try {
    const result = await request<{ enabled: boolean }>(
      "/admin/api/social/settings",
      props.token,
      "PUT",
      signal,
      { enabled: !enabled.value },
    );
    // 同一修改也会通过 SSE 到达，不能再把已经更新的值反转一次。
    if (!signal.aborted && version === settingsVersion) setEnabled(result.enabled);
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    error.value = cause instanceof Error ? cause.message : "更新失败";
  } finally {
    changing.value = false;
  }
}
function connect() {
  if (signal.aborted) return;
  const stream = new EventSource("/_pagehub/social/events");
  source = stream;
  stream.addEventListener("message", (event) => {
    if (stream !== source) return;
    try {
      const message = JSON.parse(event.data);
      if (
        typeof message?.id !== "string" ||
        typeof message.content !== "string" ||
        typeof message.created_at !== "string"
      )
        return;
      receive(message);
      available.value = true;
    } catch {
      /* 忽略损坏的推送，历史接口仍可重载。 */
    }
  });
  stream.addEventListener("delete", (event) => {
    if (stream === source) discard(event.data);
  });
  stream.addEventListener("settings", (event) => {
    if (stream !== source) return;
    try {
      const value = JSON.parse(event.data).enabled;
      if (typeof value === "boolean") setEnabled(value);
    } catch {
      void load();
    }
  });
  stream.onopen = () => {
    if (stream !== source) return;
    clearTimeout(initialLoad);
    retry = 0;
    reconnecting.value = false;
    void load();
  };
  stream.onerror = () => {
    if (stream !== source || signal.aborted) return;
    reconnecting.value = true;
    stream.close();
    source = undefined;
    clearTimeout(reconnect);
    reconnect = setTimeout(connect, Math.min(60000, 1000 * 2 ** Math.min(retry++, 6)));
  };
}
onMounted(() => {
  if (isExample) {
    // 示例中只有当前标签页能修改消息，发送和管理操作的响应已包含全部更新。
    void load();
  } else {
    initialLoad = setTimeout(load, 1500);
    connect();
  }
  clock = setInterval(() => {
    if (cooldown.value > 0) cooldown.value--;
    replay++;
    if (
      flying.value &&
      !props.token &&
      replay % 18 === 3 &&
      messages.value.length &&
      !document.hidden
    )
      emit("message", recent.value[Math.floor(replay / 18) % recent.value.length]!);
  }, 1000);
});
onBeforeUnmount(() => {
  controller.abort();
  historyRequest?.abort();
  clearTimeout(initialLoad);
  source?.close();
  source = undefined;
  clearTimeout(reconnect);
  clearInterval(clock);
});
</script>
<template>
  <ConfirmDialog ref="confirmation" />
  <component
    :is="token ? 'section' : Modal"
    v-if="open"
    label="弹幕面板"
    :class="token ? 'social-management' : 'side-panel social-panel'"
    dismissible
    @close="emit('close')"
  >
    <div class="panel-heading">
      <div>
        <h2>{{ token ? "发布设置" : "弹幕" }}</h2>
        <p role="status">{{ connection }}</p>
      </div>
      <button v-if="!token" class="icon-button" aria-label="关闭弹幕" @click="emit('close')">
        <Icon name="close" />
      </button>
      <button v-else class="button" :disabled="changing || !available" @click="toggle">
        <Icon :name="enabled ? 'pause' : 'play'" :size="16" />
        {{ changing ? "处理中…" : enabled ? "暂停发布" : "恢复发布" }}
      </button>
    </div>
    <form @submit.prevent="send">
      <textarea
        id="danmaku-input"
        v-model="content"
        aria-label="你的弹幕"
        placeholder="想说点什么？"
        rows="3"
        :disabled="!available || !enabled"
        @keydown.ctrl.enter.prevent="send"
        @keydown.meta.enter.prevent="send"
      />
      <div class="composer-bottom">
        <button
          v-if="!token"
          type="button"
          class="text-button"
          :aria-pressed="flying"
          @click="flying = !flying"
        >
          <Icon :name="flying ? 'pause' : 'play'" :size="16" />{{
            flying ? "隐藏飘屏" : "开启飘屏"
          }}
        </button>
        <span class="mono" :class="{ invalid: length > 100 }">{{ length }}/100</span>
        <button
          class="button primary"
          :disabled="
            sending || cooldown > 0 || !available || !enabled || length < 1 || length > 100
          "
        >
          {{ cooldown ? cooldown + " 秒" : sending ? "发送中…" : "发送"
          }}<Icon v-if="!cooldown" name="arrow" :size="16" />
        </button>
      </div>
    </form>
    <p v-if="error" class="message error" role="alert">
      {{ error }}<button v-if="!available" class="text-button" @click="load">重试</button>
    </p>
    <h3 class="history-heading">
      最近弹幕 <span class="mono muted">{{ recent.length }}</span>
    </h3>
    <TransitionGroup tag="ol" class="message-history" name="rows">
      <li v-for="message in recent" :key="message.id">
        <div>
          <p>{{ message.content }}</p>
          <time :datetime="message.created_at">{{
            new Date(message.created_at).toLocaleString("zh-CN")
          }}</time>
        </div>
        <button
          v-if="token"
          class="text-button danger"
          :disabled="!!deleting"
          @click="remove(message)"
        >
          <Icon name="trash" :size="16" />{{ deleting === message.id ? "删除中…" : "删除" }}
        </button>
      </li>
    </TransitionGroup>
    <p v-if="!messages.length && available" class="empty-copy">
      <Icon name="message" :size="24" />还没有人留言。
    </p>
  </component>
</template>
<style scoped>
textarea {
  min-height: 84px;
  max-height: 180px;
  display: block;
}
.composer-bottom,
.message-history li {
  display: flex;
  gap: 8px;
  align-items: center;
  justify-content: space-between;
  padding: 12px 0;
}
.composer-bottom {
  flex-wrap: wrap;
}
.composer-bottom .mono {
  margin-left: auto;
}
.composer-bottom .text-button {
  padding: 6px;
  gap: 4px;
  font-size: 13px;
}
.history-heading {
  padding-top: 20px;
  margin-top: 8px;
  border-top: 1px solid var(--line);
}
.history-heading span {
  margin-left: 8px;
}
.message-history time {
  font-size: 12px;
  color: var(--muted);
}
.message-history li > div {
  min-width: 0;
}
.message-history button,
.panel-heading .button {
  flex: none;
}
.message-history p {
  margin-bottom: 4px;
  font-size: 15px;
}
.social-management {
  max-width: 820px;
  background: var(--sheet);
  padding: clamp(14px, 2vw, 24px);
  border: 1px solid var(--line);
  border-radius: 10px;
}
.message-history li {
  transition: background-color var(--ease);
}
.message-history li:hover {
  background: var(--surface);
}
.history-heading span {
  display: inline-block;
  padding: 0 7px;
  background: var(--raised);
  border-radius: 5px;
}
.composer-bottom .mono {
  transition: color var(--ease);
}
@media (max-width: 359px) {
  .composer-bottom {
    gap: 4px;
  }
  .composer-bottom .button {
    padding-inline: 10px;
  }
  .composer-bottom .mono {
    font-size: 12px;
  }
}
</style>
