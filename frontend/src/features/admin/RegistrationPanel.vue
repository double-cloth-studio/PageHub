<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { isExample, request, runAction, sessionExpired, UnconfirmedJob } from "../../api/client";
import { actionLabels, type AppEntry, type Job } from "../../models/app";
import Icon from "../../ui/Icon.vue";
import Modal from "../../ui/Modal.vue";
import SelectMenu from "../../ui/SelectMenu.vue";
import ToastStack from "../../ui/ToastStack.vue";
import { applicationTypes, appType, icons, typeOptions, type ApplicationType } from "./applications";
import { checkLabels, registrationAction, typeGroups, type Approval, type Preview, type Registration, type RegistrationMode } from "./registration";
import { initialForm, sourceSpec, normalizeGitHub, githubProblem, isPackage, registrationData, route, uploadKind, validateForm, type Form, type InputMode, type Problem, type Upload } from "./registration-form";
import { downloadSettings, emptyFile, maxTransferBytes, parseSettings, templateOf, type Template } from "./settings-file";
import ConfirmDialog from "../../ui/ConfirmDialog.vue";
import GitHubReview from "./GitHubReview.vue";
import RegistrationFields from "./RegistrationFields.vue";
import "./registration.css";

const props = defineProps<{ mode: RegistrationMode; refresh?: boolean; app?: AppEntry; preset?: Template; token: string; apps: AppEntry[] }>();
const emit = defineEmits<{ close: []; expired: []; submitted: [plan: Preview, job: Job] }>();
const demo = isExample || import.meta.env.MODE === "ui";
const remove = props.mode === "remove";
const create = props.mode === "create";
const refresh = !!props.refresh && !!props.app?.github && props.mode === "replace";
const refreshError = ref("");
const title = refresh ? "从 GitHub 更新" : create ? "新增应用" : remove ? "移除应用" : "编辑应用";
const area = ref<HTMLElement>();
const feedback = ref<InstanceType<typeof ToastStack>>();
const picker = ref<HTMLInputElement>();
const confirm = ref<InstanceType<typeof ConfirmDialog>>();
function makeForm(preset?: Template): Form {
  const form = initialForm(props.app ? appType(props.app) : preset?.type || "static", props.app);
  if (preset) Object.assign(form, preset, { input: preset.github ? "github" : "form",
    github: preset.github ? sourceSpec(preset.github) : form.github });
  return form;
}
const f = ref<Form>(makeForm(props.preset));
const drafts = new Map<ApplicationType, Form>();
const type = computed({ get: () => f.value.type, set: choose });
const controller = new AbortController();
const { signal } = controller;
const pending = ref("");
const problem = ref<Problem>();
const approval = reactive({ id: "", password: "", fields: [] as string[], backup: "", verified: false });
const plan = ref<Preview>();
const change = ref<Registration>();
const review = computed(() => !!plan.value || remove || refresh);
const disabled = computed(() => !!pending.value || (!!plan.value && (
  approval.id !== plan.value.id || (!isExample && !approval.password) ||
  (plan.value.needsMaintenance && (!approval.backup || !approval.verified)) ||
  plan.value.reviewFields?.some(field => !approval.fields.includes(field)))));
