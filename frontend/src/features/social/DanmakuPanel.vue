<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { ApiError, request, sessionExpired } from "../../api/client";
import Icon from "../../ui/Icon.vue";
import { insertMessage, mergeHistory, type Message } from "./messages";
const props = defineProps<{ open: boolean; token: string }>();
const emit = defineEmits<{ close: []; expired: []; message: [message: Message] }>();
const messages = ref<Message[]>([]);
const content = ref("");
const error = ref("");
const available = ref(false);
const sending = ref(false);
const cooldown = ref(0);
const enabled = ref(true);
const length = computed(() => Array.from(content.value.trim()).length);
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
      "/_pagehub/social/messages", "", "GET", requestSignal,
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
    const message = await request<Message>(
      "/_pagehub/social/messages",
      "",
      "POST",
      signal,
      { content: sent.trim() },
    );
    if (signal.aborted) return;
    receive(message);
    if (content.value === sent) content.value = "";
    cooldown.value = 15;
  } catch (cause) {
    if (signal.aborted) return;
    if (cause instanceof ApiError && cause.status === 429)
      cooldown.value = cause.retryAfter || 15;
    error.value = cause instanceof Error ? cause.message : "发送失败";
  } finally {
    deletedWhileSending.clear();
    sending.value = false;
  }
}
async function remove(message: Message) {
  try {
    await request(
      `/admin/api/social/messages/${encodeURIComponent(message.id)}/delete`,
      props.token,
      "POST", signal,
    );
    if (!signal.aborted) discard(message.id);
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    error.value = cause instanceof Error ? cause.message : "删除失败";
  }
}
async function toggle() {
  if (changing.value) return;
  changing.value = true;
  error.value = "";
  const version = settingsVersion;
  try {
    const result = await request<{ enabled: boolean }>(
      "/admin/api/social/settings", props.token, "PUT", signal,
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
      if (typeof message?.id !== "string" || typeof message.content !== "string" ||
          typeof message.created_at !== "string") return;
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
    void load();
  };
  stream.onerror = () => {
    if (stream !== source || signal.aborted) return;
    stream.close();
    source = undefined;
    clearTimeout(reconnect);
    reconnect = setTimeout(
      connect,
      Math.min(60000, 1000 * 2 ** Math.min(retry++, 6)),
    );
  };
}
onMounted(() => {
  initialLoad = setTimeout(load, 1500);
  connect();
  clock = setInterval(() => {
    if (cooldown.value > 0) cooldown.value--;
    replay++;
    if (replay % 18 === 3 && messages.value.length && !document.hidden)
      emit(
        "message",
        messages.value[Math.floor(replay / 18) % messages.value.length]!,
      );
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
  <aside v-if="open" class="side-panel social-panel" aria-label="弹幕面板">
    <div class="panel-heading">
      <div>
        <h2>留下一个想法</h2>
        <p>在这个小小的数字空间里相遇。</p>
      </div>
      <button class="icon-button" aria-label="关闭弹幕" @click="emit('close')">
        <Icon name="close" />
      </button>
    </div>
    <form @submit.prevent="send">
      <label for="danmaku-input">你的弹幕</label
      ><textarea
        id="danmaku-input"
        v-model="content"
        placeholder="Say something…"
        rows="3"
        :disabled="!available || !enabled"
      />
      <div class="composer-bottom">
        <span class="mono" :class="{ invalid: length > 100 }"
          >{{ length }} / 100</span
        ><button
          class="button primary"
          :disabled="
            sending ||
            cooldown > 0 ||
            !available ||
            !enabled ||
            length < 1 ||
            length > 100
          "
        >
          {{
            cooldown ? `${cooldown}s 后发送` : sending ? "发送中…" : "发送弹幕"
          }}<Icon name="arrow" :size="16" />
        </button>
      </div>
    </form>
    <p v-if="!enabled" class="message">管理员已暂停发布弹幕。</p>
    <p v-if="error" class="message error" role="alert">
      {{ error }} <button class="text-button" @click="load">重试</button>
    </p>
    <div class="history-heading">
      <span>最近的声音</span><span class="mono">{{ messages.length }}</span
      ><button v-if="token" class="text-button" :disabled="changing" @click="toggle">
        {{ enabled ? "暂停发布" : "恢复发布" }}
      </button>
    </div>
    <ol class="message-history">
      <li v-for="message in messages" :key="message.id">
        <p>{{ message.content }}</p>
        <time>{{
          new Date(message.created_at).toLocaleString("zh-CN")
        }}</time><button
          v-if="token"
          class="text-button"
          @click="remove(message)"
        >
          删除
        </button>
      </li>
    </ol>
    <p v-if="!messages.length && available" class="empty-copy">
      还没有弹幕，写下第一条吧。
    </p>
  </aside>
</template>
