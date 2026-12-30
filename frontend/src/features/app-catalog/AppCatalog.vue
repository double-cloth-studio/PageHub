<script setup lang="ts">
import { onBeforeUnmount, onMounted, useId } from "vue";
import type { Action, AppEntry, MaintenanceAction } from "../../models/app";
import { appType, applicationTypes, operations } from "../admin/applications";
import { actionLabels } from "../../models/app";
import ProjectIcon from "../../ui/ProjectIcon.vue";
import AppStatus from "../../ui/AppStatus.vue";
import Icon from "../../ui/Icon.vue";
defineProps<{ apps: AppEntry[]; busy: Record<string, boolean>; batching: boolean }>();
const selected = defineModel<Set<string>>("selected", { required: true });
const emit = defineEmits<{
  action: [app: AppEntry, action: Action];
  edit: [app: AppEntry, mode: "replace" | "remove", refresh?: boolean];
  maintenance: [app: AppEntry, action: MaintenanceAction];
}>();
const id = useId();
const maintenance = [
  { action: "update", icon: "upload" },
  { action: "backup", icon: "archive" },
  { action: "restore", icon: "restore" },
  { action: "rollback", icon: "reset" },
  { action: "uninstall", icon: "trash" },
] as const;
let opened: HTMLElement | undefined;
let triggerTop = 0;
function placeMenu(event: ToggleEvent) {
  const panel = event.currentTarget as HTMLElement;
  if (event.newState === "closed") {
    if (opened === panel) opened = undefined;
    return;
  }
  opened = panel;
  const rect = panel.previousElementSibling!.getBoundingClientRect();
  triggerTop = rect.top;
  const below = window.innerHeight - rect.bottom;
  const above = below < 360 && rect.top > below;
  panel.style.top = above ? "auto" : rect.bottom + 6 + "px";
  panel.style.bottom = above ? window.innerHeight - rect.top + 6 + "px" : "auto";
  panel.style.right =
    Math.max(12, Math.min(window.innerWidth - rect.right, window.innerWidth - 268)) + "px";
  panel.style.maxHeight = Math.max(0, (above ? rect.top : below) - 18) + "px";
}
function dismiss(event?: Event) {
  if (!opened) return;
  const trigger = opened.previousElementSibling;
  // 浏览器可能在弹层打开后才派发上一次滚动的事件。
  if (
    event?.type === "scroll" &&
    trigger &&
    Math.abs(trigger.getBoundingClientRect().top - triggerTop) < 2
  )
    return;
  if (event?.target instanceof Node && (opened.contains(event.target) || trigger === event.target))
    return;
  opened.hidePopover();
}
function navigate(event: KeyboardEvent) {
  const buttons = Array.from(opened?.querySelectorAll<HTMLButtonElement>("button:enabled") ?? []);
  const index = buttons.indexOf(document.activeElement as HTMLButtonElement);
  if (!buttons.length || !["ArrowUp", "ArrowDown", "Home", "End"].includes(event.key)) return;
  event.preventDefault();
  const next =
    event.key === "Home"
      ? 0
      : event.key === "End"
        ? buttons.length - 1
        : (index + (event.key === "ArrowDown" ? 1 : -1) + buttons.length) % buttons.length;
  buttons[next]?.focus();
}
function allowed(app: AppEntry) {
  return operations.filter((op) => {
    if (!app.actions?.includes(op)) return false;
    if (op === "start") return !["healthy", "starting"].includes(app.state);
    return app.state !== "stopped";
  });
}
function choose(app: AppEntry, action: MaintenanceAction | "remove") {
  const trigger = opened?.previousElementSibling as HTMLElement | undefined;
  dismiss();
  trigger?.focus({ preventScroll: true });
  if (action === "remove") emit("edit", app, "remove");
  else emit("maintenance", app, action);
}
onMounted(() => {
  window.addEventListener("resize", dismiss);
  window.addEventListener("scroll", dismiss, true);
  window.addEventListener("focusin", dismiss);
});
onBeforeUnmount(() => {
  window.removeEventListener("resize", dismiss);
  window.removeEventListener("scroll", dismiss, true);
  window.removeEventListener("focusin", dismiss);
});
</script>
<template>
  <div class="app-table">
    <div class="app-columns" aria-hidden="true">
      <span>应用</span><span>部署方式</span><span>访问路径</span><span>运行状态</span><span>操作</span>
    </div>
    <ul class="app-list" aria-label="应用列表">
      <li
        v-for="(app, index) in apps"
        :key="app.id"
        :style="{ '--order': Math.min(index, 6) }"
        :class="{ selected: selected.has(app.id) }"
        :aria-busy="busy[app.id]"
      >
        <div class="app-row">
          <div class="app-info">
            <input type="checkbox" class="select-row" v-model="selected" :disabled="batching"
              :value="app.id" :aria-label="'选择 ' + app.name" />
            <ProjectIcon :src="app.iconPath" :name="app.name" :id="app.id" />
            <div>
              <h2>
                <a :href="app.publicUrl || app.path" target="_blank" rel="noopener" :title="'访问 ' + app.name">
                  <span>{{ app.name }}</span><Icon name="northeast" :size="14" />
                </a>
              </h2>
              <p :title="app.description || app.id">{{ app.description || app.id }}</p>
            </div>
          </div>
          <div class="app-path">
            <p>{{ applicationTypes[appType(app)] }}</p>
            <button v-if="app.github || app.managed" class="source-update" :disabled="batching || busy[app.id]"
              :aria-label="'从 GitHub 更新 ' + app.name" :title="(app.github?.repository || app.name) + ' · 检查更新'"
              @click="app.managed ? emit('maintenance', app, 'update') : emit('edit', app, 'replace', true)">
              <Icon name="github" :size="14" />一键更新
            </button>
            <span v-else class="muted">{{ app.kind.startsWith("external") ? "外部管理" : app.startup === "always" ? "常驻运行" : "按需启动" }}</span>
          </div>
          <code class="app-route" :title="app.path">{{ app.path }}</code>
          <AppStatus :state="app.state" />
          <div class="app-actions">
            <button
              v-for="action in allowed(app)"
              :key="action"
              :disabled="batching || busy[app.id]"
              class="text-button app-command" :data-command="action"
              :title="actionLabels[action]" :aria-label="actionLabels[action]"
              @click="$emit('action', app, action)"
            >
              <Icon
                :name="action === 'start' ? 'play' : action === 'stop' ? 'stop' : 'reset'"
                :size="16"
              /><span>{{ actionLabels[action] }}</span>
            </button>
            <button class="text-button edit-app" aria-label="编辑" title="编辑" :disabled="batching || busy[app.id]"
              @click="emit('edit', app, 'replace')">
              <Icon name="edit" :size="16" /><span>编辑</span>
            </button>
            <button class="text-button more-app" title="更多" aria-label="更多" :popovertarget="id + app.id" :disabled="batching || busy[app.id]">
                <Icon name="more" :size="18" /><span>更多</span>
              </button>
            <div
                :id="id + app.id"
                popover="auto"
                class="app-maintenance"
                role="group"
                :aria-label="app.name + ' 维护操作'"
                @beforetoggle="placeMenu"
                @keydown="navigate"
              >
                <header>
                  <strong>{{ app.name }}</strong>
                  <code>{{ app.id }}</code>
                  <code v-if="app.github" :title="app.github.revision">{{ app.github.repository }} · {{ app.github.revision.replace('sha256:', '').slice(0,10) }}</code>
                  <code v-if="app.commit" :title="app.commit">版本 {{ app.commit.slice(0, 10) }}</code>
                </header>
                <a class="text-button" :href="app.publicUrl || app.path" target="_blank" rel="noopener"
                  @click="dismiss()"><Icon name="external" :size="17" />访问应用</a>
                <button v-if="!app.managed" class="text-button danger" :disabled="batching || busy[app.id]"
                  @click="choose(app, 'remove')"><Icon name="trash" :size="17" />移除应用</button>
                <template v-for="{ action, icon } in app.managed ? maintenance : []" :key="action">
                  <button
                    v-if="action !== 'restore' || app.kind === 'compose'"
                    class="text-button"
                    :class="{ danger: action === 'uninstall' }"
                    :autofocus="action === 'update'"
                    :disabled="batching || busy[app.id]"
                    @click="choose(app, action)"
                  >
                    <Icon :name="icon" :size="17" />
                    {{ action === "restore" ? "恢复备份" : actionLabels[action] }}
                  </button>
                  <hr v-if="action === 'backup'" />
                </template>
            </div>
          </div>
        </div>
      </li>
    </ul>
  </div>
</template>
