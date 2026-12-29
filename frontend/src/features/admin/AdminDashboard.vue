<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from "vue";
import { request, runAction, sessionExpired, waitForJob } from "../../api/client";
import { actionLabels, type Action, type AppEntry, type Job, type MaintenanceAction } from "../../models/app";
import type { Presentation } from "../../models/presentation";
import { searchProjects } from "../projects/project-search";
import Icon from "../../ui/Icon.vue";
import AppCatalog from "../app-catalog/AppCatalog.vue";
import MaintenancePanel from "./MaintenancePanel.vue";
import ProjectManager from "./ProjectManager.vue";

const props = defineProps<{
  apps: AppEntry[];
  token: string;
  loading: boolean;
  catalogError: boolean;
  refresh: (force?: boolean) => Promise<void>;
}>();
const emit = defineEmits<{ logout: [message?: string]; expired: [] }>();
const settings = defineModel<Presentation>("settings", { required: true });
const error = defineModel<string>("error", { required: true });
const notice = defineModel<string>("notice", { required: true });
const busy = defineModel<Record<string, boolean>>("busy", { required: true });
const controller = new AbortController();
const { signal } = controller;
const editor = defineModel<boolean>("editor", { required: true });
const audit = ref<Job[]>([]);
const showAudit = ref(false);
const maintenance = ref<{ app: AppEntry; action: MaintenanceAction }>();
const query = ref("");
const kind = ref("all");
const filtered = computed(() =>
  searchProjects(
    props.apps.filter((app) => kind.value === "all" || kind.value === app.kind),
    query.value,
  ),
);
async function action(app: AppEntry, operation: Action, approval?: unknown) {
  if (busy.value[app.id] || signal.aborted) return;
  if (
    !approval &&
    operation !== "start" &&
    !window.confirm(
      `确认${actionLabels[operation]} ${app.name}？当前连接可能中断。`,
    )
  )
    return;
  busy.value[app.id] = true;
  error.value = "";
  notice.value = "";
  let job: Job | undefined;
  if (operation === "update-self") showAudit.value = true;
  try {
    job = await runAction(app.id, operation, props.token, approval, signal);
    if (signal.aborted) return;
    if (showAudit.value) void refreshAudit();
    if (operation === "stop") app.state = "stopping";
    if (operation === "start" || operation === "restart")
      app.state = "starting";
    job = await waitForJob(job, props.token, signal, (next) => {
      job = next;
      notice.value = `${app.name} · ${next.state === "queued" ? "任务已排队" : next.state === "running" ? "任务执行中" : "正在确认运行状态"}`;
    });
    if (signal.aborted) return;
    notice.value = `${app.name} ${actionLabels[operation]}任务已完成`;
    if (job.result?.backup)
      notice.value += ` · 已验证备份 ${job.result.backup}`;
    await props.refresh(true);
  } catch (cause) {
    if (signal.aborted) return;
    notice.value = "";
    if (
      operation === "update-self" &&
      job?.result?.request_id &&
      job.state !== "error"
    ) {
      emit("logout", "平台更新已提交，管理服务重启后请重新登录并查看任务与审计。");
      return;
    }
    // 维护操作提交时的 401 也可能是二次确认密码错误，刷新目录以复核会话。
    if (sessionExpired(cause) && (job || !approval)) {
      emit("expired");
      return;
    }
    await props.refresh(true);
    if (signal.aborted) return;
    error.value = cause instanceof Error ? cause.message : "操作失败";
  } finally {
    if (!signal.aborted) {
      delete busy.value[app.id];
      if (showAudit.value) void refreshAudit();
    }
  }
}

function submitMaintenance(approval: unknown) {
  if (!maintenance.value) return;
  const { app, action: operation } = maintenance.value;
  maintenance.value = undefined;
  void action(app, operation, approval);
}

function beginMaintenance(app: AppEntry, operation: MaintenanceAction) {
  notice.value = "";
  error.value = "";
  maintenance.value = { app, action: operation };
}

function beginPlatformUpdate() {
  beginMaintenance(
    {
      id: "self",
      name: "PageHub",
      path: "/",
      kind: "compose",
      startup: "always",
      state: "unknown",
      actions: [],
      managed: true,
    },
    "update-self",
  );
}

async function loadAudit() {
  showAudit.value = !showAudit.value;
  if (!showAudit.value) {
    auditRequest?.abort();
    return;
  }
  await refreshAudit();
}

