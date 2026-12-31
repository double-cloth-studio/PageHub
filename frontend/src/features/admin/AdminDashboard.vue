<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from "vue";
import { isExample, requestAudit, requestPresentation, runAction, sessionExpired, UnconfirmedJob, waitForJob } from "../../api/client";
import {
  actionLabels,
  type Action,
  type AppEntry,
  type CertificateAction,
  type DeploymentPlan,
  type Job,
  type MaintenanceAction,
} from "../../models/app";
import type { Presentation } from "../../models/presentation";
import Icon from "../../ui/Icon.vue";
import { gsap } from "gsap";
import ConfirmDialog from "../../ui/ConfirmDialog.vue";
import SelectMenu from "../../ui/SelectMenu.vue";
import Brand from "../../ui/Brand.vue";
import type { Operation } from "./applications";
import { pageSize } from "./record-filters";
import DeploymentTerminal from "./DeploymentTerminal.vue";
import SettingsTransfer from "./SettingsTransfer.vue";
import type { Template } from "./settings-file";
import AuditList from "./AuditList.vue";
import DanmakuPanel from "../social/DanmakuPanel.vue";
import "./admin.css";
import ToastStack from "../../ui/ToastStack.vue";
import Applications from "./Applications.vue";
import RegistrationPanel from "./RegistrationPanel.vue";
import type { RegistrationMode } from "./registration";
import PlatformMaintenance from "./PlatformMaintenance.vue";
import MaintenancePanel from "./MaintenancePanel.vue";
import ProjectManager from "./ProjectManager.vue";
import ChangePassword from "./ChangePassword.vue";

