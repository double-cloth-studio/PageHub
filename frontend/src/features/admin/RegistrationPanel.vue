<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { isExample, request, runAction, sessionExpired } from "../../api/client";
import { actionLabels, type AppEntry, type Job } from "../../models/app";
import Icon from "../../ui/Icon.vue";
import Modal from "../../ui/Modal.vue";
import { applicationTypes, appType, icons, type ApplicationType } from "./applications";
import {
  checkLabels, registrationAction, typeGroups, typeSummary,
  type Approval, type Preview, type Registration, type RegistrationMode,
} from "./registration";

const props = defineProps<{ mode: RegistrationMode; app?: AppEntry; token: string }>();
const emit = defineEmits<{ close: []; expired: []; submitted: [plan: Preview, job: Job] }>();
const demo = isExample || import.meta.env.MODE === "ui";
const remove = props.mode === "remove";
const create = props.mode === "create";
const title = create ? "新增应用" : remove ? "移除应用" : "编辑应用";
const step = ref(create ? 0 : remove ? 2 : 1);
const area = ref<HTMLElement>();
const type = ref<ApplicationType>(props.app ? appType(props.app) : "static");
const git = computed(() => type.value.startsWith("managed-"));
const node = computed(() => type.value === "node");
const inline = computed(() => ["external", "image"].includes(type.value));
const usePackage = ref(false);
const needsFile = computed(() => !demo && !git.value && (!inline.value || usePackage.value));
const manual = computed(() => !needsFile.value || node.value);
const id = ref(props.app?.id ?? "");
const name = ref(props.app?.name ?? "");
const description = ref(props.app?.description ?? "");
const path = ref(props.app?.path ?? "");
const branch = ref("");
const port = ref<number | "">(create ? 3000 : "");
const health = ref(create ? "/" : "");
const image = ref("");
const upstream = ref("");
const visibility = ref<"public" | "private">(props.app?.visibility ?? "public");
const routeMode = ref<"strip_prefix" | "preserve_prefix" | "">(create ? "strip_prefix" : "");
const startup = ref<AppEntry["startup"]>(props.app?.startup ?? "always");
const script = ref(props.app?.npmScript ?? "start");
const command = computed(() => script.value === "start" ? "npm start" : "npm run " + script.value);
const canSetStartup = computed(() => ["managed-compose", "image", "compose"].includes(type.value));
const file = ref<File>();
interface Receipt { token: string; sha256: string; scripts?: string[] }
const archive = ref<Receipt>();
const controller = new AbortController();
const { signal } = controller;
const pending = ref("");
const error = ref("");
const confirmation = ref("");
const password = ref("");
const change = ref<Registration>();
const plan = ref<Preview>();
const disabled = computed(() => !!pending.value || (step.value === 1 && needsFile.value && !archive.value) ||
  (step.value === 2 && !!plan.value && (confirmation.value !== id.value || (!isExample && !password.value))));
