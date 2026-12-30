<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, toRaw } from "vue";
import type { AppEntry } from "../../models/app";
import { assetUrl, type DisplayProject, type Presentation } from "../../models/presentation";
import { ApiError, request, sessionExpired } from "../../api/client";
import ProjectIcon from "../../ui/ProjectIcon.vue";
import ConfirmDialog from "../../ui/ConfirmDialog.vue";
import Icon from "../../ui/Icon.vue";
const confirmation = ref<InstanceType<typeof ConfirmDialog>>();
const props = defineProps<{
  settings: Presentation;
  apps: AppEntry[];
  token: string;
}>();
const emit = defineEmits<{
  saved: [settings: Presentation];
  reload: [settings: Presentation];
  expired: [];
}>();
const controller = new AbortController();
const { signal } = controller;
const draft = ref<Presentation>(structuredClone(toRaw(props.settings)));
const error = ref("");
const conflict = ref(false);
const saving = ref(false);
const dirty = ref(false);
const dragged = ref(-1);
const target = ref(-1);
const expanded = ref("");
const failedAvatar = ref("");
function preview(path?: string) {
  if (!path?.startsWith("/assets/")) return;
  try {
    const decoded = decodeURIComponent(path);
    if (!decoded.includes("..") && !decoded.includes("\\") && /\.[a-z0-9]+$/i.test(decoded))
      return path;
  } catch {
    return;
  }
}
function endDrag() {
  dragged.value = -1;
  target.value = -1;
}
const byId = computed(() => new Map(props.apps.map((app) => [app.id, app])));
const unlisted = computed(() => {
  const ids = new Set(draft.value.projects.map((project) => project.appId));
  return props.apps.filter((app) => !ids.has(app.id));
});
function move(from: number, to: number) {
  if (
    from < 0 ||
    from >= draft.value.projects.length ||
    from === to ||
    to < 0 ||
    to >= draft.value.projects.length
  )
    return;
  const project = draft.value.projects.splice(from, 1)[0]!;
  draft.value.projects.splice(to, 0, project);
  dirty.value = true;
}
function add(app: AppEntry) {
  draft.value.projects.push({
    id: app.id,
    appId: app.id,
    sourceType: "app",
    displayOrder: draft.value.projects.length,
    displayEnabled: true,
    titleOverride: "",
    keywords: [],
  });
  dirty.value = true;
}
async function remove(project: DisplayProject) {
  if (
    !(await confirmation.value?.ask(
      "移除展示项？",
      `${project.titleOverride || project.appId} 将从主页移除，应用数据会保留。`,
      "移除",
    ))
  )
    return;
  draft.value.projects = draft.value.projects.filter((item) => item.id !== project.id);
  dirty.value = true;
}
async function save() {
  if (saving.value) return;
  saving.value = true;
  error.value = "";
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
    dirty.value = false;
    draft.value = structuredClone(result);
    conflict.value = false;
    emit("saved", result);
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    conflict.value = cause instanceof ApiError && cause.status === 409;
    error.value = cause instanceof Error ? cause.message : "保存失败";
  } finally {
    saving.value = false;
  }
}
async function reload() {
  if (saving.value) return;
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
    dirty.value = false;
    conflict.value = false;
    error.value = "";
    emit("reload", latest);
  } catch (cause) {
    if (signal.aborted) return;
    if (sessionExpired(cause)) return emit("expired");
    error.value = cause instanceof Error ? cause.message : "重新加载失败";
  } finally {
    saving.value = false;
  }
}
async function canLeave() {
  return (
    !saving.value &&
    (!dirty.value ||
      (await confirmation.value?.ask(
        "放弃未保存的修改？",
        "退出后展示配置将恢复为上次保存的版本。",
        "放弃并退出",
      )))
  );
}
defineExpose({ canLeave });
function keywords(project: DisplayProject, event: Event) {
  project.keywords = (event.target as HTMLInputElement).value
    .split(/[,，]/)
    .map((word) => word.trim())
    .filter(Boolean);
  dirty.value = true;
}
function undo() {
  draft.value = structuredClone(toRaw(props.settings));
  dirty.value = false;
  conflict.value = false;
  error.value = "";
}
function preventLeave(event: BeforeUnloadEvent) {
  if (dirty.value) event.preventDefault();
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
  <section class="manager-panel" aria-label="展示配置" :aria-busy="saving">
    <ConfirmDialog ref="confirmation" />
    <div :inert="saving" @input="dirty = true">
      <h2>个人资料</h2>
      <div class="profile-fields">
        <img
          v-if="preview(draft.profile.avatarPath) && draft.profile.avatarPath !== failedAvatar"
          :src="assetUrl(draft.profile.avatarPath)"
          alt="头像预览"
          width="88"
          height="88"
          @error="failedAvatar = draft.profile.avatarPath"
        />
        <span v-else class="muted">暂无预览</span>
        <label>显示名称<input v-model="draft.profile.name" maxlength="60" /></label>
        <label>签名<input v-model="draft.profile.signature" maxlength="140" /></label>
        <label>本地头像路径<input v-model="draft.profile.avatarPath" spellcheck="false" /></label>
      </div>
      <h2>项目排序</h2>
      <p class="muted">拖动或用上下按钮调整顺序。排在前面的项目优先出现在首屏。</p>
      <TransitionGroup tag="ol" class="editor-list" name="rows">
        <li
          v-for="(project, index) in draft.projects"
          :key="project.id"
          :class="{
            dragging: dragged === index,
            before: target === index && dragged > index,
            after: target === index && dragged < index,
          }"
          @dragover.prevent="target = index"
          @drop.prevent="
            move(dragged, index);
            endDrag();
          "
        >
          <div class="edit-row">
            <span
              class="drag-handle"
              draggable="true"
              title="拖动排序"
              @dragstart="
                dragged = index;
                $event.dataTransfer?.setData('text/plain', project.id);
              "
              @dragend="endDrag"
            >
              <Icon name="grip" :size="17" />
            </span>
            <ProjectIcon
              :src="preview(project.iconPath || byId.get(project.appId)?.iconPath)"
              :id="project.appId"
              :name="project.titleOverride || byId.get(project.appId)?.name || project.appId"
            />
            <button
              class="editor-name"
              :aria-expanded="expanded === project.id"
              @click="expanded = expanded === project.id ? '' : project.id"
            >
              <span
                >{{ project.titleOverride || byId.get(project.appId)?.name || project.appId
                }}<code>{{ project.appId }}</code></span
              >
              <Icon name="down" :size="17" />
            </button>
            <div class="edit-controls">
              <button
                class="visibility-switch"
                role="switch"
                :aria-label="`显示 ${project.titleOverride || project.appId}`"
                :aria-checked="project.displayEnabled"
                @click="
                  project.displayEnabled = !project.displayEnabled;
                  dirty = true;
                "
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
                :disabled="index === draft.projects.length - 1"
                aria-label="下移"
                @click="move(index, index + 1)"
              >
                <Icon name="arrowDown" :size="17" />
              </button>
              <button class="text-button danger" @click="remove(project)">
                <Icon name="trash" :size="16" />移除
              </button>
            </div>
          </div>
          <div v-if="expanded === project.id" class="project-attributes">
            <label
              >展示标题<input
                v-model="project.titleOverride"
                :placeholder="byId.get(project.appId)?.name || project.appId"
                maxlength="80"
            /></label>
            <label
              >本地图标路径<input
                v-model="project.iconPath"
                placeholder="/assets/projects/icon.webp"
                spellcheck="false"
            /></label>
            <label
              >项目描述<textarea
                v-model="project.descriptionOverride"
                :placeholder="byId.get(project.appId)?.description"
                maxlength="200"
                rows="2"
              />
            </label>
            <label
              >关键词，以逗号分隔<input
                :value="(project.keywords || []).join(', ')"
                @change="keywords(project, $event)"
            /></label>
          </div>
        </li>
      </TransitionGroup>
      <div v-if="unlisted.length" class="add-projects">
        <h3>添加已登记项目</h3>
        <p class="muted">可添加已启用的公开托管应用，其他应用须先通过当前版本的离线审核。</p>
        <button
          v-for="app in unlisted"
          :key="app.id"
          class="button"
          :disabled="!(app.displayReady ?? app.offlineReady)"
          @click="add(app)"
        >
          <Icon name="plus" :size="16" />{{ app.name }}
          <span>{{ (app.displayReady ?? app.offlineReady) ? "添加" : "暂不可展示" }}</span>
        </button>
      </div>
    </div>
    <footer class="editor-footer">
      <p v-if="error" class="message error" role="alert">
        {{ error
        }}<button v-if="conflict" class="text-button" :disabled="saving" @click="reload">
          重新加载最新版本
        </button>
      </p>
      <div>
        <span role="status" :class="dirty ? 'unsaved' : 'muted'"
          >版本 {{ draft.revision }} · {{ dirty ? "未保存" : "已同步" }}</span
        >
        <button class="text-button" :disabled="saving || !dirty" @click="undo">
          <Icon name="reset" :size="16" />撤销修改
        </button>
        <button class="button primary" :disabled="saving || !dirty || conflict" @click="save">
          {{ saving ? "处理中…" : "保存修改" }}<Icon name="check" :size="16" />
        </button>
      </div>
    </footer>
  </section>
</template>
