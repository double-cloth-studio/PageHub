<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, toRaw, watch } from "vue";
import type { AppEntry } from "../../models/app";
import {
  assetUrl,
  defaultPresentation,
  imagePrefix,
  maxBackgrounds,
  maxProjects,
  type DisplayProject,
  type Presentation,
} from "../../models/presentation";
import { ApiError, isExample, request, sessionExpired } from "../../api/client";
import SearchField from "../../ui/SearchField.vue";
import SelectMenu from "../../ui/SelectMenu.vue";
import SelectionBar from "./SelectionBar.vue";
import { applicationTypes, appType, icons } from "./applications";
import { draftKey, mergeOrder, reorder, shiftSelected } from "./project-order";
import { useProjectSort } from "./project-sort";
import { uploadImage } from "./project-images";
import ImagePicker from "./ImagePicker.vue";
import BackgroundGallery from "./BackgroundGallery.vue";
import ProjectIcon from "../../ui/ProjectIcon.vue";
import ConfirmDialog from "../../ui/ConfirmDialog.vue";
import TextEditor from "../../ui/TextEditor.vue";
import Icon from "../../ui/Icon.vue";
const confirmation = ref<InstanceType<typeof ConfirmDialog>>();
const props = defineProps<{
  settings: Presentation;
  apps: AppEntry[];
  token: string;
}>();
const emit = defineEmits<{
  notify: [message: string, tone?: "error"];
  saved: [settings: Presentation];
  reload: [settings: Presentation];
  expired: [];
}>();
const controller = new AbortController();
const { signal } = controller;
const draft = ref<Presentation>(structuredClone(toRaw(props.settings)));
const conflict = ref(false);
const saving = ref(false);
watch(() => props.settings, (next, previous) => {
  if (draftKey(draft.value) === draftKey(previous)) draft.value = structuredClone(toRaw(next));
});
const savedKey = computed(() => draftKey(props.settings));
const dirty = computed(() => draftKey(draft.value) !== savedKey.value);
const { dragged, order, start } = useProjectSort(commitOrder);
const expanded = ref("");
const failedAvatar = ref("");
const uploading = ref("");
const avatarKey = "@avatar";
const backgroundKey = "@background";
const imageErrors = ref(new Map<string, string>());
const keywordInput = ref<{ id: string; text: string }>();
const busy = computed(() => saving.value || !!uploading.value);
const previews = ref(new Map<string, string>());
const defaultAvatar = defaultPresentation.profile.avatarPath;
const avatar = computed(() => preview(draft.value.profile.avatarPath));
const backgrounds = computed(() => draft.value.profile.backgroundPaths ?? []);
const byId = computed(() => new Map(props.apps.map((app) => [app.id, app])));
const savedIcons = computed(
  () => new Map(props.settings.projects.map((item) => [item.id, item.iconPath])),
);

