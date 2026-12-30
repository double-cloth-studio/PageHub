<script setup lang="ts">
import { computed, ref } from "vue";
import Icon from "../../ui/Icon.vue";
import SelectMenu from "../../ui/SelectMenu.vue";
import { actionLabels } from "../../models/app";
import { applicationTypes, icons, operations } from "./applications";
import { typeSummary } from "./registration";
import { route, uploadKind, type Form, type InputMode, type Problem } from "./registration-form";
import RegistrationUpload from "./RegistrationUpload.vue";

const props = defineProps<{ demo: boolean; create: boolean; pending: string; problem?: Problem }>();
const f = defineModel<Form>({ required: true });
const emit = defineEmits<{
  source: [mode: InputMode]; upload: [file: File]; clear: []; invalid: [message: string];
}>();
const type = computed(() => f.value.type);
const node = computed(() => type.value === "node");
const git = computed(() => type.value.startsWith("managed-"));
const external = computed(() => type.value.startsWith("external"));
const existing = computed(() => type.value === "external-compose");
const compose = computed(() => type.value === "compose");
const files = computed(() => uploadKind(f.value));
const single = computed(() => /\.(html?|ya?ml)$/i.test(f.value.upload?.filename || ""));
const startups = [
  { value: "always", title: "常驻运行", icon: "play" },
  { value: "manual", title: "按需启动", icon: "pause" },
];
const routes = [
  ...(!props.create ? [{ value: "", title: "保留原设置", icon: "history" }] : []),
  { value: "strip_prefix", title: "移除前缀", icon: "arrow" },
  { value: "preserve_prefix", title: "保留前缀", icon: "layers" },
];
const scopes = [
  { value: "public", title: "公开访问", icon: "eye" },
  { value: "private", title: "私有访问", icon: "lock" },
];
const customScript = ref(false);
const scriptChoice = computed({
  get: () => customScript.value ? "__custom__" : f.value.script,
  set(value: string) {
    customScript.value = props.demo && value === "__custom__";
    f.value.script = customScript.value ? "" : value;
  },
});
const scripts = computed(() => {
  const list = props.demo ? [...new Set(["start","dev","serve","preview","start:prod",f.value.script].filter(value => value && value !== "__custom__"))] : f.value.upload?.scripts || [];
  const items = list.map(value => ({ value, title: value === "start" ? "npm start" : "npm run " + value, icon: "play" }));
  if (props.demo) items.push({ value: "__custom__", title: "其他脚本", icon: "edit" });
  return items;
});
const numbers = ref<HTMLElement>();
const targets = computed(() => [
  { value: "form" as const, label: type.value === "static" ? "站点文件" : compose.value ? "上传工程" : "填写参数" },
  ...(compose.value ? [{ value: "editor" as const, label: "在线编写" }] : []),
  { value: "package" as const, label: "完整安装包" },
]);
const routeExample = computed(() => (route(f.value) || "/app/") + "index");
const invalid = (field: keyof Form) => props.problem?.[0] === field || undefined;
const portPlaceholder = computed(() => props.create ? "例如 8080" : "留空保留原端口");
</script>

