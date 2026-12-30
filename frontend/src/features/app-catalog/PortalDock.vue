<script setup lang="ts">
import { computed } from "vue";
import { isExample } from "../../api/client";
import type { AppEntry } from "../../models/app";
import type { Message } from "../social/messages";
import Modal from "../../ui/Modal.vue";
import Icon from "../../ui/Icon.vue";
import DanmakuPanel from "../social/DanmakuPanel.vue";
import AppStatus from "../../ui/AppStatus.vue";
import ProjectIcon from "../../ui/ProjectIcon.vue";
import { serviceSummary } from "./summary";
const props = defineProps<{
  apps: AppEntry[];
  hidden: boolean;
  github: string;
  lastUpdated: string;
  loading: boolean;
  snapshot: boolean;
  catalogError: string;
}>();
const emit = defineEmits<{ refresh: []; message: [message: Message] }>();
const panel = defineModel<"status" | "social" | "">("panel", { required: true });
const flying = defineModel<boolean>("flying", { required: true });
const summary = computed(() =>
  serviceSummary(props.apps, props.loading, props.snapshot, !!props.catalogError),
);
</script>
<template>
  <Modal
    v-if="panel === 'status'"
    label="服务状态"
    class="side-panel status-panel"
    dismissible
    @close="panel = ''"
  >
    <header class="panel-heading">
      <div>
        <h2>{{ isExample ? "服务状态 · 演示" : "服务状态" }}</h2>
        <p role="status">
          {{ summary.label }}<span v-if="summary.count"> · {{ summary.count }} 正常</span
          ><span v-if="lastUpdated && !loading && !catalogError">
            · <time>{{ lastUpdated }}</time> 更新</span
          >
        </p>
      </div>
      <button class="icon-button" aria-label="关闭服务状态" @click="panel = ''">
        <Icon name="close" />
      </button>
    </header>
    <p v-if="catalogError" class="message error" role="alert">{{ catalogError }}</p>
    <p v-else-if="snapshot" class="message">正在使用静态清单，实时状态暂不可用。</p>
    <ul class="service-list">
      <li v-for="(app, index) in apps" :key="app.id" :style="{ '--order': Math.min(index, 6) }">
        <a :href="app.publicUrl || app.path" target="_blank" rel="noopener">
          <ProjectIcon :src="app.iconPath" :name="app.name" :id="app.id" />{{ app.name }}
          <AppStatus :state="app.state" />
        </a>
      </li>
    </ul>
    <p v-if="!apps.length && !loading && !catalogError" class="empty-copy">暂无公开项目。</p>
    <button class="button" :disabled="loading" @click="emit('refresh')">
      <Icon name="reset" :size="16" />{{ loading ? "刷新中…" : "刷新状态" }}
    </button>
  </Modal>
  <DanmakuPanel
    :open="panel === 'social'"
    v-model:flying="flying"
    token=""
    @close="panel = ''"
    @message="emit('message', $event)"
  />
  <footer v-if="!hidden" class="bottom-dock">
    <a
      class="github-link"
      :href="github"
      aria-label="GitHub"
      target="_blank"
      rel="noopener noreferrer"
    >
      <Icon name="github" /><span>GitHub</span>
    </a>
    <button
      class="service-summary status"
      :title="summary.label"
      :data-state="summary.state"
      :aria-expanded="panel === 'status'"
      aria-haspopup="dialog"
      :aria-label="`服务状态，${summary.label} ${summary.count ? summary.count + ' 正常' : ''}`"
      @click="panel = 'status'"
    >
      <Icon :name="summary.icon" :size="18" />
      <span>{{ summary.label }}</span>
      <span v-if="summary.count" class="mono summary-detail">{{ summary.count }} 正常</span>
      <Icon name="up" :size="15" />
    </button>
    <button
      class="danmaku-toggle"
      aria-haspopup="dialog"
      :aria-expanded="panel === 'social'"
      @click="panel = 'social'"
    >
      <Icon name="message" :size="18" />弹幕
    </button>
  </footer>
</template>