// 隐藏项目不走公开图片地址。静态示例同样通过标签页内的模拟接口预览。
watch(
  () => props.settings,
  (saved) => {
    const paths = saved.projects
      .filter((project) => isExample || !project.displayEnabled)
      .map((project) => project.iconPath);
    if (isExample) paths.push(saved.profile.avatarPath, ...(saved.profile.backgroundPaths ?? []));
    const keep = new Set(paths);
    for (const path of previews.value.keys()) {
      if (!keep.has(path)) previews.value.delete(path);
    }
    for (const path of paths) {
      if (!path?.startsWith(imagePrefix) || previews.value.has(path)) continue;
      const url = "/admin/api/portal/images/" + path.slice(imagePrefix.length);
      previews.value.set(path, "");
      request<{ png: string }>(url, props.token, "GET", signal)
        .then(({ png }) => {
          if (previews.value.has(path)) previews.value.set(path, "data:image/png;base64," + png);
        })
        .catch((cause) => {
          if (!signal.aborted && sessionExpired(cause)) emit("expired");
        });
    }
  },
  { immediate: true },
);
function preview(path?: string) {
  if (path?.startsWith(imagePrefix)) return previews.value.get(path) ?? path;
  if (!path?.startsWith("/assets/")) return;
  try {
    const decoded = decodeURIComponent(path);
    if (!decoded.includes("..") && !decoded.includes("\\") && /\.[a-z0-9]+$/i.test(decoded))
      return path;
  } catch {
    return;
  }
}
function projectImage(project: DisplayProject) {
  return preview(project.iconPath || byId.value.get(project.appId)?.iconPath);
}
function projectName(project: DisplayProject) {
  return project.titleOverride || byId.value.get(project.appId)?.name || project.appId;
}
function changeImage(path: string, project?: DisplayProject) {
  imageErrors.value.delete(project?.id ?? avatarKey);
  const old = project ? project.iconPath : draft.value.profile.avatarPath;
  const saved = project ? savedIcons.value.get(project.id) : props.settings.profile.avatarPath;
  if (old && old !== saved && old !== path) previews.value.delete(old);
  if (project) project.iconPath = path;
  else {
    failedAvatar.value = "";
    draft.value.profile.avatarPath = path;
  }
}
async function upload(file: File, project?: DisplayProject) {
  if (busy.value) return;
  const key = project?.id ?? avatarKey;
  uploading.value = key;
  imageErrors.value.delete(key);
  try {
    const image = await uploadImage(file, props.token, signal, project ? { appId: project.appId } : {});
    if (signal.aborted) return;
    previews.value.set(image.path, image.preview);
    changeImage(image.path, project);
    emit("notify", (project ? "项目图标" : "头像") + "已上传，保存后生效");
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    imageErrors.value.set(key, cause instanceof Error ? cause.message : "图片上传失败");
  } finally {
    uploading.value = "";
  }
}
function changeBackgrounds(paths: string[]) {
  imageErrors.value.delete(backgroundKey);
  for (const old of backgrounds.value) {
    if (!paths.includes(old) && !props.settings.profile.backgroundPaths?.includes(old))
      previews.value.delete(old);
  }
  draft.value.profile.backgroundPaths = paths;
}
async function uploadBackgrounds(files: File[]) {
  if (busy.value || !files.length) return;
  if (backgrounds.value.length + files.length > maxBackgrounds) {
    imageErrors.value.set(backgroundKey, `最多上传 ${maxBackgrounds} 张，请减少选择或先移除图片`);
    return;
  }
  uploading.value = backgroundKey;
  imageErrors.value.delete(backgroundKey);
  try {
    // 逐张解码以限制峰值内存。整批成功后再更新草稿，避免半个图集被误保存。
    const added = new Map<string, string>();
    for (const file of files) {
      const image = await uploadImage(file, props.token, signal, { background: true });
      if (signal.aborted) return;
      if (!backgrounds.value.includes(image.path)) added.set(image.path, image.preview);
    }
    if (!added.size) throw new Error("所选图片已在图集中");
    for (const [path, src] of added) previews.value.set(path, src);
    changeBackgrounds([...backgrounds.value, ...added.keys()]);
    emit("notify", `已添加 ${added.size} 张背景图，保存后生效`);
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    imageErrors.value.set(backgroundKey, cause instanceof Error ? cause.message : "背景图上传失败");
  } finally {
    uploading.value = "";
  }
}
const unlisted = computed(() => {
  const ids = new Set(draft.value.projects.map((project) => project.appId));
  return props.apps.filter((app) => !ids.has(app.id));
});
const query = ref("");
const visibility = ref("all");
const filters = [
  { title: "全部项目", value: "all", icon: "grid" },
  { title: "已显示", value: "shown", icon: "eye" },
  { title: "已隐藏", value: "hidden", icon: "hidden" },
];
const selected = ref(new Set<string>());
const visible = computed(() => {
  const q = query.value.trim().toLowerCase();
  return draft.value.projects.filter((p) => {
    const app = byId.value.get(p.appId);
    return (visibility.value === "all" || p.displayEnabled === (visibility.value === "shown")) &&
      (!q || [projectName(p), p.appId, p.descriptionOverride, app?.name, app?.path, ...(p.keywords || [])]
        .some((value) => value?.toLowerCase().includes(q)));
  });
});
const picked = computed(() => visible.value.filter((p) => selected.value.has(p.id)));
watch([query, visibility], () => selected.value.clear());
watch(visible, (rows) => {
  const available = new Set(rows.map((p) => p.id));
  for (const id of selected.value) if (!available.has(id)) selected.value.delete(id);
});
function commitOrder(rows: DisplayProject[]) {
  draft.value.projects = mergeOrder(draft.value.projects, rows);
}
function move(from: number, to: number) {
  commitOrder(reorder(visible.value, from, to, new Set()));
}
function shift(step: -1 | 1) {
  commitOrder(shiftSelected(visible.value, selected.value, step));
}
function pin(top: boolean) {
  const rest = visible.value.filter((p) => !selected.value.has(p.id));
  commitOrder(top ? [...picked.value, ...rest] : [...rest, ...picked.value]);
}
function showPicked(shown: boolean) {
  for (const p of picked.value) p.displayEnabled = shown;
}
function add(app: AppEntry) {
  if (draft.value.projects.length >= maxProjects)
    return emit("notify", `最多展示 ${maxProjects} 个项目，请先移除部分展示项`, "error");
  draft.value.projects.push({
    id: app.id,
    appId: app.id,
    sourceType: "app",
    displayOrder: draft.value.projects.length,
    displayEnabled: true,
    titleOverride: "",
    keywords: [],
  });
}
async function remove(rows: DisplayProject[]) {
  const ids = new Set(rows.map((row) => row.id));
  const subject = rows.length === 1 ? projectName(rows[0]) : `所选 ${rows.length} 个项目`;
  if (!(await confirmation.value?.ask("移除展示项？", `${subject} 将从主页移除，应用数据会保留。`, "移除"))) return;
  draft.value.projects = draft.value.projects.filter((item) => !ids.has(item.id));
}
async function save() {
  if (busy.value || dragged.value || !dirty.value || conflict.value) return;
  saving.value = true;
  draft.value.projects.forEach((project, index) => {
    project.displayOrder = index;
  });
  try {
    const result = await request<Presentation>(
      "/admin/api/portal",
      props.token,
      "PUT",
      signal,
      draft.value,
    );
    if (signal.aborted) return;
    selected.value.clear();
    imageErrors.value.clear();
    draft.value = structuredClone(result);
    conflict.value = false;
    emit("saved", result);
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    conflict.value = cause instanceof ApiError && cause.status === 409;
    emit("notify", cause instanceof Error ? cause.message : "保存失败", "error");
  } finally {
    saving.value = false;
  }
}
async function reload() {
  if (busy.value) return;
  if (
    dirty.value &&
    !(await confirmation.value?.ask("重新加载最新版本？", "当前修改将丢失。", "重新加载"))
  )
    return;
  saving.value = true;
  try {
    const latest = await request<Presentation>("/admin/api/portal", props.token, "GET", signal);
    if (signal.aborted) return;
    draft.value = structuredClone(latest);
    imageErrors.value.clear();
    selected.value.clear();
    conflict.value = false;
    emit("reload", latest);
    emit("notify", "已重新加载展示配置");
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    emit("notify", cause instanceof Error ? cause.message : "重新加载失败", "error");
  } finally {
    saving.value = false;
  }
}
async function canLeave() {
  return (
    !busy.value &&
    (!dirty.value ||
      (await confirmation.value?.ask(
        "放弃未保存的修改？",
        "退出后展示配置将恢复为上次保存的版本。",
        "放弃并退出",
      )))
  );
}
defineExpose({ canLeave, dirty });
function keywords(project: DisplayProject, event: Event) {
  const text = (event.target as HTMLInputElement).value;
  keywordInput.value = { id: project.id, text };
  project.keywords = text
    .split(/[,，]/)
    .map((word) => word.trim())
    .filter(Boolean);
}
function undo() {
  draft.value = structuredClone(toRaw(props.settings));
  imageErrors.value.clear();
  selected.value.clear();
  conflict.value = false;
}
function preventLeave(event: BeforeUnloadEvent) {
  if (dirty.value || busy.value) event.preventDefault();
}