<template>
  <fieldset :disabled="!!pending" class="configure">
    <div class="type-intro" :class="{ compact: create }">
      <Icon :name="icons[type]" :size="22" />
      <h3>{{ applicationTypes[type] }}</h3>
      <span>{{ typeSummary[type] }}</span>
    </div>
    <section class="source">
      <div v-if="!git && !node" class="source-tabs" role="group" aria-label="配置来源">
        <button v-for="item in targets" :key="item.value" type="button" :aria-pressed="f.input === item.value"
          @click="emit('source',item.value)">{{ item.label }}</button>
      </div>
      <div v-if="git" class="repo">
        <Icon name="github" :size="20" />
        <div><strong>double-cloth-studio / {{ type === 'managed-static' ? 'Whalgebra' : 'travel-diary' }}</strong>
          <small>{{ type === 'managed-static' ? '发布 dist/Whalgebra.html 为首页' : '使用独立日记卷，公开地址需支持 HTTPS' }}</small>
        </div>
        <Icon name="lock" :size="15" />
      </div>
      <RegistrationUpload v-if="files" :kind="files" :file="f.upload" :demo="demo" :busy="pending === '正在上传…'"
        :aria-invalid="invalid('upload')" @choose="emit('upload',$event)" @invalid="emit('invalid',$event)" @clear="emit('clear')" />
      <label v-else-if="f.input === 'editor'" class="code-editor">
        <span>compose.yaml <small>仅填写 Compose 定义，请勿粘贴密钥</small></span>
        <div class="yaml">
          <pre ref="numbers" aria-hidden="true">{{ Array.from({ length: f.yaml.split('\n').length }, (_, i) => i + 1).join('\n') }}</pre>
          <textarea v-model="f.yaml" aria-label="Compose YAML" spellcheck="false" rows="6" wrap="off" class="mono"
            :aria-invalid="invalid('yaml')" @scroll="numbers!.scrollTop = ($event.target as HTMLTextAreaElement).scrollTop"
            placeholder="services:&#10;  web:&#10;    image: registry.example.org/web@sha256:…" />
        </div>
      </label>
      <div v-if="f.input === 'package'" class="fields">
        <label class="span-all">应用 ID
          <input v-model.trim="f.id" aria-label="应用 ID" :readonly="!create || (!demo && !!f.upload)" :aria-invalid="invalid('id')"
            :placeholder="demo ? 'my-app' : '选择安装包后自动读取'" />
          <small>名称、路径和运行配置以安装包中的 app.yaml 为准。</small>
        </label>
      </div>
      <div v-else class="fields">
        <template v-if="git">
          <label :class="{ 'span-all': type === 'managed-static' }">Git 分支
            <input v-model.trim="f.branch" :placeholder="create ? '使用平台默认分支' : '留空保留原分支'" :aria-invalid="invalid('branch')" />
          </label>
          <div v-if="type === 'managed-compose'" class="field">启动方式
            <SelectMenu v-model="f.startup" label="启动方式" :options="startups" />
          </div>
        </template>
        <template v-if="node">
          <div class="field">npm 脚本
            <SelectMenu v-model="scriptChoice" label="npm 脚本" :options="scripts" icon="npm" :aria-invalid="!customScript && invalid('script')"
              :placeholder="f.upload || demo ? '选择启动脚本' : '请先上传源码'" />
          </div>
          <label>容器端口<input v-model.trim="f.port" inputmode="numeric" :placeholder="portPlaceholder" :aria-invalid="invalid('port')" /></label>
          <label v-if="customScript" class="span-all">自定义脚本名
            <input v-model.trim="f.script" :aria-invalid="invalid('script')" placeholder="例如 serve:prod" aria-label="自定义脚本名" />
          </label>
          <small class="span-all">运行环境为 Node.js 22。服务需监听 0.0.0.0，可读取 PORT 和 BASE_PATH。</small>
        </template>
        <template v-if="type === 'static'">
          <label v-if="!single">发布目录
            <input v-model.trim="f.staticDir" :aria-invalid="invalid('staticDir')" placeholder="根目录，或填写 dist" />
          </label>
          <div class="field" :class="{ 'span-all': single }">前端路由
            <SelectMenu v-model="f.fallback" label="前端路由" :options="[
              { value:'', title:'按文件访问', icon:'folder' }, { value:'index.html', title:'单页应用回退', icon:'site' }]" />
          </div>
          <small class="span-all">{{ f.fallback ? "找不到文件时返回 index.html，适用于前端路由。" : single ? "单个 HTML 文件将作为 index.html 发布。" : "只发布所选目录下的文件，首页为 index.html。" }}</small>
        </template>
        <label v-if="type === 'image'" class="span-all">镜像与 SHA-256 摘要
          <textarea v-model.trim="f.image" rows="2" class="mono" :aria-invalid="invalid('image')" spellcheck="false"
            :placeholder="create ? 'registry.example.org/web@sha256:…' : '留空保留原镜像'" />
          <small>支持带摘要的仓库地址或本地 sha256 镜像 ID。</small>
        </label>
        <template v-if="existing && create">
          <label class="span-all">工程目录
            <input v-model.trim="f.directory" :aria-invalid="invalid('directory')" placeholder="/srv/existing" />
            <small>填写部署主机上的绝对路径。仅登记原工程，不新建容器。</small>
          </label>
          <label>原工程名<input v-model.trim="f.project" placeholder="existing" :aria-invalid="invalid('project')" /></label>
        </template>
        <label v-if="(existing && create) || (compose && !single && f.input === 'form')" :class="{ 'span-all': compose }">Compose 文件
          <input v-model.trim="f.composeFile" :aria-invalid="invalid('composeFile')" placeholder="compose.yaml" />
        </label>
        <label v-if="compose">Web 服务名<input v-model.trim="f.webService" placeholder="web" :aria-invalid="invalid('webService')" /></label>
        <label v-if="compose || type === 'image'">容器端口
          <input v-model.trim="f.port" inputmode="numeric" :placeholder="portPlaceholder" :aria-invalid="invalid('port')" />
        </label>
        <div v-if="type === 'image' || compose" class="field" :class="{ 'span-all': compose }">启动方式
          <SelectMenu v-model="f.startup" label="启动方式" :options="startups" />
        </div>
        <label v-if="external" class="span-all">上游地址
          <input v-model.trim="f.upstream" :aria-invalid="invalid('upstream')" inputmode="url" spellcheck="false"
            :placeholder="create ? 'http://web:8080' : '留空保留原地址'" />
          <small>从网关容器访问的 HTTP(S) 地址，不含路径和登录凭据。</small>
        </label>
        <div v-if="existing" class="field span-all">
          <span>允许的操作 <small>不勾选时仅查看状态</small></span>
          <div class="permissions">
            <label v-for="op in operations" :key="op">
              <input v-model="f.actions" class="select-row" type="checkbox" :value="op" />{{ actionLabels[op] }}
            </label>
          </div>
        </div>
      </div>
    </section>
    <template v-if="f.input !== 'package'">
      <section>
        <h4>应用信息</h4>
        <div class="fields">
          <label>应用名称<input v-model.trim="f.name" maxlength="100" placeholder="例如 旅行手记" :aria-invalid="invalid('name')" /></label>
          <label>应用 ID
            <input v-model.trim="f.id" aria-label="应用 ID" :readonly="!create" maxlength="48" autocapitalize="off" spellcheck="false"
              placeholder="my-app" :aria-invalid="invalid('id')" />
          </label>
          <label :class="{ 'span-all': git || node }">访问路径
            <input v-model.trim="f.path" aria-label="访问路径" :placeholder="f.id ? '/' + f.id + '/' : '/my-app/'"
              :aria-invalid="invalid('path')" />
          </label>
          <div v-if="!git && !node" class="field">访问权限
            <SelectMenu v-model="f.visibility" label="访问权限" :options="scopes" />
          </div>
          <small v-if="f.visibility === 'private' && !git && !node" class="span-all">私有应用不在门户展示，公开网关将拒绝访问。</small>
        </div>
      </section>
      <section v-if="!git && type !== 'static'">
        <h4>路由与探测</h4>
        <div class="fields">
          <div v-if="!node" class="field">路径转发
            <SelectMenu v-model="f.routeMode" label="路径转发" :options="routes" />
          </div>
          <label :class="{ 'span-all': node }">健康检查路径
            <input v-model.trim="f.health" :aria-invalid="invalid('health')" :placeholder="create ? '/health' : '留空保留原路径'" />
          </label>
          <small v-if="f.routeMode || node" class="span-all">访问 <code>{{ routeExample }}</code> 时，服务收到
            <code>{{ f.routeMode === 'preserve_prefix' ? routeExample : '/index' }}</code>
          </small>
        </div>
      </section>
      <section v-if="!node">
        <h4>补充信息 <small>选填</small></h4>
        <div class="fields">
          <label :class="{ 'span-all': git }">应用简介
            <input v-model.trim="f.description" maxlength="500" placeholder="简要描述应用用途" />
          </label>
          <label v-if="!git">版本号
            <input v-model.trim="f.version" maxlength="64" :placeholder="create ? '1.0.0' : '保留当前版本'" :aria-invalid="invalid('version')" />
          </label>
        </div>
      </section>
    </template>
    <p v-if="!demo && !create && ['node','compose','image'].includes(type)" class="hint">更新容器需已验证备份和有效的维护收据。</p>
  </fieldset>
