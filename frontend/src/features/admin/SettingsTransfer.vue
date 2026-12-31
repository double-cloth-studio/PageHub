<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import { request, sessionExpired } from "../../api/client";
import type { AppEntry } from "../../models/app";
import { imagePrefix, maxProjects, type ImageUpload, type Presentation } from "../../models/presentation";
import { uploadImage } from "./project-images";
import Icon from "../../ui/Icon.vue";
import ProjectIcon from "../../ui/ProjectIcon.vue";
import SearchField from "../../ui/SearchField.vue";
import TextEditor from "../../ui/TextEditor.vue";
import ConfirmDialog from "../../ui/ConfirmDialog.vue";
import RecordPager from "./RecordPager.vue";
import { applicationTypes, appType, icons } from "./applications";
import { catalogTemplate, downloadSettings, emptyFile, imagePaths, maxTransferBytes,
  mergeSettings, parseSettings, scopes, settingsFilename, type Scope, type SettingsFile, type Template } from "./settings-file";

const props = defineProps<{ settings: Presentation; apps: AppEntry[]; token: string; dirty: boolean; unavailable: boolean }>();
const emit = defineEmits<{
  saved: [settings: Presentation]; dismiss: []; expired: []; notify: [message: string, tone?: "error"];
  review: [template: Template, app?: AppEntry];
}>();
const confirmation = ref<InstanceType<typeof ConfirmDialog>>();
const uploading = ref<HTMLInputElement>();
const optionsTitle = ref<HTMLElement>();
const picker = ref<HTMLButtonElement>();
const controller = new AbortController();
const { signal } = controller;
const busy = ref("");
const importing = ref(false);
const file = shallowRef<SettingsFile>();
const source = ref("");
const filename = computed(() => importing.value ? source.value : settingsFilename());
const hints: Record<Scope, string> = {
  profile: "名称、头像、签名和背景",
  projects: "项目资料、图标和可见性",
  social: "是否允许访客发布弹幕",
  applications: "应用信息和部署参数",
};
const paste = ref(false);
const text = ref("");
const dragging = ref(false);
const selection = ref<Scope[]>(scopes.map(s => s.key));
const ids = ref(new Set<string>());
const replace = ref(false);
const enabled = ref<boolean>();
const socialFailed = ref(false);
const query = ref("");
const page = ref(1);
const limit = 8;
const apps = computed(() => new Map(props.apps.map(app => [app.id,app])));
const sourceData = computed<SettingsFile>(() => importing.value ? file.value || emptyFile() : ({
  ...emptyFile(), profile: props.settings.profile, projects: props.settings.projects,
  social: { enabled: enabled.value ?? false }, applications: props.apps.map(catalogTemplate),
}));
const available = computed(() => scopes.filter(s => sourceData.value[s.key] !== undefined));
const rows = computed(() => {
  const collection = new Map<string, { id: string; name: string; template?: Template }>();
  if (selection.value.includes("applications"))
    for (const t of sourceData.value.applications || []) collection.set(t.id,{ id:t.id, name:t.name, template:t });
  if (selection.value.includes("projects"))
    for (const p of sourceData.value.projects || []) if (!collection.has(p.appId))
      collection.set(p.appId,{ id:p.appId, name:p.titleOverride || apps.value.get(p.appId)?.name || p.appId });
  return Array.from(collection.values());
});
const matches = computed(() => rows.value.filter(row =>
  (row.name + " " + row.id).toLowerCase().includes(query.value.trim().toLowerCase())));