const submitLabel = computed(() => {
  if (pending.value) return pending.value;
  if (step.value === 1) return "预览变更";
  if (!plan.value) return "重新预览";
  return remove ? "确认移除" : create ? "确认新增" : "确认修改";
});
function go(index: number) {
  step.value = index;
  error.value = "";
  confirmation.value = password.value = "";
  nextTick(() => {
    if (area.value) area.value.scrollTop = 0;
    area.value?.focus({ preventScroll: true });
  });
}
function choose(value: ApplicationType) {
  if (type.value !== value) {
    archive.value = file.value = undefined;
    script.value = "start";
    usePackage.value = false;
    image.value = upstream.value = branch.value = "";
    startup.value = "always";
  }
  type.value = value;
  go(1);
}
function close() {
  if (pending.value !== "正在提交…") emit("close");
}
function back() {
  if (remove || (!create && step.value === 1)) return close();
  plan.value = undefined;
  go(step.value - 1);
}
function problem(cause: unknown) {
  if (signal.aborted) return;
  if (sessionExpired(cause) && !plan.value) return emit("expired");
  error.value = cause instanceof Error ? cause.message : "请求失败，请稍后重试";
}
async function upload(selected?: File) {
  if (!selected || pending.value) return;
  archive.value = undefined;
  file.value = selected;
  error.value = "";
  const format = selected.name.toLowerCase().endsWith(".tar.gz") ? "tar.gz" : "zip";
  if (!/\.(zip|tar\.gz)$/i.test(selected.name) || !selected.size || selected.size > 64 * 1024 * 1024) {
    error.value = "请选择不超过 64 MiB 的 ZIP 或 TAR.GZ 文件";
    return;
  }
  pending.value = "正在上传…";
  try {
    const receipt = await request<Receipt>(
      "/admin/api/archives/" + format + (node.value ? "?node=1" : ""), props.token, "POST", signal, selected,
    );
    archive.value = receipt;
    if (node.value && receipt.scripts?.length)
      script.value = receipt.scripts.includes(script.value) ? script.value : "";
  } catch (cause) {
    problem(cause);
  } finally {
    pending.value = "";
  }
}
function buildChange(): Registration {
  const c: Registration = { id: id.value, mode: props.mode, type: type.value };
  if (remove) return c;
  if (needsFile.value) c.archive = archive.value?.token;
  if (manual.value) {
    c.name = name.value;
    c.path = path.value || "/" + id.value + "/";
    if (!node.value) c.description = description.value;
    c.startup = type.value.startsWith("external") ? "manual" : canSetStartup.value ? startup.value : "always";
    if (git.value) c.branch = branch.value;
    if (node.value) c.script = script.value;
    if ((node.value || type.value === "image") && port.value) c.port = port.value;
    if (node.value || inline.value) c.health = health.value;
    if (inline.value) {
      c.visibility = visibility.value;
      if (routeMode.value) c.routeMode = routeMode.value;
      if (type.value === "external") c.upstream = upstream.value;
      else c.image = image.value;
    }
  }
  return c;
}
async function submit() {
  if (disabled.value || step.value === 0) return;
  error.value = "";
  try {
    if (!plan.value || !change.value) {
      pending.value = "正在预检…";
      change.value = buildChange();
      plan.value = await request<Preview>("/admin/api/registrations/preview",
        props.token, "POST", signal, { change: change.value });
      go(2);
    } else {
      pending.value = "正在提交…";
      const approval: Approval = {
        change: change.value, confirm_id: confirmation.value,
        approved_plan_sha256: plan.value.sha256, password: isExample ? "example" : password.value,
      };
      const job = await runAction(id.value, registrationAction[props.mode], props.token, approval, signal);
      if (!signal.aborted) emit("submitted", plan.value, job);
    }
  } catch (cause) {
    problem(cause);
  } finally {
    password.value = pending.value = "";
  }
}
onMounted(() => { if (remove) void submit(); });
onBeforeUnmount(() => controller.abort());
</script>