onMounted(() => {
  window.addEventListener("beforeunload", preventLeave);
});
onBeforeUnmount(() => {
  controller.abort();
  window.removeEventListener("beforeunload", preventLeave);
});
</script>
<template>
  <section class="manager-panel" aria-label="展示配置" :aria-busy="busy">
    <ConfirmDialog ref="confirmation" />
    <div :inert="busy">
      <h2>个人资料</h2>
      <div class="profile-fields">
        <ImagePicker
          label="头像"
          :custom="draft.profile.avatarPath !== defaultAvatar"
          :pending="
            draft.profile.avatarPath !== defaultAvatar &&
            draft.profile.avatarPath !== settings.profile.avatarPath
          "
          :uploading="uploading === avatarKey"
          :error="imageErrors.get(avatarKey)"
          @invalid="imageErrors.set(avatarKey, $event)"
          @change="upload($event)"
          @reset="changeImage(defaultAvatar)"
        >
          <img
            :src="assetUrl(avatar && avatar !== failedAvatar ? avatar : defaultAvatar)"
            alt="头像预览"
            width="80"
            height="80"
            @error="failedAvatar = avatar || ''"
          />
        </ImagePicker>
        <label>
          <span
            >显示名称<small>{{ draft.profile.name.length }} / 60</small></span
          >
          <input v-model="draft.profile.name" placeholder="输入主页显示名称" maxlength="60" />
        </label>
        <label>
          <span
            >签名<small>{{ draft.profile.signature.length }} / 140</small></span
          >
          <input v-model="draft.profile.signature" placeholder="用一句话介绍自己" maxlength="140" />
        </label>
        <BackgroundGallery
          :paths="backgrounds"
          :preview="preview"
          :uploading="uploading === backgroundKey"
          :error="imageErrors.get(backgroundKey)"
          @change="changeBackgrounds"
          @upload="uploadBackgrounds"
        />
      </div>
      <div class="section-heading">
        <h2>项目排序</h2>
        <span class="muted">{{ draft.projects.filter(p => p.displayEnabled).length }} 个项目在首页显示</span>
      </div>
      <p class="muted">{{ query || visibility !== 'all' ? "筛选时只调整匹配项目的位置。" : "勾选多个项目后，拖动任一选中行的手柄即可一起移动。" }}</p>
      <div class="toolbar">
        <SearchField v-model="query" label="搜索项目、路径或关键词" />
        <SelectMenu v-model="visibility" :options="filters" label="展示状态" />
      </div>
      <div class="collection-tools">
        <SelectionBar v-if="visible.length" v-model="selected" :ids="visible.map((p) => p.id)"
          :disabled="!!dragged" actions-target=".project-selection">
          <button class="text-button" @click="pin(true)"><Icon name="top" :size="16" />置顶</button>
          <button class="text-button" aria-label="上移所选" @click="shift(-1)"><Icon name="arrowUp" :size="16" />上移</button>
          <button class="text-button" aria-label="下移所选" @click="shift(1)"><Icon name="arrowDown" :size="16" />下移</button>
          <button class="text-button" @click="pin(false)"><Icon name="bottom" :size="16" />置底</button>
          <button class="text-button" @click="showPicked(true)"><Icon name="eye" :size="16" />显示</button>
          <button class="text-button" @click="showPicked(false)"><Icon name="hidden" :size="16" />隐藏</button>
          <button class="text-button danger" aria-label="移除所选" @click="remove(picked)"><Icon name="trash" :size="16" />移除</button>
        </SelectionBar>
        <span role="status">共 {{ visible.length }} 项</span>
      </div>
      <p v-if="!visible.length" class="empty-copy">
        {{ draft.projects.length ? "没有匹配的项目" : "尚未添加展示项目" }}
      </p>
      <TransitionGroup tag="ol" class="editor-list" :class="{ sorting: dragged }" name="rows">
        <li
          v-for="(project, index) in order || visible"
          :key="project.id"
          :class="{ selected: selected.has(project.id), dragging: dragged === project.id, expanded: expanded === project.id }"
        >
          <div class="edit-row">
            <input v-model="selected" type="checkbox" class="select-row" :value="project.id"
              :aria-label="'选择 ' + projectName(project)" />
            <span
              class="drag-handle"
              title="拖动排序"
              @pointerdown="start($event, visible, index, selected)"
            >
              <Icon name="grip" :size="17" />
            </span>
            <ProjectIcon
              :src="projectImage(project)"
              :id="project.appId"
              :name="projectName(project)"
            />
            <button
              class="editor-name"
              :aria-expanded="expanded === project.id"
              @click="expanded = expanded === project.id ? '' : project.id"
            >
              <span
                >{{ projectName(project) }}<code>{{ project.appId }}</code>
                <small v-if="!byId.has(project.appId)" class="danger">已移除，请清理展示项</small>
                <small v-else-if="!byId.get(project.appId)?.displayReady" class="danger">暂不可展示</small></span
              >
              <Icon name="down" :size="17" />
            </button>
            <div class="edit-controls">
              <button
                class="visibility-switch"
                role="switch"
                :aria-label="`显示 ${project.titleOverride || project.appId}`"
                :aria-checked="project.displayEnabled"
                @click="project.displayEnabled = !project.displayEnabled"
              >
                <span><Icon :name="project.displayEnabled ? 'check' : 'minus'" :size="12" /></span>
                显示
              </button>
              <button
                class="icon-button"
                :disabled="index === 0"
                aria-label="上移"
                @click="move(index, index - 1)"
              >
                <Icon name="arrowUp" :size="17" />
              </button>
              <button
                class="icon-button"
                :disabled="index === visible.length - 1"
                aria-label="下移"
                @click="move(index, index + 1)"
              >
                <Icon name="arrowDown" :size="17" />
              </button>
              <button class="text-button danger" @click="remove([project])">
                <Icon name="trash" :size="16" />移除
              </button>
            </div>
          </div>
          <Transition name="details">
            <div v-if="expanded === project.id" class="project-details">
              <div class="details-clip">
                <div class="project-attributes">
                  <ImagePicker
                    label="图标"
                    :custom="!!project.iconPath"
                    :pending="!!project.iconPath && project.iconPath !== savedIcons.get(project.id)"
                    :uploading="uploading === project.id"
                    :error="imageErrors.get(project.id)"
                    @invalid="imageErrors.set(project.id, $event)"
                    @change="upload($event, project)"
                    @reset="changeImage('', project)"
                  >
                    <ProjectIcon
                      :src="projectImage(project)"
                      :id="project.appId"
                      :name="projectName(project)"
                    />
                  </ImagePicker>
                  <label>
                    <span
                      >展示标题<small>{{ project.titleOverride.length }} / 80</small></span
                    >
                    <input
                      v-model="project.titleOverride"
                      :placeholder="byId.get(project.appId)?.name || project.appId"
                      maxlength="80"
                    />
                  </label>
                  <label>
                    <span
                      >关键词<small>{{ project.keywords?.length || 0 }} / 20</small></span
                    >
                    <input
                      :value="
                        keywordInput?.id === project.id
                          ? keywordInput.text
                          : (project.keywords || []).join(', ')
                      "
                      placeholder="多个关键词用逗号分隔"
                      @input="keywords(project, $event)"
                      @blur="keywordInput = undefined"
                    />
                  </label>
                  <TextEditor v-model="project.descriptionOverride" class="project-description" title="项目描述"
                    :placeholder="byId.get(project.appId)?.description || '简要介绍项目的用途'" :maxlength="200" :rows="2" />
                </div>
              </div>
            </div>
          </Transition>
        </li>
      </TransitionGroup>
      <div v-if="unlisted.length" class="add-projects">
        <h3>添加已登记项目</h3>
        <p class="muted">可添加已启用的公开托管应用，其他应用须先通过当前版本的离线审核。</p>
        <ul class="app-table app-list" aria-label="未添加的已登记项目">
          <li v-for="app in unlisted" :key="app.id">
            <ProjectIcon :src="preview(app.iconPath)" :id="app.id" :name="app.name" />
            <div class="candidate-name">
              <strong>{{ app.name }}</strong>
              <code>{{ app.id }}</code>
            </div>
            <span class="candidate-type">
              <Icon :name="icons[appType(app)]" :size="16" />{{ applicationTypes[appType(app)] }}
            </span>
            <code v-if="app.path" class="candidate-path">{{ app.path }}</code>
            <button v-if="app.displayReady ?? app.offlineReady" class="button" :aria-label="'添加 ' + app.name" @click="add(app)">
              <Icon name="plus" :size="16" />添加
            </button>
            <span v-else class="candidate-unavailable">
              <Icon name="lock" :size="15" />{{ app.visibility === "private" ? "私有应用" : "暂不可展示" }}
            </span>
          </li>
        </ul>
      </div>
    </div>
    <footer class="editor-footer">
      <div class="project-selection" :inert="busy || !!dragged"></div>
      <div v-show="dirty || busy || conflict" class="editor-save">
        <button v-if="conflict" class="text-button" :disabled="busy" @click="reload">重新加载最新版本</button>
        <span role="status" :class="dirty ? 'unsaved' : 'muted'"
          >{{ uploading ? "图片上传中…" : dirty ? "未保存" : "已同步" }}</span
        >
        <button class="text-button" :disabled="busy || !!dragged || !dirty" @click="undo">
          <Icon name="reset" :size="16" />撤销修改
        </button>
        <button
          class="button primary"
          :disabled="busy || !!dragged || !dirty || conflict"
          @click="save"
        >
          {{ saving ? "处理中…" : "保存修改" }}<Icon name="check" :size="16" />
        </button>
      </div>
    </footer>
  </section>
</template>
