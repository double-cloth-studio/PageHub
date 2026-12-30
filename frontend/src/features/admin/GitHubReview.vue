<script setup lang="ts">
import { computed } from "vue";
import type { GitHubVersion } from "../../models/app";
import Icon from "../../ui/Icon.vue";

const props = defineProps<{ target: GitHubVersion; current?: GitHubVersion; demo: boolean }>();
const version = (g: GitHubVersion) => g.kind === "release" ? g.revision : g.revision.replace(/^sha256:/, "").slice(0, 12);
const channel = computed(() => props.target.kind === "release" ? props.target.ref || "最新正式版" :
  props.target.ref || "默认分支");
const link = computed(() => {
  const { kind, repository, revision } = props.target;
  if (props.demo || kind === "ghcr") return;
  const repo = "https://github.com/" + repository;
  if (kind === "release") return { url: repo + "/releases/tag/" + encodeURIComponent(revision), name: "查看发布" };
  if (props.current?.kind === "git" && props.current.repository === repository)
    return { url: repo + "/compare/" + props.current.revision + "..." + revision, name: "对比提交" };
  return { url: repo + "/commit/" + revision, name: "查看提交" };
});
</script>

<template>
  <section class="revision" aria-label="GitHub 版本核对">
    <div class="origin">
      <Icon name="github" :size="18" />
      <strong>{{ target.kind === "ghcr" ? "ghcr.io/" : "" }}{{ target.repository }}</strong>
      <span>{{ channel }}</span>
      <a v-if="link" :href="link.url" target="_blank" rel="noopener noreferrer">
        {{ link.name }}<Icon name="northeast" :size="14" />
      </a>
    </div>
    <div class="versions">
      <template v-if="current">
        <div><span>当前版本</span><code :title="current.revision">{{ version(current) }}</code></div>
        <Icon name="arrow" :size="17" />
      </template>
      <div class="target"><span>目标版本</span><code :title="target.revision">{{ version(target) }}</code></div>
    </div>
    <p v-if="target.filename || target.directory">
      <Icon :name="target.filename ? 'archive' : 'folder'" :size="15" />
      {{ [target.filename, target.directory].filter(Boolean).join(' / ') }}
    </p>
  </section>
</template>

<style scoped>
.revision {
  margin-bottom: 18px; padding: 16px 18px;
  border-radius: var(--radius); border: 1px solid var(--line);
  background: var(--sheet); font-size: 13px;
}
.origin, a, .versions, p, .versions > div { display: flex; gap: 8px; align-items: center; }
.origin { flex-wrap: wrap; }
.origin strong { font-size: 14px; font-weight: 600; }
a { margin-left: auto; gap: 4px; }
a:hover { text-decoration: underline; }
.versions { gap: 16px; margin-top: 14px; }
.versions > div { flex-wrap: wrap; gap: 4px 10px; }
p, span, .versions > svg { color: var(--muted); }
p { margin: 10px 0 0; }
code { font-variant-numeric: tabular-nums; }
.target code { color: var(--success); }
@media (max-width: 550px) {
  .revision { padding: 14px; }
  .versions { gap: 10px; }
  .versions > div { align-items: start; flex-direction: column; flex: 1; min-width: 0; }
  code { font-size: 12px; }
}
</style>
