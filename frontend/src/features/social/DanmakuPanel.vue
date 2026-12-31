<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { ApiError, isExample, request, sessionExpired } from "../../api/client";
import SearchField from "../../ui/SearchField.vue";
import SelectMenu from "../../ui/SelectMenu.vue";
import SelectionBar from "../admin/SelectionBar.vue";
import RecordPager from "../admin/RecordPager.vue";
import { pageSize, timeOptions } from "../admin/record-filters";
import Modal from "../../ui/Modal.vue";
import ConfirmDialog from "../../ui/ConfirmDialog.vue";
import Icon from "../../ui/Icon.vue";
import { insertMessage, isMessage, isMessagePage, mergeHistory, type Message } from "./messages";
const confirmation = ref<InstanceType<typeof ConfirmDialog>>();
const props = defineProps<{ open: boolean; token: string }>();
const emit = defineEmits<{ notify: [message: string, tone?: "error"]; close: []; expired: []; message: [message: Message] }>();
const flying = defineModel<boolean>("flying", { default: false });
const reconnecting = ref(false);
const deleting = ref("");
const messages = ref<Message[]>([]);
const recent = computed(() => props.token ? messages.value : messages.value.slice(0, 5));
const content = ref("");
const query = ref("");
const days = ref("0");
const order = ref("new");
const page = ref(1);
const total = ref(0);
const loading = ref(false);
const composing = ref(false);
const selected = ref(new Set<string>());
const sortOptions = [
  { title: "最新优先", value: "new", icon: "arrowDown" },
  { title: "最早优先", value: "old", icon: "arrowUp" },
];
let refreshTimer: ReturnType<typeof setTimeout> | undefined;
let refreshPending = false;
function scheduleRefresh() {
  if (refreshTimer || deleting.value || signal.aborted) return;
  // 连续推送只合并为一次后续刷新，避免慢请求一直被取消。
  if (loading.value) {
    refreshPending = true;
    return;
  }
  refreshTimer = setTimeout(() => {
    refreshTimer = undefined;
    if (loading.value) refreshPending = true;
    else if (!deleting.value) void load();
  }, 400);
}
watch([query, days, order], () => { page.value = 1; });
watch([query, days, order, page], (_, previous, cleanup) => {
  historyRequest?.abort();
  selected.value.clear();
  loading.value = true;
  const timer = setTimeout(load, query.value === previous[0] ? 0 : 260);
  cleanup(() => clearTimeout(timer));
});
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
  if (props.token) return scheduleRefresh();
  if (sending.value) deletedWhileSending.add(id);
  pending?.set(id, null);
  messages.value = messages.value.filter((item) => item.id !== id);
}
let clock: ReturnType<typeof setInterval> | undefined;
let cooldownUntil = 0;
let replay = 0;
function startCooldown(seconds: number) {
  cooldownUntil = Date.now() + seconds * 1000;
  syncClock();
}
function remainingCooldown() {
  return Math.max(0, Math.ceil((cooldownUntil - Date.now()) / 1000));
}
function syncClock() {
  clearInterval(clock);
  // 后台计时器可能被浏览器挂起，返回前台时按截止时间恢复倒计时。
  cooldown.value = remainingCooldown();
  const play = flying.value && !props.token;
  if (document.hidden || (!play && !cooldown.value)) return;
  clock = setInterval(() => {
    if (cooldown.value) {
      cooldown.value = remainingCooldown();
      if (!cooldown.value && !play) clearInterval(clock);
    }
    if (!play) return;
    replay++;
    if (replay % 18 === 3 && recent.value.length)
      emit("message", recent.value[Math.floor(replay / 18) % recent.value.length]!);
  }, 1000);
}
watch(flying, syncClock);
let reconnect: ReturnType<typeof setTimeout>;
let retry = 0;
function receive(message: Message) {
  if (signal.aborted || deletedWhileSending.has(message.id)) return;
  if (props.token) return scheduleRefresh();
  pending?.set(message.id, message);
  const next = insertMessage(messages.value, message);
  if (next === messages.value) return;
  messages.value = next;
  emit("message", message);
}
async function load() {
  if (signal.aborted) return;
  clearTimeout(refreshTimer);
  refreshTimer = undefined;
  refreshPending = false;
  historyRequest?.abort();
  loading.value = true;
  historyRequest = new AbortController();
  const requestSignal = historyRequest.signal;
  const version = settingsVersion;
  const updates = new Map<string, Message | null>();
  pending = updates;
  try {
    const params = new URLSearchParams({
      page: String(page.value), limit: String(pageSize), q: query.value.trim(),
      days: days.value, order: order.value,
    });
    const data = await request<unknown>(
      props.token ? "/admin/api/social/messages?" + params : "/_pagehub/social/messages",
      props.token,
      "GET",
      requestSignal,
    );
    if (requestSignal.aborted) return;
    if (!isMessagePage(data, !!props.token)) throw new ApiError("弹幕列表格式无效", 0);
    if (props.token) {
      total.value = data.total ?? data.messages.length;
      const last = Math.max(1, Math.ceil(total.value / pageSize));
      if (page.value > last) {
        page.value = last;
        return;
      }
      messages.value = data.messages;
      for (const id of selected.value) {
        if (!data.messages.some((message) => message.id === id)) selected.value.delete(id);
      }
    } else messages.value = mergeHistory(data.messages, updates);
    if (version === settingsVersion) enabled.value = data.enabled;
    available.value = true;
    error.value = "";
  } catch (cause) {
    if (requestSignal.aborted) return;
    if (props.token && sessionExpired(cause)) return emit("expired");
    available.value = false;
    error.value = "弹幕服务暂不可用，请稍后重试。";
  } finally {
    if (!requestSignal.aborted) {
      loading.value = false;
      if (refreshPending) scheduleRefresh();
    }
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
    if (!isMessage(message)) throw new ApiError("弹幕回执无效，请刷新后核对", 0);
    receive(message);
    if (props.open && !props.token && flying.value) sentId = message.id;
    if (props.token) emit("notify", "弹幕已发送");
    if (content.value === sent) content.value = "";
    startCooldown(15);
  } catch (cause) {
    if (signal.aborted) return;
    if (cause instanceof ApiError && cause.status === 429) startCooldown(cause.retryAfter || 15);
    const detail = cause instanceof Error ? cause.message : "发送失败";
    if (props.token) emit("notify", detail, "error");
    else error.value = detail;
  } finally {
    deletedWhileSending.clear();
    sending.value = false;
  }
}
async function remove(rows: Message[]) {
  if (!rows.length || deleting.value) return;
  const single = rows.length === 1;
  const ok = await confirmation.value?.ask(
    single ? "删除这条弹幕？" : `删除所选 ${rows.length} 条弹幕？`,
    single ? `“${rows[0].content}” 将从访客的消息列表移除。` : "删除后访客将无法再看到这些弹幕。",
    "确认删除",
  );
  if (!ok || signal.aborted) return;
  error.value = "";
  let failed = 0;
  for (const row of rows) {
    if (signal.aborted) return;
    deleting.value = row.id;
    try {
      await request(`/admin/api/social/messages/${encodeURIComponent(row.id)}/delete`, props.token, "POST", signal);
      selected.value.delete(row.id);
    } catch (cause) {
      if (signal.aborted) return;
      if (sessionExpired(cause)) return emit("expired");
      if (!(cause instanceof ApiError && cause.status === 404)) failed++;
    }
  }
  deleting.value = "";
  await load();
  if (signal.aborted) return;
  if (failed) emit("notify", `${failed} 条弹幕删除失败，请核对列表后重试。`, "error");
  else emit("notify", `已删除 ${rows.length} 条弹幕`);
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
    if (typeof result?.enabled !== "boolean") throw new ApiError("弹幕设置回执无效，请刷新后核对", 0);
    // 同一修改也会通过 SSE 到达，不能再把已经更新的值反转一次。
    if (!signal.aborted && version === settingsVersion) setEnabled(result.enabled);
    if (!signal.aborted) emit("notify", result.enabled ? "已恢复弹幕发布" : "已暂停弹幕发布");
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    emit("notify", cause instanceof Error ? cause.message : "更新失败", "error");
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
      if (!isMessage(message)) return;
      receive(message);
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
  document.addEventListener("visibilitychange", syncClock);
  syncClock();
});
onBeforeUnmount(() => {
  document.removeEventListener("visibilitychange", syncClock);
  controller.abort();
  historyRequest?.abort();
  clearTimeout(initialLoad);
  source?.close();
  source = undefined;
  clearTimeout(reconnect);
  clearInterval(clock);
  clearTimeout(refreshTimer);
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
      <span v-if="token" class="publishing-mark" :class="{ paused: !enabled || !available }">
        <Icon :name="enabled && available ? 'message' : 'pause'" :size="22" />
      </span>
      <div>
        <h2>{{ token ? "访客弹幕" : "弹幕" }}</h2>
        <p role="status">{{ connection }}</p>
      </div>
      <button v-if="!token" class="icon-button" aria-label="关闭弹幕" @click="emit('close')">
        <Icon name="close" />
      </button>
      <button v-if="token" class="button" :aria-expanded="composing" @click="composing = !composing">
        <Icon name="message" :size="16" />{{ composing ? "收起" : "发弹幕" }}
      </button>
      <button v-if="token" class="button" :class="{ primary: !enabled }" :disabled="changing || !available" @click="toggle">
        <Icon :name="enabled ? 'pause' : 'play'" :size="16" />
        {{ changing ? "处理中…" : enabled ? "暂停发布" : "恢复发布" }}
      </button>
    </div>
    <form v-if="!token || composing" @submit.prevent="send">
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
    <template v-if="token">
      <div class="toolbar">
        <SearchField v-model="query" label="搜索弹幕内容或 ID" />
        <SelectMenu v-model="days" :options="timeOptions" label="弹幕时间" />
        <SelectMenu v-model="order" :options="sortOptions" label="排序方式" />
        <button class="icon-button" aria-label="刷新弹幕" :disabled="loading" @click="load">
          <Icon name="reset" :size="16" />
        </button>
      </div>
      <div class="collection-tools">
      <SelectionBar v-if="messages.length" paged v-model="selected" :ids="messages.map(m => m.id)"
        :disabled="!!deleting || loading || !available">
        <button class="text-button danger" :disabled="!!deleting || loading || !available"
          @click="remove(messages.filter(m => selected.has(m.id)))"><Icon name="trash" :size="16" />删除所选</button>
      </SelectionBar>
      <RecordPager v-model="page" :limit="pageSize" :total="total" :loading="loading" />
      </div>
    </template>
    <h3 v-else class="history-heading">
      最近弹幕 <span class="mono muted">{{ recent.length }}</span>
    </h3>
    <TransitionGroup tag="ol" class="message-history" name="rows">
      <li v-for="message in recent" :key="message.id" :class="{ selected: selected.has(message.id) }">
        <input v-if="token" v-model="selected" class="select-row" type="checkbox"
          :disabled="!!deleting || loading || !available" :value="message.id" :aria-label="'选择 ' + message.content" />
        <div>
          <p>{{ message.content }}</p>
          <time :datetime="message.created_at">{{
            new Date(message.created_at).toLocaleString("zh-CN")
          }}</time>
        </div>
        <button
          v-if="token"
          class="text-button danger"
          :disabled="!!deleting || loading || !available"
          @click="remove([message])"
        >
          <Icon name="trash" :size="16" />{{ deleting === message.id ? "删除中…" : "删除" }}
        </button>
      </li>
    </TransitionGroup>
    <p v-if="!messages.length && available" class="empty-copy">
      <Icon name="message" :size="24" />{{ query || days !== "0" ? "没有匹配的弹幕" : "还没有人留言。" }}
      <button v-if="query || days !== '0'" class="text-button" @click="query = ''; days = '0'">清空筛选</button>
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
.publishing-mark {
  width: 44px;
  height: 44px;
  border-radius: 10px;
  display: grid;
  place-items: center;
  color: var(--success);
  background: color-mix(in srgb, currentColor 10%, var(--sheet));
}
.publishing-mark.paused { color: var(--warning); }
.social-management .panel-heading {
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  background: var(--sheet);
  border: 1px solid var(--line);
  border-radius: 10px;
  padding: 18px 20px;
  margin-bottom: 24px;
}
.social-management .panel-heading h2 { font-size: 16px; }
.social-management .panel-heading p { margin: 2px 0 0; }
.social-management .panel-heading > .publishing-mark { margin-right: 6px; }
.social-management .panel-heading:has([aria-expanded="true"]) {
  margin-bottom: 0;
  border-radius: 10px 10px 0 0;
}
.social-management form {
  padding: 16px 20px 4px;
  border: 1px solid var(--line);
  border-top: none;
  border-radius: 0 0 10px 10px;
  background: var(--sheet);
}
.social-management .panel-heading > div {
  flex: 1 1 180px;
}
.social-management .message-history li {
  padding: 14px 16px;
  gap: 16px;
  border-top: 1px solid var(--line);
}
.social-management .message-history li:first-child { border-top: none; }
.social-management .message-history li > div {
  flex: 1;
  display: grid;
  grid-template-columns: minmax(0, 1fr) 170px;
  align-items: center;
  gap: 16px;
}
.social-management .message-history p { margin: 0; }
.social-management .message-history time { font-size: 13px; }
.social-management .message-history:not(:empty) {
  background: var(--sheet);
  border: 1px solid var(--line);
  border-radius: 10px;
  overflow: clip;
}
.social-management .message-history .danger:not(:hover) { color: var(--muted); }
@media (max-width: 740px) {
  .social-management .message-history li { gap: 12px; padding: 14px; }
  .social-management .message-history li > div {
    grid-template-columns: minmax(0, 1fr);
    gap: 4px;
  }
  .social-management .message-history time { font-size: 12px; }
  .social-management .message-history .danger { padding: 6px; }
  .social-management .panel-heading { padding: 16px; gap: 12px; }
  .social-management .panel-heading button { flex: 1 1 40%; }
  .social-management .panel-heading > div { flex-basis: calc(100% - 66px); }
  .social-management .toolbar :deep(.select-field) { flex: 1 1 112px; }
  .social-management .toolbar :deep(.select-trigger) { padding-inline: 8px; gap: 4px; }
  .social-management .toolbar :deep(.select-trigger > svg:first-child) { display: none; }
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