const visible = computed(() => matches.value.slice((page.value-1)*limit,page.value*limit));
const all = computed(() => matches.value.length > 0 && matches.value.every(row => ids.value.has(row.id)));
const partial = computed(() => !all.value && matches.value.some(row => ids.value.has(row.id)));
const count = computed(() => rows.value.filter(row => ids.value.has(row.id)).length);
const subset = computed<SettingsFile>(() => {
  const data = sourceData.value, result = emptyFile();
  if (selection.value.includes("profile")) result.profile = data.profile;
  if (selection.value.includes("social")) result.social = data.social;
  if (selection.value.includes("applications")) result.applications = data.applications?.filter(t => ids.value.has(t.id));
  if (selection.value.includes("projects")) result.projects = data.projects?.filter(p => ids.value.has(p.appId));
  return result;
});
const includePortal = computed(() => !!(subset.value.profile || subset.value.projects));
const canDownload = computed(() => !!(subset.value.profile || subset.value.social || subset.value.applications?.length ||
  subset.value.projects?.length || (subset.value.projects && !sourceData.value.projects?.length)));
const replaceAllowed = computed(() => subset.value.projects !== undefined &&
  subset.value.projects.length === sourceData.value.projects?.length);
const plan = computed(() => mergeSettings(props.settings,props.apps,subset.value,selection.value,replace.value && replaceAllowed.value));
const socialChanged = computed(() => !!subset.value.social && enabled.value !== undefined && subset.value.social.enabled !== enabled.value);
const blocked = computed(() => {
  if (props.unavailable && (subset.value.projects || subset.value.applications)) return "应用目录暂不可用，请先刷新应用管理。";
  if (subset.value.social && enabled.value === undefined) return socialFailed.value ? "弹幕服务不可用，可取消勾选这一项。" : "正在读取弹幕开关…";
  if (includePortal.value && props.dirty) return "展示配置还有未保存的修改。请先保存或撤销，再处理展示内容。";
  if (importing.value && includePortal.value && plan.value.next.projects.length > maxProjects)
    return `导入后将超过 ${maxProjects} 个展示项目，请减少所选项目或先移除部分展示项。`;
  return "";
});
function toggleMatches() {
  const adding = !all.value;
  for (const { id } of matches.value) adding ? ids.value.add(id) : ids.value.delete(id);
}
function reset() {
  selection.value = available.value.map(s => s.key);
  ids.value = new Set(rows.value.map(row => row.id));
  replace.value = false;
  query.value = "";
  page.value = 1;
}
watch([query,selection], () => { page.value = 1; replace.value = false; });
watch(replaceAllowed, allowed => { if (!allowed) replace.value = false; });
watch(() => props.unavailable, (pending) => {
  if (!pending && !importing.value && ids.value.size === 0 && !query.value) reset();
});
function choose(value: boolean) {
  if (importing.value === value) return;
  emit("dismiss");
  importing.value = value;
  reset();
}
function error(cause: unknown) {
  if (signal.aborted) return;
  if (sessionExpired(cause)) return emit("expired");
  emit("notify", cause instanceof Error ? cause.message : "配置处理失败","error");
}
async function social() {
  const data = await request<{ enabled: boolean }>("/admin/api/social/messages?page=1&limit=1",props.token,"GET",signal);
  if (typeof data.enabled !== "boolean") throw new Error("弹幕发布状态不可用");
  return data.enabled;
}
async function readSocial() {
  socialFailed.value = false;
  try { enabled.value = await social(); }
  catch (cause) {
    if (sessionExpired(cause)) emit("expired");
    else socialFailed.value = true;
  }
}
onMounted(() => { reset(); void readSocial(); });
onBeforeUnmount(() => controller.abort());