<template>
  <Modal class="registration" :label="title" @close="close">
    <form @submit.prevent="submit">
      <header>
        <div class="registration-title">
          <h2>{{ title }}</h2>
          <code v-if="!create">{{ id }}</code>
          <button class="icon-button" type="button" aria-label="关闭" @click="close"><Icon name="close" /></button>
        </div>
        <ol v-if="!remove" class="steps" aria-label="操作进度">
          <li v-for="(label, index) in ['选择类型', '填写配置', '核对变更']" :key="label"
            :class="{ done: step > index }" :aria-current="step === index ? 'step' : undefined">
            <span><Icon v-if="step > index" name="check" :size="14" /><template v-else>{{ index + 1 }}</template></span>{{ label }}
          </li>
        </ol>
      </header>
      <div ref="area" class="registration-scroll" tabindex="-1">
        <div v-if="step === 0" class="type-picker">
          <section v-for="group in typeGroups" :key="group.title">
            <h3>{{ group.title }}</h3>
            <div class="type-grid">
              <button v-for="value in group.types" :key="value" type="button" @click="choose(value)">
                <Icon :name="icons[value]" :size="22" />
                <span><strong>{{ applicationTypes[value] }}</strong><small>{{ typeSummary[value] }}</small></span>
                <Icon name="arrow" :size="16" />
              </button>
            </div>
          </section>
        </div>
        <fieldset v-else-if="step === 1" :disabled="!!pending">
          <div class="type-heading">
            <Icon :name="icons[type]" :size="22" />
            <div><h3>{{ applicationTypes[type] }}</h3>
              <p>{{ demo ? "使用演示资料，不上传文件或连接真实服务。" : typeSummary[type] }}</p>
            </div>
            <button v-if="inline && !demo" class="text-button" type="button" @click="usePackage = !usePackage; error = ''">
              <Icon :name="usePackage ? 'edit' : 'archive'" :size="16" />{{ usePackage ? "手动填写" : "用应用包" }}
            </button>
          </div>
          <div class="registration-fields">
            <label :class="{ full: !manual }">应用 ID
              <input v-model.trim="id" :readonly="!create" required maxlength="48" placeholder="my-app"
                pattern="[a-z][a-z0-9\-]{1,47}" title="2 至 48 个字符，以小写字母开头，可含小写字母、数字和短横线" />
              <small v-if="create">以小写字母开头，创建后固定</small>
            </label>
            <label v-if="manual">应用名称<input v-model.trim="name" required maxlength="100" placeholder="例如 旅行手记" /></label>
            <label v-if="needsFile" class="full file-target" @dragover.prevent @drop.prevent="upload($event.dataTransfer?.files[0])">
              <input type="file" accept=".zip,.tar.gz" :aria-label="node ? '上传源码' : '上传应用包'"
                @change="upload(($event.target as HTMLInputElement).files?.[0]); ($event.target as HTMLInputElement).value = ''" />
              <Icon :name="archive ? 'check' : 'upload'" :size="23" />
              <span><strong>{{ file?.name || (node ? "选择或拖入源码" : "选择或拖入应用包") }}</strong>
                <small>根目录需有 {{ node ? "package.json" : "app.yaml" }} · ZIP 或 TAR.GZ · 最大 64 MiB</small>
              </span>
              <span>{{ file ? "重新选择" : "选择文件" }}</span>
            </label>
            <template v-if="manual">
              <label :class="{ full: !canSetStartup && !git && !node }">访问路径
                <input v-model.trim="path" :placeholder="id ? '/' + id + '/' : '/my-app/'" pattern="/(?:[\w\-]+/)+" title="请以 / 开始和结束" />
                <small v-if="!path">默认使用 /{{ id || '应用 ID' }}/</small>
              </label>
              <label v-if="canSetStartup">启动方式
                <select v-model="startup"><option value="always">常驻运行</option><option value="manual">按需启动</option></select>
              </label>
              <label v-if="git" :class="{ full: canSetStartup }">Git 分支
                <input v-model.trim="branch" :placeholder="create ? '使用预设分支' : '留空保留原分支'" />
              </label>
              <label v-if="node">npm 脚本
                <input v-if="demo" v-model.trim="script" required list="npm-scripts" placeholder="serve" />
                <select v-else v-model="script" required :disabled="!archive">
                  <option v-if="!archive" :value="script">请先上传源码</option>
                  <option v-else value="" disabled>请选择启动脚本</option>
                  <option v-for="item in archive?.scripts" :key="item" :value="item">{{ item }}</option>
                </select>
                <datalist v-if="demo" id="npm-scripts"><option v-for="item in ['start','dev','serve','preview','start:prod']" :key="item">{{ item }}</option></datalist>
                <small v-if="script && (demo || archive)">{{ command }}</small>
              </label>
              <label v-if="type === 'external'" class="full">上游地址
                <input v-model.trim="upstream" type="url" :required="create" :placeholder="create ? 'http://service:8080' : '留空保留原上游'" />
              </label>
              <label v-if="type === 'image'" class="full">镜像与 SHA-256 摘要
                <input v-model.trim="image" :required="create" :placeholder="!create ? '留空保留原镜像' : demo ? '示例镜像名' : 'registry/project@sha256:…'" />
              </label>
              <label v-if="node || type === 'image'">容器端口<input v-model.number="port" type="number" :required="create" min="1" max="65535" placeholder="留空保留原端口" /></label>
              <label v-if="node || inline" :class="{ full: type === 'external' }">健康检查路径
                <input v-model.trim="health" :required="create" pattern="/.*" :placeholder="create ? '/health' : '留空保留原路径'" />
              </label>
              <template v-if="inline">
                <label>访问权限<select v-model="visibility"><option value="public">公开访问</option><option value="private">私有 · 禁止公开访问</option></select></label>
                <label>路径转发<select v-model="routeMode"><option v-if="!create" value="">保留原设置</option><option value="strip_prefix">移除路径前缀</option><option value="preserve_prefix">保留路径前缀</option></select></label>
              </template>
              <label v-if="!node" class="full">应用简介
                <input v-model.trim="description" maxlength="500" placeholder="选填，简要描述应用用途" />
              </label>
            </template>
          </div>
          <p v-if="!demo && !create && ['node', 'compose', 'image'].includes(type)" class="registration-hint">
            更新容器前，请在服务器上准备已验证的备份和有效的维护收据。
          </p>
          <p v-if="type === 'managed-compose' && create && !demo" class="registration-hint">
            首次部署需先准备日记密码卷。接管已有工程请使用命令行审核。
          </p>
        </fieldset>
        <div v-else-if="plan" class="registration-review">
          <div class="type-heading">
            <Icon :name="icons[type]" :size="23" />
            <div><h3>{{ plan.name }}</h3><p>{{ applicationTypes[type] }} · {{ plan.id }}</p></div>
          </div>
          <dl v-if="!remove">
            <dt>访问路径</dt><dd><s v-if="app && app.path !== plan.path">{{ app.path }}</s> <code>{{ plan.path }}</code></dd>
            <dt>访问权限</dt><dd>{{ plan.visibility === "public" ? "公开访问" : "私有" }}</dd>
            <dt>启动方式</dt><dd>{{ plan.startup === "always" ? "常驻运行" : "按需启动" }}<code v-if="node"> · {{ command }}</code></dd>
            <dt v-if="plan.actions?.length">允许操作</dt>
            <dd v-if="plan.actions?.length">{{ plan.actions.map((op) => actionLabels[op]).join("、") }}</dd>
            <template v-if="plan.version"><dt>应用版本</dt><dd><code>{{ plan.version }}</code></dd></template>
          </dl>
          <details v-if="!demo && !remove" class="plan-digests">
            <summary>查看 SHA-256 摘要</summary>
            <template v-if="archive">上传文件<code>{{ archive.sha256 }}</code></template>
            <template v-if="plan.source">变更来源<code>{{ plan.source }}</code></template>
            审批计划<code>{{ plan.sha256 }}</code>
          </details>
          <p v-if="plan.warnings?.length" class="registration-hint">
            预检未通过的项目有 {{ plan.warnings.map((key) => checkLabels[key] || key).join("、") }}。请确认服务可达。
          </p>
          <p class="registration-hint">
            <Icon :name="demo && !remove ? 'box' : 'alert'" :size="17" />
            <span v-if="remove">移除登记并关闭 {{ plan.path }} 入口。{{ type.startsWith('external') ? '外部服务仍由原部署工具管理。' : '保留数据卷。' }}</span>
            <span v-else-if="demo">本次变更仅作用于演示数据，刷新后还原。</span>
            <span v-else>请核实来源。公开应用与门户共享站点权限。{{ !create ? "切换版本可能短暂中断服务。" : "展示前仍需满足准入要求。" }}</span>
          </p>
          <div class="registration-fields">
            <label :class="{ full: isExample }">输入 {{ plan.id }} 确认
              <input v-model.trim="confirmation" required autocomplete="off" :placeholder="plan.id" :disabled="!!pending" />
            </label>
            <label v-if="!isExample">管理员密码
              <input v-model="password" type="password" autocomplete="current-password" required :disabled="!!pending" />
            </label>
          </div>
        </div>
        <p v-else class="registration-hint">{{ pending || "暂时无法取得移除计划" }}</p>
      </div>
      <p v-if="error" role="alert" class="registration-error"><Icon name="alert" :size="16" />{{ error }}</p>
      <footer v-if="step">
        <button class="text-button" type="button" :disabled="!!pending" @click="back">
          <template v-if="!remove && (step === 2 || create)"><Icon name="back" :size="16" />上一步</template>
          <template v-else>取消</template>
        </button>
        <button class="button" :class="remove ? 'danger' : 'primary'" :disabled="disabled" type="submit">
          {{ submitLabel }}<Icon v-if="!pending" :name="remove ? 'trash' : plan ? 'check' : 'arrow'" :size="16" />
        </button>
      </footer>
    </form>
  </Modal>
