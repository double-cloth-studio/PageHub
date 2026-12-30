<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from "vue";
import { isExample, request, runAction, sessionExpired, waitForJob } from "../../api/client";
import {
  actionLabels,
  type Action,
  type AppEntry,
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
import AuditList from "./AuditList.vue";
import DanmakuPanel from "../social/DanmakuPanel.vue";
import "./admin.css";
import Applications from "./Applications.vue";
import RegistrationPanel from "./RegistrationPanel.vue";
import type { RegistrationMode } from "./registration";
import PlatformMaintenance from "./PlatformMaintenance.vue";
import MaintenancePanel from "./MaintenancePanel.vue";
import ProjectManager from "./ProjectManager.vue";

const props = defineProps<{
  apps: AppEntry[];
  token: string;
  loading: boolean;
  catalogError: string;
  refresh: (force?: boolean) => Promise<void>;
}>();
const emit = defineEmits<{ logout: [message?: string]; expired: [] }>();
const settings = defineModel<Presentation>("settings", { required: true });
const error = defineModel<string>("error", { required: true });
const notice = defineModel<string>("notice", { required: true });
const busy = defineModel<Record<string, boolean>>("busy", { required: true });
const controller = new AbortController();
const { signal } = controller;
const sections = [
  { title: "应用管理", icon: "grid" },
  { title: "展示配置", icon: "settings" },
  { title: "任务与审计", icon: "tasks" },
  { title: "弹幕管理", icon: "message" },
  { title: "平台维护", icon: "tools" },
] as const;
type Section = (typeof sections)[number]["title"];
const section = ref<Section>("应用管理");
const confirmation = ref<InstanceType<typeof ConfirmDialog>>();
const modules = sections.map((item) => ({ ...item, value: item.title }));
const exitLabel = isExample ? "返回门户" : "退出登录";
const workspace = ref<HTMLElement>();
const content = ref<HTMLElement>();
const editor = ref<InstanceType<typeof ProjectManager>>();
const visitedEditor = ref(false);
const auditFailed = ref(false);
const auditPartial = ref(false);
const audit = ref<Job[]>([]);
const auditTotal = ref(0);
const auditQuery = ref("page=1&limit=" + pageSize);
function filterAudit(params: string) {
  auditQuery.value = params;
  void refreshAudit();
}
const showAudit = computed(() => section.value === "任务与审计");
const maintenance = ref<{ app: AppEntry; action: MaintenanceAction; plan?: DeploymentPlan }>();
const registration = ref<{ mode: RegistrationMode; app?: AppEntry }>();
function registered(plan: Pick<AppEntry, "name" | "id">, job: Job) {
  registration.value = undefined;
  void action(plan, job.action, undefined, job);
}
const batching = ref(false);
async function batch(apps: AppEntry[], op: Operation) {
  if (batching.value) return;
  const targets = apps.filter((app) => app.actions?.includes(op) && !busy.value[app.id]);
  const label = actionLabels[op];
  if (!targets.length || !(await confirmation.value?.ask(
    `批量${label} ${targets.length} 个应用？`,
    targets.map((app) => app.name).join("、") +
      (apps.length > targets.length ? `。跳过 ${apps.length - targets.length} 个未授权或忙碌的应用` : "") +
      (op === "start" ? "。" : "。现有连接可能中断。"),
    "确认" + label,
  )) || signal.aborted) return;
  batching.value = true;
  error.value = "";
  const failures: string[] = [];
  let completed = 0;
  // Runner 的生命周期任务共享平台锁，逐项等待终态，最后统一刷新状态。
  try {
    for (const app of targets) {
      if (signal.aborted) return;
      const current = props.apps.find((entry) => entry.id === app.id);
      if (!current?.actions?.includes(op) || busy.value[app.id]) {
        failures.push(app.name + "（状态已变更）");
        continue;
      }
      busy.value[app.id] = true;
      notice.value = `${label} ${app.name} · ${completed + failures.length + 1} / ${targets.length}`;
      try {
        const job = await runAction(app.id, op, props.token, undefined, signal);
        await waitForJob(job, props.token, signal, () => {});
        completed++;
      } catch (cause) {
        if (signal.aborted) return;
        if (sessionExpired(cause)) return emit("expired");
        failures.push(app.name + "（" + (cause instanceof Error ? cause.message : "任务失败") + "）");
      } finally {
        if (!signal.aborted) delete busy.value[app.id];
      }
    }
    const skipped = apps.length - targets.length;
    notice.value = [
      `批量${label}完成 · 成功 ${completed} 项`,
      failures.length ? `失败 ${failures.length} 项` : "",
      skipped ? `跳过 ${skipped} 项` : "",
    ].filter(Boolean).join("，");
    error.value = failures.join("、");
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
  if (
    !submitted && !approval &&
    operation !== "start" &&
    !(await confirmation.value?.ask(
      `${actionLabels[operation]} ${app.name}？`,
      "当前连接可能中断。",
      "确认" + actionLabels[operation],
    ))
  )
    return;
  busy.value[app.id] = true;
  error.value = "";
  notice.value = "";
  let job: Job | undefined;
  notice.value = `${app.name} · 正在提交${actionLabels[operation]}任务…`;
  if (operation === "update-self") section.value = "任务与审计";
  try {
    job = submitted ?? await runAction(app.id, operation, props.token, approval, signal);
    if (signal.aborted) return;
    notice.value = `${app.name} · 任务已排队`;
    if (showAudit.value) void refreshAudit();
    if (operation === "stop") app.state = "stopping";
    if (operation === "start" || operation === "restart") app.state = "starting";
    job = await waitForJob(job, props.token, signal, (next) => {
      job = next;
      notice.value = `${app.name} · ${next.state === "queued" ? "任务已排队" : next.state === "running" ? "任务执行中" : "正在确认运行状态"}`;
    });
    if (signal.aborted) return;
    await props.refresh(true);
    if (signal.aborted) return;
    if ((submitted || operation === "uninstall") && !editor.value?.dirty) {
      try {
        const updated = await request<Presentation>("/admin/api/portal", props.token, "GET", signal);
        if (!editor.value?.dirty && !signal.aborted) settings.value = updated;
      } catch (cause) {
        if (signal.aborted) return;
        if (sessionExpired(cause)) return emit("expired");
        error.value = "应用任务已完成，展示配置读取失败，请重新加载";
      }
    }
    const receipt = job.result?.backup ? ` · 已验证备份 ${job.result.backup}` : "";
    notice.value = `${app.name} · ${actionLabels[operation]}任务已完成${receipt}`;
  } catch (cause) {
    if (signal.aborted) return;
    notice.value = "";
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

function beginMaintenance(app: AppEntry, operation: MaintenanceAction, plan?: DeploymentPlan) {
  notice.value = "";
  error.value = "";
  maintenance.value = { app, action: operation, plan };
}

function beginPlatformUpdate(plan: DeploymentPlan) {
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
    plan,
  );
}

async function logout() {
  if ((!editor.value || (await editor.value.canLeave())) && !signal.aborted) emit("logout");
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
    error.value = "";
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
    const result = await request<{ jobs: Job[]; total: number; partial: boolean }>(
      "/admin/api/audit?" + auditQuery.value, props.token, "GET", auditSignal,
    );
    if (!auditSignal.aborted) {
      auditPartial.value = result.partial;
      audit.value = result.jobs;
      auditTotal.value = result.total;
    }
  } catch (cause) {
    if (auditSignal.aborted) return;
    auditFailed.value = true;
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
  if (content.value) gsap.killTweensOf(content.value);
  clearInterval(timer);
  controller.abort();
});
</script>

<template>
  <div class="admin-dashboard">
    <nav aria-label="管理导航">
      <a
        v-if="isExample"
        href="./"
        class="admin-brand"
        aria-label="返回门户"
        @click.prevent="logout"
      >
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
        <Brand />
      </a>
      <button
        v-for="item in sections"
        :key="item.title"
        class="nav-item"
        :aria-current="section === item.title ? 'page' : undefined"
        @click="section = item.title"
      >
        <Icon :name="item.icon" :size="19" />{{ item.title }}
      </button>
      <SelectMenu v-model="section" label="管理模块" :options="modules" />
      <p v-if="isExample" class="demo-hint">
        <Icon name="box" :size="16" />演示环境
        <span>仅当前标签页生效，刷新还原</span>
      </p>
      <button class="logout" :aria-label="exitLabel" :title="exitLabel" @click="logout">
        <Icon :name="isExample ? 'back' : 'logout'" :size="18" /><span>{{ exitLabel }}</span>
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
        <div class="feedback">
          <p v-if="catalogError" class="message error" role="alert">
            {{ catalogError
            }}<button class="text-button" :disabled="loading" @click="refresh(true)">重试</button>
          </p>
          <p v-if="error" class="message error" role="alert">
            <Icon name="alert" :size="18" /><span>{{ error }}</span><button class="icon-button" aria-label="关闭错误提示" @click="error = ''">
              <Icon name="close" />
            </button>
          </p>
          <p v-if="notice" class="message" role="status">
            <Icon :name="batching || Object.keys(busy).length ? 'clock' : 'check'" :size="18" />
            <span>{{ notice }}</span><button class="icon-button" aria-label="关闭通知" @click="notice = ''">
              <Icon name="close" />
            </button>
          </p>
        </div>
        <div ref="content" class="admin-content">
          <Applications
            v-if="section === '应用管理'"
            :apps="apps" :busy="busy" :loading="loading" :failed="!!catalogError" :batching="batching"
            @action="action" @maintenance="beginMaintenance" @batch="batch"
            @edit="(app, mode) => registration = { app, mode }"
          />
          <ProjectManager
            v-if="visitedEditor"
            v-show="section === '展示配置'"
            ref="editor"
            :settings="settings"
            :apps="apps"
            :token="token"
            @expired="emit('expired')"
            @reload="settings = $event"
            @saved="
              settings = $event;
              notice = '展示配置已保存';
            "
          />
          <AuditList v-if="showAudit" :jobs="audit" :total="auditTotal" :loading="auditLoading"
            :failed="auditFailed" :partial="auditPartial" @filter="filterAudit" />
          <DanmakuPanel
            v-if="section === '弹幕管理'"
            open
            :token="token"
            @expired="emit('expired')"
          />
          <PlatformMaintenance v-if="section === '平台维护'" :token="token" :busy="!!busy.self"
            @expired="emit('expired')" @review="beginPlatformUpdate" @audit="section = '任务与审计'" />
        </div>
      </div>
    </main>
    <ConfirmDialog ref="confirmation" />
    <RegistrationPanel v-if="registration" :mode="registration.mode" :app="registration.app"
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