async function readFile(blob?: File) {
  dragging.value = false;
  if (busy.value) return;
  busy.value = "正在校验文件…";
  try {
    if (blob && blob.size > maxTransferBytes) throw new Error("配置文件不能超过 16 MiB");
    file.value = parseSettings(blob ? await blob.text() : text.value);
    source.value = blob?.name || "粘贴的 JSON";
    emit("dismiss");
    text.value = "";
    paste.value = false;
    reset();
  } catch (cause) { return error(cause); }
  finally { busy.value = ""; }
  await nextTick();
  optionsTitle.value?.focus({ preventScroll: true });
  optionsTitle.value?.scrollIntoView({ block: "nearest" });
}
async function clearFile() {
  file.value = undefined;
  source.value = "";
  reset();
  await nextTick();
  picker.value?.focus();
}
async function download() {
  if (busy.value || blocked.value || !canDownload.value) return;
  busy.value = "正在生成…";
  try {
    const data = { ...subset.value };
    if (data.social) data.social = { enabled: enabled.value = await social() };
    let bytes = 0;
    for (const path of imagePaths(data)) {
      const { png } = await request<{ png: string }>("/admin/api/portal/images/"+path.slice(imagePrefix.length),props.token,"GET",signal);
      bytes += png.length;
      if (bytes > maxTransferBytes) throw new Error("图片合计超过 16 MiB，请分批导出");
      (data.images ??= {})[path] = png;
    }
    if (signal.aborted) return;
    downloadSettings(data);
    emit("notify","已生成配置文件");
  } catch (cause) { error(cause); }
  finally { busy.value = ""; }
}
async function restoreImage(path: string, target: Omit<ImageUpload, "png"> = {}) {
  const png = file.value?.images?.[path];
  if (!png) return path;
  if (target.background) {
    const bytes = Uint8Array.from(atob(png), c => c.charCodeAt(0));
    const photo = new File([bytes], "background.png", { type:"image/png" });
    return (await uploadImage(photo,props.token,signal,target)).path;
  }
  const uploaded = await request<{ path: string }>("/admin/api/portal/images",props.token,"POST",signal,{...target,png});
  return uploaded.path;
}
async function save() {
  if (busy.value || blocked.value || !file.value) return;
  const { changed, changes, next } = plan.value;
  if (new Set(next.projects.map(p => p.id)).size !== next.projects.length)
    return emit("notify","导入的展示项 ID 与保留项目冲突，请修改配置文件","error");
  const publish = socialChanged.value ? subset.value.social!.enabled : undefined;
  if (!changed && publish === undefined) return;
  const summary = [changed ? "将写入个人资料或项目展示配置" : "", publish !== undefined ? (publish ? "将恢复弹幕发布" : "将暂停弹幕发布") : ""].filter(Boolean).join("，");
  if (!await confirmation.value?.ask("确认导入所选配置？",summary + "。应用模板需单独审核，不会自动部署。","确认导入",
    changes.slice(0,6).map((name,i) => ({id:String(i+1),name})),true)) return;
  busy.value = "正在导入…";
  let saved = false;
  try {
    if (publish !== undefined) {
      const live = await social();
      if (live !== enabled.value) {
        enabled.value = live;
        throw new Error("弹幕设置已更改，请重新核对差异");
      }
    }
    if (changed) {
      const current = await request<Presentation>("/admin/api/portal",props.token,"GET",signal);
      if (current.revision !== next.revision) {
        emit("saved",current);
        throw new Error("展示配置版本已变化，已刷新差异，请重新核对");
      }
      const draft: Presentation = JSON.parse(JSON.stringify(next));
      const local = new Set(imagePaths(current));
      if (subset.value.profile && !local.has(draft.profile.avatarPath))
        draft.profile.avatarPath = await restoreImage(draft.profile.avatarPath);
      if (subset.value.profile && draft.profile.backgroundPaths) {
        const paths = draft.profile.backgroundPaths;
        for (const [index,path] of paths.entries())
          if (!local.has(path)) paths[index] = await restoreImage(path, { background:true });
      }
      for (const p of draft.projects) if (p.iconPath && !local.has(p.iconPath))
        p.iconPath = await restoreImage(p.iconPath,{ appId:p.appId });
      const result = await request<Presentation>("/admin/api/portal",props.token,"PUT",signal,draft);
      emit("saved",result);
      saved = true;
    }
    if (publish !== undefined) {
      const result = await request<{ enabled: boolean }>("/admin/api/social/settings",props.token,"PUT",signal,{enabled:publish});
      enabled.value = result.enabled;
    }
    emit("notify","已导入所选设置");
  } catch (cause) {
    if (saved && !sessionExpired(cause)) emit("notify","展示配置已保存，弹幕开关未确认，请重新核对","error");
    else error(cause);
  } finally { busy.value = ""; }
}
function info(scope: Scope, data = sourceData.value) {
  switch(scope) {
    case "profile": return data.profile?.name;
    case "projects": return data.projects?.length + " 个项目";
    case "social": return !importing.value && enabled.value === undefined ? "状态待确认" : data.social?.enabled ? "允许发布" : "暂停发布";
    case "applications": return data.applications?.length + " 个应用";
  }
}
</script>

