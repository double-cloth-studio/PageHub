<script setup lang="ts">
import { computed, ref } from "vue";
import Icon from "../../ui/Icon.vue";
import type { Upload, UploadKind } from "./registration-form";

const props = defineProps<{ kind: UploadKind; file?: Upload; busy: boolean; demo: boolean }>();
const emit = defineEmits<{ choose: [file: File]; clear: []; invalid: [message: string] }>();
const picker = ref<HTMLInputElement>();
const drag = ref(false);
const formats = {
  static: ["上传站点", "HTML、ZIP 或 TAR.GZ", "站点目录需包含 index.html", ".html,.htm,.zip,.tar.gz"],
  node: ["上传源码", "ZIP 或 TAR.GZ", "根目录需有 package.json，排除 node_modules", ".zip,.tar.gz"],
  compose: ["上传工程", "YAML、ZIP 或 TAR.GZ", "包含构建文件时，请上传工程归档", ".yml,.yaml,.zip,.tar.gz"],
  package: ["上传应用包", "ZIP 或 TAR.GZ", "根目录需有 PageHub 清单 app.yaml", ".zip,.tar.gz"],
} as const;
const info = computed(() => formats[props.kind]);
function choose(list: FileList | null | undefined) {
  drag.value = false;
  if (!list?.length || props.busy) return;
  if (list.length !== 1) return emit("invalid", "请一次选择一个文件");
  emit("choose", list[0]!);
}
function bytes(size: number) {
  return size < 1024 ? size + " B" : size < 1048576 ? (size / 1024).toFixed(1) + " KB" : (size / 1048576).toFixed(2) + " MB";
}
</script>
<template>
  <div class="upload" :class="{ drag, ready: file }" @dragover.prevent="drag = true"
    @dragleave.self="drag = false" @drop.prevent="choose($event.dataTransfer?.files)">
    <input ref="picker" type="file" hidden :aria-label="info[0]" :accept="info[3]"
      @change="choose(picker?.files); if (picker) picker.value = ''" />
    <Icon :name="busy ? 'reset' : file ? 'check' : kind === 'package' ? 'archive' : 'upload'" :size="21" />
    <div>
      <strong>{{ busy ? '正在检查文件…' : drag ? '松开以添加文件' : file?.filename || info[1] }}</strong>
      <small v-if="file">{{ bytes(file.bytes) }} · {{ demo ? '模拟文件，未上传' : '已暂存' }}
        <template v-if="file.sha256"> · SHA256 {{ file.sha256.slice(0, 10) }}</template>
      </small>
      <small v-else>{{ info[2] }} · 最大 64 MiB</small>
    </div>
    <button type="button" class="button" :disabled="busy" @click="picker?.click()">{{ file ? "替换" : "选择文件" }}</button>
    <button v-if="file" type="button" class="icon-button" aria-label="移除文件" @click="emit('clear')"><Icon name="close" :size="16" /></button>
  </div>
</template>
<style scoped>
.upload {
  display: flex;
  align-items: center;
  gap: 14px;
  border-radius: var(--radius);
  border: 1px dashed var(--edge);
  padding: 18px;
  background: var(--sheet);
  transition: background-color var(--ease), border-color var(--ease);
}
.upload > svg { color: var(--muted); }
.upload [data-icon="reset"] { animation: turn 1s linear infinite; }
.upload.ready { border-style: solid; }
.ready > svg { color: var(--success); }
.upload:hover { background: var(--raised); border-color: var(--control); }
.upload:is(.drag,:focus-within) { background: var(--raised); border-color: var(--muted); }
.upload.drag > * { pointer-events: none; }
.upload > div { flex: 1; min-width: 0; }
strong { display: block; white-space: nowrap; text-overflow: ellipsis; overflow: hidden; font-size: 14px; }
small { display: block; font-size: 12px; color: var(--muted); margin-top: 2px; }
.upload .button { font-size: 13px; padding: 6px 12px; min-height: 34px; }
.upload .icon-button { margin-left: -10px; }
@media (max-width: 630px) {
  .upload { gap: 10px; padding: 12px; }
  .upload > svg { display: none; }
  .upload .button { min-height: 42px; }
  .upload .icon-button { margin-right: -8px; }
}
</style>