</template>

<style scoped>
.registration {
  width: min(680px, 100vw - 28px);
  --gutter: clamp(16px, 3vw, 28px);
}
.registration :deep(.dialog-body) { padding: 0; }
form {
  display: flex;
  flex-direction: column;
  max-height: calc(100dvh - 36px);
  overflow: hidden;
}
header { padding: 18px var(--gutter) 16px; border-bottom: 1px solid var(--line); }
.registration-title, .steps, .steps li, footer, .type-heading, .registration-hint, .registration-error {
  display: flex;
  align-items: center;
  gap: 12px;
}
.registration-title h2 { font-size: 22px; flex: none; }
.registration-title code { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; color: var(--muted); }
.registration-title button { margin: 0 -8px 0 auto; }
.steps { margin-top: 14px; gap: 16px; font-size: 13px; }
.steps li { gap: 8px; color: var(--muted); white-space: nowrap; }
.steps li:not(:last-child) { flex: 1; }
.steps li:not(:last-child)::after { content: ""; height: 1px; background: var(--edge); flex: 1; margin-left: 8px; }
.steps span {
  display: grid;
  place-items: center;
  width: 22px;
  height: 22px;
  border-radius: 6px;
  border: 1px solid var(--edge);
  font: 600 12px var(--mono);
}
.steps [aria-current] { color: var(--strong); }
.steps [aria-current] span { color: var(--page); background: var(--fg); border-color: var(--fg); }
.steps .done span { color: var(--success); border-color: var(--success); }
.registration-scroll { min-height: 0; overflow-y: auto; overscroll-behavior: contain; padding: 22px var(--gutter) 26px; outline: none; }
.type-picker, .registration-review { display: grid; gap: 20px; }
.type-picker h3 { font-size: 13px; color: var(--muted); margin-bottom: 8px; font-weight: 500; }
.type-grid, .registration-fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px;
}
.type-grid button {
  display: grid;
  grid-template-columns: 24px minmax(0, 1fr) 16px;
  text-align: left;
  align-items: center;
  padding: 14px;
  gap: 10px;
  background: var(--raised);
  border: 1px solid var(--edge);
  border-radius: var(--radius);
  box-shadow: var(--inset);
}
.type-grid button:hover, .type-grid button:focus-visible, .file-target:hover {
  background: var(--hover);
  border-color: var(--muted);
}
.type-grid svg:first-child, .type-heading > svg { color: #90c5ef; }
section:nth-child(2) .type-grid svg:first-child { color: var(--success); }
section:nth-child(3) .type-grid svg:first-child { color: var(--warning); }
.type-grid svg:last-child { color: var(--muted); transition: transform var(--ease); }
.type-grid button:hover svg:last-child { transform: translateX(3px); color: var(--fg); }
.type-grid strong, .file-target strong { display: block; font-size: 15px; font-weight: 600; }
small, .type-heading p { color: var(--muted); font-size: 12px; line-height: 1.6; }
.type-grid small, .file-target small { display: block; margin-top: 3px; }
fieldset { border: 0; min-width: 0; padding: 0; margin: 0; }
.type-heading { overflow-wrap: anywhere; }
.type-heading h3 { font-size: 17px; }
.type-heading p { font-size: 13px; }
.type-heading button { margin-left: auto; flex: none; padding-inline: 6px; }
.registration-fields { margin-top: 20px; gap: 14px 18px; }
.registration-fields label { display: grid; align-content: start; gap: 6px; min-width: 0; font-size: 13px; }
.registration-fields :is(input, select) { font-size: 14px; min-width: 0; }
.registration-fields input:read-only { color: var(--muted); border-color: var(--line); }
.full { grid-column: 1/-1; }
.registration-fields .file-target {
  position: relative;
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 18px;
  border: 1px dashed var(--control);
  border-radius: var(--radius);
  cursor: pointer;
}
.file-target:focus-within { outline: 2px solid var(--strong); }
.file-target input { position: absolute; inset: 0; height: 100%; opacity: 0; cursor: pointer; }
.file-target span:last-child { margin-left: auto; white-space: nowrap; }
.file-target strong { overflow-wrap: anywhere; }
.registration-review { gap: 16px; overflow-wrap: anywhere; }
.registration-review dl {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: 9px 18px;
  background: var(--sheet);
  border: 1px solid var(--line);
  padding: 16px;
  border-radius: var(--radius);
}
.registration-review :is(dt, s), .plan-digests { color: var(--muted); }
.registration-review s { margin-right: 10px; }
.plan-digests { font-size: 13px; }
.plan-digests summary { cursor: pointer; }
.plan-digests[open] summary { margin-bottom: 8px; }
.plan-digests code { display: block; color: var(--fg); font-size: 12px; margin-block: 3px 8px; }
.registration-review .registration-fields { margin-top: 0; }
.registration-hint, .registration-error { align-items: flex-start; color: var(--warning); font-size: 13px; gap: 8px; }
.registration-hint svg, .registration-error svg { margin-top: 2px; }
fieldset > .registration-hint { margin-top: 16px; }
.registration-error { color: var(--error); background: var(--error-bg); padding: 12px var(--gutter); }
footer { justify-content: space-between; border-top: 1px solid var(--line); padding: 14px var(--gutter); }
footer .text-button { margin-left: -10px; }
@media (max-width: 620px) {
  header { padding-block: 10px 14px; }
  .steps { margin-top: 8px; font-size: 12px; gap: 6px; }
  .steps li { gap: 4px; }
  .steps li:not(:last-child)::after { margin-left: 0; }
  .type-picker { gap: 12px; }
  .type-grid, .registration-fields { grid-template-columns: minmax(0, 1fr); }
  .type-grid { gap: 6px; }
  .type-grid button { padding: 9px 12px; }
  .type-grid small { margin-top: 0; }
  .registration-scroll { padding-block: 16px 20px; }
  .registration-title h2 { font-size: 19px; }
  .type-heading { gap: 8px; }
  .type-heading p { font-size: 12px; }
  .registration-fields :is(input, select) { font-size: 16px; }
  .registration-fields .file-target { padding: 12px; gap: 8px; }
  .file-target span:last-child { display: none; }
  footer { padding-block: 10px; }
}
</style>