<template>
  <section class="transfer">
    <ConfirmDialog ref="confirmation" />
    <div class="tabs" role="group" aria-label="迁移方式">
      <button :aria-pressed="!importing" @click="choose(false)" :disabled="!!busy">
        <Icon name="restore" :size="17" />导出配置
      </button>
      <button :aria-pressed="importing" @click="choose(true)" :disabled="!!busy">
        <Icon name="upload" :size="17" />导入配置
      </button>
    </div>

    <div v-if="importing && !file" class="layout">
      <div class="read-file">
        <input ref="uploading" type="file" hidden accept=".json,application/json" aria-label="选择配置文件"
          @change="if (uploading?.files?.[0]) readFile(uploading.files[0]); if (uploading) uploading.value = ''" />
        <button ref="picker" class="drop" :class="{ dragging }" :disabled="!!busy" @click="uploading?.click()"
          aria-label="选择文件" aria-describedby="transfer-file-help"
          @dragover.prevent="dragging = true" @dragleave.prevent="dragging = false"
          @drop.prevent="dragging = false; if ($event.dataTransfer?.files[0]) readFile($event.dataTransfer.files[0])">
          <Icon name="upload" :size="28" />
          <strong>{{ busy || (dragging ? "松开以校验文件" : "拖入 PageHub 配置文件") }}</strong>
          <span id="transfer-file-help">支持完整或部分配置的 JSON 文件，最大 16 MiB</span>
          <span class="button primary">选择文件</span>
        </button>
        <div class="paste">
          <button class="paste-toggle" @click="paste = !paste" :aria-expanded="paste" :disabled="!!busy">
            <Icon name="code" :size="18" />粘贴 JSON<Icon name="down" :size="16" />
          </button>
          <div v-if="paste" class="paste-body">
            <TextEditor title="配置 JSON" code="json" v-model="text" :rows="8" placeholder="在这里粘贴配置内容" />
            <button class="button primary" :disabled="!text.trim() || !!busy" @click="readFile()">
              校验并预览<Icon name="arrow" :size="16" />
            </button>
          </div>
        </div>
      </div>
      <aside class="guide">
        <h2>导入说明</h2>
        <ul>
          <li><Icon name="eye" :size="18" /><div><strong>先预览，再确认</strong>文件校验通过后，可选择导入范围并核对差异。</div></li>
          <li><Icon name="grid" :size="18" /><div><strong>默认合并展示项目</strong>按应用 ID 匹配，保留其他项目的位置。</div></li>
          <li><Icon name="box" :size="18" /><div><strong>单独审核应用模板</strong>模板只会填入应用表单，不会自动部署。</div></li>
        </ul>
      </aside>
    </div>

    <div v-else class="layout" :inert="!!busy">
      <div class="options">
        <div class="heading">
          <h2 ref="optionsTitle" tabindex="-1">{{ importing ? "选择导入内容" : "选择导出内容" }}</h2>
          <button class="text-button" @click="selection.length === available.length ? selection = [] : reset()">
            {{ selection.length === available.length ? "取消全选" : "全选" }}
          </button>
        </div>
        <div class="modules">
          <label v-for="s in available" :key="s.key" class="module">
            <Icon :name="s.icon" :size="20" />
            <span>
              <strong>{{ s.label }}</strong>
              <small v-if="!importing" class="hint">{{ hints[s.key] }}</small>
              <small class="value" :title="info(s.key)">{{ info(s.key) }}</small>
            </span>
            <input v-model="selection" type="checkbox" class="select-row" :value="s.key" :aria-label="s.label" />
          </label>
        </div>

        <section v-if="rows.length" class="projects">
          <div class="heading">
            <h2>项目范围</h2>
            <span role="status">已选 <b>{{ count }}</b> / {{ rows.length }}</span>
            <SearchField v-model="query" label="查找名称或 ID" />
          </div>
          <div class="app-table" :class="{ templates: selection.includes('applications') }">
            <div class="columns">
              <label :title="all ? '取消选中搜索结果' : '全选搜索结果'">
                <input type="checkbox" class="select-row" :checked="all" :indeterminate="partial"
                  :disabled="!matches.length" aria-label="全选结果" @change="toggleMatches" />
                {{ query.trim() ? `全选结果（${matches.length}）` : "项目名称" }}
              </label>
              <span class="id-heading">应用 ID</span>
              <span v-if="selection.includes('applications')" class="action">{{ importing ? "应用模板" : "部署方式" }}</span>
            </div>
            <ul v-if="visible.length" aria-label="项目范围">
              <li v-for="row in visible" :key="row.id" class="app">
                <label>
                  <input class="select-row" type="checkbox" v-model="ids" :value="row.id" :aria-label="'选择 ' + row.id" />
                  <ProjectIcon :id="row.id" :name="row.name" :src="apps.get(row.id)?.iconPath" />
                  <strong :title="row.name">{{ row.name }}</strong>
                  <code :title="row.id">{{ row.id }}</code>
                  <span v-if="row.template && !importing" class="action">
                    <Icon :name="icons[row.template.type]" :size="16" />{{ applicationTypes[row.template.type] }}
                  </span>
                </label>
                <template v-if="importing && row.template">
                  <span v-if="apps.has(row.id) && appType(apps.get(row.id)!) !== row.template.type" class="action warning">
                    <Icon name="alert" :size="16" />类型冲突
                  </span>
                  <button v-else class="button" :disabled="!ids.has(row.id)" @click="emit('review',row.template,apps.get(row.id))">
                    {{ apps.has(row.id) ? "核对修改" : "配置新增" }}<Icon name="arrow" :size="15" />
                  </button>
                </template>
              </li>
            </ul>
            <p v-else class="empty-copy" role="status">
              <Icon name="search" :size="24" />没有匹配的项目
              <button class="text-button" @click="query = ''">清空搜索</button>
            </p>
          </div>
          <RecordPager v-if="matches.length > limit" :total="matches.length" :limit="limit" v-model="page" />
        </section>
      </div>

      <aside class="preview">
        <div class="details">
          <div class="file-title">
            <Icon name="code" :size="22" />
            <div>
              <h2>{{ importing ? "核对变更" : "导出预览" }}</h2>
              <code :title="filename">{{ filename }}</code>
            </div>
            <button v-if="importing" class="text-button" @click="clearFile">更换文件</button>
          </div>
          <p v-if="!selection.length" role="status">请至少选择一项配置。</p>
          <template v-else-if="importing">
            <label v-if="replaceAllowed" class="replace">
              <input class="select-row" type="checkbox" v-model="replace" />替换整个展示列表
            </label>
            <p v-if="subset.projects" :class="{ warning: replace && !plan.skipped.length }">
              {{ replace && !plan.skipped.length ? "未列入文件的展示项会移除，保留已登记的应用。" : "按应用 ID 合并，保留其他项目的位置。" }}
            </p>
            <p v-if="plan.skipped.length" class="warning clipped">跳过未登记或未准入的展示项 {{ plan.skipped.join("、") }}</p>
            <ul v-if="plan.changed || socialChanged" class="diff">
              <li v-for="(change,index) in plan.changes" :key="index">{{ change }}</li>
              <li v-if="socialChanged">弹幕发布　{{ enabled ? "开启 → 暂停" : "暂停 → 开启" }}</li>
            </ul>
            <p v-else-if="!blocked && (subset.social || includePortal)" class="notice">
              <Icon name="check" :size="16" />所选设置与当前一致，无需保存。
            </p>
            <p v-if="subset.applications?.length" class="notice">
              <Icon name="box" :size="16" />请逐项核对应用模板的来源、路径和权限，补齐安装文件后再部署。
            </p>
            <p v-else-if="!includePortal && !subset.social" role="status">
              {{ rows.length ? "请选择要核对的应用模板。" : "文件中没有应用模板。" }}
            </p>
          </template>
          <template v-else>
            <ul class="summary" aria-live="polite">
              <li v-for="s in available.filter(item => selection.includes(item.key))" :key="s.key">
                {{ s.label }}<span :title="info(s.key, subset)">{{ info(s.key, subset) }}</span>
              </li>
            </ul>
            <p v-if="!canDownload && !blocked" class="warning">{{ rows.length ? "请至少选择一个项目。" : "暂无可导出的应用模板。" }}</p>
            <p>
              仅导出已保存的配置{{ includePortal ? "和关联图片" : "" }}。<span v-if="subset.applications?.length">应用模板取自管理目录。</span>
            </p>
            <p class="notice"><Icon name="lock" :size="16" />不含安装包、运行环境、主机路径或凭据。</p>
          </template>
          <p v-if="blocked" class="notice warning" role="status"><Icon name="alert" :size="16" />{{ blocked }}</p>
          <button v-if="socialFailed && subset.social" class="text-button" @click="readSocial()">
            <Icon name="reset" :size="16" />重新读取弹幕设置
          </button>
          <button v-if="importing && (includePortal || subset.social)" class="button primary"
            :disabled="!!busy || !!blocked || (!plan.changed && !socialChanged)" @click="save">
            {{ busy || "导入所选设置" }}<Icon name="arrow" :size="16" />
          </button>
        </div>
        <div v-if="!importing" class="download">
          <button class="button primary" :disabled="!!busy || !!blocked || !canDownload" @click="download">
            <Icon name="restore" :size="17" />{{ busy || "下载 JSON" }}
          </button>
        </div>
      </aside>
    </div>
  </section>