const submitLabel = computed(() => {
  if (pending.value) return pending.value;
  if (!review.value) return "预览变更";
  if (!plan.value) return refresh ? "重新检查" : "重新预览";
  if (refresh) return "确认更新";
  return remove ? "确认移除" : create ? "确认新增" : "确认修改";
});
const displayPath = computed(() => plan.value?.path || (f.value.input !== "package" && route(f.value)));
const exampleFile = computed(() => uploadKind(f.value) && !f.value.upload);
function exportTemplate() {
  try {
    if (!f.value.name || !f.value.id) return warn("请先填写应用名称和 ID");
    downloadSettings({ ...emptyFile(), applications: [templateOf(f.value,true)] }, f.value.id);
    feedback.value?.show("已生成表单配置，不含安装文件、YAML 正文、主机目录和凭据");
  } catch (cause) { fail(cause); }
}
async function loadTemplate(file: File) {
  if (pending.value) return;
  pending.value = "正在读取…";
  try {
    if (file.size > maxTransferBytes) return warn("配置不能超过 16 MiB");
    const data = parseSettings(await file.text());
    if (data.applications?.length !== 1) return warn("请选择单个应用模板，多个应用请通过配置迁移导入");
    const item = data.applications[0]!;
    if (!create && (props.app?.id !== item.id || type.value !== item.type)) return warn("模板的类型或 ID 与当前应用不符");
    if (!await confirm.value?.ask("载入应用配置？", applicationTypes[item.type] + " · " + item.name + " · " + item.path +
      "。将替换这一类型的表单草稿，请重新选择安装文件。", "载入配置", [], true) || signal.aborted) return;
    if (type.value !== item.type) drafts.set(type.value, f.value);
    discard(type.value === item.type ? f.value.upload : drafts.get(item.type)?.upload);
    drafts.delete(item.type);
    f.value = makeForm(item);
    focusArea();
    feedback.value?.show("已载入模板，请核对内容并补齐安装文件");
  } catch (cause) { fail(cause); }
  finally { pending.value = ""; }
}
function choose(value: ApplicationType) {
  if (pending.value || !create || type.value === value) return;
  drafts.set(f.value.type, f.value);
  f.value = drafts.get(value) || initialForm(value);
  focusArea();
}
function focusArea() {
  problem.value = undefined;
  feedback.value?.dismiss("form");
  nextTick(() => {
    if (area.value) area.value.scrollTop = 0;
    area.value?.focus({ preventScroll: true });
  });
}
function close() {
  if (pending.value !== "正在提交…") emit("close");
}
function resetSecrets() {
  approval.password = "";
}
function back() {
  if (!plan.value || remove || refresh) return close();
  plan.value = undefined;
  approval.id = "";
  approval.fields = [];
  approval.backup = "";
  approval.verified = false;
  resetSecrets();
  focusArea();
}
function warn(text: string) {
  feedback.value?.show(text, "error", "form");
}
function invalid(issue: Problem) {
  problem.value = issue;
  warn(issue[1]);
  nextTick(() => {
    const target = area.value?.querySelector<HTMLElement>('[aria-invalid="true"]');
    const input = target?.querySelector<HTMLElement>("button") || target;
    input?.focus({ preventScroll: true });
    input?.scrollIntoView({ block: "nearest" });
  });
}
function fail(cause: unknown) {
  if (signal.aborted) return;
  if (sessionExpired(cause) && !plan.value) return emit("expired");
  warn(cause instanceof Error ? cause.message : "请求失败，请稍后重试");
}
const submittedArchives = new Set<string>();
function discard(upload?: Upload) {
  if (!upload?.token || submittedArchives.has(upload.token)) return;
  // 已交给任务的文件由 Runner 清理，其他暂存凭据随弹窗释放，离线时仍有过期保护。
  void request("/admin/api/archives/discard", props.token, "POST", undefined, { token: upload.token }).catch(() => {});
}
function clear() {
  discard(f.value.upload);
  f.value.upload = undefined;
  if (isPackage(f.value) && create) f.value.id = "";
  if (type.value === "node" && f.value.input !== "github") f.value.script = "";
}
function source(mode: InputMode) {
  if (pending.value || f.value.input === mode) return;
  clear();
  f.value.input = mode;
  f.value.composeFile = "compose.yaml";
  focusArea();
}

