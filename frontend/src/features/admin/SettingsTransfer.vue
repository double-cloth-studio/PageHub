<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, shallowRef, watch } from "vue";
import { request, sessionExpired } from "../../api/client";
import type { AppEntry } from "../../models/app";
import { imagePrefix, maxProjects, type ImageUpload, type Presentation } from "../../models/presentation";
import { uploadImage } from "./project-images";
import Icon from "../../ui/Icon.vue";
import SearchField from "../../ui/SearchField.vue";
import TextEditor from "../../ui/TextEditor.vue";
import ConfirmDialog from "../../ui/ConfirmDialog.vue";
import RecordPager from "./RecordPager.vue";
import { applicationTypes, appType, icons } from "./applications";
import { catalogTemplate, downloadSettings, emptyFile, imagePaths, maxTransferBytes,
  mergeSettings, parseSettings, scopes, type Scope, type SettingsFile, type Template } from "./settings-file";

const props = defineProps<{ settings: Presentation; apps: AppEntry[]; token: string; dirty: boolean; unavailable: boolean }>();
const emit = defineEmits<{
  saved: [settings: Presentation]; dismiss: []; expired: []; notify: [message: string, tone?: "error"];
  review: [template: Template, app?: AppEntry];
}>();
const confirmation = ref<InstanceType<typeof ConfirmDialog>>();
const uploading = ref<HTMLInputElement>();
const controller = new AbortController();
const { signal } = controller;
const busy = ref("");
const importing = ref(false);
const file = shallowRef<SettingsFile>();
const source = ref("");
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
  } catch (cause) { error(cause); }
  finally { busy.value = ""; }
}
function clearFile() {
  file.value = undefined;
  source.value = "";
  reset();
}
async function download() {
  if (busy.value || blocked.value) return;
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
function info(scope: Scope) {
  const data = sourceData.value;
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
    <div class="tabs">
      <button :aria-pressed="!importing" @click="choose(false)" :disabled="!!busy"><Icon name="restore" :size="17"/>导出配置</button>
      <button :aria-pressed="importing" @click="choose(true)" :disabled="!!busy"><Icon name="upload" :size="17"/>导入配置</button>
    </div>
    <div v-if="importing && !file" class="read-file">
      <input ref="uploading" type="file" hidden accept=".json,application/json" aria-label="选择配置文件"
        @change="if (uploading?.files?.[0]) readFile(uploading.files[0]); if (uploading) uploading.value = ''" />
      <div class="drop" :class="{ dragging }" @dragover.prevent="dragging = true" @dragleave.self="dragging = false"
        @drop.prevent="readFile($event.dataTransfer?.files[0])">
        <Icon name="upload" :size="27" />
        <h2>拖入 PageHub 配置文件</h2>
        <p>支持全局或局部 JSON，最大 16 MiB。校验通过后可选择导入范围。</p>
        <button class="button primary" :disabled="!!busy" @click="uploading?.click()">选择文件</button>
      </div>
      <button class="text-button" @click="paste = !paste" :aria-expanded="paste">
        <Icon name="code" :size="16" />粘贴 JSON<Icon :name="paste?'up':'down'" :size="15" />
      </button>
      <template v-if="paste">
        <TextEditor title="配置 JSON" code="json" v-model="text" :rows="10" placeholder="在这里粘贴配置内容" />
        <button class="button" :disabled="!text.trim() || !!busy" @click="readFile()">校验并预览</button>
      </template>
    </div>
    <div v-else class="layout" :inert="!!busy">
      <div>
        <div class="heading">
          <h2>{{ importing ? '选择导入内容' : '选择导出内容' }}</h2>
          <button class="text-button" @click="selection.length === available.length ? selection = [] : reset()">{{ selection.length === available.length ? '取消全选' : '全选' }}</button>
        </div>
        <label v-for="s in available" :key="s.key" class="module">
          <input v-model="selection" type="checkbox" class="select-row" :value="s.key" :aria-label="s.label" />
          <Icon :name="s.icon" :size="18"/><strong>{{ s.label }}</strong><span>{{ info(s.key) }}</span>
        </label>
        <template v-if="rows.length">
          <div class="heading list-title"><h2>项目范围</h2><span>已选 {{ count }} / {{ rows.length }}</span></div>
          <div class="tools">
            <SearchField v-model="query" label="查找名称或 ID" />
            <button class="text-button" @click="toggleMatches" :disabled="!matches.length">{{ all ? '取消选中' : '全选结果' }}</button>
          </div>
          <div v-for="row in visible" :key="row.id" class="app">
            <label>
              <input class="select-row" type="checkbox" v-model="ids" :value="row.id" :aria-label="'选择 ' + row.id" />
              <Icon :name="row.template ? icons[row.template.type] : 'site'" :size="16" />
              <span>{{ row.name }}<code>{{ row.id }}</code></span>
            </label>
            <small v-if="row.template && !importing">{{ applicationTypes[row.template.type] }}</small>
            <template v-if="importing && row.template">
              <small v-if="apps.has(row.id) && appType(apps.get(row.id)!) !== row.template.type">类型冲突</small>
              <button v-else class="button" :disabled="!ids.has(row.id)" @click="emit('review',row.template,apps.get(row.id))">
                {{ apps.has(row.id) ? '核对修改' : '配置新增' }}<Icon name="arrow" :size="15" />
              </button>
            </template>
          </div>
          <RecordPager :total="matches.length" :limit="limit" v-model="page" />
        </template>
      </div>
      <aside>
        <div v-if="importing" class="file-title">
          <Icon name="site" :size="17"/><strong>{{ source }}</strong>
          <button class="icon-button" aria-label="更换文件" title="更换文件" @click="clearFile"><Icon name="close" :size="17"/></button>
        </div>
        <h2>{{ importing ? '核对变更' : '导出预览' }}</h2>
        <p v-if="!selection.length">请选择需要处理的配置。</p>
        <template v-else-if="importing">
          <label v-if="replaceAllowed" class="replace">
            <input class="select-row" type="checkbox" v-model="replace"/>替换整个展示列表
          </label>
          <p v-if="subset.projects">{{ replace && !plan.skipped.length ? '未列入文件的展示项会移除，保留已登记的应用。' : '按应用 ID 合并，保留其他项目的位置。' }}</p>
          <p v-if="plan.skipped.length" class="warning clipped">跳过未登记或未准入的展示项 {{ plan.skipped.join('、') }}</p>
          <ul v-if="plan.changed || socialChanged" class="diff">
            <li v-for="(change,index) in plan.changes" :key="index">{{ change }}</li>
            <li v-if="socialChanged">弹幕发布　{{ enabled ? "开启 → 暂停" : "暂停 → 开启" }}</li>
          </ul>
          <p v-else-if="subset.social || includePortal">所选设置与当前一致，无需保存。</p>
          <p v-if="subset.applications?.length">请逐项打开应用模板核对来源、路径和权限，补齐安装文件后再部署。</p>
        </template>
        <template v-else>
          <ul class="summary">
            <li v-for="s in available.filter(item => selection.includes(item.key))" :key="s.key">
              {{ s.label }}<span>{{ s.key === 'projects' ? subset.projects?.length : s.key === 'applications' ? subset.applications?.length : info(s.key) }}</span>
            </li>
          </ul>
          <p>导出当前已保存的设置，包含自定义头像、背景图集和项目图标。应用模板取自管理目录，安装包、运行环境、主机路径和凭据不会写入文件。</p>
        </template>
        <p v-if="blocked" class="warning">{{ blocked }}</p>
        <button v-if="socialFailed && subset.social" class="text-button" @click="readSocial()">重新读取弹幕设置</button>
        <button v-if="!importing" class="button primary" :disabled="!!busy || !!blocked || !(subset.profile || subset.social || subset.applications?.length || subset.projects?.length || (subset.projects && !sourceData.projects?.length))" @click="download">
          <Icon name="restore" :size="16" />{{ busy || "下载 JSON" }}
        </button>
        <button v-else-if="includePortal || subset.social" class="button primary" :disabled="!!busy || !!blocked || (!plan.changed && !socialChanged)" @click="save">
          {{ busy || "导入所选设置" }}<Icon name="arrow" :size="16" />
        </button>
      </aside>
    </div>
  </section>
</template>

<style scoped>
.transfer { padding-bottom: 42px; font-size: 14px; }
.tabs, .tabs button, .heading, .tools, .app, .transfer label, .summary li, .file-title {
  display: flex; align-items: center; gap: 12px; min-width: 0;
}
.tabs { gap: 24px; border-bottom: 1px solid var(--line); margin-bottom: 16px; }
.tabs button { gap: 8px; padding: 4px 0 14px; border-bottom: 2px solid transparent; color: var(--muted); }
.tabs button[aria-pressed=true] { border-color: var(--fg); color: var(--strong); }
.layout { display: grid; grid-template-columns: minmax(0, 1fr) minmax(310px, 34%); gap: clamp(32px, 5vw, 86px); align-items: start; }
.heading,.tools,.app,.summary li { justify-content: space-between; }
.heading { min-height: 46px; }
h2 { font-size: 16px; }
.heading span, .module span, .app code, .app small, p, .summary span, .transfer label svg { color: var(--muted); }
.module span, .summary span { margin-left: auto; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; max-width: 44%; }
.module strong { font-weight: 500; flex-shrink: 0; }
.module, .app { min-height: 52px; border-bottom: 1px solid var(--line); }
.module:hover,.app:hover { background: var(--surface); }
label { cursor: pointer; }
.list-title { margin-top: 22px; }
.tools { margin-bottom: 8px; }
.tools .search { flex: 1; min-width: 0; }
.app label { flex: 1; align-self: stretch; }
.app span { min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
.app code { font-size: 12px; margin-left: 10px; }
.app .button { min-height: 32px; padding: 5px 10px; font-size: 13px; }
.record-pager { margin-top: 12px; }
aside { position: sticky; top: 18px; background: var(--surface); border: 1px solid var(--line); border-radius: 12px; padding: 20px 22px; }
aside .primary { margin-top: 18px; width: 100%; }
.file-title { border-bottom: 1px solid var(--line); padding-bottom: 10px; margin-bottom: 18px; }
.file-title strong { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.summary { padding: 10px 0; border-bottom: 1px solid var(--line); }
.summary li { padding: 7px 0; }
.replace, .diff, p { margin-top: 14px; font-size: 13px; line-height: 1.7; overflow-wrap: anywhere; }
.diff { max-height: 32dvh; overflow: auto; padding: 0; }
.diff, .clipped { scrollbar-gutter: stable; }
.diff li { padding: 7px 0; border-block: 1px solid var(--line); }
.diff li + li { border-top: none; }
.warning { color: var(--warning); }
.clipped { overflow-y: auto; max-height: 14dvh; }
.read-file { max-width: 880px; display: grid; gap: 16px; }
.read-file > button { justify-self: start; }
.drop { background: var(--surface); border: 1px dashed var(--control); border-radius: 12px; text-align: center; padding: 48px 18px; }
.drop.dragging { background: var(--hover); }
.drop.dragging > * { pointer-events: none; }
.drop svg { color: var(--muted); margin-bottom: 16px; }
.drop button { margin-top: 20px; }
@media(max-width: 1050px) {
  .layout { grid-template-columns: minmax(0,1fr) 295px; gap: 24px; }
  .app code { display: block; margin: 0; }
}
@media(max-width: 760px) {
  .layout { grid-template-columns: minmax(0,1fr); gap: 16px; }
  .layout:has(.file-title) aside { grid-row: 1; }
  .layout:has(.file-title) aside .diff { max-height: 22dvh; }
  aside { position: static; padding: 16px; }
  .module { font-size: 13px; }
  .transfer label { gap: 8px; }
  .app { min-height: 58px; }
  .app .button { min-height: 42px; }
  .app code { display: block; margin: 0; }
}
</style>