</template>

<style scoped>
.tabs, .tabs button, .heading, .module, .replace, .columns label, .action, .summary li, .file-title,
.paste-toggle, .notice, .guide li {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}
.tabs {
  width: fit-content;
  padding: 4px;
  gap: 4px;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: var(--page);
  margin-bottom: 20px;
}
.tabs button {
  justify-content: center;
  min-height: 36px;
  gap: 8px;
  padding: 6px 20px;
  color: var(--muted);
  border-radius: var(--radius);
}
.tabs button:hover { color: var(--fg); }
.tabs button:focus-visible, .paste-toggle:focus-visible { outline-offset: -2px; }
.tabs button[aria-pressed=true] {
  color: var(--strong);
  background: var(--hover);
  font-weight: 600;
}
.layout {
  display: grid;
  grid-template-columns: minmax(0, 1fr) clamp(300px, 33%, 408px);
  gap: clamp(20px, 2vw, 32px);
  align-items: start;
}
.options { container-type: inline-size; }
h2, .drop strong { font-size: 17px; font-weight: 600; }
.heading h2 { scroll-margin-top: 88px; }
.heading { min-height: 36px; margin-bottom: 12px; }
.heading .text-button {
  min-height: 36px;
  padding: 6px 12px;
  margin: 0 -12px 0 auto;
  font-size: 13px;
}
.heading span, .module small, .columns, .app code, .action, p, .file-title code, .guide li {
  color: var(--muted);
  font-size: 13px;
}
.heading b { color: var(--success); font-size: 14px; }
label { cursor: pointer; }
.modules {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}
.module {
  padding: 14px 16px;
  border-radius: 10px;
  border: 1px solid var(--edge);
  transition: border-color var(--ease), background-color var(--ease);
}
.module:only-child { grid-column: 1 / -1; }
.module:has(:checked) {
  background: color-mix(in srgb, var(--success) 7%, var(--sheet));
  border-color: color-mix(in srgb, var(--success) 30%, var(--line));
}
@media (hover: hover) {
  .module:hover { border-color: var(--control); }
  .module:has(:checked):hover { border-color: color-mix(in srgb, var(--success) 54%, var(--line)); }
}
.module > svg, .file-title > svg, .drop > svg {
  box-sizing: content-box;
  padding: 10px;
  color: var(--muted);
  background: var(--raised);
  border-radius: var(--radius);
}
.module:has(:checked) > svg, .drop > svg {
  background: color-mix(in srgb, var(--success) 10%, var(--surface));
  color: var(--success);
}
.module span, .file-title div { flex: 1; min-width: 0; }
.module strong { font-size: 15px; font-weight: 600; }
.module small, .file-title code { display: block; margin-top: 2px; }
.module .hint { display: none; }
@container (min-width: 500px) {
  .module .hint { display: block; }
  .module .hint + .value { display: none; }
}
.module small, .file-title code, .app strong, .app code, .summary span {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.projects { margin-top: 28px; }
.projects .search { width: min(44%, 288px); margin-left: auto; }
.columns, .app {
  --icon-size: 28px;
  display: grid;
  grid-template-columns: 18px var(--icon-size) minmax(0, 1.25fr) minmax(0, 1fr) var(--action,);
  align-items: center;
  gap: 12px;
  padding-inline: 16px;
}
.templates { --action: 144px; }
.columns { background: var(--surface); min-height: 44px; }
.columns label { grid-column: 1 / 4; min-height: inherit; }
.action { justify-self: end; gap: 8px; }
.app {
  min-height: 56px;
  border-top: 1px solid var(--line);
  transition: background-color var(--ease);
}
.app:is(:hover, :focus-within) { background: var(--surface); }
.app label {
  display: grid;
  grid-template-columns: subgrid;
  grid-column: 1 / -1;
  align-items: center;
  align-self: stretch;
}
.app label:not(:only-child) { grid-column-end: -2; }
.app strong { font-weight: 500; }
.app .button { justify-self: end; min-height: 32px; padding: 4px 12px; font-size: 13px; }
.record-pager { margin-top: 12px; }

.preview, .paste {
  border-radius: 10px;
  background: var(--surface);
  border: 1px solid var(--line);
}
.preview {
  position: sticky;
  top: 20px;
  padding: 20px;
  min-width: 0;
}
.details { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px; }
.file-title { border-bottom: 1px solid var(--line); padding-bottom: 16px; }
.file-title > svg { color: var(--fg); }
.file-title .text-button { margin-right: -12px; font-size: 13px; flex: none; }
.summary { display: grid; gap: 16px; padding-bottom: 16px; border-bottom: 1px solid var(--line); }
.summary li { justify-content: space-between; color: var(--muted); }
.summary span { max-width: 54%; color: var(--fg); font-weight: 500; }
.details p span { display: inline-block; }
p, .diff { line-height: 1.7; overflow-wrap: anywhere; }
.notice, .guide li { align-items: flex-start; gap: 8px; }
.notice svg, .guide svg { margin-top: 3px; }
.notice [data-icon=check] { color: var(--success); }
.warning { color: var(--warning); }
.diff, .clipped { overflow-y: auto; max-height: 28dvh; }
.clipped { max-height: 14dvh; }
.diff { font-size: 13px; padding: 0 12px; background: var(--page); border-radius: var(--radius); }
.diff li { padding-block: 10px; }
.diff li + li, .guide li + li { border-top: 1px solid var(--line); }
.download { margin-top: 20px; }
.download .primary { width: 100%; }

.read-file { display: grid; gap: 16px; }
.drop {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 40px 20px;
  border-radius: 10px;
  background: var(--surface);
  border: 1px dashed var(--edge);
  color: var(--muted);
}
.drop > * { pointer-events: none; }
.drop strong { margin: 16px 0 4px; color: var(--fg); }
.drop .primary { margin-top: 24px; padding-inline: 24px; }
.drop:hover { background: var(--raised); border-color: var(--control); }
.drop.dragging { background: color-mix(in srgb, var(--success) 8%, var(--sheet)); border-color: var(--success); }
.paste-toggle { width: 100%; min-height: 56px; padding: 12px 16px; border-radius: inherit; }
.paste-toggle:hover { background: var(--raised); }
.paste-toggle svg { color: var(--muted); }
.paste-toggle [data-icon=down] { margin-left: auto; }
.paste-toggle[aria-expanded=true] [data-icon=down] { transform: rotate(180deg); }
.paste-body { display: grid; gap: 16px; padding: 12px 16px 16px; }
.paste-body > button { justify-self: end; }
.guide { padding: 12px 16px; }
.guide li { gap: 12px; padding-block: 16px; }
.guide strong { display: block; color: var(--fg); font-size: 14px; margin-bottom: 4px; }

@container (max-width: 600px) {
  .module { padding: 12px; }
  .module > svg { padding: 6px; }
  .module strong { font-size: 14px; }
  .columns, .app { padding-inline: 12px; grid-template-columns: 18px 28px minmax(0, 1fr) var(--action,); }
  .templates { --action: auto; }
  .app { min-height: 64px; }
  .app label { grid-template-rows: auto auto; row-gap: 0; padding-block: 8px; }
  .app strong, .app code { grid-column: 3; }
  .app strong { align-self: end; }
  .app code { align-self: start; font-size: 12px; }
  .app :is(input, .project-icon, .action) { grid-row: 1 / 3; }
  .app .action { grid-column: 4; }
  .id-heading { display: none; }
}
@container (max-width: 460px) {
  .modules { gap: 8px; }
  .module > svg, .action svg { display: none; }
  .module, .columns label { gap: 8px; }
  .heading { flex-wrap: wrap; gap: 8px; }
  .heading span { margin-left: auto; }
  .projects .search { width: 100%; }
  .columns, .app { gap: 8px; }
  .action { font-size: 12px; max-width: 104px; text-align: right; }
}
@container (max-width: 316px) {
  .module { padding-inline: 8px; gap: 4px; }
  .module strong { font-size: 13px; }
}
@media (max-width: 800px) {
  .layout { grid-template-columns: minmax(0, 1fr); gap: 20px; }
  .tabs { width: 100%; margin-bottom: 16px; }
  .tabs button { flex: 1; padding-inline: 8px; }
  .preview { position: static; padding: 16px; }
  .preview:has(.download) { display: contents; }
  .preview:has(.download) .details { padding: 16px; border-radius: 10px; background: var(--surface); border: 1px solid var(--line); }
  .download {
    position: sticky;
    bottom: 0;
    background: var(--sheet);
    border-top: 1px solid var(--line);
    padding: 12px 0 calc(12px + env(safe-area-inset-bottom));
    margin-top: 0;
  }
  .guide { padding: 8px 0; }
  .projects { margin-top: 24px; }
}
@media (max-width: 800px), (pointer: coarse) {
  .app .button, .tabs button, .heading .text-button { min-height: 44px; }
}
</style>