async function readGitHub() {
  if (pending.value) return false;
  const data = f.value;
  normalizeGitHub(data.github);
  const source = sourceSpec(data.github);
  const message = githubProblem(source, data.type);
  if (message) {
    if (refresh) refreshError.value = message;
    else invalid(["github", message]);
    return false;
  }
  const script = data.script;
  problem.value = undefined;
  feedback.value?.dismiss("form");
  refreshError.value = "";
  pending.value = "正在读取 GitHub…";
  try {
    const receipt = await request<Upload>("/admin/api/github/resolve", props.token, "POST", signal, { type: data.type, source });
    const g = receipt.github;
    if (!receipt.token || !g?.revision || !g.sha256 ||
        (source.package && (!receipt.id || receipt.kind !== data.type || (!create && receipt.id !== data.id))) ||
        (data.type === "node" && !receipt.scripts?.length)) {
      discard(receipt);
      throw new Error("读取的来源与当前应用不匹配，请核对仓库、应用 ID 和类型");
    }
    const filename = g.filename || (g.kind === "ghcr" ? "ghcr.io/" : "github.com/") + g.repository;
    data.upload = { ...receipt, filename };
    if (create) {
      const short = g.repository.split("/").pop()!;
      if (source.package) data.id = receipt.id!;
      else if (!data.id) data.id = short.toLowerCase().replace(/[^a-z0-9-]+/g,"-").slice(0,48);
      if (!data.name) data.name = short;
    }
    if (data.type === "node" && !refresh) {
      const scripts = receipt.scripts!;
      data.script = scripts.includes(script) ? script : scripts.includes("start") ? "start" : scripts.length === 1 ? scripts[0]! : "";
    }
    if (/\.ya?ml$/i.test(filename)) data.composeFile = "compose.yaml";
    return true;
  } catch (cause) {
    if (refresh && !sessionExpired(cause)) refreshError.value = cause instanceof Error ? cause.message : "暂时无法连接 GitHub";
    else fail(cause);
    return false;
  } finally {
    pending.value = "";
  }
}
async function upload(file: File) {
  if (pending.value) return;
  const data = f.value;
  const kind = uploadKind(data);
  const format = /\.tar\.gz$/i.test(file.name) ? "tar.gz" : /\.zip$/i.test(file.name) ? "zip" :
    kind === "static" && /\.html?$/i.test(file.name) ? "html" :
    (kind === "compose" || data.input === "editor") && /\.ya?ml$/i.test(file.name) ? "yaml" : "";
  if (!format || !file.size || file.size > 64 * 1024 * 1024) {
    invalid(["upload", "请核对文件格式，文件不可为空且最大为 64 MiB"]);
    return false;
  }
  problem.value = undefined;
  feedback.value?.dismiss("form");
  const suffix = kind === "node" ? "?node=1" : kind === "package" ? "?manifest=1" : "";
  const previousScript = data.script;
  clear();
  pending.value = "正在上传…";
  try {
    const receipt = demo ? { token: "", sha256: "" } as Upload : await request<Upload>(
      "/admin/api/archives/" + format + suffix, props.token, "POST", signal, file,
    );
    if (!demo && (!receipt.token || !receipt.sha256 || (kind === "node" && !receipt.scripts?.length) ||
      (kind === "package" && (!receipt.id || receipt.kind !== data.type || (!create && data.id !== receipt.id))))) {
      discard(receipt);
      invalid(["upload", "文件与应用类型或 ID 不匹配，请重新选择"]);
      return false;
    }
    data.upload = { ...receipt, filename: file.name, bytes: file.size };
    if (kind === "package" && create) data.id = receipt.id || file.name.split(".")[0]!.toLowerCase();
    if (kind === "node") {
      const scripts = receipt.scripts ?? ["start"];
      data.script = scripts.includes(previousScript) ? previousScript : scripts.includes("start") ? "start" :
        scripts.length === 1 ? scripts[0]! : "";
    }
    if (format === "html") data.staticDir = "";
    if (format === "yaml") data.composeFile = "compose.yaml";
    if (!data.id && create) {
      const base = file.name.toLowerCase().replace(/\.(zip|tar\.gz|html?|ya?ml)$/,"").replace(/[^a-z0-9-]+/g,"-");
      if (/^[a-z][a-z0-9-]{1,47}$/.test(base) && !["index","compose","dist"].includes(base)) data.id = base;
    }
    return true;
  } catch (cause) {
    fail(cause);
    return false;
  } finally {
    pending.value = "";
  }
}
function sample() {
  const data = f.value;
  if (data.input === "github") {
    clear();
    const spec = data.github;
    spec.repository = "example/" + data.type + "-site";
    if (spec.kind === "release") spec.asset = "web-*.zip";
    void readGitHub();
    return;
  }
  const stem = "sample-" + data.type;
  let id = stem, index = 2;
  while (props.apps.some(app => app.id === id || app.path === "/" + id + "/")) id = stem + "-" + index++;
  data.id = id;
  data.name = {
    static: "摄影作品集", image: "在线白板", compose: "团队知识库", node: "创意工作台",
    external: "活动日历", "external-compose": "资料归档", "managed-static": "产品手册", "managed-compose": "协作看板",
  }[data.type];
  data.path = "";
  data.project = "journal";
  data.directory = "/srv/journal";
  data.upstream = "http://journal:8080";
  data.image = "registry.example.org/web@sha256:" + "a".repeat(64);
  data.script = "serve";
  data.yaml = "services:\n  web:\n    image: " + data.image;
  if (uploadKind(data)) data.upload = {
    filename: id + ".zip", token: "", sha256: "", bytes: 18342,
  };
  problem.value = undefined;
  feedback.value?.dismiss("form");
}
function check(): Problem | undefined {
  const issue = validateForm(f.value, create, demo);
  if (issue) return issue;
  if (create && props.apps.some(app => app.id === f.value.id)) return ["id", "此应用 ID 已登记，请更换 ID"];
  const path = route(f.value);
  if (!isPackage(f.value) && props.apps.some(app => app.id !== props.app?.id &&
    (path.startsWith(app.path) || app.path.startsWith(path)))) return ["path", "访问路径与已登记应用重叠，请更换路径"];
}
async function submit() {
  if (disabled.value) return;
  feedback.value?.dismiss("form");
  try {
    if (!plan.value || !change.value) {
      if (refresh) {
        if (f.value.upload) clear();
        if (!await readGitHub() || signal.aborted) return;
      } else if (!remove) {
        if (f.value.input === "github" && !f.value.upload && !await readGitHub()) return;
        const issue = check();
        if (issue) return invalid(issue);
        if (f.value.input === "editor" && !await upload(new File([f.value.yaml], "compose.yaml"))) return;
      }
      pending.value = "正在预检…";
      change.value = registrationData(f.value, props.mode, demo);
      if (refresh) change.value.refresh = true;
      plan.value = await request<Preview>("/admin/api/registrations/preview",
        props.token, "POST", signal, { change: change.value });
      focusArea();
    } else {
      pending.value = "正在提交…";
      const payload: Approval = {
        change: change.value, confirm_id: approval.id, approved_plan_sha256: plan.value.sha256,
        password: isExample ? "example" : approval.password,
        maintenance: plan.value.needsMaintenance ?
          { backup: approval.backup, restore_verified: approval.verified } : undefined,
        reviewed: plan.value.reviewFields?.filter(field => approval.fields.includes(field)),
      };
      // 发送后即可能排队。只有明确拒绝时才能随弹窗释放该暂存文件。
      const archive = change.value.archive;
      if (archive && submittedArchives.has(archive))
        throw new UnconfirmedJob("该文件已提交，请先查看任务与审计，避免重复操作");
      if (archive) submittedArchives.add(archive);
      const job = await runAction(plan.value.id, registrationAction[props.mode], props.token, payload, signal).catch((cause) => {
        if (archive && !signal.aborted && !(cause instanceof UnconfirmedJob)) submittedArchives.delete(archive);
        throw cause;
      });
      if (!signal.aborted) emit("submitted", plan.value, job);
    }
  } catch (cause) {
    if (refresh && !plan.value && !sessionExpired(cause)) {
      const message = cause instanceof Error ? cause.message : "";
      refreshError.value = message.includes("无需重复") ? "已是最新版本，部署内容没有变化。" : message || "暂时无法检查更新";
    }
    else fail(cause);
  } finally {
    resetSecrets();
    pending.value = "";
  }
}
watch(() => problem.value && [problem.value[0], f.value[problem.value[0]]], (current, last) => {
  if (current && last && current[0] === last[0] && current[1] !== last[1]) {
    problem.value = undefined;
    feedback.value?.dismiss("form");
  }
});
onMounted(() => { if (remove || refresh) void submit(); });
onBeforeUnmount(() => {
  controller.abort();
  resetSecrets();
  drafts.set(f.value.type, f.value);
  for (const data of drafts.values()) discard(data.upload);
});
</script>

