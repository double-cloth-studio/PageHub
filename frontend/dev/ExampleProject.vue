<script setup lang="ts">
import { onMounted, ref } from "vue";
import { loadCatalog } from "../src/api/client";
import type { AppEntry } from "../src/models/app";
import { applicationTypes, type ApplicationType } from "../src/features/admin/applications";
import "../src/ui/portal.css";
import Brand from "../src/ui/Brand.vue";
import Icon from "../src/ui/Icon.vue";
import ProjectIcon from "../src/ui/ProjectIcon.vue";

const props = defineProps<{ project: string }>();
type Preview = Pick<AppEntry, "id" | "name" | "path" | "startup" | "description" | "iconPath"> & {
  kind: ApplicationType;
};
const app = ref<Preview>();
const fragment = location.hash.slice(1);
const loading = ref(true);
const online = new Map([
  ["travel-diary", "https://double-cloth-studio.github.io/travel-diary/"],
  ["whalgebra", "https://double-cloth-studio.github.io/Whalgebra/"],
]);
onMounted(async () => {
  if (fragment) {
    const params = new URLSearchParams(fragment);
    const name = params.get("name"), path = params.get("path");
    const kind = params.get("kind") as Preview["kind"], startup = params.get("startup");
    if (name && path && /^\/(?:[\w-]+\/)+$/.test(path) && Object.hasOwn(applicationTypes, kind) &&
        (startup === "always" || startup === "manual")) {
      app.value = { id: props.project, name, path, kind, startup, description: params.get("description") ?? "" };
    }
  } else {
    const { entries } = await loadCatalog("", new AbortController().signal);
    app.value = entries.find((entry) => entry.id === props.project);
  }
  if (app.value) document.title = app.value.name + " · PageHub 示例";
  loading.value = false;
});
</script>

<template>
  <main class="login-stage">
    <section class="auth-panel">
      <a target="_blank" rel="noopener noreferrer" href="./" aria-label="PageHub 首页"><Brand /></a>
      <template v-if="app">
        <h1><ProjectIcon :src="app.iconPath" :name="app.name" :id="app.id" />{{ app.name }}</h1>
        <p v-if="app.description">{{ app.description }}</p>
        <code
          >{{ app.path }} · {{ applicationTypes[app.kind] }} ·
          {{ app.startup === "always" ? "常驻" : "按需" }}</code
        >
        <p>
          这是 PageHub 的路径示例。实际部署后，网关会把
          <strong>{{ app.path }}</strong>
          {{ app.kind === "static" || app.kind === "managed-static" ? "映射到站点的静态文件。" : "下的请求转发给应用服务。" }}
        </p>
        <a target="_blank" rel="noopener noreferrer" v-if="!fragment && online.has(project)" class="button primary" :href="online.get(project)">
          打开 {{ app.name }} 在线示例<Icon name="external" :size="16" />
        </a>
      </template>
      <template v-else-if="fragment === 'private'">
        <h1>私有应用</h1>
        <p>演示版仅在原管理标签页显示此应用的详细信息。</p>
      </template>
      <h1 v-else-if="!loading"><Icon name="search" />未找到示例项目</h1>
      <a target="_blank" rel="noopener noreferrer" class="button" href="./"><Icon name="back" :size="16" />返回示例首页</a>
    </section>
  </main>
</template>

<style scoped>
.auth-panel { min-width: 0; overflow-wrap: anywhere; }
h1 {
  display: flex;
  align-items: center;
  gap: 12px;
}
.button {
  margin-top: 16px;
}
</style>