let auditRequest: AbortController | undefined;
const auditLoading = ref(false);
async function refreshAudit() {
  auditRequest?.abort();
  auditRequest = new AbortController();
  const auditSignal = AbortSignal.any([signal, auditRequest.signal]);
  auditLoading.value = true;
  try {
    const jobs = await request<Job[]>("/admin/api/audit", props.token, "GET", auditSignal);
    if (!auditSignal.aborted) audit.value = jobs;
  } catch (cause) {
    if (auditSignal.aborted) return;
    if (sessionExpired(cause)) emit("expired");
    else error.value = cause instanceof Error ? cause.message : "审计记录读取失败";
  } finally {
    if (!auditSignal.aborted) auditLoading.value = false;
  }
}

const timer = setInterval(() => {
  if (showAudit.value && !document.hidden && !auditLoading.value) void refreshAudit();
}, 30_000);
onBeforeUnmount(() => {
  clearInterval(timer);
  controller.abort();
});
</script>

<template>
  <main class="admin-dashboard" :inert="editor">
    <header class="admin-heading">
      <div>
        <h1>应用管理</h1>
        <p>展示配置与实际运行状态。</p>
      </div>
      <div class="admin-controls">
        <button
          class="button"
          :disabled="busy.self"
          @click="beginPlatformUpdate"
        >
          更新平台
        </button>
        <button class="button" @click="editor = true">编辑展示</button
        ><button class="button" @click="loadAudit">
          {{ showAudit ? "收起审计" : "任务与审计" }}</button
        ><button class="button" :disabled="loading" @click="refresh()">
          刷新状态</button
        ><button class="text-button" @click="emit('logout')">退出管理</button>
      </div>
    </header>
    <MaintenancePanel
      v-if="maintenance"
      :key="maintenance.app.id + maintenance.action"
      :app="maintenance.app"
      :action="maintenance.action"
      :token="token"
      @close="maintenance = undefined"
      @expired="emit('expired')"
      @submit="submitMaintenance"
    />
    <section v-if="showAudit" class="audit-panel" aria-label="任务与审计">
      <h2>最近任务与审计</h2>
      <ul>
        <li v-for="job in audit" :key="job.id">
          <span>{{ job.app_id }}</span><span>{{
            actionLabels[job.action] || job.action
          }}</span
          ><span>{{ job.state }}</span
          ><time>{{
            job.created_at
              ? new Date(job.created_at).toLocaleString("zh-CN")
              : ""
          }}</time>
          <span v-if="job.error" class="audit-receipt">{{ job.error }}</span>
          <code v-if="job.result?.backup" class="audit-receipt"
            >已验证备份 {{ job.result.backup }}</code
          >
          <code v-if="job.commit" class="audit-receipt">{{
            job.commit
          }}</code>
          <details v-if="job.changes?.length" class="audit-details">
            <summary>计划与版本</summary>
            <pre>{{ JSON.stringify(job.changes, null, 2) }}</pre>
          </details>
        </li>
      </ul>
      <p v-if="auditLoading && !audit.length" role="status">正在读取任务…</p>
      <p v-else-if="!audit.length">暂无任务记录。</p>
    </section>
    <div class="toolbar">
      <label class="search"
        ><Icon name="search" :size="17" /><input
          v-model="query"
          type="search"
          placeholder="搜索应用"
          aria-label="搜索管理应用" /></label
      ><select v-model="kind" aria-label="应用类型">
        <option value="all">全部类型</option>
        <option value="static">静态站点</option>
        <option value="image">单镜像</option>
        <option value="compose">Compose</option>
        <option value="external">外部服务</option>
        <option value="external-compose">既有 Compose</option>
      </select>
    </div>
    <AppCatalog
      :apps="filtered"
      :managed="true"
      :busy="busy"
      @action="action"
      @maintenance="beginMaintenance"
    />
    <p v-if="loading && !apps.length" role="status">正在加载应用…</p>
    <p v-else-if="!catalogError && !filtered.length" class="empty-copy">
      {{ apps.length ? "没有匹配的应用。" : "暂无已登记的应用。" }}
    </p>
  </main>
  <div v-if="editor" class="modal-backdrop">
    <ProjectManager
      :settings="settings"
      :apps="apps"
      :token="token"
      @expired="emit('expired')"
      @close="editor = false"
      @reload="settings = $event"
      @saved="
        settings = $event;
        editor = false;
        notice = '展示配置已保存';
      "
    />
  </div>
</template>
