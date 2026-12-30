<script setup lang="ts">
import { computed } from "vue";
import type { GitHubSource } from "../../models/app";
import Icon from "../../ui/Icon.vue";
import SelectMenu from "../../ui/SelectMenu.vue";
import { normalizeGitHub, type Form } from "./registration-form";

defineProps<{ busy: boolean; invalid?: boolean }>();
const emit = defineEmits<{ resolve: []; clear: [] }>();
const form = defineModel<Form>({ required: true });
const g = computed(() => form.value.github);
const result = computed(() => form.value.upload?.github);
const image = computed(() => form.value.type === "image");
const modes = computed(() => [
  ...(image.value ? [{ value: "ghcr", title: "GHCR 镜像", icon: "box" }] : []),
  { value: "git", title: "克隆仓库", icon: "branch" },
  { value: "release", title: "Release 附件", icon: "restore" },
]);
const mode = computed({
  get: () => g.value.kind,
  set: (kind: GitHubSource["kind"]) => {
    if (kind === g.value.kind) return;
    const sameRepo = g.value.kind !== "ghcr" && kind !== "ghcr";
    form.value.github = {
      kind, repository: sameRepo ? g.value.repository : "", ref: kind === "ghcr" ? "latest" : "",
      directory: sameRepo ? g.value.directory : "", package: kind !== "ghcr" && (image.value || g.value.package),
    };
  },
});
const dirLabel = computed(() => g.value.package ? "安装包目录" : form.value.type === "static" ? "发布目录" :
  form.value.type === "node" ? "源码目录" : "工程目录");
const hint = computed(() => mode.value === "ghcr" ? "读取公开镜像清单，部署时固定到摘要。" :
  g.value.package ? "所选目录须有 app.yaml，按完整安装包读取。" :
  mode.value === "release" ? "只下载匹配的附件。文件名可用一个 * 匹配版本号。" :
  form.value.type === "static" ? "选择含 index.html 的目录，直接发布已构建的文件。" :
  form.value.type === "node" ? "选择含 package.json 的目录，读取可用的 npm 脚本。" : "选择包含 Compose 配置和构建文件的工程目录。");
const short = computed(() => result.value?.kind === "release" ? result.value.revision :
  result.value?.revision.replace("sha256:","").slice(0,12));
</script>

<template>
  <div v-if="result" class="verified">
    <Icon name="github" :size="21" />
    <div>
      <strong>{{ result.repository }}</strong>
      <p><Icon name="check" :size="15" />{{ short }}<span v-if="result.ref"> · {{ result.ref }}</span></p>
      <small v-if="result.filename || result.directory">{{ [result.filename, result.directory].filter(Boolean).join(' / ') }}</small>
    </div>
    <button type="button" class="text-button" @click="emit('clear')">更改来源</button>
  </div>
  <div v-else class="github-fields" :aria-invalid="invalid">
    <div class="field">获取方式
      <SelectMenu v-model="mode" :options="modes" label="GitHub 获取方式" :disabled="busy" />
    </div>
    <label>{{ image && mode === "ghcr" ? "公开镜像" : "公开仓库" }}
      <input v-model.trim="g.repository" :aria-label="mode === 'ghcr' ? '公开镜像' : '公开仓库'" spellcheck="false"
        :placeholder="mode === 'ghcr' ? 'ghcr.io/owner/image:latest' : 'owner/repo 或 GitHub 仓库地址'"
        autocomplete="off" autocapitalize="off" @blur="normalizeGitHub(g)" @keydown.enter.prevent="emit('resolve')" />
    </label>
    <label :class="{ wide: mode === 'ghcr' }">{{ mode === 'ghcr' ? '镜像标签' : mode === 'release' ? '版本标签' : '分支' }}
      <input v-model.trim="g.ref" autocomplete="off" spellcheck="false" @keydown.enter.prevent="emit('resolve')"
        :placeholder="mode === 'ghcr' ? 'latest' : mode === 'release' ? '留空跟随最新正式版' : '仓库默认分支'" />
    </label>
    <label v-if="mode === 'release'">附件名
      <input v-model.trim="g.asset" placeholder="例如 web-*.zip" spellcheck="false" @keydown.enter.prevent="emit('resolve')" />
    </label>
    <label v-if="mode !== 'ghcr'" :class="{ wide: mode === 'release' }">{{ dirLabel }}
      <input v-model.trim="g.directory" placeholder="留空使用根目录" spellcheck="false" @keydown.enter.prevent="emit('resolve')" />
    </label>
    <label v-if="!image && form.type !== 'node'" class="package-option wide">
      <input v-model="g.package" type="checkbox" class="select-row" /> 读取完整安装包中的 app.yaml
    </label>
    <div class="read-source wide">
      <small>{{ hint }}</small>
      <button type="button" class="button secondary" :disabled="busy" @click="emit('resolve')">
        <Icon :name="busy ? 'reset' : 'github'" :size="16" />{{ busy ? '正在读取…' : '读取来源' }}
      </button>
    </div>
  </div>
</template>

<style scoped>
.github-fields {
  display: grid;
  grid-template-columns: minmax(166px,.85fr) minmax(210px,1.4fr);
  gap: 14px 18px;
}
.wide { grid-column: 1/-1; }
.field, label { display: grid; min-width: 0; gap: 6px; font-size: 13px; }
.package-option, .read-source, .verified, .verified p { display: flex; align-items: center; gap: 8px; }
.package-option { cursor: pointer; width: fit-content; }
.read-source, .verified { justify-content: space-between; gap: 16px; }
.read-source { padding-bottom: 16px; border-bottom: 1px solid var(--line); }
small { font-size: 12px; line-height: 1.6; color: var(--muted); }
button { min-height: 36px; flex-shrink: 0; font-size: 13px; padding: 7px 12px; }
.verified {
  border-radius: var(--radius); border: 1px solid var(--edge); background: var(--sheet);
  padding: 14px 12px 14px 18px;
}
.verified div { flex: 1; min-width: 0; overflow-wrap: anywhere; }
.verified strong { font-size: 14px; font-weight: 600; }
.verified p { flex-wrap: wrap; gap: 4px; color: var(--success); margin: 4px 0 0; font: 12px/1.5 monospace; }
.verified p span { color: var(--muted); }
@media(max-width:680px) {
  .github-fields { grid-template-columns: minmax(0,1fr); gap: 12px; }
  .read-source { display: grid; gap: 10px; }
  .verified { padding: 12px; gap: 6px; }
  .verified > svg { display: none; }
  .verified button { padding-inline: 6px; }
}
</style>