const props = defineProps<{
  apps: AppEntry[];
  token: string;
  loading: boolean;
  catalogError: string;
  refresh: (force?: boolean) => Promise<void>;
}>();
const emit = defineEmits<{ logout: [message?: string]; expired: []; home: []; passwordChanged: [] }>();
const changingPassword = ref(false);
const settings = defineModel<Presentation>("settings", { required: true });
const feedback = ref<InstanceType<typeof ToastStack>>();
const notify: InstanceType<typeof ToastStack>["show"] = (...args) => feedback.value?.show(...args);
watch(() => [props.catalogError, props.loading] as const, ([message, loading]) => {
  if (loading) return;
  if (message) notify("无法读取应用清单", "error", "catalog", message, () => void props.refresh(true));
  else feedback.value?.dismiss("catalog");
}, { flush: "post" });
const busy = defineModel<Record<string, boolean>>("busy", { required: true });
const controller = new AbortController();
const { signal } = controller;
const sections = [
  { title: "应用管理", icon: "grid" },
  { title: "展示配置", icon: "settings" },
  { title: "弹幕管理", icon: "message" },
  { title: "任务与审计", icon: "tasks" },
  { title: "平台维护", icon: "tools" },
  { title: "配置迁移", icon: "archive" },
] as const;
type Section = (typeof sections)[number]["title"];
const section = ref<Section>("应用管理");
const confirmation = ref<InstanceType<typeof ConfirmDialog>>();
const modules = sections.map((item) => ({ ...item, value: item.title }));
const workspace = ref<HTMLElement>();
const content = ref<HTMLElement>();
const editor = ref<InstanceType<typeof ProjectManager>>();
const visitedEditor = ref(false);
const auditFailed = ref(false);
const auditPartial = ref(false);
const audit = ref<Job[]>([]);
const terminal = ref<Job>();
const auditTotal = ref(0);
const auditQuery = ref("page=1&limit=" + pageSize);
function filterAudit(params: string) {
  auditQuery.value = params;
  void refreshAudit();
}
const showAudit = computed(() => section.value === "任务与审计");
const maintenance = ref<{ app: AppEntry; action: MaintenanceAction; plan?: DeploymentPlan }>();
const registration = ref<{ mode: RegistrationMode; refresh?: boolean; app?: AppEntry; template?: Template }>();
function registered(plan: Pick<AppEntry, "name" | "id">, job: Job) {
  registration.value = undefined;
  if (job.terminal) terminal.value = job;
  void action(plan, job.action, undefined, job);
}
const batching = ref(false);
async function batch(apps: AppEntry[], op: Operation) {
  if (batching.value) return;
  const targets = apps.filter((app) => app.actions?.includes(op) && !busy.value[app.id]);
  const label = actionLabels[op];
  if (!targets.length || !(await confirmation.value?.ask(
    `批量${label} ${targets.length} 个应用？`,
    (apps.length > targets.length ? `跳过 ${apps.length - targets.length} 个未授权或忙碌的应用。` : "") +
      (op === "start" ? "按列表顺序依次启动。" : "执行期间，现有连接可能中断。"),
    "确认" + label, targets, op === "start",
  )) || signal.aborted) return;
  batching.value = true;
  const issues: string[] = [];
  let completed = 0;
  let unconfirmed = 0;
  // Runner 的生命周期任务共享平台锁，逐项等待终态，最后统一刷新状态。
  try {
    for (const app of targets) {
      if (signal.aborted) return;
      const current = props.apps.find((entry) => entry.id === app.id);
      if (!current?.actions?.includes(op) || busy.value[app.id]) {
        issues.push(app.name + "（状态已变更）");
        continue;
      }
      busy.value[app.id] = true;
      notify(`正在${label} · ${completed + issues.length + 1} / ${targets.length}`, "pending", "batch", app.name);
      try {
        const job = await runAction(app.id, op, props.token, undefined, signal);
        await waitForJob(job, props.token, signal, () => {});
        completed++;
      } catch (cause) {
        if (signal.aborted) return;
        if (sessionExpired(cause)) return emit("expired");
        if (cause instanceof UnconfirmedJob) unconfirmed++;
        issues.push(app.name + "（" + (cause instanceof Error ? cause.message : "任务失败") + "）");
      } finally {
        if (!signal.aborted) delete busy.value[app.id];
      }
    }
    const skipped = apps.length - targets.length;
    const failed = issues.length - unconfirmed;
    const summary = [`成功 ${completed} 项`, failed ? `失败 ${failed} 项` : "", unconfirmed ? `待确认 ${unconfirmed} 项` : "",
      skipped ? `跳过 ${skipped} 项` : ""].filter(Boolean).join("，");
    notify(`批量${label}结果`, issues.length ? "error" : "success", "batch",
      [summary, ...issues].join("\n"));
    await props.refresh(true);
    if (showAudit.value) void refreshAudit();
  } finally {
    batching.value = false;
  }
}
async function action(
  app: Pick<AppEntry, "name" | "id"> & Partial<AppEntry>,
  operation: Action, approval?: unknown, submitted?: Job,
) {
  if (busy.value[app.id] || signal.aborted) return;
  if (!submitted && !approval && operation !== "start") {
    const confirmed = await confirmation.value?.ask(
      `${actionLabels[operation]} ${app.name}？`,
      "当前连接可能中断。",
      "确认" + actionLabels[operation],
    );
    if (!confirmed || busy.value[app.id] || signal.aborted) return;
  }
  busy.value[app.id] = true;
  let job: Job | undefined;
  const key = "app-" + app.id;
  notify(app.name, "pending", key, `正在提交${actionLabels[operation]}任务…`);
  if (operation === "update-self") section.value = "任务与审计";
  try {
    job = submitted ?? await runAction(app.id, operation, props.token, approval, signal);
    if (signal.aborted) return;
    notify(app.name, "pending", key, "任务已排队");
    if (showAudit.value) void refreshAudit();
    if (operation === "stop") app.state = "stopping";
    if (operation === "start" || operation === "restart") app.state = "starting";
    job = await waitForJob(job, props.token, signal, (next) => {
      job = next;
      notify(app.name, "pending", key, next.state === "queued" ? "任务已排队" : next.state === "running" ? "任务执行中" : "正在确认运行状态");
    });
    if (signal.aborted) return;
    await props.refresh(true);
    if (signal.aborted) return;
    if ((submitted || operation === "uninstall") && !editor.value?.dirty) {
      try {
        const updated = await requestPresentation(props.token, signal);
        if (!editor.value?.dirty && !signal.aborted) settings.value = updated;
      } catch (cause) {
        if (signal.aborted) return;
        if (sessionExpired(cause)) return emit("expired");
        notify("应用任务已完成", "error", key, "展示配置读取失败，请重新加载");
        return;
      }
    }
    const receipt = job.result?.backup ? `已验证备份 ${job.result.backup}` : "";
    notify(`${app.name} · ${actionLabels[operation]}任务已完成`, "success", key, receipt);
  } catch (cause) {
    if (signal.aborted) return;
    if (operation === "update-self" && job?.result?.request_id && job.state !== "error") {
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
    const outcome = cause instanceof UnconfirmedJob ? "待确认" : "失败";
    notify(app.name + " · " + actionLabels[operation] + outcome, "error", key, cause instanceof Error ? cause.message : "请查看任务与审计");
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

function beginMaintenance(app: AppEntry, operation: MaintenanceAction, plan?: DeploymentPlan) {
  maintenance.value = { app, action: operation, plan };
}

function beginPlatformUpdate(plan: DeploymentPlan, operation: "update-self" | CertificateAction = "update-self") {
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
    operation,
    plan,
  );
}

function openPasswordForm() {
  if (editor.value?.dirty) {
    notify("请先保存或撤销展示配置的修改", "error");
    return;
  }
  changingPassword.value = true;
}

async function leave(home = false) {
  if ((editor.value && !(await editor.value.canLeave())) || signal.aborted) return;
  if (home) emit("home");
  else emit("logout");
}

watch(section, async (next) => {
  refreshCount.value = 0;
  if (next === "展示配置") visitedEditor.value = true;
  if (showAudit.value) {
    auditQuery.value = "page=1&limit=" + pageSize;
    audit.value = [];
    auditTotal.value = 0;
    void refreshAudit();
  } else auditRequest?.abort();
  await nextTick();
  if (!content.value || signal.aborted) return;
  workspace.value!.scrollTop = 0;
  gsap.killTweensOf(content.value);
  if (!matchMedia("(prefers-reduced-motion: reduce)").matches)
    gsap.fromTo(
      content.value,
      { opacity: 0.55, y: 5 },
      { opacity: 1, y: 0, duration: 0.2, ease: "power2.out", clearProps: "transform,opacity" },
    );
});
let auditRequest: AbortController | undefined;
const auditLoading = ref(false);
const refreshCount = ref(0);
function manualRefresh() {
  // 快速响应也让图标转完一圈，数据返回时立即更新。
  refreshCount.value++;
  if (showAudit.value) {
    void refreshAudit();
  } else void props.refresh();
}
async function refreshAudit() {
  auditRequest?.abort();
  auditRequest = new AbortController();
  const auditSignal = AbortSignal.any([signal, auditRequest.signal]);
  auditLoading.value = true;
  auditFailed.value = false;
  try {
    const result = await requestAudit(auditQuery.value, props.token, auditSignal);
    if (!auditSignal.aborted) {
      feedback.value?.dismiss("audit");
      auditPartial.value = result.partial;
      audit.value = result.jobs;
      auditTotal.value = result.total;
    }
  } catch (cause) {
    if (auditSignal.aborted) return;
    auditFailed.value = true;
    if (sessionExpired(cause)) emit("expired");
    else notify("审计记录读取失败", "error", "audit", cause instanceof Error ? cause.message : "请稍后刷新");
  } finally {
    if (!auditSignal.aborted) auditLoading.value = false;
  }
}

const timer = setInterval(() => {
  if (showAudit.value && !document.hidden && !auditLoading.value) void refreshAudit();
}, 30_000);
onBeforeUnmount(() => {
  if (content.value) gsap.killTweensOf(content.value);
  clearInterval(timer);
  controller.abort();
});
</script>

<template>
  <div class="admin-dashboard" :class="{ 'editing-projects': section === '展示配置' && editor?.dirty }">
    <nav aria-label="管理导航">
      <a v-if="isExample" href="./" class="admin-brand" aria-label="返回 PageHub 首页" @click.exact.prevent="leave(true)">
        <Brand />
      </a>
      <a
        v-else
        href="/"
        class="admin-brand"
        target="_blank"
        rel="noopener"
        aria-label="打开 PageHub 首页"
      >
        <Brand /><Icon name="northeast" :size="15" />
      </a>
      <template v-for="item in sections" :key="item.title">
        <span v-if="item.title === '应用管理' || item.title === '任务与审计'" class="nav-heading">
          {{ item.title === "应用管理" ? "工作区" : "运维" }}
        </span>
      <button
        class="nav-item"
        :aria-current="section === item.title ? 'page' : undefined"
        @click="section = item.title"
      >
        <Icon :name="item.icon" :size="17" />{{ item.title }}
        <span v-if="item.title === '应用管理'" class="nav-count">{{ apps.length }}</span>
      </button>
      </template>
      <SelectMenu v-model="section" label="管理模块" :options="modules" />
      <p v-if="isExample" class="demo-hint">
        <Icon name="box" :size="16" />演示环境
        <span>仅本页生效，刷新还原</span>
      </p>
      <button v-if="isExample" class="logout" aria-label="返回门户" title="返回门户" @click="leave(true)">
        <Icon name="home" :size="17" /><span>返回门户</span>
      </button>
      <button class="logout" aria-label="修改密码" title="修改密码" @click="openPasswordForm">
        <Icon name="key" :size="17" /><span>修改密码</span>
      </button>
      <button class="logout" aria-label="退出登录" title="退出登录" @click="leave()">
        <Icon name="logout" :size="17" /><span>退出登录</span>
      </button>
    </nav>
    <main ref="workspace" class="workspace">
      <div class="admin-inner">
        <header class="admin-heading">
          <h1>{{ section }}</h1>
          <span v-if="isExample" class="demo-mobile">演示 · 刷新还原</span>
          <button
            v-if="section === '应用管理' || showAudit"
            class="button admin-refresh"
            :aria-label="showAudit ? '刷新记录' : '刷新状态'"
            :disabled="showAudit ? auditLoading : loading"
            @click="manualRefresh"
          >
            <Icon
              :key="refreshCount"
              name="reset"
              :size="16"
              :class="{ 'refresh-once': refreshCount }"
            />
            <span>{{
              showAudit ? (auditLoading ? "读取中…" : "刷新记录") : loading ? "刷新中…" : "刷新状态"
            }}</span>
          </button>
          <button v-if="section === '应用管理'" class="button primary" :disabled="batching"
            @click="registration = { mode: 'create' }">
            <Icon name="plus" :size="17" />新增应用
          </button>
        </header>
        <div ref="content" class="admin-content">
          <Applications
            v-if="section === '应用管理'"
            :apps="apps" :busy="busy" :loading="loading" :failed="!!catalogError" :batching="batching"
            @action="action" @maintenance="beginMaintenance" @batch="batch"
            @edit="(app, mode, refresh) => registration = { app, mode, refresh }"
          />
          <ProjectManager
            v-if="visitedEditor"
            v-show="section === '展示配置'"
            ref="editor" @notify="notify"
            :settings="settings"
            :apps="apps"
            :token="token"
            @expired="emit('expired')"
            @reload="settings = $event"
            @saved="
              settings = $event;
              notify('展示配置已保存');
            "
          />
          <AuditList v-if="showAudit" :jobs="audit" :total="auditTotal" :loading="auditLoading"
            :failed="auditFailed" :partial="auditPartial" @filter="filterAudit" @terminal="terminal = $event" />
          <DanmakuPanel
            v-if="section === '弹幕管理'"
            open @notify="notify"
            :token="token"
            @expired="emit('expired')"
          />
          <SettingsTransfer v-if="section === '配置迁移'" :settings="settings" :apps="apps" :token="token"
            :unavailable="!!catalogError || loading" :dirty="!!editor?.dirty"
            @notify="(message, tone) => notify(message, tone, 'transfer')" @dismiss="feedback?.dismiss('transfer')"
            @expired="emit('expired')" @saved="settings = $event"
            @review="(template, app) => registration = { template, app, mode: app ? 'replace' : 'create' }" />
          <PlatformMaintenance @notify="notify" v-if="section === '平台维护'" :token="token" :busy="!!busy.self"
            @certificate="beginPlatformUpdate"
            @expired="emit('expired')" @review="beginPlatformUpdate" @audit="section = '任务与审计'" />
        </div>
      </div>
    </main>
    <ToastStack ref="feedback" />
    <ChangePassword v-if="changingPassword" :token="token" @close="changingPassword = false"
      @changed="emit('passwordChanged')" @expired="emit('expired')" />
    <ConfirmDialog ref="confirmation" />
    <DeploymentTerminal v-if="terminal" :key="terminal.id" :job="terminal" :token="token" @expired="emit('expired')"
      @close="terminal = undefined; if (showAudit) refreshAudit()" />
    <RegistrationPanel v-if="registration" :apps="apps" :mode="registration.mode" :app="registration.app" :preset="registration.template" :refresh="registration.refresh"
      :token="token" @close="registration = undefined" @expired="emit('expired')" @submitted="registered" />
    <MaintenancePanel
      v-if="maintenance"
      :key="maintenance.app.id + maintenance.action"
      :app="maintenance.app"
      :action="maintenance.action"
      :preview="maintenance.plan"
      :token="token"
      @close="maintenance = undefined"
      @expired="emit('expired')"
      @submit="submitMaintenance"
    />
  </div>
</template>