</template>

<style scoped>
.configure { margin: 0; border: 0; min-width: 0; padding: 0; }
.type-intro, .repo, .permissions, .permissions label, .source-tabs { display: flex; align-items: center; }
.type-intro { gap: 10px; margin-bottom: 18px; flex-wrap: wrap; }
.type-intro h3 { font-size: 19px; }
.type-intro span, .hint { font-size: 13px; color: var(--muted); }
.type-intro > svg, .repo > svg:last-child { color: var(--muted); }
section + section { padding-top: 20px; border-top: 1px solid var(--line); margin-top: 22px; }
h4 { margin: 0; font-size: 15px; font-weight: 600; }
small { font-size: 12px; color: var(--muted); font-weight: 400; }
h4 small, label span small, .field span small { margin-left: 8px; }
.fields {
  display: grid;
  grid-template-columns: repeat(2, minmax(0,1fr));
  gap: 14px 18px;
  margin-top: 14px;
}
.source-tabs { gap: 4px; background: var(--sheet); padding: 4px; border-radius: var(--radius); margin-bottom: 14px; }
.source-tabs button {
  padding: 6px 8px; border-radius: 6px; color: var(--muted);
  font-size: 13px; font-weight: 500; flex: 1; min-height: 32px;
}
.source-tabs button:hover { color: var(--strong); }
.source-tabs button[aria-pressed="true"] { background: var(--hover); color: var(--fg); box-shadow: var(--inset), 0 1px 3px #0003; }
.repo {
  gap: 14px; padding: 14px 16px; border-radius: var(--radius);
  background: var(--sheet); border: 1px solid var(--line);
}
.repo small { display: block; margin-top: 2px; }
.repo svg:last-child { margin-left: auto; }
.repo strong { overflow-wrap: anywhere; }
.field, label { display: grid; gap: 6px; font-size: 13px; min-width: 0; align-content: start; }
.fields > small { margin-top: -6px; overflow-wrap: anywhere; }
.permissions { gap: 24px; flex-wrap: wrap; }
.permissions label { gap: 8px; cursor: pointer; min-height: 36px; }
.span-all { grid-column: 1/-1; }
.yaml { position: relative; min-width: 0; display: grid; }
.yaml pre, .code-editor textarea { font: 400 14px/22px var(--mono), var(--chinese); }
.yaml pre {
  position: absolute;
  inset: 1px auto 1px 1px;
  width: 40px;
  margin: 0;
  padding: 12px 10px 12px 0;
  overflow: hidden;
  pointer-events: none;
  color: var(--muted);
  text-align: right;
  border-right: 1px solid var(--line);
}
.code-editor textarea { tab-size: 2; padding: 12px 16px 12px 54px; min-height: 130px; white-space: pre; }
@media(max-width: 680px) { .yaml pre { font-size: 16px; } }
.hint { color: var(--warning); margin-top: 18px; }
@media(max-width: 680px) {
  .type-intro.compact { display: none; }
  .fields { grid-template-columns: minmax(0,1fr); gap: 12px; }
  .source-tabs button { min-height: 40px; padding: 4px; }
  .permissions { gap: 16px; }
}
</style>