<template>
  <Modal class="registration" :class="{ reviewing: review, editing: !create }" :label="title" @close="close">
    <form novalidate @submit.prevent="submit">
      <header>
        <h2>{{ title }}</h2>
        <template v-if="!remove && !refresh">
          <span class="step" :class="{ current: !review }">填写配置</span><Icon name="arrow" :size="15" />
          <span class="step" :class="{ current: review }">核对变更</span>
        </template>
        <div v-if="!review" class="template-actions">
          <input ref="picker" hidden type="file" accept=".json,application/json" aria-label="选择应用模板"
            @change="if (picker?.files?.[0]) loadTemplate(picker.files[0]); if (picker) picker.value = ''" />
          <button class="icon-button" type="button" :disabled="!!pending" aria-label="导入应用配置" title="导入应用配置" @click="picker?.click()">
            <Icon name="upload" :size="17" />
          </button>
          <button class="icon-button" type="button" :disabled="!!pending || f.input === 'package'" aria-label="导出应用配置" title="导出应用配置"
            @click="exportTemplate"><Icon name="restore" :size="17" /></button>
        </div>
        <button type="button" class="icon-button" aria-label="关闭" @click="close"><Icon name="close" /></button>
      </header>
      <div class="registration-layout">
        <aside v-if="create && !review" class="type-rail" aria-label="应用类型">
          <section v-for="group in typeGroups" :key="group.title">
            <h3>{{ group.title }}</h3>
            <button type="button" v-for="value in group.types" :key="value" :aria-pressed="type === value"
              :disabled="!!pending" @click="choose(value)">
              <Icon :name="icons[value]" :size="17"/>{{ applicationTypes[value] }}
            </button>
          </section>
        </aside>
        <div v-if="create && !review" class="type-compact">
          <SelectMenu v-model="type" :options="typeOptions" label="新增应用类型" :disabled="!!pending" />
        </div>
        <div ref="area" class="registration-scroll" tabindex="-1">
          <RegistrationFields v-if="!review" :key="type" v-model="f" :create="create" :demo="demo" :pending="pending"
            :problem="problem" @resolve="readGitHub" @source="source" @invalid="warn" @upload="upload" @clear="clear" />
          <template v-else-if="plan">
            <div class="registration-summary">
              <Icon :name="icons[type]" :size="23" />
              <div><h3>{{ plan.name }}</h3><span>{{ applicationTypes[type] }} · {{ plan.id }}</span></div>
            </div>
            <GitHubReview v-if="plan.github" :target="plan.github" :current="refresh ? app?.github : undefined" :demo="demo" />
            <dl v-if="!remove">
              <dt>访问路径</dt><dd><s v-if="app && app.path !== plan.path">{{ app.path }}</s> <code>{{ plan.path }}</code></dd>
              <dt>访问权限</dt><dd>{{ plan.visibility === "public" ? "公开访问" : "私有" }}</dd>
              <dt>启动方式</dt><dd>{{ type.startsWith('external') ? '由原服务管理' : plan.startup === "always" ? "常驻运行" : "按需启动" }}
                <code v-if="type === 'node'"> · {{ f.script === "start" ? "npm start" : "npm run " + f.script }}</code></dd>
              <template v-if="plan.actions?.length"><dt>允许操作</dt>
                <dd>{{ plan.actions.map((op) => actionLabels[op]).join("、") }}</dd></template>
              <template v-if="plan.version"><dt>应用版本</dt><dd><code>{{ plan.version }}</code></dd></template>
              <template v-if="f.upload && !plan.github"><dt>所选文件</dt><dd>{{ f.upload.filename }}</dd></template>
            </dl>
            <details v-if="!demo && !remove" class="digests">
              <summary>{{ plan.github ? '查看完整版本和 SHA-256 摘要' : '查看 SHA-256 摘要' }}</summary>
              <template v-if="refresh && app?.github">当前版本<code>{{ app.github.revision }}</code></template>
              <template v-if="plan.github">目标版本<code>{{ plan.github.revision }}</code></template>
              <template v-if="f.upload">{{ plan.github ? "GitHub 产物" : "上传文件" }}<code>{{ f.upload.sha256 }}</code></template>
              <template v-if="plan.source">变更来源<code>{{ plan.source }}</code></template>
              审批计划<code>{{ plan.sha256 }}</code>
            </details>
            <div v-if="plan.configSha256" class="approval-fields">
              <strong>核对原工程权限</strong>
              <code>{{ plan.configSha256 }}</code>
              <p>请对照原工程配置逐项授权，挂载与环境值不会在页面显示。</p>
              <label v-for="field in plan.reviewFields" :key="field" class="confirm-line">
                <input v-model="approval.fields" class="select-row" type="checkbox" :disabled="!!pending" :value="field" />{{ field }}
              </label>
            </div>
            <p v-if="plan.warnings?.length" class="registration-hint">
              请核对以下预检项并确认服务可达。{{ plan.warnings.map((key) => checkLabels[key] || key).join("、") }}
            </p>
            <p class="registration-hint">
              <Icon :name="demo && !remove ? 'box' : 'alert'" :size="17" />
              <span v-if="remove">移除登记并关闭 {{ plan.path }} 入口。{{ type.startsWith('external') ? '外部服务仍由原部署工具管理。' : '保留数据卷。' }}</span>
              <span v-else-if="demo">仅使用演示数据，刷新后还原。请勿输入真实密码。</span>
              <span v-else>请核实来源。公开应用与门户共享站点权限。{{ !create ? "切换版本可能短暂中断服务。" : "展示前仍需满足准入要求。" }}</span>
            </p>
            <p v-if="create && plan.startup === 'always' && ['node','image','compose','managed-compose'].includes(type)"
              class="registration-hint" style="color:var(--muted)">
              <Icon name="terminal" :size="17" />启动时如需交互，可在部署终端按提示回答。
            </p>
            <section v-if="plan.needsMaintenance" class="maintenance-proof">
              <h3><Icon name="archive" :size="16" />确认备份与维护时间</h3>
              <label>备份位置或可追溯的记录编号
                <input v-model.trim="approval.backup" @input="approval.verified = false" maxlength="240" placeholder="填写已验证的备份记录，请勿输入密码或密钥"
                  :disabled="!!pending" autocomplete="off" spellcheck="false" />
              </label>
              <label class="confirm-line">
                <input v-model="approval.verified" class="select-row" type="checkbox" :disabled="!!pending || !approval.backup" />
                我已验证当前版本的备份可恢复，同意在接下来 15 分钟内开始维护
              </label>
            </section>
            <div class="confirm-inputs">
              <label>输入 {{ plan.id }} 确认
                <input v-model.trim="approval.id" autocomplete="off" :placeholder="plan.id" :disabled="!!pending" />
              </label>
              <label v-if="!isExample">管理员密码
                <input v-model="approval.password" type="password" autocomplete="current-password" :disabled="!!pending" />
              </label>
            </div>
          </template>
          <div v-else-if="refresh" class="check-source" aria-live="polite">
            <Icon name="github" :size="28" />
            <div><h3>{{ app?.name }}</h3><code>{{ app?.github?.repository }}</code></div>
            <p>{{ pending || refreshError || "正在检查版本…" }}</p>
          </div>
          <p v-else class="registration-hint">{{ pending || "暂时无法取得移除计划" }}</p>
        </div>
      </div>
      <footer>
        <div v-if="demo && !review" class="sample">
          <button v-if="create" type="button" class="text-button" :disabled="!!pending" @click="sample">
            <Icon name="box" :size="16" />填入示例
          </button>
          <span class="sample-mobile" v-if="!create">演示环境</span>
          <span>{{ exampleFile ? '演示时可跳过文件，所选文件不会上传' : '演示环境，不执行真实部署' }}</span>
        </div>
        <code v-else-if="!remove && displayPath" class="route-copy" :title="displayPath">{{ displayPath }}</code>
        <button type="button" class="text-button" :disabled="!!pending" @click="back">
          {{ refresh ? '关闭' : review && !remove ? '上一步' : '取消' }}
        </button>
        <button type="submit" class="button" :class="remove ? 'danger' : 'primary'" :disabled="disabled">
          {{ submitLabel }}<Icon v-if="!pending" :name="remove ? 'trash' : plan ? 'check' : 'arrow'" :size="16" />
        </button>
      </footer>
    </form>
    <ToastStack ref="feedback" />
    <ConfirmDialog ref="confirm" />
  </Modal>
</template>
